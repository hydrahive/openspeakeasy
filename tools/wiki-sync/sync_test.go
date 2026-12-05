package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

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

func kopf(titel, stand string) string {
	return "---\ntitel: " + titel + "\nzielgruppe: Test\nstand: " + stand + "\ngeprüft: 2026-12-01\nseit: M1\n---\n"
}

func beispiel() map[string]string {
	return map[string]string{
		"docs/manual/README.md":           kopf("Handbuch", "aktuell") + "# Handbuch\n[Betrieb](server/betrieb.md#start)\n[Pflege](../entwicklung/pflege.md)\n[Plan](../plan/plan.md)\n[extern](https://example.org/x)\n[Anker](#oben)\n```\n[im code](nirgends.md)\n```\n",
		"docs/manual/server/betrieb.md":   kopf("Server betreiben", "aktuell") + "# Betrieb\n## Start\n[zurück](../README.md)\n",
		"docs/manual/server/README.md":    kopf("Server", "aktuell") + "# Server\n",
		"docs/manual/_vorlagen/client.md": kopf("Vorlage", "entwurf") + "# V\n",
		"docs/entwicklung/pflege.md":      kopf("Wie gepflegt wird", "aktuell") + "# Pflege\n",
		"docs/adr/0001-x.md":              kopf("ADR 0001: Ä und Ö", "aktuell") + "# A\n",
		"docs/plan/plan.md":               "# Plan\n",
		"docs/manual/clients/web.md":      kopf("Web-Client (Desktopbrowser)", "geplant") + "> **Status: geplant** – x\n",
		"docs/manual/_abdeckung.txt":      "x\n",
		"internal/foo/foo.md":             "# nicht gespiegelt\n",
	}
}

func erzeuge(t *testing.T) (map[string]string, []string) {
	t.Helper()
	root, liste := baue(t, beispiel())
	seiten, err := Laden(root, liste)
	if err != nil {
		t.Fatal(err)
	}
	files, warn, err := Erzeugen(seiten, Optionen{Root: root, RepoURL: "https://example.org/r/", Branch: "main", Commit: "abc1234"})
	if err != nil {
		t.Fatal(err)
	}
	return files, warn
}

func TestNamenUndAuswahl(t *testing.T) {
	files, warn := erzeuge(t)
	if len(warn) != 0 {
		t.Fatalf("keine Warnungen erwartet: %v", warn)
	}
	for _, n := range []string{"Home.md", "Server.md", "Server-betreiben.md", "Clients-Web-Client-Desktopbrowser.md",
		"Entwicklung-Wie-gepflegt-wird.md", "ADR-0001-Ae-und-Oe.md", "_Sidebar.md", "_Footer.md"} {
		if _, ok := files[n]; !ok {
			t.Errorf("Seite %s fehlt; vorhanden: %v", n, keys(files))
		}
	}
	for n := range files {
		if strings.Contains(n, "Vorlage") || strings.Contains(n, "Plan") || strings.Contains(n, "nicht") {
			t.Errorf("Seite %s darf nicht gespiegelt werden", n)
		}
	}
}

func keys(m map[string]string) []string {
	var k []string
	for x := range m {
		k = append(k, x)
	}
	return k
}

func TestLinksUmgeschrieben(t *testing.T) {
	files, _ := erzeuge(t)
	home := files["Home.md"]
	for _, w := range []string{
		"[Betrieb](Server-betreiben#start)",
		"[Pflege](Entwicklung-Wie-gepflegt-wird)",
		"[Plan](https://example.org/r/blob/main/docs/plan/plan.md)",
		"[extern](https://example.org/x)",
		"[Anker](#oben)",
		"[im code](nirgends.md)", // im Codeblock bleibt unverändert
	} {
		if !strings.Contains(home, w) {
			t.Errorf("Home enthält nicht %q:\n%s", w, home)
		}
	}
	if !strings.Contains(files["Server-betreiben.md"], "[zurück](Home)") {
		t.Error("Rückverweis auf die Startseite muss Home heißen")
	}
}

