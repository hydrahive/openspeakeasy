package calls

import (
	"errors"
	"testing"
	"time"
)

func newMgr() (*Manager, *fakeEnv) {
	env := newFakeEnv()
	env.SetOnline("anna", true)
	env.SetOnline("bob", true)
	env.SetOnline("carl", true)
	m := New(env, Config{RingTimeout: 30 * time.Second, GoneTimeout: 10 * time.Second})
	return m, env
}

func TestStartRingsCallee(t *testing.T) {
	m, env := newMgr()
	c, err := m.Start("anna", "bob", 100)
	if err != nil {
		t.Fatal(err)
	}
	if c.State != StateRinging || c.Caller != "anna" || c.Callee != "bob" {
		t.Fatalf("unerwarteter Anruf: %+v", c)
	}
	evs := env.EventsTo("bob")
	if len(evs) != 1 || evs[0].Kind != KindRing {
		t.Fatalf("bob sollte genau ein ring-Ereignis bekommen: %+v", evs)
	}
	if len(env.EventsTo("anna")) != 0 {
		t.Fatalf("anna sollte beim Start noch nichts bekommen")
	}
}

func TestStartSelf(t *testing.T) {
	m, _ := newMgr()
	if _, err := m.Start("anna", "anna", 100); !errors.Is(err, ErrSelf) {
		t.Fatalf("erwarte ErrSelf, bekam %v", err)
	}
}

func TestStartOffline(t *testing.T) {
	m, env := newMgr()
	env.SetOnline("bob", false)
	if _, err := m.Start("anna", "bob", 100); !errors.Is(err, ErrOffline) {
		t.Fatalf("erwarte ErrOffline, bekam %v", err)
	}
}

func TestStartForbidden(t *testing.T) {
	m, env := newMgr()
	env.Deny("anna", "call.start")
	if _, err := m.Start("anna", "bob", 100); !errors.Is(err, ErrForbidden) {
		t.Fatalf("erwarte ErrForbidden, bekam %v", err)
	}
}

func TestStartBusyCalleeInOtherCall(t *testing.T) {
	m, _ := newMgr()
	if _, err := m.Start("anna", "bob", 100); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start("carl", "bob", 100); !errors.Is(err, ErrBusy) {
		t.Fatalf("erwarte ErrBusy, bekam %v", err)
	}
}

func TestStartBusyCallerInOtherCall(t *testing.T) {
	m, _ := newMgr()
	if _, err := m.Start("anna", "bob", 100); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start("anna", "carl", 100); !errors.Is(err, ErrBusy) {
		t.Fatalf("erwarte ErrBusy, bekam %v", err)
	}
}

// Gegenanruf: B ruft A an, während A B gerade anklingelt. Wird wie Annehmen behandelt.
func TestCounterCallIsTreatedAsAccept(t *testing.T) {
	m, env := newMgr()
	c1, err := m.Start("anna", "bob", 100)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := m.Start("bob", "anna", 100)
	if err != nil {
		t.Fatalf("Gegenanruf sollte keinen Fehler liefern: %v", err)
	}
	if c2.ID != c1.ID {
		t.Fatalf("Gegenanruf sollte denselben Anruf liefern: %s vs %s", c2.ID, c1.ID)
	}
	if c2.State != StateActive {
		t.Fatalf("Gegenanruf sollte den Anruf aktiv machen: %v", c2.State)
	}
	// Kein zweiter Anruf angelegt: byUser zeigt für beide weiter auf denselben Anruf.
	cur, ok := m.Current("bob")
	if !ok || cur.ID != c1.ID {
		t.Fatalf("Current(bob) sollte den Anruf liefern: %+v ok=%v", cur, ok)
	}
	// Beide bekommen ein state-Ereignis (aktiv).
	annaEvs := env.EventsTo("anna")
	if len(annaEvs) != 1 || annaEvs[len(annaEvs)-1].Kind != KindState || annaEvs[len(annaEvs)-1].Call.State != StateActive {
		t.Fatalf("anna sollte state/active bekommen: %+v", annaEvs)
	}
}

