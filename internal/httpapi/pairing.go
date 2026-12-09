// Kopplung eines zweiten (oder weiteren) Geräts per Code und Konto-Reset (M2 Scheibe 6, Vertrag
// docs/entwicklung/m2-s6-vertrag.md, Abschnitte 2b–2f, 7).
package httpapi

import (
	"net/http"
	"time"

	"openspeakeasy/internal/e2e"
)

func (s *Server) routesPairing() []Route {
	return []Route{
		{
			Method: "POST", Path: "/api/v1/e2e/pairing", Auth: "Sitzung mit Gerät der Sitzung", Since: "M2",
			Summary: "Stellt eine Kopplungsanfrage (auf N, Vertrag Abschnitt 2b): `pairing_key` ist Ns X25519-Schlüssel für die Versiegelung (Abschnitt 3). Das Gerät der Sitzung darf noch in KEINER Geräteliste stehen. Antwort: `pairing_id` (für das Abholen nach 2e) und ein 6-stelliger Kopplungscode, 10 Minuten gültig, höchstens 3 offene Anfragen je Konto (ältere verfallen).",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				dev, err := s.e2e.RequireDeviceForSession(r.Context(), sessionFrom(r).ID)
				if err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				var in struct {
					DeviceID   string `json:"device_id"`
					PairingKey string `json:"pairing_key"`
				}
				if !decode(w, r, &in) {
					return
				}
				deviceID, ok := decodeB64(in.DeviceID)
				if !ok || !equalBytes(deviceID, dev.DeviceID) {
					writeErr(w, http.StatusForbidden, "not_your_device", "Das ist nicht dein Gerät oder nicht das Gerät dieser Sitzung.")
					return
				}
				pairingKey, ok := decodeB64(in.PairingKey)
				if !ok {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "pairing_key ist kein gültiges base64url.", Field: "pairing_key"}})
					return
				}
				pairingID, code, expiresAt, err := s.e2e.CreatePairing(r.Context(), userFrom(r).ID, deviceID, pairingKey)
				if err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				writeJSON(w, http.StatusCreated, map[string]any{"pairing_id": encodeB64(pairingID), "code": formatPairingCode(code), "expires_at": expiresAt.UTC().Format(time.RFC3339)})
			}),
		},
		{
			Method: "POST", Path: "/api/v1/e2e/pairing/lookup", Auth: "Sitzung mit Gerät der Sitzung", Since: "M2",
			Summary: "Schlägt einen Kopplungscode nach (auf A, Vertrag Abschnitt 2c): nur innerhalb des EIGENEN Kontos. Fremdes Konto oder falscher Code: `404 pairing_not_found`. Rateschutz: höchstens 5 Fehlversuche je Konto in 10 Minuten, danach `429 rate_limited`.",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				if _, err := s.e2e.RequireDeviceForSession(r.Context(), sessionFrom(r).ID); err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				u := userFrom(r)
				if rateLimitedHTTP(w, s.rates.pairingLookup, u.ID) {
					return
				}
				var in struct {
					Code string `json:"code"`
				}
				if !decode(w, r, &in) {
					return
				}
				p, err := s.e2e.LookupPairing(r.Context(), u.ID, in.Code)
				if err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{
					"pairing_id": encodeB64(p.PairingID), "device_id": encodeB64(p.DeviceID), "device_key": encodeB64(p.DeviceKey),
					"display_name": p.DisplayName, "pairing_key": encodeB64(p.PairingKey), "created_at": p.CreatedAt.UTC().Format(time.RFC3339),
				})
			}),
		},
		{
			Method: "POST", Path: "/api/v1/e2e/pairing/{pairing_id}/complete", Auth: "Sitzung mit registriertem Gerät", Since: "M2",
			Summary: "Schließt eine Kopplung ab (auf A, Vertrag Abschnitt 2d): In EINER Transaktion die neue Geräteliste schreiben (muss N, das koppelnde Gerät, enthalten) und `sealed_account_key` an der Anfrage ablegen. Danach `e2e.device_list_changed` an alle Sitzungen und `e2e.pairing_completed {pairing_id}` an Ns Sitzung. Abgelaufen/schon erledigt: `409 pairing_closed`.",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				if _, err := s.e2e.RequireDeviceForSession(r.Context(), sessionFrom(r).ID); err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				pairingID, ok := decodeB64(r.PathValue("pairing_id"))
				if !ok {
					writeErr(w, http.StatusNotFound, "pairing_not_found", "Kopplungsanfrage nicht gefunden.")
					return
				}
				var in struct {
					DeviceList struct {
						Version   int64  `json:"version"`
						List      string `json:"list"`
						Signature string `json:"signature"`
					} `json:"device_list"`
					SealedAccountKey string `json:"sealed_account_key"`
				}
				if !decode(w, r, &in) {
					return
				}
				list, ok := decodeB64(in.DeviceList.List)
				if !ok {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "device_list.list ist kein gültiges base64url.", Field: "device_list.list"}})
					return
				}
				sig, ok := decodeB64(in.DeviceList.Signature)
				if !ok {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "device_list.signature ist kein gültiges base64url.", Field: "device_list.signature"}})
					return
				}
				sealed, ok := decodeB64(in.SealedAccountKey)
				if !ok {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "sealed_account_key ist kein gültiges base64url.", Field: "sealed_account_key"}})
					return
				}
				u := userFrom(r)
				nDeviceID, err := s.e2e.CompletePairing(r.Context(), u.ID, s.e2eUserID(u.Username), pairingID, e2e.CompletePairingInput{
					DeviceList:       e2e.PutDeviceListInput{Version: in.DeviceList.Version, List: list, Signature: sig},
					SealedAccountKey: sealed,
				})
				if err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				w.WriteHeader(http.StatusOK)

				s.sendDeviceListChanged(s.e2eUserID(u.Username), in.DeviceList.Version)
				s.sendPairingCompleted(r.Context(), nDeviceID, r.PathValue("pairing_id"))
			}),
		},
		{
			Method: "GET", Path: "/api/v1/e2e/pairing/{pairing_id}", Auth: "Sitzung, Gerät der Anfrage", Since: "M2",
			Summary: "Holt den Kontoschlüssel ab (auf N, Vertrag Abschnitt 2e): `status` ist `pending`, `completed` oder `expired`; `sealed_account_key` nur bei `completed`, danach beim ERSTEN Abruf gelöscht (einmalige Zustellung). Nur durch Ns eigene Sitzung (Gerät der Sitzung muss das Gerät der Anfrage sein).",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				dev, err := s.e2e.RequireDeviceForSession(r.Context(), sessionFrom(r).ID)
				if err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				pairingID, ok := decodeB64(r.PathValue("pairing_id"))
				if !ok {
					writeErr(w, http.StatusNotFound, "pairing_not_found", "Kopplungsanfrage nicht gefunden.")
					return
				}
				p, err := s.e2e.FetchPairing(r.Context(), dev.DeviceID, pairingID)
				if err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				resp := map[string]any{"status": p.Status}
				if p.Status == "completed" && p.Sealed != nil {
					resp["sealed_account_key"] = encodeB64(p.Sealed)
				}
				writeJSON(w, http.StatusOK, resp)
			}),
		},
		{
			Method: "DELETE", Path: "/api/v1/e2e/devices/{device_id}", Auth: "Sitzung mit registriertem Gerät (muss den Kontoschlüssel haben)", Since: "M2",
			Summary: "Entfernt (widerruft) ein Gerät des eigenen Kontos, auch das eigene (Vertrag Abschnitt 2f: Abmelden mit „Gerät vergessen“). In EINER Transaktion: `revoked_at` setzen, Sitzungsbindung lösen, offene KeyPackages löschen, neue Geräteliste (ohne das Gerät) schreiben. Danach `e2e.device_list_changed` an alle Sitzungen.",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				if _, err := s.e2e.RequireDeviceForSession(r.Context(), sessionFrom(r).ID); err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				targetDeviceID, ok := decodeB64(r.PathValue("device_id"))
				if !ok || len(targetDeviceID) != e2e.DeviceIDLen {
					writeErr(w, http.StatusNotFound, "device_not_found", "Dieses Gerät gibt es nicht, gehört nicht zu diesem Konto oder ist widerrufen.")
					return
				}
				var in struct {
					DeviceList struct {
						Version   int64  `json:"version"`
						List      string `json:"list"`
						Signature string `json:"signature"`
					} `json:"device_list"`
				}
				if !decode(w, r, &in) {
					return
				}
				list, ok := decodeB64(in.DeviceList.List)
				if !ok {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "device_list.list ist kein gültiges base64url.", Field: "device_list.list"}})
					return
				}
				sig, ok := decodeB64(in.DeviceList.Signature)
				if !ok {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "device_list.signature ist kein gültiges base64url.", Field: "device_list.signature"}})
					return
				}
				u := userFrom(r)
				err := s.e2e.RevokeDevice(r.Context(), u.ID, s.e2eUserID(u.Username), targetDeviceID, e2e.RevokeDeviceInput{
					DeviceList: e2e.PutDeviceListInput{Version: in.DeviceList.Version, List: list, Signature: sig},
				})
				if err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				w.WriteHeader(http.StatusOK)
				s.sendDeviceListChanged(s.e2eUserID(u.Username), in.DeviceList.Version)
			}),
		},
		{
			Method: "POST", Path: "/api/v1/e2e/account/reset", Auth: "Sitzung, Passwort-Bestätigung", Since: "M2",
			Summary: "Setzt das Konto zurück, wenn kein gekoppeltes Gerät mehr erreichbar ist (Vertrag Abschnitt 7): widerruft ALLE Geräte, löscht Kontoschlüssel und Geräteliste. Das aktuelle Gerät startet danach wie ein erstes Gerät (neuer Kontoschlüssel). Verlangt `{\"password\":\"…\"}` zur Bestätigung.",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				var in struct {
					Password string `json:"password"`
				}
				if !decode(w, r, &in) {
					return
				}
				u := userFrom(r)
				if err := s.accounts.VerifyPassword(r.Context(), u.ID, in.Password); err != nil {
					s.handleServiceErr(w, r, err)
					return
				}
				if err := s.e2e.ResetAccount(r.Context(), u.ID); err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}),
		},
	}
}

// equalBytes vergleicht zwei Byte-Scheiben (kleine lokale Hilfe, keine neue Abhängigkeit für einen
// Vergleich).
func equalBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// formatPairingCode fügt die Lücke "483 921" ein (Vertrag-Beispiel), rein kosmetisch — der Server
// speichert/vergleicht ohnehin ohne Leerzeichen (e2e.normalizePairingCode).
func formatPairingCode(code string) string {
	if len(code) != 6 {
		return code
	}
	return code[:3] + " " + code[3:]
}
