// Verlaufssicherung (M2 Scheibe 5, Vertrag docs/entwicklung/m2-s5-vertrag.md). Ein Sicherungsschlüssel
// je Konto, zwei Einpackungen (password/recovery) und verschlüsselte Sicherungsdatensätze je Nachricht,
// die ein Gerät entschlüsselt hat. Dieses Paket kennt nur die Bytes und die Datenbank — die Prüfung
// "darf der Handelnde diesen Raum lesen" macht der Aufrufer (httpapi, über rooms.Service.Get), VOR dem
// Aufruf einer Methode hier: e2e importiert rooms bewusst nicht (rooms importiert schon e2e, Zyklus).
package e2e

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Grenzen laut Vertrag Abschnitt 5/8.
const (
	MaxBackupCiphertextBytes = 32 * 1024
	MaxBackupBatchRecords    = 200
	// MinArgon2Memory/Time/Parallelism sind die Untergrenze für die KDF-Parameter einer
	// password-Einpackung (Vertrag Abschnitt 4a: "OWASP-Minimum m=19456, t=2, p=1"; der Server lehnt
	// Parameter darunter ab).
	MinArgon2Memory      = 19456
	MinArgon2Time        = 2
	MinArgon2Parallelism = 1
)

// Fehler, die der Aufrufer (httpapi) unterscheiden muss.
var (
	ErrBackupRecordNotFound = errors.New("Sicherungsdatensatz nicht gefunden")
	ErrBackupTargetDeleted  = errors.New("diese Nachricht wurde gelöscht")
	ErrBackupWrapNotFound   = errors.New("keine Einpackung dieser Art")
	ErrBackupWrapStale      = errors.New("Einpackung ist seit dem letzten Admin-Passwort-Reset veraltet")
	ErrBackupWrapExists     = errors.New("es gibt schon eine Einpackung für dieses Konto")
	ErrBackupWrapProtected  = errors.New("die password-Einpackung lässt sich nicht löschen")
)

// BackupRecord ist ein Sicherungsdatensatz (Vertrag Abschnitt 5a/5d). Ciphertext ist roh (iv ‖
// Chiffrat inkl. Tag), nicht base64url — das kodiert der Aufrufer (httpapi) für die JSON-Antwort.
type BackupRecord struct {
	EventID    string
	RoomID     string
	Seq        int64 // seq des zugrundeliegenden Ereignisses, für die Fortsetzung über before_seq (5d)
	Ciphertext []byte
}

// BackupWrap ist eine Einpackung des Sicherungsschlüssels (Vertrag Abschnitt 5e/5f). Salt/KDF nur
// bei Kind == "password" gesetzt.
type BackupWrap struct {
	Kind      string
	Salt      []byte
	KDFMemory int32
	KDFTime   int32
	KDFParts  int32
	Wrapped   []byte
	Stale     bool // true: updated_at liegt vor dem letzten Admin-Passwort-Reset (nur kind=password)
}

// resolveEventForBackup findet room_pk, seq und den Löschzustand eines Ereignisses in einem Raum
// (für 5a: "event_id muss zu einem Ereignis gehören, das es in diesem Raum gibt" und "409
// target_deleted"). Liefert ErrBackupRecordNotFound, wenn es das Ereignis in diesem Raum nicht gibt
// — der Aufrufer hat room.read schon separat geprüft (rooms.Service.Get), darum reicht hier eine
// einfache Existenzprüfung ohne eigene Rechteabfrage.
func (s *Service) resolveEventForBackup(ctx context.Context, roomID, eventID string) (roomPK, seq int64, deleted bool, err error) {
	var typ, enc string
	err = s.db.Pool.QueryRow(ctx, `
		SELECT r.id, e.seq, e.content_salt = '', e.type, e.enc
		FROM events e JOIN rooms r ON r.id = e.room_pk
		WHERE r.room_id = $1 AND e.event_id = $2`, roomID, eventID).Scan(&roomPK, &seq, &deleted, &typ, &enc)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, false, ErrBackupRecordNotFound
	}
	if err != nil {
		return 0, 0, false, err
	}
	// Vertrag Abschnitt 5a: nur verschlüsselte Textnachrichten (chat.message.v1, enc=mls). Klartext-Räume
	// werden nicht gesichert (3.3), Bearbeitungen haben keinen eigenen Datensatz.
	if typ != "chat.message.v1" || enc != "mls" {
		return 0, 0, false, ErrInput{"event_id", "Gesichert werden nur verschlüsselte Textnachrichten (chat.message.v1, enc=mls)."}
	}
	return roomPK, seq, deleted, nil
}

