package httpapi

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/events"
)

func (e *env) createRoom(c *http.Cookie, name, vis string) string {
	e.t.Helper()
	r := e.do("POST", "/api/v1/rooms", map[string]any{"name": name, "visibility": vis}, c)
	if r.Code != 201 {
		e.t.Fatalf("Raum anlegen: %d %s", r.Code, r.Body)
	}
	return r.json()["room"].(map[string]any)["room_id"].(string)
}

func (e *env) send(c *http.Cookie, room, body, txn string) resp {
	e.t.Helper()
	return e.do("POST", "/api/v1/rooms/"+room+"/events", map[string]any{
		"type": "chat.message.v1", "content": map[string]any{"body": body}, "txn_id": txn,
	}, c)
}

// tlsVarBytes kodiert ein Feld nach RFC 9420 §2.1.2 (nur die 1-Byte- und 2-Byte-Präfixe, hier
// ausreichend für Testdaten im Wortsinn "nicht länger als 63 Byte").
func tlsVarBytes(b []byte) []byte {
	if len(b) >= 64 {
		panic("tlsVarBytes: Testhelfer nur für kurze Felder")
	}
	return append([]byte{byte(len(b))}, b...)
}

// minimalMLSCommit baut die kürzesten Bytes, die ParseCommit (internal/e2e/mlsmessage.go) als
// gültigen Commit liest: MLSMessage mit wire_format=mls_private_message, content_type=commit,
// gegebener group_id, leere authenticated_data/encrypted_sender_data/ciphertext (deren Inhalt prüft
// der Server ohnehin nicht). Für Tests, die nur bis zur Mitgliedschafts-/Epochenprüfung kommen
// müssen, nicht für echte MLS-Semantik.
func minimalMLSCommit(groupID string) []byte { return minimalMLSPrivate(groupID, 0, 3) }

// minimalMLSPrivate baut eine minimale PrivateMessage mit Epoche und content_type (1 application,
// 3 commit) im Klartext-Kopf.
func minimalMLSPrivate(groupID string, epoch uint64, contentType byte) []byte {
	out := []byte{0, 1, 0, 2} // version=mls10(1), wire_format=mls_private_message(2)
	out = append(out, tlsVarBytes([]byte(groupID))...)
	out = binary.BigEndian.AppendUint64(out, epoch)
	out = append(out, contentType)
	out = append(out, tlsVarBytes(nil)...) // authenticated_data
	out = append(out, tlsVarBytes(nil)...) // encrypted_sender_data
	out = append(out, tlsVarBytes(nil)...) // ciphertext
	return out
}

// minimalMLSWelcome baut die kürzesten Bytes, die ParseWelcome (internal/e2e/mlsmessage.go) als
// gültiges Welcome liest: MLSMessage mit wire_format=mls_welcome, cipher_suite egal (nicht geprüft),
// keine Secrets, leeres encrypted_group_info.
func minimalMLSWelcome() []byte {
	out := []byte{0, 1, 0, 3}              // version=mls10(1), wire_format=mls_welcome(3)
	out = append(out, 0, 1)                // cipher_suite (Wert irrelevant für die Formprüfung)
	out = append(out, tlsVarBytes(nil)...) // secrets: leere Liste
	out = append(out, tlsVarBytes(nil)...) // encrypted_group_info
	return out
}

