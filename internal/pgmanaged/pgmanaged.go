// Package pgmanaged richtet bei Bedarf ein eigenes, vom Server betriebenes PostgreSQL ein
// (ADR 0011, Scheibe 1). Es wird nur verwendet, wenn SPEAKEASY_DATABASE_URL NICHT gesetzt ist.
//
// Eigenschaften:
//   - nur über einen Unix-Socket erreichbar (kein TCP-Port, kein Passwort),
//   - Datenordner unter <SPEAKEASY_DATA_DIR>/pg/data,
//   - Erststart per initdb, danach Start/Stopp über pg_ctl,
//   - Versionsprüfung: PG_VERSION im Datenordner muss zur Hauptversion der gefundenen
//     Programme passen, sonst verweigert der Server den Start (keine automatische Migration).
package pgmanaged

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// DBUser ist der feste Datenbankbenutzer der verwalteten Instanz (auch Name der Datenbank).
const DBUser = "speakeasy"

// DBName ist der Name der angelegten Datenbank.
const DBName = "speakeasy"

// socketFileLen ist die Länge von "/.s.PGSQL.5432" (der Dateiname, den PostgreSQL im
// Socket-Verzeichnis anlegt). PostgreSQL begrenzt den GESAMTEN Pfad (Verzeichnis + Dateiname)
// auf 107 Byte (gemessene Fehlermeldung: "Unix-domain socket path ... is too long (maximum 107 bytes)").
const socketFileLen = len("/.s.PGSQL.5432")

// maxSocketPathLen ist die von PostgreSQL gemessene Grenze für den GESAMTEN Socket-Pfad.
const maxSocketPathLen = 107

// Instance verwaltet eine eigene PostgreSQL-Instanz.
type Instance struct {
	bin     string // Ordner mit initdb, pg_ctl, postgres, psql, createdb
	dataDir string // <SPEAKEASY_DATA_DIR>/pg/data
	sockDir string // kurzer Pfad für den Unix-Socket
	logFile string
	pgMajor int
	log     Logger
	// startedHere ist wahr, wenn DIESER Open()-Aufruf den postmaster tatsächlich gestartet hat
	// (statt eine bereits laufende Instanz vorzufinden). Admin-Befehle (invite, reset-password), die
	// neben einem laufenden Server aufgerufen werden, dürfen eine vorgefundene, von anderswo gestartete
	// Instanz NICHT beenden - sonst würde `speakeasyd invite` den Datenbankserver des laufenden speakeasyd
	// mit abschießen. Der Server selbst (main.go) ruft Stop() dagegen immer auf, unabhängig von diesem
	// Flag: Er ist für die gesamte Lebensdauer der eigenen PostgreSQL-Instanz verantwortlich.
	startedHere bool
}

// StartedHere sagt, ob dieser Open()-Aufruf den postmaster selbst gestartet hat (gegenüber: er lief
// schon, zum Beispiel weil ein Server-Prozess ihn betreibt oder ein harter Abbruch ihn überleben
// ließ). Admin-Befehle nutzen das, um zu entscheiden, ob sie die Instanz am Ende selbst stoppen
// dürfen (siehe Instance.startedHere).
func (i *Instance) StartedHere() bool { return i.startedHere }

// Logger ist die kleine Schnittstelle, die dieses Paket zum Protokollieren braucht (passt zu slog.Logger).
type Logger interface {
	Info(msg string, args ...any)
	Warn(msg string, args ...any)
	Error(msg string, args ...any)
}

// ErrProgramsNotFound wird geliefert, wenn keine PostgreSQL-Programme gefunden wurden.
var ErrProgramsNotFound = errors.New("PostgreSQL-Programme nicht gefunden")

