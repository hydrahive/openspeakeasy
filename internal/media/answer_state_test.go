package media

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

// Prüfbericht N2: HandleAnswer darf einen Teilnehmer nur beenden, wenn die Verbindung danach wirklich in
// "have-local-offer" feststeckt (eine wirklich unbrauchbare Antwort auf ein offenes eigenes Angebot). Eine
// doppelte oder verspätete, inhaltlich gültige Antwort lässt SetRemoteDescription ebenfalls fehlschlagen
// (falscher Zustand, stable->SetRemote(answer)), darf den Teilnehmer aber NICHT beenden: Der Fehler wird nur
// gemeldet. Vorlage: Probe des Prüfers unter _work/review/nachpruefung/gp/dup/probe_dup_test.go.
func TestDuplicateValidAnswerOnlyReportsErrorAndKeepsParticipant(t *testing.T) {
	e := newTestEngine(t)
	ce := newClientEngine(t)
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
	client, err := ce.newPeerConnection()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	tr, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "a", "x")
	if err != nil {
		t.Fatal(err)
	}
	p.addForwardedTrack(tr) // löst ein Angebot des Servers aus

	var offer webrtc.SessionDescription
	select {
	case offer = <-offers:
	case <-time.After(3 * time.Second):
		t.Fatal("kein Angebot vom Server")
	}
	if err := client.SetRemoteDescription(offer); err != nil {
		t.Fatal(err)
	}
	answer, err := client.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.SetLocalDescription(answer); err != nil {
		t.Fatal(err)
	}

	// Erste (richtige) Antwort: Aushandlung schließt ab, Zustand wird stable.
	if err := p.HandleAnswer(answer); err != nil {
		t.Fatalf("erste Antwort darf nicht scheitern: %v", err)
	}
	if got := p.pc().SignalingState(); got != webrtc.SignalingStateStable {
		t.Fatalf("nach der ersten Antwort muss der Zustand stable sein, war %v", got)
	}

	// Zweite, identische Antwort (Wiederholung durch den Client: Wiederverbindung, doppelter Handler). Pion
	// liefert einen Fehler (falscher Zustand), die Verbindung bleibt aber stable, nicht have-local-offer.
	err2 := p.HandleAnswer(answer)
	if err2 == nil {
		t.Fatal("die zweite, doppelte Antwort muss einen Fehler melden (falscher Zustand)")
	}
	if got := p.pc().SignalingState(); got != webrtc.SignalingStateStable {
		t.Fatalf("nach der doppelten Antwort muss der Zustand weiter stable sein, war %v", got)
	}
	if gemeldet.Load() != 0 {
		t.Fatalf("eine doppelte gültige Antwort darf den Teilnehmer NICHT beenden: onClosed=%d", gemeldet.Load())
	}
	if hub.ParticipantCount() != 1 {
		t.Fatalf("der Teilnehmer muss nach der doppelten Antwort noch in der Sitzung sein: %d", hub.ParticipantCount())
	}
}

// Gegenstück zu oben: Eine WIRKLICH unbrauchbare Antwort (kaputtes SDP) auf ein offenes Angebot lässt die
// Verbindung in have-local-offer feststecken (Pion kennt kein lokales Zurückrollen, gemessen). Dieser Fall
// muss weiterhin beenden (Befund 3, unverändert durch die N2-Behebung).
func TestUnusableAnswerStuckInHaveLocalOfferStillEndsParticipant(t *testing.T) {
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
	p.addForwardedTrack(tr)
	select {
	case <-offers:
	case <-time.After(3 * time.Second):
		t.Fatal("kein Angebot vom Server")
	}
	if got := p.pc().SignalingState(); got != webrtc.SignalingStateHaveLocalOffer {
		t.Fatalf("vor der kaputten Antwort muss have-local-offer gelten, war %v", got)
	}
	if err := p.HandleAnswer(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: "kaputt"}); err == nil {
		t.Fatal("eine kaputte Antwort muss einen Fehler melden")
	}
	if gemeldet.Load() != 1 {
		t.Fatalf("eine unbrauchbare Antwort im have-local-offer muss den Teilnehmer beenden: onClosed=%d", gemeldet.Load())
	}
	if hub.ParticipantCount() != 0 {
		t.Fatalf("der Teilnehmer muss entfernt sein: %d", hub.ParticipantCount())
	}
}

