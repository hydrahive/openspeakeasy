package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// toolDef beschreibt ein Werkzeug für tools/list (Vertrag Abschnitt 3: name, title, description,
// inputSchema — feste Reihenfolge, wie in toolOrder unten).
type toolDef struct {
	Name        string
	Title       string
	Description string
	InputSchema map[string]any
}

// toolOrder ist die feste Reihenfolge aus Vertrag Abschnitt 3. delete_message (Nachtrag
// „agent-loeschen“) steht nach send_message: thematisch die Gegenaktion zum Senden.
var toolOrder = []string{"list_rooms", "read_messages", "send_message", "delete_message", "search_users", "whoami"}

func schemaObject(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	} else {
		s["additionalProperties"] = false
	}
	return s
}

var toolDefs = map[string]toolDef{
	"list_rooms": {
		Name: "list_rooms", Title: "Räume auflisten",
		Description: "Listet die Räume, die dieser Agent lesen darf (keine Sprachkanäle, keine MLS-Räume).",
		InputSchema: schemaObject(map[string]any{}),
	},
	"read_messages": {
		Name: "read_messages", Title: "Nachrichten lesen",
		Description: "Liest die letzten Nachrichten eines Raums (älteste zuerst), Bearbeitungen eingerechnet, gelöschte weggelassen.",
		InputSchema: schemaObject(map[string]any{
			"room_id":    map[string]any{"type": "string", "description": "Kennung des Raums."},
			"limit":      map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "description": "Höchstens so viele Nachrichten (Standard 30)."},
			"before_seq": map[string]any{"type": "integer", "description": "Nur Nachrichten vor dieser Position (0 oder weggelassen: die jüngsten)."},
		}, "room_id"),
	},
	"send_message": {
		Name: "send_message", Title: "Nachricht senden",
		Description: "Sendet eine Nachricht in einen Raum, optional als Antwort im Faden mit Erwähnungen.",
		InputSchema: schemaObject(map[string]any{
			"room_id":     map[string]any{"type": "string", "description": "Kennung des Raums."},
			"body":        map[string]any{"type": "string", "minLength": 1, "maxLength": 16384, "description": "Text der Nachricht."},
			"thread_root": map[string]any{"type": "string", "description": "Ereigniskennung der Ursprungsnachricht, falls Antwort im Faden."},
			"mentions":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Benutzernamen der Erwähnten."},
		}, "room_id", "body"),
	},
	"delete_message": {
		Name: "delete_message", Title: "Nachricht löschen",
		Description: "Löscht eine eigene Nachricht dieses Agenten (nicht fremde, auch nicht die seines Menschen).",
		InputSchema: schemaObject(map[string]any{
			"room_id":  map[string]any{"type": "string", "description": "Kennung des Raums."},
			"event_id": map[string]any{"type": "string", "description": "Kennung der zu löschenden Nachricht."},
		}, "room_id", "event_id"),
	},
	"search_users": {
		Name: "search_users", Title: "Konten suchen",
		Description: "Sucht Konten dieses Servers nach Benutzer- oder Anzeigename (ohne Suchtext: alle Konten, wie bei einem Menschen — user.list ist jedem angemeldeten Konto erlaubt, ADR 0006).",
		InputSchema: schemaObject(map[string]any{
			"query":   map[string]any{"type": "string", "description": "Suchtext (leer: die ersten Treffer, also alle bis zur Grenze)."},
			"room_id": map[string]any{"type": "string", "description": "Nur Konten, die diesen Raum lesen dürfen."},
		}),
	},
	"whoami": {
		Name: "whoami", Title: "Eigenes Konto",
		Description: "Liefert das eigene Konto (den Agenten) und seinen Besitzer.",
		InputSchema: schemaObject(map[string]any{}),
	},
}

// toolsListResult ist das Ergebnis von tools/list (Vertrag Abschnitt 3: feste Reihenfolge,
// ttlMs/cacheScope Pflicht).
func toolsListResult() map[string]any {
	tools := make([]map[string]any, 0, len(toolOrder))
	for _, name := range toolOrder {
		d := toolDefs[name]
		tools = append(tools, map[string]any{
			"name": d.Name, "title": d.Title, "description": d.Description, "inputSchema": d.InputSchema,
		})
	}
	return map[string]any{
		"resultType": "complete",
		"tools":      tools,
		"ttlMs":      3600000,
		"cacheScope": "private",
	}
}

// toolCallResult baut ein tools/call-Ergebnis (Vertrag Abschnitt 1/3: resultType complete,
// content[] mit text, structuredContent, isError).
func toolCallResult(text string, structured any, isError bool) map[string]any {
	return map[string]any{
		"resultType":        "complete",
		"content":           []map[string]any{{"type": "text", "text": text}},
		"structuredContent": structured,
		"isError":           isError,
		"_meta":             map[string]any{"io.modelcontextprotocol/serverInfo": serverInfo()},
	}
}

// toolErrorResult baut ein fachliches Fehlerergebnis (isError: true, Vertrag Abschnitt 3).
func toolErrorResult(code, msg string) map[string]any {
	return toolCallResult(fmt.Sprintf("Fehler (%s): %s", code, msg), map[string]any{"error": map[string]any{"code": code, "message": msg}}, true)
}

