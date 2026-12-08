package httpapi

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"openspeakeasy/internal/accounts"
)

// Backend Teil A von M2 Scheibe 2 (docs/entwicklung/m2-s2-vertrag.md, Abschnitt 2/7): POST
// /api/v1/rooms/{room}/mls/commits. Rechte/404/403 deckt TestRoomRoutesDenyNonMembersEverywhere (T3)
// ab; hier die MLS-spezifischen Fälle (Epoche, Form, mls_enabled).

// setMLSEnabled schaltet mls_enabled direkt in der Datenbank um (Teil B liefert den eigentlichen Weg
// dorthin über PUT /api/v1/dm/{username}; hier reicht die Spalte direkt für Teil-A-Tests).
func (e *env) setMLSEnabled(roomID string, on bool) {
	e.t.Helper()
	if _, err := e.db.Pool.Exec(context.Background(), `UPDATE rooms SET mls_enabled = $2 WHERE room_id = $1`, roomID, on); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) mlsCommit(c *http.Cookie, room string, epoch int64, commit []byte, welcomes []map[string]any) resp {
	e.t.Helper()
	if welcomes == nil {
		welcomes = []map[string]any{}
	}
	return e.do("POST", "/api/v1/rooms/"+room+"/mls/commits", map[string]any{
		"epoch": epoch, "commit": base64.RawURLEncoding.EncodeToString(commit), "welcomes": welcomes,
	}, c)
}

func TestMLSCommitAcceptedAndStored(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Geheim", "private")
	e.setMLSEnabled(room, true)
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied anna hinzufügen: %d %s", r.Code, r.Body)
	}
	e.registerDeviceWithKey(anna, "annas Handy", randBytes(t, ed25519.PublicKeySize))

	// Epoche 0: Die Gruppe existiert noch nicht, der erste Commit legt current_epoch=0 an und
	// hebt sie auf 1 (Vertrag Abschnitt 1/2: "Für die erste Epoche legt der Server die Gruppe selbst an").
	r := e.mlsCommit(anna, room, 0, minimalMLSCommit(room), nil)
	if r.Code != 200 {
		t.Fatalf("erster Commit: %d %s", r.Code, r.Body)
	}
	if ep, _ := r.json()["epoch"].(float64); ep != 1 {
		t.Fatalf("epoch nach erstem Commit: %v", r.json())
	}

	// Als Ereignis gespeichert: über die normale Ereigniskette abholbar, enc="mls".
	ev := e.do("GET", "/api/v1/rooms/"+room+"/events", nil, owner)
	if ev.Code != 200 {
		t.Fatalf("Ereignisse lesen: %d %s", ev.Code, ev.Body)
	}
	items, _ := ev.json()["events"].([]any)
	found := false
	for _, it := range items {
		m := it.(map[string]any)
		if m["type"] == "mls.commit.v1" {
			found = true
			if m["enc"] != "mls" {
				t.Errorf("enc des Commit-Ereignisses: %v", m["enc"])
			}
		}
	}
	if !found {
		t.Fatal("kein mls.commit.v1-Ereignis gefunden")
	}
}

func TestMLSCommitEpochConflict(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Geheim", "private")
	e.setMLSEnabled(room, true)
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied anna hinzufügen: %d %s", r.Code, r.Body)
	}
	e.registerDeviceWithKey(anna, "annas Handy", randBytes(t, ed25519.PublicKeySize))

	if r := e.mlsCommit(anna, room, 0, minimalMLSCommit(room), nil); r.Code != 200 {
		t.Fatalf("erster Commit: %d %s", r.Code, r.Body)
	}
	// Wieder gegen Epoche 0: Ein anderer (hier: sie selbst) war schneller -> 409 epoch_conflict,
	// current_epoch im Fehlerkörper (Vertrag Abschnitt 2).
	r := e.mlsCommit(anna, room, 0, minimalMLSCommit(room), nil)
	if r.Code != 409 || r.errCode() != "epoch_conflict" {
		t.Fatalf("zweiter Commit auf alter Epoche: %d %s", r.Code, r.Body)
	}
	if cur, _ := r.json()["current_epoch"].(float64); cur != 1 {
		t.Fatalf("current_epoch im Konflikt: %v", r.json())
	}
}

