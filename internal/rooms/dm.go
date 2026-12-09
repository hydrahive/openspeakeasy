package rooms

// Direktnachrichten, Lesemarken (ungelesen) und Erwähnungen (ADR 0006).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"openspeakeasy/internal/events"
	"openspeakeasy/internal/ids"
	"openspeakeasy/internal/rights"
)

// DMName ist der Name, den eine Direktnachricht in der Datenbank trägt. Angezeigt wird das andere Konto.
const DMName = "Direktnachricht"

// MaxUserList ist die größte Zahl von Konten, die eine Suche liefert.
const MaxUserList = 20

// UserHit ist ein Konto in einer Suchantwort. Kind/Owner: Agenten S1, Vertrag A4 letzter Absatz
// ("GET /api/v1/users ... liefern zusätzlich kind ... und bei Agenten owner").
type UserHit struct {
	ID, Username, DisplayName string
	Kind                      string
	Owner                     string
}

// likeEscape macht aus Nutzereingaben ein LIKE-Muster ohne Sonderzeichen.
func likeEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// ListUsers sucht Konten nach Benutzername (Anfang) oder Anzeigename (Teilstück). Das eigene Konto fehlt.
// Mit roomID erscheinen nur Konten, die diesen Raum lesen dürfen (die Entscheidung trifft rights.Can);
// der Handelnde muss den Raum selbst lesen dürfen.
func (s *Service) ListUsers(ctx context.Context, a Actor, q, roomID string) ([]UserHit, error) {
	if d := rights.Can(a.subject(), rights.UserList, rights.Resource{}); !d.Allowed {
		return nil, ErrForbidden{d.Reason}
	}
	q = strings.ToLower(strings.TrimSpace(q))
	if len(q) > 64 {
		q = q[:64]
	}
	var room Room
	if roomID != "" {
		r, err := s.Get(ctx, a, roomID)
		if err != nil {
			return nil, err
		}
		room = r
	}
	rows, err := s.db.Pool.Query(ctx, `
		SELECT u.username, u.display_name, u.role, u.kind,
		       EXISTS (SELECT 1 FROM room_members m WHERE m.user_id = u.id AND m.room_pk = $3)
		FROM users u
		WHERE u.disabled_at IS NULL AND u.id <> $1
		  AND (u.username LIKE $2 || '%' ESCAPE '\' OR lower(u.display_name) LIKE '%' || $2 || '%' ESCAPE '\')
		ORDER BY u.username LIMIT 500`, a.UserID, likeEscape(q), room.pk)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UserHit
	for rows.Next() {
		var name, display, role, kind string
		var member bool
		if err := rows.Scan(&name, &display, &role, &kind, &member); err != nil {
			return nil, err
		}
		if roomID != "" {
			sub := rights.Subject{UserID: 1, Role: role} // nur Rolle und Mitgliedschaft zählen; die Kennung ist hier unerheblich
			if !rights.Can(sub, rights.RoomRead, resource(room, member)).Allowed {
				continue
			}
		}
		hit := UserHit{ID: "@" + name + ":" + s.server, Username: name, DisplayName: display, Kind: kind}
		// "agent" statt accounts.KindAgent: rooms importiert internal/accounts bewusst nicht (eigenes
		// Paket, keine Abhängigkeit nötig außer dieser einen Zeichenkette aus Migration 0013).
		if kind == "agent" {
			if _, owner, found := strings.Cut(name, "_von_"); found {
				hit.Owner = owner
			}
		}
		out = append(out, hit)
		if len(out) == MaxUserList {
			break
		}
	}
	return out, rows.Err()
}

func dmKey(a, b int64) string {
	if a > b {
		a, b = b, a
	}
	return strconv.FormatInt(a, 10) + ":" + strconv.FormatInt(b, 10)
}

