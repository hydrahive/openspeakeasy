package calls

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
)

// Manager hält alle laufenden Anrufe im Arbeitsspeicher. Eine Instanz pro Serverprozess, wie
// presence.Registry. Alle öffentlichen Methoden sind nebenläufigkeitssicher.
type Manager struct {
	env Env
	cfg Config

	mu     sync.Mutex
	calls  map[string]*callState // Anruf-Kennung → Zustand
	byUser map[string]string     // Benutzername → Kennung des Anrufs, an dem er gerade beteiligt ist (höchstens einer)
}

// New erzeugt einen Anruf-Verwalter. Fehlende Fristen (Nullwert) werden durch die Standardwerte
// ersetzt, damit ein Aufrufer, der Config{} übergibt, trotzdem sinnvolle Fristen bekommt; Tests
// setzen meist eigene, kurze Fristen.
func New(env Env, cfg Config) *Manager {
	if cfg.RingTimeout <= 0 {
		cfg.RingTimeout = DefaultRingTimeout
	}
	if cfg.GoneTimeout <= 0 {
		cfg.GoneTimeout = DefaultGoneTimeout
	}
	return &Manager{
		env:    env,
		cfg:    cfg,
		calls:  map[string]*callState{},
		byUser: map[string]string{},
	}
}

