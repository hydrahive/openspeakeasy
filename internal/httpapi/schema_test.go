package httpapi

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"openspeakeasy/internal/accounts"
)

// Die Schemas unter protocol/schemas sind der Vertrag mit Clients, Bots und später anderen Servern.
// Dieser Test prüft sie gegen echte Nachrichten des laufenden Servers und gegen absichtlich falsche.

const schemaBase = "https://schemas.invalid/speakeasy/"

func loadSchemas(t *testing.T) *jsonschema.Compiler {
	t.Helper()
	dir := filepath.Join("..", "..", "protocol", "schemas")
	files, err := filepath.Glob(filepath.Join(dir, "*.schema.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("keine Schemas in %s: %v", dir, err)
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if err := c.AddResource(schemaBase+filepath.Base(f), doc); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
	return c
}

type validator struct {
	t *testing.T
	c *jsonschema.Compiler
}

func (v validator) schema(name string) *jsonschema.Schema {
	v.t.Helper()
	s, err := v.c.Compile(schemaBase + name)
	if err != nil {
		v.t.Fatalf("Schema %s lässt sich nicht übersetzen: %v", name, err)
	}
	return s
}

func (v validator) check(name string, doc []byte) error {
	v.t.Helper()
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc))
	if err != nil {
		v.t.Fatalf("kein JSON: %s", doc)
	}
	return v.schema(name).Validate(inst)
}

func (v validator) mustPass(name string, doc []byte) {
	v.t.Helper()
	if err := v.check(name, doc); err != nil {
		v.t.Errorf("%s müsste %s akzeptieren:\n%s\n%v", name, doc, doc, err)
	}
}

func (v validator) mustFail(why, name string, doc []byte) {
	v.t.Helper()
	if v.check(name, doc) == nil {
		v.t.Errorf("%s: %s müsste abgelehnt werden (%s): %s", name, why, why, doc)
	}
}

func TestEverySchemaCompiles(t *testing.T) {
	c := loadSchemas(t)
	files, _ := filepath.Glob(filepath.Join("..", "..", "protocol", "schemas", "*.schema.json"))
	for _, f := range files {
		if _, err := c.Compile(schemaBase + filepath.Base(f)); err != nil {
			t.Errorf("%s: %v", filepath.Base(f), err)
		}
	}
}