// FindBin sucht die PostgreSQL-Programme in dieser Reihenfolge:
//  1. SPEAKEASY_PGBIN (explizite Einstellung, wenn nicht leer)
//  2. <Ordner der laufenden Programmdatei>/pgsql/bin
//  3. /usr/lib/postgresql/<höchste Version>/bin
//
// Geprüft wird jeweils, ob darin "pg_ctl" ausführbar liegt.
func FindBin(pgbinSetting string) (string, error) {
	kandidaten := []string{}
	if pgbinSetting != "" {
		kandidaten = append(kandidaten, pgbinSetting)
	} else {
		if exe, err := os.Executable(); err == nil {
			kandidaten = append(kandidaten, filepath.Join(filepath.Dir(exe), "pgsql", "bin"))
		}
		if best := hoechsteDebianVersion("/usr/lib/postgresql"); best != "" {
			kandidaten = append(kandidaten, filepath.Join("/usr/lib/postgresql", best, "bin"))
		}
	}
	for _, k := range kandidaten {
		if istAusfuehrbar(filepath.Join(k, "pg_ctl")) {
			return k, nil
		}
	}
	if pgbinSetting != "" {
		return "", fmt.Errorf("%w: SPEAKEASY_PGBIN=%q enthält kein ausführbares pg_ctl. Prüfe den Pfad oder lass SPEAKEASY_PGBIN weg, damit der Server selbst sucht", ErrProgramsNotFound, pgbinSetting)
	}
	return "", fmt.Errorf(`%w: weder neben der Programmdatei (Ordner "pgsql/bin") noch unter /usr/lib/postgresql/*/bin.
Entweder PostgreSQL über die Paketverwaltung installieren (z. B. "apt install postgresql") und SPEAKEASY_PGBIN auf den
Ordner mit den Programmen (initdb, pg_ctl, postgres, psql, createdb) setzen, oder SPEAKEASY_DATABASE_URL auf eine
selbst betriebene Datenbank setzen, dann betreibt speakeasyd keine eigene PostgreSQL-Instanz`, ErrProgramsNotFound)
}

func istAusfuehrbar(p string) bool {
	fi, err := os.Stat(p)
	if err != nil || fi.IsDir() {
		return false
	}
	return fi.Mode()&0o111 != 0
}

var debianVerRE = regexp.MustCompile(`^[0-9]+$`)

// hoechsteDebianVersion liefert den größten numerischen Unterordnernamen von base (z. B. "18" aus
// /usr/lib/postgresql/18/bin), oder "" wenn keiner existiert.
func hoechsteDebianVersion(base string) string {
	entries, err := os.ReadDir(base)
	if err != nil {
		return ""
	}
	var versions []int
	byNum := map[int]string{}
	for _, e := range entries {
		if !e.IsDir() || !debianVerRE.MatchString(e.Name()) {
			continue
		}
		n, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		versions = append(versions, n)
		byNum[n] = e.Name()
	}
	if len(versions) == 0 {
		return ""
	}
	sort.Ints(versions)
	return byNum[versions[len(versions)-1]]
}

// majorVersion liest die Hauptversion der Programme über "pg_ctl --version" (Beispiel-Ausgabe:
// "pg_ctl (PostgreSQL) 18.6"). PostgreSQL ab Version 10 verwendet eine einteilige Hauptversion.
func majorVersion(bin string) (int, error) {
	out, err := exec.Command(filepath.Join(bin, "pg_ctl"), "--version").Output()
	if err != nil {
		return 0, fmt.Errorf("pg_ctl --version: %w", err)
	}
	fields := strings.Fields(string(out))
	if len(fields) == 0 {
		return 0, fmt.Errorf("unerwartete Ausgabe von pg_ctl --version: %q", out)
	}
	verStr := fields[len(fields)-1]
	major := verStr
	if i := strings.IndexByte(verStr, '.'); i >= 0 {
		major = verStr[:i]
	}
	n, err := strconv.Atoi(major)
	if err != nil {
		return 0, fmt.Errorf("Version %q nicht lesbar aus %q", verStr, out)
	}
	return n, nil
}

