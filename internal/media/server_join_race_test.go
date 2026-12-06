package media

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Prüfbericht N3: Zwischen dem Hub-Beitritt und dem Eintrag in s.live (server.go) kann der Teilnehmer schon zu
// Ende sein. Fall A: Auflegen (CloseSession) trifft genau in dieses Fenster. Ohne die liveDone-Prüfung bliebe
// ein verwaister Eintrag in s.live stehen, dessen onClosed nie kommt. srv.joinHook läuft NUR in Tests, direkt
// nach dem Hub-Beitritt, bevor s.live aktualisiert wird (siehe server.go Join).
func TestJoinRaceWithCloseSessionLeavesNoOrphanInLive(t *testing.T) {
	srv := newTestServer(t)
	var gemeldet atomic.Int32
	fensterOffen := make(chan struct{})
	srv.joinHook = func() {
		close(fensterOffen)
		srv.CloseSession("auflegen") // Auflegen GENAU zwischen Hub-Beitritt und Eintrag in s.live
	}
	p, err := srv.Join(tokenFor("auflegen", "anna", true, true), nil, func() { gemeldet.Add(1) })
	<-fensterOffen
	srv.mu.Lock()
	rest := len(srv.live["auflegen"])
	srv.mu.Unlock()

	// Der Beitritt gilt als hinfällig: entweder ein klarer Fehler, oder ein p, das nie als lebend in s.live
	// auftaucht. Beides ist für den Aufrufer (ws_calls.go) in Ordnung (media_join_failed bzw. nie benutzt);
	// entscheidend ist, dass NICHTS verwaist stehen bleibt.
	if rest != 0 {
		t.Fatalf("s.live darf nach dem Rennen keinen Eintrag für die aufgelegte Sitzung behalten, war %d", rest)
	}
	if p == nil && gemeldet.Load() != 0 {
		// Ein gescheiterter Beitritt (Fehler statt Teilnehmer) darf kein Ende melden (Vertrag von Server.Join).
		t.Fatalf("gescheiterter Beitritt (err=%v) darf kein Ende melden: %d", err, gemeldet.Load())
	}
	if p != nil {
		// Ein zurückgegebenes p MUSS trotzdem als beendet gemeldet sein (sonst dächte der Aufrufer, es lebe).
		time.Sleep(100 * time.Millisecond)
		if gemeldet.Load() == 0 {
			t.Fatalf("ein zurückgegebenes p nach dem Rennen muss als beendet gemeldet sein: err=%v onClosed=%d", err, gemeldet.Load())
		}
	}
}

// Fall B: Zwei gleichzeitige Beitritte desselben Kontos überholen sich zwischen Hub-Beitritt und Eintrag in
// s.live. Ohne die liveDone-Prüfung könnte s.live auf den im Hub längst verdrängten A zeigen, während B (der
// tatsächliche Sieger im Hub) nie eingetragen wird und beim CloseSession kein onClosed bekommt.
func TestJoinRaceOvertakingSameAccountNeverLeavesLiveOnTheLoser(t *testing.T) {
	srv := newTestServer(t)
	var aEnde, bEnde atomic.Int32
	var erster atomic.Bool
	bFertig := make(chan struct{})
	srv.joinHook = func() {
		if erster.CompareAndSwap(false, true) {
			<-bFertig // nur der erste (A) wartet, bis B im Hub UND in s.live ganz fertig ist
		}
	}

	var wg sync.WaitGroup
	var a *Participant
	var errA error
	wg.Add(1)
	go func() {
		defer wg.Done()
		a, errA = srv.Join(tokenFor("s", "anna", true, true), nil, func() { aEnde.Add(1) })
	}()
	time.Sleep(100 * time.Millisecond) // sicherstellen, dass A zuerst im joinHook steckt
	b, errB := srv.Join(tokenFor("s", "anna", true, true), nil, func() { bEnde.Add(1) })
	close(bFertig)
	wg.Wait()
	if errB != nil {
		t.Fatalf("B (der spätere, tatsächliche Gewinner im Hub) muss beitreten können: %v", errB)
	}
	// A wird im Hub noch VOR seinem eigenen Eintrag in s.live verdrängt (B überholt): Mit der Behebung merkt
	// As eigener Join das über liveDone und meldet ErrReplaced, statt A fälschlich als lebend einzutragen. a
	// ist also nil — das ist der Beleg, dass der Eintrag für den Verlierer gar nicht erst entsteht.
	if errA != ErrReplaced || a != nil {
		t.Fatalf("A muss ErrReplaced ohne Teilnehmer bekommen (nie in s.live gelandet), war a=%v err=%v", a, errA)
	}

	srv.mu.Lock()
	cur := srv.live["s"]["anna"]
	srv.mu.Unlock()
	if cur != b {
		t.Fatalf("s.live muss auf den tatsächlichen Hub-Gewinner B zeigen, cur==b: %v", cur == b)
	}

	srv.CloseSession("s")
	time.Sleep(300 * time.Millisecond)
	// A hat Join als gescheitert erlebt (ErrReplaced). Ein gescheiterter Beitritt meldet KEIN Ende: Sonst gäbe es
	// eine Endmeldung mehr als erfolgreiche Beitritte (der Widerspruch zu TestConcurrentJoins…, der unter Last
	// in 8 von 80 Läufen auftrat). Bis 4736bf5 verlangte dieser Test hier fälschlich aEnde == 1.
	if aEnde.Load() != 0 {
		t.Fatalf("A ist gescheitert (ErrReplaced) und darf nicht als beendet gemeldet werden: %d", aEnde.Load())
	}
	if bEnde.Load() != 1 {
		t.Fatalf("B MUSS beim CloseSession als beendet gemeldet werden: %d (das ist der Kern von N3)", bEnde.Load())
	}
	if s, p := srv.Stats(); s != 0 || p != 0 {
		t.Fatalf("nach CloseSession müssen 0 Sitzungen und 0 Teilnehmer übrig sein: %d/%d", s, p)
	}
}
