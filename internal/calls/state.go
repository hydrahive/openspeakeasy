package calls

import "time"

// callState ist der interne, veränderliche Zustand eines Anrufs. Call (außen) ist nur ein
// Schnappschuss davon.
type callState struct {
	id        string
	caller    string
	callee    string
	state     State
	muted     map[string]bool
	sessionID string
	started   time.Time

	// callerSessionID/calleeSessionID (Sicherheitsreview 2026-12-10, Befund 6): die Sitzungs-ID
	// (Actor.SessionID, aus internal/rooms — NICHT die rohe WS-Verbindungskennung) der jeweils
	// „berechtigten“ Seite: beim Anrufer die Sitzung, die Start() aufgerufen hat; beim Angerufenen die
	// Sitzung, die Accept() aufgerufen hat. Nur diese Sitzung darf media_join/media_signal für diesen
	// Anruf machen — eine andere Sitzung desselben Kontos (zweiter Tab, anderes Gerät) nicht, auch
	// wenn sie denselben Benutzernamen hat. Eine Sitzungs-ID bleibt über ein Neuladen derselben Seite
	// (F5) gleich (das Sitzungs-Cookie überlebt das), eine neue Anmeldung oder ein anderes Gerät hat
	// dagegen immer eine neue — genau die Unterscheidung, die der Auftrag verlangt. calleeSessionID
	// ist 0, solange noch niemand angenommen hat (Zustand ringing).
	callerSessionID int64
	calleeSessionID int64

	// ringStop beendet die Klingelfrist (RingTimeout). Nil, sobald sie nicht mehr läuft (angenommen,
	// abgelehnt, aufgelegt oder schon ausgelöst).
	ringStop func() bool

	// connGoneStop/mediaGoneStop halten je Benutzer die laufende GoneTimeout-Frist fest (Verbindung
	// bzw. Medien-Sitzung verschwunden, nur im aktiven Anruf relevant). Zwei getrennte Landkarten,
	// weil Verbindungs- und Medienverlust unabhängige Signale sind (z. B. die Steuerverbindung lebt
	// noch, aber die Medienverbindung ist weg, oder umgekehrt).
	connGoneStop  map[string]func() bool
	mediaGoneStop map[string]func() bool
}

func newCallState(id, caller, callee string, started time.Time) *callState {
	return &callState{
		id:            id,
		caller:        caller,
		callee:        callee,
		state:         StateRinging,
		muted:         map[string]bool{},
		sessionID:     id, // Medien-Sitzung ist in M1 immer gleich der Anruf-Kennung (ein Medienraum je Anruf).
		started:       started,
		connGoneStop:  map[string]func() bool{},
		mediaGoneStop: map[string]func() bool{},
	}
}

// snapshot liefert eine unabhängige Kopie nach außen. Muted wird kopiert, damit niemand außerhalb
// des Pakets (oder ein später laufender Verbraucher des Events) die Landkarte verändert, die der
// Manager noch benutzt — sonst gäbe es ein Datenrennen, das -race melden würde.
func (cs *callState) snapshot() Call {
	muted := make(map[string]bool, len(cs.muted))
	for k, v := range cs.muted {
		muted[k] = v
	}
	return Call{
		ID:        cs.id,
		Caller:    cs.caller,
		Callee:    cs.callee,
		State:     cs.state,
		Muted:     muted,
		SessionID: cs.sessionID,
		Started:   cs.started,
	}
}

// other liefert den jeweils anderen Teilnehmer.
func (cs *callState) other(user string) string {
	if user == cs.caller {
		return cs.callee
	}
	return cs.caller
}

// sessionFor liefert die hinterlegte, berechtigte Sitzungs-ID einer Seite (Sicherheitsreview Befund
// 6). ok ist false, wenn user an diesem Anruf nicht beteiligt ist ODER die Seite noch keine Sitzung
// hinterlegt hat (Angerufener vor dem Annehmen).
func (cs *callState) sessionFor(user string) (id int64, ok bool) {
	switch user {
	case cs.caller:
		return cs.callerSessionID, cs.callerSessionID != 0
	case cs.callee:
		return cs.calleeSessionID, cs.calleeSessionID != 0
	default:
		return 0, false
	}
}

// setSessionFor hinterlegt die berechtigte Sitzungs-ID einer Seite (Start für den Anrufer, Accept
// für den Angerufenen) — auch bei einer ÜBERNAHME (Vertrag/ADR-Nachtrag: dieselbe Seite darf mit
// einer neuen Sitzung erneut annehmen/anrufen, z. B. Gegenanruf-Fall, oder künftig call_transfer).
func (cs *callState) setSessionFor(user string, sessionID int64) {
	switch user {
	case cs.caller:
		cs.callerSessionID = sessionID
	case cs.callee:
		cs.calleeSessionID = sessionID
	}
}

// stopTimers beendet alle noch laufenden Fristen dieses Anrufs. Wird beim Ende aufgerufen, damit
// kein Timer nach dem Vergessen des Anrufs noch feuert (Auftrag: „keine hängenden Timer nach Ende“).
func (cs *callState) stopTimers() {
	if cs.ringStop != nil {
		cs.ringStop()
		cs.ringStop = nil
	}
	for u, stop := range cs.connGoneStop {
		stop()
		delete(cs.connGoneStop, u)
	}
	for u, stop := range cs.mediaGoneStop {
		stop()
		delete(cs.mediaGoneStop, u)
	}
}
