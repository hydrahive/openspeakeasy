// Gerät entfernen (Widerruf), M2 Scheibe 6, Vertrag docs/entwicklung/m2-s6-vertrag.md, Abschnitt 2f.
package e2e

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// RevokeDeviceInput sind die Eingaben von Endpunkt 2f.
type RevokeDeviceInput struct {
	DeviceList PutDeviceListInput // die neue Liste, OHNE das entfernte Gerät
}

// RevokeDevice widerruft ein Gerät (2f): in EINER Transaktion `revoked_at` setzen, die Bindung an
// eine Sitzung lösen, offene KeyPackages löschen und die neue (gekürzte) Geräteliste schreiben
// (dieselben Prüfungen wie Endpunkt 5, über writeDeviceListTx — die hier ohnehin verlangen, dass
// deviceID NICHT mehr registriert/nicht widerrufen in der neuen Liste auftaucht, weil writeDeviceListTx
// nur nicht widerrufene Geräte als "bekannt" zählt und wir revoked_at VOR dem Schreiben setzen).
// actingUserID ist das Konto der aufrufenden Sitzung; deviceID muss zu diesem Konto gehören (sonst
// ErrDeviceNotFound) — "praktisch: jedes gekoppelte Gerät kann jedes Gerät des eigenen Kontos
// entfernen, auch sich selbst" (Vertrag 2f).
func (s *Service) RevokeDevice(ctx context.Context, actingUserID int64, actingUserIDStr string, deviceID []byte, in RevokeDeviceInput) error {
	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var ownerID int64
	var revokedAt *string // nur zur Existenzprüfung, Inhalt uninteressant
	var sessionID *int64
	err = tx.QueryRow(ctx, `SELECT user_id, revoked_at::text, session_id FROM e2e_devices WHERE device_id = $1 FOR UPDATE`, deviceID).
		Scan(&ownerID, &revokedAt, &sessionID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrDeviceNotFound
	case err != nil:
		return err
	}
	if ownerID != actingUserID {
		return ErrDeviceNotFound
	}
	if revokedAt != nil {
		return nil // schon widerrufen: idempotent, nichts mehr zu tun.
	}

	if _, err := tx.Exec(ctx, `UPDATE e2e_devices SET revoked_at = $1, session_id = NULL WHERE device_id = $2`, s.now(), deviceID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM e2e_key_packages WHERE device_id = $1`, deviceID); err != nil {
		return err
	}
	// Verlaufssicherung (M2 S5, Vertrag Abschnitt 10a): Ein widerrufenes/gestohlenes Gerät hat den
	// Sicherungsschlüssel lokal; der Server beendet darum auch seine Sitzung(en), damit es keine
	// Sicherungsdatensätze mehr abholen kann. Der Sicherungsschlüssel selbst wird NICHT gewechselt
	// (ehrliche Grenze, Abschnitt 10a).
	if sessionID != nil {
		if _, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL`, *sessionID); err != nil {
			return err
		}
	}

	if _, err := s.writeDeviceListTx(ctx, tx, actingUserID, actingUserIDStr, in.DeviceList); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// ResetAccount setzt das Konto zurück (Vertrag Abschnitt 7, "Kein gekoppeltes Gerät mehr"): widerruft
// ALLE Geräte (revoked_at, Sitzungsbindung lösen), löscht Kontoschlüssel UND Geräteliste. Der
// Passwortbestätigung ist Sache des Aufrufers (httpapi, accounts.VerifyPassword — dasselbe Muster
// wie bei Passwort ändern); diese Methode nimmt nur noch die Wirkung vor, in EINER Transaktion.
func (s *Service) ResetAccount(ctx context.Context, userID int64) error {
	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	now := s.now()
	if _, err := tx.Exec(ctx, `UPDATE e2e_devices SET revoked_at = $1, session_id = NULL WHERE user_id = $2 AND revoked_at IS NULL`, now, userID); err != nil {
		return err
	}
	// Offene KeyPackages aller (jetzt widerrufenen) Geräte dieses Kontos: ohne Nutzen, da niemand
	// mehr diese Geräte abholen soll.
	if _, err := tx.Exec(ctx, `DELETE FROM e2e_key_packages WHERE device_id IN (SELECT device_id FROM e2e_devices WHERE user_id = $1)`, userID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM e2e_device_lists WHERE user_id = $1`, userID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM e2e_account_keys WHERE user_id = $1`, userID); err != nil {
		return err
	}
	// Offene Kopplungsanfragen dieses Kontos sind nach dem Reset bedeutungslos (ihr pairing_key hat
	// keinen gültigen Kontoschlüssel mehr, auf den er zeigen könnte).
	if _, err := tx.Exec(ctx, `UPDATE e2e_pairings SET status = 'expired' WHERE user_id = $1 AND status = 'pending'`, userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
