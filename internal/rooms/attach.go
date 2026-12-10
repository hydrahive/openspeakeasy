package rooms

// Anhänge (ADR 0009): Hochladen, an eine Nachricht hängen, kurzlebige Links, Abrufen, Aufräumen.

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"openspeakeasy/internal/blobs"
	"openspeakeasy/internal/rights"
)

// Grenzen für Anhänge.
const (
	// MaxAttachmentBytes ist die größte erlaubte Datei: 25 MiB (26 214 400 Bytes).
	MaxAttachmentBytes = 25 << 20
	// MaxAttachmentsPerMessage ist die größte Zahl von Anhängen an einer Nachricht.
	MaxAttachmentsPerMessage = 10
	// MaxPendingUploads ist die Zahl der Uploads je Konto, die noch an keiner Nachricht hängen.
	MaxPendingUploads = 20
	// LinkTTL ist die Lebensdauer eines Abruf-Links.
	LinkTTL = 5 * time.Minute
	// PendingTTL ist die Zeit, nach der ein nicht gesendeter Upload aufgeräumt wird.
	PendingTTL = time.Hour
	// MaxNameRunes ist die längste Dateiname.
	MaxAttachmentNameRunes = 200
)

// Fehler.
var (
	ErrNoStore    = errors.New("Anhänge sind auf diesem Server nicht eingerichtet")
	ErrBadLink    = errors.New("ungültiger Link")
	ErrLinkExpire = errors.New("Link abgelaufen")
	// ErrInsufficientStorage meldet, dass der freie Speicherplatz im Datenverzeichnis den
	// konfigurierten Mindestwert unterschreitet (Prüfbericht M2). Der Aufrufer (httpapi) bildet das
	// auf HTTP 507 ab. Anders als ErrInput: Das ist kein Fehler der Eingabe, sondern der Lage des
	// Servers, darum ein eigener, mit errors.Is prüfbarer Fehler statt ErrInput.
	ErrInsufficientStorage = errors.New("zu wenig freier Speicherplatz auf dem Server")
	// ErrEncryptionAttachmentsUnsupported meldet, dass ein mls_enabled-Raum (noch) keine Anhänge
	// unterstützt (Sicherheitsreview 2026-12-10, Befund B2): Anhänge liegen im Blob-Store immer im
	// Klartext (Vertrag M2 S5 Abschnitt 3.3), ein MLS-Raum verspricht aber Verschlüsselung. Der
	// Aufrufer (httpapi) bildet das auf HTTP 403 ab, nicht 400 — es ist keine falsche Eingabe,
	// sondern eine für diesen Raum grundsätzlich fehlende Fähigkeit.
	ErrEncryptionAttachmentsUnsupported = errors.New("in verschlüsselten Räumen sind Anhänge noch nicht möglich")
)

// Attachment ist eine hochgeladene Datei.
type Attachment struct {
	ID, Name, Type string
	Size           int64
	Sum            string
	Pending        bool
}

// SetBlobs richtet den Speicher für Anhänge ein. Ohne ihn lehnt der Server Anhänge ab.
func (s *Service) SetBlobs(b blobs.Store) { s.blobs = b }

// safeInline sind die Typen, die der Browser als Bild anzeigen darf. SVG gehört absichtlich nicht dazu: Es kann
// Skripte enthalten.
var safeInline = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// InlineType sagt, ob ein Typ im Browser angezeigt werden darf (sonst nur als Download).
func InlineType(t string) bool { return safeInline[t] }

