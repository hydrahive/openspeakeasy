package httpapi

import (
	"context"
	"crypto/ed25519"
	"net/http"
	"testing"

	"openspeakeasy/internal/accounts"
)

// M2 Scheibe 6 (Kern): Gerät entfernen/Widerruf (Vertrag Abschnitt 2f), gezieltes Abholen (2g),
// Konto-Reset (Abschnitt 7).

func (e *env) revokeDeviceReq(c *http.Cookie, deviceID []byte, version int64, list, sig []byte) resp {
	e.t.Helper()
	return e.do("DELETE", "/api/v1/e2e/devices/"+b64(deviceID), map[string]any{
		"device_list": map[string]any{"version": version, "list": b64(list), "signature": b64(sig)},
	}, c)
}

func (e *env) claimWithDeviceIDs(c *http.Cookie, userID string, deviceIDs [][]byte) resp {
	e.t.Helper()
	ids := make([]string, 0, len(deviceIDs))
	for _, id := range deviceIDs {
		ids = append(ids, b64(id))
	}
	return e.do("POST", "/api/v1/e2e/users/"+userID+"/key-packages/claim", map[string]any{"device_ids": ids}, c)
}

func (e *env) resetAccountReq(c *http.Cookie, password string) resp {
	e.t.Helper()
	return e.do("POST", "/api/v1/e2e/account/reset", map[string]any{"password": password}, c)
}

// TestRevokeDeviceSetsRevokedDeletesPackagesWritesList: Widerruf setzt revoked_at, löscht offene
// KeyPackages des entfernten Geräts und schreibt die neue (gekürzte) Geräteliste.
func TestRevokeDeviceSetsRevokedDeletesPackagesWritesList(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	accPub, accPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	ownerDevKey := readTestdata(t, "device0.bin")
	ownerDevID := e.registerDeviceWithKeyAndAccountKey(owner, "chefs Erstgerät", ownerDevKey, accPub)

	// Zweites Gerät über eine zweite Sitzung desselben Kontos.
	lr := e.do("POST", "/api/v1/login", map[string]any{"username": "chef", "password": pw}, nil)
	if lr.Code != 200 {
		t.Fatalf("zweite Anmeldung: %d %s", lr.Code, lr.Body)
	}
	second := lr.cookie()
	secondDevKey := readTestdata(t, "device1.bin")
	secondDevID := e.registerDeviceWithKey(second, "chefs zweites Gerät", secondDevKey)

	userID := "@chef:a.example.org"
	devices := []canonicalDevice{
		{AddedAt: "2026-12-07T19:00:00Z", DeviceID: b64(ownerDevID), DeviceKey: b64(ownerDevKey), DisplayName: "chefs Erstgerät"},
		{AddedAt: "2026-12-07T19:05:00Z", DeviceID: b64(secondDevID), DeviceKey: b64(secondDevKey), DisplayName: "chefs zweites Gerät"},
	}
	canon1 := canonicalDeviceListJSON(userID, accPub, 1, devices)
	sig1 := signDeviceList(accPriv, canon1)
	if r := e.do("PUT", "/api/v1/e2e/users/me/devices", map[string]any{"version": 1, "list": b64(canon1), "signature": b64(sig1)}, owner); r.Code != 200 {
		t.Fatalf("Geräteliste schreiben: %d %s", r.Code, r.Body)
	}

	// Ein KeyPackage für das zweite Gerät hochladen, damit wir prüfen können, dass es nach dem
	// Widerruf weg ist.
	e.uploadKP(second, secondDevID, [][]byte{readTestdata(t, "device1-kp0.bin")}, nil)

	// Widerruf des zweiten Geräts: neue Liste OHNE es, version=2.
	canon2 := canonicalDeviceListJSON(userID, accPub, 2, devices[:1])
	sig2 := signDeviceList(accPriv, canon2)
	rr := e.revokeDeviceReq(owner, secondDevID, 2, canon2, sig2)
	if rr.Code != 200 {
		t.Fatalf("Widerruf: %d %s", rr.Code, rr.Body)
	}

	// revoked_at gesetzt.
	var revokedAt *string
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT revoked_at::text FROM e2e_devices WHERE device_id = $1`, secondDevID).Scan(&revokedAt); err != nil {
		t.Fatal(err)
	}
	if revokedAt == nil {
		t.Fatal("revoked_at müsste gesetzt sein")
	}

	// Offene KeyPackages gelöscht.
	var kpCount int
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM e2e_key_packages WHERE device_id = $1`, secondDevID).Scan(&kpCount); err != nil {
		t.Fatal(err)
	}
	if kpCount != 0 {
		t.Fatalf("offene KeyPackages müssten gelöscht sein, sind noch %d", kpCount)
	}

	// Die neue Liste (ohne das Gerät) ist jetzt aktuell.
	gr := e.do("GET", "/api/v1/e2e/users/"+userID+"/devices", nil, owner)
	if gr.Code != 200 || gr.json()["version"] != float64(2) {
		t.Fatalf("Geräteliste nach Widerruf: %d %v", gr.Code, gr.json())
	}

	// M2 S5 (Vertrag Abschnitt 10a, Nachtrag Buddy-Prüfung): Der Server beendet beim Widerruf auch
	// die Sitzung des widerrufenen Geräts, damit es keine Sicherungsdatensätze mehr abholen kann —
	// vorher blieb die Sitzung aktiv und sah nur device_required (403); jetzt ist sie komplett weg.
	if r := e.do("POST", "/api/v1/e2e/devices/"+b64(secondDevID)+"/key-packages", map[string]any{"key_packages": []string{}}, second); r.Code != 401 {
		t.Fatalf("widerrufene Sitzung müsste beendet sein (401): %d %s", r.Code, r.Body)
	}
}

