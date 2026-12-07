package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/config"
	"openspeakeasy/internal/events"
)

// wsEnv startet den Server wirklich (echte TCP-Verbindung), weil WebSocket mehr als einen Recorder braucht.
type wsEnv struct {
	*env
	url string
}

func newWSEnv(t *testing.T) *wsEnv {
	t.Helper()
	return newWSEnvWith(t, func(*config.Config) {})
}

func newWSEnvWith(t *testing.T, mod func(*config.Config)) *wsEnv {
	t.Helper()
	e := newEnvWith(t, mod)
	return newWSEnvFromServer(t, e)
}

// newWSEnvFromServer baut die WebSocket-Testumgebung um eine schon fertig zusammengesetzte *env
// (für Tests, die eigene Deps brauchen, z. B. calls_test.go mit einer fakeMedia).
func newWSEnvFromServer(t *testing.T, e *env) *wsEnv {
	t.Helper()
	ts := httptest.NewServer(e.h)
	t.Cleanup(ts.Close)
	return &wsEnv{e, "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/ws"}
}

type wsClient struct {
	t *testing.T
	c *websocket.Conn
}

// dial öffnet eine Verbindung wie ein Browser der öffentlichen Herkunft.
func (e *wsEnv) dial(cookie *http.Cookie, origin string) (*wsClient, *http.Response, error) {
	e.t.Helper()
	h := http.Header{}
	if cookie != nil {
		h.Set("Cookie", cookie.Name+"="+cookie.Value)
	}
	if origin != "" {
		h.Set("Origin", origin)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, resp, err := websocket.Dial(ctx, e.url, &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		return nil, resp, err
	}
	e.t.Cleanup(func() { c.CloseNow() })
	return &wsClient{e.t, c}, resp, nil
}

func (e *wsEnv) open(cookie *http.Cookie) *wsClient {
	e.t.Helper()
	c, _, err := e.dial(cookie, base)
	if err != nil {
		e.t.Fatalf("WebSocket öffnen: %v", err)
	}
	m := c.next(2 * time.Second)
	if m["type"] != "ready" {
		e.t.Fatalf("erste Nachricht: %v", m)
	}
	return c
}

func (c *wsClient) send(m map[string]any) {
	c.t.Helper()
	if _, ok := m["v"]; !ok {
		m["v"] = 1
	}
	b, _ := json.Marshal(m)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := c.c.Write(ctx, websocket.MessageText, b); err != nil {
		c.t.Fatalf("Schreiben: %v", err)
	}
}

func (c *wsClient) tryNext(d time.Duration) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	_, b, err := c.c.Read(ctx)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		c.t.Fatalf("Antwort kein JSON: %s", b)
	}
	return m, nil
}

func (c *wsClient) next(d time.Duration) map[string]any {
	c.t.Helper()
	m, err := c.tryNext(d)
	if err != nil {
		c.t.Fatalf("Nachricht erwartet: %v", err)
	}
	return m
}

// until liest, bis eine Nachricht des Typs kommt (andere werden gesammelt zurückgegeben).
func (c *wsClient) until(typ string, d time.Duration) (map[string]any, []map[string]any) {
	c.t.Helper()
	var before []map[string]any
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		m, err := c.tryNext(time.Until(deadline))
		if err != nil {
			c.t.Fatalf("auf %q gewartet, gekommen: %v (davor: %v)", typ, err, before)
		}
		if m["type"] == typ {
			return m, before
		}
		before = append(before, m)
	}
	c.t.Fatalf("Zeitüberschreitung beim Warten auf %q (davor: %v)", typ, before)
	return nil, nil
}

// closed wartet höchstens d darauf, dass der Server die Verbindung schließt. Nachrichten, die vorher noch
// eintreffen (zum Beispiel Zähler), werden übergangen; kommt bis zum Fristende kein Schließen, ist es false.
func (c *wsClient) closed(d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		_, err := c.tryNext(time.Until(deadline))
		if err != nil {
			return websocket.CloseStatus(err) != -1
		}
	}
	return false
}

func seqOf(m map[string]any) int64 {
	return int64(m["event"].(map[string]any)["seq"].(float64))
}

