// Anrufe über den Echtzeit-Kanal (Scheibe 6, Plan 5.1, N4/N5).
//
// Dieses Paket verdrahtet internal/calls (Zustandsmaschine) und den Medienserver mit den offenen
// WebSocket-Verbindungen. internal/calls selbst kennt keine Verbindungen, keine Konten, keine
// Rechte — das alles liefert diese Datei über calls.Env.
package httpapi

import (
	"log/slog"
	"sync"
	"time"

	"openspeakeasy/internal/calls"
	"openspeakeasy/internal/rights"
	"openspeakeasy/internal/rooms"
)

// mediaTokenTTL ist die Gültigkeit des Fähigkeits-Token für media_join (Plan N5: „Gültigkeit 5
// Minuten“, entspricht internal/media.DefaultTokenTTL). Eine eigene Konstante statt eines Imports
// von internal/media hält httpapi unabhängig vom Fertigstand dieses Pakets (siehe MediaServer).
const mediaTokenTTL = 5 * time.Minute

// MediaSignal ist eine Signalisierungsnachricht (Angebot/Antwort/Kandidat), unabhängig vom genauen
// Typ, den internal/media gerade verwendet (siehe MediaServer-Kommentar).
type MediaSignal struct {
	Kind      string // "offer", "answer" oder "candidate"
	SDP       string
	Candidate string // JSON-codiertes ICECandidateInit
}

// MediaParticipant ist die kleine Sicht auf internal/media.Participant, die ws.go braucht.
type MediaParticipant interface {
	Handle(sig MediaSignal) error
	Close()
	SetMuted(bool)
}

// MediaServer ist die kleine Schnittstelle, die ws.go vom Medienserver braucht. Sie ist absichtlich
// schmal gehalten (nicht die volle internal/media-Schnittstelle, deren genaue Typen hier bewusst
// nicht auftauchen), damit httpapi unabhängig vom Fertigstand von internal/media baut und testet
// (Attrappe in den Tests, echter Adapter in main.go, der *media.Server auf diese Form abbildet).
type MediaServer interface {
	// IssueToken stellt ein kurzlebiges Fähigkeits-Token für genau eine Medien-Sitzung und ein Konto
	// aus (Plan N5: „media.join(session_id, rechte)“, Standard-Gültigkeit calls.DefaultTokenTTL).
	IssueToken(sessionID, username string, publish, subscribe bool, ttl time.Duration) (token string, expiresAt time.Time)
	// Join validiert ein zuvor von IssueToken ausgestelltes Token und liefert einen Teilnehmer, dessen
	// Signalisierung über send (Server→Client) und Handle (Client→Server, von ws.go aufgerufen) läuft.
	// onClosed feuert, wenn der Medienserver die Verbindung von sich aus beendet (ICE-Fehler, Zeitüberschreitung).
	Join(token string, send func(MediaSignal), onClosed func()) (MediaParticipant, error)
	// CloseSession beendet eine Medien-Sitzung (alle Teilnehmer, falls noch welche verbunden sind).
	CloseSession(sessionID string)
	// Stats liefert die Zahl laufender Medien-Sitzungen und ihrer Teilnehmer (Verwaltungs-Schnittstelle,
	// GET /api/v1/admin/status). Einfach abzufragen: internal/media.Server zählt das schon mit (Stats()).
	Stats() (sessions, participants int)
}

// mediaParticipants hält höchstens einen Medien-Teilnehmer je Benutzer (Auftrag: „Pro Benutzer
// höchstens ein Medien-Teilnehmer; erneutes media_join ersetzt den alten“).
type mediaParticipants struct {
	mu   sync.Mutex
	byUs map[string]MediaParticipant
}

func newMediaParticipants() *mediaParticipants {
	return &mediaParticipants{byUs: map[string]MediaParticipant{}}
}

// replace setzt den Teilnehmer eines Benutzers und schließt einen eventuell vorhandenen alten. Das
// Schließen geschieht NACH dem Entfernen aus der Landkarte, damit ein dadurch ausgelöster
// onClosed-Rückruf des alten Teilnehmers nicht fälschlich den gerade neu gesetzten entfernt.
func (m *mediaParticipants) replace(username string, p MediaParticipant) {
	m.mu.Lock()
	old := m.byUs[username]
	m.byUs[username] = p
	m.mu.Unlock()
	if old != nil {
		old.Close()
	}
}

// removeIfCurrent entfernt den Teilnehmer nur, wenn er noch der aktuell hinterlegte ist (verhindert,
// dass ein verspäteter onClosed-Rückruf eines bereits ersetzten Teilnehmers den neuen entfernt).
func (m *mediaParticipants) removeIfCurrent(username string, p MediaParticipant) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.byUs[username] != p {
		return false
	}
	delete(m.byUs, username)
	return true
}

func (m *mediaParticipants) get(username string) (MediaParticipant, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.byUs[username]
	return p, ok
}

// mediaParticipantSlot hält threadsicher einen MediaParticipant, der erst nach dem Start einer
// Signalisierung bekannt wird (Join liefert ihn erst zurück, der onClosed-Rückruf kann aber
// theoretisch schon vorher feuern). get liefert nil, solange set noch nicht aufgerufen wurde.
type mediaParticipantSlot struct {
	mu sync.Mutex
	p  MediaParticipant
}

func (s *mediaParticipantSlot) set(p MediaParticipant) { s.mu.Lock(); s.p = p; s.mu.Unlock() }
func (s *mediaParticipantSlot) get() MediaParticipant {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.p
}

func (m *mediaParticipants) close(username string) {
	m.mu.Lock()
	p, ok := m.byUs[username]
	delete(m.byUs, username)
	m.mu.Unlock()
	if ok {
		p.Close()
	}
}

