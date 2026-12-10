package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/events"
	"openspeakeasy/internal/rights"
	"openspeakeasy/internal/rooms"
)

func actorFrom(r *http.Request) rooms.Actor {
	u, se := userFrom(r), sessionFrom(r)
	return rooms.Actor{UserID: u.ID, Username: u.Username, Role: u.Role, SessionID: se.ID, Agent: u.Kind == accounts.KindAgent}
}

type roomJSON struct {
	RoomID       string          `json:"room_id"`
	Name         string          `json:"name"`
	Visibility   string          `json:"visibility"`
	Kind         string          `json:"kind"`
	CreatedAt    int64           `json:"created_at"`
	LastSeq      int64           `json:"last_seq"`
	Member       bool            `json:"member"`
	Peer         *peerJSON       `json:"peer,omitempty"`
	Unread       int64           `json:"unread"`
	Mentions     int64           `json:"mentions"`
	MLSEnabled   bool            `json:"mls_enabled"`
	Capabilities map[string]bool `json:"capabilities"`
	Voice        *voiceRoomJSON  `json:"voice,omitempty"`
}

// voiceRoomJSON ist der aktuelle Stand eines Sprachkanals (M3 S1, Vertrag Abschnitt 1: "GET
// /api/v1/rooms liefert Sprachkanäle mit kind: voice mit; dazu voice: {participants: […]}").
type voiceRoomJSON struct {
	Participants []voiceParticipantJSON `json:"participants"`
}

type memberJSON struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Owner       bool   `json:"owner"` // ist Besitzer der Rolle (schon vor Agenten S1 vergeben)
	// Agenten S1 (Vertrag A4, letzter Absatz: "kind" und bei Agenten "owner" mit dem Menschen).
	// "owner" ist hier schon als bool belegt (Besitzer-Rolle) — Abweichung vom Vertragswortlaut,
	// genanntes Feld heißt bei Mitgliedern "agent_owner" statt "owner" (Namenskollision vermeiden).
	Kind       string `json:"kind"`
	AgentOwner string `json:"agent_owner,omitempty"`
}

type peerJSON struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}

// userHitJSON ist GET /api/v1/users (Agenten S1, Vertrag A4: kind, bei Agenten owner).
type userHitJSON struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Kind        string `json:"kind"`
	Owner       string `json:"owner,omitempty"`
}

// roomView baut die Außensicht eines Raums. Für kind=voice (M3 S1) steht zusätzlich der aktuelle
// Teilnehmerstand dabei (s.voice.Participants) — s kann nil sein (Dokumentationserzeugung,
// Tests ohne vollen Server): dann bleibt Voice einfach weg, wie MLSEnabled bei älteren Räumen.
func (s *Server) roomView(a rooms.Actor, r rooms.Room) roomJSON {
	out := roomJSON{RoomID: r.RoomID, Name: r.Name, Visibility: r.Visibility, Kind: r.Kind, CreatedAt: r.CreatedAt, LastSeq: r.LastSeq,
		Member: r.Member, Unread: r.Unread, Mentions: r.Mentions, MLSEnabled: r.MLSEnabled, Capabilities: rooms.Capabilities(a, r)}
	if r.Peer != nil {
		out.Peer = &peerJSON{r.Peer.ID, r.Peer.Username, r.Peer.DisplayName}
	}
	if r.Kind == rights.KindVoice && s != nil && s.voice != nil {
		parts := s.voice.Participants(r.RoomID)
		pj := make([]voiceParticipantJSON, 0, len(parts))
		for _, p := range parts {
			pj = append(pj, voiceParticipantJSON{Username: p.Username, Muted: p.Muted, Speaking: p.Speaking})
		}
		out.Voice = &voiceRoomJSON{Participants: pj}
	}
	return out
}

