package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"openspeakeasy/internal/config"
	"openspeakeasy/internal/setup"
	"openspeakeasy/internal/webui"
)

// runSetupMode betreibt den Einrichtungsassistenten (ADR 0011, Scheibe 2): nur auf einer Loopback-Adresse,
// geschützt durch einen einmaligen Code aus dem Protokoll. Nach erfolgreicher Einrichtung liefert die Funktion
// den Pfad der geschriebenen Konfigurationsdatei; run() lädt sie und startet im selben Prozess den Normalbetrieb.
// Ein leerer Pfad mit Exit-Code bedeutet: abgebrochen (Signal) oder Fehler.
func runSetupMode(ctx context.Context, environ []string) (string, int) {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	listen := config.SetupListenAddr(environ)
	if err := checkLoopbackListen(listen); err != nil {
		log.Error("Einrichtungsmodus", "fehler", err)
		return "", 2
	}
	envMap := map[string]string{}
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok {
			envMap[k] = v
		}
	}
	finished := make(chan setup.Result, 1)
	svc, err := setup.New(setup.Options{
		Listen:     listen,
		DataDir:    envMap["SPEAKEASY_DATA_DIR"],
		ConfigPath: envMap[config.ConfigFileEnv],
		Log:        log,
		OnFinished: func(r setup.Result) { finished <- r },
	})
	if err != nil {
		log.Error("Einrichtungsmodus", "fehler", err)
		return "", 2
	}

	mux := setupMux(svc.Handler(), webui.FS())

	ln, err := net.Listen("tcp", listen)
	if err != nil {
		log.Error("Einrichtungsmodus: Adresse belegt oder nicht nutzbar", "adresse", listen, "fehler", err)
		return "", 2
	}
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second}

	// Der Code ist das einzige Geheimnis, das je im Protokoll steht: Er gilt nur für diesen Lauf und nur
	// lokal, und ohne ihn kann niemand etwas einrichten.
	_, port, _ := net.SplitHostPort(listen)
	fmt.Fprintf(os.Stderr, "\n  OpenSpeakeasy ist noch nicht eingerichtet.\n"+
		"  Öffne im Browser:  http://%s/#/einrichtung\n"+
		"  Einrichtungscode:  %s\n"+
		"  Auf einem entfernten Server zuerst einen Tunnel öffnen:  ssh -L %s:%s benutzer@server\n\n",
		listen, svc.Code(), port, listen)
	log.Info("Einrichtungsmodus", "adresse", listen)

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	shutdown := func() {
		// Großzügig: Shutdown wartet auf den finish-Handler, der eine eigene PostgreSQL-Instanz noch stoppt
		// (pg_ctl -t 60). Erst danach darf der Normalbetrieb sie neu starten.
		c, cancel := context.WithTimeout(context.Background(), 75*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}
	select {
	case r := <-finished:
		// Die Antwort an den Browser ist schon geschrieben; kurz warten, damit sie sicher ankommt.
		time.Sleep(300 * time.Millisecond)
		shutdown()
		log.Info("Einrichtung abgeschlossen, wechsle in den Normalbetrieb", "konfiguration", r.ConfigPath)
		return r.ConfigPath, 0
	case <-ctx.Done():
		shutdown()
		return "", 0
	case err := <-errc:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("Einrichtungsmodus beendet", "fehler", err)
			return "", 1
		}
		return "", 0
	}
}

// checkLoopbackListen erlaubt den Einrichtungsmodus nur auf einer Loopback-Adresse (IPv4 oder IPv6) oder localhost.
// Eine Einrichtung über das Netz würde jedem, der den Code mitliest oder errät, den Server übergeben.
func checkLoopbackListen(listen string) error {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("SPEAKEASY_SETUP_LISTEN %q ist keine Adresse:Port: %w", listen, err)
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("SPEAKEASY_SETUP_LISTEN %q: Der Einrichtungsmodus lauscht nur auf einer Loopback-Adresse der eigenen Maschine (siehe Standardwert in der Konfigurationsreferenz). Auf einem entfernten Server einen SSH-Tunnel verwenden", listen)
	}
	return nil
}

// setupUI liefert den eingebetteten Web-Client aus (wie httpapi.uiHandler, ohne Server-Abhängigkeiten).
func setupUI(ui fs.FS) http.Handler {
	if ui == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte("OpenSpeakeasy ist noch nicht eingerichtet. Dieses Programm wurde ohne Weboberfläche gebaut; die Einrichtung geht dann nur über die Schnittstelle /api/v1/setup/ (Handbuch: Server installieren).\n"))
		})
	}
	files := http.FileServerFS(ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(ui, p); err != nil {
			if path.Ext(p) != "" {
				http.NotFound(w, r)
				return
			}
			r.URL.Path = "/"
		}
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})
}

// setupMux baut die Routen des Einrichtungsmodus: Setup-Schnittstelle, 503 für alle anderen Schnittstellen,
// /healthz mit Status "setup" und die Weboberfläche.
func setupMux(setupAPI http.Handler, ui fs.FS) *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle("/api/v1/setup/", setupAPI)
	mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"code":"setup_required","message":"Der Server ist noch nicht eingerichtet."}}` + "\n"))
	})
	// /healthz meldet im Einrichtungsmodus ausdrücklich „setup“ mit 503. Ohne diese Route lieferte die Weboberfläche
	// hier index.html mit 200, und der Assistent hielt den Server nach finish sofort für bereit, obwohl der Wechsel in
	// den Normalbetrieb noch lief (auf langsamen Rechnern landete die Anmeldung dann noch im Einrichtungsmodus).
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"status":"setup"}` + "\n"))
	})
	mux.Handle("/", setupUI(ui))
	return mux
}
