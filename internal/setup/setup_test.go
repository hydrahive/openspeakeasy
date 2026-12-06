package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/db"
	"openspeakeasy/internal/db/dbtest"
	"openspeakeasy/internal/password"
)

const testListen = "127.0.0.1:18080" // nur als Vergleichswert für die Origin-Prüfung, kein echter Listener

func newTestService(t *testing.T, opt func(*Options)) *Service {
	t.Helper()
	o := Options{Code: "TESTCODEAAAA", Listen: testListen, DataDir: t.TempDir(), ConfigPath: filepath.Join(t.TempDir(), "speakeasy.env")}
	if opt != nil {
		opt(&o)
	}
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func doJSON(t *testing.T, h http.Handler, method, path string, body any, headers map[string]string) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var m map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &m)
	return rec.Code, m
}

func errCode(m map[string]any) string {
	e, _ := m["error"].(map[string]any)
	c, _ := e["code"].(string)
	return c
}

// ---- Code erzeugt, Service.Code() liefert ihn zurück ----

func TestNewGeneratesCodeWhenEmpty(t *testing.T) {
	s, err := New(Options{Listen: testListen, DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Code()) != codeLen {
		t.Fatalf("erzeugter Code hat falsche Länge: %q", s.Code())
	}
}

// ---- check-code ----

func TestCheckCodeWrongThenLocked(t *testing.T) {
	s := newTestService(t, nil)
	h := s.Handler()
	for i := 0; i < maxFails-1; i++ {
		code, m := doJSON(t, h, "POST", "/api/v1/setup/check-code", map[string]string{"code": "falsch"}, nil)
		if code != http.StatusForbidden || errCode(m) != "wrong_code" {
			t.Fatalf("Versuch %d: %d %v", i, code, m)
		}
	}
	// 5. falscher Versuch: löst die Sperre aus.
	code, m := doJSON(t, h, "POST", "/api/v1/setup/check-code", map[string]string{"code": "falsch"}, nil)
	if code != http.StatusForbidden || errCode(m) != "wrong_code" {
		t.Fatalf("5. Versuch: %d %v", code, m)
	}
	// Danach auch mit dem RICHTIGEN Code 429.
	code, m = doJSON(t, h, "POST", "/api/v1/setup/check-code", map[string]string{"code": s.Code()}, nil)
	if code != http.StatusTooManyRequests || errCode(m) != "throttled" {
		t.Fatalf("nach 5 Fehlversuchen muss 429 kommen, auch mit richtigem Code: %d %v", code, m)
	}
}

func TestCheckCodeCorrect(t *testing.T) {
	s := newTestService(t, nil)
	code, m := doJSON(t, s.Handler(), "POST", "/api/v1/setup/check-code", map[string]string{"code": s.Code()}, nil)
	if code != http.StatusOK || m["ok"] != true {
		t.Fatalf("richtiger Code: %d %v", code, m)
	}
}

// ---- Alle Routen außer check-code verlangen den Code im Header ----

func TestOtherRoutesRequireHeaderCode(t *testing.T) {
	s := newTestService(t, nil)
	h := s.Handler()
	for _, path := range []string{"/api/v1/setup/check-servername", "/api/v1/setup/test-database"} {
		code, m := doJSON(t, h, "POST", path, map[string]string{"server_name": "chat.example.org", "database_url": "postgres://db.invalid/y"}, nil)
		if code != http.StatusForbidden || errCode(m) != "wrong_code" {
			t.Errorf("%s ohne Code: %d %v", path, code, m)
		}
		code, m = doJSON(t, h, "POST", path, map[string]string{"server_name": "chat.example.org"}, map[string]string{HeaderCode: s.Code()})
		if code == http.StatusForbidden {
			t.Errorf("%s mit richtigem Code darf nicht 403 sein: %d %v", path, code, m)
		}
	}
}

// ---- Origin-Prüfung ----

func TestOriginMustBeTheListenAddress(t *testing.T) {
	s := newTestService(t, nil)
	h := s.Handler()
	req := httptest.NewRequest("POST", "/api/v1/setup/check-code", bytes.NewBufferString(`{"code":"x"}`))
	req.Header.Set("Origin", "http://evil.example.invalid")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("fremde Origin muss 403 bekommen: %d %s", rec.Code, rec.Body)
	}
	req2 := httptest.NewRequest("POST", "/api/v1/setup/check-code", bytes.NewBufferString(`{"code":"x"}`))
	req2.Header.Set("Origin", "http://"+testListen)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	// Der Code "x" ist falsch: erwartet ist also wrong_code, aber NICHT bad_origin.
	if strings.Contains(rec2.Body.String(), "bad_origin") {
		t.Fatalf("die eigene Loopback-Origin darf nicht abgelehnt werden: %d %s", rec2.Code, rec2.Body)
	}
}

