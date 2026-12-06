package pgmanaged

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// kurzDir liefert einen Testordner unter /tmp statt kurzDir(t): Der Unix-Socket von PostgreSQL darf samt Dateiname
// höchstens 107 Byte lang sein, und kurzDir(t) folgt TMPDIR/GOTMPDIR (im Entwicklungs-Workspace ein langer Pfad).
func kurzDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "pgm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	return d
}

// echtesPGBin liefert den Ordner mit den echten PostgreSQL-Programmen (/usr/lib/postgresql/*/bin) oder
// überspringt den Test, wenn keine da sind (Entwicklungsrechner ohne installiertes PostgreSQL).
func echtesPGBin(t *testing.T) string {
	t.Helper()
	if b := os.Getenv("PGBIN"); b != "" {
		return b
	}
	matches, _ := filepath.Glob("/usr/lib/postgresql/*/bin")
	if len(matches) == 0 {
		t.Skip("kein PostgreSQL unter /usr/lib/postgresql/*/bin gefunden (PGBIN setzen)")
	}
	return matches[len(matches)-1]
}

func connect(t *testing.T, url string) *pgxpool.Pool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	p, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("Verbindung zu %s: %v", url, err)
	}
	if err := p.Ping(ctx); err != nil {
		t.Fatalf("Ping %s: %v", url, err)
	}
	return p
}

// Test: Erststart legt alles an (Datenordner, Socket, Datenbank), und die Verbindung funktioniert.
func TestErststartLegtAllesAn(t *testing.T) {
	bin := echtesPGBin(t)
	data := kurzDir(t)
	url, inst, err := Open(context.Background(), Config{DataDir: data, PGBinSetting: bin})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = inst.Stop(context.Background()) }()

	if _, err := os.Stat(filepath.Join(data, "pg", "data", "PG_VERSION")); err != nil {
		t.Errorf("Datenordner wurde nicht angelegt: %v", err)
	}
	fi, err := os.Stat(inst.SocketDirOf())
	if err != nil {
		t.Fatalf("Socket-Verzeichnis fehlt: %v", err)
	}
	if fi.Mode().Perm() != 0o700 {
		t.Errorf("Socket-Verzeichnis hat Rechte %o, erwartet 0700", fi.Mode().Perm())
	}
	pool := connect(t, url)
	defer pool.Close()
	var one int
	if err := pool.QueryRow(context.Background(), "SELECT 1").Scan(&one); err != nil || one != 1 {
		t.Fatalf("SELECT 1: %v %d", err, one)
	}
}

// Gegenprobe: Ohne gefundene Programme (leeres SPEAKEASY_PGBIN, kein Suchpfad-Treffer in diesem isolierten
// Ordner) scheitert Open mit einer klaren Meldung statt stillschweigend etwas zu versuchen.
func TestGegenprobe_ErststartOhneProgrammeScheitertKlar(t *testing.T) {
	leer := kurzDir(t) // enthält kein pg_ctl
	_, _, err := Open(context.Background(), Config{DataDir: kurzDir(t), PGBinSetting: leer})
	if err == nil {
		t.Fatal("ohne gültiges SPEAKEASY_PGBIN sollte Open scheitern")
	}
	if !strings.Contains(err.Error(), "SPEAKEASY_PGBIN") {
		t.Errorf("Fehlermeldung soll SPEAKEASY_PGBIN erwähnen: %v", err)
	}
}

