// Befehl check-addresses setzt die Adressregel durch (Plan 5.8, Test T16):
// Im Repository stehen keine festen IP-Adressen und keine festen Domains.
//
//	go run ./tools/check-addresses            prüft alle versionierten und neuen Dateien
//	go run ./tools/check-addresses -walk DIR  prüft ein Verzeichnis ohne Git (für Tests)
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
	flag.Parse()

	dateien, err := dateiliste(*root, *walk)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Dateiliste:", err)
		os.Exit(2)
	}
	// Die Ausnahmeliste enthält die Werte selbst und wird nicht mitgeprüft (sie wird im Review geprüft).
	gefiltert := dateien[:0]
	for _, d := range dateien {
		if filepath.ToSlash(d) != filepath.ToSlash(*allow) {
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
	if len(verstoesse)+len(veraltet) > 0 {
		fmt.Printf("\ncheck-addresses: FEHLER (%d Verstöße, %d veraltete Ausnahmen)\n", len(verstoesse), len(veraltet))
		os.Exit(1)
	}
	fmt.Printf("check-addresses: in Ordnung (%d Dateien, %d begründete Ausnahmen)\n", len(dateien), len(ausn))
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
