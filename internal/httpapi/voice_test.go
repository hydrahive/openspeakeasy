package httpapi

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/calls"
	"openspeakeasy/internal/voice"
)

// M3 Scheibe 1 (Offene Sprachkanäle), Vertrag docs/entwicklung/m3-s1-vertrag.md, Abschnitt 6
// (Go-Teil httpapi/WS): Kanal anlegen, voice_join legt Medien-Sitzung an, zweiter Beitritt teilt
// sie, letzter voice_leave beendet sie; ein Konto nur in einem Gespräch; voice_participants an
// Zuschauer; Drosselung voice_state; 26. Teilnehmer 409/voice_full; Gnadenfrist.

// createVoiceRoom legt einen Sprachkanal an (community, kind=voice) und liefert die room_id.
func (e *env) createVoiceRoom(c *http.Cookie, name string) string {
	e.t.Helper()
	r := e.do("POST", "/api/v1/rooms", map[string]any{"name": name, "visibility": "community", "kind": "voice"}, c)
	if r.Code != 201 {
		e.t.Fatalf("Sprachkanal anlegen: %d %s", r.Code, r.Body)
	}
	return r.json()["room"].(map[string]any)["room_id"].(string)
}

func TestVoiceCreateChannelOnlyCommunityAndOwner(t *testing.T) {
	e, _ := newCallEnv(t, calls.Config{})
	owner := e.account(accounts.RoleOwner, "chef")
	member := e.account(accounts.RoleMember, "anna")

	if r := e.do("POST", "/api/v1/rooms", map[string]any{"name": "X", "visibility": "community", "kind": "voice"}, member); r.Code != 403 {
		t.Fatalf("Mitglied darf keinen Sprachkanal anlegen: %d %s", r.Code, r.Body)
	}
	if r := e.do("POST", "/api/v1/rooms", map[string]any{"name": "X", "visibility": "private", "kind": "voice"}, owner); r.Code != 400 || r.errCode() != "invalid_input" {
		t.Fatalf("privater Sprachkanal: %d %s", r.Code, r.Body)
	}
	if r := e.do("POST", "/api/v1/rooms", map[string]any{"name": "Lounge", "visibility": "community", "kind": "voice"}, owner); r.Code != 201 {
		t.Fatalf("Sprachkanal anlegen: %d %s", r.Code, r.Body)
	}
}

func TestVoiceJoinOpensSessionAndAcks(t *testing.T) {
	e, fm := newCallEnv(t, calls.Config{})
	owner := e.account(accounts.RoleOwner, "chef")
	roomID := e.createVoiceRoom(owner, "Lounge")

	a := e.open(owner)
	a.send(map[string]any{"type": "voice_join", "id": "j1", "room_id": roomID})
	ack, _ := a.until("ack", 5*time.Second)
	if ack["room_id"] != roomID {
		t.Fatalf("voice_join ack: %v", ack)
	}
	tok, _ := a.until("media_token", 5*time.Second)
	if tok["session_id"] != "voice:"+roomID {
		t.Fatalf("media_token session_id: %v", tok)
	}
	if len(fm.Issued()) != 1 {
		t.Fatalf("Token müsste genau einmal ausgestellt sein: %v", fm.Issued())
	}
}

func TestVoiceSecondJoinSharesSessionLastLeaveCloses(t *testing.T) {
	e, fm := newCallEnv(t, calls.Config{})
	owner := e.account(accounts.RoleOwner, "chef")
	roomID := e.createVoiceRoom(owner, "Lounge")
	bob := e.account(accounts.RoleMember, "bob")

	a := e.open(owner)
	b := e.open(bob)

	a.send(map[string]any{"type": "voice_join", "id": "j1", "room_id": roomID})
	a.until("ack", 5*time.Second)
	a.until("media_token", 5*time.Second)

	b.send(map[string]any{"type": "voice_join", "id": "j2", "room_id": roomID})
	b.until("ack", 5*time.Second)
	b.until("media_token", 5*time.Second)

	if len(fm.Closed()) != 0 {
		t.Fatalf("Sitzung darf noch nicht geschlossen sein: %v", fm.Closed())
	}

	a.send(map[string]any{"type": "voice_leave", "id": "l1", "room_id": roomID})
	a.until("ack", 5*time.Second)
	if len(fm.Closed()) != 0 {
		t.Fatalf("nach dem ERSTEN Leave (noch ein Teilnehmer) darf die Sitzung nicht schließen: %v", fm.Closed())
	}

	b.send(map[string]any{"type": "voice_leave", "id": "l2", "room_id": roomID})
	b.until("ack", 5*time.Second)
	closed := fm.Closed()
	if len(closed) != 1 || closed[0] != "voice:"+roomID {
		t.Fatalf("SessionClosed nach dem LETZTEN Leave: %v", closed)
	}
}

