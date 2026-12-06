// Package dbopen öffnet die Datenbank je nach Konfiguration: eine fremde (SPEAKEASY_DATABASE_URL
// gesetzt) oder eine vom Server selbst verwaltete PostgreSQL-Instanz (ADR 0011, Scheibe 1). Eigenes
// Paket, damit sowohl cmd/speakeasyd (Normalbetrieb, Admin-Befehle) als auch internal/setup
// (Einrichtungsassistent, Prüfbericht „finish“) dieselbe Logik verwenden.
package dbopen

import (
	"context"
	"log/slog"

	"openspeakeasy/internal/db"
	"openspeakeasy/internal/pgmanaged"
)

// Open verbindet sich mit der Datenbank. Ist databaseURL gesetzt, gilt das Verhalten wie bisher
// (fremde Datenbank). Ist sie leer, richtet dieser Aufruf eine eigene PostgreSQL-Instanz ein und
// betreibt sie (ADR 0011, Scheibe 1). Die zurückgegebene Instanz ist nil, wenn keine verwaltete
// Datenbank verwendet wird; inst.Stop (falls nicht nil) muss beim Beenden aufgerufen werden.
func Open(ctx context.Context, databaseURL, dataDir, pgBinSetting string, log *slog.Logger) (*db.DB, *pgmanaged.Instance, error) {
	if databaseURL != "" {
		d, err := db.Open(ctx, databaseURL)
		return d, nil, err
	}
	url, inst, err := pgmanaged.Open(ctx, pgmanaged.Config{DataDir: dataDir, PGBinSetting: pgBinSetting, Log: log})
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
