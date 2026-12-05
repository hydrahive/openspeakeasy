package httpapi

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"shipit-connect/internal/accounts"
	"shipit-connect/internal/presence"
)

func onlineOf(m map[string]any) []string {
	var out []string
	for _, x := range m["online"].([]any) {
		out = append(out, x.(string))
	}
	return out
}

// withPresence ersetzt das Verzeichnis durch eines mit kurzer Schonfrist, damit Tests nicht warten.
func withPresence(e *wsEnv, grace time.Duration) { e.srv.presence = presence.New(grace) }

func (c *wsClient) watchPresence() map[string]any {
	c.t.Helper()
	c.send(map[string]any{"type": "watch_presence", "id": "wp"})
	m, _ := c.until("presence", 3*time.Second)
	return m
}

// Anwesenheit beginnt mit dem vollständigen Stand und folgt dann dem Kommen und Gehen. Ein zweiter Tab desselben
// Kontos ändert nichts; erst die letzte Verbindung macht ein Konto offline.
func TestWSPresenceStartsFullThenFollowsComingAndGoing(t *testing.T) {
	e := newWSEnv(t)
	withPresence(e, 40*time.Millisecond)
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")

	a := e.open(anna)
	if got := onlineOf(a.watchPresence()); !reflect.DeepEqual(got, []string{"anna"}) {
		t.Fatalf("Gesamtstand: %v", got)
	}
	b1 := e.open(bob)
	m, _ := a.until("presence", 3*time.Second)
	if got := onlineOf(m); !reflect.DeepEqual(got, []string{"anna", "bob"}) {
		t.Fatalf("bob kommt: %v", got)
	}
	b2 := e.open(bob) // zweiter Tab desselben Kontos
	_ = b2
	b1.c.Close(websocket.StatusNormalClosure, "") // erster Tab zu, der zweite bleibt
	time.Sleep(300 * time.Millisecond)            // länger als Schonfrist und mehrere Takte

	// Anna liest nach dem Sleep nur noch, was wirklich kam: nichts, denn bob ist weiter online.
	// (Eine Meldung wäre ein Fehler. Das Lesen mit Frist beendet am Ende die Verbindung dieses Clients.)
	if m, err := a.tryNext(200 * time.Millisecond); err == nil {
		t.Fatalf("bob ist über den zweiten Tab weiter online, es darf nichts gemeldet werden: %v", m)
	}
	// Frisch verbunden bekommt jeder den vollständigen Stand
	c := e.open(anna)
	if got := onlineOf(c.watchPresence()); !reflect.DeepEqual(got, []string{"anna", "bob"}) {
		t.Fatalf("frisch verbunden: %v", got)
	}
}

func TestWSPresenceGoesOfflineAfterLastConnectionClosed(t *testing.T) {
	e := newWSEnv(t)
	withPresence(e, 40*time.Millisecond)
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")
	a := e.open(anna)
	a.watchPresence()
	b := e.open(bob)
	a.until("presence", 3*time.Second) // bob da
	b.c.Close(websocket.StatusNormalClosure, "")
	m, _ := a.until("presence", 3*time.Second)
	if got := onlineOf(m); !reflect.DeepEqual(got, []string{"anna"}) {
		t.Fatalf("bob ist gegangen: %v", got)
	}
}

// Ohne watch_presence kommt nie eine Anwesenheitsmeldung (Bots und ältere Clients bleiben unbehelligt), und die
// Verbindung zählt trotzdem als online.
func TestWSPresenceOnlyOnRequestButEveryConnectionCounts(t *testing.T) {
	e := newWSEnv(t)
	withPresence(e, 20*time.Millisecond)
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")
	quiet := e.open(anna) // fordert nichts an
	watcher := e.open(bob)
	if got := onlineOf(watcher.watchPresence()); !reflect.DeepEqual(got, []string{"anna", "bob"}) {
		t.Fatalf("auch wer nichts anfordert, ist online: %v", got)
	}
	deadline := time.Now().Add(400 * time.Millisecond)
	for time.Now().Before(deadline) {
		if m, err := quiet.tryNext(time.Until(deadline)); err == nil {
			t.Fatalf("ungebetene Nachricht: %v", m)
		}
	}
}