// TestClaimWithDeviceIDsOwnAccountWithoutSessionDevice: das gezielte Abholen erlaubt das EIGENE
// Konto, wenn device_ids gesetzt sind und das Gerät der Sitzung NICHT darin steht — für "die
// anderen eigenen Geräte in eine Gruppe holen" (Vertrag Abschnitt 2g).
func TestClaimWithDeviceIDsOwnAccountWithoutSessionDevice(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	accPub, accPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	ownerDevKey := readTestdata(t, "device0.bin")
	ownerDevID := e.registerDeviceWithKeyAndAccountKey(owner, "chefs Erstgerät", ownerDevKey, accPub)

	lr := e.do("POST", "/api/v1/login", map[string]any{"username": "chef", "password": pw}, nil)
	second := lr.cookie()
	secondDevKey := readTestdata(t, "device1.bin")
	secondDevID := e.registerDeviceWithKey(second, "chefs zweites Gerät", secondDevKey)

	userID := "@chef:a.example.org"
	devices := []canonicalDevice{
		{AddedAt: "2026-12-07T19:00:00Z", DeviceID: b64(ownerDevID), DeviceKey: b64(ownerDevKey), DisplayName: "chefs Erstgerät"},
		{AddedAt: "2026-12-07T19:05:00Z", DeviceID: b64(secondDevID), DeviceKey: b64(secondDevKey), DisplayName: "chefs zweites Gerät"},
	}
	canon := canonicalDeviceListJSON(userID, accPub, 1, devices)
	sig := signDeviceList(accPriv, canon)
	if r := e.do("PUT", "/api/v1/e2e/users/me/devices", map[string]any{"version": 1, "list": b64(canon), "signature": b64(sig)}, owner); r.Code != 200 {
		t.Fatalf("Geräteliste schreiben: %d %s", r.Code, r.Body)
	}
	e.uploadKP(second, secondDevID, [][]byte{readTestdata(t, "device1-kp0.bin")}, nil)

	// owner (Erstgerät) holt gezielt das ZWEITE eigene Gerät ab: erlaubt.
	r := e.claimWithDeviceIDs(owner, userID, [][]byte{secondDevID})
	if r.Code != 200 {
		t.Fatalf("gezieltes Abholen eigenes Konto (anderes Gerät): %d %s", r.Code, r.Body)
	}
	kps, _ := r.json()["key_packages"].([]any)
	if len(kps) != 1 {
		t.Fatalf("erwarte genau ein KeyPackage: %v", r.json())
	}
}

// TestClaimSelfWithOwnSessionDeviceStillRejected: das eigene Konto MIT dem Gerät der Sitzung unter
// device_ids bleibt abgelehnt (400 self_claim) — ein Gerät braucht sich nie selbst abzuholen.
func TestClaimSelfWithOwnSessionDeviceStillRejected(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	ownerDevID := e.registerDeviceWithKey(owner, "chefs Erstgerät", readTestdata(t, "device0.bin"))

	r := e.claimWithDeviceIDs(owner, "@chef:a.example.org", [][]byte{ownerDevID})
	if r.Code != 400 || r.errCode() != "self_claim" {
		t.Fatalf("eigenes Gerät der Sitzung unter device_ids: %d %s", r.Code, r.Body)
	}
}

