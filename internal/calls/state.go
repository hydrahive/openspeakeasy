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
