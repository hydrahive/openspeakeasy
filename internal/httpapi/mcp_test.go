package httpapi

import (
	"context"
	"crypto/ed25519"
	"net/http"
	"sync"
	"testing"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/mcp"
)

// mcpHeaders setzt die Kopfzeilen der aktuellen Revision (Vertrag Abschnitt 2).
func mcpHeaders(method string, mcpName string) func(*http.Request) {
	return func(r *http.Request) {
		r.Header.Set("Mcp-Protocol-Version", mcp.VersionCurrent)
		r.Header.Set("Mcp-Method", method)
		if mcpName != "" {
			r.Header.Set("Mcp-Name", mcpName)
		}
		r.Header.Del("Origin") // Programme senden normalerweise keine Origin
	}
}

func metaParams(extra map[string]any) map[string]any {
	if extra == nil {
		extra = map[string]any{}
	}
	extra["_meta"] = map[string]any{"io.modelcontextprotocol/protocolVersion": mcp.VersionCurrent}
	return extra
}

// mcpCall sendet eine tools/call-Anfrage mit Bearer und liest das Ergebnis.
func (e *env) mcpCall(secret, name string, args map[string]any) resp {
	e.t.Helper()
	body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": metaParams(map[string]any{"name": name, "arguments": args})}
	return e.do("POST", "/mcp", body, nil, bearer(secret), mcpHeaders("tools/call", name))
}

func TestMCPHumanCookieGets401(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "server/discover", "params": metaParams(nil)}
	r := e.do("POST", "/mcp", body, owner, mcpHeaders("server/discover", ""))
	if r.Code != 401 {
		t.Fatalf("Mensch per Cookie: %d %s", r.Code, r.Body)
	}
}

func TestMCPNoAuthGets401(t *testing.T) {
	e := newEnv(t)
	body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "server/discover", "params": metaParams(nil)}
	r := e.do("POST", "/mcp", body, nil, mcpHeaders("server/discover", ""))
	if r.Code != 401 {
		t.Fatalf("ohne Anmeldung: %d %s", r.Code, r.Body)
	}
	if r.Result().Header.Get("WWW-Authenticate") != "Bearer" {
		t.Fatalf("WWW-Authenticate fehlt: %v", r.Result().Header)
	}
}

func TestMCPBearerPlusCookieIsAmbiguous(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	_, secret, _ := e.agent("chef", "bot")
	body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "server/discover", "params": metaParams(nil)}
	r := e.do("POST", "/mcp", body, owner, bearer(secret), mcpHeaders("server/discover", ""))
	if r.Code != 400 || r.errCode() != "ambiguous_auth" {
		t.Fatalf("Bearer+Cookie: %d %s", r.Code, r.Body)
	}
}

func TestMCPWrongOriginIs403(t *testing.T) {
	e := newEnv(t)
	e.account(accounts.RoleOwner, "chef")
	_, secret, _ := e.agent("chef", "bot")
	body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "server/discover", "params": metaParams(nil)}
	r := e.do("POST", "/mcp", body, nil, bearer(secret), mcpHeaders("server/discover", ""), func(r *http.Request) {
		r.Header.Set("Origin", "https://boese.example.net")
	})
	if r.Code != 403 {
		t.Fatalf("fremde Herkunft: %d %s", r.Code, r.Body)
	}
}

func TestMCPGetAndDeleteAre405(t *testing.T) {
	e := newEnv(t)
	e.account(accounts.RoleOwner, "chef")
	_, secret, _ := e.agent("chef", "bot")
	for _, method := range []string{"GET", "DELETE"} {
		r := e.do(method, "/mcp", nil, nil, bearer(secret), func(r *http.Request) { r.Header.Del("Origin") })
		if r.Code != 405 {
			t.Fatalf("%s /mcp: %d %s", method, r.Code, r.Body)
		}
	}
}

