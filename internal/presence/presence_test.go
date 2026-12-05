package presence

import (
	"reflect"
	"sync"
	"testing"
	"time"
)

func waitFor(t *testing.T, ch <-chan struct{}, d time.Duration) bool {
	t.Helper()
	select {
	case <-ch:
		return true
	case <-time.After(d):
		return false
	}
}

func TestOnlineWhileAnyConnectionIsOpen(t *testing.T) {
	r := New(0)
	l1 := r.Join("anna")
	l2 := r.Join("anna")
	r.Join("bob")
	if got := r.Online(); !reflect.DeepEqual(got, []string{"anna", "bob"}) {
		t.Fatalf("online: %v", got)
	}
	l1()
	if got := r.Online(); !reflect.DeepEqual(got, []string{"anna", "bob"}) {
		t.Fatalf("anna hat noch eine Verbindung: %v", got)
	}
	l2()
	if got := r.Online(); !reflect.DeepEqual(got, []string{"bob"}) {
		t.Fatalf("anna ist offline: %v", got)
	}
}

func TestLeaveIsIdempotentAndNeverGoesNegative(t *testing.T) {
	r := New(0)
	l := r.Join("anna")
	other := r.Join("anna")
	l()
	l()
	l() // mehrfach: zählt nur einmal
	if got := r.Online(); !reflect.DeepEqual(got, []string{"anna"}) {
		t.Fatalf("die zweite Verbindung darf nicht mitverschwinden: %v", got)
	}
	other()
	if got := r.Online(); len(got) != 0 {
		t.Fatalf("%v", got)
	}
	// Zählstand sauber: neues Join/Leave funktioniert wieder
	x := r.Join("anna")
	if len(r.Online()) != 1 {
		t.Fatal("wieder online")
	}
	x()
	if len(r.Online()) != 0 {
		t.Fatal("wieder offline")
	}
}

func TestGraceKeepsReloadsFromFlickering(t *testing.T) {
	now := time.Unix(1000, 0)
	r := New(3 * time.Second)
	r.now = func() time.Time { return now }
	l := r.Join("anna")
	sub, cancel := r.Subscribe()
	defer cancel()
	l()
	if got := r.Online(); !reflect.DeepEqual(got, []string{"anna"}) {
		t.Fatalf("in der Schonfrist noch online: %v", got)
	}
	now = now.Add(2 * time.Second)
	if got := r.Online(); len(got) != 1 {
		t.Fatalf("nach 2 s noch in der Schonfrist: %v", got)
	}
	// Wiederverbinden in der Schonfrist: keine Änderung für die Beobachter
	r2 := r.Join("anna")
	if waitFor(t, sub, 50*time.Millisecond) {
		t.Fatal("Wiederverbinden in der Schonfrist darf nichts melden")
	}
	r2()
	now = now.Add(3 * time.Second)
	if got := r.Online(); len(got) != 0 {
		t.Fatalf("nach der Schonfrist offline: %v", got)
	}
}

func TestSubscribersAreWokenWhenSomeoneComesAndGoes(t *testing.T) {
	r := New(10 * time.Millisecond)
	sub, cancel := r.Subscribe()
	defer cancel()
	l := r.Join("anna")
	if !waitFor(t, sub, time.Second) {
		t.Fatal("Ankunft nicht gemeldet")
	}
	l2 := r.Join("anna") // schon online: keine Meldung
	if waitFor(t, sub, 50*time.Millisecond) {
		t.Fatal("zweite Verbindung desselben Kontos darf nichts melden")
	}
	l()
	if waitFor(t, sub, 50*time.Millisecond) {
		t.Fatal("eine Verbindung bleibt, nichts zu melden")
	}
	l2()
	if !waitFor(t, sub, time.Second) {
		t.Fatal("Abgang nach der Schonfrist nicht gemeldet")
	}
	if got := r.Online(); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

func TestCancelledSubscriberGetsNothing(t *testing.T) {
	r := New(0)
	sub, cancel := r.Subscribe()
	cancel()
	r.Join("anna")
	if waitFor(t, sub, 50*time.Millisecond) {
		t.Fatal("abgemeldeter Beobachter wurde geweckt")
	}
}

func TestConcurrentJoinAndLeaveEndsEmpty(t *testing.T) {
	r := New(0)
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l := r.Join("anna")
			r.Online()
			l()
		}()
	}
	wg.Wait()
	time.Sleep(20 * time.Millisecond)
	if got := r.Online(); len(got) != 0 {
		t.Fatalf("nach gleichzeitigem Kommen und Gehen: %v", got)
	}
}
