package httpapi

import (
	"errors"

	"openspeakeasy/internal/calls"
	"openspeakeasy/internal/rights"
)

// callErr bildet calls.Err* auf stabile Fehlercodes ab (Auftrag: „stabile code-Fehler“).
func (w *wsConn) callErr(id string, err error) {
	switch {
	case errors.Is(err, calls.ErrSelf):
		w.fail(id, "call_self", "Ein Anruf an sich selbst ist nicht möglich.")
	case errors.Is(err, calls.ErrOffline):
		w.fail(id, "call_offline", "Dieses Konto ist gerade nicht erreichbar.")
	case errors.Is(err, calls.ErrBusy):
		w.fail(id, "call_busy", "Dieses Konto ist schon in einem Anruf.")
	case errors.Is(err, calls.ErrForbidden):
		w.fail(id, "forbidden", "Dafür fehlt dir die Berechtigung.")
	case errors.Is(err, calls.ErrNotFound):
		w.fail(id, "call_not_found", "Diesen Anruf gibt es nicht (mehr).")
	case errors.Is(err, calls.ErrNotCallee):
		w.fail(id, "call_not_callee", "Nur der Angerufene darf das.")
	case errors.Is(err, calls.ErrNotParticipant):
		// Ein Fremder bekommt dieselbe Antwort wie bei einer Kennung, die es nicht gibt: Er soll nicht erfahren, ob
		// eine fremde Anruf-Kennung existiert (Handbuch „Protokoll“, Prüfbericht).
		w.fail(id, "call_not_found", "Diesen Anruf gibt es nicht (mehr).")
	case errors.Is(err, calls.ErrWrongState):
		w.fail(id, "call_wrong_state", "Der Anruf ist nicht im passenden Zustand dafür.")
	default:
		w.s.log.Error("Anruf-Anfrage fehlgeschlagen", "fehler", err)
		w.fail(id, "internal", "Das hat nicht geklappt. Der Fehler wurde protokolliert.")
	}
}

// agentCallsBlocked prüft zentral, ob ein Agent diese Anruf-/Sprachkanal-Aktion nicht darf (Vertrag
// A3: "call.start/answer, voice.connect/speak — nein in S1"). calls.Manager kennt Agenten nicht
// (sein Env.Allowed bekommt nur den zuletzt bekannten Actor und liefert ein einfaches ErrForbidden
// ohne Grund) — darum hier VOR dem eigentlichen Aufruf, mit dem stabilen Grund agent_not_allowed.
func (w *wsConn) agentCallsBlocked(id string) bool {
	if !w.actor.Agent {
		return false
	}
	w.fail(id, rights.ReasonAgentNotAllowed, "Das darf nur ein Mensch, nicht ein Agent.")
	return true
}

func (w *wsConn) callStart(in wsIn) {
	if !w.requireSessionAlive(in.ID) {
		return
	}
	if w.agentCallsBlocked(in.ID) {
		return
	}
	// Drosselung je Konto (Prüfbericht M1): bremst wiederholtes Anklingeln (Dauerklingeln eines
	// fremden Kontos), siehe internal/httpapi/ratelimit.go.
	if ok, _ := w.s.rates.calls.Allow(w.actor.UserID); !ok {
		w.fail(in.ID, "rate_limited", "Zu viele Anrufversuche in kurzer Zeit. Bitte warte kurz.")
		return
	}
	if in.Username == "" {
		w.fail(in.ID, "invalid_input", "call_start braucht username.")
		return
	}
	c, err := w.s.calls.Start(w.actor.Username, in.Username, w.actor.SessionID)
	if err != nil {
		w.callErr(in.ID, err)
		return
	}
	cv := callView(c)
	_ = w.write(wsOut{Type: "ack", ID: in.ID, Call: &cv})
}

func (w *wsConn) callAccept(in wsIn) {
	if !w.requireSessionAlive(in.ID) {
		return
	}
	if w.agentCallsBlocked(in.ID) {
		return
	}
	if in.CallID == "" {
		w.fail(in.ID, "invalid_input", "call_accept braucht call_id.")
		return
	}
	c, err := w.s.calls.Accept(w.actor.Username, in.CallID, w.connID, w.actor.SessionID)
	if err != nil {
		w.callErr(in.ID, err)
		return
	}
	cv := callView(c)
	_ = w.write(wsOut{Type: "ack", ID: in.ID, Call: &cv})
}

func (w *wsConn) callDecline(in wsIn) {
	if !w.requireSessionAlive(in.ID) {
		return
	}
	if w.agentCallsBlocked(in.ID) {
		return
	}
	if in.CallID == "" {
		w.fail(in.ID, "invalid_input", "call_decline braucht call_id.")
		return
	}
	if err := w.s.calls.Decline(w.actor.Username, in.CallID); err != nil {
		w.callErr(in.ID, err)
		return
	}
	_ = w.write(wsOut{Type: "ack", ID: in.ID})
}