func TestMCPRevokedKeyIs401(t *testing.T) {
	e := newEnv(t)
	e.account(accounts.RoleOwner, "chef")
	_, secret, keyID := e.agent("chef", "bot")

	// Schlüssel widerrufen, wie ein Mensch es über die REST-Route täte.
	ctx := context.Background()
	chef, err := e.acc.UserByUsername(ctx, "chef")
	if err != nil {
		t.Fatal(err)
	}
	agents, err := e.acc.ListAgents(ctx, chef.ID)
	if err != nil || len(agents) == 0 {
		t.Fatalf("Agenten: %v %v", agents, err)
	}
	if err := e.acc.RevokeAgentKey(ctx, chef.ID, agents[0].ID, keyID); err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "server/discover", "params": metaParams(nil)}
	r := e.do("POST", "/mcp", body, nil, bearer(secret), mcpHeaders("server/discover", ""))
	if r.Code != 401 {
		t.Fatalf("widerrufener Schlüssel: %d %s", r.Code, r.Body)
	}
}

func TestMCPServerDiscoverAndToolsList(t *testing.T) {
	e := newEnv(t)
	e.account(accounts.RoleOwner, "chef")
	_, secret, _ := e.agent("chef", "bot")

	body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "server/discover", "params": metaParams(nil)}
	r := e.do("POST", "/mcp", body, nil, bearer(secret), mcpHeaders("server/discover", ""))
	if r.Code != 200 {
		t.Fatalf("server/discover: %d %s", r.Code, r.Body)
	}
	res := r.json()["result"].(map[string]any)
	if res["resultType"] != "complete" {
		t.Fatalf("resultType: %v", res)
	}

	body = map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list", "params": metaParams(nil)}
	r = e.do("POST", "/mcp", body, nil, bearer(secret), mcpHeaders("tools/list", ""))
	if r.Code != 200 {
		t.Fatalf("tools/list: %d %s", r.Code, r.Body)
	}
	res = r.json()["result"].(map[string]any)
	tools := res["tools"].([]any)
	if len(tools) != 6 {
		t.Fatalf("6 Werkzeuge erwartet: %v", tools)
	}
}

func TestMCPListRoomsShowsOpenAndOwnPrivateNotForeignPrivateNotVoiceNotMLS(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	e.registerDeviceWithKey(owner, "chefs Handy", randBytes(t, ed25519.PublicKeySize))
	anna := e.account(accounts.RoleOwner, "anna") // RoomCreate ist nur Besitzern erlaubt (rights.RoomCreate)
	_, secret, _ := e.agent("chef", "bot")

	open := e.createRoom(owner, "Allgemein", "community")
	ownPrivate := e.createRoom(owner, "Geheim-Chef", "private")
	// Agent ist Mitglied des eigenen privaten Raums (angelegt von seinem Menschen): Mitgliedschaft
	// über PUT members setzen, der Agentenname ist bot_von_chef.
	agentUsername := "bot_von_chef"
	if r := e.do("PUT", "/api/v1/rooms/"+ownPrivate+"/members/"+agentUsername, nil, owner); r.Code != 204 {
		t.Fatalf("Agent als Mitglied hinzufügen: %d %s", r.Code, r.Body)
	}
	foreignPrivate := e.createRoom(anna, "Annas Geheimnis", "private")
	voiceRoom := e.createVoiceRoom(owner, "Lounge")
	mlsRoom := e.createE2ERoom(owner, "Verschlüsselt")

	r := e.mcpCall(secret, "list_rooms", map[string]any{})
	if r.Code != 200 {
		t.Fatalf("list_rooms: %d %s", r.Code, r.Body)
	}
	res := r.json()["result"].(map[string]any)
	sc := res["structuredContent"].(map[string]any)
	rooms := sc["rooms"].([]any)
	ids := map[string]bool{}
	for _, x := range rooms {
		ids[x.(map[string]any)["room_id"].(string)] = true
	}
	if !ids[open] {
		t.Errorf("offener Raum fehlt: %v", ids)
	}
	if !ids[ownPrivate] {
		t.Errorf("eigener privater Raum fehlt: %v", ids)
	}
	if ids[foreignPrivate] {
		t.Errorf("fremder privater Raum darf nicht erscheinen: %v", ids)
	}
	if ids[voiceRoom] {
		t.Errorf("Sprachkanal darf nicht erscheinen: %v", ids)
	}
	if ids[mlsRoom] {
		t.Errorf("MLS-Raum darf nicht erscheinen: %v", ids)
	}
}

