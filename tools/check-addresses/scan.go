package main

import (
	"bufio"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Kategorie bestimmt, was in einer Datei erlaubt ist.
type kategorie int

const (
	code   kategorie = iota // Anwendungscode, Betriebsdateien, Client-Quellen: strengste Regeln
	test                    // Tests: reservierte Beispielwerte und Loopback erlaubt
	docs                    // Dokumentation: reservierte Beispielwerte erlaubt
	devcfg                  // Entwicklungskonfiguration: wie Tests
)

func kategorieVon(rel string) kategorie {
	p := filepath.ToSlash(rel)
	base := filepath.Base(p)
	switch {
	case strings.HasPrefix(p, "docs/"), strings.HasSuffix(p, ".md"), p == "LICENSE", strings.HasPrefix(p, "LICENSES/"):
		return docs
	case strings.HasSuffix(p, "_test.go"), strings.Contains(p, "/testdata/"), strings.HasPrefix(p, "testdata/"),
		strings.Contains(p, "/tests/"), strings.Contains(p, "/e2e/"), strings.Contains(base, ".test."), strings.Contains(base, ".spec."),
		strings.HasPrefix(p, ".github/workflows/"):
		// Ende-zu-Ende-Tests und CI-Abläufe sind Testumgebung: reservierte Namen und Loopback sind dort erlaubt,
		// echte Adressen weiterhin nicht.
		return test
	case strings.HasPrefix(p, "deploy/dev/"), strings.Contains(base, ".dev."):
		return devcfg
	}
	return code
}

// Treffer ist ein gefundener Verstoß.
type Treffer struct {
	Datei string
	Zeile int
	Wert  string
	Grund string
}

func (t Treffer) String() string {
	return fmt.Sprintf("%s:%d: %q: %s", t.Datei, t.Zeile, t.Wert, t.Grund)
}

var (
	urlRE    = regexp.MustCompile("(?i)\\b[a-z][a-z0-9+.-]*://([^/\\s\"'<>)\\]\\\\|,;`]+)")
	ipv4RE   = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	v6candRE = regexp.MustCompile(`[0-9A-Fa-f:.]{3,}`)
	// Die Endung muss komplett klein oder komplett groß sein: So sind Go-Aufrufe wie log.Info oder
	// d.Name keine Domains, echte Namen (chat.example.org, CHAT.EXAMPLE.ORG) aber schon.
	domainRE = regexp.MustCompile(`\b(?:[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?\.)+(?:(?:` + tlds + `)|(?:` + strings.ToUpper(tlds) + `))\b`)
)

// tlds: häufige öffentliche Endungen. Bewusst eine Liste statt „alles mit Punkt“,
// damit Dateinamen und Bezeichner (config.go, internal.Version) keine Fehlalarme sind.
const tlds = `com|org|net|edu|gov|info|biz|io|dev|app|cloud|chat|online|site|xyz|tech|ai|co|me|tv|eu|de|at|ch|nl|fr|es|it|uk|us|ca|ru|cn|jp|se|no|dk|fi|cz|be|pt|ie|gg`

// reservierte Namensräume (RFC 2606 / RFC 6761): können nie echten Betreibern gehören.
func reservierterName(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	for _, d := range []string{"example.org", "example.com", "example.net"} {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	for _, t := range []string{"example", "invalid", "test"} {
		if h == t || strings.HasSuffix(h, "."+t) {
			return true
		}
	}
	return false
}

func istLoopbackName(h string) bool {
	return strings.EqualFold(h, "localhost") || strings.HasSuffix(strings.ToLower(h), ".localhost")
}

var docV4 = []netip.Prefix{
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
}
var docV6 = netip.MustParsePrefix("2001:db8::/32")

// ipErlaubt entscheidet über ein IP-Literal je nach Dateikategorie.
func ipErlaubt(a netip.Addr, k kategorie) (bool, string) {
	if k == code {
		return false, "IP-Adresse im Anwendungscode (Adressen gehören in die Konfiguration, siehe docs/entwicklung/adressregel.md)"
	}
	if a.IsLoopback() || a.IsUnspecified() {
		if k != code {
			return true, ""
		}
		return false, "Loopback nur in Tests, Dokumentation und Entwicklungskonfiguration erlaubt"
	}
	for _, p := range docV4 {
		if p.Contains(a) {
			return true, ""
		}
	}
	if docV6.Contains(a) {
		return true, ""
	}
	return false, "IP-Adresse außerhalb der Dokumentationsbereiche (192.0.2.0/24, 198.51.100.0/24, 203.0.113.0/24, 2001:db8::/32)"
}

func platzhalter(h string) bool {
	return strings.ContainsAny(h, "$<>{}%*") || h == ""
}

// scanZeile liefert alle Verstöße einer Zeile.
func scanZeile(rel string, n int, line string, k kategorie) []Treffer {
	var out []Treffer
	// Go-Importpfade (github.com/…, golang.org/x/…) sind Modulnamen, keine Betreiberadressen.
	if strings.HasSuffix(rel, ".go") && istImportZeile(line) {
		return nil
	}
	gesehen := map[string]bool{}
	add := func(wert, grund string) {
		if !gesehen[wert] {
			gesehen[wert] = true
			out = append(out, Treffer{rel, n, wert, grund})
		}
	}
	// 1. URLs mit Host
	for _, m := range urlRE.FindAllStringSubmatch(line, -1) {
		host := m[1]
		if i := strings.LastIndex(host, "@"); i >= 0 {
			host = host[i+1:]
		}
		host = strings.Trim(host, "[]")
		if i := strings.LastIndex(host, ":"); i >= 0 && !strings.Contains(host[:i], ":") {
			host = host[:i]
		}
		if platzhalter(host) {
			continue
		}
		if a, err := netip.ParseAddr(host); err == nil {
			if ok, g := ipErlaubt(a, k); !ok {
				add(m[0], g)
			}
			continue
		}
		if istLoopbackName(host) {
			if k == code {
				add(m[0], "localhost nur in Tests, Dokumentation und Entwicklungskonfiguration erlaubt")
			}
			continue
		}
		if !reservierterName(host) {
			add(m[0], "URL mit festem Host (nur reservierte Namen wie example.org oder *.invalid erlaubt)")
		}
	}
	// 2. IPv4-Literale
	for _, s := range ipv4RE.FindAllString(line, -1) {
		if a, err := netip.ParseAddr(s); err == nil {
			if ok, g := ipErlaubt(a, k); !ok {
				add(s, g)
			}
		}
	}
	// 3. IPv6-Literale (nur eindeutige Formen: mindestens drei Doppelpunkte, oder „::“ mit Zeichen
	// auf beiden Seiten, oder ::1; sonst wären Wörter wie „::ca“ Fehlalarme)
	for _, s := range v6candRE.FindAllString(line, -1) {
		c := strings.Trim(s, ".")
		if strings.Count(c, ":") < 2 {
			continue
		}
		a, err := netip.ParseAddr(c)
		if err != nil || !a.Is6() {
			continue
		}
		i := strings.Index(c, "::")
		// Grenze: Sehr kurze Formen wie a::b gelten nicht als Adresse (Fehlalarm-Schutz).
		eindeutig := strings.Count(c, ":") >= 3 || c == "::1" || (i >= 4 && i+2 < len(c))
		if !eindeutig {
			continue
		}
		if ok, g := ipErlaubt(a, k); !ok {
			add(c, g)
		}
	}
	// 4. Domainnamen ohne URL-Schema
	for _, loc := range domainRE.FindAllStringIndex(line, -1) {
		s := line[loc[0]:loc[1]]
		// Funktions- und Methodenaufruf (api.me(), obj.io(…)): keine Domain
		if loc[1] < len(line) && line[loc[1]] == '(' {
			continue
		}
		if reservierterName(s) {
			continue
		}
		if istLoopbackName(s) {
			continue
		}
		if _, err := netip.ParseAddr(s); err == nil {
			continue
		}
		add(s, "Domainname (nur reservierte Namen wie example.org oder *.invalid erlaubt)")
	}
	return out
}

// Ausnahme ist ein einzeln begründeter Eintrag der Ausnahmeliste.
type Ausnahme struct {
	Glob    string
	Wert    string // "*" = alles in den passenden Dateien
	Grund   string
	benutzt bool
	zeile   int
}

func (a *Ausnahme) passt(rel, wert string, exakt bool) bool {
	ok, _ := filepath.Match(a.Glob, filepath.ToSlash(rel))
	if !ok && strings.HasSuffix(a.Glob, "/**") {
		ok = strings.HasPrefix(filepath.ToSlash(rel), strings.TrimSuffix(a.Glob, "**"))
	}
	if !ok {
		return false
	}
	if exakt {
		// Im Build gilt eine Ausnahme nur für genau den eingetragenen Wert. Ein Fehlalarm (eine
		// Eigenschaft im minimierten Code, die wie eine Domain aussieht) darf nie eine URL auf diesen Namen freistellen (Prüfbericht Befund 12).
		// Für „alles in diesen Dateien" bleibt der Wert `*`.
		return a.Wert == "*" || strings.EqualFold(a.Wert, wert)
	}
	return a.Wert == "*" || strings.EqualFold(a.Wert, wert) || strings.HasPrefix(strings.ToLower(wert), strings.ToLower(a.Wert)+"/") ||
		strings.EqualFold(strings.TrimRight(urlHost(wert), "/"), a.Wert)
}

func urlHost(w string) string {
	if m := urlRE.FindStringSubmatch(w); m != nil {
		return m[1]
	}
	return w
}

// LadeAusnahmen liest Zeilen `Pfadmuster | Wert | Begründung`. Eine Begründung ist Pflicht.
func LadeAusnahmen(path string) ([]*Ausnahme, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []*Ausnahme
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		l := strings.TrimSpace(sc.Text())
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		p := strings.SplitN(l, "|", 3)
		if len(p) != 3 || strings.TrimSpace(p[0]) == "" || strings.TrimSpace(p[1]) == "" || strings.TrimSpace(p[2]) == "" {
			return nil, fmt.Errorf("%s:%d: erwartet `Pfadmuster | Wert | Begründung` (Begründung ist Pflicht)", path, n)
		}
		out = append(out, &Ausnahme{Glob: strings.TrimSpace(p[0]), Wert: strings.TrimSpace(p[1]), Grund: strings.TrimSpace(p[2]), zeile: n})
	}
	return out, sc.Err()
}

// Pruefen durchsucht die Dateien (relative Pfade zu root) und liefert Verstöße sowie
// Ausnahmen, die nichts mehr bewirken (veraltet).
func Pruefen(root string, dateien []string, ausn []*Ausnahme) (verstoesse []Treffer, veraltet []*Ausnahme, err error) {
	return PruefenMit(root, dateien, ausn, Optionen{})
}

// Optionen steuert die strengere Prüfung des gebauten Web-Clients.
type Optionen struct {
	// Build: Alles gilt als Anwendungscode (auch ein Dateiname mit `.dev.` oder `.test.` stellt nichts frei), Ausnahmen
	// gelten nur für den genau eingetragenen Wert, und eine Datei, die sich nicht als Text lesen lässt (NUL-Byte,
	// Bilder, Archive), ist ein Verstoß mit dem Wert `<binär>`, statt still übersprungen zu werden.
	Build bool
}

const wertBinaer = "<binär>"

func PruefenMit(root string, dateien []string, ausn []*Ausnahme, opt Optionen) (verstoesse []Treffer, veraltet []*Ausnahme, err error) {
	erlaubt := func(rel string, t Treffer) bool {
		ok := false
		for _, a := range ausn {
			if a.passt(rel, t.Wert, opt.Build) {
				a.benutzt = true
				ok = true
			}
		}
		return ok
	}
	for _, rel := range dateien {
		raw, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			return nil, nil, err
		}
		if istBinaer(raw) {
			if opt.Build {
				t := Treffer{rel, 0, wertBinaer, "Datei lässt sich nicht als Text prüfen (Binärdatei oder NUL-Byte); nur mit eigener Ausnahme `" + wertBinaer + "` erlaubt"}
				if !erlaubt(rel, t) {
					verstoesse = append(verstoesse, t)
				}
			}
			continue
		}
		k := kategorieVon(rel)
		if opt.Build {
			k = code
		}
		// Ohne Zeilenlänge-Grenze: Ein Scanner mit Puffer würde bei einer zu langen Zeile still aufhören und den Rest der
		// Datei ungeprüft lassen (Prüfbericht Befund 11). Gebündelte Skripte haben oft sehr lange Zeilen.
		rd := bufio.NewReader(strings.NewReader(string(raw)))
		for n := 1; ; n++ {
			zeile, rerr := rd.ReadString('\n')
			if rerr != nil && rerr != io.EOF {
				return nil, nil, fmt.Errorf("%s: Lesefehler: %w", rel, rerr)
			}
			if zeile != "" {
				zeile = strings.TrimRight(zeile, "\r\n")
				for _, t := range scanZeile(rel, n, zeile, k) {
					if !erlaubt(rel, t) {
						verstoesse = append(verstoesse, t)
					}
				}
			}
			if rerr == io.EOF {
				break
			}
		}
	}
	for _, a := range ausn {
		if !a.benutzt {
			veraltet = append(veraltet, a)
		}
	}
	sort.Slice(verstoesse, func(i, j int) bool {
		if verstoesse[i].Datei != verstoesse[j].Datei {
			return verstoesse[i].Datei < verstoesse[j].Datei
		}
		return verstoesse[i].Zeile < verstoesse[j].Zeile
	})
	return verstoesse, veraltet, nil
}

func istBinaer(b []byte) bool {
	n := len(b)
	if n > 8000 {
		n = 8000
	}
	for _, c := range b[:n] {
		if c == 0 {
			return true
		}
	}
	return false
}

// importRE erkennt eine Importzeile in Go: optional `import`, optionaler Alias, genau ein Literal.
// Nur Modulquellen aus der Liste importQuellen gelten als Import; jede andere Domain bleibt ein Verstoß,
// auch in Importzeilen. Schlüsselwörter (return, case …) zählen nie als Alias.
var importRE = regexp.MustCompile(`^\s*(?:import\s+)?(?:([A-Za-z_.][A-Za-z0-9_]*)\s+)?"([A-Za-z0-9._~-]+)/[A-Za-z0-9._~/-]+"\s*(?://.*)?$`)

var importQuellen = map[string]bool{"github.com": true, "golang.org": true, "google.golang.org": true, "gopkg.in": true}

func istImportZeile(line string) bool {
	m := importRE.FindStringSubmatch(line)
	if m == nil || !importQuellen[m[2]] {
		return false
	}
	switch m[1] {
	case "return", "case", "const", "var", "default", "go", "defer":
		return false
	}
	return true
}
