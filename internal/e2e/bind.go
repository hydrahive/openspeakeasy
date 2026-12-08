// Neu-Bindung eines bestehenden Geräts an eine neue Sitzung (M2, Nachtrag zu Scheibe 1).
//
// Ursache: Ein Gerät hängt an genau EINER Sitzung (e2e_devices.session_id, UNIQUE). Das wird nur
// beim Registrieren gesetzt (RegisterDevice). Meldet sich jemand ab und wieder an (oder läuft die
// Sitzung ab), hat die neue Sitzung kein Gerät mehr — device_required bei allem, was ein Gerät
// braucht (KeyPackages abholen, MLS). Löschen der Websitedaten hilft nicht: ein neues Gerät erzeugt
// einen neuen Kontoschlüssel (account_key_mismatch, Mehrgerät erst in S6).
//
// Diese Datei bindet ein BESTEHENDES, nicht widerrufenes Gerät des EIGENEN Kontos an die aktuelle
// Sitzung um, mit Besitznachweis: eine Ed25519-Signatur mit dem Geräteschlüssel über eine an die
// Sitzung gebundene, zustandslose Challenge (HMAC-SHA256 über ein eigenes Geheimnis, nicht den
// Server-Signaturschlüssel von internal/rooms — der gehört semantisch einem anderen Paket).
package e2e

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// BindChallengeContext ist der Domänentrenner der Signatur über die Challenge (Besitznachweis beim
// Umbinden), analog zu SignContext bei der Geräteliste: Ed25519(device_key_privat, BindChallengeContext
// || device_id || challenge).
const BindChallengeContext = "openspeakeasy-device-bind-v1\x00"

// bindChallengeWindow ist die Breite eines Zeitfensters für die Challenge. Gültig sind das
// aktuelle und das vorherige Fenster (insgesamt also bis zu 2*Fenster Gültigkeit) — großzügig genug
// für einen Umlauf Netzwerk+Client, knapp genug, dass eine abgefangene Challenge nicht ewig
// wiederverwendbar bleibt.
const bindChallengeWindow = 5 * 60 // Sekunden

// ErrDeviceNotFound meldet, dass das Gerät nicht existiert, einem anderen Konto gehört oder
// widerrufen ist. Bewusst EIN Fehler für alle drei Fälle (404), damit die Antwort nicht verrät,
// welcher Fall zutrifft (kein Konten-Orakel für fremde device_ids).
var ErrDeviceNotFound = errors.New("Gerät nicht gefunden, fremd oder widerrufen")

// bindSecret liefert das Geheimnis für die Bindungs-Challenge, erzeugt es beim ersten Aufruf
// (gleiches Muster wie rooms.New für den Server-Schlüssel: die erste gleichzeitige Einfügung
// gewinnt, alle lesen danach dieselbe Zeile).
func (s *Service) bindSecret(ctx context.Context) ([]byte, error) {
	var secret []byte
	err := s.db.Pool.QueryRow(ctx, `SELECT secret FROM e2e_bind_secrets WHERE id = 1`).Scan(&secret)
	if err == nil {
		return secret, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	fresh := make([]byte, 32)
	if _, err := rand.Read(fresh); err != nil {
		return nil, err
	}
	if _, err := s.db.Pool.Exec(ctx, `INSERT INTO e2e_bind_secrets (id, secret) VALUES (1, $1) ON CONFLICT (id) DO NOTHING`, fresh); err != nil {
		return nil, err
	}
	if err := s.db.Pool.QueryRow(ctx, `SELECT secret FROM e2e_bind_secrets WHERE id = 1`).Scan(&secret); err != nil {
		return nil, err
	}
	return secret, nil
}

// bindChallengeFor berechnet die Challenge für eine Sitzung, ein Gerät und ein Zeitfenster
// (zustandslos: dasselbe Tripel liefert immer dieselben Bytes, nichts wird gespeichert).
func bindChallengeFor(secret []byte, sessionID int64, deviceID []byte, window int64) []byte {
	h := hmac.New(sha256.New, secret)
	h.Write([]byte("openspeakeasy-device-bind-challenge-v1"))
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(sessionID))
	h.Write(buf[:])
	h.Write(deviceID)
	binary.BigEndian.PutUint64(buf[:], uint64(window))
	h.Write(buf[:])
	return h.Sum(nil)
}