// cleanName macht aus dem vom Client gelieferten Namen einen sicheren Anzeigenamen: ohne Pfad, ohne Steuer- und
// Formatzeichen, höchstens MaxAttachmentNameRunes Zeichen, nie leer.
func cleanName(raw string) string {
	raw = strings.ReplaceAll(raw, `\`, "/")
	raw = path.Base(raw)
	var b strings.Builder
	n := 0
	for _, r := range raw {
		if r == utf8.RuneError || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '/' {
			continue
		}
		b.WriteRune(r)
		n++
		if n == MaxAttachmentNameRunes {
			break
		}
	}
	out := strings.TrimSpace(b.String())
	out = strings.Trim(out, ". ")
	if out == "" || out == "/" {
		return "Datei"
	}
	return out
}

// CleanName ist cleanName für andere Pakete (Tests und Auslieferung).
func CleanName(raw string) string { return cleanName(raw) }

// detectType bestimmt den Typ aus den ersten Bytes. Die Angabe des Clients zählt nicht.
func detectType(head []byte) string {
	t := http.DetectContentType(head)
	if i := strings.IndexByte(t, ';'); i >= 0 {
		t = t[:i]
	}
	return t
}

func newAttachmentID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// Upload speichert eine Datei für einen Raum. Sie hängt danach noch an keiner Nachricht: Der Client schickt sie
// mit der nächsten Nachricht mit (content.attachments). Der Aufrufer muss im Raum schreiben dürfen.
//
// declaredSize ist die von der Anfrage angegebene Größe (Content-Length), für die Vormerkung des Tageskontingents
// VOR dem Speichern (Prüfbericht M2); <= 0 heißt „unbekannt“, dann wird pessimistisch MaxAttachmentBytes vormerkt.
func (s *Service) Upload(ctx context.Context, a Actor, roomID, name string, body io.Reader, declaredSize int64) (Attachment, error) {
	if s.blobs == nil {
		return Attachment{}, ErrNoStore
	}
	r, member, err := s.roomLookup(ctx, s.db.Pool, roomID, a.UserID, false)
	if err != nil {
		return Attachment{}, err
	}
	if d := rights.Can(a.subject(), rights.AttachmentUpload, resource(r, member)); !d.Allowed {
		return Attachment{}, ErrForbidden{d.Reason}
	}
	// Sicherheitsreview 2026-12-10, Befund B2: Anhänge liegen im Blob-Store unverschlüsselt; in einem
	// MLS-Raum widerspräche das dem Verschlüsselungsversprechen. Gilt für jeden Handelnden gleich,
	// auch für Agenten (kein eigener Agenten-Ausweg).
	if r.MLSEnabled {
		return Attachment{}, ErrEncryptionAttachmentsUnsupported
	}
	// Mindest-Freispeicher (Prüfbericht M2): schützt die Platte selbst, unabhängig vom Kontingent des Kontos.
	if s.attachMinFreeBytes > 0 {
		free, ferr := s.blobs.FreeBytes()
		if ferr == nil && free < s.attachMinFreeBytes {
			return Attachment{}, ErrInsufficientStorage
		}
		// Lässt sich der Freispeicher nicht ermitteln (z. B. Plattform ohne Statfs), wird nur diese Prüfung
		// übersprungen; das Kontingent je Konto und die anderen Grenzen gelten unverändert weiter.
	}
	if declaredSize <= 0 {
		declaredSize = MaxAttachmentBytes
	}
	// Platz vormerken, BEVOR die Datei gespeichert wird: Zählen und Vormerken geschehen unter einer Sperre, und der
	// Eintrag der Zeile später ebenfalls. So sehen gleichzeitige Uploads einen stimmigen Stand (Prüfbericht A1, M2).
	if err := s.reserveUpload(ctx, a.UserID, declaredSize); err != nil {
		return Attachment{}, err
	}
	reserved := true
	reservedBytes := declaredSize
	// unreserve gibt die Vormerkung zurück (genau einmal). Der Aufrufer hält s.uploadMu.
	unreserve := func() {
		if reserved {
			reserved = false
			s.inflight[a.UserID]--
			if s.inflight[a.UserID] <= 0 {
				delete(s.inflight, a.UserID)
			}
			s.inflightBytes[a.UserID] -= reservedBytes
			if s.inflightBytes[a.UserID] <= 0 {
				delete(s.inflightBytes, a.UserID)
			}
		}
	}
	defer func() {
		s.uploadMu.Lock()
		unreserve()
		s.uploadMu.Unlock()
	}()
	id, err := newAttachmentID()
	if err != nil {
		return Attachment{}, err
	}
	n, head, sum, err := s.blobs.Put(ctx, id, body, MaxAttachmentBytes)
	if errors.Is(err, blobs.ErrTooLarge) {
		return Attachment{}, ErrInput{"file", "file_too_large", fmt.Sprintf("Die Datei ist größer als %d MB.", MaxAttachmentBytes>>20)}
	}
	if err != nil {
		return Attachment{}, err
	}
	if n == 0 {
		_ = s.blobs.Delete(id)
		return Attachment{}, ErrInput{"file", "empty_file", "Die Datei ist leer."}
	}
	att := Attachment{ID: id, Name: cleanName(name), Size: n, Type: detectType(head), Sum: sum, Pending: true}
	// Eintragen und Vormerkung zurückgeben unter derselben Sperre: Zwischen beiden Schritten sieht ein Zählender die
	// Datei weder doppelt (Zeile und Vormerkung) noch gar nicht.
	s.uploadMu.Lock()
	_, err = s.db.Pool.Exec(ctx, `INSERT INTO attachments (id, room_pk, uploader_id, name, size, content_type, sha256) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		att.ID, r.pk, a.UserID, att.Name, att.Size, att.Type, att.Sum)
	unreserve()
	s.uploadMu.Unlock()
	if err != nil {
		_ = s.blobs.Delete(id)
		return Attachment{}, err
	}
	return att, nil
}

