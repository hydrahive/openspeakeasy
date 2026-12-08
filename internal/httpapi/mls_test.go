package httpapi

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"net/http"
	"sync"
	"testing"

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
