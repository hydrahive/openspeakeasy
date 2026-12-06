package httpapi

// Tests für die Drosselung je Konto (Prüfbericht M1).

import (
	"net/http"
	"testing"
	"time"

	"shipit-connect/internal/accounts"
	"shipit-connect/internal/config"
)

// TestMessageRateLimitReturns429 beschränkt die Rate für Nachrichten auf 2/s mit Puffer 2: Zwei
// Nachrichten gelingen sofort (Puffer), die dritte wird mit 429 und Retry-After abgelehnt.
//
// GEGENPROBE: den Aufruf von rateLimitedHTTP in rooms.go (POST /events) entfernen -> der Test muss
// scheitern, weil dann auch die dritte Nachricht mit 201 angenommen wird.
func TestMessageRateLimitReturns429(t *testing.T) {
	e := newEnvWith(t, func(c *config.Config) {
		c.RateMessagesPerSec = 2
		c.RateMessagesBurst = 2
	})
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")

	for i := 0; i < 2; i++ {
		r := e.do("POST", "/api/v1/rooms/"+room+"/events", map[string]any{"type": "chat.message.v1", "content": map[string]string{"body": "x"}, "txn_id": "t" + string(rune('a'+i))}, owner)
		if r.Code != http.StatusCreated {
			t.Fatalf("Nachricht %d sollte angenommen werden: %d %s", i, r.Code, r.Body.String())
		}
	}
	r := e.do("POST", "/api/v1/rooms/"+room+"/events", map[string]any{"type": "chat.message.v1", "content": map[string]string{"body": "x"}, "txn_id": "t3"}, owner)
	if r.Code != http.StatusTooManyRequests {
		t.Fatalf("dritte Nachricht sollte 429 bekommen: %d %s", r.Code, r.Body.String())
	}
	if r.errCode() != "rate_limited" {
		t.Fatalf("erwarte code rate_limited, bekam %s", r.errCode())
	}
	if r.Result().Header.Get("Retry-After") == "" {
		t.Fatal("erwarte Kopfzeile Retry-After")
	}
}

// TestUploadRateLimitReturns429 analog für Uploads.
func TestUploadRateLimitReturns429(t *testing.T) {
	e := newEnvWith(t, func(c *config.Config) {
		c.RateUploadsPerSec = 1
		c.RateUploadsBurst = 1
	})
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")

	r1 := e.upload(owner, room, "a.bin", []byte("hallo"))
	if r1.Code != http.StatusCreated {
		t.Fatalf("erster Upload sollte gelingen: %d %s", r1.Code, r1.Body.String())
	}
	r2 := e.upload(owner, room, "b.bin", []byte("welt"))
	if r2.Code != http.StatusTooManyRequests {
		t.Fatalf("zweiter Upload sollte 429 bekommen: %d %s", r2.Code, r2.Body.String())
	}
	if r2.errCode() != "rate_limited" {
		t.Fatalf("erwarte code rate_limited, bekam %s", r2.errCode())
	}
}

// TestCallStartRateLimitReturnsRateLimited drosselt call_start über den WebSocket (Fehlercode statt
// HTTP-Status, da der Echtzeit-Kanal keine HTTP-Antwort ist).
//
// GEGENPROBE: die Prüfung in ws_calls.go callStart entfernen -> der Test muss scheitern, weil dann
// jeder Anrufversuch ein ack statt eines rate_limited-Fehlers bekommt.
func TestCallStartRateLimitReturnsRateLimited(t *testing.T) {
	e := newWSEnvWith(t, func(c *config.Config) {
		c.RateCallsPerSec = 1.0 / 3
		c.RateCallsBurst = 1
	})
	anna := e.account(accounts.RoleMember, "anna")
	bob := e.account(accounts.RoleMember, "bob")
	carl := e.account(accounts.RoleMember, "carl")
	a := e.open(anna)
	e.open(bob)
	e.open(carl)

	a.send(map[string]any{"type": "call_start", "id": "c1", "username": "bob"})
	first := a.next(2 * time.Second)
	if first["type"] != "ack" {
		t.Fatalf("erster Anrufversuch sollte gelingen (Puffer 1): %v", first)
	}
	// Anruf sofort wieder auflegen, damit der zweite Versuch nicht an "schon in einem Anruf" scheitert,
	// sondern wirklich an der Drosselung.
	callID, _ := first["call"].(map[string]any)["call_id"].(string)
	a.send(map[string]any{"type": "call_hangup", "id": "h1", "call_id": callID})
	a.until("ack", 2*time.Second) // call_state (an sich selbst) und ack des Hangup abwarten

	a.send(map[string]any{"type": "call_start", "id": "c2", "username": "carl"})
	second := a.next(2 * time.Second)
	if second["type"] != "error" || second["code"] != "rate_limited" {
		t.Fatalf("zweiter Anrufversuch sollte rate_limited bekommen: %v", second)
	}
}

// TestMessageRateLimitDoesNotBlockNormalChatting stellt sicher, dass der Standard-Puffer (20)
// normales, schnelles Tippen (mehrere Nachrichten kurz hintereinander) nicht stört — die Auflage aus
// dem Auftrag ("5–30 Tester, normales Chatten darf nicht gestört werden").
func TestMessageRateLimitDoesNotBlockNormalChatting(t *testing.T) {
	e := newEnv(t) // Standardwerte: 5/s, Puffer 20
	owner := e.account(accounts.RoleOwner, "chef")
	room := e.createRoom(owner, "Allgemein", "community")

	for i := 0; i < 15; i++ {
		r := e.do("POST", "/api/v1/rooms/"+room+"/events", map[string]any{"type": "chat.message.v1", "content": map[string]string{"body": "x"}, "txn_id": "burst" + string(rune('a'+i))}, owner)
		if r.Code != http.StatusCreated {
			t.Fatalf("Nachricht %d (innerhalb des Standard-Puffers) sollte nicht gedrosselt werden: %d %s", i, r.Code, r.Body.String())
		}
	}
}
