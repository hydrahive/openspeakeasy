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
		"Platzhalter-URL":        {"deploy/Caddyfile", `https://{$SHIPIT_HOST}/x`},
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
