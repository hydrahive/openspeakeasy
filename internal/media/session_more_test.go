package media

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/interceptor"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

// newTCPOnlyClient baut einen Testclient, dessen SettingEngine nur TCP-Netzwerktypen erlaubt (simuliert
// einen Client in einem Netz, das UDP sperrt; Aufgabenstellung: „Test mit TCP-Kandidat (nur TCP erlaubt) bis
// Medien fließen“). Er benutzt denselben TCP-Mux der engine wie die mediaHub-Teilnehmer (Loopback).
func newTCPOnlyClient(t *testing.T, e *engine) *webrtc.PeerConnection {
	t.Helper()
	m := &webrtc.MediaEngine{}
	if err := m.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2, SDPFmtpLine: "minptime=10;useinbandfec=1"},
		PayloadType:        111,
	}, webrtc.RTPCodecTypeAudio); err != nil {
		t.Fatal(err)
	}
	ir := &interceptor.Registry{}
	if err := webrtc.RegisterDefaultInterceptors(m, ir); err != nil {
		t.Fatal(err)
	}
	se := webrtc.SettingEngine{}
	se.SetICETCPMux(e.tcpMux)
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeTCP4, webrtc.NetworkTypeTCP6})
	se.SetIncludeLoopbackCandidate(true)
	api := webrtc.NewAPI(webrtc.WithMediaEngine(m), webrtc.WithInterceptorRegistry(ir), webrtc.WithSettingEngine(se))
	pc, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	return pc
}

// Test mit TCP-Kandidat: Ein Teilnehmer, der nur TCP anbietet, verbindet sich erfolgreich (Plan 7.2 E2
// Schritt 4: Rückfall über TCP, wenn UDP nicht geht).
func TestParticipantConnectsOverTCPOnly(t *testing.T) {
	e := newTestEngine(t)
	sfu := newMediaHub(e, nil)
	ce := newClientEngine(t)

	client := newTCPOnlyClient(t, ce)
	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "audio", "a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.AddTrack(track); err != nil {
		t.Fatal(err)
	}

	p, err := sfu.Join("tcp-sess", "u1", capRights{Send: true, Recv: true})
	if err != nil {
		t.Fatal(err)
	}
	// route wird im OnRoute-Callback (eigene Goroutine der ICE-Bibliothek) geschrieben und hier im
	// Test gelesen: ohne Sperre ein Datenrennen, und die Meldung kann durchaus NACH "connected"
	// eintreffen (asynchron) — beides erklärt das gelegentliche „keine Route gemeldet“ (Buddy-Befund).
	var mu sync.Mutex
	var route string
	p.OnRoute(func(local, remote string) {
		mu.Lock()
		defer mu.Unlock()
		route = local + "|" + remote
	})
	readRoute := func() string {
		mu.Lock()
		defer mu.Unlock()
		return route
	}
	connectSignaling(t, client, p)
	clientOffers(t, client, p)
	waitConnected(t, client)
	waitUntil(t, func() bool { return readRoute() != "" }, 10*time.Second)

	chosen := readRoute()
	// Bei einer reinen TCP-Verbindung muss die gewählte Route TCP sein (nicht UDP).
	for _, part := range []string{chosen} {
		if !contains(part, "tcp") {
			t.Fatalf("Route sollte TCP sein: %q", part)
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// Mehrere (mind. 3) Teilnehmer in einer mediaHub-Sitzung hören jeweils die anderen: beweist, dass der Aufbau
// nicht auf zwei Teilnehmer festgenagelt ist (Aufgabenstellung, Entscheidung 2).
func TestThreeParticipantsHearEachOther(t *testing.T) {
	e := newTestEngine(t)
	sfu := newMediaHub(e, nil)

	type side struct {
		id     string
		client *webrtc.PeerConnection
		track  *webrtc.TrackLocalStaticRTP
		recv   chan *rtp.Packet
		p      *participant
	}
	sides := make([]*side, 3)
	for i := range sides {
		track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "audio", "s")
		if err != nil {
			t.Fatal(err)
		}
		ce := newClientEngine(t) // jeder Teilnehmer bekommt eine eigene engine, wie ein eigener Browser
		client, err := ce.newPeerConnection()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = client.Close() })
		if _, err := client.AddTrack(track); err != nil {
			t.Fatal(err)
		}
		recv := make(chan *rtp.Packet, 64)
		client.OnTrack(func(remote *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
			go func() {
				for {
					pkt, _, err := remote.ReadRTP()
					if err != nil {
						return
					}
					recv <- pkt
				}
			}()
		})
		sides[i] = &side{id: fmt.Sprintf("u%d", i+1), client: client, track: track, recv: recv}
	}

	// Jeder Teilnehmer tritt EINZELN und vollständig verbunden bei, bevor der nächste beitritt (wie
	// nacheinander eintreffende Browser): Erst Join, dann die eigene Erstverhandlung (clientOffers) fertig
	// abschließen, DANACH erst registriert wireServerOffered den Handler für spätere, vom Server
	// angestoßene Angebote (neue Tracks weiterer Teilnehmer). So kollidiert kein Server-Angebot mit einer
	// noch laufenden Erstverhandlung desselben Teilnehmers.
	for _, s := range sides {
		p, err := sfu.Join("three", s.id, capRights{Send: true, Recv: true})
		if err != nil {
			t.Fatal(err)
		}
		s.p = p
		connectSignaling(t, s.client, p)
		clientOffers(t, s.client, p)
		waitConnected(t, s.client)
		wireServerOffered(t, s.client, p) // ab jetzt: weitere Server-Angebote automatisch beantworten
	}

	// Jeder sendet sein eigenes Muster, erhöht die Sequenznummer laufend (keine Duplikate).
	stop := make(chan struct{})
	for i, s := range sides {
		i, s := i, s
		pattern := []byte{byte(0xA0 + i), byte(i), 0x01, 0x02}
		go func() {
			var seq uint16 = 1
			ticker := time.NewTicker(15 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					return
				case <-ticker.C:
					seq++
					_ = s.track.WriteRTP(&rtp.Packet{
						Header:  rtp.Header{Version: 2, PayloadType: 111, SequenceNumber: seq, Timestamp: uint32(seq) * 960, SSRC: uint32(1000 + i)},
						Payload: pattern,
					})
				}
			}
		}()
	}

	// Jeder Teilnehmer muss die Muster der beiden ANDEREN empfangen (nicht sein eigenes).
	for i, s := range sides {
		wantFrom := map[string]bool{}
		for j, other := range sides {
			if j == i {
				continue
			}
			wantFrom[string([]byte{byte(0xA0 + j), byte(j), 0x01, 0x02})] = true
			_ = other
		}
		deadline := time.Now().Add(15 * time.Second)
		for len(wantFrom) > 0 && time.Now().Before(deadline) {
			select {
			case pkt := <-s.recv:
				delete(wantFrom, string(pkt.Payload))
			case <-time.After(200 * time.Millisecond):
			}
		}
		if len(wantFrom) > 0 {
			t.Errorf("Teilnehmer %s: fehlende Muster: %v", s.id, wantFrom)
		}
	}
	close(stop)
	sfu.EndSession("three")
	waitUntil(t, func() bool { return sfu.ParticipantCount() == 0 }, 3*time.Second)
}