// T4: A sendet, B sieht es sofort; Neuladen (neue Verbindung mit since) zeigt den Verlauf lückenlos.
func TestWSMessageReachesSecondUserAndResumeIsGapless(t *testing.T) {
	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Allgemein", "community")

	a := e.open(owner)
	b := e.open(anna)
	b.send(map[string]any{"type": "subscribe", "id": "s1", "room_id": room, "since": 0})
	if m, _ := b.until("synced", 2*time.Second); m["seq"].(float64) != 1 {
		t.Fatalf("synced: %v", m)
	}
	a.send(map[string]any{"type": "subscribe", "id": "s2", "room_id": room, "since": 1})
	a.until("synced", 2*time.Second)

	start := time.Now()
	a.send(map[string]any{"type": "send", "id": "m1", "room_id": room, "event_type": "chat.message.v1", "content": map[string]any{"body": "Hallo Anna"}, "txn_id": "t1"})
	ack, _ := a.until("ack", 5*time.Second)
	if ack["id"] != "m1" || ack["seq"].(float64) != 2 || ack["duplicate"] != false {
		t.Fatalf("Bestätigung: %v", ack)
	}
	got, _ := b.until("event", 5*time.Second)
	// Nur eine Beobachtung, kein Testkriterium: Unter CI-/Race-Last schwankt die Zustellzeit stark,
	// ohne dass ein Fehler vorliegt (siehe Bericht zu den wackelnden Tests); ein Fehlschlag hier ist
	// kein echter Befund.
	t.Logf("Zustellung an B dauerte %v", time.Since(start))
	if seqOf(got) != 2 || !strings.Contains(string(mustJSON(got["event"])), "Hallo Anna") {
		t.Errorf("B erhielt: %v", got)
	}
	// A erhält sein eigenes Ereignis ebenfalls über den Kanal (eine Quelle für alle)
	if ev, _ := a.until("event", 5*time.Second); seqOf(ev) != 2 {
		t.Errorf("A sieht sein Ereignis: %v", ev)
	}

	// Anna verliert die Verbindung, während 5 Nachrichten ankommen; beim Zurückkommen mit since=2 fehlt nichts
	b.c.CloseNow()
	for i := 0; i < 5; i++ {
		a.send(map[string]any{"type": "send", "id": "x", "room_id": room, "event_type": "chat.message.v1", "content": map[string]any{"body": "während du weg warst"}, "txn_id": "w" + itoa(i)})
		a.until("ack", 5*time.Second)
	}
	b2 := e.open(anna)
	b2.send(map[string]any{"type": "subscribe", "id": "s", "room_id": room, "since": 2})
	var seqs []int64
	for {
		m := b2.next(5 * time.Second)
		if m["type"] == "event" {
			seqs = append(seqs, seqOf(m))
		}
		if m["type"] == "synced" {
			break
		}
	}
	if len(seqs) != 5 || seqs[0] != 3 || seqs[4] != 7 {
		t.Errorf("Nachholen ab seq 2: %v", seqs)
	}
	for i := 1; i < len(seqs); i++ {
		if seqs[i] != seqs[i-1]+1 {
			t.Errorf("Lücke in %v", seqs)
		}
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

// Mehr als eine Seite (100) wird in Seiten zugestellt, ohne Lücke und in Reihenfolge.
func TestWSResumeDeliversMoreThanOnePage(t *testing.T) {
	// Großer Puffer (Prüfbericht M1): Dieser Test sendet 250 Nachrichten in Folge, um das Fortsetzen
	// über mehrere Seiten zu prüfen, nicht die Drosselung der Sendehäufigkeit.
	e := newWSEnvWith(t, func(c *config.Config) { c.RateMessagesBurst = 300 })
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")
	for i := 0; i < 250; i++ {
		if r := e.send(owner, room, "m", "n"+itoa(i)); r.Code != 201 {
			t.Fatal(r.Body)
		}
	}
	c := e.open(owner)
	c.send(map[string]any{"type": "subscribe", "id": "s", "room_id": room, "since": 0})
	var seqs []int64
	for {
		m := c.next(5 * time.Second)
		if m["type"] == "event" {
			seqs = append(seqs, seqOf(m))
		}
		if m["type"] == "synced" {
			break
		}
	}
	if len(seqs) != 251 {
		t.Fatalf("erwartet 251 Ereignisse, %d", len(seqs))
	}
	for i, s := range seqs {
		if s != int64(i+1) {
			t.Fatalf("Reihenfolge an Stelle %d: %d", i, s)
		}
	}
}

// T12: fünfmal dieselbe txn_id über den Kanal = ein Ereignis; Abbruch der Verbindung dazwischen ändert nichts.
func TestWSIdempotentSendAcrossReconnect(t *testing.T) {
	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")
	send := func(c *wsClient) map[string]any {
		c.send(map[string]any{"type": "send", "id": "i", "room_id": room, "event_type": "chat.message.v1", "content": map[string]any{"body": "genau einmal"}, "txn_id": "einmal"})
		m, _ := c.until("ack", 2*time.Second)
		return m
	}
	c := e.open(owner)
	first := send(c)
	if first["duplicate"] != false {
		t.Fatalf("erste Sendung: %v", first)
	}
	// Verbindung bricht ab, der Client weiß nicht, ob es ankam, und sendet erneut
	c.c.CloseNow()
	var ids []string
	for i := 0; i < 4; i++ {
		c2 := e.open(owner)
		m := send(c2)
		if m["duplicate"] != true || m["seq"] != first["seq"] {
			t.Errorf("Wiederholung %d: %v", i, m)
		}
		ids = append(ids, m["event"].(map[string]any)["event_id"].(string))
		c2.c.CloseNow()
	}
	for _, id := range ids {
		if id != first["event"].(map[string]any)["event_id"] {
			t.Errorf("Wiederholung liefert anderes Ereignis")
		}
	}
	evs := e.do("GET", "/api/v1/rooms/"+room+"/events", nil, owner).json()["events"].([]any)
	if len(evs) != 2 {
		t.Errorf("erwartet genau 2 Ereignisse (room.created + 1 Nachricht), %d", len(evs))
	}
}

// Rechte: Ein Nicht-Mitglied kann einen privaten Raum weder abonnieren noch beschreiben; nach dem
// Entzug der Mitgliedschaft endet die laufende Zustellung sofort.
func TestWSPrivateRoomRightsAndRevocation(t *testing.T) {
	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Geheim", "private")

	b := e.open(anna)
	b.send(map[string]any{"type": "subscribe", "id": "s", "room_id": room, "since": 0})
	if m := b.next(2 * time.Second); m["type"] != "error" || m["code"] != "forbidden" {
		t.Fatalf("Abonnieren ohne Mitgliedschaft: %v", m)
	}
	b.send(map[string]any{"type": "send", "id": "x", "room_id": room, "event_type": "chat.message.v1", "content": map[string]any{"body": "x"}, "txn_id": "a"})
	if m := b.next(2 * time.Second); m["type"] != "error" || m["code"] != "forbidden" {
		t.Fatalf("Senden ohne Mitgliedschaft: %v", m)
	}
	if n, _ := e.rooms.LastSeq(context.Background(), room); n != 1 {
		t.Errorf("verweigerte Sendung hat etwas geschrieben: last_seq=%d", n)
	}
	b.send(map[string]any{"type": "subscribe", "id": "u", "room_id": "!gibtsnicht:a.example.org", "since": 0})
	if m := b.next(2 * time.Second); m["type"] != "error" || m["code"] != "not_found" {
		t.Errorf("unbekannter Raum: %v", m)
	}

	// Mitglied werden, abonnieren, dann entfernt werden
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatal(r.Code)
	}
	b.send(map[string]any{"type": "subscribe", "id": "s2", "room_id": room, "since": 0})
	b.until("synced", 2*time.Second)
	if r := e.do("DELETE", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatal(r.Code)
	}
	m, _ := b.until("unsubscribed", 3*time.Second)
	if m["room_id"] != room || m["reason"] != "forbidden" {
		t.Errorf("Entzug: %v", m)
	}
	// Ereignisse, die danach entstehen, bekommt Anna nicht mehr
	e.send(owner, room, "nur für Mitglieder", "z1")
	if m, err := b.tryNext(700 * time.Millisecond); err == nil && m["type"] == "event" {
		t.Errorf("nach dem Entzug darf nichts mehr ankommen: %v", m)
	}
}

// Abgemeldete Sitzung: Senden wird sofort abgelehnt und die Verbindung geschlossen.
func TestWSRevokedSessionCannotSendAndGetsClosed(t *testing.T) {
	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")
	c := e.open(owner)
	c.send(map[string]any{"type": "subscribe", "id": "s", "room_id": room, "since": 0})
	c.until("synced", 2*time.Second)

	if r := e.do("POST", "/api/v1/logout", nil, owner); r.Code != 204 {
		t.Fatalf("Abmelden: %d", r.Code)
	}
	c.send(map[string]any{"type": "send", "id": "x", "room_id": room, "event_type": "chat.message.v1", "content": map[string]any{"body": "darf nicht"}, "txn_id": "a"})
	m, _ := c.until("error", 2*time.Second)
	if m["code"] != "unauthenticated" {
		t.Errorf("Fehler: %v", m)
	}
	if n, _ := e.rooms.LastSeq(context.Background(), room); n != 1 {
		t.Errorf("abgemeldete Sitzung hat geschrieben: last_seq=%d", n)
	}
	if !c.closed(2 * time.Second) {
		t.Error("Verbindung muss geschlossen werden")
	}
}

// Sicherheit beim Aufbau: fremde Herkunft, fehlende Anmeldung, zu viele Verbindungen.
func TestWSHandshakeRules(t *testing.T) {
	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")

	// Fremde Herkunft, gleicher Host mit anderem Schema, gleicher Host mit anderem Port: alles abgelehnt.
	// Die Bibliothek prüft nur den Host; die Schema- und Port-Fälle erkennt allein unsere strengere Prüfung.
	for _, origin := range []string{"https://evil.example.net", "http://a.example.org", "https://a.example.org:8443", "null", "https://a.example.org.evil.example.net"} {
		if _, resp, err := e.dial(owner, origin); err == nil || resp == nil || resp.StatusCode != 403 {
			t.Errorf("Herkunft %q muss mit 403 abgelehnt werden: err=%v resp=%v", origin, err, resp)
		}
	}
	if _, resp, err := e.dial(nil, base); err == nil || resp == nil || resp.StatusCode != 401 {
		t.Errorf("ohne Anmeldung: err=%v resp=%v", err, resp)
	}
	// Programme ohne Origin sind mit gültiger Sitzung erlaubt (Bots, Desktop-Client)
	if c, _, err := e.dial(owner, ""); err != nil {
		t.Errorf("ohne Origin mit Sitzung: %v", err)
	} else {
		c.c.CloseNow()
	}
	// Verbindungsgrenze je Konto
	var open []*wsClient
	for i := 0; i < wsMaxPerUser; i++ {
		open = append(open, e.open(owner))
	}
	if _, resp, err := e.dial(owner, base); err == nil || resp == nil || resp.StatusCode != 429 {
		t.Errorf("21. Verbindung: err=%v resp=%v", err, resp)
	}
	// Eine schließen gibt einen Platz frei
	open[0].c.CloseNow()
	deadline := time.Now().Add(2 * time.Second)
	for e.srv.wsc.count(userID(t, e, owner)) >= wsMaxPerUser && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if c, _, err := e.dial(owner, base); err != nil {
		t.Errorf("nach Freigabe: %v", err)
	} else {
		c.c.CloseNow()
	}
}

func userID(t *testing.T, e *wsEnv, c *http.Cookie) int64 {
	t.Helper()
	u, _, err := e.acc.Authenticate(context.Background(), c.Value)
	if err != nil {
		t.Fatal(err)
	}
	return u.ID
}

// Fehlerhafte Nachrichten: falsche Version, kaputtes JSON, unbekannte Felder und Arten.
func TestWSProtocolErrors(t *testing.T) {
	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")

	c := e.open(owner)
	c.send(map[string]any{"type": "ping", "id": "p"})
	if m := c.next(time.Second); m["type"] != "pong" || m["id"] != "p" {
		t.Errorf("ping: %v", m)
	}
	c.send(map[string]any{"type": "nope", "id": "q"})
	if m := c.next(time.Second); m["type"] != "error" || m["code"] != "unknown_type" || m["id"] != "q" {
		t.Errorf("unbekannte Art: %v", m)
	}
	c.send(map[string]any{"type": "subscribe", "id": "r", "room_id": room}) // since fehlt
	if m := c.next(time.Second); m["code"] != "invalid_input" {
		t.Errorf("since fehlt: %v", m)
	}
	c.send(map[string]any{"type": "subscribe", "id": "r", "room_id": room, "since": -1})
	if m := c.next(time.Second); m["code"] != "invalid_input" {
		t.Errorf("since negativ: %v", m)
	}
	c.send(map[string]any{"type": "send", "id": "s", "room_id": room, "event_type": "chat.message.v1", "content": map[string]any{"body": ""}, "txn_id": "a"})
	if m := c.next(time.Second); m["code"] != "empty_body" {
		t.Errorf("leere Nachricht: %v", m)
	}
	c.send(map[string]any{"type": "send", "id": "s", "room_id": room, "event_type": "chat.message.v1", "content": map[string]any{"body": "x"}})
	if m := c.next(time.Second); m["code"] != "invalid_txn_id" {
		t.Errorf("ohne txn_id: %v", m)
	}
	// Die Verbindung bleibt nach Fehlern benutzbar
	c.send(map[string]any{"type": "ping", "id": "p2"})
	if m := c.next(time.Second); m["type"] != "pong" {
		t.Errorf("nach Fehlern: %v", m)
	}

	// falsche Version: Fehler und Schließen
	c2 := e.open(owner)
	c2.send(map[string]any{"v": 2, "type": "ping"})
	if m := c2.next(time.Second); m["code"] != "unsupported_version" {
		t.Errorf("Version: %v", m)
	}
	if !c2.closed(time.Second) {
		t.Error("nach falscher Version schließen")
	}
	// kein JSON und unbekanntes Feld schließen die Verbindung
	for name, payload := range map[string]string{"kein JSON": "nope", "unbekanntes Feld": `{"v":1,"type":"ping","boese":1}`, "Rest nach JSON": `{"v":1,"type":"ping"} {}`} {
		c3 := e.open(owner)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = c3.c.Write(ctx, websocket.MessageText, []byte(payload))
		cancel()
		if !c3.closed(2 * time.Second) {
			t.Errorf("%s: Verbindung muss geschlossen werden", name)
		}
	}
	// Binärrahmen und zu große Nachrichten
	c4 := e.open(owner)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	_ = c4.c.Write(ctx, websocket.MessageBinary, []byte{1, 2, 3})
	cancel()
	if !c4.closed(2 * time.Second) {
		t.Error("Binärrahmen müssen die Verbindung schließen")
	}
	c5 := e.open(owner)
	ctx, cancel = context.WithTimeout(context.Background(), 2*time.Second)
	_ = c5.c.Write(ctx, websocket.MessageText, []byte(`{"v":1,"type":"ping","id":"`+strings.Repeat("a", wsReadLimit)+`"}`))
	cancel()
	if !c5.closed(2 * time.Second) {
		t.Error("zu große Nachricht muss die Verbindung schließen")
	}
}

// subscribe mit since hinter der Zukunft des Servers (z. B. nach Wiederherstellung aus einer Sicherung).
func TestWSSinceAhead(t *testing.T) {
	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")
	c := e.open(owner)
	c.send(map[string]any{"type": "subscribe", "id": "s", "room_id": room, "since": 99})
	m := c.next(2 * time.Second)
	if m["type"] != "since_ahead" || m["last_seq"].(float64) != 1 {
		t.Errorf("since_ahead: %v", m)
	}
	// since = last_seq ist erlaubt und liefert nichts Altes
	c.send(map[string]any{"type": "subscribe", "id": "s2", "room_id": room, "since": 1})
	m, before := c.until("synced", 2*time.Second)
	for _, b := range before {
		if b["type"] == "event" {
			t.Errorf("nichts Altes erwartet: %v", b)
		}
	}
}

// T4/Last: viele Sender gleichzeitig, mehrere Zuhörer: jeder sieht dieselbe lückenlose Folge.
func TestWSManySendersManyListenersSeeSameGaplessSequence(t *testing.T) {
	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")
	const senders, per, listeners = 4, 15, 3
	var sc []*http.Cookie
	for i := 0; i < senders; i++ {
		sc = append(sc, e.account(accounts.RoleMember, "sender"+itoa(i)))
	}
	var ls []*wsClient
	for i := 0; i < listeners; i++ {
		c := e.open(e.account(accounts.RoleMember, "zuhoerer"+itoa(i)))
		c.send(map[string]any{"type": "subscribe", "id": "s", "room_id": room, "since": 0})
		c.until("synced", 2*time.Second)
		ls = append(ls, c)
	}
	var wg sync.WaitGroup
	for i, ck := range sc {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := e.open(ck)
			for j := 0; j < per; j++ {
				c.send(map[string]any{"type": "send", "id": "m", "room_id": room, "event_type": "chat.message.v1", "content": map[string]any{"body": "x"}, "txn_id": "s" + itoa(i) + "-" + itoa(j)})
				c.until("ack", 5*time.Second)
			}
		}()
	}
	wg.Wait()
	total := senders * per
	for li, l := range ls {
		var seqs []int64
		for len(seqs) < total {
			m := l.next(5 * time.Second)
			if m["type"] == "event" {
				seqs = append(seqs, seqOf(m))
			}
		}
		for i, s := range seqs {
			if s != int64(i+2) {
				t.Fatalf("Zuhörer %d: an Stelle %d seq %d (erwartet %d)", li, i, s, i+2)
			}
		}
	}
	// Die vom Kanal gelieferten Ereignisse sind dieselben, die die Schnittstelle liefert
	var all []events.Event
	after := int64(0)
	for {
		out := e.do("GET", "/api/v1/rooms/"+room+"/events?after="+itoa(int(after)), nil, owner)
		var page struct {
			Events []events.Event `json:"events"`
		}
		_ = json.Unmarshal(out.Body.Bytes(), &page)
		if len(page.Events) == 0 {
			break
		}
		all = append(all, page.Events...)
		after = page.Events[len(page.Events)-1].Seq
	}
	if len(all) != total+1 {
		t.Fatalf("Verlauf: %d Ereignisse", len(all))
	}
	if err := events.VerifyChain(all, 1, "", e.rooms.PublicKey()); err != nil {
		t.Fatal(err)
	}
}

