package httpapi

import (
	"crypto/ed25519"
	"net/http"
	"testing"
	"time"

	"openspeakeasy/internal/accounts"
)

// M2 Scheibe 6 (Kern): Kopplung eines zweiten Geräts per Code (Vertrag docs/entwicklung/m2-s6-vertrag.md,
// Abschnitte 2b–2e, 9). pairing_key/sealed_account_key sind hier nur formgültige Bytes (keine echte
// HPKE-Versiegelung) — den Byte-genauen Rundlauf belegt internal/e2e/pairing_vector_test.go; hier
// geht es um Rechte, Zustände und Atomarität der Server-Endpunkte.

// createPairingReq stellt eine Kopplungsanfrage über N (deviceID, c) und liefert den Code OHNE
// Leerzeichen (für LookupPairing/Vergleich).
func (e *env) createPairingReq(c *http.Cookie, deviceID, pairingKey []byte) resp {
	e.t.Helper()
	return e.do("POST", "/api/v1/e2e/pairing", map[string]any{"device_id": b64(deviceID), "pairing_key": b64(pairingKey)}, c)
}

func stripSpaces(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != ' ' {
			out = append(out, s[i])
		}
	}
	return string(out)
}

func (e *env) lookupPairingReq(c *http.Cookie, code string) resp {
	e.t.Helper()
	return e.do("POST", "/api/v1/e2e/pairing/lookup", map[string]any{"code": code}, c)
}

func (e *env) completePairingReq(c *http.Cookie, pairingID string, version int64, list, sig, sealed []byte) resp {
	e.t.Helper()
	return e.do("POST", "/api/v1/e2e/pairing/"+pairingID+"/complete", map[string]any{
		"device_list":        map[string]any{"version": version, "list": b64(list), "signature": b64(sig)},
		"sealed_account_key": b64(sealed),
	}, c)
}

func (e *env) fetchPairingReq(c *http.Cookie, pairingID string) resp {
	e.t.Helper()
	return e.do("GET", "/api/v1/e2e/pairing/"+pairingID, nil, c)
}

// setupPairing registriert A (mit Kontoschlüssel) und erzeugt dessen erste Geräteliste, registriert
// N (OHNE Kontoschlüssel) und stellt Ns Kopplungsanfrage. Liefert alles, was ein Komplettierungstest
// braucht.
type pairingFixture struct {
	owner       *http.Cookie
	ownerDevID  []byte
	ownerDevKey []byte
	accPub      []byte
	accPriv     ed25519.PrivateKey
	n           *http.Cookie
	nDevID      []byte
	nDevKey     []byte
	pairingKey  []byte
	code        string
}

func (e *env) setupPairing(t *testing.T) pairingFixture {
	t.Helper()
	owner := e.account(accounts.RoleOwner, "chef")
	accPub, accPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	ownerDevKey := readTestdata(t, "device0.bin")
	ownerDevID := e.registerDeviceWithKeyAndAccountKey(owner, "chefs Erstgerät", ownerDevKey, accPub)

	userID := "@chef:a.example.org"
	devices := []canonicalDevice{{AddedAt: "2026-12-07T19:00:00Z", DeviceID: b64(ownerDevID), DeviceKey: b64(ownerDevKey), DisplayName: "chefs Erstgerät"}}
	canon := canonicalDeviceListJSON(userID, accPub, 1, devices)
	sig := signDeviceList(accPriv, canon)
	if r := e.do("PUT", "/api/v1/e2e/users/me/devices", map[string]any{"version": 1, "list": b64(canon), "signature": b64(sig)}, owner); r.Code != 200 {
		t.Fatalf("Geräteliste schreiben: %d %s", r.Code, r.Body)
	}

	// N ist eine ZWEITE Sitzung DESSELBEN Kontos (Vertrag Abschnitt 1: "altes Gerät A" und "neues
	// Gerät N" sind zwei Geräte/Sitzungen eines Kontos) — über einen zweiten Login, nicht über ein
	// eigenes Konto (LookupPairing/CompletePairing prüfen "Konto der Sitzung").
	lr := e.do("POST", "/api/v1/login", map[string]any{"username": "chef", "password": pw}, nil)
	if lr.Code != 200 {
		t.Fatalf("zweite Anmeldung (N): %d %s", lr.Code, lr.Body)
	}
	n := lr.cookie()
	nPub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	nDevID := e.registerDeviceWithKey(n, "Ns Handy", nPub)

	pairingKey := randBytes(t, 32)
	r := e.createPairingReq(n, nDevID, pairingKey)
	if r.Code != 201 {
		t.Fatalf("Kopplungsanfrage: %d %s", r.Code, r.Body)
	}
	code, _ := r.json()["code"].(string)
	if code == "" {
		t.Fatalf("keine code in der Antwort: %v", r.json())
	}

	return pairingFixture{
		owner: owner, ownerDevID: ownerDevID, ownerDevKey: ownerDevKey, accPub: accPub, accPriv: accPriv,
		n: n, nDevID: nDevID, nDevKey: nPub, pairingKey: pairingKey, code: code,
	}
}