// callConns registriert offene WebSocket-Verbindungen je Benutzer mit einer eindeutigen,
// prozessweiten Verbindungs-Kennung (uint64). calls.Event.Except bezieht sich auf diese Kennung
// (T11: die annehmende Verbindung bekommt keinen answered_elsewhere-Hinweis). Zusätzlich hält sie je
// Benutzer den zuletzt bekannten Actor fest (Rolle), damit callsEnv.Allowed rights.Can ohne eigenen
// Datenbankzugriff aufrufen kann — der Handelnde ist bei jedem Aufruf von calls.Env.Allowed immer
// gerade selbst über eine offene Verbindung aktiv (Anrufer bei call.start, Angerufener bei
// call.answer), ihr Actor ist also bekannt.
type callConns struct {
	mu     sync.Mutex
	next   uint64
	byID   map[uint64]*wsConn
	byUser map[string]map[uint64]*wsConn
	actor  map[string]rooms.Actor
}

func newCallConns() *callConns {
	return &callConns{byID: map[uint64]*wsConn{}, byUser: map[string]map[uint64]*wsConn{}, actor: map[string]rooms.Actor{}}
}

// register meldet eine Verbindung an und liefert ihre Kennung sowie eine Funktion zum Abmelden.
func (r *callConns) register(a rooms.Actor, w *wsConn) (id uint64, unregister func()) {
	r.mu.Lock()
	r.next++
	id = r.next
	r.byID[id] = w
	if r.byUser[a.Username] == nil {
		r.byUser[a.Username] = map[uint64]*wsConn{}
	}
	r.byUser[a.Username][id] = w
	r.actor[a.Username] = a
	r.mu.Unlock()
	return id, func() {
		r.mu.Lock()
		delete(r.byID, id)
		if m := r.byUser[a.Username]; m != nil {
			delete(m, id)
			if len(m) == 0 {
				delete(r.byUser, a.Username)
				delete(r.actor, a.Username)
			}
		}
		r.mu.Unlock()
	}
}

// count liefert die Zahl offener Verbindungen eines Benutzers (für Env.Online).
func (r *callConns) count(username string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.byUser[username])
}

type idConn struct {
	id uint64
	w  *wsConn
}

// conns liefert einen Schnappschuss der offenen Verbindungen eines Benutzers.
func (r *callConns) conns(username string) []idConn {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]idConn, 0, len(r.byUser[username]))
	for id, w := range r.byUser[username] {
		out = append(out, idConn{id, w})
	}
	return out
}

// lastActor liefert den zuletzt bekannten Actor (Rolle) eines Benutzernamens, falls er gerade (oder
// zuletzt) verbunden war.
func (r *callConns) lastActor(username string) (rooms.Actor, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.actor[username]
	return a, ok
}

// allSnapshot liefert einen Schnappschuss ALLER offenen Verbindungen samt ihres zuletzt bekannten
// Actor (M3 S1, Vertrag Abschnitt 2: voice_participants geht "an alle offenen Verbindungen, die den
// Raum sehen dürfen" — der Aufrufer prüft je Verbindung rights.Can(RoomRead) mit diesem Actor).
func (r *callConns) allSnapshot() []idConn {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]idConn, 0, len(r.byID))
	for id, w := range r.byID {
		out = append(out, idConn{id, w})
	}
	return out
}

// callsEnv implementiert calls.Env über die offenen WebSocket-Verbindungen, die Rechteprüfung und
// den Medienserver des Servers.
type callsEnv struct {
	log   *slog.Logger
	conns *callConns
	media MediaServer // kann nil sein (Medienserver noch nicht gestartet/verfügbar); media_join scheitert dann klar
	now   func() time.Time
}

func (e *callsEnv) Now() time.Time { return e.now() }

func (e *callsEnv) AfterFunc(d time.Duration, f func()) (stop func() bool) {
	t := time.AfterFunc(d, f)
	return t.Stop
}

// Deliver liefert ein Ereignis an alle offenen Verbindungen des Benutzers Event.To, außer an
// Event.Except (0 = niemand ausgenommen). Wird außerhalb jedes Mutex von internal/calls aufgerufen
// (siehe dortiger Paketkommentar), darf hier also beliebig lange dauern.
func (e *callsEnv) Deliver(ev calls.Event) {
	for _, c := range e.conns.conns(ev.To) {
		if ev.Except != 0 && c.id == ev.Except {
			continue
		}
		c.w.sendCallEvent(ev)
	}
}

func (e *callsEnv) Online(username string) bool { return e.conns.count(username) > 0 }

func (e *callsEnv) CloseMedia(sessionID string) {
	if e.media != nil {
		e.media.CloseSession(sessionID)
	}
}

// Allowed prüft rights.Can für den Handelnden. Die Rolle kommt aus der zuletzt bekannten
// Actor-Angabe der eigenen Verbindung (sie wird bei jeder neuen WebSocket-Verbindung aktualisiert,
// die Rolle ändert sich innerhalb einer Sitzung nicht). „Gesperrt“ ist hier bewusst immer false:
// Diese Methode wird ausschließlich vom calls.Manager für den gerade handelnden, aktuell über
// sessionAlive() geprüften Benutzer aufgerufen (siehe handleCall in ws.go, das vor jeder call_*
// Nachricht dieselbe Prüfung macht wie vor „send“) — ein inzwischen gesperrtes Konto kommt dort gar
// nicht erst bis zu diesem Aufruf.
func (e *callsEnv) Allowed(username string, action string) bool {
	a, ok := e.conns.lastActor(username)
	if !ok {
		return false
	}
	return rights.Can(rights.Subject{UserID: a.UserID, Role: a.Role, Agent: a.Agent}, action, rights.Resource{}).Allowed
}
