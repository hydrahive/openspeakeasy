// KeyPackages: Hochladen (Endpunkt 2) und Abholen/Claim (Endpunkt 3). M2 Scheibe 1, Vertrag
// docs/entwicklung/m2-s1-vertrag.md, Teil B.
package e2e

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"openspeakeasy/internal/db"
)

// Grenzen laut Vertrag (Endpunkt 2, 3).
const (
	MaxKeyPackageBytes      = 4096 // je Paket höchstens 4 KiB
	MaxUnclaimedKeyPackages = 100  // höchstens 100 nicht abgeholte Pakete je Gerät
	RequiredCipherSuite     = cipherSuite0001
)

// Fehler für Endpunkt 2/3.
var (
	ErrNotYourDevice       = errors.New("nicht das eigene Gerät oder nicht das Gerät der Sitzung")
	ErrWrongCiphersuite    = errors.New("cipher_suite ist nicht 0x0001")
	ErrKeyMismatch         = errors.New("signature_key ist nicht gleich device_key")
	ErrDuplicateKeyPackage = errors.New("ref gibt es schon")
	ErrTooManyKeyPackages  = errors.New("mehr als 100 nicht abgeholte Pakete")
	ErrSelfClaim           = errors.New("das eigene Konto kann nicht beansprucht werden")
)

// ErrInvalidKeyPackage meldet, dass sich ein Eintrag von key_packages nicht als MLSMessage mit
// wire_format mls_key_package lesen lässt (400 invalid_key_package, field = Index).
type ErrInvalidKeyPackage struct{ Index int }

func (e ErrInvalidKeyPackage) Error() string { return "KeyPackage an Index nicht lesbar" }

// UploadKeyPackagesInput sind die Eingaben von Endpunkt 2.
type UploadKeyPackagesInput struct {
	KeyPackages [][]byte // TLS-kodierte MLSMessage(wire_format=mls_key_package), je Eintrag <= 4 KiB
	LastResort  []byte   // optional, eines davon ist last_resort (nil = keines)
}

// UploadResult ist die Antwort von Endpunkt 2.
type UploadResult struct{ Stored, Available int }

// deviceRow liest ein Gerät (für die Rechteprüfung "eigenes Gerät und das Gerät der Sitzung").
func (s *Service) deviceRow(ctx context.Context, q querier, deviceID []byte) (Device, bool, error) {
	var d Device
	err := q.QueryRow(ctx, `SELECT device_id, user_id, device_key, display_name, created_at, revoked_at
		FROM e2e_devices WHERE device_id = $1`, deviceID).
		Scan(&d.DeviceID, &d.UserID, &d.DeviceKey, &d.DisplayName, &d.CreatedAt, &d.RevokedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Device{}, false, nil
		}
		return Device{}, false, err
	}
	return d, true, nil
}