func handleToolsCall(ctx context.Context, id json.RawMessage, params map[string]json.RawMessage, backend Backend) (int, []byte, http.Header) {
	name := stringField(params, "name")
	if _, ok := toolDefs[name]; !ok {
		return protocolError(id, http.StatusOK, -32602, fmt.Sprintf("Invalid params: unbekanntes Werkzeug %q.", name), nil)
	}
	args := objectField(params, "arguments")

	var res map[string]any
	var err error
	switch name {
	case "list_rooms":
		res, err = callListRooms(ctx, backend)
	case "read_messages":
		res, err = callReadMessages(ctx, backend, args)
	case "send_message":
		res, err = callSendMessage(ctx, backend, args)
	case "delete_message":
		res, err = callDeleteMessage(ctx, backend, args)
	case "search_users":
		res, err = callSearchUsers(ctx, backend, args)
	case "whoami":
		res, err = callWhoami(ctx, backend)
	}
	if err != nil {
		var te ToolError
		if errors.As(err, &te) {
			return result(id, toolErrorResult(te.Code, te.Msg))
		}
		return result(id, toolErrorResult("internal", err.Error()))
	}
	return result(id, res)
}

func callListRooms(ctx context.Context, backend Backend) (map[string]any, error) {
	rooms, err := backend.ListRooms(ctx)
	if err != nil {
		return nil, err
	}
	structured := map[string]any{"rooms": rooms}
	return toolCallResult(fmt.Sprintf("%d Raum/Räume.", len(rooms)), structured, false), nil
}

func intField(m map[string]json.RawMessage, key string) (int64, bool) {
	raw, ok := m[key]
	if !ok {
		return 0, false
	}
	var n int64
	if json.Unmarshal(raw, &n) != nil {
		return 0, false
	}
	return n, true
}

func callReadMessages(ctx context.Context, backend Backend, args map[string]json.RawMessage) (map[string]any, error) {
	roomID := stringField(args, "room_id")
	if roomID == "" {
		return nil, ToolError{"invalid_input", "room_id fehlt."}
	}
	limit := int64(30)
	if v, ok := intField(args, "limit"); ok {
		limit = v
	}
	if limit < 1 || limit > 100 {
		return nil, ToolError{"invalid_input", "limit muss zwischen 1 und 100 liegen."}
	}
	beforeSeq, _ := intField(args, "before_seq")
	msgs, hasMore, err := backend.ReadMessages(ctx, roomID, int(limit), beforeSeq)
	if err != nil {
		return nil, err
	}
	structured := map[string]any{"messages": msgs, "has_more": hasMore}
	return toolCallResult(fmt.Sprintf("%d Nachricht(en).", len(msgs)), structured, false), nil
}

func stringArrayField(m map[string]json.RawMessage, key string) []string {
	raw, ok := m[key]
	if !ok {
		return nil
	}
	var out []string
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

func callSendMessage(ctx context.Context, backend Backend, args map[string]json.RawMessage) (map[string]any, error) {
	roomID := stringField(args, "room_id")
	body := stringField(args, "body")
	if roomID == "" || body == "" {
		return nil, ToolError{"invalid_input", "room_id und body sind Pflicht."}
	}
	threadRoot := stringField(args, "thread_root")
	mentions := stringArrayField(args, "mentions")
	eventID, seq, err := backend.SendMessage(ctx, roomID, body, threadRoot, mentions)
	if err != nil {
		return nil, err
	}
	structured := map[string]any{"event_id": eventID, "seq": seq}
	return toolCallResult(fmt.Sprintf("Nachricht gesendet (seq %d).", seq), structured, false), nil
}

func callDeleteMessage(ctx context.Context, backend Backend, args map[string]json.RawMessage) (map[string]any, error) {
	roomID := stringField(args, "room_id")
	eventID := stringField(args, "event_id")
	if roomID == "" || eventID == "" {
		return nil, ToolError{"invalid_input", "room_id und event_id sind Pflicht."}
	}
	if err := backend.DeleteMessage(ctx, roomID, eventID); err != nil {
		return nil, err
	}
	structured := map[string]any{"event_id": eventID}
	return toolCallResult("Nachricht gelöscht.", structured, false), nil
}

func callSearchUsers(ctx context.Context, backend Backend, args map[string]json.RawMessage) (map[string]any, error) {
	query := stringField(args, "query")
	roomID := stringField(args, "room_id")
	users, err := backend.SearchUsers(ctx, query, roomID)
	if err != nil {
		return nil, err
	}
	structured := map[string]any{"users": users}
	return toolCallResult(fmt.Sprintf("%d Konto/Konten.", len(users)), structured, false), nil
}

func callWhoami(ctx context.Context, backend Backend) (map[string]any, error) {
	who, err := backend.Whoami(ctx)
	if err != nil {
		return nil, err
	}
	return toolCallResult(fmt.Sprintf("%s (%s)", who.Username, who.ServerName), who, false), nil
}
