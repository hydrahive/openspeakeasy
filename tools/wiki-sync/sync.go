package main

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Marker steht in der ersten Zeile jeder erzeugten Wiki-Seite. Nur Dateien mit Marker
// werden überschrieben oder gelöscht; freie Notizen im Wiki bleiben unberührt.
const Marker = "<!-- wiki-sync: erzeugt aus "

// Quellbereiche, die ins Wiki gespiegelt werden. Der Entwicklungsplan ist bewusst nicht dabei
// (zu groß); er wird aus den Seiten heraus ins Repository verlinkt.
var quellen = []struct {
	Dir     string
	Prefix  string // Abschnittsname im Seitennamen
	Sektion string // Überschrift in der Seitenleiste
}{
	{"docs/manual", "", ""},
	{"docs/entwicklung", "Entwicklung", "Für Mitwirkende"},
	{"docs/adr", "", "Entscheidungen"},
}

// Seite ist eine zu erzeugende Wiki-Seite.
type Seite struct {
	Quelle  string // Pfad im Repository, mit /
	Name    string // Wiki-Seitenname (ohne .md)
	Titel   string
	Sektion string // Seitenleiste
	Kopf    map[string]string
	Text    string
}

var (
	linkRE  = regexp.MustCompile(`\[([^\]]*)\]\(([^)\s]+)(\s+"[^"]*")?\)`)
	umlaute = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "Ä", "Ae", "Ö", "Oe", "Ü", "Ue", "ß", "ss")
	nichtOK = regexp.MustCompile(`[^A-Za-z0-9]+`)
)

// seitenname bildet aus Abschnitt und Titel einen stabilen, URL-sicheren Namen.
func seitenname(prefix, titel string) string {
	t := umlaute.Replace(titel)
	parts := nichtOK.Split(t, -1)
	var keep []string
	for _, p := range parts {
		if p != "" {
			keep = append(keep, p)
		}
	}
	n := strings.Join(keep, "-")
	// Beginnt der Titel schon mit dem Abschnittsnamen („Server betreiben“ im Abschnitt Server),
	// wird er nicht doppelt vorangestellt.
	if prefix != "" && !strings.HasPrefix(strings.ToLower(n), strings.ToLower(umlaute.Replace(prefix))+"-") {
		n = prefix + "-" + n
	}
	return n
}

func parseKopf(raw string) (map[string]string, string, error) {
	kopf := map[string]string{}
	lines := strings.Split(raw, "\n")
	i := 0
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		i = 1
		for ; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "---" {
				i++
				break
			}
			k, v, ok := strings.Cut(lines[i], ":")
			if !ok {
				return nil, "", fmt.Errorf("Kopfzeile %d: erwartet `schlüssel: wert`", i+1)
			}
			kopf[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return kopf, strings.TrimLeft(strings.Join(lines[i:], "\n"), "\n"), nil
}

// Laden liest alle zu spiegelnden Seiten. dateien sind Markdown-Dateien relativ zu root.
func Laden(root string, dateien []string) ([]*Seite, error) {
	var out []*Seite
	namen := map[string]string{}
	for _, rel := range dateien {
		rel = filepath.ToSlash(rel)
		if !strings.HasSuffix(rel, ".md") || strings.Contains(rel, "/_vorlagen/") {
			continue
		}
		var q *struct {
			Dir     string
			Prefix  string
			Sektion string
		}
		for i := range quellen {
			if strings.HasPrefix(rel, quellen[i].Dir+"/") {
				q = &quellen[i]
			}
		}
		if q == nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			return nil, err
		}
		kopf, text, err := parseKopf(string(b))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", rel, err)
		}
		titel := kopf["titel"]
		if titel == "" {
			return nil, fmt.Errorf("%s: Kopffeld `titel` fehlt (docs-check hätte das melden müssen)", rel)
		}
		s := &Seite{Quelle: rel, Titel: titel, Kopf: kopf, Text: text}
		switch {
		case rel == "docs/manual/README.md":
			s.Name, s.Sektion = "Home", "Handbuch"
		case q.Dir == "docs/manual":
			teile := strings.Split(strings.TrimPrefix(rel, "docs/manual/"), "/")
			sek := "Handbuch"
			prefix := ""
			if len(teile) > 1 {
				prefix = strings.ToUpper(teile[0][:1]) + teile[0][1:]
				sek = prefix
			}
			if path.Base(rel) == "README.md" {
				// Übersichtsseite eines Ordners: heißt wie der Ordner
				s.Name = seitenname("", prefix)
			} else {
				s.Name = seitenname(prefix, titel)
			}
			s.Sektion = sek
		default:
			s.Name = seitenname(q.Prefix, titel)
			s.Sektion = q.Sektion
			if path.Base(rel) == "README.md" {
				s.Name = seitenname("", q.Sektion)
			}
		}
		if s.Name == "" || strings.HasPrefix(s.Name, "_") {
			return nil, fmt.Errorf("%s: kein gültiger Seitenname aus Titel %q", rel, titel)
		}
		if alt, ok := namen[strings.ToLower(s.Name)]; ok {
			return nil, fmt.Errorf("Seitenname %q doppelt: %s und %s (Titel ändern)", s.Name, alt, rel)
		}
		namen[strings.ToLower(s.Name)] = rel
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Quelle < out[j].Quelle })
	return out, nil
}