// upsertBackupRecordChecked legt einen Sicherungsdatensatz an oder ersetzt ihn (Vertrag Abschnitt
// 5a: "Upsert über (user_id, event_id)"). replaced sagt, ob es ihn schon gab (für 200 statt 201 in
// httpapi) — dafür wird VOR dem eigentlichen Upsert geprüft, ob die Zeile existiert (RowsAffected
// bei INSERT … ON CONFLICT DO UPDATE verrät das bei Postgres nicht zuverlässig).
func (s *Service) upsertBackupRecordChecked(ctx context.Context, userID int64, roomID, eventID string, ciphertext []byte) (replaced bool, err error) {
	if len(ciphertext) == 0 || len(ciphertext) > MaxBackupCiphertextBytes {
		return false, ErrInput{"ciphertext", "ciphertext fehlt oder ist länger als 32 KiB."}
	}
	roomPK, seq, deleted, err := s.resolveEventForBackup(ctx, roomID, eventID)
	if err != nil {
		return false, err
	}
	if deleted {
		return false, ErrBackupTargetDeleted
	}
	var existed bool
	if err := s.db.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM e2e_backup_records WHERE user_id = $1 AND event_id = $2)`, userID, eventID).Scan(&existed); err != nil {
		return false, err
	}
	if _, err := s.db.Pool.Exec(ctx, `
		INSERT INTO e2e_backup_records (user_id, room_pk, event_id, event_seq, ciphertext)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (user_id, event_id) DO UPDATE SET ciphertext = EXCLUDED.ciphertext, event_seq = EXCLUDED.event_seq, room_pk = EXCLUDED.room_pk, updated_at = now()`,
		userID, roomPK, eventID, seq, ciphertext); err != nil {
		return false, err
	}
	return existed, nil
}

// PutBackupRecord ist der Endpunkt 5a (Vertrag M2 S5).
func (s *Service) PutBackupRecord(ctx context.Context, userID int64, roomID, eventID string, ciphertext []byte) (replaced bool, err error) {
	return s.upsertBackupRecordChecked(ctx, userID, roomID, eventID, ciphertext)
}

// BatchRecordInput ist ein Eintrag von Endpunkt 5b.
type BatchRecordInput struct {
	EventID    string
	RoomID     string
	Ciphertext []byte
}

// BatchRecordError ist ein fehlgeschlagener Eintrag in der Massen-Antwort (Vertrag Abschnitt 5b).
type BatchRecordError struct {
	EventID string
	Code    string
}

// PutBackupRecordsBatch legt mehrere Sicherungsdatensätze an (Vertrag Abschnitt 5b: höchstens 200,
// ein ungültiger Eintrag lässt die anderen nicht scheitern). created/replaced zählen die
// erfolgreichen Einträge, errs die fehlgeschlagenen mit ihrem Code.
func (s *Service) PutBackupRecordsBatch(ctx context.Context, userID int64, in []BatchRecordInput) (created, replaced int, errs []BatchRecordError, err error) {
	if len(in) > MaxBackupBatchRecords {
		return 0, 0, nil, ErrInput{"records", "höchstens 200 Datensätze je Anfrage."}
	}
	for _, rec := range in {
		wasReplaced, uerr := s.upsertBackupRecordChecked(ctx, userID, rec.RoomID, rec.EventID, rec.Ciphertext)
		if uerr != nil {
			errs = append(errs, BatchRecordError{EventID: rec.EventID, Code: backupErrCode(uerr)})
			continue
		}
		if wasReplaced {
			replaced++
		} else {
			created++
		}
	}
	return created, replaced, errs, nil
}

// backupErrCode liefert den stabilen Code für einen Fehler aus PutBackupRecord (für die
// "errors"-Liste von 5b, die keinen HTTP-Status je Eintrag hat, nur einen Code).
func backupErrCode(err error) string {
	var ie ErrInput
	switch {
	case errors.As(err, &ie):
		return "invalid_input"
	case errors.Is(err, ErrBackupRecordNotFound):
		return "not_found"
	case errors.Is(err, ErrBackupTargetDeleted):
		return "target_deleted"
	default:
		return "internal"
	}
}

// DeleteBackupRecord löscht den eigenen Sicherungsdatensatz (Vertrag Abschnitt 5c: idempotent, nur
// die eigene Zeile).
func (s *Service) DeleteBackupRecord(ctx context.Context, userID int64, eventID string) error {
	_, err := s.db.Pool.Exec(ctx, `DELETE FROM e2e_backup_records WHERE user_id = $1 AND event_id = $2`, userID, eventID)
	return err
}

// ListBackupRecords liefert die Sicherung eines Raums für ein Konto (Vertrag Abschnitt 5d:
// before_seq bezieht sich auf die seq des zugrundeliegenden Ereignisses, älteste zuerst, limit
// 1–200). roomPK muss der Aufrufer schon kennen (er hat room.read über rooms.Service.Get geprüft
// und damit auch die Raumzeile gesperrt/gelesen) — hier als room_id, Nachschlag intern billig genug
// (ein zusätzlicher Index-Zugriff, kein zweiter voller Lookup).
func (s *Service) ListBackupRecords(ctx context.Context, userID int64, roomID string, beforeSeq int64, limit int) ([]BackupRecord, bool, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	before := beforeSeq
	if before <= 0 {
		before = 1<<63 - 1 // größtmögliche seq: "Vorgabe: alles"
	}
	rows, err := s.db.Pool.Query(ctx, `
		SELECT e2e_backup_records.event_id, e2e_backup_records.event_seq, e2e_backup_records.ciphertext
		FROM e2e_backup_records JOIN rooms r ON r.id = e2e_backup_records.room_pk
		WHERE e2e_backup_records.user_id = $1 AND r.room_id = $2 AND e2e_backup_records.event_seq < $3
		ORDER BY e2e_backup_records.event_seq DESC LIMIT $4`, userID, roomID, before, limit+1)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var out []BackupRecord
	for rows.Next() {
		var rec BackupRecord
		if err := rows.Scan(&rec.EventID, &rec.Seq, &rec.Ciphertext); err != nil {
			return nil, false, err
		}
		rec.RoomID = roomID
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	hasMore := len(out) > limit
	if hasMore {
		out = out[:limit]
	}
	// älteste zuerst (Abfrage war absteigend, um limit+1 von der jüngsten Grenze aus zu nehmen).
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, hasMore, nil
}

// GetBackupWrap liefert die Einpackung einer Art (Vertrag Abschnitt 5e). ErrBackupWrapNotFound, wenn
// es keine gibt; ErrBackupWrapStale (nur kind=password), wenn sie vor dem letzten
// Admin-Passwort-Reset dieses Kontos geschrieben wurde — die Zeile wird TROTZDEM mitgeliefert
// (Vertrag 4c: "Die Antwort 410 enthält trotzdem salt, wrapped und kdf_*").
func (s *Service) GetBackupWrap(ctx context.Context, userID int64, kind string) (BackupWrap, error) {
	var w BackupWrap
	w.Kind = kind
	var kdfM, kdfT, kdfP *int32
	err := s.db.Pool.QueryRow(ctx, `
		SELECT bw.salt, bw.kdf_m, bw.kdf_t, bw.kdf_p, bw.wrapped,
		       bw.updated_at < COALESCE(u.password_reset_at, 'epoch'::timestamptz)
		FROM e2e_backup_wraps bw JOIN users u ON u.id = bw.user_id
		WHERE bw.user_id = $1 AND bw.kind = $2`, userID, kind).Scan(&w.Salt, &kdfM, &kdfT, &kdfP, &w.Wrapped, &w.Stale)
	if errors.Is(err, pgx.ErrNoRows) {
		return BackupWrap{}, ErrBackupWrapNotFound
	}
	if err != nil {
		return BackupWrap{}, err
	}
	if kdfM != nil {
		w.KDFMemory = *kdfM
	}
	if kdfT != nil {
		w.KDFTime = *kdfT
	}
	if kdfP != nil {
		w.KDFParts = *kdfP
	}
	if kind == "password" && w.Stale {
		return w, ErrBackupWrapStale
	}
	return w, nil
}

// PutBackupWrapInput sind die Eingaben von Endpunkt 5f.
type PutBackupWrapInput struct {
	Kind       string
	Salt       []byte // nur bei kind=password
	KDFMemory  int32  // nur bei kind=password
	KDFTime    int32
	KDFParts   int32
	Wrapped    []byte
	CreateOnly bool
}

// validateBackupWrapInput prüft Form und KDF-Untergrenze (Vertrag Abschnitt 4a: "Der Server lehnt
// Parameter unter diesem Minimum ab"), gemeinsam für PutBackupWrap und WriteBackupWrapTx.
func validateBackupWrapInput(in PutBackupWrapInput) error {
	if in.Kind != "password" && in.Kind != "recovery" {
		return ErrInput{"kind", `kind muss "password" oder "recovery" sein.`}
	}
	if len(in.Wrapped) != 60 {
		return ErrInput{"wrapped", "wrapped muss 60 Byte sein (iv 12 ‖ Chiffrat 32+16)."}
	}
	if in.Kind == "password" {
		if len(in.Salt) != 16 {
			return ErrInput{"salt", "salt muss 16 Byte sein."}
		}
		if in.KDFMemory < MinArgon2Memory || in.KDFTime < MinArgon2Time || in.KDFParts < MinArgon2Parallelism {
			return ErrInput{"kdf_m", "Die Argon2id-Parameter liegen unter dem erlaubten Minimum."}
		}
	} else if len(in.Salt) != 0 {
		return ErrInput{"salt", "salt ist nur bei kind=password erlaubt."}
	}
	return nil
}

// queryRower ist das Minimal-Interface für QueryRow (zusätzlich zu execer), das WriteBackupWrapTx
// braucht (create_only prüft eine Existenz).
type queryRower interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// txQuerier fasst execer und queryRower zusammen (pgx.Tx und *pgxpool.Pool erfüllen beide).
type txQuerier interface {
	execer
	queryRower
}

// WriteBackupWrapTx schreibt eine Einpackung INNERHALB einer fremden, schon laufenden Transaktion
// (Vertrag Abschnitt 4a: "POST /api/v1/password mit backup_wrap: Der Server schreibt Passwort und
// Einpackung in EINER Transaktion"). q ist typischerweise ein pgx.Tx aus internal/accounts.
// Exportiert, weil accounts.ChangePassword dies innerhalb seiner eigenen Transaktion aufruft — ohne
// dass accounts das Schema von e2e_backup_wraps kennen müsste.
//
// Sicherheitsreview 2026-12-10, Befund B5: Vorher prüfte create_only per SELECT EXISTS und schrieb
// danach per INSERT … ON CONFLICT DO UPDATE — zwischen den beiden Schritten konnte eine GLEICHZEITIGE
// zweite Anfrage genau dieselbe Lücke sehen und ihrerseits schreiben; die zuletzt committende hätte
// die andere Einpackung überschrieben, obwohl beide create_only verlangt hatten. Jetzt: zuerst
// `SELECT … FOR UPDATE` auf die Konto-Zeile — serialisiert ALLE Schreibzugriffe dieses Kontos auf
// seine Einpackungen (unabhängig von `kind`): eine zweite, gleichzeitige Anfrage wartet, bis diese
// Transaktion committet oder zurückrollt, und sieht danach den tatsächlichen Stand. Innerhalb dieser
// Sperre ist die anschließende EXISTS-Prüfung bei create_only exakt (kein Zeitfenster mehr zwischen
// Prüfung und Schreiben), ein `INSERT … ON CONFLICT DO NOTHING` bleibt zusätzlich defensiv für den
// Fall derselben `kind` innerhalb derselben, schon gesperrten Transaktion.
func WriteBackupWrapTx(ctx context.Context, q txQuerier, userID int64, in PutBackupWrapInput) error {
	if err := validateBackupWrapInput(in); err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, userID); err != nil {
		return err
	}
	var salt any
	var kdfM, kdfT, kdfP any
	if in.Kind == "password" {
		salt, kdfM, kdfT, kdfP = in.Salt, in.KDFMemory, in.KDFTime, in.KDFParts
	}
	if in.CreateOnly {
		// Vertrag 5f: "legt nur an, wenn es für dieses Konto noch keine Einpackung IRGENDEINER Art
		// gibt" — unter der Zeilensperre oben ist dieser Blick jetzt verlässlich.
		var exists bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM e2e_backup_wraps WHERE user_id = $1)`, userID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return ErrBackupWrapExists
		}
		tag, err := q.Exec(ctx, `
			INSERT INTO e2e_backup_wraps (user_id, kind, salt, kdf_m, kdf_t, kdf_p, wrapped, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, now())
			ON CONFLICT (user_id, kind) DO NOTHING`,
			userID, in.Kind, salt, kdfM, kdfT, kdfP, in.Wrapped)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrBackupWrapExists
		}
		return nil
	}
	_, err := q.Exec(ctx, `
		INSERT INTO e2e_backup_wraps (user_id, kind, salt, kdf_m, kdf_t, kdf_p, wrapped, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, now())
		ON CONFLICT (user_id, kind) DO UPDATE SET salt = EXCLUDED.salt, kdf_m = EXCLUDED.kdf_m,
			kdf_t = EXCLUDED.kdf_t, kdf_p = EXCLUDED.kdf_p, wrapped = EXCLUDED.wrapped, updated_at = now()`,
		userID, in.Kind, salt, kdfM, kdfT, kdfP, in.Wrapped)
	return err
}