// querier ist die kleine Schnittstelle, die sowohl *pgxpool.Pool als auch pgx.Tx erfüllen (für
// deviceRow, das in beiden Kontexten gebraucht wird).
type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// UploadKeyPackages prüft Form und Bindung jedes KeyPackage (Vertrag Punkt 2, keine MLS-Logik) und
// speichert sie. deviceID ist das Gerät aus dem Pfad, sessionDeviceID das Gerät der Sitzung
// (Aufrufer prüft Gleichheit schon über das Vorhandensein, hier zusätzlich als Bindung).
func (s *Service) UploadKeyPackages(ctx context.Context, deviceID []byte, sessionDeviceID []byte, in UploadKeyPackagesInput) (UploadResult, error) {
	if !bytesEqual(deviceID, sessionDeviceID) {
		return UploadResult{}, ErrNotYourDevice
	}

	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		return UploadResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	dev, ok, err := s.deviceRow(ctx, tx, deviceID)
	if err != nil {
		return UploadResult{}, err
	}
	if !ok || dev.RevokedAt != nil {
		return UploadResult{}, ErrNotYourDevice
	}

	// Form und Bindung jedes Pakets prüfen, bevor irgendetwas geschrieben wird.
	type parsed struct {
		raw []byte
		ref []byte
	}
	all := make([]parsed, 0, len(in.KeyPackages))
	for i, raw := range in.KeyPackages {
		if len(raw) > MaxKeyPackageBytes {
			return UploadResult{}, ErrInvalidKeyPackage{Index: i}
		}
		pk, err := ParseKeyPackage(raw)
		if err != nil {
			return UploadResult{}, ErrInvalidKeyPackage{Index: i}
		}
		if pk.CipherSuite != RequiredCipherSuite {
			return UploadResult{}, ErrWrongCiphersuite
		}
		if !bytesEqual(pk.SignatureKey, dev.DeviceKey) {
			return UploadResult{}, ErrKeyMismatch
		}
		all = append(all, parsed{raw: raw, ref: pk.Ref})
	}
	var lastResortRef []byte
	if in.LastResort != nil {
		if len(in.LastResort) > MaxKeyPackageBytes {
			return UploadResult{}, ErrInvalidKeyPackage{Index: -1}
		}
		pk, err := ParseKeyPackage(in.LastResort)
		if err != nil {
			return UploadResult{}, ErrInvalidKeyPackage{Index: -1}
		}
		if pk.CipherSuite != RequiredCipherSuite {
			return UploadResult{}, ErrWrongCiphersuite
		}
		if !bytesEqual(pk.SignatureKey, dev.DeviceKey) {
			return UploadResult{}, ErrKeyMismatch
		}
		lastResortRef = pk.Ref
	}

	// Ein neues last_resort ersetzt das alte (Vertrag): erst löschen, dann neu einfügen.
	if lastResortRef != nil {
		if _, err := tx.Exec(ctx, `DELETE FROM e2e_key_packages WHERE device_id = $1 AND last_resort`, deviceID); err != nil {
			return UploadResult{}, err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO e2e_key_packages (device_id, ref, key_package, last_resort) VALUES ($1,$2,$3,true)`,
			deviceID, lastResortRef, in.LastResort); err != nil {
			if db.IsUniqueViolation(err) {
				return UploadResult{}, ErrDuplicateKeyPackage
			}
			return UploadResult{}, err
		}
	}

	// Grenze: höchstens 100 nicht abgeholte NORMALE Pakete je Gerät (last_resort zählt gesondert,
	// davon gibt es ohnehin höchstens eines, Unique-Index e2e_key_packages_last_resort_key).
	var unclaimed int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM e2e_key_packages WHERE device_id = $1 AND claimed_at IS NULL AND NOT last_resort`, deviceID).Scan(&unclaimed); err != nil {
		return UploadResult{}, err
	}
	if unclaimed+len(all) > MaxUnclaimedKeyPackages {
		return UploadResult{}, ErrTooManyKeyPackages
	}

	for _, p := range all {
		if _, err := tx.Exec(ctx, `INSERT INTO e2e_key_packages (device_id, ref, key_package, last_resort) VALUES ($1,$2,$3,false)`,
			deviceID, p.ref, p.raw); err != nil {
			if db.IsUniqueViolation(err) {
				return UploadResult{}, ErrDuplicateKeyPackage
			}
			return UploadResult{}, err
		}
	}

	var available int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM e2e_key_packages WHERE device_id = $1 AND claimed_at IS NULL AND NOT last_resort`, deviceID).Scan(&available); err != nil {
		return UploadResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return UploadResult{}, err
	}
	return UploadResult{Stored: len(all), Available: available}, nil
}

// ClaimedKeyPackage ist ein abgeholtes Paket (Teil der Antwort von Endpunkt 3).
type ClaimedKeyPackage struct {
	DeviceID   []byte
	KeyPackage []byte
	LastResort bool
}

// ClaimLowWatermark ist die Schwelle aus dem Vertrag: "sobald weniger als 10 normale Pakete übrig
// sind" meldet der Server e2e.key_packages_low.
const ClaimLowWatermark = 10

// ClaimResult ist die Antwort von Endpunkt 3 plus die Geräte, deren Vorrat jetzt unter das
// Low-Watermark gefallen ist (für die WS-Benachrichtigung, die httpapi übernimmt).
type ClaimResult struct {
	DeviceListVersion int64
	KeyPackages       []ClaimedKeyPackage
	Missing           [][]byte // device_id ohne Paket
	NowLow            []LowDevice
}

// LowDevice benennt ein Gerät, dessen normaler Vorrat jetzt unter ClaimLowWatermark liegt.
type LowDevice struct {
	DeviceID  []byte
	SessionID *int64 // nil, wenn gerade keine Sitzung an das Gerät gebunden ist
}

// ClaimKeyPackages holt für jedes Gerät der aktuellen Geräteliste von targetUserID ein KeyPackage
// (Endpunkt 3). "Genau einmal": je Gerät eine Transaktion mit FOR UPDATE SKIP LOCKED auf das älteste
// freie normale Paket; bleibt keines, kommt (falls vorhanden) das last_resort-Paket, das NICHT als
// abgeholt markiert wird (bleibt liegen, Vertrag + RFC 9420 §16.8). Fehlt auch das: device_id in
// Missing, kein Fehler.
//
// onlyDeviceIDs ist das gezielte Abholen (M2 S6, Vertrag Abschnitt 2g): nil/leer = alle aktiven
// Geräte (wie bisher); sonst NUR diese Geräte — unbekannte oder widerrufene device_ids landen in
// Missing statt eines Fehlers (Vertrag: "unbekannte/widerrufene stehen in missing").
func (s *Service) ClaimKeyPackages(ctx context.Context, targetUserID int64, onlyDeviceIDs [][]byte) (ClaimResult, error) {
	var version int64
	if err := s.db.Pool.QueryRow(ctx, `SELECT version FROM e2e_device_lists WHERE user_id = $1`, targetUserID).Scan(&version); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ClaimResult{}, ErrNoDeviceList
		}
		return ClaimResult{}, err
	}

	rows, err := s.db.Pool.Query(ctx, `SELECT device_id FROM e2e_devices WHERE user_id = $1 AND revoked_at IS NULL`, targetUserID)
	if err != nil {
		return ClaimResult{}, err
	}
	activeDevices := map[string]bool{}
	var deviceIDs [][]byte
	for rows.Next() {
		var id []byte
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return ClaimResult{}, err
		}
		activeDevices[string(id)] = true
		deviceIDs = append(deviceIDs, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return ClaimResult{}, err
	}

	res := ClaimResult{DeviceListVersion: version}
	if onlyDeviceIDs != nil {
		// Gezieltes Abholen: nur die angefragten, unbekannte/widerrufene direkt in Missing.
		deviceIDs = nil
		for _, id := range onlyDeviceIDs {
			if activeDevices[string(id)] {
				deviceIDs = append(deviceIDs, id)
			} else {
				res.Missing = append(res.Missing, id)
			}
		}
	}

	for _, devID := range deviceIDs {
		cp, low, err := s.claimOneDevice(ctx, devID)
		if err != nil {
			return ClaimResult{}, err
		}
		if cp == nil {
			res.Missing = append(res.Missing, devID)
			continue
		}
		res.KeyPackages = append(res.KeyPackages, *cp)
		if low {
			res.NowLow = append(res.NowLow, LowDevice{DeviceID: devID})
		}
	}
	return res, nil
}

// claimOneDevice holt genau ein Paket für ein Gerät, in eigener Transaktion (Vertrag: "In einer
// Transaktion je Gerät"). low=true, wenn danach weniger als ClaimLowWatermark normale Pakete übrig
// sind (nur relevant, wenn ein normales Paket abgeholt wurde).
func (s *Service) claimOneDevice(ctx context.Context, deviceID []byte) (*ClaimedKeyPackage, bool, error) {
	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var id int64
	var keyPackage []byte
	err = tx.QueryRow(ctx, `
		SELECT id, key_package FROM e2e_key_packages
		WHERE device_id = $1 AND claimed_at IS NULL AND NOT last_resort
		ORDER BY id ASC LIMIT 1 FOR UPDATE SKIP LOCKED`, deviceID).Scan(&id, &keyPackage)
	switch {
	case err == nil:
		if _, err := tx.Exec(ctx, `UPDATE e2e_key_packages SET claimed_at = now(), claimed_by_device = NULL WHERE id = $1`, id); err != nil {
			return nil, false, err
		}
		var remaining int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM e2e_key_packages WHERE device_id = $1 AND claimed_at IS NULL AND NOT last_resort`, deviceID).Scan(&remaining); err != nil {
			return nil, false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, false, err
		}
		return &ClaimedKeyPackage{DeviceID: deviceID, KeyPackage: keyPackage, LastResort: false}, remaining < ClaimLowWatermark, nil
	case errors.Is(err, pgx.ErrNoRows):
		// Leerer Vorrat: last_resort nehmen, OHNE es als abgeholt zu markieren (bleibt liegen).
		var lrKeyPackage []byte
		err2 := tx.QueryRow(ctx, `SELECT key_package FROM e2e_key_packages WHERE device_id = $1 AND last_resort`, deviceID).Scan(&lrKeyPackage)
		if errors.Is(err2, pgx.ErrNoRows) {
			if err := tx.Commit(ctx); err != nil {
				return nil, false, err
			}
			return nil, false, nil // missing
		}
		if err2 != nil {
			return nil, false, err2
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, false, err
		}
		return &ClaimedKeyPackage{DeviceID: deviceID, KeyPackage: lrKeyPackage, LastResort: true}, false, nil
	default:
		return nil, false, err
	}
}

// RequireDeviceForSession prüft, dass die Sitzung ein registriertes Gerät hat (Endpunkt 3: "Sitzung
// mit registriertem Gerät"); liefert ErrDeviceRequired, wenn nicht (derselbe Fehlercode wie Endpunkt 5).
func (s *Service) RequireDeviceForSession(ctx context.Context, sessionID int64) (Device, error) {
	dev, ok, err := s.DeviceForSession(ctx, sessionID)
	if err != nil {
		return Device{}, err
	}
	if !ok {
		return Device{}, ErrDeviceRequired
	}
	return dev, nil
}