func TestPairingCreateAndLookupOwnAccount(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	deviceID := e.registerDeviceWithKey(owner, "N", pub)
	pairingKey := randBytes(t, 32)

	r := e.createPairingReq(owner, deviceID, pairingKey)
	if r.Code != 201 {
		t.Fatalf("Kopplungsanfrage: %d %s", r.Code, r.Body)
	}
	code, _ := r.json()["code"].(string)

	lr := e.lookupPairingReq(owner, stripSpaces(code))
	if lr.Code != 200 {
		t.Fatalf("Nachschlagen: %d %s", lr.Code, lr.Body)
	}
	if lr.json()["device_id"] != b64(deviceID) {
		t.Fatalf("falsches Gerät im Nachschlagen: %v", lr.json())
	}
	if lr.json()["pairing_key"] != b64(pairingKey) {
		t.Fatalf("falscher pairing_key: %v", lr.json())
	}
	// N braucht die pairing_id schon aus 2b (für das Abholen nach 2e), sie muss zu der aus 2c passen.
	if pid, _ := r.json()["pairing_id"].(string); pid == "" || pid != lr.json()["pairing_id"] {
		t.Fatalf("pairing_id aus 2b (%v) passt nicht zu 2c (%v)", r.json()["pairing_id"], lr.json()["pairing_id"])
	}
}

// TestPairingLookupOnlyOwnAccount: der Code gilt nur innerhalb des EIGENEN Kontos — ein anderes Konto
// bekommt 404 pairing_not_found, auch mit dem richtigen Code.
func TestPairingLookupOnlyOwnAccount(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	deviceID := e.registerDeviceWithKey(owner, "N", pub)
	r := e.createPairingReq(owner, deviceID, randBytes(t, 32))
	code, _ := r.json()["code"].(string)

	other := e.account(accounts.RoleMember, "anna")
	e.registerDeviceWithKey(other, "annas Gerät", randBytes(t, 32))

	lr := e.lookupPairingReq(other, stripSpaces(code))
	if lr.Code != 404 || lr.errCode() != "pairing_not_found" {
		t.Fatalf("fremdes Konto müsste 404 pairing_not_found sehen: %d %s", lr.Code, lr.Body)
	}
}

// TestPairingLookupWrongCode: falscher Code (eigenes Konto) -> 404 pairing_not_found.
func TestPairingLookupWrongCode(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	deviceID := e.registerDeviceWithKey(owner, "N", pub)
	e.createPairingReq(owner, deviceID, randBytes(t, 32))

	lr := e.lookupPairingReq(owner, "000000")
	if lr.Code != 404 || lr.errCode() != "pairing_not_found" {
		t.Fatalf("falscher Code: %d %s", lr.Code, lr.Body)
	}
}

// TestPairingLookupRateLimited: nach 5 Fehlversuchen -> 429 rate_limited (Vertrag Abschnitt 2c).
func TestPairingLookupRateLimited(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	deviceID := e.registerDeviceWithKey(owner, "N", pub)
	e.createPairingReq(owner, deviceID, randBytes(t, 32))

	for i := 0; i < 5; i++ {
		r := e.lookupPairingReq(owner, "000000")
		if r.Code != 404 {
			t.Fatalf("Versuch %d: %d %s", i, r.Code, r.Body)
		}
	}
	r := e.lookupPairingReq(owner, "000000")
	if r.Code != 429 || r.errCode() != "rate_limited" {
		t.Fatalf("6. Versuch müsste 429 rate_limited sein: %d %s", r.Code, r.Body)
	}
}

