package calls

import (
	"sort"
	"sync"
	"time"
)

// fakeEnv ist die Attrappe für Env: steuerbare Uhr, manuell ausgelöste Fristen, Protokoll aller
// ausgelieferten Ereignisse und geschlossenen Medien-Sitzungen, Zähler für gestoppte Timer.
type fakeEnv struct {
	mu sync.Mutex

	now time.Time

	timers    []*fakeTimer
	stopCalls int // wie oft stop() auf einem noch nicht ausgelösten Timer aufgerufen wurde

	delivered []Event
	closed    []string

	isOnline map[string]bool
	allowed  map[string]bool // Default true, außer explizit auf false gesetzt
}

type fakeTimer struct {
	env     *fakeEnv
	fn      func()
	due     time.Time
	fired   bool
	stopped bool
}

func newFakeEnv() *fakeEnv {
	return &fakeEnv{
		now:      time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC),
		isOnline: map[string]bool{},
		allowed:  map[string]bool{},
	}
}

func (f *fakeEnv) Now() time.Time { f.mu.Lock(); defer f.mu.Unlock(); return f.now }

// Advance lässt die Uhr vorrücken und löst alle Timer aus, deren Frist dabei erreicht wird — in der
// Reihenfolge, in der sie angelegt wurden (ausreichend deterministisch für die Tests hier, da pro
// Testfall meist nur ein oder zwei Timer gleichzeitig laufen).
func (f *fakeEnv) Advance(d time.Duration) {
	f.mu.Lock()
	f.now = f.now.Add(d)
	now := f.now
	var toFire []*fakeTimer
	for _, t := range f.timers {
		if !t.fired && !t.stopped && !t.due.After(now) {
			toFire = append(toFire, t)
		}
	}
	f.mu.Unlock()
	for _, t := range toFire {
		f.mu.Lock()
		already := t.fired || t.stopped
		if !already {
			t.fired = true
		}
		f.mu.Unlock()
		if !already {
			t.fn()
		}
	}
}

// AfterFunc merkt sich den Timer, löst ihn aber nie von selbst aus (echte Fristen laufen nur über
// Advance). stop() zählt mit, ob er einen noch nicht ausgelösten Timer getroffen hat.
func (f *fakeEnv) AfterFunc(d time.Duration, fn func()) func() bool {
	f.mu.Lock()
	t := &fakeTimer{env: f, fn: fn, due: f.now.Add(d)}
	f.timers = append(f.timers, t)
	f.mu.Unlock()
	return func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		if t.fired || t.stopped {
			return false
		}
		t.stopped = true
		f.stopCalls++
		return true
	}
}

func (f *fakeEnv) Deliver(e Event) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.delivered = append(f.delivered, e)
}

func (f *fakeEnv) Online(user string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.isOnline[user]
}

func (f *fakeEnv) SetOnline(user string, on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.isOnline[user] = on
}

func (f *fakeEnv) CloseMedia(sessionID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = append(f.closed, sessionID)
}

func (f *fakeEnv) Allowed(user string, action string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if v, ok := f.allowed[user+"|"+action]; ok {
		return v
	}
	return true // Standard: erlaubt, wie rights.Can für call.start/call.answer bei aktiven Konten.
}

func (f *fakeEnv) Deny(user, action string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.allowed[user+"|"+action] = false
}

// Events liefert eine Kopie des bisherigen Protokolls.
func (f *fakeEnv) Events() []Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Event, len(f.delivered))
	copy(out, f.delivered)
	return out
}

// EventsTo filtert das Protokoll nach Empfänger, Reihenfolge bleibt erhalten.
func (f *fakeEnv) EventsTo(user string) []Event {
	var out []Event
	for _, e := range f.Events() {
		if e.To == user {
			out = append(out, e)
		}
	}
	return out
}

// Closed liefert eine sortierte Kopie der geschlossenen Sitzungs-Kennungen (Reihenfolge in Tests
// sonst irrelevant).
func (f *fakeEnv) Closed() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.closed))
	copy(out, f.closed)
	sort.Strings(out)
	return out
}

func (f *fakeEnv) StopCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stopCalls
}

// PendingTimers zählt Timer, die weder ausgelöst noch gestoppt wurden (sollten nach Ende eines
// Anrufs immer 0 sein).
func (f *fakeEnv) PendingTimers() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, t := range f.timers {
		if !t.fired && !t.stopped {
			n++
		}
	}
	return n
}
