package main

import (
	"os"
	"path/filepath"
	"testing"
)

func verstoesse(t *testing.T, rel, inhalt string) []Treffer {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(inhalt), 0o644); err != nil {
		t.Fatal(err)
	}
	v, _, err := Pruefen(dir, []string{rel}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// Gegenprobe aus Test T16: Eine absichtlich eingefügte feste Adresse im Quellcode MUSS gefunden werden.
func TestGegenprobeFesteAdresseWirdGefunden(t *testing.T) {
	faelle := map[string]string{
		"URL mit IP":            `const u = "http://203.0.113.5/api"`,
		"nackte IPv4":           `addr := "198.51.100.7"`,
		"echte IPv4":            `addr := "8.8.8.8"`,
		"URL mit Domain":        `base := "https://chat.mein-server.de/"`,
		"Domain ohne Schema":    `host = "chat.mein-server.de"`,
		"Domain groß":           `HOST = "CHAT.MEIN-SERVER.DE"`,
		"IPv6":                  `a := "2001:4860:4860::8888"`,
		"Loopback im Code":      `a := "127.0.0.1:8080"`,
		"localhost im Code":     `u := "http://localhost:8080"`,
		"Benutzerangabe in URL": `u := "https://user:pw@evil.example.net.de/"`,
	}
	for name, zeile := range faelle {
		if v := verstoesse(t, "internal/x/x.go", zeile+"\n"); len(v) == 0 {
			t.Errorf("%s: nicht gefunden: %s", name, zeile)
		}
	}
}

func TestErlaubtesWirdNichtGemeldet(t *testing.T) {
	ok := map[string][2]string{
		"Beispieldomain im Test": {"internal/x/x_test.go", `n := "chat.example.org"`},
		"invalid im Code":        {"internal/x/x.go", `n := "server.invalid"`},
		"example.org im Code":    {"internal/x/x.go", `n := "https://chat.example.org"`},
		"Doku-IP in Doku":        {"docs/a.md", `Beispiel: 203.0.113.5`},
		"Loopback im Test":       {"internal/x/x_test.go", `u := "http://127.0.0.1:1"`},
		"Loopback in Doku":       {"docs/a.md", `curl http://localhost:8080/healthz`},
		"Go-Aufruf":              {"internal/x/x.go", `log.Info("x"); d.Name(); cfg.Listen; os.Exit(1)`},
		"Go-Felder":              {"internal/x/x.go", `i.name; i.pro; x.int; s.name`},
		"Dateiname":              {"internal/x/x.go", `// siehe config.go und scan_test.go`},
		"Platzhalter-URL":        {"deploy/Caddyfile", `https://{$SPEAKEASY_HOST}/x`},
		"Versionsnummer":         {"internal/x/x.go", `v := "1.2.3"`},
		"Wort mit Doppelpunkt":   {"internal/x/x.go", `// Regel::ca und a::b`},
		"dev-Konfiguration":      {"deploy/dev/compose.yml", `url: http://localhost:8080`},
	}
	for name, c := range ok {
		if v := verstoesse(t, c[0], c[1]+"\n"); len(v) != 0 {
			t.Errorf("%s: Fehlalarm: %v", name, v)
		}
	}
}

func TestAusnahmeBrauchtBegruendungUndVeraltetWirdGemeldet(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "a.txt")
	_ = os.WriteFile(f, []byte("| x | \n"), 0o644)
	if _, err := LadeAusnahmen(f); err == nil {
		t.Error("Ausnahme ohne Begründung muss abgelehnt werden")
	}
	_ = os.WriteFile(f, []byte("internal/x/x.go | chat.mein-server.de | nur Test\ninternal/y/y.go | nie.mein-server.de | veraltet\n"), 0o644)
	ausn, err := LadeAusnahmen(f)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(dir, "internal/x"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "internal/x/x.go"), []byte(`h := "chat.mein-server.de"`+"\n"), 0o644)
	v, alt, err := Pruefen(dir, []string{"internal/x/x.go"}, ausn)
	if err != nil || len(v) != 0 {
		t.Errorf("Ausnahme sollte wirken: %v %v", v, err)
	}
	if len(alt) != 1 || alt[0].Glob != "internal/y/y.go" {
		t.Errorf("veraltete Ausnahme nicht erkannt: %v", alt)
	}
}