// ---- check-servername ----

func TestCheckServername(t *testing.T) {
	s := newTestService(t, nil)
	h := s.Handler()
	hdr := map[string]string{HeaderCode: s.Code()}
	code, m := doJSON(t, h, "POST", "/api/v1/setup/check-servername", map[string]string{"server_name": "chat.example.org"}, hdr)
	if code != http.StatusOK || m["ok"] != true {
		t.Fatalf("gültiger Servername: %d %v", code, m)
	}
	code, m = doJSON(t, h, "POST", "/api/v1/setup/check-servername", map[string]string{"server_name": "nur-ein-teil"}, hdr)
	if code != http.StatusOK || m["ok"] != false {
		t.Fatalf("ungültiger Servername muss ok:false liefern, nicht HTTP-Fehler: %d %v", code, m)
	}
}

// ---- test-database ----

func TestTestDatabaseAgainstRealTestDB(t *testing.T) {
	dbURL := dbtest.NewSchema(t) // eigenes, migriertes-leeres Schema reicht für einen Verbindungstest
	s := newTestService(t, nil)
	h := s.Handler()
	hdr := map[string]string{HeaderCode: s.Code()}
	code, m := doJSON(t, h, "POST", "/api/v1/setup/test-database", map[string]string{"database_url": dbURL}, hdr)
	if code != http.StatusOK || m["ok"] != true {
		t.Fatalf("erreichbare Datenbank: %d %v", code, m)
	}
	code, m = doJSON(t, h, "POST", "/api/v1/setup/test-database", map[string]string{"database_url": "postgres://nobody@127.0.0.1:1/nope"}, hdr)
	if code != http.StatusOK || m["ok"] != false {
		t.Fatalf("nicht erreichbare Datenbank muss ok:false liefern: %d %v", code, m)
	}
	code, m = doJSON(t, h, "POST", "/api/v1/setup/test-database", map[string]string{"database_url": "mysql://db.invalid/y"}, hdr)
	if code != http.StatusOK || m["ok"] != false {
		t.Fatalf("falsches Schema muss ok:false liefern: %d %v", code, m)
	}
}

// ---- finish ----

