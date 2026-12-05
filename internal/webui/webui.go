// Package webui bettet die gebaute Weboberfläche (clients/web) in das Serverprogramm ein.
// Der Ordner dist/ wird von `make web` befüllt; ohne Oberfläche enthält er nur eine Platzhalterdatei,
// und der Server läuft trotzdem (nur API).
package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// FS liefert die Weboberfläche oder nil, wenn keine eingebettet ist.
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		return nil
	}
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return nil
	}
	return sub
}
