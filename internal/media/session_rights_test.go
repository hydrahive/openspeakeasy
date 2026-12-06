package media

import (
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

// TestSecondJoinSameAccountRejected: Ein Konto kann derselben Sitzung nicht zweimal beitreten (ErrAlreadyJoined).
// Ohne diese Prüfung würde ein zweiter Beitritt die erste PeerConnection stillschweigend aus der Teilnehmerliste
// verdrängen (Map-Überschreiben), während ihre Verbindung weiterläuft: ein Teilnehmer „geistert“ dann herum.
func TestSecondJoinSameAccountRejected(t *testing.T) {
	e := newTestEngine(t)
	sfu := newMediaHub(e, nil)
	if _, err := sfu.Join("dup", "u1", capRights{Send: true, Recv: true}); err != nil {
		t.Fatalf("erster Beitritt: %v", err)
	}
	if _, err := sfu.Join("dup", "u1", capRights{Send: true, Recv: true}); err != ErrAlreadyJoined {
		t.Fatalf("zweiter Beitritt desselben Kontos sollte ErrAlreadyJoined liefern, war: %v", err)
	}
}

// TestRecvFalseNeverGetsForwardedTrack: Ein Teilnehmer ohne Empfangsrecht (Recv: false) bekommt nie Tracks
// anderer Teilnehmer zugestellt (kein AddTrack auf seiner PeerConnection) — weder von schon laufenden Tracks
// beim Beitritt noch von später eingehenden Tracks.
func TestRecvFalseNeverGetsForwardedTrack(t *testing.T) {
	e := newTestEngine(t)
	sfu := newMediaHub(e, nil)

	pSender, err := sfu.Join("recv-false", "u1", capRights{Send: true, Recv: true})
	if err != nil {
		t.Fatal(err)
	}
	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "audio", "s")
	if err != nil {
		t.Fatal(err)
	}
	// addForwardedTrack ist der Mechanismus, der auf einer PeerConnection tatsächlich AddTrack aufruft — genau
	// den testen wir hier isoliert, ohne eine ganze WebRTC-Verbindung aufbauen zu müssen.
	pSender.addForwardedTrack(track) // Selbstaufruf ist für den Test harmlos (sess ist beim Join entstanden)

	pNoRecv, err := sfu.Join("recv-false", "u2", capRights{Send: true, Recv: false})
	if err != nil {
		t.Fatal(err)
	}
	if got := len(pNoRecv.pc().GetSenders()); got != 0 {
		t.Fatalf("Teilnehmer ohne Empfangsrecht hat %d Sender, erwartet 0", got)
	}

	track2, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "audio", "s2")
	if err != nil {
		t.Fatal(err)
	}
	pNoRecv.addForwardedTrack(track2)
	if got := len(pNoRecv.pc().GetSenders()); got != 0 {
		t.Fatalf("addForwardedTrack hätte beim fehlenden Empfangsrecht nichts hinzufügen dürfen, Sender=%d", got)
	}
}

// TestLateJoinerGetsExistingTracks: Ein Teilnehmer, der NACH einem anderen, bereits sendenden Teilnehmer
// beitritt, bekommt dessen schon laufende(n) Track(s) sofort zugestellt (forwardExistingTracksTo beim Join),
// nicht erst beim nächsten RTP-Paket.
func TestLateJoinerGetsExistingTracks(t *testing.T) {
	e := newTestEngine(t)
	sfu := newMediaHub(e, nil)

	pEarly, err := sfu.Join("late-join", "u1", capRights{Send: true, Recv: true})
	if err != nil {
		t.Fatal(err)
	}
	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "audio", "a")
	if err != nil {
		t.Fatal(err)
	}
	pEarly.mu.Lock()
	if pEarly.outTracks == nil {
		pEarly.outTracks = map[*webrtc.TrackLocalStaticRTP]struct{}{}
	}
	pEarly.outTracks[track] = struct{}{}
	pEarly.mu.Unlock()

	pLate, err := sfu.Join("late-join", "u2", capRights{Send: true, Recv: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := len(pLate.pc().GetSenders()); got != 1 {
		t.Fatalf("später Beigetretener hätte den schon laufenden Track sofort bekommen müssen, Sender=%d", got)
	}
}

// TestLeaveRemovesParticipantFromSession: Nach leave() taucht das Konto nicht mehr in der Teilnehmerzahl der
// Sitzung auf (Grundlage für das Aufräumen der ganzen Sitzung, Plan E2 Schritt 6).
func TestLeaveRemovesParticipantFromSession(t *testing.T) {
	e := newTestEngine(t)
	sfu := newMediaHub(e, nil)
	u1, err := sfu.Join("leave-sess", "u1", capRights{Send: true, Recv: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sfu.Join("leave-sess", "u2", capRights{Send: true, Recv: true}); err != nil {
		t.Fatal(err)
	}
	if got := sfu.ParticipantCount(); got != 2 {
		t.Fatalf("vor dem Verlassen: %d Teilnehmer, erwartet 2", got)
	}
	sess := sfu.session("leave-sess")
	sess.leave(u1)
	if got := sfu.ParticipantCount(); got != 1 {
		t.Fatalf("nach dem Verlassen von Konto 1: %d Teilnehmer, erwartet 1 (Konto 2 bleibt)", got)
	}
	// Dasselbe Konto kann jetzt erneut beitreten — das wäre nach einem fehlerhaften leave() (Teilnehmer
	// bleibt in der Map) nicht möglich und ErrAlreadyJoined würde zu Unrecht ausgelöst.
	if _, err := sfu.Join("leave-sess", "u1", capRights{Send: true, Recv: true}); err != nil {
		t.Fatalf("erneuter Beitritt nach Verlassen sollte funktionieren: %v", err)
	}
}

// TestSessionClosedWhenLastParticipantLeaves: Verlässt der letzte Teilnehmer eine Sitzung, wird die Sitzung
// selbst aus der mediaHub entfernt (SessionCount sinkt auf 0) — sonst blieben leere Sitzungen für immer im Speicher
// (Speicherleck bei vielen Anrufen über die Lebensdauer des Servers).
func TestSessionClosedWhenLastParticipantLeaves(t *testing.T) {
	e := newTestEngine(t)
	sfu := newMediaHub(e, nil)
	only, err := sfu.Join("empty-sess", "u1", capRights{Send: true, Recv: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := sfu.SessionCount(); got != 1 {
		t.Fatalf("nach Beitritt: %d Sitzungen, erwartet 1", got)
	}
	sess := sfu.session("empty-sess")
	sess.leave(only)
	if got := sfu.SessionCount(); got != 0 {
		t.Fatalf("nach Verlassen des letzten Teilnehmers: %d Sitzungen, erwartet 0 (Sitzung muss aufräumen)", got)
	}
}

var _ = time.Second // für zukünftige Erweiterungen dieser Datei, hält den time-Import bei Bedarf bereit