// SocketDir wählt ein möglichst kurzes Verzeichnis für den Unix-Socket:
//
//  1. $XDG_RUNTIME_DIR/speakeasy-pg-<Kennung> (kurz, flüchtig, pro Benutzer, von systemd beim
//     Login/Dienststart angelegt) — bevorzugt, wenn gesetzt und kurz genug. Die Kennung (8 Hex-Zeichen
//     aus dem Datenverzeichnis) trennt mehrere Server desselben Benutzers: Jede Instanz lauscht auf
//     .s.PGSQL.5432, ein gemeinsamer Ordner ließe die zweite Instanz am Socket scheitern.
//  2. sonst <SPEAKEASY_DATA_DIR>/pg/s.
//
// In beiden Fällen wird die resultierende Länge geprüft (siehe CheckSocketDir); ist sie zu lang,
// liefert diese Funktion KEINEN Fehler (das macht erst CheckSocketDir), sondern nur den Kandidaten.
//
// Begründung für die Reihenfolge: $XDG_RUNTIME_DIR (häufig /run/user/<uid>) ist auf jedem
// systemd-System kurz und existiert schon; das Datenverzeichnis liegt dagegen oft unter einem
// langen, vom Betreiber gewählten Pfad (z. B. /var/lib/speakeasy oder, schlimmer, ein tief
// verschachtelter Pfad). Wir bevorzugen also die kurze, garantiert vorhandene Variante und fallen
// nur zurück, wenn sie fehlt (kein systemd, lokaler Testlauf ohne Runtime-Verzeichnis).
func SocketDir(dataDir string) string {
	if rt := os.Getenv("XDG_RUNTIME_DIR"); rt != "" {
		cand := filepath.Join(rt, "speakeasy-pg-"+dirKey(dataDir))
		if len(cand)+socketFileLen <= maxSocketPathLen {
			return cand
		}
	}
	return filepath.Join(dataDir, "pg", "s")
}

// dirKey liefert eine kurze, stabile Kennung des Datenverzeichnisses (erste 8 Hex-Zeichen von SHA-256 des
// absoluten Pfads). Derselbe Ordner ergibt bei jedem Start denselben Socket-Pfad.
func dirKey(dataDir string) string {
	if abs, err := filepath.Abs(dataDir); err == nil {
		dataDir = abs
	}
	sum := sha256.Sum256([]byte(dataDir))
	return hex.EncodeToString(sum[:4])
}

// CheckSocketDir prüft, ob der Socket-Pfad innerhalb der 107-Byte-Grenze von PostgreSQL bleibt,
// und liefert sonst eine klare deutsche Fehlermeldung mit Lösungsvorschlag.
func CheckSocketDir(dir string) error {
	full := filepath.Join(dir, ".s.PGSQL.5432")
	if len(full) <= maxSocketPathLen {
		return nil
	}
	return fmt.Errorf(
		"Socket-Pfad zu lang: %q wäre %d Byte lang, PostgreSQL erlaubt höchstens %d Byte für den "+
			"Unix-Socket-Pfad (Datei %s). Abhilfe: SPEAKEASY_DATA_DIR an einen kürzeren Pfad verschieben, "+
			"oder $XDG_RUNTIME_DIR auf ein kürzeres Verzeichnis setzen (z. B. in der systemd-Einheit "+
			"RuntimeDirectory=speakeasy setzen, das ergibt /run/speakeasy), oder eine eigene Datenbank über "+
			"SPEAKEASY_DATABASE_URL betreiben",
		full, len(full), maxSocketPathLen, filepath.Base(full))
}

// Config sind die Einstellungen für eine verwaltete Instanz.
type Config struct {
	DataDir      string // SPEAKEASY_DATA_DIR
	PGBinSetting string // SPEAKEASY_PGBIN, kann leer sein
	Log          Logger
}

// url liefert die Verbindungsadresse (Schema postgres) für den Unix-Socket, ohne Passwort, Benutzer DBUser.
func url(sockDir string) string {
	// pgx akzeptiert "host" als Query-Parameter für einen Unix-Socket-Pfad.
	return fmt.Sprintf("postgres://%s@/%s?host=%s", DBUser, DBName, sockDir)
}

