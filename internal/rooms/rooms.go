// Package rooms verwaltet Räume, ihre Mitglieder und die Ereignisse darin (ADR 0004).
//
// Grundsätze:
//   - Die Datenbank ist die einzige Quelle. seq wird in derselben Transaktion vergeben, die das
//     Ereignis speichert, unter einer Zeilensperre des Raums: lückenlos, auch bei Abbruch.
//   - Alle Entscheidungen über Erlaubnis trifft rights.Can.
//   - Ereignisse werden nie verändert oder gelöscht.
package rooms

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"openspeakeasy/internal/blobs"
	"openspeakeasy/internal/db"
	"openspeakeasy/internal/e2e"
	"openspeakeasy/internal/events"
	"openspeakeasy/internal/ids"
	"openspeakeasy/internal/rights"
)

// Ereignistypen, die der Server in M1 kennt.
const (
	TypeRoomCreated = "room.created.v1"
	TypeMessage     = "chat.message.v1"
	TypeEdit        = "chat.edit.v1"
	TypeDelete      = "chat.delete.v1"
	// TypeRoomMember ist das Klartext-Ereignis bei Mitgliederwechsel in einem mls_enabled-Raum
	// (M2 S3, Vertrag Abschnitt 2): {"username":"…","change":"added"|"removed"}.
	TypeRoomMember = "room.member.v1"
)

// threadRootRE ist die Form einer Ereigniskennung.
var threadRootRE = regexp.MustCompile(`^\$[A-Za-z0-9_-]{43}$`)

// Grenzen.
const (
	MaxBodyBytes = 16 * 1024
	MaxNameRunes = 64
	MaxTxnLen    = 64
)

// Fehler, die der Aufrufer unterscheiden muss.
var (
	ErrNotFound = errors.New("Raum nicht gefunden")
	ErrUnknown  = errors.New("Benutzer nicht gefunden")
	// ErrNotATextRoom meldet, dass ein Sprachkanal (kind=voice) keine Ereigniskette für Nachrichten
	// hat (M3 S1, Vertrag Abschnitt 1: "Text-Chat im Sprachkanal kommt später").
	ErrNotATextRoom = errors.New("dieser Raum hat keine Nachrichten (Sprachkanal)")
)

// ErrForbidden meldet, dass rights.Can verweigert hat.
type ErrForbidden struct{ Reason string }

func (e ErrForbidden) Error() string { return "keine Berechtigung (" + e.Reason + ")" }

// ErrInput beschreibt eine unzulässige Eingabe.
type ErrInput struct{ Field, Code, Msg string }

func (e ErrInput) Error() string { return e.Msg }

// Room ist ein Raum.
type Room struct {
	RoomID     string
	Name       string
	Visibility string
	CreatedAt  int64 // Millisekunden
	LastSeq    int64
	Member     bool   // der Handelnde steht in der Mitgliederliste (nur für die Antwort des Dienstes gesetzt)
	Kind       string // rights.KindRoom oder rights.KindDM
	Peer       *Peer  // nur bei einer Direktnachricht: das andere Konto (nur von List und OpenDM gesetzt)
	Unread     int64  // ungelesene Nachrichten anderer (nur von List gesetzt)
	Mentions   int64  // davon Erwähnungen des Handelnden (nur von List gesetzt)
	MLSEnabled bool   // M2 S2 Teil B: verschlüsselte DM (Vertrag Abschnitt 4), nur für DMs ab S2 je true
	pk         int64
}

// Peer ist das andere Konto einer Direktnachricht.
type Peer struct{ ID, Username, DisplayName string }

// Capabilities liefert dem Client die fertigen Antworten von rights.Can für diesen Raum.
// Der Client rechnet nie selbst (Plan 4.4); er zeigt nur an, was hier steht.
func Capabilities(a Actor, r Room) map[string]bool {
	res := rights.Resource{Exists: true, Visibility: r.Visibility, IsMember: r.Member, Kind: r.Kind}
	out := map[string]bool{}
	for _, act := range []string{rights.RoomRead, rights.RoomSend, rights.RoomManage} {
		out[act] = rights.Can(a.subject(), act, res).Allowed
	}
	return out
}

// Service ist die Schnittstelle zu Räumen und Ereignissen.
type Service struct {
	db     *db.DB
	server string
	pub    ed25519.PublicKey
	priv   ed25519.PrivateKey
	hub    *Hub
	blobs  blobs.Store // Speicher für Anhänge (ADR 0009); leer = Anhänge aus
	clock  func() time.Time

	// Uploads, die gerade laufen (Datei wird gespeichert, Zeile noch nicht eingetragen), je Konto. Sie zählen zur Grenze
	// MaxPendingUploads, sonst sähen gleichzeitige Uploads alle denselben Zählerstand (Prüfbericht A1). Dasselbe gilt
	// für inflightBytes und das Tageskontingent (Prüfbericht M2): die Bytes laufender Uploads zählen schon mit, bevor
	// die Zeile existiert, sonst könnten viele gleichzeitige Uploads das Kontingent gemeinsam überschreiten.
	uploadMu      sync.Mutex
	inflight      map[int64]int
	inflightBytes map[int64]int64

	// attachQuotaBytes ist das Tageskontingent je Konto (0 = kein Kontingent, siehe SetAttachLimits);
	// attachMinFreeBytes ist der Mindest-Freispeicher im Datenverzeichnis, unterhalb dessen Uploads mit
	// ErrInsufficientStorage abgelehnt werden (Prüfbericht M2).
	attachQuotaBytes   int64
	attachMinFreeBytes uint64
}

// SetAttachLimits setzt das Tageskontingent je Konto und den Mindest-Freispeicher (Prüfbericht M2,
// Standardwerte in internal/config/register.go). quotaBytes <= 0 bedeutet „kein Kontingent“.
func (s *Service) SetAttachLimits(quotaBytes int64, minFreeBytes uint64) {
	s.attachQuotaBytes = quotaBytes
	s.attachMinFreeBytes = minFreeBytes
}

func (s *Service) now() time.Time {
	if s.clock != nil {
		return s.clock()
	}
	return time.Now()
}

// SetClock ersetzt die Uhr (für Tests der Link-Frist).
func (s *Service) SetClock(f func() time.Time) { s.clock = f }

