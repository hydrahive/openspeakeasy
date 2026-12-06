package setup

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base32"
	"errors"
	"sync"
	"time"
)

// codeLen ist die Länge des angezeigten Einmalcodes (Zeichen, nicht Byte).
const codeLen = 12

// GenerateCode erzeugt einen Einmalcode: 12 Zeichen Basis32 (Alphabet A–Z, 2–7; ohne Padding),
// das sind 60 Bit Zufall in den ersten 12 Zeichen (12 × 5 Bit). Reicht für einen Code, der nur für
// die Dauer der Einrichtung gilt und zusätzlich durch die Drosselung geschützt ist (5 Fehlversuche).
func GenerateCode() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b[:])[:codeLen], nil
}

// ErrWrongCode wird bei einem falschen Code geliefert (ohne zu verraten, ob er sonst gültig wäre).
var ErrWrongCode = errors.New("Einrichtungscode falsch")

// ErrThrottled meldet eine Sperre nach zu vielen falschen Codes und wie lange sie noch dauert.
type ErrThrottled struct{ RetryAfter time.Duration }

func (e ErrThrottled) Error() string { return "zu viele falsche Codes, bitte kurz warten" }

// maxFails ist die Zahl falscher Codes, nach der die Sperre greift.
const maxFails = 5

// lockFor ist die Dauer der Sperre, nachdem maxFails falsche Codes eingegeben wurden.
const lockFor = 60 * time.Second

// throttle zählt falsche Codes und sperrt nach maxFails für lockFor. Eine einzige Instanz gilt für
// den gesamten Einrichtungsmodus (nicht je Verbindung): Ein Angreifer kann die Sperre nicht durch
// neue Verbindungen umgehen.
type throttle struct {
	mu          sync.Mutex
	fails       int
	lockedUntil time.Time
	now         func() time.Time
}

func newThrottle(now func() time.Time) *throttle {
	if now == nil {
		now = time.Now
	}
	return &throttle{now: now}
}

// check vergleicht code mit want (konstante Zeit) und zählt Fehlversuche. Ist der Code richtig,
// wird der Fehlzähler zurückgesetzt (ein richtiger Code nach ein paar Tippfehlern sperrt nicht).
func (t *throttle) check(code, want string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	if now.Before(t.lockedUntil) {
		return ErrThrottled{RetryAfter: t.lockedUntil.Sub(now)}
	}
	ok := subtle.ConstantTimeCompare([]byte(code), []byte(want)) == 1
	if !ok {
		t.fails++
		if t.fails >= maxFails {
			t.lockedUntil = now.Add(lockFor)
			t.fails = 0
		}
		return ErrWrongCode
	}
	t.fails = 0
	return nil
}
