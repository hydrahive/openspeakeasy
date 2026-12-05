package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/coder/websocket"

	"shipit-connect/internal/accounts"
	"shipit-connect/internal/events"
	"shipit-connect/internal/presence"
	"shipit-connect/internal/rooms"
)

// Takte der Anwesenheit (T9: ein hart geschlossener Tab ist nach höchstens 15 s offline). Im schlimmsten Fall
// reißt die Verbindung still ab, ohne dass der Server es merkt: Dann dauert es höchstens einen Takt, bis der
// nächste Ping fällig ist, dazu die Wartezeit auf die Antwort, dazu die Schonfrist. Schließt der Browser die
// Verbindung ordentlich (Tab zu), merkt der Server es sofort und es bleibt nur die Schonfrist.
var (
	presenceGrace = presence.DefaultGrace // 3 s
	wsPingTimeout = 4 * time.Second
)

// Grenzen und Takte des Echtzeit-Kanals (ADR 0004).
const (
	WSVersion          = 1
	wsReadLimit        = 64 << 10
	wsMaxPerUser       = 20
	wsMaxSubscriptions = 200
	wsPage             = 100
	wsWriteTimeout     = 10 * time.Second
)

// wsIn ist eine Nachricht des Clients.
type wsIn struct {
	V         int             `json:"v"`
	Type      string          `json:"type"`
	ID        string          `json:"id,omitempty"`
	RoomID    string          `json:"room_id,omitempty"`
	Since     *int64          `json:"since,omitempty"`
	EventType string          `json:"event_type,omitempty"`
	Content   json.RawMessage `json:"content,omitempty"`
	TxnID     string          `json:"txn_id,omitempty"`
}

// wsOut ist eine Nachricht des Servers.
type wsOut struct {
	V         int           `json:"v"`
	Type      string        `json:"type"`
	ID        string        `json:"id,omitempty"`
	RoomID    string        `json:"room_id,omitempty"`
	Seq       *int64        `json:"seq,omitempty"`
	LastSeq   *int64        `json:"last_seq,omitempty"`
	Event     *events.Event `json:"event,omitempty"`
	Duplicate *bool         `json:"duplicate,omitempty"`
	Code      string        `json:"code,omitempty"`
	Message   string        `json:"message,omitempty"`
	User      *userJSON     `json:"user,omitempty"`
	Reason    string        `json:"reason,omitempty"`
	Rooms     *[]unreadJSON `json:"rooms,omitempty"`
	Online    *[]string     `json:"online,omitempty"`
}

// unreadJSON ist der Zähler eines Raums in der Nachricht `unread`.
type unreadJSON struct {
	RoomID   string `json:"room_id"`
	LastSeq  int64  `json:"last_seq"`
	Unread   int64  `json:"unread"`
	Mentions int64  `json:"mentions"`
}

// wsTick ist der Takt, in dem eine ruhende Verbindung prüft, ob ihre Sitzung noch gilt, und die Leitung
// anpingt. Eine Variable nur, damit Tests ihn verkürzen können.
var wsTick = 7 * time.Second

// wsConns zählt offene Verbindungen je Konto.
type wsConns struct {
	mu sync.Mutex
	n  map[int64]int
}

func (c *wsConns) acquire(user int64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.n == nil {
		c.n = map[int64]int{}
	}
	if c.n[user] >= wsMaxPerUser {
		return false
	}
	c.n[user]++
	return true
}

func (c *wsConns) release(user int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.n[user] <= 1 {
		delete(c.n, user)
		return
	}
	c.n[user]--
}

func (c *wsConns) count(user int64) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n[user]
}

// wsOriginOK: Ein Browser sendet bei jedem WebSocket-Aufbau Origin. Er muss genau zur öffentlichen Adresse
// passen. Programme ohne Origin (Bots, Desktop-Client) tragen kein Browser-Cookie und werden nicht ausgesperrt.
func (s *Server) wsOriginOK(r *http.Request) bool {
	o := r.Header.Get("Origin")
	return o == "" || o == s.baseURL(r)
}

type subscription struct {
	sent   int64
	synced bool
}

type wsConn struct {
	s      *Server
	c      *websocket.Conn
	actor  rooms.Actor
	token  string
	ctx    context.Context
	cancel context.CancelFunc

	mu   sync.Mutex
	subs map[string]*subscription

	// Zähler (ADR 0006): Sie kommen nur, wenn der Client sie mit `watch_unread` anfordert. watching,
	// unreadFirst und lastUnread (was zuletzt gemeldet wurde) schützt mu.
	watching    bool
	unreadFirst bool
	lastUnread  map[string]unreadJSON

	// Anwesenheit (ADR 0008): Wer online ist, melden wir nur auf Anfrage (watch_presence), zuerst vollständig,
	// danach bei jeder Änderung die vollständige Liste (sie ist klein; so kann kein Unterschied verloren gehen).
	presWatching bool
	presLast     []string
	kick         chan struct{}
}

