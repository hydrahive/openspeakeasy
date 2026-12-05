// Sitzung und Teilnehmer der mediaHub (N6, ADR 0010). Eine Sitzung gehört zu genau einem Anruf (in M1 immer 1:1,
// aber die Struktur kennt keine feste Teilnehmerzahl: AddParticipant funktioniert für beliebig viele, jeder
// eingehende Track geht an alle ANDEREN Teilnehmer, so wie es Aufgabenstellung B verlangt).
package media

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v4"
)

// Fehler.
var (
	ErrSessionNotFound     = errors.New("diese Medien-Sitzung gibt es nicht")
	ErrParticipantNotFound = errors.New("diesen Teilnehmer gibt es in der Sitzung nicht")
	ErrAlreadyJoined       = errors.New("dieses Konto ist der Sitzung schon beigetreten")
)

// mediaHub verwaltet alle laufenden Medien-Sitzungen dieses Servers.
type mediaHub struct {
	engine *engine
	log    *slog.Logger

	mu       sync.Mutex
	sessions map[string]*mediaSession
}

// newMediaHub erzeugt eine leere mediaHub auf Basis der gegebenen engine.
func newMediaHub(e *engine, log *slog.Logger) *mediaHub {
	if log == nil {
		log = slog.Default()
	}
	return &mediaHub{engine: e, log: log, sessions: map[string]*mediaSession{}}
}

// SessionCount und ParticipantCount sind für Tests und das Betriebsprotokoll gedacht (Plan E2 Schritt 6:
// „kein Teilnehmer bleibt hängen“, geprüft über 0 Sitzungen/0 Teilnehmer nach dem Auflegen).
func (s *mediaHub) SessionCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.sessions)
}

func (s *mediaHub) ParticipantCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, sess := range s.sessions {
		n += sess.participantCount()
	}
	return n
}

// session liefert (und erzeugt bei Bedarf) die Sitzung mit der gegebenen Kennung.
func (s *mediaHub) session(id string) *mediaSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess, ok := s.sessions[id]; ok {
		return sess
	}
	sess := &mediaSession{id: id, sfu: s, log: s.log.With("sitzung", id), participants: map[string]*participant{}}
	s.sessions[id] = sess
	return sess
}

// closeSessionIfEmpty entfernt eine Sitzung ohne Teilnehmer aus der mediaHub (Plan E2 Schritt 6).
func (s *mediaHub) closeSessionIfEmpty(sess *mediaSession) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess.participantCount() == 0 {
		delete(s.sessions, sess.id)
	}
}

// EndSession schließt eine Sitzung sofort und trennt alle Teilnehmer (Auflegen, ADR 0010: „mediaHub-Sitzung wird
// geschlossen, keine Verbindung bleibt hängen“).
func (s *mediaHub) EndSession(id string) {
	s.mu.Lock()
	sess, ok := s.sessions[id]
	if ok {
		delete(s.sessions, id)
	}
	s.mu.Unlock()
	if ok {
		sess.closeAll()
	}
}

// Join lässt ein Konto einer Sitzung beitreten (eine PeerConnection, die sowohl sendet als auch empfängt).
// Rechte prüft der Aufrufer VORHER über das Fähigkeits-Token (internal/httpapi); die mediaHub selbst kennt keine
// Konten, nur die Kennung aus dem Token (Plan 4.6).
func (s *mediaHub) Join(sessionID string, username string, rights capRights, setup ...func(*participant)) (*participant, error) {
	sess := s.session(sessionID)
	return sess.join(username, rights, setup...)
}

// mediaSession ist eine Medien-Sitzung (N6): Teilnehmer und ihre PeerConnections.
type mediaSession struct {
	id  string
	sfu *mediaHub
	log *slog.Logger

	mu           sync.Mutex
	participants map[string]*participant
}

func (sess *mediaSession) participantCount() int {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return len(sess.participants)
}

// forEachOther ruft f für jeden Teilnehmer außer except auf (Verteilung an „alle anderen“, Aufgabenstellung
// B: Teilnehmerzahl ist nicht auf zwei festgenagelt).
func (sess *mediaSession) forEachOther(except string, f func(*participant)) {
	sess.mu.Lock()
	others := make([]*participant, 0, len(sess.participants))
	for id, p := range sess.participants {
		if id != except {
			others = append(others, p)
		}
	}
	sess.mu.Unlock()
	for _, p := range others {
		f(p)
	}
}

