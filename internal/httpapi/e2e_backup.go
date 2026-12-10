// Verlaufssicherung (M2 Scheibe 5, Vertrag docs/entwicklung/m2-s5-vertrag.md, Abschnitt 5). Diese
// Datei prüft room.read über s.rooms.Get VOR jedem Aufruf von s.e2e (internal/e2e kennt
// internal/rooms bewusst nicht, siehe Paketkommentar dort) und übersetzt e2e-Fehler in die
// Antwortform.
package httpapi

import (
	"errors"
	"net/http"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/e2e"
	"openspeakeasy/internal/rooms"
)

// e2eBackupRecordBodyLimit ist das Anfragelimit für einen einzelnen Sicherungsdatensatz (Vertrag
// Abschnitt 5a: Ciphertext höchstens 32 KiB roh; base64url macht daraus rund 4/3 so viele Zeichen,
// plus etwas Luft für die restliche JSON-Hülle und die beiden Kennungen).
const e2eBackupRecordBodyLimit = e2e.MaxBackupCiphertextBytes*4/3 + 4<<10

// e2eBackupHandleErr übersetzt Fehler von internal/e2e (Backup-Teil) in Antworten laut Vertrag.
func (s *Server) e2eBackupHandleErr(w http.ResponseWriter, r *http.Request, err error) {
	var ie e2e.ErrInput
	switch {
	case errors.As(err, &ie):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: ie.Msg, Field: ie.Field}})
	case errors.Is(err, e2e.ErrBackupRecordNotFound):
		writeErr(w, http.StatusNotFound, "not_found", "Diese Nachricht gibt es in diesem Raum nicht.")
	case errors.Is(err, e2e.ErrBackupTargetDeleted):
		writeErr(w, http.StatusConflict, "target_deleted", "Diese Nachricht wurde gelöscht.")
	case errors.Is(err, e2e.ErrBackupWrapNotFound):
		writeErr(w, http.StatusNotFound, "not_found", "Keine Einpackung dieser Art.")
	case errors.Is(err, e2e.ErrBackupWrapExists):
		writeErr(w, http.StatusConflict, "wrap_exists", "Für dieses Konto gibt es schon eine Einpackung.")
	case errors.Is(err, e2e.ErrBackupWrapProtected):
		writeErr(w, http.StatusConflict, "wrap_protected", "Die password-Einpackung lässt sich nicht löschen.")
	default:
		s.handleServiceErr(w, r, err)
	}
}

