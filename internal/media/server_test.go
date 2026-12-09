package media

import (
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

// Tests gegen die Außenschnittstelle (Server, Join, Participant, Signal). Die Gegenseite ist je ein echter
// Pion-Client mit eigener Engine (wie ein eigener Browser), verbunden über Loopback und über Signal.

func newTestServer(t *testing.T) *Server {
	t.Helper()
	s, err := New(Config{Port: 0, AllowLoopback: true, Secret: testSecret})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func tokenFor(sess, user string, pub, sub bool) string {
	return IssueToken(testSecret, Claims{SessionID: sess, Username: user, Publish: pub, Subscribe: sub, Expires: time.Now().Add(time.Minute)})
}

// peer ist ein Pion-Client, der sich per Signal mit dem Server verbindet.
type peer struct {
	t        *testing.T
	pc       *webrtc.PeerConnection
	p        *Participant
	track    *webrtc.TrackLocalStaticRTP
	closed   atomic.Int32
	finished atomic.Bool
	recv     chan *rtp.Packet
	neg      sync.Mutex // Angebot und Antwort laufen strikt nacheinander
	did      bool       // eine erste Aushandlung hat schon stattgefunden (eigenes Angebot oder Server-Angebot)
	mu       sync.Mutex
	// Signale des Servers können eintreffen, bevor Join zurückkehrt (dann ist p noch nil).
	ready chan struct{}
}

// newPeer verbindet einen Client. late=true: Der Teilnehmer tritt einer Sitzung mit laufenden Tracks bei; dann
// schickt der Server sofort ein Angebot, und der Client wartet darauf, statt ein eigenes zu schicken (Pion kann
// ein eigenes Angebot nicht zurückrollen, ein Browser schon; die Kollision selbst prüft TestGlareServerWins).
func newPeer(t *testing.T, srv *Server, sess, user string, send bool, late ...bool) *peer {
	t.Helper()
	pc, err := newClientEngine(t).newPeerConnection()
	if err != nil {
		t.Fatal(err)
	}
	pe := &peer{t: t, pc: pc, recv: make(chan *rtp.Packet, 256), ready: make(chan struct{})}
	// Zuerst als beendet kennzeichnen, dann schließen: Späte Angebote des Servers in der Aufräumphase sind kein Defekt.
	t.Cleanup(func() { pe.finished.Store(true); _ = pc.Close() })
	if !send {
		if _, err := pc.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
			t.Fatal(err)
		}
	}
	if send {
		tr, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "audio", user)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pc.AddTrack(tr); err != nil {
			t.Fatal(err)
		}
		pe.track = tr
	}
	pc.OnTrack(func(remote *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		go func() {
			for {
				pkt, _, err := remote.ReadRTP()
				if err != nil {
					return
				}
				select {
				case pe.recv <- pkt:
				default:
				}
			}
		}()
	})
	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			return
		}
		b, _ := json.Marshal(c.ToJSON())
		<-pe.ready
		_ = pe.p.Handle(Signal{Kind: "candidate", Candidate: string(b)})
	})

	p, err := srv.Join(tokenFor(sess, user, true, true), pe.onServerSignal, func() { pe.closed.Add(1) })
	if err != nil {
		t.Fatalf("Join %s: %v", user, err)
	}
	pe.p = p
	close(pe.ready)

	if len(late) > 0 && late[0] {
		waitUntil(t, func() bool { pe.neg.Lock(); defer pe.neg.Unlock(); return pe.did }, 10*time.Second)
		return pe
	}
	pe.neg.Lock()
	defer pe.neg.Unlock()
	if pe.did { // das Angebot des Servers war schneller und hat unsere Spur schon mitverhandelt
		return pe
	}
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := pc.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	pe.did = true
	if err := p.Handle(Signal{Kind: "offer", SDP: offer.SDP}); err != nil {
		t.Fatalf("Handle offer: %v", err)
	}
	return pe
}