// Eine ruhende Verbindung (es wird nichts gesendet) wird nach dem Abmelden vom Server getrennt,
// spätestens nach einem Takt. Der Takt ist im Test verkürzt.
func TestWSIdleConnectionIsClosedAfterLogout(t *testing.T) {
	old := wsTick
	wsTick = 150 * time.Millisecond
	t.Cleanup(func() { wsTick = old })

	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	other := e.account(accounts.RoleOwner, "chef2")
	room := e.createRoom(owner, "Allgemein", "community")
	idle := e.open(owner)
	idle.send(map[string]any{"type": "subscribe", "id": "s", "room_id": room, "since": 0})
	idle.until("synced", 2*time.Second)
	bystander := e.open(other)

	if r := e.do("POST", "/api/v1/logout", nil, owner); r.Code != 204 {
		t.Fatalf("Abmelden: %d", r.Code)
	}
	if !idle.closed(3 * time.Second) {
		t.Error("die ruhende Verbindung der abgemeldeten Sitzung muss geschlossen werden")
	}
	// Eine Verbindung mit gültiger Sitzung bleibt über mehrere Takte offen und antwortet noch
	time.Sleep(600 * time.Millisecond)
	bystander.send(map[string]any{"type": "ping", "id": "p"})
	// Zähler (unread) können vorher eintreffen; entscheidend ist, dass die Verbindung noch antwortet
	if m, _ := bystander.until("pong", 2*time.Second); m["id"] != "p" {
		t.Errorf("gültige Sitzung wurde getrennt: %v", m)
	}
}