func TestMCPSendMessageVisibleOverRESTWithThreadAndMention(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	_, secret, _ := e.agent("chef", "bot")
	room := e.createRoom(owner, "Allgemein", "community")

	// Ursprungsnachricht von chef, damit der Agent im Faden antworten und ihn erwähnen kann.
	rootResp := e.send(owner, room, "hallo @bot_von_chef:a.example.org", "t1")
	if rootResp.Code != 201 {
		t.Fatalf("Ursprungsnachricht: %d %s", rootResp.Code, rootResp.Body)
	}
	rootID := rootResp.json()["event"].(map[string]any)["event_id"].(string)

	r := e.mcpCall(secret, "send_message", map[string]any{
		"room_id": room, "body": "Hallo @chef, ich antworte.", "thread_root": rootID, "mentions": []string{"chef"},
	})
	if r.Code != 200 {
		t.Fatalf("send_message: %d %s", r.Code, r.Body)
	}
	res := r.json()["result"].(map[string]any)
	if res["isError"] != false {
		t.Fatalf("isError: %v", res)
	}
	sc := res["structuredContent"].(map[string]any)
	eventID, _ := sc["event_id"].(string)
	if eventID == "" {
		t.Fatalf("event_id fehlt: %v", sc)
	}

	// Über REST sichtbar (wie ein Mensch es sehen würde).
	evR := e.do("GET", "/api/v1/rooms/"+room+"/events?after=0", nil, owner)
	if evR.Code != 200 {
		t.Fatalf("Ereignisse lesen: %d %s", evR.Code, evR.Body)
	}
	evs := evR.json()["events"].([]any)
	found := false
	for _, x := range evs {
		ev := x.(map[string]any)
		if ev["event_id"] == eventID {
			found = true
			content := ev["content"].(map[string]any)
			if content["body"] != "Hallo @chef, ich antworte." {
				t.Fatalf("Text falsch: %v", content)
			}
			if content["thread_root"] != rootID {
				t.Fatalf("thread_root falsch: %v", content)
			}
			mentions := content["mentions"].([]any)
			if len(mentions) != 1 || mentions[0] != "@chef:a.example.org" {
				t.Fatalf("mentions falsch: %v", mentions)
			}
		}
	}
	if !found {
		t.Fatal("die vom Agenten gesendete Nachricht fehlt im REST-Verlauf")
	}

	// 2b (Nachtrag „agent-loeschen“): Die Erwähnung muss wirklich in event_mentions landen (nicht
	// nur im content stehen) — das entscheidet, ob chef im REST-Mentions-Zähler eine 1 sieht.
	var mentionCount int
	err := e.db.Pool.QueryRow(context.Background(), `
		SELECT count(*) FROM event_mentions em
		JOIN rooms r ON r.id = em.room_pk JOIN users u ON u.id = em.user_id
		WHERE r.room_id = $1 AND u.username = 'chef'`, room).Scan(&mentionCount)
	if err != nil {
		t.Fatal(err)
	}
	if mentionCount != 1 {
		t.Fatalf("event_mentions für chef: %d Zeilen, 1 erwartet", mentionCount)
	}
}