// TestClaimSelfWithoutDeviceIDsStillRejected: das eigene Konto OHNE device_ids bleibt wie bisher
// 400 self_claim (keine Verhaltensänderung für den alten Aufrufweg).
func TestClaimSelfWithoutDeviceIDsStillRejected(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	e.registerDeviceWithKey(owner, "chefs Erstgerät", readTestdata(t, "device0.bin"))

	r := e.do("POST", "/api/v1/e2e/users/@chef:a.example.org/key-packages/claim", map[string]any{}, owner)
	if r.Code != 400 || r.errCode() != "self_claim" {
		t.Fatalf("eigenes Konto ohne device_ids: %d %s", r.Code, r.Body)
	}
}

// TestResetAccountRejectsWrongPassword: ein falsches Passwort lehnt den Reset ab, ohne etwas zu
// ändern (Gegenprobe über den anschließenden GET auf die Geräteliste: unverändert erreichbar).
func TestResetAccountRejectsWrongPassword(t *testing.T) {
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

	rr := e.resetAccountReq(owner, "falsches passwort")
	if rr.Code != 400 {
		t.Fatalf("falsches Passwort: %d %s", rr.Code, rr.Body)
	}

	// Unverändert: die Geräteliste ist noch da.
	gr := e.do("GET", "/api/v1/e2e/users/"+userID+"/devices", nil, owner)
	if gr.Code != 200 {
		t.Fatalf("Geräteliste müsste nach abgelehntem Reset noch existieren: %d %s", gr.Code, gr.Body)
	}
}

// TestResetAccountClearsKeyAndRevokesAllDevices: nach einem erfolgreichen Reset gibt es keinen
// Kontoschlüssel mehr (404 no_device_list beim Lesen) und ALLE vorherigen Geräte sind widerrufen.
func TestResetAccountClearsKeyAndRevokesAllDevices(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	accPub, accPriv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	ownerDevKey := readTestdata(t, "device0.bin")
	ownerDevID := e.registerDeviceWithKeyAndAccountKey(owner, "chefs Erstgerät", ownerDevKey, accPub)

	lr := e.do("POST", "/api/v1/login", map[string]any{"username": "chef", "password": pw}, nil)
	second := lr.cookie()
	secondDevID := e.registerDeviceWithKey(second, "chefs zweites Gerät", readTestdata(t, "device1.bin"))

	userID := "@chef:a.example.org"
	devices := []canonicalDevice{
		{AddedAt: "2026-12-07T19:00:00Z", DeviceID: b64(ownerDevID), DeviceKey: b64(ownerDevKey), DisplayName: "chefs Erstgerät"},
		{AddedAt: "2026-12-07T19:05:00Z", DeviceID: b64(secondDevID), DeviceKey: b64(readTestdata(t, "device1.bin")), DisplayName: "chefs zweites Gerät"},
	}
	canon := canonicalDeviceListJSON(userID, accPub, 1, devices)
	sig := signDeviceList(accPriv, canon)
	if r := e.do("PUT", "/api/v1/e2e/users/me/devices", map[string]any{"version": 1, "list": b64(canon), "signature": b64(sig)}, owner); r.Code != 200 {
		t.Fatalf("Geräteliste schreiben: %d %s", r.Code, r.Body)
	}

	rr := e.resetAccountReq(owner, pw)
	if rr.Code != 204 {
		t.Fatalf("Reset: %d %s", rr.Code, rr.Body)
	}

	// Kein Kontoschlüssel mehr: Lesen der Geräteliste scheitert mit 404 no_device_list.
	gr := e.do("GET", "/api/v1/e2e/users/"+userID+"/devices", nil, owner)
	if gr.Code != 404 || gr.errCode() != "no_device_list" {
		t.Fatalf("nach Reset sollte es keine Geräteliste mehr geben: %d %s", gr.Code, gr.Body)
	}

	// Alle Geräte widerrufen.
	for _, id := range [][]byte{ownerDevID, secondDevID} {
		var revokedAt *string
		if err := e.db.Pool.QueryRow(context.Background(), `SELECT revoked_at::text FROM e2e_devices WHERE device_id = $1`, id).Scan(&revokedAt); err != nil {
			t.Fatal(err)
		}
		if revokedAt == nil {
			t.Fatalf("Gerät %x müsste nach Reset widerrufen sein", id)
		}
	}
}
