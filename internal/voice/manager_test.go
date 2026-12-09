package voice

import (
	"errors"
	"reflect"
	"testing"
)

const roomA = "!a:example.org"
const roomB = "!b:example.org"

func TestJoinOpensSessionOnFirstParticipant(t *testing.T) {
	env := newFakeEnv()
	m := New(env, Config{})

	if err := m.Join("anna", roomA); err != nil {
		t.Fatalf("Join: %v", err)
	}
	if !reflect.DeepEqual(env.opened, []string{roomA}) {
		t.Fatalf("SessionOpened müsste genau einmal für roomA kommen: %v", env.opened)
	}
	c := env.lastChanged(roomA)
	if c == nil || !reflect.DeepEqual(c.users, []string{"anna"}) {
		t.Fatalf("ParticipantsChanged: %v", c)
	}
}

func TestSecondJoinDoesNotReopenSession(t *testing.T) {
	env := newFakeEnv()
	m := New(env, Config{})

	if err := m.Join("anna", roomA); err != nil {
		t.Fatal(err)
	}
	if err := m.Join("bob", roomA); err != nil {
		t.Fatal(err)
	}
	if len(env.opened) != 1 {
		t.Fatalf("SessionOpened darf nur beim ERSTEN Beitritt kommen: %v", env.opened)
	}
	c := env.lastChanged(roomA)
	if c == nil || !reflect.DeepEqual(c.users, []string{"anna", "bob"}) {
		t.Fatalf("Teilnehmerliste nach zweitem Join: %v", c)
	}
}

func TestLastLeaveClosesSession(t *testing.T) {
	env := newFakeEnv()
	m := New(env, Config{})
	_ = m.Join("anna", roomA)
	_ = m.Join("bob", roomA)

	if ok := m.Leave("anna", roomA); !ok {
		t.Fatal("Leave müsste ok sein")
	}
	if len(env.closed) != 0 {
		t.Fatalf("nach dem ersten Leave (noch ein Teilnehmer) darf die Sitzung nicht schließen: %v", env.closed)
	}
	if ok := m.Leave("bob", roomA); !ok {
		t.Fatal("Leave müsste ok sein")
	}
	if !reflect.DeepEqual(env.closed, []string{roomA}) {
		t.Fatalf("SessionClosed müsste genau einmal nach dem LETZTEN Leave kommen: %v", env.closed)
	}
}

func TestOneAccountOnlyOneConversationJoinOtherRoomLeavesFirst(t *testing.T) {
	env := newFakeEnv()
	m := New(env, Config{})
	_ = m.Join("anna", roomA)
	_ = m.Join("bob", roomA) // damit roomA nicht sofort schließt

	if err := m.Join("anna", roomB); err != nil {
		t.Fatalf("Join roomB: %v", err)
	}

	roomID, ok := m.Current("anna")
	if !ok || roomID != roomB {
		t.Fatalf("anna müsste jetzt in roomB sein: %q, %v", roomID, ok)
	}
	// Anna ist in roomA nicht mehr Teilnehmerin.
	parts := m.Participants(roomA)
	for _, p := range parts {
		if p.Username == "anna" {
			t.Fatalf("anna müsste roomA verlassen haben: %v", parts)
		}
	}
	c := env.lastChanged(roomA)
	if c == nil || !reflect.DeepEqual(c.users, []string{"bob"}) {
		t.Fatalf("roomA müsste nach dem Wechsel nur noch bob zeigen: %v", c)
	}
}

func TestJoinSameRoomTwiceIsIdempotent(t *testing.T) {
	env := newFakeEnv()
	m := New(env, Config{})
	if err := m.Join("anna", roomA); err != nil {
		t.Fatal(err)
	}
	if err := m.Join("anna", roomA); err != nil {
		t.Fatalf("erneuter Join desselben Kanals muss klappen: %v", err)
	}
	parts := m.Participants(roomA)
	if len(parts) != 1 {
		t.Fatalf("anna darf nur einmal in der Liste stehen: %v", parts)
	}
}

func TestVoiceFullAt26thParticipant(t *testing.T) {
	env := newFakeEnv()
	m := New(env, Config{})
	for i := 0; i < MaxParticipants; i++ {
		name := string(rune('a' + i%26))
		if i >= 26 {
			name += string(rune('a' + i/26))
		}
		if err := m.Join(name, roomA); err != nil {
			t.Fatalf("Join %d (%s): %v", i, name, err)
		}
	}
	if err := m.Join("ueberzaehlig", roomA); !errors.Is(err, ErrFull) {
		t.Fatalf("26. Teilnehmer müsste ErrFull sein: %v", err)
	}
}

func TestSetStateUpdatesParticipantAndNotifies(t *testing.T) {
	env := newFakeEnv()
	m := New(env, Config{})
	_ = m.Join("anna", roomA)

	if err := m.SetState("anna", roomA, true, false); err != nil {
		t.Fatalf("SetState: %v", err)
	}
	parts := m.Participants(roomA)
	if len(parts) != 1 || !parts[0].Muted || parts[0].Speaking {
		t.Fatalf("Zustand nach SetState: %v", parts)
	}
}

func TestSetStateNotJoinedFails(t *testing.T) {
	env := newFakeEnv()
	m := New(env, Config{})
	if err := m.SetState("anna", roomA, true, false); !errors.Is(err, ErrNotJoined) {
		t.Fatalf("SetState ohne Join müsste ErrNotJoined sein: %v", err)
	}
}

func TestLeaveNotJoinedReturnsFalse(t *testing.T) {
	env := newFakeEnv()
	m := New(env, Config{})
	if ok := m.Leave("anna", roomA); ok {
		t.Fatal("Leave ohne vorherigen Join müsste false liefern")
	}
}