// Ein späteres watch_presence liefert wieder den vollständigen Stand, auch wenn sich nichts geändert hat.
func TestWSPresenceTwiceGivesFullStateAgain(t *testing.T) {
	e := newWSEnv(t)
	anna := e.account(accounts.RoleMember, "anna")
	c := e.open(anna)
	for i := 0; i < 2; i++ {
		if got := onlineOf(c.watchPresence()); !reflect.DeepEqual(got, []string{"anna"}) {
			t.Fatalf("Durchgang %d: %v", i, got)
		}
	}
}

// ---- T9: harter Abbruch ----

// rawConn ist eine echte Verbindung, die der Test hart kappen kann: Die Leitung verschwindet, ohne dass der
// Server ein Schließen sieht oder Pings beantwortet werden. Genau das passiert bei einem abgestürzten Browser
// oder einem abgezogenen Netzwerkkabel.
type rawConn struct {
	t    *testing.T
	c    *websocket.Conn
	conn *recordingConn
}

// recordingConn merkt sich die Verbindung und kann sie kappen.
type recordingConn struct {
	net.Conn
}

func dialRaw(t *testing.T, ts *httptest.Server, cookie *http.Cookie) *rawConn {
	t.Helper()
	rc := &rawConn{t: t}
	hc := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		if err == nil {
			rc.conn = &recordingConn{c}
		}
		return rc.conn, err
	}}}
	h := http.Header{}
	h.Set("Cookie", cookie.Name+"="+cookie.Value)
	h.Set("Origin", base)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/api/v1/ws", &websocket.DialOptions{HTTPClient: hc, HTTPHeader: h})
	if err != nil {
		t.Fatal(err)
	}
	rc.c = c
	t.Cleanup(func() { c.CloseNow() })
	if m := rc.read(2 * time.Second); m["type"] != "ready" {
		t.Fatalf("erste Nachricht: %v", m)
	}
	return rc
}

func (r *rawConn) read(d time.Duration) map[string]any {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	_, b, err := r.c.Read(ctx)
	if err != nil {
		r.t.Fatalf("lesen: %v", err)
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

func (r *rawConn) watch() {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := r.c.Write(ctx, websocket.MessageText, []byte(`{"v":1,"type":"watch_presence","id":"w"}`)); err != nil {
		r.t.Fatal(err)
	}
}

// presenceOnline liest, bis eine Anwesenheitsmeldung kommt, und liefert die Liste.
func (r *rawConn) presenceOnline(d time.Duration) []string {
	r.t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Until(deadline))
		_, b, err := r.c.Read(ctx)
		cancel()
		if err != nil {
			r.t.Fatalf("auf presence gewartet: %v", err)
		}
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		if m["type"] == "presence" {
			return onlineOf(m)
		}
	}
	r.t.Fatalf("keine presence-Meldung binnen %v", d)
	return nil
}

// vanish lässt die Leitung verschwinden: keine Schließen-Nachricht, keine Antworten mehr. Die Verbindung wird
// nicht geschlossen, sondern nur nicht mehr bedient; das ist ein abgestürzter Browser.
func (r *rawConn) vanish() {
	// Der Client liest nie wieder: Pings des Servers bleiben unbeantwortet (die Bibliothek beantwortet Pings nur
	// beim Lesen). Die Leitung selbst bleibt offen, es kommt also auch kein Fehler beim Server an.
	r.t.Helper()
}