// reserveUpload merkt einen Upload vor, wenn das Konto unter der Grenze der ungesendeten Dateien UND unter dem
// Tageskontingent liegt. Gezählt werden die Zeilen in der Datenbank (Stückzahl, Bytes der letzten 24 Stunden) und
// die gerade laufenden Uploads dieses Prozesses (Prüfbericht A1, M2).
func (s *Service) reserveUpload(ctx context.Context, userID int64, declaredSize int64) error {
	s.uploadMu.Lock()
	defer s.uploadMu.Unlock()
	var pending int
	if err := s.db.Pool.QueryRow(ctx, `SELECT count(*) FROM attachments WHERE uploader_id = $1 AND event_seq IS NULL`, userID).Scan(&pending); err != nil {
		return err
	}
	if pending+s.inflight[userID] >= MaxPendingUploads {
		return ErrInput{"file", "too_many_pending", fmt.Sprintf("Du hast schon %d Dateien hochgeladen, die noch an keiner Nachricht hängen. Sende zuerst eine Nachricht oder entferne Dateien.", MaxPendingUploads)}
	}
	if s.attachQuotaBytes > 0 {
		var used int64
		if err := s.db.Pool.QueryRow(ctx, `SELECT coalesce(sum(size), 0) FROM attachments WHERE uploader_id = $1 AND created_at > $2`,
			userID, s.now().Add(-24*time.Hour)).Scan(&used); err != nil {
			return err
		}
		if used+s.inflightBytes[userID]+declaredSize > s.attachQuotaBytes {
			return ErrInput{"file", "quota_exceeded", fmt.Sprintf("Du hast dein Tageskontingent von %d MiB für Anhänge erreicht. Versuche es später erneut.", s.attachQuotaBytes>>20)}
		}
	}
	if s.inflight == nil {
		s.inflight = map[int64]int{}
	}
	if s.inflightBytes == nil {
		s.inflightBytes = map[int64]int64{}
	}
	s.inflight[userID]++
	s.inflightBytes[userID] += declaredSize
	return nil
}

// AttachmentRef ist, was eine Nachricht über einen Anhang enthält. Der Server prüft, dass es der Datei entspricht.
type AttachmentRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	Type string `json:"type"`
}

// checkAttachmentRefs prüft Zahl und Form der Anhangsangaben in einer Nachricht (ohne Datenbank).
func checkAttachmentRefs(refs []AttachmentRef) error {
	if len(refs) > MaxAttachmentsPerMessage {
		return ErrInput{"content", "too_many_attachments", fmt.Sprintf("Eine Nachricht darf höchstens %d Anhänge haben.", MaxAttachmentsPerMessage)}
	}
	seen := map[string]bool{}
	for _, r := range refs {
		if !blobs.ValidID(r.ID) || seen[r.ID] || r.Name == "" || r.Size <= 0 || r.Type == "" {
			return ErrInput{"content", "invalid_attachments", "attachments enthält eine ungültige oder doppelte Angabe (erwartet id, name, size, type)."}
		}
		seen[r.ID] = true
	}
	return nil
}

// linkAttachments hängt die Anhänge an die gerade geschriebene Nachricht. Jeder muss vom Absender stammen, zu
// diesem Raum gehören, noch frei sein und in Name, Größe und Typ genau stimmen. Sonst scheitert die Nachricht.
func (s *Service) linkAttachments(ctx context.Context, tx pgx.Tx, r Room, a Actor, seq int64, refs []AttachmentRef) error {
	for _, ref := range refs {
		var name, typ string
		var size int64
		err := tx.QueryRow(ctx, `SELECT name, size, content_type FROM attachments
			WHERE id = $1 AND room_pk = $2 AND uploader_id = $3 AND event_seq IS NULL FOR UPDATE`, ref.ID, r.pk, a.UserID).Scan(&name, &size, &typ)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInput{"content", "attachment_unavailable", "Ein Anhang gehört nicht zu dir, nicht zu diesem Raum oder hängt schon an einer Nachricht."}
		}
		if err != nil {
			return err
		}
		if ref.Name != name || ref.Size != size || ref.Type != typ {
			return ErrInput{"content", "attachment_mismatch", "Name, Größe oder Typ eines Anhangs stimmen nicht mit der hochgeladenen Datei überein."}
		}
		if _, err := tx.Exec(ctx, `UPDATE attachments SET event_seq = $3 WHERE id = $1 AND room_pk = $2`, ref.ID, r.pk, seq); err != nil {
			return err
		}
	}
	return nil
}