// OpenDM liefert die Direktnachricht mit einem anderen Konto und legt sie an, falls es sie noch nicht gibt.
// Für ein Paar gibt es höchstens einen Raum, gleich wer ihn zuerst öffnet. created sagt, ob er neu ist.
// wantMLS: der Client kann Ende-zu-Ende (M2 S2) und wünscht eine verschlüsselte DM. Ohne diesen Wunsch
// bleibt eine neue DM Klartext, damit ältere Clients keine DM anlegen, in die sie nicht schreiben können.
func (s *Service) OpenDM(ctx context.Context, a Actor, username string, wantMLS bool) (Room, bool, error) {
	if d := rights.Can(a.subject(), rights.DMCreate, rights.Resource{}); !d.Allowed {
		return Room{}, false, ErrForbidden{d.Reason}
	}
	var peerID int64
	var peerName, peerDisplay string
	err := s.db.Pool.QueryRow(ctx, `SELECT id, username, display_name FROM users WHERE username = $1 AND disabled_at IS NULL`,
		strings.ToLower(strings.TrimSpace(username))).Scan(&peerID, &peerName, &peerDisplay)
	if errors.Is(err, pgx.ErrNoRows) {
		return Room{}, false, ErrUnknown
	}
	if err != nil {
		return Room{}, false, err
	}
	if peerID == a.UserID {
		return Room{}, false, ErrInput{"username", "dm_with_self", "Eine Direktnachricht braucht ein anderes Konto."}
	}
	key := dmKey(a.UserID, peerID)
	var r Room
	created := false
	err = pgx.BeginFunc(ctx, s.db.Pool, func(tx pgx.Tx) error {
		rident, err := ids.NewRoom(s.server)
		if err != nil {
			return err
		}
		rid := rident.String()
		// mls_enabled nur, wenn BEIDE Konten mindestens ein nicht widerrufenes Gerät haben (Vertrag
		// M2 S2 Abschnitt 4). Kein Import von internal/e2e nötig: die Grenze ist eine einfache
		// EXISTS-Abfrage gegen e2e_devices, direkt hier (sonst Gefahr eines Package-Zyklus).
		var mlsEnabled bool
		if wantMLS {
			if err := tx.QueryRow(ctx, `SELECT
				EXISTS (SELECT 1 FROM e2e_devices WHERE user_id = $1 AND revoked_at IS NULL)
				AND EXISTS (SELECT 1 FROM e2e_devices WHERE user_id = $2 AND revoked_at IS NULL)`,
				a.UserID, peerID).Scan(&mlsEnabled); err != nil {
				return err
			}
		}
		r = Room{RoomID: rid, Name: DMName, Visibility: rights.VisPrivate, Kind: rights.KindDM, MLSEnabled: mlsEnabled}
		var id int64
		err = tx.QueryRow(ctx, `INSERT INTO rooms (room_id, name, visibility, kind, dm_key, created_by, mls_enabled) VALUES ($1,$2,'private','dm',$3,$4,$5)
			ON CONFLICT (dm_key) WHERE dm_key IS NOT NULL DO NOTHING
			RETURNING id, (extract(epoch from created_at)*1000)::bigint`, rid, DMName, key, a.UserID, mlsEnabled).Scan(&id, &r.CreatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // gibt es schon; unten lesen
		}
		if err != nil {
			return err
		}
		r.pk = id
		created = true
		if _, err := tx.Exec(ctx, `INSERT INTO room_members (room_pk, user_id) VALUES ($1,$2), ($1,$3)`, id, a.UserID, peerID); err != nil {
			return err
		}
		content, _ := json.Marshal(map[string]string{"name": DMName, "visibility": rights.VisPrivate})
		canon, err := events.Canonical(content)
		if err != nil {
			return err
		}
		_, err = s.appendTx(ctx, tx, &r, a, TypeRoomCreated, events.EncClear, canon, meta{})
		return err
	})
	if err != nil {
		return Room{}, false, err
	}
	if !created {
		var existing string
		if err := s.db.Pool.QueryRow(ctx, `SELECT room_id FROM rooms WHERE dm_key = $1`, key).Scan(&existing); err != nil {
			return Room{}, false, err
		}
		r, err = s.Get(ctx, a, existing)
		if err != nil {
			return Room{}, false, err
		}
	} else {
		r.Member = true
		s.hub.Notify() // das andere Konto soll die neue Unterhaltung sofort in seiner Liste sehen
	}
	r.Peer = &Peer{ID: "@" + peerName + ":" + s.server, Username: peerName, DisplayName: peerDisplay}
	return r, created, nil
}

