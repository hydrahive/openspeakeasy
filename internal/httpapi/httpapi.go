// Package httpapi enthält die HTTP-Schnittstelle des Servers.
//
// Stand M1-Fundament: Gesundheitsprüfung, Client-Konfiguration und Erkennungsdokument.
// Konten, Nachrichten und Anrufe folgen in den weiteren Schritten von M1.
//
// Alle Routen stehen in EINER Tabelle (routes). Aus ihr entstehen die Registrierung und die
// Handbuchseite „Schnittstellen“ (tools/gen-config-docs). Eine Route ohne Beschreibung
// besteht den Test nicht.
package httpapi

import (
	"encoding/json"
	"net/http"

	"shipit-connect/internal/buildinfo"
	"shipit-connect/internal/config"
)

// Route beschreibt einen Endpunkt.
type Route struct {
	Method  string
	Path    string
	Summary string // ein Satz für das Handbuch
	Auth    string // "keine" oder Beschreibung der nötigen Anmeldung
	Since   string // Meilenstein
	handler func(c *config.Config) http.HandlerFunc
}

func routes() []Route {
	return []Route{
		{
			Method: "GET", Path: "/healthz", Auth: "keine", Since: "M1",
			Summary: "Lebenszeichen für Reverse-Proxy und Überwachung. Verrät keine Konfiguration.",
			handler: func(*config.Config) http.HandlerFunc {
				return func(w http.ResponseWriter, r *http.Request) {
					writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
				}
			},
		},
		{
			Method: "GET", Path: "/config", Auth: "keine", Since: "M1",
			Summary: "Client-Konfiguration: Servername, öffentliche Adresse und Versionen. Hier holt jeder Client alles, was nicht im Build steht (keine Geheimnisse).",
			handler: func(c *config.Config) http.HandlerFunc {
				return func(w http.ResponseWriter, r *http.Request) {
					writeJSON(w, http.StatusOK, map[string]any{
						"server_name":     c.ServerName,
						"public_base_url": c.PublicBaseURL,
						"api_version":     buildinfo.APIVersion,
						"server_version":  buildinfo.Version,
					})
				}
			},
		},
		{
			Method: "GET", Path: "/.well-known/shipit/server", Auth: "keine", Since: "M1",
			Summary: "Erkennungsdokument: Clients und später andere Server erfahren hier, wer hinter einem Servernamen steckt und wo er erreichbar ist.",
			handler: func(c *config.Config) http.HandlerFunc {
				return func(w http.ResponseWriter, r *http.Request) {
					writeJSON(w, http.StatusOK, map[string]string{
						"server_name": c.ServerName,
						"base_url":    c.PublicBaseURL,
						"api_version": buildinfo.APIVersion,
					})
				}
			},
		},
	}
}

// Doc ist die für das Handbuch nötige Sicht auf eine Route.
type Doc struct{ Method, Path, Summary, Auth, Since string }

// Docs liefert alle Routen für die Dokumentationserzeugung.
func Docs() []Doc {
	var out []Doc
	for _, r := range routes() {
		out = append(out, Doc{r.Method, r.Path, r.Summary, r.Auth, r.Since})
	}
	return out
}

// New baut den Router. Alle Antworten sind JSON und werden nicht zwischengespeichert.
func New(c *config.Config) http.Handler {
	mux := http.NewServeMux()
	for _, r := range routes() {
		mux.HandleFunc(r.Method+" "+r.Path, r.handler(c))
	}
	return secureHeaders(mux)
}

func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
