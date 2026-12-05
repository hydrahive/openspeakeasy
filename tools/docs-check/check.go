package main

import (
	"bufio"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Erlaubte Werte des Kopffelds `stand`.
//
//	erzeugt  - Seite entsteht aus dem Code (tools/gen-config-docs), nie von Hand
//	aktuell  - von Hand geschrieben und gegen die tatsächliche Software geprüft (Datum in `geprüft`)
//	geplant  - beschreibt eine Funktion, die es noch nicht gibt; trägt einen sichtbaren Hinweis
//	entwurf  - unvollständig; trägt einen sichtbaren Hinweis
var erlaubteStaende = map[string]bool{"erzeugt": true, "aktuell": true, "geplant": true, "entwurf": true}

var pflichtfelder = []string{"titel", "zielgruppe", "stand", "seit"}

// Pflichtüberschriften für Seiten, die das Kopffeld `vorlage: client` tragen.
// Jede Client-Anleitung hat dadurch denselben Aufbau.
var clientAbschnitte = []string{
	"Voraussetzungen", "Installation", "Erste Schritte", "Bedienung", "Einstellungen",
	"Berechtigungen und Datenschutz", "Fehlerbehebung", "Bekannte Grenzen", "Änderungen",
}

// Seite ist eine eingelesene Handbuchseite.
type Seite struct {
	Pfad   string // relativ zur Wurzel, mit /
	Kopf   map[string]string
	Body   string
	Zeilen []string
}

// Problem ist ein Befund.
type Problem struct {
	Datei string
	Text  string
}

func (p Problem) String() string { return p.Datei + ": " + p.Text }

// parse trennt Kopfdaten (zwischen --- Zeilen) vom Text.
func parse(rel string, raw string) (*Seite, error) {
	s := &Seite{Pfad: rel, Kopf: map[string]string{}}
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
				return nil, fmt.Errorf("Kopfzeile %d: erwartet `schlüssel: wert`", i+1)
			}
			s.Kopf[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	s.Body = strings.Join(lines[i:], "\n")
	s.Zeilen = lines[i:]
	return s, nil
}

var headingRE = regexp.MustCompile(`(?m)^(#{1,6})\s+(.+?)\s*#*\s*$`)
var linkRE = regexp.MustCompile(`\[[^\]]*\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
var datumRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// hatHinweis prüft, ob eine Zeile außerhalb von Codeblöcken mit dem sichtbaren Statushinweis beginnt.
// Ein Zitat im Fließtext oder in einem Codeblock zählt nicht.
func hatHinweis(body, prefix string) bool {
	for _, l := range strings.Split(ohneCode(body), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), prefix) {
			return true
		}
	}
	return false
}

// ohneCode entfernt umzäunte Codeblöcke, damit Beispiele keine Links oder Überschriften vortäuschen.
func ohneCode(body string) string {
	var out []string
	in := false
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			in = !in
			continue
		}
		if !in {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// slug erzeugt den Ankernamen einer Überschrift wie bei GitHub (vereinfacht).
func slug(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	h = strings.NewReplacer("`", "", "*", "").Replace(h)
	var b strings.Builder
	for _, r := range h {
		switch {
		case r == ' ' || r == '-':
			b.WriteRune('-')
		case r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || r == 'ä' || r == 'ö' || r == 'ü' || r == 'ß':
			b.WriteRune(r)
		}
	}
	return b.String()
}

func anker(body string) map[string]bool {
	m := map[string]bool{}
	for _, h := range headingRE.FindAllStringSubmatch(ohneCode(body), -1) {
		m[slug(h[2])] = true
	}
	return m
}

func ueberschriften(body string) map[string]bool {
	m := map[string]bool{}
	for _, h := range headingRE.FindAllStringSubmatch(ohneCode(body), -1) {
		m[strings.TrimSpace(h[2])] = true
	}
	return m
}

// Optionen steuern die Prüfung.
type Optionen struct {
	Jetzt          time.Time
	MaxAlterTage   int      // `aktuell`-Seiten müssen jünger geprüft sein
	Handbuchwurzel string   // z. B. docs/manual
	Pruefbereiche  []string // Verzeichnisse mit Pflicht-Kopfdaten, z. B. docs/manual, docs/entwicklung
	Linkdateien    []string // zusätzliche Dateien für die Linkprüfung (README.md, …)
}

// Pruefen prüft alle Seiten. dateien sind Markdown-Dateien relativ zu root.
func Pruefen(root string, dateien []string, o Optionen) []Problem {
	var probs []Problem
	add := func(f, t string, a ...any) { probs = append(probs, Problem{f, fmt.Sprintf(t, a...)}) }

	seiten := map[string]*Seite{}
	rohdaten := map[string]string{}
	for _, rel := range dateien {
		rel = filepath.ToSlash(rel)
		if !strings.HasSuffix(rel, ".md") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			add(rel, "nicht lesbar: %v", err)
			continue
		}
		rohdaten[rel] = string(b)
		s, err := parse(rel, string(b))
		if err != nil {
			add(rel, "%v", err)
			continue
		}
		seiten[rel] = s
	}

	pflicht := func(rel string) bool {
		if strings.Contains(rel, "/_vorlagen/") || path.Base(rel) == "README.md" && rel != o.Handbuchwurzel+"/README.md" && !strings.HasPrefix(rel, o.Handbuchwurzel+"/") {
			return false
		}
		for _, d := range o.Pruefbereiche {
			if strings.HasPrefix(rel, d+"/") {
				return true
			}
		}
		return false
	}

	for rel, s := range seiten {
		if !pflicht(rel) {
			continue
		}
		for _, f := range pflichtfelder {
			if s.Kopf[f] == "" {
				add(rel, "Kopffeld `%s` fehlt (Pflicht: %s)", f, strings.Join(pflichtfelder, ", "))
			}
		}
		st := s.Kopf["stand"]
		if st != "" && !erlaubteStaende[st] {
			add(rel, "`stand: %s` ist unbekannt (erlaubt: erzeugt, aktuell, geplant, entwurf)", st)
		}
		switch st {
		case "aktuell":
			g := s.Kopf["geprüft"]
			if !datumRE.MatchString(g) {
				add(rel, "`stand: aktuell` braucht `geprüft: JJJJ-MM-TT` (Datum, an dem die Seite gegen die echte Software geprüft wurde)")
			} else if t, err := time.Parse("2006-01-02", g); err == nil {
				if t.After(o.Jetzt.AddDate(0, 0, 1)) {
					add(rel, "`geprüft: %s` liegt in der Zukunft", g)
				} else if o.MaxAlterTage > 0 && o.Jetzt.Sub(t) > time.Duration(o.MaxAlterTage)*24*time.Hour {
					add(rel, "zuletzt geprüft am %s, älter als %d Tage: bitte erneut prüfen und Datum aktualisieren", g, o.MaxAlterTage)
				}
			}
		case "geplant":
			if !hatHinweis(s.Body, "> **Status: geplant") {
				add(rel, "`stand: geplant` verlangt den sichtbaren Hinweis `> **Status: geplant …**` im Text (Leser sollen nie Funktionen vermuten, die es nicht gibt)")
			}
		case "entwurf":
			if !hatHinweis(s.Body, "> **Status: Entwurf") {
				add(rel, "`stand: entwurf` verlangt den sichtbaren Hinweis `> **Status: Entwurf …**` im Text")
			}
		case "erzeugt":
			if !strings.Contains(s.Body, "ERZEUGT von") {
				add(rel, "`stand: erzeugt` verlangt den Erzeugungshinweis (`ERZEUGT von …`)")
			}
		}
		if st != "geplant" && st != "entwurf" && hatHinweis(s.Body, "> **Status: geplant") {
			add(rel, "trägt den Hinweis `Status: geplant`, aber `stand: %s`: Kopf und Hinweis müssen übereinstimmen", st)
		}
		if s.Kopf["vorlage"] == "client" {
			h := ueberschriften(s.Body)
			for _, a := range clientAbschnitte {
				if !h[a] {
					add(rel, "Pflichtabschnitt `%s` fehlt (Vorlage client: %s)", a, strings.Join(clientAbschnitte, ", "))
				}
			}
		}
	}

	// Linkprüfung
	pruefLinks := map[string]bool{}
	for rel := range seiten {
		if pflicht(rel) || strings.HasPrefix(rel, "docs/") {
			pruefLinks[rel] = true
		}
	}
	for _, l := range o.Linkdateien {
		if _, ok := seiten[l]; ok {
			pruefLinks[l] = true
		}
	}
	ankerCache := map[string]map[string]bool{}
	ankerVon := func(rel string) map[string]bool {
		if a, ok := ankerCache[rel]; ok {
			return a
		}
		a := anker(rohdaten[rel])
		ankerCache[rel] = a
		return a
	}
	for rel := range pruefLinks {
		for _, m := range linkRE.FindAllStringSubmatch(ohneCode(seiten[rel].Body), -1) {
			ziel := m[1]
			if strings.Contains(ziel, "://") || strings.HasPrefix(ziel, "mailto:") {
				continue
			}
			datei, frag, _ := strings.Cut(ziel, "#")
			zielPfad := rel
			if datei != "" {
				zielPfad = path.Clean(path.Join(path.Dir(rel), datei))
				if _, err := os.Stat(filepath.Join(root, zielPfad)); err != nil {
					add(rel, "Link `%s` zeigt auf eine Datei, die es nicht gibt (%s)", ziel, zielPfad)
					continue
				}
			}
			if frag != "" && strings.HasSuffix(zielPfad, ".md") {
				if _, ok := rohdaten[zielPfad]; !ok {
					if b, err := os.ReadFile(filepath.Join(root, zielPfad)); err == nil {
						rohdaten[zielPfad] = string(b)
					}
				}
				if !ankerVon(zielPfad)[frag] {
					add(rel, "Link `%s`: Anker `#%s` gibt es in %s nicht", ziel, frag, zielPfad)
				}
			}
		}
	}

	// Verwaiste Seiten: Jede Handbuchseite muss vom Handbuch-Index erreichbar sein.
	if o.Handbuchwurzel != "" {
		index := o.Handbuchwurzel + "/README.md"
		erreicht := map[string]bool{index: true}
		warte := []string{index}
		for len(warte) > 0 {
			cur := warte[0]
			warte = warte[1:]
			s := seiten[cur]
			if s == nil {
				continue
			}
			for _, m := range linkRE.FindAllStringSubmatch(ohneCode(s.Body), -1) {
				d, _, _ := strings.Cut(m[1], "#")
				if d == "" || strings.Contains(d, "://") || !strings.HasSuffix(d, ".md") {
					continue
				}
				p := path.Clean(path.Join(path.Dir(cur), d))
				if !erreicht[p] {
					erreicht[p] = true
					warte = append(warte, p)
				}
			}
		}
		if seiten[index] == nil {
			add(index, "Handbuch-Index fehlt")
		}
		for rel := range seiten {
			if strings.HasPrefix(rel, o.Handbuchwurzel+"/") && !strings.Contains(rel, "/_vorlagen/") && !erreicht[rel] {
				add(rel, "wird von keiner Seite verlinkt (verwaist): im Handbuch-Index oder einer Übersichtsseite aufnehmen")
			}
		}
	}

	sort.Slice(probs, func(i, j int) bool {
		if probs[i].Datei != probs[j].Datei {
			return probs[i].Datei < probs[j].Datei
		}
		return probs[i].Text < probs[j].Text
	})
	return probs
}

