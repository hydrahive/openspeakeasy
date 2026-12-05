// Befehl wiki-sync spiegelt das Handbuch ins GitHub-Wiki des Repositories.
//
// Quelle bleibt docs/ im Repository (dort greifen die Prüfungen von docs-check). Das Wiki ist eine
// erzeugte Fassung: Änderungen im Wiki werden beim nächsten Lauf überschrieben. Freie Seiten ohne
// Marker bleiben unberührt.
//
//	go run ./tools/wiki-sync -out PFAD_ZUM_WIKI_KLON -repo-url ADRESSE_DES_REPOSITORIES -commit SHA
//
// Die Adresse des Repositories kommt nur als Parameter (Adressregel): Im Workflow aus der Umgebung.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func main() {
	root := flag.String("root", ".", "Wurzel des Repositories")
	out := flag.String("out", "", "Verzeichnis des geklonten Wikis (Pflicht)")
	repoURL := flag.String("repo-url", "", "Adresse des Repositories für Links auf Dateien außerhalb des Handbuchs (Pflicht)")
	branch := flag.String("branch", "main", "Zweig für Links ins Repository")
	commit := flag.String("commit", "", "Commit, aus dem erzeugt wird (für die Fußzeile)")
	foreign := flag.Bool("overwrite-foreign", false, "auch Seiten ohne wiki-sync-Marker überschreiben (z. B. die Standardseite beim ersten Lauf)")
	dry := flag.Bool("dry-run", false, "nur anzeigen, was sich ändern würde")
	flag.Parse()

	if *out == "" || *repoURL == "" {
		fmt.Fprintln(os.Stderr, "wiki-sync: -out und -repo-url sind Pflicht")
		os.Exit(2)
	}
	cmd := exec.Command("git", "-C", *root, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	var b bytes.Buffer
	cmd.Stdout = &b
	if err := cmd.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "git ls-files:", err)
		os.Exit(2)
	}
	var dateien []string
	for _, p := range strings.Split(b.String(), "\x00") {
		if p != "" {
			dateien = append(dateien, p)
		}
	}
	seiten, err := Laden(*root, dateien)
	if err != nil {
		fmt.Fprintln(os.Stderr, "wiki-sync:", err)
		os.Exit(2)
	}
	o := Optionen{Root: *root, RepoURL: *repoURL, Branch: *branch, Commit: *commit}
	files, warn, err := Erzeugen(seiten, o)
	if err != nil {
		fmt.Fprintln(os.Stderr, "wiki-sync:", err)
		os.Exit(2)
	}
	if len(warn) > 0 {
		for _, w := range warn {
			fmt.Fprintln(os.Stderr, "Warnung:", w)
		}
		fmt.Fprintf(os.Stderr, "wiki-sync: %d kaputte Links in den Quellen; erst beheben (docs-check zeigt sie ebenfalls)\n", len(warn))
		os.Exit(1)
	}
	if *dry {
		fmt.Printf("wiki-sync (Probelauf): %d Dateien würden erzeugt\n", len(files))
		return
	}
	gesch, gel, err := Schreiben(*out, files, *foreign)
	if err != nil {
		fmt.Fprintln(os.Stderr, "wiki-sync:", err)
		os.Exit(1)
	}
	for _, g := range gesch {
		fmt.Println("geschrieben:", g)
	}
	for _, g := range gel {
		fmt.Println("gelöscht:", g)
	}
	fmt.Printf("wiki-sync: %d Seiten gespiegelt, %d geändert, %d entfernt\n", len(seiten), len(gesch), len(gel))
}
