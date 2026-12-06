package media

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
)

// DefaultTokenTTL ist die Standard-Gültigkeit eines Fähigkeits-Token (Plan N5: „Gültigkeit 5 Minuten“).
const DefaultTokenTTL = 5 * time.Minute

// Config steuert den Medienserver (siehe internal/config: SPEAKEASY_MEDIA_PORT, SPEAKEASY_MEDIA_PUBLIC_IPS,
// SPEAKEASY_MEDIA_ALLOW_LOOPBACK). Das Paket kennt keine Adresse von sich aus.
type Config struct {
	Port          int      // gilt für UDP und TCP; 0 = freier Port (Tests)
	PublicIPs     []string // optional: Adressen, die als Kandidaten gemeldet werden
	AllowLoopback bool     // nur Tests und lokale Entwicklung
	Secret        []byte   // Schlüssel der Fähigkeits-Token (aus dem Serverschlüssel abgeleitet)
	Logger        *slog.Logger
	Now           func() time.Time // optional, für Tests
}

// Signal ist eine Signalisierungsnachricht zwischen Client und Medienserver (über den WebSocket).
type Signal struct {
	Kind      string // "offer", "answer" oder "candidate"
	SDP       string // bei offer und answer
	Candidate string // bei candidate: JSON eines ICECandidateInit
}

// Server ist der Medienserver (SFU, ADR 0010). Er kennt nur Token, keine Konten.
type Server struct {
	cfg    Config
	log    *slog.Logger
	now    func() time.Time
	engine *engine
	hub    *mediaHub

	mu     sync.Mutex
	closed bool
	// live hält die angemeldeten Teilnehmer je Sitzung und Benutzername: zum Ersetzen bei erneutem Beitritt
	// und damit CloseSession und Close auch onClosed auslösen (der innere Teilnehmer meldet nur Abbrüche).
	live map[string]map[string]*Participant

	// joinHook ist NUR für Tests gedacht (Prüfbericht N3): er läuft in Join(), direkt nachdem der Hub-Beitritt
	// feststeht, aber BEVOR der Eintrag in live angelegt wird — genau das Fenster, in dem das Rennen auftritt.
	// Ein Feld an dieser einzelnen Server-Instanz statt einer Paket-Variable: Jeder Test baut seinen eigenen
	// Server, es gibt also kein Testrennen zwischen parallelen Tests (vgl. N5, wo genau das schiefging).
	joinHook func()
}

// New bindet UDP und TCP auf dem Port. Ein belegter Port ist ein Fehler.
func New(cfg Config) (*Server, error) {
	if len(cfg.Secret) == 0 {
		return nil, errors.New("Medienserver: Secret fehlt")
	}
	log := cfg.Logger
	if log == nil {
		log = slog.Default()
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	e, err := newEngine(engineConfig{Port: cfg.Port, PublicIPs: cfg.PublicIPs, AllowLoopback: cfg.AllowLoopback, Log: log})
	if err != nil {
		return nil, err
	}
	return &Server{cfg: cfg, log: log, now: now, engine: e, hub: newMediaHub(e, log), live: map[string]map[string]*Participant{}}, nil
}

// Port liefert den tatsächlich belegten Port.
func (s *Server) Port() int {
	if ua, ok := s.engine.udpConn.LocalAddr().(*net.UDPAddr); ok {
		return ua.Port
	}
	return s.cfg.Port
}

// Stats liefert die Zahl der Sitzungen und Teilnehmer (für Betriebsprotokoll und Tests).
func (s *Server) Stats() (sessions, participants int) {
	return s.hub.SessionCount(), s.hub.ParticipantCount()
}

// Close beendet alle Sitzungen und gibt die Ports frei.
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	var ids []string
	for id := range s.live {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		s.CloseSession(id)
	}
	return s.engine.Close()
}

// CloseSession schließt alle Teilnehmer der Sitzung; jedes onClosed kommt genau einmal.
func (s *Server) CloseSession(id string) {
	s.mu.Lock()
	m := s.live[id]
	delete(s.live, id)
	list := make([]*Participant, 0, len(m))
	for _, p := range m {
		list = append(list, p)
	}
	s.mu.Unlock()
	for _, p := range list {
		p.Close()
	}
	s.hub.EndSession(id) // räumt eine Sitzung ab, die ohne Teilnehmer in der Liste übrig wäre
}