func (w *wsConn) write(m wsOut) error {
	m.V = WSVersion
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(w.ctx, wsWriteTimeout)
	defer cancel()
	return w.c.Write(ctx, websocket.MessageText, b)
}

func (w *wsConn) fail(id, code, msg string) {
	_ = w.write(wsOut{Type: "error", ID: id, Code: code, Message: msg})
}

func (s *Server) routesWS() []Route {
	return []Route{{
		Method: "GET", Path: "/api/v1/ws", Auth: "Sitzung (Cookie), Herkunft muss zur öffentlichen Adresse passen", Since: "M1",
		Summary: "Echtzeit-Kanal (WebSocket, Nachrichten als JSON mit `v: 1`): `subscribe` mit Fortsetzungsposition `since`, `unsubscribe`, `watch_unread` (Zähler anfordern), `watch_presence` (Anwesenheit anfordern), `send` mit `txn_id`, `ping`. Der Server liefert `event`, `synced`, `ack`, `error`, `since_ahead`, `unsubscribed`, `pong` und, nach den Anforderungen, `unread` und `presence`. Höchstens 20 Verbindungen je Konto, 64 KiB je Nachricht des Clients.",
		handler: s.auth(false, s.serveWS),
	}}
}

func (s *Server) serveWS(w http.ResponseWriter, r *http.Request) {
	if !s.wsOriginOK(r) {
		writeErr(w, http.StatusForbidden, "bad_origin", "Anfrage von einer fremden Herkunft abgelehnt.")
		return
	}
	a := actorFrom(r)
	if !s.wsc.acquire(a.UserID) {
		writeErr(w, http.StatusTooManyRequests, "too_many_connections", "Zu viele offene Verbindungen für dieses Konto.")
		return
	}
	defer s.wsc.release(a.UserID)

	opts := &websocket.AcceptOptions{}
	if u, err := url.Parse(s.baseURL(r)); err == nil && u.Host != "" {
		opts.OriginPatterns = []string{u.Host}
	}
	c, err := websocket.Accept(w, r, opts)
	if err != nil {
		return // Accept hat die Antwort geschrieben
	}
	defer c.CloseNow()
	c.SetReadLimit(wsReadLimit)

	ck, _ := r.Cookie(s.cookieName(r))
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	conn := &wsConn{s: s, c: c, actor: a, token: ck.Value, ctx: ctx, cancel: cancel, subs: map[string]*subscription{}, kick: make(chan struct{}, 1)}
	u := userFrom(r)
	uv := s.userView(u)
	if err := conn.write(wsOut{Type: "ready", User: &uv}); err != nil {
		return
	}

	// Solange diese Verbindung offen ist, gilt das Konto als online (auch ohne watch_presence: Wer nur
	// mitliest, ist trotzdem da).
	leave := s.presence.Join(a.Username)
	defer leave()
	wake, unsub := s.rooms.Hub().Subscribe()
	defer unsub()
	pres, unsubPres := s.presence.Subscribe()
	defer unsubPres()
	go conn.pump(wake, pres)

	conn.readLoop()
}