// TestMLSCommitConcurrentSameEpoch: 20 gleichzeitige Commits auf derselben Epoche (Vertrag Abschnitt
// 7: "genau einer bekommt 200, der andere 409 epoch_conflict").
func TestMLSCommitConcurrentSameEpoch(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Geheim", "private")
	e.setMLSEnabled(room, true)
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied anna hinzufügen: %d %s", r.Code, r.Body)
	}
	e.registerDeviceWithKey(anna, "annas Handy", randBytes(t, ed25519.PublicKeySize))

	const n = 20
	var wg sync.WaitGroup
	codes := make([]int, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i] = e.mlsCommit(anna, room, 0, minimalMLSCommit(room), nil).Code
		}(i)
	}
	wg.Wait()
	oks, conflicts := 0, 0
	for _, c := range codes {
		switch c {
		case 200:
			oks++
		case 409:
			conflicts++
		default:
			t.Errorf("unerwarteter Code: %d", c)
		}
	}
	if oks != 1 || conflicts != n-1 {
		t.Fatalf("genau 1x 200 und %dx 409 erwartet, war %dx 200 und %dx 409", n-1, oks, conflicts)
	}
}

func TestMLSCommitMalformedRejectedEpochUnchanged(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Geheim", "private")
	e.setMLSEnabled(room, true)
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied anna hinzufügen: %d %s", r.Code, r.Body)
	}
	e.registerDeviceWithKey(anna, "annas Handy", randBytes(t, ed25519.PublicKeySize))

	// Falsche Form (kein lesbarer Commit): 400 invalid_input, current_epoch bleibt unverändert (hier:
	// die Gruppe existiert noch gar nicht).
	r := e.mlsCommit(anna, room, 0, []byte("das ist kein MLSMessage"), nil)
	if r.Code != 400 {
		t.Fatalf("verunstalteter Commit: %d %s", r.Code, r.Body)
	}
	// Ein echter Commit auf Epoche 0 geht danach noch durch - die fehlgeschlagene Anfrage hat nichts verändert.
	if r := e.mlsCommit(anna, room, 0, minimalMLSCommit(room), nil); r.Code != 200 {
		t.Fatalf("Commit nach verunstalteter Anfrage: %d %s", r.Code, r.Body)
	}

	// group_id passt nicht zum Raum.
	r = e.mlsCommit(anna, room, 1, minimalMLSPrivate("!anderer-raum:a.example.org", 1, 3), nil)
	if r.Code != 400 {
		t.Fatalf("falsche group_id: %d %s", r.Code, r.Body)
	}
	// Eine Anwendungsnachricht (content_type application) ist kein Commit.
	r = e.mlsCommit(anna, room, 1, minimalMLSPrivate(room, 1, 1), nil)
	if r.Code != 400 {
		t.Fatalf("application statt commit: %d %s", r.Code, r.Body)
	}
	// Epoche im Commit-Kopf passt nicht zu epoch der Anfrage.
	r = e.mlsCommit(anna, room, 1, minimalMLSPrivate(room, 5, 3), nil)
	if r.Code != 400 || r.errCode() != "invalid_input" {
		t.Fatalf("Epoche im Kopf ungleich Anfrage: %d %s", r.Code, r.Body)
	}
	// Nach all den abgelehnten Versuchen steht die Gruppe weiter auf Epoche 1.
	r = e.mlsCommit(anna, room, 0, minimalMLSCommit(room), nil)
	if cur, _ := r.json()["current_epoch"].(float64); r.Code != 409 || cur != 1 {
		t.Fatalf("Epoche nach abgelehnten Versuchen: %d %s", r.Code, r.Body)
	}
}

func TestMLSCommitRequiresDevice(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Geheim", "private")
	e.setMLSEnabled(room, true)
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied anna hinzufügen: %d %s", r.Code, r.Body)
	}
	// Kein Gerät registriert: 403 device_required (Vertrag Abschnitt 2, wie S1 Endpunkt 3).
	r := e.mlsCommit(anna, room, 0, minimalMLSCommit(room), nil)
	if r.Code != 403 || r.errCode() != "device_required" {
		t.Fatalf("ohne Gerät: %d %s", r.Code, r.Body)
	}
}

func TestMLSCommitRequiresMLSEnabled(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Normal", "private") // mls_enabled bleibt false (Vorgabe)
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied anna hinzufügen: %d %s", r.Code, r.Body)
	}
	e.registerDeviceWithKey(anna, "annas Handy", randBytes(t, ed25519.PublicKeySize))

	r := e.mlsCommit(anna, room, 0, minimalMLSCommit(room), nil)
	if r.Code != 400 || r.errCode() != "encryption_not_enabled" {
		t.Fatalf("Raum ohne mls_enabled: %d %s", r.Code, r.Body)
	}
}