// T3, zweiter Teil: Jede raumbezogene Route verweigert einem Nicht-Mitglied eines privaten Raums den Zugriff
// mit 403, und einem unbekannten Raum antwortet sie mit 404. Die Liste führt alle Routen mit {room}:
// Eine neue Raum-Route, die hier fehlt, lässt den Test scheitern.
func TestRoomRoutesDenyNonMembersEverywhere(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	e.account(accounts.RoleMember, "bob")
	priv := e.createRoom(owner, "Geheim", "private")
	// mls/commits braucht ein registriertes Gerät der Sitzung (wie e2e-Endpunkte); ohne das käme vor
	// der Raum-/Mitgliedschaftsprüfung schon 403 device_required statt des erwarteten 403/404 hier.
	e.registerDeviceWithKey(anna, "annas Handy", randBytes(t, ed25519.PublicKeySize))

	type call struct {
		method, path string
		body         any
	}
	msgBody := map[string]any{"type": "chat.message.v1", "content": map[string]any{"body": "x"}, "txn_id": "t1"}
	mlsBody := map[string]any{"epoch": 0, "commit": base64.RawURLEncoding.EncodeToString(minimalMLSCommit(priv)), "welcomes": []any{}}
	calls := map[string]call{
		"GET /api/v1/rooms/{room}/events":                {"GET", "/api/v1/rooms/{room}/events", nil},
		"POST /api/v1/rooms/{room}/events":               {"POST", "/api/v1/rooms/{room}/events", msgBody},
		"PUT /api/v1/rooms/{room}/members/{username}":    {"PUT", "/api/v1/rooms/{room}/members/{username}", nil},
		"DELETE /api/v1/rooms/{room}/members/{username}": {"DELETE", "/api/v1/rooms/{room}/members/{username}", nil},
		"PUT /api/v1/rooms/{room}/read":                  {"PUT", "/api/v1/rooms/{room}/read", map[string]any{"seq": 1}},
		"GET /api/v1/rooms/{room}/members":               {"GET", "/api/v1/rooms/{room}/members", nil},
		"POST /api/v1/rooms/{room}/attachments":          {"POST", "/api/v1/rooms/{room}/attachments?name=a.txt", nil},
		"POST /api/v1/rooms/{room}/mls/commits":          {"POST", "/api/v1/rooms/{room}/mls/commits", mlsBody},
		"GET /api/v1/rooms/{room}/mls/welcomes":          {"GET", "/api/v1/rooms/{room}/mls/welcomes", nil},
		"POST /api/v1/rooms/{room}/leave":                {"POST", "/api/v1/rooms/{room}/leave", nil},
	}
	// Vollständigkeit: jede Route der Tabelle mit {room} muss hier stehen
	for _, d := range Docs() {
		if strings.Contains(d.Path, "{room}") {
			if _, ok := calls[d.Method+" "+d.Path]; !ok {
				t.Errorf("Raum-Route %s %s fehlt in der Rechte-Testliste (T3)", d.Method, d.Path)
			}
		}
	}
	fill := func(p, room string) string {
		return strings.NewReplacer("{room}", room, "{username}", "anna").Replace(p)
	}
	for k, c := range calls {
		if r := e.do(c.method, fill(c.path, priv), c.body, anna); r.Code != 403 {
			t.Errorf("%s: Nicht-Mitglied bekommt %d statt 403 (%s)", k, r.Code, r.Body)
		}
		// Mitglied (anna) ist kein Besitzer: auch bei unbekanntem Raum 403 statt 404, wenn die Rolle fehlt;
		// bei Lese-/Schreibrouten ist der unbekannte Raum ein 404
		r := e.do(c.method, fill(c.path, "!gibtsnicht:a.example.org"), c.body, anna)
		manage := strings.Contains(c.path, "members") && c.method != "GET" // nur die Verwaltung ist Besitzern vorbehalten
		want := 404
		if manage {
			want = 403
		}
		if r.Code != want {
			t.Errorf("%s: unbekannter Raum als Mitglied: %d statt %d", k, r.Code, want)
		}
		if r := e.do(c.method, fill(c.path, priv), c.body, nil); r.Code != 401 {
			t.Errorf("%s ohne Anmeldung: %d statt 401", k, r.Code)
		}
	}
	// Die Antwort verrät nichts über den Raum
	r := e.do("GET", "/api/v1/rooms/"+priv+"/events", nil, anna)
	if strings.Contains(r.Body.String(), "Geheim") || strings.Contains(r.Body.String(), "room.created") {
		t.Errorf("403-Antwort verrät Raumdaten: %s", r.Body)
	}
}