func TestAcceptByCallee(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	accepted, err := m.Accept("bob", c.ID, 1, 200)
	if err != nil {
		t.Fatal(err)
	}
	if accepted.State != StateActive {
		t.Fatalf("Zustand nach Accept: %v", accepted.State)
	}
	annaEvs := env.EventsTo("anna")
	if len(annaEvs) != 1 || annaEvs[0].Kind != KindState || annaEvs[0].Call.State != StateActive {
		t.Fatalf("anna sollte state/active bekommen: %+v", annaEvs)
	}
}

func TestAcceptByStranger(t *testing.T) {
	m, _ := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	if _, err := m.Accept("carl", c.ID, 1, 200); !errors.Is(err, ErrNotParticipant) {
		t.Fatalf("erwarte ErrNotParticipant, bekam %v", err)
	}
}

func TestAcceptByCaller(t *testing.T) {
	m, _ := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	if _, err := m.Accept("anna", c.ID, 1, 200); !errors.Is(err, ErrNotCallee) {
		t.Fatalf("erwarte ErrNotCallee, bekam %v", err)
	}
}

func TestAcceptForbidden(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	env.Deny("bob", "call.answer")
	if _, err := m.Accept("bob", c.ID, 1, 200); !errors.Is(err, ErrForbidden) {
		t.Fatalf("erwarte ErrForbidden, bekam %v", err)
	}
}

func TestAcceptTwice(t *testing.T) {
	m, _ := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	if _, err := m.Accept("bob", c.ID, 1, 200); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Accept("bob", c.ID, 2, 200); !errors.Is(err, ErrWrongState) {
		t.Fatalf("erwarte ErrWrongState beim zweiten Annehmen, bekam %v", err)
	}
}

func TestAcceptAfterTimeout(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	env.Advance(30 * time.Second)
	if _, err := m.Accept("bob", c.ID, 1, 200); !errors.Is(err, ErrNotFound) {
		t.Fatalf("erwarte ErrNotFound nach Timeout, bekam %v", err)
	}
}

func TestAcceptUnknownCall(t *testing.T) {
	m, _ := newMgr()
	if _, err := m.Accept("bob", "nix-da", 1, 200); !errors.Is(err, ErrNotFound) {
		t.Fatalf("erwarte ErrNotFound, bekam %v", err)
	}
}

func TestDeclineByCallee(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	if err := m.Decline("bob", c.ID); err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{"anna", "bob"} {
		evs := env.EventsTo(who)
		last := evs[len(evs)-1]
		if last.Kind != KindState || last.Call.State != StateEnded || last.Reason != ReasonDeclined {
			t.Fatalf("%s: erwarte state/ended/declined, bekam %+v", who, last)
		}
	}
	if _, ok := m.Current("anna"); ok {
		t.Fatal("Anruf sollte nach Ablehnen vergessen sein")
	}
	if _, ok := m.Current("bob"); ok {
		t.Fatal("Anruf sollte nach Ablehnen vergessen sein")
	}
}

func TestDeclineByCallerFails(t *testing.T) {
	m, _ := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	if err := m.Decline("anna", c.ID); !errors.Is(err, ErrNotCallee) {
		t.Fatalf("erwarte ErrNotCallee, bekam %v", err)
	}
}

func TestDeclineByStranger(t *testing.T) {
	m, _ := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	if err := m.Decline("carl", c.ID); !errors.Is(err, ErrNotParticipant) {
		t.Fatalf("erwarte ErrNotParticipant, bekam %v", err)
	}
}

func TestDeclineAfterAccept(t *testing.T) {
	m, _ := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	if _, err := m.Accept("bob", c.ID, 1, 200); err != nil {
		t.Fatal(err)
	}
	if err := m.Decline("bob", c.ID); !errors.Is(err, ErrWrongState) {
		t.Fatalf("erwarte ErrWrongState, bekam %v", err)
	}
}