func TestMLSCommitWelcomeStoredForDevice(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")
	room := e.createRoom(owner, "Geheim", "private")
	e.setMLSEnabled(room, true)
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied anna hinzufügen: %d %s", r.Code, r.Body)
	}
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/bob", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied bob hinzufügen: %d %s", r.Code, r.Body)
	}
	e.registerDeviceWithKey(anna, "annas Handy", randBytes(t, ed25519.PublicKeySize))
	bobDevice := e.registerDeviceWithKey(bob, "bobs Handy", randBytes(t, ed25519.PublicKeySize))

	welcome := minimalMLSWelcome()
	r := e.mlsCommit(anna, room, 0, minimalMLSCommit(room), []map[string]any{
		{"device_id": b64(bobDevice), "welcome": base64.RawURLEncoding.EncodeToString(welcome)},
	})
	if r.Code != 200 {
		t.Fatalf("Commit mit Welcome: %d %s", r.Code, r.Body)
	}

	var n int
	if err := e.db.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM mls_welcomes WHERE device_id = $1 AND claimed_at IS NULL`, []byte(bobDevice)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("abgelegte, nicht abgeholte Welcomes für bobs Gerät: %d", n)
	}
}

// ---- Backend Teil B (Vertrag M2 S2, Abschnitte 1/2/3/4/7) ----

// mlsSend sendet eine verschlüsselte Nachricht/Bearbeitung/Löschung über HTTP.
func (e *env) mlsSend(c *http.Cookie, room, typ string, content map[string]any, txn string) resp {
	e.t.Helper()
	return e.do("POST", "/api/v1/rooms/"+room+"/events", map[string]any{
		"type": typ, "enc": "mls", "content": content, "txn_id": txn,
	}, c)
}

// ciphertextB64 baut eine formgültige, verschlüsselte Anwendungsnachricht (content_type=application)
// für den gegebenen Raum und die gegebene Epoche, base64url-kodiert wie im Vertrag verlangt.
func ciphertextB64(room string, epoch uint64) string {
	return base64.RawURLEncoding.EncodeToString(minimalMLSPrivate(room, epoch, 1))
}

// TestDMOpenSetsMLSEnabledWhenBothHaveDevices: Vertrag Abschnitt 4 — eine NEUE DM ist verschlüsselt,
// wenn beim Anlegen beide Konten mindestens ein registriertes, nicht widerrufenes Gerät haben.
func TestDMOpenSetsMLSEnabledWhenBothHaveDevices(t *testing.T) {
	e := newEnv(t)
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")
	e.registerDeviceWithKey(anna, "annas Handy", randBytes(t, ed25519.PublicKeySize))
	e.registerDeviceWithKey(bob, "bobs Handy", randBytes(t, ed25519.PublicKeySize))

	// Ohne Wunsch des Clients bleibt die DM Klartext, auch wenn beide Geräte haben (ältere Clients).
	if r := e.do("PUT", "/api/v1/dm/anna", nil, bob); r.Code != 201 || r.json()["room"].(map[string]any)["mls_enabled"] == true {
		t.Fatalf("ohne ?e2e=1 darf keine verschlüsselte DM entstehen: %s", r.Body)
	}
	cora := e.account(accounts.RoleMember, "cora")
	e.registerDeviceWithKey(cora, "coras Handy", randBytes(t, ed25519.PublicKeySize))
	r := e.do("PUT", "/api/v1/dm/cora?e2e=1", nil, anna)
	if r.Code != 201 {
		t.Fatalf("DM anlegen: %d %s", r.Code, r.Body)
	}
	room := r.json()["room"].(map[string]any)
	if mls, _ := room["mls_enabled"].(bool); !mls {
		t.Fatalf("mls_enabled müsste true sein, wenn beide Konten ein Gerät haben: %v", room)
	}
}

// TestDMOpenWithoutDeviceStaysPlaintext: fehlt einem Konto ein Gerät, bleibt die DM Klartext
// (Vertrag Abschnitt 1 "Entscheidung — kein Gerät beim Empfänger" / Abschnitt 4).
func TestDMOpenWithoutDeviceStaysPlaintext(t *testing.T) {
	e := newEnv(t)
	anna := e.account(accounts.RoleMember, "anna")
	e.account(accounts.RoleMember, "bob") // kein Gerät für bob
	e.registerDeviceWithKey(anna, "annas Handy", randBytes(t, ed25519.PublicKeySize))

	r := e.do("PUT", "/api/v1/dm/bob?e2e=1", nil, anna)
	if r.Code != 201 {
		t.Fatalf("DM anlegen: %d %s", r.Code, r.Body)
	}
	room := r.json()["room"].(map[string]any)
	if mls, _ := room["mls_enabled"].(bool); mls {
		t.Fatalf("mls_enabled müsste false sein, wenn ein Konto kein Gerät hat: %v", room)
	}
}

// TestDMOpenExistingUnchanged: eine BESTEHENDE DM (vor S2 angelegt bzw. ohne Geräte zum Zeitpunkt der
// Anlage) bleibt für immer Klartext, auch wenn später beide Konten Geräte registrieren (Vertrag
// Abschnitt 4: "diese Scheibe schreibt sie nicht um").
func TestDMOpenExistingUnchanged(t *testing.T) {
	e := newEnv(t)
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")

	// Erstanlage ohne Geräte: Klartext.
	first := e.do("PUT", "/api/v1/dm/bob", nil, anna)
	if mls, _ := first.json()["room"].(map[string]any)["mls_enabled"].(bool); mls {
		t.Fatalf("Erstanlage ohne Geräte müsste Klartext sein: %v", first.json())
	}

	// Jetzt registrieren beide ein Gerät und öffnen die DM erneut: bleibt Klartext (derselbe Raum).
	e.registerDeviceWithKey(anna, "annas Handy", randBytes(t, ed25519.PublicKeySize))
	e.registerDeviceWithKey(bob, "bobs Handy", randBytes(t, ed25519.PublicKeySize))
	again := e.do("PUT", "/api/v1/dm/bob?e2e=1", nil, anna)
	if again.Code != 200 {
		t.Fatalf("erneutes Öffnen: %d %s", again.Code, again.Body)
	}
	if mls, _ := again.json()["room"].(map[string]any)["mls_enabled"].(bool); mls {
		t.Fatalf("bestehende DM darf nachträglich nicht verschlüsselt werden: %v", again.json())
	}
}

// TestSendMLSMessageAcceptedAndStored: eine formgültige, verschlüsselte Nachricht auf der aktuellen
// Epoche wird angenommen und mit enc="mls" gespeichert (Vertrag Abschnitt 3).
func TestSendMLSMessageAcceptedAndStored(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Geheim", "private")
	e.setMLSEnabled(room, true)
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied: %d %s", r.Code, r.Body)
	}
	e.registerDeviceWithKey(anna, "annas Handy", randBytes(t, ed25519.PublicKeySize))
	e.registerDeviceWithKey(owner, "chefs Handy", randBytes(t, ed25519.PublicKeySize))

	// Erst einen Commit, damit die Gruppe existiert (current_epoch=0 -> 1).
	if r := e.mlsCommit(anna, room, 0, minimalMLSCommit(room), nil); r.Code != 200 {
		t.Fatalf("Commit: %d %s", r.Code, r.Body)
	}

	r := e.mlsSend(anna, room, "chat.message.v1", map[string]any{"ciphertext": ciphertextB64(room, 1)}, "m1")
	if r.Code != 201 {
		t.Fatalf("mls-Nachricht senden: %d %s", r.Code, r.Body)
	}
	ev := r.json()["event"].(map[string]any)
	if ev["enc"] != "mls" {
		t.Fatalf("enc der gespeicherten Nachricht: %v", ev)
	}
	if _, ok := ev["content"].(map[string]any)["ciphertext"]; !ok {
		t.Fatalf("content.ciphertext fehlt: %v", ev)
	}
}

// TestSendPlaintextRejectedInMLSRoom: Vertrag Abschnitt 4 "kein stilles Zurückfallen" — ein
// mls_enabled-Raum lehnt enc="clear" ab.
func TestSendPlaintextRejectedInMLSRoom(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Geheim", "private")
	e.setMLSEnabled(room, true)

	r := e.send(owner, room, "x", "t1")
	if r.Code != 400 || r.errCode() != "encryption_required" {
		t.Fatalf("Klartext in mls-Raum: %d %s", r.Code, r.Body)
	}
}

// TestSendMLSRejectedInPlaintextRoom: umgekehrt lehnt ein normaler Raum enc="mls" ab.
func TestSendMLSRejectedInPlaintextRoom(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Normal", "private")
	e.registerDeviceWithKey(owner, "chefs Handy", randBytes(t, ed25519.PublicKeySize))

	r := e.mlsSend(owner, room, "chat.message.v1", map[string]any{"ciphertext": ciphertextB64(room, 0)}, "t1")
	if r.Code != 400 || r.errCode() != "encryption_not_enabled" {
		t.Fatalf("mls in Klartext-Raum: %d %s", r.Code, r.Body)
	}
}

// TestSendMLSMessageStaleEpochConflict: Vertrag Abschnitt 3 "Epoche auch bei Nachrichten" — eine
// Nachricht mit veralteter Epoche bekommt 409 epoch_conflict mit current_epoch.
func TestSendMLSMessageStaleEpochConflict(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Geheim", "private")
	e.setMLSEnabled(room, true)
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied: %d %s", r.Code, r.Body)
	}
	e.registerDeviceWithKey(anna, "annas Handy", randBytes(t, ed25519.PublicKeySize))

	if r := e.mlsCommit(anna, room, 0, minimalMLSCommit(room), nil); r.Code != 200 {
		t.Fatalf("Commit: %d %s", r.Code, r.Body)
	}
	// current_epoch ist jetzt 1; eine Nachricht mit epoch=0 im Kopf ist veraltet.
	r := e.mlsSend(anna, room, "chat.message.v1", map[string]any{"ciphertext": ciphertextB64(room, 0)}, "m1")
	if r.Code != 409 || r.errCode() != "epoch_conflict" {
		t.Fatalf("veraltete Epoche: %d %s", r.Code, r.Body)
	}
	if cur, _ := r.json()["current_epoch"].(float64); cur != 1 {
		t.Fatalf("current_epoch im Konflikt: %v", r.json())
	}
}

// TestSendMLSWrongShapeRejected: Ein Commit im Nachrichtenweg, eine fremde group_id und Müll werden
// abgelehnt; danach geht eine korrekte Nachricht durch (nichts wurde gespeichert oder verschoben).
func TestSendMLSWrongShapeRejected(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Geheim", "private")
	e.setMLSEnabled(room, true)
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied: %d %s", r.Code, r.Body)
	}
	e.registerDeviceWithKey(anna, "annas Handy", randBytes(t, ed25519.PublicKeySize))
	if r := e.mlsCommit(anna, room, 0, minimalMLSCommit(room), nil); r.Code != 200 {
		t.Fatalf("Commit: %d %s", r.Code, r.Body)
	}
	for name, ct := range map[string]string{
		"commit statt application": base64.RawURLEncoding.EncodeToString(minimalMLSPrivate(room, 1, 3)),
		"fremde group_id":          ciphertextB64("!anderer:a.example.org", 1),
		"kein MLS":                 base64.RawURLEncoding.EncodeToString([]byte("geheimer Text 4711")),
	} {
		if r := e.mlsSend(anna, room, "chat.message.v1", map[string]any{"ciphertext": ct}, "x-"+name); r.Code != 400 {
			t.Errorf("%s: %d %s", name, r.Code, r.Body)
		}
	}
	if r := e.mlsSend(anna, room, "chat.message.v1", map[string]any{"ciphertext": ciphertextB64(room, 1)}, "ok"); r.Code != 201 {
		t.Fatalf("korrekte Nachricht danach: %d %s", r.Code, r.Body)
	}
}

// TestMLSWelcomesClaimedExactlyOnce: Vertrag Abschnitt 2/7 — Welcomes werden je Gerät genau einmal
// über GET …/mls/welcomes ausgeliefert.
func TestMLSWelcomesClaimedExactlyOnce(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")
	room := e.createRoom(owner, "Geheim", "private")
	e.setMLSEnabled(room, true)
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied anna: %d %s", r.Code, r.Body)
	}
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/bob", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied bob: %d %s", r.Code, r.Body)
	}
	e.registerDeviceWithKey(anna, "annas Handy", randBytes(t, ed25519.PublicKeySize))
	bobDevice := e.registerDeviceWithKey(bob, "bobs Handy", randBytes(t, ed25519.PublicKeySize))

	welcome := minimalMLSWelcome()
	if r := e.mlsCommit(anna, room, 0, minimalMLSCommit(room), []map[string]any{
		{"device_id": b64(bobDevice), "welcome": base64.RawURLEncoding.EncodeToString(welcome)},
	}); r.Code != 200 {
		t.Fatalf("Commit mit Welcome: %d %s", r.Code, r.Body)
	}

	first := e.do("GET", "/api/v1/rooms/"+room+"/mls/welcomes", nil, bob)
	if first.Code != 200 {
		t.Fatalf("erstes Abholen: %d %s", first.Code, first.Body)
	}
	ws, _ := first.json()["welcomes"].([]any)
	if len(ws) != 1 {
		t.Fatalf("erwarte genau ein Welcome, bekam: %v", ws)
	}
	w := ws[0].(map[string]any)
	if ep, _ := w["epoch"].(float64); ep != 1 {
		t.Fatalf("epoch des Welcomes: %v", w)
	}
	if w["welcome"] != base64.RawURLEncoding.EncodeToString(welcome) {
		t.Fatalf("welcome-Inhalt: %v", w)
	}

	// Zweites Mal: leer (kein erneutes Ausliefern).
	second := e.do("GET", "/api/v1/rooms/"+room+"/mls/welcomes", nil, bob)
	if second.Code != 200 {
		t.Fatalf("zweites Abholen: %d %s", second.Code, second.Body)
	}
	ws2, _ := second.json()["welcomes"].([]any)
	if len(ws2) != 0 {
		t.Fatalf("zweites Abholen müsste leer sein, bekam: %v", ws2)
	}
}

// TestMLSWelcomesViaE2EEndpointWithoutRoom: GET /api/v1/e2e/welcomes liefert dieselben Welcomes ohne
// Raumbezug, zusätzlich mit room_id je Eintrag (Vertrag Abschnitt 2 "Abholen ohne Raumkennung").
func TestMLSWelcomesViaE2EEndpointWithoutRoom(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")
	room := e.createRoom(owner, "Geheim", "private")
	e.setMLSEnabled(room, true)
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied anna: %d %s", r.Code, r.Body)
	}
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/bob", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied bob: %d %s", r.Code, r.Body)
	}
	e.registerDeviceWithKey(anna, "annas Handy", randBytes(t, ed25519.PublicKeySize))
	bobDevice := e.registerDeviceWithKey(bob, "bobs Handy", randBytes(t, ed25519.PublicKeySize))

	welcome := minimalMLSWelcome()
	if r := e.mlsCommit(anna, room, 0, minimalMLSCommit(room), []map[string]any{
		{"device_id": b64(bobDevice), "welcome": base64.RawURLEncoding.EncodeToString(welcome)},
	}); r.Code != 200 {
		t.Fatalf("Commit mit Welcome: %d %s", r.Code, r.Body)
	}

	r := e.do("GET", "/api/v1/e2e/welcomes", nil, bob)
	if r.Code != 200 {
		t.Fatalf("Abholen ohne Raumbezug: %d %s", r.Code, r.Body)
	}
	ws, _ := r.json()["welcomes"].([]any)
	if len(ws) != 1 {
		t.Fatalf("erwarte genau ein Welcome, bekam: %v", ws)
	}
	w := ws[0].(map[string]any)
	if w["room_id"] != room {
		t.Fatalf("room_id im Eintrag: %v", w)
	}

	// Nach dem Abholen auch über den raumbezogenen Weg leer (dieselbe Tabelle).
	again := e.do("GET", "/api/v1/rooms/"+room+"/mls/welcomes", nil, bob)
	ws2, _ := again.json()["welcomes"].([]any)
	if len(ws2) != 0 {
		t.Fatalf("nach Abholen über /e2e/welcomes müsste /mls/welcomes leer sein: %v", ws2)
	}
}

// TestMLSWelcomeWSWakeup: Vertrag Abschnitt 2 — nach einem Commit mit Welcome bekommt das
// betroffene, gerade verbundene Gerät sofort mls.welcome (room_id, epoch, kein Chiffrat).
func TestMLSWelcomeWSWakeup(t *testing.T) {
	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")
	room := e.createRoom(owner, "Geheim", "private")
	e.setMLSEnabled(room, true)
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied anna: %d %s", r.Code, r.Body)
	}
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/bob", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied bob: %d %s", r.Code, r.Body)
	}
	e.registerDeviceWithKey(anna, "annas Handy", randBytes(t, ed25519.PublicKeySize))
	bobDevice := e.registerDeviceWithKey(bob, "bobs Handy", randBytes(t, ed25519.PublicKeySize))

	// bob verbindet sich (seine WS-Sitzung ist jetzt an sein Gerät gebunden).
	bobWS := e.open(bob)

	welcome := minimalMLSWelcome()
	if r := e.mlsCommit(anna, room, 0, minimalMLSCommit(room), []map[string]any{
		{"device_id": b64(bobDevice), "welcome": base64.RawURLEncoding.EncodeToString(welcome)},
	}); r.Code != 200 {
		t.Fatalf("Commit mit Welcome: %d %s", r.Code, r.Body)
	}

	m, before := bobWS.until("mls.welcome", 2*time.Second)
	if m["room_id"] != room {
		t.Fatalf("falscher Raum gemeldet: %v (davor: %v)", m, before)
	}
	if ep, _ := m["epoch"].(float64); ep != 1 {
		t.Fatalf("falsche Epoche gemeldet: %v", m)
	}
	if _, has := m["welcome"]; has {
		t.Fatalf("Weckruf darf kein Chiffrat enthalten: %v", m)
	}
}

// TestMLSWelcomeWSWakeupOnlyTargetDevice: eine unbeteiligte, verbundene Sitzung (anderes Gerät)
// bekommt den Weckruf NICHT (Vertrag: "an das betroffene … Gerät").
func TestMLSWelcomeWSWakeupOnlyTargetDevice(t *testing.T) {
	e := newWSEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")
	bystander := e.account(accounts.RoleMember, "carla")
	room := e.createRoom(owner, "Geheim", "private")
	e.setMLSEnabled(room, true)
	for _, u := range []string{"anna", "bob"} {
		if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/"+u, nil, owner); r.Code != 204 {
			t.Fatalf("Mitglied %s: %d %s", u, r.Code, r.Body)
		}
	}
	e.registerDeviceWithKey(anna, "annas Handy", randBytes(t, ed25519.PublicKeySize))
	bobDevice := e.registerDeviceWithKey(bob, "bobs Handy", randBytes(t, ed25519.PublicKeySize))
	e.registerDeviceWithKey(bystander, "carlas Handy", randBytes(t, ed25519.PublicKeySize))

	bystanderWS := e.open(bystander)

	welcome := minimalMLSWelcome()
	if r := e.mlsCommit(anna, room, 0, minimalMLSCommit(room), []map[string]any{
		{"device_id": b64(bobDevice), "welcome": base64.RawURLEncoding.EncodeToString(welcome)},
	}); r.Code != 200 {
		t.Fatalf("Commit mit Welcome: %d %s", r.Code, r.Body)
	}

	// carla (unbeteiligt) bekommt binnen kurzer Zeit kein mls.welcome.
	if m, err := bystanderWS.tryNext(300 * time.Millisecond); err == nil {
		t.Fatalf("unbeteiligte Sitzung hätte nichts bekommen dürfen: %v", m)
	}
}

// TestMLSUnreadCountsEncryptedMessages: Vertrag Abschnitt 3 "Der Ungelesen-Zähler bleibt … zählt jede
// nicht gelöschte chat.message.v1 … unabhängig von enc".
func TestMLSUnreadCountsEncryptedMessages(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	room := e.createRoom(owner, "Geheim", "private")
	e.setMLSEnabled(room, true)
	if r := e.do("PUT", "/api/v1/rooms/"+room+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied: %d %s", r.Code, r.Body)
	}
	e.registerDeviceWithKey(anna, "annas Handy", randBytes(t, ed25519.PublicKeySize))
	e.registerDeviceWithKey(owner, "chefs Handy", randBytes(t, ed25519.PublicKeySize))

	if r := e.mlsCommit(anna, room, 0, minimalMLSCommit(room), nil); r.Code != 200 {
		t.Fatalf("Commit: %d %s", r.Code, r.Body)
	}
	if r := e.mlsSend(anna, room, "chat.message.v1", map[string]any{"ciphertext": ciphertextB64(room, 1)}, "m1"); r.Code != 201 {
		t.Fatalf("mls-Nachricht senden: %d %s", r.Code, r.Body)
	}

	rooms := e.do("GET", "/api/v1/rooms", nil, owner)
	if rooms.Code != 200 {
		t.Fatalf("Räume lesen: %d %s", rooms.Code, rooms.Body)
	}
	list, _ := rooms.json()["rooms"].([]any)
	found := false
	for _, it := range list {
		m := it.(map[string]any)
		if m["room_id"] == room {
			found = true
			if n, _ := m["unread"].(float64); n != 1 {
				t.Fatalf("unread müsste 1 sein (die mls-Nachricht von anna), war: %v", m)
			}
		}
	}
	if !found {
		t.Fatal("Raum nicht in der Liste gefunden")
	}
}

// TestMLSPlaintextNotInDatabaseDump: Vertrag Abschnitt 7 — nach dem Senden einer mls-Nachricht,
// deren Ciphertext die Bytes "geheimer Text 4711" NICHT enthält, findet pg_dump der Testdatenbank den
// Klartext nicht. Gegenprobe: in einem Klartext-Raum findet pg_dump ihn.
func TestMLSPlaintextNotInDatabaseDump(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")
	secretRoom := e.createRoom(owner, "Geheim", "private")
	e.setMLSEnabled(secretRoom, true)
	if r := e.do("PUT", "/api/v1/rooms/"+secretRoom+"/members/anna", nil, owner); r.Code != 204 {
		t.Fatalf("Mitglied: %d %s", r.Code, r.Body)
	}
	e.registerDeviceWithKey(anna, "annas Handy", randBytes(t, ed25519.PublicKeySize))

	if r := e.mlsCommit(anna, secretRoom, 0, minimalMLSCommit(secretRoom), nil); r.Code != 200 {
		t.Fatalf("Commit: %d %s", r.Code, r.Body)
	}
	const secret = "geheimer Text 4711"
	// Der "Ciphertext" ist hier nur formgültig (keine echte MLS-Verschlüsselung in diesem Test); der
	// Vertrag verlangt lediglich, dass das, was in der Datenbank landet, den Klartext nicht enthält —
	// erfüllt, weil der Server den Text selbst nie zu sehen bekommt, nur die formgeprüften Bytes.
	if r := e.mlsSend(anna, secretRoom, "chat.message.v1", map[string]any{"ciphertext": ciphertextB64(secretRoom, 1)}, "m1"); r.Code != 201 {
		t.Fatalf("mls-Nachricht senden: %d %s", r.Code, r.Body)
	}

	// Hauptaussage: Nach der mls-Nachricht steht der Text nirgends in der Datenbank.
	if dump := e.pgDump(t); strings.Contains(dump, secret) {
		t.Fatal("Klartext steht nach einer mls-Nachricht im Dump")
	}

	// Gegenprobe: Erst eine Klartext-Nachricht mit demselben Text macht ihn im Dump sichtbar. Ohne
	// diese Gegenprobe könnte ein kaputter Dump (leer, falsches Schema) die Hauptaussage vortäuschen.
	plainRoom := e.createRoom(owner, "Normal", "private")
	if r := e.send(owner, plainRoom, secret, "p1"); r.Code != 201 {
		t.Fatalf("Klartext-Nachricht senden: %d %s", r.Code, r.Body)
	}
	if dump := e.pgDump(t); !strings.Contains(dump, secret) {
		t.Fatal("Gegenprobe fehlgeschlagen: der Klartext-Raum müsste den Text im Dump zeigen")
	}
}

// pgDump zieht einen Textdump der aktuellen Testdatenbank (eigenes Schema je Test, dbtest.NewSchema)
// über pg_dump, wie das bestehende Muster aus M2 S1 (privater Schlüssel nie in der Datenbank).
func (e *env) pgDump(t *testing.T) string {
	t.Helper()
	cfg := e.db.Pool.Config().ConnConfig
	schema := cfg.RuntimeParams["search_path"]
	args := []string{"-h", cfg.Host, "-p", strconv.Itoa(int(cfg.Port)), "-U", cfg.User, "-d", cfg.Database, "-n", schema, "--data-only"}
	cmd := exec.Command("pg_dump", args...)
	// Passwort aus SPEAKEASY_TEST_DATABASE_URL (in der CI gesetzt), lokal per Socket ohne Passwort.
	cmd.Env = append(os.Environ(), "PGPASSWORD="+cfg.Password)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pg_dump: %v\n%s", err, out)
	}
	return string(out)
}