// onServerSignal verarbeitet alles, was der Server dem Client schickt.
func (pe *peer) onServerSignal(sig Signal) {
	switch sig.Kind {
	case "answer":
		if err := pe.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: sig.SDP}); err != nil {
			pe.errf("Antwort setzen: %v", err)
		}
	case "offer":
		if pe.pc.ConnectionState() == webrtc.PeerConnectionStateClosed {
			return
		}
		<-pe.ready
		pe.neg.Lock()
		defer pe.neg.Unlock()
		pe.did = true
		if err := pe.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: sig.SDP}); err != nil {
			pe.errf("Server-Angebot setzen: %v", err)
			return
		}
		ans, err := pe.pc.CreateAnswer(nil)
		if err != nil {
			pe.errf("Antwort erzeugen: %v", err)
			return
		}
		if err := pe.pc.SetLocalDescription(ans); err != nil {
			pe.errf("Antwort lokal: %v", err)
			return
		}
		if err := pe.p.Handle(Signal{Kind: "answer", SDP: ans.SDP}); err != nil {
			pe.errf("Antwort an Server: %v", err)
		}
	case "candidate":
		var ci webrtc.ICECandidateInit
		if err := json.Unmarshal([]byte(sig.Candidate), &ci); err != nil {
			pe.t.Errorf("Kandidat: %v", err)
			return
		}
		_ = pe.pc.AddICECandidate(ci)
	}
}

// errf meldet einen Fehler, aber nicht, wenn der Client schon geschlossen ist: Ein spätes Angebot des Servers in
// der Aufräumphase des Tests ist normal und kein Defekt.
func (pe *peer) errf(format string, err error) {
	if pe.finished.Load() || pe.pc.ConnectionState() == webrtc.PeerConnectionStateClosed {
		return
	}
	pe.t.Errorf(format, err)
}

// pump sendet Pakete mit erkennbarem Muster: Nutzlast = {Kennung, Zähler}.
func (pe *peer) pump(id byte, n int) {
	for i := 0; i < n; i++ {
		_ = pe.track.WriteRTP(&rtp.Packet{
			Header:  rtp.Header{Version: 2, PayloadType: 111, SequenceNumber: uint16(i), Timestamp: uint32(i) * 960, SSRC: 4242},
			Payload: []byte{id, byte(i), 0xCA, 0xFE},
		})
		time.Sleep(10 * time.Millisecond)
	}
}

