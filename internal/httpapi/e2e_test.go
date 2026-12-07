package httpapi

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"testing"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/e2e"
)

// Teil A von M2 Scheibe 1: Geräte registrieren (Endpunkt 1), Geräteliste lesen (4) und schreiben (5).
// KeyPackages (2, 3) und WS-Ereignisse kommen in Teil B.

func randBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// newDeviceReq baut die Anfrage für Endpunkt 1 mit frischem Ed25519-Schlüsselpaar.
func newDeviceReq(t *testing.T, displayName string, accountKey []byte) (body map[string]any, deviceID, pub []byte, priv ed25519.PrivateKey) {
	t.Helper()
	deviceID = randBytes(t, e2e.DeviceIDLen)
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	body = map[string]any{"device_id": b64(deviceID), "device_key": b64(pub), "display_name": displayName}
	if accountKey != nil {
		body["account_key"] = b64(accountKey)
	}
	return body, deviceID, pub, priv
}

// canonicalDeviceListJSON baut die kanonischen Bytes der Geräteliste WÖRTLICH nach dem Vertrag
// (RFC 8785 JCS: Schlüssel sortiert, keine Leerzeichen, Zahlen als Ganzzahlen, Geräte aufsteigend nach
// device_id). Der Test baut diese Bytes selbst (wie ein Client es täte), NICHT über den Server.
func canonicalDeviceListJSON(userID string, accountKey []byte, version int64, devices []canonicalDevice) []byte {
	devJSON := "["
	for i, d := range devices {
		if i > 0 {
			devJSON += ","
		}
		devJSON += fmt.Sprintf(`{"added_at":%q,"device_id":%q,"device_key":%q,"display_name":%q}`,
			d.AddedAt, d.DeviceID, d.DeviceKey, d.DisplayName)
	}
	devJSON += "]"
	return []byte(fmt.Sprintf(`{"account_key":%q,"devices":%s,"type":"openspeakeasy.device_list.v1","user_id":%q,"version":%d}`,
		b64(accountKey), devJSON, userID, version))
}

type canonicalDevice struct {
	AddedAt, DeviceID, DeviceKey, DisplayName string
}

func signDeviceList(priv ed25519.PrivateKey, canonical []byte) []byte {
	signed := append([]byte(e2e.SignContext), canonical...)
	return ed25519.Sign(priv, signed)
}

// TestE2ERegisterDevice: registrieren, doppelt registrieren (409 device_exists).
func TestE2ERegisterDevice(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")

	body, deviceID, _, _ := newDeviceReq(t, "Firefox am Laptop", nil)
	r := e.do("POST", "/api/v1/e2e/devices", body, owner)
	if r.Code != 201 {
		t.Fatalf("register: %d %s", r.Code, r.Body)
	}
	if r.json()["device_id"] != b64(deviceID) {
		t.Errorf("device_id in der Antwort: %v", r.json())
	}
	if r.json()["created_at"] == nil {
		t.Errorf("created_at fehlt: %v", r.json())
	}

	// Doppelt: dieselbe device_id, andere Sitzung (zweites Konto) -> 409 device_exists.
	second := e.account(accounts.RoleMember, "anna")
	dup := map[string]any{"device_id": body["device_id"], "device_key": body["device_key"], "display_name": "Zweites Gerät"}
	r2 := e.do("POST", "/api/v1/e2e/devices", dup, second)
	if r2.Code != 409 || r2.errCode() != "device_exists" {
		t.Fatalf("doppelte device_id: %d %s", r2.Code, r2.Body)
	}
}

