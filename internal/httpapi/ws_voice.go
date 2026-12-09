// Offene Sprachkanäle über den Echtzeit-Kanal (M3 Scheibe 1, Vertrag
// docs/entwicklung/m3-s1-vertrag.md). Dieses Paket verdrahtet internal/voice (Zustandsmaschine) mit
// den offenen WebSocket-Verbindungen, dem Medienserver und rights.Can — wie ws_calls.go/calls.go es
// für internal/calls tun. internal/voice selbst kennt keine Verbindungen, keine Konten, keine Rechte.
package httpapi

import (
	"context"
	"errors"
	"time"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/rights"
	"openspeakeasy/internal/rooms"
	"openspeakeasy/internal/voice"
)

// voiceSessionID baut die Medien-Sitzungskennung eines Sprachkanals (Vertrag Abschnitt 2:
// "Medien-Sitzung: voice:<room_id>").
func voiceSessionID(roomID string) string { return "voice:" + roomID }

// voiceEnv implementiert voice.Env über den Server: Uhr/Fristen wie callsEnv, Zustellung über
// ALLE offenen Verbindungen (gefiltert durch rights.Can(RoomRead) je Verbindung), Medien-Sitzung
// über s.media.
type voiceEnv struct {
	srv *Server
	now func() time.Time
}

func (e *voiceEnv) Now() time.Time { return e.now() }

func (e *voiceEnv) AfterFunc(d time.Duration, f func()) (stop func() bool) {
	t := time.AfterFunc(d, f)
	return t.Stop
}

func (e *voiceEnv) Online(username string) bool { return e.srv.callConns.count(username) > 0 }

// SessionOpened/SessionClosed legen die Medien-Sitzung voice:<room_id> an bzw. beenden sie. Der
// Medienserver legt eine Sitzung implizit beim ersten Join an (siehe media.Server.Join); "anlegen"
// bedeutet hier also nur: nichts tun außer protokollieren, dass sie jetzt existiert — relevant ist
// vor allem SessionClosed (CloseSession, damit keine Sitzung ohne Teilnehmer verwaist).
func (e *voiceEnv) SessionOpened(roomID string) {
	e.srv.log.Debug("Sprachkanal: Medien-Sitzung angelegt", "raum", roomID)
}

func (e *voiceEnv) SessionClosed(roomID string) {
	if e.srv.media != nil {
		e.srv.media.CloseSession(voiceSessionID(roomID))
	}
}

// ParticipantsChanged verteilt voice_participants an alle offenen Verbindungen, die den Raum lesen
// dürfen (Vertrag Abschnitt 2: "an alle offenen Verbindungen, die den Raum sehen dürfen (bei
// Community: alle)"). Für S1 reicht das Recht rights.RoomRead mit der Sichtbarkeit/Mitgliedschaft
// des angefragten Raums — Abschnitt 7 bereitet private Sprachkanäle vor, indem genau diese
// Rechteprüfung (statt "an alle") schon hier steht.
func (e *voiceEnv) ParticipantsChanged(roomID string, participants []voice.Participant) {
	ctx := context.Background()
	parts := make([]voiceParticipantJSON, 0, len(participants))
	for _, p := range participants {
		parts = append(parts, voiceParticipantJSON{Username: p.Username, Muted: p.Muted, Speaking: p.Speaking})
	}
	for _, c := range e.srv.callConns.allSnapshot() {
		if !e.srv.canReadRoomCached(ctx, c.w.actor, roomID) {
			continue
		}
		_ = c.w.write(wsOut{Type: "voice_participants", RoomID: roomID, VoiceParticipants: &parts})
	}
}

// canReadRoomCached prüft rights.Can(RoomRead) für einen Raum. "Cached" ist hier nur dokumentarisch
// (kein eigener Zwischenspeicher): Get fragt die Datenbank, was für community-Räume ein schneller
// Index-Treffer ist; private Sprachkanäle (Sprachkanäle S2) laufen über denselben Mitgliedscheck wie
// private Text-Räume mit.
func (s *Server) canReadRoomCached(ctx context.Context, a rooms.Actor, roomID string) bool {
	_, err := s.rooms.Get(ctx, a, roomID)
	return err == nil
}

