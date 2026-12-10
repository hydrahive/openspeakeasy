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

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/calls"
	"openspeakeasy/internal/events"
	"openspeakeasy/internal/presence"
	"openspeakeasy/internal/rights"
	"openspeakeasy/internal/rooms"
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
	Enc       string          `json:"enc,omitempty"` // M2 S2: "clear" (Vorgabe) oder "mls"

	// Anrufe (call_*, media_*; Scheibe 6, Plan 5.1/N4/N5).
	Username  string `json:"username,omitempty"`
	CallID    string `json:"call_id,omitempty"`
	Muted     *bool  `json:"muted,omitempty"`
	Kind      string `json:"kind,omitempty"`
	SDP       string `json:"sdp,omitempty"`
	Candidate string `json:"candidate,omitempty"`

	// Offene Sprachkanäle (voice_join/leave/state, media_join mit room_id; M3 S1). Muted (oben)
	// wird auch für voice_state wiederverwendet (gleiche Bedeutung: stummgeschaltet).
	Speaking *bool `json:"speaking,omitempty"`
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

	// Anrufe (call_ring, call_state, media_token, media_signal; Scheibe 6).
	Call      *callJSON `json:"call,omitempty"`
	Token     string    `json:"token,omitempty"`
	SessionID string    `json:"session_id,omitempty"`
	ExpiresAt *int64    `json:"expires_at,omitempty"`
	Kind      string    `json:"kind,omitempty"`
	SDP       string    `json:"sdp,omitempty"`
	Candidate string    `json:"candidate,omitempty"`

	// Ende-zu-Ende-Verschlüsselung (e2e.key_packages_low, e2e.device_list_changed; M2 S1, Teil B).
	DeviceID string `json:"device_id,omitempty"`
	UserID   string `json:"user_id,omitempty"`
	Version  *int64 `json:"version,omitempty"`

	// Mehrere Geräte je Konto (e2e.pairing_completed; M2 S6, Vertrag Abschnitt 2d).
	PairingID string `json:"pairing_id,omitempty"`

	// MLS-Verschlüsselung (mls.welcome, Fehler epoch_conflict; M2 S2, Teil B).
	Epoch        *int64 `json:"epoch,omitempty"`
	CurrentEpoch *int64 `json:"current_epoch,omitempty"`

	// Offene Sprachkanäle (voice_participants, media_token mit room_id statt call_id; M3 S1).
	VoiceParticipants *[]voiceParticipantJSON `json:"participants,omitempty"`
}

// voiceParticipantJSON ist ein Teilnehmer eines Sprachkanals in voice_participants/GET
// /api/v1/rooms (Vertrag M3 S1 Abschnitt 1/2).
type voiceParticipantJSON struct {
	Username string `json:"username"`
	Muted    bool   `json:"muted"`
	Speaking bool   `json:"speaking"`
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
	token  string // Sitzungstoken (Cookie); leer bei Bearer-Anmeldung (dann zählt keyID)
	keyID  int64  // Agenten S1: ID des Agenten-Schlüssels bei Bearer-Anmeldung, sonst 0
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

	// Anrufe (Scheibe 6): connID ist die eindeutige Kennung dieser Verbindung bei callConns (für
	// Event.Except, T11). writeMu trennt das Schreiben für Ereignisse (sendCallEvent, aus anderen
	// Goroutinen über calls.Env.Deliver) von pump/readLoop, die denselben *websocket.Conn benutzen —
	// websocket.Conn erlaubt nur einen gleichzeitigen Schreiber.
	connID  uint64
	writeMu sync.Mutex
}

// write serialisiert alle Schreibvorgänge dieser Verbindung (writeMu): coder/websocket erlaubt nur
// einen gleichzeitigen Schreiber, pump/readLoop schreiben aber jetzt nicht mehr allein — calls.Env
// liefert Anruf-Ereignisse aus fremden Goroutinen über sendCallEvent auf dieselbe Verbindung.
func (w *wsConn) write(m wsOut) error {
	m.V = WSVersion
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(w.ctx, wsWriteTimeout)
	defer cancel()
	w.writeMu.Lock()
	defer w.writeMu.Unlock()
	return w.c.Write(ctx, websocket.MessageText, b)
}

func (w *wsConn) fail(id, code, msg string) {
	_ = w.write(wsOut{Type: "error", ID: id, Code: code, Message: msg})
}

// callJSON ist die Sicht auf calls.Call, die der Client bekommt.
type callJSON struct {
	CallID  string          `json:"call_id"`
	Caller  string          `json:"caller"`
	Callee  string          `json:"callee"`
	State   string          `json:"state"`
	Muted   map[string]bool `json:"muted"`
	Started int64           `json:"started"`
}

