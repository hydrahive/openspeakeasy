package httpapi

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"shipit-connect/internal/accounts"
)

func (e *env) post(c *http.Cookie, room string, body map[string]any) resp {
	e.t.Helper()
	return e.do("POST", "/api/v1/rooms/"+room+"/events", body, c)
}

func evBody(typ string, content map[string]any, txn string) map[string]any {
	return map[string]any{"type": typ, "content": content, "txn_id": txn}
}

func eventID(r resp) string {
	return r.json()["event"].(map[string]any)["event_id"].(string)
}

// T5 über die Schnittstelle: Statuscodes, Inhalt weg, keine Reste in Antworten.
func TestHTTPEditDeleteRulesAndStatusCodes(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Allgemein", "community")
	secret := "ghp_GEHEIMERTOKEN1234567890"
	m := e.send(anna, room, "Token: "+secret, "m1")
	if m.Code != 201 {
		t.Fatal(m.Body)
	}
	id := eventID(m)

	// fremd: 403, auch für den Besitzer
	for name, c := range map[string]*http.Cookie{"Besitzer": owner} {
		if r := e.post(c, room, evBody("chat.delete.v1", map[string]any{"target": id}, "x1")); r.Code != 403 {
			t.Errorf("%s löscht fremde Nachricht: %d %s", name, r.Code, r.Body)
		}
		if r := e.post(c, room, evBody("chat.edit.v1", map[string]any{"target": id, "body": "x"}, "x2")); r.Code != 403 {
			t.Errorf("%s bearbeitet fremde Nachricht: %d", name, r.Code)
		}
	}
	// unbekanntes Ziel: 404; ungültiges Ziel: 400
	if r := e.post(anna, room, evBody("chat.delete.v1", map[string]any{"target": "$" + strings.Repeat("Q", 43)}, "x3")); r.Code != 404 {
		t.Errorf("unbekanntes Ziel: %d", r.Code)
	}
	if r := e.post(anna, room, evBody("chat.delete.v1", map[string]any{"target": "abc"}, "x4")); r.Code != 400 {
		t.Errorf("ungültiges Ziel: %d", r.Code)
	}
	// Bearbeiten klappt, bleibt lesbar
	if r := e.post(anna, room, evBody("chat.edit.v1", map[string]any{"target": id, "body": "Token: " + secret + " (korrigiert)"}, "x5")); r.Code != 201 {
		t.Fatalf("Bearbeiten: %d %s", r.Code, r.Body)
	}
	// Löschen
	d := e.post(anna, room, evBody("chat.delete.v1", map[string]any{"target": id}, "x6"))
	if d.Code != 201 {
		t.Fatalf("Löschen: %d %s", d.Code, d.Body)
	}
	// zweites Löschen und Bearbeiten danach: 409
	if r := e.post(anna, room, evBody("chat.delete.v1", map[string]any{"target": id}, "x7")); r.Code != 409 || r.errCode() != "target_deleted" {
		t.Errorf("zweites Löschen: %d %s", r.Code, r.Body)
	}
	if r := e.post(anna, room, evBody("chat.edit.v1", map[string]any{"target": id, "body": "zurück"}, "x8")); r.Code != 409 {
		t.Errorf("Bearbeiten nach Löschen: %d", r.Code)
	}
	// Wiederholung des Löschens: 200 duplicate
	if r := e.post(anna, room, evBody("chat.delete.v1", map[string]any{"target": id}, "x6")); r.Code != 200 || r.json()["duplicate"] != true {
		t.Errorf("Wiederholung der Löschung: %d %s", r.Code, r.Body)
	}
	// Nirgends in einer Antwort der Schnittstelle steht der Text noch, auch nicht für andere Konten
	for name, c := range map[string]*http.Cookie{"Verfasserin": anna, "Besitzer": owner} {
		for _, q := range []string{"", "?after=0", "?before=0&limit=100", "?after=1&limit=2"} {
			r := e.do("GET", "/api/v1/rooms/"+room+"/events"+q, nil, c)
			if strings.Contains(r.Body.String(), secret) {
				t.Errorf("%s %q: der gelöschte Text steht noch in der Antwort", name, q)
			}
		}
	}
	// Wiederholung der ursprünglichen Sendung bringt den Text nicht zurück
	again := e.send(anna, room, "Token: "+secret, "m1")
	if again.Code != 200 || strings.Contains(again.Body.String(), secret) || again.json()["duplicate"] != true {
		t.Errorf("Wiederholung nach Löschung: %d %s", again.Code, again.Body)
	}
}

