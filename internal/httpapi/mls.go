// MLS-Commits (M2 Scheibe 2, Vertrag docs/entwicklung/m2-s2-vertrag.md, Teil A). Teil B ergänzt
// GET …/mls/welcomes, GET /api/v1/e2e/welcomes, das WS-Ereignis mls.welcome und die Durchsetzung von
// mls_enabled bei Nachrichten.
package httpapi

import (
	"net/http"
	"strconv"

	"openspeakeasy/internal/e2e"
	"openspeakeasy/internal/rooms"
)

// mlsWelcomeIn ist ein Eintrag von "welcomes" in der Anfrage (Vertrag Abschnitt 2).
type mlsWelcomeIn struct {
	DeviceID string `json:"device_id"`
	Welcome  string `json:"welcome"`
}

func (s *Server) routesMLS() []Route {
	return []Route{
		{
			Method: "POST", Path: "/api/v1/rooms/{room}/mls/commits", Auth: "Mitglied des Raums, Sitzung mit registriertem Gerät", Since: "M2",
			Summary: "Nimmt einen MLS-Commit für die Gruppe (= diesen Raum) an, wenn `epoch` genau der gespeicherten Epoche entspricht (atomar, `UPDATE … WHERE current_epoch = epoch`); sonst `409 epoch_conflict` mit der jetzt gültigen `current_epoch`. Für die erste Epoche (0) legt der Server die Gruppe selbst an. Der angenommene Commit wird als Ereignis `mls.commit.v1` (`enc=\"mls\"`) in der normalen Ereigniskette des Raums gespeichert (gleiche `since`-Fortsetzung wie jede Nachricht); jedes mitgeschickte Welcome wird geräteweise für die spätere Abholung vorgehalten. Der Server prüft nur Form (`MLSMessage` mit `wire_format` passend zu Commit bzw. Welcome, `group_id` gleich dieser Raum), keine MLS-Logik (ADR 0016, Vertrag M2 S2).",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				if _, err := s.e2e.RequireDeviceForSession(r.Context(), sessionFrom(r).ID); err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				var in struct {
					Epoch         int64          `json:"epoch"`
					Commit        string         `json:"commit"`
					Welcomes      []mlsWelcomeIn `json:"welcomes"`
					AcksMemberSeq *int64         `json:"acks_member_seq,omitempty"`
				}
				if !decodeWithLimit(w, r, &in, int64(rooms.MaxMLSCommitBytes+rooms.MaxMLSWelcomeBytes*8+4096)) {
					return
				}
				if in.Epoch < 0 {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "epoch darf nicht negativ sein.", Field: "epoch"}})
					return
				}
				commitBytes, ok := decodeB64(in.Commit)
				if !ok || len(commitBytes) == 0 || len(commitBytes) > rooms.MaxMLSCommitBytes {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "commit lässt sich nicht als base64url lesen oder ist zu groß.", Field: "commit"}})
					return
				}
				parsed, err := e2e.ParseCommit(commitBytes)
				if err != nil {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "commit lässt sich nicht als MLSMessage mit wire_format mls_private_message und content_type commit lesen.", Field: "commit"}})
					return
				}
				if parsed.Epoch != uint64(in.Epoch) {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "Die Epoche im Commit passt nicht zu epoch der Anfrage.", Field: "epoch"}})
					return
				}
				welcomes := make([]rooms.MLSWelcomeInput, 0, len(in.Welcomes))
				for i, win := range in.Welcomes {
					idx := strconv.Itoa(i)
					deviceID, ok := decodeB64(win.DeviceID)
					if !ok || len(deviceID) != e2e.DeviceIDLen {
						writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "welcomes[].device_id ist ungültig.", Field: "welcomes." + idx + ".device_id"}})
						return
					}
					welBytes, ok := decodeB64(win.Welcome)
					if !ok || len(welBytes) == 0 || len(welBytes) > rooms.MaxMLSWelcomeBytes {
						writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "welcomes[].welcome lässt sich nicht als base64url lesen oder ist zu groß.", Field: "welcomes." + idx + ".welcome"}})
						return
					}
					if err := e2e.ParseWelcome(welBytes); err != nil {
						writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "welcomes[].welcome lässt sich nicht als MLSMessage mit wire_format mls_welcome lesen.", Field: "welcomes." + idx + ".welcome"}})
						return
					}
					welcomes = append(welcomes, rooms.MLSWelcomeInput{DeviceID: deviceID, Welcome: welBytes})
				}

				if in.AcksMemberSeq != nil && *in.AcksMemberSeq < 1 {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "acks_member_seq muss eine gültige Position sein.", Field: "acks_member_seq"}})
					return
				}
				a := actorFrom(r)
				res, err := s.rooms.AddMLSCommit(r.Context(), a, r.PathValue("room"), in.Epoch, commitBytes, parsed.GroupID, welcomes, in.AcksMemberSeq)
				if err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				// Weckruf an jedes Gerät, für das ein Welcome abgelegt wurde (Vertrag Abschnitt 2:
				// "meldet der Server dem betroffenen, gerade verbundenen Gerät sofort … kein Chiffrat
				// in der WS-Nachricht — nur ein Weckruf"). Nicht verbundene Geräte holen das Welcome
				// beim nächsten Verbindungsaufbau über GET …/welcomes ab; ein verlorener Weckruf
				// kostet also nur Zeit, nie ein Welcome.
				for _, win := range welcomes {
					s.sendMLSWelcome(r.Context(), win.DeviceID, r.PathValue("room"), res.NewEpoch)
				}
				writeJSON(w, http.StatusOK, map[string]any{"epoch": res.NewEpoch})
			}),
		},
		{
			Method: "GET", Path: "/api/v1/rooms/{room}/mls/welcomes", Auth: "eigenes Gerät, Mitglied des Raums", Since: "M2",
			Summary: "Liefert alle noch nicht abgeholten Welcomes des Geräts der Sitzung in diesem Raum und markiert sie als abgeholt (wie ein KeyPackage-Claim, kein erneutes Ausliefern). Antwort `200 {\"welcomes\":[{\"epoch\":4,\"welcome\":\"<base64url>\"}]}` (Vertrag M2 S2 Abschnitt 2).",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				dev, err := s.e2e.RequireDeviceForSession(r.Context(), sessionFrom(r).ID)
				if err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				ws, err := s.rooms.ClaimMLSWelcomes(r.Context(), actorFrom(r), r.PathValue("room"), dev.DeviceID)
				if err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"welcomes": welcomesJSON(ws)})
			}),
		},
		{
			Method: "GET", Path: "/api/v1/e2e/welcomes", Auth: "eigenes Gerät", Since: "M2",
			Summary: "Liefert alle noch nicht abgeholten Welcomes des Geräts der Sitzung über ALLE Räume und markiert sie als abgeholt. Anders als `GET /api/v1/rooms/{room}/mls/welcomes` ohne Raumkennung: Ein Gerät, das offline eingeladen wurde, kennt den Raum noch nicht (Vertrag M2 S2 Abschnitt 2). Antwort `200 {\"welcomes\":[{\"room_id\":\"…\",\"epoch\":4,\"welcome\":\"<base64url>\"}]}`.",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				dev, err := s.e2e.RequireDeviceForSession(r.Context(), sessionFrom(r).ID)
				if err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				ws, err := s.rooms.ClaimMLSWelcomesForDevice(r.Context(), dev.DeviceID)
				if err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"welcomes": welcomesJSON(ws)})
			}),
		},
	}
}

// welcomesJSON formt rooms.MLSWelcome in die Antwort von GET …/mls/welcomes bzw. GET
// /api/v1/e2e/welcomes (Vertrag Abschnitt 2); room_id steht nur in Letzterer drin, roomView trägt sie
// nur ein, wenn vorhanden (bei GET …/mls/welcomes kennt der Client den Raum schon aus dem Pfad).
func welcomesJSON(ws []rooms.MLSWelcome) []map[string]any {
	out := make([]map[string]any, 0, len(ws))
	for _, w := range ws {
		m := map[string]any{"epoch": w.Epoch, "welcome": encodeB64(w.Welcome)}
		if w.RoomID != "" {
			m["room_id"] = w.RoomID
		}
		out = append(out, m)
	}
	return out
}