func TestFinishWritesConfigMigratesAndCreatesOwner(t *testing.T) {
	dbURL := dbtest.NewSchema(t)
	dataDir := t.TempDir()
	cfgPath := filepath.Join(t.TempDir(), "speakeasy.env")
	s := newTestService(t, func(o *Options) { o.DataDir = dataDir; o.ConfigPath = cfgPath })
	h := s.Handler()
	hdr := map[string]string{HeaderCode: s.Code()}

	in := map[string]any{
		"server_name":        "chat.example.org",
		"public_base_url":    "",
		"tls":                "off",
		"data_dir":           dataDir,
		"managed_db":         false,
		"database_url":       dbURL,
		"owner_username":     "anna",
		"owner_display_name": "Anna",
		"owner_password":     "korrektes pferd batterie",
	}
	code, m := doJSON(t, h, "POST", "/api/v1/setup/finish", in, hdr)
	if code != http.StatusOK || m["ok"] != true {
		t.Fatalf("finish: %d %v", code, m)
	}
	gotPath, _ := m["config_path"].(string)
	if gotPath != cfgPath {
		t.Fatalf("config_path in der Antwort: %q, erwartet %q", gotPath, cfgPath)
	}

	// Datei existiert mit Rechten 0600 und dem erwarteten Inhalt.
	fi, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatalf("Konfigurationsdatei fehlt: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("Rechte der Konfigurationsdatei: %o, erwartet 0600", fi.Mode().Perm())
	}
	body, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"SPEAKEASY_SERVER_NAME=chat.example.org", "SPEAKEASY_DATA_DIR=" + dataDir, "SPEAKEASY_DATABASE_URL=" + dbURL, "SPEAKEASY_TLS=off"} {
		if !bytes.Contains(body, []byte(want)) {
			t.Errorf("Konfigurationsdatei enthält nicht %q:\n%s", want, body)
		}
	}

	// Der Besitzer kann sich im Normalbetrieb anmelden (eigener accounts.Service auf derselben DB).
	d, err := db.Open(context.Background(), dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	acc, err := accounts.New(d, accounts.Options{Params: password.Params{Memory: 8, Time: 1, Threads: 1, KeyLen: 32, SaltLen: 16}})
	if err != nil {
		t.Fatal(err)
	}
	u, _, err := acc.Login(context.Background(), "anna", "korrektes pferd batterie", "d", "ua", "198.51.100.1")
	if err != nil || u.Role != accounts.RoleOwner {
		t.Fatalf("Login des angelegten Besitzers: %v %+v", err, u)
	}

	// Zweiter Aufruf: 404, der Modus ist beendet.
	code, m = doJSON(t, h, "POST", "/api/v1/setup/finish", in, hdr)
	if code != http.StatusNotFound {
		t.Fatalf("zweiter finish-Aufruf muss 404 sein: %d %v", code, m)
	}
	if !s.Done() {
		t.Error("Done() muss nach finish wahr sein")
	}
	// Auch jede andere Route liefert jetzt 404, inklusive check-code.
	code, _ = doJSON(t, h, "POST", "/api/v1/setup/check-code", map[string]string{"code": s.Code()}, nil)
	if code != http.StatusNotFound {
		t.Errorf("check-code nach finish muss 404 sein: %d", code)
	}
}

// Gegenprobe (Kernzeile Passwortprüfung): finish prüft das Passwort mit denselben Regeln wie die
// Registrierung (internal/password). Ein zu kurzes Passwort muss VOR jeder Datenbankänderung
// scheitern (keine Konfigurationsdatei, kein Besitzer).
func TestFinishRejectsWeakPassword(t *testing.T) {
	dbURL := dbtest.NewSchema(t)
	dataDir := t.TempDir()
	cfgPath := filepath.Join(t.TempDir(), "speakeasy.env")
	s := newTestService(t, func(o *Options) { o.DataDir = dataDir; o.ConfigPath = cfgPath })
	in := map[string]any{
		"server_name": "chat.example.org", "tls": "off", "data_dir": dataDir,
		"managed_db": false, "database_url": dbURL,
		"owner_username": "anna", "owner_display_name": "Anna", "owner_password": "kurz",
	}
	code, m := doJSON(t, s.Handler(), "POST", "/api/v1/setup/finish", in, map[string]string{HeaderCode: s.Code()})
	if code != http.StatusBadRequest || errCode(m) != "invalid_input" {
		t.Fatalf("zu kurzes Passwort: %d %v", code, m)
	}
	if _, err := os.Stat(cfgPath); err == nil {
		t.Error("bei abgelehntem Passwort darf keine Konfigurationsdatei entstehen")
	}
	if s.Done() {
		t.Error("bei abgelehntem Passwort darf der Modus nicht beendet sein")
	}
}

// Fehlt der Server-Konfiguration ein Pflichtwert (hier: ungültiger Servername), schlägt finish fehl,
// ohne die Datenbank zu berühren.
func TestFinishRejectsInvalidServername(t *testing.T) {
	dataDir := t.TempDir()
	s := newTestService(t, func(o *Options) { o.DataDir = dataDir })
	in := map[string]any{
		"server_name": "nur-ein-teil", "tls": "off", "data_dir": dataDir,
		"managed_db": false, "database_url": "postgres://db.invalid/y",
		"owner_username": "anna", "owner_display_name": "Anna", "owner_password": "korrektes pferd batterie",
	}
	code, m := doJSON(t, s.Handler(), "POST", "/api/v1/setup/finish", in, map[string]string{HeaderCode: s.Code()})
	if code != http.StatusBadRequest || errCode(m) != "invalid_input" {
		t.Fatalf("ungültiger Servername: %d %v", code, m)
	}
}