// PutBackupWrap schreibt die Einpackung in einer eigenen Transaktion (Vertrag Abschnitt 5f) —
// dünner Wrapper um WriteBackupWrapTx für den eigenständigen Endpunkt (ohne Passwortänderung).
func (s *Service) PutBackupWrap(ctx context.Context, userID int64, in PutBackupWrapInput) error {
	tx, err := s.db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := WriteBackupWrapTx(ctx, tx, userID, in); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// DeleteBackupWrap löscht die recovery-Einpackung (Vertrag Abschnitt 5g: "Nur recovery löschbar;
// password nicht"). 204 idempotent (kein Fehler, wenn es keine gab).
func (s *Service) DeleteBackupWrap(ctx context.Context, userID int64, kind string) error {
	if kind != "recovery" {
		return ErrBackupWrapProtected
	}
	_, err := s.db.Pool.Exec(ctx, `DELETE FROM e2e_backup_wraps WHERE user_id = $1 AND kind = $2`, userID, kind)
	return err
}

// HasRecoveryWrap sagt, ob ein Konto eine recovery-Einpackung hat (Vertrag Abschnitt 9: interner Weg
// für die Verwaltung, "z. B. ein Feld has_recovery_key in der Admin-Kontenliste").
func (s *Service) HasRecoveryWrap(ctx context.Context, userID int64) (bool, error) {
	var exists bool
	err := s.db.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM e2e_backup_wraps WHERE user_id = $1 AND kind = 'recovery')`, userID).Scan(&exists)
	return exists, err
}

// HasRecoveryWrapForUsers liefert has_recovery_key für mehrere Konten auf einmal (Vertrag Abschnitt
// 9), für die Admin-Kontenliste (vermeidet eine Abfrage je Konto).
func (s *Service) HasRecoveryWrapForUsers(ctx context.Context, userIDs []int64) (map[int64]bool, error) {
	out := make(map[int64]bool, len(userIDs))
	if len(userIDs) == 0 {
		return out, nil
	}
	rows, err := s.db.Pool.Query(ctx, `SELECT user_id FROM e2e_backup_wraps WHERE kind = 'recovery' AND user_id = ANY($1)`, userIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// execer ist das Minimal-Interface für Exec (pgx.Tx und *pgxpool.Pool erfüllen es beide) — damit
// DeleteBackupRecordsForEvent sowohl mit einer eigenen Verbindung als auch innerhalb einer
// laufenden Transaktion eines anderen Pakets (rooms) aufgerufen werden kann, ohne dass e2e den
// konkreten Transaktionstyp von rooms kennen muss.
type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// DeleteBackupRecordsForEvent löscht die Sicherungsdatensätze ALLER Konten für ein gelöschtes
// Ereignis (Vertrag Abschnitt 3.3: "Der Server löscht in derselben Transaktion wie die Löschung die
// Sicherungsdatensätze aller Konten für target in diesem Raum"). roomPK ist die interne Raumkennung
// (rooms.Service kennt sie schon, braucht keinen zweiten Lookup über room_id).
func DeleteBackupRecordsForEvent(ctx context.Context, q execer, roomPK int64, eventID string) error {
	_, err := q.Exec(ctx, `DELETE FROM e2e_backup_records WHERE room_pk = $1 AND event_id = $2`, roomPK, eventID)
	return err
}