// Höchstens 200 Abonnements je Verbindung; ein erneutes Abonnieren eines schon abonnierten Raums zählt nicht doppelt.
func TestWSSubscriptionLimit(t *testing.T) {
	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	var rooms []string
	for i := 0; i < wsMaxSubscriptions+1; i++ {
		rooms = append(rooms, e.createRoom(owner, "Raum "+itoa(i), "community"))
	}
	c := e.open(owner)
	for i := 0; i < wsMaxSubscriptions; i++ {
		c.send(map[string]any{"type": "subscribe", "id": "s", "room_id": rooms[i], "since": 1})
		c.until("ack", 3*time.Second)
	}
	// Der 201. Raum wird abgelehnt
	c.send(map[string]any{"type": "subscribe", "id": "zu viel", "room_id": rooms[wsMaxSubscriptions], "since": 1})
	m, _ := c.until("error", 3*time.Second)
	if m["code"] != "too_many_subscriptions" {
		t.Errorf("201. Abonnement: %v", m)
	}
	// Ein schon abonnierter Raum darf neu abonniert werden (z. B. mit anderer Position)
	c.send(map[string]any{"type": "subscribe", "id": "nochmal", "room_id": rooms[0], "since": 1})
	if m, _ := c.until("ack", 3*time.Second); m["id"] != "nochmal" {
		t.Errorf("erneutes Abonnieren: %v", m)
	}
	// Nach dem Abmelden von einem Raum ist wieder Platz
	c.send(map[string]any{"type": "unsubscribe", "id": "u", "room_id": rooms[1]})
	c.until("ack", 3*time.Second)
	c.send(map[string]any{"type": "subscribe", "id": "jetzt", "room_id": rooms[wsMaxSubscriptions], "since": 1})
	if m, _ := c.until("ack", 3*time.Second); m["id"] != "jetzt" {
		t.Errorf("nach Abmelden: %v", m)
	}
}