// Go-Importpfade gelten nicht als Betreiberadressen, aber nur genau in Importzeilen und nur für bekannte Modulquellen.
func TestImportpfadeSindKeineAdressen(t *testing.T) {
	ok := []string{
		"\t\"github.com/jackc/pgx/v5\"",
		"\tpgx \"github.com/jackc/pgx/v5\"",
		"import \"golang.org/x/crypto/argon2\"",
		"\t_ \"github.com/jackc/pgx/v5/stdlib\" // Treiber",
	}
	for _, z := range ok {
		if v := verstoesse(t, "internal/x/x.go", z+"\n"); len(v) != 0 {
			t.Errorf("Importzeile darf kein Verstoß sein: %q -> %v", z, v)
		}
	}
	// Gegenproben: dieselbe Form mit echter Betreiberadresse oder außerhalb einer Importzeile bleibt ein Verstoß
	schlecht := []string{
		"\t\"chat.mein-server.de/api\"",
		"\treturn \"github.com/mein-konto/geheim\"",
		"\tcase \"github.com/x/y\":",
		"\tbase := \"github.com/x/y\"",
		"\t\"github.com/x/y\", \"chat.mein-server.de\"",
	}
	for _, z := range schlecht {
		if v := verstoesse(t, "internal/x/x.go", z+"\n"); len(v) == 0 {
			t.Errorf("muss ein Verstoß bleiben: %q", z)
		}
	}
	// Andere Dateitypen bekommen die Importregel nicht
	if v := verstoesse(t, "web/x.ts", "import x from \"github.com/jackc/pgx\"\n"); len(v) == 0 {
		t.Error("die Importregel gilt nur für .go-Dateien")
	}
}

func TestFunktionsaufrufIstKeineDomain(t *testing.T) {
	if v := verstoesse(t, "web/x.ts", "await api.me()\n"); len(v) != 0 {
		t.Errorf("api.me() ist ein Aufruf: %v", v)
	}
	if v := verstoesse(t, "web/x.ts", "const h = \"chat.mein-server.de\"\n"); len(v) == 0 {
		t.Error("echte Domain muss gefunden werden")
	}
	// Ein Aufruf-ähnlicher Name direkt vor einer Klammer darf eine echte Domain nicht verstecken
	if v := verstoesse(t, "web/x.ts", "fetch(\"https://chat.mein-server.de/x\")\n"); len(v) == 0 {
		t.Error("URL im Aufruf muss gefunden werden")
	}
}

func TestEndeZuEndeUndCIDateienDuerfenLoopback(t *testing.T) {
	for _, rel := range []string{"clients/web/e2e/server.ts", ".github/workflows/check.yml"} {
		if v := verstoesse(t, rel, "const a = \"127.0.0.1:5432\"\n"); len(v) != 0 {
			t.Errorf("%s: Loopback erlaubt: %v", rel, v)
		}
		if v := verstoesse(t, rel, "const a = \"chat.mein-server.de\"\n"); len(v) == 0 {
			t.Errorf("%s: echte Domain bleibt verboten", rel)
		}
		if v := verstoesse(t, rel, "const a = \"8.8.8.8\"\n"); len(v) == 0 {
			t.Errorf("%s: echte IP bleibt verboten", rel)
		}
	}
}

// Plan T16/T18: Der gebaute Web-Client wird geprüft. Eine Prüfung, die bei fehlendem Build nichts prüft, wäre blind.
func TestBuildOhneIndexIstEinFehler(t *testing.T) {
	dir := t.TempDir()
	if _, err := BuildDateien(dir, "dist"); err == nil {
		t.Fatal("fehlender Build muss ein Fehler sein")
	}
	_ = os.MkdirAll(filepath.Join(dir, "dist"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "dist", ".gitkeep"), nil, 0o644)
	if _, err := BuildDateien(dir, "dist"); err == nil {
		t.Fatal("Build nur mit Platzhalter muss ein Fehler sein")
	}
}

