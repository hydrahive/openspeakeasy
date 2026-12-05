package db_test

import (
	"context"
	"errors"
	"strings"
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

// Die Migration 0003 darf eine Datenbank mit Ereignissen der alten Form nicht stillschweigend umbauen.
func TestMigration0003RefusesDatabaseWithOldEvents(t *testing.T) {
	ctx := context.Background()
	url := dbtest.NewSchema(t)
	d, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	// Stand vor Scheibe 3: nur die Migrationen 1 und 2
	if err := d.MigrateTo(ctx, 2); err != nil {
		t.Fatal(err)
	}
	// ein Ereignis der alten Form
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := d.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO users (username, display_name, password_hash, role) VALUES ('alt','Alt','x','owner')`)
	mustExec(`INSERT INTO rooms (room_id, name, visibility) VALUES ('!a:x.example.org','A','community')`)
	mustExec(`INSERT INTO events (room_pk, seq, event_id, sender_id, sender, device_id, type, content, enc, ts_ms, prev_hash, sig)
		SELECT r.id, 1, '$alt', u.id, '@alt:x.example.org', 'D0123456789abcdef', 'chat.message.v1', '{"body":"x"}', 'clear', 1, '', 'sig'
		FROM rooms r, users u LIMIT 1`)

	err = d.Migrate(ctx)
	if err == nil || !strings.Contains(err.Error(), "ADR 0005") || !strings.Contains(err.Error(), "neu anlegen") {
		t.Fatalf("Migration muss mit klarer Meldung abbrechen: %v", err)
	}
	// nichts wurde halb angewendet
	var n int
	if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'events' AND column_name = 'content_hash'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("Spalte content_hash darf nach dem Abbruch nicht existieren: %d %v", n, err)
	}
	// ohne Ereignisse geht die Migration durch
	mustExec(`DELETE FROM events`)
	if err := d.Migrate(ctx); err != nil {
		t.Fatalf("leere Ereignistabelle: %v", err)
	}
}
