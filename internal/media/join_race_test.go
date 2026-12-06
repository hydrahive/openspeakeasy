package media

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

// Prüfbericht Befund 1: Gleichzeitige Beitritte desselben Kontos (zwei Tabs, Doppelklick, Wiederverbindung) lassen genau
// einen gewinnen. Früher wurde „schon beigetreten“ geprüft und erst später eingetragen: Alle Beitritte kamen durch, nur
// einer wurde eingetragen, die anderen blieben als PeerConnections mit Goroutinen liegen.
func TestConcurrentJoinsOfOneAccountLeaveExactlyOneWinnerAndNoLeak(t *testing.T) {
	srv := newTestServer(t)
	vorher := runtime.NumGoroutine()
	const n = 8
	for runde := 0; runde < 1; runde++ {
		var wg sync.WaitGroup
		var ok, ersetzt, andere atomic.Int32
		var gemeldet atomic.Int32
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := srv.Join(tokenFor("anruf", "bob", true, true), nil, func() { gemeldet.Add(1) })
				switch {
				case err == nil:
					ok.Add(1)
				case err == ErrReplaced:
					ersetzt.Add(1)
				default:
					andere.Add(1)
					t.Errorf("unerwarteter Fehler: %v", err)
				}
			}()
		}
		wg.Wait()
		time.Sleep(200 * time.Millisecond)
		if s, p := srv.Stats(); s != 1 || p != 1 {
			t.Fatalf("Runde %d: %d Sitzungen und %d Teilnehmer, erwartet je 1 (ok=%d ersetzt=%d)", runde, s, p, ok.Load(), ersetzt.Load())
		}
		if ok.Load() < 1 || ok.Load()+ersetzt.Load() != n {
			t.Fatalf("Runde %d: ok=%d ersetzt=%d, Summe muss %d sein", runde, ok.Load(), ersetzt.Load(), n)
		}
		srv.CloseSession("anruf")
		time.Sleep(200 * time.Millisecond)
		if s, p := srv.Stats(); s != 0 || p != 0 {
			t.Fatalf("Runde %d nach CloseSession: %d Sitzungen, %d Teilnehmer", runde, s, p)
		}
		// Jeder erfolgreiche Beitritt wird genau einmal als beendet gemeldet (Gewinner und Verdrängte).
		if gemeldet.Load() != ok.Load() {
			t.Fatalf("Runde %d: %d erfolgreiche Beitritte, aber %d Endmeldungen", runde, ok.Load(), gemeldet.Load())
		}
	}
	// Nichts bleibt liegen: Goroutinen kehren auf den Stand von vorher zurück (mit Spielraum für den Test selbst).
	var nachher int
	for i := 0; i < 50; i++ {
		runtime.GC()
		nachher = runtime.NumGoroutine()
		if nachher <= vorher+3 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("Goroutinen: vorher %d, nachher %d: verwaiste PeerConnections", vorher, nachher)
}