// dropAttachmentsOf entfernt die Anhänge einer gelöschten Nachricht aus der Datenbank und liefert ihre
// Kennungen; die Dateien löscht der Aufrufer nach dem Festschreiben.
func (s *Service) dropAttachmentsOf(ctx context.Context, tx pgx.Tx, r Room, target string) ([]string, error) {
	rows, err := tx.Query(ctx, `DELETE FROM attachments WHERE room_pk = $1 AND event_seq = (SELECT seq FROM events WHERE room_pk = $1 AND event_id = $2) RETURNING id`, r.pk, target)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ---- Links ----

func (s *Service) linkKey() []byte {
	h := sha256.New()
	h.Write([]byte("speakeasy-attachment-link|"))
	h.Write(s.priv.Seed())
	return h.Sum(nil)
}

func (s *Service) sign(id string, uid, exp int64) string {
	m := hmac.New(sha256.New, s.linkKey())
	fmt.Fprintf(m, "%s|%d|%d", id, uid, exp)
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Link liefert einen kurzlebigen Abruf-Link (nur Pfad und Anfrage, ohne Adresse) für einen Anhang. Der Aufrufer
// muss den Raum lesen dürfen; einen noch nicht gesendeten Upload sieht nur, wer ihn hochgeladen hat.
func (s *Service) Link(ctx context.Context, a Actor, id string) (string, time.Time, error) {
	if !blobs.ValidID(id) {
		return "", time.Time{}, ErrNotFound
	}
	var roomID string
	var uploader int64
	var seq *int64
	err := s.db.Pool.QueryRow(ctx, `SELECT r.room_id, at.uploader_id, at.event_seq FROM attachments at JOIN rooms r ON r.id = at.room_pk WHERE at.id = $1`, id).Scan(&roomID, &uploader, &seq)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", time.Time{}, ErrNotFound
	}
	if err != nil {
		return "", time.Time{}, err
	}
	r, member, err := s.roomLookup(ctx, s.db.Pool, roomID, a.UserID, false)
	if err != nil {
		return "", time.Time{}, err
	}
	if d := rights.Can(a.subject(), rights.AttachmentRead, resource(r, member)); !d.Allowed {
		return "", time.Time{}, ErrForbidden{d.Reason}
	}
	if seq == nil && uploader != a.UserID {
		return "", time.Time{}, ErrForbidden{"pending_upload"}
	}
	exp := s.now().Add(LinkTTL)
	t := fmt.Sprintf("%d.%d.%s", exp.Unix(), a.UserID, s.sign(id, a.UserID, exp.Unix()))
	return "/api/v1/files/" + id + "?t=" + t, exp, nil
}

// Opened ist eine zum Abruf geöffnete Datei.
type Opened struct {
	File       blobs.File
	Name, Type string
	Size       int64
	Sum        string
	Modified   time.Time
	Inline     bool
}

// Open prüft den Link und öffnet die Datei. Neben der Signatur und der Frist gilt das Recht des Kontos im
// Moment des Abrufs: Wer inzwischen aus dem Raum entfernt wurde, bekommt nichts mehr, auch mit gültigem Link.
func (s *Service) Open(ctx context.Context, id, token string) (Opened, error) {
	if !blobs.ValidID(id) {
		return Opened{}, ErrBadLink
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Opened{}, ErrBadLink
	}
	exp, err1 := strconv.ParseInt(parts[0], 10, 64)
	uid, err2 := strconv.ParseInt(parts[1], 10, 64)
	if err1 != nil || err2 != nil || uid <= 0 {
		return Opened{}, ErrBadLink
	}
	want := s.sign(id, uid, exp)
	if !hmac.Equal([]byte(want), []byte(parts[2])) {
		return Opened{}, ErrBadLink
	}
	if s.now().Unix() >= exp {
		return Opened{}, ErrLinkExpire
	}
	var o Opened
	var roomID, role string
	var uploader int64
	var seq *int64
	var created time.Time
	err := s.db.Pool.QueryRow(ctx, `SELECT r.room_id, at.name, at.content_type, at.size, at.sha256, at.created_at, at.uploader_id, at.event_seq
		FROM attachments at JOIN rooms r ON r.id = at.room_pk WHERE at.id = $1`, id).Scan(&roomID, &o.Name, &o.Type, &o.Size, &o.Sum, &created, &uploader, &seq)
	if errors.Is(err, pgx.ErrNoRows) {
		return Opened{}, ErrNotFound
	}
	if err != nil {
		return Opened{}, err
	}
	var username string
	var disabled bool
	if err := s.db.Pool.QueryRow(ctx, `SELECT username, role, disabled_at IS NOT NULL FROM users WHERE id = $1`, uid).Scan(&username, &role, &disabled); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Opened{}, ErrBadLink
		}
		return Opened{}, err
	}
	r, member, err := s.roomLookup(ctx, s.db.Pool, roomID, uid, false)
	if err != nil {
		return Opened{}, err
	}
	sub := rights.Subject{UserID: uid, Role: role, Disabled: disabled}
	if d := rights.Can(sub, rights.AttachmentRead, resource(r, member)); !d.Allowed {
		return Opened{}, ErrForbidden{d.Reason}
	}
	if seq == nil && uploader != uid {
		return Opened{}, ErrForbidden{"pending_upload"}
	}
	if s.blobs == nil {
		return Opened{}, ErrNoStore
	}
	f, err := s.blobs.Open(id)
	if errors.Is(err, blobs.ErrNotFound) {
		return Opened{}, ErrNotFound
	}
	if err != nil {
		return Opened{}, err
	}
	o.File, o.Modified, o.Inline = f, created, InlineType(o.Type)
	return o, nil
}

