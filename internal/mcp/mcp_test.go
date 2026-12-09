package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
)

// fakeBackend implementiert Backend für Tests.
type fakeBackend struct {
	rooms      []RoomInfo
	roomsErr   error
	messages   []MessageInfo
	hasMore    bool
	msgErr     error
	sendID     string
	sendSeq    int64
	sendErr    error
	deleteErr  error
	users      []UserInfo
	usersErr   error
	who        WhoamiInfo
	whoErr     error
	gotRoomID  string
	gotBody    string
	gotThread  string
	gotMents   []string
	gotEventID string
}

func (f *fakeBackend) ListRooms(ctx context.Context) ([]RoomInfo, error) { return f.rooms, f.roomsErr }
func (f *fakeBackend) ReadMessages(ctx context.Context, roomID string, limit int, beforeSeq int64) ([]MessageInfo, bool, error) {
	f.gotRoomID = roomID
	return f.messages, f.hasMore, f.msgErr
}
func (f *fakeBackend) SendMessage(ctx context.Context, roomID, body, threadRoot string, mentions []string) (string, int64, error) {
	f.gotRoomID, f.gotBody, f.gotThread, f.gotMents = roomID, body, threadRoot, mentions
	return f.sendID, f.sendSeq, f.sendErr
}
func (f *fakeBackend) DeleteMessage(ctx context.Context, roomID, eventID string) error {
	f.gotRoomID, f.gotEventID = roomID, eventID
	return f.deleteErr
}
func (f *fakeBackend) SearchUsers(ctx context.Context, query, roomID string) ([]UserInfo, error) {
	return f.users, f.usersErr
}
func (f *fakeBackend) Whoami(ctx context.Context) (WhoamiInfo, error) { return f.who, f.whoErr }

func req(t *testing.T, headers http.Header, body map[string]any) (int, map[string]any) {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	status, respBody, _ := Handle(context.Background(), headers, b, &fakeBackend{})
	var out map[string]any
	if len(respBody) > 0 {
		if err := json.Unmarshal(respBody, &out); err != nil {
			t.Fatalf("Antwort kein JSON: %v (%s)", err, respBody)
		}
	}
	return status, out
}

func currentHeaders(method string) http.Header {
	h := http.Header{}
	h.Set("Mcp-Protocol-Version", VersionCurrent)
	h.Set("Mcp-Method", method)
	return h
}

func withMeta(params map[string]any, method string) map[string]any {
	meta := map[string]any{"io.modelcontextprotocol/protocolVersion": VersionCurrent}
	if params == nil {
		params = map[string]any{}
	}
	params["_meta"] = meta
	return map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params}
}

// ---- Transport-Tabelle (Vertrag Abschnitt 2), jede Zeile ein Test ----

func TestMissingHeaderIsHeaderMismatch(t *testing.T) {
	status, out := req(t, http.Header{}, withMeta(nil, "server/discover"))
	if status != http.StatusBadRequest {
		t.Fatalf("Status: %d", status)
	}
	errObj := out["error"].(map[string]any)
	if errObj["code"].(float64) != -32020 {
		t.Fatalf("Code: %v", errObj["code"])
	}
}

func TestMcpMethodMismatchIsHeaderMismatch(t *testing.T) {
	h := currentHeaders("tools/list") // passt NICHT zu method server/discover
	status, out := req(t, h, withMeta(nil, "server/discover"))
	if status != http.StatusBadRequest || out["error"].(map[string]any)["code"].(float64) != -32020 {
		t.Fatalf("%d %v", status, out)
	}
}

func TestMetaVersionMismatchIsHeaderMismatch(t *testing.T) {
	h := currentHeaders("server/discover")
	body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "server/discover",
		"params": map[string]any{"_meta": map[string]any{"io.modelcontextprotocol/protocolVersion": VersionOld1}}}
	b, _ := json.Marshal(body)
	status, respBody, _ := Handle(context.Background(), h, b, &fakeBackend{})
	var out map[string]any
	_ = json.Unmarshal(respBody, &out)
	if status != http.StatusBadRequest || out["error"].(map[string]any)["code"].(float64) != -32020 {
		t.Fatalf("%d %v", status, out)
	}
}

func TestMcpNameMismatchOnToolsCallIsHeaderMismatch(t *testing.T) {
	h := currentHeaders("tools/call")
	h.Set("Mcp-Name", "read_messages") // passt NICHT zu params.name
	status, out := req(t, h, withMeta(map[string]any{"name": "list_rooms", "arguments": map[string]any{}}, "tools/call"))
	if status != http.StatusBadRequest || out["error"].(map[string]any)["code"].(float64) != -32020 {
		t.Fatalf("%d %v", status, out)
	}
}