// Alles, was der Server in einer echten Sitzung sendet und empfängt, muss zu den Schemas passen.
func TestRealTrafficMatchesSchemas(t *testing.T) {
	v := validator{t, loadSchemas(t)}
	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Allgemein", "community")
	priv := e.createRoom(owner, "Geheim", "private")

	// Antworten der HTTP-Schnittstelle
	body := e.do("GET", "/api/v1/rooms/"+room+"/events", nil, owner).Body.Bytes()
	var page struct {
		Events []json.RawMessage `json:"events"`
	}
	_ = json.Unmarshal(body, &page)
	if len(page.Events) != 1 {
		t.Fatalf("erwartet 1 Ereignis: %s", body)
	}
	v.mustPass("event.v1.schema.json", page.Events[0])
	var first struct {
		Content json.RawMessage `json:"content"`
	}
	_ = json.Unmarshal(page.Events[0], &first)
	v.mustPass("content-room-created.v1.schema.json", first.Content)

	// Kanal: Wir führen eine Sitzung und prüfen jede Nachricht beider Richtungen
	c := e.open(anna)
	sendRaw := func(m map[string]any) {
		m["v"] = 1
		b, _ := json.Marshal(m)
		v.mustPass("ws.client.v1.schema.json", b)
		c.send(m)
	}
	sawUnread := 0
	readRaw := func(d time.Duration) map[string]any {
		for {
			m := c.next(d)
			v.mustPass("ws.server.v1.schema.json", mustJSON(m))
			if m["type"] == "unread" { // nach watch_unread können Zähler zwischen den erwarteten Nachrichten eintreffen
				sawUnread++
				continue
			}
			return m
		}
	}
	sendRaw(map[string]any{"type": "ping", "id": "p"})
	readRaw(time.Second)
	sendRaw(map[string]any{"type": "watch_unread", "id": "wu"})
	if m := readRaw(2 * time.Second); m["type"] != "ack" || m["id"] != "wu" {
		t.Errorf("watch_unread: %v", m)
	}
	sendRaw(map[string]any{"type": "subscribe", "id": "s", "room_id": room, "since": 0})
	types := map[string]bool{}
	for {
		m := readRaw(2 * time.Second)
		types[m["type"].(string)] = true
		if m["type"] == "synced" {
			break
		}
	}
	for _, want := range []string{"ack", "event", "synced"} {
		if !types[want] {
			t.Errorf("in der Sitzung kam keine Nachricht %q vor", want)
		}
	}
	sendRaw(map[string]any{"type": "send", "id": "m", "room_id": room, "event_type": "chat.message.v1", "content": map[string]any{"body": "Hallo"}, "txn_id": "t1"})
	got := map[string]bool{}
	for len(got) < 2 {
		m := readRaw(2 * time.Second)
		got[m["type"].(string)] = true
		if m["type"] == "event" {
			ev := m["event"].(map[string]any)
			v.mustPass("content-chat-message.v1.schema.json", mustJSON(ev["content"]))
		}
	}
	sendRaw(map[string]any{"type": "send", "id": "d", "room_id": room, "event_type": "chat.message.v1", "content": map[string]any{"body": "Hallo"}, "txn_id": "t1"})
	for {
		m := readRaw(2 * time.Second)
		if m["type"] == "ack" {
			if m["duplicate"] != true {
				t.Errorf("Wiederholung: %v", m)
			}
			break
		}
	}
	// Fehler
	sendRaw(map[string]any{"type": "subscribe", "id": "x", "room_id": priv, "since": 0})
	if m := readRaw(2 * time.Second); m["type"] != "error" {
		t.Errorf("erwartet error: %v", m)
	}
	sendRaw(map[string]any{"type": "subscribe", "id": "y", "room_id": room, "since": 999})
	if m := readRaw(2 * time.Second); m["type"] != "since_ahead" {
		t.Errorf("erwartet since_ahead: %v", m)
	}
	sendRaw(map[string]any{"type": "unsubscribe", "id": "u", "room_id": room})
	readRaw(2 * time.Second)
	// "ready" und "unsubscribed" (Entzug) werden an anderer Stelle erzeugt
	d, _, _ := e.dial(anna, base)
	ready := d.next(2 * time.Second)
	v.mustPass("ws.server.v1.schema.json", mustJSON(ready))
	e.do("PUT", "/api/v1/rooms/"+priv+"/members/anna", nil, owner)
	d.send(map[string]any{"type": "subscribe", "id": "s", "room_id": priv, "since": 0})
	d.until("synced", 2*time.Second)
	e.do("DELETE", "/api/v1/rooms/"+priv+"/members/anna", nil, owner)
	un, _ := d.until("unsubscribed", 3*time.Second)
	v.mustPass("ws.server.v1.schema.json", mustJSON(un))
	if sawUnread == 0 {
		t.Error("in der Sitzung kam keine Nachricht unread vor; das Schema wäre ungeprüft")
	}
	// Auch die Direktnachricht und die Erwähnungen laufen gegen die Schemas
	e.account(accounts.RoleMember, "bob")
	dmr := e.do("PUT", "/api/v1/dm/chef", nil, anna).json()["room"].(map[string]any)["room_id"].(string)
	mention := map[string]any{"type": "chat.message.v1", "content": map[string]any{"body": "@chef hi", "mentions": []string{"@chef:a.example.org"}}, "txn_id": "mm1"}
	sent := e.do("POST", "/api/v1/rooms/"+dmr+"/events", mention, anna)
	if sent.Code != 201 {
		t.Fatalf("Erwähnung senden: %d %s", sent.Code, sent.Body)
	}
	ev := sent.json()["event"].(map[string]any)
	v.mustPass("event.v1.schema.json", mustJSON(ev))
	v.mustPass("content-chat-message.v1.schema.json", mustJSON(ev["content"]))
}