func (s *Server) routesE2EBackup() []Route {
	return []Route{
		{
			Method: "POST", Path: "/api/v1/e2e/backup/records", Auth: "Sitzung, Leserecht im Raum", Since: "M2",
			Summary: "Legt einen Sicherungsdatensatz an oder ersetzt ihn (M2 S5, Vertrag Abschnitt 5a): `{event_id, room_id, ciphertext}` (ciphertext base64url, `iv ‖ Chiffrat`, höchstens 32 KiB). `event_id` muss zu einer `chat.message.v1` in diesem Raum gehören, die der Handelnde lesen darf; sonst `403 forbidden`/`404 not_found`. Ist die Nachricht gelöscht: `409 target_deleted`. Zweiter Aufruf mit derselben `event_id` ersetzt den Datensatz (`200` statt `201`).",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				var in struct {
					EventID    string `json:"event_id"`
					RoomID     string `json:"room_id"`
					Ciphertext string `json:"ciphertext"`
				}
				// 32 KiB Ciphertext werden als base64url (4/3) plus etwas JSON-Hülle größer als das
				// generische decode()-Limit von 16 KiB (Vertrag Abschnitt 5a).
				if !decodeWithLimit(w, r, &in, e2eBackupRecordBodyLimit) {
					return
				}
				if rateLimitedHTTP(w, s.rates.messages, actorFrom(r).UserID) {
					return
				}
				ct, ok := decodeB64(in.Ciphertext)
				if !ok {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "ciphertext lässt sich nicht als base64url lesen.", Field: "ciphertext"}})
					return
				}
				if _, err := s.rooms.Get(r.Context(), actorFrom(r), in.RoomID); err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				replaced, err := s.e2e.PutBackupRecord(r.Context(), userFrom(r).ID, in.RoomID, in.EventID, ct)
				if err != nil {
					s.e2eBackupHandleErr(w, r, err)
					return
				}
				status := http.StatusCreated
				if replaced {
					status = http.StatusOK
				}
				writeJSON(w, status, map[string]any{"event_id": in.EventID})
			}),
		},
		{
			Method: "POST", Path: "/api/v1/e2e/backup/records/batch", Auth: "Sitzung, Leserecht im Raum je Eintrag", Since: "M2",
			Summary: "Legt bis zu 200 Sicherungsdatensätze auf einmal an (M2 S5, Vertrag Abschnitt 5b, für das Nachladen nach einem Update): `{records: [{event_id, room_id, ciphertext}, …]}`. Ein ungültiger Eintrag lässt die anderen nicht scheitern; Antwort `{created, replaced, errors: [{event_id, code}]}`. Jeder Eintrag braucht Leserecht im jeweiligen Raum, sonst zählt er als Fehler mit `code: \"forbidden\"`/`\"not_found\"`.",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				var in struct {
					Records []struct {
						EventID    string `json:"event_id"`
						RoomID     string `json:"room_id"`
						Ciphertext string `json:"ciphertext"`
					} `json:"records"`
				}
				// Bis zu 200 Einträge je höchstens 32 KiB roh (Vertrag Abschnitt 5b): deutlich über dem
				// generischen 16-KiB-Limit.
				if !decodeWithLimit(w, r, &in, e2eBackupRecordBodyLimit*int64(e2e.MaxBackupBatchRecords)) {
					return
				}
				if rateLimitedHTTP(w, s.rates.messages, actorFrom(r).UserID) {
					return
				}
				if len(in.Records) > e2e.MaxBackupBatchRecords {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "höchstens 200 Datensätze je Anfrage.", Field: "records"}})
					return
				}
				a := actorFrom(r)
				batch := make([]e2e.BatchRecordInput, 0, len(in.Records))
				var preErrs []map[string]any
				checkedRooms := map[string]bool{}
				for _, rec := range in.Records {
					ct, ok := decodeB64(rec.Ciphertext)
					if !ok {
						preErrs = append(preErrs, map[string]any{"event_id": rec.EventID, "code": "invalid_input"})
						continue
					}
					if !checkedRooms[rec.RoomID] {
						if _, err := s.rooms.Get(r.Context(), a, rec.RoomID); err != nil {
							preErrs = append(preErrs, map[string]any{"event_id": rec.EventID, "code": roomErrCode(err)})
							continue
						}
						checkedRooms[rec.RoomID] = true
					}
					batch = append(batch, e2e.BatchRecordInput{EventID: rec.EventID, RoomID: rec.RoomID, Ciphertext: ct})
				}
				created, replaced, errs, err := s.e2e.PutBackupRecordsBatch(r.Context(), a.UserID, batch)
				if err != nil {
					s.e2eBackupHandleErr(w, r, err)
					return
				}
				outErrs := preErrs
				for _, e := range errs {
					outErrs = append(outErrs, map[string]any{"event_id": e.EventID, "code": e.Code})
				}
				writeJSON(w, http.StatusOK, map[string]any{"created": created, "replaced": replaced, "errors": outErrs})
			}),
		},
		{
			Method: "DELETE", Path: "/api/v1/e2e/backup/records/{event_id}", Auth: "Sitzung", Since: "M2",
			Summary: "Löscht den eigenen Sicherungsdatensatz (M2 S5, Vertrag Abschnitt 5c). Idempotent (`204` auch ohne vorhandenen Datensatz); löscht nur Datensätze des eigenen Kontos.",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				if err := s.e2e.DeleteBackupRecord(r.Context(), userFrom(r).ID, r.PathValue("event_id")); err != nil {
					s.e2eBackupHandleErr(w, r, err)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}),
		},
		{
			Method: "GET", Path: "/api/v1/e2e/backup/records", Auth: "Sitzung, Leserecht im Raum", Since: "M2",
			Summary: "Liest die eigene Sicherung eines Raums (M2 S5, Vertrag Abschnitt 5d): `room_id` Pflicht, `before_seq` optional (Vorgabe: alles), `limit` 1–200 (Vorgabe 100). Liefert nur Metadaten und Chiffrat (`{records: [{event_id, room_id, seq, ciphertext}], has_more}`, `seq` des Ereignisses zum Weiterblättern über `before_seq`), älteste zuerst; `has_more` wie beim normalen Nachladen des Verlaufs.",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				roomID := r.URL.Query().Get("room_id")
				if roomID == "" {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_query", Message: "room_id ist Pflicht.", Field: "room_id"}})
					return
				}
				limit, ok1 := queryInt(r, "limit", 100)
				beforeSeq, ok2 := queryInt(r, "before_seq", 0)
				if !ok1 || !ok2 || limit > 200 {
					writeErr(w, http.StatusBadRequest, "invalid_query", "before_seq und limit müssen ganze Zahlen sein (limit höchstens 200).")
					return
				}
				if _, err := s.rooms.Get(r.Context(), actorFrom(r), roomID); err != nil {
					s.handleRoomErr(w, r, err)
					return
				}
				records, hasMore, err := s.e2e.ListBackupRecords(r.Context(), userFrom(r).ID, roomID, beforeSeq, int(limit))
				if err != nil {
					s.e2eBackupHandleErr(w, r, err)
					return
				}
				out := make([]map[string]any, 0, len(records))
				for _, rec := range records {
					out = append(out, map[string]any{"event_id": rec.EventID, "room_id": rec.RoomID, "seq": rec.Seq, "ciphertext": encodeB64(rec.Ciphertext)})
				}
				writeJSON(w, http.StatusOK, map[string]any{"records": out, "has_more": hasMore})
			}),
		},
		{
			Method: "GET", Path: "/api/v1/e2e/backup/wrap", Auth: "Sitzung", Since: "M2",
			Summary: "Liefert die Einpackung des Sicherungsschlüssels (M2 S5, Vertrag Abschnitt 5e): `kind=password|recovery`. `404 not_found` ohne Einpackung dieser Art; `410 wrap_stale` (nur `kind=password`), wenn sie seit dem letzten Admin-Passwort-Reset veraltet ist — die Antwort enthält trotzdem `salt`, `wrapped` und `kdf_*`.",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				kind := r.URL.Query().Get("kind")
				if kind != "password" && kind != "recovery" {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_query", Message: `kind muss "password" oder "recovery" sein.`, Field: "kind"}})
					return
				}
				wrap, err := s.e2e.GetBackupWrap(r.Context(), userFrom(r).ID, kind)
				if err != nil && !errors.Is(err, e2e.ErrBackupWrapStale) {
					s.e2eBackupHandleErr(w, r, err)
					return
				}
				body := map[string]any{"wrapped": encodeB64(wrap.Wrapped), "updated_at": nil}
				if kind == "password" {
					body["salt"] = encodeB64(wrap.Salt)
					body["kdf_m"] = wrap.KDFMemory
					body["kdf_t"] = wrap.KDFTime
					body["kdf_p"] = wrap.KDFParts
				}
				if errors.Is(err, e2e.ErrBackupWrapStale) {
					writeJSON(w, http.StatusGone, map[string]any{"error": apiError{Code: "wrap_stale", Message: "Diese Einpackung ist seit dem letzten Admin-Passwort-Reset veraltet."}, "wrap": body})
					return
				}
				writeJSON(w, http.StatusOK, body)
			}),
		},
		{
			Method: "PUT", Path: "/api/v1/e2e/backup/wrap", Auth: "Sitzung, frisches Passwort", Since: "M2",
			Summary: "Schreibt die Einpackung des Sicherungsschlüssels (M2 S5, Vertrag Abschnitt 5f): `{kind, salt, wrapped, kdf_m, kdf_t, kdf_p, create_only, current_password}`. `kind=password` verlangt `salt` (16 Byte) und KDF-Parameter mindestens `m=19456, t=2, p=1` (sonst `400 invalid_input`); `kind=recovery` darf kein `salt` haben. `create_only: true` legt nur an, wenn das Konto noch gar keine Einpackung hat, sonst `409 wrap_exists`. `current_password` ist Pflicht (Sicherheitsreview 2026-12-10, B3): ein Sitzungs-Token allein reicht nicht, um den Wiederherstellungsweg zu ändern — fehlt es, `400 invalid_input`; ist es falsch, `403 password_mismatch` (dieselbe Drosselung wie `POST /api/v1/password`).",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				var in struct {
					Kind            string `json:"kind"`
					Salt            string `json:"salt,omitempty"`
					Wrapped         string `json:"wrapped"`
					KDFM            int32  `json:"kdf_m,omitempty"`
					KDFT            int32  `json:"kdf_t,omitempty"`
					KDFP            int32  `json:"kdf_p,omitempty"`
					CreateOnly      bool   `json:"create_only,omitempty"`
					CurrentPassword string `json:"current_password"`
				}
				if !decode(w, r, &in) {
					return
				}
				if in.CurrentPassword == "" {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "current_password ist Pflicht.", Field: "current_password"}})
					return
				}
				salt, ok1 := decodeB64(in.Salt)
				wrapped, ok2 := decodeB64(in.Wrapped)
				if !ok1 || !ok2 {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "salt/wrapped lassen sich nicht als base64url lesen.", Field: "wrapped"}})
					return
				}
				if !s.requireFreshPassword(w, r, in.CurrentPassword) {
					return
				}
				err := s.e2e.PutBackupWrap(r.Context(), userFrom(r).ID, e2e.PutBackupWrapInput{
					Kind: in.Kind, Salt: salt, Wrapped: wrapped, KDFMemory: in.KDFM, KDFTime: in.KDFT, KDFParts: in.KDFP, CreateOnly: in.CreateOnly,
				})
				if err != nil {
					s.e2eBackupHandleErr(w, r, err)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}),
		},
		{
			Method: "DELETE", Path: "/api/v1/e2e/backup/wrap", Auth: "Sitzung, frisches Passwort", Since: "M2",
			Summary: "Löscht die Wiederherstellungsschlüssel-Einpackung (M2 S5, Vertrag Abschnitt 5g): nur `kind=recovery`; `kind=password` liefert `409 wrap_protected`. `204` idempotent. `current_password` im Rumpf ist Pflicht (Sicherheitsreview 2026-12-10, B3), dieselbe Prüfung wie beim Schreiben (5f); fehlt es, `400 invalid_input`; ist es falsch, `403 password_mismatch`.",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				var in struct {
					CurrentPassword string `json:"current_password"`
				}
				if !decode(w, r, &in) {
					return
				}
				if in.CurrentPassword == "" {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "current_password ist Pflicht.", Field: "current_password"}})
					return
				}
				if !s.requireFreshPassword(w, r, in.CurrentPassword) {
					return
				}
				kind := r.URL.Query().Get("kind")
				if err := s.e2e.DeleteBackupWrap(r.Context(), userFrom(r).ID, kind); err != nil {
					s.e2eBackupHandleErr(w, r, err)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}),
		},
	}
}