func TestHangupByCallerWhileRinging(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	if err := m.Hangup("anna", c.ID); err != nil {
		t.Fatal(err)
	}
	annaLast := lastEvent(t, env, "anna")
	if annaLast.Reason != ReasonCancelled {
		t.Fatalf("anna erwartet cancelled, bekam %v", annaLast.Reason)
	}
	bobLast := lastEvent(t, env, "bob")
	if bobLast.Reason != ReasonCancelled {
		t.Fatalf("bob erwartet cancelled (laut Auftrag beide), bekam %v", bobLast.Reason)
	}
	if len(env.Closed()) != 0 {
		t.Fatalf("beim Abbruch im Klingeln darf keine Medien-Sitzung geschlossen werden: %v", env.Closed())
	}
}

func TestHangupByCalleeWhileRingingActsLikeDecline(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	if err := m.Hangup("bob", c.ID); err != nil {
		t.Fatal(err)
	}
	if lastEvent(t, env, "anna").Reason != ReasonDeclined {
		t.Fatalf("erwarte declined")
	}
}

func TestHangupInActiveClosesMedia(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	if _, err := m.Accept("bob", c.ID, 1, 200); err != nil {
		t.Fatal(err)
	}
	if err := m.Hangup("anna", c.ID); err != nil {
		t.Fatal(err)
	}
	if lastEvent(t, env, "anna").Reason != ReasonHangup {
		t.Fatalf("erwarte hangup für anna")
	}
	if lastEvent(t, env, "bob").Reason != ReasonHangup {
		t.Fatalf("erwarte hangup für bob")
	}
	closed := env.Closed()
	if len(closed) != 1 || closed[0] != c.SessionID {
		t.Fatalf("erwarte genau eine geschlossene Sitzung %s, bekam %v", c.SessionID, closed)
	}
}

func TestHangupByStranger(t *testing.T) {
	m, _ := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	if err := m.Hangup("carl", c.ID); !errors.Is(err, ErrNotParticipant) {
		t.Fatalf("erwarte ErrNotParticipant, bekam %v", err)
	}
}

func TestHangupUnknown(t *testing.T) {
	m, _ := newMgr()
	if err := m.Hangup("anna", "nix-da"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("erwarte ErrNotFound, bekam %v", err)
	}
}

func TestRingTimeout(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	env.Advance(30 * time.Second)
	for _, who := range []string{"anna", "bob"} {
		last := lastEvent(t, env, who)
		if last.Kind != KindState || last.Call.State != StateEnded || last.Reason != ReasonTimeout {
			t.Fatalf("%s: erwarte state/ended/timeout, bekam %+v", who, last)
		}
	}
	closed := env.Closed()
	if len(closed) != 1 || closed[0] != c.SessionID {
		t.Fatalf("erwarte geschlossene Sitzung nach Timeout: %v", closed)
	}
	if _, ok := m.Current("anna"); ok {
		t.Fatal("nach Timeout sollte nichts mehr aktuell sein")
	}
}

func TestRingTimeoutDoesNotFireAfterAccept(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	if _, err := m.Accept("bob", c.ID, 1, 200); err != nil {
		t.Fatal(err)
	}
	before := len(env.Events())
	env.Advance(30 * time.Second)
	after := len(env.Events())
	if after != before {
		t.Fatalf("RingTimeout sollte nach Annahme nicht mehr feuern: vorher %d, nachher %d", before, after)
	}
	if got := env.StopCalls(); got != 1 {
		t.Fatalf("RingTimeout-Timer sollte beim Annehmen gestoppt worden sein (stop-Aufrufe=%d)", got)
	}
}

func TestSetMutedOnlyActive(t *testing.T) {
	m, _ := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	if err := m.SetMuted("anna", c.ID, true); !errors.Is(err, ErrWrongState) {
		t.Fatalf("erwarte ErrWrongState vor Annahme, bekam %v", err)
	}
}

func TestSetMuted(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	if _, err := m.Accept("bob", c.ID, 1, 200); err != nil {
		t.Fatal(err)
	}
	if err := m.SetMuted("anna", c.ID, true); err != nil {
		t.Fatal(err)
	}
	cur, ok := m.Current("anna")
	if !ok || !cur.Muted["anna"] {
		t.Fatalf("anna sollte als stumm geführt werden: %+v ok=%v", cur, ok)
	}
	bobLast := lastEvent(t, env, "bob")
	if bobLast.Kind != KindState || !bobLast.Call.Muted["anna"] {
		t.Fatalf("bob sollte das aktualisierte Muted sehen: %+v", bobLast)
	}
}

