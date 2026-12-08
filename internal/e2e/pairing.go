// Kopplung eines zweiten (oder weiteren) Geräts per 6-stelligem Code (M2 Scheibe 6, Vertrag
// docs/entwicklung/m2-s6-vertrag.md, Abschnitte 1, 2b–2e, 3, 6).
//
// Drei Schritte: N stellt eine Kopplungsanfrage (2b, pending), A schlägt den Code nach (2c) und
// schließt ab (2d, schreibt die neue Geräteliste UND das versiegelte Chiffrat in einer Transaktion),
// N holt das Chiffrat einmalig ab (2e). Der Server öffnet/versiegelt NICHTS selbst — er speichert nur
// Bytes (pairing_key, sealed), die Kryptographie (HPKE, Abschnitt 3) passiert ausschließlich auf den
// Geräten.
package e2e

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Grenzen und Fristen laut Vertrag Abschnitt 2b.
const (
	PairingKeyLen        = 32               // X25519 öffentlich
	PairingCodeTTL       = 10 * time.Minute // "gültig 10 Minuten"
	MaxOpenPairings      = 3                // "höchstens 3 offene Anfragen je Konto"
	PairingLookupMax     = 5                // Rateschutz 2c: "höchstens 5 Fehlversuche je Konto in 10 Minuten"
	PairingLookupWindow  = 10 * time.Minute
	pairingIDLen         = 16 // "16 Zufallsbytes" (Abschnitt 6)
	pairingCodeDigits    = 6
	pairingCodeMaxDigits = 1_000_000 // 10^6, für den Modulo bei der Erzeugung
)

// Fehler für die Kopplung (2b–2e). Jeder hat einen stabilen Code für httpapi (siehe e2eHandleErr).
var (
	ErrDeviceAlreadyListed = errors.New("das Gerät steht schon in einer Geräteliste")
	ErrPairingNotFound     = errors.New("Kopplungsanfrage nicht gefunden, fremd oder falscher Code")
	ErrPairingClosed       = errors.New("Kopplungsanfrage ist abgelaufen oder schon erledigt")
	ErrPairingRateLimited  = errors.New("zu viele Fehlversuche beim Nachschlagen")
	ErrTooManyPairings     = errors.New("schon 3 offene Kopplungsanfragen für dieses Konto")
)

// Pairing ist eine Kopplungsanfrage, wie sie 2c und 2e nach außen liefern.
type Pairing struct {
	PairingID   []byte
	UserID      int64
	DeviceID    []byte
	DeviceKey   []byte
	DisplayName string
	PairingKey  []byte
	Sealed      []byte // nil, solange nicht completed oder nach der ersten Abholung
	Status      string // "pending" | "completed" | "expired"
	CreatedAt   time.Time
	ExpiresAt   time.Time
}

// expireOldPairings markiert abgelaufene offene Anfragen dieses Kontos als "expired" (Vertrag 2b:
// "ältere verfallen" — hier zeitbasiert statt zahlenbasiert, siehe CreatePairing). Läuft in der
// übergebenen Transaktion, damit sie mit der folgenden Zählung/Einfügung konsistent bleibt.
func (s *Service) expireOldPairings(ctx context.Context, tx pgx.Tx, userID int64) error {
	_, err := tx.Exec(ctx, `UPDATE e2e_pairings SET status = 'expired' WHERE user_id = $1 AND status = 'pending' AND expires_at <= $2`,
		userID, s.now())
	return err
}

// randomPairingCode erzeugt 6 zufällige Ziffern (Vertrag: "6 Ziffern, zufällig"), als Text mit
// führenden Nullen.
func randomPairingCode() (string, error) {
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	n := (uint32(buf[0])<<24 | uint32(buf[1])<<16 | uint32(buf[2])<<8 | uint32(buf[3])) % pairingCodeMaxDigits
	return fmt.Sprintf("%06d", n), nil
}

// pairingCodeHash bildet den Hash über Code + pairing_id (Vertrag Abschnitt 6: "SHA-256 über die 6
// Ziffern + pairing_id") — die pairing_id im Hash verhindert, dass ein Angreifer mit einer
// vorberechneten Tabelle über alle 10^6 Codes arbeitet, die über alle offenen Anfragen hinweg gilt;
// jede Anfrage hat ihre eigene Tabelle.
func pairingCodeHash(code string, pairingID []byte) []byte {
	h := sha256.New()
	h.Write([]byte(code))
	h.Write(pairingID)
	return h.Sum(nil)
}