func callView(c calls.Call) callJSON {
	muted := c.Muted
	if muted == nil {
		muted = map[string]bool{}
	}
	return callJSON{CallID: c.ID, Caller: c.Caller, Callee: c.Callee, State: string(c.State), Muted: muted, Started: c.Started.UnixMilli()}
}

// sendCallEvent liefert ein calls.Event als call_ring/call_state an diese Verbindung (aufgerufen von
// callsEnv.Deliver aus einer fremden Goroutine, oder direkt beim Verbindungsaufbau für Current()).
// Schreibfehler werden absichtlich verschluckt: Eine tote Verbindung räumt sich über readLoop/pump
// ohnehin selbst ab, calls.Env.Deliver hat keinen Rückgabewert zum Melden eines Fehlers.
func (w *wsConn) sendCallEvent(ev calls.Event) {
	cv := callView(ev.Call)
	typ := "call_state"
	if ev.Kind == calls.KindRing {
		typ = "call_ring"
	}
	_ = w.write(wsOut{Type: typ, Call: &cv, Reason: string(ev.Reason)})
}

func (s *Server) routesWS() []Route {
	return []Route{{
		Method: "GET", Path: "/api/v1/ws", Auth: "Sitzung (Cookie) oder Agenten-Schlüssel (Bearer), Herkunft muss bei Cookie-Anmeldung zur öffentlichen Adresse passen", Since: "M1",
		Summary: "Echtzeit-Kanal (WebSocket, Nachrichten als JSON mit `v: 1`): `subscribe` mit Fortsetzungsposition `since`, `unsubscribe`, `watch_unread` (Zähler anfordern), `watch_presence` (Anwesenheit anfordern), `send` mit `txn_id`, `ping`. Anrufe (Scheibe 6, nur privat 1:1): `call_start {username}`, `call_accept {call_id}`, `call_decline {call_id}`, `call_hangup {call_id}`, `call_mute {call_id, muted}`, `media_join {call_id}` (liefert `media_token` mit kurzlebigem Fähigkeits-Token), `media_signal {kind, sdp, candidate}` (WebRTC-Signalisierung nach dem Medienbeitritt). Der Server liefert `event`, `synced`, `ack`, `error`, `since_ahead`, `unsubscribed`, `pong`, `call_ring`, `call_state`, `media_token`, `media_signal` und, nach den Anforderungen, `unread` und `presence`. Anruf-Nachrichten von Konten, die am Anruf nicht beteiligt sind, beantwortet der Server mit `call_not_found`, auch wenn die Kennung existiert. In einem 1:1-Anruf sind `media_join`/`media_signal` nur von der Sitzung erlaubt, die angerufen bzw. angenommen hat (Sicherheitsreview 2026-12-10, Befund 6, ADR 0010 Nachtrag); eine andere Sitzung desselben Kontos bekommt `call_other_device`, kann den Teilnehmer also nicht verdrängen — ein Neuladen derselben Seite (gleiche Sitzung) bleibt weiter möglich. Höchstens 20 Verbindungen je Konto, 64 KiB je Nachricht des Clients. Agenten S1: `Authorization: Bearer ose_…` meldet einen Agenten an (keine Herkunftsprüfung); ein widerrufener oder abgelaufener Schlüssel schließt offene Verbindungen (sessionAlive prüft den Schlüssel neu).",
		handler: s.auth(false, s.serveWS),
	}}
}