// requireFreshPassword prüft das aktuelle Passwort des Handelnden (Sicherheitsreview 2026-12-10,
// Befund B3: frische Bestätigung, bevor der Wiederherstellungsweg der Verlaufssicherung geändert
// oder gelöscht wird — ein erbeutetes Sitzungs-Cookie allein reicht dafür nicht). Schreibt bei
// falschem Passwort direkt die Antwort und liefert false; der Aufrufer bricht dann ab.
func (s *Server) requireFreshPassword(w http.ResponseWriter, r *http.Request, current string) bool {
	err := s.accounts.VerifyCurrentPassword(r.Context(), userFrom(r).ID, current)
	if err == nil {
		return true
	}
	var ie accounts.ErrInput
	if errors.As(err, &ie) && ie.Field == "current_password" {
		writeErr(w, http.StatusForbidden, "password_mismatch", "Das aktuelle Passwort ist falsch.")
		return false
	}
	s.handleServiceErr(w, r, err)
	return false
}

// roomErrCode liefert einen stabilen Code für einen rooms-Fehler (für die "errors"-Liste des
// Massen-Endpunkts 5b, die keinen HTTP-Status je Eintrag hat).
func roomErrCode(err error) string {
	var fb rooms.ErrForbidden
	if errors.As(err, &fb) {
		return "forbidden"
	}
	return "not_found"
}