func TestSetMutedByStranger(t *testing.T) {
	m, _ := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	m.Accept("bob", c.ID, 1, 200)
	if err := m.SetMuted("carl", c.ID, true); !errors.Is(err, ErrNotParticipant) {
		t.Fatalf("erwarte ErrNotParticipant, bekam %v", err)
	}
}

func TestCurrentForSecondTab(t *testing.T) {
	m, _ := newMgr()
	m.Start("anna", "bob", 100)
	// Ein neu geöffneter Tab von bob fragt Current ab, um sofort mitzuklingeln.
	cur, ok := m.Current("bob")
	if !ok || cur.State != StateRinging {
		t.Fatalf("Current(bob) sollte den klingelnden Anruf liefern: %+v ok=%v", cur, ok)
	}
}

func TestCurrentNone(t *testing.T) {
	m, _ := newMgr()
	if _, ok := m.Current("anna"); ok {
		t.Fatal("ohne Anruf sollte Current false liefern")
	}
}

func TestConnectionLostStartsGoneTimeoutAndFires(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	m.Accept("bob", c.ID, 1, 200)

	env.SetOnline("anna", false)
	m.ConnectionLost("anna")
	env.Advance(10 * time.Second)

	last := lastEvent(t, env, "bob")
	if last.Kind != KindState || last.Call.State != StateEnded || last.Reason != ReasonGone {
		t.Fatalf("bob sollte ended/gone bekommen: %+v", last)
	}
	if evs := env.EventsTo("anna"); len(evs) != 0 || true {
		// anna selbst ist weg, bekommt laut Auftrag kein Ereignis mehr (nur "der andere").
		for _, e := range evs {
			if e.Reason == ReasonGone {
				t.Fatalf("anna sollte kein gone-Ereignis für sich selbst bekommen: %+v", e)
			}
		}
	}
	closed := env.Closed()
	if len(closed) != 1 || closed[0] != c.SessionID {
		t.Fatalf("Media sollte geschlossen worden sein: %v", closed)
	}
}

func TestConnectionLostAbortsOnConnectionBack(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	m.Accept("bob", c.ID, 1, 200)

	env.SetOnline("anna", false)
	m.ConnectionLost("anna")
	env.SetOnline("anna", true)
	m.ConnectionBack("anna")
	env.Advance(10 * time.Second)

	if _, ok := m.Current("anna"); !ok {
		t.Fatal("Anruf sollte nach ConnectionBack weiterlaufen")
	}
	for _, e := range env.Events() {
		if e.Reason == ReasonGone {
			t.Fatalf("es sollte keine gone-Benachrichtigung geben: %+v", e)
		}
	}
}

func TestConnectionLostIgnoredWhileStillOnline(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	m.Accept("bob", c.ID, 1, 200)

	// anna hat noch eine offene Verbindung (z. B. zweiter Tab): ConnectionLost darf keine Frist starten.
	m.ConnectionLost("anna")
	env.Advance(10 * time.Second)
	if _, ok := m.Current("anna"); !ok {
		t.Fatal("Anruf sollte weiterlaufen, da anna noch online ist")
	}
}

func TestConnectionLostIgnoredWhileRinging(t *testing.T) {
	m, env := newMgr()
	m.Start("anna", "bob", 100)
	env.SetOnline("bob", false)
	m.ConnectionLost("bob")
	env.Advance(10 * time.Second)
	// GoneTimeout gilt nur im aktiven Anruf; im Klingeln zählt nur RingTimeout (30s), nicht erreicht.
	if _, ok := m.Current("bob"); !ok {
		t.Fatal("Anruf sollte während des Klingelns nicht durch ConnectionLost beendet werden")
	}
}

func TestMediaGoneFiresAndCloses(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	m.Accept("bob", c.ID, 1, 200)

	m.MediaGone("bob")
	env.Advance(10 * time.Second)

	last := lastEvent(t, env, "anna")
	if last.Reason != ReasonGone {
		t.Fatalf("anna sollte gone bekommen: %+v", last)
	}
	if len(env.Closed()) != 1 {
		t.Fatalf("Media sollte geschlossen sein: %v", env.Closed())
	}
}

