package httpapi

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// uiHandler liefert die Weboberfläche aus. Unbekannte Pfade ohne Dateiendung liefern index.html
// (die Oberfläche routet selbst über das Fragment #/…). Ist keine Oberfläche eingebettet, antwortet
// der Server mit einer kurzen Textseite statt mit einem Fehler.
func (s *Server) uiHandler() http.Handler {
	if s.ui == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte("shipit-connect Server läuft. Dieses Programm wurde ohne Weboberfläche gebaut (siehe Handbuch: Server installieren).\n"))
		})
	}
	files := http.FileServerFS(s.ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(s.ui, p); err != nil {
			if path.Ext(p) != "" {
				http.NotFound(w, r)
				return
			}
			r.URL.Path = "/"
		}
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			// Dateien mit Prüfsumme im Namen ändern sich nie
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}
