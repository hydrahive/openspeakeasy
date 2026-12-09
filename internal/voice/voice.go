// Package voice verwaltet offene Sprachkanäle (M3 Scheibe 1, Vertrag docs/entwicklung/m3-s1-vertrag.md).
//
// Wie internal/calls ist alles hier flüchtig: Ein Kanalzustand (wer ist drin, wer spricht) lebt nur
// im Arbeitsspeicher des Prozesses, nichts wird gespeichert (der Raum selbst — kind=voice — steht in
// der Datenbank, internal/rooms; dieses Paket kennt davon nur die room_id als Schlüssel). Die Uhr und
// die Gnadenfrist kommen über Env, damit Tests eine steuerbare Uhr einsetzen können (gleiches Vorbild
// wie calls.Manager und presence.Registry).
//
// Ein Konto führt höchstens EIN Gespräch gleichzeitig (Vertrag Abschnitt 2: "ein Konto, ein
// Gespräch"): Betritt es einen Sprachkanal, während es schon in einem anderen Sprachkanal oder einem
// 1:1-Anruf steckt, verlässt es das vorherige zuerst. Die Prüfung für den 1:1-Anruf macht der
// Aufrufer (httpapi, über calls.Manager.Hangup) — dieses Paket kennt internal/calls nicht, wie
// internal/rooms internal/e2e nicht kennt.
package voice

import (
	"errors"
	"sync"
	"time"
)

// MaxParticipants ist die Grenze aus dem Vertrag Abschnitt 5: "Höchstens 25 Teilnehmer je Kanal."
const MaxParticipants = 25

// Stabile Fehler (mit errors.Is prüfbar). Der Aufrufer (httpapi) bildet sie auf WS-Antworten ab.
var (
	// ErrFull: der Kanal hat schon MaxParticipants Teilnehmer.
	ErrFull = errors.New("voice: Kanal ist voll")
	// ErrNotJoined: das Konto ist nicht (mehr) in diesem Kanal (z. B. voice_leave ohne vorheriges
	// voice_join, oder nach bereits abgelaufener Gnadenfrist).
	ErrNotJoined = errors.New("voice: Konto ist nicht in diesem Kanal")
)

// Participant ist der Zustand eines Teilnehmers, wie er nach außen (voice_participants) gegeben wird.
type Participant struct {
	Username string
	Muted    bool
	Speaking bool
}

// Env sind die Außenwelt-Abhängigkeiten (Uhr, Fristen, Zustellung), wie calls.Env. Im Server an
// ws_voice.go angebunden; in Tests eine Attrappe mit steuerbarer Uhr.
type Env interface {
	Now() time.Time
	AfterFunc(d time.Duration, f func()) (stop func() bool)
	// ParticipantsChanged wird gerufen, wann immer sich die Teilnehmerliste EINES Kanals ändert
	// (beitreten, verlassen, stumm, spricht) — der Aufrufer (httpapi) verteilt daraus
	// voice_participants an alle Verbindungen, die den Raum sehen dürfen (Vertrag Abschnitt 2).
	ParticipantsChanged(roomID string, participants []Participant)
	// SessionOpened/SessionClosed melden, wann die Medien-Sitzung voice:<room_id> angelegt bzw.
	// beendet werden muss (erster Beitritt / letzter Verlassen, Vertrag Abschnitt 2).
	SessionOpened(roomID string)
	SessionClosed(roomID string)
	// Online meldet, ob das Konto noch eine offene WebSocket-Verbindung hat (gleiches Muster wie
	// calls.Env.Online) — für ConnectionLost: Nur wer WIRKLICH keine Verbindung mehr hat, bekommt die
	// Gnadenfrist, nicht jede einzelne von mehreren offenen Verbindungen, die schließt.
	Online(username string) bool
}

// Config steuert die Gnadenfrist.
type Config struct {
	GoneTimeout time.Duration
}

// DefaultGoneTimeout ist die Gnadenfrist bei Verbindungsverlust (Vertrag Abschnitt 2: "15 s, dann
// gilt der Teilnehmer als gegangen").
const DefaultGoneTimeout = 15 * time.Second

// channelState ist der Zustand EINES Sprachkanals.
type channelState struct {
	participants map[string]*participantState // username -> Zustand
	goneStop     map[string]func() bool       // username -> Abbruchfunktion der laufenden Gnadenfrist
}

type participantState struct {
	muted    bool
	speaking bool
}

// Manager hält alle offenen Sprachkanäle im Arbeitsspeicher. Eine Instanz pro Serverprozess.
type Manager struct {
	env Env
	cfg Config

	mu       sync.Mutex
	channels map[string]*channelState // room_id -> Zustand
	byUser   map[string]string        // username -> room_id, in dem er gerade ist (höchstens einer)
}

// New erzeugt einen Sprachkanal-Verwalter. Fehlende Fristen (Nullwert) werden durch den Standardwert
// ersetzt (gleiches Muster wie calls.New).
func New(env Env, cfg Config) *Manager {
	if cfg.GoneTimeout <= 0 {
		cfg.GoneTimeout = DefaultGoneTimeout
	}
	return &Manager{env: env, cfg: cfg, channels: map[string]*channelState{}, byUser: map[string]string{}}
}

// Current liefert den Kanal, in dem ein Konto gerade ist (für "ein Konto, ein Gespräch": der
// Aufrufer prüft hiermit, ob er vor einem neuen Join zuerst einen alten Kanal verlassen muss).
func (m *Manager) Current(username string) (roomID string, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	roomID, ok = m.byUser[username]
	return roomID, ok
}