// Participant ist ein Teilnehmer, wie ihn die Signalisierung sieht.
type Participant struct {
	srv      *Server
	username string
	session  string
	p        *participant
	send     func(Signal)
	onClosed func()

	once  sync.Once
	mu    sync.Mutex
	route string
	muted bool

	// liveDone wird unter s.mu zusammen mit jedem Entfernen aus s.live gesetzt, und zwar auch dann, wenn beim
	// Entfernen noch gar kein Eintrag da war (Prüfbericht N3): Der innere Hub-Teilnehmer kann enden, BEVOR
	// Join() seinen eigenen Eintrag in s.live überhaupt angelegt hat — durch ein Auflegen im Fenster zwischen
	// Hub-Beitritt und Eintrag, oder weil ein späterer Beitritt desselben Kontos ihn im Hub schon verdrängt
	// hat. Join() prüft liveDone, bevor es einen Eintrag anlegt: Ist er schon gesetzt, würde der Eintrag einen
	// bereits toten Teilnehmer als lebend zeigen (verwaister Eintrag ohne onClosed, oder ein überholter
	// Gewinner, der den tatsächlichen Sieger aus s.live verdrängt). Beide Fälle sind mit Prüferproben belegt.
	liveDone bool
	// inLive wird unter s.mu gesetzt, wenn Join den Teilnehmer erfolgreich in s.live einträgt. finish meldet das Ende
	// (onClosed) NUR dann: Ein Beitritt, den Join dem Aufrufer als gescheitert meldet (ErrReplaced, weil er schon vor
	// seinem Eintrag verdrängt oder aufgelegt wurde), darf nicht zusätzlich als „beendet“ gemeldet werden. Früher
	// geschah genau das, und unter Last kam bei gleichzeitigen Beitritten desselben Kontos eine Endmeldung mehr als
	// erfolgreiche Beitritte (gemessen 8 von 80 Läufen). Im Betrieb meldete ws_calls dann womöglich einen
	// Medienverlust für ein Konto, dessen neuer Teilnehmer lebte.
	inLive bool
}

// Join prüft das Token (Signatur, Ablauf, Rechte) und nimmt den Teilnehmer in die Sitzung auf. send bekommt alle
// Nachrichten des Servers an den Client (Angebot, Antwort, Kandidaten). onClosed wird genau einmal gerufen,
// wenn der Teilnehmer endet (Close, CloseSession, Verbindungsfehler), und nur für einen Teilnehmer, den Join
// erfolgreich zurückgegeben hat; ein gescheiterter Beitritt (Fehler, ErrReplaced) meldet nie ein Ende. Tritt derselbe Benutzername einer Sitzung
// erneut bei (Neuladen, neuer Tab), ersetzt der neue Teilnehmer den alten; dessen onClosed feuert.
func (s *Server) Join(token string, send func(Signal), onClosed func()) (*Participant, error) {
	c, err := VerifyToken(s.cfg.Secret, token, s.now())
	if err != nil {
		return nil, err
	}
	p := &Participant{srv: s, username: c.Username, session: c.SessionID, send: send, onClosed: onClosed}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, errors.New("Medienserver ist beendet")
	}
	s.mu.Unlock()
	// Tritt ein Konto erneut bei (zweiter Tab, Neuladen), ersetzt der neue Teilnehmer den alten; die Sitzung erledigt das
	// unteilbar (JoinReplacing). Der Server schließt den Vorgänger nicht selbst: Solange dessen Beitritt noch läuft,
	// steht er noch nicht in s.live (Prüfbericht Befund 1).
	in, err := s.hub.JoinReplacing(c.SessionID, c.Username, capRights{Send: c.Publish, Recv: c.Subscribe}, p.wireSignals(s))
	if err != nil {
		return nil, err
	}
	p.p = in
	if s.joinHook != nil {
		s.joinHook()
	}

	s.mu.Lock()
	// Zwischen dem Hub-Beitritt (oben) und diesem Eintrag kann der Teilnehmer schon zu Ende sein: Auflegen
	// (CloseSession/EndSession) im genau diesem Fenster, oder ein weiterer Beitritt desselben Kontos hat ihn im
	// Hub schon verdrängt. In beiden Fällen hat wireSignals' OnClosed-Rückruf längst p.finish() gerufen, und
	// liveDone steht (unter derselben Sperre gesetzt). Jetzt noch einzutragen hieße: ein Eintrag für einen
	// Toten, ohne dass je ein weiteres onClosed käme (Prüfbericht N3) — oder, beim Überholen, ein Eintrag, der
	// auf den Verdrängten zeigt, während der tatsächliche Sieger keinen bekommt. Ein Prüfen-dann-Eintragen
	// unter EINER Sperre statt zwei getrennten Schritten macht den Ablauf unteilbar.
	if p.liveDone {
		s.mu.Unlock()
		return nil, ErrReplaced
	}
	if s.live[c.SessionID] == nil {
		s.live[c.SessionID] = map[string]*Participant{}
	}
	s.live[c.SessionID][c.Username] = p
	p.inLive = true
	s.mu.Unlock()
	return p, nil
}

