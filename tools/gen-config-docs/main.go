// Befehl gen-config-docs erzeugt aus dem Code alle Handbuchteile, die der Code bestimmt:
//
//	docs/manual/server/konfigurationsreferenz.md   (aus internal/config/register.go)
//	docs/manual/server/schnittstellen.md           (aus internal/httpapi)
//	deploy/.env.example                            (aus internal/config/register.go)
//
// Aufruf: `make docs` schreibt die Dateien, `make docs-verify` prüft nur, ob sie aktuell sind.
// Veraltete erzeugte Dateien lassen die Prüfung scheitern, damit Handbuch und Software nie auseinanderlaufen.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"openspeakeasy/internal/config"
	"openspeakeasy/internal/httpapi"
)

const kopf = `<!-- ERZEUGT von tools/gen-config-docs. NICHT von Hand ändern: Änderungen gehen verloren und fallen in der Prüfung auf. -->
`

func main() {
	root := flag.String("root", ".", "Wurzel des Repositories")
	verify := flag.Bool("verify", false, "nur prüfen, ob die erzeugten Dateien aktuell sind")
	flag.Parse()

	files := map[string]string{
		"docs/manual/server/konfigurationsreferenz.md": konfigDoc(),
		"docs/manual/server/schnittstellen.md":         apiDoc(),
		"deploy/.env.example":                          envExample(),
	}
	veraltet := 0
	for rel, inhalt := range files {
		p := filepath.Join(*root, rel)
		alt, _ := os.ReadFile(p)
		if bytes.Equal(alt, []byte(inhalt)) {
			continue
		}
		if *verify {
			fmt.Printf("veraltet: %s (bitte `make docs` ausführen und das Ergebnis committen)\n", rel)
			veraltet++
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		if err := os.WriteFile(p, []byte(inhalt), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		fmt.Println("geschrieben:", rel)
	}
	if veraltet > 0 {
		os.Exit(1)
	}
	if *verify {
		fmt.Printf("gen-config-docs: %d erzeugte Dateien aktuell\n", len(files))
	}
}

func konfigDoc() string {
	var b strings.Builder
	b.WriteString("---\ntitel: Konfigurationsreferenz\nzielgruppe: Server-Betreiber\nstand: erzeugt\nseit: M1\n---\n\n")
	b.WriteString(kopf)
	b.WriteString("\n# Konfigurationsreferenz\n\n")
	b.WriteString("Der Server liest seine Einstellungen aus **Umgebungsvariablen** und optional aus einer **Konfigurationsdatei** ")
	b.WriteString("(`SPEAKEASY_CONFIG_FILE=/pfad/zur/datei`, Zeilen der Form `NAME=Wert`). Umgebungsvariablen haben Vorrang.\n\n")
	b.WriteString("Es gibt **keine eingebauten Adressen**: Pflichtwerte haben keinen Standard. Fehlt einer, startet der Server nicht und nennt den Namen. ")
	b.WriteString("Unbekannte Einstellungen mit dem Präfix `SPEAKEASY_` werden als Tippfehler gemeldet.\n\n")
	b.WriteString("Konfiguration prüfen, ohne zu starten: `speakeasyd -check-config`.\n\n")
	b.WriteString("| Einstellung | Pflicht | Standard | Seit |\n|---|---|---|---|\n")
	for _, f := range config.Fields {
		pf := "nein"
		if f.Required {
			pf = "**ja**"
		}
		def := "–"
		if f.Default != "" {
			def = "`" + f.Default + "`"
		}
		fmt.Fprintf(&b, "| [`%s`](#%s) | %s | %s | %s |\n", f.Env, strings.ToLower(f.Env), pf, def, f.Since)
	}
	for _, f := range config.Fields {
		fmt.Fprintf(&b, "\n## %s\n\n", strings.ToLower(f.Env))
		fmt.Fprintf(&b, "**`%s`** – %s\n\n", f.Env, f.Summary)
		fmt.Fprintf(&b, "%s\n\n", f.Details)
		if f.Required {
			b.WriteString("- Pflichtwert, kein Standard.\n")
		} else {
			fmt.Fprintf(&b, "- Standard: `%s`\n", f.Default)
		}
		fmt.Fprintf(&b, "- Beispiel: `%s=%s`\n- Eingeführt in: %s\n", f.Env, f.Example, f.Since)
		if f.Secret {
			b.WriteString("- Geheimnis: wird nie ausgegeben oder protokolliert.\n")
		}
	}
	return b.String()
}

func apiDoc() string {
	var b strings.Builder
	b.WriteString("---\ntitel: Schnittstellen des Servers\nzielgruppe: Entwickler, Betreiber\nstand: erzeugt\nseit: M1\n---\n\n")
	b.WriteString(kopf)
	b.WriteString("\n# Schnittstellen des Servers\n\nAlle Antworten sind JSON und werden nicht zwischengespeichert. Diese Liste entsteht aus dem Code (`internal/httpapi`); ")
	b.WriteString("sie enthält genau die Endpunkte, die der Server tatsächlich anbietet.\n\n")
	b.WriteString("| Methode | Pfad | Anmeldung | Seit | Beschreibung |\n|---|---|---|---|---|\n")
	for _, d := range httpapi.Docs() {
		fmt.Fprintf(&b, "| %s | `%s` | %s | %s | %s |\n", d.Method, d.Path, d.Auth, d.Since, d.Summary)
	}
	return b.String()
}

func envExample() string {
	var b strings.Builder
	b.WriteString("# ERZEUGT von tools/gen-config-docs aus internal/config/register.go: nicht von Hand ändern.\n")
	b.WriteString("# Kopiere diese Datei nach `.env` und trage DEINE Werte ein. Die Beispielwerte sind reservierte Platzhalter.\n")
	b.WriteString("# Die Datei `.env` gehört nicht in Git (steht in .gitignore). Erklärung: docs/manual/server/konfigurationsreferenz.md\n")
	for _, f := range config.Fields {
		b.WriteString("\n# " + f.Summary + "\n")
		if f.Required {
			b.WriteString("# PFLICHT, kein Standardwert.\n")
			fmt.Fprintf(&b, "%s=%s\n", f.Env, f.Example)
		} else {
			fmt.Fprintf(&b, "# Standard: %s\n#%s=%s\n", f.Default, f.Env, f.Example)
		}
	}
	return b.String()
}