func TestMcpNameMissingOnToolsCallIsHeaderMismatch(t *testing.T) {
	h := currentHeaders("tools/call") // ohne Mcp-Name
	status, out := req(t, h, withMeta(map[string]any{"name": "list_rooms"}, "tools/call"))
	if status != http.StatusBadRequest || out["error"].(map[string]any)["code"].(float64) != -32020 {
		t.Fatalf("%d %v", status, out)
	}
}

func TestUnsupportedVersionHeaderIs32022WithSupportedList(t *testing.T) {
	h := currentHeaders("server/discover")
	h.Set("Mcp-Protocol-Version", "1999-01-01")
	status, out := req(t, h, withMeta(nil, "server/discover"))
	if status != http.StatusBadRequest {
		t.Fatalf("Status: %d", status)
	}
	errObj := out["error"].(map[string]any)
	if errObj["code"].(float64) != -32022 {
		t.Fatalf("Code: %v", errObj["code"])
	}
	data := errObj["data"].(map[string]any)
	supported := data["supported"].([]any)
	if len(supported) != 3 {
		t.Fatalf("supported: %v", supported)
	}
}

func TestOldHandshakeInitializeReturnsRequestedVersion(t *testing.T) {
	body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": VersionOld1}}
	b, _ := json.Marshal(body)
	status, respBody, _ := Handle(context.Background(), http.Header{}, b, &fakeBackend{})
	var out map[string]any
	_ = json.Unmarshal(respBody, &out)
	if status != http.StatusOK {
		t.Fatalf("Status: %d %v", status, out)
	}
	res := out["result"].(map[string]any)
	if res["protocolVersion"] != VersionOld1 {
		t.Fatalf("protocolVersion: %v", res["protocolVersion"])
	}
	caps := res["capabilities"].(map[string]any)
	if _, ok := caps["tools"]; !ok {
		t.Fatalf("capabilities.tools fehlt: %v", res)
	}
	if res["serverInfo"] == nil {
		t.Fatal("serverInfo fehlt")
	}
}

// Lebenszyklus der Handshake-Revisionen: Kennt der Server die angefragte Version nicht, antwortet er mit
// einer eigenen unterstützten Version (kein Fehler); der Client entscheidet, ob er weitermacht.
func TestOldHandshakeInitializeUnknownVersionGetsOwnVersion(t *testing.T) {
	body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2099-01-01"}}
	b, _ := json.Marshal(body)
	status, respBody, _ := Handle(context.Background(), http.Header{}, b, &fakeBackend{})
	var out map[string]any
	_ = json.Unmarshal(respBody, &out)
	res, _ := out["result"].(map[string]any)
	if status != http.StatusOK || res["protocolVersion"] != VersionOld1 {
		t.Fatalf("%d %v", status, out)
	}
}

func TestOldPathFollowupNoMcpMethodOrNameRequired(t *testing.T) {
	h := http.Header{}
	h.Set("Mcp-Protocol-Version", VersionOld1) // kein Mcp-Method, kein _meta
	body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}
	b, _ := json.Marshal(body)
	status, respBody, _ := Handle(context.Background(), h, b, &fakeBackend{})
	var out map[string]any
	_ = json.Unmarshal(respBody, &out)
	if status != http.StatusOK {
		t.Fatalf("Status: %d %v", status, out)
	}
	if out["result"] == nil {
		t.Fatal("result fehlt")
	}
}

func TestNotificationWithoutIDReturns202NoBody(t *testing.T) {
	body := map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}
	b, _ := json.Marshal(body)
	status, respBody, _ := Handle(context.Background(), http.Header{}, b, &fakeBackend{})
	if status != http.StatusAccepted || len(respBody) != 0 {
		t.Fatalf("Status: %d, Rumpf: %q", status, respBody)
	}
}

func TestUnknownMethodIs404With32601(t *testing.T) {
	h := currentHeaders("foo/bar")
	status, out := req(t, h, withMeta(nil, "foo/bar"))
	if status != http.StatusNotFound {
		t.Fatalf("Status: %d", status)
	}
	if out["error"].(map[string]any)["code"].(float64) != -32601 {
		t.Fatalf("Code: %v", out["error"])
	}
}