// Zweite Nachprüfung von 5776ee5 (niedrig, session.go:607/623): Zwischen dem Fehlschlag von
// SetRemoteDescription (eine harmlose doppelte Antwort) und dem Lesen des Zustands DANACH kann ein neuer
// Track (addForwardedTrack -> OnNegotiationNeeded -> renegotiate) ein neues Server-Angebot auslösen und den
// Zustand auf have-local-offer bringen. Vor der Behebung sah HandleAnswer dann fälschlich eine unrettbar
// steckengebliebene Aushandlung und beendete den Teilnehmer — obwohl die Antwort nur doppelt war und die
// vorige Aushandlung längst sauber abgeschlossen war. Der answerHook öffnet dieses Fenster deterministisch
// (statt auf das seltene Rennen zu warten): Er läuft GENAU zwischen SetRemoteDescription und der
// Zustandsabfrage danach und löst dort selbst eine zweite Aushandlung aus. Vorlage:
// _work/review/nachpruefung2/gp/fenster2/probe_answer_fenster_test.go (Prüfbericht, zweite Nachprüfung).
func TestDuplicateAnswerInNegotiationWindowKeepsParticipant(t *testing.T) {
	e := newTestEngine(t)
	ce := newClientEngine(t)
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
	client, err := ce.newPeerConnection()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	mk := func(id string) *webrtc.TrackLocalStaticRTP {
		tr, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, id, id)
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}
	p.addForwardedTrack(mk("a")) // löst das erste Server-Angebot aus

	var offer webrtc.SessionDescription
	select {
	case offer = <-offers:
	case <-time.After(3 * time.Second):
		t.Fatal("kein Angebot vom Server")
	}
	if err := client.SetRemoteDescription(offer); err != nil {
		t.Fatal(err)
	}
	answer, err := client.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.SetLocalDescription(answer); err != nil {
		t.Fatal(err)
	}

	// Erste (richtige) Antwort: Aushandlung schließt ab, Zustand wird stable.
	if err := p.HandleAnswer(answer); err != nil {
		t.Fatalf("erste Antwort darf nicht scheitern: %v", err)
	}
	if got := p.pc().SignalingState(); got != webrtc.SignalingStateStable {
		t.Fatalf("nach der ersten Antwort muss der Zustand stable sein, war %v", got)
	}

	// Hook: läuft GENAU im Fenster zwischen dem Fehlschlag von SetRemoteDescription (unten, zweite,
	// doppelte Antwort) und dem Lesen des Zustands danach. Löst dort einen neuen Track und damit ein
	// zweites Server-Angebot aus (renegotiate), das den Zustand auf have-local-offer bringt — das Fenster,
	// das vor der Behebung den Teilnehmer fälschlich beendete.
	var zweitesAngebot webrtc.SessionDescription
	answerHook = func() {
		p.addForwardedTrack(mk("b"))
		p.renegotiate()
		select {
		case zweitesAngebot = <-offers:
		case <-time.After(3 * time.Second):
			t.Error("zweites Angebot (im Hook ausgelöst) kam nicht")
		}
	}
	t.Cleanup(func() { answerHook = nil })

	// Zweite, identische (doppelte) Antwort: SetRemoteDescription scheitert (falscher Zustand), der Hook
	// öffnet währenddessen das Fenster. Die Behebung muss trotzdem erkennen, dass es sich um eine harmlose
	// doppelte Antwort handelt (Zustand VOR dem Setzen war stable, nicht have-local-offer) und darf den
	// Teilnehmer NICHT beenden.
	err2 := p.HandleAnswer(answer)
	answerHook = nil // Fenster nur für genau diesen einen Aufruf offen; der folgende Aufräum-Aufruf unten soll sauber laufen.
	if err2 == nil {
		t.Fatal("die zweite, doppelte Antwort muss weiterhin einen Fehler melden (falscher Zustand)")
	}
	if zweitesAngebot.SDP == "" {
		t.Fatal("der Hook muss das Fenster tatsächlich mit einem zweiten Angebot geöffnet haben (sonst ist das Fenster nicht belegt)")
	}
	if got := p.pc().SignalingState(); got != webrtc.SignalingStateHaveLocalOffer {
		t.Fatalf("im geöffneten Fenster muss der Zustand jetzt have-local-offer sein (das zweite Angebot wartet), war %v", got)
	}
	if gemeldet.Load() != 0 {
		t.Fatalf("eine harmlose doppelte Antwort im Fenster darf den Teilnehmer NICHT beenden: onClosed=%d", gemeldet.Load())
	}
	if hub.ParticipantCount() != 1 {
		t.Fatalf("der Teilnehmer muss nach der doppelten Antwort im Fenster noch in der Sitzung sein: %d", hub.ParticipantCount())
	}

	// Aufräumen: Die zweite Aushandlung (vom Hook ausgelöst) noch sauber zu Ende bringen, damit der Teilnehmer
	// am Testende in einem konsistenten Zustand ist.
	if err := client.SetRemoteDescription(zweitesAngebot); err != nil {
		t.Fatal(err)
	}
	ans2, err := client.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.SetLocalDescription(ans2); err != nil {
		t.Fatal(err)
	}
	if err := p.HandleAnswer(ans2); err != nil {
		t.Fatalf("die Antwort auf das zweite (echte) Angebot darf nicht scheitern: %v", err)
	}
}

