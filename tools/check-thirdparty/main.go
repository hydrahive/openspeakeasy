// Befehl check-thirdparty prüft Test T15: THIRD_PARTY.md nennt jede Abhängigkeit aus den Sperrdateien, und kein
// Eintrag in der Liste ist verwaist.
//
//	go run ./tools/check-thirdparty        im Hauptordner des Repositories
//
// Quellen der Wahrheit: go.mod (alle Go-Module, direkt und indirekt) und clients/web/package.json
// (dependencies und devDependencies). Geprüft wird die Liste, nicht die Lizenz selbst: Die Lizenz je Eintrag liest
// ein Mensch an der Lizenzdatei (Vorgehen steht in THIRD_PARTY.md).
package main

import (
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	read := func(p string) []byte {
		b, err := os.ReadFile(filepath.Join(root, p))
		if err != nil {
			fmt.Fprintln(os.Stderr, "check-thirdparty:", err)
			os.Exit(2)
		}
		return b
	}
	// deploy/archiv/POSTGRES_VERSION ist optional lesbar (anders als die übrigen Dateien): Fehlt sie, ist
	// das selbst ein von Pruefen() gemeldetes Problem (Archiv-Version und THIRD_PARTY.md-Version müssen
	// übereinstimmen), kein harter Abbruch des Werkzeugs.
	pgVersionFile, _ := os.ReadFile(filepath.Join(root, "deploy/archiv/POSTGRES_VERSION"))
	probs := Pruefen(read("THIRD_PARTY.md"), read("go.mod"), read("clients/web/package.json"), pgVersionFile)
	if len(probs) == 0 {
		fmt.Println("check-thirdparty: in Ordnung")
		return
	}
	for _, p := range probs {
		fmt.Println(p)
	}
	fmt.Printf("\ncheck-thirdparty: FEHLER (%d Probleme)\n", len(probs))
	os.Exit(1)
}