// Test: Ein zweiter Open auf demselben Datenordner (Neustart) nutzt die vorhandenen Daten (initdb läuft
// nicht erneut) und sieht Daten, die der erste Lauf angelegt hat.
func TestNeustartNutztVorhandeneDaten(t *testing.T) {
	bin := echtesPGBin(t)
	data := kurzDir(t)

	url1, inst1, err := Open(context.Background(), Config{DataDir: data, PGBinSetting: bin})
	if err != nil {
		t.Fatalf("erster Start: %v", err)
	}
	pool1 := connect(t, url1)
	if _, err := pool1.Exec(context.Background(), "CREATE TABLE belegt(x int)"); err != nil {
		t.Fatalf("Tabelle anlegen: %v", err)
	}
	pool1.Close()
	if err := inst1.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	url2, inst2, err := Open(context.Background(), Config{DataDir: data, PGBinSetting: bin})
	if err != nil {
		t.Fatalf("zweiter Start: %v", err)
	}
	defer func() { _ = inst2.Stop(context.Background()) }()
	pool2 := connect(t, url2)
	defer pool2.Close()
	var n int
	if err := pool2.QueryRow(context.Background(), "SELECT count(*) FROM belegt").Scan(&n); err != nil {
		t.Fatalf("Tabelle aus dem ersten Lauf fehlt nach Neustart: %v", err)
	}
}

// Gegenprobe: initdb wird beim zweiten Start NICHT erneut ausgeführt - ein von Hand angelegter Marker
// im Datenordner (der initdb überschreiben würde) bleibt erhalten.
func TestGegenprobe_NeustartRuftInitdbNichtErneutAuf(t *testing.T) {
	bin := echtesPGBin(t)
	data := kurzDir(t)
	_, inst1, err := Open(context.Background(), Config{DataDir: data, PGBinSetting: bin})
	if err != nil {
		t.Fatalf("erster Start: %v", err)
	}
	if err := inst1.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(data, "pg", "data", "eigene-markierung.txt")
	if err := os.WriteFile(marker, []byte("darf nicht verschwinden"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, inst2, err := Open(context.Background(), Config{DataDir: data, PGBinSetting: bin})
	if err != nil {
		t.Fatalf("zweiter Start: %v", err)
	}
	defer func() { _ = inst2.Stop(context.Background()) }()
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("initdb hat beim Neustart den Datenordner angefasst (Markierung weg): %v", err)
	}
}

// Test: Stop beendet PostgreSQL wirklich (pg_ctl status danach "nicht erreichbar").
func TestEndeStopptPostgreSQL(t *testing.T) {
	bin := echtesPGBin(t)
	data := kurzDir(t)
	url, inst, err := Open(context.Background(), Config{DataDir: data, PGBinSetting: bin})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	pool := connect(t, url)
	pool.Close()
	if err := inst.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	out, _ := exec.Command(filepath.Join(bin, "pg_ctl"), "-D", filepath.Join(data, "pg", "data"), "status").CombinedOutput()
	if !strings.Contains(string(out), "no server running") {
		t.Errorf("nach Stop sollte kein Server laufen, pg_ctl status sagt: %s", out)
	}
}

// Gegenprobe: Ohne Stop-Aufruf bleibt PostgreSQL erreichbar (zeigt, dass der obige Test wirklich das
// Beenden prüft und nicht zufällig immer "kein Server" meldet).
func TestGegenprobe_OhneStopLaeuftPostgresqlWeiter(t *testing.T) {
	bin := echtesPGBin(t)
	data := kurzDir(t)
	_, inst, err := Open(context.Background(), Config{DataDir: data, PGBinSetting: bin})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = inst.Stop(context.Background()) }()
	out, _ := exec.Command(filepath.Join(bin, "pg_ctl"), "-D", filepath.Join(data, "pg", "data"), "status").CombinedOutput()
	if !strings.Contains(string(out), "server is running") {
		t.Errorf("ohne Stop sollte der Server noch laufen: %s", out)
	}
}