func TestMCPReadMessagesEditCountsDeletionGone(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	_, secret, _ := e.agent("chef", "bot")
	room := e.createRoom(owner, "Allgemein", "community")

	first := e.send(owner, room, "erster Text", "t1")
	firstID := first.json()["event"].(map[string]any)["event_id"].(string)
	second := e.send(owner, room, "wird gelöscht", "t2")
	secondID := second.json()["event"].(map[string]any)["event_id"].(string)

	// Bearbeiten der ersten Nachricht.
	editR := e.do("POST", "/api/v1/rooms/"+room+"/events", map[string]any{
		"type": "chat.edit.v1", "content": map[string]any{"target": firstID, "body": "bearbeiteter Text"}, "txn_id": "t3",
	}, owner)
	if editR.Code != 201 {
		t.Fatalf("Bearbeiten: %d %s", editR.Code, editR.Body)
	}
	// Löschen der zweiten Nachricht.
	delR := e.do("POST", "/api/v1/rooms/"+room+"/events", map[string]any{
		"type": "chat.delete.v1", "content": map[string]any{"target": secondID}, "txn_id": "t4",
	}, owner)
	if delR.Code != 201 {
		t.Fatalf("Löschen: %d %s", delR.Code, delR.Body)
	}

	r := e.mcpCall(secret, "read_messages", map[string]any{"room_id": room})
	if r.Code != 200 {
		t.Fatalf("read_messages: %d %s", r.Code, r.Body)
	}
	res := r.json()["result"].(map[string]any)
	sc := res["structuredContent"].(map[string]any)
	msgs := sc["messages"].([]any)
	var gotFirst map[string]any
	for _, x := range msgs {
		m := x.(map[string]any)
		if m["event_id"] == firstID {
			gotFirst = m
		}
		if m["event_id"] == secondID {
			t.Fatalf("gelöschte Nachricht darf nicht erscheinen: %v", m)
		}
	}
	if gotFirst == nil {
		t.Fatal("bearbeitete Nachricht fehlt")
	}
	if gotFirst["body"] != "bearbeiteter Text" {
		t.Fatalf("Bearbeitung nicht eingerechnet: %v", gotFirst)
	}
}

func TestMCPSendMessageIntoMLSRoomIsAgentNotAllowed(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	e.registerDeviceWithKey(owner, "chefs Handy", randBytes(t, ed25519.PublicKeySize))
	_, secret, _ := e.agent("chef", "bot")
	room := e.createE2ERoom(owner, "Geheim")
	agentUsername := "bot_von_chef"
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/"+agentUsername, nil, owner); r.Code != 204 {
		t.Fatalf("Agent als Mitglied: %d %s", r.Code, r.Body)
	}

	r := e.mcpCall(secret, "send_message", map[string]any{"room_id": room, "body": "hallo"})
	if r.Code != 200 {
		t.Fatalf("send_message: %d %s", r.Code, r.Body)
	}
	res := r.json()["result"].(map[string]any)
	if res["isError"] != true {
		t.Fatalf("isError erwartet: %v", res)
	}
	sc := res["structuredContent"].(map[string]any)
	errObj := sc["error"].(map[string]any)
	if errObj["code"] != "agent_not_allowed" {
		t.Fatalf("Code: %v", errObj)
	}
}

func TestMCPForeignPrivateRoomIsForbiddenOrNotFound(t *testing.T) {
	e := newEnv(t)
	e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleOwner, "anna") // RoomCreate ist nur Besitzern erlaubt
	_, secret, _ := e.agent("chef", "bot")
	foreignPrivate := e.createRoom(anna, "Annas Geheimnis", "private")

	r := e.mcpCall(secret, "read_messages", map[string]any{"room_id": foreignPrivate})
	if r.Code != 200 {
		t.Fatalf("read_messages: %d %s", r.Code, r.Body)
	}
	res := r.json()["result"].(map[string]any)
	if res["isError"] != true {
		t.Fatalf("isError erwartet: %v", res)
	}
}