func TestT9_HardCloseMakesAccountOfflineWithin15Seconds(t *testing.T) {
	oldTick, oldPing := wsTick, wsPingTimeout
	// Die echten Werte (7 s Takt, 4 s Wartezeit, 3 s Schonfrist) werden unten gerechnet. Der Test selbst läuft
	// im Verhältnis 1:50, damit er nicht eine Viertelminute dauert.
	wsTick, wsPingTimeout = 140*time.Millisecond, 80*time.Millisecond
	t.Cleanup(func() { wsTick, wsPingTimeout = oldTick, oldPing })

	e := newEnv(t)
	e.srv.presence = presence.New(60 * time.Millisecond)
	ts := httptest.NewServer(e.h)
	t.Cleanup(ts.Close)
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")

	watcher := dialRaw(t, ts, bob)
	watcher.watch()
	if got := watcher.presenceOnline(2 * time.Second); !reflect.DeepEqual(got, []string{"bob"}) {
		t.Fatalf("Start: %v", got)
	}
	victim := dialRaw(t, ts, anna)
	if got := watcher.presenceOnline(2 * time.Second); !reflect.DeepEqual(got, []string{"anna", "bob"}) {
		t.Fatalf("anna kommt: %v", got)
	}

	// Annas Browser stürzt ab: Er liest nie wieder und antwortet auf keinen Ping. Der Server merkt es nur über
	// den Takt (Ping ohne Antwort).
	start := time.Now()
	victim.vanish()
	got := watcher.presenceOnline(5 * time.Second)
	took := time.Since(start)
	if !reflect.DeepEqual(got, []string{"bob"}) {
		t.Fatalf("anna muss offline sein: %v", got)
	}
	// Obergrenze im Verhältnis 1:50: Takt + Wartezeit + Schonfrist, mit Reserve für langsame Rechner
	if limit := 140*time.Millisecond + 80*time.Millisecond + 60*time.Millisecond + 500*time.Millisecond; took > limit {
		t.Errorf("zu langsam: %v (Grenze %v)", took, limit)
	}
	t.Logf("harter Abbruch bis offline: %v bei Takt 140 ms, Wartezeit 80 ms, Schonfrist 60 ms", took)

	// Die echten Werte halten die 15 Sekunden der Anforderung ein: Takt + Wartezeit + Schonfrist
	if worst := oldTick + oldPing + presenceGrace; worst > 15*time.Second {
		t.Errorf("echte Werte: schlimmster Fall %v überschreitet 15 s (Takt %v, Wartezeit %v, Schonfrist %v)", worst, oldTick, oldPing, presenceGrace)
	}
}

// ---- Mitgliederliste ----

func TestHTTPMembersListFollowsRoomRights(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")
	cleo := e.account(accounts.RoleMember, "cleo")
	names := func(r resp) []string {
		if r.Code != 200 {
			t.Fatalf("Mitglieder: %d %s", r.Code, r.Body)
		}
		var out []string
		for _, x := range r.json()["members"].([]any) {
			out = append(out, x.(map[string]any)["username"].(string))
		}
		return out
	}

	pub := e.createRoom(owner, "Offen", "community")
	got := names(e.do("GET", "/api/v1/rooms/"+pub+"/members", nil, anna))
	if !reflect.DeepEqual(got, []string{"chef", "anna", "bob", "cleo"}) {
		t.Errorf("offener Raum: Besitzer zuerst, dann alphabetisch, das eigene Konto dabei: %v", got)
	}
	r := e.do("GET", "/api/v1/rooms/"+pub+"/members", nil, anna)
	first := r.json()["members"].([]any)[0].(map[string]any)
	if first["owner"] != true || first["id"] != "@chef:a.example.org" || first["display_name"] != "chef" {
		t.Errorf("Felder: %v", first)
	}
	for _, leak := range []string{"password", "hash", "email", "session"} {
		if strings.Contains(strings.ToLower(r.Body.String()), leak) {
			t.Errorf("Antwort enthält %q: %s", leak, r.Body)
		}
	}

	priv := e.createRoom(owner, "Intern", "private")
	e.do("PUT", "/api/v1/rooms/"+priv+"/members/anna", nil, owner)
	if got := names(e.do("GET", "/api/v1/rooms/"+priv+"/members", nil, anna)); !reflect.DeepEqual(got, []string{"chef", "anna"}) {
		t.Errorf("privater Raum nur eingetragene: %v", got)
	}
	if r := e.do("GET", "/api/v1/rooms/"+priv+"/members", nil, bob); r.Code != 403 {
		t.Errorf("Nicht-Mitglied: %d", r.Code)
	}
	dm := e.do("PUT", "/api/v1/dm/cleo", nil, bob).json()["room"].(map[string]any)["room_id"].(string)
	if got := names(e.do("GET", "/api/v1/rooms/"+dm+"/members", nil, cleo)); !reflect.DeepEqual(got, []string{"bob", "cleo"}) {
		t.Errorf("Direktnachricht: genau die beiden: %v", got)
	}
	if r := e.do("GET", "/api/v1/rooms/"+dm+"/members", nil, owner); r.Code != 403 {
		t.Errorf("Besitzer sieht die Mitglieder einer fremden Direktnachricht: %d", r.Code)
	}
	if r := e.do("GET", "/api/v1/rooms/!gibtsnicht:a.example.org/members", nil, anna); r.Code != 404 {
		t.Errorf("unbekannter Raum: %d", r.Code)
	}
}
