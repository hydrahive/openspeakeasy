// Package e2e verwaltet Geräte, Kontoschlüssel und die signierte Geräteliste für Ende-zu-Ende-
// Verschlüsselung (M2 Scheibe 1, Vertrag docs/entwicklung/m2-s1-vertrag.md, ADR 0016).
//
// Dieses Paket enthält bewusst KEINE MLS-Logik: Es speichert und bindet nur Geräte- und
// Kontoschlüssel (Ed25519) und prüft die Signatur der Geräteliste. KeyPackages (Endpunkte 2/3,
// TLS-Parser) und die WebSocket-Ereignisse kommen in Teil B.
package e2e

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"openspeakeasy/internal/db"
)

// Grenzen laut Vertrag.
const (
	MaxDevicesPerAccount = 20
	MaxDisplayNameRunes  = 64
	DeviceIDLen          = 16 // Byte
	Ed25519KeyLen        = 32 // Byte
	SignatureLen         = 64 // Byte
)

// SignContext ist der Kontext-Präfix der Signatur über die Geräteliste (wörtlich aus dem Vertrag,
// inklusive des abschließenden Null-Byts): Ed25519(account_key_privat, SignContext || kanonische_bytes).
const SignContext = "openspeakeasy device list v1\x00"

// ListType ist der Pflichtwert des Felds "type" in den kanonischen Bytes der Geräteliste.
const ListType = "openspeakeasy.device_list.v1"

// Fehler, die der Aufrufer (httpapi) unterscheiden muss. Jeder hat einen stabilen Code für die
// HTTP-Antwort (siehe httpapi/e2e.go).
var (
	ErrDeviceExists       = errors.New("device_id gibt es schon")
	ErrAccountKeyMismatch = errors.New("account_key weicht vom gespeicherten ab")
	ErrSessionHasDevice   = errors.New("die Sitzung hat schon ein anderes Gerät")
	ErrTooManyDevices     = errors.New("mehr als 20 aktive Geräte")
	ErrUserNotFound       = errors.New("Konto nicht gefunden")
	ErrNoDeviceList       = errors.New("noch keine Geräteliste")
	ErrBadSignature       = errors.New("Signatur ungültig")
	ErrVersionConflict    = errors.New("version ist nicht gespeicherte + 1")
	ErrUnknownDevice      = errors.New("Gerät ist für dieses Konto nicht registriert oder widerrufen")
	ErrUserMismatch       = errors.New("user_id in den Bytes ist nicht das Konto der Sitzung")
	ErrDeviceRequired     = errors.New("die Sitzung hat kein registriertes Gerät")
)

// ErrInput beschreibt eine unzulässige Eingabe (Feld und Grund, 400 invalid_input).
type ErrInput struct{ Field, Msg string }

func (e ErrInput) Error() string { return e.Msg }

// ErrVersionConflictWith trägt die aktuell gespeicherte Version (für die Antwort an den Client).
type ErrVersionConflictWith struct{ Current int64 }

func (e ErrVersionConflictWith) Error() string { return ErrVersionConflict.Error() }
func (e ErrVersionConflictWith) Unwrap() error { return ErrVersionConflict }

// Service ist die Schnittstelle zu Geräten, Kontoschlüsseln und Gerätelisten.
type Service struct {
	db    *db.DB
	clock func() time.Time
}

// New erzeugt den Dienst.
func New(d *db.DB) *Service {
	return &Service{db: d, clock: time.Now}
}

func (s *Service) now() time.Time { return s.clock() }

// SetClock ersetzt die Uhr (für Tests der Kopplungs-Frist, Vertrag M2 S6 Abschnitt 2b: "gültig 10
// Minuten" — ohne das ließe sich das Ablaufen nur mit einem echten 10-Minuten-Schlaf testen).
func (s *Service) SetClock(f func() time.Time) { s.clock = f }

// Device ist ein registriertes Gerät.
type Device struct {
	DeviceID    []byte
	UserID      int64
	DeviceKey   []byte
	DisplayName string
	CreatedAt   time.Time
	RevokedAt   *time.Time
}

// RegisterDeviceInput sind die Eingaben von Endpunkt 1.
type RegisterDeviceInput struct {
	DeviceID    []byte // 16 Byte
	DeviceKey   []byte // 32 Byte Ed25519 öffentlich
	DisplayName string
	AccountKey  []byte // optional, 32 Byte; nur beim allerersten Gerät des Kontos
}

