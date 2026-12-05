package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var jetzt = time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

func baue(t *testing.T, dateien map[string]string) (string, []string) {
	t.Helper()
	root := t.TempDir()
	var liste []string
	for rel, inhalt := range dateien {
		p := filepath.Join(root, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(inhalt), 0o644); err != nil {
			t.Fatal(err)
		}
		liste = append(liste, rel)
	}
	return root, liste
}

func opt() Optionen {
	return Optionen{Jetzt: jetzt, MaxAlterTage: 180, Handbuchwurzel: "docs/manual", Pruefbereiche: []string{"docs/manual"}}
}

func kopf(stand, extra string) string {
	return "---\ntitel: T\nzielgruppe: Test\nstand: " + stand + "\nseit: M1\n" + extra + "---\n"
}

func enthaelt(p []Problem, teil string) bool {
	for _, x := range p {
		if strings.Contains(x.String(), teil) {
			return true
		}
	}
	return false
}

func TestGuteSeiteBesteht(t *testing.T) {
	root, l := baue(t, map[string]string{
		"docs/manual/README.md": kopf("aktuell", "geprüft: 2026-12-01\n") + "# Index\n[a](a.md#titel)\n",
		"docs/manual/a.md":      kopf("aktuell", "geprüft: 2026-11-30\n") + "# Titel\n[zurück](README.md)\n",
	})
	if p := Pruefen(root, l, opt()); len(p) != 0 {
		t.Fatalf("keine Befunde erwartet: %v", p)
	}
}

func TestFehlerWerdenGefunden(t *testing.T) {
	root, l := baue(t, map[string]string{
		"docs/manual/README.md":  kopf("aktuell", "geprüft: 2026-12-01\n") + "# Index\n[a](a.md)\n[kaputt](nix.md)\n[anker](a.md#gibtsnicht)\n",
		"docs/manual/a.md":       "# ohne Kopf\n",
		"docs/manual/b.md":       kopf("erfunden", ""),
		"docs/manual/alt.md":     kopf("aktuell", "geprüft: 2025-01-01\n") + "# alt\n",
		"docs/manual/ohnepr.md":  kopf("aktuell", "") + "# x\n",
		"docs/manual/plan.md":    kopf("geplant", "") + "# Plan\nKein Hinweis\n",
		"docs/manual/waise.md":   kopf("aktuell", "geprüft: 2026-12-01\n") + "# w\n",
		"docs/manual/erz.md":     kopf("erzeugt", "") + "# e\n",
		"docs/manual/zukunft.md": kopf("aktuell", "geprüft: 2027-06-01\n") + "# z\n",
	})
	p := Pruefen(root, l, opt())
	for _, w := range []string{
		"a.md: Kopffeld `titel` fehlt", "unbekannt", "älter als 180 Tage", "braucht `geprüft:",
		"Hinweis `> **Status: geplant", "Erzeugungshinweis", "in der Zukunft", "verwaist",
		"nix.md", "Anker `#gibtsnicht`",
	} {
		if !enthaelt(p, w) {
			t.Errorf("Befund fehlt: %q\nalle: %v", w, p)
		}
	}
}

func TestHinweisImFliesstextZaehltNicht(t *testing.T) {
	root, l := baue(t, map[string]string{
		"docs/manual/README.md": kopf("aktuell", "geprüft: 2026-12-01\n") + "# I\nDer Hinweis `> **Status: geplant** ...` steht im Text.\n```\n> **Status: geplant** im Block\n```\n",
		"docs/manual/g.md":      kopf("geplant", "") + "# G\n> **Status: geplant** – ja.\n",
	})
	l = append(l, "docs/manual/g.md")
	root2, _ := root, l
	_ = root2
	p := Pruefen(root, l, opt())
	if enthaelt(p, "README.md: trägt den Hinweis") {
		t.Fatalf("Zitat im Text/Codeblock darf nicht als Hinweis zählen: %v", p)
	}
}

func TestLinksInCodebloeckenZaehlenNicht(t *testing.T) {
	root, l := baue(t, map[string]string{
		"docs/manual/README.md": kopf("aktuell", "geprüft: 2026-12-01\n") + "# I\n```\n[x](nirgends.md)\n```\n",
	})
	if p := Pruefen(root, l, opt()); len(p) != 0 {
		t.Fatalf("Link im Codeblock darf nicht prüfen: %v", p)
	}
}

func TestClientVorlageVerlangtAbschnitte(t *testing.T) {
	root, l := baue(t, map[string]string{
		"docs/manual/README.md": kopf("aktuell", "geprüft: 2026-12-01\n") + "# I\n[c](c.md)\n",
		"docs/manual/c.md":      kopf("entwurf", "vorlage: client\n") + "> **Status: Entwurf**\n# C\n## Voraussetzungen\n",
	})
	p := Pruefen(root, l, opt())
	if !enthaelt(p, "Pflichtabschnitt `Installation`") || enthaelt(p, "Pflichtabschnitt `Voraussetzungen`") {
		t.Fatalf("Pflichtabschnitte falsch geprüft: %v", p)
	}
}

func TestAbdeckung(t *testing.T) {
	regeln := []Regel{{Code: "internal/config/**", Doku: "docs/manual/server/konfigurationsreferenz.md"}}
	if p := PruefeAbdeckung([]string{"internal/config/x.go"}, "feat: x", regeln); len(p) != 1 {
		t.Errorf("Codeänderung ohne Doku muss auffallen: %v", p)
	}
	if p := PruefeAbdeckung([]string{"internal/config/x.go", "docs/manual/server/konfigurationsreferenz.md"}, "feat: x", regeln); len(p) != 0 {
		t.Errorf("mit Doku erlaubt: %v", p)
	}
	if p := PruefeAbdeckung([]string{"internal/config/x.go"}, "feat: x\n\nDocs-Ausnahme: reines Refactoring ohne Wirkung", regeln); len(p) != 0 {
		t.Errorf("begründete Ausnahme erlaubt: %v", p)
	}
	if p := PruefeAbdeckung([]string{"internal/config/x.go"}, "x\nDocs-Ausnahme: kurz", regeln); len(p) != 1 {
		t.Errorf("zu kurze Begründung muss abgelehnt werden: %v", p)
	}
	if p := PruefeAbdeckung([]string{"README.md"}, "x", regeln); len(p) != 0 {
		t.Errorf("unbeteiligte Datei: %v", p)
	}
}
