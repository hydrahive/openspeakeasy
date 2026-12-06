package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// goModule liest alle `require`-Einträge einer go.mod (Block- und Einzelform, direkt und indirekt).
func goModule(gomod []byte) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(gomod))
	inBlock := false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if i := strings.Index(line, "//"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		switch {
		case line == "require (":
			inBlock = true
		case inBlock && line == ")":
			inBlock = false
		case inBlock && line != "":
			if f := strings.Fields(line); len(f) >= 2 {
				out[f[0]] = f[1]
			}
		case strings.HasPrefix(line, "require ") && !strings.HasSuffix(line, "("):
			if f := strings.Fields(strings.TrimPrefix(line, "require ")); len(f) >= 2 {
				out[f[0]] = f[1]
			}
		}
	}
	return out
}

// npmPakete liest dependencies und devDependencies einer package.json.
func npmPakete(pkg []byte) (map[string]string, error) {
	var p struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal(pkg, &p); err != nil {
		return nil, fmt.Errorf("package.json: %w", err)
	}
	out := map[string]string{}
	for k, v := range p.Dependencies {
		out[k] = v
	}
	for k, v := range p.DevDependencies {
		out[k] = v
	}
	return out, nil
}

var codeSpan = regexp.MustCompile("`([^`]+)`")

// abschnitt liefert den Text zwischen der Überschrift `## <titel>…` und der nächsten `## `-Überschrift.
func abschnitt(md, titel string) string {
	lines := strings.Split(md, "\n")
	var b strings.Builder
	in := false
	for _, l := range lines {
		if strings.HasPrefix(l, "## ") {
			in = strings.HasPrefix(l, "## "+titel)
			continue
		}
		if in {
			b.WriteString(l + "\n")
		}
	}
	return b.String()
}

// genannt sammelt alle Namen, die in der ersten Spalte der Tabellen des Textes in Code-Schreibweise stehen.
func genannt(text string) map[string]bool {
	out := map[string]bool{}
	for _, l := range strings.Split(text, "\n") {
		if !strings.HasPrefix(l, "|") {
			continue
		}
		cells := strings.Split(l, "|")
		if len(cells) < 3 {
			continue
		}
		for _, m := range codeSpan.FindAllStringSubmatch(cells[1], -1) {
			out[m[1]] = true
		}
	}
	return out
}

// Pruefen vergleicht THIRD_PARTY.md mit go.mod und package.json und liefert eine Liste lesbarer Probleme.
// pgVersionFile ist der Inhalt von deploy/archiv/POSTGRES_VERSION (ADR 0011, Scheibe 4, Teil A); nil oder
// leer bedeutet "Datei fehlt oder ist leer" und wird selbst als Problem gemeldet, wenn THIRD_PARTY.md
// eine PostgreSQL-Version im Abschnitt „Mitgelieferte Programme“ nennt (oder umgekehrt).
func Pruefen(thirdParty, gomod, pkgjson, pgVersionFile []byte) []string {
	var probs []string
	md := string(thirdParty)

	goText := abschnitt(md, "Go-Module")
	npmText := abschnitt(md, "npm-Pakete")
	inGo := genannt(goText)
	inNpm := genannt(npmText)
	probs = append(probs, pruefePostgresVersion(md, pgVersionFile)...)

	mods := goModule(gomod)
	for _, m := range sortiert(mods) {
		if !inGo[m] {
			probs = append(probs, fmt.Sprintf("Go-Modul %s %s steht in go.mod, aber nicht in THIRD_PARTY.md (Abschnitt „Go-Module“)", m, mods[m]))
		}
	}
	for _, n := range sortiertBool(inGo) {
		if _, ok := mods[n]; !ok {
			probs = append(probs, fmt.Sprintf("THIRD_PARTY.md nennt %s im Abschnitt „Go-Module“, es steht aber nicht in go.mod (verwaister Eintrag)", n))
		}
	}

	pk, err := npmPakete(pkgjson)
	if err != nil {
		return append(probs, err.Error())
	}
	for _, n := range sortiert(pk) {
		if !inNpm[n] {
			probs = append(probs, fmt.Sprintf("npm-Paket %s %s steht in package.json, aber nicht in THIRD_PARTY.md (Abschnitt „npm-Pakete“)", n, pk[n]))
		}
	}
	for _, n := range sortiertBool(inNpm) {
		if _, ok := pk[n]; !ok {
			probs = append(probs, fmt.Sprintf("THIRD_PARTY.md nennt %s im Abschnitt „npm-Pakete“, es steht aber nicht in package.json (verwaister Eintrag)", n))
		}
	}
	return probs
}

// postgresVersionInMD liefert die in THIRD_PARTY.md (Abschnitt „Mitgelieferte Programme“) für
// PostgreSQL genannte Version, oder "" wenn dort keine Zeile für PostgreSQL steht. Die Tabellenspalten
// sind | Programm | Version | Zweck | Lizenz |.
func postgresVersionInMD(md string) string {
	text := abschnitt(md, "Mitgelieferte Programme")
	for _, l := range strings.Split(text, "\n") {
		if !strings.HasPrefix(l, "|") {
			continue
		}
		cells := strings.Split(l, "|")
		if len(cells) < 3 {
			continue
		}
		name := strings.TrimSpace(cells[1])
		if strings.EqualFold(name, "PostgreSQL") {
			return strings.TrimSpace(cells[2])
		}
	}
	return ""
}

// pruefePostgresVersion vergleicht die in THIRD_PARTY.md genannte PostgreSQL-Version mit dem Inhalt von
// deploy/archiv/POSTGRES_VERSION (eine Zeile, z. B. "18.7"). Fehlt eine der beiden Angaben, während die
// andere vorhanden ist, ist das ein Fehler (beide müssen zusammen gepflegt werden, ADR 0011 Scheibe 4).
// Sind beide leer (kein Linux-Archiv-Eintrag in THIRD_PARTY.md und keine POSTGRES_VERSION-Datei), ist
// das kein Fehler: Das Archiv könnte in einem älteren Entwicklungsstand noch nicht existieren.
func pruefePostgresVersion(md string, pgVersionFile []byte) []string {
	mdVersion := postgresVersionInMD(md)
	fileVersion := strings.TrimSpace(string(pgVersionFile))
	switch {
	case mdVersion == "" && fileVersion == "":
		return nil
	case mdVersion == "" && fileVersion != "":
		return []string{fmt.Sprintf("deploy/archiv/POSTGRES_VERSION nennt %s, aber THIRD_PARTY.md hat keine PostgreSQL-Zeile im Abschnitt „Mitgelieferte Programme“", fileVersion)}
	case mdVersion != "" && fileVersion == "":
		return []string{fmt.Sprintf("THIRD_PARTY.md nennt PostgreSQL %s im Abschnitt „Mitgelieferte Programme“, aber deploy/archiv/POSTGRES_VERSION fehlt oder ist leer", mdVersion)}
	case mdVersion != fileVersion:
		return []string{fmt.Sprintf("PostgreSQL-Version weicht ab: THIRD_PARTY.md nennt %s, deploy/archiv/POSTGRES_VERSION nennt %s", mdVersion, fileVersion)}
	}
	return nil
}

func sortiert(m map[string]string) []string {
	k := make([]string, 0, len(m))
	for n := range m {
		k = append(k, n)
	}
	sort.Strings(k)
	return k
}

func sortiertBool(m map[string]bool) []string {
	k := make([]string, 0, len(m))
	for n := range m {
		k = append(k, n)
	}
	sort.Strings(k)
	return k
}