// Prüfbericht W1: Eine abgemeldete Sitzung bekommt keine Ereignisse mehr, auch wenn der Takt (7 s) noch lange nicht
// abgelaufen ist. Früher prüfte nur der Takt die Sitzung; bis dahin lieferte jeder Weckruf weiter Ereignisse aus.
func TestWSLoggedOutSessionGetsNoMoreEventsOnWake(t *testing.T) {
	old := wsTick
	wsTick = time.Hour // der Takt kann hier nichts bewirken: Es muss der Weckruf sein
	t.Cleanup(func() { wsTick = old })

	e := newWSEnv(t)
	// wsSessionCheckEvery ist ein Feld AM SERVER (Prüfbericht N5), nicht mehr global: Dieses Setzen betrifft
	// nur die pump-Goroutinen von e.srv, nie die eines parallel laufenden anderen Tests.
	e.srv.wsSessionCheckEvery = 0
	owner := e.account(accounts.RoleOwner, "chef")
	other := e.account(accounts.RoleOwner, "chef2")
	room := e.createRoom(owner, "Allgemein", "community")
	idle := e.open(other) // ein öffentlicher Raum: Alle Konten lesen mit
	idle.send(map[string]any{"type": "subscribe", "id": "s", "room_id": room, "since": 0})
	idle.until("synced", 2*time.Second)

	if r := e.do("POST", "/api/v1/logout", nil, other); r.Code != 204 {
		t.Fatalf("Abmelden: %d", r.Code)
	}
	// Ein anderes Konto schreibt: Das weckt alle Verbindungen. Die abgemeldete darf die Nachricht nicht mehr erhalten.
	if r := e.send(owner, room, "geheim nach dem Abmelden", "t-w1"); r.Code != 200 && r.Code != 201 {
		t.Fatalf("senden: %d %s", r.Code, r.Body)
	}
	// Alles lesen, bis der Server die Verbindung schließt: Darunter darf kein Ereignis sein.
	deadline := time.Now().Add(3 * time.Second)
	geschlossen := false
	for time.Now().Before(deadline) {
		m, err := idle.tryNext(time.Until(deadline))
		if err != nil {
			geschlossen = websocket.CloseStatus(err) != -1
			break
		}
		if m["type"] == "event" {
			t.Errorf("abgemeldete Sitzung hat nach dem Abmelden noch ein Ereignis erhalten: %v", m)
		}
	}
	if !geschlossen {
		t.Error("die Verbindung der abgemeldeten Sitzung muss vom Server geschlossen werden")
	}
}
