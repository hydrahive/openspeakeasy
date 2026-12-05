package httpapi

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"shipit-connect/internal/accounts"
)

func (e *env) roomsOf(c *http.Cookie) map[string]map[string]any {
	e.t.Helper()
	r := e.do("GET", "/api/v1/rooms", nil, c)
	if r.Code != 200 {
		e.t.Fatalf("Räume: %d %s", r.Code, r.Body)
	}
	out := map[string]map[string]any{}
	for _, x := range r.json()["rooms"].([]any) {
		m := x.(map[string]any)
		out[m["room_id"].(string)] = m
	}
	return out
}

func num(m map[string]any, k string) int { return int(m[k].(float64)) }

func TestHTTPDirectMessageLifecycle(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")

	// Eröffnen: 201, dann 200 mit demselben Raum, auch in Gegenrichtung
	r := e.do("PUT", "/api/v1/dm/bob", nil, anna)
	if r.Code != 201 {
		t.Fatalf("anlegen: %d %s", r.Code, r.Body)
	}
	room := r.json()["room"].(map[string]any)
	id := room["room_id"].(string)
	if room["kind"] != "dm" || room["visibility"] != "private" || room["peer"].(map[string]any)["username"] != "bob" {
		t.Errorf("Raum: %v", room)
	}
	if room["capabilities"].(map[string]any)["room.manage"] != false {
		t.Errorf("Teilnehmer darf die Direktnachricht nicht verwalten: %v", room["capabilities"])
	}
	for name, c := range map[string]struct {
		c    *http.Cookie
		with string
	}{"gleiche Richtung": {anna, "bob"}, "Gegenrichtung": {bob, "anna"}} {
		r := e.do("PUT", "/api/v1/dm/"+c.with, nil, c.c)
		if r.Code != 200 || r.json()["room"].(map[string]any)["room_id"] != id {
			t.Errorf("%s: %d %s", name, r.Code, r.Body)
		}
	}
	// Schreiben, Lesen
	if m := e.send(anna, id, "hallo bob", "d1"); m.Code != 201 {
		t.Fatalf("senden: %d %s", m.Code, m.Body)
	}
	if got := e.roomsOf(bob)[id]; num(got, "unread") != 1 || got["peer"].(map[string]any)["username"] != "anna" {
		t.Errorf("bob: %v", got)
	}
	// Der Besitzer sieht sie nicht und kommt nicht heran
	if _, ok := e.roomsOf(owner)[id]; ok {
		t.Error("Besitzer sieht die Direktnachricht")
	}
	for name, rr := range map[string]resp{
		"lesen":       e.do("GET", "/api/v1/rooms/"+id+"/events", nil, owner),
		"schreiben":   e.send(owner, id, "x", "o1"),
		"einladen":    e.do("PUT", "/api/v1/rooms/"+id+"/members/chef", nil, owner),
		"Lesemarke":   e.do("PUT", "/api/v1/rooms/"+id+"/read", map[string]any{"seq": 1}, owner),
		"Kontensuche": e.do("GET", "/api/v1/users?room="+id, nil, owner),
	} {
		if rr.Code != 403 {
			t.Errorf("Besitzer %s: %d statt 403 (%s)", name, rr.Code, rr.Body)
		}
	}
	// Fehler
	if r := e.do("PUT", "/api/v1/dm/anna", nil, anna); r.Code != 400 || r.errCode() != "dm_with_self" {
		t.Errorf("mit sich selbst: %d %s", r.Code, r.Body)
	}
	if r := e.do("PUT", "/api/v1/dm/niemand", nil, anna); r.Code != 404 || r.errCode() != "user_not_found" {
		t.Errorf("unbekannt: %d %s", r.Code, r.Body)
	}
	if r := e.do("PUT", "/api/v1/dm/bob", nil, nil); r.Code != 401 {
		t.Errorf("ohne Anmeldung: %d", r.Code)
	}
}

