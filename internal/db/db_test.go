package db_test

import (
	"context"
	"errors"
	"testing"

	"shipit-connect/internal/db"
	"shipit-connect/internal/db/dbtest"
)

func TestMigrateIdempotentAndChecksum(t *testing.T) {
	d := dbtest.New(t)
	ctx := context.Background()
	if err := d.Migrate(ctx); err != nil {
		t.Fatalf("zweites Migrate muss ohne Wirkung sein: %v", err)
	}
	var n int
	if err := d.Pool.QueryRow(ctx, "SELECT count(*) FROM schema_migrations").Scan(&n); err != nil || n < 1 {
		t.Fatalf("schema_migrations: %d %v", n, err)
	}
	// Veränderte Prüfsumme muss auffallen
	if _, err := d.Pool.Exec(ctx, "UPDATE schema_migrations SET checksum = 'x' WHERE version = 1"); err != nil {
		t.Fatal(err)
	}
	if err := d.Migrate(ctx); err == nil {
		t.Fatal("veränderte Migration muss erkannt werden")
	}
	// Unbekannte neuere Migration in der Datenbank
	_, _ = d.Pool.Exec(ctx, "UPDATE schema_migrations SET checksum = (SELECT checksum FROM schema_migrations WHERE version = 1) WHERE version = 1")
	if _, err := d.Pool.Exec(ctx, "INSERT INTO schema_migrations (version, name, checksum) VALUES (999, 'zukunft', 'y')"); err != nil {
		t.Fatal(err)
	}
	if err := d.Migrate(ctx); err == nil {
		t.Fatal("Datenbank einer neueren Version muss erkannt werden")
	}
}

func TestPinServerName(t *testing.T) {
	d := dbtest.New(t)
	ctx := context.Background()
	first, err := d.PinServerName(ctx, "a.example.org")
	if err != nil || !first {
		t.Fatalf("erster Aufruf: %v %v", first, err)
	}
	first, err = d.PinServerName(ctx, "a.example.org")
	if err != nil || first {
		t.Fatalf("zweiter Aufruf: %v %v", first, err)
	}
	if _, err := d.PinServerName(ctx, "b.example.org"); !errors.Is(err, db.ErrServerNameChanged) {
		t.Fatalf("anderer Name muss ErrServerNameChanged liefern: %v", err)
	}
}