// Optionen steuern die Erzeugung.
type Optionen struct {
	Root    string
	RepoURL string // Adresse des Repositories (kommt aus der Umgebung, nie aus dem Code)
	Branch  string
	Commit  string
}

// Umschreiben setzt Links so um, dass sie im Wiki funktionieren: Links auf andere gespiegelte
// Seiten zeigen auf den Wiki-Seitennamen, Links auf andere Repositorydateien auf deren Ansicht im Repository.
func Umschreiben(s *Seite, byQuelle map[string]*Seite, o Optionen) (string, []string) {
	var warn []string
	var out []string
	inCode := false
	for _, zeile := range strings.Split(s.Text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(zeile), "```") {
			inCode = !inCode
			out = append(out, zeile)
			continue
		}
		if inCode {
			out = append(out, zeile)
			continue
		}
		zeile = linkRE.ReplaceAllStringFunc(zeile, func(m string) string {
			p := linkRE.FindStringSubmatch(m)
			text, ziel, titel := p[1], p[2], p[3]
			if strings.Contains(ziel, "://") || strings.HasPrefix(ziel, "mailto:") || strings.HasPrefix(ziel, "#") {
				return m
			}
			datei, frag, _ := strings.Cut(ziel, "#")
			aufgeloest := path.Clean(path.Join(path.Dir(s.Quelle), datei))
			if t, ok := byQuelle[aufgeloest]; ok {
				l := t.Name
				if frag != "" {
					l += "#" + frag
				}
				return "[" + text + "](" + l + titel + ")"
			}
			if _, err := os.Stat(filepath.Join(o.Root, aufgeloest)); err != nil {
				warn = append(warn, fmt.Sprintf("%s: Link %q zeigt auf nichts (%s)", s.Quelle, ziel, aufgeloest))
				return m
			}
			if o.RepoURL == "" {
				warn = append(warn, fmt.Sprintf("%s: Link %q braucht -repo-url", s.Quelle, ziel))
				return m
			}
			l := strings.TrimRight(o.RepoURL, "/") + "/blob/" + o.Branch + "/" + aufgeloest
			if frag != "" {
				l += "#" + frag
			}
			return "[" + text + "](" + l + titel + ")"
		})
		out = append(out, zeile)
	}
	return strings.Join(out, "\n"), warn
}

func standText(s *Seite) string {
	st := s.Kopf["stand"]
	switch st {
	case "aktuell":
		if g := s.Kopf["geprüft"]; g != "" {
			return "aktuell, geprüft am " + g
		}
		return "aktuell"
	case "erzeugt":
		return "erzeugt aus dem Code"
	case "":
		return "unbekannt"
	}
	return st
}

// Erzeugen liefert alle Wiki-Dateien (Dateiname → Inhalt) und Warnungen.
func Erzeugen(seiten []*Seite, o Optionen) (map[string]string, []string, error) {
	byQuelle := map[string]*Seite{}
	for _, s := range seiten {
		byQuelle[s.Quelle] = s
	}
	files := map[string]string{}
	var warn []string
	for _, s := range seiten {
		text, w := Umschreiben(s, byQuelle, o)
		warn = append(warn, w...)
		var b strings.Builder
		b.WriteString(Marker + s.Quelle + " (nicht von Hand ändern) -->\n")
		b.WriteString("> Diese Seite wird automatisch aus `" + s.Quelle + "` im Repository erzeugt (Stand: " + standText(s) + "). ")
		b.WriteString("Änderungen bitte dort vornehmen; Änderungen im Wiki werden beim nächsten Lauf überschrieben.\n\n")
		b.WriteString(text)
		if !strings.HasSuffix(text, "\n") {
			b.WriteString("\n")
		}
		files[s.Name+".md"] = b.String()
	}
	files["_Sidebar.md"] = sidebar(seiten)
	files["_Footer.md"] = footer(o)
	return files, warn, nil
}