// DeleteAttachment entfernt einen noch nicht gesendeten Upload (der Nutzer nimmt ihn vor dem Senden wieder weg).
// Nur der Hochladende, und nur solange er an keiner Nachricht hängt.
func (s *Service) DeleteAttachment(ctx context.Context, a Actor, id string) error {
	if !blobs.ValidID(id) {
		return ErrNotFound
	}
	tag, err := s.db.Pool.Exec(ctx, `DELETE FROM attachments WHERE id = $1 AND uploader_id = $2 AND event_seq IS NULL`, id, a.UserID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if err := s.db.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM attachments WHERE id = $1)`, id).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return ErrForbidden{"not_uploader_or_sent"}
		}
		return ErrNotFound
	}
	if s.blobs != nil {
		return s.blobs.Delete(id)
	}
	return nil
}

// CleanupOrphans löscht Uploads, die seit olderThan an keiner Nachricht hängen, und Dateien ohne Zeile in der
// Datenbank (Reste von abgebrochenen Vorgängen und gelöschten Räumen). Es liefert, wie viele Dateien entfernt wurden.
func (s *Service) CleanupOrphans(ctx context.Context, olderThan time.Duration) (int, error) {
	if s.blobs == nil {
		return 0, nil
	}
	removed := 0
	cutoff := s.now().Add(-olderThan)
	rows, err := s.db.Pool.Query(ctx, `DELETE FROM attachments WHERE event_seq IS NULL AND created_at < $1 RETURNING id`, cutoff)
	if err != nil {
		return 0, err
	}
	var gone []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		gone = append(gone, id)
	}
	rows.Close()
	for _, id := range gone {
		if err := s.blobs.Delete(id); err == nil {
			removed++
		}
	}
	// Unfertige Dateien nach hartem Abbruch (Prüfbericht A3): `.tmp-…` in den Unterordnern, die List nicht zeigt.
	if n, err := s.blobs.SweepTemp(olderThan); err == nil {
		removed += n
	}
	entries, err := s.blobs.List()
	if err != nil {
		return removed, err
	}
	known := map[string]bool{}
	krows, err := s.db.Pool.Query(ctx, `SELECT id FROM attachments`)
	if err != nil {
		return removed, err
	}
	for krows.Next() {
		var id string
		if err := krows.Scan(&id); err != nil {
			krows.Close()
			return removed, err
		}
		known[id] = true
	}
	krows.Close()
	for _, e := range entries {
		if !known[e.ID] && e.Modified.Before(cutoff) {
			if err := s.blobs.Delete(e.ID); err == nil {
				removed++
			}
		}
	}
	return removed, nil
}
