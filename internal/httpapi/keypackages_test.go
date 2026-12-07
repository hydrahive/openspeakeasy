package httpapi

import (
	"crypto/ed25519"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"openspeakeasy/internal/accounts"
)

// Teil B von M2 Scheibe 1: KeyPackages hochladen (Endpunkt 2), abholen/claim (Endpunkt 3), WS-Ereignis
// e2e.key_packages_low. Testdaten: echte KeyPackages aus internal/e2e/testdata/ (ts-mls 2.0.0, siehe
// testdata/README.md), eigene Testdaten, keine MLS-WG-Testvektoren.

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "e2e", "testdata", name))
	if err != nil {
		t.Fatalf("Testdaten %s: %v", name, err)
	}
	return b
}

// registerDeviceWithKey registriert ein Gerät mit einem vorgegebenen (aus testdata gelesenen)
// Ed25519-Public-Key als device_key — nötig, damit die mitgelieferten KeyPackages (signature_key ==
// dieser Schlüssel) zum Gerät passen.
func (e *env) registerDeviceWithKey(c *http.Cookie, displayName string, deviceKey []byte) (deviceID []byte) {
	e.t.Helper()
	deviceID = randBytes(e.t, 16)
	body := map[string]any{"device_id": b64(deviceID), "device_key": b64(deviceKey), "display_name": displayName}
	r := e.do("POST", "/api/v1/e2e/devices", body, c)
	if r.Code != 201 {
		e.t.Fatalf("Gerät registrieren: %d %s", r.Code, r.Body)
	}
	return deviceID
}

// registerDeviceWithKeyAndAccountKey wie registerDeviceWithKey, zusätzlich mit account_key (erstes
// Gerät eines Kontos, Endpunkt 1).
func (e *env) registerDeviceWithKeyAndAccountKey(c *http.Cookie, displayName string, deviceKey, accountKey []byte) (deviceID []byte) {
	e.t.Helper()
	deviceID = randBytes(e.t, 16)
	body := map[string]any{"device_id": b64(deviceID), "device_key": b64(deviceKey), "display_name": displayName, "account_key": b64(accountKey)}
	r := e.do("POST", "/api/v1/e2e/devices", body, c)
	if r.Code != 201 {
		e.t.Fatalf("Gerät mit account_key registrieren: %d %s", r.Code, r.Body)
	}
	return deviceID
}

// uploadKP lädt KeyPackages für ein Gerät hoch und prüft 200.
func (e *env) uploadKP(c *http.Cookie, deviceID []byte, kps [][]byte, lastResort []byte) {
	e.t.Helper()
	body := map[string]any{}
	strs := make([]string, 0, len(kps))
	for _, kp := range kps {
		strs = append(strs, b64(kp))
	}
	body["key_packages"] = strs
	if lastResort != nil {
		body["last_resort"] = b64(lastResort)
	}
	r := e.do("POST", "/api/v1/e2e/devices/"+b64(deviceID)+"/key-packages", body, c)
	if r.Code != 200 {
		e.t.Fatalf("hochladen: %d %s", r.Code, r.Body)
	}
}

