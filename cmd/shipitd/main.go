// Befehl shipitd ist der Server von shipit-connect.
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
	"syscall"
	"time"

	"shipit-connect/internal/accounts"
	"shipit-connect/internal/buildinfo"
	"shipit-connect/internal/config"
	"shipit-connect/internal/db"
	"shipit-connect/internal/httpapi"
	"shipit-connect/internal/rooms"
	"shipit-connect/internal/servername"
	"shipit-connect/internal/webui"
)

func main() {
	check := flag.Bool("check-config", false, "Konfiguration prüfen und beenden (ohne etwas zu starten oder zu speichern)")
	version := flag.Bool("version", false, "Version ausgeben und beenden")
	flag.Parse()

	if *version {
		fmt.Printf("shipitd %s (%s), API %s\n", buildinfo.Version, buildinfo.Commit, buildinfo.APIVersion)
		return
	}

	cfg, err := config.Load(os.Environ())
	if err != nil {
		fmt.Fprintln(os.Stderr, "Konfiguration ungültig:")
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if *check {
		fmt.Println("Konfiguration in Ordnung.")
		return
	}

	log := newLogger(cfg.LogLevel)
	first, err := servername.Pin(cfg.DataDir, cfg.ServerName)
	if err != nil {
		log.Error("Servername", "fehler", err)
		os.Exit(2)
	}
	if first {
		log.Info("Servername festgeschrieben", "server_name", cfg.ServerName)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	database, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("Datenbank", "fehler", err.Error())
		os.Exit(2)
	}
	defer database.Close()
	if err := database.Migrate(ctx); err != nil {
		log.Error("Datenbank-Migration", "fehler", err)
		os.Exit(2)
	}
	if _, err := database.PinServerName(ctx, cfg.ServerName); err != nil {
		log.Error("Servername in der Datenbank", "fehler", err)
		os.Exit(2)
	}
	acc, err := accounts.New(database, accounts.Options{SessionTTL: time.Duration(cfg.SessionDays) * 24 * time.Hour})
	if err != nil {
		log.Error("Konten", "fehler", err)
		os.Exit(2)
	}
	rms, err := rooms.New(ctx, database, cfg.ServerName)
	if err != nil {
		log.Error("Räume", "fehler", err)
		os.Exit(2)
	}
	if len(os.Args) > 1 && os.Args[1] != "" && os.Args[1][0] != '-' {
		os.Exit(runCommand(ctx, os.Args[1:], cfg, acc))
	}
	log.Info("Start", "version", buildinfo.Version, "commit", buildinfo.Commit, "konfiguration", cfg.Redacted())

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           httpapi.NewServer(httpapi.Deps{Config: cfg, Accounts: acc, Rooms: rms, Log: log, UI: webui.FS()}).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("Server beendet", "fehler", err)
		os.Exit(1)
	}
	log.Info("Server sauber beendet")
}

func newLogger(level string) *slog.Logger {
	var l slog.Level
	_ = l.UnmarshalText([]byte(level))
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: l}))
}
