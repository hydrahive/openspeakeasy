package servername

import (
	"errors"
	"testing"
)

func TestValidate(t *testing.T) {
	ok := []string{"chat.example.org", "a.example.org:8443", "x1.y-z.example.net"}
	bad := []string{"", "Chat.Example.org", "example", "https://chat.example.org", "chat.example.org/pfad",
		"user@chat.example.org", "192.0.2.1", "[2001:db8::1]", "chat..example.org", "-a.example.org",
		"a.example.org:", "a.example.org:abc", "1.2.3", "a.example.org:123456"}
	for _, n := range ok {
		if err := Validate(n); err != nil {
			t.Errorf("%q sollte gültig sein: %v", n, err)
		}
	}
	for _, n := range bad {
		if err := Validate(n); err == nil {
			t.Errorf("%q sollte ungültig sein", n)
		}
	}
}

func TestPin(t *testing.T) {
	dir := t.TempDir()
	first, err := Pin(dir, "a.example.org")
	if err != nil || !first {
		t.Fatalf("erster Start: first=%v err=%v", first, err)
	}
	first, err = Pin(dir, "a.example.org")
	if err != nil || first {
		t.Fatalf("zweiter Start: first=%v err=%v", first, err)
	}
	_, err = Pin(dir, "b.example.org")
	if !errors.Is(err, ErrChanged) {
		t.Fatalf("Namenswechsel muss ErrChanged liefern, war: %v", err)
	}
	if _, err := Pin(t.TempDir(), "kein-name"); err == nil {
		t.Fatal("ungültiger Name muss abgelehnt werden")
	}
}