// handleRoomErr übersetzt Fehler der Raum-Schicht. Verweigerte Rechte sind 403; ein Raum, den es
// nicht gibt, ist 404 (Test T3 des Plans).
func (s *Server) handleRoomErr(w http.ResponseWriter, r *http.Request, err error) {
	var fb rooms.ErrForbidden
	var ie rooms.ErrInput
	var ec rooms.ErrEpochConflictWith
	switch {
	case errors.As(err, &fb):
		// Agenten S1 (Vertrag A3): "agent_not_allowed" ist ein eigener, stabiler Grund, kein
		// gewöhnliches "forbidden" — rights.Can liefert ihn schon als Decision.Reason durch.
		if fb.Reason == rights.ReasonAgentNotAllowed {
			writeErr(w, http.StatusForbidden, rights.ReasonAgentNotAllowed, "Das darf nur ein Mensch, nicht ein Agent.")
			return
		}
		writeErr(w, http.StatusForbidden, "forbidden", "Dafür fehlt dir die Berechtigung.")
	case errors.Is(err, rooms.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found", "Diesen Raum gibt es nicht.")
	case errors.Is(err, rooms.ErrNotMLSEnabled):
		writeErr(w, http.StatusBadRequest, "encryption_not_enabled", "Dieser Raum ist nicht für MLS eingerichtet.")
	case errors.Is(err, rooms.ErrNotATextRoom):
		writeErr(w, http.StatusBadRequest, "not_a_text_room", "Dieser Raum hat keine Nachrichten (Sprachkanal).")
	case errors.Is(err, rooms.ErrEncryptionRequired):
		writeErr(w, http.StatusBadRequest, "encryption_required", "Dieser Raum ist verschlüsselt; enc muss \"mls\" sein.")
	case errors.Is(err, rooms.ErrMembershipPending):
		writeErr(w, http.StatusConflict, "membership_pending", "Eine Entfernung in diesem Raum ist noch nicht quittiert.")
	case errors.As(err, &ec):
		writeJSON(w, http.StatusConflict, map[string]any{"error": apiError{Code: "epoch_conflict", Message: "Ein anderer Commit war schneller."}, "current_epoch": ec.CurrentEpoch})
	case errors.Is(err, rooms.ErrNoStore):
		writeErr(w, http.StatusServiceUnavailable, "attachments_off", "Anhänge sind auf diesem Server nicht eingerichtet.")
	case errors.Is(err, rooms.ErrInsufficientStorage):
		writeErr(w, http.StatusInsufficientStorage, "insufficient_storage", "Der Server hat gerade zu wenig freien Speicherplatz. Bitte versuche es später erneut.")
	case errors.Is(err, rooms.ErrEncryptionAttachmentsUnsupported):
		writeErr(w, http.StatusForbidden, "encryption_attachments_unsupported", "In verschlüsselten Räumen sind Anhänge noch nicht möglich. Schicke den Inhalt als Text oder in einem unverschlüsselten Raum.")
	case errors.Is(err, rooms.ErrUnknown):
		writeErr(w, http.StatusNotFound, "user_not_found", "Dieses Konto gibt es nicht.")
	case errors.As(err, &ie):
		status := http.StatusBadRequest
		switch ie.Code {
		case "txn_conflict", "target_deleted", "thread_root_deleted":
			status = http.StatusConflict
		case "target_not_found", "thread_root_not_found":
			status = http.StatusNotFound
		case "file_too_large":
			status = http.StatusRequestEntityTooLarge
		case "too_many_pending", "quota_exceeded":
			status = http.StatusTooManyRequests
		case "attachment_unavailable", "attachment_mismatch":
			status = http.StatusConflict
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
					out = append(out, s.roomView(a, x))
				}
				writeJSON(w, http.StatusOK, map[string]any{"rooms": out})
			}),
		},
		{
			Method: "POST", Path: "/api/v1/rooms", Auth: "Sitzung, Rolle Besitzer", Since: "M1",
			Summary: "Legt einen Raum an (`community` oder `private`). Das Ereignis `room.created.v1` ist seine erste Position (`seq` 1). Wer einen privaten Raum anlegt, ist dessen Mitglied. `e2e: true` (M2 S3, optional) macht einen `private`-Raum verschlüsselt (`mls_enabled`); bei `community` mit `e2e: true` antwortet der Server `400 invalid_input` (Feld `e2e`). `e2e: true` braucht eine Sitzung mit registriertem Gerät (sonst `403 device_required`) — ohne ein Gerät gäbe es niemanden, der die MLS-Gruppe gründen kann. `kind: \"voice\"` (M3 S1, optional, Standard `room`) legt einen offenen Sprachkanal an: nur mit `visibility: \"community\"` (sonst `400 invalid_input`, Feld `kind`), ohne Ereigniskette für Nachrichten.",
			handler: s.auth(false, func(w http.ResponseWriter, r *http.Request) {
				var in struct {
					Name       string `json:"name"`
					Visibility string `json:"visibility"`
					Kind       string `json:"kind,omitempty"`
					E2E        bool   `json:"e2e,omitempty"`
				}
				if !decode(w, r, &in) {
					return
				}
				if in.E2E && in.Visibility != "private" {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "Ende-zu-Ende-Verschlüsselung geht nur bei visibility private.", Field: "e2e"}})
					return
				}
				// Sprachkanäle S2: e2e wird immer abgelehnt (Ton läuft über den Medienserver, nicht
				// E2E) — diese Prüfung VOR RequireDeviceForSession, sonst bräuchte ein Konto ohne
				// Gerät fälschlich erst ein Gerät, um einen abgelehnten Sprachkanal zu versuchen.
				if in.E2E && in.Kind == rights.KindVoice {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "Sprachkanäle sind nicht Ende-zu-Ende verschlüsselt (der Ton läuft immer über den Medienserver).", Field: "e2e"}})
					return
				}
				if in.E2E {
					if s.e2eUnavailable(w) {
						return
					}
					if _, err := s.e2e.RequireDeviceForSession(r.Context(), sessionFrom(r).ID); err != nil {
						s.e2eHandleErr(w, r, err)
						return
					}
				}
				a := actorFrom(r)
				room, err := s.rooms.CreateRoom(r.Context(), a, in.Name, in.Visibility, in.Kind, in.E2E)
				if err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				room.Member = room.Visibility == "private"
				writeJSON(w, http.StatusCreated, map[string]any{"room": s.roomView(a, room)})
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
			Summary: "Sendet ein Ereignis (`chat.message.v1` mit `content.body`, optional `content.thread_root` für eine Antwort im Faden und `content.mentions` (Liste von Kennungen `@name:servername`, jede muss im Text als `@name` vorkommen; höchstens 20; die Person muss den Raum lesen dürfen); `chat.edit.v1` mit `content.target` und `content.body`; `chat.delete.v1` mit `content.target`). `txn_id` ist Pflicht: Dieselbe `txn_id` desselben Kontos im selben Raum erzeugt genau ein Ereignis; eine Wiederholung liefert dasselbe Ereignis mit `duplicate: true`. Bearbeiten darf nur der Verfasser (403 sonst). Löschen darf der Verfasser und außerdem der Mensch eines Agenten (`owner_id`) die Nachrichten seines eigenen Agenten (Agenten S1-Nachtrag „agent-loeschen“); ein Besitzer darf sonst keine fremden Nachrichten löschen (bleibt M4, ADR 0005). Eine Löschung entfernt den Inhalt der Nachricht und ihrer Bearbeitungen wirklich. `enc` ist optional, Vorgabe `\"clear\"`; in einem `mls_enabled`-Raum (M2 S2) ist `enc=\"mls\"` Pflicht mit `content={\"ciphertext\":\"<base64url>\"}` (bei `chat.edit.v1` zusätzlich `content.target`; `chat.delete.v1` bleibt unverschlüsselt mit `content.target`), sonst `400 encryption_required`; umgekehrt lehnt ein normaler Raum `enc=\"mls\"` mit `400 encryption_not_enabled` ab. Die Epoche im Ciphertext muss die aktuelle der Gruppe sein, sonst `409 epoch_conflict` mit `current_epoch`.",
			handler: s.auth(false, func(w http.ResponseWriter, r *http.Request) {
				var in struct {
					Type    string          `json:"type"`
					Content json.RawMessage `json:"content"`
					TxnID   string          `json:"txn_id"`
					Enc     string          `json:"enc,omitempty"`
				}
				if !decode(w, r, &in) {
					return
				}
				if rateLimitedHTTP(w, s.rates.messages, actorFrom(r).UserID) {
					return
				}
				enc := in.Enc
				if enc == "" {
					enc = events.EncClear
				}
				ap, err := s.rooms.SendEnc(r.Context(), actorFrom(r), r.PathValue("room"), in.Type, enc, in.Content, in.TxnID)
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
			Method: "POST", Path: "/api/v1/rooms/{room}/leave", Auth: "Sitzung, Mitglied", Since: "M2",
			Summary: "Verlässt einen privaten Raum (jede Rolle, auch ein Besitzer). Nur private Räume, die keine Direktnachricht sind (`400 invalid_input`: Community-Raum oder DM). In einem Ende-zu-Ende-Raum (M2 S3) schreibt es zusätzlich `room.member.v1` mit `change: \"removed\"`, wie eine Entfernung durch den Besitzer. Verlässt das Konto dabei einen privaten Sprachkanal, in dem es gerade ist (Sprachkanäle S2), wird es sofort auch aus dem Gespräch geworfen.",
			handler: s.auth(false, func(w http.ResponseWriter, r *http.Request) {
				actor := actorFrom(r)
				room := r.PathValue("room")
				if err := s.rooms.Leave(r.Context(), actor, room); err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				s.kickFromVoice(actor.Username, room)
				w.WriteHeader(http.StatusNoContent)
			}),
		},
		{
			Method: "PUT", Path: "/api/v1/rooms/{room}/members/{username}", Auth: "Sitzung, Rolle Besitzer", Since: "M1",
			Summary: "Trägt ein Konto in die Mitgliederliste eines privaten Raums ein. Doppeltes Eintragen ist harmlos. In einem Ende-zu-Ende-Raum (M2 S3) schreibt es zusätzlich `room.member.v1` mit `change: \"added\"` in derselben Transaktion und lehnt ein 51. Mitglied mit `400 too_many_members` ab.",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if err := s.rooms.AddMember(r.Context(), actorFrom(r), r.PathValue("room"), r.PathValue("username")); err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}),
		},
		{
			Method: "DELETE", Path: "/api/v1/rooms/{room}/members/{username}", Auth: "Sitzung, Rolle Besitzer", Since: "M1",
			Summary: "Entfernt ein Konto aus der Mitgliederliste eines privaten Raums. Wirkt sofort, auch für offene Echtzeit-Verbindungen. In einem Ende-zu-Ende-Raum (M2 S3) schreibt es zusätzlich `room.member.v1` mit `change: \"removed\"` in derselben Transaktion; bis ein passender MLS-Commit das quittiert, lehnt der Server `chat.*` mit `enc=\"mls\"` in diesem Raum mit `409 membership_pending` ab (Vertrag Abschnitt 3). Ist das entfernte Konto gerade in einem privaten Sprachkanal (Sprachkanäle S2), wird es sofort auch aus dem Gespräch geworfen (`kickFromVoice`).",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				username := r.PathValue("username")
				room := r.PathValue("room")
				if err := s.rooms.RemoveMember(r.Context(), actorFrom(r), room, username); err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				s.kickFromVoice(username, room)
				w.WriteHeader(http.StatusNoContent)
			}),
		},
		{
			Method: "GET", Path: "/api/v1/users", Auth: "Sitzung", Since: "M1",
			Summary: "Sucht Konten dieses Servers nach Benutzername (Anfang) oder Anzeigename (Teilstück), höchstens 20, ohne das eigene Konto. `q` ist der Suchtext (leer: die ersten 20). Mit `room=<Raumkennung>` erscheinen nur Konten, die diesen Raum lesen dürfen (für Erwähnungen); der Aufrufer muss den Raum selbst lesen dürfen.",
			handler: s.auth(false, func(w http.ResponseWriter, r *http.Request) {
				hits, err := s.rooms.ListUsers(r.Context(), actorFrom(r), r.URL.Query().Get("q"), r.URL.Query().Get("room"))
				if err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				out := make([]userHitJSON, 0, len(hits))
				for _, h := range hits {
					out = append(out, userHitJSON{h.ID, h.Username, h.DisplayName, h.Kind, h.Owner})
				}
				writeJSON(w, http.StatusOK, map[string]any{"users": out})
			}),
		},
		{
			Method: "PUT", Path: "/api/v1/dm/{username}", Auth: "Sitzung", Since: "M1",
			Summary: "Öffnet die Direktnachricht mit einem anderen Konto und legt sie an, falls es sie noch nicht gibt (201, sonst 200). Für ein Paar gibt es genau einen Raum, gleich wer ihn zuerst öffnet. Es ist ein privater Raum mit zwei Mitgliedern, den auch ein Besitzer nicht lesen kann. Mit dem eigenen Konto: 400 `dm_with_self`; unbekanntes Konto: 404 `user_not_found`. Die Antwort enthält `room.mls_enabled` (M2 S2): bei der Anlage `true`, wenn der Client mit `?e2e=1` eine verschlüsselte DM wünscht und zu diesem Zeitpunkt beide Konten mindestens ein registriertes, nicht widerrufenes Gerät hatten (sonst `false`, dauerhaft, auch bei späterer Geräteregistrierung — eine bestehende DM wird nicht umgestellt).",
			handler: s.auth(false, func(w http.ResponseWriter, r *http.Request) {
				a := actorFrom(r)
				room, created, err := s.rooms.OpenDM(r.Context(), a, r.PathValue("username"), r.URL.Query().Get("e2e") == "1")
				if err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				status := http.StatusOK
				if created {
					status = http.StatusCreated
				}
				writeJSON(w, status, map[string]any{"room": s.roomView(a, room)})
			}),
		},
		{
			Method: "PUT", Path: "/api/v1/rooms/{room}/read", Auth: "Sitzung, Leserecht im Raum", Since: "M1",
			Summary: "Setzt die Lesemarke des Kontos in diesem Raum auf `seq` (die Marke steigt nur, ein kleinerer Wert ändert nichts; ein Wert hinter dem Ende wird auf das Ende gekürzt). Antwort: die gültige Marke.",
			handler: s.auth(false, func(w http.ResponseWriter, r *http.Request) {
				var in struct {
					Seq *int64 `json:"seq"`
				}
				if !decode(w, r, &in) {
					return
				}
				if in.Seq == nil {
					writeErr(w, http.StatusBadRequest, "invalid_seq", "seq fehlt.")
					return
				}
				mark, err := s.rooms.MarkRead(r.Context(), actorFrom(r), r.PathValue("room"), *in.Seq)
				if err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"seq": mark})
			}),
		},
		{
			Method: "GET", Path: "/api/v1/rooms/{room}/members", Auth: "Sitzung, Leserecht im Raum", Since: "M1",
			Summary: "Liefert die Konten, die diesen Raum lesen dürfen (Mitgliederliste): in einem offenen Raum alle Konten dieses Servers, in einem privaten Raum und in einer Direktnachricht die eingetragenen. Je Konto Kennung, Benutzername, Anzeigename und `owner` (ob es Besitzer ist). Besitzer stehen zuerst, danach alphabetisch. Das eigene Konto ist enthalten.",
			handler: s.auth(false, func(w http.ResponseWriter, r *http.Request) {
				ms, err := s.rooms.Members(r.Context(), actorFrom(r), r.PathValue("room"))
				if err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				out := make([]memberJSON, 0, len(ms))
				for _, m := range ms {
					out = append(out, memberJSON{m.ID, m.Username, m.DisplayName, m.Owner, m.Kind, m.AgentOwner})
				}
				writeJSON(w, http.StatusOK, map[string]any{"members": out})
			}),
		},
	}
}
