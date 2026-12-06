package main

import (
	"strings"
	"testing"
)

const gomodOK = `module x

go 1.26.0

require (
	example.org/a v1.0.0
	example.org/b v2.1.0
)

require (
	example.org/c v0.3.0 // indirect
)
`

const pkgOK = `{"dependencies":{"react":"19.0.0"},"devDependencies":{"vite":"8.0.0","@types/node":"22.0.0"}}`

const mdOK = "# Abhängigkeiten\n\n## Go-Module (Server)\n\n| Modul | Version | Zweck | Lizenz |\n|---|---|---|---|\n" +
	"| `example.org/a` | 1.0.0 | x | MIT |\n| `example.org/b` | 2.1.0 | x | MIT |\n| `example.org/c` | 0.3.0 | x | MIT |\n\n" +
	"## npm-Pakete (Web)\n\n| Paket | Version | Zweck | Lizenz |\n|---|---|---|---|\n" +
	"| `react` | 19 | x | MIT |\n| `vite` | 8 | x | MIT |\n| `@types/node` | 22 | x | MIT |\n\n## Geplant\n\n| Baustein | Zweck |\n|---|---|\n| `example.org/zukunft` | später |\n"

func TestAllesVollstaendigIstInOrdnung(t *testing.T) {
	if p := Pruefen([]byte(mdOK), []byte(gomodOK), []byte(pkgOK), nil); len(p) != 0 {
		t.Fatalf("keine Probleme erwartet: %v", p)
	}
}

// Gegenprobe: Fehlt ein Modul in der Liste, MUSS das Werkzeug es finden (sonst ist es blind).
func TestFehlendesGoModulWirdGefunden(t *testing.T) {
	md := strings.Replace(mdOK, "| `example.org/b` | 2.1.0 | x | MIT |\n", "", 1)
	p := Pruefen([]byte(md), []byte(gomodOK), []byte(pkgOK), nil)
	if len(p) != 1 || !strings.Contains(p[0], "example.org/b") {
		t.Fatalf("example.org/b muss gemeldet werden: %v", p)
	}
}

func TestFehlendesIndirektesModulWirdGefunden(t *testing.T) {
	md := strings.Replace(mdOK, "| `example.org/c` | 0.3.0 | x | MIT |\n", "", 1)
	if p := Pruefen([]byte(md), []byte(gomodOK), []byte(pkgOK), nil); len(p) != 1 || !strings.Contains(p[0], "example.org/c") {
		t.Fatalf("indirektes Modul muss gemeldet werden: %v", p)
	}
}

func TestEinzelnesRequireWirdGelesen(t *testing.T) {
	gm := gomodOK + "\nrequire example.org/d v1.2.3\n"
	if p := Pruefen([]byte(mdOK), []byte(gm), []byte(pkgOK), nil); len(p) != 1 || !strings.Contains(p[0], "example.org/d") {
		t.Fatalf("Einzelform von require muss gelesen werden: %v", p)
	}
}

func TestFehlendesNpmPaketWirdGefunden(t *testing.T) {
	md := strings.Replace(mdOK, "| `vite` | 8 | x | MIT |\n", "", 1)
	if p := Pruefen([]byte(md), []byte(gomodOK), []byte(pkgOK), nil); len(p) != 1 || !strings.Contains(p[0], "vite") {
		t.Fatalf("vite muss gemeldet werden: %v", p)
	}
}

func TestPaketMitAtZeichenWirdErkannt(t *testing.T) {
	md := strings.Replace(mdOK, "| `@types/node` | 22 | x | MIT |\n", "", 1)
	if p := Pruefen([]byte(md), []byte(gomodOK), []byte(pkgOK), nil); len(p) != 1 || !strings.Contains(p[0], "@types/node") {
		t.Fatalf("@types/node muss gemeldet werden: %v", p)
	}
}

func TestVerwaisterEintragWirdGefunden(t *testing.T) {
	md := strings.Replace(mdOK, "| `example.org/c` | 0.3.0 | x | MIT |\n", "| `example.org/c` | 0.3.0 | x | MIT |\n| `example.org/weg` | 1 | x | MIT |\n", 1)
	if p := Pruefen([]byte(md), []byte(gomodOK), []byte(pkgOK), nil); len(p) != 1 || !strings.Contains(p[0], "example.org/weg") || !strings.Contains(p[0], "verwaist") {
		t.Fatalf("verwaister Eintrag muss gemeldet werden: %v", p)
	}
}

