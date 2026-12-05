package password

import (
	"strings"
	"testing"
)

// Für schnelle Tests schwache Parameter; das Format ist dasselbe.
var fast = Params{Memory: 8, Time: 1, Threads: 1, KeyLen: 32, SaltLen: 16}

func TestHashVerify(t *testing.T) {
	h, err := Hash("korrektes pferd batterie", fast)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=8,t=1,p=1$") {
		t.Fatalf("Format: %s", h)
	}
	ok, err := Verify("korrektes pferd batterie", h)
	if err != nil || !ok {
		t.Fatalf("richtiges Passwort: %v %v", ok, err)
	}
	if ok, _ := Verify("falsch", h); ok {
		t.Fatal("falsches Passwort wurde akzeptiert")
	}
	h2, _ := Hash("korrektes pferd batterie", fast)
	if h == h2 {
		t.Fatal("gleiches Passwort muss durch das Salz verschiedene Hashes ergeben")
	}
}

func TestVerifyRejectsGarbageAndHugeParams(t *testing.T) {
	for _, h := range []string{"", "plain", "$argon2id$v=19$m=65536,t=3,p=4$AAAA", "$bcrypt$x$y$z$w$v",
		"$argon2id$v=19$m=999999999,t=3,p=4$AAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$m=65536,t=999,p=4$AAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"} {
		if ok, err := Verify("x", h); ok || err == nil {
			t.Errorf("Hash %q muss mit Fehler abgelehnt werden (ok=%v err=%v)", h, ok, err)
		}
	}
}

func TestNeedsRehash(t *testing.T) {
	weak, _ := Hash("x", fast)
	if !NeedsRehash(weak) {
		t.Error("schwacher Hash muss neu gehasht werden")
	}
	strong, _ := Hash("x", Params{Memory: Default.Memory, Time: Default.Time, Threads: 1, KeyLen: 32, SaltLen: 16})
	if NeedsRehash(strong) {
		t.Error("Hash mit Standardparametern braucht keinen neuen Hash")
	}
	if !NeedsRehash("kaputt") {
		t.Error("unlesbarer Hash gilt als zu ersetzen")
	}
}

func TestCheck(t *testing.T) {
	bad := map[string]string{"kurz": "anna", "aaaaaaaaaaaa": "bob", "anna": "anna", "annaannaanna": "anna", strings.Repeat("x", 300): "z"}
	for pw, user := range bad {
		if err := Check(pw, user); err == nil {
			t.Errorf("%.20q (Benutzer %s) sollte abgelehnt werden", pw, user)
		}
	}
	for _, pw := range []string{"korrektes pferd batterie", "ünïcödé-Passwörter gehen auch", "0123456789abc"} {
		if err := Check(pw, "anna"); err != nil {
			t.Errorf("%q sollte erlaubt sein: %v", pw, err)
		}
	}
}