// TestPairingExpired: eine Anfrage nach Ablauf der Frist -> complete scheitert mit 409 pairing_closed.
func TestPairingExpired(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	accPub, accPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	ownerDevKey := readTestdata(t, "device0.bin")
	ownerDevID := e.registerDeviceWithKeyAndAccountKey(owner, "chefs Erstgerät", ownerDevKey, accPub)
	userID := "@chef:a.example.org"
	devices := []canonicalDevice{{AddedAt: "2026-12-07T19:00:00Z", DeviceID: b64(ownerDevID), DeviceKey: b64(ownerDevKey), DisplayName: "chefs Erstgerät"}}
	canon := canonicalDeviceListJSON(userID, accPub, 1, devices)
	sig := signDeviceList(accPriv, canon)
	if r := e.do("PUT", "/api/v1/e2e/users/me/devices", map[string]any{"version": 1, "list": b64(canon), "signature": b64(sig)}, owner); r.Code != 200 {
		t.Fatalf("Geräteliste schreiben: %d %s", r.Code, r.Body)
	}

	// N braucht eine EIGENE Sitzung DESSELBEN Kontos (owner hat schon ein Gerät auf seiner eigenen
	// Sitzung, session_has_device sonst) — wie im Vertrag (A und N sind zwei Sitzungen eines Kontos).
	lr := e.do("POST", "/api/v1/login", map[string]any{"username": "chef", "password": pw}, nil)
	if lr.Code != 200 {
		t.Fatalf("zweite Anmeldung (N): %d %s", lr.Code, lr.Body)
	}
	nSession := lr.cookie()
	nPub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	nDevID := e.registerDeviceWithKey(nSession, "N", nPub)
	r := e.createPairingReq(nSession, nDevID, randBytes(t, 32))
	pairingID, _ := extractPairingIDFromLookup(t, e, owner, r)

	// Zeit weit über die TTL hinaus vorspulen.
	e.srv.e2e.SetClock(func() time.Time { return time.Now().Add(1 * time.Hour) })

	devices2 := append(devices, canonicalDevice{AddedAt: "2026-12-07T19:05:00Z", DeviceID: b64(nDevID), DeviceKey: b64(nPub), DisplayName: "N"})
	canon2 := canonicalDeviceListJSON(userID, accPub, 2, devices2)
	sig2 := signDeviceList(accPriv, canon2)
	cr := e.completePairingReq(owner, pairingID, 2, canon2, sig2, randBytes(t, 80))
	if cr.Code != 409 || cr.errCode() != "pairing_closed" {
		t.Fatalf("abgelaufene Anfrage müsste 409 pairing_closed sein: %d %s", cr.Code, cr.Body)
	}
}

// extractPairingIDFromLookup holt die pairing_id über lookup (einfacher Weg im Test, ohne die
// interne Kodierung zu kennen) — r ist die Antwort von createPairingReq (für den Code).
func extractPairingIDFromLookup(t *testing.T, e *env, c *http.Cookie, createResp resp) (pairingID string, code string) {
	t.Helper()
	code, _ = createResp.json()["code"].(string)
	lr := e.lookupPairingReq(c, stripSpaces(code))
	if lr.Code != 200 {
		t.Fatalf("Nachschlagen für pairing_id: %d %s", lr.Code, lr.Body)
	}
	pid, _ := lr.json()["pairing_id"].(string)
	if pid == "" {
		t.Fatalf("keine pairing_id im Nachschlagen: %v", lr.json())
	}
	return pid, code
}