func TestMediaBackAbortsTimeout(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	m.Accept("bob", c.ID, 1, 200)

	m.MediaGone("bob")
	m.MediaBack("bob")
	env.Advance(10 * time.Second)

	if _, ok := m.Current("bob"); !ok {
		t.Fatal("Anruf sollte nach MediaBack weiterlaufen")
	}
}

// T11: Annehmen auf einer von zwei Verbindungen des Angerufenen — die andere bekommt
// answered_elsewhere, die annehmende Verbindung wird per Except ausgenommen.
func TestAnsweredElsewhereExceptsAcceptingConnection(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	const bobConn1, bobConn2 uint64 = 1, 2

	if _, err := m.Accept("bob", c.ID, bobConn1, 200); err != nil {
		t.Fatal(err)
	}

	var sawElsewhere, sawForConn1 bool
	for _, e := range env.EventsTo("bob") {
		if e.Reason == ReasonAnsweredElsewhere {
			sawElsewhere = true
			if e.Except != bobConn1 {
				t.Fatalf("answered_elsewhere sollte Verbindung %d ausnehmen, Except=%d", bobConn1, e.Except)
			}
			if e.Except == bobConn2 {
				t.Fatal("Verbindung 2 darf nicht ausgenommen sein")
			}
			sawForConn1 = e.Except == bobConn1
		}
	}
	if !sawElsewhere || !sawForConn1 {
		t.Fatalf("erwarte genau ein answered_elsewhere-Ereignis mit Except=conn1: events=%+v", env.EventsTo("bob"))
	}
	if cur, ok := m.Current("anna"); !ok || cur.State != StateActive {
		t.Fatal("der Anruf selbst bleibt aktiv, answered_elsewhere beendet ihn nicht")
	}
}

func TestTimersStoppedOnDecline(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	if err := m.Decline("bob", c.ID); err != nil {
		t.Fatal(err)
	}
	if got := env.PendingTimers(); got != 0 {
		t.Fatalf("keine hängenden Timer nach Ende erwartet, habe %d", got)
	}
}

func TestTimersStoppedOnHangupActive(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	m.Accept("bob", c.ID, 1, 200)
	m.ConnectionLost("anna") // anna ist noch online laut Attrappe -> keine Frist, nur zur Robustheit
	if err := m.Hangup("anna", c.ID); err != nil {
		t.Fatal(err)
	}
	if got := env.PendingTimers(); got != 0 {
		t.Fatalf("keine hängenden Timer nach Ende erwartet, habe %d", got)
	}
}

func TestTimersStoppedOnGoneTimeout(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	m.Accept("bob", c.ID, 1, 200)
	env.SetOnline("anna", false)
	m.ConnectionLost("anna")
	env.Advance(10 * time.Second)
	if got := env.PendingTimers(); got != 0 {
		t.Fatalf("keine hängenden Timer nach Gone-Timeout erwartet, habe %d", got)
	}
}

// ConnectionLost darf zweimal in Folge aufgerufen werden, ohne den alten Timer-Handle zu verlieren
// (sonst bliebe ein Timer hängen, den ConnectionBack nicht mehr findet).
func TestConnectionLostTwiceThenBackLeavesNoPendingTimer(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	m.Accept("bob", c.ID, 1, 200)

	env.SetOnline("anna", false)
	m.ConnectionLost("anna")
	m.ConnectionLost("anna") // zweiter Aufruf: muss wirkungslos bleiben (schon eine Frist läuft)
	m.ConnectionBack("anna")

	if got := env.PendingTimers(); got != 0 {
		t.Fatalf("nach ConnectionBack dürfen keine Gone-Timer mehr offen sein, habe %d", got)
	}
	env.Advance(10 * time.Second)
	if _, ok := m.Current("anna"); !ok {
		t.Fatal("Anruf sollte nach ConnectionBack weiterlaufen, auch wenn ConnectionLost doppelt kam")
	}
}

