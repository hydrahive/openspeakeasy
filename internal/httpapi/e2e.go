// Ende-zu-Ende-Verschlüsselung (M2 Scheibe 1, Vertrag docs/entwicklung/m2-s1-vertrag.md, ADR 0016).
//
// Teil A: Geräte registrieren (1), Geräteliste lesen (4) und schreiben (5). KeyPackages (2, 3) und
// die WebSocket-Ereignisse kommen in Teil B.
package httpapi

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"

	"openspeakeasy/internal/e2e"
)

// e2eUnavailable antwortet mit 501, wenn der Dienst nicht verdrahtet ist (nur Dokumentationserzeugung
// und Tests ohne E2E-Abhängigkeit; im echten Betrieb ist e2e immer gesetzt).
func (s *Server) e2eUnavailable(w http.ResponseWriter) bool {
	if s.e2e != nil {
		return false
	}
	writeErr(w, http.StatusNotImplemented, "unavailable", "Ende-zu-Ende-Verschlüsselung ist auf diesem Server nicht verfügbar.")
	return true
}

// decodeB64 dekodiert ein Binärfeld aus JSON: base64url ohne Auffüllung (RFC 4648 §5), wie im
// Vertrag für alle Binärfelder festgelegt. Ein leerer String liefert nil, kein Fehler (das Feld fehlt
// einfach; der Aufrufer prüft die Länge).
func decodeB64(s string) ([]byte, bool) {
	if s == "" {
		return nil, true
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, false
	}
	return b, true
}

func encodeB64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// e2eUserID baut die Kontokennung "@name:server" wie überall im Server.
func (s *Server) e2eUserID(username string) string { return "@" + username + ":" + s.cfg.ServerName }

// e2eHandleErr übersetzt Fehler von internal/e2e in Antworten laut Vertrag.
func (s *Server) e2eHandleErr(w http.ResponseWriter, r *http.Request, err error) {
	var ie e2e.ErrInput
	var vc e2e.ErrVersionConflictWith
	switch {
	case errors.As(err, &ie):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: ie.Msg, Field: ie.Field}})
	case errors.As(err, &vc):
		writeJSON(w, http.StatusConflict, map[string]any{"error": apiError{Code: "version_conflict", Message: vc.Error()}, "version": vc.Current})
	case errors.Is(err, e2e.ErrDeviceExists):
		writeErr(w, http.StatusConflict, "device_exists", "Dieses Gerät gibt es schon.")
	case errors.Is(err, e2e.ErrAccountKeyMismatch):
		writeErr(w, http.StatusConflict, "account_key_mismatch", "account_key weicht vom gespeicherten Kontoschlüssel ab.")
	case errors.Is(err, e2e.ErrSessionHasDevice):
		writeErr(w, http.StatusConflict, "session_has_device", "Diese Sitzung hat schon ein anderes Gerät.")
	case errors.Is(err, e2e.ErrTooManyDevices):
		writeErr(w, http.StatusConflict, "too_many_devices", "Dieses Konto hat schon 20 aktive Geräte.")
	case errors.Is(err, e2e.ErrUserNotFound):
		writeErr(w, http.StatusNotFound, "user_not_found", "Dieses Konto gibt es nicht.")
	case errors.Is(err, e2e.ErrNoDeviceList):
		writeErr(w, http.StatusNotFound, "no_device_list", "Für dieses Konto gibt es noch keine Geräteliste.")
	case errors.Is(err, e2e.ErrBadSignature):
		writeErr(w, http.StatusBadRequest, "bad_signature", "Die Signatur der Geräteliste ist ungültig.")
	case errors.Is(err, e2e.ErrUnknownDevice):
		writeErr(w, http.StatusBadRequest, "unknown_device", "Die Liste enthält ein Gerät, das für dieses Konto nicht registriert oder widerrufen ist.")
	case errors.Is(err, e2e.ErrUserMismatch):
		writeErr(w, http.StatusBadRequest, "user_mismatch", "user_id in den Bytes ist nicht das Konto der Sitzung.")
	case errors.Is(err, e2e.ErrDeviceRequired):
		writeErr(w, http.StatusForbidden, "device_required", "Diese Sitzung hat kein registriertes Gerät.")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable", "Der Server ist gerade ausgelastet. Bitte versuche es gleich noch einmal.")
	default:
		s.log.Error("E2E-Anfrage fehlgeschlagen", "pfad", r.URL.Path, "fehler", err)
		writeErr(w, http.StatusInternalServerError, "internal", "Das hat nicht geklappt. Der Fehler wurde protokolliert.")
	}
}