// TestE2EUploadKeyPackages: Hochladen ok, falsche Suite -> 400, fremder signature_key -> 400,
// Duplikat -> 409.
func TestE2EUploadKeyPackages(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	deviceKey := readTestdata(t, "device0.bin")
	deviceID := e.registerDeviceWithKey(owner, "Erstgerät", deviceKey)
	kp0 := readTestdata(t, "device0-kp0.bin")
	kp1 := readTestdata(t, "device0-kp1.bin")
	path := "/api/v1/e2e/devices/" + b64(deviceID) + "/key-packages"

	// Hochladen ok.
	r := e.do("POST", path, map[string]any{"key_packages": []string{b64(kp0)}}, owner)
	if r.Code != 200 {
		t.Fatalf("hochladen: %d %s", r.Code, r.Body)
	}
	if m := r.json(); m["stored"] != float64(1) || m["available"] != float64(1) {
		t.Errorf("stored/available: %v", m)
	}

	// Duplikat (dasselbe KeyPackage noch einmal) -> 409 duplicate_key_package.
	rDup := e.do("POST", path, map[string]any{"key_packages": []string{b64(kp0)}}, owner)
	if rDup.Code != 409 || rDup.errCode() != "duplicate_key_package" {
		t.Fatalf("Duplikat: %d %s", rDup.Code, rDup.Body)
	}

	// Falsche Suite -> 400 wrong_ciphersuite.
	badSuite := readTestdata(t, "device0-kp-bad-suite.bin")
	rBad := e.do("POST", path, map[string]any{"key_packages": []string{b64(badSuite)}}, owner)
	if rBad.Code != 400 || rBad.errCode() != "wrong_ciphersuite" {
		t.Fatalf("falsche Suite: %d %s", rBad.Code, rBad.Body)
	}

	// Fremder signature_key (KeyPackage von device1 unter device0 hochgeladen) -> 400 key_mismatch.
	foreignKP := readTestdata(t, "device1-kp0.bin")
	rMismatch := e.do("POST", path, map[string]any{"key_packages": []string{b64(foreignKP)}}, owner)
	if rMismatch.Code != 400 || rMismatch.errCode() != "key_mismatch" {
		t.Fatalf("fremder signature_key: %d %s", rMismatch.Code, rMismatch.Body)
	}

	// Noch ein gültiges Paket -> stored=1, available=2.
	rOK2 := e.do("POST", path, map[string]any{"key_packages": []string{b64(kp1)}}, owner)
	if rOK2.Code != 200 {
		t.Fatalf("zweites Paket: %d %s", rOK2.Code, rOK2.Body)
	}
	if m := rOK2.json(); m["available"] != float64(2) {
		t.Errorf("available nach zweitem Paket: %v", m)
	}
}

// TestE2EUploadKeyPackagesTooMany: mehr als 100 nicht abgeholte Pakete -> 409 too_many_key_packages.
// Statt 101 echter, verschiedener MLS-KeyPackages zu erzeugen, werden 1-Byte-Varianten eines echten
// KeyPackage verwendet: Das letzte Byte ist Teil von KeyPackage.signature (die der Server laut
// Vertrag NICHT prüft), seine Änderung ändert nur ref (SHA-256 über die ganzen Bytes), nicht die
// Form — genau das reicht, um 100 verschiedene, aber alle gültig geformte Pakete zu haben.
func TestE2EUploadKeyPackagesTooMany(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	deviceKey := readTestdata(t, "device0.bin")
	deviceID := e.registerDeviceWithKey(owner, "Erstgerät", deviceKey)
	path := "/api/v1/e2e/devices/" + b64(deviceID) + "/key-packages"
	base := readTestdata(t, "device0-kp0.bin")

	pkgs := make([]string, 0, 100)
	for i := 0; i < 100; i++ {
		v := append([]byte{}, base...)
		v[len(v)-1] = byte(i)
		pkgs = append(pkgs, b64(v))
	}
	r := e.do("POST", path, map[string]any{"key_packages": pkgs}, owner)
	if r.Code != 200 {
		t.Fatalf("100 Pakete hochladen: %d %s", r.Code, r.Body)
	}
	if m := r.json(); m["available"] != float64(100) {
		t.Fatalf("available nach 100 Paketen: %v", m)
	}

	v101 := append([]byte{}, base...)
	v101[len(v101)-1] = 200
	r2 := e.do("POST", path, map[string]any{"key_packages": []string{b64(v101)}}, owner)
	if r2.Code != 409 || r2.errCode() != "too_many_key_packages" {
		t.Fatalf("101. Paket: %d %s", r2.Code, r2.Body)
	}
}

// claimOnce ruft Endpunkt 3 auf und liefert die Antwort als Map.
func (e *env) claimOnce(c *http.Cookie, userID string) resp {
	e.t.Helper()
	return e.do("POST", "/api/v1/e2e/users/"+userID+"/key-packages/claim", map[string]any{}, c)
}

