package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"shipit-connect/internal/events"
	"shipit-connect/internal/rooms"
)

func actorFrom(r *http.Request) rooms.Actor {
	u, se := userFrom(r), sessionFrom(r)
	return rooms.Actor{UserID: u.ID, Username: u.Username, Role: u.Role, SessionID: se.ID}
}

type roomJSON struct {
	RoomID       string          `json:"room_id"`
	Name         string          `json:"name"`
	Visibility   string          `json:"visibility"`
	CreatedAt    int64           `json:"created_at"`
	LastSeq      int64           `json:"last_seq"`
	Member       bool            `json:"member"`
	Capabilities map[string]bool `json:"capabilities"`
}

func roomView(a rooms.Actor, r rooms.Room) roomJSON {
	return roomJSON{r.RoomID, r.Name, r.Visibility, r.CreatedAt, r.LastSeq, r.Member, rooms.Capabilities(a, r)}
}

// handleRoomErr übersetzt Fehler der Raum-Schicht. Verweigerte Rechte sind 403; ein Raum, den es
// nicht gibt, ist 404 (Test T3 des Plans).
func (s *Server) handleRoomErr(w http.ResponseWriter, r *http.Request, err error) {
	var fb rooms.ErrForbidden
	var ie rooms.ErrInput
	switch {
	case errors.As(err, &fb):
		writeErr(w, http.StatusForbidden, "forbidden", "Dafür fehlt dir die Berechtigung.")
	case errors.Is(err, rooms.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found", "Diesen Raum gibt es nicht.")
	case errors.Is(err, rooms.ErrUnknown):
		writeErr(w, http.StatusNotFound, "user_not_found", "Dieses Konto gibt es nicht.")
	case errors.As(err, &ie):
		status := http.StatusBadRequest
		switch ie.Code {
		case "txn_conflict", "target_deleted", "thread_root_deleted":
			status = http.StatusConflict
		case "target_not_found", "thread_root_not_found":
			status = http.StatusNotFound
		}
		writeJSON(w, status, map[string]any{"error": apiError{Code: ie.Code, Message: ie.Msg, Field: ie.Field}})
	default:
		s.handleServiceErr(w, r, err)
	}
}

func queryInt(r *http.Request, name string, def int64) (int64, bool) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, true
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func eventsJSON(evs []events.Event) []events.Event {
	if evs == nil {
		return []events.Event{}
	}
	return evs
}

func (s *Server) routesRooms() []Route {
	return []Route{
		{
			Method: "GET", Path: "/api/v1/rooms", Auth: "Sitzung", Since: "M1",
			Summary: "Listet die Räume, die das Konto lesen darf (alle Community-Räume und die eigenen privaten), jeweils mit den fertigen Berechtigungen für die Anzeige.",
			handler: s.auth(false, func(w http.ResponseWriter, r *http.Request) {
				a := actorFrom(r)
				list, err := s.rooms.List(r.Context(), a)
				if err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				out := make([]roomJSON, 0, len(list))
				for _, x := range list {
					out = append(out, roomView(a, x))
				}
				writeJSON(w, http.StatusOK, map[string]any{"rooms": out})
			}),
		},
		{
			Method: "POST", Path: "/api/v1/rooms", Auth: "Sitzung, Rolle Besitzer", Since: "M1",
			Summary: "Legt einen Raum an (`community` oder `private`). Das Ereignis `room.created.v1` ist seine erste Position (`seq` 1). Wer einen privaten Raum anlegt, ist dessen Mitglied.",
			handler: s.auth(false, func(w http.ResponseWriter, r *http.Request) {
				var in struct {
					Name       string `json:"name"`
					Visibility string `json:"visibility"`
				}
				if !decode(w, r, &in) {
					return
				}
				a := actorFrom(r)
				room, err := s.rooms.CreateRoom(r.Context(), a, in.Name, in.Visibility)
				if err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				room.Member = room.Visibility == "private"
				writeJSON(w, http.StatusCreated, map[string]any{"room": roomView(a, room)})
			}),
		},
		{
			Method: "GET", Path: "/api/v1/rooms/{room}/events", Auth: "Sitzung, Leserecht im Raum", Since: "M1",
			Summary: "Liefert Ereignisse eines Raums. Mit `after=N` die Ereignisse nach Position N aufsteigend (höchstens `limit`, Standard und Höchstwert 100); mit `before=N` die letzten davor (für das Nachladen älterer Nachrichten; `before=0` liefert die jüngsten).",
			handler: s.auth(false, func(w http.ResponseWriter, r *http.Request) {
				a := actorFrom(r)
				limit, ok1 := queryInt(r, "limit", 100)
				after, ok2 := queryInt(r, "after", 0)
				before, ok3 := queryInt(r, "before", -1)
				if !ok1 || !ok2 || !ok3 || limit > 100 {
					writeErr(w, http.StatusBadRequest, "invalid_query", "after, before und limit müssen ganze Zahlen sein (limit höchstens 100).")
					return
				}
				if r.URL.Query().Has("after") && r.URL.Query().Has("before") {
					writeErr(w, http.StatusBadRequest, "invalid_query", "after und before schließen sich aus.")
					return
				}
				var evs []events.Event
				var room rooms.Room
				var err error
				if r.URL.Query().Has("before") {
					evs, room, err = s.rooms.EventsBefore(r.Context(), a, r.PathValue("room"), before, int(limit))
				} else {
					evs, room, err = s.rooms.Events(r.Context(), a, r.PathValue("room"), after, int(limit))
				}
				if err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"events": eventsJSON(evs), "last_seq": room.LastSeq})
			}),
		},
		{
			Method: "POST", Path: "/api/v1/rooms/{room}/events", Auth: "Sitzung, Schreibrecht im Raum", Since: "M1",
			Summary: "Sendet ein Ereignis (`chat.message.v1` mit `content.body`, optional `content.thread_root` für eine Antwort im Faden; `chat.edit.v1` mit `content.target` und `content.body`; `chat.delete.v1` mit `content.target`). `txn_id` ist Pflicht: Dieselbe `txn_id` desselben Kontos im selben Raum erzeugt genau ein Ereignis; eine Wiederholung liefert dasselbe Ereignis mit `duplicate: true`. Bearbeiten und Löschen darf nur der Verfasser (403 sonst; auch ein Besitzer darf fremde Nachrichten nicht löschen). Eine Löschung entfernt den Inhalt der Nachricht und ihrer Bearbeitungen wirklich.",
			handler: s.auth(false, func(w http.ResponseWriter, r *http.Request) {
				var in struct {
					Type    string          `json:"type"`
					Content json.RawMessage `json:"content"`
					TxnID   string          `json:"txn_id"`
				}
				if !decode(w, r, &in) {
					return
				}
				ap, err := s.rooms.Send(r.Context(), actorFrom(r), r.PathValue("room"), in.Type, in.Content, in.TxnID)
				if err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				status := http.StatusCreated
				if ap.Duplicate {
					status = http.StatusOK
				}
				writeJSON(w, status, map[string]any{"event": ap.Event, "duplicate": ap.Duplicate})
			}),
		},
		{
			Method: "PUT", Path: "/api/v1/rooms/{room}/members/{username}", Auth: "Sitzung, Rolle Besitzer", Since: "M1",
			Summary: "Trägt ein Konto in die Mitgliederliste eines privaten Raums ein. Doppeltes Eintragen ist harmlos.",
			handler: s.auth(false, func(w http.ResponseWriter, r *http.Request) {
				if err := s.rooms.AddMember(r.Context(), actorFrom(r), r.PathValue("room"), r.PathValue("username")); err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}),
		},
		{
			Method: "DELETE", Path: "/api/v1/rooms/{room}/members/{username}", Auth: "Sitzung, Rolle Besitzer", Since: "M1",
			Summary: "Entfernt ein Konto aus der Mitgliederliste eines privaten Raums. Wirkt sofort, auch für offene Echtzeit-Verbindungen.",
			handler: s.auth(false, func(w http.ResponseWriter, r *http.Request) {
				if err := s.rooms.RemoveMember(r.Context(), actorFrom(r), r.PathValue("room"), r.PathValue("username")); err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}),
		},
	}
}
