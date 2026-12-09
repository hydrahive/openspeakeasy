package httpapi

import (
	"encoding/json"
	"strings"

	"openspeakeasy/internal/events"
	"openspeakeasy/internal/mcp"
	"openspeakeasy/internal/rooms"
)

// timelineMessages baut aus einem zusammenhängenden Ausschnitt der Ereigniskette (aufsteigend
// sortiert) die Nachrichten für read_messages: nur chat.message.v1, Bearbeitungen (chat.edit.v1)
// eingerechnet (der jüngste Text gilt), gelöschte (chat.delete.v1) weggelassen (Vertrag Abschnitt
// 3). Dasselbe Muster wie clients/web/src/timeline.ts (derive), aber in Go und ohne Fäden/Anhänge
// (die MCP-Werkzeuge brauchen sie nicht). Ein Ereignis mit content_salt == "" ist geschwärzt
// (gelöscht oder eine zu einer gelöschten Nachricht gehörende Bearbeitung).
func timelineMessages(evs []events.Event, serverName string) ([]mcp.MessageInfo, error) {
	byID := map[string]*mcp.MessageInfo{}
	rootSeq := map[string]int64{}
	order := make([]string, 0, len(evs))
	for _, e := range evs {
		if e.Type != rooms.TypeMessage {
			continue
		}
		if e.ContentSalt == "" {
			continue // geschwärzt: gehört zu einer gelöschten Nachricht (sollte für TypeMessage nicht vorkommen, trotzdem sicher)
		}
		var c struct {
			Body string `json:"body"`
		}
		if err := json.Unmarshal(e.Content, &c); err != nil {
			continue // kein Klartext (z. B. enc=mls): keine lesbare Nachricht für ein Werkzeug ohne Schlüssel
		}
		m := &mcp.MessageInfo{
			Seq: e.Seq, EventID: e.EventID, Sender: e.Sender, SenderKind: senderKindOf(e.Sender, serverName),
			Body: c.Body, ThreadRoot: e.ThreadRoot, TS: e.TS,
		}
		byID[e.EventID] = m
		rootSeq[e.EventID] = e.Seq
		order = append(order, e.EventID)
	}
	deleted := map[string]bool{}
	for _, e := range evs {
		if e.Type != rooms.TypeEdit && e.Type != rooms.TypeDelete {
			continue
		}
		if e.ContentSalt == "" {
			continue // eine geschwärzte Änderung gehört zu einer gelöschten Nachricht
		}
		target, ok := byID[e.Target]
		if !ok || e.Sender != target.Sender || e.Seq <= rootSeq[e.Target] {
			continue // nur der Verfasser ändert, und nur spätere Ereignisse zählen (wie timeline.ts)
		}
		if e.Type == rooms.TypeDelete {
			deleted[e.Target] = true
			continue
		}
		var c struct {
			Body string `json:"body"`
		}
		if json.Unmarshal(e.Content, &c) == nil {
			target.Body = c.Body
		}
	}
	out := make([]mcp.MessageInfo, 0, len(order))
	for _, id := range order {
		if deleted[id] {
			continue
		}
		out = append(out, *byID[id])
	}
	return out, nil
}

// senderKindOf leitet "human"/"agent" aus dem Benutzernamenteil der Kennung ab (Agenten S1,
// Vertrag A1: "_von_" ist ausschließlich Agenten vorbehalten) — ohne eigenen Datenbankzugriff je
// Nachricht.
func senderKindOf(senderID, serverName string) string {
	name := strings.TrimPrefix(senderID, "@")
	name, _, _ = strings.Cut(name, ":"+serverName)
	if strings.Contains(name, "_von_") {
		return "agent"
	}
	return "human"
}