// BindChallenge liefert die aktuell gültige Challenge für diese Sitzung und dieses Gerät (GET-
// Endpunkt). Sie an sessionID UND deviceID zu binden lässt eine für Gerät A ausgestellte Challenge
// nicht für Gerät B derselben Sitzung wiederverwenden; an die Sitzung gebunden lässt sie sich nicht
// über Sitzungen hinweg wiederverwenden (das eigentliche Ziel: Wiederholungsangriffe ausschließen).
// Rein rechnerisch (HMAC über Geheimnis, Sitzung, Gerät, Zeitfenster) — nichts wird gespeichert.
func (s *Service) BindChallenge(ctx context.Context, sessionID int64, deviceID []byte) ([]byte, error) {
	secret, err := s.bindSecret(ctx)
	if err != nil {
		return nil, err
	}
	window := s.now().Unix() / bindChallengeWindow
	return bindChallengeFor(secret, sessionID, deviceID, window), nil
}

// BindDeviceToSession bindet ein bestehendes Gerät (deviceID) des Kontos userID an die aktuelle
// Sitzung (sessionID) um — nach erfolgreicher Prüfung von challenge (muss die aktuelle oder die
// vorherige Challenge für GENAU diese Sitzung und dieses Gerät sein, Fenster bindChallengeWindow)
// und signature (Ed25519 mit dem gespeicherten device_key über BindChallengeContext‖deviceID‖challenge
// — Besitznachweis des Geräteschlüssels).
//
// Ist die Sitzung schon an GENAU dieses Gerät gebunden: nichts zu tun, kein Fehler (idempotent).
// Hat die Sitzung schon ein ANDERES Gerät: ErrSessionHasDevice. Sonst: Umhängen (die alte Sitzung
// des Geräts verliert ihr Gerät, UNIQUE auf session_id bleibt gewahrt).
func (s *Service) BindDeviceToSession(ctx context.Context, userID, sessionID int64, deviceID, challenge, signature []byte) error {
	if len(signature) != SignatureLen {
		return ErrBadSignature
	}

	secret, err := s.bindSecret(ctx)
	if err != nil {
		return err
	}
	window := s.now().Unix() / bindChallengeWindow
	validChallenge := false
	for _, w := range [2]int64{window, window - 1} {
		if bytesEqual(bindChallengeFor(secret, sessionID, deviceID, w), challenge) {
			validChallenge = true
			break
		}
	}
	if !validChallenge {
		// Deckt sowohl eine zu alte/zukünftige Challenge als auch eine für eine andere Sitzung oder
		// ein anderes Gerät ausgestellte ab: so oder so kein gültiger Besitznachweis für DIESE
		// Bindung.
		return ErrBadSignature
	}

	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var ownerID int64
	var deviceKey []byte
	var revokedAt *time.Time
	var curSession *int64
	err = tx.QueryRow(ctx, `SELECT user_id, device_key, revoked_at, session_id FROM e2e_devices WHERE device_id = $1 FOR UPDATE`, deviceID).
		Scan(&ownerID, &deviceKey, &revokedAt, &curSession)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrDeviceNotFound
	case err != nil:
		return err
	}
	if ownerID != userID || revokedAt != nil {
		return ErrDeviceNotFound
	}

	signed := append([]byte(BindChallengeContext), deviceID...)
	signed = append(signed, challenge...)
	if !ed25519.Verify(ed25519.PublicKey(deviceKey), signed, signature) {
		return ErrBadSignature
	}

	if curSession != nil && *curSession == sessionID {
		return nil // schon genau diese Bindung: idempotent, nichts zu tun.
	}

	// Hat die aktuelle Sitzung schon ein ANDERES Gerät?
	var otherDevice bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM e2e_devices WHERE session_id = $1 AND device_id <> $2)`, sessionID, deviceID).Scan(&otherDevice); err != nil {
		return err
	}
	if otherDevice {
		return ErrSessionHasDevice
	}

	if _, err := tx.Exec(ctx, `UPDATE e2e_devices SET session_id = $1 WHERE device_id = $2`, sessionID, deviceID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