// TestE2EClaimKeyPackages deckt mehrere Vertragsfälle an einem gemeinsamen Setup ab: genau einmal bei
// 20 parallelen Claims, last_resort bleibt liegen, leer -> missing, self_claim, device_required.
func TestE2EClaimKeyPackages(t *testing.T) {
	ownerDevKey := readTestdata(t, "device0.bin")
	claimerDevKey := readTestdata(t, "device1.bin")

	accPub, accPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	e2 := newEnv(t)
	owner2 := e2.account(accounts.RoleOwner, "chef")
	ownerDevID2 := e2.registerDeviceWithKeyAndAccountKey(owner2, "Gerät von chef", ownerDevKey, accPub)
	claimerAcc2 := e2.account(accounts.RoleMember, "anna")
	e2.registerDeviceWithKey(claimerAcc2, "Gerät von anna", claimerDevKey)

	userID := "@chef:a.example.org"
	devices := []canonicalDevice{{AddedAt: "2026-12-07T19:00:00Z", DeviceID: b64(ownerDevID2), DeviceKey: b64(ownerDevKey), DisplayName: "Gerät von chef"}}
	canon := canonicalDeviceListJSON(userID, accPub, 1, devices)
	sig := signDeviceList(accPriv, canon)
	if r := e2.do("PUT", "/api/v1/e2e/users/me/devices", map[string]any{"version": 1, "list": b64(canon), "signature": b64(sig)}, owner2); r.Code != 200 {
		t.Fatalf("Geräteliste schreiben: %d %s", r.Code, r.Body)
	}

	// Leerer Vorrat zuerst: claim -> missing (kein Fehler).
	rEmpty := e2.claimOnce(claimerAcc2, userID)
	if rEmpty.Code != 200 {
		t.Fatalf("claim bei leerem Vorrat: %d %s", rEmpty.Code, rEmpty.Body)
	}
	missing, _ := rEmpty.json()["missing"].([]any)
	if len(missing) != 1 || missing[0] != b64(ownerDevID2) {
		t.Fatalf("missing bei leerem Vorrat: %v", rEmpty.json())
	}
	if kps, _ := rEmpty.json()["key_packages"].([]any); len(kps) != 0 {
		t.Fatalf("key_packages sollte leer sein: %v", rEmpty.json())
	}

	// last_resort hochladen: claim liefert last_resort:true, bleibt danach weiter verfügbar
	// (bleibt liegen).
	lastResort := readTestdata(t, "device0-kp0.bin")
	e2.uploadKP(owner2, ownerDevID2, nil, lastResort)
	rLR := e2.claimOnce(claimerAcc2, userID)
	if rLR.Code != 200 {
		t.Fatalf("claim last_resort: %d %s", rLR.Code, rLR.Body)
	}
	kps, _ := rLR.json()["key_packages"].([]any)
	if len(kps) != 1 {
		t.Fatalf("erwarte 1 KeyPackage (last_resort): %v", rLR.json())
	}
	entry := kps[0].(map[string]any)
	if entry["last_resort"] != true {
		t.Errorf("last_resort muss true sein: %v", entry)
	}
	// Erneuter Claim: last_resort bleibt liegen, wird wieder geliefert (nicht als abgeholt markiert).
	rLR2 := e2.claimOnce(claimerAcc2, userID)
	kps2, _ := rLR2.json()["key_packages"].([]any)
	if len(kps2) != 1 || kps2[0].(map[string]any)["last_resort"] != true {
		t.Fatalf("last_resort muss beim zweiten Claim erneut kommen (bleibt liegen): %v", rLR2.json())
	}

	// Normales Paket hochladen: wird bevorzugt vor last_resort geliefert, genau einmal.
	normal := readTestdata(t, "device0-kp1.bin")
	e2.uploadKP(owner2, ownerDevID2, [][]byte{normal}, nil)
	rNorm := e2.claimOnce(claimerAcc2, userID)
	kpsN, _ := rNorm.json()["key_packages"].([]any)
	if len(kpsN) != 1 || kpsN[0].(map[string]any)["last_resort"] != false {
		t.Fatalf("normales Paket erwartet (last_resort:false): %v", rNorm.json())
	}
	if kpsN[0].(map[string]any)["key_package"] != b64(normal) {
		t.Errorf("falsches Paket geliefert: %v", kpsN[0])
	}
	// Danach wieder leer (das normale Paket wurde abgeholt) -> last_resort erneut.
	rAfter := e2.claimOnce(claimerAcc2, userID)
	kpsAfter, _ := rAfter.json()["key_packages"].([]any)
	if len(kpsAfter) != 1 || kpsAfter[0].(map[string]any)["last_resort"] != true {
		t.Fatalf("nach Abholen des normalen Pakets erwartet last_resort: %v", rAfter.json())
	}

	// self_claim: 400.
	rSelf := e2.claimOnce(owner2, userID)
	if rSelf.Code != 400 || rSelf.errCode() != "self_claim" {
		t.Fatalf("self_claim: %d %s", rSelf.Code, rSelf.Body)
	}

	// device_required: eine Sitzung ohne registriertes Gerät.
	noDeviceAcc := e2.account(accounts.RoleMember, "boris")
	rNoDevice := e2.claimOnce(noDeviceAcc, userID)
	if rNoDevice.Code != 403 || rNoDevice.errCode() != "device_required" {
		t.Fatalf("device_required: %d %s", rNoDevice.Code, rNoDevice.Body)
	}

	// unbekanntes Konto: 404 user_not_found.
	rUnknown := e2.claimOnce(claimerAcc2, "@gibtsnicht:a.example.org")
	if rUnknown.Code != 404 || rUnknown.errCode() != "user_not_found" {
		t.Fatalf("user_not_found: %d %s", rUnknown.Code, rUnknown.Body)
	}
}