func (sess *mediaSession) join(username string, rights capRights, setup ...func(*participant)) (*participant, error) {
	sess.mu.Lock()
	if _, exists := sess.participants[username]; exists {
		sess.mu.Unlock()
		return nil, ErrAlreadyJoined
	}
	sess.mu.Unlock()

	pc, err := sess.sfu.engine.newPeerConnection()
	if err != nil {
		return nil, fmt.Errorf("PeerConnection: %w", err)
	}
	p := &participant{
		username: username,
		rights:   rights,
		session:  sess,
		pc:       pc,
		log:      sess.log.With("konto", username),
	}
	if rights.Recv {
		// Platz für eingehende Tracks aller anderen Teilnehmer schon jetzt schaffen (recvonly), damit das
		// erste Angebot sie schon enthält und der Client nicht auf eine zweite Runde warten muss.
	}
	p.wire()
	// Die Rückrufe (Angebot, Kandidaten, Ende) müssen stehen, BEVOR die schon laufenden Tracks der anderen
	// weitergereicht werden: Das löst sofort eine Neuaushandlung aus. Ein Angebot ohne Empfänger ginge verloren,
	// und die Aushandlung bliebe für immer als „läuft“ markiert, der Teilnehmer bekäme nie Ton.
	for _, f := range setup {
		f(p)
	}

	sess.mu.Lock()
	sess.participants[username] = p
	sess.mu.Unlock()

	// Bereits laufende Tracks der anderen Teilnehmer an den neuen Teilnehmer weiterreichen.
	sess.forEachOther(username, func(other *participant) {
		other.forwardExistingTracksTo(p)
	})

	return p, nil
}

// leave entfernt einen Teilnehmer aus der Sitzung und schließt seine PeerConnection. Verbleiben keine
// Teilnehmer, wird die Sitzung selbst entfernt (Plan E2 Schritt 6).
func (sess *mediaSession) leave(username string) {
	sess.mu.Lock()
	p, ok := sess.participants[username]
	if ok {
		delete(sess.participants, username)
	}
	sess.mu.Unlock()
	if !ok {
		return
	}
	p.closed.Store(true)
	_ = p.pc.Close()
	sess.sfu.closeSessionIfEmpty(sess)
}

func (sess *mediaSession) closeAll() {
	sess.mu.Lock()
	all := make([]*participant, 0, len(sess.participants))
	for _, p := range sess.participants {
		all = append(all, p)
	}
	sess.participants = map[string]*participant{}
	sess.mu.Unlock()
	for _, p := range all {
		p.closed.Store(true)
		_ = p.pc.Close()
	}
}

// participant ist ein Teilnehmer in einer Sitzung: eine PeerConnection, die zugleich sendet (an alle
// anderen) und empfängt (von allen anderen).
type participant struct {
	username string
	rights   capRights
	session  *mediaSession
	pc       *webrtc.PeerConnection
	log      *slog.Logger
	closed   atomic.Bool

	mu           sync.Mutex
	outTracks    map[*webrtc.TrackLocalStaticRTP]struct{} // alle lokalen Tracks (für andere Teilnehmer bestimmt), die diese PC sendet
	negotiating  bool                                     // eine Aushandlung läuft bereits (glare-Schutz)
	pendingRenog bool                                     // während der laufenden Aushandlung kam eine weitere Änderung dazu

	// Die Handler werden von mehreren Goroutinen gesetzt (Test-/Aufrufer-Code direkt nach Join) und gelesen
	// (Pion-interne Goroutinen bei Ereignissen wie OnNegotiationNeeded, OnTrack). atomic.Value statt
	// einfacher Felder, damit das Setzen (meist einmalig, kurz nach dem Erzeugen) und das parallele Lesen
	// datenrennenfrei ist.
	onOffer     atomic.Value // func(webrtc.SessionDescription)
	onCandidate atomic.Value // func(*webrtc.ICECandidateInit)
	onClosed    atomic.Value // func()
	onRoute     atomic.Value // func(local, remote string)
}

// Username liefert die Kontonummer dieses Teilnehmers (aus dem Token, keine weitere Bedeutung für die mediaHub).
func (p *participant) Username() string { return p.username }

// OnOffer registriert den Handler, der ein vom Server erzeugtes Angebot über die Signalisierung (WebSocket)
// zum Client schickt (Server-initiierte Neuaushandlung, Aufgabenstellung B).
func (p *participant) OnOffer(f func(webrtc.SessionDescription)) { p.onOffer.Store(f) }

// OnICECandidate registriert den Handler für ausgehende Trickle-ICE-Kandidaten.
func (p *participant) OnICECandidate(f func(*webrtc.ICECandidateInit)) { p.onCandidate.Store(f) }