// CreatePairing stellt eine Kopplungsanfrage (2b): Gerät deviceID (das Gerät der Sitzung, vom
// Aufrufer schon als "gehört zu userID" und "ist Gerät der Sitzung" geprüft) muss noch in KEINER
// Geräteliste stehen (sonst ErrDeviceAlreadyListed) — ein schon gekoppeltes Gerät braucht keine neue
// Kopplung. Höchstens 3 offene Anfragen je Konto (ältere, abgelaufene werden vorher aufgeräumt).
func (s *Service) CreatePairing(ctx context.Context, userID int64, deviceID, pairingKey []byte) (pairingID []byte, code string, expiresAt time.Time, err error) {
	if len(pairingKey) != PairingKeyLen {
		return nil, "", time.Time{}, ErrInput{"pairing_key", "pairing_key muss 32 Byte lang sein (X25519 öffentlich)."}
	}

	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := s.expireOldPairings(ctx, tx, userID); err != nil {
		return nil, "", time.Time{}, err
	}

	// Steht deviceID schon in der aktuellen Geräteliste? Dann ist es längst gekoppelt.
	var listed bool
	// list ist bytea (die kanonischen Bytes wörtlich, s1-Vertrag), kein direkter bytea→jsonb-Cast
	// möglich — erst convert_from (UTF-8, dieselbe Kodierung, in der der Client sie geschrieben hat).
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM e2e_device_lists dl, jsonb_array_elements(convert_from(dl.list, 'UTF8')::jsonb->'devices') dev
			WHERE dl.user_id = $1 AND dev->>'device_id' = $2
		)`, userID, base64.RawURLEncoding.EncodeToString(deviceID)).Scan(&listed)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	if listed {
		return nil, "", time.Time{}, ErrDeviceAlreadyListed
	}

	var openCount int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM e2e_pairings WHERE user_id = $1 AND status = 'pending'`, userID).Scan(&openCount); err != nil {
		return nil, "", time.Time{}, err
	}
	if openCount >= MaxOpenPairings {
		return nil, "", time.Time{}, ErrTooManyPairings
	}

	pairingID = make([]byte, pairingIDLen)
	if _, err := rand.Read(pairingID); err != nil {
		return nil, "", time.Time{}, err
	}
	code, err = randomPairingCode()
	if err != nil {
		return nil, "", time.Time{}, err
	}
	now := s.now()
	expiresAt = now.Add(PairingCodeTTL)
	codeHash := pairingCodeHash(code, pairingID)

	if _, err := tx.Exec(ctx, `
		INSERT INTO e2e_pairings (pairing_id, user_id, device_id, code_hash, pairing_key, status, created_at, expires_at)
		VALUES ($1,$2,$3,$4,$5,'pending',$6,$7)`,
		pairingID, userID, deviceID, codeHash, pairingKey, now, expiresAt); err != nil {
		return nil, "", time.Time{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, "", time.Time{}, err
	}
	return pairingID, code, expiresAt, nil
}

// LookupPairing schlägt einen Code nach (2c): nur innerhalb desselben Kontos (userID), nur
// "pending" und nicht abgelaufen. Falscher Code oder fremdes Konto: ErrPairingNotFound (bewusst
// derselbe Fehler für beide Fälle — ein 404 verrät nicht, ob überhaupt eine offene Anfrage für dieses
// Konto existiert). Der Rateschutz ("höchstens 5 Fehlversuche je Konto in 10 Minuten") ist Sache des
// Aufrufers (httpapi, vorhandene Drosselung, Vertrag Abschnitt 2c/6: "vorhandene Drosselung
// wiederverwenden").
func (s *Service) LookupPairing(ctx context.Context, userID int64, code string) (Pairing, error) {
	rows, err := s.db.Pool.Query(ctx, `
		SELECT p.pairing_id, p.device_id, p.code_hash, p.pairing_key, p.created_at, p.expires_at, d.device_key, d.display_name
		FROM e2e_pairings p JOIN e2e_devices d ON d.device_id = p.device_id
		WHERE p.user_id = $1 AND p.status = 'pending' AND p.expires_at > $2`, userID, s.now())
	if err != nil {
		return Pairing{}, err
	}
	defer rows.Close()

	for rows.Next() {
		var p Pairing
		var codeHash []byte
		if err := rows.Scan(&p.PairingID, &p.DeviceID, &codeHash, &p.PairingKey, &p.CreatedAt, &p.ExpiresAt, &p.DeviceKey, &p.DisplayName); err != nil {
			return Pairing{}, err
		}
		if bytesEqual(codeHash, pairingCodeHash(normalizePairingCode(code), p.PairingID)) {
			p.UserID = userID
			p.Status = "pending"
			rows.Close()
			return p, nil
		}
	}
	if err := rows.Err(); err != nil {
		return Pairing{}, err
	}
	return Pairing{}, ErrPairingNotFound
}

// normalizePairingCode entfernt Leerzeichen (Vertrag 2c: "Leerzeichen egal").
func normalizePairingCode(code string) string {
	out := make([]byte, 0, len(code))
	for i := 0; i < len(code); i++ {
		if code[i] != ' ' {
			out = append(out, code[i])
		}
	}
	return string(out)
}

