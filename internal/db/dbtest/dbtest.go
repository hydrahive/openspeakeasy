// Package dbtest stellt für Tests eine frische, isolierte Datenbank bereit: ein eigenes Schema
// in der Testdatenbank, migriert und nach dem Test wieder gelöscht. Nur für Tests gedacht.
package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"openspeakeasy/internal/db"
)

// EnvURL nennt die Umgebungsvariable mit der Adresse der Testdatenbank.
const EnvURL = "SPEAKEASY_TEST_DATABASE_URL"

// BaseURL liefert die Adresse der Testdatenbank oder beendet den Test mit einer Anleitung.
func BaseURL(t testing.TB) string {
	t.Helper()
	u := os.Getenv(EnvURL)
	if u == "" {
		t.Fatalf("%s ist nicht gesetzt. Die Tests brauchen eine Testdatenbank: `make test` startet sie automatisch (tools/devdb/devdb.sh).", EnvURL)
	}
	return u
}

// NewSchema legt ein frisches Schema an und liefert eine Datenbankadresse, die darauf zeigt.
func NewSchema(t testing.TB) string {
	t.Helper()
	base := BaseURL(t)
	var b [6]byte
	_, _ = rand.Read(b[:])
	schema := "t_" + hex.EncodeToString(b[:])
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatalf("Testdatenbank: %v", err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatalf("Schema anlegen: %v", err)
	}
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, _ = admin.Exec(c, "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	})
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

// New liefert eine migrierte Datenbank in einem frischen Schema.
func New(t testing.TB) *db.DB {
	t.Helper()
	url := NewSchema(t)
	ctx := context.Background()
	d, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return d
}