// Open richtet die Instanz ein (falls nötig) und startet sie, falls sie nicht schon läuft.
// Liefert die fertige Verbindungsadresse (für db.Open) und die Instanz zum späteren Stop.
func Open(ctx context.Context, cfg Config) (string, *Instance, error) {
	log := cfg.Log
	if log == nil {
		log = nopLogger{}
	}
	bin, err := FindBin(cfg.PGBinSetting)
	if err != nil {
		return "", nil, err
	}
	major, err := majorVersion(bin)
	if err != nil {
		return "", nil, fmt.Errorf("PostgreSQL-Version nicht ermittelbar (%s): %w", bin, err)
	}
	dataDir := filepath.Join(cfg.DataDir, "pg", "data")
	sockDir := SocketDir(cfg.DataDir)
	if err := CheckSocketDir(sockDir); err != nil {
		return "", nil, err
	}

	inst := &Instance{bin: bin, dataDir: dataDir, sockDir: sockDir, logFile: filepath.Join(cfg.DataDir, "pg", "server.log"), pgMajor: major, log: log}

	if _, err := os.Stat(filepath.Join(dataDir, "PG_VERSION")); err != nil {
		if !os.IsNotExist(err) {
			return "", nil, fmt.Errorf("Datenordner %s: %w", dataDir, err)
		}
		if err := inst.initdb(); err != nil {
			return "", nil, err
		}
	} else {
		if err := inst.checkVersion(); err != nil {
			return "", nil, err
		}
	}

	// $XDG_RUNTIME_DIR existiert zwar manchmal (Umgebungsvariable gesetzt), ist aber nicht immer
	// beschreibbar (z. B. ein fremdes Runtime-Verzeichnis, Testumgebung ohne eigene systemd-Sitzung).
	// In diesem Fall fällt die Einrichtung auf <data>/pg/s zurück, statt mit einer verwirrenden
	// Berechtigungsmeldung abzubrechen. SocketDir() selbst hat den XDG-Pfad schon bevorzugt, wenn er
	// kurz genug war; hier wird nur geprüft, ob er auch tatsächlich nutzbar ist.
	if err := os.MkdirAll(sockDir, 0o700); err != nil {
		fallback := filepath.Join(cfg.DataDir, "pg", "s")
		if sockDir != fallback {
			if ferr := CheckSocketDir(fallback); ferr != nil {
				return "", nil, fmt.Errorf("Socket-Verzeichnis %s nicht nutzbar (%w), und der Rückfallpfad ist zu lang: %v", sockDir, err, ferr)
			}
			if ferr := os.MkdirAll(fallback, 0o700); ferr != nil {
				return "", nil, fmt.Errorf("Socket-Verzeichnis %s nicht nutzbar (%w), Rückfallpfad %s auch nicht: %v", sockDir, err, fallback, ferr)
			}
			log.Warn("Socket-Verzeichnis nicht nutzbar, verwende Rückfall im Datenverzeichnis", "versucht", sockDir, "verwendet", fallback, "fehler", err)
			sockDir = fallback
			inst.sockDir = fallback
		} else {
			return "", nil, fmt.Errorf("Socket-Verzeichnis %s: %w", sockDir, err)
		}
	}
	if err := os.Chmod(sockDir, 0o700); err != nil {
		return "", nil, fmt.Errorf("Socket-Verzeichnis %s: Rechte setzen: %w", sockDir, err)
	}

	if err := inst.start(ctx); err != nil {
		return "", nil, err
	}

	if err := inst.ensureDatabase(ctx); err != nil {
		_ = inst.Stop(ctx)
		return "", nil, err
	}

	// Socket-Pfad für andere Werkzeuge hinterlegen, die nicht speakeasyd selbst sind (vor allem
	// deploy/backup/speakeasy-backup.sh): Ohne SPEAKEASY_DATABASE_URL muss das Sicherungsskript wissen, wo
	// der aktuelle Socket liegt. $XDG_RUNTIME_DIR kann sich zwischen Starts ändern (z. B. verschiedene
	// systemd-Sitzungen), darum steht der tatsächlich verwendete Pfad hier und nicht nur in der Doku.
	if werr := os.WriteFile(SocketFile(cfg.DataDir), []byte(sockDir+"\n"), 0o600); werr != nil {
		log.Warn("Socket-Pfad-Datei nicht geschrieben (Sicherungsskript muss den Pfad dann selbst ermitteln)", "fehler", werr)
	}

	return url(sockDir), inst, nil
}

// SocketFile liefert den Pfad der kleinen Datei, in der Open() den zuletzt verwendeten Socket-Pfad
// hinterlegt (für deploy/backup/speakeasy-backup.sh und ähnliche externe Werkzeuge).
func SocketFile(dataDir string) string {
	return filepath.Join(dataDir, "pg", "socket_dir")
}

type nopLogger struct{}

func (nopLogger) Info(string, ...any)  {}
func (nopLogger) Warn(string, ...any)  {}
func (nopLogger) Error(string, ...any) {}

func (i *Instance) run(args ...string) ([]byte, error) {
	cmd := exec.Command(filepath.Join(i.bin, args[0]), args[1:]...)
	return cmd.CombinedOutput()
}

