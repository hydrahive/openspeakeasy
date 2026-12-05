package media

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

// newTestEngine baut eine engine auf einem freien Port mit Loopback-Kandidaten erlaubt (nur für Tests).
func newTestEngine(t *testing.T) *engine {
	t.Helper()
	e, err := newEngine(engineConfig{Port: 0, AllowLoopback: true})
	if err != nil {
		t.Fatalf("engine: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })
	return e
}

// newClientEngine liefert eine EIGENE engine (eigener Port) für EINEN Testclient, so wie ein echter Browser
// nie denselben Port wie der Server oder ein anderer Browser verwendet. Zwei Testclients, die sich eine
// engine (also einen UDP-/TCP-Mux) teilen, verwechseln sich beim ufrag-Demultiplexen auf Loopback — in der
// Praxis (verschiedene Rechner, verschiedene Adressen) kommt das nie vor. Jeder Testclient bekommt daher
// seine eigene, frische engine.
func newClientEngine(t *testing.T) *engine { return newTestEngine(t) }

// wireServerOffered verdrahtet einen mediaHub-Teilnehmer so, dass jedes vom Server erzeugte Angebot automatisch
// an den (echten Pion-) Testclient weitergereicht und beantwortet wird, und ICE-Kandidaten in beide
// Richtungen fließen. Muss SOFORT nach Join() aufgerufen werden, bevor irgendeine Nebenläufigkeit (z. B.
// Weiterleitung eines schon laufenden Tracks eines anderen Teilnehmers) eine Neuaushandlung auslösen kann.
func wireServerOffered(t *testing.T, client *webrtc.PeerConnection, p *participant) {
	t.Helper()
	p.OnOffer(func(offer webrtc.SessionDescription) {
		// Ein spät eintreffendes Server-Angebot NACH dem Schließen der Verbindung (z. B. während der
		// Aufräumphase des Tests) ist kein Testfehler, sondern normales Verhalten einer beendeten Sitzung.
		if client.ConnectionState() == webrtc.PeerConnectionStateClosed {
			return
		}
		if err := client.SetRemoteDescription(offer); err != nil {
			if client.ConnectionState() != webrtc.PeerConnectionStateClosed {
				t.Errorf("client SetRemoteDescription (Server-Angebot): %v", err)
			}
			return
		}
		answer, err := client.CreateAnswer(nil)
		if err != nil {
			t.Errorf("client CreateAnswer: %v", err)
			return
		}
		if err := client.SetLocalDescription(answer); err != nil {
			t.Errorf("client SetLocalDescription: %v", err)
			return
		}
		if err := p.HandleAnswer(answer); err != nil {
			t.Errorf("p.HandleAnswer: %v", err)
		}
	})
	connectSignaling(t, client, p)
}

func connectSignaling(t *testing.T, a *webrtc.PeerConnection, b *participant) {
	t.Helper()
	a.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			return
		}
		init := c.ToJSON()
		_ = b.HandleCandidate(init) // vor der Gegenseite kann die Beschreibung noch fehlen; harmlos
	})
	b.OnICECandidate(func(c *webrtc.ICECandidateInit) {
		if c == nil {
			return
		}
		_ = a.AddICECandidate(*c)
	})
}

// clientOffers führt die anfängliche Aushandlung client-seitig aus (wie ein Browser mit eigenem
// Mikrofon-Track: addTrack, dann createOffer). Für Teilnehmer, die selbst senden wollen.
func clientOffers(t *testing.T, client *webrtc.PeerConnection, p *participant) {
	t.Helper()
	offer, err := client.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	answer, err := p.HandleOffer(offer)
	if err != nil {
		t.Fatalf("HandleOffer: %v", err)
	}
	if err := client.SetRemoteDescription(answer); err != nil {
		t.Fatal(err)
	}
}

func waitConnected(t *testing.T, client *webrtc.PeerConnection) {
	t.Helper()
	if client.ConnectionState() == webrtc.PeerConnectionStateConnected {
		return
	}
	connected := make(chan struct{})
	client.OnConnectionStateChange(func(cs webrtc.PeerConnectionState) {
		if cs == webrtc.PeerConnectionStateConnected {
			select {
			case <-connected:
			default:
				close(connected)
			}
		}
	})
	if client.ConnectionState() == webrtc.PeerConnectionStateConnected {
		return
	}
	select {
	case <-connected:
	case <-time.After(20 * time.Second): // Race-Detector und mehrfache Läufe (-count) verlangsamen TCP-ICE deutlich
		t.Fatalf("Verbindung kam nicht zustande (Zustand: %v)", client.ConnectionState())
	}
}