// Der Abschnitt „Geplant“ zählt nicht: Dort stehen Dinge, die noch nicht eingebunden sind.
func TestGeplantesIstKeinVerwaisterEintrag(t *testing.T) {
	if p := Pruefen([]byte(mdOK), []byte(gomodOK), []byte(pkgOK), nil); len(p) != 0 {
		t.Fatalf("Abschnitt „Geplant“ darf nicht geprüft werden: %v", p)
	}
}

func TestKaputtesPackageJson(t *testing.T) {
	if p := Pruefen([]byte(mdOK), []byte(gomodOK), []byte("{kaputt"), nil); len(p) == 0 {
		t.Fatal("kaputte package.json muss gemeldet werden")
	}
}

func TestKommentarZeileInGoModStoertNicht(t *testing.T) {
	gm := "module x\nrequire (\n    // nur ein Kommentar\n    example.org/a v1.0.0 // indirect\n)\n"
	m := goModule([]byte(gm))
	if len(m) != 1 || m["example.org/a"] != "v1.0.0" {
		t.Fatalf("falsch gelesen: %v", m)
	}
}

// ---- PostgreSQL-Version (ADR 0011, Scheibe 4, Teil A): THIRD_PARTY.md gegen deploy/archiv/POSTGRES_VERSION ----

const mdMitPostgres = mdOK + "\n## Mitgelieferte Programme\n\n| Programm | Version | Zweck | Lizenz |\n|---|---|---|---|\n" +
	"| PostgreSQL | 18.7 | Datenbank im Linux-Archiv | PostgreSQL License |\n"

func TestPostgresVersionStimmtUebereinIstInOrdnung(t *testing.T) {
	if p := Pruefen([]byte(mdMitPostgres), []byte(gomodOK), []byte(pkgOK), []byte("18.7\n")); len(p) != 0 {
		t.Fatalf("keine Probleme erwartet: %v", p)
	}
}

// Gegenprobe: unterschiedliche Versionen müssen gemeldet werden.
func TestPostgresVersionWeichtAbWirdGemeldet(t *testing.T) {
	p := Pruefen([]byte(mdMitPostgres), []byte(gomodOK), []byte(pkgOK), []byte("18.6\n"))
	if len(p) != 1 || !strings.Contains(p[0], "18.7") || !strings.Contains(p[0], "18.6") {
		t.Fatalf("abweichende PostgreSQL-Version muss gemeldet werden: %v", p)
	}
}

// Fehlt deploy/archiv/POSTGRES_VERSION, obwohl THIRD_PARTY.md eine PostgreSQL-Zeile hat, ist das ein Fehler.
func TestPostgresVersionFehltDateiWirdGemeldet(t *testing.T) {
	p := Pruefen([]byte(mdMitPostgres), []byte(gomodOK), []byte(pkgOK), nil)
	if len(p) != 1 || !strings.Contains(p[0], "POSTGRES_VERSION") {
		t.Fatalf("fehlende POSTGRES_VERSION-Datei muss gemeldet werden: %v", p)
	}
}

// Umgekehrt: eine vorhandene POSTGRES_VERSION-Datei ohne passende Zeile in THIRD_PARTY.md ist ebenfalls ein Fehler.
func TestPostgresVersionFehltInMarkdownWirdGemeldet(t *testing.T) {
	p := Pruefen([]byte(mdOK), []byte(gomodOK), []byte(pkgOK), []byte("18.7\n"))
	if len(p) != 1 || !strings.Contains(p[0], "POSTGRES_VERSION") {
		t.Fatalf("fehlende PostgreSQL-Zeile in THIRD_PARTY.md muss gemeldet werden: %v", p)
	}
}

// Beide leer (kein Linux-Archiv): kein Fehler.
func TestPostgresVersionBeideLeerIstInOrdnung(t *testing.T) {
	if p := Pruefen([]byte(mdOK), []byte(gomodOK), []byte(pkgOK), nil); len(p) != 0 {
		t.Fatalf("ohne Linux-Archiv-Eintrag sollte nichts gemeldet werden: %v", p)
	}
}
