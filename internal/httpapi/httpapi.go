// Package httpapi enthält die HTTP-Schnittstelle des Servers.
//
// Alle Routen stehen in Tabellen (Route). Aus ihnen entstehen die Registrierung und die
// Handbuchseite „Schnittstellen“ (tools/gen-config-docs). Eine Route ohne Beschreibung besteht den
// Test nicht. Die Weboberfläche wird als statische Dateien aus demselben Programm ausgeliefert.
package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/buildinfo"
	"openspeakeasy/internal/calls"
	"openspeakeasy/internal/config"
	"openspeakeasy/internal/e2e"
	"openspeakeasy/internal/presence"
	"openspeakeasy/internal/rooms"
	"openspeakeasy/internal/voice"
)

// Route beschreibt einen Endpunkt.
type Route struct {
	Method  string
	Path    string
	Summary string // ein Satz für das Handbuch
	Auth    string // "keine" oder Beschreibung der nötigen Anmeldung
	Since   string // Meilenstein
	handler http.HandlerFunc
}

// Server hält alles, was die Routen brauchen.
type Server struct {
	cfg      *config.Config
	accounts *accounts.Service
	rooms    *rooms.Service
	e2e      *e2e.Service
	wsc      wsConns
	presence *presence.Registry
	log      *slog.Logger
	ui       fs.FS // Weboberfläche (kann leer sein)

	callConns  *callConns
	calls      *calls.Manager
	callsEnv   *callsEnv
	media      MediaServer // nil: Anrufe sind serverseitig vorhanden, media_join scheitert aber klar (kein Medienserver)
	mediaParts *mediaParticipants
	e2eConns   *e2eConns // offene WS-Verbindungen für e2e.key_packages_low/e2e.device_list_changed (M2 S1 Teil B)

	voice    *voice.Manager // offene Sprachkanäle (M3 S1)
	voiceEnv *voiceEnv

	// wsSessionCheckEvery ist der kürzeste Abstand der Sitzungsprüfung bei Weckrufen (ws.go pump). Ein Feld an
	// dieser Server-Instanz statt einer Paket-Variable (Prüfbericht N5, aus 89cdd5f): Verschiedene Tests liefen
	// gleichzeitig mit verschiedenen *Server, aber EINER gemeinsamen globalen Variable — die pump-Goroutine
	// eines älteren Tests las sie noch, während ein neuerer Test sie änderte (Datenrennen, von -race
	// gemeldet). Jeder Server hat jetzt seinen eigenen Wert; das Verhalten je Verbindung ist unverändert.
	wsSessionCheckEvery time.Duration
	rates               *rateLimiters // Drosselung je Konto (Prüfbericht M1)
}

// defaultWSSessionCheckEvery ist der Standardwert außerhalb von Tests.
const defaultWSSessionCheckEvery = time.Second

// Deps sind die Abhängigkeiten des Servers.
type Deps struct {
	Config   *config.Config
	Accounts *accounts.Service
	Rooms    *rooms.Service
	E2E      *e2e.Service // optional; nil erlaubt (siehe Server.e2e), /api/v1/e2e/* liefert dann 501
	Log      *slog.Logger
	UI       fs.FS
	Media    MediaServer      // optional; nil erlaubt (siehe Server.media)
	CallsCfg calls.Config     // optional; Nullwert nimmt die Standardfristen (siehe calls.New)
	VoiceCfg voice.Config     // optional; Nullwert nimmt die Standardfrist (siehe voice.New)
	Now      func() time.Time // optional, für Tests mit steuerbarer Uhr; nil = time.Now
}