// TestPairingCompleteWritesListAndSealAtomically: ein gültiger complete-Aufruf schreibt die neue
// Geräteliste UND legt das Siegel ab (status completed) — belegt über fetch (auf N).
func TestPairingCompleteWritesListAndSealAtomically(t *testing.T) {
	e := newEnv(t)
	f := e.setupPairing(t)

	lr := e.lookupPairingReq(f.owner, stripSpaces(f.code))
	if lr.Code != 200 {
		t.Fatalf("Nachschlagen: %d %s", lr.Code, lr.Body)
	}
	pairingID, _ := lr.json()["pairing_id"].(string)

	userID := "@chef:a.example.org"
	devices := []canonicalDevice{
		{AddedAt: "2026-12-07T19:00:00Z", DeviceID: b64(f.ownerDevID), DeviceKey: b64(f.ownerDevKey), DisplayName: "chefs Erstgerät"},
		{AddedAt: "2026-12-07T19:05:00Z", DeviceID: b64(f.nDevID), DeviceKey: b64(f.nDevKey), DisplayName: "Ns Handy"},
	}
	canon := canonicalDeviceListJSON(userID, f.accPub, 2, devices)
	sig := signDeviceList(f.accPriv, canon)
	sealed := randBytes(t, 80)
	cr := e.completePairingReq(f.owner, pairingID, 2, canon, sig, sealed)
	if cr.Code != 200 {
		t.Fatalf("complete: %d %s", cr.Code, cr.Body)
	}

	// Die neue Liste ist jetzt die aktuelle (Version 2, über Endpunkt 4 lesbar).
	gr := e.do("GET", "/api/v1/e2e/users/"+userID+"/devices", nil, f.owner)
	if gr.Code != 200 || gr.json()["version"] != float64(2) {
		t.Fatalf("Geräteliste nach complete: %d %v", gr.Code, gr.json())
	}

	// N kann das Siegel abholen (status completed, sealed_account_key gesetzt).
	fr := e.fetchPairingReq(f.n, pairingID)
	if fr.Code != 200 || fr.json()["status"] != "completed" {
		t.Fatalf("fetch nach complete: %d %s", fr.Code, fr.Body)
	}
	if fr.json()["sealed_account_key"] != b64(sealed) {
		t.Fatalf("falsches Siegel: %v", fr.json())
	}
}

// TestPairingCompleteBadSignatureStoresNothing: eine falsche Listensignatur lässt complete
// scheitern — WEDER die Liste noch das Siegel werden gespeichert (Gegenprobe: ein zweiter,
// RICHTIGER complete-Versuch mit version=2 muss noch funktionieren, als wäre der erste nie
// passiert).
func TestPairingCompleteBadSignatureStoresNothing(t *testing.T) {
	e := newEnv(t)
	f := e.setupPairing(t)
	lr := e.lookupPairingReq(f.owner, stripSpaces(f.code))
	pairingID, _ := lr.json()["pairing_id"].(string)

	userID := "@chef:a.example.org"
	devices := []canonicalDevice{
		{AddedAt: "2026-12-07T19:00:00Z", DeviceID: b64(f.ownerDevID), DeviceKey: b64(f.ownerDevKey), DisplayName: "chefs Erstgerät"},
		{AddedAt: "2026-12-07T19:05:00Z", DeviceID: b64(f.nDevID), DeviceKey: b64(f.nDevKey), DisplayName: "Ns Handy"},
	}
	canon := canonicalDeviceListJSON(userID, f.accPub, 2, devices)
	badSig := randBytes(t, 64) // falsche Signatur
	sealed := randBytes(t, 80)

	cr := e.completePairingReq(f.owner, pairingID, 2, canon, badSig, sealed)
	if cr.Code != 400 || cr.errCode() != "bad_signature" {
		t.Fatalf("falsche Signatur: %d %s", cr.Code, cr.Body)
	}

	// Weder Liste noch Siegel gespeichert: die alte Liste (Version 1) ist weiterhin aktuell.
	gr := e.do("GET", "/api/v1/e2e/users/"+userID+"/devices", nil, f.owner)
	if gr.Code != 200 || gr.json()["version"] != float64(1) {
		t.Fatalf("Liste darf nach fehlgeschlagenem complete nicht Version 2 sein: %d %v", gr.Code, gr.json())
	}
	fr := e.fetchPairingReq(f.n, pairingID)
	if fr.Code != 200 || fr.json()["status"] != "pending" {
		t.Fatalf("Anfrage muss nach fehlgeschlagenem complete weiterhin pending sein: %d %s", fr.Code, fr.Body)
	}

	// Ein RICHTIGER Versuch (gleiche version=2) funktioniert noch — der fehlgeschlagene hat nichts
	// kaputt gemacht (kein halb geschriebener Zustand).
	goodSig := signDeviceList(f.accPriv, canon)
	cr2 := e.completePairingReq(f.owner, pairingID, 2, canon, goodSig, sealed)
	if cr2.Code != 200 {
		t.Fatalf("gültiger Versuch nach vorherigem Fehlschlag: %d %s", cr2.Code, cr2.Body)
	}
}

