package httpapi

import (
	"errors"

	"shipit-connect/internal/calls"
	"shipit-connect/internal/rights"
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

func (w *wsConn) callStart(in wsIn) {
	if !w.requireSessionAlive(in.ID) {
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
	c, err := w.s.calls.Start(w.actor.Username, in.Username)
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
	if in.CallID == "" {
		w.fail(in.ID, "invalid_input", "call_accept braucht call_id.")
		return
	}
	c, err := w.s.calls.Accept(w.actor.Username, in.CallID, w.connID)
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
func (w *wsConn) mediaJoin(in wsIn) {
	if !w.requireSessionAlive(in.ID) {
		return
	}
	if in.CallID == "" {
		w.fail(in.ID, "invalid_input", "media_join braucht call_id.")
		return
	}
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
	if !w.s.callsEnv.Allowed(w.actor.Username, rights.VoiceConnect) {
		w.fail(in.ID, "forbidden", "Dafür fehlt dir die Berechtigung.")
		return
	}
	if w.s.media == nil {
		w.fail(in.ID, "media_unavailable", "Der Medienserver ist nicht verfügbar.")
		return
	}

	token, exp := w.s.media.IssueToken(c.SessionID, w.actor.Username, true, true, mediaTokenTTL)
	var slot mediaParticipantSlot // schützt den Wettlauf: onClosed kann feuern, bevor Join zurückkehrt
	part, err := w.s.media.Join(token, func(sig MediaSignal) {
		_ = w.write(wsOut{Type: "media_signal", Kind: sig.Kind, SDP: sig.SDP, Candidate: sig.Candidate})
	}, func() {
		// Der Medienserver hat die Verbindung von sich aus beendet (z. B. ICE-Fehler): als
		// Medienverlust an den Anruf-Verwalter melden, mit derselben Gone-Frist wie ein
		// Verbindungsabbruch der Steuerverbindung. removeIfCurrent vergleicht gegen den tatsächlich
		// gespeicherten Teilnehmer (über slot, unten gesetzt), damit ein erneutes media_join (ersetzt
		// den Teilnehmer) nicht durch einen verspäteten alten onClosed-Rückruf kaputtgeht.
		if w.s.mediaParts.removeIfCurrent(w.actor.Username, slot.get()) {
			w.s.calls.MediaGone(w.actor.Username)
		}
	})
	if err != nil {
		w.s.log.Error("Medienbeitritt fehlgeschlagen", "fehler", err)
		w.fail(in.ID, "media_join_failed", "Der Beitritt zum Medienserver ist fehlgeschlagen.")
		return
	}
	slot.set(part)
	w.s.mediaParts.replace(w.actor.Username, part)
	w.s.calls.MediaBack(w.actor.Username)

	exMs := exp.UnixMilli()
	_ = w.write(wsOut{Type: "media_token", ID: in.ID, SessionID: c.SessionID, Token: token, ExpiresAt: &exMs})
}

// mediaSignalIn leitet eine Signalisierungsnachricht des Clients an den Medien-Teilnehmer weiter
// (Angebot/Antwort/Kandidat). Ohne vorheriges media_join gibt es keinen Teilnehmer.
func (w *wsConn) mediaSignalIn(in wsIn) {
	if !w.requireSessionAlive(in.ID) {
		return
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
