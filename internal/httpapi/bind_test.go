package httpapi

import (
	"context"
	"crypto/ed25519"
	"net/http"
	"testing"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/e2e"
)

// Nachtrag zu M2 S1 (ADR 0016): Neu-Bindung eines bestehenden Geräts an eine neue Sitzung, nach
// Abmelden/erneutem Anmelden oder Ablauf der alten Sitzung (ohne diesen Weg: device_required bei
// allem, was ein Gerät braucht — KeyPackages abholen, MLS).

// bindChallenge holt die aktuelle Challenge für ein Gerät über die Sitzung c (GET).
func (e *env) bindChallenge(c *http.Cookie, deviceID []byte) string {
	e.t.Helper()
	r := e.do("GET", "/api/v1/e2e/devices/"+b64(deviceID)+"/session", nil, c)
	if r.Code != 200 {
		e.t.Fatalf("Challenge holen: %d %s", r.Code, r.Body)
	}
	ch, _ := r.json()["challenge"].(string)
	if ch == "" {
		e.t.Fatalf("keine challenge in der Antwort: %v", r.json())
	}
	return ch
}

// bindDevice signiert die Challenge mit dem Geräteschlüssel (priv) und ruft POST auf, um deviceID an
// die Sitzung c zu binden.
func (e *env) bindDevice(c *http.Cookie, deviceID []byte, priv ed25519.PrivateKey, challenge string) resp {
	e.t.Helper()
	chBytes, ok := decodeB64(challenge)
	if !ok {
		e.t.Fatalf("challenge kein gültiges base64url: %q", challenge)
	}
	signed := append([]byte(e2e.BindChallengeContext), deviceID...)
	signed = append(signed, chBytes...)
	sig := ed25519.Sign(priv, signed)
	return e.do("POST", "/api/v1/e2e/devices/"+b64(deviceID)+"/session", map[string]any{
		"challenge": challenge, "signature": b64(sig),
	}, c)
}

// registerDeviceWithKeypair wie registerDeviceWithKey, liefert zusätzlich den privaten Schlüssel
// zurück (für die Signatur beim Umbinden).
func (e *env) registerDeviceWithKeypair(c *http.Cookie, displayName string) (deviceID []byte, priv ed25519.PrivateKey) {
	e.t.Helper()
	pub, pr, err := ed25519.GenerateKey(nil)
	if err != nil {
		e.t.Fatal(err)
	}
	return e.registerDeviceWithKey(c, displayName, pub), pr
}

// relogin meldet sich ab und wieder an, liefert das neue Sitzungs-Cookie.
func (e *env) relogin(c *http.Cookie, username string) *http.Cookie {
	e.t.Helper()
	if r := e.do("POST", "/api/v1/logout", nil, c); r.Code != 204 {
		e.t.Fatalf("logout: %d %s", r.Code, r.Body)
	}
	r := e.do("POST", "/api/v1/login", map[string]any{"username": username, "password": pw}, nil)
	if r.Code != 200 {
		e.t.Fatalf("login: %d %s", r.Code, r.Body)
	}
	cookie := r.cookie()
	if cookie == nil {
		e.t.Fatal("kein neues Sitzungs-Cookie nach login")
	}
	return cookie
}

func TestBindDeviceToNewSessionAfterRelogin(t *testing.T) {
	e := newEnv(t)
	anna := e.account(accounts.RoleMember, "anna")
	deviceID, priv := e.registerDeviceWithKeypair(anna, "annas Handy")
	newSession := e.relogin(anna, "anna")

	// Vor der Bindung: device_required (z. B. beim Hochladen von KeyPackages über das Gerät).
	if r := e.do("POST", "/api/v1/e2e/devices/"+b64(deviceID)+"/key-packages", map[string]any{"key_packages": []string{}}, newSession); r.Code != 403 || r.errCode() != "device_required" {
		t.Fatalf("vor Bindung müsste device_required kommen: %d %s", r.Code, r.Body)
	}

	ch := e.bindChallenge(newSession, deviceID)
	if r := e.bindDevice(newSession, deviceID, priv, ch); r.Code != 200 {
		t.Fatalf("Bindung: %d %s", r.Code, r.Body)
	}

	// Danach: KeyPackages für das Gerät über dieselbe Sitzung hochladen funktioniert wieder (kein
	// device_required mehr).
	if r := e.do("POST", "/api/v1/e2e/devices/"+b64(deviceID)+"/key-packages", map[string]any{"key_packages": []string{}}, newSession); r.Code != 200 {
		t.Fatalf("nach Bindung müsste das Hochladen (leere Liste) klappen: %d %s", r.Code, r.Body)
	}
}

func TestBindDeviceIdempotentForSameSession(t *testing.T) {
	e := newEnv(t)
	anna := e.account(accounts.RoleMember, "anna")
	deviceID, priv := e.registerDeviceWithKeypair(anna, "annas Handy")

	// Dieselbe Sitzung bindet ihr eigenes Gerät erneut: 200, idempotent.
	ch := e.bindChallenge(anna, deviceID)
	if r := e.bindDevice(anna, deviceID, priv, ch); r.Code != 200 {
		t.Fatalf("Bindung an eigene Sitzung: %d %s", r.Code, r.Body)
	}
}

func TestBindDeviceRejectsBadSignature(t *testing.T) {
	e := newEnv(t)
	anna := e.account(accounts.RoleMember, "anna")
	deviceID, _ := e.registerDeviceWithKeypair(anna, "annas Handy")
	_, otherPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	newSession := e.relogin(anna, "anna")

	ch := e.bindChallenge(newSession, deviceID)
	r := e.bindDevice(newSession, deviceID, otherPriv, ch)
	if r.Code != 400 || r.errCode() != "bad_signature" {
		t.Fatalf("falsche Signatur: %d %s", r.Code, r.Body)
	}
}