// Angebot-Kollision (glare): Während der Server mitten in einer Aushandlung steckt (negotiating=true),
// kommt vom Client ein Angebot. Der Server gewinnt (ADR 0010): HandleOffer liefert ErrGlareServerWins.
func TestGlareServerWins(t *testing.T) {
	e := newTestEngine(t)
	sfu := newMediaHub(e, nil)
	p, err := sfu.Join("glare", "u1", capRights{Send: true, Recv: true})
	if err != nil {
		t.Fatal(err)
	}
	// negotiating manuell setzen, um die Kollision deterministisch zu erzwingen (ohne auf einen echten
	// zweiten Teilnehmer warten zu müssen, dessen Track die Aushandlung auslöst).
	p.mu.Lock()
	p.negotiating = true
	p.mu.Unlock()

	client, err := e.newPeerConnection()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	offer, err := client.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	if _, err := p.HandleOffer(offer); err == nil {
		t.Fatal("während laufender Server-Aushandlung sollte das Client-Angebot abgelehnt werden")
	}
}

// ICE-Neustart durch den Server (Netzwechsel-Fortsetzung, Plan E2 Schritt 5): Die Verbindung bleibt nach dem
// Neustart erhalten (neue SDP-Runde, dieselbe PeerConnection, keine neue Sitzung).
func TestICERestartContinuesConnection(t *testing.T) {
	e := newTestEngine(t)
	sfu := newMediaHub(e, nil)
	ce := newClientEngine(t)
	p, err := sfu.Join("restart", "u1", capRights{Send: true, Recv: true})
	if err != nil {
		t.Fatal(err)
	}
	client, err := ce.newPeerConnection()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	if _, err := client.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio); err != nil {
		t.Fatal(err)
	}

	var lastOffer webrtc.SessionDescription
	var gotRestartOffer bool
	p.OnOffer(func(offer webrtc.SessionDescription) {
		lastOffer = offer
		if gotRestartOffer {
			return
		}
	})
	connectSignaling(t, client, p)
	clientOffers(t, client, p)
	waitConnected(t, client)

	gotRestartOffer = false
	if err := p.ICERestart(); err != nil {
		t.Fatalf("ICERestart: %v", err)
	}
	waitUntil(t, func() bool { return lastOffer.SDP != "" && contains(lastOffer.SDP, "ice-ufrag") }, 3*time.Second)
	if err := client.SetRemoteDescription(lastOffer); err != nil {
		t.Fatalf("client SetRemoteDescription (Neustart-Angebot): %v", err)
	}
	answer, err := client.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.SetLocalDescription(answer); err != nil {
		t.Fatal(err)
	}
	if err := p.HandleAnswer(answer); err != nil {
		t.Fatalf("HandleAnswer nach Neustart: %v", err)
	}
	// Die Verbindung muss weiterhin (oder wieder) verbunden sein, ohne dass eine neue Sitzung/PeerConnection
	// nötig war.
	waitConnected(t, client)
	if sfu.ParticipantCount() != 1 {
		t.Fatalf("nach ICE-Neustart sollte weiterhin genau 1 Teilnehmer da sein: %d", sfu.ParticipantCount())
	}
}

// Loopback-Kandidaten erscheinen nur, wenn die engine sie erlaubt (Aufgabenstellung B).
func TestLoopbackCandidatesOnlyWhenAllowed(t *testing.T) {
	e, err := newEngine(engineConfig{Port: 0, AllowLoopback: false})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close() })
	pc, err := e.newPeerConnection()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	if _, err := pc.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio); err != nil {
		t.Fatal(err)
	}
	var sawLoopback bool
	done := make(chan struct{})
	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			close(done)
			return
		}
		if c.Address == "127.0.0.1" || c.Address == "::1" {
			sawLoopback = true
		}
	})
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := pc.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
	if sawLoopback {
		t.Error("ohne AllowLoopback sollten keine Loopback-Kandidaten erscheinen")
	}
}

var _ = ice.CandidateTypeHost // Kompilierhinweis: ice-Paket wird für den TCP-Mux-Zugriff gebraucht