// OnFinished wird nach erfolgreichem finish genau einmal mit dem Ergebnis aufgerufen (für den
// Wechsel in den Normalbetrieb in cmd/speakeasyd).
func TestOnFinishedCalledAfterSuccess(t *testing.T) {
	dbURL := dbtest.NewSchema(t)
	dataDir := t.TempDir()
	cfgPath := filepath.Join(t.TempDir(), "speakeasy.env")
	var calls int
	var gotPath string
	done := make(chan struct{})
	s := newTestService(t, func(o *Options) {
		o.DataDir = dataDir
		o.ConfigPath = cfgPath
		o.OnFinished = func(r Result) {
			calls++
			gotPath = r.ConfigPath
			close(done)
		}
	})
	in := map[string]any{
		"server_name": "chat.example.org", "tls": "off", "data_dir": dataDir,
		"managed_db": false, "database_url": dbURL,
		"owner_username": "anna", "owner_display_name": "Anna", "owner_password": "korrektes pferd batterie",
	}
	code, _ := doJSON(t, s.Handler(), "POST", "/api/v1/setup/finish", in, map[string]string{HeaderCode: s.Code()})
	if code != http.StatusOK {
		t.Fatalf("finish: %d", code)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("OnFinished wurde nicht aufgerufen")
	}
	if calls != 1 {
		t.Errorf("OnFinished %d-mal aufgerufen, erwartet 1", calls)
	}
	if gotPath != cfgPath {
		t.Errorf("Pfad im Ergebnis: %q, erwartet %q", gotPath, cfgPath)
	}
}

// Mit eigener PostgreSQL-Instanz (managed_db) muss finish die dafür gestartete Instanz vor der Antwort an den
// Aufrufer wieder stoppen: Sonst bliebe nach einem Fehler ein verwaistes PostgreSQL zurück, und im Erfolgsfall
// würde der Normalbetrieb eine fremd gestartete Instanz übernehmen, die er nicht überwacht.
func TestFinishManagedDBStopsInstance(t *testing.T) {
	if os.Getenv("PGBIN") == "" {
		if m, _ := filepath.Glob("/usr/lib/postgresql/*/bin"); len(m) == 0 {
			t.Skip("kein PostgreSQL unter /usr/lib/postgresql/*/bin gefunden")
		}
	}
	// Kurzer Pfad unter /tmp: Der Unix-Socket von PostgreSQL darf höchstens 107 Byte lang sein.
	dataDir, err := os.MkdirTemp("/tmp", "setup")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dataDir) })
	s := newTestService(t, func(o *Options) { o.DataDir = dataDir })
	in := map[string]any{
		"server_name":        "chat.example.org",
		"public_base_url":    "",
		"tls":                "off",
		"data_dir":           dataDir,
		"managed_db":         true,
		"database_url":       "",
		"owner_username":     "anna",
		"owner_display_name": "Anna",
		"owner_password":     "korrektes pferd batterie",
	}
	code, m := doJSON(t, s.Handler(), "POST", "/api/v1/setup/finish", in, map[string]string{HeaderCode: s.Code()})
	pid := filepath.Join(dataDir, "pg", "data", "postmaster.pid")
	if _, err := os.Stat(pid); err == nil {
		t.Errorf("PostgreSQL läuft nach finish noch (%s vorhanden)", pid)
		// Aufräumen, damit der Testlauf keinen Prozess zurücklässt.
		bins, _ := filepath.Glob("/usr/lib/postgresql/*/bin/pg_ctl")
		if len(bins) > 0 {
			_ = exec.Command(bins[len(bins)-1], "-D", filepath.Join(dataDir, "pg", "data"), "-m", "fast", "-w", "stop").Run()
		}
	}
	if code != http.StatusOK || m["ok"] != true {
		t.Fatalf("finish mit eigener Instanz: %d %v", code, m)
	}
}

// ---- Nachbesserung (systemd-Tauglichkeit): kein Rückfallpfad mehr, Vorab-Prüfung der
// Beschreibbarkeit, Konfigurationsdatei erst nach erfolgreicher Einrichtung ----