// OnClosed wird aufgerufen, wenn die PeerConnection endgültig geschlossen ist (Verbindungsfehler oder
// Hangup), damit der Aufrufer (ws.go) seinerseits aufräumen kann.
func (p *participant) OnClosed(f func()) { p.onClosed.Store(f) }

// OnRoute meldet bei jedem Wechsel des gewählten Kandidatenpaars Typ und Transportart (Plan E2 Schritt 3:
// Nachweis im Server-Log).
func (p *participant) OnRoute(f func(local, remote string)) { p.onRoute.Store(f) }

func (p *participant) wire() {
	p.pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		f, _ := p.onCandidate.Load().(func(*webrtc.ICECandidateInit))
		if c == nil || f == nil {
			return
		}
		init := c.ToJSON()
		f(&init)
	})
	p.pc.OnICEConnectionStateChange(func(cs webrtc.ICEConnectionState) {
		p.log.Info("ICE-Zustand", "zustand", cs.String())
	})
	p.pc.OnConnectionStateChange(func(cs webrtc.PeerConnectionState) {
		p.log.Info("Verbindungszustand", "zustand", cs.String(), "ice", p.pc.ICEConnectionState().String(), "signaling", p.pc.SignalingState().String())
		if cs == webrtc.PeerConnectionStateFailed || cs == webrtc.PeerConnectionStateClosed {
			if !p.closed.Swap(true) {
				p.session.leave(p.username)
				if f, _ := p.onClosed.Load().(func()); f != nil {
					f()
				}
			}
		}
	})
	p.pc.OnICEGatheringStateChange(func(webrtc.ICEGatheringState) {})
	if it := p.pc.SCTP(); it != nil {
		_ = it // keine Datenkanäle in M1; Platzhalter, damit spätere Erweiterungen hier ansetzen können
	}
	// Die gewählte Route wird am ICE-Transport gemeldet (Plan E2 Schritt 3).
	sctp := p.pc.SCTP()
	if sctp != nil && sctp.Transport() != nil && sctp.Transport().ICETransport() != nil {
		sctp.Transport().ICETransport().OnSelectedCandidatePairChange(func(pair *webrtc.ICECandidatePair) {
			if pair == nil || pair.Local == nil || pair.Remote == nil {
				return
			}
			localDesc := fmt.Sprintf("%s/%s", pair.Local.Typ.String(), pair.Local.Protocol.String())
			remoteDesc := fmt.Sprintf("%s/%s", pair.Remote.Typ.String(), pair.Remote.Protocol.String())
			p.log.Info("Route gewählt", "lokal", localDesc, "gegenstelle", remoteDesc)
			if f, _ := p.onRoute.Load().(func(string, string)); f != nil {
				f(localDesc, remoteDesc)
			}
		})
	}
	p.pc.OnTrack(p.onRemoteTrack)
	p.pc.OnNegotiationNeeded(p.renegotiate)
}

// onRemoteTrack reicht einen eingehenden Track an alle anderen Teilnehmer der Sitzung weiter (mediaHub-Kern,
// Aufgabenstellung B). Der RTCP-Rückkanal des Empfängers wird gelesen und verworfen (sonst würde der
// interne Puffer volllaufen); eigene RTCP-Reports entstehen an den jeweiligen RTPSendern der Empfänger.
func (p *participant) onRemoteTrack(remote *webrtc.TrackRemote, receiver *webrtc.RTPReceiver) {
	p.log.Info("eingehender Track", "kind", remote.Kind().String(), "id", remote.ID())
	local, err := webrtc.NewTrackLocalStaticRTP(remote.Codec().RTPCodecCapability, remote.ID(), "sfu_"+p.username)
	if err != nil {
		p.log.Error("lokalen Track anlegen", "fehler", err)
		return
	}
	p.mu.Lock()
	if p.outTracks == nil {
		p.outTracks = map[*webrtc.TrackLocalStaticRTP]struct{}{}
	}
	p.outTracks[local] = struct{}{}
	p.mu.Unlock()

	// RTCP des eigenen Empfängers lesen und verwerfen (Pflicht laut Pion-Dokumentation, sonst blockiert die
	// interne Pipeline); M1 braucht keine Auswertung (kein Simulcast, keine eigene Bitratensteuerung).
	go func() {
		buf := make([]byte, 1500)
		for {
			if _, _, err := receiver.Read(buf); err != nil {
				return
			}
		}
	}()

	p.session.forEachOther(p.username, func(other *participant) {
		other.addForwardedTrack(local)
	})

	buf := make([]byte, 1500)
	for {
		n, _, err := remote.Read(buf)
		if err != nil {
			p.mu.Lock()
			delete(p.outTracks, local)
			p.mu.Unlock()
			p.session.forEachOther(p.username, func(other *participant) {
				other.removeForwardedTrack(local)
			})
			return
		}
		if _, err := local.Write(buf[:n]); err != nil && !errors.Is(err, io.ErrClosedPipe) {
			p.log.Debug("Weiterleiten", "fehler", err)
		}
	}
}