func TestVoiceJoinLeavesPreviousRoomAndEndsCall(t *testing.T) {
	e, _ := newCallEnv(t, calls.Config{RingTimeout: 30 * time.Second, GoneTimeout: 10 * time.Second})
	owner := e.account(accounts.RoleOwner, "chef")
	bob := e.account(accounts.RoleMember, "bob")
	roomA := e.createVoiceRoom(owner, "LoungeA")
	roomB := e.createVoiceRoom(owner, "LoungeB")

	a := e.open(owner)
	b := e.open(bob)

	// anna (owner) ruft bob an und das Gespräch wird angenommen.
	a.send(map[string]any{"type": "call_start", "id": "s1", "username": "bob"})
	ack, _ := a.until("ack", 5*time.Second)
	callID, _ := callOf(t, ack)["call_id"].(string)
	b.until("call_ring", 5*time.Second)
	b.send(map[string]any{"type": "call_accept", "id": "acc", "call_id": callID})
	b.until("ack", 5*time.Second)
	a.until("call_state", 5*time.Second)

	// owner betritt jetzt einen Sprachkanal: das Gespräch muss enden.
	a.send(map[string]any{"type": "voice_join", "id": "j1", "room_id": roomA})
	a.until("ack", 5*time.Second)
	ended, _ := b.until("call_state", 5*time.Second)
	if callOf(t, ended)["state"] != "ended" {
		t.Fatalf("Gespräch müsste beendet sein: %v", ended)
	}

	// owner betritt einen ZWEITEN Sprachkanal: roomA wird verlassen.
	a.send(map[string]any{"type": "voice_join", "id": "j2", "room_id": roomB})
	a.until("ack", 5*time.Second)

	// Die Liste von roomA ist jetzt leer (owner hat gewechselt).
	r := e.do("GET", "/api/v1/rooms", nil, owner)
	rooms, _ := r.json()["rooms"].([]any)
	for _, x := range rooms {
		rm := x.(map[string]any)
		if rm["room_id"] == roomA {
			v, _ := rm["voice"].(map[string]any)
			parts, _ := v["participants"].([]any)
			if len(parts) != 0 {
				t.Fatalf("roomA müsste nach dem Wechsel leer sein: %v", parts)
			}
		}
		if rm["room_id"] == roomB {
			v, _ := rm["voice"].(map[string]any)
			parts, _ := v["participants"].([]any)
			if len(parts) != 1 {
				t.Fatalf("roomB müsste genau einen Teilnehmer haben: %v", parts)
			}
		}
	}
}

func TestVoiceParticipantsBroadcastToWatchers(t *testing.T) {
	e, _ := newCallEnv(t, calls.Config{})
	owner := e.account(accounts.RoleOwner, "chef")
	bob := e.account(accounts.RoleMember, "bob")
	roomID := e.createVoiceRoom(owner, "Lounge")

	// bob ist nicht im Kanal, hat aber eine offene Verbindung (Vertrag: "an alle offenen
	// Verbindungen, die den Raum sehen dürfen").
	watcher := e.open(bob)

	a := e.open(owner)
	a.send(map[string]any{"type": "voice_join", "id": "j1", "room_id": roomID})
	a.until("ack", 5*time.Second)

	m, _ := watcher.until("voice_participants", 5*time.Second)
	if m["room_id"] != roomID {
		t.Fatalf("voice_participants room_id: %v", m)
	}
	parts, _ := m["participants"].([]any)
	if len(parts) != 1 || parts[0].(map[string]any)["username"] != "chef" {
		t.Fatalf("voice_participants Inhalt: %v", m)
	}
}

