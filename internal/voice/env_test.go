package voice

import (
	"sort"
	"sync"
	"time"
)

// fakeEnv ist die Attrappe für Env (gleiches Muster wie internal/calls/env_test.go): steuerbare Uhr,
// manuell ausgelöste Fristen, Protokoll aller Rückrufe.
type fakeEnv struct {
	mu sync.Mutex

	now time.Time

	timers    []*fakeTimer
	stopCalls int

	opened []string
	closed []string
	// changed protokolliert jeden ParticipantsChanged-Aufruf als (roomID, sortierte Benutzernamen).
	changed []changedCall

	onlineUsers map[string]bool // Default true, außer explizit auf false gesetzt
}

type changedCall struct {
	roomID string
	users  []string // sortiert, für stabile Vergleiche in Tests
}

type fakeTimer struct {
	env     *fakeEnv
	fn      func()
	due     time.Time
	fired   bool
	stopped bool
}

func newFakeEnv() *fakeEnv {
	return &fakeEnv{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), onlineUsers: map[string]bool{}}
}

func (f *fakeEnv) Now() time.Time { f.mu.Lock(); defer f.mu.Unlock(); return f.now }

// Advance lässt die Uhr vorrücken und löst alle Timer aus, deren Frist dabei erreicht wird.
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

func (f *fakeEnv) AfterFunc(d time.Duration, fn func()) (stop func() bool) {
	f.mu.Lock()
	t := &fakeTimer{env: f, fn: fn, due: f.now.Add(d)}
	f.timers = append(f.timers, t)
	f.mu.Unlock()
	return func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.stopCalls++
		if t.fired || t.stopped {
			return false
		}
		t.stopped = true
		return true
	}
}

func (f *fakeEnv) ParticipantsChanged(roomID string, participants []Participant) {
	f.mu.Lock()
	defer f.mu.Unlock()
	users := make([]string, 0, len(participants))
	for _, p := range participants {
		users = append(users, p.Username)
	}
	sort.Strings(users)
	f.changed = append(f.changed, changedCall{roomID: roomID, users: users})
}

func (f *fakeEnv) SessionOpened(roomID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, roomID)
}

func (f *fakeEnv) SessionClosed(roomID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = append(f.closed, roomID)
}

func (f *fakeEnv) Online(username string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.onlineUsers[username]
	if !ok {
		return true
	}
	return v
}

func (f *fakeEnv) setOnline(username string, v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onlineUsers[username] = v
}

// lastChanged liefert den letzten ParticipantsChanged-Aufruf für roomID (oder nil, keiner).
func (f *fakeEnv) lastChanged(roomID string) *changedCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.changed) - 1; i >= 0; i-- {
		if f.changed[i].roomID == roomID {
			c := f.changed[i]
			return &c
		}
	}
	return nil
}