// Gegenproben: Das Schema muss Falsches wirklich ablehnen, sonst prüft es nichts.
func TestSchemasRejectBadMessages(t *testing.T) {
	v := validator{t, loadSchemas(t)}
	goodEvent := map[string]any{
		"event_id": "$RDcq23LWXF7kgFSltAFlAeD0RPDuKcicaKtsIiYs9yI", "room_id": "!abc:a.example.org", "seq": 2,
		"sender": "@anna:a.example.org", "device_id": "D0123456789abcdef", "type": "chat.message.v1",
		"content": map[string]any{"body": "x"}, "content_hash": "LQC1i2OZ6mpOZ68rUDCzZR8_C3arOg2m4tHc-mRybbw", "content_salt": "AAAAAAAAAAAAAAAAAAAAAA", "thread_root": "", "target": "",
		"enc": "clear", "ts": 1700000000000,
		"prev_hash": "$RDcq23LWXF7kgFSltAFlAeD0RPDuKcicaKtsIiYs9yI", "sig": strings.Repeat("A", 86),
	}
	v.mustPass("event.v1.schema.json", mustJSON(goodEvent))

	mutate := func(f func(map[string]any)) []byte {
		m := map[string]any{}
		for k, val := range goodEvent {
			m[k] = val
		}
		f(m)
		return mustJSON(m)
	}
	v.mustPass("event.v1.schema.json", mutate(func(m map[string]any) { m["enc"] = "mls" })) // ab M2 S2 gültig (verschlüsselte Direktnachrichten)
	v.mustFail("enc unbekannt", "event.v1.schema.json", mutate(func(m map[string]any) { m["enc"] = "geheim" }))
	v.mustFail("seq 0", "event.v1.schema.json", mutate(func(m map[string]any) { m["seq"] = 0 }))
	v.mustFail("seq Kommazahl", "event.v1.schema.json", mutate(func(m map[string]any) { m["seq"] = 1.5 }))
	v.mustFail("seq zu groß", "event.v1.schema.json", mutate(func(m map[string]any) { m["seq"] = 9007199254740992 }))
	v.mustFail("event_id ohne $", "event.v1.schema.json", mutate(func(m map[string]any) { m["event_id"] = "RDcq23LWXF7kgFSltAFlAeD0RPDuKcicaKtsIiYs9yI" }))
	v.mustFail("event_id zu kurz", "event.v1.schema.json", mutate(func(m map[string]any) { m["event_id"] = "$abc" }))
	v.mustFail("sig zu kurz", "event.v1.schema.json", mutate(func(m map[string]any) { m["sig"] = "abc" }))
	v.mustFail("Raumkennung ohne !", "event.v1.schema.json", mutate(func(m map[string]any) { m["room_id"] = "abc:a.example.org" }))
	v.mustFail("Absender ohne @", "event.v1.schema.json", mutate(func(m map[string]any) { m["sender"] = "anna:a.example.org" }))
	v.mustFail("Typ ohne Version", "event.v1.schema.json", mutate(func(m map[string]any) { m["type"] = "chat.message" }))
	v.mustFail("device_id falsch", "event.v1.schema.json", mutate(func(m map[string]any) { m["device_id"] = "D1" }))
	v.mustFail("content kein Objekt", "event.v1.schema.json", mutate(func(m map[string]any) { m["content"] = "text" }))
	v.mustFail("fehlendes Feld sig", "event.v1.schema.json", mutate(func(m map[string]any) { delete(m, "sig") }))
	v.mustFail("zusätzliches Feld", "event.v1.schema.json", mutate(func(m map[string]any) { m["extra"] = 1 }))
	v.mustFail("seq 1 mit prev_hash", "event.v1.schema.json", mutate(func(m map[string]any) { m["seq"] = 1 }))
	v.mustFail("seq 2 ohne prev_hash", "event.v1.schema.json", mutate(func(m map[string]any) { m["prev_hash"] = "" }))
	v.mustPass("event.v1.schema.json", mutate(func(m map[string]any) { m["seq"] = 1; m["prev_hash"] = "" }))

	// Geschwärzte Ereignisse (Löschen): kein Salz, Inhalt leer
	v.mustPass("event.v1.schema.json", mutate(func(m map[string]any) { m["content_salt"] = ""; m["content"] = map[string]any{} }))
	v.mustFail("geschwärzt (kein Salz), aber Inhalt noch da", "event.v1.schema.json", mutate(func(m map[string]any) { m["content_salt"] = "" }))
	v.mustFail("content_hash fehlt", "event.v1.schema.json", mutate(func(m map[string]any) { delete(m, "content_hash") }))
	v.mustFail("content_salt fehlt", "event.v1.schema.json", mutate(func(m map[string]any) { delete(m, "content_salt") }))
	v.mustFail("content_hash zu kurz", "event.v1.schema.json", mutate(func(m map[string]any) { m["content_hash"] = "abc" }))
	v.mustFail("thread_root fehlt", "event.v1.schema.json", mutate(func(m map[string]any) { delete(m, "thread_root") }))
	v.mustFail("target fehlt", "event.v1.schema.json", mutate(func(m map[string]any) { delete(m, "target") }))
	v.mustFail("thread_root keine Kennung", "event.v1.schema.json", mutate(func(m map[string]any) { m["thread_root"] = "abc" }))
	v.mustPass("event.v1.schema.json", mutate(func(m map[string]any) { m["thread_root"] = "$" + strings.Repeat("A", 43) }))
	v.mustPass("event.v1.schema.json", mutate(func(m map[string]any) { m["target"] = "$" + strings.Repeat("A", 43) }))
	v.mustFail("thread_root und target zugleich", "event.v1.schema.json", mutate(func(m map[string]any) {
		m["thread_root"] = "$" + strings.Repeat("A", 43)
		m["target"] = "$" + strings.Repeat("B", 43)
	}))
	v.mustFail("content_salt falsche Länge", "event.v1.schema.json", mutate(func(m map[string]any) { m["content_salt"] = "kurz" }))

	// Antworten im Faden, Bearbeiten, Löschen
	root := "$" + strings.Repeat("A", 43)
	v.mustPass("content-chat-message.v1.schema.json", []byte(`{"body":"Antwort","thread_root":"`+root+`"}`))
	v.mustFail("thread_root keine Kennung", "content-chat-message.v1.schema.json", []byte(`{"body":"x","thread_root":"abc"}`))
	v.mustPass("content-chat-edit.v1.schema.json", []byte(`{"target":"`+root+`","body":"neu"}`))
	v.mustFail("Bearbeitung ohne target", "content-chat-edit.v1.schema.json", []byte(`{"body":"neu"}`))
	v.mustFail("Bearbeitung ohne Text", "content-chat-edit.v1.schema.json", []byte(`{"target":"`+root+`"}`))
	v.mustFail("Bearbeitung mit fremdem Feld", "content-chat-edit.v1.schema.json", []byte(`{"target":"`+root+`","body":"x","admin":1}`))
	v.mustPass("content-chat-delete.v1.schema.json", []byte(`{"target":"`+root+`"}`))
	v.mustFail("Löschung ohne target", "content-chat-delete.v1.schema.json", []byte(`{}`))
	v.mustFail("Löschung mit Text", "content-chat-delete.v1.schema.json", []byte(`{"target":"`+root+`","body":"x"}`))

	// Erwähnungen
	m := "content-chat-message.v1.schema.json"
	v.mustPass(m, []byte(`{"body":"@anna hi","mentions":["@anna:a.example.org"]}`))
	v.mustPass(m, []byte(`{"body":"hi","mentions":[]}`))
	v.mustFail("Erwähnung ohne Kennungsform", m, []byte(`{"body":"@anna","mentions":["anna"]}`))
	v.mustFail("Erwähnung mit Großbuchstaben", m, []byte(`{"body":"@Anna","mentions":["@Anna:a.example.org"]}`))
	v.mustFail("Erwähnung doppelt", m, []byte(`{"body":"@anna","mentions":["@anna:a.example.org","@anna:a.example.org"]}`))
	v.mustFail("Erwähnungen keine Liste", m, []byte(`{"body":"@anna","mentions":"@anna:a.example.org"}`))
	many := make([]string, 21)
	for i := range many {
		many[i] = `"@nutzer` + strings.Repeat("a", 3) + string(rune('a'+i)) + `:a.example.org"`
	}
	v.mustFail("mehr als 20 Erwähnungen", m, []byte(`{"body":"x","mentions":[`+strings.Join(many, ",")+`]}`))

	v.mustFail("body fehlt", "content-chat-message.v1.schema.json", []byte(`{}`))
	v.mustFail("body leer", "content-chat-message.v1.schema.json", []byte(`{"body":""}`))
	v.mustFail("body Zahl", "content-chat-message.v1.schema.json", []byte(`{"body":5}`))
	v.mustFail("zusätzliches Feld in der Nachricht", "content-chat-message.v1.schema.json", []byte(`{"body":"x","html":"<b>"}`))
	v.mustFail("Raum ohne Namen", "content-room-created.v1.schema.json", []byte(`{"visibility":"private"}`))
	v.mustFail("Raum mit falscher Sichtbarkeit", "content-room-created.v1.schema.json", []byte(`{"name":"x","visibility":"geheim"}`))
	v.mustPass("content-room-member.v1.schema.json", []byte(`{"username":"anna","change":"removed"}`))
	v.mustFail("Mitgliederwechsel ohne change", "content-room-member.v1.schema.json", []byte(`{"username":"anna"}`))
	v.mustFail("Mitgliederwechsel mit falschem change", "content-room-member.v1.schema.json", []byte(`{"username":"anna","change":"kicked"}`))

	// Client → Server
	c := "ws.client.v1.schema.json"
	v.mustPass(c, []byte(`{"v":1,"type":"ping"}`))
	v.mustPass(c, []byte(`{"v":1,"type":"ping","id":"a"}`))
	v.mustPass(c, []byte(`{"v":1,"type":"subscribe","room_id":"!a:b.example.org","since":0}`))
	v.mustFail("falsche Version", c, []byte(`{"v":2,"type":"ping"}`))
	v.mustFail("Version fehlt", c, []byte(`{"type":"ping"}`))
	v.mustFail("unbekannte Art", c, []byte(`{"v":1,"type":"fly"}`))
	v.mustPass(c, []byte(`{"v":1,"type":"watch_unread","id":"w"}`))
	v.mustFail("watch_unread mit fremdem Feld", c, []byte(`{"v":1,"type":"watch_unread","room_id":"!a:b.example.org"}`))
	v.mustFail("ping mit fremdem Feld", c, []byte(`{"v":1,"type":"ping","x":1}`))
	v.mustFail("subscribe ohne since", c, []byte(`{"v":1,"type":"subscribe","room_id":"!a:b.example.org"}`))
	v.mustFail("since negativ", c, []byte(`{"v":1,"type":"subscribe","room_id":"!a:b.example.org","since":-1}`))
	v.mustFail("send ohne txn_id", c, []byte(`{"v":1,"type":"send","room_id":"!a:b.example.org","event_type":"chat.message.v1","content":{}}`))
	v.mustFail("txn_id mit Leerzeichen", c, []byte(`{"v":1,"type":"send","room_id":"!a:b.example.org","event_type":"chat.message.v1","content":{},"txn_id":"a b"}`))
	v.mustFail("id zu lang", c, []byte(`{"v":1,"type":"ping","id":"`+strings.Repeat("a", 65)+`"}`))

	// Anrufe, Client → Server (Scheibe 6)
	v.mustPass(c, []byte(`{"v":1,"type":"call_start","username":"bob"}`))
	v.mustFail("call_start ohne username", c, []byte(`{"v":1,"type":"call_start"}`))
	v.mustFail("call_start mit leerem username", c, []byte(`{"v":1,"type":"call_start","username":""}`))
	v.mustPass(c, []byte(`{"v":1,"type":"call_accept","call_id":"abc"}`))
	v.mustFail("call_accept ohne call_id", c, []byte(`{"v":1,"type":"call_accept"}`))
	v.mustPass(c, []byte(`{"v":1,"type":"call_decline","call_id":"abc"}`))
	v.mustPass(c, []byte(`{"v":1,"type":"call_hangup","call_id":"abc"}`))
	v.mustPass(c, []byte(`{"v":1,"type":"call_mute","call_id":"abc","muted":true}`))
	v.mustFail("call_mute ohne muted", c, []byte(`{"v":1,"type":"call_mute","call_id":"abc"}`))
	v.mustPass(c, []byte(`{"v":1,"type":"media_join","call_id":"abc"}`))
	v.mustFail("media_join ohne call_id", c, []byte(`{"v":1,"type":"media_join"}`))
	// Sprachkanäle (M3 S1)
	v.mustPass(c, []byte(`{"v":1,"type":"media_join","room_id":"!r:x"}`))
	v.mustFail("media_join mit call_id UND room_id", c, []byte(`{"v":1,"type":"media_join","call_id":"a","room_id":"!r:x"}`))
	v.mustPass(c, []byte(`{"v":1,"type":"voice_join","room_id":"!r:x"}`))
	v.mustFail("voice_join ohne room_id", c, []byte(`{"v":1,"type":"voice_join"}`))
	v.mustPass(c, []byte(`{"v":1,"type":"voice_leave","room_id":"!r:x"}`))
	v.mustPass(c, []byte(`{"v":1,"type":"voice_state","room_id":"!r:x","muted":false,"speaking":true}`))
	v.mustFail("voice_state ohne speaking", c, []byte(`{"v":1,"type":"voice_state","room_id":"!r:x","muted":false}`))
	v.mustPass(c, []byte(`{"v":1,"type":"media_signal","kind":"offer","sdp":"v=0"}`))
	v.mustPass(c, []byte(`{"v":1,"type":"media_signal","kind":"candidate","candidate":"{}"}`))
	v.mustFail("media_signal mit unbekanntem kind", c, []byte(`{"v":1,"type":"media_signal","kind":"hangup"}`))
	v.mustFail("media_signal ohne kind", c, []byte(`{"v":1,"type":"media_signal","sdp":"v=0"}`))

	// Server → Client
	s := "ws.server.v1.schema.json"
	v.mustFail("event ohne Hülle", s, []byte(`{"v":1,"type":"event","room_id":"!a:b.example.org","event":{}}`))
	v.mustFail("error ohne Code", s, []byte(`{"v":1,"type":"error","message":"x"}`))
	v.mustFail("synced mit fremdem Feld", s, []byte(`{"v":1,"type":"synced","room_id":"!a:b.example.org","seq":1,"x":1}`))
	v.mustFail("unbekannte Art", s, []byte(`{"v":1,"type":"hello"}`))
	// Zähler
	v.mustPass(s, []byte(`{"v":1,"type":"unread","rooms":[{"room_id":"!a:b.example.org","last_seq":3,"unread":2,"mentions":1}]}`))
	v.mustFail("unread ohne Räume", s, []byte(`{"v":1,"type":"unread","rooms":[]}`))
	v.mustFail("unread ohne rooms", s, []byte(`{"v":1,"type":"unread"}`))
	v.mustFail("unread negativ", s, []byte(`{"v":1,"type":"unread","rooms":[{"room_id":"!a:b.example.org","last_seq":3,"unread":-1,"mentions":0}]}`))
	v.mustFail("unread ohne mentions", s, []byte(`{"v":1,"type":"unread","rooms":[{"room_id":"!a:b.example.org","last_seq":3,"unread":1}]}`))
	v.mustFail("unread mit fremdem Feld", s, []byte(`{"v":1,"type":"unread","rooms":[{"room_id":"!a:b.example.org","last_seq":3,"unread":1,"mentions":0,"name":"Geheim"}]}`))

	// Anrufe, Server → Client (Scheibe 6)
	goodCall := map[string]any{"call_id": "abc", "caller": "anna", "callee": "bob", "state": "ringing", "muted": map[string]any{}, "started": 1}
	v.mustPass(s, mustJSON(map[string]any{"v": 1, "type": "call_ring", "call": goodCall}))
	v.mustFail("call_ring ohne call", s, []byte(`{"v":1,"type":"call_ring"}`))
	v.mustPass(s, mustJSON(map[string]any{"v": 1, "type": "call_state", "call": goodCall, "reason": "declined"}))
	v.mustPass(s, mustJSON(map[string]any{"v": 1, "type": "call_state", "call": goodCall}))
	v.mustFail("call_state mit unbekanntem reason", s, mustJSON(map[string]any{"v": 1, "type": "call_state", "call": goodCall, "reason": "busy"}))
	v.mustFail("call mit unbekanntem state", s, mustJSON(map[string]any{"v": 1, "type": "call_ring", "call": map[string]any{"call_id": "a", "caller": "anna", "callee": "bob", "state": "dialing", "muted": map[string]any{}, "started": 1}}))
	v.mustFail("call ohne muted", s, mustJSON(map[string]any{"v": 1, "type": "call_ring", "call": map[string]any{"call_id": "a", "caller": "anna", "callee": "bob", "state": "ringing", "started": 1}}))
	v.mustPass(s, []byte(`{"v":1,"type":"media_token","session_id":"abc","token":"tok","expires_at":1000}`))
	v.mustFail("media_token ohne token", s, []byte(`{"v":1,"type":"media_token","session_id":"abc","expires_at":1000}`))
	v.mustPass(s, []byte(`{"v":1,"type":"voice_participants","room_id":"!r:x","participants":[{"username":"anna","muted":false,"speaking":true}]}`))
	v.mustPass(s, []byte(`{"v":1,"type":"voice_participants","room_id":"!r:x","participants":[]}`))
	v.mustFail("voice_participants ohne speaking", s, []byte(`{"v":1,"type":"voice_participants","room_id":"!r:x","participants":[{"username":"anna","muted":false}]}`))
	v.mustPass(s, []byte(`{"v":1,"type":"media_signal","kind":"answer","sdp":"v=0"}`))
	v.mustFail("media_signal (Server) ohne kind", s, []byte(`{"v":1,"type":"media_signal","sdp":"v=0"}`))
}
