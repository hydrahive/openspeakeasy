package voice

// Gnadenfrist bei Verbindungsverlust (Vertrag M3 S1 Abschnitt 2: "wie beim Anruf mit Gnadenfrist
// (calls.ConnectionLost-Muster): 15 s, dann gilt der Teilnehmer als gegangen"). Ein kurzer
// Netzwerkhänger oder ein Tab-Wechsel ohne saubere Trennung soll einen Teilnehmer nicht sofort aus
// der angezeigten Liste werfen; erst nach Ablauf der Frist, ohne dass eine andere Verbindung
// desselben Kontos im selben Kanal wieder aufgetaucht ist, gilt er als gegangen.

// ConnectionLost meldet, dass eine Verbindung des Kontos geschlossen wurde. War das die letzte
// offene Verbindung (Env.Online meldet jetzt false) und steckt das Konto in einem Sprachkanal,
// beginnt die Gone-Frist für GENAU diesen Kanal.
func (m *Manager) ConnectionLost(username string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	roomID, ok := m.byUser[username]
	if !ok {
		return
	}
	if m.env.Online(username) {
		return
	}
	ch := m.channels[roomID]
	if ch == nil {
		return
	}
	if _, pending := ch.goneStop[username]; pending {
		return
	}
	ch.goneStop[username] = m.env.AfterFunc(m.cfg.GoneTimeout, func() { m.onGoneTimeout(username, roomID) })
}

// ConnectionBack bricht eine laufende Gone-Frist ab (eine andere Verbindung desselben Kontos ist
// wieder da, z. B. ein zweiter Tab oder ein Neuladen VOR Ablauf der Frist — ohne erneutes voice_join,
// das ohnehin schon selbst die Frist abbricht, siehe Join).
func (m *Manager) ConnectionBack(username string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	roomID, ok := m.byUser[username]
	if !ok {
		return
	}
	ch := m.channels[roomID]
	if ch == nil {
		return
	}
	if stop, pending := ch.goneStop[username]; pending {
		stop()
		delete(ch.goneStop, username)
	}
}

// onGoneTimeout feuert, wenn die Gnadenfrist eines Teilnehmers abgelaufen ist, ohne dass sie
// abgebrochen wurde (ConnectionBack oder erneutes Join).
func (m *Manager) onGoneTimeout(username, roomID string) {
	m.mu.Lock()
	ch := m.channels[roomID]
	if ch == nil {
		m.mu.Unlock()
		return
	}
	if _, pending := ch.goneStop[username]; !pending {
		// Die Frist wurde inzwischen abgebrochen, der Timer-Lauf kam aber trotzdem noch durch
		// (gleiches Wettlauf-Muster wie calls.Manager.onGoneTimeout).
		m.mu.Unlock()
		return
	}
	delete(ch.goneStop, username)
	wasLast := m.leaveLocked(username, roomID)
	var snap []Participant
	if !wasLast {
		snap = snapshot(ch)
	}
	m.mu.Unlock()

	if wasLast {
		m.env.SessionClosed(roomID)
		m.env.ParticipantsChanged(roomID, nil)
	} else {
		m.env.ParticipantsChanged(roomID, snap)
	}
}