// genID erzeugt eine zufällige, nicht erratbare Anruf-Kennung (auch Medien-Sitzungs-Kennung,
// siehe callState.sessionID). 128 Bit Zufall wie ids.NewRoom.
func genID() string {
	var b [16]byte
	// crypto/rand.Read schlägt auf unterstützten Plattformen praktisch nie fehl; bliebe es doch
	// aus, ist ein Nullblock noch immer besser als ein Absturz (die Kollisionsprüfung im Aufrufer
	// fängt doppelte Kennungen ohnehin ab).
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// outcome bündelt, was nach dem Entsperren noch zu tun ist: Ereignisse ausliefern und/oder eine
// Medien-Sitzung schließen. So läuft nie Env.Deliver/Env.CloseMedia unter gehaltener m.mu
// (Rückruf-Gefahr), aber die Reihenfolge je Anruf bleibt erhalten, weil jede Methode ihr eigenes
// outcome sofort nach dem eigenen Unlock ausliefert.
type outcome struct {
	events        []Event
	closeSessions []string
}

func (o outcome) deploy(env Env) {
	for _, id := range o.closeSessions {
		env.CloseMedia(id)
	}
	for _, e := range o.events {
		env.Deliver(e)
	}
}

// Start beginnt einen Anruf von caller zu callee. callerSessionID ist die Sitzungs-ID der
// anrufenden Verbindung (Sicherheitsreview Befund 6): Nur sie darf später media_join für diesen
// Anruf machen (siehe callState.sessionFor).
//
// Prüfreihenfolge (dokumentiert, weil der Auftrag „jede Entscheidung als Kommentar“ verlangt):
// zuerst die Selbstanruf-Prüfung (braucht keine Sperre), dann die Rechteprüfung (ändert sich nicht
// durch den Zustand anderer Anrufe), dann Besetzt/Gegenanruf, zuletzt Online — ein besetztes Ziel
// ist denknotwendig online, darum ist Besetzt die aussagekräftigere Fehlermeldung.
func (m *Manager) Start(caller, callee string, callerSessionID int64) (Call, error) {
	if caller == callee {
		return Call{}, ErrSelf
	}
	if !m.env.Allowed(caller, "call.start") {
		return Call{}, ErrForbidden
	}

	m.mu.Lock()

	// GEGENANRUF: callee ruft gerade caller an (es klingelt bei caller). Menschen greifen in dieser
	// Lage meist gleichzeitig zum Hörer; statt eines zweiten, parallelen Anrufs (der nur zu zwei
	// Anrufen zwischen denselben zwei Konten führen würde, was die „ein Anruf je Konto“-Regel
	// verletzt) wird das wie ein Annehmen des bestehenden Anrufs behandelt.
	if id, ok := m.byUser[caller]; ok {
		cs := m.calls[id]
		if cs.state == StateRinging && cs.caller == callee && cs.callee == caller {
			// Der Gegenanruf nimmt mit DIESER Sitzung an (caller ist hier der Angerufene des
			// ursprünglichen Anrufs, callee dessen Anrufer) — dieselbe Bindung wie bei Accept().
			cs.setSessionFor(caller, callerSessionID)
			call, out := m.acceptLocked(cs, false, 0)
			m.mu.Unlock()
			out.deploy(m.env)
			return call, nil
		}
		// caller ist mit einem anderen Anruf beschäftigt (als Anrufer oder Angerufener): höchstens
		// ein Anruf je Konto gleichzeitig.
		m.mu.Unlock()
		return Call{}, ErrBusy
	}

	if _, ok := m.byUser[callee]; ok {
		m.mu.Unlock()
		return Call{}, ErrBusy
	}

	if !m.env.Online(callee) {
		m.mu.Unlock()
		return Call{}, ErrOffline
	}

	id := genID()
	for {
		if _, exists := m.calls[id]; !exists {
			break
		}
		id = genID()
	}
	cs := newCallState(id, caller, callee, m.env.Now())
	cs.callerSessionID = callerSessionID
	m.calls[id] = cs
	m.byUser[caller] = id
	m.byUser[callee] = id
	cs.ringStop = m.env.AfterFunc(m.cfg.RingTimeout, func() { m.onRingTimeout(id) })

	call := cs.snapshot()
	event := Event{To: callee, Kind: KindRing, Call: call, Except: 0}
	m.mu.Unlock()

	m.env.Deliver(event)
	return call, nil
}

// acceptLocked transportiert einen klingelnden Anruf in den aktiven Zustand. Der Aufrufer hält
// m.mu und entsperrt danach selbst, bevor out.deploy läuft (kein Deliver unter gehaltener Sperre).
//
// withExcept/exceptConn: beim normalen Accept(user, callID, conn) weiß der Verwalter, welche
// Verbindung des Angerufenen angenommen hat, und nimmt genau sie vom „answered_elsewhere“-Hinweis
// aus. Beim Gegenanruf-Fall in Start() gibt es keine solche Verbindungsnummer (Start hat keinen
// conn-Parameter), darum bekommen dort alle Tabs des (ehemals) Angerufenen dieselbe, neutrale
// „state“-Nachricht ohne Ausnahme (withExcept=false).
func (m *Manager) acceptLocked(cs *callState, withExcept bool, exceptConn uint64) (Call, outcome) {
	cs.state = StateActive
	if cs.ringStop != nil {
		cs.ringStop()
		cs.ringStop = nil
	}
	// Ist eine Seite beim Annehmen schon ohne Verbindung (der Anrufer hat während des Klingelns den letzten Tab
	// geschlossen), gilt die Frist ab jetzt (Prüfbericht Befund 4). ConnectionLost allein reichte nicht: Es wirkt nur im
	// aktiven Anruf, und der Anruf war beim Verschwinden noch am Klingeln. Ohne diese Zeilen bliebe der Anruf ewig
	// „aktiv“, und beide Konten galten bis zum Neustart als besetzt.
	for _, u := range []string{cs.caller, cs.callee} {
		if _, pending := cs.connGoneStop[u]; !pending && !m.env.Online(u) {
			id, user := cs.id, u
			cs.connGoneStop[u] = m.env.AfterFunc(m.cfg.GoneTimeout, func() { m.onGoneTimeout(id, user, false) })
		}
	}
	snap := cs.snapshot()
	events := []Event{
		{To: cs.caller, Kind: KindState, Call: snap, Except: 0},
	}
	if withExcept {
		events = append(events, Event{To: cs.callee, Kind: KindState, Call: snap, Reason: ReasonAnsweredElsewhere, Except: exceptConn})
	} else {
		events = append(events, Event{To: cs.callee, Kind: KindState, Call: snap, Except: 0})
	}
	return snap, outcome{events: events}
}

// Accept nimmt einen klingelnden Anruf an. conn ist die Verbindung, auf der angenommen wurde; nur
// sie bekommt KEINEN „answered_elsewhere“-Hinweis, alle anderen Tabs des Angerufenen schon (T11).
// sessionID ist die Sitzungs-ID dieser Verbindung (Sicherheitsreview Befund 6): Sie wird als die
// berechtigte Sitzung des Angerufenen hinterlegt und darf danach allein media_join machen.
func (m *Manager) Accept(user string, callID string, conn uint64, sessionID int64) (Call, error) {
	m.mu.Lock()
	cs, ok := m.calls[callID]
	if !ok {
		m.mu.Unlock()
		return Call{}, ErrNotFound
	}
	if user == cs.caller {
		m.mu.Unlock()
		return Call{}, ErrNotCallee
	}
	if user != cs.callee {
		m.mu.Unlock()
		return Call{}, ErrNotParticipant
	}
	if !m.env.Allowed(user, "call.answer") {
		m.mu.Unlock()
		return Call{}, ErrForbidden
	}
	if cs.state != StateRinging {
		m.mu.Unlock()
		// Deckt sowohl doppeltes Annehmen (schon active) als auch „nach Ende, aber noch nicht
		// vergessen“ ab. Nach echtem Ende ist der Anruf ohnehin schon aus m.calls entfernt, dann
		// greift oben ErrNotFound — dadurch ist die Fehlermeldung eindeutig nach Zeitpunkt gestaffelt.
		return Call{}, ErrWrongState
	}

	cs.setSessionFor(user, sessionID)
	call, out := m.acceptLocked(cs, true, conn)
	m.mu.Unlock()
	out.deploy(m.env)
	return call, nil
}

// Decline lehnt einen klingelnden Anruf ab. Nur der Angerufene darf das, nur solange es noch
// klingelt.
func (m *Manager) Decline(user, callID string) error {
	m.mu.Lock()
	cs, ok := m.calls[callID]
	if !ok {
		m.mu.Unlock()
		return ErrNotFound
	}
	if user == cs.caller {
		m.mu.Unlock()
		return ErrNotCallee
	}
	if user != cs.callee {
		m.mu.Unlock()
		return ErrNotParticipant
	}
	if cs.state != StateRinging {
		m.mu.Unlock()
		return ErrWrongState
	}
	out := m.endLocked(cs, ReasonDeclined, false)
	m.mu.Unlock()
	out.deploy(m.env)
	return nil
}

// Hangup legt auf. Jeder Teilnehmer darf das, die Wirkung hängt vom Zustand ab (siehe
// Paketkommentar der Reason-Konstanten).
func (m *Manager) Hangup(user, callID string) error {
	m.mu.Lock()
	cs, ok := m.calls[callID]
	if !ok {
		m.mu.Unlock()
		return ErrNotFound
	}
	if user != cs.caller && user != cs.callee {
		m.mu.Unlock()
		return ErrNotParticipant
	}

	var out outcome
	switch cs.state {
	case StateRinging:
		if user == cs.caller {
			// Der Anrufer legt auf, bevor der Angerufene abgenommen hat: „cancelled“, wie im Auftrag
			// festgelegt (der Angerufene bekommt das Ende mit diesem Grund, nicht „declined“ — er hat
			// ja nichts abgelehnt). Keine Medien-Sitzung war je offen, darum kein CloseMedia.
			out = m.endLocked(cs, ReasonCancelled, false)
		} else {
			// „Angerufener Hangup in ringing = wie Ablehnen“ (Auftrag): gleicher Grund wie Decline.
			out = m.endLocked(cs, ReasonDeclined, false)
		}
	case StateActive:
		out = m.endLocked(cs, ReasonHangup, true)
	default:
		// Ein Anruf im Zustand „ended“ existiert nicht mehr in m.calls (wird beim Enden entfernt),
		// dieser Zweig ist darum nur zur Vollständigkeit vorhanden und praktisch unerreichbar.
		m.mu.Unlock()
		return ErrWrongState
	}
	m.mu.Unlock()
	out.deploy(m.env)
	return nil
}

// SetMuted ändert die Stummschaltung eines Teilnehmers. Nur im aktiven Gespräch sinnvoll (vorher
// gibt es keine Medien-Sitzung zum Stummschalten). Dieses Paket verarbeitet kein Audio, es verwaltet
// nur den Zustand und benachrichtigt beide Seiten.
func (m *Manager) SetMuted(user, callID string, muted bool) error {
	m.mu.Lock()
	cs, ok := m.calls[callID]
	if !ok {
		m.mu.Unlock()
		return ErrNotFound
	}
	if user != cs.caller && user != cs.callee {
		m.mu.Unlock()
		return ErrNotParticipant
	}
	if cs.state != StateActive {
		m.mu.Unlock()
		return ErrWrongState
	}
	cs.muted[user] = muted
	snap := cs.snapshot()
	events := []Event{
		{To: cs.caller, Kind: KindState, Call: snap, Except: 0},
		{To: cs.callee, Kind: KindState, Call: snap, Except: 0},
	}
	m.mu.Unlock()
	outcome{events: events}.deploy(m.env)
	return nil
}

// Current liefert den laufenden oder klingelnden Anruf eines Kontos, falls vorhanden — auch für
// einen gerade erst geöffneten Tab, der bei einem laufenden Klingeln sofort mitklingeln muss.
func (m *Manager) Current(user string) (Call, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.byUser[user]
	if !ok {
		return Call{}, false
	}
	return m.calls[id].snapshot(), true
}

// IsAuthorizedSession sagt, ob sessionID die berechtigte Sitzung von user in diesem Anruf ist
// (Sicherheitsreview Befund 6): beim Anrufer die Sitzung, die Start() aufgerufen hat, beim
// Angerufenen die, die Accept() aufgerufen hat. Eine andere Sitzung desselben Kontos (zweiter Tab,
// anderes Gerät) ist NICHT berechtigt, auch wenn der Benutzername passt — media_join, die
// Signalisierung und das Gone-Aufräumen (MediaGone/MediaBack) gelten nur für die berechtigte
// Sitzung (Auftrag Punkt 2). false auch, wenn der Anruf unbekannt ist, user nicht beteiligt ist,
// oder die Seite noch keine Sitzung hinterlegt hat (Angerufener vor dem Annehmen — media_join wäre
// dort ohnehin wegen ErrWrongState/ „noch nicht angenommen“ unsinnig).
func (m *Manager) IsAuthorizedSession(user, callID string, sessionID int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	cs, ok := m.calls[callID]
	if !ok {
		return false
	}
	have, ok := cs.sessionFor(user)
	return ok && have == sessionID
}

// ConnectionLost meldet, dass eine Verbindung des Kontos geschlossen wurde. War das die letzte
// offene Verbindung (Env.Online meldet jetzt false) und steckt das Konto in einem AKTIVEN Anruf,
// beginnt die Gone-Frist. Beim Klingeln selbst gilt diese Prüfung nicht: Ein Angerufener, der noch
// gar nicht abgenommen hat, kann durch bloßes Verbindungs-Auf-und-Zu nicht „weg sein“ — dafür gibt
// es den RingTimeout.
func (m *Manager) ConnectionLost(user string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.byUser[user]
	if !ok {
		return
	}
	cs := m.calls[id]
	if cs.state != StateActive {
		return
	}
	if m.env.Online(user) {
		return
	}
	if _, pending := cs.connGoneStop[user]; pending {
		return
	}
	cs.connGoneStop[user] = m.env.AfterFunc(m.cfg.GoneTimeout, func() { m.onGoneTimeout(id, user, false) })
}

// ConnectionBack bricht eine laufende Gone-Frist ab, die ConnectionLost ausgelöst hat.
func (m *Manager) ConnectionBack(user string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.byUser[user]
	if !ok {
		return
	}
	cs := m.calls[id]
	if stop, pending := cs.connGoneStop[user]; pending {
		stop()
		delete(cs.connGoneStop, user)
	}
}

// MediaGone meldet, dass die Medienverbindung (nicht die Steuerverbindung) eines Teilnehmers im
// aktiven Anruf weg ist. Unabhängig von ConnectionLost, weil beide Verbindungen getrennt ausfallen
// können (z. B. nur das Mikrofon/der Medienkanal bricht ab, während die Steuerverbindung weiterlebt).
func (m *Manager) MediaGone(user string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.byUser[user]
	if !ok {
		return
	}
	cs := m.calls[id]
	if cs.state != StateActive {
		return
	}
	if _, pending := cs.mediaGoneStop[user]; pending {
		return
	}
	cs.mediaGoneStop[user] = m.env.AfterFunc(m.cfg.GoneTimeout, func() { m.onGoneTimeout(id, user, true) })
}

// MediaBack bricht eine laufende Gone-Frist ab, die MediaGone ausgelöst hat.
func (m *Manager) MediaBack(user string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.byUser[user]
	if !ok {
		return
	}
	cs := m.calls[id]
	if stop, pending := cs.mediaGoneStop[user]; pending {
		stop()
		delete(cs.mediaGoneStop, user)
	}
}

// onRingTimeout feuert, wenn niemand innerhalb der Klingelfrist angenommen hat.
func (m *Manager) onRingTimeout(id string) {
	m.mu.Lock()
	cs, ok := m.calls[id]
	if !ok || cs.state != StateRinging {
		// Anruf ist in der Zwischenzeit schon angenommen/abgelehnt/aufgelegt worden; der Timer wurde
		// dabei zwar gestoppt, aber ein bereits ausgelöster Lauf lässt sich nicht mehr zurückholen
		// (stop() kommt dann zu spät) — dieser zweite Zustands-Check fängt genau das ab.
		m.mu.Unlock()
		return
	}
	out := m.endLocked(cs, ReasonTimeout, true)
	m.mu.Unlock()
	out.deploy(m.env)
}

// onGoneTimeout feuert, wenn ein Teilnehmer im aktiven Anruf die Gone-Frist überschritten hat (als
// Steuerverbindung oder als Medienverbindung, siehe isMedia).
func (m *Manager) onGoneTimeout(id, user string, isMedia bool) {
	m.mu.Lock()
	cs, ok := m.calls[id]
	if !ok || cs.state != StateActive {
		m.mu.Unlock()
		return
	}
	stopMap := cs.connGoneStop
	if isMedia {
		stopMap = cs.mediaGoneStop
	}
	if _, pending := stopMap[user]; !pending {
		// Die Frist wurde inzwischen abgebrochen (ConnectionBack/MediaBack), der Timer-Lauf kam aber
		// trotzdem noch durch (gleiches Wettlauf-Muster wie bei onRingTimeout oben).
		m.mu.Unlock()
		return
	}
	delete(stopMap, user)

	other := cs.other(user)
	cs.state = StateEnded
	snap := cs.snapshot()
	sessionID := cs.sessionID
	m.removeLocked(cs)
	m.mu.Unlock()

	// Nur „der andere“ bekommt das Ende gemeldet (Auftrag: „ended/gone an den anderen“) — wer selbst
	// weg ist, hat ohnehin keine offene Verbindung mehr, die das Ereignis empfangen könnte.
	out := outcome{
		events:        []Event{{To: other, Kind: KindState, Call: snap, Reason: ReasonGone, Except: 0}},
		closeSessions: []string{sessionID},
	}
	out.deploy(m.env)
}

// endLocked beendet einen Anruf (ringing oder active) mit dem angegebenen Grund, baut die
// Benachrichtigungen für beide Teilnehmer und räumt die Buchführung auf. closeMedia bestimmt, ob
// Env.CloseMedia aufgerufen wird: beim Ablehnen/Abbrechen in ringing war nie eine Medien-Sitzung
// offen, darum dort false; bei active-Hangup und RingTimeout verlangt der Auftrag es ausdrücklich,
// darum true. Der Aufrufer hält m.mu und entsperrt danach selbst, bevor out.deploy läuft.
func (m *Manager) endLocked(cs *callState, reason Reason, closeMedia bool) outcome {
	cs.state = StateEnded
	snap := cs.snapshot()
	out := outcome{events: []Event{
		{To: cs.caller, Kind: KindState, Call: snap, Reason: reason, Except: 0},
		{To: cs.callee, Kind: KindState, Call: snap, Reason: reason, Except: 0},
	}}
	if closeMedia {
		out.closeSessions = []string{cs.sessionID}
	}
	m.removeLocked(cs)
	return out
}

// removeLocked entfernt den Anruf aus der Buchführung und stoppt alle seine Timer. Der Aufrufer
// hält m.mu.
func (m *Manager) removeLocked(cs *callState) {
	cs.stopTimers()
	delete(m.calls, cs.id)
	if m.byUser[cs.caller] == cs.id {
		delete(m.byUser, cs.caller)
	}
	if m.byUser[cs.callee] == cs.id {
		delete(m.byUser, cs.callee)
	}
}
