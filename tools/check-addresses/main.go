// Befehl check-addresses setzt die Adressregel durch (Plan 5.8, Test T16):
// Im Repository stehen keine festen IP-Adressen und keine festen Domains.
//
//	go run ./tools/check-addresses            prüft alle versionierten und neuen Dateien
//	go run ./tools/check-addresses -walk DIR  prüft ein Verzeichnis ohne Git (für Tests)
//	go run ./tools/check-addresses -build internal/webui/dist
//	                                          prüft zusätzlich den gebauten Web-Client (Plan T16/T18) mit eigener
//	                                          Ausnahmeliste; fehlt der Build, bricht der Prüfer ab, statt zu überspringen
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	root := flag.String("root", ".", "Wurzel des Repositories")
	walk := flag.Bool("walk", false, "Verzeichnis ohne Git durchlaufen")
	allow := flag.String("allow", "tools/check-addresses/ausnahmen.txt", "Ausnahmeliste (relativ zu root)")
	build := flag.String("build", "", "gebauten Web-Client prüfen (Ordner relativ zu root, zum Beispiel internal/webui/dist)")
	allowBuild := flag.String("allow-build", "tools/check-addresses/ausnahmen-build.txt", "Ausnahmeliste für den Build (relativ zu root)")
	flag.Parse()

	dateien, err := dateiliste(*root, *walk)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Dateiliste:", err)
		os.Exit(2)
	}
	// Die Ausnahmelisten enthalten die Werte selbst und werden nicht mitgeprüft (sie werden im Review geprüft).
	gefiltert := dateien[:0]
	for _, d := range dateien {
		if filepath.ToSlash(d) != filepath.ToSlash(*allow) && filepath.ToSlash(d) != filepath.ToSlash(*allowBuild) {
			gefiltert = append(gefiltert, d)
		}
	}
	dateien = gefiltert
	ausn, err := LadeAusnahmen(filepath.Join(*root, *allow))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	verstoesse, veraltet, err := Pruefen(*root, dateien, ausn)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	for _, v := range verstoesse {
		fmt.Println(v)
	}
	for _, a := range veraltet {
		fmt.Printf("%s:%d: veraltete Ausnahme `%s | %s` wirkt auf nichts mehr und ist zu löschen\n", *allow, a.zeile, a.Glob, a.Wert)
	}
	nVerstoesse, nVeraltet := len(verstoesse), len(veraltet)

	// Der gebaute Web-Client (Plan T16/T18): eigene Ausnahmeliste, damit eine Ausnahme für den Build nie den
	// Quellcode freistellt (und umgekehrt). Fehlt der Build, bricht der Prüfer ab, statt still zu bestehen.
	nBuild, nBuildAusn := 0, 0
	if *build != "" {
		bdateien, err := BuildDateien(*root, *build)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		bausn, err := LadeAusnahmen(filepath.Join(*root, *allowBuild))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		bv, bveraltet, err := PruefenMit(*root, bdateien, bausn, Optionen{Build: true})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		for _, v := range bv {
			fmt.Println(v)
		}
		for _, a := range bveraltet {
			fmt.Printf("%s:%d: veraltete Ausnahme `%s | %s` wirkt auf nichts mehr im Build und ist zu löschen\n", *allowBuild, a.zeile, a.Glob, a.Wert)
		}
		nVerstoesse += len(bv)
		nVeraltet += len(bveraltet)
		nBuild, nBuildAusn = len(bdateien), len(bausn)
	}
	if nVerstoesse+nVeraltet > 0 {
		fmt.Printf("\ncheck-addresses: FEHLER (%d Verstöße, %d veraltete Ausnahmen)\n", nVerstoesse, nVeraltet)
		os.Exit(1)
	}
	if *build != "" {
		fmt.Printf("check-addresses: in Ordnung (%d Dateien, %d begründete Ausnahmen; Build %s: %d Dateien, %d begründete Ausnahmen)\n",
			len(dateien), len(ausn), *build, nBuild, nBuildAusn)
		return
	}
	fmt.Printf("check-addresses: in Ordnung (%d Dateien, %d begründete Ausnahmen)\n", len(dateien), len(ausn))
}

// BuildDateien liefert die Dateien des gebauten Web-Clients (relative Pfade zu root). Ohne Build oder ohne
// index.html ist das ein Fehler: Eine Prüfung, die bei fehlendem Build nichts prüft, würde still bestehen.
func BuildDateien(root, dir string) ([]string, error) {
	abs := filepath.Join(root, dir)
	if _, err := os.Stat(filepath.Join(abs, "index.html")); err != nil {
		return nil, fmt.Errorf("Build %s fehlt oder ist leer (index.html nicht gefunden): erst `make web` ausführen", dir)
	}
	var res []string
	err := filepath.WalkDir(abs, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() && d.Name() != ".gitkeep" {
			rel, _ := filepath.Rel(root, p)
			res = append(res, rel)
		}
		return nil
	})
	return res, err
}

func dateiliste(root string, walk bool) ([]string, error) {
	if !walk {
		cmd := exec.Command("git", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
		var out bytes.Buffer
		cmd.Stdout = &out
		if err := cmd.Run(); err != nil {
			return nil, fmt.Errorf("git ls-files: %w", err)
		}
		var res []string
		for _, p := range strings.Split(out.String(), "\x00") {
			if p == "" {
				continue
			}
			if st, err := os.Lstat(filepath.Join(root, p)); err == nil && st.Mode().IsRegular() {
				res = append(res, p)
			}
		}
		return res, nil
	}
	var res []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if d.Type().IsRegular() {
			rel, _ := filepath.Rel(root, p)
			res = append(res, rel)
		}
		return nil
	})
	return res, err
}
