package main

import (
	"context"
	"log/slog"

	"openspeakeasy/internal/config"
	"openspeakeasy/internal/db"
	"openspeakeasy/internal/dbopen"
	"openspeakeasy/internal/pgmanaged"
)

// openDatabase verbindet sich mit der Datenbank. Ist SPEAKEASY_DATABASE_URL gesetzt, gilt das Verhalten
// wie bisher (fremde Datenbank). Ist sie leer, richtet speakeasyd eine eigene PostgreSQL-Instanz ein und
// betreibt sie (ADR 0011, Scheibe 1). Die zurückgegebene Instanz ist nil, wenn keine verwaltete
// Datenbank verwendet wird; stop (falls nicht nil) muss beim Beenden aufgerufen werden.
//
// Dünner Wrapper um internal/dbopen (dort liegt die eigentliche Logik), damit internal/setup
// (Einrichtungsassistent) dieselbe Funktion ohne Abhängigkeit von Paket main verwenden kann.
func openDatabase(ctx context.Context, cfg *config.Config, log *slog.Logger) (*db.DB, *pgmanaged.Instance, error) {
	return dbopen.Open(ctx, cfg.DatabaseURL, cfg.DataDir, cfg.PGBin, log)
}