func TestInvalidJSONRPCVersionIs32600(t *testing.T) {
	body := map[string]any{"jsonrpc": "1.0", "id": 1, "method": "server/discover"}
	b, _ := json.Marshal(body)
	status, respBody, _ := Handle(context.Background(), http.Header{}, b, &fakeBackend{})
	var out map[string]any
	_ = json.Unmarshal(respBody, &out)
	if status != http.StatusBadRequest || out["error"].(map[string]any)["code"].(float64) != -32600 {
		t.Fatalf("%d %v", status, out)
	}
}

func TestEmptyBodyIs32700(t *testing.T) {
	status, respBody, _ := Handle(context.Background(), http.Header{}, nil, &fakeBackend{})
	var out map[string]any
	_ = json.Unmarshal(respBody, &out)
	if status != http.StatusBadRequest || out["error"].(map[string]any)["code"].(float64) != -32700 {
		t.Fatalf("%d %v", status, out)
	}
}

func TestMalformedJSONIs32700(t *testing.T) {
	status, respBody, _ := Handle(context.Background(), http.Header{}, []byte("{nicht json"), &fakeBackend{})
	var out map[string]any
	_ = json.Unmarshal(respBody, &out)
	if status != http.StatusBadRequest || out["error"].(map[string]any)["code"].(float64) != -32700 {
		t.Fatalf("%d %v", status, out)
	}
}

func TestTransportErrorHelperForAuthFailures(t *testing.T) {
	status, b := TransportError(http.StatusUnauthorized, -32000, "Agenten-Schlüssel fehlt oder ist ungültig")
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	if status != http.StatusUnauthorized || out["id"] != nil {
		t.Fatalf("%d %v", status, out)
	}
}

// ---- server/discover, tools/list ----

func TestServerDiscover(t *testing.T) {
	h := currentHeaders("server/discover")
	status, out := req(t, h, withMeta(nil, "server/discover"))
	if status != http.StatusOK {
		t.Fatalf("Status: %d %v", status, out)
	}
	res := out["result"].(map[string]any)
	if res["resultType"] != "complete" {
		t.Fatalf("resultType: %v", res)
	}
	versions := res["supportedVersions"].([]any)
	if len(versions) != 1 || versions[0] != VersionCurrent {
		t.Fatalf("supportedVersions: %v", versions)
	}
	meta := res["_meta"].(map[string]any)
	if meta["io.modelcontextprotocol/serverInfo"] == nil {
		t.Fatal("serverInfo fehlt")
	}
	if res["ttlMs"] == nil || res["cacheScope"] != "private" {
		t.Fatalf("ttlMs/cacheScope: %v", res)
	}
}

func TestToolsListOrderAndSchema(t *testing.T) {
	h := currentHeaders("tools/list")
	status, out := req(t, h, withMeta(nil, "tools/list"))
	if status != http.StatusOK {
		t.Fatalf("Status: %d %v", status, out)
	}
	res := out["result"].(map[string]any)
	tools := res["tools"].([]any)
	if len(tools) != 6 {
		t.Fatalf("6 Werkzeuge erwartet: %d", len(tools))
	}
	want := []string{"list_rooms", "read_messages", "send_message", "delete_message", "search_users", "whoami"}
	for i, w := range want {
		tool := tools[i].(map[string]any)
		if tool["name"] != w {
			t.Fatalf("Reihenfolge an Position %d: %v statt %q", i, tool["name"], w)
		}
		if tool["inputSchema"] == nil {
			t.Fatalf("%s: inputSchema fehlt", w)
		}
	}
	if res["ttlMs"] != float64(3600000) || res["cacheScope"] != "private" {
		t.Fatalf("ttlMs/cacheScope: %v", res)
	}
}

// ---- tools/call: jedes Werkzeug ----

func callTool(t *testing.T, name string, args map[string]any, backend *fakeBackend) (int, map[string]any) {
	t.Helper()
	h := currentHeaders("tools/call")
	h.Set("Mcp-Name", name)
	body := withMeta(map[string]any{"name": name, "arguments": args}, "tools/call")
	b, _ := json.Marshal(body)
	status, respBody, _ := Handle(context.Background(), h, b, backend)
	var out map[string]any
	if err := json.Unmarshal(respBody, &out); err != nil {
		t.Fatalf("Antwort kein JSON: %v (%s)", err, respBody)
	}
	return status, out
}