// Test: Harter Abbruch (SIGKILL auf den eigenen Testprozess simuliert durch SIGKILL des gestarteten
// postmaster-Elternprozesses selbst ist nicht sinnvoll prüfbar aus demselben Prozess; stattdessen wird
// der Absturz von speakeasyd simuliert, indem Open NICHT Stop aufruft, sondern der postmaster-Prozess
// direkt mit SIGKILL beendet wird, so wie es bei `kill -9` auf speakeasyd (das PostgreSQL als Kindprozess
// NICHT besitzt, da pg_ctl es daemonisiert) nicht passieren würde - PostgreSQL liefe eigentlich weiter.
// Dieser Test prüft den schlimmeren Fall: PostgreSQL selbst wird hart abgebrochen (SIGKILL auf den
// postmaster), danach muss ein Neustart ohne Datenverlust gelingen (PostgreSQL erholt sich über WAL-Recovery).
func TestHarterAbbruchDanachNeustartOhneDatenverlust(t *testing.T) {
	bin := echtesPGBin(t)
	data := kurzDir(t)
	url1, _, err := Open(context.Background(), Config{DataDir: data, PGBinSetting: bin})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	pool1 := connect(t, url1)
	if _, err := pool1.Exec(context.Background(), "CREATE TABLE ueberlebt(x int); INSERT INTO ueberlebt VALUES (42)"); err != nil {
		t.Fatalf("Tabelle anlegen: %v", err)
	}
	// Commit erzwingen und Verbindung schließen, bevor wir den Server hart abschießen.
	pool1.Close()

	pid, err := os.ReadFile(filepath.Join(data, "pg", "data", "postmaster.pid"))
	if err != nil {
		t.Fatalf("postmaster.pid lesen: %v", err)
	}
	pidNum := strings.Fields(strings.SplitN(string(pid), "\n", 2)[0])
	if len(pidNum) == 0 {
		t.Fatalf("PID nicht lesbar aus %q", pid)
	}
	var pidInt int
	if _, err := fmt.Sscanf(pidNum[0], "%d", &pidInt); err != nil {
		t.Fatalf("PID parsen: %v", err)
	}
	if err := syscall.Kill(pidInt, syscall.SIGKILL); err != nil {
		t.Fatalf("SIGKILL auf postmaster: %v", err)
	}
	// etwas Zeit lassen, bis der Prozess wirklich weg ist
	time.Sleep(500 * time.Millisecond)

	url2, inst2, err := Open(context.Background(), Config{DataDir: data, PGBinSetting: bin})
	if err != nil {
		t.Fatalf("Neustart nach hartem Abbruch: %v", err)
	}
	defer func() { _ = inst2.Stop(context.Background()) }()
	pool2 := connect(t, url2)
	defer pool2.Close()
	var x int
	if err := pool2.QueryRow(context.Background(), "SELECT x FROM ueberlebt").Scan(&x); err != nil || x != 42 {
		t.Fatalf("Daten nach hartem Abbruch verloren: %v (x=%d)", err, x)
	}
}

// Gegenprobe: Wird der Datenordner nach dem harten Abbruch von Hand beschädigt (WAL-Verzeichnis entfernt),
// scheitert der Neustart - das belegt, dass der obige Test tatsächlich eine funktionierende Recovery prüft
// und nicht einfach immer gelingt, egal was im Datenordner steht.
func TestGegenprobe_BeschaedigterDatenordnerScheitertBeimStart(t *testing.T) {
	bin := echtesPGBin(t)
	data := kurzDir(t)
	_, inst1, err := Open(context.Background(), Config{DataDir: data, PGBinSetting: bin})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := inst1.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(data, "pg", "data", "pg_wal")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Open(context.Background(), Config{DataDir: data, PGBinSetting: bin}); err == nil {
		t.Error("ein Datenordner ohne pg_wal sollte nicht erfolgreich starten")
	}
}