func (w *wsConn) callHangup(in wsIn) {
	if !w.requireSessionAlive(in.ID) {
		return
	}
	if w.agentCallsBlocked(in.ID) {
		return
	}
	if in.CallID == "" {
		w.fail(in.ID, "invalid_input", "call_hangup braucht call_id.")
		return
	}
	if err := w.s.calls.Hangup(w.actor.Username, in.CallID); err != nil {
		w.callErr(in.ID, err)
		return
	}
	_ = w.write(wsOut{Type: "ack", ID: in.ID})
}

func (w *wsConn) callMute(in wsIn) {
	if !w.requireSessionAlive(in.ID) {
		return
	}
	if w.agentCallsBlocked(in.ID) {
		return
	}
	if in.CallID == "" || in.Muted == nil {
		w.fail(in.ID, "invalid_input", "call_mute braucht call_id und muted.")
		return
	}
	if err := w.s.calls.SetMuted(w.actor.Username, in.CallID, *in.Muted); err != nil {
		w.callErr(in.ID, err)
		return
	}
	_ = w.write(wsOut{Type: "ack", ID: in.ID})
}

// mediaJoin prüft, dass der Handelnde Teilnehmer eines AKTIVEN Anrufs ist und das Recht
// voice.connect hat, und stellt dann ein kurzlebiges Fähigkeits-Token aus (Auftrag Punkt 2). Ohne
// Medienserver (w.s.media == nil, z. B. weil er noch nicht gestartet ist) scheitert das klar mit
// einem eigenen Fehlercode statt eines internen Fehlers.
//
// Mit room_id statt call_id (M3 S1, Vertrag Abschnitt 2: "wie heute mit call_id, jetzt alternativ
// mit room_id für Sprachkanäle") läuft derselbe Medienbeitritt für die Sitzung voice:<room_id>; die
// Voraussetzung ist dann Mitgliedschaft im voice.Manager (voice_join zuvor) statt eines aktiven
// Anrufs. Die beiden Zweige teilen sich den eigentlichen Medienbeitritt (joinMediaSessionAndReply),
// damit die Wettlauf-Behandlung (onClosed/slot) nicht zweimal steht.
func (w *wsConn) mediaJoin(in wsIn) {
	if !w.requireSessionAlive(in.ID) {
		return
	}
	if w.agentCallsBlocked(in.ID) {
		return
	}
	switch {
	case in.RoomID != "":
		w.mediaJoinVoice(in)
	case in.CallID != "":
		w.mediaJoinCall(in)
	default:
		w.fail(in.ID, "invalid_input", "media_join braucht call_id oder room_id.")
	}
}

func (w *wsConn) mediaJoinCall(in wsIn) {
	c, ok := w.s.calls.Current(w.actor.Username)
	if !ok || c.ID != in.CallID {
		w.fail(in.ID, "call_not_found", "Diesen Anruf gibt es nicht (mehr).")
		return
	}
	if c.Caller != w.actor.Username && c.Callee != w.actor.Username {
		w.fail(in.ID, "call_not_participant", "Du bist an diesem Anruf nicht beteiligt.")
		return
	}
	if c.State != calls.StateActive {
		w.fail(in.ID, "call_wrong_state", "Der Anruf ist noch nicht angenommen.")
		return
	}
	// Sicherheitsreview 2026-12-10, Befund 6: Nur die Sitzung, die angerufen bzw. angenommen hat,
	// darf dem Medienraum beitreten — eine andere Sitzung desselben Kontos (zweiter Tab, anderes
	// Gerät) würde sonst per JoinReplacing (internal/media) den aktiven Teilnehmer verdrängen. Ein
	// Neuladen DERSELBEN Seite behält dieselbe Sitzungs-ID (das Cookie überlebt F5) und darf also
	// weiterhin beitreten.
	if !w.s.calls.IsAuthorizedSession(w.actor.Username, c.ID, w.actor.SessionID) {
		w.fail(in.ID, "call_other_device", "Dieser Anruf läuft auf einem anderen Gerät. Beende ihn dort, um ihn hier zu übernehmen.")
		return
	}
	if !w.s.callsEnv.Allowed(w.actor.Username, rights.VoiceConnect) {
		w.fail(in.ID, "forbidden", "Dafür fehlt dir die Berechtigung.")
		return
	}
	w.joinMediaSessionAndReply(in.ID, c.SessionID, true, func() {
		w.s.calls.MediaGone(w.actor.Username)
	}, func() {
		w.s.calls.MediaBack(w.actor.Username)
	})
}

// mediaJoinVoice ist der room_id-Zweig von media_join (M3 S1): das Konto muss laut voice.Manager
// gerade GENAU in diesem Sprachkanal sein (vorheriges voice_join) — ohne das gäbe es kein Recht,
// sich mit der Medien-Sitzung zu verbinden, und keine Teilnehmerliste, die es zeigt.
func (w *wsConn) mediaJoinVoice(in wsIn) {
	cur, ok := w.s.voice.Current(w.actor.Username)
	if !ok || cur != in.RoomID {
		w.fail(in.ID, "not_a_voice_room", "Du bist nicht in diesem Sprachkanal.")
		return
	}
	subj := rights.Subject{UserID: w.actor.UserID, Role: w.actor.Role, Agent: w.actor.Agent}
	publish := rights.Can(subj, rights.VoiceSpeak, rights.Resource{}).Allowed
	w.joinMediaSessionAndReply(in.ID, voiceSessionID(in.RoomID), publish, func() {}, func() {})
}