// recordMentions legt die Erwähnungen einer Nachricht ab. Jede erwähnte Person muss es geben und den Raum
// lesen dürfen; sonst wird die ganze Nachricht abgelehnt (eine Erwähnung, die niemand sieht, täuscht).
// Die eigene Person wird nicht gespeichert: Wer sich selbst erwähnt, soll keine Zahl bekommen.
func (s *Service) recordMentions(ctx context.Context, tx pgx.Tx, r Room, a Actor, seq int64, ids []string) error {
	for _, id := range ids {
		m := mentionRE.FindStringSubmatch(id)
		if m == nil {
			return ErrInput{"content", "invalid_mentions", "mentions enthält eine ungültige Kennung."}
		}
		if m[2] != s.server {
			return ErrInput{"content", "mention_foreign_server", "Erwähnt werden können in dieser Version nur Konten dieses Servers."}
		}
		var uid int64
		var role string
		var member bool
		err := tx.QueryRow(ctx, `SELECT u.id, u.role, EXISTS (SELECT 1 FROM room_members x WHERE x.room_pk = $2 AND x.user_id = u.id)
			FROM users u WHERE u.username = $1 AND u.disabled_at IS NULL`, m[1], r.pk).Scan(&uid, &role, &member)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInput{"content", "mention_unknown_user", fmt.Sprintf("Das Konto @%s gibt es nicht.", m[1])}
		}
		if err != nil {
			return err
		}
		if !rights.Can(rights.Subject{UserID: uid, Role: role}, rights.RoomRead, resource(r, member)).Allowed {
			return ErrInput{"content", "mention_cannot_read", fmt.Sprintf("@%s darf diesen Raum nicht lesen und wird nicht erwähnt.", m[1])}
		}
		if uid == a.UserID {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO event_mentions (room_pk, seq, user_id) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, r.pk, seq, uid); err != nil {
			return err
		}
	}
	return nil
}

// fillUnread setzt Unread und Mentions der Räume. Gezählt werden Textnachrichten anderer Konten, die nicht
// gelöscht sind, nach der Lesemarke und nicht älter als der Beitritt. Der Beitritt ist in privaten Räumen und
// Direktnachrichten die Position beim Eintragen (`joined_seq`, genau), in offenen Räumen der Zeitpunkt, an
// dem das Konto angelegt wurde (auf die Millisekunde; eine Nachricht in derselben Millisekunde zählt nicht).
// Ein neues Konto beginnt also nicht mit hunderten „ungelesen“.
func (s *Service) fillUnread(ctx context.Context, a Actor, rs []Room) error {
	if len(rs) == 0 {
		return nil
	}
	pks := make([]int64, len(rs))
	idx := map[int64]int{}
	for i, r := range rs {
		pks[i] = r.pk
		idx[r.pk] = i
	}
	rows, err := s.db.Pool.Query(ctx, `
		SELECT e.room_pk, count(*),
		       count(*) FILTER (WHERE EXISTS (SELECT 1 FROM event_mentions em WHERE em.room_pk = e.room_pk AND em.seq = e.seq AND em.user_id = $1))
		FROM events e
		JOIN users u ON u.id = $1
		LEFT JOIN read_marks rm ON rm.room_pk = e.room_pk AND rm.user_id = $1
		JOIN rooms r ON r.id = e.room_pk
		LEFT JOIN room_members m ON m.room_pk = e.room_pk AND m.user_id = $1
		WHERE e.room_pk = ANY($2) AND e.type = $3 AND e.content_salt <> '' AND e.sender_id <> $1
		  AND e.seq > COALESCE(rm.seq, 0)
		  AND CASE WHEN r.visibility = 'private'
		           THEN e.seq > COALESCE(m.joined_seq, 0)
		           ELSE e.ts_ms >= ceil(extract(epoch from u.created_at) * 1000)::bigint END
		GROUP BY e.room_pk`, a.UserID, pks, TypeMessage)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var pk, n, men int64
		if err := rows.Scan(&pk, &n, &men); err != nil {
			return err
		}
		if i, ok := idx[pk]; ok {
			rs[i].Unread, rs[i].Mentions = n, men
		}
	}
	return rows.Err()
}