// ConnectionLost während des Klingelns darf keine Gone-Frist anlegen — auch nicht verzögert: Wird
// der Anruf später angenommen, darf eine (fälschlich) im Klingeln gestartete Frist nicht nachträglich
// zum sofortigen „gone“ führen.
func TestConnectionLostWhileRingingHasNoLateEffectAfterAccept(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)

	env.SetOnline("bob", false)
	m.ConnectionLost("bob") // bob klingelt noch nur, keine Gone-Frist darf entstehen

	env.SetOnline("bob", true)
	if _, err := m.Accept("bob", c.ID, 1, 200); err != nil {
		t.Fatal(err)
	}
	env.Advance(10 * time.Second)

	if _, ok := m.Current("anna"); !ok {
		t.Fatal("das frühere ConnectionLost während des Klingelns darf den jetzt aktiven Anruf nicht beenden")
	}
	if len(env.Closed()) != 0 {
		t.Fatalf("keine Medien-Sitzung sollte geschlossen worden sein: %v", env.Closed())
	}
}

// Simuliert die Wettlaufsituation, vor der die Zustandsprüfung in onRingTimeout schützt: In echtem
// Code kann der Timer-Callback bereits angelaufen sein, während stop() noch "true" liefert (knapp
// daneben) — die fakeEnv kann das wegen ihres synchronen Advance nicht herbeiführen, darum ruft
// dieser interne Test (gleiches Package) onRingTimeout direkt auf, nachdem der Anruf längst
// angenommen wurde. Ohne die Zustandsprüfung würde das den aktiven Anruf fälschlich mit "timeout"
// beenden.
func TestOnRingTimeoutIgnoredAfterAcceptEvenIfCalledDirectly(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	if _, err := m.Accept("bob", c.ID, 1, 200); err != nil {
		t.Fatal(err)
	}
	before := len(env.Events())
	m.onRingTimeout(c.ID) // simuliert einen verspäteten, eigentlich schon gestoppten Timer-Lauf
	after := len(env.Events())
	if after != before {
		t.Fatalf("ein verspäteter RingTimeout-Lauf darf den schon angenommenen Anruf nicht beenden: vorher %d Ereignisse, nachher %d", before, after)
	}
	if cur, ok := m.Current("anna"); !ok || cur.State != StateActive {
		t.Fatalf("Anruf sollte weiterhin aktiv sein: %+v ok=%v", cur, ok)
	}
}

func lastEvent(t *testing.T, env *fakeEnv, user string) Event {
	t.Helper()
	evs := env.EventsTo(user)
	if len(evs) == 0 {
		t.Fatalf("%s hat kein Ereignis bekommen", user)
	}
	return evs[len(evs)-1]
}

// Prüfbericht Befund 4: Verschwindet der Anrufer, während es klingelt (letzter Tab zu), und nimmt der Angerufene danach
// an, muss das Ende trotzdem nach der Frist kommen. Früher wirkte ConnectionLost nur im aktiven Anruf: Der Anruf blieb
// ewig „aktiv“, und beide Konten galten bis zum Neustart als besetzt.
func TestCallerGoneWhileRingingEndsAfterAnswerAndGraceTimeout(t *testing.T) {
	m, env := newMgr()
	c, err := m.Start("anna", "bob", 100)
	if err != nil {
		t.Fatal(err)
	}
	// Anna schließt ihren letzten Tab, während es klingelt: im Klingeln selbst gilt das noch nicht als weg.
	env.SetOnline("anna", false)
	m.ConnectionLost("anna")
	if cur, ok := m.Current("anna"); !ok || cur.State != StateRinging {
		t.Fatalf("beim Klingeln darf das Schließen noch nichts beenden: %+v %v", cur, ok)
	}
	// Bob nimmt an: Jetzt ist Anna weg und die Frist beginnt.
	if _, err := m.Accept("bob", c.ID, 1, 200); err != nil {
		t.Fatal(err)
	}
	env.Advance(9 * time.Second)
	if cur, ok := m.Current("bob"); !ok || cur.State != StateActive {
		t.Fatalf("vor Ablauf der Frist bleibt der Anruf aktiv: %+v %v", cur, ok)
	}
	env.Advance(2 * time.Second)
	if _, ok := m.Current("bob"); ok {
		t.Fatal("nach der Frist muss der Anruf beendet sein")
	}
	if _, ok := m.Current("anna"); ok {
		t.Fatal("auch Anna darf nicht mehr als besetzt gelten")
	}
	last := lastEvent(t, env, "bob")
	if last.Call.State != StateEnded || last.Reason != ReasonGone {
		t.Fatalf("bob sollte ended/gone bekommen: %+v", last)
	}
	if closed := env.Closed(); len(closed) != 1 || closed[0] != c.SessionID {
		t.Fatalf("die Medien-Sitzung muss geschlossen werden: %v", closed)
	}
	// Beide können wieder anrufen.
	if _, err := m.Start("carl", "bob", 100); err != nil {
		t.Fatalf("bob gilt noch als besetzt: %v", err)
	}
}