// pumpUntil sendet dieselben Pakete wie pump, aber ohne feste Obergrenze: Sie laufen weiter, bis stop
// geschlossen wird. Grund (Zweite Nachprüfung von 5776ee5): pump(id, 400) sendet GENAU 400 Pakete à 10 ms
// (≈4 s) und hört dann auf, unabhängig davon, ob der späte Beitretende (c, newPeer mit late=true) bis dahin
// überhaupt schon verbunden ist. ICE-Checking auf Loopback ist unter CPU-Last (z. B. wenn `go test ./...`
// parallel läuft) deutlich langsamer als isoliert gemessen (belegt: run mit "Carla hört nicht beide
// Teilnehmer" bei Carlas Verbindungsaufbau über 19 s, siehe _work/review Bericht und die Messung dieser
// Behebung). Lief die feste Pump-Phase in der Zwischenzeit schon ab, kommen für c (und für a/b wechselseitig)
// gar keine Pakete mehr, und der Test scheitert — ohne jeden Fehler im Produktionscode. pumpUntil macht die
// Testaussage selbst nicht schwächer (immer noch: später Beitretender muss beide laufenden Tracks hören,
// A und B müssen sich hören), sondern entkoppelt sie von einer festen, auf der Loopback-Performance der
// Testumgebung beruhenden Sendezeit.
func (pe *peer) pumpUntil(id byte, stop <-chan struct{}) {
	for i := 0; ; i++ {
		select {
		case <-stop:
			return
		default:
		}
		_ = pe.track.WriteRTP(&rtp.Packet{
			Header:  rtp.Header{Version: 2, PayloadType: 111, SequenceNumber: uint16(i), Timestamp: uint32(i) * 960, SSRC: 4242},
			Payload: []byte{id, byte(i), 0xCA, 0xFE},
		})
		select {
		case <-stop:
			return
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// hears wartet, bis ein Paket mit der Kennung id angekommen ist und prüft, dass die Nutzlast unverändert ist.
func (pe *peer) hears(id byte, d time.Duration) bool {
	deadline := time.After(d)
	for {
		select {
		case pkt := <-pe.recv:
			if len(pkt.Payload) == 4 && pkt.Payload[0] == id {
				if pkt.Payload[2] != 0xCA || pkt.Payload[3] != 0xFE {
					pe.t.Errorf("Nutzlast verändert: %v", pkt.Payload)
				}
				return true
			}
		case <-deadline:
			return false
		}
	}
}

func waitStats(t *testing.T, s *Server, sess, part int) {
	t.Helper()
	waitUntil(t, func() bool { a, b := s.Stats(); return a == sess && b == part }, 5*time.Second)
}

func TestServerForwardsOpusUnchangedAndNotBackToSender(t *testing.T) {
	srv := newTestServer(t)
	a := newPeer(t, srv, "s1", "anna", true)
	b := newPeer(t, srv, "s1", "boris", false)
	waitConnected(t, a.pc)
	waitConnected(t, b.pc)
	go a.pump(0xA1, 150)
	if !b.hears(0xA1, 10*time.Second) {
		t.Fatal("B hat Annas Pakete nicht empfangen")
	}
	// A darf die eigenen Pakete nie zurückbekommen (keine Echo-Schleife).
	select {
	case pkt := <-a.recv:
		t.Fatalf("A bekam ein Paket zurück: %v", pkt.Payload)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestServerThreeParticipantsAndLateJoiner(t *testing.T) {
	srv := newTestServer(t)
	a := newPeer(t, srv, "s3", "anna", true)
	b := newPeer(t, srv, "s3", "boris", true)
	waitConnected(t, a.pc)
	waitConnected(t, b.pc)
	// pumpUntil statt einer festen Paketzahl: Unter CPU-Last (parallele Testläufe) kann ICE-Checking auf
	// Loopback deutlich länger als die früher feste Sendezeit von 400*10ms≈4s dauern (gemessen: Carlas
	// Verbindungsaufbau über 19s unter Last). stop wird erst geschlossen, nachdem alle Hörbedingungen unten
	// geprüft sind (siehe defer).
	stop := make(chan struct{})
	defer close(stop)
	go a.pumpUntil(0xA1, stop)
	go b.pumpUntil(0xB1, stop)
	// Später Beitretender hört beide schon laufenden Tracks.
	c := newPeer(t, srv, "s3", "carla", false, true)
	waitConnected(t, c.pc)
	if !c.hears(0xA1, 20*time.Second) || !c.hears(0xB1, 20*time.Second) {
		t.Fatal("Carla hört nicht beide Teilnehmer")
	}
	if !a.hears(0xB1, 20*time.Second) || !b.hears(0xA1, 20*time.Second) {
		t.Fatal("A und B hören sich nicht")
	}
	waitStats(t, srv, 1, 3)
}

func TestServerJoinRejectsBadTokens(t *testing.T) {
	srv := newTestServer(t)
	now := time.Now()
	expired := IssueToken(testSecret, Claims{SessionID: "x", Username: "anna", Publish: true, Expires: now.Add(-time.Second)})
	foreign := IssueToken([]byte("fremder-schluessel"), Claims{SessionID: "x", Username: "anna", Publish: true, Expires: now.Add(time.Minute)})
	norights := IssueToken(testSecret, Claims{SessionID: "x", Username: "anna", Expires: now.Add(time.Minute)})
	for name, tok := range map[string]string{"abgelaufen": expired, "fremder Schlüssel": foreign, "ohne Rechte": norights, "Müll": "kaputt"} {
		if _, err := srv.Join(tok, func(Signal) {}, func() {}); err == nil {
			t.Fatalf("%s: Join hätte scheitern müssen", name)
		}
	}
	if !errors.Is(func() error { _, e := srv.Join(expired, nil, nil); return e }(), ErrExpired) {
		t.Fatal("abgelaufen muss ErrExpired liefern")
	}
	waitStats(t, srv, 0, 0)
}

func TestServerCloseSessionEndsEveryoneExactlyOnce(t *testing.T) {
	srv := newTestServer(t)
	a := newPeer(t, srv, "sc", "anna", true)
	b := newPeer(t, srv, "sc", "boris", true)
	other := newPeer(t, srv, "andere", "carla", true)
	waitConnected(t, a.pc)
	waitConnected(t, b.pc)
	srv.CloseSession("sc")
	waitStats(t, srv, 1, 1) // nur die andere Sitzung bleibt
	time.Sleep(200 * time.Millisecond)
	if a.closed.Load() != 1 || b.closed.Load() != 1 {
		t.Fatalf("onClosed muss je Teilnehmer genau einmal kommen: a=%d b=%d", a.closed.Load(), b.closed.Load())
	}
	if other.closed.Load() != 0 {
		t.Fatal("die andere Sitzung darf nicht berührt werden")
	}
	waitUntil(t, func() bool {
		return a.pc.ConnectionState() == webrtc.PeerConnectionStateClosed || a.pc.ConnectionState() == webrtc.PeerConnectionStateFailed || a.pc.ConnectionState() == webrtc.PeerConnectionStateDisconnected
	}, 15*time.Second)
	srv.CloseSession("sc") // zweites Mal: nichts passiert, keine zweite Meldung
	time.Sleep(100 * time.Millisecond)
	if a.closed.Load() != 1 {
		t.Fatalf("zweites CloseSession darf nichts melden: %d", a.closed.Load())
	}
}

func TestServerSecondJoinSameNameReplacesOld(t *testing.T) {
	srv := newTestServer(t)
	old := newPeer(t, srv, "sr", "anna", true)
	waitConnected(t, old.pc)
	neu := newPeer(t, srv, "sr", "anna", true)
	waitConnected(t, neu.pc)
	waitUntil(t, func() bool { return old.closed.Load() == 1 }, 5*time.Second)
	if neu.closed.Load() != 0 {
		t.Fatal("der neue Teilnehmer darf nicht beendet werden")
	}
	waitStats(t, srv, 1, 1)
}

func TestServerParticipantCloseIsIdempotentAndEmptiesSession(t *testing.T) {
	srv := newTestServer(t)
	a := newPeer(t, srv, "sp", "anna", true)
	waitConnected(t, a.pc)
	a.p.Close()
	a.p.Close()
	waitStats(t, srv, 0, 0)
	if a.closed.Load() != 1 {
		t.Fatalf("onClosed muss genau einmal kommen: %d", a.closed.Load())
	}
}

func TestServerCloseEndsAllAndRefusesNewJoins(t *testing.T) {
	srv := newTestServer(t)
	a := newPeer(t, srv, "sx", "anna", true)
	b := newPeer(t, srv, "sy", "boris", true)
	if err := srv.Close(); err != nil {
		t.Fatal(err)
	}
	waitStats(t, srv, 0, 0)
	if a.closed.Load() != 1 || b.closed.Load() != 1 {
		t.Fatalf("Close muss alle melden: %d %d", a.closed.Load(), b.closed.Load())
	}
	if _, err := srv.Join(tokenFor("sz", "carla", true, true), func(Signal) {}, func() {}); err == nil {
		t.Fatal("nach Close darf niemand mehr beitreten")
	}
}

func TestServerPortBusyIsAnError(t *testing.T) {
	srv := newTestServer(t)
	if _, err := New(Config{Port: srv.Port(), AllowLoopback: true, Secret: testSecret}); err == nil {
		t.Fatal("belegter Port muss ein Fehler sein")
	}
	if _, err := New(Config{Port: 0}); err == nil {
		t.Fatal("ohne Secret darf der Server nicht starten")
	}
}

func TestServerRouteIsReported(t *testing.T) {
	srv := newTestServer(t)
	a := newPeer(t, srv, "sroute", "anna", true)
	b := newPeer(t, srv, "sroute", "boris", false)
	waitConnected(t, a.pc)
	waitConnected(t, b.pc)
	if a.p.Route() == "" {
		t.Fatal("Route darf nie leer sein")
	}
	if a.p.Username() != "anna" {
		t.Fatalf("Username: %q", a.p.Username())
	}
}

// hearsAll wartet, bis von jeder Kennung in want ein Paket angekommen ist, und meldet, ob dabei ein Paket mit
// der Kennung never kam (Sprachkanal: niemand bekommt seinen eigenen Ton zurück).
func (pe *peer) hearsAll(want []byte, never byte, d time.Duration) (ok, echo bool) {
	missing := map[byte]bool{}
	for _, id := range want {
		missing[id] = true
	}
	deadline := time.After(d)
	for len(missing) > 0 {
		select {
		case pkt := <-pe.recv:
			if len(pkt.Payload) == 4 {
				if pkt.Payload[0] == never {
					echo = true
				}
				delete(missing, pkt.Payload[0])
			}
		case <-deadline:
			return false, echo
		}
	}
	return true, echo
}

// M3 S1 (Vertrag Abschnitt 6): Drei Teilnehmer eines Sprachkanals senden alle; jeder hört die zwei anderen,
// keiner sich selbst.
func TestServerVoiceChannelThreeSpeakers(t *testing.T) {
	srv := newTestServer(t)
	ids := map[string]byte{"anna": 0xA1, "boris": 0xB1, "carla": 0xC1}
	peers := map[string]*peer{}
	for _, u := range []string{"anna", "boris", "carla"} {
		peers[u] = newPeer(t, srv, "voice:!kanal", u, true)
	}
	stop := make(chan struct{})
	defer close(stop)
	for u, p := range peers {
		waitConnected(t, p.pc)
		go p.pumpUntil(ids[u], stop)
	}
	for u, p := range peers {
		var want []byte
		for o, id := range ids {
			if o != u {
				want = append(want, id)
			}
		}
		ok, echo := p.hearsAll(want, ids[u], 20*time.Second)
		if !ok {
			t.Fatalf("%s hört nicht beide anderen", u)
		}
		if echo {
			t.Fatalf("%s hört sich selbst", u)
		}
	}
	waitStats(t, srv, 1, 3)
}