// CompletePairingInput sind die Eingaben von 2d.
type CompletePairingInput struct {
	DeviceList       PutDeviceListInput
	SealedAccountKey []byte
}

// CompletePairing schließt eine Kopplung ab (2d), auf A: In EINER Transaktion die neue Geräteliste
// schreiben (dieselben Prüfungen wie Endpunkt 5, über writeDeviceListTx; die neue Liste MUSS Ns
// device_id enthalten, sonst ErrUnknownDevice wäre falsch — hier eigens geprüft, da
// writeDeviceListTx das nicht wissen kann) und das Siegel an der Anfrage ablegen, Status auf
// "completed". pairingID identifiziert die Anfrage (aus dem Pfad), userID ist das Konto der
// aufrufenden Sitzung (A) — muss zur gespeicherten Anfrage passen (sonst ErrPairingNotFound, kein
// Orakel für fremde pairing_ids).
func (s *Service) CompletePairing(ctx context.Context, userID int64, userIDStr string, pairingID []byte, in CompletePairingInput) (deviceID []byte, err error) {
	if len(in.SealedAccountKey) == 0 {
		return nil, ErrInput{"sealed_account_key", "sealed_account_key fehlt."}
	}

	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status string
	var expiresAt time.Time
	var nDeviceID []byte
	err = tx.QueryRow(ctx, `SELECT status, expires_at, device_id FROM e2e_pairings WHERE pairing_id = $1 AND user_id = $2 FOR UPDATE`,
		pairingID, userID).Scan(&status, &expiresAt, &nDeviceID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, ErrPairingNotFound
	case err != nil:
		return nil, err
	}
	if status != "pending" || !expiresAt.After(s.now()) {
		return nil, ErrPairingClosed
	}

	parsed, err := s.writeDeviceListTx(ctx, tx, userID, userIDStr, in.DeviceList)
	if err != nil {
		return nil, err
	}

	// Die neue Liste muss N (das koppelnde Gerät) enthalten — sonst bekäme N nie das Chiffrat sehen
	// können, aber stünde auch nicht in der Liste, die alle anderen prüfen (Vertrag 2d: "die neue
	// Liste muss N enthalten").
	nIDStr := encodeB64URL(nDeviceID)
	found := false
	for _, dv := range parsed.Devices {
		if dv.DeviceID == nIDStr {
			found = true
			break
		}
	}
	if !found {
		return nil, ErrInput{"device_list", "Die neue Liste muss das koppelnde Gerät (N) enthalten."}
	}

	if _, err := tx.Exec(ctx, `UPDATE e2e_pairings SET sealed = $1, status = 'completed' WHERE pairing_id = $2`,
		in.SealedAccountKey, pairingID); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return nDeviceID, nil
}

// FetchPairing holt den Status (und beim ersten Mal das Siegel) einer Kopplungsanfrage ab (2e), nur
// durch Ns eigene Sitzung (deviceID muss das Gerät der Anfrage sein). Nach dem ersten Abruf mit
// status=completed löscht der Server sealed (einmalige Zustellung, Vertrag 2e).
func (s *Service) FetchPairing(ctx context.Context, deviceID, pairingID []byte) (Pairing, error) {
	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		return Pairing{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var p Pairing
	err = tx.QueryRow(ctx, `SELECT pairing_id, device_id, status, sealed, created_at, expires_at FROM e2e_pairings
		WHERE pairing_id = $1 FOR UPDATE`, pairingID).
		Scan(&p.PairingID, &p.DeviceID, &p.Status, &p.Sealed, &p.CreatedAt, &p.ExpiresAt)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Pairing{}, ErrPairingNotFound
	case err != nil:
		return Pairing{}, err
	}
	if !bytesEqual(p.DeviceID, deviceID) {
		return Pairing{}, ErrPairingNotFound
	}
	if p.Status == "pending" && !p.ExpiresAt.After(s.now()) {
		if _, err := tx.Exec(ctx, `UPDATE e2e_pairings SET status = 'expired' WHERE pairing_id = $1`, pairingID); err != nil {
			return Pairing{}, err
		}
		p.Status = "expired"
	}
	if p.Status == "completed" && p.Sealed != nil {
		// Einmalige Zustellung: nach DIESEM Abruf löschen.
		if _, err := tx.Exec(ctx, `UPDATE e2e_pairings SET sealed = NULL WHERE pairing_id = $1`, pairingID); err != nil {
			return Pairing{}, err
		}
	} else if p.Status != "completed" {
		p.Sealed = nil
	}
	if err := tx.Commit(ctx); err != nil {
		return Pairing{}, err
	}
	return p, nil
}

func encodeB64URL(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