func TestRoomLifecycleOverHTTP(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")

	// Mitglieder legen keine Räume an
	if r := e.do("POST", "/api/v1/rooms", map[string]any{"name": "X", "visibility": "community"}, anna); r.Code != 403 {
		t.Errorf("Mitglied legt Raum an: %d", r.Code)
	}
	// ungültige Eingaben: 400 mit Feld
	r := e.do("POST", "/api/v1/rooms", map[string]any{"name": "", "visibility": "community"}, owner)
	if r.Code != 400 || r.json()["error"].(map[string]any)["field"] != "name" {
		t.Errorf("leerer Name: %d %s", r.Code, r.Body)
	}
	if r := e.do("POST", "/api/v1/rooms", map[string]any{"name": "ok", "visibility": "x"}, owner); r.Code != 400 {
		t.Errorf("falsche Sichtbarkeit: %d", r.Code)
	}
	if r := e.do("POST", "/api/v1/rooms", map[string]any{"name": "ok", "visibility": "community", "extra": 1}, owner); r.Code != 400 {
		t.Errorf("unbekanntes Feld: %d", r.Code)
	}

	pub := e.createRoom(owner, "Allgemein", "community")
	priv := e.createRoom(owner, "Projekt", "private")

	// Liste: Anna sieht nur den Community-Raum; mit fertigen Berechtigungen
	r = e.do("GET", "/api/v1/rooms", nil, anna)
	list := r.json()["rooms"].([]any)
	if len(list) != 1 {
		t.Fatalf("Anna sieht %d Räume", len(list))
	}
	caps := list[0].(map[string]any)["capabilities"].(map[string]any)
	if caps["room.read"] != true || caps["room.send"] != true || caps["room.manage"] != false {
		t.Errorf("Berechtigungen für Anna: %v", caps)
	}
	// Besitzer sieht beide, aber nur im privaten als Mitglied
	r = e.do("GET", "/api/v1/rooms", nil, owner)
	if n := len(r.json()["rooms"].([]any)); n != 2 {
		t.Errorf("Besitzer sieht %d Räume", n)
	}

	// Senden, Wiederholen, Lesen
	first := e.send(anna, pub, "Hallo", "t1")
	if first.Code != 201 || first.json()["duplicate"] != false {
		t.Fatalf("Senden: %d %s", first.Code, first.Body)
	}
	again := e.send(anna, pub, "Hallo", "t1")
	if again.Code != 200 || again.json()["duplicate"] != true {
		t.Errorf("Wiederholung: %d %s", again.Code, again.Body)
	}
	e1 := first.json()["event"].(map[string]any)
	e2 := again.json()["event"].(map[string]any)
	if e1["event_id"] != e2["event_id"] || e1["seq"].(float64) != 2 {
		t.Errorf("Wiederholung liefert anderes Ereignis: %v %v", e1, e2)
	}
	if r := e.send(anna, pub, "Anderes", "t1"); r.Code != 409 || r.errCode() != "txn_conflict" {
		t.Errorf("gleiche txn_id, anderer Inhalt: %d %s", r.Code, r.Body)
	}
	if r := e.send(anna, pub, "x", ""); r.Code != 400 {
		t.Errorf("ohne txn_id: %d", r.Code)
	}
	r = e.do("GET", "/api/v1/rooms/"+pub+"/events", nil, bob)
	evs := r.json()["events"].([]any)
	if len(evs) != 2 || r.json()["last_seq"].(float64) != 2 {
		t.Errorf("Verlauf: %s", r.Body)
	}
	// Rückwärts laden
	r = e.do("GET", "/api/v1/rooms/"+pub+"/events?before=2&limit=5", nil, bob)
	if got := r.json()["events"].([]any); len(got) != 1 || got[0].(map[string]any)["seq"].(float64) != 1 {
		t.Errorf("before: %s", r.Body)
	}
	for _, q := range []string{"after=x", "limit=101", "limit=-1", "after=1&before=2", "before=abc"} {
		if r := e.do("GET", "/api/v1/rooms/"+pub+"/events?"+q, nil, bob); r.Code != 400 {
			t.Errorf("Abfrage %q: %d statt 400", q, r.Code)
		}
	}

	// Privater Raum: Mitglied eintragen, wirkt, entfernen, wirkt
	if r := e.send(anna, priv, "x", "p1"); r.Code != 403 {
		t.Errorf("Anna vor Eintrag: %d", r.Code)
	}
	if r := e.do("PUT", "/api/v1/rooms/"+priv+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied eintragen: %d %s", r.Code, r.Body)
	}
	if r := e.send(anna, priv, "jetzt darf ich", "p2"); r.Code != 201 {
		t.Errorf("Anna nach Eintrag: %d %s", r.Code, r.Body)
	}
	if r := e.do("DELETE", "/api/v1/rooms/"+priv+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied entfernen: %d", r.Code)
	}
	if r := e.send(anna, priv, "noch da?", "p3"); r.Code != 403 {
		t.Errorf("Anna nach Entfernen: %d", r.Code)
	}
	if r := e.do("PUT", "/api/v1/rooms/"+priv+"/members/gibtsnicht", nil, owner); r.Code != 404 || r.errCode() != "user_not_found" {
		t.Errorf("unbekanntes Konto: %d %s", r.Code, r.Body)
	}
	if r := e.do("PUT", "/api/v1/rooms/"+pub+"/members/anna", nil, owner); r.Code != 400 {
		t.Errorf("Mitgliederliste im Community-Raum: %d", r.Code)
	}
}