func TestHTTPUsersSearch(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	e.account(accounts.RoleMember, "anton")
	priv := e.createRoom(owner, "Geheim", "private")

	r := e.do("GET", "/api/v1/users?q=an", nil, anna)
	us := r.json()["users"].([]any)
	if r.Code != 200 || len(us) != 1 || us[0].(map[string]any)["username"] != "anton" || us[0].(map[string]any)["id"] != "@anton:a.example.org" {
		t.Errorf("Suche: %d %s", r.Code, r.Body)
	}
	for _, leak := range []string{"password", "role", "hash", "email"} {
		if strings.Contains(strings.ToLower(r.Body.String()), leak) {
			t.Errorf("Antwort enthält %q: %s", leak, r.Body)
		}
	}
	if r := e.do("GET", "/api/v1/users?room="+priv, nil, anna); r.Code != 403 {
		t.Errorf("fremder privater Raum: %d", r.Code)
	}
	if r := e.do("GET", "/api/v1/users?room=!gibtsnicht:a.example.org", nil, anna); r.Code != 404 {
		t.Errorf("unbekannter Raum: %d", r.Code)
	}
	if r := e.do("GET", "/api/v1/users", nil, nil); r.Code != 401 {
		t.Errorf("ohne Anmeldung: %d", r.Code)
	}
}

func TestHTTPReadMarkAndUnread(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Allgemein", "community")
	for i, txt := range []string{"eins", "zwei", "drei"} {
		e.send(owner, room, txt, "t"+string(rune('a'+i)))
	}
	if got := e.roomsOf(anna)[room]; num(got, "unread") != 3 || num(got, "mentions") != 0 {
		t.Fatalf("vorher: %v", got)
	}
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/read", map[string]any{"seq": 3}, anna); r.Code != 200 || num(r.json(), "seq") != 3 {
		t.Fatalf("Lesemarke: %d %s", r.Code, r.Body)
	}
	if got := e.roomsOf(anna)[room]; num(got, "unread") != 1 {
		t.Errorf("nach seq 3: %v", got)
	}
	// ein kleinerer Wert ändert nichts, ein zu großer wird gekürzt
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/read", map[string]any{"seq": 1}, anna); num(r.json(), "seq") != 3 {
		t.Errorf("zurückgesetzt: %s", r.Body)
	}
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/read", map[string]any{"seq": 99999}, anna); num(r.json(), "seq") != 4 {
		t.Errorf("nicht gekürzt: %s", r.Body)
	}
	for name, body := range map[string]map[string]any{"fehlt": {}, "negativ": {"seq": -1}, "Text": {"seq": "x"}, "fremdes Feld": {"seq": 1, "x": 1}} {
		if r := e.do("PUT", "/api/v1/rooms/"+room+"/read", body, anna); r.Code != 400 {
			t.Errorf("%s: %d statt 400 (%s)", name, r.Code, r.Body)
		}
	}
	if got := e.roomsOf(anna)[room]; num(got, "unread") != 0 {
		t.Errorf("zum Schluss: %v", got)
	}
}

func TestHTTPMentionsEndToEnd(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Allgemein", "community")
	r := e.post(owner, room, evBody("chat.message.v1", map[string]any{"body": "@anna schau", "mentions": []string{"@anna:a.example.org"}}, "m1"))
	if r.Code != 201 {
		t.Fatalf("senden: %d %s", r.Code, r.Body)
	}
	if got := e.roomsOf(anna)[room]; num(got, "unread") != 1 || num(got, "mentions") != 1 {
		t.Errorf("anna: %v", got)
	}
	bad := e.post(owner, room, evBody("chat.message.v1", map[string]any{"body": "hallo", "mentions": []string{"@anna:a.example.org"}}, "m2"))
	if bad.Code != 400 || bad.errCode() != "mention_not_in_body" {
		t.Errorf("ohne @name im Text: %d %s", bad.Code, bad.Body)
	}
	priv := e.createRoom(owner, "Geheim", "private")
	bad = e.post(owner, priv, evBody("chat.message.v1", map[string]any{"body": "@anna", "mentions": []string{"@anna:a.example.org"}}, "m3"))
	if bad.Code != 400 || bad.errCode() != "mention_cannot_read" {
		t.Errorf("Nicht-Mitglied erwähnen: %d %s", bad.Code, bad.Body)
	}
}