// kickFromVoice wirft username sofort aus einem Sprachkanal (Sprachkanäle S2, Vertrag Abschnitt B:
// "Entfernen während des Gesprächs"): wird beim Entfernen aus der Mitgliederliste eines privaten
// Sprachkanals und beim eigenen Verlassen aufgerufen, falls das Konto GERADE in diesem Kanal ist.
// voice.Manager.Leave verteilt voice_participants schon an alle mit RoomRead — aber username selbst
// hat nach dem Entfernen KEIN RoomRead mehr (private Mitgliederliste) und bekäme über den normalen
// Weg nichts mehr. Deshalb hier zusätzlich EXPLIZIT an alle offenen Verbindungen von username selbst
// senden, mit der aktuellen (schon reduzierten) Teilnehmerliste — ohne erneute Rechteprüfung: Das
// Konto darf erfahren, dass es gerade aus dem Kanal geflogen ist, auch wenn es den Raum sonst nicht
// mehr lesen darf.
func (s *Server) kickFromVoice(username, roomID string) {
	username = accounts.NormalizeUsername(username)
	if !s.voice.Leave(username, roomID) {
		return // war gar nicht in diesem Kanal
	}
	s.mediaParts.close(username)
	parts := s.voice.Participants(roomID)
	pj := make([]voiceParticipantJSON, 0, len(parts))
	for _, p := range parts {
		pj = append(pj, voiceParticipantJSON{Username: p.Username, Muted: p.Muted, Speaking: p.Speaking})
	}
	for _, c := range s.callConns.conns(username) {
		_ = c.w.write(wsOut{Type: "voice_participants", RoomID: roomID, VoiceParticipants: &pj})
	}
}

// voiceErr bildet voice.Err* auf stabile Fehlercodes ab (gleiches Muster wie callErr in ws_calls.go).
func (w *wsConn) voiceErr(id string, err error) {
	switch {
	case errors.Is(err, voice.ErrFull):
		w.fail(id, "voice_full", "Dieser Sprachkanal hat schon 25 Teilnehmer.")
	case errors.Is(err, voice.ErrNotJoined):
		w.fail(id, "voice_not_joined", "Du bist nicht in diesem Sprachkanal.")
	default:
		w.s.log.Error("Sprachkanal-Anfrage fehlgeschlagen", "fehler", err)
		w.fail(id, "internal", "Das hat nicht geklappt. Der Fehler wurde protokolliert.")
	}
}

