package calls

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

// realEnv ist eine zweite, einfache Env-Implementierung mit echter Uhr und echten Timern — für den
// Parallelitätstest mit -race. Sie protokolliert nur threadsicher mit, ohne künstliche Fristen.
type realEnv struct {
	mu       sync.Mutex
	isOnline map[string]bool
	closed   []string
	allowed  bool
}

func newRealEnv(users []string) *realEnv {
	o := map[string]bool{}
	for _, u := range users {
		o[u] = true
	}
	return &realEnv{isOnline: o, allowed: true}
}

func (e *realEnv) Now() time.Time { return time.Now() }
func (e *realEnv) AfterFunc(d time.Duration, f func()) func() bool {
	t := time.AfterFunc(d, f)
	return t.Stop
}
func (e *realEnv) Deliver(ev Event) {}
func (e *realEnv) Online(user string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.isOnline[user]
}
func (e *realEnv) CloseMedia(sessionID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = append(e.closed, sessionID)
}
func (e *realEnv) Allowed(user, action string) bool { return true }

// TestParallelCallsRace lässt 50 unabhängige Konto-Paare gleichzeitig Anrufe starten, annehmen,
// stummschalten und auflegen — mit echter Uhr/Zeit und unter -race. Prüft: keine Datenrennen, keine
// Deadlocks (Timeout übers Test-Framework selbst), und dass am Ende kein Paar mehr "current" ist.
func TestParallelCallsRace(t *testing.T) {
	const pairs = 50
	var users []string
	for i := 0; i < pairs; i++ {
		users = append(users, fmt.Sprintf("caller%d", i), fmt.Sprintf("callee%d", i))
	}
	env := newRealEnv(users)
	m := New(env, Config{RingTimeout: 2 * time.Second, GoneTimeout: 2 * time.Second})

	var wg sync.WaitGroup
	for i := 0; i < pairs; i++ {
		caller := fmt.Sprintf("caller%d", i)
		callee := fmt.Sprintf("callee%d", i)
		wg.Add(1)
		go func(caller, callee string) {
			defer wg.Done()
			c, err := m.Start(caller, callee, 100)
			if err != nil {
				t.Errorf("Start(%s,%s): %v", caller, callee, err)
				return
			}
			if _, err := m.Accept(callee, c.ID, 1, 200); err != nil {
				t.Errorf("Accept(%s): %v", callee, err)
				return
			}
			if err := m.SetMuted(caller, c.ID, true); err != nil {
				t.Errorf("SetMuted: %v", err)
			}
			m.ConnectionLost(caller) // caller bleibt laut realEnv online -> keine Wirkung, nur Stress
			m.ConnectionBack(caller)
			if err := m.Hangup(caller, c.ID); err != nil {
				t.Errorf("Hangup: %v", err)
			}
			if _, ok := m.Current(caller); ok {
				t.Errorf("%s sollte nach Hangup keinen laufenden Anruf mehr haben", caller)
			}
		}(caller, callee)
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("Timeout: vermutlich Deadlock bei paralleler Nutzung")
	}
}