// New lädt den Signaturschlüssel des Servers oder erzeugt ihn beim ersten Start.
func New(ctx context.Context, d *db.DB, serverName string) (*Service, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	// Gleichzeitige Starts: Die erste Zeile gewinnt, alle lesen danach dieselbe.
	if _, err := d.Pool.Exec(ctx, `INSERT INTO server_keys (id, public_key, private_key) VALUES (1, $1, $2) ON CONFLICT (id) DO NOTHING`, []byte(pub), []byte(priv)); err != nil {
		return nil, fmt.Errorf("Server-Schlüssel anlegen: %w", err)
	}
	var p, k []byte
	if err := d.Pool.QueryRow(ctx, `SELECT public_key, private_key FROM server_keys WHERE id = 1`).Scan(&p, &k); err != nil {
		return nil, fmt.Errorf("Server-Schlüssel lesen: %w", err)
	}
	if len(p) != ed25519.PublicKeySize || len(k) != ed25519.PrivateKeySize {
		return nil, errors.New("Server-Schlüssel in der Datenbank hat falsche Länge")
	}
	priv = ed25519.PrivateKey(k)
	if !priv.Public().(ed25519.PublicKey).Equal(ed25519.PublicKey(p)) {
		return nil, errors.New("Server-Schlüssel in der Datenbank ist in sich widersprüchlich")
	}
	return &Service{db: d, server: serverName, pub: ed25519.PublicKey(p), priv: priv, hub: NewHub()}, nil
}

// PublicKey ist der öffentliche Schlüssel, mit dem Ereignisse dieses Servers geprüft werden.
func (s *Service) PublicKey() ed25519.PublicKey { return s.pub }

// MediaSigningKey leitet aus dem Serverschlüssel einen eigenen Schlüssel für Fähigkeits-Token des
// Medienservers ab (N5, ADR 0010). Dasselbe Verfahren wie bei den Anhang-Links (attach.go): ein HMAC-
// Namensraum, keine Wiederverwendung des rohen Signaturschlüssels. Der Medienserver bekommt nur diese
// rohen Bytes, keinen Datenbankzugriff: Er prüft Token, kennt aber keine Konten (Plan 4.6).
func (s *Service) MediaSigningKey() []byte {
	h := sha256.New()
	h.Write([]byte("speakeasy-media-token|"))
	h.Write(s.priv.Seed())
	return h.Sum(nil)
}

// Hub liefert den Weckruf für neue Ereignisse.
func (s *Service) Hub() *Hub { return s.hub }

// Hub weckt wartende Verbindungen. Er trägt keine Daten: Wer geweckt wird, liest aus der Datenbank.
// Ein verlorener Weckruf kostet deshalb höchstens Verzögerung, nie ein Ereignis.
type Hub struct {
	mu   sync.Mutex
	subs map[chan struct{}]struct{}
}

// NewHub erzeugt einen Hub.
func NewHub() *Hub { return &Hub{subs: map[chan struct{}]struct{}{}} }

// Subscribe meldet einen Wartenden an. cancel muss aufgerufen werden.
func (h *Hub) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs, ch)
		h.mu.Unlock()
	}
}

// Notify weckt alle Wartenden.
func (h *Hub) Notify() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- struct{}{}:
		default: // es ist schon ein Weckruf offen
		}
	}
}

// Actor ist, wer handelt (aus der Sitzung).
type Actor struct {
	UserID    int64
	Username  string
	Role      string
	SessionID int64
	Agent     bool // true: ein Agenten-Konto handelt (Agenten S1, Vertrag A3), nicht ein Mensch
}

func (a Actor) subject() rights.Subject {
	return rights.Subject{UserID: a.UserID, Role: a.Role, Agent: a.Agent}
}

func (s *Service) senderID(a Actor) string { return "@" + a.Username + ":" + s.server }

// deviceID leitet eine Gerätekennung aus der Sitzung ab. Sie verrät keine laufende Nummer, weil der
// geheime Schlüssel des Servers mit eingeht.
func (s *Service) deviceID(sessionID int64) string {
	h := sha256.New()
	h.Write(s.priv.Seed())
	fmt.Fprintf(h, "|device|%d", sessionID)
	return "D" + hex.EncodeToString(h.Sum(nil)[:8])
}

// ---- Eingaben ----

func validateName(name string) (string, error) {
	name = strings.TrimSpace(name)
	n := utf8.RuneCountInString(name)
	if n < 1 || n > MaxNameRunes {
		return "", ErrInput{"name", "invalid_name", fmt.Sprintf("Der Raumname muss 1 bis %d Zeichen lang sein.", MaxNameRunes)}
	}
	for _, r := range name {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return "", ErrInput{"name", "invalid_name", "Der Raumname darf keine Steuerzeichen enthalten."}
		}
	}
	return name, nil
}