// Gegenprobe: Eine feste Adresse im Build wird gefunden, auch wenn bekannte Bibliothekskennungen erlaubt sind,
// und die Ausnahme gilt nur für den eingetragenen Wert und nur in den passenden Dateien.
func TestBuildGegenprobeUndBegrenzteAusnahme(t *testing.T) {
	dir := t.TempDir()
	assets := filepath.Join(dir, "dist", "assets")
	_ = os.MkdirAll(assets, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "dist", "index.html"), []byte("<html></html>\n"), 0o644)
	ok := `var n="http://www.w3.org/2000/svg";var m="https://react.dev/errors/"+x;` + "\n"
	_ = os.WriteFile(filepath.Join(assets, "ok.js"), []byte(ok), 0o644)
	liste := filepath.Join(dir, "build.txt")
	_ = os.WriteFile(liste, []byte("dist/assets/*.js | www.w3.org | Kennung\ndist/assets/*.js | react.dev | Fehlertext\n"), 0o644)
	ausn, err := LadeAusnahmen(liste)
	if err != nil {
		t.Fatal(err)
	}
	dateien, err := BuildDateien(dir, "dist")
	if err != nil {
		t.Fatal(err)
	}
	if v, alt, err := Pruefen(dir, dateien, ausn); err != nil || len(v) != 0 || len(alt) != 0 {
		t.Fatalf("bekannte Kennungen sollen erlaubt sein: %v %v %v", v, alt, err)
	}
	// Eine eingeschleuste feste Adresse (IP, Domain, URL) im Build wird gefunden.
	for name, inhalt := range map[string]string{
		"IP":     `fetch("http://203.0.113.9/api")`,
		"Domain": `const s="chat.mein-server.de"`,
		"URL":    `location="https://speakeasy.mein-server.de/x"`,
	} {
		_ = os.WriteFile(filepath.Join(assets, "boese.js"), []byte(inhalt+"\n"), 0o644)
		dateien, _ = BuildDateien(dir, "dist")
		v, _, err := Pruefen(dir, dateien, ausn)
		if err != nil || len(v) == 0 {
			t.Errorf("%s im Build wurde nicht gefunden: %v %v", name, v, err)
		}
	}
	// Eine Ausnahme für react.dev erlaubt keine andere Domain, auch nicht eine, die damit endet oder beginnt.
	_ = os.WriteFile(filepath.Join(assets, "boese.js"), []byte(`a="evilreact.dev";b="react.dev.mein-server.de"`+"\n"), 0o644)
	dateien, _ = BuildDateien(dir, "dist")
	if v, _, _ := Pruefen(dir, dateien, ausn); len(v) == 0 {
		t.Error("ähnlich klingende Domains dürfen von der Ausnahme nicht erfasst werden")
	}
}

// ---- Prüfbericht (pruefer-code), Befunde 11 bis 14 ----

func buildMit(t *testing.T, dateien map[string][]byte) (dir string, liste []string) {
	t.Helper()
	dir = t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "dist", "assets"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "dist", "index.html"), []byte("<html></html>\n"), 0o644)
	for name, inhalt := range dateien {
		p := filepath.Join(dir, "dist", name)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, inhalt, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	liste, err := BuildDateien(dir, "dist")
	if err != nil {
		t.Fatal(err)
	}
	return dir, liste
}

func ausnahmen(t *testing.T, inhalt string) []*Ausnahme {
	t.Helper()
	f := filepath.Join(t.TempDir(), "a.txt")
	_ = os.WriteFile(f, []byte(inhalt), 0o644)
	a, err := LadeAusnahmen(f)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// Befund 11: Eine Zeile über 16 MB ließ den Prüfer früher still aufhören; alles dahinter blieb ungeprüft.
func TestBuildLangeZeileVerdecktNichts(t *testing.T) {
	lang := append(bytesMit('x', 17_000_000), []byte("\nfetch(\"https://boese-firma.com/x\")\n")...)
	dir, liste := buildMit(t, map[string][]byte{"assets/l.js": lang})
	v, _, err := PruefenMit(dir, liste, nil, Optionen{Build: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(v) == 0 {
		t.Fatal("die Adresse hinter einer sehr langen Zeile wurde nicht gefunden")
	}
	// Eine Adresse IN der langen Zeile wird ebenfalls gefunden.
	lang2 := append(bytesMit('x', 17_000_000), []byte(" fetch(\"https://boese-firma.com/y\")\n")...)
	dir2, liste2 := buildMit(t, map[string][]byte{"assets/l.js": lang2})
	if v, _, _ := PruefenMit(dir2, liste2, nil, Optionen{Build: true}); len(v) == 0 {
		t.Fatal("die Adresse in der sehr langen Zeile wurde nicht gefunden")
	}
}

func bytesMit(b byte, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = b
	}
	return out
}

// Befund 12: Im Build gilt eine Ausnahme nur für den genau eingetragenen Wert. Der Fehlalarm `t.online` (ein Name ohne
// Schema) stellt keine URL auf diesen Namen frei.
func TestBuildAusnahmeGiltNurFuerDenEingetragenenWert(t *testing.T) {
	ausn := func() []*Ausnahme {
		return ausnahmen(t, "dist/assets/*.js | t.online | Fehlalarm\ndist/assets/*.js | http://www.w3.org | Kennung\n")
	}
	// erlaubt: genau die eingetragenen Werte
	dir, liste := buildMit(t, map[string][]byte{"assets/ok.js": []byte("var a=t.online;var n=\"http://www.w3.org/2000/svg\"\n")})
	v, alt, _ := PruefenMit(dir, liste, ausn(), Optionen{Build: true})
	for _, x := range v {
		// `www.w3.org` ohne Schema wird zusätzlich gemeldet und ist hier nicht eingetragen: das ist beabsichtigt streng
		if x.Wert != "www.w3.org" {
			t.Errorf("unerwarteter Verstoß: %v", x)
		}
	}
	if len(alt) != 0 {
		t.Errorf("veraltet: %v", alt)
	}
	// nicht erlaubt: eine URL auf den freigestellten Namen
	dir2, liste2 := buildMit(t, map[string][]byte{"assets/b.js": []byte("fetch(\"https://t.online/sammeln\")\n")})
	if v, _, _ := PruefenMit(dir2, liste2, ausn(), Optionen{Build: true}); len(v) == 0 {
		t.Error("eine URL auf t.online darf durch die Ausnahme für den Namen t.online nicht freigestellt sein")
	}
	// Im Quellcode (kein Build) bleibt das bisherige Verhalten: Ein Host-Eintrag erlaubt URLs auf den Host.
	dir3 := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir3, "x.txt"), []byte("see https://hilfe.example.invalid/x und https://chat.mein-server.de/x\n"), 0o644)
	a3 := ausnahmen(t, "x.txt | chat.mein-server.de | Quellcode-Ausnahme\n")
	if v, _, _ := Pruefen(dir3, []string{"x.txt"}, a3); len(v) != 0 {
		t.Errorf("Quellcode: Host-Ausnahme soll URLs auf den Host erlauben: %v", v)
	}
}