func waitUntil(t *testing.T, cond func() bool, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !cond() {
		t.Fatal("Bedingung nicht rechtzeitig erfüllt")
	}
}

// TestTwoParticipantsForwardOpusRTPUnchanged: A sendet Opus-RTP mit erkennbarem Muster, B empfängt es
// unverändert (Nutzlast gleich). Danach Auflegen: mediaHub hat 0 Sitzungen und 0 Teilnehmer (Plan E2 Schritt 6).
func TestTwoParticipantsForwardOpusRTPUnchanged(t *testing.T) {
	e := newTestEngine(t)
	ceA := newClientEngine(t)
	ceB := newClientEngine(t)
	sfu := newMediaHub(e, nil)

	trackA, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "audio", "a")
	if err != nil {
		t.Fatal(err)
	}
	clientA, err := ceA.newPeerConnection()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = clientA.Close() })
	if _, err := clientA.AddTrack(trackA); err != nil {
		t.Fatal(err)
	}

	clientB, err := ceB.newPeerConnection()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = clientB.Close() })
	recvCh := make(chan *rtp.Packet, 16)
	clientB.OnTrack(func(remote *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		go func() {
			for {
				pkt, _, err := remote.ReadRTP()
				if err != nil {
					return
				}
				recvCh <- pkt
			}
		}()
	})

	pB, err := sfu.Join("sess1", "u2", capRights{Send: true, Recv: true})
	if err != nil {
		t.Fatal(err)
	}
	wireServerOffered(t, clientB, pB) // B wartet auf das (ggf. spätere) Server-Angebot mit dem Track von A

	pA, err := sfu.Join("sess1", "u1", capRights{Send: true, Recv: true})
	if err != nil {
		t.Fatal(err)
	}
	connectSignaling(t, clientA, pA)
	clientOffers(t, clientA, pA) // A verbindet sich wie ein Browser mit eigenem Mikrofon-Track

	waitConnected(t, clientA)

	// A sendet jetzt RTP mit erkennbarem Muster; erst dadurch erkennt Pion den eingehenden Track (OnTrack
	// feuert beim ersten Paket, nicht schon bei der SDP-Aushandlung), was wiederum die Weiterleitung an B
	// und dessen Server-Angebot auslöst. Die Sequenznummer wird atomar erhöht, weil sie von zwei Goroutinen
	// (Hintergrund-Ticker und Haupttest) gleichzeitig verwendet wird.
	pattern := []byte{0xDE, 0xAD, 0xBE, 0xEF, 0x01, 0x02, 0x03, 0x04}
	var seq atomic.Uint32
	seq.Store(1000)
	send := func() error {
		s := uint16(seq.Add(1))
		pkt := &rtp.Packet{
			Header:  rtp.Header{Version: 2, PayloadType: 111, SequenceNumber: s, Timestamp: uint32(s) * 960, SSRC: 1234},
			Payload: pattern,
		}
		return trackA.WriteRTP(pkt)
	}
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		t2 := time.NewTicker(20 * time.Millisecond)
		defer t2.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t2.C:
				_ = send()
			}
		}
	}()

	waitConnected(t, clientB) // B wird durch das Server-Angebot (Track von A) automatisch verbunden

	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if err := send(); err != nil {
			t.Fatalf("WriteRTP: %v", err)
		}
		select {
		case got := <-recvCh:
			if string(got.Payload) != string(pattern) {
				t.Fatalf("Nutzlast verändert: %x != %x", got.Payload, pattern)
			}
			goto ok
		case <-time.After(100 * time.Millisecond):
		}
	}
	t.Fatal("kein RTP-Paket angekommen")
ok:

	// Auflegen: beide PeerConnections schließen, mediaHub hat danach 0 Sitzungen/0 Teilnehmer (Plan E2 Schritt 6).
	sfu.EndSession("sess1")
	waitUntil(t, func() bool { return sfu.SessionCount() == 0 && sfu.ParticipantCount() == 0 }, 3*time.Second)
}