func (i *Instance) initdb() error {
	if err := os.MkdirAll(filepath.Dir(i.dataDir), 0o700); err != nil {
		return fmt.Errorf("Datenordner %s: %w", i.dataDir, err)
	}
	locale := "C.UTF-8"
	out, err := i.run("initdb", "-D", i.dataDir, "-U", DBUser, "--auth=trust", "-E", "UTF8", "--locale="+locale)
	if err != nil {
		// Rückfall: nicht jedes Betriebssystem hat C.UTF-8 (z. B. manche minimalen Container).
		out2, err2 := i.run("initdb", "-D", i.dataDir, "-U", DBUser, "--auth=trust", "-E", "UTF8", "--locale=C")
		if err2 != nil {
			return fmt.Errorf("initdb fehlgeschlagen (Locale C.UTF-8 und C beide versucht): %s\n%s", out, out2)
		}
	}
	i.log.Info("PostgreSQL eingerichtet", "datenordner", i.dataDir)
	return nil
}

// checkVersion vergleicht PG_VERSION im Datenordner mit der Hauptversion der gefundenen Programme.
// Passt sie nicht, verweigert der Server den Start und erklärt den Weg (Sicherung, neue Version,
// Wiederherstellung) statt automatisch zu migrieren (ADR 0011: "keine automatische Migration").
func (i *Instance) checkVersion() error {
	b, err := os.ReadFile(filepath.Join(i.dataDir, "PG_VERSION"))
	if err != nil {
		return fmt.Errorf("PG_VERSION in %s nicht lesbar: %w", i.dataDir, err)
	}
	got, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return fmt.Errorf("PG_VERSION in %s unerwartbar: %q", i.dataDir, b)
	}
	if got != i.pgMajor {
		return fmt.Errorf(
			"Datenordner %s wurde mit PostgreSQL %d angelegt, die gefundenen Programme sind Version %d. "+
				"speakeasyd migriert PostgreSQL NICHT automatisch zwischen Hauptversionen. Weg: 1) Server mit der "+
				"ALTEN Programmversion sichern (deploy/backup/speakeasy-backup.sh sichern ZIELORDNER), "+
				"2) neue PostgreSQL-Version bereitstellen (SPEAKEASY_PGBIN oder Paketverwaltung), "+
				"3) %s umbenennen oder entfernen, 4) mit der neuen Version wiederherstellen "+
				"(speakeasy-backup.sh zurueck SICHERUNGSORDNER)",
			i.dataDir, got, i.pgMajor, i.dataDir)
	}
	return nil
}

// start startet die Instanz, falls sie nicht bereits läuft (z. B. weil ein Server-Prozess sie schon
// betreibt, oder nach einem harten Abbruch von speakeasyd, bei dem PostgreSQL selbst weiterlief). Läuft
// sie schon, setzt start i.startedHere NICHT (siehe Instance.startedHere): Ein Admin-Befehl, der neben
// einem laufenden Server aufgerufen wird, darf die Instanz des Servers am Ende nicht mitbeenden.
func (i *Instance) start(ctx context.Context) error {
	if statusOut, statusErr := i.run("pg_ctl", "-D", i.dataDir, "status"); statusErr == nil && strings.Contains(string(statusOut), "server is running") {
		i.log.Warn("PostgreSQL lief bereits (z. B. ein laufender Server, oder nach hartem Abbruch von speakeasyd weiterlaufend)", "ausgabe", string(statusOut))
		return nil
	}
	opts := fmt.Sprintf("-c listen_addresses='' -c unix_socket_directories='%s'", i.sockDir)
	if err := os.MkdirAll(filepath.Dir(i.logFile), 0o700); err != nil {
		return err
	}
	out, err := i.run("pg_ctl", "-D", i.dataDir, "-l", i.logFile, "-w", "-t", "60", "-o", opts, "start")
	if err != nil {
		// "server is already running" ist auch hier kein Fehler: zwischen der Status-Prüfung oben und
		// diesem Start-Versuch hat ein anderer Prozess die Instanz gestartet (knapper Wettlauf).
		if statusOut, statusErr := i.run("pg_ctl", "-D", i.dataDir, "status"); statusErr == nil && strings.Contains(string(statusOut), "server is running") {
			i.log.Warn("PostgreSQL wurde zwischenzeitlich von anderswo gestartet", "ausgabe", string(statusOut))
			return nil
		}
		logTail, _ := os.ReadFile(i.logFile)
		return fmt.Errorf("PostgreSQL-Start fehlgeschlagen: %s\n%s\nProtokoll:\n%s", out, err, logTail)
	}
	i.startedHere = true
	i.log.Info("PostgreSQL gestartet", "datenordner", i.dataDir, "socket", i.sockDir, "programme", i.bin)
	return nil
}

