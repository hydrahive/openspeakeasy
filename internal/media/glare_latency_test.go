package media

import (
	"math/rand"
	"sync"
	"testing"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

// Dieser Test stellt den T10-Echttest vom 07.12. nach (Till, VPS, b5882c1): Server-Log "InvalidStateError:
// remote description is not set" bei drei von vier Versuchen, und beim vierten Versuch (beide per UDP
// verbunden) trotzdem kein Ton.
//
// Mechanismus (Hypothese a, Buddy-Review): Ein Browser (media.ts' start()) fügt den Mikrofon-Track hinzu
// und erzeugt SOFORT sein eigenes Angebot per createOffer/setLocalDescription. Pion/Browser beginnen mit
// der Trickle-ICE-Sammlung schon bei diesem SetLocalDescription(offer) -- nicht erst nach einer Antwort.
// Beide Vorgänge laufen über denselben WebSocket zum Server, aber als ZWEI UNABHÄNGIGE Nachrichten
// ("offer" und "candidate"), jede mit ihrer eigenen Laufzeit. Auf dem Loopback (lokale e2e-Tests) ist die
// Laufzeit beider Nachrichten praktisch identisch (<1 ms): das "offer" trifft so gut wie immer vor seinen
// eigenen (sofort danach gesendeten) Kandidaten ein, kein Fehler. Über den VPS hat JEDE WebSocket-Nachricht
// ihre EIGENE, unabhängig schwankende Latenz (Plan-Vorschlag: 300-800 ms je Nachricht) -- verzögert sich
// das "offer" zufällig stärker als ein kurz danach gesendeter "candidate", kommt der Kandidat beim Server
// an, BEVOR überhaupt eine Remote-Beschreibung existiert. HandleCandidate (session.go) reichte das vor dem
// Fix ungeprüft an AddICECandidate weiter -> InvalidStateError: remote description is not set
// (ws_calls.go antwortet mit media_signal_failed) -- GENAU die Meldung aus Till's Server-Log. Der Kandidat
// ist für immer verloren: Pion und Browser senden ihn kein zweites Mal von selbst, die betroffene Seite
// bleibt am Ende ohne genug Kandidaten für ein Paar unverbunden.
//
// Zweiter Teil des Tests (Beleg b, 10:42 UTC "beide verbunden, trotzdem kein Ton"): Nachdem B so verbunden
// ist, tritt A bei und sendet Ton. Das löst eine vom Server initiierte Neuaushandlung für den
// WEITERGELEITETEN Track aus (addForwardedTrack, session.go) -- auch DIESES Server-Angebot und B's Antwort
// darauf laufen über dieselbe verzögerte Verbindung. Der Test prüft, dass B den Ton trotzdem bekommt: eine
// Server-Neuaushandlung, die über eine verzögerte Verbindung läuft, muss garantiert ankommen, auch wenn
// (wie hier) die vorherige Aushandlung durch verzögerte Signalisierung erschwert war.
//
// Server-seitiger Test (Go, zwei echte Pion-Clients statt Playwright): Die Ursache liegt rein in der
// Signalisierung zwischen Client und Medienserver, kein Browser nötig.
func TestLatencyReordersOfferAndCandidateLosesAudio(t *testing.T) {
	// Je WS-Nachricht eine EIGENE, unabhängige Verzögerung aus [300ms,800ms] -- wie im Auftrag vorgeschlagen.
	// Feste Seed: deterministisch (kein Flake), aber realistisch unabhängig pro Nachricht.
	rng := rand.New(rand.NewSource(1))
	var rngMu sync.Mutex // rand.Rand ist nicht nebenläufig sicher; randomLatency läuft auch in Pion-Callbacks
	randomLatency := func() time.Duration {
		rngMu.Lock()
		defer rngMu.Unlock()
		return 300*time.Millisecond + time.Duration(rng.Intn(501))*time.Millisecond
	}

	e := newTestEngine(t)
	sfu := newMediaHub(e, nil)

	// --- B tritt ALS ERSTER der Sitzung bei (noch niemand sendet, also keine sofortige
	// Server-Neuaushandlung): sein eigenes Start-Angebot und seine Trickle-Kandidaten laufen über eine
	// Verbindung mit künstlicher, je Nachricht UNABHÄNGIGER Latenz (wie eine echte WebSocket-Verbindung
	// über den VPS). ---
	ceB := newClientEngine(t)
	clientB, err := ceB.newPeerConnection()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = clientB.Close() })
	trackB, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "audio", "b")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := clientB.AddTrack(trackB); err != nil {
		t.Fatal(err)
	}

	recvOnB := make(chan *rtp.Packet, 16)
	clientB.OnTrack(func(remote *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		go func() {
			for {
				pkt, _, err := remote.ReadRTP()
				if err != nil {
					return
				}
				recvOnB <- pkt
			}
		}()
	})

	var mu sync.Mutex
	var candidateErrs []error

	setup := func(pB *participant) {
		// Server -> B: ein SPÄTERES, vom Server initiiertes Angebot (ausgelöst, sobald A beitritt und
		// sendet) muss B ganz normal beantworten -- B steckt dann in stable, kein Rollback nötig (Punkt 2
		// des Auftrags: die Neuaushandlung für den weitergeleiteten Track muss garantiert ankommen).
		pB.OnOffer(func(offer webrtc.SessionDescription) {
			time.AfterFunc(randomLatency(), func() {
				if clientB.ConnectionState() == webrtc.PeerConnectionStateClosed {
					return
				}
				if err := clientB.SetRemoteDescription(offer); err != nil {
					t.Errorf("client B SetRemoteDescription (Server-Angebot): %v", err)
					return
				}
				ans, err := clientB.CreateAnswer(nil)
				if err != nil {
					t.Errorf("client B CreateAnswer: %v", err)
					return
				}
				if err := clientB.SetLocalDescription(ans); err != nil {
					t.Errorf("client B SetLocalDescription: %v", err)
					return
				}
				time.AfterFunc(randomLatency(), func() {
					if err := pB.HandleAnswer(ans); err != nil {
						t.Logf("pB.HandleAnswer (Antwort auf Server-Angebot, evtl. harmlos verspätet): %v", err)
					}
				})
			})
		})
		// B -> Server: jeder Kandidat mit eigener, zufälliger Verzögerung (Trickle ICE beginnt sofort bei
		// SetLocalDescription(offer), läuft UNABHÄNGIG vom Transport der "offer"-Nachricht zum Server).
		clientB.OnICECandidate(func(c *webrtc.ICECandidate) {
			if c == nil {
				return
			}
			init := c.ToJSON()
			time.AfterFunc(randomLatency(), func() {
				err := pB.HandleCandidate(init)
				mu.Lock()
				candidateErrs = append(candidateErrs, err)
				mu.Unlock()
			})
		})
		// Server -> B: Kandidaten des Servers ebenfalls mit eigener Verzögerung.
		pB.OnICECandidate(func(c *webrtc.ICECandidateInit) {
			if c == nil {
				return
			}
			cc := *c
			time.AfterFunc(randomLatency(), func() { _ = clientB.AddICECandidate(cc) })
		})
	}

	pB, err := sfu.Join("sess", "u2", capRights{Send: true, Recv: true}, setup)
	if err != nil {
		t.Fatal(err)
	}

	// B's eigenes Start-Angebot: "offer" und die (kurz danach ausgelösten) "candidate"-Nachrichten laufen
	// über dieselbe, je Nachricht unabhängig verzögerte Verbindung -- genau wie media.ts' start().
	offer, err := clientB.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := clientB.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(randomLatency(), func() {
		answer, err := pB.HandleOffer(offer)
		if err != nil {
			t.Errorf("pB.HandleOffer: %v", err)
			return
		}
		time.AfterFunc(randomLatency(), func() {
			if err := clientB.SetRemoteDescription(answer); err != nil {
				t.Errorf("client B SetRemoteDescription (Antwort auf B's eigenes Angebot): %v", err)
			}
		})
	})

	// Beleg 1 (Server-Log-Meldung aus T10): Ohne Fix verwirft HandleCandidate mindestens einen der früh
	// ankommenden Kandidaten mit genau dieser Fehlermeldung, weil er vor der Remote-Beschreibung (B's
	// eigenes Angebot ist noch nicht angewendet) eintrifft. Mit Fix werden sie gepuffert (kein Fehler).
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(candidateErrs)
		mu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	errsCopy := append([]error{}, candidateErrs...)
	mu.Unlock()
	for _, cerr := range errsCopy {
		if cerr != nil {
			t.Fatalf("Kandidat von B wurde verworfen statt gepuffert (Server-Log in echt: %q): %v", "InvalidStateError: remote description is not set", cerr)
		}
	}
	if len(errsCopy) == 0 {
		t.Fatal("kein Kandidat von B ist beim Server angekommen -- Testaufbau prüfen")
	}

	waitConnected(t, clientB)

	// --- A tritt bei (später, NACHDEM B schon verbunden ist) und sendet Ton. Das löst serverseitig eine
	// Neuaushandlung für den WEITERGELEITETEN Track an B aus (addForwardedTrack, session.go) -- auch diese
	// läuft über B's verzögerte Signalisierung (siehe pB.OnOffer oben) und muss trotzdem ankommen (Punkt 2
	// des Auftrags). ---
	ceA := newClientEngine(t)
	clientA, err := ceA.newPeerConnection()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = clientA.Close() })
	trackA, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "audio", "a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := clientA.AddTrack(trackA); err != nil {
		t.Fatal(err)
	}
	pA, err := sfu.Join("sess", "u1", capRights{Send: true, Recv: true})
	if err != nil {
		t.Fatal(err)
	}
	connectSignaling(t, clientA, pA)
	clientOffers(t, clientA, pA)
	waitConnected(t, clientA)

	stopA := make(chan struct{})
	t.Cleanup(func() { close(stopA) })
	go func() {
		var seq uint16
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stopA:
				return
			case <-ticker.C:
				seq++
				_ = trackA.WriteRTP(&rtp.Packet{
					Header:  rtp.Header{Version: 2, PayloadType: 111, SequenceNumber: seq, Timestamp: uint32(seq) * 960, SSRC: 1234},
					Payload: []byte{0xDE, 0xAD, 0xBE, 0xEF},
				})
			}
		}
	}()

	// Beleg 2 (T10, 10:42 UTC): Nicht nur „verbunden“ zählt, sondern wirklich ankommender Ton -- und zwar
	// über eine Server-Neuaushandlung, die über dieselbe verzögerte Verbindung lief wie B's anfängliche,
	// per Verzögerung erschwerte Aushandlung.
	select {
	case <-recvOnB:
	case <-time.After(25 * time.Second):
		t.Fatal("B hat trotz Beitritts keinen Ton von A empfangen (kein ontrack/RTP) -- entspricht T10: „beide verbunden, trotzdem kein Ton“")
	}
}
