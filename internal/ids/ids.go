// Package ids definiert Kennungen (Nahtstelle N1 im Plan).
//
//	Benutzer  @name:servername
//	Raum      !zufall:servername
//
// Der Teil hinter dem Doppelpunkt ist immer der konfigurierte Servername des Heimservers,
// nie ein eingebauter Wert (Plan, Abschnitt 5.8).
package ids

import (
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"shipit-connect/internal/servername"
)

var localRE = regexp.MustCompile(`^[a-z0-9._=\-]{1,64}$`)

// ID ist eine zerlegte Kennung.
type ID struct {
	Sigil  byte // '@' Benutzer, '!' Raum
	Local  string
	Server string
}

func (i ID) String() string { return string(i.Sigil) + i.Local + ":" + i.Server }

// Parse zerlegt und prüft eine Kennung. Der Servername ist der Teil nach dem ERSTEN Doppelpunkt,
// damit ein Servername mit Port (`a.example.org:8443`) erhalten bleibt.
func Parse(s string) (ID, error) {
	if len(s) < 4 {
		return ID{}, errors.New("zu kurz")
	}
	sigil := s[0]
	if sigil != '@' && sigil != '!' {
		return ID{}, fmt.Errorf("muss mit @ oder ! beginnen")
	}
	local, server, ok := strings.Cut(s[1:], ":")
	if !ok {
		return ID{}, errors.New("Doppelpunkt fehlt")
	}
	if !localRE.MatchString(local) {
		return ID{}, errors.New("ungültiger lokaler Teil (erlaubt: a-z 0-9 . _ = -, 1 bis 64 Zeichen)")
	}
	if err := servername.Validate(server); err != nil {
		return ID{}, fmt.Errorf("Servername: %w", err)
	}
	return ID{Sigil: sigil, Local: local, Server: server}, nil
}

// NewUser bildet eine Benutzerkennung für diesen Server.
func NewUser(local, server string) (ID, error) {
	return Parse("@" + local + ":" + server)
}

// NewRoom erzeugt eine Raumkennung mit 128 Bit Zufall.
func NewRoom(server string) (ID, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ID{}, err
	}
	local := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b[:]))
	return Parse("!" + local + ":" + server)
}