func sidebar(seiten []*Seite) string {
	order := []string{"Handbuch", "Server", "Clients", "Konzepte", "Anleitungen", "Für Mitwirkende", "Entscheidungen"}
	by := map[string][]*Seite{}
	for _, s := range seiten {
		by[s.Sektion] = append(by[s.Sektion], s)
	}
	var b strings.Builder
	b.WriteString("<!-- wiki-sync: erzeugt (nicht von Hand ändern) -->\n")
	var rest []string
	for k := range by {
		known := false
		for _, o := range order {
			if o == k {
				known = true
			}
		}
		if !known {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	for _, sek := range append(order, rest...) {
		ps := by[sek]
		if len(ps) == 0 {
			continue
		}
		sort.Slice(ps, func(i, j int) bool {
			// Übersichtsseiten (Home, README eines Ordners) zuerst
			ri, rj := path.Base(ps[i].Quelle) == "README.md", path.Base(ps[j].Quelle) == "README.md"
			if ri != rj {
				return ri
			}
			return ps[i].Name < ps[j].Name
		})
		b.WriteString("\n**" + sek + "**\n\n")
		for _, p := range ps {
			label := p.Titel
			if p.Name == "Home" {
				label = "Startseite"
			}
			b.WriteString("- [" + label + "](" + p.Name + ")\n")
		}
	}
	return b.String()
}

func footer(o Optionen) string {
	t := "<!-- wiki-sync: erzeugt (nicht von Hand ändern) -->\nAutomatisch aus dem Repository erzeugt"
	if o.Commit != "" {
		t += " (Stand: Commit `" + o.Commit + "`)"
	}
	return t + ". Änderungen bitte im Repository vornehmen.\n"
}

// Schreiben legt die Dateien im Wiki-Verzeichnis an, ändert nur geänderte Dateien und löscht
// veraltete erzeugte Seiten. Fremde Dateien (ohne Marker) werden nie überschrieben oder gelöscht,
// außer bei ueberschreibeFremde. Rückgabe: geschrieben, gelöscht.
func Schreiben(dir string, files map[string]string, ueberschreibeFremde bool) (geschrieben, geloescht []string, err error) {
	// Erst alles prüfen, dann schreiben: Ein Abbruch wegen einer fremden Datei darf nichts verändert haben. Die
	// Namen werden sortiert, damit Reihenfolge und Fehlermeldung nicht vom Zufall der Map abhängen.
	namen := make([]string, 0, len(files))
	for name := range files {
		namen = append(namen, name)
	}
	sort.Strings(namen)
	var zuSchreiben []string
	for _, name := range namen {
		alt, e := os.ReadFile(filepath.Join(dir, name))
		if e == nil {
			if string(alt) == files[name] {
				continue
			}
			if !strings.Contains(strings.SplitN(string(alt), "\n", 2)[0], "wiki-sync:") && !ueberschreibeFremde {
				return nil, nil, fmt.Errorf("%s existiert im Wiki und wurde nicht von wiki-sync erzeugt: wird nicht überschrieben (mit -overwrite-foreign erzwingen, falls gewollt)", name)
			}
		} else if !os.IsNotExist(e) {
			return nil, nil, e
		}
		zuSchreiben = append(zuSchreiben, name)
	}
	for _, name := range zuSchreiben {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(files[name]), 0o644); err != nil {
			return nil, nil, err
		}
		geschrieben = append(geschrieben, name)
	}
	eintraege, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range eintraege {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		if _, ok := files[e.Name()]; ok {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, nil, err
		}
		if strings.Contains(strings.SplitN(string(b), "\n", 2)[0], "wiki-sync:") {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				return nil, nil, err
			}
			geloescht = append(geloescht, e.Name())
		}
	}
	sort.Strings(geschrieben)
	sort.Strings(geloescht)
	return geschrieben, geloescht, nil
}
