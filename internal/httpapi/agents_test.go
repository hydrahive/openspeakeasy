package httpapi

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"strings"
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

func TestAgentRoutesManageOwnAgentsAndKeys(t *testing.T) {
	e := newEnv(t)
	chef := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")

	r := e.do("POST", "/api/v1/agents", map[string]any{"name": "helfer", "display_name": "Helfer"}, anna)
	if r.Code != 201 {
		t.Fatalf("Agent anlegen: %d %s", r.Code, r.Body)
	}
	ag := r.json()["agent"].(map[string]any)
	if ag["username"] != "helfer_von_anna" {
		t.Fatalf("Name: %v", ag)
	}
	id := itoa(int(ag["id"].(float64)))
	if r := e.do("POST", "/api/v1/agents", map[string]any{"name": "helfer", "display_name": "X"}, anna); r.Code != 409 || r.errCode() != "name_taken" {
		t.Fatalf("doppelter Name: %d %s", r.Code, r.errCode())
	}
	if r := e.do("POST", "/api/v1/agents", map[string]any{"name": "Böse_Name", "display_name": "X"}, anna); r.Code != 400 {
		t.Fatalf("ungültiger Name: %d", r.Code)
	}

	kr := e.do("POST", "/api/v1/agents/"+id+"/keys", map[string]any{"label": "Laptop"}, anna)
	if kr.Code != 201 || kr.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Schlüssel anlegen: %d %v", kr.Code, kr.Header())
	}
	secret, _ := kr.json()["secret"].(string)
	if len(secret) < 40 || secret[:4] != "ose_" {
		t.Fatalf("Schlüsselformat: %q", secret)
	}
	keyID := itoa(int(kr.json()["key"].(map[string]any)["id"].(float64)))
	if m := e.asAgent("GET", "/api/v1/me", nil, secret); m.Code != 200 {
		t.Fatalf("Schlüssel funktioniert nicht: %d", m.Code)
	}
	// Liste zeigt den Schlüssel ohne Klartext
	l := e.do("GET", "/api/v1/agents", nil, anna)
	if l.Code != 200 || bytesContains(l.Body.Bytes(), secret) {
		t.Fatalf("Liste: %d (Klartext darf nicht vorkommen)", l.Code)
	}
	// Fremde Agenten: 404 (chef sieht/löscht Annas Agent nicht)
	if r := e.do("DELETE", "/api/v1/agents/"+id, nil, chef); r.Code != 404 {
		t.Fatalf("fremden Agent löschen: %d", r.Code)
	}
	if r := e.do("POST", "/api/v1/agents/"+id+"/keys", map[string]any{"label": "x"}, chef); r.Code != 404 {
		t.Fatalf("Schlüssel für fremden Agent: %d", r.Code)
	}
	// Besitzer sieht alle Agenten und kann sperren
	adm := e.do("GET", "/api/v1/admin/agents", nil, chef)
	if adm.Code != 200 || !bytesContains(adm.Body.Bytes(), "helfer_von_anna") {
		t.Fatalf("Admin-Liste: %d %s", adm.Code, adm.Body)
	}
	if r := e.do("POST", "/api/v1/admin/agents/"+id+"/disable", nil, chef); r.Code != 204 {
		t.Fatalf("sperren: %d", r.Code)
	}
	if m := e.asAgent("GET", "/api/v1/me", nil, secret); m.Code != 401 {
		t.Fatalf("gesperrter Agent: %d", m.Code)
	}
	if r := e.do("POST", "/api/v1/admin/agents/"+id+"/enable", nil, chef); r.Code != 204 {
		t.Fatalf("entsperren: %d", r.Code)
	}
	// Widerruf über die Route
	if r := e.do("DELETE", "/api/v1/agents/"+id+"/keys/"+keyID, nil, anna); r.Code != 204 {
		t.Fatalf("widerrufen: %d", r.Code)
	}
	if m := e.asAgent("GET", "/api/v1/me", nil, secret); m.Code != 401 {
		t.Fatalf("widerrufener Schlüssel: %d", m.Code)
	}
	if r := e.do("DELETE", "/api/v1/agents/"+id, nil, anna); r.Code != 204 {
		t.Fatalf("löschen: %d", r.Code)
	}
}

func bytesContains(b []byte, s string) bool { return strings.Contains(string(b), s) }

// Beispiel-Agent tools/agent-echo gegen einen echten Server (httptest, http ohne TLS): Ein Mensch erwähnt
// den Agenten, der Agent antwortet im Faden. Belegt Bearer für REST + WS und den Vorlagen-Code zugleich.
func TestAgentEchoExampleAnswersMention(t *testing.T) {
	if testing.Short() {
		t.Skip("baut und startet tools/agent-echo")
	}
	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")
	_, secret, _ := e.agent("chef", "echo")

	bin := t.TempDir() + "/agent-echo"
	build := exec.Command("go", "build", "-o", bin, "openspeakeasy/tools/agent-echo")
	build.Env = os.Environ()
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("agent-echo bauen: %v\n%s", err, out)
	}
	httpURL := "http" + strings.TrimPrefix(strings.TrimSuffix(e.url, "/api/v1/ws"), "ws")
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(), "SPEAKEASY_URL="+httpURL, "SPEAKEASY_AGENT_KEY="+secret)
	var logs strings.Builder
	cmd.Stderr = &logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })

	// Warten, bis der Agent verbunden ist (er abonniert erst danach)
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(logs.String(), "angemeldet als") {
		if time.Now().After(deadline) {
			t.Fatalf("Agent hat sich nicht angemeldet:\n%s", logs.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond) // subscribe ist unterwegs

	r := e.do("POST", "/api/v1/rooms/"+room+"/events", map[string]any{"type": "chat.message.v1", "txn_id": "m1",
		"content": map[string]any{"body": "@echo_von_chef bist du da?", "mentions": []string{"@echo_von_chef:a.example.org"}}}, owner)
	if r.Code != 200 && r.Code != 201 {
		t.Fatalf("Erwähnung senden: %d %s", r.Code, r.Body)
	}
	for time.Now().Before(deadline.Add(5 * time.Second)) {
		ev := e.do("GET", "/api/v1/rooms/"+room+"/events?before=0&limit=20", nil, owner)
		if strings.Contains(ev.Body.String(), "ich bin echo_von_chef und habe gelesen: @echo_von_chef bist du da?") {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("keine Antwort des Agenten. Agent-Protokoll:\n%s", logs.String())
}