// TestPairingSealedOnlyOnce: das Siegel ist nur EINMAL abholbar — der zweite fetch liefert
// weiterhin status completed, aber KEIN sealed_account_key mehr.
func TestPairingSealedOnlyOnce(t *testing.T) {
	e := newEnv(t)
	f := e.setupPairing(t)
	lr := e.lookupPairingReq(f.owner, stripSpaces(f.code))
	pairingID, _ := lr.json()["pairing_id"].(string)

	userID := "@chef:a.example.org"
	devices := []canonicalDevice{
		{AddedAt: "2026-12-07T19:00:00Z", DeviceID: b64(f.ownerDevID), DeviceKey: b64(f.ownerDevKey), DisplayName: "chefs Erstgerät"},
		{AddedAt: "2026-12-07T19:05:00Z", DeviceID: b64(f.nDevID), DeviceKey: b64(f.nDevKey), DisplayName: "Ns Handy"},
	}
	canon := canonicalDeviceListJSON(userID, f.accPub, 2, devices)
	sig := signDeviceList(f.accPriv, canon)
	sealed := randBytes(t, 80)
	if cr := e.completePairingReq(f.owner, pairingID, 2, canon, sig, sealed); cr.Code != 200 {
		t.Fatalf("complete: %d %s", cr.Code, cr.Body)
	}

	fr1 := e.fetchPairingReq(f.n, pairingID)
	if fr1.Code != 200 || fr1.json()["sealed_account_key"] != b64(sealed) {
		t.Fatalf("erster fetch müsste das Siegel liefern: %d %v", fr1.Code, fr1.json())
	}
	fr2 := e.fetchPairingReq(f.n, pairingID)
	if fr2.Code != 200 || fr2.json()["status"] != "completed" {
		t.Fatalf("zweiter fetch: %d %s", fr2.Code, fr2.Body)
	}
	if _, has := fr2.json()["sealed_account_key"]; has {
		t.Fatalf("zweiter fetch darf kein Siegel mehr liefern (einmalige Zustellung): %v", fr2.json())
	}
}

// TestPairingFetchOnlyNsSession: nur Ns eigene Sitzung (Gerät der Anfrage) darf fetch aufrufen — der
// Besitzer (A) bekommt 404 (kein Orakel über den Inhalt für andere Sitzungen).
func TestPairingFetchOnlyNsSession(t *testing.T) {
	e := newEnv(t)
	f := e.setupPairing(t)
	lr := e.lookupPairingReq(f.owner, stripSpaces(f.code))
	pairingID, _ := lr.json()["pairing_id"].(string)

	fr := e.fetchPairingReq(f.owner, pairingID)
	if fr.Code != 404 || fr.errCode() != "pairing_not_found" {
		t.Fatalf("A darf Ns Anfrage nicht über fetch sehen: %d %s", fr.Code, fr.Body)
	}
}

// TestPairingWSPairingCompleted: nach complete bekommt NS Sitzung (falls verbunden)
// e2e.pairing_completed {pairing_id} über WebSocket (Vertrag Abschnitt 2d).
func TestPairingWSPairingCompleted(t *testing.T) {
	e := newWSEnv(t)
	f := e.setupPairing(t)
	lr := e.lookupPairingReq(f.owner, stripSpaces(f.code))
	pairingID, _ := lr.json()["pairing_id"].(string)

	nWS := e.open(f.n)

	userID := "@chef:a.example.org"
	devices := []canonicalDevice{
		{AddedAt: "2026-12-07T19:00:00Z", DeviceID: b64(f.ownerDevID), DeviceKey: b64(f.ownerDevKey), DisplayName: "chefs Erstgerät"},
		{AddedAt: "2026-12-07T19:05:00Z", DeviceID: b64(f.nDevID), DeviceKey: b64(f.nDevKey), DisplayName: "Ns Handy"},
	}
	canon := canonicalDeviceListJSON(userID, f.accPub, 2, devices)
	sig := signDeviceList(f.accPriv, canon)
	if cr := e.completePairingReq(f.owner, pairingID, 2, canon, sig, randBytes(t, 80)); cr.Code != 200 {
		t.Fatalf("complete: %d %s", cr.Code, cr.Body)
	}

	m, before := nWS.until("e2e.pairing_completed", 2*time.Second)
	if m["pairing_id"] != pairingID {
		t.Fatalf("falsche pairing_id gemeldet: %v (davor: %v)", m, before)
	}
}