// Regel verknüpft Codepfade mit der Handbuchseite, die sie beschreibt.
type Regel struct {
	Code  string // Pfadmuster, z. B. internal/config/**
	Doku  string // Handbuchseite oder Verzeichnis, das mitgeändert werden muss
	Zeile int
}

// LadeRegeln liest Zeilen `Codepfad | Handbuchseite`.
func LadeRegeln(p string) ([]Regel, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Regel
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		l := strings.TrimSpace(sc.Text())
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		a, b, ok := strings.Cut(l, "|")
		if !ok || strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
			return nil, fmt.Errorf("%s:%d: erwartet `Codepfad | Handbuchseite`", p, n)
		}
		out = append(out, Regel{strings.TrimSpace(a), strings.TrimSpace(b), n})
	}
	return out, sc.Err()
}

func globPasst(muster, pfad string) bool {
	muster, pfad = filepath.ToSlash(muster), filepath.ToSlash(pfad)
	if strings.HasSuffix(muster, "/**") {
		return strings.HasPrefix(pfad, strings.TrimSuffix(muster, "**"))
	}
	ok, _ := filepath.Match(muster, pfad)
	return ok
}

// AbdeckungsAusnahme ist der Zeilenanfang, mit dem eine Änderung ohne Handbuchänderung begründet wird.
const AbdeckungsAusnahme = "Docs-Ausnahme:"