func TestSeitenKopfUndFrontmatter(t *testing.T) {
	files, _ := erzeuge(t)
	s := files["Server-betreiben.md"]
	if !strings.HasPrefix(s, Marker+"docs/manual/server/betrieb.md") {
		t.Error("erste Zeile muss der Marker sein")
	}
	if strings.Contains(s, "zielgruppe:") || strings.Contains(s, "---\ntitel") {
		t.Error("Kopfdaten dürfen nicht im Wiki erscheinen")
	}
	if !strings.Contains(s, "aktuell, geprüft am 2026-12-01") || !strings.Contains(s, "Änderungen bitte dort vornehmen") {
		t.Error("Stand und Hinweis fehlen")
	}
	if !strings.Contains(files["_Footer.md"], "abc1234") {
		t.Error("Fußzeile nennt den Commit nicht")
	}
}

// Jeder Link in Seitenleiste und Seiten auf eine Wiki-Seite muss eine erzeugte Seite treffen.
func TestAlleWikiLinksTreffen(t *testing.T) {
	files, _ := erzeuge(t)
	re := regexp.MustCompile(`\]\(([^)#\s]+)(?:#[^)]*)?\)`)
	for n, inhalt := range files {
		inCode := false
		for _, z := range strings.Split(inhalt, "\n") {
			if strings.HasPrefix(strings.TrimSpace(z), "```") {
				inCode = !inCode
			}
			if inCode {
				continue
			}
			for _, m := range re.FindAllStringSubmatch(z, -1) {
				if strings.Contains(m[1], "://") {
					continue
				}
				if _, ok := files[m[1]+".md"]; !ok {
					t.Errorf("%s: Link auf %q trifft keine erzeugte Seite", n, m[1])
				}
			}
		}
	}
}

func TestDoppelterNameWirdAbgelehnt(t *testing.T) {
	d := map[string]string{
		"docs/manual/README.md": kopf("H", "aktuell"),
		"docs/manual/a.md":      kopf("Gleich", "aktuell"),
		"docs/manual/b.md":      kopf("Gleich", "aktuell"),
	}
	root, liste := baue(t, d)
	if _, err := Laden(root, liste); err == nil || !strings.Contains(err.Error(), "doppelt") {
		t.Fatalf("doppelter Name muss abgelehnt werden: %v", err)
	}
}

func TestKaputterLinkWirdGemeldet(t *testing.T) {
	d := map[string]string{
		"docs/manual/README.md": kopf("H", "aktuell") + "[x](gibts-nicht.md)\n",
	}
	root, liste := baue(t, d)
	seiten, _ := Laden(root, liste)
	_, warn, _ := Erzeugen(seiten, Optionen{Root: root, RepoURL: "https://example.org/r", Branch: "main"})
	if len(warn) != 1 {
		t.Fatalf("eine Warnung erwartet: %v", warn)
	}
}

func TestSchreibenSchuetztFremdeUndRaeumtAuf(t *testing.T) {
	wiki := t.TempDir()
	_ = os.WriteFile(filepath.Join(wiki, "Home.md"), []byte("Welcome!\n"), 0o644)
	_ = os.WriteFile(filepath.Join(wiki, "Notizen.md"), []byte("freie Notiz\n"), 0o644)
	_ = os.WriteFile(filepath.Join(wiki, "Alt.md"), []byte(Marker+"docs/manual/alt.md -->\nalt\n"), 0o644)
	files := map[string]string{"Home.md": Marker + "docs/manual/README.md -->\nneu\n", "Neu.md": Marker + "docs/manual/neu.md -->\nneu\n"}

	if _, _, err := Schreiben(wiki, files, false); err == nil || !strings.Contains(err.Error(), "nicht überschrieben") {
		t.Fatalf("fremde Home.md darf nicht ohne Erlaubnis überschrieben werden: %v", err)
	}
	g, del, err := Schreiben(wiki, files, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(g) != 2 || len(del) != 1 || del[0] != "Alt.md" {
		t.Errorf("geschrieben=%v gelöscht=%v", g, del)
	}
	if b, _ := os.ReadFile(filepath.Join(wiki, "Notizen.md")); string(b) != "freie Notiz\n" {
		t.Error("freie Notiz darf nie angefasst werden")
	}
	g, del, err = Schreiben(wiki, files, false)
	if err != nil || len(g) != 0 || len(del) != 0 {
		t.Errorf("zweiter Lauf muss nichts ändern: %v %v %v", g, del, err)
	}
}
