package voice

import (
	"reflect"
	"testing"
	"time"
)

func TestConnectionLostStartsGraceAndTimeoutRemoves(t *testing.T) {
	env := newFakeEnv()
	m := New(env, Config{GoneTimeout: 15 * time.Second})
	_ = m.Join("anna", roomA)
	_ = m.Join("bob", roomA)

	env.setOnline("anna", false)
	m.ConnectionLost("anna")

	// Noch innerhalb der Frist: anna steht weiterhin in der Liste.
	parts := m.Participants(roomA)
	found := false
	for _, p := range parts {
		if p.Username == "anna" {
			found = true
		}
	}
	if !found {
		t.Fatal("anna müsste innerhalb der Gnadenfrist noch als Teilnehmerin gelten")
	}

	env.Advance(15 * time.Second)

	parts = m.Participants(roomA)
	for _, p := range parts {
		if p.Username == "anna" {
			t.Fatalf("anna müsste nach Ablauf der Gnadenfrist entfernt sein: %v", parts)
		}
	}
	c := env.lastChanged(roomA)
	if c == nil || !reflect.DeepEqual(c.users, []string{"bob"}) {
		t.Fatalf("nach der Gnadenfrist müsste nur noch bob in roomA stehen: %v", c)
	}
}

func TestConnectionBackCancelsGrace(t *testing.T) {
	env := newFakeEnv()
	m := New(env, Config{GoneTimeout: 15 * time.Second})
	_ = m.Join("anna", roomA)

	env.setOnline("anna", false)
	m.ConnectionLost("anna")
	env.setOnline("anna", true)
	m.ConnectionBack("anna")

	env.Advance(20 * time.Second)

	parts := m.Participants(roomA)
	if len(parts) != 1 || parts[0].Username != "anna" {
		t.Fatalf("anna müsste nach ConnectionBack weiterhin Teilnehmerin sein: %v", parts)
	}
}

func TestConnectionLostWithStillOnlineDoesNothing(t *testing.T) {
	env := newFakeEnv()
	m := New(env, Config{GoneTimeout: 15 * time.Second})
	_ = m.Join("anna", roomA)

	// anna ist (Standard) weiterhin online (z. B. ein zweiter Tab) — ConnectionLost einer
	// einzelnen Verbindung darf dann keine Gnadenfrist auslösen.
	m.ConnectionLost("anna")
	env.Advance(20 * time.Second)

	parts := m.Participants(roomA)
	if len(parts) != 1 {
		t.Fatalf("anna müsste weiterhin Teilnehmerin sein (noch online): %v", parts)
	}
}

func TestRejoinDuringGraceCancelsTimeout(t *testing.T) {
	env := newFakeEnv()
	m := New(env, Config{GoneTimeout: 15 * time.Second})
	_ = m.Join("anna", roomA)

	env.setOnline("anna", false)
	m.ConnectionLost("anna")

	// Ein neuer Tab tritt vor Ablauf der Frist erneut bei (Join bricht die Frist selbst ab).
	if err := m.Join("anna", roomA); err != nil {
		t.Fatal(err)
	}
	env.Advance(20 * time.Second)

	parts := m.Participants(roomA)
	if len(parts) != 1 {
		t.Fatalf("anna müsste nach erneutem Join weiterhin Teilnehmerin sein: %v", parts)
	}
}
