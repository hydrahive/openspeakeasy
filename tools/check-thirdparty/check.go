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
func Pruefen(thirdParty, gomod, pkgjson []byte) []string {
	var probs []string
	md := string(thirdParty)

	goText := abschnitt(md, "Go-Module")
	npmText := abschnitt(md, "npm-Pakete")
	inGo := genannt(goText)
	inNpm := genannt(npmText)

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