// voiceJoin betritt einen Sprachkanal (Vertrag Abschnitt 2: voice_join). Prüft Leserecht (muss den
// Raum sehen dürfen) und dass es sich um einen Sprachkanal (kind=voice) handelt, beendet ein
// laufendes 1:1-Gespräch (ein Konto, ein Gespräch — calls.Manager kennt voice.Manager nicht, darum
// hier beide Seiten verdrahten), trägt das Konto beim voice.Manager ein und stellt ein
// Fähigkeits-Token aus (Vertrag: "Antwort ack + media_token-Nachricht wie beim Anruf").
func (w *wsConn) voiceJoin(in wsIn) {
	if !w.requireSessionAlive(in.ID) {
		return
	}
	if in.RoomID == "" {
		w.fail(in.ID, "invalid_input", "voice_join braucht room_id.")
		return
	}
	a := rooms.Actor{UserID: w.actor.UserID, Username: w.actor.Username, Role: w.actor.Role, SessionID: w.actor.SessionID, Agent: w.actor.Agent}
	room, err := w.s.rooms.Get(w.ctx, a, in.RoomID)
	if err != nil {
		var fb rooms.ErrForbidden
		switch {
		case errors.As(err, &fb):
			w.fail(in.ID, "forbidden", "Dafür fehlt dir die Berechtigung.")
		case errors.Is(err, rooms.ErrNotFound):
			w.fail(in.ID, "not_found", "Diesen Raum gibt es nicht.")
		default:
			w.s.log.Error("voice_join fehlgeschlagen", "fehler", err)
			w.fail(in.ID, "internal", "Das hat nicht geklappt. Der Fehler wurde protokolliert.")
		}
		return
	}
	if room.Kind != rights.KindVoice {
		w.fail(in.ID, "not_a_voice_room", "Dieser Raum ist kein Sprachkanal.")
		return
	}
	subj := rights.Subject{UserID: a.UserID, Role: a.Role, Agent: a.Agent}
	if d := rights.Can(subj, rights.VoiceConnect, rights.Resource{Exists: true, Visibility: room.Visibility, IsMember: room.Member, Kind: room.Kind}); !d.Allowed {
		if d.Reason == rights.ReasonAgentNotAllowed {
			w.fail(in.ID, rights.ReasonAgentNotAllowed, "Das darf nur ein Mensch, nicht ein Agent.")
			return
		}
		w.fail(in.ID, "forbidden", "Dafür fehlt dir die Berechtigung.")
		return
	}

	// Ein Konto führt höchstens EIN Gespräch gleichzeitig (Vertrag Abschnitt 2): ein laufendes
	// 1:1-Gespräch wird beendet, BEVOR der Sprachkanal betreten wird (Hangup ruft CloseMedia/Deliver
	// über callsEnv auf, synchron — der Anrufpartner bekommt sein Ende noch vor dem voice_join-ack).
	if cur, ok := w.s.calls.Current(w.actor.Username); ok {
		_ = w.s.calls.Hangup(w.actor.Username, cur.ID)
	}

	if err := w.s.voice.Join(w.actor.Username, in.RoomID); err != nil {
		w.voiceErr(in.ID, err)
		return
	}

	// Antwort ack + media_token in einem Zug (Vertrag Abschnitt 2) — joinMediaSessionAndReply
	// schreibt beide Nachrichten (ack für das Token selbst, media_token als eigene Nachricht). Erst
	// das ack für voice_join selbst (bestätigt den Beitritt zum Kanal), damit der Client nicht auf
	// die (etwas spätere) Medien-Antwort warten muss, um zu wissen, dass er drin ist.
	_ = w.write(wsOut{Type: "ack", ID: in.ID, RoomID: in.RoomID})
	publish := rights.Can(subj, rights.VoiceSpeak, rights.Resource{}).Allowed
	w.joinMediaSessionAndReply("", voiceSessionID(in.RoomID), publish, func() {}, func() {})
}

// voiceLeave verlässt einen Sprachkanal (Vertrag Abschnitt 2: voice_leave). Schließt auch den
// Medien-Teilnehmer dieser Verbindung (sonst bliebe eine tote WebRTC-Verbindung bestehen, bis der
// Medienserver selbst einen Fehler bemerkt).
func (w *wsConn) voiceLeave(in wsIn) {
	if !w.requireSessionAlive(in.ID) {
		return
	}
	if in.RoomID == "" {
		w.fail(in.ID, "invalid_input", "voice_leave braucht room_id.")
		return
	}
	// Den Medien-Teilnehmer nur schließen, wenn das Konto wirklich in DIESEM Kanal war — sonst träfe
	// ein verirrtes voice_leave den Medien-Teilnehmer eines laufenden 1:1-Gesprächs.
	if w.s.voice.Leave(w.actor.Username, in.RoomID) {
		w.s.mediaParts.close(w.actor.Username)
	}
	_ = w.write(wsOut{Type: "ack", ID: in.ID})
}

// voiceState meldet den eigenen Zustand (muted/speaking). Drosselung 5/s je Verbindung (Vertrag
// Abschnitt 2: "speaking höchstens 5×/s je Verbindung").
func (w *wsConn) voiceState(in wsIn) {
	if !w.requireSessionAlive(in.ID) {
		return
	}
	if in.RoomID == "" || in.Muted == nil || in.Speaking == nil {
		w.fail(in.ID, "invalid_input", "voice_state braucht room_id, muted und speaking.")
		return
	}
	if ok, _ := w.s.rates.voiceState.Allow(w.actor.UserID); !ok {
		w.fail(in.ID, "rate_limited", "Zu viele Zustandsänderungen in kurzer Zeit. Bitte warte kurz.")
		return
	}
	if err := w.s.voice.SetState(w.actor.Username, in.RoomID, *in.Muted, *in.Speaking); err != nil {
		w.voiceErr(in.ID, err)
		return
	}
	_ = w.write(wsOut{Type: "ack", ID: in.ID})
}
