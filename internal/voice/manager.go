package voice

// Join trägt username als Teilnehmer in roomID ein. War das Konto schon in einem ANDEREN
// Sprachkanal, wird es dort zuerst entfernt (Vertrag Abschnitt 2: "ein Konto, ein Gespräch" —
// zugehörig zu DIESEM Paket; das Beenden eines 1:1-Anrufs macht der Aufrufer separat, siehe
// ws_voice.go, dieses Paket kennt internal/calls nicht). War es schon in GENAU diesem Kanal (z. B.
// erneutes Join nach Verbindungsabbruch, bevor die Gnadenfrist ablief): idempotent, bricht nur eine
// laufende Gnadenfrist ab.
//
// Env.SessionOpened/SessionClosed und Env.ParticipantsChanged laufen NACH dem Entsperren (wie
// calls.Manager: nie ein Rückruf unter gehaltener Sperre), aber innerhalb dieses Aufrufs — der
// Aufrufer muss sie nicht selbst anstoßen.
func (m *Manager) Join(username, roomID string) error {
	m.mu.Lock()

	var otherRoom string
	var otherClosed bool
	var otherSnap []Participant
	if old, ok := m.byUser[username]; ok && old != roomID {
		otherRoom = old
		otherClosed = m.leaveLocked(username, old)
		if !otherClosed {
			otherSnap = snapshot(m.channels[old])
		}
	}

	ch := m.channels[roomID]
	if ch == nil {
		ch = &channelState{participants: map[string]*participantState{}, goneStop: map[string]func() bool{}}
		m.channels[roomID] = ch
	}
	opened := len(ch.participants) == 0

	if _, already := ch.participants[username]; !already {
		if len(ch.participants) >= MaxParticipants {
			m.mu.Unlock()
			if otherRoom != "" {
				if otherClosed {
					m.env.SessionClosed(otherRoom)
					m.env.ParticipantsChanged(otherRoom, nil)
				} else {
					m.env.ParticipantsChanged(otherRoom, otherSnap)
				}
			}
			return ErrFull
		}
		ch.participants[username] = &participantState{}
	}
	if stop, pending := ch.goneStop[username]; pending {
		stop()
		delete(ch.goneStop, username)
	}
	m.byUser[username] = roomID
	snap := snapshot(ch)

	m.mu.Unlock()

	if otherRoom != "" {
		if otherClosed {
			m.env.SessionClosed(otherRoom)
			m.env.ParticipantsChanged(otherRoom, nil)
		} else {
			m.env.ParticipantsChanged(otherRoom, otherSnap)
		}
	}
	if opened {
		m.env.SessionOpened(roomID)
	}
	m.env.ParticipantsChanged(roomID, snap)
	return nil
}

// leaveLocked entfernt username aus roomID (Aufrufer hält m.mu). Liefert wasLast = true, wenn der
// Kanal dadurch leer wurde (und also aus der Buchführung entfernt ist).
func (m *Manager) leaveLocked(username, roomID string) (wasLast bool) {
	ch := m.channels[roomID]
	if ch == nil {
		return false
	}
	if stop, pending := ch.goneStop[username]; pending {
		stop()
		delete(ch.goneStop, username)
	}
	delete(ch.participants, username)
	if m.byUser[username] == roomID {
		delete(m.byUser, username)
	}
	if len(ch.participants) == 0 {
		delete(m.channels, roomID)
		return true
	}
	return false
}

// Leave entfernt username aus roomID. ok=false, wenn das Konto dort gar nicht war — der Aufrufer
// meldet voice_leave trotzdem als erfolgreich (Vertrag: es gibt nichts, was dabei schiefgehen
// könnte), diese Rückmeldung ist nur für Tests/Protokoll gedacht.
func (m *Manager) Leave(username, roomID string) (ok bool) {
	m.mu.Lock()
	if m.byUser[username] != roomID {
		m.mu.Unlock()
		return false
	}
	wasLast := m.leaveLocked(username, roomID)
	var snap []Participant
	if !wasLast {
		snap = snapshot(m.channels[roomID])
	}
	m.mu.Unlock()

	if wasLast {
		m.env.SessionClosed(roomID)
		m.env.ParticipantsChanged(roomID, nil)
	} else {
		m.env.ParticipantsChanged(roomID, snap)
	}
	return true
}

// SetState ändert muted/speaking eines Teilnehmers. ErrNotJoined, wenn das Konto nicht (mehr) im
// Kanal ist.
func (m *Manager) SetState(username, roomID string, muted, speaking bool) error {
	m.mu.Lock()
	ch := m.channels[roomID]
	if ch == nil {
		m.mu.Unlock()
		return ErrNotJoined
	}
	p, ok := ch.participants[username]
	if !ok {
		m.mu.Unlock()
		return ErrNotJoined
	}
	p.muted = muted
	p.speaking = speaking
	snap := snapshot(ch)
	m.mu.Unlock()

	m.env.ParticipantsChanged(roomID, snap)
	return nil
}

// Participants liefert eine Kopie der Teilnehmerliste eines Kanals (leer, auch wenn der Kanal gar
// nicht existiert — ein noch nie betretener Sprachkanal hat schlicht niemanden drin).
func (m *Manager) Participants(roomID string) []Participant {
	m.mu.Lock()
	defer m.mu.Unlock()
	return snapshot(m.channels[roomID])
}

// snapshot baut die Teilnehmerliste eines Kanals (Aufrufer hält m.mu). ch kann nil sein (leerer/
// nicht vorhandener Kanal).
func snapshot(ch *channelState) []Participant {
	if ch == nil {
		return nil
	}
	out := make([]Participant, 0, len(ch.participants))
	for u, p := range ch.participants {
		out = append(out, Participant{Username: u, Muted: p.muted, Speaking: p.speaking})
	}
	return out
}
