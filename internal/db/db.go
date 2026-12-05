// Package db kapselt die Verbindung zu PostgreSQL und die Schema-Migrationen.
package db

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// ErrServerNameChanged wird geliefert, wenn die Datenbank zu einem anderen Servernamen gehört.
var ErrServerNameChanged = errors.New("die Datenbank gehört zu einem anderen Servernamen")

// DB ist die Verbindung zur Datenbank.
type DB struct{ Pool *pgxpool.Pool }

// Open verbindet und prüft die Verbindung. Die Adresse kommt aus der Konfiguration.
func Open(ctx context.Context, url string) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("Datenbankadresse ungültig: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("Datenbank nicht erreichbar: %w", err)
	}
	return &DB{Pool: pool}, nil
}

// Close schließt alle Verbindungen.
func (d *DB) Close() { d.Pool.Close() }

// advisoryKey sperrt gleichzeitige Migrationen mehrerer Serverprozesse.
const advisoryKey = 7_410_258_963

type migration struct {
	version  int
	name     string
	sql      string
	checksum string
}

func loadMigrations() ([]migration, error) {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return nil, err
	}
	var out []migration
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, ".sql") {
			continue
		}
		num, _, ok := strings.Cut(n, "_")
		v, err := strconv.Atoi(num)
		if !ok || err != nil {
			return nil, fmt.Errorf("Migration %q: Name muss mit einer Nummer und _ beginnen", n)
		}
		b, err := migrationFS.ReadFile("migrations/" + n)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(b)
		out = append(out, migration{v, n, string(b), hex.EncodeToString(sum[:])})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	for i := 1; i < len(out); i++ {
		if out[i].version == out[i-1].version {
			return nil, fmt.Errorf("Migrationsnummer %d doppelt", out[i].version)
		}
	}
	return out, nil
}

// Migrate wendet alle noch nicht angewendeten Migrationen an. Bereits angewendete Migrationen
// dürfen nicht verändert werden (Prüfsumme); Änderungen am Schema sind immer neue Dateien.
func (d *DB) Migrate(ctx context.Context) error { return d.MigrateTo(ctx, 0) }

// MigrateTo wendet Migrationen bis einschließlich der Version max an (0 = alle). Nur für Tests gedacht,
// die einen älteren Stand der Datenbank herstellen müssen; der Server ruft Migrate.
func (d *DB) MigrateTo(ctx context.Context, max int) error {
	ms, err := loadMigrations()
	if err != nil {
		return err
	}
	if max > 0 {
		var keep []migration
		for _, m := range ms {
			if m.version <= max {
				keep = append(keep, m)
			}
		}
		ms = keep
	}
	conn, err := d.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", advisoryKey); err != nil {
		return err
	}
	defer func() { _, _ = conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", advisoryKey) }()

	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version int PRIMARY KEY, name text NOT NULL, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	applied := map[int]string{}
	rows, err := conn.Query(ctx, "SELECT version, checksum FROM schema_migrations")
	if err != nil {
		return err
	}
	for rows.Next() {
		var v int
		var c string
		if err := rows.Scan(&v, &c); err != nil {
			rows.Close()
			return err
		}
		applied[v] = c
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	known := map[int]bool{}
	for _, m := range ms {
		known[m.version] = true
	}
	for v := range applied {
		if !known[v] {
			return fmt.Errorf("die Datenbank enthält Migration %d, die dieser Server nicht kennt (Datenbank stammt von einer neueren Version)", v)
		}
	}
	for _, m := range ms {
		if c, ok := applied[m.version]; ok {
			if c != m.checksum {
				return fmt.Errorf("Migration %s wurde nach dem Anwenden verändert (Prüfsumme weicht ab); Schemaänderungen gehören in eine neue Datei", m.name)
			}
			continue
		}
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, m.sql); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("Migration %s fehlgeschlagen: %w", m.name, err)
		}
		if _, err := tx.Exec(ctx, "INSERT INTO schema_migrations (version, name, checksum) VALUES ($1, $2, $3)", m.version, m.name, m.checksum); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

// PinServerName hält den Servernamen in der Datenbank fest. Das ergänzt identity.json im
// Datenverzeichnis: Wird eine Datenbank dieses Servers unter anderem Namen betrieben (oder eine
// fremde Datenbank angebunden), startet der Server nicht.
func (d *DB) PinServerName(ctx context.Context, name string) (first bool, err error) {
	tag, err := d.Pool.Exec(ctx, "INSERT INTO server_meta (key, value) VALUES ('server_name', $1) ON CONFLICT (key) DO NOTHING", name)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 1 {
		return true, nil
	}
	var got string
	if err := d.Pool.QueryRow(ctx, "SELECT value FROM server_meta WHERE key = 'server_name'").Scan(&got); err != nil {
		return false, err
	}
	if got != name {
		return false, fmt.Errorf("%w: gespeichert %q, konfiguriert %q", ErrServerNameChanged, got, name)
	}
	return false, nil
}

// IsUniqueViolation erkennt Verstöße gegen eindeutige Schlüssel.
func IsUniqueViolation(err error) bool {
	var pe interface{ SQLState() string }
	return errors.As(err, &pe) && pe.SQLState() == "23505"
}

// IsCheckViolation erkennt Verstöße gegen CHECK-Bedingungen.
func IsCheckViolation(err error) bool {
	var pe interface{ SQLState() string }
	return errors.As(err, &pe) && pe.SQLState() == "23514"
}

// ErrNoRows ist pgx.ErrNoRows, damit Aufrufer pgx nicht direkt importieren müssen.
var ErrNoRows = pgx.ErrNoRows
