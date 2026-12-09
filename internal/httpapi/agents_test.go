package httpapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"

	"openspeakeasy/internal/accounts"
)

// Agenten S1 (Vertrag docs/entwicklung/agenten-s1-vertrag.md A2/A3): Bearer-Anmeldung für REST und WS,
// Rechte des Agenten, Widerruf und Sperre.

// agent legt für den Menschen `owner` einen Agenten mit Schlüssel an und liefert Benutzername und Schlüssel.
func (e *env) agent(owner, name string) (string, string, int64) {
	e.t.Helper()
	ctx := context.Background()
	o, err := e.acc.UserByUsername(ctx, owner)
	if err != nil {
		e.t.Fatal(err)
	}
	a, err := e.acc.CreateAgent(ctx, o.ID, name, "Bot "+name)
	if err != nil {
		e.t.Fatal(err)
	}
	k, secret, err := e.acc.CreateAgentKey(ctx, o.ID, a.ID, "Test", 0)
	if err != nil {
		e.t.Fatal(err)
	}
	return a.Username, secret, k.ID
}

func bearer(secret string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+secret) }
}

// asAgent sendet wie ein Programm: Bearer, kein Cookie, kein Origin.
func (e *env) asAgent(method, path string, body any, secret string) resp {
	e.t.Helper()
	return e.do(method, path, body, nil, bearer(secret), func(r *http.Request) { r.Header.Del("Origin") })
}

func TestAgentBearerRESTReadAndSend(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")
	name, secret, _ := e.agent("chef", "bot")
	if name != "bot_von_chef" {
		t.Fatalf("Agentenname: %q", name)
	}

	me := e.asAgent("GET", "/api/v1/me", nil, secret)
	if me.Code != 200 {
		t.Fatalf("GET /me als Agent: %d %s", me.Code, me.Body)
	}
	u, _ := me.json()["user"].(map[string]any)
	if u["kind"] != "agent" || u["owner"] != "chef" || u["role"] != "member" {
		t.Fatalf("Kennzeichnung: %v", me.json())
	}
	if r := e.asAgent("GET", "/api/v1/rooms", nil, secret); r.Code != 200 {
		t.Fatalf("Räume lesen: %d", r.Code)
	}
	r := e.asAgent("POST", "/api/v1/rooms/"+room+"/events", map[string]any{"type": "chat.message.v1", "content": map[string]any{"body": "hallo vom bot"}, "txn_id": "t1"}, secret)
	if r.Code != 200 && r.Code != 201 {
		t.Fatalf("Senden als Agent: %d %s", r.Code, r.Body)
	}
	// Mitgliederliste kennzeichnet den Agenten
	ms := e.do("GET", "/api/v1/rooms/"+room+"/members", nil, owner)
	found := false
	for _, m := range ms.json()["members"].([]any) {
		mm := m.(map[string]any)
		if mm["username"] == "bot_von_chef" {
			found = mm["kind"] == "agent" && mm["agent_owner"] == "chef"
		}
	}
	if !found {
		t.Fatalf("Agent in der Mitgliederliste nicht gekennzeichnet: %s", ms.Body)
	}
}

func TestAgentBearerRejections(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	e.account(accounts.RoleMember, "anna")
	_, secret, _ := e.agent("chef", "bot")

	// Bearer + Cookie → mehrdeutig
	if r := e.do("GET", "/api/v1/me", nil, owner, bearer(secret)); r.Code != 400 || r.errCode() != "ambiguous_auth" {
		t.Fatalf("Bearer+Cookie: %d %s", r.Code, r.errCode())
	}
	// Unbekannter Schlüssel → 401
	if r := e.asAgent("GET", "/api/v1/me", nil, "ose_falsch"); r.Code != 401 {
		t.Fatalf("falscher Schlüssel: %d", r.Code)
	}
	cases := []struct {
		method, path string
		body         any
		code         int
	}{
		{"POST", "/api/v1/rooms", map[string]any{"name": "x", "visibility": "community"}, 403},       // Raum anlegen (Besitzer-Route)
		{"POST", "/api/v1/invites", map[string]any{"role": "member", "max_uses": 1, "days": 1}, 403}, // Einladung
		{"GET", "/api/v1/admin/users", nil, 403},
		{"PUT", "/api/v1/dm/anna", nil, 403}, // DM beginnen
		{"POST", "/api/v1/password", map[string]any{"current_password": "x", "new_password": "yyyyyyyyyyyy"}, 403},
		{"GET", "/api/v1/sessions", nil, 403},
		{"POST", "/api/v1/e2e/devices", map[string]any{}, 403},
	}
	for _, c := range cases {
		r := e.asAgent(c.method, c.path, c.body, secret)
		if r.Code != c.code || r.errCode() != "agent_not_allowed" {
			t.Errorf("%s %s als Agent: %d %s (erwartet %d agent_not_allowed)", c.method, c.path, r.Code, r.errCode(), c.code)
		}
	}
	// Ein Agent kann sich nicht mit Passwort anmelden
	if r := e.do("POST", "/api/v1/login", map[string]any{"username": "bot_von_chef", "password": pw}, nil); r.Code == 200 {
		t.Fatal("Login als Agent darf nicht gehen")
	}
	// Ein Mensch darf sich nicht x_von_y nennen
	ctx := context.Background()
	_, tok, _ := e.acc.CreateInvite(ctx, nil, accounts.RoleMember, 1, time.Hour, "")
	if r := e.do("POST", "/api/v1/register", map[string]any{"token": tok, "username": "bot_von_anna", "display_name": "x", "password": pw}, nil); r.Code == 200 || r.Code == 201 {
		t.Fatal("Mensch mit _von_ im Namen darf sich nicht registrieren")
	}
}