// NewServer erzeugt den Server. Für die Dokumentation genügt Deps mit leerer Konfiguration.
func NewServer(d Deps) *Server {
	l := d.Log
	if l == nil {
		l = slog.New(slog.NewTextHandler(nopWriter{}, nil))
	}
	cfg := d.Config
	if cfg == nil {
		cfg = &config.Config{}
	}
	now := d.Now
	if now == nil {
		now = time.Now
	}
	s := &Server{cfg: cfg, accounts: d.Accounts, rooms: d.Rooms, e2e: d.E2E, log: l, ui: d.UI, presence: presence.New(presenceGrace), media: d.Media, wsSessionCheckEvery: defaultWSSessionCheckEvery}
	s.callConns = newCallConns()
	s.mediaParts = newMediaParticipants()
	s.e2eConns = newE2EConns()
	s.callsEnv = &callsEnv{log: l, conns: s.callConns, media: d.Media, now: now}
	s.calls = calls.New(s.callsEnv, d.CallsCfg)
	s.voiceEnv = &voiceEnv{srv: s, now: now}
	s.voice = voice.New(s.voiceEnv, d.VoiceCfg)
	s.rates = newRateLimiters(
		rateLimiterConfig{Interval: perSecToInterval(orDefault(cfg.RateMessagesPerSec, 5)), Burst: orDefaultInt(cfg.RateMessagesBurst, 20)},
		rateLimiterConfig{Interval: perSecToInterval(orDefault(cfg.RateCallsPerSec, 1.0/3)), Burst: orDefaultInt(cfg.RateCallsBurst, 3)},
		rateLimiterConfig{Interval: perSecToInterval(orDefault(cfg.RateUploadsPerSec, 2)), Burst: orDefaultInt(cfg.RateUploadsBurst, 10)},
		// 30 Claims je Minute und Sitzung (Vertrag M2 S1, Endpunkt 3): Burst = 30, Nachfüllrate 30/Minute.
		rateLimiterConfig{Interval: time.Minute / 30, Burst: 30},
		// 5 Lookup-Versuche je 10 Minuten und Konto (Vertrag M2 S6, Abschnitt 2c): Burst = 5, danach
		// erst nach 10 Minuten wieder ein Token. Zählt jeden Versuch (nicht nur Fehlversuche, anders
		// als der Vertragswortlaut) — der vorhandene Token-Bucket kennt kein Zurückgeben bei Erfolg;
		// das ist nicht schlimmer als der Vertrag (ein richtiger Code braucht nie 5 Versuche) und
		// erfüllt den eigentlichen Zweck (ein 6-stelliger Code bleibt unerratbar).
		rateLimiterConfig{Interval: e2e.PairingLookupWindow / e2e.PairingLookupMax, Burst: e2e.PairingLookupMax},
		// 5 voice_state je Sekunde (M3 S1, Vertrag Abschnitt 2): Burst 5, Nachfüllrate 5/s.
		rateLimiterConfig{Interval: time.Second / 5, Burst: 5},
		// 20 MCP-Anfragen je Sekunde und Konto (MCP S1, Vertrag Abschnitt 2): Burst 20, Nachfüllrate 20/s.
		rateLimiterConfig{Interval: time.Second / 20, Burst: 20},
		now,
	)
	return s
}

// orDefault/orDefaultInt liefern v, außer es ist der Nullwert (0): Dann gilt def. So braucht
// NewServer(Deps{}) (Dokumentationserzeugung, Tests ohne eigene Config) keine eigene Config mit
// allen Rate-Feldern — dieselbe Technik wie calls.New für RingTimeout/GoneTimeout.
func orDefault(v, def float64) float64 {
	if v <= 0 {
		return def
	}
	return v
}

func orDefaultInt(v, def int) int {
	if v <= 0 {
		return def
	}
	return v
}

// perSecToInterval wandelt eine Rate (Ereignisse je Sekunde) in das Nachfüll-Intervall eines
// Token-Bucket um (Zeit, nach der genau ein Token nachwächst).
func perSecToInterval(perSec float64) time.Duration {
	return time.Duration(float64(time.Second) / perSec)
}

type nopWriter struct{}

func (nopWriter) Write(p []byte) (int, error) { return len(p), nil }

func (s *Server) routes() []Route {
	base := []Route{
		{
			Method: "GET", Path: "/healthz", Auth: "keine", Since: "M1",
			Summary: "Lebenszeichen für Reverse-Proxy und Überwachung. Verrät keine Konfiguration.",
			handler: func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
			},
		},
		{
			Method: "GET", Path: "/config", Auth: "keine", Since: "M1",
			Summary: "Client-Konfiguration: Servername, öffentliche Adresse und Versionen. Hier holt jeder Client alles, was nicht im Build steht (keine Geheimnisse). Ohne feste Adresse in der Konfiguration (Host-Modus) ist `public_base_url` die Adresse, unter der diese Anfrage eingegangen ist.",
			handler: func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, http.StatusOK, map[string]any{
					"server_name":     s.cfg.ServerName,
					"public_base_url": s.baseURL(r),
					"api_version":     buildinfo.APIVersion,
					"server_version":  buildinfo.Version,
					// Anrufe (Scheibe 6, Plan 5.1): Der Client braucht nur zu wissen, ob er den
					// Anruf-Knopf überhaupt zeigen soll (Medienserver gestartet?) und welche
					// ICE-Server er benutzen soll. In M1 gibt es keinen eigenen STUN/TURN — der
					// Medienserver ist selbst der einzige Endpunkt —, darum ist die Liste immer leer;
					// sie steht trotzdem schon im Vertrag, damit ein späterer Milestone sie nur noch
					// befüllen, nicht neu einführen muss.
					"calls_enabled": s.media != nil,
					"ice_servers":   []map[string]any{},
				})
			},
		},
		{
			Method: "GET", Path: "/.well-known/openspeakeasy/server", Auth: "keine", Since: "M1",
			Summary: "Erkennungsdokument: Clients und später andere Server erfahren hier, wer hinter einem Servernamen steckt, wo er erreichbar ist und mit welchem Schlüssel (`signing_key`, Ed25519) seine Ereignisse signiert sind.",
			handler: func(w http.ResponseWriter, r *http.Request) {
				doc := map[string]string{
					"server_name": s.cfg.ServerName,
					"base_url":    s.baseURL(r),
					"api_version": buildinfo.APIVersion,
				}
				if s.rooms != nil {
					// Mit diesem Schlüssel (Ed25519, Base64url) lassen sich die Signaturen der Ereignisse prüfen.
					doc["signing_key"] = base64.RawURLEncoding.EncodeToString(s.rooms.PublicKey())
				}
				writeJSON(w, http.StatusOK, doc)
			},
		},
	}
	all := append(append(append(base, s.routesAuth()...), s.routesRooms()...), append(s.routesAttachments(), s.routesWS()...)...)
	all = append(all, s.routesAdmin()...)
	all = append(all, s.routesE2E()...)
	all = append(all, s.routesE2EBackup()...)
	all = append(all, s.routesPairing()...)
	all = append(all, s.routesAgents()...)
	all = append(all, s.routesMCP()...)
	return append(all, s.routesMLS()...)
}

