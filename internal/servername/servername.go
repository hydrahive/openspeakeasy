// Package servername prüft den logischen Servernamen und hält ihn nach dem ersten Start fest.
//
// Der Servername steckt in jeder Kennung (@name:servername). Ändert er sich, sind alle
// Kennungen ungültig. Darum wird er beim ersten Start gespeichert und danach nur noch
// verglichen (Plan, Abschnitt 5.8).
package servername

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ErrChanged wird geliefert, wenn die Konfiguration vom gespeicherten Namen abweicht.
var ErrChanged = errors.New("servername weicht vom gespeicherten Namen ab")

var labelRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Validate prüft einen Servernamen: Kleinbuchstaben-Hostname mit mindestens zwei Teilen,
// optional mit Port. IP-Adressen, Schemata und Pfade sind nicht erlaubt.
func Validate(name string) error {
	if name == "" {
		return errors.New("leer")
	}
	if name != strings.ToLower(name) {
		return errors.New("muss kleingeschrieben sein")
	}
	if strings.ContainsAny(name, "/@ \t?#[]") || strings.Contains(name, "://") {
		return errors.New("darf kein Schema, keinen Pfad, keine Benutzerangabe und keine IPv6-Klammern enthalten")
	}
	host := name
	if i := strings.LastIndex(name, ":"); i >= 0 {
		host = name[:i]
		port := name[i+1:]
		if port == "" || len(port) > 5 {
			return errors.New("ungültiger Port")
		}
		for _, r := range port {
			if r < '0' || r > '9' {
				return errors.New("ungültiger Port")
			}
		}
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return errors.New("IP-Adressen sind als Servername nicht erlaubt")
	}
	if len(host) > 253 {
		return errors.New("zu lang")
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return errors.New("braucht mindestens zwei Namensteile (z. B. chat.example.org)")
	}
	allNumeric := true
	for _, l := range labels {
		if !labelRE.MatchString(l) {
			return fmt.Errorf("ungültiger Namensteil %q", l)
		}
		for _, r := range l {
			if r < '0' || r > '9' {
				allNumeric = false
			}
		}
	}
	if allNumeric {
		return errors.New("rein numerische Namen sehen wie IP-Adressen aus und sind nicht erlaubt")
	}
	return nil
}

type record struct {
	ServerName string    `json:"server_name"`
	PinnedAt   time.Time `json:"pinned_at"`
}

const fileName = "identity.json"

// Pin speichert den Namen beim ersten Aufruf und vergleicht ihn bei jedem weiteren.
// first ist true, wenn der Name gerade neu gespeichert wurde.
func Pin(dataDir, name string) (first bool, err error) {
	if err := Validate(name); err != nil {
		return false, fmt.Errorf("servername %q: %w", name, err)
	}
	path := filepath.Join(dataDir, fileName)
	raw, err := os.ReadFile(path)
	switch {
	case err == nil:
		var r record
		if err := json.Unmarshal(raw, &r); err != nil {
			return false, fmt.Errorf("%s ist beschädigt: %w", path, err)
		}
		if r.ServerName != name {
			return false, fmt.Errorf("%w: gespeichert %q, konfiguriert %q (siehe Handbuch, Servername)", ErrChanged, r.ServerName, name)
		}
		return false, nil
	case errors.Is(err, os.ErrNotExist):
		if err := os.MkdirAll(dataDir, 0o700); err != nil {
			return false, err
		}
		b, _ := json.MarshalIndent(record{ServerName: name, PinnedAt: time.Now().UTC()}, "", "  ")
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, b, 0o600); err != nil {
			return false, err
		}
		if err := os.Rename(tmp, path); err != nil {
			return false, err
		}
		return true, nil
	default:
		return false, err
	}
}