// MarkRead setzt die Lesemarke eines Raums vor oder auf seq. Die Marke steigt nur: Ein Gerät mit altem
// Stand kann die eines anderen nicht zurücksetzen. Positionen hinter dem Ende des Raums werden auf das Ende
// gekürzt. Alle offenen Verbindungen des Kontos erfahren die neuen Zahlen.
func (s *Service) MarkRead(ctx context.Context, a Actor, roomID string, seq int64) (int64, error) {
	if seq < 0 {
		return 0, ErrInput{"seq", "invalid_seq", "seq muss eine ganze Zahl ab 0 sein."}
	}
	r, err := s.Get(ctx, a, roomID)
	if err != nil {
		return 0, err
	}
	if seq > r.LastSeq {
		seq = r.LastSeq
	}
	var mark int64
	err = s.db.Pool.QueryRow(ctx, `INSERT INTO read_marks (room_pk, user_id, seq) VALUES ($1,$2,$3)
		ON CONFLICT (room_pk, user_id) DO UPDATE SET seq = GREATEST(read_marks.seq, EXCLUDED.seq), updated_at = now()
		RETURNING seq`, r.pk, a.UserID, seq).Scan(&mark)
	if err != nil {
		return 0, err
	}
	s.hub.Notify()
	return mark, nil
}

// Member ist ein Konto in der Mitgliederliste eines Raums. Kind/AgentOwner: Agenten S1, Vertrag A4
// letzter Absatz.
type Member struct {
	ID, Username, DisplayName string
	Owner                     bool
	Kind                      string
	AgentOwner                string
}

// MaxMembers ist die größte Zahl von Konten, die eine Mitgliederliste liefert.
const MaxMembers = 500

// Members liefert die Konten, die einen Raum lesen dürfen: in einem offenen Raum alle (nicht abgeschalteten)
// Konten, in einem privaten Raum und in einer Direktnachricht die eingetragenen. Die Entscheidung trifft
// rights.Can; die Abfrage liefert nur die Tatsachen. Der Aufrufer muss den Raum selbst lesen dürfen.
// Das eigene Konto ist eingeschlossen (anders als bei der Suche): Die Liste zeigt, wer im Raum ist.
func (s *Service) Members(ctx context.Context, a Actor, roomID string) ([]Member, error) {
	room, err := s.Get(ctx, a, roomID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Pool.Query(ctx, `
		SELECT u.username, u.display_name, u.role, u.kind,
		       EXISTS (SELECT 1 FROM room_members m WHERE m.user_id = u.id AND m.room_pk = $1)
		FROM users u WHERE u.disabled_at IS NULL
		ORDER BY (u.role = 'owner') DESC, lower(u.display_name), u.username`, room.pk)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Member
	for rows.Next() {
		var name, display, role, kind string
		var member bool
		if err := rows.Scan(&name, &display, &role, &kind, &member); err != nil {
			return nil, err
		}
		if !rights.Can(rights.Subject{UserID: 1, Role: role}, rights.RoomRead, resource(room, member)).Allowed {
			continue
		}
		mem := Member{ID: "@" + name + ":" + s.server, Username: name, DisplayName: display, Owner: role == rights.RoleOwner, Kind: kind}
		if kind == "agent" {
			if _, owner, found := strings.Cut(name, "_von_"); found {
				mem.AgentOwner = owner
			}
		}
		out = append(out, mem)
		if len(out) == MaxMembers {
			break
		}
	}
	return out, rows.Err()
}