func (w *wsConn) readLoop() {
	for {
		typ, data, err := w.c.Read(w.ctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageText {
			_ = w.c.Close(websocket.StatusUnsupportedData, "nur Text")
			return
		}
		var in wsIn
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil {
			_ = w.c.Close(websocket.StatusInvalidFramePayloadData, "kein gültiges JSON in der erwarteten Form")
			return
		}
		if _, err := dec.Token(); !errors.Is(err, io.EOF) {
			_ = w.c.Close(websocket.StatusInvalidFramePayloadData, "nach dem JSON-Dokument darf nichts folgen")
			return
		}
		if in.V != WSVersion {
			_ = w.write(wsOut{Type: "error", ID: in.ID, Code: "unsupported_version", Message: "Diese Version des Kanals wird nicht unterstützt (erwartet v=1)."})
			_ = w.c.Close(websocket.StatusPolicyViolation, "Version")
			return
		}
		if len(in.ID) > 64 {
			w.fail("", "invalid_id", "id ist höchstens 64 Zeichen lang.")
			continue
		}
		switch in.Type {
		case "ping":
			_ = w.write(wsOut{Type: "pong", ID: in.ID})
		case "subscribe":
			w.subscribe(in)
		case "unsubscribe":
			w.mu.Lock()
			delete(w.subs, in.RoomID)
			w.mu.Unlock()
			_ = w.write(wsOut{Type: "ack", ID: in.ID, RoomID: in.RoomID})
		case "watch_unread":
			w.mu.Lock()
			w.watching, w.unreadFirst, w.lastUnread = true, true, nil
			w.mu.Unlock()
			_ = w.write(wsOut{Type: "ack", ID: in.ID})
			w.s.rooms.Hub().Notify() // der Pump liefert den Gesamtstand sofort
		case "watch_presence":
			w.mu.Lock()
			w.presWatching, w.presLast = true, nil
			w.mu.Unlock()
			_ = w.write(wsOut{Type: "ack", ID: in.ID})
			select {
			case w.kick <- struct{}{}: // der Pump liefert die vollständige Liste sofort
			default:
			}
		case "send":
			w.send(in)
		default:
			w.fail(in.ID, "unknown_type", "Diese Nachrichtenart kennt der Server nicht.")
		}
	}
}

// sessionAlive prüft, ob die Sitzung noch gilt (nicht abgemeldet, nicht abgelaufen, Konto nicht gesperrt).
func (w *wsConn) sessionAlive() bool {
	_, se, err := w.s.accounts.Authenticate(w.ctx, w.token)
	if err != nil {
		return !errors.Is(err, accounts.ErrNotFound) && w.ctx.Err() == nil // Datenbankfehler: Verbindung nicht ohne Grund kappen
	}
	return se.ID == w.actor.SessionID
}

func (w *wsConn) roomErr(id string, err error) {
	var fb rooms.ErrForbidden
	var ie rooms.ErrInput
	switch {
	case errors.As(err, &fb):
		w.fail(id, "forbidden", "Dafür fehlt dir die Berechtigung.")
	case errors.Is(err, rooms.ErrNotFound):
		w.fail(id, "not_found", "Diesen Raum gibt es nicht.")
	case errors.As(err, &ie):
		w.fail(id, ie.Code, ie.Msg)
	default:
		w.s.log.Error("Echtzeit-Anfrage fehlgeschlagen", "fehler", err)
		w.fail(id, "internal", "Das hat nicht geklappt. Der Fehler wurde protokolliert.")
	}
}

func (w *wsConn) subscribe(in wsIn) {
	if in.RoomID == "" || in.Since == nil || *in.Since < 0 {
		w.fail(in.ID, "invalid_input", "subscribe braucht room_id und since (ganze Zahl ab 0).")
		return
	}
	w.mu.Lock()
	n := len(w.subs)
	_, already := w.subs[in.RoomID]
	w.mu.Unlock()
	if n >= wsMaxSubscriptions && !already {
		w.fail(in.ID, "too_many_subscriptions", "Zu viele Räume gleichzeitig abonniert.")
		return
	}
	room, err := w.s.rooms.Get(w.ctx, w.actor, in.RoomID)
	if err != nil {
		w.roomErr(in.ID, err)
		return
	}
	if *in.Since > room.LastSeq {
		// Der Client kennt eine Zukunft, die es hier nicht gibt (z. B. Wiederherstellung aus einer Sicherung).
		last := room.LastSeq
		_ = w.write(wsOut{Type: "since_ahead", ID: in.ID, RoomID: in.RoomID, LastSeq: &last})
		return
	}
	w.mu.Lock()
	w.subs[in.RoomID] = &subscription{sent: *in.Since}
	w.mu.Unlock()
	_ = w.write(wsOut{Type: "ack", ID: in.ID, RoomID: in.RoomID})
	w.s.rooms.Hub().Notify()
}

func (w *wsConn) send(in wsIn) {
	// Bei jedem Senden gilt die Sitzung neu: Eine abgemeldete Sitzung kann sofort nichts mehr schreiben.
	if !w.sessionAlive() {
		w.fail(in.ID, "unauthenticated", "Deine Anmeldung ist beendet.")
		_ = w.c.Close(websocket.StatusPolicyViolation, "Sitzung beendet")
		w.cancel()
		return
	}
	ap, err := w.s.rooms.Send(w.ctx, w.actor, in.RoomID, in.EventType, in.Content, in.TxnID)
	if err != nil {
		w.roomErr(in.ID, err)
		return
	}
	seq := ap.Event.Seq
	dup := ap.Duplicate
	_ = w.write(wsOut{Type: "ack", ID: in.ID, RoomID: in.RoomID, Seq: &seq, Event: &ap.Event, Duplicate: &dup})
}

// pump liefert Ereignisse an die Abonnements. Er liest immer aus der Datenbank ab der letzten gesendeten
// seq: Ein verlorener Weckruf kostet nur Zeit, nie ein Ereignis, und es kann keine Lücke entstehen.
func (w *wsConn) pump(wake <-chan struct{}, pres <-chan struct{}) {
	tick := time.NewTicker(wsTick)
	defer tick.Stop()
	for {
		select {
		case <-w.ctx.Done():
			return
		case <-wake:
		case <-pres:
		case <-w.kick:
		case <-tick.C:
			if !w.sessionAlive() {
				_ = w.c.Close(websocket.StatusPolicyViolation, "Sitzung beendet")
				w.cancel()
				return
			}
			pctx, cancel := context.WithTimeout(w.ctx, wsPingTimeout)
			err := w.c.Ping(pctx)
			cancel()
			if err != nil {
				w.cancel()
				return
			}
		}
		if !w.deliver() || !w.pushUnread() || !w.pushPresence() {
			w.cancel()
			return
		}
	}
}

// pushUnread meldet, falls der Client die Zähler angefordert hat, zuerst den Gesamtstand (immer, auch mit
// leerer Liste: Der Client kann sich auf genau eine Gesamtmeldung verlassen) und danach nur noch Räume, deren
// Zähler sich geändert haben. Auch neue Räume (Direktnachricht eines anderen Kontos) erscheinen so ohne
// Neuladen. false heißt: Schreiben ist gescheitert. Ein Datenbankfehler lässt die Verbindung bestehen.
func (w *wsConn) pushUnread() bool {
	w.mu.Lock()
	if !w.watching {
		w.mu.Unlock()
		return true
	}
	first := w.unreadFirst
	w.unreadFirst = false
	w.mu.Unlock()

	list, err := w.s.rooms.List(w.ctx, w.actor)
	if err != nil {
		if first { // den Gesamtstand beim nächsten Takt erneut versuchen
			w.mu.Lock()
			w.unreadFirst = true
			w.mu.Unlock()
		}
		return w.ctx.Err() == nil
	}
	changed := []unreadJSON{}
	w.mu.Lock()
	if w.lastUnread == nil {
		w.lastUnread = map[string]unreadJSON{}
	}
	for _, r := range list {
		u := unreadJSON{RoomID: r.RoomID, LastSeq: r.LastSeq, Unread: r.Unread, Mentions: r.Mentions}
		if old, ok := w.lastUnread[r.RoomID]; !ok || old != u {
			w.lastUnread[r.RoomID] = u
			changed = append(changed, u)
		}
	}
	w.mu.Unlock()
	if len(changed) == 0 && !first {
		return true
	}
	return w.write(wsOut{Type: "unread", Rooms: &changed}) == nil
}

// pushPresence meldet, falls angefordert, die Liste der Konten, die online sind: zuerst immer, danach nur bei
// einer Änderung. false heißt: Schreiben ist gescheitert.
func (w *wsConn) pushPresence() bool {
	w.mu.Lock()
	if !w.presWatching {
		w.mu.Unlock()
		return true
	}
	last := w.presLast
	w.mu.Unlock()
	now := w.s.presence.Online()
	if last != nil && equalStrings(last, now) {
		return true
	}
	w.mu.Lock()
	w.presLast = append([]string{}, now...)
	w.mu.Unlock()
	return w.write(wsOut{Type: "presence", Online: &now}) == nil
}

func equalStrings(a, b []string) bool {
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

// deliver sendet alles Neue. false heißt: Schreiben ist gescheitert, die Verbindung ist zu beenden.
func (w *wsConn) deliver() bool {
	w.mu.Lock()
	ids := make([]string, 0, len(w.subs))
	for id := range w.subs {
		ids = append(ids, id)
	}
	w.mu.Unlock()
	for _, rid := range ids {
		room, err := w.s.rooms.Get(w.ctx, w.actor, rid)
		if err != nil {
			var fb rooms.ErrForbidden
			if errors.As(err, &fb) || errors.Is(err, rooms.ErrNotFound) {
				// Mitgliedschaft entzogen: sofort Schluss mit diesem Raum
				w.mu.Lock()
				delete(w.subs, rid)
				w.mu.Unlock()
				if w.write(wsOut{Type: "unsubscribed", RoomID: rid, Reason: "forbidden"}) != nil {
					return false
				}
			}
			continue
		}
		for {
			w.mu.Lock()
			sub, ok := w.subs[rid]
			var sent int64
			if ok {
				sent = sub.sent
			}
			w.mu.Unlock()
			if !ok {
				break
			}
			evs, err := w.s.rooms.EventsAfter(w.ctx, room, sent, wsPage)
			if err != nil {
				break
			}
			for _, e := range evs {
				e := e
				if w.write(wsOut{Type: "event", RoomID: rid, Event: &e}) != nil {
					return false
				}
				w.mu.Lock()
				if cur, ok := w.subs[rid]; ok {
					cur.sent = e.Seq
				}
				w.mu.Unlock()
			}
			if len(evs) < wsPage {
				w.mu.Lock()
				cur, ok := w.subs[rid]
				first := ok && !cur.synced
				var at int64
				if ok {
					cur.synced = true
					at = cur.sent
				}
				w.mu.Unlock()
				if first {
					if w.write(wsOut{Type: "synced", RoomID: rid, Seq: &at}) != nil {
						return false
					}
				}
				break
			}
		}
	}
	return true
}