func TestHTTPThreadRules(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Allgemein", "community")
	root := eventID(e.send(owner, room, "Frage", "q"))
	r := e.post(anna, room, evBody("chat.message.v1", map[string]any{"body": "Antwort", "thread_root": root}, "a1"))
	if r.Code != 201 {
		t.Fatalf("Antwort: %d %s", r.Code, r.Body)
	}
	reply := eventID(r)
	if r := e.post(anna, room, evBody("chat.message.v1", map[string]any{"body": "x", "thread_root": reply}, "a2")); r.Code != 400 || r.errCode() != "thread_root_is_reply" {
		t.Errorf("Antwort auf Antwort: %d %s", r.Code, r.Body)
	}
	if r := e.post(anna, room, evBody("chat.message.v1", map[string]any{"body": "x", "thread_root": "$" + strings.Repeat("Q", 43)}, "a3")); r.Code != 404 {
		t.Errorf("unbekannter Ursprung: %d", r.Code)
	}
	e.post(owner, room, evBody("chat.delete.v1", map[string]any{"target": root}, "d"))
	if r := e.post(anna, room, evBody("chat.message.v1", map[string]any{"body": "x", "thread_root": root}, "a4")); r.Code != 409 || r.errCode() != "thread_root_deleted" {
		t.Errorf("gelöschter Ursprung: %d %s", r.Code, r.Body)
	}
}

// Der Echtzeit-Kanal liefert Löschungen als Ereignisse; ein Zuhörer, der die Nachricht schon hatte, bekommt das
// Löschereignis, und wer später lädt, sieht keinen Text mehr.
func TestWSDeleteIsDeliveredAndLateJoinersSeeNoText(t *testing.T) {
	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")
	room := e.createRoom(owner, "Allgemein", "community")

	b := e.open(bob)
	b.send(map[string]any{"type": "subscribe", "id": "s", "room_id": room, "since": 1})
	b.until("synced", 2*time.Second)

	a := e.open(anna)
	a.send(map[string]any{"type": "send", "id": "m", "room_id": room, "event_type": "chat.message.v1", "content": map[string]any{"body": "ZUGANG-4711"}, "txn_id": "m1"})
	ack, _ := a.until("ack", 2*time.Second)
	id := ack["event"].(map[string]any)["event_id"].(string)
	got, _ := b.until("event", 2*time.Second)
	if !strings.Contains(string(mustJSON(got)), "ZUGANG-4711") {
		t.Fatalf("Bob muss die Nachricht sehen: %v", got)
	}
	a.send(map[string]any{"type": "send", "id": "d", "room_id": room, "event_type": "chat.delete.v1", "content": map[string]any{"target": id}, "txn_id": "d1"})
	a.until("ack", 2*time.Second)
	del, _ := b.until("event", 2*time.Second)
	if del["event"].(map[string]any)["type"] != "chat.delete.v1" {
		t.Errorf("Bob muss das Löschereignis bekommen: %v", del)
	}
	// ein Spätankömmling bekommt die geschwärzte Nachricht
	c := e.open(owner)
	c.send(map[string]any{"type": "subscribe", "id": "s", "room_id": room, "since": 0})
	var all []map[string]any
	for {
		m := c.next(2 * time.Second)
		if m["type"] == "event" {
			all = append(all, m)
		}
		if m["type"] == "synced" {
			break
		}
	}
	for _, m := range all {
		if strings.Contains(string(mustJSON(m)), "ZUGANG-4711") {
			t.Errorf("Spätankömmling bekommt den gelöschten Text: %v", m)
		}
	}
	if len(all) != 3 { // room.created, Nachricht (geschwärzt), Löschung
		t.Errorf("erwartet 3 Ereignisse, %d", len(all))
	}
	if all[1]["event"].(map[string]any)["content_salt"] != "" {
		t.Errorf("die Nachricht muss geschwärzt sein: %v", all[1])
	}
}
