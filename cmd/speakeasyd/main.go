// Befehl speakeasyd ist der Server von OpenSpeakeasy.
//
// Alle Einstellungen kommen aus Konfigurationsdatei und Umgebungsvariablen
// (Handbuch: Server → Konfigurationsreferenz). Es gibt keine eingebauten Adressen.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/blobs"
	"openspeakeasy/internal/buildinfo"
	"openspeakeasy/internal/config"
	"openspeakeasy/internal/e2e"
	"openspeakeasy/internal/httpapi"
	"openspeakeasy/internal/media"
	"openspeakeasy/internal/rooms"
	"openspeakeasy/internal/servername"
	"openspeakeasy/internal/webui"
)

func main() {
	os.Exit(run())
}

// run enthält die eigentliche Logik und liefert den Exit-Code als normalen Rückgabewert (statt
// os.Exit mitten im Ablauf aufzurufen). Begründung: os.Exit bricht sofort ab und überspringt ALLE
// defer-Anweisungen; bei einer verwalteten PostgreSQL-Instanz (ADR 0011) muss aber defer pg.Stop()
// in jedem Fall laufen, auch wenn ein späterer Schritt (Migration, Konten, Räume, ...) scheitert.
func run() int {
	check := flag.Bool("check-config", false, "Konfiguration prüfen und beenden (ohne etwas zu starten oder zu speichern)")
	version := flag.Bool("version", false, "Version ausgeben und beenden")
	flag.Parse()

	if *version {
		fmt.Printf("speakeasyd %s (%s), API %s\n", buildinfo.Version, buildinfo.Commit, buildinfo.APIVersion)
		return 0
	}

	environ := os.Environ()
	// Einrichtungsmodus (ADR 0011, Scheibe 2): Fehlt die Einrichtung (oder ist SPEAKEASY_SETUP=1 gesetzt), startet der
	// Assistent nur lokal. Nach erfolgreicher Einrichtung geht es mit der geschriebenen Konfigurationsdatei im selben
	// Prozess weiter. Unterbefehle (invite, …) und -check-config gehen nie in den Einrichtungsmodus.
	isCmdArg := len(os.Args) > 1 && os.Args[1] != "" && os.Args[1][0] != '-'
	if !*check && !isCmdArg && config.SetupNeeded(environ) {
		sctx, sstop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		path, code := runSetupMode(sctx, environ)
		sstop()
		if path == "" {
			return code
		}
		environ = withConfigFile(environ, path)
	}

	cfg, err := config.Load(environ)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Konfiguration ungültig:")
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if *check {
		fmt.Println("Konfiguration in Ordnung.")
		return 0
	}

	log := newLogger(cfg.LogLevel)
	first, err := servername.Pin(cfg.DataDir, cfg.ServerName)
	if err != nil {
		log.Error("Servername", "fehler", err)
		return 2
	}
	if first {
		log.Info("Servername festgeschrieben", "server_name", cfg.ServerName)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Ist ein Unterbefehl (invite, reset-password, ...) gemeint? Der entscheidet mit, ob eine
	// verwaltete PostgreSQL-Instanz am Ende gestoppt werden darf (siehe unten).
	isCommand := len(os.Args) > 1 && os.Args[1] != "" && os.Args[1][0] != '-'

	database, pg, err := openDatabase(ctx, cfg, log)
	if err != nil {
		log.Error("Datenbank", "fehler", err.Error())
		return 2
	}
	defer database.Close()
	if pg != nil {
		defer func() {
			// Der Server selbst (kein Unterbefehl) ist für die GESAMTE Lebensdauer seiner eigenen
			// PostgreSQL-Instanz verantwortlich und stoppt sie immer. Ein Unterbefehl wie `invite`
			// darf eine vorgefundene, bereits von einem laufenden Server betriebene Instanz dagegen
			// NICHT mitbeenden (würde den laufenden Server lahmlegen) - nur eine Instanz, die der
			// Befehl selbst gestartet hat (StartedHere), wird am Ende auch von ihm wieder gestoppt.
			if isCommand && !pg.StartedHere() {
				return
			}
			stopCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			if err := pg.Stop(stopCtx); err != nil {
				log.Error("PostgreSQL beenden", "fehler", err)
			}
		}()
	}

	if err := database.Migrate(ctx); err != nil {
		log.Error("Datenbank-Migration", "fehler", err)
		return 2
	}
	if _, err := database.PinServerName(ctx, cfg.ServerName); err != nil {
		log.Error("Servername in der Datenbank", "fehler", err)
		return 2
	}
	acc, err := accounts.New(database, accounts.Options{SessionTTL: time.Duration(cfg.SessionDays) * 24 * time.Hour})
	if err != nil {
		log.Error("Konten", "fehler", err)
		return 2
	}
	rms, err := rooms.New(ctx, database, cfg.ServerName)
	if err != nil {
		log.Error("Räume", "fehler", err)
		return 2
	}
	e2eSvc := e2e.New(database)
	store, err := blobs.NewFS(filepath.Join(cfg.DataDir, "anhaenge"))
	if err != nil {
		log.Error("Anhänge", "fehler", err)
		return 2
	}
	rms.SetBlobs(store)
	// Speicherkontingent je Konto und Mindest-Freispeicher (Prüfbericht M2).
	rms.SetAttachLimits(int64(cfg.AttachQuotaMB)<<20, uint64(cfg.AttachMinFreeMB)<<20)
	if isCommand {
		return runCommand(ctx, os.Args[1:], cfg, acc)
	}

	// Erst ab hier läuft der Server selbst (nicht nur ein Befehl wie `invite`): Jetzt lohnt sich die
	// Überwachung der eigenen PostgreSQL-Instanz auf einen Absturz im Betrieb. Begründung für das
	// Verhalten bei Absturz (speakeasyd beendet sich SELBST mit Fehler, statt intern neu zu starten):
	//   - systemd (Restart=on-failure) übernimmt den Neustart mit seiner eigenen, im Journal sichtbaren
	//     Backoff-Logik (RestartSec), statt dass speakeasyd eine zweite, weniger sichtbare Neustart-Logik
	//     mitbringen muss,
	//   - ein wiederholt abstürzendes PostgreSQL (Datenträger voll, Datenkorruption) soll NICHT zu einer
	//     Neustart-Schleife innerhalb eines einzelnen, scheinbar durchgehend laufenden speakeasyd-Prozesses
	//     führen, die kein Administrator als "der Dienst wurde neu gestartet" im Journal sieht,
	//   - der HTTP-Server kann ohne Datenbank ohnehin nichts Sinnvolles mehr tun (Login, Nachrichten,
	//     alles scheitert): ein lautloser Teilausfall ist schlechter als ein klar protokollierter Absturz.
	if pg != nil {
		stopWatch := pg.Watch(func(err error) {
			log.Error("PostgreSQL abgestürzt, beende speakeasyd", "fehler", err)
			os.Exit(1)
		})
		defer stopWatch()
	}

	// Medienserver (ADR 0010): bindet UDP und TCP auf dem Medienport. Ein belegter Port ist ein klarer Startfehler.
	msecret := rms.MediaSigningKey()
	msrv, err := media.New(media.Config{Port: cfg.MediaPort, PublicIPs: cfg.MediaPublicIPs, AllowLoopback: cfg.MediaAllowLoopback, Secret: msecret, Logger: log})
	if err != nil {
		log.Error("Medienserver", "fehler", err, "port", cfg.MediaPort)
		return 2
	}
	defer msrv.Close()
	mediaDep := &mediaAdapter{srv: msrv, secret: msecret}
	log.Info("Medienserver bereit", "port", msrv.Port())

	// TLS (ADR 0011, Scheibe 3): off/proxy liefern nil (unverändertes Verhalten, http.Server ohne
	// eigenes TLS); self liefert eine *tls.Config mit der eigenen lokalen Stelle (Teil A); acme liefert
	// eine *tls.Config mit einem autocert.Manager für ein öffentliches Zertifikat (Teil B). Ungültige
	// Kombinationen (z. B. acme ohne öffentliche Domain) bricht schon config.Load ab (Exit-Code 2).
	tset, err := buildTLSConfig(cfg)
	if err != nil {
		log.Error("TLS", "fehler", err)
		return 2
	}
	log.Info("Start", append([]any{"version", buildinfo.Version, "commit", buildinfo.Commit, "konfiguration", cfg.Redacted()}, tset.logArgs...)...)

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           httpapi.NewServer(httpapi.Deps{Config: cfg, Accounts: acc, Rooms: rms, E2E: e2eSvc, Log: log, UI: webui.FS(), Media: mediaDep}).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		TLSConfig:         tset.config,
	}
	go cleanupLoop(ctx, log, rms)
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	// http->https-Weiterleitung (SPEAKEASY_HTTP_LISTEN, Vorgabe 3): nur mit aktivem TLS sinnvoll (sonst
	// gäbe es kein https, auf das umgeleitet werden könnte).
	var redirectErrc <-chan error
	if cfg.HTTPListen != "" && tset.config != nil {
		redirectErrc = runHTTPRedirect(ctx, log, cfg.HTTPListen, listenPortOf(cfg.Listen), tset.acmeManager)
	}

	serveErrc := make(chan error, 1)
	go func() {
		if tset.config != nil {
			serveErrc <- srv.ListenAndServeTLS("", "")
		} else {
			serveErrc <- srv.ListenAndServe()
		}
	}()
	select {
	case err := <-serveErrc:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("Server beendet", "fehler", err)
			return 1
		}
	case err := <-redirectErrc:
		if err != nil {
			log.Error("http-Weiterleitung beendet", "fehler", err)
			return 1
		}
		// Die Weiterleitung ist sauber beendet (Shutdown durch ctx); auf den Hauptserver weiter warten.
		if err := <-serveErrc; err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("Server beendet", "fehler", err)
			return 1
		}
	}
	log.Info("Server sauber beendet")
	return 0
}

func newLogger(level string) *slog.Logger {
	var l slog.Level
	_ = l.UnmarshalText([]byte(level))
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: l}))
}

// cleanupLoop räumt Uploads auf, die nie an eine Nachricht gehängt wurden, und verwaiste Dateien (ADR 0009).
func cleanupLoop(ctx context.Context, log *slog.Logger, rms *rooms.Service) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		n, err := rms.CleanupOrphans(ctx, rooms.PendingTTL)
		if err != nil && ctx.Err() == nil {
			log.Error("Aufräumen der Anhänge", "fehler", err)
		} else if n > 0 {
			log.Info("Anhänge aufgeräumt", "entfernt", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// withConfigFile setzt SPEAKEASY_CONFIG_FILE auf path (ersetzt einen vorhandenen Eintrag) und entfernt
// SPEAKEASY_SETUP, damit der Normalbetrieb die vom Assistenten geschriebene Datei liest.
func withConfigFile(environ []string, path string) []string {
	out := make([]string, 0, len(environ)+1)
	for _, kv := range environ {
		if strings.HasPrefix(kv, config.ConfigFileEnv+"=") || strings.HasPrefix(kv, "SPEAKEASY_SETUP=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, config.ConfigFileEnv+"="+path)
}