func TestBindDeviceRejectsForeignAccount(t *testing.T) {
	e := newEnv(t)
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")
	deviceID, priv := e.registerDeviceWithKeypair(anna, "annas Handy")

	// bob versucht, annas Gerät an seine eigene Sitzung zu binden.
	ch := e.bindChallenge(bob, deviceID)
	r := e.bindDevice(bob, deviceID, priv, ch)
	if r.Code != 404 || r.errCode() != "device_not_found" {
		t.Fatalf("fremdes Konto: %d %s", r.Code, r.Body)
	}
}

func TestBindDeviceRejectsRevokedDevice(t *testing.T) {
	e := newEnv(t)
	anna := e.account(accounts.RoleMember, "anna")
	deviceID, priv := e.registerDeviceWithKeypair(anna, "annas Handy")

	if _, err := e.db.Pool.Exec(context.Background(), `UPDATE e2e_devices SET revoked_at = now() WHERE device_id = $1`, deviceID); err != nil {
		t.Fatal(err)
	}
	newSession := e.relogin(anna, "anna")

	ch := e.bindChallenge(newSession, deviceID)
	r := e.bindDevice(newSession, deviceID, priv, ch)
	if r.Code != 404 || r.errCode() != "device_not_found" {
		t.Fatalf("widerrufenes Gerät: %d %s", r.Code, r.Body)
	}
}

func TestBindDeviceRejectsChallengeFromOtherSession(t *testing.T) {
	e := newEnv(t)
	anna := e.account(accounts.RoleMember, "anna")
	deviceID, priv := e.registerDeviceWithKeypair(anna, "annas Handy")

	sessionA := e.relogin(anna, "anna")
	// Challenge für Sitzung A holen, SOLANGE sie noch gültig ist (relogin meldet sie gleich ab).
	chA := e.bindChallenge(sessionA, deviceID)
	sessionB := e.relogin(sessionA, "anna")

	// ... und bei Sitzung B einreichen: muss scheitern, auch wenn B jetzt gültig ist.
	r := e.bindDevice(sessionB, deviceID, priv, chA)
	if r.Code != 400 || r.errCode() != "bad_signature" {
		t.Fatalf("Challenge einer anderen Sitzung: %d %s", r.Code, r.Body)
	}
}

func TestBindDeviceMovesFromOldToNewSession(t *testing.T) {
	e := newEnv(t)
	anna := e.account(accounts.RoleMember, "anna")
	deviceID, priv := e.registerDeviceWithKeypair(anna, "annas Handy")

	// Sitzung bleibt technisch gültig (kein logout), aber eine zweite Anmeldung erzeugt eine neue
	// Sitzung, die das Gerät übernehmen soll (Umhängen, UNIQUE auf session_id).
	r := e.do("POST", "/api/v1/login", map[string]any{"username": "anna", "password": pw}, nil)
	if r.Code != 200 {
		t.Fatalf("zweite Anmeldung: %d %s", r.Code, r.Body)
	}
	secondSession := r.cookie()

	ch := e.bindChallenge(secondSession, deviceID)
	if r := e.bindDevice(secondSession, deviceID, priv, ch); r.Code != 200 {
		t.Fatalf("Umbinden: %d %s", r.Code, r.Body)
	}

	// Jetzt hat die ERSTE Sitzung (anna) kein Gerät mehr: ein Endpunkt mit RequireDeviceForSession
	// scheitert mit device_required.
	if r := e.do("POST", "/api/v1/e2e/devices/"+b64(deviceID)+"/key-packages", map[string]any{"key_packages": []string{}}, anna); r.Code != 403 || r.errCode() != "device_required" {
		t.Fatalf("alte Sitzung müsste ihr Gerät verloren haben: %d %s", r.Code, r.Body)
	}
}

func TestBindDeviceRejectsSessionWithOtherDevice(t *testing.T) {
	e := newEnv(t)
	anna := e.account(accounts.RoleMember, "anna")
	device1, priv1 := e.registerDeviceWithKeypair(anna, "annas Handy 1")

	// Zweite Anmeldung (eigene, zweite Sitzung), registriert dort ein ZWEITES Gerät für anna.
	r := e.do("POST", "/api/v1/login", map[string]any{"username": "anna", "password": pw}, nil)
	if r.Code != 200 {
		t.Fatalf("zweite Anmeldung: %d %s", r.Code, r.Body)
	}
	secondSession := r.cookie()
	e.registerDeviceWithKeypair(secondSession, "annas Handy 2")

	// Jetzt versuchen, Gerät 1 auch an die zweite Sitzung zu binden — die hat aber schon Gerät 2.
	ch := e.bindChallenge(secondSession, device1)
	resp := e.bindDevice(secondSession, device1, priv1, ch)
	if resp.Code != 409 || resp.errCode() != "session_has_device" {
		t.Fatalf("Sitzung mit anderem Gerät: %d %s", resp.Code, resp.Body)
	}
}

func TestBindDeviceRejectsUnknownDevice(t *testing.T) {
	e := newEnv(t)
	anna := e.account(accounts.RoleMember, "anna")
	_, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	unknownID := randBytes(t, e2e.DeviceIDLen)

	ch := e.bindChallenge(anna, unknownID)
	r := e.bindDevice(anna, unknownID, priv, ch)
	if r.Code != 404 || r.errCode() != "device_not_found" {
		t.Fatalf("unbekanntes Gerät: %d %s", r.Code, r.Body)
	}
}