// Prüfbericht Befund 2: Schließt ein spät endender, schon verdrängter Teilnehmer, darf er den neuen nicht mit aus der
// Sitzung nehmen. Früher löschte leave nach Benutzername statt nach Zeiger.
func TestLateCloseOfReplacedParticipantKeepsTheNewOne(t *testing.T) {
	srv := newTestServer(t)
	var altEnde, neuEnde atomic.Int32
	alt, err := srv.Join(tokenFor("s", "anna", true, true), nil, func() { altEnde.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	neu, err := srv.Join(tokenFor("s", "anna", true, true), nil, func() { neuEnde.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	if altEnde.Load() != 1 {
		t.Fatalf("der Verdrängte muss als beendet gemeldet sein: %d", altEnde.Load())
	}
	alt.Close() // spät und doppelt: darf nichts mehr bewirken
	alt.Close()
	time.Sleep(100 * time.Millisecond)
	if s, p := srv.Stats(); s != 1 || p != 1 {
		t.Fatalf("der Neue muss in der Sitzung bleiben: %d Sitzungen, %d Teilnehmer", s, p)
	}
	if neuEnde.Load() != 0 {
		t.Fatalf("der Neue darf nicht als beendet gemeldet werden: %d", neuEnde.Load())
	}
	neu.Close()
	if neuEnde.Load() != 1 {
		t.Fatalf("der Neue wird beim Schließen genau einmal gemeldet: %d", neuEnde.Load())
	}
}

// TestLateCloseOfReplacedParticipantKeepsTheNewOne oben wird grün, auch wenn die Behebung von Befund 2
// zurückgenommen ist (leave nach Benutzername statt nach Zeiger): alt.Close() kehrt wegen des
// closed.Swap-Schutzes auf *participant-Ebene schon VORHER zurück (alt wurde beim Verdrängen schon
// geschlossen), ruft session.leave also gar nicht mehr auf — der Test prüft so nie den eigentlich
// kritischen Pfad. Ein spätes OnConnectionStateChange eines schon verdrängten Teilnehmers ruft
// sess.leave(p) aber direkt auf, ohne über Participant.Close() (und dessen Schutz) zu gehen (siehe
// participant.wire(): das closed.Swap dort gehört zur WebRTC-PeerConnection, nicht zur Sitzung). Diese
// Probe (nach der Vorlage des Prüfers, gp/head/probe_b2_test.go) tut genau das und bleibt die einzige, die
// bei einer Rücknahme tatsächlich scheitert.
func TestLateCloseOfReplacedParticipantLeaveByPointerKeepsTheNewOne(t *testing.T) {
	e := newTestEngine(t)
	hub := newMediaHub(e, nil)
	alt, err := hub.Join("s", "u1", capRights{Send: true, Recv: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hub.JoinReplacing("s", "u1", capRights{Send: true, Recv: true}); err != nil {
		t.Fatal(err)
	}
	// Direkt leave(alt) aufrufen, so wie es ein spätes OnConnectionStateChange des verdrängten alt täte —
	// unabhängig von jeder closed-Markierung, die alt inzwischen schon trägt.
	alt.session.leave(alt)
	if n := hub.ParticipantCount(); n != 1 {
		t.Fatalf("nach leave(alt) müssen Teilnehmer=1 bleiben (der Neue), war %d", n)
	}
}

// Prüfbericht Befund 5 (Medienebene): Nach dem Auflegen legt ein Beitritt mit noch gültigem Token keine neue Sitzung
// unter der alten Kennung an.
func TestJoinAfterSessionEndedIsRefused(t *testing.T) {
	srv := newTestServer(t)
	tok := tokenFor("vorbei", "anna", true, true)
	if _, err := srv.Join(tok, nil, nil); err != nil {
		t.Fatal(err)
	}
	srv.CloseSession("vorbei")
	if p, err := srv.Join(tok, nil, nil); err != ErrSessionEnded || p != nil {
		t.Fatalf("Beitritt nach dem Auflegen: p=%v err=%v, erwartet ErrSessionEnded", p, err)
	}
	if s, p := srv.Stats(); s != 0 || p != 0 {
		t.Fatalf("nach abgelehntem Beitritt: %d Sitzungen, %d Teilnehmer", s, p)
	}
	// Eine andere Sitzung ist davon nicht betroffen.
	if _, err := srv.Join(tokenFor("andere", "anna", true, true), nil, nil); err != nil {
		t.Fatalf("andere Sitzung: %v", err)
	}
}

// Prüfbericht Befund 3: Eine kaputte Antwort des Clients darf keinen halben Zustand hinterlassen. Früher blieb die
// Aushandlung für immer als „läuft“ markiert: Alle Angebote des Clients wurden als Kollision verworfen, der Server
// schickte nie wieder ein Angebot, und der Anruf blieb stumm, ohne dass jemand es erfuhr. Pion kann aus dem Zustand
// „have-local-offer“ nicht lokal zurückrollen (gemessen), darum beendet der Server den Teilnehmer und meldet es.
func TestBrokenAnswerEndsTheParticipantInsteadOfLeavingItHalfAlive(t *testing.T) {
	e := newTestEngine(t)
	hub := newMediaHub(e, nil)
	offers := make(chan webrtc.SessionDescription, 8)
	var gemeldet atomic.Int32
	p, err := hub.Join("s", "u1", capRights{Send: true, Recv: true}, func(p *participant) {
		p.OnOffer(func(o webrtc.SessionDescription) { offers <- o })
		p.OnClosed(func() { gemeldet.Add(1) })
	})
	if err != nil {
		t.Fatal(err)
	}
	tr, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "a", "x")
	if err != nil {
		t.Fatal(err)
	}
	p.addForwardedTrack(tr) // löst ein Angebot des Servers aus
	select {
	case <-offers:
	case <-time.After(3 * time.Second):
		t.Fatal("der Server schickt kein Angebot")
	}
	if err := p.HandleAnswer(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: "kaputt"}); err == nil {
		t.Fatal("eine kaputte Antwort muss einen Fehler melden")
	}
	if gemeldet.Load() != 1 {
		t.Fatalf("das Ende des Teilnehmers muss genau einmal gemeldet werden: %d", gemeldet.Load())
	}
	if hub.ParticipantCount() != 0 {
		t.Fatalf("der Teilnehmer muss aus der Sitzung entfernt sein: %d", hub.ParticipantCount())
	}
	// Ein neuer Beitritt desselben Kontos gelingt.
	if _, err := hub.Join("s", "u1", capRights{Send: true, Recv: true}); err != nil {
		if err == ErrSessionEnded {
			return // die Sitzung war leer und ist ordnungsgemäß geschlossen; ein neuer Anruf bekäme eine neue Kennung
		}
		t.Fatalf("erneuter Beitritt: %v", err)
	}
}