func TestMCPOldHandshakeInitializeThenToolsListThenToolsCall(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	_, secret, _ := e.agent("chef", "bot")
	e.createRoom(owner, "Allgemein", "community")

	initBody := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": mcp.VersionOld1}}
	r := e.do("POST", "/mcp", initBody, nil, bearer(secret), func(req *http.Request) { req.Header.Del("Origin") })
	if r.Code != 200 {
		t.Fatalf("initialize: %d %s", r.Code, r.Body)
	}
	res := r.json()["result"].(map[string]any)
	if res["protocolVersion"] != mcp.VersionOld1 {
		t.Fatalf("protocolVersion: %v", res)
	}

	// notifications/initialized (Benachrichtigung, kein id) -> 202 ohne Rumpf.
	notif := map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}
	r = e.do("POST", "/mcp", notif, nil, bearer(secret), func(req *http.Request) {
		req.Header.Set("Mcp-Protocol-Version", mcp.VersionOld1)
		req.Header.Del("Origin")
	})
	if r.Code != 202 {
		t.Fatalf("notifications/initialized: %d %s", r.Code, r.Body)
	}

	listBody := map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"}
	r = e.do("POST", "/mcp", listBody, nil, bearer(secret), func(req *http.Request) {
		req.Header.Set("Mcp-Protocol-Version", mcp.VersionOld1)
		req.Header.Del("Origin")
	})
	if r.Code != 200 {
		t.Fatalf("tools/list (Altpfad): %d %s", r.Code, r.Body)
	}

	callBody := map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": map[string]any{"name": "list_rooms", "arguments": map[string]any{}}}
	r = e.do("POST", "/mcp", callBody, nil, bearer(secret), func(req *http.Request) {
		req.Header.Set("Mcp-Protocol-Version", mcp.VersionOld1)
		req.Header.Del("Origin")
	})
	if r.Code != 200 {
		t.Fatalf("tools/call (Altpfad): %d %s", r.Code, r.Body)
	}
	res = r.json()["result"].(map[string]any)
	if res["isError"] != false {
		t.Fatalf("isError: %v", res)
	}
}

func TestMCPRateLimitTriggersAfter20RequestsPerSecond(t *testing.T) {
	e := newEnv(t)
	e.account(accounts.RoleOwner, "chef")
	_, secret, _ := e.agent("chef", "bot")

	body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "server/discover", "params": metaParams(nil)}
	got429 := false
	for i := 0; i < 40; i++ {
		r := e.do("POST", "/mcp", body, nil, bearer(secret), mcpHeaders("server/discover", ""))
		if r.Code == 429 {
			got429 = true
			break
		}
		if r.Code != 200 {
			t.Fatalf("Anfrage %d: unerwarteter Status %d %s", i, r.Code, r.Body)
		}
	}
	if !got429 {
		t.Fatal("40 Anfragen ohne 429: das Rate-Limit greift nicht")
	}
}

// Gegenprobe zu TestMCPRateLimitTriggersAfter20RequestsPerSecond: 40 Anfragen GLEICHZEITIG
// (wie ein Tester, der sie per Skript ohne Wartezeit abschickt) müssen ebenfalls mindestens eine
// 429 auslösen — der Token-Bucket ist durch ein mu geschützt (ratelimit.go), aber das prüft, dass
// keine Race-Bedingung ihn umgeht.
func TestMCPRateLimitTriggersUnderConcurrentRequests(t *testing.T) {
	e := newEnv(t)
	e.account(accounts.RoleOwner, "chef")
	_, secret, _ := e.agent("chef", "bot")
	body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "server/discover", "params": metaParams(nil)}

	var wg sync.WaitGroup
	codes := make([]int, 40)
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r := e.do("POST", "/mcp", body, nil, bearer(secret), mcpHeaders("server/discover", ""))
			codes[i] = r.Code
		}(i)
	}
	wg.Wait()
	got429 := false
	for _, c := range codes {
		if c == 429 {
			got429 = true
		} else if c != 200 {
			t.Fatalf("unerwarteter Status: %d", c)
		}
	}
	if !got429 {
		t.Fatal("40 gleichzeitige Anfragen ohne 429: das Rate-Limit greift nicht")
	}
}