// joinMediaSessionAndReply ist der Medienbeitritt, den mediaJoinCall und mediaJoinVoice teilen:
// Token ausstellen, beim Medienserver beitreten, den alten Teilnehmer dieses Kontos ersetzen (ein
// Medien-Teilnehmer je Konto, serverweit — ws_calls.go-Kommentar zu mediaParticipants), media_token
// senden. onMediaGone/onMediaBack sind die Anruf-spezifischen Rückrufe (no-op für Sprachkanäle, die
// haben keine Gone-Frist auf Medienebene in S1 — die Gnadenfrist dort hängt an der
// Steuerverbindung, voice.Manager.ConnectionLost).
func (w *wsConn) joinMediaSessionAndReply(id, sessionID string, publish bool, onMediaGone, onMediaBack func()) {
	if w.s.media == nil {
		w.fail(id, "media_unavailable", "Der Medienserver ist nicht verfügbar.")
		return
	}
	token, exp := w.s.media.IssueToken(sessionID, w.actor.Username, publish, true, mediaTokenTTL)
	var slot mediaParticipantSlot // schützt den Wettlauf: onClosed kann feuern, bevor Join zurückkehrt
	part, err := w.s.media.Join(token, func(sig MediaSignal) {
		_ = w.write(wsOut{Type: "media_signal", Kind: sig.Kind, SDP: sig.SDP, Candidate: sig.Candidate})
	}, func() {
		// Der Medienserver hat die Verbindung von sich aus beendet (z. B. ICE-Fehler). removeIfCurrent
		// vergleicht gegen den tatsächlich gespeicherten Teilnehmer (über slot, unten gesetzt), damit
		// ein erneutes media_join (ersetzt den Teilnehmer) nicht durch einen verspäteten alten
		// onClosed-Rückruf kaputtgeht.
		if w.s.mediaParts.removeIfCurrent(w.actor.Username, slot.get()) {
			onMediaGone()
		}
	})
	if err != nil {
		w.s.log.Error("Medienbeitritt fehlgeschlagen", "fehler", err)
		w.fail(id, "media_join_failed", "Der Beitritt zum Medienserver ist fehlgeschlagen.")
		return
	}
	slot.set(part)
	w.s.mediaParts.replace(w.actor.Username, part)
	onMediaBack()

	exMs := exp.UnixMilli()
	_ = w.write(wsOut{Type: "media_token", ID: id, SessionID: sessionID, Token: token, ExpiresAt: &exMs})
}

// mediaSignalIn leitet eine Signalisierungsnachricht des Clients an den Medien-Teilnehmer weiter
// (Angebot/Antwort/Kandidat). Ohne vorheriges media_join gibt es keinen Teilnehmer.
func (w *wsConn) mediaSignalIn(in wsIn) {
	if !w.requireSessionAlive(in.ID) {
		return
	}
	// Sicherheitsreview 2026-12-10, Befund 6: w.s.mediaParts ist nach Benutzername indiziert (ein
	// Teilnehmer je Konto, serverweit), NICHT nach Sitzung — ohne diese Prüfung könnte eine
	// unberechtigte zweite Sitzung desselben Kontos (deren media_join schon abgelehnt wurde)
	// trotzdem Signalisierung für den Medien-Teilnehmer der tatsächlich berechtigten Sitzung senden
	// (Angebot/Antwort/ICE-Kandidaten umleiten) — schlimmer als bloßes Verdrängen. Gilt nur für einen
	// 1:1-Anruf (calls.Current ok); für Sprachkanäle (Räume) bleibt media_signal unverändert (Auftrag
	// Punkt 5: Sprachkanäle nicht ändern — dort gibt es keine einzelne „berechtigte“ Sitzung).
	if c, ok := w.s.calls.Current(w.actor.Username); ok && c.State == calls.StateActive {
		if !w.s.calls.IsAuthorizedSession(w.actor.Username, c.ID, w.actor.SessionID) {
			w.fail(in.ID, "call_other_device", "Dieser Anruf läuft auf einem anderen Gerät. Beende ihn dort, um ihn hier zu übernehmen.")
			return
		}
	}
	part, ok := w.s.mediaParts.get(w.actor.Username)
	if !ok {
		w.fail(in.ID, "media_not_joined", "Erst media_join, dann signalisieren.")
		return
	}
	if err := part.Handle(MediaSignal{Kind: in.Kind, SDP: in.SDP, Candidate: in.Candidate}); err != nil {
		w.s.log.Error("Medien-Signalisierung fehlgeschlagen", "fehler", err)
		w.fail(in.ID, "media_signal_failed", "Die Signalisierung ist fehlgeschlagen.")
		return
	}
	if in.ID != "" {
		_ = w.write(wsOut{Type: "ack", ID: in.ID})
	}
}