func TestVoiceStateRateLimited(t *testing.T) {
	e, _ := newCallEnv(t, calls.Config{})
	owner := e.account(accounts.RoleOwner, "chef")
	roomID := e.createVoiceRoom(owner, "Lounge")

	a := e.open(owner)
	a.send(map[string]any{"type": "voice_join", "id": "j1", "room_id": roomID})
	a.until("ack", 5*time.Second)
	a.until("media_token", 5*time.Second)

	for i := 0; i < 5; i++ {
		a.send(map[string]any{"type": "voice_state", "id": "st", "room_id": roomID, "muted": false, "speaking": true})
		ack, _ := a.until("ack", 5*time.Second)
		if ack["id"] != "st" {
			t.Fatalf("voice_state ack %d: %v", i, ack)
		}
	}
	a.send(map[string]any{"type": "voice_state", "id": "st6", "room_id": roomID, "muted": false, "speaking": true})
	errm := a.next(2 * time.Second)
	if errm["type"] != "error" || errm["code"] != "rate_limited" {
		t.Fatalf("6. voice_state müsste rate_limited sein: %v", errm)
	}
}

func TestVoiceFullAt26thParticipant(t *testing.T) {
	e, _ := newCallEnv(t, calls.Config{})
	owner := e.account(accounts.RoleOwner, "chef")
	roomID := e.createVoiceRoom(owner, "Lounge")

	conns := make([]*wsClient, 0, 26)
	for i := 0; i < 25; i++ {
		name := "usr" + strconv.Itoa(i)
		acc := e.account(accounts.RoleMember, name)
		c := e.open(acc)
		c.send(map[string]any{"type": "voice_join", "id": "j", "room_id": roomID})
		c.until("ack", 5*time.Second)
		conns = append(conns, c)
	}
	last := e.account(accounts.RoleMember, "ueberzaehlig")
	lc := e.open(last)
	lc.send(map[string]any{"type": "voice_join", "id": "j26", "room_id": roomID})
	errm := lc.next(2 * time.Second)
	if errm["type"] != "error" || errm["code"] != "voice_full" {
		t.Fatalf("26. Teilnehmer müsste voice_full sein: %v", errm)
	}
}

func TestVoiceConnectionLostGraceThenRemoved(t *testing.T) {
	e, _ := newCallEnvFull(t, calls.Config{}, voice.Config{GoneTimeout: 300 * time.Millisecond})
	owner := e.account(accounts.RoleOwner, "chef")
	bob := e.account(accounts.RoleMember, "bob")
	roomID := e.createVoiceRoom(owner, "Lounge")

	a := e.open(owner)
	a.send(map[string]any{"type": "voice_join", "id": "j1", "room_id": roomID})
	a.until("ack", 5*time.Second)
	a.until("media_token", 5*time.Second)

	watcher := e.open(bob)

	// Verbindung hart schließen (kein geordnetes voice_leave) simuliert den Verbindungsverlust.
	a.c.CloseNow()

	// Innerhalb der Gnadenfrist: owner steht weiterhin in der Liste.
	time.Sleep(50 * time.Millisecond)
	r := e.do("GET", "/api/v1/rooms", nil, bob)
	foundBefore := voiceParticipantsOf(t, r, roomID)
	if len(foundBefore) != 1 {
		t.Fatalf("owner müsste innerhalb der Gnadenfrist noch da sein: %v", foundBefore)
	}

	// Nach Ablauf der Gnadenfrist: voice_participants ohne owner.
	m, _ := watcher.until("voice_participants", 3*time.Second)
	parts, _ := m["participants"].([]any)
	if len(parts) != 0 {
		t.Fatalf("owner müsste nach der Gnadenfrist entfernt sein: %v", parts)
	}
}

// voiceParticipantsOf liest participants eines Raums aus der GET /api/v1/rooms-Antwort.
func voiceParticipantsOf(t *testing.T, r resp, roomID string) []any {
	t.Helper()
	rooms, _ := r.json()["rooms"].([]any)
	for _, x := range rooms {
		rm := x.(map[string]any)
		if rm["room_id"] == roomID {
			v, _ := rm["voice"].(map[string]any)
			parts, _ := v["participants"].([]any)
			return parts
		}
	}
	return nil
}
