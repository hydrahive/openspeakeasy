// Befehl docs-check hält das Handbuch gepflegt.
//
//	go run ./tools/docs-check                                  Seiten, Links, Status prüfen
//	go run ./tools/docs-check -abdeckung -msg DATEI            Abdeckung gegen den Index (staged) prüfen
//	go run ./tools/docs-check -abdeckung -von A -bis B         Abdeckung für Commits A..B (CI)
//
// Regeln: docs/entwicklung/handbuch-pflege.md
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	root := flag.String("root", ".", "Wurzel des Repositories")
	maxAlter := flag.Int("max-alter-tage", 180, "so alt darf das Prüfdatum einer `aktuell`-Seite höchstens sein (0 = aus)")
	abdeckung := flag.Bool("abdeckung", false, "Abdeckungsregel prüfen statt Seiten")
	msgFile := flag.String("msg", "", "Datei mit der Commit-Nachricht (Hook-Modus, prüft den Index)")
	von := flag.String("von", "", "Beginn des Commit-Bereichs (CI)")
	bis := flag.String("bis", "HEAD", "Ende des Commit-Bereichs (CI)")
	flag.Parse()

	if *abdeckung {
		os.Exit(abdeckungsLauf(*root, *msgFile, *von, *bis))
	}

	dateien, err := gitListe(*root, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	probs := Pruefen(*root, dateien, Optionen{
		Jetzt:          time.Now(),
		MaxAlterTage:   *maxAlter,
		Handbuchwurzel: "docs/manual",
		Pruefbereiche:  []string{"docs/manual", "docs/entwicklung"},
		Linkdateien:    []string{"README.md", "CONTRIBUTING.md", "CHANGELOG.md"},
	})
	n := 0
	for _, f := range dateien {
		if strings.HasSuffix(f, ".md") {
			n++
		}
	}
	for _, p := range probs {
		fmt.Println(p)
	}
	if len(probs) > 0 {
		fmt.Printf("\ndocs-check: FEHLER (%d Befunde in %d Markdown-Dateien)\n", len(probs), n)
		os.Exit(1)
	}
	fmt.Printf("docs-check: in Ordnung (%d Markdown-Dateien)\n", n)
}

func abdeckungsLauf(root, msgFile, von, bis string) int {
	regeln, err := LadeRegeln(filepath.Join(root, "docs/manual/_abdeckung.txt"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	var geaendert []string
	var nachricht string
	switch {
	case msgFile != "":
		geaendert, err = gitListe(root, "diff", "--cached", "--name-only", "-z", "--diff-filter=ACMRD")
		b, e := os.ReadFile(msgFile)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 2
		}
		nachricht = string(b)
	case von != "":
		geaendert, err = gitListe(root, "diff", "--name-only", "-z", "--diff-filter=ACMRD", von+".."+bis)
		out, e := exec.Command("git", "-C", root, "log", "--format=%B", von+".."+bis).Output()
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 2
		}
		nachricht = string(out)
	default:
		fmt.Fprintln(os.Stderr, "-abdeckung braucht -msg DATEI oder -von REV")
		return 2
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	probs := PruefeAbdeckung(geaendert, nachricht, regeln)
	for _, p := range probs {
		fmt.Println(p)
	}
	if len(probs) > 0 {
		fmt.Printf("\ndocs-check (Abdeckung): %d Änderungen ohne Handbuch\n", len(probs))
		return 1
	}
	fmt.Printf("docs-check (Abdeckung): in Ordnung (%d geänderte Dateien)\n", len(geaendert))
	return 0
}

func gitListe(root string, args ...string) ([]string, error) {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git %s: %v: %s", args[0], err, errb.String())
	}
	var res []string
	for _, p := range strings.Split(out.String(), "\x00") {
		if p == "" {
			continue
		}
		// Bei Diff-Listen bleiben gelöschte Dateien erhalten (Löschen von Code betrifft das Handbuch ebenso).
		if args[0] != "diff" {
			if st, err := os.Lstat(filepath.Join(root, p)); err == nil && !st.Mode().IsRegular() {
				continue
			}
		}
		res = append(res, p)
	}
	return res, nil
}