func (s *Server) serveWS(w http.ResponseWriter, r *http.Request) {
	_, isBearer := keyIDFrom(r)
	// wsOriginOK schützt Browser-Cookies gegen fremde Webseiten; ein Bearer-Programm trägt nie ein
	// Browser-Cookie und braucht die Prüfung nicht (Vertrag A2: "Bearer-Anfragen brauchen keine
	// Origin-Prüfung").
	if !isBearer && !s.wsOriginOK(r) {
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

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	conn := &wsConn{s: s, c: c, actor: a, ctx: ctx, cancel: cancel, subs: map[string]*subscription{}, kick: make(chan struct{}, 1)}
	if keyID, ok := keyIDFrom(r); ok {
		conn.keyID = keyID
	} else if ck, err := r.Cookie(s.cookieName(r)); err == nil {
		conn.token = ck.Value
	}
	// Solange diese Verbindung offen ist, gilt das Konto als online (auch ohne watch_presence: Wer nur
	// mitliest, ist trotzdem da).
	leave := s.presence.Join(a.Username)
	defer leave()
	wake, unsub := s.rooms.Hub().Subscribe()
	defer unsub()
	pres, unsubPres := s.presence.Subscribe()
	defer unsubPres()

	// Anrufe (Scheibe 6): Verbindung bei callConns anmelden (für Deliver/Except), ConnectionBack
	// melden (eine neue Verbindung könnte die erste nach einem Verbindungsverlust sein), und einen
	// laufenden/klingelnden Anruf sofort liefern — ein neu geöffneter Tab muss sofort mitklingeln.
	connID, unregisterCall := s.callConns.register(a, conn)
	conn.connID = connID
	// Reihenfolge beim Beenden wichtig (defer ist LIFO): erst sich selbst abmelden, DANACH
	// connectionClosed aufrufen — sonst zählt callConns.count beim Prüfen „war es die letzte
	// Verbindung?“ diese Verbindung noch mit.
	defer s.connectionClosed(a.Username)
	defer unregisterCall()

	// Ende-zu-Ende-Verschlüsselung (M2 S1 Teil B): für e2e.key_packages_low (an die Sitzung) und
	// e2e.device_list_changed (an alle Sitzungen).
	unregisterE2E := s.e2eConns.register(a.SessionID, conn)
	defer unregisterE2E()

	// „ready“ erst, wenn die Verbindung überall angemeldet ist (online, Anrufe, E2E). Vorher ging es als
	// Erstes raus: Wer gleich danach handelte (z. B. ein anderer Tab ruft an), traf auf „nicht erreichbar“
	// (call_offline) — gesehen als Wackler in TestVoiceJoinLeavesPreviousRoomAndEndsCall.
	u := userFrom(r)
	uv := s.userView(u)
	if err := conn.write(wsOut{Type: "ready", User: &uv}); err != nil {
		return
	}
	s.calls.ConnectionBack(a.Username)
	if cur, ok := s.calls.Current(a.Username); ok {
		conn.sendCallEvent(calls.Event{To: a.Username, Kind: callEventKindFor(cur, a.Username), Call: cur})
	}
	// Offene Sprachkanäle (M3 S1): eine neue Verbindung könnte die erste nach einem
	// Verbindungsverlust sein (zweiter Tab, Neuladen) — bricht eine laufende Gnadenfrist ab.
	s.voice.ConnectionBack(a.Username)

	go conn.pump(wake, pres)

	conn.readLoop()
}

// connectionClosed meldet dem Anruf-Verwalter, dass eine Verbindung geschlossen wurde. War es die
// letzte Verbindung dieses Benutzers, beginnt (falls er in einem aktiven Anruf steckt) die
// Gone-Frist (calls.Manager.ConnectionLost prüft Env.Online selbst). Zusätzlich wird der
// Medien-Teilnehmer beendet, wenn es die letzte WebSocket-Verbindung war (Auftrag: „Das
// Medien-Teilnehmerobjekt wird beim Ende des Anrufs oder beim Schließen der letzten WebSocket des
// Benutzers beendet“) — die Steuerverbindung und die Medienverbindung sind getrennte Kanäle, aber
// ohne jede WebSocket-Verbindung kann der Client sowieso nicht mehr signalisieren.
func (s *Server) connectionClosed(username string) {
	s.calls.ConnectionLost(username)
	s.voice.ConnectionLost(username)
	if s.callConns.count(username) == 0 {
		s.mediaParts.close(username)
	}
}

// callEventKindFor liefert die Ereignisart, mit der Current() beim Verbindungsaufbau gemeldet wird:
// "ring" beim Klingeln, aber nur für den Angerufenen (ein neuer Tab von ihm muss mitklingeln) — der
// Anrufer selbst hat ja schon geklingelt, für ihn ist es ein normaler Zustandsstand.
func callEventKindFor(c calls.Call, username string) string {
	if c.State == calls.StateRinging && c.Callee == username {
		return calls.KindRing
	}
	return calls.KindState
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
		case "call_start":
			w.callStart(in)
		case "call_accept":
			w.callAccept(in)
		case "call_decline":
			w.callDecline(in)
		case "call_hangup":
			w.callHangup(in)
		case "call_mute":
			w.callMute(in)
		case "media_join":
			w.mediaJoin(in)
		case "media_signal":
			w.mediaSignalIn(in)
		case "voice_join":
			w.voiceJoin(in)
		case "voice_leave":
			w.voiceLeave(in)
		case "voice_state":
			w.voiceState(in)
		default:
			w.fail(in.ID, "unknown_type", "Diese Nachrichtenart kennt der Server nicht.")
		}
	}
}