// Fremde Herkunft: schreibende Raum-Routen sind wie alle anderen gegen Anfragen fremder Seiten geschützt.
func TestRoomWritesRejectForeignOrigin(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")
	foreign := func(r *http.Request) { r.Header.Set("Origin", "https://evil.example.net") }
	if r := e.do("POST", "/api/v1/rooms/"+room+"/events", map[string]any{"type": "chat.message.v1", "content": map[string]any{"body": "x"}, "txn_id": "a"}, owner, foreign); r.Code != 403 || r.errCode() != "bad_origin" {
		t.Errorf("Senden mit fremder Herkunft: %d %s", r.Code, r.Body)
	}
	if r := e.do("POST", "/api/v1/rooms", map[string]any{"name": "Z", "visibility": "community"}, owner, foreign); r.Code != 403 {
		t.Errorf("Raum anlegen mit fremder Herkunft: %d", r.Code)
	}
}

// Ein Außenstehender kann mit dem Schlüssel aus dem Erkennungsdokument die Ereignisse prüfen, die er über die
// Schnittstelle bekommt, und er bemerkt Fälschungen.
func TestWellKnownKeyVerifiesEventsFromTheAPI(t *testing.T) {
	e := newEnv(t)
	r := e.do("GET", "/.well-known/openspeakeasy/server", nil, nil)
	keyText, _ := r.json()["signing_key"].(string)
	raw, err := base64.RawURLEncoding.DecodeString(keyText)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		t.Fatalf("signing_key ist kein Ed25519-Schlüssel: %q %v", keyText, err)
	}
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")
	for i := 0; i < 3; i++ {
		if r := e.send(owner, room, "Nachricht", "t"+itoa(i)); r.Code != 201 {
			t.Fatal(r.Body)
		}
	}
	body := e.do("GET", "/api/v1/rooms/"+room+"/events", nil, owner).Body.Bytes()
	var out struct {
		Events []events.Event `json:"events"`
	}
	if err := json.Unmarshal(body, &out); err != nil || len(out.Events) != 4 {
		t.Fatalf("Ereignisse: %v %d", err, len(out.Events))
	}
	if err := events.VerifyChain(out.Events, 1, "", ed25519.PublicKey(raw)); err != nil {
		t.Fatalf("Kette mit dem veröffentlichten Schlüssel: %v", err)
	}
	// Fälschung nach dem Abruf fällt auf
	out.Events[2].Content = json.RawMessage(`{"body":"gefälscht"}`)
	if events.VerifyChain(out.Events, 1, "", ed25519.PublicKey(raw)) == nil {
		t.Error("Fälschung muss auffallen")
	}
}