// Doc ist die für das Handbuch nötige Sicht auf eine Route.
type Doc struct{ Method, Path, Summary, Auth, Since string }

// Docs liefert alle Routen für die Dokumentationserzeugung.
func Docs() []Doc {
	var out []Doc
	for _, r := range NewServer(Deps{}).routes() {
		out = append(out, Doc{r.Method, r.Path, r.Summary, r.Auth, r.Since})
	}
	return out
}

// Handler baut den Router.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	for _, r := range s.routes() {
		mux.HandleFunc(r.Method+" "+r.Path, r.handler)
	}
	// GET/DELETE /mcp (MCP S1, Vertrag Abschnitt 2: "GET / DELETE → 405"): ein ServeMux-Pattern
	// "POST /mcp" matcht andere Methoden nicht (sie fielen sonst auf den Catch-all "/" der
	// Weboberfläche) — darum hier explizit, aber nicht in Docs()/routes(), die nur den
	// dokumentierten POST-Endpunkt kennen.
	mux.HandleFunc("GET /mcp", s.handleMCP)
	mux.HandleFunc("DELETE /mcp", s.handleMCP)
	// Unbekannte Pfade unter /api sind JSON-404, alles andere gehört der Weboberfläche.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "not_found", "Diesen Endpunkt gibt es nicht.")
	})
	mux.Handle("/", s.uiHandler())
	return s.secureHeaders(mux)
}

// Content-Security-Policy der Weboberfläche: nur eigene Skripte und Stile, keine fremden Quellen,
// keine Einbettung in fremde Seiten. Medienverbindungen (M1, später) kommen vom Server selbst.
const csp = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; " +
	"base-uri 'none'; form-action 'self'; frame-ancestors 'none'; object-src 'none'"

func (s *Server) secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(self), display-capture=(self), geolocation=()")
		if s.secure(r) {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		// Lese-Frist für den Rumpf (Prüfbericht A4): Ohne sie hält jede Anfrage, deren Rumpf nur tröpfelt, eine Verbindung
		// beliebig lange offen (ReadHeaderTimeout gilt nur für den Kopf). Normale Anfragen haben höchstens 16 KiB; Uploads
		// brauchen mehr Zeit (25 MiB über eine langsame Leitung). Die Echtzeit-Verbindung bekommt keine Frist, sie lebt
		// lange und prüft sich selbst mit Ping. (Gemessen: Auch mit Frist würde sie nicht getrennt, denn die
		// WebSocket-Bibliothek übernimmt die Verbindung und setzt die Fristen zurück. Die Ausnahme ist also Vorsicht,
		// kein nötiger Schutz, und ein Test dafür würde nichts beweisen.)
		if frist := readDeadline(r); frist > 0 {
			_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(frist))
		}
		// Programmschnittstellen nie zwischenspeichern; die Oberfläche setzt ihre eigenen Regeln.
		if !strings.HasPrefix(r.URL.Path, "/assets/") && r.URL.Path != "/" && !strings.HasSuffix(r.URL.Path, ".html") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// Lese-Fristen je Art der Anfrage (Variablen nur, damit ein Test sie verkürzen kann).
var (
	readTimeoutAPI    = 30 * time.Second // JSON-Anfragen (höchstens 16 KiB)
	readTimeoutUpload = 15 * time.Minute // Dateiupload (25 MiB); gilt für die ganze Übertragung, nicht je Bytes
)

// readDeadline liefert die Lese-Frist für den Rumpf dieser Anfrage; 0 heißt keine Frist.
func readDeadline(r *http.Request) time.Duration {
	switch {
	case r.URL.Path == "/api/v1/ws":
		return 0
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/v1/rooms/") && strings.HasSuffix(r.URL.Path, "/attachments"):
		return readTimeoutUpload
	case r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions:
		return 0 // kein Rumpf zu lesen
	}
	return readTimeoutAPI
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