// RegisterDevice registriert ein Gerät für das Konto userID und bindet es an sessionID (Zuordnung
// Sitzung→Gerät). Ist noch kein Kontoschlüssel gesetzt und AccountKey mitgegeben, wird er jetzt
// gesetzt; ist schon einer gesetzt, muss ein mitgegebener gleich sein (Wechsel geht in S1 nicht).
// accountKeySet meldet, ob das Konto NACH dieser Registrierung einen Kontoschlüssel hat (Vertrag M2
// S6 Abschnitt 2a: "Neu: Die Antwort enthält account_key_set") — ein weiteres Gerät ohne eigenen
// AccountKey bei einem Konto MIT Kontoschlüssel ist dabei ausdrücklich erlaubt (es braucht erst die
// Kopplung, Abschnitt 1/2b–2e, um den Kontoschlüssel zu bekommen).
func (s *Service) RegisterDevice(ctx context.Context, userID, sessionID int64, in RegisterDeviceInput) (createdAt time.Time, accountKeySet bool, err error) {
	if len(in.DeviceID) != DeviceIDLen {
		return time.Time{}, false, ErrInput{"device_id", "device_id muss 16 Byte lang sein."}
	}
	if len(in.DeviceKey) != Ed25519KeyLen {
		return time.Time{}, false, ErrInput{"device_key", "device_key muss 32 Byte lang sein (Ed25519 öffentlich)."}
	}
	if len([]rune(in.DisplayName)) == 0 || len([]rune(in.DisplayName)) > MaxDisplayNameRunes {
		return time.Time{}, false, ErrInput{"display_name", "display_name muss 1 bis 64 Zeichen lang sein."}
	}
	if in.AccountKey != nil && len(in.AccountKey) != Ed25519KeyLen {
		return time.Time{}, false, ErrInput{"account_key", "account_key muss 32 Byte lang sein (Ed25519 öffentlich)."}
	}

	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		return time.Time{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Kontoschlüssel: lesen (mit Zeilensperre, damit zwei gleichzeitige erste Registrierungen sich
	// nicht gegenseitig überholen) und ggf. setzen/prüfen.
	var existingAccountKey []byte
	hasAccountKey := false
	err = tx.QueryRow(ctx, `SELECT account_key FROM e2e_account_keys WHERE user_id = $1 FOR UPDATE`, userID).Scan(&existingAccountKey)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if len(in.AccountKey) == Ed25519KeyLen {
			if _, err := tx.Exec(ctx, `INSERT INTO e2e_account_keys (user_id, account_key) VALUES ($1, $2)`, userID, in.AccountKey); err != nil {
				return time.Time{}, false, err
			}
			hasAccountKey = true
		}
		// Ohne AccountKey und ohne vorhandenen Kontoschlüssel: in S1 zulässig (z. B. weiteres Gerät,
		// bevor die erste Geräteliste geschrieben wurde); der Vertrag verlangt den Kontoschlüssel nur
		// "beim allerersten Gerät", erzwingt ihn aber nicht serverseitig an dieser Stelle.
	case err != nil:
		return time.Time{}, false, err
	default:
		if len(in.AccountKey) == Ed25519KeyLen && !bytesEqual(in.AccountKey, existingAccountKey) {
			return time.Time{}, false, ErrAccountKeyMismatch
		}
		hasAccountKey = true
	}

	// Sitzung hat schon ein Gerät?
	var sessionDeviceCount int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM e2e_devices WHERE session_id = $1`, sessionID).Scan(&sessionDeviceCount); err != nil {
		return time.Time{}, false, err
	}
	if sessionDeviceCount > 0 {
		return time.Time{}, false, ErrSessionHasDevice
	}

	// device_id schon vergeben?
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM e2e_devices WHERE device_id = $1)`, in.DeviceID).Scan(&exists); err != nil {
		return time.Time{}, false, err
	}
	if exists {
		return time.Time{}, false, ErrDeviceExists
	}

	// Zahl aktiver Geräte (Grenze 20).
	var activeCount int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM e2e_devices WHERE user_id = $1 AND revoked_at IS NULL`, userID).Scan(&activeCount); err != nil {
		return time.Time{}, false, err
	}
	if activeCount >= MaxDevicesPerAccount {
		return time.Time{}, false, ErrTooManyDevices
	}

	now := s.now()
	if _, err := tx.Exec(ctx,
		`INSERT INTO e2e_devices (device_id, user_id, session_id, device_key, display_name, created_at) VALUES ($1,$2,$3,$4,$5,$6)`,
		in.DeviceID, userID, sessionID, in.DeviceKey, in.DisplayName, now); err != nil {
		if db.IsUniqueViolation(err) {
			return time.Time{}, false, ErrDeviceExists
		}
		return time.Time{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return time.Time{}, false, err
	}
	return now, hasAccountKey, nil
}

// DeviceForSession liefert das Gerät, das an diese Sitzung gebunden ist (für "Sitzung mit
// registriertem Gerät"); ok=false, wenn keines gebunden ist.
func (s *Service) DeviceForSession(ctx context.Context, sessionID int64) (Device, bool, error) {
	var d Device
	err := s.db.Pool.QueryRow(ctx, `SELECT device_id, user_id, device_key, display_name, created_at, revoked_at
		FROM e2e_devices WHERE session_id = $1`, sessionID).
		Scan(&d.DeviceID, &d.UserID, &d.DeviceKey, &d.DisplayName, &d.CreatedAt, &d.RevokedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Device{}, false, nil
		}
		return Device{}, false, err
	}
	return d, true, nil
}

// SessionIDForDevice liefert die Sitzung, die aktuell an ein Gerät gebunden ist (für
// e2e.key_packages_low: an die Sitzung, nicht das Gerät selbst, gesendet). ok=false, wenn gerade
// keine Sitzung gebunden ist (Gerät abgemeldet, nie online gewesen).
func (s *Service) SessionIDForDevice(ctx context.Context, deviceID []byte) (int64, bool, error) {
	var sessionID *int64
	err := s.db.Pool.QueryRow(ctx, `SELECT session_id FROM e2e_devices WHERE device_id = $1`, deviceID).Scan(&sessionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, false, nil
		}
		return 0, false, err
	}
	if sessionID == nil {
		return 0, false, nil
	}
	return *sessionID, true, nil
}

// DeviceListRecord ist die rohe, gespeicherte Form der Geräteliste (Endpunkt 4 liefert sie wörtlich).
type DeviceListRecord struct {
	UserID     string // "@name:server"
	AccountKey []byte
	Version    int64
	List       []byte // kanonische Bytes, wörtlich wie geschrieben
	Signature  []byte
	UpdatedAt  time.Time
}

// GetDeviceList liefert die gespeicherte Geräteliste eines Kontos (Endpunkt 4). Die Bytes kommen
// unverändert aus der Datenbank zurück (Vertrag: "Die Bytes werden wörtlich geliefert").
func (s *Service) GetDeviceList(ctx context.Context, userID int64, userIDStr string) (DeviceListRecord, error) {
	var rec DeviceListRecord
	var accountKey []byte
	err := s.db.Pool.QueryRow(ctx, `
		SELECT dl.version, dl.list, dl.signature, dl.updated_at, ak.account_key
		FROM e2e_device_lists dl
		JOIN e2e_account_keys ak ON ak.user_id = dl.user_id
		WHERE dl.user_id = $1`, userID).
		Scan(&rec.Version, &rec.List, &rec.Signature, &rec.UpdatedAt, &accountKey)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DeviceListRecord{}, ErrNoDeviceList
		}
		return DeviceListRecord{}, err
	}
	rec.UserID = userIDStr
	rec.AccountKey = accountKey
	return rec, nil
}

// canonicalDeviceList ist die Struktur, die der Server aus den vom Client gesendeten kanonischen
// Bytes herausliest, um user_id, version und devices zu prüfen (Vertrag Punkt 5: "Der Server parst
// sie nur, um user_id, version und devices zu prüfen"). Der Server bildet daraus NICHT erneut die
// kanonische Form — die vom Client gesendeten Bytes bleiben wörtlich erhalten und werden so (und nur
// so) signiert geprüft und gespeichert.
type canonicalDeviceList struct {
	AccountKey string                    `json:"account_key"`
	Devices    []canonicalDeviceListItem `json:"devices"`
	Type       string                    `json:"type"`
	UserID     string                    `json:"user_id"`
	Version    int64                     `json:"version"`
}

type canonicalDeviceListItem struct {
	AddedAt     string `json:"added_at"`
	DeviceID    string `json:"device_id"`
	DeviceKey   string `json:"device_key"`
	DisplayName string `json:"display_name"`
}

// PutDeviceListInput sind die Eingaben von Endpunkt 5.
type PutDeviceListInput struct {
	Version   int64
	List      []byte // kanonische Bytes, wörtlich wie vom Client gesendet
	Signature []byte // 64 Byte
}

// PutDeviceList schreibt eine neue Geräteliste (Endpunkt 5). userID/userIDStr sind Konto und
// Kennung der Sitzung ("user_id in den Bytes ist das Konto der Sitzung").
func (s *Service) PutDeviceList(ctx context.Context, userID int64, userIDStr string, in PutDeviceListInput) (int64, error) {
	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := s.writeDeviceListTx(ctx, tx, userID, userIDStr, in); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return in.Version, nil
}

// writeDeviceListTx prüft und schreibt eine neue Geräteliste INNERHALB einer laufenden Transaktion
// (dieselben Prüfungen wie der Vertrag für Endpunkt 5: Signatur mit dem Kontoschlüssel, type,
// user_id, version = gespeicherte + 1, jedes Gerät bekannt und nicht widerrufen). Von PutDeviceList
// (eigene Transaktion) UND CompletePairing (M2 S6, Abschnitt 2d: "in einer Transaktion" zusammen mit
// dem Siegel) genutzt — keine Kopie der Prüfungen, Vertrag docs/entwicklung/m2-s6-vertrag.md.
// Liefert die geparste Liste zurück (CompletePairing braucht sie, um zu prüfen, dass N darin steht).
func (s *Service) writeDeviceListTx(ctx context.Context, tx pgx.Tx, userID int64, userIDStr string, in PutDeviceListInput) (canonicalDeviceList, error) {
	if len(in.Signature) != SignatureLen {
		return canonicalDeviceList{}, ErrBadSignature
	}

	var accountKey []byte
	if err := tx.QueryRow(ctx, `SELECT account_key FROM e2e_account_keys WHERE user_id = $1`, userID).Scan(&accountKey); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// Ohne Kontoschlüssel kann keine Signatur gültig sein.
			return canonicalDeviceList{}, ErrBadSignature
		}
		return canonicalDeviceList{}, err
	}

	// Signatur über GENAU die vom Client gesendeten Bytes, mit dem Kontext-Präfix. Der Server bildet
	// die kanonische Form NICHT selbst nach.
	signed := append([]byte(SignContext), in.List...)
	if !ed25519.Verify(ed25519.PublicKey(accountKey), signed, in.Signature) {
		return canonicalDeviceList{}, ErrBadSignature
	}

	var parsed canonicalDeviceList
	if err := json.Unmarshal(in.List, &parsed); err != nil {
		return canonicalDeviceList{}, ErrInput{"list", "list ist kein gültiges JSON-Objekt."}
	}
	if parsed.Type != ListType {
		return canonicalDeviceList{}, ErrInput{"list", fmt.Sprintf("type muss %q sein.", ListType)}
	}
	if parsed.UserID != userIDStr {
		return canonicalDeviceList{}, ErrUserMismatch
	}
	if parsed.Version != in.Version {
		return canonicalDeviceList{}, ErrInput{"version", "version im JSON passt nicht zu version in den Bytes."}
	}

	// version muss genau gespeicherte + 1 sein (erste Liste: 1).
	var currentVersion int64
	err := tx.QueryRow(ctx, `SELECT version FROM e2e_device_lists WHERE user_id = $1 FOR UPDATE`, userID).Scan(&currentVersion)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		currentVersion = 0
	case err != nil:
		return canonicalDeviceList{}, err
	}
	if in.Version != currentVersion+1 {
		return canonicalDeviceList{}, ErrVersionConflictWith{Current: currentVersion}
	}

	// Jedes Gerät in der Liste muss für dieses Konto registriert und nicht widerrufen sein.
	rows, err := tx.Query(ctx, `SELECT device_id FROM e2e_devices WHERE user_id = $1 AND revoked_at IS NULL`, userID)
	if err != nil {
		return canonicalDeviceList{}, err
	}
	known := map[string]bool{}
	for rows.Next() {
		var id []byte
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return canonicalDeviceList{}, err
		}
		known[string(id)] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return canonicalDeviceList{}, err
	}
	for _, dv := range parsed.Devices {
		raw, derr := decodeB64URL(dv.DeviceID)
		if derr != nil || !known[string(raw)] {
			return canonicalDeviceList{}, ErrUnknownDevice
		}
	}

	now := s.now()
	if _, err := tx.Exec(ctx, `
		INSERT INTO e2e_device_lists (user_id, version, list, signature, updated_at) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (user_id) DO UPDATE SET version = EXCLUDED.version, list = EXCLUDED.list,
			signature = EXCLUDED.signature, updated_at = EXCLUDED.updated_at`,
		userID, in.Version, in.List, in.Signature, now); err != nil {
		return canonicalDeviceList{}, err
	}
	return parsed, nil
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// decodeB64URL dekodiert base64url ohne Auffüllung (RFC 4648 §5), wie alle Binärfelder laut Vertrag.
func decodeB64URL(s string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(s) }