// PruefeAbdeckung verlangt: Wer Code ändert, ändert die zugehörige Handbuchseite mit
// oder begründet in der Commit-Nachricht (`Docs-Ausnahme: Grund`) warum nicht.
func PruefeAbdeckung(geaendert []string, nachricht string, regeln []Regel) []Problem {
	gm := map[string]bool{}
	for _, g := range geaendert {
		gm[filepath.ToSlash(g)] = true
	}
	ausnahme := ""
	for _, l := range strings.Split(nachricht, "\n") {
		if strings.HasPrefix(l, AbdeckungsAusnahme) {
			ausnahme = strings.TrimSpace(strings.TrimPrefix(l, AbdeckungsAusnahme))
		}
	}
	var probs []Problem
	gemeldet := map[string]bool{}
	for _, r := range regeln {
		var ausgeloest string
		for g := range gm {
			if globPasst(r.Code, g) {
				ausgeloest = g
				break
			}
		}
		if ausgeloest == "" {
			continue
		}
		doku := false
		for g := range gm {
			if globPasst(r.Doku, g) || g == r.Doku {
				doku = true
			}
		}
		if doku {
			continue
		}
		if len(ausnahme) >= 10 {
			continue
		}
		key := ausgeloest + r.Doku
		if gemeldet[key] {
			continue
		}
		gemeldet[key] = true
		probs = append(probs, Problem{ausgeloest, fmt.Sprintf("Änderung betrifft das Handbuch: bitte `%s` mitändern oder in der Commit-Nachricht eine Zeile `%s <Begründung, mindestens 10 Zeichen>` ergänzen", r.Doku, AbdeckungsAusnahme)})
	}
	sort.Slice(probs, func(i, j int) bool { return probs[i].Datei < probs[j].Datei })
	return probs
}