// TestE2ERegisterDeviceSessionHasDevice: Eine Sitzung mit schon registriertem Gerät bekommt 409
// session_has_device bei einer zweiten Registrierung.
func TestE2ERegisterDeviceSessionHasDevice(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")

	body1, _, _, _ := newDeviceReq(t, "Gerät 1", nil)
	if r := e.do("POST", "/api/v1/e2e/devices", body1, owner); r.Code != 201 {
		t.Fatalf("erste Registrierung: %d %s", r.Code, r.Body)
	}
	body2, _, _, _ := newDeviceReq(t, "Gerät 2", nil)
	r := e.do("POST", "/api/v1/e2e/devices", body2, owner)
	if r.Code != 409 || r.errCode() != "session_has_device" {
		t.Fatalf("zweites Gerät gleicher Sitzung: %d %s", r.Code, r.Body)
	}
}

// TestE2ERegisterDeviceAccountKeyMismatch: ein abweichender account_key beim zweiten Gerät desselben
// Kontos (andere Sitzung) wird abgelehnt (409 account_key_mismatch).
func TestE2ERegisterDeviceAccountKeyMismatch(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	accKey := randBytes(t, e2e.Ed25519KeyLen)

	body1, _, _, _ := newDeviceReq(t, "Erstgerät", accKey)
	if r := e.do("POST", "/api/v1/e2e/devices", body1, owner); r.Code != 201 {
		t.Fatalf("erste Registrierung: %d %s", r.Code, r.Body)
	}

	// Eine neue Sitzung desselben Kontos (Login) versucht, einen ANDEREN account_key zu setzen.
	owner2 := e.login("chef")
	otherKey := randBytes(t, e2e.Ed25519KeyLen)
	body2, _, _, _ := newDeviceReq(t, "Zweitgerät", otherKey)
	r := e.do("POST", "/api/v1/e2e/devices", body2, owner2)
	if r.Code != 409 || r.errCode() != "account_key_mismatch" {
		t.Fatalf("abweichender account_key: %d %s", r.Code, r.Body)
	}
}

// login meldet ein bestehendes Konto erneut an (neue Sitzung, eigenes Gerät-Slot).
func (e *env) login(username string) *http.Cookie {
	e.t.Helper()
	r := e.do("POST", "/api/v1/login", map[string]any{"username": username, "password": pw}, nil)
	if r.Code != 200 {
		e.t.Fatalf("login %s: %d %s", username, r.Code, r.Body)
	}
	return r.cookie()
}

