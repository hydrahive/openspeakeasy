// Ende-zu-Ende-Verschlüsselung (M2 Scheibe 1, Vertrag docs/entwicklung/m2-s1-vertrag.md, ADR 0016).
//
// Teil A: Geräte registrieren (1), Geräteliste lesen (4) und schreiben (5). KeyPackages (2, 3) und
// die WebSocket-Ereignisse kommen in Teil B.
package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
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
	var ikp e2e.ErrInvalidKeyPackage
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
	case errors.Is(err, e2e.ErrDeviceNotFound):
		writeErr(w, http.StatusNotFound, "device_not_found", "Dieses Gerät gibt es nicht, gehört nicht zu diesem Konto oder ist widerrufen.")
	case errors.Is(err, e2e.ErrDeviceAlreadyListed):
		writeErr(w, http.StatusConflict, "device_already_listed", "Dieses Gerät steht schon in einer Geräteliste.")
	case errors.Is(err, e2e.ErrTooManyPairings):
		writeErr(w, http.StatusConflict, "too_many_pairings", "Schon 3 offene Kopplungsanfragen für dieses Konto.")
	case errors.Is(err, e2e.ErrPairingNotFound):
		writeErr(w, http.StatusNotFound, "pairing_not_found", "Kopplungsanfrage nicht gefunden.")
	case errors.Is(err, e2e.ErrPairingClosed):
		writeErr(w, http.StatusConflict, "pairing_closed", "Diese Kopplungsanfrage ist abgelaufen oder schon erledigt.")
	case errors.As(err, &ikp):
		field := ""
		if ikp.Index >= 0 {
			field = strconv.Itoa(ikp.Index)
		} else {
			field = "last_resort"
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_key_package", Message: "Dieses KeyPackage lässt sich nicht als MLSMessage mit wire_format mls_key_package lesen.", Field: field}})
	case errors.Is(err, e2e.ErrNotYourDevice):
		writeErr(w, http.StatusForbidden, "not_your_device", "Das ist nicht dein Gerät oder nicht das Gerät dieser Sitzung.")
	case errors.Is(err, e2e.ErrWrongCiphersuite):
		writeErr(w, http.StatusBadRequest, "wrong_ciphersuite", "cipher_suite muss 0x0001 sein.")
	case errors.Is(err, e2e.ErrKeyMismatch):
		writeErr(w, http.StatusBadRequest, "key_mismatch", "signature_key ist nicht gleich device_key.")
	case errors.Is(err, e2e.ErrDuplicateKeyPackage):
		writeErr(w, http.StatusConflict, "duplicate_key_package", "Dieses KeyPackage (ref) gibt es schon.")
	case errors.Is(err, e2e.ErrTooManyKeyPackages):
		writeErr(w, http.StatusConflict, "too_many_key_packages", "Mehr als 100 nicht abgeholte Pakete für dieses Gerät.")
	case errors.Is(err, e2e.ErrSelfClaim):
		writeErr(w, http.StatusBadRequest, "self_claim", "Das eigene Konto kann nicht beansprucht werden.")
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
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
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
				createdAt, accountKeySet, err := s.e2e.RegisterDevice(r.Context(), u.ID, sessionFrom(r).ID, e2e.RegisterDeviceInput{
					DeviceID: deviceID, DeviceKey: deviceKey, DisplayName: in.DisplayName, AccountKey: accountKey,
				})
				if err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				writeJSON(w, http.StatusCreated, map[string]any{
					"device_id": in.DeviceID, "created_at": createdAt.UTC().Format(time.RFC3339), "account_key_set": accountKeySet,
				})
			}),
		},
		{
			Method: "GET", Path: "/api/v1/e2e/devices/{device_id}/session", Auth: "Sitzung", Since: "M2",
			Summary: "Liefert die aktuell gültige Challenge, um `device_id` per POST auf denselben Pfad an diese Sitzung zu binden (Nachtrag zu M2 S1: Geräte-Neu-Bindung nach erneutem Anmelden). Zustandslos (HMAC über ein Server-Geheimnis, Sitzung, Gerät und ein kurzes Zeitfenster) — nicht an ein bestimmtes Konto gebunden, verrät also für sich nichts über Eigentum.",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				deviceID, ok := decodeB64(r.PathValue("device_id"))
				if !ok || len(deviceID) != e2e.DeviceIDLen {
					writeErr(w, http.StatusNotFound, "device_not_found", "Dieses Gerät gibt es nicht, gehört nicht zu diesem Konto oder ist widerrufen.")
					return
				}
				challenge, err := s.e2e.BindChallenge(r.Context(), sessionFrom(r).ID, deviceID)
				if err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"challenge": encodeB64(challenge)})
			}),
		},
		{
			Method: "POST", Path: "/api/v1/e2e/devices/{device_id}/session", Auth: "Sitzung", Since: "M2",
			Summary: "Bindet ein bestehendes, nicht widerrufenes Gerät des EIGENEN Kontos an die aktuelle Sitzung um (Nachtrag zu M2 S1: Geräte-Neu-Bindung nach erneutem Anmelden, ohne Websitedaten zu löschen). Pflicht ist ein Besitznachweis: `signature` ist Ed25519 mit dem Geräteschlüssel über `\"openspeakeasy-device-bind-v1\\x00\" ‖ device_id ‖ challenge`, wobei `challenge` von GET auf denselben Pfad stammt (aktuelles oder voriges Zeitfenster, Sitzung und Gerät müssen übereinstimmen). Ist das Gerät an eine andere Sitzung gebunden: Umhängen. Bindet die aktuelle Sitzung schon GENAU dieses Gerät: 200, nichts zu tun (idempotent). Fehler: Gerät fremd/nicht gefunden/widerrufen → 404 `device_not_found`; falsche oder zu alte Signatur/Challenge → 400 `bad_signature`; die Sitzung hat schon ein ANDERES Gerät → 409 `session_has_device`.",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				deviceID, ok := decodeB64(r.PathValue("device_id"))
				if !ok || len(deviceID) != e2e.DeviceIDLen {
					writeErr(w, http.StatusNotFound, "device_not_found", "Dieses Gerät gibt es nicht, gehört nicht zu diesem Konto oder ist widerrufen.")
					return
				}
				var in struct {
					Challenge string `json:"challenge"`
					Signature string `json:"signature"`
				}
				if !decode(w, r, &in) {
					return
				}
				challenge, ok := decodeB64(in.Challenge)
				if !ok {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "challenge ist kein gültiges base64url.", Field: "challenge"}})
					return
				}
				sig, ok := decodeB64(in.Signature)
				if !ok {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "signature ist kein gültiges base64url.", Field: "signature"}})
					return
				}
				u := userFrom(r)
				if err := s.e2e.BindDeviceToSession(r.Context(), u.ID, sessionFrom(r).ID, deviceID, challenge, sig); err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"device_id": r.PathValue("device_id")})
			}),
		},
		{
			Method: "GET", Path: "/api/v1/e2e/users/{user_id}/devices", Auth: "Sitzung", Since: "M2",
			Summary: "Liest die signierte Geräteliste eines Kontos (öffentlich für jede Sitzung dieses Servers, Plan 6.2). Die Bytes (`list`) kommen wörtlich wie geschrieben zurück; der Client prüft die Signatur über genau diese Bytes (ADR 0016, Vertrag M2 S1).",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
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
			Summary: "Schreibt eine neue, vom Kontoschlüssel signierte Geräteliste (version muss genau gespeicherte + 1 sein, erste Liste: 1). Jedes Gerät in der Liste muss für dieses Konto registriert und nicht widerrufen sein. Nach Erfolg: Ereignis `e2e.device_list_changed` an alle Sitzungen des Servers (ADR 0016, Vertrag M2 S1).",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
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

				// Ereignis e2e.device_list_changed an alle Sitzungen (S1, Vertrag Punkt 5).
				s.sendDeviceListChanged(s.e2eUserID(u.Username), version)
			}),
		},
		{
			Method: "POST", Path: "/api/v1/e2e/devices/{device_id}/key-packages", Auth: "Sitzung, eigenes Gerät und Gerät der Sitzung", Since: "M2",
			Summary: "Lädt KeyPackages für ein Gerät hoch. Der Server prüft nur Form und Bindung (keine MLS-Logik): lesbar als `MLSMessage` mit `wire_format = mls_key_package`, `cipher_suite = 0x0001`, `signature_key` gleich `device_key`; berechnet `ref` (KeyPackageRef, RFC 9420 §5.2, SHA-256). Ein neues `last_resort` ersetzt das alte. Höchstens 100 nicht abgeholte Pakete je Gerät, je Paket höchstens 4 KiB (ADR 0016, Vertrag M2 S1).",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				targetDeviceID, ok := decodeB64(r.PathValue("device_id"))
				if !ok || len(targetDeviceID) != e2e.DeviceIDLen {
					writeErr(w, http.StatusForbidden, "not_your_device", "Das ist nicht dein Gerät oder nicht das Gerät dieser Sitzung.")
					return
				}
				sessionDev, err := s.e2e.RequireDeviceForSession(r.Context(), sessionFrom(r).ID)
				if err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				var in struct {
					KeyPackages []string `json:"key_packages"`
					LastResort  string   `json:"last_resort,omitempty"`
				}
				// Bis zu 100 KeyPackages je höchstens 4 KiB (Vertrag Punkt 2): base64url macht daraus
				// ~5.5 KiB, plus JSON-Hülle und last_resort — großzügig mit 640 KiB begrenzt.
				if !decodeWithLimit(w, r, &in, 640<<10) {
					return
				}
				kps := make([][]byte, 0, len(in.KeyPackages))
				for i, kp := range in.KeyPackages {
					b, ok := decodeB64(kp)
					if !ok {
						writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_key_package", Message: "Dieses KeyPackage lässt sich nicht als base64url lesen.", Field: strconv.Itoa(i)}})
						return
					}
					kps = append(kps, b)
				}
				var lastResort []byte
				if in.LastResort != "" {
					lastResort, ok = decodeB64(in.LastResort)
					if !ok {
						writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_key_package", Message: "last_resort lässt sich nicht als base64url lesen.", Field: "last_resort"}})
						return
					}
				}
				res, err := s.e2e.UploadKeyPackages(r.Context(), targetDeviceID, sessionDev.DeviceID, e2e.UploadKeyPackagesInput{
					KeyPackages: kps, LastResort: lastResort,
				})
				if err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"stored": res.Stored, "available": res.Available})
			}),
		},
		{
			Method: "POST", Path: "/api/v1/e2e/users/{user_id}/key-packages/claim", Auth: "Sitzung mit registriertem Gerät", Since: "M2",
			Summary: "Holt je Gerät eines anderen Kontos ein KeyPackage ab; optional `{\"device_ids\":[…]}`, dann nur diese Geräte (unbekannte/widerrufene in `missing`). Genau einmal (Transaktion je Gerät, `FOR UPDATE SKIP LOCKED`): das älteste nicht abgeholte normale Paket, bei leerem Vorrat das `last_resort`-Paket (bleibt liegen, RFC 9420 §16.8), fehlt auch das, steht das Gerät in `missing` (kein Fehler). Meldet `e2e.key_packages_low` an ein Gerät, sobald weniger als 10 normale Pakete übrig sind. Höchstens 30 Abrufe je Minute und Sitzung (ADR 0016, Vertrag M2 S1). Das EIGENE Konto ist nur MIT `device_ids` und ohne das Gerät der Sitzung erlaubt (M2 S6 Abschnitt 2g, für die anderen eigenen Geräte einer Gruppe); sonst weiterhin `400 self_claim`.",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if s.e2eUnavailable(w) {
					return
				}
				if rateLimitedHTTP(w, s.rates.e2eClaims, sessionFrom(r).ID) {
					return
				}
				sessionDev, err := s.e2e.RequireDeviceForSession(r.Context(), sessionFrom(r).ID)
				if err != nil {
					s.e2eHandleErr(w, r, err)
					return
				}
				username, ok := e2eUsernameFromPath(r.PathValue("user_id"), s.cfg.ServerName)
				if !ok {
					writeErr(w, http.StatusNotFound, "user_not_found", "Dieses Konto gibt es nicht.")
					return
				}
				var in struct {
					DeviceIDs []string `json:"device_ids,omitempty"`
				}
				if !decode(w, r, &in) {
					return
				}
				var onlyDeviceIDs [][]byte
				if in.DeviceIDs != nil {
					onlyDeviceIDs = make([][]byte, 0, len(in.DeviceIDs))
					for i, ds := range in.DeviceIDs {
						b, ok := decodeB64(ds)
						if !ok {
							writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "device_ids enthält kein gültiges base64url.", Field: "device_ids." + strconv.Itoa(i)}})
							return
						}
						onlyDeviceIDs = append(onlyDeviceIDs, b)
					}
				}
				u := userFrom(r)
				if username == u.Username {
					// Eigenes Konto: nur mit device_ids UND ohne das Gerät der aktuellen Sitzung darunter
					// (Vertrag 2g: "nötig, damit ein Gerät die anderen eigenen Geräte in eine Gruppe holen
					// kann" — das eigene Gerät selbst braucht sich nie sein KeyPackage abzuholen).
					if onlyDeviceIDs == nil {
						writeErr(w, http.StatusBadRequest, "self_claim", "Das eigene Konto kann nicht beansprucht werden.")
						return
					}
					for _, id := range onlyDeviceIDs {
						if bytes.Equal(id, sessionDev.DeviceID) {
							writeErr(w, http.StatusBadRequest, "self_claim", "Das eigene Konto kann nicht beansprucht werden.")
							return
						}
					}
				}
				target, err := s.accounts.UserByUsername(r.Context(), username)
				if err != nil {
					writeErr(w, http.StatusNotFound, "user_not_found", "Dieses Konto gibt es nicht.")
					return
				}
				res, err := s.e2e.ClaimKeyPackages(r.Context(), target.ID, onlyDeviceIDs)
				if err != nil {
					// Abweichend von Endpunkt 4 (lesen): hier ist "noch keine Geräteliste" ein 409, kein
					// 404 (Vertrag Punkt 3) — das Konto existiert ja, es ist nur noch nicht eingerichtet.
					if errors.Is(err, e2e.ErrNoDeviceList) {
						writeErr(w, http.StatusConflict, "no_device_list", "Für dieses Konto gibt es noch keine Geräteliste.")
						return
					}
					s.e2eHandleErr(w, r, err)
					return
				}
				kps := make([]map[string]any, 0, len(res.KeyPackages))
				for _, kp := range res.KeyPackages {
					kps = append(kps, map[string]any{
						"device_id": encodeB64(kp.DeviceID), "key_package": encodeB64(kp.KeyPackage), "last_resort": kp.LastResort,
					})
				}
				missing := make([]string, 0, len(res.Missing))
				for _, m := range res.Missing {
					missing = append(missing, encodeB64(m))
				}
				writeJSON(w, http.StatusOK, map[string]any{
					"device_list_version": res.DeviceListVersion, "key_packages": kps, "missing": missing,
				})

				// Nachfüllen (Vertrag Punkt 3): an die Sitzung(en) des betroffenen Geräts, nicht an den
				// Abholenden.
				for _, low := range res.NowLow {
					s.sendKeyPackagesLowForDevice(r.Context(), low.DeviceID)
				}
			}),
		},
	}
}

// sendKeyPackagesLowForDevice ermittelt die Sitzung, die an ein Gerät gebunden ist, und meldet ihr
// e2e.key_packages_low.
func (s *Server) sendKeyPackagesLowForDevice(ctx context.Context, deviceID []byte) {
	sessionID, ok, err := s.e2e.SessionIDForDevice(ctx, deviceID)
	if err != nil || !ok {
		return
	}
	s.sendKeyPackagesLow(sessionID, encodeB64(deviceID))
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