// Der Kanal meldet Zähler: zuerst alle Räume, danach nur Änderungen; eine neue Direktnachricht eines anderen
// Kontos erscheint ohne Neuladen; Lesen auf einem Gerät setzt die Zähler auf allen zurück.
func TestWSUnreadPushAcrossDevices(t *testing.T) {
	old := wsTick
	wsTick = 200 * time.Millisecond
	t.Cleanup(func() { wsTick = old })
	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")
	room := e.createRoom(owner, "Allgemein", "community")

	byRoom := func(m map[string]any) map[string]map[string]any {
		out := map[string]map[string]any{}
		for _, x := range m["rooms"].([]any) {
			y := x.(map[string]any)
			out[y["room_id"].(string)] = y
		}
		return out
	}
	// Gerät 1 und 2 von Anna; beide bekommen zuerst den Gesamtstand
	d1, d2 := e.open(anna), e.open(anna)
	d1.send(map[string]any{"type": "watch_unread", "id": "w1"})
	d2.send(map[string]any{"type": "watch_unread", "id": "w2"})
	first, _ := d1.until("unread", 3*time.Second)
	if g := byRoom(first)[room]; g == nil || num(g, "unread") != 0 || num(g, "last_seq") != 1 {
		t.Fatalf("Gesamtstand: %v", first)
	}
	d2.until("unread", 3*time.Second)

	// Neue Nachricht: beide Geräte erfahren die neue Zahl, andere Räume werden nicht wiederholt
	e.send(owner, room, "hallo", "n1")
	m, _ := d1.until("unread", 3*time.Second)
	if len(byRoom(m)) != 1 || num(byRoom(m)[room], "unread") != 1 {
		t.Errorf("Änderung: %v", m)
	}
	d2.until("unread", 3*time.Second)

	// Lesen auf Gerät 1: beide sehen 0
	e.do("PUT", "/api/v1/rooms/"+room+"/read", map[string]any{"seq": 2}, anna)
	for i, d := range []*wsClient{d1, d2} {
		m, _ := d.until("unread", 3*time.Second)
		if num(byRoom(m)[room], "unread") != 0 {
			t.Errorf("Gerät %d nach dem Lesen: %v", i+1, m)
		}
	}
	// Ruhe: ohne Änderung kommt nichts mehr (nur der Takt prüft, meldet aber nichts). Ein Lesen mit abgelaufener
	// Frist beendet bei dieser Bibliothek die Verbindung, deshalb dient dafür Gerät 2; Gerät 1 wird weiter gebraucht.
	if m, err := d2.tryNext(700 * time.Millisecond); err == nil && m["type"] == "unread" {
		t.Errorf("unveränderter Stand wurde erneut gemeldet: %v", m)
	}

	// Bob eröffnet eine Direktnachricht mit Anna: sie erscheint bei Anna sofort
	dm := e.do("PUT", "/api/v1/dm/anna", nil, bob).json()["room"].(map[string]any)["room_id"].(string)
	m, _ = d1.until("unread", 3*time.Second)
	if g := byRoom(m)[dm]; g == nil || num(g, "unread") != 0 {
		t.Errorf("neue Direktnachricht: %v", m)
	}
	e.send(bob, dm, "hi anna", "b1")
	m, _ = d1.until("unread", 3*time.Second)
	if g := byRoom(m)[dm]; g == nil || num(g, "unread") != 1 {
		t.Errorf("Nachricht in der Direktnachricht: %v", m)
	}
	// Annas Zähler enthalten keinen Raum, den sie nicht sehen darf
	priv := e.createRoom(owner, "Geheim", "private")
	e.send(owner, priv, "geheim", "g1")
	// Eine feste Frist (kein „bis Ruhe herrscht“): Meldet der Server dauernd, scheitert der Test, statt zu hängen.
	deadline := time.Now().Add(1200 * time.Millisecond)
	for time.Now().Before(deadline) {
		m, err := d1.tryNext(time.Until(deadline))
		if err != nil {
			break
		}
		if m["type"] == "unread" {
			if _, leak := byRoom(m)[priv]; leak {
				t.Fatalf("Zähler eines privaten Raums für ein Nicht-Mitglied: %v", m)
			}
		}
	}
}