func TestToolListRooms(t *testing.T) {
	backend := &fakeBackend{rooms: []RoomInfo{{RoomID: "!a", Name: "Allgemein", Kind: "room", Visibility: "community"}}}
	status, out := callTool(t, "list_rooms", map[string]any{}, backend)
	if status != http.StatusOK {
		t.Fatalf("Status: %d", status)
	}
	res := out["result"].(map[string]any)
	if res["isError"] != false {
		t.Fatalf("isError: %v", res)
	}
	sc := res["structuredContent"].(map[string]any)
	rooms := sc["rooms"].([]any)
	if len(rooms) != 1 {
		t.Fatalf("Räume: %v", rooms)
	}
}

func TestToolReadMessages(t *testing.T) {
	backend := &fakeBackend{messages: []MessageInfo{{Seq: 1, EventID: "$a", Sender: "@anna:s", Body: "hi @bob:s", Mentions: []string{"bob"}}}, hasMore: true}
	status, out := callTool(t, "read_messages", map[string]any{"room_id": "!a"}, backend)
	if status != http.StatusOK {
		t.Fatalf("Status: %d", status)
	}
	res := out["result"].(map[string]any)
	sc := res["structuredContent"].(map[string]any)
	if sc["has_more"] != true {
		t.Fatalf("has_more: %v", sc)
	}
	if backend.gotRoomID != "!a" {
		t.Fatalf("room_id nicht durchgereicht: %q", backend.gotRoomID)
	}
	msgs := sc["messages"].([]any)
	m0 := msgs[0].(map[string]any)
	mentions := m0["mentions"].([]any)
	if len(mentions) != 1 || mentions[0] != "bob" {
		t.Fatalf("mentions fehlen im Ergebnis: %v", m0)
	}
}

func TestToolReadMessagesMissingRoomIDIsError(t *testing.T) {
	backend := &fakeBackend{}
	status, out := callTool(t, "read_messages", map[string]any{}, backend)
	if status != http.StatusOK {
		t.Fatalf("Status: %d", status)
	}
	res := out["result"].(map[string]any)
	if res["isError"] != true {
		t.Fatalf("isError erwartet: %v", res)
	}
}

func TestToolReadMessagesLimitOutOfRangeIsError(t *testing.T) {
	backend := &fakeBackend{}
	status, out := callTool(t, "read_messages", map[string]any{"room_id": "!a", "limit": 101}, backend)
	if status != http.StatusOK {
		t.Fatalf("Status: %d", status)
	}
	res := out["result"].(map[string]any)
	if res["isError"] != true {
		t.Fatalf("isError erwartet: %v", res)
	}
}

func TestToolSendMessage(t *testing.T) {
	backend := &fakeBackend{sendID: "$x", sendSeq: 5}
	status, out := callTool(t, "send_message", map[string]any{"room_id": "!a", "body": "hallo @bob:s", "mentions": []any{"bob"}}, backend)
	if status != http.StatusOK {
		t.Fatalf("Status: %d", status)
	}
	res := out["result"].(map[string]any)
	sc := res["structuredContent"].(map[string]any)
	if sc["event_id"] != "$x" || sc["seq"].(float64) != 5 {
		t.Fatalf("structuredContent: %v", sc)
	}
	if backend.gotBody != "hallo @bob:s" || len(backend.gotMents) != 1 || backend.gotMents[0] != "bob" {
		t.Fatalf("Argumente nicht durchgereicht: %q %v", backend.gotBody, backend.gotMents)
	}
}

func TestToolSendMessageMissingFieldsIsError(t *testing.T) {
	backend := &fakeBackend{}
	status, out := callTool(t, "send_message", map[string]any{"room_id": "!a"}, backend)
	if status != http.StatusOK {
		t.Fatalf("Status: %d", status)
	}
	res := out["result"].(map[string]any)
	if res["isError"] != true {
		t.Fatalf("isError erwartet: %v", res)
	}
}

func TestToolSendMessageBackendForbiddenIsErrorWithCode(t *testing.T) {
	backend := &fakeBackend{sendErr: ToolError{"agent_not_allowed", "Das darf nur ein Mensch, nicht ein Agent."}}
	status, out := callTool(t, "send_message", map[string]any{"room_id": "!a", "body": "hi"}, backend)
	if status != http.StatusOK {
		t.Fatalf("Status: %d", status)
	}
	res := out["result"].(map[string]any)
	if res["isError"] != true {
		t.Fatalf("isError erwartet: %v", res)
	}
	sc := res["structuredContent"].(map[string]any)
	errObj := sc["error"].(map[string]any)
	if errObj["code"] != "agent_not_allowed" {
		t.Fatalf("Code: %v", errObj)
	}
}