// Kommt der Anrufer zurück, bevor der Angerufene annimmt, startet keine Frist.
func TestCallerBackBeforeAnswerStartsNoGraceTimeout(t *testing.T) {
	m, env := newMgr()
	c, _ := m.Start("anna", "bob", 100)
	env.SetOnline("anna", false)
	m.ConnectionLost("anna")
	env.SetOnline("anna", true)
	m.ConnectionBack("anna")
	if _, err := m.Accept("bob", c.ID, 1, 200); err != nil {
		t.Fatal(err)
	}
	env.Advance(time.Minute)
	if cur, ok := m.Current("bob"); !ok || cur.State != StateActive {
		t.Fatalf("der Anruf darf nicht enden, Anna ist online: %+v %v", cur, ok)
	}
}

// Sicherheitsreview 2026-12-10, Befund 6: IsAuthorizedSession erkennt die Sitzung, die
// angerufen/angenommen hat, als berechtigt — eine zweite Sitzung desselben Kontos (anderes Gerät,
// zweiter Tab) NICHT, auch wenn der Benutzername passt. Ein Neuladen DERSELBEN Sitzung (gleiche
// SessionID, neue Verbindung) bleibt berechtigt.
func TestIsAuthorizedSessionBindsCallerAndCallee(t *testing.T) {
	m, _ := newMgr()
	const annaSession, bobSession, bobOtherSession int64 = 11, 22, 33

	c, err := m.Start("anna", "bob", annaSession)
	if err != nil {
		t.Fatal(err)
	}
	// Vor dem Annehmen hat bob noch keine hinterlegte Sitzung: IsAuthorizedSession lehnt JEDE
	// Sitzung ab (es gibt noch nichts zu übernehmen, media_join wäre dort ohnehin sinnlos).
	if m.IsAuthorizedSession("bob", c.ID, bobSession) {
		t.Fatal("vor dem Annehmen darf keine Sitzung von bob berechtigt sein")
	}
	// anna (Anrufer) ist dagegen schon mit ihrer Start-Sitzung berechtigt, auch während es noch klingelt.
	if !m.IsAuthorizedSession("anna", c.ID, annaSession) {
		t.Fatal("anna sollte mit ihrer Start-Sitzung schon berechtigt sein")
	}
	if m.IsAuthorizedSession("anna", c.ID, 999) {
		t.Fatal("eine andere Sitzung von anna darf nicht berechtigt sein")
	}

	if _, err := m.Accept("bob", c.ID, 1, bobSession); err != nil {
		t.Fatal(err)
	}
	if !m.IsAuthorizedSession("bob", c.ID, bobSession) {
		t.Fatal("die annehmende Sitzung muss berechtigt sein")
	}
	if m.IsAuthorizedSession("bob", c.ID, bobOtherSession) {
		t.Fatal("eine ANDERE Sitzung von bob (zweiter Tab/Gerät) darf NICHT berechtigt sein")
	}
	if m.IsAuthorizedSession("carl", c.ID, 1) {
		t.Fatal("ein Fremder ist nie berechtigt")
	}
	if m.IsAuthorizedSession("bob", "unbekannt", bobSession) {
		t.Fatal("ein unbekannter Anruf liefert nie true")
	}
}