// Der Gesamtstand kommt sofort nach dem Aufbau, nicht erst beim nächsten Takt (der Takt ist hier der echte).
func TestWSUnreadStateArrivesRightAfterConnecting(t *testing.T) {
	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Allgemein", "community")
	e.send(owner, room, "hallo", "n1")
	e.send(owner, room, "noch eins", "n2")

	start := time.Now()
	c := e.open(anna) // ohne subscribe: wie die Startseite
	c.send(map[string]any{"type": "watch_unread", "id": "w"})
	m, _ := c.until("unread", 2*time.Second)
	if time.Since(start) > 2*time.Second {
		t.Fatalf("zu spät: %v", time.Since(start))
	}
	got := m["rooms"].([]any)[0].(map[string]any)
	if got["room_id"] != room || num(got, "unread") != 2 {
		t.Errorf("Gesamtstand: %v", m)
	}
}

// Ohne watch_unread kommt nie ein Zähler: Bots und ältere Clients bleiben unbehelligt.
func TestWSNoUnreadWithoutAsking(t *testing.T) {
	old := wsTick
	wsTick = 100 * time.Millisecond
	t.Cleanup(func() { wsTick = old })
	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Allgemein", "community")
	c := e.open(anna)
	e.send(owner, room, "hallo", "n1")
	// Mehrere Takte lang darf nichts außer Antworten auf eigene Anfragen kommen. Das Lesen mit Frist beendet am
	// Ende die Verbindung dieses Clients; danach prüft der Test nichts mehr.
	deadline := time.Now().Add(600 * time.Millisecond)
	for time.Now().Before(deadline) {
		if m, err := c.tryNext(time.Until(deadline)); err == nil {
			t.Fatalf("ungebetene Nachricht: %v", m)
		}
	}
}

// Ein späteres watch_unread liefert wieder den Gesamtstand, auch wenn nichts geändert ist.
func TestWSWatchUnreadTwiceGivesFullStateAgain(t *testing.T) {
	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Allgemein", "community")
	c := e.open(anna)
	for i := 0; i < 2; i++ {
		c.send(map[string]any{"type": "watch_unread", "id": "w"})
		m, _ := c.until("unread", 2*time.Second)
		rs := m["rooms"].([]any)
		if len(rs) != 1 || rs[0].(map[string]any)["room_id"] != room {
			t.Fatalf("Durchgang %d: %v", i, m)
		}
	}
}

// Ein Konto ohne lesbare Räume bekommt trotzdem eine (leere) Gesamtmeldung.
func TestWSWatchUnreadWithNoRoomsStillAnswers(t *testing.T) {
	e := newWSEnv(t)
	anna := e.account(accounts.RoleMember, "anna")
	c := e.open(anna)
	c.send(map[string]any{"type": "watch_unread", "id": "w"})
	m, _ := c.until("unread", 2*time.Second)
	if rs, ok := m["rooms"].([]any); !ok || len(rs) != 0 {
		t.Errorf("leere Gesamtmeldung erwartet: %v", m)
	}
}