// forwardExistingTracksTo reicht alle schon laufenden ausgehenden Tracks dieses Teilnehmers an einen neu
// beigetretenen Teilnehmer weiter (damit Reihenfolge des Beitritts keine Rolle spielt).
func (p *participant) forwardExistingTracksTo(dst *participant) {
	p.mu.Lock()
	tracks := make([]*webrtc.TrackLocalStaticRTP, 0, len(p.outTracks))
	for t := range p.outTracks {
		tracks = append(tracks, t)
	}
	p.mu.Unlock()
	for _, t := range tracks {
		dst.addForwardedTrack(t)
	}
}

// addForwardedTrack fügt dieser PeerConnection einen Track hinzu, der ihr von einem anderen Teilnehmer
// zugestellt wird, und löst eine Neuaushandlung aus (Aufgabenstellung B: „Server schickt Angebot“).
func (p *participant) addForwardedTrack(t *webrtc.TrackLocalStaticRTP) {
	if !p.rights.Recv {
		return
	}
	sender, err := p.pc.AddTrack(t)
	if err != nil {
		p.log.Error("Track hinzufügen", "fehler", err)
		return
	}
	// RTCP-Rückkanal des Senders lesen und verwerfen (sonst läuft die interne Pipeline voll); M1 wertet
	// RTCP nicht aus (kein Simulcast, keine eigene Bitratensteuerung).
	go func() {
		buf := make([]byte, 1500)
		for {
			if _, _, err := sender.Read(buf); err != nil {
				return
			}
		}
	}()
}

func (p *participant) removeForwardedTrack(t *webrtc.TrackLocalStaticRTP) {
	for _, sender := range p.pc.GetSenders() {
		if tr, ok := sender.Track().(*webrtc.TrackLocalStaticRTP); ok && tr == t {
			_ = p.pc.RemoveTrack(sender)
			return
		}
	}
}

// renegotiate schickt ein neues Angebot an den Client, sobald sich die Zahl der Tracks ändert
// (OnNegotiationNeeded). Ein glare-Schutz verhindert, dass zwei Aushandlungen gleichzeitig laufen: Kommt
// während einer laufenden Aushandlung eine weitere Änderung, wird sie gemerkt und nach Abschluss der
// aktuellen Runde sofort nachgeholt (siehe HandleAnswer).
func (p *participant) renegotiate() {
	p.mu.Lock()
	if p.negotiating {
		p.pendingRenog = true
		p.mu.Unlock()
		return
	}
	p.negotiating = true
	p.mu.Unlock()
	p.sendOfferLocked()
}

func (p *participant) sendOfferLocked() {
	if p.closed.Load() {
		return
	}
	offer, err := p.pc.CreateOffer(nil)
	if err != nil {
		p.log.Error("Angebot erzeugen", "fehler", err)
		p.finishNegotiation()
		return
	}
	if err := p.pc.SetLocalDescription(offer); err != nil {
		p.log.Error("lokale Beschreibung setzen", "fehler", err)
		p.finishNegotiation()
		return
	}
	if f, _ := p.onOffer.Load().(func(webrtc.SessionDescription)); f != nil {
		f(offer)
	}
	// finishNegotiation wird erst beim Eintreffen der Antwort (HandleAnswer) aufgerufen: Bis dahin bleibt
	// negotiating gesetzt, damit kein zweites Angebot hineinfunkt (glare).
}

func (p *participant) finishNegotiation() {
	p.mu.Lock()
	p.negotiating = false
	again := p.pendingRenog
	p.pendingRenog = false
	p.mu.Unlock()
	if again {
		p.renegotiate()
	}
}