// Nicht beschreibbares Zielverzeichnis, SPEAKEASY_CONFIG_FILE NICHT gesetzt (newTestService lässt
// hier absichtlich ConfigPath leer, damit DefaultConfigPath greift, s. u.): finish muss mit 500
// abbrechen, BEVOR Datenbank oder Besitzer angelegt werden. Es darf keine Datei irgendwo entstehen
// und kein Besitzer in der Datenbank landen (der frühere Rückfall auf <data_dir>/speakeasy.env ist
// genau der Fehler, den dieser Test ausschließt).
func TestFinishFailsClearlyWhenDefaultConfigPathNotWritable(t *testing.T) {
	dbURL := dbtest.NewSchema(t)
	dataDir := t.TempDir()
	// DefaultConfigPath auf ein Verzeichnis zeigen lassen, das es nicht gibt (os.Stat scheitert,
	// wie bei einem durch ProtectSystem=strict unsichtbaren /etc/speakeasy): kein echtes /etc nötig.
	nichtVorhanden := filepath.Join(t.TempDir(), "nicht-vorhanden", "speakeasy.env")
	oldDefault := DefaultConfigPath
	DefaultConfigPath = nichtVorhanden
	defer func() { DefaultConfigPath = oldDefault }()

	s := newTestService(t, func(o *Options) { o.DataDir = dataDir; o.ConfigPath = "" }) // "" => DefaultConfigPath
	in := map[string]any{
		"server_name": "chat.example.org", "tls": "off", "data_dir": dataDir,
		"managed_db": false, "database_url": dbURL,
		"owner_username": "anna", "owner_display_name": "Anna", "owner_password": "korrektes pferd batterie",
	}
	code, m := doJSON(t, s.Handler(), "POST", "/api/v1/setup/finish", in, map[string]string{HeaderCode: s.Code()})
	if code != http.StatusInternalServerError || errCode(m) != "internal" {
		t.Fatalf("nicht beschreibbares Standardziel: %d %v", code, m)
	}
	// Keine Datei im Datenverzeichnis (der frühere Rückfallpfad).
	if _, err := os.Stat(filepath.Join(dataDir, "speakeasy.env")); err == nil {
		t.Error("es darf keine Konfigurationsdatei im Datenverzeichnis entstehen (Rückfallpfad entfernt)")
	}
	// Auch am (nicht existierenden) Standardziel selbst ist nichts entstanden.
	if _, err := os.Stat(nichtVorhanden); err == nil {
		t.Error("am Standardziel darf nichts geschrieben worden sein")
	}
	// Kein Besitzer in der Datenbank: Die Prüfung muss vor dem Öffnen der Datenbank abbrechen.
	d, err := db.Open(context.Background(), dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var n int
	if err := d.Pool.QueryRow(context.Background(), "SELECT count(*) FROM information_schema.tables WHERE table_schema = current_schema()").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("die Datenbank darf noch keine Tabellen haben (Migration darf nicht gelaufen sein): %d Tabellen", n)
	}
	if s.Done() {
		t.Error("Done() darf nach einem Fehlschlag nicht wahr sein")
	}
}

// Dieselbe Prüfung, wenn SPEAKEASY_CONFIG_FILE EXPLIZIT gesetzt war (configPathExplicit): ebenso ein
// klarer Fehler, kein stiller Rückfall, nur eine andere Fehlermeldung (nennt SPEAKEASY_CONFIG_FILE
// als das, was der Betreiber ändern muss, statt "setze SPEAKEASY_CONFIG_FILE").
func TestFinishFailsClearlyWhenExplicitConfigFileNotWritable(t *testing.T) {
	dbURL := dbtest.NewSchema(t)
	dataDir := t.TempDir()
	nichtVorhanden := filepath.Join(t.TempDir(), "nicht-vorhanden", "speakeasy.env")
	s := newTestService(t, func(o *Options) { o.DataDir = dataDir; o.ConfigPath = nichtVorhanden })
	in := map[string]any{
		"server_name": "chat.example.org", "tls": "off", "data_dir": dataDir,
		"managed_db": false, "database_url": dbURL,
		"owner_username": "anna", "owner_display_name": "Anna", "owner_password": "korrektes pferd batterie",
	}
	code, m := doJSON(t, s.Handler(), "POST", "/api/v1/setup/finish", in, map[string]string{HeaderCode: s.Code()})
	if code != http.StatusInternalServerError || errCode(m) != "internal" {
		t.Fatalf("nicht beschreibbares, explizites Ziel: %d %v", code, m)
	}
	msg, _ := m["error"].(map[string]any)["message"].(string)
	if !strings.Contains(msg, "SPEAKEASY_CONFIG_FILE") {
		t.Errorf("Fehlermeldung muss SPEAKEASY_CONFIG_FILE nennen (explizit gesetzter Pfad): %q", msg)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "speakeasy.env")); err == nil {
		t.Error("es darf keine Konfigurationsdatei im Datenverzeichnis entstehen")
	}
}