// Prüfbericht N4: Treffen zwei kaputte Antworten für dasselbe offene Angebot (have-local-offer) gleichzeitig
// ein — z. B. weil der Client dieselbe unbrauchbare Antwort doppelt schickt, oder zwei Goroutinen (WebSocket-
// Lesen und ein paralleler Signalisierungspfad) gleichzeitig zustellen —, darf onClosed nur EINMAL feuern.
// Ohne das `if !p.closed.Swap(true)`-Muster (wie in wire()) riefe jede der beiden session.leave(p) und
// onClosed auf.
func TestConcurrentBrokenAnswersReportClosedExactlyOnce(t *testing.T) {
	e := newTestEngine(t)
	hub := newMediaHub(e, nil)
	offers := make(chan webrtc.SessionDescription, 8)
	var n atomic.Int32
	p, err := hub.Join("s", "u1", capRights{Send: true, Recv: true}, func(p *participant) {
		p.OnOffer(func(o webrtc.SessionDescription) { offers <- o })
		p.OnClosed(func() { n.Add(1) })
	})
	if err != nil {
		t.Fatal(err)
	}
	tr, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "a", "x")
	if err != nil {
		t.Fatal(err)
	}
	p.addForwardedTrack(tr) // löst ein Angebot aus: Zustand wird have-local-offer
	select {
	case <-offers:
	case <-time.After(3 * time.Second):
		t.Fatal("kein Angebot vom Server")
	}
	if got := p.pc().SignalingState(); got != webrtc.SignalingStateHaveLocalOffer {
		t.Fatalf("vor den kaputten Antworten muss have-local-offer gelten, war %v", got)
	}

	const parallel = 8
	done := make(chan struct{})
	for i := 0; i < parallel; i++ {
		go func() {
			_ = p.HandleAnswer(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: "kaputt"})
			done <- struct{}{}
		}()
	}
	for i := 0; i < parallel; i++ {
		<-done
	}
	if n.Load() != 1 {
		t.Fatalf("onClosed muss bei gleichzeitigen kaputten Antworten genau einmal feuern: %d", n.Load())
	}
	if hub.ParticipantCount() != 0 {
		t.Fatalf("der Teilnehmer muss nach dem Ende entfernt sein: %d", hub.ParticipantCount())
	}
}