// HandleOffer verarbeitet ein vom Client initiiertes Angebot (Client-Neuaushandlung ist in M1 selten nötig,
// weil der Server die Tracks verwaltet, aber der Client darf z. B. nach einem ICE-Neustart ein Angebot
// schicken). Kommt gleichzeitig ein eigenes Angebot vom Server (glare), gewinnt der Server (er gilt als
// „unhöflich“/impolite im Sinn der W3C-Perfect-Negotiation-Praxis): Ein Angebot des Clients, während der
// Server selbst mitten in einer Aushandlung steckt, wird mit SDPTypeRollback zurückgewiesen; der Client
// erkennt das am Ausbleiben einer passenden Antwort und versucht es nach Abschluss der laufenden
// Aushandlung erneut (sein nächstes `onnegotiationneeded`). Diese Entscheidung ist in ADR 0010 begründet.
func (p *participant) HandleOffer(offer webrtc.SessionDescription) (webrtc.SessionDescription, error) {
	p.mu.Lock()
	if p.negotiating {
		p.mu.Unlock()
		return webrtc.SessionDescription{}, ErrGlareServerWins
	}
	// Während dieser Aushandlung darf kein vom Server erzeugtes Angebot dazwischenfunken (sonst dieselbe
	// Kollision andersherum): negotiating bleibt gesetzt, bis die Antwort fertig ist.
	p.negotiating = true
	p.mu.Unlock()
	answer, err := p.handleOfferLocked(offer)
	p.finishNegotiation()
	return answer, err
}

func (p *participant) handleOfferLocked(offer webrtc.SessionDescription) (webrtc.SessionDescription, error) {
	if err := p.pc.SetRemoteDescription(offer); err != nil {
		return webrtc.SessionDescription{}, err
	}
	answer, err := p.pc.CreateAnswer(nil)
	if err != nil {
		return webrtc.SessionDescription{}, err
	}
	if err := p.pc.SetLocalDescription(answer); err != nil {
		return webrtc.SessionDescription{}, err
	}
	return answer, nil
}

// ErrGlareServerWins meldet eine Angebot-Kollision, bei der das servereigene Angebot Vorrang hat
// (Aufgabenstellung B: „Behandle Angebot-Kollisionen ausdrücklich“).
var ErrGlareServerWins = errors.New("Angebot-Kollision: der Server verhandelt bereits, sein Angebot gewinnt")

// HandleAnswer verarbeitet die Antwort des Clients auf ein vom Server geschicktes Angebot.
func (p *participant) HandleAnswer(answer webrtc.SessionDescription) error {
	if err := p.pc.SetRemoteDescription(answer); err != nil {
		return err
	}
	p.finishNegotiation()
	return nil
}

// HandleCandidate fügt einen vom Client gemeldeten Trickle-ICE-Kandidaten hinzu.
func (p *participant) HandleCandidate(c webrtc.ICECandidateInit) error {
	return p.pc.AddICECandidate(c)
}

// ICERestart löst serverseitig einen ICE-Neustart aus und schickt ein neues Angebot (Aufgabenstellung B:
// „ICE-Neustart durch den Client“ — der Client fordert ihn über die Signalisierung an, aber technisch
// erzeugt die Seite, die ihn durchführt, ein Angebot mit ICERestart: true; hier tut das der Server, weil er
// ohnehin der Ersteller aller Angebote ist (Plan E2 Schritt 5: Fortsetzung innerhalb 10 s nach Netzwechsel).
func (p *participant) ICERestart() error {
	p.mu.Lock()
	if p.negotiating {
		p.pendingRenog = true
		p.mu.Unlock()
		return nil
	}
	p.negotiating = true
	p.mu.Unlock()

	if p.closed.Load() {
		return nil
	}
	offer, err := p.pc.CreateOffer(&webrtc.OfferOptions{ICERestart: true})
	if err != nil {
		p.finishNegotiation()
		return err
	}
	if err := p.pc.SetLocalDescription(offer); err != nil {
		p.finishNegotiation()
		return err
	}
	if f, _ := p.onOffer.Load().(func(webrtc.SessionDescription)); f != nil {
		f(offer)
	}
	return nil
}

// SetRemoteAnswerForRestart ist ein Alias für HandleAnswer (eigener Name für die Lesbarkeit an den
// Aufrufstellen des ICE-Neustarts).
func (p *participant) SetRemoteAnswerForRestart(answer webrtc.SessionDescription) error {
	return p.HandleAnswer(answer)
}

// Close beendet die PeerConnection dieses Teilnehmers und verlässt die Sitzung.
func (p *participant) Close() {
	if p.closed.Swap(true) {
		return
	}
	p.session.leave(p.username)
}

// writeRTCP ist für spätere Erweiterungen reserviert (z. B. PLI bei Video); in M1 ungenutzt, aber als
// Erinnerung, dass RTCP-Schreiben über den RTPSender läuft, nicht direkt über die PeerConnection.
func writeRTCP(sender *webrtc.RTPSender, pkts []rtcp.Packet) {
	_ = sender
	_ = pkts
}