// sessionAlive prüft, ob die Sitzung noch gilt (nicht abgemeldet, nicht abgelaufen, Konto nicht
// gesperrt) — bei Bearer-Anmeldung (Agenten S1, Vertrag A2) wird stattdessen der Schlüssel neu
// geprüft: Ein Widerruf wirkt dann sofort auf die offene Verbindung, wie ein Abmelden bei Sitzungen.
func (w *wsConn) sessionAlive() bool {
	if w.keyID != 0 {
		return w.s.accounts.KeyAliveByID(w.ctx, w.actor.UserID, w.keyID)
	}
	_, se, err := w.s.accounts.Authenticate(w.ctx, w.token)
	if err != nil {
		return !errors.Is(err, accounts.ErrNotFound) && w.ctx.Err() == nil // Datenbankfehler: Verbindung nicht ohne Grund kappen
	}
	return se.ID == w.actor.SessionID
}

func (w *wsConn) roomErr(id string, err error) {
	var fb rooms.ErrForbidden
	var ie rooms.ErrInput
	var ec rooms.ErrEpochConflictWith
	switch {
	case errors.As(err, &fb):
		if fb.Reason == rights.ReasonAgentNotAllowed {
			w.fail(id, rights.ReasonAgentNotAllowed, "Das darf nur ein Mensch, nicht ein Agent.")
			return
		}
		w.fail(id, "forbidden", "Dafür fehlt dir die Berechtigung.")
	case errors.Is(err, rooms.ErrNotFound):
		w.fail(id, "not_found", "Diesen Raum gibt es nicht.")
	case errors.Is(err, rooms.ErrNotMLSEnabled):
		w.fail(id, "encryption_not_enabled", "Dieser Raum ist nicht für MLS eingerichtet.")
	case errors.Is(err, rooms.ErrEncryptionRequired):
		w.fail(id, "encryption_required", "Dieser Raum ist verschlüsselt; enc muss \"mls\" sein.")
	case errors.Is(err, rooms.ErrMembershipPending):
		w.fail(id, "membership_pending", "Eine Entfernung in diesem Raum ist noch nicht quittiert.")
	case errors.As(err, &ec):
		cur := ec.CurrentEpoch
		_ = w.write(wsOut{Type: "error", ID: id, Code: "epoch_conflict", Message: "Ein anderer Commit war schneller.", CurrentEpoch: &cur})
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

// requireSessionAlive prüft wie send() die Sitzung neu (eine abgemeldete Sitzung kann sofort nichts
// mehr auslösen) und schließt die Verbindung konsistent, falls sie es nicht mehr ist. Gemeinsame
// Vorbedingung aller call_*/media_*-Behandler.
func (w *wsConn) requireSessionAlive(id string) bool {
	if w.sessionAlive() {
		return true
	}
	w.fail(id, "unauthenticated", "Deine Anmeldung ist beendet.")
	_ = w.c.Close(websocket.StatusPolicyViolation, "Sitzung beendet")
	w.cancel()
	return false
}

func (w *wsConn) send(in wsIn) {
	// Bei jedem Senden gilt die Sitzung neu: Eine abgemeldete Sitzung kann sofort nichts mehr schreiben.
	if !w.requireSessionAlive(in.ID) {
		return
	}
	// Drosselung je Konto (Prüfbericht M1): ohne Grenze konnte ein Konto beliebig viele Nachrichten
	// in kurzer Zeit senden (gemessen 300 in 346 ms). Der Fehlercode ist stabil (`rate_limited`),
	// anders als bei HTTP gibt es hier kein Retry-After (WebSocket-Nachrichten tragen keine Kopfzeilen).
	if ok, _ := w.s.rates.messages.Allow(w.actor.UserID); !ok {
		w.fail(in.ID, "rate_limited", "Zu viele Nachrichten in kurzer Zeit. Bitte warte kurz.")
		return
	}
	enc := in.Enc
	if enc == "" {
		enc = events.EncClear
	}
	ap, err := w.s.rooms.SendEnc(w.ctx, w.actor, in.RoomID, in.EventType, enc, in.Content, in.TxnID)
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
	letztePruefung := time.Now()
	for {
		select {
		case <-w.ctx.Done():
			return
		case <-wake:
			// Eine abgemeldete oder gesperrte Sitzung darf nicht bis zum nächsten Takt weiter Ereignisse bekommen
			// (Prüfbericht W1). Die Prüfung kostet eine Datenbankabfrage, daher höchstens einmal je Sekunde.
			if time.Since(letztePruefung) >= w.s.wsSessionCheckEvery {
				letztePruefung = time.Now()
				if !w.sessionAlive() {
					_ = w.c.Close(websocket.StatusPolicyViolation, "Sitzung beendet")
					w.cancel()
					return
				}
			}
		case <-pres:
		case <-w.kick:
		case <-tick.C:
			letztePruefung = time.Now()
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
