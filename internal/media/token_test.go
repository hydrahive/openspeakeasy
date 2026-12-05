package media

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var testSecret = []byte("test-schluessel-nur-fuer-unit-tests-0123456789")

func claims(now time.Time) Claims {
	return Claims{SessionID: "call_abc", Username: "anna", Publish: true, Subscribe: true, Expires: now.Add(DefaultTokenTTL)}
}

func TestTokenRoundtrip(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	c := claims(now)
	got, err := VerifyToken(testSecret, IssueToken(testSecret, c), now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if got.SessionID != "call_abc" || got.Username != "anna" || !got.Publish || !got.Subscribe || !got.Expires.Equal(c.Expires.Truncate(time.Second)) {
		t.Fatalf("Claims: %+v", got)
	}
}

func TestDefaultTokenTTLIsFiveMinutes(t *testing.T) {
	if DefaultTokenTTL != 5*time.Minute {
		t.Fatalf("Plan N5 verlangt 5 Minuten, war %v", DefaultTokenTTL)
	}
}

func TestTokenExpiry(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	tok := IssueToken(testSecret, claims(now))
	if _, err := VerifyToken(testSecret, tok, now.Add(DefaultTokenTTL-time.Second)); err != nil {
		t.Fatalf("kurz vor Ablauf muss gültig sein: %v", err)
	}
	for _, at := range []time.Duration{DefaultTokenTTL, DefaultTokenTTL + time.Hour} {
		if _, err := VerifyToken(testSecret, tok, now.Add(at)); !errors.Is(err, ErrExpired) {
			t.Fatalf("bei %v muss ErrExpired kommen, war %v", at, err)
		}
	}
}

func TestTokenTamperedMacAndPayload(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	tok := IssueToken(testSecret, claims(now))
	i := strings.LastIndex(tok, ".")
	macFlipped := tok[:i+1] + flip(tok[i+1:])
	other := IssueToken(testSecret, Claims{SessionID: "call_abc", Username: "boris", Publish: true, Subscribe: true, Expires: now.Add(DefaultTokenTTL)})
	// Nutzlast eines anderen Tokens mit dem Mac dieses Tokens
	j := strings.LastIndex(other, ".")
	swapped := other[:j+1] + tok[i+1:]
	for name, bad := range map[string]string{"mac": macFlipped, "nutzlast": swapped} {
		if _, err := VerifyToken(testSecret, bad, now.Add(time.Second)); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s manipuliert muss ErrInvalid liefern, war %v", name, err)
		}
	}
}

func flip(s string) string {
	b := []byte(s)
	if b[0] == 'A' {
		b[0] = 'B'
	} else {
		b[0] = 'A'
	}
	return string(b)
}

func TestTokenWrongSecretAndGarbage(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	tok := IssueToken(testSecret, claims(now))
	if _, err := VerifyToken([]byte("anderer-schluessel"), tok, now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("falscher Schlüssel: %v", err)
	}
	for _, bad := range []string{"", "x", "a.b.c", "....", strings.Repeat("A", 200)} {
		if _, err := VerifyToken(testSecret, bad, now); !errors.Is(err, ErrInvalid) {
			t.Fatalf("Müll %q muss ErrInvalid liefern, war %v", bad, err)
		}
	}
}

func TestTokenNeedsAtLeastOneRight(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	c := claims(now)
	c.Publish, c.Subscribe = false, false
	if _, err := VerifyToken(testSecret, IssueToken(testSecret, c), now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("ohne Rechte muss das Token ungültig sein: %v", err)
	}
	c.Subscribe = true
	if _, err := VerifyToken(testSecret, IssueToken(testSecret, c), now); err != nil {
		t.Fatalf("nur Empfangen genügt: %v", err)
	}
}

func TestTokenNeedsSessionAndUser(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	for _, c := range []Claims{
		{Username: "anna", Publish: true, Expires: now.Add(time.Minute)},
		{SessionID: "s", Publish: true, Expires: now.Add(time.Minute)},
	} {
		if _, err := VerifyToken(testSecret, IssueToken(testSecret, c), now); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v muss ErrInvalid liefern, war %v", c, err)
		}
	}
}