// Befund 13: Im Build stellt ein Dateiname mit `.dev.` oder `.test.` nichts frei, und eine Datei, die sich nicht als Text
// lesen lässt, ist ein Verstoß statt still übersprungen.
func TestBuildKategorienUndBinaerdateien(t *testing.T) {
	for _, name := range []string{"assets/app.dev.js", "assets/app.test.js", "assets/app.spec.js", "assets/e2e/x.js", "assets/testdata/x.js"} {
		dir, liste := buildMit(t, map[string][]byte{name: []byte("x=\"http://127.0.0.1:9\"\n")})
		if v, _, _ := PruefenMit(dir, liste, nil, Optionen{Build: true}); len(v) == 0 {
			t.Errorf("%s: Loopback im Build muss gemeldet werden (Dateiname stellt nichts frei)", name)
		}
	}
	dir, liste := buildMit(t, map[string][]byte{"assets/n.js": []byte("a\x00b\nfetch(\"https://boese-firma.com/x\")\n")})
	v, _, _ := PruefenMit(dir, liste, nil, Optionen{Build: true})
	if len(v) == 0 || v[0].Wert != wertBinaer {
		t.Errorf("eine Datei mit NUL-Byte muss gemeldet werden: %v", v)
	}
	// Mit ausdrücklicher Ausnahme (zum Beispiel ein Bild im Build) ist sie erlaubt.
	dir2, liste2 := buildMit(t, map[string][]byte{"assets/logo.png": []byte("\x89PNG\r\n\x1a\n\x00\x00")})
	if v, _, _ := PruefenMit(dir2, liste2, ausnahmen(t, "dist/assets/*.png | "+wertBinaer+" | Bild ohne Text\n"), Optionen{Build: true}); len(v) != 0 {
		t.Errorf("ausdrücklich erlaubte Binärdatei wurde gemeldet: %v", v)
	}
	// Im Quellcode ändert sich nichts: Binärdateien werden weiter nicht geprüft.
	dir3 := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir3, "b.bin"), []byte("a\x00https://boese-firma.com\n"), 0o644)
	if v, _, _ := Pruefen(dir3, []string{"b.bin"}, nil); len(v) != 0 {
		t.Errorf("Quellcode: Binärdatei darf nicht gemeldet werden: %v", v)
	}
}

// Befund 14: Eine Ausnahme gilt nur in den Dateien, die ihr Pfadmuster trifft.
func TestAusnahmeGiltNurImPassendenPfad(t *testing.T) {
	dir, liste := buildMit(t, map[string][]byte{"assets/a.js": []byte("x=\"react.dev\"\n"), "andere/b.js": []byte("x=\"react.dev\"\n")})
	ausn := ausnahmen(t, "dist/assets/*.js | react.dev | nur in assets\n")
	v, _, _ := PruefenMit(dir, liste, ausn, Optionen{Build: true})
	if len(v) != 1 || v[0].Datei != filepath.Join("dist", "andere", "b.js") {
		t.Errorf("nur die Datei außerhalb des Musters darf gemeldet werden: %v", v)
	}
}
