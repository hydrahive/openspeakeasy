package setup

import (
	"errors"
	"testing"
	"time"
)

func TestGenerateCodeLengthAndAlphabet(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		c, err := GenerateCode()
		if err != nil {
			t.Fatal(err)
		}
		if len(c) != codeLen {
			t.Fatalf("Länge %d, erwartet %d: %q", len(c), codeLen, c)
		}
		for _, r := range c {
			if !((r >= 'A' && r <= 'Z') || (r >= '2' && r <= '7')) {
				t.Fatalf("unerwartetes Zeichen %q in %q (Basis32)", r, c)
			}
		}
		if seen[c] {
			t.Fatalf("Code doppelt erzeugt (zu unwahrscheinlich bei echtem Zufall): %q", c)
		}
		seen[c] = true
	}
}

// Richtiger Code geht sofort durch, egal wie oft man ihn wiederholt.
func TestThrottleAllowsCorrectCodeRepeatedly(t *testing.T) {
	th := newThrottle(nil)
	for i := 0; i < 20; i++ {
		if err := th.check("RICHTIGERCODE", "RICHTIGERCODE"); err != nil {
			t.Fatalf("Versuch %d: %v", i, err)
		}
	}
}

// Nach 5 falschen Codes sperrt die Drosselung für 60 Sekunden, auch wenn danach der richtige Code
// kommt; nach Ablauf der Sperre geht es wieder.
func TestThrottleLocksAfterFiveWrongCodes(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	th := newThrottle(func() time.Time { return now })
	for i := 0; i < maxFails-1; i++ {
		if err := th.check("falsch", "RICHTIG"); !errors.Is(err, ErrWrongCode) {
			t.Fatalf("Versuch %d: %v", i, err)
		}
	}
	// Der 5. falsche Versuch löst die Sperre aus UND wird selbst noch als "falscher Code" beantwortet
	// (die Sperre gilt erst für den NÄCHSTEN Versuch) — das ist der im Auftrag beschriebene Ablauf
	// ("5 falsche Codes, danach 60 s Sperre").
	if err := th.check("falsch", "RICHTIG"); !errors.Is(err, ErrWrongCode) {
		t.Fatalf("5. Versuch: %v", err)
	}
	var tErr ErrThrottled
	if err := th.check("RICHTIG", "RICHTIG"); !errors.As(err, &tErr) {
		t.Fatalf("6. Versuch (richtig, aber gesperrt): %v", err)
	}
	if tErr.RetryAfter != lockFor {
		t.Errorf("RetryAfter: %v, erwartet %v", tErr.RetryAfter, lockFor)
	}
	// Kurz vor Ablauf: weiterhin gesperrt.
	now = now.Add(lockFor - time.Second)
	if err := th.check("RICHTIG", "RICHTIG"); !errors.As(err, &tErr) {
		t.Fatalf("kurz vor Ablauf: %v", err)
	}
	// Nach Ablauf: geht wieder.
	now = now.Add(2 * time.Second)
	if err := th.check("RICHTIG", "RICHTIG"); err != nil {
		t.Fatalf("nach Ablauf der Sperre: %v", err)
	}
}

// Der Fehlzähler wird bei einem richtigen Code zurückgesetzt: 4 falsche, 1 richtiger, 4 falsche
// sperren noch nicht (insgesamt 8 falsche, aber nie 5 in Folge ohne Reset).
func TestThrottleResetsCounterOnSuccess(t *testing.T) {
	th := newThrottle(nil)
	for i := 0; i < maxFails-1; i++ {
		_ = th.check("falsch", "RICHTIG")
	}
	if err := th.check("RICHTIG", "RICHTIG"); err != nil {
		t.Fatalf("richtiger Code muss durchgehen: %v", err)
	}
	for i := 0; i < maxFails-1; i++ {
		if err := th.check("falsch", "RICHTIG"); !errors.Is(err, ErrWrongCode) {
			t.Fatalf("Versuch %d nach Reset: %v", i, err)
		}
	}
}

// Diese Eigenschaft sichert die Gegenprobe der Kernzeile `t.fails >= maxFails` ab (siehe Bericht):
// Ohne sie würden beliebig viele falsche Codes durchgehen, ohne je zu sperren.
func TestThrottleAlwaysLocksAtExactlyFiveFails(t *testing.T) {
	for n := 1; n < maxFails; n++ {
		th := newThrottle(nil)
		for i := 0; i < n; i++ {
			_ = th.check("falsch", "RICHTIG")
		}
		var tErr ErrThrottled
		if err := th.check("RICHTIG", "RICHTIG"); errors.As(err, &tErr) {
			t.Fatalf("nach nur %d falschen Versuchen darf noch keine Sperre gelten", n)
		}
	}
}