// TestE2EDeviceListWriteAndRead: Liste v1 mit korrekter Signatur schreiben (200), lesen, danach
// Version +2 (409 version_conflict), falsche Signatur (400 bad_signature), unbekanntes Gerät (400
// unknown_device).
func TestE2EDeviceListWriteAndRead(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	accPub, accPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	body, deviceID, devPub, _ := newDeviceReq(t, "Erstgerät", accPub)
	if r := e.do("POST", "/api/v1/e2e/devices", body, owner); r.Code != 201 {
		t.Fatalf("register: %d %s", r.Code, r.Body)
	}

	userID := "@chef:a.example.org"
	devices := []canonicalDevice{{AddedAt: "2026-12-07T19:00:00Z", DeviceID: b64(deviceID), DeviceKey: b64(devPub), DisplayName: "Erstgerät"}}
	canon := canonicalDeviceListJSON(userID, accPub, 1, devices)
	sig := signDeviceList(accPriv, canon)

	// Falsche Signatur: letztes Byte kippen.
	badSig := append([]byte{}, sig...)
	badSig[len(badSig)-1] ^= 0xFF
	rBad := e.do("PUT", "/api/v1/e2e/users/me/devices", map[string]any{"version": 1, "list": b64(canon), "signature": b64(badSig)}, owner)
	if rBad.Code != 400 || rBad.errCode() != "bad_signature" {
		t.Fatalf("falsche Signatur: %d %s", rBad.Code, rBad.Body)
	}

	// Korrekte Signatur, v1 -> 200.
	rOK := e.do("PUT", "/api/v1/e2e/users/me/devices", map[string]any{"version": 1, "list": b64(canon), "signature": b64(sig)}, owner)
	if rOK.Code != 200 {
		t.Fatalf("v1 schreiben: %d %s", rOK.Code, rOK.Body)
	}
	if v, _ := rOK.json()["version"].(float64); int64(v) != 1 {
		t.Errorf("version in Antwort: %v", rOK.json())
	}

	// Lesen.
	rGet := e.do("GET", "/api/v1/e2e/users/"+userID+"/devices", nil, owner)
	if rGet.Code != 200 {
		t.Fatalf("lesen: %d %s", rGet.Code, rGet.Body)
	}
	m := rGet.json()
	if m["user_id"] != userID {
		t.Errorf("user_id: %v", m)
	}
	if m["list"] != string(canon) {
		t.Errorf("list ist nicht wörtlich die gesendeten Bytes:\nerwartet %s\nerhalten %v", canon, m["list"])
	}
	if m["signature"] != b64(sig) {
		t.Errorf("signature: %v", m)
	}
	if v, _ := m["version"].(float64); int64(v) != 1 {
		t.Errorf("version beim Lesen: %v", m)
	}

	// Version +2 (3 statt 2) -> 409 version_conflict.
	canon2 := canonicalDeviceListJSON(userID, accPub, 3, devices)
	sig2 := signDeviceList(accPriv, canon2)
	rSkip := e.do("PUT", "/api/v1/e2e/users/me/devices", map[string]any{"version": 3, "list": b64(canon2), "signature": b64(sig2)}, owner)
	if rSkip.Code != 409 || rSkip.errCode() != "version_conflict" {
		t.Fatalf("version +2: %d %s", rSkip.Code, rSkip.Body)
	}

	// Unbekanntes Gerät in der Liste -> 400 unknown_device.
	unknownDevID := randBytes(t, e2e.DeviceIDLen)
	devicesUnknown := []canonicalDevice{
		devices[0],
		{AddedAt: "2026-12-07T19:05:00Z", DeviceID: b64(unknownDevID), DeviceKey: b64(randBytes(t, e2e.Ed25519KeyLen)), DisplayName: "Fremdgerät"},
	}
	canon3 := canonicalDeviceListJSON(userID, accPub, 2, devicesUnknown)
	sig3 := signDeviceList(accPriv, canon3)
	rUnknown := e.do("PUT", "/api/v1/e2e/users/me/devices", map[string]any{"version": 2, "list": b64(canon3), "signature": b64(sig3)}, owner)
	if rUnknown.Code != 400 || rUnknown.errCode() != "unknown_device" {
		t.Fatalf("unbekanntes Gerät: %d %s", rUnknown.Code, rUnknown.Body)
	}
}

// TestE2EDeviceListNoDeviceRequired: PUT ohne registriertes Gerät der Sitzung -> 403 device_required.
func TestE2EDeviceListDeviceRequired(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	r := e.do("PUT", "/api/v1/e2e/users/me/devices", map[string]any{"version": 1, "list": b64([]byte(`{}`)), "signature": b64(randBytes(t, e2e.SignatureLen))}, owner)
	if r.Code != 403 || r.errCode() != "device_required" {
		t.Fatalf("ohne Gerät: %d %s", r.Code, r.Body)
	}
}

// TestE2EDeviceListNotFound: Lesen einer Liste, die es (noch) nicht gibt -> 404 no_device_list; für
// ein unbekanntes Konto -> 404 user_not_found.
func TestE2EDeviceListNotFound(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")

	r := e.do("GET", "/api/v1/e2e/users/@chef:a.example.org/devices", nil, owner)
	if r.Code != 404 || r.errCode() != "no_device_list" {
		t.Fatalf("noch keine Liste: %d %s", r.Code, r.Body)
	}

	r2 := e.do("GET", "/api/v1/e2e/users/@gibtsnicht:a.example.org/devices", nil, owner)
	if r2.Code != 404 || r2.errCode() != "user_not_found" {
		t.Fatalf("unbekanntes Konto: %d %s", r2.Code, r2.Body)
	}
}