func TestToolDeleteMessage(t *testing.T) {
	backend := &fakeBackend{}
	status, out := callTool(t, "delete_message", map[string]any{"room_id": "!a", "event_id": "$x"}, backend)
	if status != http.StatusOK {
		t.Fatalf("Status: %d", status)
	}
	res := out["result"].(map[string]any)
	if res["isError"] != false {
		t.Fatalf("isError: %v", res)
	}
	sc := res["structuredContent"].(map[string]any)
	if sc["event_id"] != "$x" {
		t.Fatalf("structuredContent: %v", sc)
	}
	if backend.gotRoomID != "!a" || backend.gotEventID != "$x" {
		t.Fatalf("Argumente nicht durchgereicht: %q %q", backend.gotRoomID, backend.gotEventID)
	}
}

func TestToolDeleteMessageMissingFieldsIsError(t *testing.T) {
	backend := &fakeBackend{}
	status, out := callTool(t, "delete_message", map[string]any{"room_id": "!a"}, backend)
	if status != http.StatusOK {
		t.Fatalf("Status: %d", status)
	}
	res := out["result"].(map[string]any)
	if res["isError"] != true {
		t.Fatalf("isError erwartet: %v", res)
	}
}

func TestToolDeleteMessageBackendForbiddenIsErrorWithCode(t *testing.T) {
	backend := &fakeBackend{deleteErr: ToolError{"not_author", "Dafür fehlt dir die Berechtigung."}}
	status, out := callTool(t, "delete_message", map[string]any{"room_id": "!a", "event_id": "$x"}, backend)
	if status != http.StatusOK {
		t.Fatalf("Status: %d", status)
	}
	res := out["result"].(map[string]any)
	if res["isError"] != true {
		t.Fatalf("isError erwartet: %v", res)
	}
	sc := res["structuredContent"].(map[string]any)
	errObj := sc["error"].(map[string]any)
	if errObj["code"] != "not_author" {
		t.Fatalf("Code: %v", errObj)
	}
}

func TestToolSearchUsers(t *testing.T) {
	backend := &fakeBackend{users: []UserInfo{{Username: "anna", DisplayName: "Anna", Kind: "human"}}}
	status, out := callTool(t, "search_users", map[string]any{"query": "an"}, backend)
	if status != http.StatusOK {
		t.Fatalf("Status: %d", status)
	}
	res := out["result"].(map[string]any)
	sc := res["structuredContent"].(map[string]any)
	users := sc["users"].([]any)
	if len(users) != 1 {
		t.Fatalf("users: %v", users)
	}
}

func TestToolWhoami(t *testing.T) {
	backend := &fakeBackend{who: WhoamiInfo{Username: "bot_von_till", DisplayName: "Bot", Owner: "till", ServerName: "a.example.org"}}
	status, out := callTool(t, "whoami", map[string]any{}, backend)
	if status != http.StatusOK {
		t.Fatalf("Status: %d", status)
	}
	res := out["result"].(map[string]any)
	sc := res["structuredContent"].(map[string]any)
	if sc["username"] != "bot_von_till" || sc["owner"] != "till" {
		t.Fatalf("structuredContent: %v", sc)
	}
}

func TestToolsCallUnknownToolIs32602(t *testing.T) {
	h := currentHeaders("tools/call")
	h.Set("Mcp-Name", "does_not_exist")
	body := withMeta(map[string]any{"name": "does_not_exist", "arguments": map[string]any{}}, "tools/call")
	b, _ := json.Marshal(body)
	status, respBody, _ := Handle(context.Background(), h, b, &fakeBackend{})
	var out map[string]any
	_ = json.Unmarshal(respBody, &out)
	if status != http.StatusOK { // Protokollfehler, aber JSON-RPC-Fehler, kein HTTP-Fehler laut Spezifikation für -32602
		t.Fatalf("Status: %d", status)
	}
	if out["error"].(map[string]any)["code"].(float64) != -32602 {
		t.Fatalf("Code: %v", out["error"])
	}
}

func TestToolInternalErrorFromBackendIsErrorWithInternalCode(t *testing.T) {
	backend := &fakeBackend{roomsErr: errors.New("datenbank kaputt")}
	status, out := callTool(t, "list_rooms", map[string]any{}, backend)
	if status != http.StatusOK {
		t.Fatalf("Status: %d", status)
	}
	res := out["result"].(map[string]any)
	if res["isError"] != true {
		t.Fatalf("isError erwartet: %v", res)
	}
	sc := res["structuredContent"].(map[string]any)
	errObj := sc["error"].(map[string]any)
	if errObj["code"] != "internal" {
		t.Fatalf("Code: %v", errObj)
	}
}
