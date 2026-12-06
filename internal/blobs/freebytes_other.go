//go:build !linux

package blobs

import "errors"

// freeBytes ist außerhalb von Linux nicht implementiert (der Server läuft im Betrieb auf Linux,
// siehe deploy/; diese Variante hält den Build auf anderen Plattformen für Entwicklung/Tests nur
// am Laufen). ErrFreeBytesUnsupported ist kein harter Fehler für den Aufrufer: Fehlt die Messung,
// wird die Mindest-Freispeicher-Prüfung übersprungen statt den Server lahmzulegen (siehe attach.go).
var ErrFreeBytesUnsupported = errors.New("Freispeicher-Messung auf dieser Plattform nicht unterstützt")

func freeBytes(dir string) (uint64, error) { return 0, ErrFreeBytesUnsupported }
