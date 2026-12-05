// Package presence hält fest, welche Konten gerade online sind (ADR 0008).
//
// Anwesenheit ist flüchtig: Sie steht nur im Arbeitsspeicher und wird nie gespeichert. Ein Konto ist online,
// solange mindestens eine Verbindung (Tab, Gerät, Programm) offen ist. Beendet sich die letzte Verbindung, gilt
// das Konto noch eine kurze Schonfrist als online: Wer die Seite neu lädt, soll bei den anderen nicht kurz
// aufblitzen und wieder verschwinden.
package presence

import (
	"sort"
	"sync"
	"time"
)

// DefaultGrace ist die Schonfrist, bevor ein Konto ohne offene Verbindung als offline gilt.
const DefaultGrace = 3 * time.Second

// Registry zählt offene Verbindungen je Konto.
type Registry struct {
	mu    sync.Mutex
	conns map[string]int       // Benutzername → offene Verbindungen
	left  map[string]time.Time // Benutzername → Zeitpunkt, an dem die letzte Verbindung endete (Schonfrist läuft)
	subs  map[chan struct{}]struct{}
	grace time.Duration
	now   func() time.Time
}

// New erzeugt ein Verzeichnis mit der gegebenen Schonfrist.
func New(grace time.Duration) *Registry {
	return &Registry{conns: map[string]int{}, left: map[string]time.Time{}, subs: map[chan struct{}]struct{}{}, grace: grace, now: time.Now}
}

// visible sagt, ob das Konto gerade als online gilt. Der Aufrufer hält r.mu.
func (r *Registry) visible(name string) bool {
	if r.conns[name] > 0 {
		return true
	}
	t, ok := r.left[name]
	return ok && r.now().Sub(t) < r.grace
}

// Join meldet eine neue Verbindung an. Das Ergebnis muss genau einmal aufgerufen werden, wenn sie endet
// (weiteres Aufrufen ist harmlos).
func (r *Registry) Join(name string) (leave func()) {
	r.mu.Lock()
	was := r.visible(name)
	r.conns[name]++
	delete(r.left, name)
	r.mu.Unlock()
	if !was {
		r.notify()
	}
	var once sync.Once
	return func() { once.Do(func() { r.leave(name) }) }
}

func (r *Registry) leave(name string) {
	r.mu.Lock()
	r.conns[name]--
	last := r.conns[name] <= 0
	if last {
		delete(r.conns, name)
		r.left[name] = r.now()
	}
	grace := r.grace
	r.mu.Unlock()
	if !last {
		return
	}
	// Nach der Schonfrist prüfen, ob das Konto wirklich offline ist, und die Beobachter wecken.
	time.AfterFunc(grace+5*time.Millisecond, func() {
		r.mu.Lock()
		if r.conns[name] == 0 {
			if t, ok := r.left[name]; ok && r.now().Sub(t) >= grace {
				delete(r.left, name)
			}
		}
		r.mu.Unlock()
		r.notify()
	})
}

// Online liefert die Benutzernamen aller Konten, die gerade online sind, sortiert.
func (r *Registry) Online() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.conns)+len(r.left))
	for n := range r.conns {
		out = append(out, n)
	}
	for n := range r.left {
		if _, dup := r.conns[n]; !dup && r.visible(n) {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// Subscribe meldet einen Beobachter an, der bei jeder Änderung geweckt wird (ohne Daten: Er liest Online() neu).
func (r *Registry) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	r.mu.Lock()
	r.subs[ch] = struct{}{}
	r.mu.Unlock()
	return ch, func() {
		r.mu.Lock()
		delete(r.subs, ch)
		r.mu.Unlock()
	}
}

func (r *Registry) notify() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for ch := range r.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