func (s *Server) routesE2E() []Route {
	return []Route{
		{
			Method: "POST", Path: "/api/v1/e2e/devices", Auth: "Sitzung", Since: "M2",
			Summary: "Registriert ein Gerät (Ed25519-Signaturschlüssel) für das Konto der Sitzung und bindet die Sitzung an dieses Gerät. Beim allerersten Gerät eines Kontos kann `account_key` mitgegeben werden; ist schon einer gesetzt, muss er gleich sein (Wechsel geht in dieser Scheibe nicht). Höchstens 20 aktive Geräte je Konto (ADR 0016, Vertrag M2 S1).",
			handler: s.auth(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				var in struct {
					DeviceID    string `json:"device_id"`
					DeviceKey   string `json:"device_key"`
					DisplayName string `json:"display_name"`
					AccountKey  string `json:"account_key,omitempty"`
				}
				if !decode(w, r, &in) {
					return
				}
				deviceID, ok := decodeB64(in.DeviceID)
				if !ok {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "device_id ist kein gültiges base64url.", Field: "device_id"}})
					return
				}
				deviceKey, ok := decodeB64(in.DeviceKey)
				if !ok {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "device_key ist kein gültiges base64url.", Field: "device_key"}})
					return
				}
				var accountKey []byte
				if in.AccountKey != "" {
					accountKey, ok = decodeB64(in.AccountKey)
					if !ok {
						writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "account_key ist kein gültiges base64url.", Field: "account_key"}})
						return
					}
				}
				u := userFrom(r)
				createdAt, err := s.e2e.RegisterDevice(r.Context(), u.ID, sessionFrom(r).ID, e2e.RegisterDeviceInput{
					DeviceID: deviceID, DeviceKey: deviceKey, DisplayName: in.DisplayName, AccountKey: accountKey,
				})
				if err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				writeJSON(w, http.StatusCreated, map[string]any{"device_id": in.DeviceID, "created_at": createdAt.UTC().Format(time.RFC3339)})
			}),
		},
		{
			Method: "GET", Path: "/api/v1/e2e/users/{user_id}/devices", Auth: "Sitzung", Since: "M2",
			Summary: "Liest die signierte Geräteliste eines Kontos (öffentlich für jede Sitzung dieses Servers, Plan 6.2). Die Bytes (`list`) kommen wörtlich wie geschrieben zurück; der Client prüft die Signatur über genau diese Bytes (ADR 0016, Vertrag M2 S1).",
			handler: s.auth(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				username, ok := e2eUsernameFromPath(r.PathValue("user_id"), s.cfg.ServerName)
				if !ok {
					writeErr(w, http.StatusNotFound, "user_not_found", "Dieses Konto gibt es nicht.")
					return
				}
				target, err := s.accounts.UserByUsername(r.Context(), username)
				if err != nil {
					writeErr(w, http.StatusNotFound, "user_not_found", "Dieses Konto gibt es nicht.")
					return
				}
				rec, err := s.e2e.GetDeviceList(r.Context(), target.ID, r.PathValue("user_id"))
				if err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{
					"user_id": rec.UserID, "account_key": encodeB64(rec.AccountKey), "version": rec.Version,
					"list": string(rec.List), "signature": encodeB64(rec.Signature), "updated_at": rec.UpdatedAt.UTC().Format(time.RFC3339),
				})
			}),
		},
		{
			Method: "PUT", Path: "/api/v1/e2e/users/me/devices", Auth: "Sitzung mit registriertem Gerät", Since: "M2",
			Summary: "Schreibt eine neue, vom Kontoschlüssel signierte Geräteliste (version muss genau gespeicherte + 1 sein, erste Liste: 1). Jedes Gerät in der Liste muss für dieses Konto registriert und nicht widerrufen sein. Nach Erfolg: Ereignis `e2e.device_list_changed` (folgt in Teil B). ADR 0016, Vertrag M2 S1.",
			handler: s.auth(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				_, ok, err := s.e2e.DeviceForSession(r.Context(), sessionFrom(r).ID)
				if err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				if !ok {
					writeErr(w, http.StatusForbidden, "device_required", "Diese Sitzung hat kein registriertes Gerät.")
					return
				}
				var in struct {
					Version   int64  `json:"version"`
					List      string `json:"list"`
					Signature string `json:"signature"`
				}
				if !decode(w, r, &in) {
					return
				}
				list, ok := decodeB64(in.List)
				if !ok {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "list ist kein gültiges base64url.", Field: "list"}})
					return
				}
				sig, ok := decodeB64(in.Signature)
				if !ok {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "signature ist kein gültiges base64url.", Field: "signature"}})
					return
				}
				u := userFrom(r)
				version, err := s.e2e.PutDeviceList(r.Context(), u.ID, s.e2eUserID(u.Username), e2e.PutDeviceListInput{
					Version: in.Version, List: list, Signature: sig,
				})
				if err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"version": version})
			}),
		},
	}
}

// e2eUsernameFromPath liest den Benutzernamen aus einer Kontokennung "@name:server" im Pfad.
// Passt der Servername nicht oder ist die Form falsch, ok=false (404 user_not_found, verrät nicht,
// ob der Name an sich existiert).
func e2eUsernameFromPath(userID, server string) (string, bool) {
	if !strings.HasPrefix(userID, "@") {
		return "", false
	}
	rest := userID[1:]
	name, srv, found := strings.Cut(rest, ":")
	if !found || name == "" || srv != server {
		return "", false
	}
	return name, true
}