// TestE2EClaimNoDeviceList: Claim gegen ein Konto ohne Geräteliste -> 409 no_device_list.
func TestE2EClaimNoDeviceList(t *testing.T) {
	e := newEnv(t)
	e.account(accounts.RoleOwner, "chef")
	claimer := e.account(accounts.RoleMember, "anna")
	e.registerDeviceWithKey(claimer, "Gerät von anna", readTestdata(t, "device1.bin"))

	r := e.claimOnce(claimer, "@chef:a.example.org")
	if r.Code != 409 || r.errCode() != "no_device_list" {
		t.Fatalf("no_device_list: %d %s", r.Code, r.Body)
	}
}

// TestE2EClaimExactlyOnceUnderConcurrency: ein einziges KeyPackage, 20 gleichzeitige Claims -> es
// wird genau einmal ausgegeben, kein zweiter Claim bekommt dasselbe KeyPackage.
func TestE2EClaimExactlyOnceUnderConcurrency(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	accPub, accPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	ownerDevKey := readTestdata(t, "device0.bin")
	ownerDevID := e.registerDeviceWithKeyAndAccountKey(owner, "Gerät von chef", ownerDevKey, accPub)

	userID := "@chef:a.example.org"
	devices := []canonicalDevice{{AddedAt: "2026-12-07T19:00:00Z", DeviceID: b64(ownerDevID), DeviceKey: b64(ownerDevKey), DisplayName: "Gerät von chef"}}
	canon := canonicalDeviceListJSON(userID, accPub, 1, devices)
	sig := signDeviceList(accPriv, canon)
	if r := e.do("PUT", "/api/v1/e2e/users/me/devices", map[string]any{"version": 1, "list": b64(canon), "signature": b64(sig)}, owner); r.Code != 200 {
		t.Fatalf("Geräteliste schreiben: %d %s", r.Code, r.Body)
	}

	normal := readTestdata(t, "device0-kp0.bin")
	e.uploadKP(owner, ownerDevID, [][]byte{normal}, nil)

	// 20 verschiedene Claimer-Konten mit je eigener Sitzung, alle fragen GLEICHZEITIG ab. Es gibt nur
	// EIN normales Paket und kein last_resort: Genau ein Claim darf das Paket bekommen (last_resort:
	// false), alle anderen müssen das Gerät in "missing" sehen (kein Fehler).
	type claimerT struct{ cookie *http.Cookie }
	claimers := make([]claimerT, 20)
	for i := range claimers {
		acc := e.account(accounts.RoleMember, "claimer"+string(rune('a'+i)))
		// device_key muss serverweit eindeutig sein (UNIQUE), darum nicht denselben Testdaten-
		// Schlüssel 20 Mal verwenden, sondern je Claimer frisch erzeugen (die KeyPackage-Form ist
		// hier irrelevant, das Gerät lädt nichts hoch).
		pub, _, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		e.registerDeviceWithKey(acc, "Gerät", pub)
		claimers[i] = claimerT{acc}
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	gotPackage := 0
	gotMissing := 0
	for _, c := range claimers {
		wg.Add(1)
		go func(c claimerT) {
			defer wg.Done()
			r := e.claimOnce(c.cookie, userID)
			if r.Code != 200 {
				t.Errorf("claim: %d %s", r.Code, r.Body)
				return
			}
			kps, _ := r.json()["key_packages"].([]any)
			missing, _ := r.json()["missing"].([]any)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case len(kps) == 1:
				gotPackage++
			case len(missing) == 1:
				gotMissing++
			default:
				t.Errorf("unerwartete Antwort: %v", r.json())
			}
		}(c)
	}
	wg.Wait()

	if gotPackage != 1 {
		t.Fatalf("das einzige KeyPackage muss GENAU EINMAL ausgegeben werden, erhalten: %d von 20", gotPackage)
	}
	if gotMissing != 19 {
		t.Fatalf("die anderen 19 Claims müssen 'missing' sehen, erhalten: %d", gotMissing)
	}
}

