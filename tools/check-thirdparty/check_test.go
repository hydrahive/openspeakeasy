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
	if p := Pruefen([]byte(mdOK), []byte(gomodOK), []byte(pkgOK)); len(p) != 0 {
		t.Fatalf("keine Probleme erwartet: %v", p)
	}
}

// Gegenprobe: Fehlt ein Modul in der Liste, MUSS das Werkzeug es finden (sonst ist es blind).
func TestFehlendesGoModulWirdGefunden(t *testing.T) {
	md := strings.Replace(mdOK, "| `example.org/b` | 2.1.0 | x | MIT |\n", "", 1)
	p := Pruefen([]byte(md), []byte(gomodOK), []byte(pkgOK))
	if len(p) != 1 || !strings.Contains(p[0], "example.org/b") {
		t.Fatalf("example.org/b muss gemeldet werden: %v", p)
	}
}

func TestFehlendesIndirektesModulWirdGefunden(t *testing.T) {
	md := strings.Replace(mdOK, "| `example.org/c` | 0.3.0 | x | MIT |\n", "", 1)
	if p := Pruefen([]byte(md), []byte(gomodOK), []byte(pkgOK)); len(p) != 1 || !strings.Contains(p[0], "example.org/c") {
		t.Fatalf("indirektes Modul muss gemeldet werden: %v", p)
	}
}

func TestEinzelnesRequireWirdGelesen(t *testing.T) {
	gm := gomodOK + "\nrequire example.org/d v1.2.3\n"
	if p := Pruefen([]byte(mdOK), []byte(gm), []byte(pkgOK)); len(p) != 1 || !strings.Contains(p[0], "example.org/d") {
		t.Fatalf("Einzelform von require muss gelesen werden: %v", p)
	}
}

func TestFehlendesNpmPaketWirdGefunden(t *testing.T) {
	md := strings.Replace(mdOK, "| `vite` | 8 | x | MIT |\n", "", 1)
	if p := Pruefen([]byte(md), []byte(gomodOK), []byte(pkgOK)); len(p) != 1 || !strings.Contains(p[0], "vite") {
		t.Fatalf("vite muss gemeldet werden: %v", p)
	}
}

func TestPaketMitAtZeichenWirdErkannt(t *testing.T) {
	md := strings.Replace(mdOK, "| `@types/node` | 22 | x | MIT |\n", "", 1)
	if p := Pruefen([]byte(md), []byte(gomodOK), []byte(pkgOK)); len(p) != 1 || !strings.Contains(p[0], "@types/node") {
		t.Fatalf("@types/node muss gemeldet werden: %v", p)
	}
}

func TestVerwaisterEintragWirdGefunden(t *testing.T) {
	md := strings.Replace(mdOK, "| `example.org/c` | 0.3.0 | x | MIT |\n", "| `example.org/c` | 0.3.0 | x | MIT |\n| `example.org/weg` | 1 | x | MIT |\n", 1)
	if p := Pruefen([]byte(md), []byte(gomodOK), []byte(pkgOK)); len(p) != 1 || !strings.Contains(p[0], "example.org/weg") || !strings.Contains(p[0], "verwaist") {
		t.Fatalf("verwaister Eintrag muss gemeldet werden: %v", p)
	}
}

// Der Abschnitt „Geplant“ zählt nicht: Dort stehen Dinge, die noch nicht eingebunden sind.
func TestGeplantesIstKeinVerwaisterEintrag(t *testing.T) {
	if p := Pruefen([]byte(mdOK), []byte(gomodOK), []byte(pkgOK)); len(p) != 0 {
		t.Fatalf("Abschnitt „Geplant“ darf nicht geprüft werden: %v", p)
	}
}

func TestKaputtesPackageJson(t *testing.T) {
	if p := Pruefen([]byte(mdOK), []byte(gomodOK), []byte("{kaputt")); len(p) == 0 {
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
