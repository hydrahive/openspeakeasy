// Package buildinfo trägt Versionsangaben, die beim Bauen per -ldflags gesetzt werden.
package buildinfo

// Diese Werte werden beim Bauen mit -ldflags "-X <Paket>.Version=…" gesetzt (siehe Makefile).
// Ohne Angabe gelten die Entwicklungswerte.
var (
	Version = "dev"
	Commit  = "unbekannt"
)

// APIVersion ist die Version der Client-Server-Schnittstelle (Nahtstelle N4 im Plan).
// Sie ändert sich nur bei inkompatiblen Änderungen und ist unabhängig von Version.
const APIVersion = "1"