// wireSignals verdrahtet die Rückrufe des Medienteilnehmers mit dem Teilnehmer des Servers. Sie müssen stehen, bevor die
// Tracks der anderen weitergereicht werden (siehe mediaSession.join).
func (p *Participant) wireSignals(s *Server) func(*participant) {
	return func(in *participant) {
		in.OnOffer(func(o webrtc.SessionDescription) { p.emit(Signal{Kind: "offer", SDP: o.SDP}) })
		in.OnICECandidate(func(ci *webrtc.ICECandidateInit) {
			b, err := json.Marshal(ci)
			if err != nil {
				return
			}
			p.emit(Signal{Kind: "candidate", Candidate: string(b)})
		})
		in.OnRoute(func(local, remote string) {
			p.mu.Lock()
			p.route = local
			p.mu.Unlock()
			s.log.Info("Medienroute", "sitzung", p.session, "konto", p.username, "lokal", local, "gegenstelle", remote)
		})
		in.OnClosed(func() { p.finish() }) // Abbruch durch Verbindungsfehler
	}
}

func (p *Participant) emit(sig Signal) {
	if p.send != nil {
		p.send(sig)
	}
}

// finish meldet das Ende genau einmal und trägt den Teilnehmer aus der Liste aus. liveDone wird IMMER gesetzt,
// auch wenn p noch gar nicht in s.live stand (Prüfbericht N3): Join() prüft das, bevor es einen Eintrag anlegt.
func (p *Participant) finish() {
	p.once.Do(func() {
		p.srv.mu.Lock()
		p.liveDone = true
		melden := p.inLive // nur ein von Join erfolgreich zurückgegebener Teilnehmer wird als beendet gemeldet
		if m := p.srv.live[p.session]; m != nil && m[p.username] == p {
			delete(m, p.username)
			if len(m) == 0 {
				delete(p.srv.live, p.session)
			}
		}
		p.srv.mu.Unlock()
		if melden && p.onClosed != nil {
			p.onClosed()
		}
	})
}

// Username ist der Benutzername aus dem Token.
func (p *Participant) Username() string { return p.username }

// Close beendet den Teilnehmer und meldet onClosed (einmal).
func (p *Participant) Close() {
	p.p.Close()
	p.finish()
}

// Route nennt das gewählte Kandidatenpaar (z. B. „host/udp“, „host/tcp“), solange keines gewählt ist „unbekannt“.
func (p *Participant) Route() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.route == "" {
		return "unbekannt"
	}
	return p.route
}

// SetMuted merkt die Stummschaltung (nur fürs Protokoll). Stumm macht der Client selbst, indem er keinen Ton sendet.
func (p *Participant) SetMuted(m bool) {
	p.mu.Lock()
	p.muted = m
	p.mu.Unlock()
	p.srv.log.Debug("Stummschaltung", "sitzung", p.session, "konto", p.username, "stumm", m)
}

// Handle verarbeitet eine Nachricht des Clients: offer (Antwort kommt über send), answer (auf ein Angebot des
// Servers), candidate.
func (p *Participant) Handle(sig Signal) error {
	switch sig.Kind {
	case "offer":
		ans, err := p.p.HandleOffer(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: sig.SDP})
		if errors.Is(err, ErrGlareServerWins) {
			// Angebotskollision (ADR 0010): Der Server ist die „unhöfliche“ Seite der Perfect Negotiation und
			// ignoriert das Angebot des Clients stillschweigend. Das eigene Angebot des Servers ist unterwegs;
			// der Client (die „höfliche“ Seite) rollt sein Angebot zurück und beantwortet das des Servers.
			// Ein Fehler wäre hier falsch: Es ist der erwartete Ablauf, kein Defekt.
			p.srv.log.Debug("Angebot des Clients bei laufender Aushandlung ignoriert", "sitzung", p.session, "konto", p.username)
			return nil
		}
		if err != nil {
			return err
		}
		p.emit(Signal{Kind: "answer", SDP: ans.SDP})
		return nil
	case "answer":
		return p.p.HandleAnswer(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: sig.SDP})
	case "candidate":
		var ci webrtc.ICECandidateInit
		if err := json.Unmarshal([]byte(sig.Candidate), &ci); err != nil {
			return fmt.Errorf("Kandidat: %w", err)
		}
		return p.p.HandleCandidate(ci)
	}
	return fmt.Errorf("unbekannte Signalart %q", sig.Kind)
}
