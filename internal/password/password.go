// Package password hasht und prüft Passwörter mit Argon2id (RFC 9106).
//
// Die Parameter stehen im gespeicherten Hash. So lassen sie sich später erhöhen, ohne alte Hashes
// zu entwerten: NeedsRehash meldet, wenn ein Hash schwächer ist als die aktuellen Vorgaben.
package password

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Params sind die Kosten von Argon2id.
type Params struct {
	Memory  uint32 // in KiB
	Time    uint32
	Threads uint8
	KeyLen  uint32
	SaltLen uint32
}

// Default folgt der Empfehlung „zweite Wahl“ aus RFC 9106 Abschnitt 4 (64 MiB, 3 Durchgänge, 4 Bahnen)
// und bleibt damit auch auf kleinen Servern verträglich.
var Default = Params{Memory: 64 * 1024, Time: 3, Threads: 4, KeyLen: 32, SaltLen: 16}

// Grenzen für das Passwort selbst. Argon2id verarbeitet lange Eingaben, die Obergrenze schützt
// vor Missbrauch durch riesige Anfragen.
const (
	MinLen = 10
	MaxLen = 256
)

// ErrWeak beschreibt, warum ein Passwort abgelehnt wird.
type ErrWeak struct{ Reason string }

func (e ErrWeak) Error() string { return e.Reason }

// Check prüft die Mindestanforderungen. Bewusst keine Zeichenklassen-Regeln: Länge zählt.
func Check(pw, username string) error {
	n := utf8.RuneCountInString(pw)
	if n < MinLen {
		return ErrWeak{fmt.Sprintf("Das Passwort muss mindestens %d Zeichen lang sein.", MinLen)}
	}
	if len(pw) > MaxLen {
		return ErrWeak{fmt.Sprintf("Das Passwort darf höchstens %d Bytes lang sein.", MaxLen)}
	}
	if strings.EqualFold(pw, username) || (username != "" && strings.Contains(strings.ToLower(pw), strings.ToLower(username)) && n < MinLen+6) {
		return ErrWeak{"Das Passwort darf nicht dem Benutzernamen ähneln."}
	}
	if allSame(pw) {
		return ErrWeak{"Das Passwort darf nicht aus einem einzigen wiederholten Zeichen bestehen."}
	}
	return nil
}

func allSame(s string) bool {
	var first rune
	for i, r := range s {
		if i == 0 {
			first = r
			continue
		}
		if r != first {
			return false
		}
	}
	return true
}

// Hash erzeugt einen Hash im Format
//
//	$argon2id$v=19$m=65536,t=3,p=4$<salz>$<hash>
func Hash(pw string, p Params) (string, error) {
	salt := make([]byte, p.SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(pw), salt, p.Time, p.Memory, p.Threads, p.KeyLen)
	enc := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, p.Memory, p.Time, p.Threads,
		enc.EncodeToString(salt), enc.EncodeToString(key)), nil
}

var errFormat = errors.New("unbekanntes Hash-Format")

func parse(h string) (Params, []byte, []byte, error) {
	var p Params
	parts := strings.Split(h, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return p, nil, nil, errFormat
	}
	var ver int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &ver); err != nil || ver != argon2.Version {
		return p, nil, nil, errFormat
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.Memory, &p.Time, &p.Threads); err != nil {
		return p, nil, nil, errFormat
	}
	// Obergrenzen schützen vor manipulierten Hashes, die den Server mit Speicherbedarf lahmlegen würden
	if p.Memory == 0 || p.Memory > 1024*1024 || p.Time == 0 || p.Time > 20 || p.Threads == 0 {
		return p, nil, nil, errFormat
	}
	enc := base64.RawStdEncoding
	salt, err := enc.DecodeString(parts[4])
	if err != nil || len(salt) < 8 {
		return p, nil, nil, errFormat
	}
	key, err := enc.DecodeString(parts[5])
	if err != nil || len(key) < 16 {
		return p, nil, nil, errFormat
	}
	p.SaltLen, p.KeyLen = uint32(len(salt)), uint32(len(key))
	return p, salt, key, nil
}

// Verify prüft ein Passwort gegen einen gespeicherten Hash in konstanter Zeit.
func Verify(pw, hash string) (bool, error) {
	p, salt, key, err := parse(hash)
	if err != nil {
		return false, err
	}
	got := argon2.IDKey([]byte(pw), salt, p.Time, p.Memory, p.Threads, p.KeyLen)
	return subtle.ConstantTimeCompare(got, key) == 1, nil
}

// NeedsRehash meldet, ob der Hash mit schwächeren Parametern als Default erzeugt wurde.
func NeedsRehash(hash string) bool {
	p, _, _, err := parse(hash)
	if err != nil {
		return true
	}
	return p.Memory < Default.Memory || p.Time < Default.Time || p.KeyLen < Default.KeyLen
}