// Test: falsche Version -> Abbruch mit Meldung (Datenordner mit anderer PG_VERSION als die Programme).
func TestFalscheVersionBrichtAbMitMeldung(t *testing.T) {
	bin := echtesPGBin(t)
	data := kurzDir(t)
	_, inst1, err := Open(context.Background(), Config{DataDir: data, PGBinSetting: bin})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := inst1.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	verFile := filepath.Join(data, "pg", "data", "PG_VERSION")
	if err := os.WriteFile(verFile, []byte("3"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err = Open(context.Background(), Config{DataDir: data, PGBinSetting: bin})
	if err == nil {
		t.Fatal("falsche PG_VERSION sollte den Start verweigern")
	}
	for _, erwartet := range []string{"sichern", "wiederherstellen", "speakeasy-backup"} {
		if !strings.Contains(err.Error(), erwartet) {
			t.Errorf("Fehlermeldung sollte %q erwähnen: %v", erwartet, err)
		}
	}
}

// Gegenprobe: passende Version startet weiter normal (zeigt, dass der obige Test die Versionsprüfung
// und nicht irgendeinen anderen Fehler auslöst).
func TestGegenprobe_PassendeVersionStartetWeiter(t *testing.T) {
	bin := echtesPGBin(t)
	data := kurzDir(t)
	_, inst1, err := Open(context.Background(), Config{DataDir: data, PGBinSetting: bin})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := inst1.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, inst2, err := Open(context.Background(), Config{DataDir: data, PGBinSetting: bin})
	if err != nil {
		t.Fatalf("mit unveränderter PG_VERSION sollte der Neustart gelingen: %v", err)
	}
	_ = inst2.Stop(context.Background())
}

// Test: fehlende Programme -> Meldung (SPEAKEASY_PGBIN zeigt auf leeren Ordner).
func TestFehlendeProgrammeMeldung(t *testing.T) {
	_, err := FindBin(kurzDir(t))
	if err == nil {
		t.Fatal("ein leerer SPEAKEASY_PGBIN-Ordner sollte scheitern")
	}
	if !strings.Contains(err.Error(), "pg_ctl") {
		t.Errorf("Meldung sollte pg_ctl erwähnen: %v", err)
	}
}

// Gegenprobe: ein Ordner mit echtem pg_ctl wird gefunden.
func TestGegenprobe_VorhandenesPgCtlWirdGefunden(t *testing.T) {
	bin := echtesPGBin(t)
	got, err := FindBin(bin)
	if err != nil || got != bin {
		t.Errorf("FindBin(%q) = %q, %v", bin, got, err)
	}
}

// Test: zu langer Socket-Pfad -> Meldung.
func TestZuLangerSocketPfadMeldung(t *testing.T) {
	lang := strings.Repeat("a", 100)
	err := CheckSocketDir("/tmp/" + lang)
	if err == nil {
		t.Fatal("ein zu langer Socket-Pfad sollte abgelehnt werden")
	}
	if !strings.Contains(err.Error(), "107") {
		t.Errorf("Meldung sollte die Grenze (107 Byte) nennen: %v", err)
	}
}

// Gegenprobe: ein kurzer Pfad wird akzeptiert.
func TestGegenprobe_KurzerSocketPfadOk(t *testing.T) {
	if err := CheckSocketDir("/tmp/kurz"); err != nil {
		t.Errorf("ein kurzer Pfad sollte akzeptiert werden: %v", err)
	}
}

// Test: SocketDir wählt bei zu langem SPEAKEASY_DATA_DIR trotzdem einen Pfad, der CheckSocketDir
// akzeptieren kann, wenn XDG_RUNTIME_DIR kurz genug ist.
func TestSocketDirBevorzugtKurzesRuntimeVerzeichnis(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	langerDataDir := "/var/lib/" + strings.Repeat("x", 90)
	got := SocketDir(langerDataDir)
	if err := CheckSocketDir(got); err != nil {
		t.Errorf("SocketDir(%q) = %q sollte mit kurzem XDG_RUNTIME_DIR akzeptiert werden: %v", langerDataDir, got, err)
	}
	if !strings.HasPrefix(got, "/run/user/1000") {
		t.Errorf("sollte XDG_RUNTIME_DIR bevorzugen, war %q", got)
	}
}

// Gegenprobe: ohne XDG_RUNTIME_DIR fällt SocketDir auf <data>/pg/s zurück, was bei einem langen
// Datenverzeichnis dann zu Recht von CheckSocketDir abgelehnt wird.
func TestGegenprobe_SocketDirOhneRuntimeFaelltZurueckUndKannZuLangWerden(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	langerDataDir := "/var/lib/" + strings.Repeat("x", 90)
	got := SocketDir(langerDataDir)
	if !strings.HasPrefix(got, langerDataDir) {
		t.Errorf("ohne Runtime-Verzeichnis sollte <data>/pg/s verwendet werden, war %q", got)
	}
	if err := CheckSocketDir(got); err == nil {
		t.Errorf("der lange Rückfallpfad sollte hier tatsächlich zu lang sein (sonst testet dies nichts): %q", got)
	}
}

// Zwei Server desselben Benutzers (verschiedene Datenverzeichnisse) dürfen sich keinen Socket-Ordner im
// Laufzeitverzeichnis teilen: Beide Instanzen lauschen auf .s.PGSQL.5432, die zweite scheiterte sonst beim
// Start (so in der CI geschehen, als pgmanaged- und setup-Tests parallel liefen). Derselbe Ordner muss
// dagegen stabil denselben Pfad ergeben (Neustart, Sicherungsskript).
func TestSocketDirJeDatenverzeichnisEigenerOrdner(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	a1, a2, b := SocketDir("/srv/eins"), SocketDir("/srv/eins"), SocketDir("/srv/zwei")
	if a1 != a2 {
		t.Errorf("derselbe Datenordner muss denselben Socket-Ordner ergeben: %q / %q", a1, a2)
	}
	if a1 == b {
		t.Errorf("verschiedene Datenordner dürfen sich keinen Socket-Ordner teilen: beide %q", a1)
	}
	if err := CheckSocketDir(a1); err != nil {
		t.Errorf("Socket-Ordner zu lang: %v", err)
	}
}

// Echter Doppelstart: zwei verwaltete Instanzen gleichzeitig mit demselben XDG_RUNTIME_DIR.
func TestZweiInstanzenGleichzeitig(t *testing.T) {
	bin := echtesPGBin(t)
	rt := kurzDir(t)
	t.Setenv("XDG_RUNTIME_DIR", rt)
	var insts []*Instance
	defer func() {
		for _, i := range insts {
			_ = i.Stop(context.Background())
		}
	}()
	for n := 0; n < 2; n++ {
		url, inst, err := Open(context.Background(), Config{DataDir: kurzDir(t), PGBinSetting: bin})
		if err != nil {
			t.Fatalf("Instanz %d: %v", n+1, err)
		}
		insts = append(insts, inst)
		connect(t, url).Close()
	}
}

// merkLog hält Protokollzeilen für Tests fest.
type merkLog struct{ zeilen []string }

func (m *merkLog) add(msg string, args ...any) {
	m.zeilen = append(m.zeilen, fmt.Sprint(append([]any{msg}, args...)...))
}
func (m *merkLog) Info(msg string, args ...any)  { m.add(msg, args...) }
func (m *merkLog) Warn(msg string, args ...any)  { m.add(msg, args...) }
func (m *merkLog) Error(msg string, args ...any) { m.add(msg, args...) }

// Das Startprotokoll nennt den Ordner der benutzten PostgreSQL-Programme. Daran prüft die CI des Linux-Archivs,
// dass der Server das mitgelieferte PostgreSQL nimmt und nicht eines aus dem System.
func TestStartprotokollNenntProgrammordner(t *testing.T) {
	bin := echtesPGBin(t)
	lg := &merkLog{}
	_, inst, err := Open(context.Background(), Config{DataDir: kurzDir(t), PGBinSetting: bin, Log: lg})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = inst.Stop(context.Background()) }()
	for _, z := range lg.zeilen {
		if strings.HasPrefix(z, "PostgreSQL gestartet") && strings.Contains(z, bin) {
			return
		}
	}
	t.Fatalf("keine Startzeile mit dem Programmordner %s: %q", bin, lg.zeilen)
}
