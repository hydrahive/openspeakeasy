package main

import (
	"context"
	"log/slog"

	"openspeakeasy/internal/config"
	"openspeakeasy/internal/db"
	"openspeakeasy/internal/pgmanaged"
)

// openDatabase verbindet sich mit der Datenbank. Ist SPEAKEASY_DATABASE_URL gesetzt, gilt das Verhalten
// wie bisher (fremde Datenbank). Ist sie leer, richtet speakeasyd eine eigene PostgreSQL-Instanz ein und
// betreibt sie (ADR 0011, Scheibe 1). Die zurückgegebene Instanz ist nil, wenn keine verwaltete
// Datenbank verwendet wird; stop (falls nicht nil) muss beim Beenden aufgerufen werden.
func openDatabase(ctx context.Context, cfg *config.Config, log *slog.Logger) (*db.DB, *pgmanaged.Instance, error) {
	if cfg.DatabaseURL != "" {
		d, err := db.Open(ctx, cfg.DatabaseURL)
		return d, nil, err
	}
	url, inst, err := pgmanaged.Open(ctx, pgmanaged.Config{DataDir: cfg.DataDir, PGBinSetting: cfg.PGBin, Log: log})
	if err != nil {
		return nil, nil, err
	}
	d, err := db.Open(ctx, url)
	if err != nil {
		_ = inst.Stop(ctx)
		return nil, nil, err
	}
	return d, inst, nil
}