// ensureDatabase legt die Datenbank DBName an, falls sie noch nicht existiert.
func (i *Instance) ensureDatabase(ctx context.Context) error {
	out, err := i.run("psql", "-h", i.sockDir, "-U", DBUser, "-d", "postgres", "-tAc",
		"SELECT 1 FROM pg_database WHERE datname='"+DBName+"'")
	if err != nil {
		return fmt.Errorf("Datenbank prüfen: %s: %w", out, err)
	}
	if strings.TrimSpace(string(out)) == "1" {
		return nil
	}
	out, err = i.run("createdb", "-h", i.sockDir, "-U", DBUser, DBName)
	if err != nil {
		return fmt.Errorf("Datenbank anlegen: %s: %w", out, err)
	}
	return nil
}

// Stop beendet die Instanz mit einem "fast shutdown" (SIGTERM-Äquivalent über pg_ctl, wartet laufende
// Transaktionen NICHT ab, trennt aber Verbindungen ordentlich; kein Datenverlust, weil PostgreSQL
// vorher commitete Daten immer durchgeschrieben hat, siehe WAL/fsync - anders als bei der devdb bleibt
// fsync hier an).
func (i *Instance) Stop(ctx context.Context) error {
	out, err := i.run("pg_ctl", "-D", i.dataDir, "-m", "fast", "-t", "60", "-w", "stop")
	if err != nil {
		if strings.Contains(string(out), "is not running") || strings.Contains(string(out), "does not exist") {
			return nil
		}
		return fmt.Errorf("PostgreSQL-Stop: %s: %w", out, err)
	}
	i.log.Info("PostgreSQL beendet")
	return nil
}

// Watch beobachtet die Instanz im Hintergrund und ruft onCrash auf, wenn der postmaster-Prozess
// verschwindet, ohne dass Stop aufgerufen wurde (Absturz). Begründung für das Verhalten bei
// Absturz: speakeasyd beendet sich selbst mit Fehlercode statt selbst neu zu starten, weil
//   - ein erneuter Start durch systemd (Restart=on-failure) die bestehende Infrastruktur nutzt
//     (Backoff, Journal-Log, RestartSec), statt dass speakeasyd diese Logik duplizieren muss,
//   - ein wiederholt abstürzendes PostgreSQL (z. B. Datenträger voll, Datenkorruption) sonst zu
//     einer Neustart-Schleife INNERHALB eines einzelnen speakeasyd-Prozesses führen könnte, die kein
//     Administrator im Journal als "Dienst neu gestartet" sieht,
//   - der HTTP-Server ohne Datenbank ohnehin nicht sinnvoll weiterlaufen kann (Login, Nachrichten,
//     alles scheitert) - ein Teilausfall ist nicht besser als ein klarer, protokollierter Absturz.
//
// stop schließt die Beobachtung (wird von Stop/Close intern genutzt, hier als Parameter für Tests).
func (i *Instance) Watch(onCrash func(error)) (stop func()) {
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				out, err := i.run("pg_ctl", "-D", i.dataDir, "status")
				if err != nil && !strings.Contains(string(out), "no server running") {
					// unerwarteter Fehler beim Prüfen selbst (z. B. Datenordner weg) - trotzdem melden
					i.log.Error("PostgreSQL-Überwachung: Status nicht ermittelbar", "fehler", err, "ausgabe", string(out))
					continue
				}
				if strings.Contains(string(out), "no server running") {
					i.log.Error("PostgreSQL ist nicht mehr erreichbar (abgestürzt oder von außen beendet)")
					onCrash(fmt.Errorf("PostgreSQL ist abgestürzt oder wurde von außen beendet"))
					return
				}
			}
		}
	}()
	return func() { close(done) }
}

// BinDir liefert den gefundenen Programmordner (für Admin-Befehle wie backup).
func (i *Instance) BinDir() string { return i.bin }

// SocketDirOf liefert das Socket-Verzeichnis dieser Instanz.
func (i *Instance) SocketDirOf() string { return i.sockDir }