func validTxn(t string) bool {
	if t == "" || len(t) > MaxTxnLen {
		return false
	}
	for _, c := range t {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// parsed ist ein geprüfter Inhalt eines Ereignisses, das ein Client senden darf.
type parsed struct {
	canon      json.RawMessage
	threadRoot string   // nur bei einer Antwort im Faden
	target     string   // nur bei Bearbeiten und Löschen
	mentions   []string // Kennungen @name:server der Erwähnten (nur bei Nachrichten)
	attach     []AttachmentRef
	mlsEpoch   uint64 // nur bei enc="mls": Epoche aus dem Klartext-Kopf des Ciphertexts (Vertrag Abschnitt 3)
}

func strictDecode(raw json.RawMessage, v any) error {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); err == nil {
		return errors.New("Rest nach dem Dokument")
	}
	return nil
}

func checkBody(body *string) error {
	if body == nil {
		return ErrInput{"content", "invalid_content", "Eine Nachricht braucht das Feld body (Text)."}
	}
	if strings.TrimSpace(*body) == "" {
		return ErrInput{"content", "empty_body", "Die Nachricht ist leer."}
	}
	if len(*body) > MaxBodyBytes {
		return ErrInput{"content", "body_too_long", fmt.Sprintf("Die Nachricht ist länger als %d Bytes.", MaxBodyBytes)}
	}
	return nil
}

// mentionRE ist die Form einer Erwähnung: eine Benutzerkennung @name:servername.
var mentionRE = regexp.MustCompile(`^@([a-z0-9][a-z0-9._-]{2,31}):(.+)$`)

// MaxMentions ist die größte Zahl von Erwähnungen in einer Nachricht.
const MaxMentions = 20

// checkMentions prüft die Form der Erwähnungen. Der Text der Nachricht muss jede erwähnte Person als
// @name enthalten: Wer nur ohne sichtbaren Hinweis „anklingelt“, wird abgelehnt.
func checkMentions(body string, ms []string) error {
	if len(ms) > MaxMentions {
		return ErrInput{"content", "too_many_mentions", fmt.Sprintf("Eine Nachricht darf höchstens %d Personen erwähnen.", MaxMentions)}
	}
	seen := map[string]bool{}
	lower := strings.ToLower(body)
	for _, id := range ms {
		m := mentionRE.FindStringSubmatch(id)
		if m == nil || seen[id] {
			return ErrInput{"content", "invalid_mentions", "mentions enthält eine ungültige oder doppelte Kennung (erwartet @name:servername)."}
		}
		seen[id] = true
		if !strings.Contains(lower, "@"+m[1]) {
			return ErrInput{"content", "mention_not_in_body", "Eine erwähnte Person muss im Text als @name vorkommen."}
		}
	}
	return nil
}

// checkContent prüft Typ und Inhalt eines Ereignisses, das ein Client senden darf, und liefert die
// kanonische Form des Inhalts. Unbekannte Typen und Felder sind verboten.
func checkContent(typ string, raw json.RawMessage) (parsed, error) {
	var p parsed
	switch typ {
	case TypeMessage:
		var m struct {
			Body       *string         `json:"body"`
			ThreadRoot *string         `json:"thread_root"`
			Mentions   []string        `json:"mentions"`
			Attach     []AttachmentRef `json:"attachments"`
		}
		if err := strictDecode(raw, &m); err != nil {
			return p, ErrInput{"content", "invalid_content", "Eine Nachricht braucht das Feld body (Text) und darf nur body, thread_root, mentions und attachments enthalten."}
		}
		if err := checkAttachmentRefs(m.Attach); err != nil {
			return p, err
		}
		p.attach = m.Attach
		// Mit Anhang darf der Text leer sein (nur eine Datei senden); ohne Anhang nicht.
		if len(m.Attach) > 0 && m.Body != nil && strings.TrimSpace(*m.Body) == "" {
			if len(*m.Body) > MaxBodyBytes {
				return p, ErrInput{"content", "body_too_long", "Die Nachricht ist zu lang."}
			}
		} else if err := checkBody(m.Body); err != nil {
			return p, err
		}
		if err := checkMentions(*m.Body, m.Mentions); err != nil {
			return p, err
		}
		p.mentions = m.Mentions
		if m.ThreadRoot != nil {
			if !threadRootRE.MatchString(*m.ThreadRoot) {
				return p, ErrInput{"content", "invalid_thread_root", "thread_root muss eine Ereigniskennung sein."}
			}
			p.threadRoot = *m.ThreadRoot
		}
	case TypeEdit:
		var m struct {
			Target *string `json:"target"`
			Body   *string `json:"body"`
		}
		if err := strictDecode(raw, &m); err != nil || m.Target == nil {
			return p, ErrInput{"content", "invalid_content", "Eine Bearbeitung braucht genau die Felder target und body."}
		}
		if !threadRootRE.MatchString(*m.Target) {
			return p, ErrInput{"content", "invalid_target", "target muss eine Ereigniskennung sein."}
		}
		if err := checkBody(m.Body); err != nil {
			return p, err
		}
		p.target = *m.Target
	case TypeDelete:
		var m struct {
			Target *string `json:"target"`
		}
		if err := strictDecode(raw, &m); err != nil || m.Target == nil {
			return p, ErrInput{"content", "invalid_content", "Eine Löschung braucht genau das Feld target."}
		}
		if !threadRootRE.MatchString(*m.Target) {
			return p, ErrInput{"content", "invalid_target", "target muss eine Ereigniskennung sein."}
		}
		p.target = *m.Target
	default:
		return p, ErrInput{"type", "unknown_type", "Diesen Ereignistyp kann ein Client nicht senden."}
	}
	c, err := events.Canonical(raw)
	if err != nil {
		return p, ErrInput{"content", "invalid_content", "Der Inhalt enthält Zeichen oder Zahlen, die nicht erlaubt sind."}
	}
	p.canon = c
	return p, nil
}

// ---- Räume ----

// CreateRoom legt einen Raum an. Das Ereignis room.created.v1 ist seq 1.
//
// e2e ist M2 S3 (Vertrag Abschnitt 1): nur bei visibility=private erlaubt (sonst ErrInput, Feld
// "e2e"); setzt mls_enabled. Die Prüfung "Sitzung mit registriertem Gerät" (403 device_required,
// Vertrag Abschnitt 4: "sonst gäbe es niemanden, der die Gruppe gründen kann") macht der Aufrufer
// (httpapi, wie bei POST …/mls/commits), nicht dieses Paket — rooms kennt internal/e2e nicht direkt.
//
// kind ist "" oder rights.KindRoom (Standard, normaler Text-Raum) oder rights.KindVoice (M3 S1,
// Vertrag Abschnitt 1, Sprachkanäle S2 Abschnitt B): ein Sprachkanal hat KEIN Ereignis
// room.created.v1-Kette für Nachrichten (SendEnc lehnt mit ErrNotATextRoom ab) und ist seit S2 auch
// mit visibility=private erlaubt (Mitgliederverwaltung wie bei privaten Räumen, s.u.). e2e bleibt bei
// Sprachkanälen in jedem Fall abgelehnt (oben, vor dieser Prüfung): Ton ist ohnehin nicht E2E.
func (s *Service) CreateRoom(ctx context.Context, a Actor, name, visibility, kind string, e2e bool) (Room, error) {
	if d := rights.Can(a.subject(), rights.RoomCreate, rights.Resource{}); !d.Allowed {
		return Room{}, ErrForbidden{d.Reason}
	}
	name, err := validateName(name)
	if err != nil {
		return Room{}, err
	}
	if visibility != rights.VisCommunity && visibility != rights.VisPrivate {
		return Room{}, ErrInput{"visibility", "invalid_visibility", "Die Sichtbarkeit muss community oder private sein."}
	}
	if kind == "" {
		kind = rights.KindRoom
	}
	if kind != rights.KindRoom && kind != rights.KindVoice {
		return Room{}, ErrInput{"kind", "invalid_input", "kind muss room oder voice sein."}
	}
	if kind == rights.KindVoice && e2e {
		return Room{}, ErrInput{"e2e", "invalid_input", "Sprachkanäle sind nicht Ende-zu-Ende verschlüsselt (der Ton läuft immer über den Medienserver)."}
	}
	if e2e && visibility != rights.VisPrivate {
		return Room{}, ErrInput{"e2e", "invalid_input", "Ende-zu-Ende-Verschlüsselung geht nur bei visibility private."}
	}
	rid, err := ids.NewRoom(s.server)
	if err != nil {
		return Room{}, err
	}
	var r Room
	err = pgx.BeginFunc(ctx, s.db.Pool, func(tx pgx.Tx) error {
		r = Room{RoomID: rid.String(), Name: name, Visibility: visibility, Kind: kind, MLSEnabled: e2e}
		if err := tx.QueryRow(ctx, `INSERT INTO rooms (room_id, name, visibility, kind, created_by, mls_enabled) VALUES ($1,$2,$3,$4,$5,$6)
			RETURNING id, (extract(epoch from created_at)*1000)::bigint`, r.RoomID, name, visibility, kind, a.UserID, e2e).Scan(&r.pk, &r.CreatedAt); err != nil {
			return err
		}
		if visibility == rights.VisPrivate {
			// Wer einen privaten Raum anlegt, ist Mitglied; sonst könnte er ihn selbst nicht sehen.
			if _, err := tx.Exec(ctx, `INSERT INTO room_members (room_pk, user_id) VALUES ($1,$2)`, r.pk, a.UserID); err != nil {
				return err
			}
		}
		content, _ := json.Marshal(map[string]string{"name": name, "visibility": visibility})
		canon, err := events.Canonical(content)
		if err != nil {
			return err
		}
		_, err = s.appendTx(ctx, tx, &r, a, TypeRoomCreated, events.EncClear, canon, meta{})
		return err
	})
	if err != nil {
		return Room{}, err
	}
	s.hub.Notify()
	return r, nil
}

// roomLookup liest einen Raum samt Mitgliedschaft. forUpdate sperrt die Raumzeile.
func (s *Service) roomLookup(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, roomID string, userID int64, forUpdate bool) (Room, bool, error) {
	var r Room
	sql := `SELECT id, room_id, name, visibility, kind, (extract(epoch from created_at)*1000)::bigint, last_seq, mls_enabled,
	        EXISTS (SELECT 1 FROM room_members m WHERE m.room_pk = rooms.id AND m.user_id = $2)
	        FROM rooms WHERE room_id = $1`
	if forUpdate {
		sql += ` FOR UPDATE`
	}
	var member bool
	err := q.QueryRow(ctx, sql, roomID, userID).Scan(&r.pk, &r.RoomID, &r.Name, &r.Visibility, &r.Kind, &r.CreatedAt, &r.LastSeq, &r.MLSEnabled, &member)
	if errors.Is(err, pgx.ErrNoRows) {
		return Room{}, false, ErrNotFound
	}
	return r, member, err
}

// Get liefert einen Raum, wenn der Handelnde ihn lesen darf.
func (s *Service) Get(ctx context.Context, a Actor, roomID string) (Room, error) {
	r, member, err := s.roomLookup(ctx, s.db.Pool, roomID, a.UserID, false)
	if err != nil {
		return Room{}, err
	}
	if d := rights.Can(a.subject(), rights.RoomRead, resource(r, member)); !d.Allowed {
		return Room{}, ErrForbidden{d.Reason}
	}
	r.Member = member
	return r, nil
}

func resource(r Room, member bool) rights.Resource {
	return rights.Resource{Exists: true, Visibility: r.Visibility, IsMember: member, Kind: r.Kind, MLSEnabled: r.MLSEnabled}
}

// List liefert die Räume, die der Handelnde lesen darf. Die Entscheidung trifft allein rights.Can;
// die Abfrage liefert nur die Tatsachen (Sichtbarkeit, Mitgliedschaft). Bei sehr vielen Räumen
// wäre ein Filter in der Datenbank schneller; für eine Community genügt dies und es gibt nur eine Regel.
func (s *Service) List(ctx context.Context, a Actor) ([]Room, error) {
	rows, err := s.db.Pool.Query(ctx, `
		SELECT id, room_id, name, visibility, kind, (extract(epoch from created_at)*1000)::bigint, last_seq, mls_enabled,
		       EXISTS (SELECT 1 FROM room_members m WHERE m.room_pk = rooms.id AND m.user_id = $1),
		       (SELECT u.username || ':' || u.display_name FROM room_members m JOIN users u ON u.id = m.user_id
		         WHERE m.room_pk = rooms.id AND rooms.kind = 'dm' AND m.user_id <> $1 LIMIT 1)
		FROM rooms ORDER BY id`, a.UserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Room
	for rows.Next() {
		var r Room
		var member bool
		var peer *string
		if err := rows.Scan(&r.pk, &r.RoomID, &r.Name, &r.Visibility, &r.Kind, &r.CreatedAt, &r.LastSeq, &r.MLSEnabled, &member, &peer); err != nil {
			return nil, err
		}
		if rights.Can(a.subject(), rights.RoomRead, resource(r, member)).Allowed {
			r.Member = member
			if peer != nil {
				name, display, _ := strings.Cut(*peer, ":")
				r.Peer = &Peer{ID: "@" + name + ":" + s.server, Username: name, DisplayName: display}
			}
			out = append(out, r)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	return out, s.fillUnread(ctx, a, out)
}

// CountRooms liefert die Zahl der Räume (für GET /api/v1/admin/status, Verwaltungs-Schnittstelle).
func (s *Service) CountRooms(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.Pool.QueryRow(ctx, "SELECT count(*) FROM rooms").Scan(&n)
	return n, err
}

// FreeDataBytes liefert den freien Speicherplatz im Datenverzeichnis (derselbe Speicher wie für
// Anhänge, siehe SetBlobs). Ohne eingerichteten Speicher (Anhänge aus) ok=false.
func (s *Service) FreeDataBytes() (free uint64, ok bool) {
	if s.blobs == nil {
		return 0, false
	}
	n, err := s.blobs.FreeBytes()
	if err != nil {
		return 0, false
	}
	return n, true
}

// AddMember trägt ein Konto in die Mitgliederliste eines privaten Raums ein.
func (s *Service) AddMember(ctx context.Context, a Actor, roomID, username string) error {
	return s.changeMember(ctx, a, roomID, username, true)
}

// RemoveMember entfernt ein Konto aus der Mitgliederliste eines privaten Raums.
func (s *Service) RemoveMember(ctx context.Context, a Actor, roomID, username string) error {
	return s.changeMember(ctx, a, roomID, username, false)
}

// MaxMLSMembers ist die größte Mitgliederzahl in einem mls_enabled-Raum (Vertrag M2 S3 Abschnitt 4):
// Ein Add-Commit und seine Welcomes wachsen mit der Mitgliederzahl; 50 ist ein großzügiger, aber
// endlicher Rahmen, keine MLS-Grenze.
const MaxMLSMembers = 50

func (s *Service) changeMember(ctx context.Context, a Actor, roomID, username string, add bool) error {
	r, member, err := s.roomLookup(ctx, s.db.Pool, roomID, a.UserID, false)
	if errors.Is(err, ErrNotFound) {
		// Wer nicht verwalten darf, bekommt auch bei einem fremden Raum 403 und lernt nichts über seine Existenz.
		if d := rights.Can(a.subject(), rights.RoomManage, rights.Resource{}); d.Reason == "owner_only" {
			return ErrForbidden{d.Reason}
		}
		return err
	}
	if err != nil {
		return err
	}
	if d := rights.Can(a.subject(), rights.RoomManage, resource(r, member)); !d.Allowed {
		return ErrForbidden{d.Reason}
	}
	if r.Visibility != rights.VisPrivate {
		return ErrInput{"room", "not_private", "Nur private Räume haben eine Mitgliederliste."}
	}
	var uid int64
	err = s.db.Pool.QueryRow(ctx, `SELECT id FROM users WHERE username = $1 AND disabled_at IS NULL`, strings.ToLower(strings.TrimSpace(username))).Scan(&uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnknown
	}
	if err != nil {
		return err
	}
	if err := s.changeMemberTx(ctx, a, &r, uid, username, add); err != nil {
		return err
	}
	s.hub.Notify() // offene Verbindungen prüfen ihre Rechte neu
	return nil
}

// changeMemberTx trägt uid in room_members ein oder aus und schreibt bei einem mls_enabled-Raum
// zusätzlich room.member.v1 in DERSELBEN Transaktion (Vertrag M2 S3 Abschnitt 2: "schreibt dabei
// zusätzlich ein Klartext-Ereignis"). Die Raumzeile wird dafür gesperrt (FOR UPDATE, wie bei SendEnc/
// AddMLSCommit): Die 50er-Grenze (Abschnitt 4) braucht eine konsistente Zählung ohne Wettlauf.
func (s *Service) changeMemberTx(ctx context.Context, a Actor, r *Room, uid int64, username string, add bool) error {
	return pgx.BeginFunc(ctx, s.db.Pool, func(tx pgx.Tx) error {
		// Erneut lesen UNTER der Sperre: r kommt aus einer ungesperrten Abfrage des Aufrufers
		// (changeMember prüft Rechte vor der Sperre, wie überall in diesem Paket), mls_enabled und
		// last_seq müssen aber der frischeste Stand sein.
		locked, _, err := s.roomLookup(ctx, tx, r.RoomID, a.UserID, true)
		if err != nil {
			return err
		}
		*r = locked
		if add {
			var already bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM room_members WHERE room_pk = $1 AND user_id = $2)`, r.pk, uid).Scan(&already); err != nil {
				return err
			}
			if r.MLSEnabled && !already {
				var n int
				if err := tx.QueryRow(ctx, `SELECT count(*) FROM room_members WHERE room_pk = $1`, r.pk).Scan(&n); err != nil {
					return err
				}
				if n >= MaxMLSMembers {
					return ErrInput{"username", "too_many_members", fmt.Sprintf("Ein Ende-zu-Ende-Raum hat höchstens %d Mitglieder.", MaxMLSMembers)}
				}
			}
		}
		// Nur eine echte Änderung schreibt room.member.v1. Sonst würde z. B. das Entfernen eines
		// Nicht-Mitglieds die Sendesperre (membership_pending) setzen, die kein Commit je quittieren
		// kann, weil es in der MLS-Gruppe nichts zu entfernen gibt.
		var changed bool
		if add {
			tag, err := tx.Exec(ctx, `INSERT INTO room_members (room_pk, user_id, joined_seq)
				SELECT $1, $2, last_seq FROM rooms WHERE id = $1 ON CONFLICT DO NOTHING`, r.pk, uid)
			if err != nil {
				return err
			}
			changed = tag.RowsAffected() > 0
		} else {
			tag, err := tx.Exec(ctx, `DELETE FROM room_members WHERE room_pk = $1 AND user_id = $2`, r.pk, uid)
			if err != nil {
				return err
			}
			changed = tag.RowsAffected() > 0
			if changed {
				// Verlaufssicherung (M2 S5, Vertrag Abschnitt 10a): Entfernt aus einem Raum räumt der
				// Server die Sicherungsdatensätze DIESES Kontos für DIESEN Raum ab — ohne Mitgliedschaft
				// darf das Konto den Raum nicht mehr lesen (room.read), die Sicherung wäre toter Speicher.
				if _, err := tx.Exec(ctx, `DELETE FROM e2e_backup_records WHERE user_id = $1 AND room_pk = $2`, uid, r.pk); err != nil {
					return err
				}
			}
		}
		if r.MLSEnabled && changed {
			if err := s.appendMemberEventTx(ctx, tx, r, a, username, add); err != nil {
				return err
			}
		}
		return nil
	})
}

// Leave entfernt den Handelnden selbst aus der Mitgliederliste eines privaten Raums (Vertrag M2 S3
// Abschnitt 5: "POST /api/v1/rooms/{room}/leave", Recht: Mitglied, jede Rolle). Nur in privaten
// Räumen, die keine DM sind (eine DM verlässt man nicht, man löscht sie — nicht Teil dieses
// Vertrags; ein Community-Raum kennt kein Verlassen, ADR 0004 unverändert). Schreibt bei einem
// mls_enabled-Raum zusätzlich room.member.v1 removed, wie eine Entfernung durch den Besitzer.
func (s *Service) Leave(ctx context.Context, a Actor, roomID string) error {
	r, member, err := s.roomLookup(ctx, s.db.Pool, roomID, a.UserID, false)
	if err != nil {
		return err
	}
	if r.Visibility != rights.VisPrivate || r.Kind == rights.KindDM {
		return ErrInput{"room", "invalid_input", "Nur private Räume (keine Direktnachrichten) lassen sich verlassen."}
	}
	if !member {
		return ErrForbidden{"not_member"}
	}
	if err := s.changeMemberTx(ctx, a, &r, a.UserID, a.Username, false); err != nil {
		return err
	}
	s.hub.Notify()
	return nil
}

// appendMemberEventTx schreibt room.member.v1 (Vertrag M2 S3 Abschnitt 2: {"username":"…","change":
// "added"|"removed"}, enc="clear" auch in einem verschlüsselten Raum — Mitgliedschaft ist keine
// vertrauliche Information gegenüber den Mitgliedern selbst).
func (s *Service) appendMemberEventTx(ctx context.Context, tx pgx.Tx, r *Room, a Actor, username string, add bool) error {
	change := "added"
	if !add {
		change = "removed"
	}
	content, err := json.Marshal(map[string]string{"username": username, "change": change})
	if err != nil {
		return err
	}
	canon, err := events.Canonical(content)
	if err != nil {
		return err
	}
	_, err = s.appendTx(ctx, tx, r, a, TypeRoomMember, events.EncClear, canon, meta{})
	return err
}

// ---- Ereignisse ----

// Appended ist das Ergebnis von Send.
type Appended struct {
	Event     events.Event
	Duplicate bool // dieselbe txn_id war schon verarbeitet; das Ereignis ist das ursprüngliche
}

// meta sind die Spalten, die neben dem Inhalt abgelegt werden.
type meta struct{ txn, threadRoot, target string }

// Send schreibt ein Ereignis in einen Klartext-Raum (enc="clear"). Wie SendEnc, mit enc fest auf
// EncClear — für jeden Aufrufer unverändert, der M2 S2 (Verschlüsselung) nicht kennt.
func (s *Service) Send(ctx context.Context, a Actor, roomID, typ string, content json.RawMessage, txn string) (Appended, error) {
	return s.SendEnc(ctx, a, roomID, typ, events.EncClear, content, txn)
}

// SendEnc schreibt ein Ereignis in einen Raum: eine Nachricht (auch als Antwort in einem Faden), eine
// Bearbeitung oder eine Löschung. Dieselbe txn_id desselben Kontos im selben Raum erzeugt genau ein
// Ereignis (T12). Eine txn_id ist Pflicht.
//
// enc ist "clear" oder "mls" (Vertrag M2 S2 Abschnitt 3/4): Ein mls_enabled-Raum nimmt nur enc="mls"
// an (sonst 400 encryption_required), ein normaler Raum nur enc="clear" (sonst 400
// encryption_not_enabled) — es gibt pro Raum nie eine Mischung. Bei enc="mls" ist content
// {"ciphertext":"<base64url>"}; der Server prüft nur Form (lesbare PrivateMessage,
// content_type=application, group_id=room_id, Epoche im Kopf gleich current_epoch der Gruppe, sonst
// 409 epoch_conflict), nicht den Inhalt. Erwähnungen werden in mls_enabled-Räumen nicht ausgewertet
// (Vertrag Abschnitt 3: "keine serverseitig geprüften und gezählten Erwähnungen").
func (s *Service) SendEnc(ctx context.Context, a Actor, roomID, typ, enc string, content json.RawMessage, txn string) (Appended, error) {
	if !validTxn(txn) {
		return Appended{}, ErrInput{"txn_id", "invalid_txn_id", "Die txn_id ist Pflicht: 1 bis 64 Zeichen aus a–z, A–Z, 0–9, _ und -."}
	}
	if enc != events.EncClear && enc != events.EncMLS {
		return Appended{}, ErrInput{"enc", "invalid_input", `enc muss "clear" oder "mls" sein.`}
	}
	isMessageType := typ == TypeMessage || typ == TypeEdit || typ == TypeDelete
	var p parsed
	var err error
	if enc == events.EncMLS && isMessageType {
		p, err = checkMLSContent(typ, roomID, content)
	} else {
		p, err = checkContent(typ, content)
	}
	if err != nil {
		return Appended{}, err
	}
	var out Appended
	var dropped []string
	err = pgx.BeginFunc(ctx, s.db.Pool, func(tx pgx.Tx) error {
		r, member, err := s.roomLookup(ctx, tx, roomID, a.UserID, true)
		if err != nil {
			return err
		}
		if d := rights.Can(a.subject(), rights.RoomSend, resource(r, member)); !d.Allowed {
			return ErrForbidden{d.Reason}
		}
		// Ein Sprachkanal hat keine Ereigniskette für Nachrichten (M3 S1, Vertrag Abschnitt 1): VOR
		// den MLS-Prüfungen unten, die sonst (r.MLSEnabled ist bei voice immer false) fälschlich
		// "encryption_not_enabled" meldeten statt der eigentlichen Ursache.
		if r.Kind == rights.KindVoice {
			return ErrNotATextRoom
		}
		// Pro Raum nur ein gültiger Zustand (Vertrag M2 S2 Abschnitt 4): kein stilles Zurückfallen.
		if isMessageType {
			if r.MLSEnabled && enc != events.EncMLS {
				return ErrEncryptionRequired
			}
			if !r.MLSEnabled && enc == events.EncMLS {
				return ErrNotMLSEnabled
			}
		}
		// Wiederholung? Der Raum ist gesperrt, es kann also kein Zweiter dazwischenkommen. Diese Prüfung steht
		// VOR allen Prüfungen des Ziels: Eine Wiederholung nach einer Löschung ist weiterhin eine Wiederholung.
		if old, found, err := s.byTxn(ctx, tx, r, a.UserID, txn); err != nil {
			return err
		} else if found {
			if old.Type != typ {
				return ErrInput{"txn_id", "txn_conflict", "Diese txn_id wurde schon für andere Inhalte verwendet."}
			}
			// Ein gelöschter Inhalt ist nicht mehr vergleichbar; die Sendung gilt dann als Wiederholung.
			if !old.Redacted() {
				oldCanon, cerr := events.Canonical(old.Content)
				if cerr != nil || string(oldCanon) != string(p.canon) {
					return ErrInput{"txn_id", "txn_conflict", "Diese txn_id wurde schon für andere Inhalte verwendet."}
				}
			}
			out = Appended{Event: old, Duplicate: true}
			return nil
		}
		switch typ {
		case TypeMessage:
			if p.threadRoot != "" {
				if err := s.checkThreadRoot(ctx, tx, r, p.threadRoot); err != nil {
					return err
				}
			}
		case TypeEdit, TypeDelete:
			act := rights.MessageEdit
			if typ == TypeDelete {
				act = rights.MessageDelete
			}
			if err := s.checkTarget(ctx, tx, a, r, member, p.target, act); err != nil {
				return err
			}
		}
		// Epoche einer mls-Nachricht muss die GÜLTIGE sein (Vertrag Abschnitt 3: "gleich current_epoch,
		// sonst 409 epoch_conflict"). Erst HIER geprüft (nicht in checkMLSContent), weil current_epoch
		// erst nach der Raumsperre oben sicher aktuell ist (dieselbe Zeilensperre wie bei AddMLSCommit).
		// Dieselbe Sperre/Abfrage prüft auch membership_pending (M2 S3 Abschnitt 3): Solange die
		// seq der letzten room.member.v1-Entfernung in diesem Raum größer als acked_member_seq ist,
		// lehnt der Server chat.* mit enc=mls ab (409 membership_pending) — Commits selbst sind davon
		// nicht betroffen (AddMLSCommit prüft das nicht, sonst ließe sich die Sperre nie auflösen).
		if enc == events.EncMLS && isMessageType {
			var current, acked int64
			err := tx.QueryRow(ctx, `SELECT current_epoch, acked_member_seq FROM mls_groups WHERE room_pk = $1`, r.pk).Scan(&current, &acked)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					current, acked = 0, 0 // noch keine Gruppe: Nachrichten vor dem ersten Commit sind nicht möglich, aber der Fehler bleibt epoch_conflict statt eines internen Fehlers
				} else {
					return err
				}
			}
			var lastRemoved int64
			err = tx.QueryRow(ctx, `SELECT seq FROM events WHERE room_pk = $1 AND type = $2 AND content::jsonb->>'change' = 'removed' ORDER BY seq DESC LIMIT 1`, r.pk, TypeRoomMember).Scan(&lastRemoved)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if lastRemoved > acked {
				return ErrMembershipPending
			}
			if p.mlsEpoch != uint64(current) {
				return ErrEpochConflictWith{CurrentEpoch: current}
			}
		}
		ev, err := s.appendTx(ctx, tx, &r, a, typ, enc, p.canon, meta{txn: txn, threadRoot: p.threadRoot, target: p.target})
		if err != nil {
			return err
		}
		if typ == TypeMessage && len(p.attach) > 0 {
			if err := s.linkAttachments(ctx, tx, r, a, ev.Seq, p.attach); err != nil {
				return err
			}
		}
		if typ == TypeMessage && len(p.mentions) > 0 {
			if err := s.recordMentions(ctx, tx, r, a, ev.Seq, p.mentions); err != nil {
				return err
			}
		}
		if typ == TypeDelete {
			// Die Erwähnungen einer gelöschten Nachricht zählen nicht mehr (ADR 0006).
			if _, err := tx.Exec(ctx, `DELETE FROM event_mentions WHERE room_pk = $1 AND seq = (SELECT seq FROM events WHERE room_pk = $1 AND event_id = $2)`, r.pk, p.target); err != nil {
				return err
			}
			// Die Anhänge der Nachricht verschwinden mit ihr; die Dateien löscht Send nach dem Festschreiben (ADR 0009).
			ids, err := s.dropAttachmentsOf(ctx, tx, r, p.target)
			if err != nil {
				return err
			}
			dropped = ids
			// Den Inhalt der Nachricht und aller ihrer Bearbeitungen wirklich entfernen (ADR 0005). Kennung,
			// Signatur, Hash und Kette bleiben; die Datenbank erzwingt, dass ein geschwärztes Ereignis leer ist.
			if _, err := tx.Exec(ctx, `UPDATE events SET content = '{}', content_salt = ''
				WHERE room_pk = $1 AND (event_id = $2 OR (type = $3 AND target = $2))`, r.pk, p.target, TypeEdit); err != nil {
				return err
			}
			// Verlaufssicherung (M2 S5, Vertrag Abschnitt 3.3): Löschen entfernt die Sicherungsdatensätze
			// ALLER Konten für diese Nachricht in derselben Transaktion — sonst bliebe der Text bei jedem
			// liegen, dessen Geräte die Löschung nie mitbekommen (offline, entfernt).
			if err := e2e.DeleteBackupRecordsForEvent(ctx, tx, r.pk, p.target); err != nil {
				return err
			}
		}
		out = Appended{Event: ev}
		return nil
	})
	if err != nil {
		return Appended{}, err
	}
	for _, id := range dropped {
		if s.blobs != nil {
			_ = s.blobs.Delete(id) // bleibt eine Datei übrig, räumt CleanupOrphans sie später weg
		}
	}
	if !out.Duplicate {
		s.hub.Notify()
	}
	return out, nil
}

// checkThreadRoot prüft die Ursprungsnachricht eines Fadens: gleicher Raum, Textnachricht, selbst keine
// Antwort, nicht gelöscht.
func (s *Service) checkThreadRoot(ctx context.Context, tx pgx.Tx, r Room, root string) error {
	var typ, salt, rootOf string
	err := tx.QueryRow(ctx, `SELECT type, content_salt, thread_root FROM events WHERE room_pk = $1 AND event_id = $2`, r.pk, root).Scan(&typ, &salt, &rootOf)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && typ != TypeMessage) {
		return ErrInput{"content", "thread_root_not_found", "Die Nachricht, auf die du antworten möchtest, gibt es in diesem Raum nicht."}
	}
	if err != nil {
		return err
	}
	if rootOf != "" {
		return ErrInput{"content", "thread_root_is_reply", "Auf eine Antwort lässt sich nicht antworten; antworte auf die Ursprungsnachricht des Fadens."}
	}
	if salt == "" {
		return ErrInput{"content", "thread_root_deleted", "Die Nachricht, auf die du antworten möchtest, wurde gelöscht."}
	}
	return nil
}

// checkTarget prüft das Ziel einer Bearbeitung oder Löschung und die Berechtigung dazu.
func (s *Service) checkTarget(ctx context.Context, tx pgx.Tx, a Actor, r Room, member bool, target, act string) error {
	var typ, salt string
	var sender int64
	err := tx.QueryRow(ctx, `SELECT type, content_salt, sender_id FROM events WHERE room_pk = $1 AND event_id = $2`, r.pk, target).Scan(&typ, &salt, &sender)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && typ != TypeMessage) {
		return ErrInput{"content", "target_not_found", "Diese Nachricht gibt es in diesem Raum nicht."}
	}
	if err != nil {
		return err
	}
	res := resource(r, member)
	res.IsAuthor = sender == a.UserID
	// Agenten S1-Nachtrag "agent-loeschen": Ein Mensch darf die Nachrichten seiner eigenen Agenten
	// löschen (rights.MessageDelete prüft AuthorIsOwnAgent zusätzlich zu IsAuthor). Nur abfragen,
	// wenn der Handelnde nicht sowieso schon Verfasser ist (keine unnötige Abfrage im Normalfall).
	if !res.IsAuthor {
		var ownerID *int64
		if err := tx.QueryRow(ctx, `SELECT owner_id FROM users WHERE id = $1 AND kind = 'agent'`, sender).Scan(&ownerID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		} else if err == nil && ownerID != nil && *ownerID == a.UserID {
			res.AuthorIsOwnAgent = true
		}
	}
	if d := rights.Can(a.subject(), act, res); !d.Allowed {
		return ErrForbidden{d.Reason}
	}
	if salt == "" {
		return ErrInput{"content", "target_deleted", "Diese Nachricht wurde schon gelöscht."}
	}
	return nil
}

// appendTx hängt ein Ereignis an. Die Raumzeile muss in tx gesperrt sein (oder neu angelegt).
func (s *Service) appendTx(ctx context.Context, tx pgx.Tx, r *Room, a Actor, typ, enc string, canon json.RawMessage, m meta) (events.Event, error) {
	var prev string
	var last int64
	if err := tx.QueryRow(ctx, `SELECT last_seq, last_event_id FROM rooms WHERE id = $1`, r.pk).Scan(&last, &prev); err != nil {
		return events.Event{}, err
	}
	var ts int64
	if err := tx.QueryRow(ctx, `SELECT (extract(epoch from clock_timestamp())*1000)::bigint`).Scan(&ts); err != nil {
		return events.Event{}, err
	}
	ev := events.Event{
		RoomID: r.RoomID, Seq: last + 1, Sender: s.senderID(a), DeviceID: s.deviceID(a.SessionID), Type: typ,
		Enc: enc, TS: ts, PrevHash: prev, ThreadRoot: m.threadRoot, Target: m.target,
	}
	if err := ev.SetContent(canon); err != nil {
		return events.Event{}, err
	}
	if err := ev.Seal(s.priv); err != nil {
		return events.Event{}, err
	}
	var txn any
	if m.txn != "" {
		txn = m.txn
	}
	if _, err := tx.Exec(ctx, `INSERT INTO events (room_pk, seq, event_id, sender_id, sender, device_id, type, content, content_hash, content_salt, enc, ts_ms, prev_hash, sig, txn_id, thread_root, target)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`,
		r.pk, ev.Seq, ev.EventID, a.UserID, ev.Sender, ev.DeviceID, ev.Type, string(ev.Content), ev.ContentHash, ev.ContentSalt, ev.Enc, ev.TS, ev.PrevHash, ev.Sig,
		txn, ev.ThreadRoot, ev.Target); err != nil {
		return events.Event{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE rooms SET last_seq = $2, last_event_id = $3 WHERE id = $1`, r.pk, ev.Seq, ev.EventID); err != nil {
		return events.Event{}, err
	}
	r.LastSeq = ev.Seq
	return ev, nil
}

const eventCols = `e.seq, e.event_id, e.sender, e.device_id, e.type, e.content, e.content_hash, e.content_salt, e.enc, e.ts_ms, e.prev_hash, e.sig, e.thread_root, e.target`

func scanEvent(row pgx.Row, roomID string) (events.Event, error) {
	var ev events.Event
	var content string
	if err := row.Scan(&ev.Seq, &ev.EventID, &ev.Sender, &ev.DeviceID, &ev.Type, &content, &ev.ContentHash, &ev.ContentSalt, &ev.Enc, &ev.TS, &ev.PrevHash, &ev.Sig, &ev.ThreadRoot, &ev.Target); err != nil {
		return events.Event{}, err
	}
	ev.RoomID = roomID
	ev.Content = json.RawMessage(content)
	return ev, nil
}

func (s *Service) byTxn(ctx context.Context, tx pgx.Tx, r Room, userID int64, txn string) (events.Event, bool, error) {
	ev, err := scanEvent(tx.QueryRow(ctx, `SELECT `+eventCols+` FROM events e WHERE e.room_pk = $1 AND e.sender_id = $2 AND e.txn_id = $3`, r.pk, userID, txn), r.RoomID)
	if errors.Is(err, pgx.ErrNoRows) {
		return events.Event{}, false, nil
	}
	return ev, err == nil, err
}

// Events liefert höchstens limit Ereignisse mit seq > after, aufsteigend. Der Handelnde muss lesen dürfen.
func (s *Service) Events(ctx context.Context, a Actor, roomID string, after int64, limit int) ([]events.Event, Room, error) {
	r, err := s.Get(ctx, a, roomID)
	if err != nil {
		return nil, Room{}, err
	}
	evs, err := s.eventsAfter(ctx, r, after, limit)
	return evs, r, err
}

// EventsBefore liefert die letzten limit Ereignisse mit seq < before (before = 0: die jüngsten),
// aufsteigend sortiert. Damit lädt der Client den Verlauf rückwärts nach.
func (s *Service) EventsBefore(ctx context.Context, a Actor, roomID string, before int64, limit int) ([]events.Event, Room, error) {
	r, err := s.Get(ctx, a, roomID)
	if err != nil {
		return nil, Room{}, err
	}
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	if before <= 0 {
		before = r.LastSeq + 1
	}
	rows, err := s.db.Pool.Query(ctx, `SELECT `+eventCols+` FROM events e WHERE e.room_pk = $1 AND e.seq < $2 ORDER BY e.seq DESC LIMIT $3`, r.pk, before, limit)
	if err != nil {
		return nil, Room{}, err
	}
	defer rows.Close()
	var out []events.Event
	for rows.Next() {
		ev, err := scanEvent(rows, r.RoomID)
		if err != nil {
			return nil, Room{}, err
		}
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, Room{}, err
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, r, nil
}

func (s *Service) eventsAfter(ctx context.Context, r Room, after int64, limit int) ([]events.Event, error) {
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	rows, err := s.db.Pool.Query(ctx, `SELECT `+eventCols+` FROM events e WHERE e.room_pk = $1 AND e.seq > $2 ORDER BY e.seq LIMIT $3`, r.pk, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []events.Event
	for rows.Next() {
		ev, err := scanEvent(rows, r.RoomID)
		if err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// EventsAfter ist für den Echtzeit-Kanal: wie Events, aber für einen schon geprüften Raum.
func (s *Service) EventsAfter(ctx context.Context, r Room, after int64, limit int) ([]events.Event, error) {
	return s.eventsAfter(ctx, r, after, limit)
}

// LastSeq liest die aktuelle letzte seq eines Raums (frisch aus der Datenbank).
func (s *Service) LastSeq(ctx context.Context, roomID string) (int64, error) {
	var n int64
	err := s.db.Pool.QueryRow(ctx, `SELECT last_seq FROM rooms WHERE room_id = $1`, roomID).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	return n, err
}