func TestAgentRevokedKeyAndDisabledOwner(t *testing.T) {
	e := newEnv(t)
	e.account(accounts.RoleOwner, "chef")
	e.account(accounts.RoleMember, "anna") // Agent gehört einem Mitglied (den letzten Besitzer kann man nicht sperren)
	_, secret, keyID := e.agent("anna", "bot")
	ctx := context.Background()
	o, _ := e.acc.UserByUsername(ctx, "anna")
	a, _ := e.acc.UserByUsername(ctx, "bot_von_anna")

	if err := e.acc.Disable(ctx, "anna"); err != nil {
		t.Fatal(err)
	}
	if r := e.asAgent("GET", "/api/v1/me", nil, secret); r.Code != 401 {
		t.Fatalf("Mensch gesperrt → Agent muss 401 bekommen: %d", r.Code)
	}
	if err := e.acc.Enable(ctx, "anna"); err != nil {
		t.Fatal(err)
	}
	if r := e.asAgent("GET", "/api/v1/me", nil, secret); r.Code != 200 {
		t.Fatalf("nach Entsperren: %d", r.Code)
	}
	if err := e.acc.RevokeAgentKey(ctx, o.ID, a.ID, keyID); err != nil {
		t.Fatal(err)
	}
	if r := e.asAgent("GET", "/api/v1/me", nil, secret); r.Code != 401 {
		t.Fatalf("widerrufener Schlüssel: %d", r.Code)
	}
}

func TestAgentWebSocketBearerAndRevokeCloses(t *testing.T) {
	old := wsTick
	wsTick = 150 * time.Millisecond
	t.Cleanup(func() { wsTick = old })

	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")
	_, secret, keyID := e.agent("chef", "bot")

	h := http.Header{}
	h.Set("Authorization", "Bearer "+secret)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, e.url, &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		t.Fatalf("WS mit Bearer: %v", err)
	}
	t.Cleanup(func() { c.CloseNow() })
	ws := &wsClient{t, c}
	if m := ws.next(2 * time.Second); m["type"] != "ready" {
		t.Fatalf("erste Nachricht: %v", m)
	}
	ws.send(map[string]any{"type": "subscribe", "id": "s", "room_id": room, "since": 0})
	ws.until("synced", 2*time.Second)
	// Senden über WS geht
	ws.send(map[string]any{"type": "send", "id": "m1", "room_id": room, "event_type": "chat.message.v1", "content": map[string]any{"body": "per ws"}, "txn_id": "w1"})
	if m, _ := ws.until("ack", 2*time.Second); m["id"] != "m1" {
		t.Fatalf("ack: %v", m)
	}
	// Anruf und Sprachkanal: abgelehnt
	ws.send(map[string]any{"type": "call_start", "id": "c1", "username": "chef"})
	if m, _ := ws.until("error", 2*time.Second); m["code"] != "agent_not_allowed" {
		t.Fatalf("call_start als Agent: %v", m)
	}

	o, _ := e.acc.UserByUsername(context.Background(), "chef")
	a, _ := e.acc.UserByUsername(context.Background(), "bot_von_chef")
	if err := e.acc.RevokeAgentKey(context.Background(), o.ID, a.ID, keyID); err != nil {
		t.Fatal(err)
	}
	if !ws.closed(3 * time.Second) {
		t.Fatal("offene WS eines widerrufenen Schlüssels muss geschlossen werden")
	}
}
