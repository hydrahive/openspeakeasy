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

	"shipit-connect/internal/buildinfo"
	"shipit-connect/internal/config"
	"shipit-connect/internal/httpapi"
	"shipit-connect/internal/servername"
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
	log.Info("Start", "version", buildinfo.Version, "commit", buildinfo.Commit, "konfiguration", cfg.Redacted())

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           httpapi.New(cfg),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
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