// TestE2EWSKeyPackagesLow: nach dem Abholen des letzten normalen Pakets (Vorrat < 10, Vertrag
// Punkt 3) bekommt die Sitzung des betroffenen Geräts e2e.key_packages_low über WebSocket.
func TestE2EWSKeyPackagesLow(t *testing.T) {
	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	accPub, accPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	ownerDevKey := readTestdata(t, "device0.bin")
	ownerDevID := e.registerDeviceWithKeyAndAccountKey(owner, "Gerät von chef", ownerDevKey, accPub)

	userID := "@chef:a.example.org"
	devices := []canonicalDevice{{AddedAt: "2026-12-07T19:00:00Z", DeviceID: b64(ownerDevID), DeviceKey: b64(ownerDevKey), DisplayName: "Gerät von chef"}}
	canon := canonicalDeviceListJSON(userID, accPub, 1, devices)
	sig := signDeviceList(accPriv, canon)
	if r := e.do("PUT", "/api/v1/e2e/users/me/devices", map[string]any{"version": 1, "list": b64(canon), "signature": b64(sig)}, owner); r.Code != 200 {
		t.Fatalf("Geräteliste schreiben: %d %s", r.Code, r.Body)
	}

	// Einziges normales Paket hochladen.
	normal := readTestdata(t, "device0-kp0.bin")
	e.uploadKP(owner, ownerDevID, [][]byte{normal}, nil)

	// chef öffnet seine WebSocket-Verbindung (an diese Sitzung gebunden, weil es ihr Gerät ist).
	ownerWS := e.open(owner)

	// anna fragt ab -> das einzige normale Paket wird abgeholt, Vorrat fällt auf 0 (< 10) ->
	// e2e.key_packages_low an die Sitzung von chef.
	claimer := e.account(accounts.RoleMember, "anna")
	e.registerDeviceWithKey(claimer, "Gerät von anna", readTestdata(t, "device1.bin"))
	if r := e.claimOnce(claimer, userID); r.Code != 200 {
		t.Fatalf("claim: %d %s", r.Code, r.Body)
	}

	m, before := ownerWS.until("e2e.key_packages_low", 2*time.Second)
	if m["device_id"] != b64(ownerDevID) {
		t.Fatalf("falsches Gerät gemeldet: %v (davor: %v)", m, before)
	}
}

// TestE2EWSDeviceListChanged: nach dem Schreiben einer Geräteliste (Endpunkt 5) bekommt JEDE offene
// Sitzung des Servers (Vertrag Punkt 5, S1: "an alle Sitzungen") e2e.device_list_changed.
func TestE2EWSDeviceListChanged(t *testing.T) {
	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	bystander := e.account(accounts.RoleMember, "anna")

	accPub, accPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	ownerDevKey := readTestdata(t, "device0.bin")
	ownerDevID := e.registerDeviceWithKeyAndAccountKey(owner, "Gerät von chef", ownerDevKey, accPub)

	// Eine unbeteiligte Sitzung hört zu, bevor die Geräteliste geschrieben wird.
	bystanderWS := e.open(bystander)

	userID := "@chef:a.example.org"
	devices := []canonicalDevice{{AddedAt: "2026-12-07T19:00:00Z", DeviceID: b64(ownerDevID), DeviceKey: b64(ownerDevKey), DisplayName: "Gerät von chef"}}
	canon := canonicalDeviceListJSON(userID, accPub, 1, devices)
	sig := signDeviceList(accPriv, canon)
	if r := e.do("PUT", "/api/v1/e2e/users/me/devices", map[string]any{"version": 1, "list": b64(canon), "signature": b64(sig)}, owner); r.Code != 200 {
		t.Fatalf("Geräteliste schreiben: %d %s", r.Code, r.Body)
	}

	m, before := bystanderWS.until("e2e.device_list_changed", 2*time.Second)
	if m["user_id"] != userID || m["version"] != float64(1) {
		t.Fatalf("falsches Ereignis: %v (davor: %v)", m, before)
	}
}