// Datenbankfehler NACH erfolgreicher Prüfung (hier: Datenbank-URL zeigt ins Leere): Es bleibt KEINE
// Konfigurationsdatei zurück, weil finish sie jetzt erst nach erfolgreicher Einrichtung schreibt.
func TestFinishLeavesNoConfigFileWhenDatabaseFails(t *testing.T) {
	dataDir := t.TempDir()
	cfgPath := filepath.Join(t.TempDir(), "speakeasy.env")
	s := newTestService(t, func(o *Options) { o.DataDir = dataDir; o.ConfigPath = cfgPath })
	in := map[string]any{
		"server_name": "chat.example.org", "tls": "off", "data_dir": dataDir,
		"managed_db": false, "database_url": "postgres://nobody@127.0.0.1:1/nope",
		"owner_username": "anna", "owner_display_name": "Anna", "owner_password": "korrektes pferd batterie",
	}
	code, m := doJSON(t, s.Handler(), "POST", "/api/v1/setup/finish", in, map[string]string{HeaderCode: s.Code()})
	if code != http.StatusInternalServerError || errCode(m) != "internal" {
		t.Fatalf("nicht erreichbare Datenbank: %d %v", code, m)
	}
	if _, err := os.Stat(cfgPath); err == nil {
		t.Error("nach einem Datenbankfehler darf keine Konfigurationsdatei zurückbleiben")
	}
	if s.Done() {
		t.Error("Done() darf nach einem Datenbankfehler nicht wahr sein")
	}
	// Ein zweiter Versuch mit einer erreichbaren Datenbank muss weiterhin möglich sein (finishing
	// wurde korrekt zurückgesetzt).
	dbURL := dbtest.NewSchema(t)
	in["database_url"] = dbURL
	code, m = doJSON(t, s.Handler(), "POST", "/api/v1/setup/finish", in, map[string]string{HeaderCode: s.Code()})
	if code != http.StatusOK || m["ok"] != true {
		t.Fatalf("zweiter Versuch nach behobenem Fehler: %d %v", code, m)
	}
}

// Wie unter systemd mit ProtectSystem=strict: Das Zielverzeichnis EXISTIERT, ist aber nicht beschreibbar.
// Ein bloßes os.Stat sähe das nicht; finish muss trotzdem vor jeder Datenbankänderung abbrechen.
func TestFinishFailsWhenConfigDirExistsButReadOnly(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("als root greifen Dateirechte nicht")
	}
	dbURL := dbtest.NewSchema(t)
	dataDir := t.TempDir()
	roDir := filepath.Join(t.TempDir(), "etc-speakeasy")
	if err := os.Mkdir(roDir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(roDir, 0o700) })
	s := newTestService(t, func(o *Options) { o.DataDir = dataDir; o.ConfigPath = filepath.Join(roDir, "speakeasy.env") })
	in := map[string]any{
		"server_name": "chat.example.org", "tls": "off", "data_dir": dataDir,
		"managed_db": false, "database_url": dbURL,
		"owner_username": "anna", "owner_display_name": "Anna", "owner_password": "korrektes pferd batterie",
	}
	code, m := doJSON(t, s.Handler(), "POST", "/api/v1/setup/finish", in, map[string]string{HeaderCode: s.Code()})
	if code != http.StatusInternalServerError {
		t.Fatalf("schreibgeschütztes Zielverzeichnis: %d %v", code, m)
	}
	d, err := db.Open(context.Background(), dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var n int
	if err := d.Pool.QueryRow(context.Background(), "SELECT count(*) FROM information_schema.tables WHERE table_schema = current_schema()").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("Migration darf nicht gelaufen sein: %d Tabellen", n)
	}
	if entries, _ := os.ReadDir(dataDir); len(entries) != 0 {
		t.Errorf("im Datenverzeichnis darf nichts entstehen: %v", entries)
	}
}
