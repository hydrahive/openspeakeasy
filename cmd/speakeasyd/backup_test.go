package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"openspeakeasy/internal/db/dbtest"
)

// T13 (Plan 8.5): Die Wiederherstellung aus einer Sicherung auf einer frischen Instanz liefert denselben Verlauf, und
// ein Neustart des Servers verliert nichts. Der Test benutzt die echte Programmdatei, die echte Datenbank und das
// echte Sicherungsskript (deploy/backup/speakeasy-backup.sh), nichts davon ist nachgebaut.

func skriptPfad(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("../../deploy/backup/speakeasy-backup.sh")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("Sicherungsskript fehlt: %v", err)
	}
	return p
}

// pgProgramme sucht pg_dump, pg_restore und psql; fehlen sie, scheitert der Test mit Anleitung (kein stilles Überspringen).
func pgProgramme(t *testing.T) string {
	t.Helper()
	if d := os.Getenv("PGBIN"); d != "" {
		return d
	}
	if p, err := exec.LookPath("pg_dump"); err == nil {
		return filepath.Dir(p)
	}
	t.Fatal("pg_dump nicht gefunden: PostgreSQL-Programme installieren oder PGBIN setzen (make test braucht sie für T13)")
	return ""
}

type testServer struct {
	base   string
	client *http.Client
	cmd    *exec.Cmd
	env    []string
}

func startServer(t *testing.T, bin, dir, dbURL, mediaPort string) *testServer {
	t.Helper()
	port := freierPort(t)
	env := umgebung(
		"SPEAKEASY_SERVER_NAME=sicherung.example.org",
		"SPEAKEASY_DATA_DIR="+dir,
		"SPEAKEASY_DATABASE_URL="+dbURL,
		"SPEAKEASY_LISTEN=127.0.0.1:"+port,
		"SPEAKEASY_ALLOW_INSECURE_HTTP=true",
		"SPEAKEASY_PUBLIC_BASE_URL=http://127.0.0.1:"+port,
		"SPEAKEASY_MEDIA_PORT="+mediaPort,
	)
	cmd, log := starte(t, bin, env)
	jar, _ := cookiejar.New(nil)
	s := &testServer{base: "http://127.0.0.1:" + port, client: &http.Client{Jar: jar, Timeout: 20 * time.Second}, cmd: cmd, env: env}
	// Bis zu 20 s warten (statt 5 s wie warteBis): Die wiederhergestellte Instanz spielt beim Start
	// Migrationen und Schlüssel ein und war in der CI unter Last gelegentlich langsamer. Schlägt es fehl,
	// gehört das Server-Log in die Meldung, sonst steht dort nur „connection refused“.
	var letzterFehler error
	for i := 0; i < 400; i++ {
		resp, err := s.client.Get(s.base + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			return s
		}
		letzterFehler = err
		time.Sleep(50 * time.Millisecond)
	}
	s.stop() // erst beenden: danach schreibt der Prozess nicht mehr ins Log (kein gleichzeitiger Zugriff)
	t.Fatalf("Server unter %s nicht erreichbar: %v\nServer-Log:\n%s", s.base, letzterFehler, log.String())
	return nil
}

func (s *testServer) stop() {
	_ = s.cmd.Process.Kill()
	_, _ = s.cmd.Process.Wait()
}

func (s *testServer) do(t *testing.T, method, path string, body any, extra map[string]string) (int, map[string]any) {
	t.Helper()
	var rd io.Reader
	if raw, ok := body.([]byte); ok {
		rd = bytes.NewReader(raw)
	} else if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, s.base+path, rd)
	req.Header.Set("Origin", s.base)
	if body != nil {
		if _, ok := body.([]byte); !ok {
			req.Header.Set("Content-Type", "application/json")
		}
	}
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	if m == nil {
		m = map[string]any{"_raw": string(raw)}
	}
	return resp.StatusCode, m
}

// neueDatenbank legt eine eigene, leere Datenbank an (nicht nur ein Schema) und löscht sie nach dem Test. Das ist wie
// im Betrieb: pg_dump sichert eine ganze Datenbank, und dem Server gehört genau eine. Ein Schema in der gemeinsamen
// Testdatenbank würde die Schemata aller anderen Tests mitsichern.
func neueDatenbank(t *testing.T) string {
	t.Helper()
	base := dbtest.BaseURL(t)
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("bk_%d_%d", os.Getpid(), time.Now().UnixNano()%1_000_000_000)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		admin.Close()
		t.Fatalf("Datenbank anlegen: %v", err)
	}
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, _ = admin.Exec(c, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		admin.Close()
	})
	u.Path = "/" + name
	return u.String()
}

func tabellenZahl(t *testing.T, dbURL string) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	p, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	var n int
	if err := p.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema = current_schema()`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// verlauf liefert Text und Position aller Nachrichten eines Raums über die Schnittstelle des Servers.
func verlauf(t *testing.T, s *testServer, room string) []string {
	t.Helper()
	code, m := s.do(t, "GET", "/api/v1/rooms/"+url.PathEscape(room)+"/events?after=0&limit=100", nil, nil)
	if code != 200 {
		t.Fatalf("Verlauf: %d %v", code, m)
	}
	evs, _ := m["events"].([]any)
	var out []string
	for _, e := range evs {
		ev := e.(map[string]any)
		c, _ := ev["content"].(map[string]any)
		out = append(out, fmt.Sprintf("%v|%v|%v", ev["seq"], ev["type"], c["body"]))
	}
	return out
}

func skript(t *testing.T, args []string, env ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("sh", append([]string{skriptPfad(t)}, args...)...)
	e := umgebung()
	e = append(e, env...)
	e = append(e, "PGBIN="+pgProgramme(t))
	cmd.Env = e
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func TestT13_SicherungUndWiederherstellung(t *testing.T) {
	bin := bauen(t)
	pgProgramme(t)

	// ---- Quelle: echter Server mit echten Daten ----
	dirA := t.TempDir()
	dbA := neueDatenbank(t)
	a := startServer(t, bin, dirA, dbA, freierMedienPort(t))

	// Einladung wie ein Betreiber, Konto, Raum, Nachrichten, Datei.
	cmd := exec.Command(bin, "invite", "-role", "owner", "-uses", "1")
	cmd.Env = umgebung(
		"SPEAKEASY_SERVER_NAME=sicherung.example.org", "SPEAKEASY_DATA_DIR="+dirA, "SPEAKEASY_DATABASE_URL="+dbA,
		"SPEAKEASY_ALLOW_INSECURE_HTTP=true", "SPEAKEASY_PUBLIC_BASE_URL="+a.base,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("invite: %v %s", err, out)
	}
	var invite string
	for _, l := range strings.Split(string(out), "\n") {
		if i := strings.Index(l, "/#/einladung/"); i >= 0 {
			invite = strings.TrimSpace(l[i+len("/#/einladung/"):])
		}
	}
	if invite == "" {
		t.Fatalf("kein Einladungslink in: %s", out)
	}
	if code, m := a.do(t, "POST", "/api/v1/register", map[string]any{"invite": invite, "username": "sicher", "display_name": "Sicher", "password": "korrektes pferd batterie"}, nil); code != 201 {
		t.Fatalf("Konto anlegen: %d %v", code, m)
	}
	code, m := a.do(t, "POST", "/api/v1/rooms", map[string]any{"name": "archiv", "visibility": "community"}, nil)
	if code != 201 {
		t.Fatalf("Raum anlegen: %d %v", code, m)
	}
	room := m["room"].(map[string]any)["room_id"].(string)
	for i := 1; i <= 7; i++ {
		body := fmt.Sprintf("Nachricht %d mit Umlauten äöü und Code `x := %d`", i, i)
		if code, m := a.do(t, "POST", "/api/v1/rooms/"+url.PathEscape(room)+"/events", map[string]any{
			"type": "chat.message.v1", "content": map[string]any{"body": body}, "txn_id": fmt.Sprintf("t13-%d", i)}, nil); code != 201 {
			t.Fatalf("Nachricht %d: %d %v", i, code, m)
		}
	}
	datei := []byte("Inhalt der Anlage: \x00\x01\x02 mit Binärdaten und Zeilenumbruch\n")
	code, m = a.do(t, "POST", "/api/v1/rooms/"+url.PathEscape(room)+"/attachments?name=anlage.bin", datei, map[string]string{"Content-Type": "application/octet-stream"})
	if code != 201 {
		t.Fatalf("Anhang: %d %v", code, m)
	}
	attID := fmt.Sprint(m["id"])
	if code, m := a.do(t, "POST", "/api/v1/rooms/"+url.PathEscape(room)+"/events", map[string]any{
		"type": "chat.message.v1", "content": map[string]any{"body": "mit Anlage", "attachments": []any{map[string]any{"id": m["id"], "name": m["name"], "size": m["size"], "type": m["type"]}}}, "txn_id": "t13-anlage"}, nil); code != 201 {
		t.Fatalf("Nachricht mit Anhang: %d %v", code, m)
	}
	vorher := verlauf(t, a, room)
	if len(vorher) < 9 {
		t.Fatalf("zu wenig Verlauf zum Vergleichen: %v", vorher)
	}

	// ---- Neustart verliert nichts (zweiter Teil von T13) ----
	a.stop()
	a = startServer(t, bin, dirA, dbA, freierMedienPort(t))
	if code, m := a.do(t, "POST", "/api/v1/login", map[string]any{"username": "sicher", "password": "korrektes pferd batterie"}, nil); code != 200 {
		t.Fatalf("Anmeldung nach Neustart: %d %v", code, m)
	}
	if nach := verlauf(t, a, room); strings.Join(nach, "\n") != strings.Join(vorher, "\n") {
		t.Fatalf("Verlauf nach dem Neustart weicht ab:\nvorher %v\nnachher %v", vorher, nach)
	}

	// ---- Sicherung ----
	ziel := t.TempDir()
	sich, err := skript(t, []string{"sichern", ziel}, "SPEAKEASY_DATABASE_URL="+dbA, "SPEAKEASY_DATA_DIR="+dirA)
	if err != nil {
		t.Fatalf("sichern: %v\n%s", err, sich)
	}
	sich = strings.TrimSpace(strings.Split(sich, "\n")[len(strings.Split(sich, "\n"))-1])
	a.stop()

	// ---- Wiederherstellung auf frischer Instanz (andere Datenbank, anderes Verzeichnis) ----
	dirB := filepath.Join(t.TempDir(), "neu")
	dbB := neueDatenbank(t)
	if out, err := skript(t, []string{"zurueck", sich}, "SPEAKEASY_DATABASE_URL="+dbB, "SPEAKEASY_DATA_DIR="+dirB); err != nil {
		t.Fatalf("zurueck: %v\n%s", err, out)
	}
	b := startServer(t, bin, dirB, dbB, freierMedienPort(t))
	defer b.stop()

	// Dieselbe Anmeldung gilt, derselbe Verlauf, dieselbe Datei.
	if code, m := b.do(t, "POST", "/api/v1/login", map[string]any{"username": "sicher", "password": "korrektes pferd batterie"}, nil); code != 200 {
		t.Fatalf("Anmeldung auf der wiederhergestellten Instanz: %d %v", code, m)
	}
	if nach := verlauf(t, b, room); strings.Join(nach, "\n") != strings.Join(vorher, "\n") {
		t.Fatalf("Verlauf nach der Wiederherstellung weicht ab:\nvorher %v\nnachher %v", vorher, nach)
	}
	code, m = b.do(t, "GET", "/api/v1/attachments/"+attID+"/link", nil, nil)
	if code != 200 {
		t.Fatalf("Link zur Anlage: %d %v", code, m)
	}
	u, _ := m["url"].(string)
	req, _ := http.NewRequest("GET", b.base+u, nil)
	resp, err := b.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.Equal(got, datei) {
		t.Fatalf("Anlage nach Wiederherstellung: Status %d, %d Bytes statt %d", resp.StatusCode, len(got), len(datei))
	}
	// Der Servername ist derselbe geblieben (identity.json ist im Verzeichnis gesichert worden).
	if raw, err := os.ReadFile(filepath.Join(dirB, "identity.json")); err != nil || !strings.Contains(string(raw), "sicherung.example.org") {
		t.Fatalf("identity.json fehlt oder falsch: %v %s", err, raw)
	}
}

func TestT13_WiederherstellungSchuetztVorUeberschreiben(t *testing.T) {
	bin := bauen(t)
	pgProgramme(t)
	dirA := t.TempDir()
	dbA := neueDatenbank(t)
	a := startServer(t, bin, dirA, dbA, freierMedienPort(t))
	a.stop()
	ziel := t.TempDir()
	sich, err := skript(t, []string{"sichern", ziel}, "SPEAKEASY_DATABASE_URL="+dbA, "SPEAKEASY_DATA_DIR="+dirA)
	if err != nil {
		t.Fatalf("sichern: %v\n%s", err, sich)
	}
	sich = strings.TrimSpace(strings.Split(sich, "\n")[len(strings.Split(sich, "\n"))-1])

	// Zieldatenbank nicht leer: Die Quelle selbst ist nicht leer.
	if out, err := skript(t, []string{"zurueck", sich}, "SPEAKEASY_DATABASE_URL="+dbA, "SPEAKEASY_DATA_DIR="+filepath.Join(t.TempDir(), "x")); err == nil || !strings.Contains(out, "nicht leer") {
		t.Fatalf("nicht leere Datenbank muss abgelehnt werden: err=%v out=%s", err, out)
	}
	// Zielverzeichnis nicht leer.
	if out, err := skript(t, []string{"zurueck", sich}, "SPEAKEASY_DATABASE_URL="+neueDatenbank(t), "SPEAKEASY_DATA_DIR="+dirA); err == nil || !strings.Contains(out, "nicht leer") {
		t.Fatalf("nicht leeres Verzeichnis muss abgelehnt werden: err=%v out=%s", err, out)
	}
	// Beschädigte Sicherung: ein Byte angehängt. Das Ziel muss danach unberührt sein.
	kaputt := filepath.Join(t.TempDir(), "kaputt")
	if err := exec.Command("cp", "-r", sich, kaputt).Run(); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(kaputt, "datenbank.dump"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write([]byte("X"))
	f.Close()
	dbC := neueDatenbank(t)
	dirC := filepath.Join(t.TempDir(), "c")
	if out, err := skript(t, []string{"zurueck", kaputt}, "SPEAKEASY_DATABASE_URL="+dbC, "SPEAKEASY_DATA_DIR="+dirC); err == nil || !strings.Contains(out, "beschädigt") {
		t.Fatalf("beschädigte Sicherung muss erkannt werden: err=%v out=%s", err, out)
	}
	if n := tabellenZahl(t, dbC); n != 0 {
		t.Fatalf("nach abgelehnter Wiederherstellung muss die Zieldatenbank leer bleiben, hat %d Tabellen", n)
	}
	if _, err := os.Stat(dirC); err == nil {
		t.Fatal("nach abgelehnter Wiederherstellung darf das Zielverzeichnis nicht angelegt sein")
	}
}

func TestT13_AufbewahrungUndFehlendeEinstellung(t *testing.T) {
	pgProgramme(t)
	dirA := t.TempDir()
	dbA := neueDatenbank(t)
	ziel := t.TempDir()
	// Ohne Pflichtwerte bricht das Skript klar ab.
	if out, err := skript(t, []string{"sichern", ziel}, "SPEAKEASY_DATABASE_URL=", "SPEAKEASY_DATA_DIR="+dirA); err == nil || !strings.Contains(out, "SPEAKEASY_DATABASE_URL") {
		t.Fatalf("fehlende Datenbank muss gemeldet werden: err=%v out=%s", err, out)
	}
	if out, err := skript(t, []string{"sichern", ziel}, "SPEAKEASY_DATABASE_URL="+dbA, "SPEAKEASY_DATA_DIR="); err == nil || !strings.Contains(out, "SPEAKEASY_DATA_DIR") {
		t.Fatalf("fehlendes Verzeichnis muss gemeldet werden: err=%v out=%s", err, out)
	}
	// Sicherheitsreview 2026-12-10: Ein Ziel IM Datenverzeichnis wird abgelehnt (sonst wandert jede alte Sicherung
	// in die nächste), auch über einen Symlink von außen.
	innen := filepath.Join(dirA, "sicherungen")
	if out, err := skript(t, []string{"sichern", innen}, "SPEAKEASY_DATABASE_URL="+dbA, "SPEAKEASY_DATA_DIR="+dirA); err == nil || !strings.Contains(out, "liegt im Datenverzeichnis") {
		t.Fatalf("Ziel im Datenverzeichnis muss abgelehnt werden: err=%v out=%s", err, out)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dirA, link); err != nil {
		t.Fatal(err)
	}
	if out, err := skript(t, []string{"sichern", filepath.Join(link, "x")}, "SPEAKEASY_DATABASE_URL="+dbA, "SPEAKEASY_DATA_DIR="+dirA); err == nil || !strings.Contains(out, "liegt im Datenverzeichnis") {
		t.Fatalf("Ziel über Symlink im Datenverzeichnis muss abgelehnt werden: err=%v out=%s", err, out)
	}
	// Die Datenbank hat noch keine Tabellen (kein Server lief): Die Sicherung scheitert, und es bleibt keine halbe Sicherung liegen.
	if _, err := skript(t, []string{"sichern", ziel}, "SPEAKEASY_DATABASE_URL="+dbA, "SPEAKEASY_DATA_DIR="+dirA); err == nil {
		t.Fatal("ohne Tabelle events muss die Sicherung scheitern")
	}
	// Die leere Sperrdatei .sperre bleibt absichtlich liegen; sie ist keine Sicherung.
	rest, _ := filepath.Glob(filepath.Join(ziel, "sicherung-*"))
	hidden, _ := filepath.Glob(filepath.Join(ziel, ".neu-*"))
	if len(rest) != 0 || len(hidden) != 0 {
		t.Fatalf("nach gescheiterter Sicherung darf nichts liegen bleiben: %v %v", rest, hidden)
	}
}

// Löst ein Zeitgeber doppelt aus (oder startet jemand von Hand während des nächtlichen Laufs), dürfen sich die
// Sicherungen nicht in die Quere kommen. Früher räumten gleichzeitige Läufe sich gegenseitig die Arbeitsordner weg.
func TestT13_GleichzeitigeSicherungenKommenSichNichtInDieQuere(t *testing.T) {
	pgProgramme(t)
	db := neueDatenbank(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	// Die Sicherung braucht nur die Tabellen für den Vergleichsstand, nicht den ganzen Server.
	for _, q := range []string{
		"CREATE TABLE rooms (id bigint PRIMARY KEY, room_id text)",
		"CREATE TABLE events (room_pk bigint, seq bigint, event_id text)",
		"INSERT INTO rooms VALUES (1, '!a:example.org')",
		"INSERT INTO events VALUES (1, 1, 'e1')",
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	pool.Close()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "datei"), []byte("inhalt"), 0o600); err != nil {
		t.Fatal(err)
	}
	ziel := t.TempDir()
	const n = 6
	fehler := make(chan string, n)
	for i := 0; i < n; i++ {
		go func() {
			out, err := skript(t, []string{"sichern", ziel}, "SPEAKEASY_DATABASE_URL="+db, "SPEAKEASY_DATA_DIR="+dir, "SPEAKEASY_BACKUP_KEEP=50")
			if err != nil {
				fehler <- fmt.Sprintf("%v: %s", err, out)
				return
			}
			fehler <- ""
		}()
	}
	for i := 0; i < n; i++ {
		if f := <-fehler; f != "" {
			t.Errorf("gleichzeitige Sicherung gescheitert: %s", f)
		}
	}
	fertig, _ := filepath.Glob(filepath.Join(ziel, "sicherung-*", "pruefsummen.txt"))
	if len(fertig) != n {
		t.Fatalf("erwartet %d vollständige Sicherungen, gefunden %d", n, len(fertig))
	}
	if halb, _ := filepath.Glob(filepath.Join(ziel, ".neu-*")); len(halb) != 0 {
		t.Fatalf("halbe Sicherungen übrig: %v", halb)
	}
}

// ---- Prüfbericht (pruefer-code): Befunde 1 bis 5, 8, 9 ----

// einfacheDatenbank legt die zwei Tabellen an, die das Skript für den Vergleichsstand liest.
func einfacheDatenbank(t *testing.T) string {
	t.Helper()
	db := neueDatenbank(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for _, q := range []string{
		"CREATE TABLE rooms (id bigint PRIMARY KEY, room_id text)",
		"CREATE TABLE events (room_pk bigint, seq bigint, event_id text)",
		"INSERT INTO rooms VALUES (1, '!a:example.org')",
		"INSERT INTO events VALUES (1, 1, 'e1')",
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func sicherungen(t *testing.T, ziel string) []string {
	t.Helper()
	g, _ := filepath.Glob(filepath.Join(ziel, "sicherung-*"))
	var out []string
	for _, p := range g {
		out = append(out, filepath.Base(p))
	}
	return out
}

// Befund 1: Das Passwort der Datenbank darf nicht in den Argumenten der PostgreSQL-Programme stehen (sichtbar mit ps).
// Die Hüllprogramme schreiben Argumente und PGPASSWORD mit und rufen dann das echte Programm auf.
func TestT13_PasswortStehtNichtInDenArgumenten(t *testing.T) {
	echt := pgProgramme(t)
	hue := t.TempDir()
	logDatei := filepath.Join(t.TempDir(), "aufrufe.log")
	for _, prog := range []string{"pg_dump", "pg_restore", "psql"} {
		sk := fmt.Sprintf("#!/bin/sh\n{ echo \"ARGS: $*\"; echo \"PGPASSWORD=${PGPASSWORD:-}\"; } >> %q\nexec %q \"$@\"\n", logDatei, filepath.Join(echt, prog))
		if err := os.WriteFile(filepath.Join(hue, prog), []byte(sk), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	const geheim = "Geh@eim/x:y%z"
	db := einfacheDatenbank(t)
	u, err := url.Parse(db)
	if err != nil {
		t.Fatal(err)
	}
	// Eigene Rolle mit genau diesem Passwort: Prüft der Datenbankserver Passwörter (CI-Dienst mit md5/scram), muss das
	// entkodierte Passwort stimmen. Bisher setzte der Test ein erfundenes Passwort für den vorhandenen Benutzer; das
	// fiel nur auf Servern ohne Passwortprüfung (lokale devdb mit trust) nicht auf, in der CI scheiterte es.
	rolle := pwRolle(t, geheim)
	u.User = url.UserPassword(rolle, geheim)
	mitPasswort := u.String()
	if strings.Contains(mitPasswort, geheim) {
		t.Fatal("Testaufbau: das Passwort muss in der Adresse kodiert stehen")
	}
	dir := t.TempDir()
	ziel := t.TempDir()
	cmd := exec.Command("sh", skriptPfad(t), "sichern", ziel)
	cmd.Env = append(umgebung(), "SPEAKEASY_DATABASE_URL="+mitPasswort, "SPEAKEASY_DATA_DIR="+dir, "PGBIN="+hue)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sichern: %v\n%s", err, out)
	}
	s := sicherungen(t, ziel)
	if len(s) != 1 {
		t.Fatalf("erwartet eine Sicherung: %v", s)
	}
	// Wiederherstellen in eine frische Datenbank, ebenfalls mit Passwort in der Adresse
	u2, _ := url.Parse(neueDatenbank(t))
	u2.User = url.UserPassword(rolle, geheim)
	cmd = exec.Command("sh", skriptPfad(t), "zurueck", filepath.Join(ziel, s[0]))
	cmd.Env = append(umgebung(), "SPEAKEASY_DATABASE_URL="+u2.String(), "SPEAKEASY_DATA_DIR="+filepath.Join(t.TempDir(), "neu"), "PGBIN="+hue)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("zurueck: %v\n%s", err, out)
	}
	b, err := os.ReadFile(logDatei)
	if err != nil {
		t.Fatal(err)
	}
	log := string(b)
	for _, kodiert := range []string{geheim, url.QueryEscape(geheim), "Geh%40eim"} {
		for _, zeile := range strings.Split(log, "\n") {
			if strings.HasPrefix(zeile, "ARGS:") && strings.Contains(zeile, kodiert) {
				t.Fatalf("Passwort steht in den Argumenten: %s", zeile)
			}
		}
	}
	if n := strings.Count(log, "PGPASSWORD="+geheim+"\n"); n < 5 {
		t.Fatalf("PGPASSWORD muss das entkodierte Passwort enthalten (5 Aufrufe erwartet, %d gefunden):\n%s", n, log)
	}
}

// Befund 2: Die Wiederherstellung schreibt nie in eine Datenbank, in der schon etwas liegt, auch nicht in einem
// anderen Schema als dem Standardschema.
func TestT13_WiederherstellungLehntFremdeSchemataAb(t *testing.T) {
	pgProgramme(t)
	quelle := einfacheDatenbank(t)
	dir := t.TempDir()
	ziel := t.TempDir()
	out, err := skript(t, []string{"sichern", ziel}, "SPEAKEASY_DATABASE_URL="+quelle, "SPEAKEASY_DATA_DIR="+dir)
	if err != nil {
		t.Fatalf("sichern: %v\n%s", err, out)
	}
	sich := strings.TrimSpace(out[strings.LastIndex(out, "\n")+1:])
	for name, vorher := range map[string]string{
		"Tabelle in fremdem Schema": "CREATE SCHEMA app; CREATE TABLE app.kunden (id int)",
		"leeres fremdes Schema":     "CREATE SCHEMA app",
		"Tabelle im Standardschema": "CREATE TABLE fremd (id int)",
		"Sicht":                     "CREATE VIEW v AS SELECT 1",
	} {
		db := neueDatenbank(t)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		pool, err := pgxpool.New(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, vorher); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		pool.Close()
		cancel()
		neu := filepath.Join(t.TempDir(), "n")
		o, err := skript(t, []string{"zurueck", sich}, "SPEAKEASY_DATABASE_URL="+db, "SPEAKEASY_DATA_DIR="+neu)
		if err == nil || !strings.Contains(o, "nicht leer") {
			t.Errorf("%s: muss abgelehnt werden: err=%v out=%s", name, err, o)
		}
		if _, e := os.Stat(neu); e == nil {
			t.Errorf("%s: abgelehnt, aber das Zielverzeichnis wurde angelegt", name)
		}
	}
}

// Befund 3 und 9: Die Aufbewahrung behält genau die neuesten KEEP echten Sicherungen und rührt nichts an, was das
// Skript nicht selbst angelegt hat (eigene Kopien, Notizen, Ordner ohne Prüfsummen).
func TestT13_AufbewahrungLoeschtNurEigeneSicherungen(t *testing.T) {
	pgProgramme(t)
	db := einfacheDatenbank(t)
	dir := t.TempDir()
	ziel := t.TempDir()
	fremd := []string{"sicherung-manuell-vor-update", "sicherung-00-alt-kopie", "sicherung-20250101-000000-ohne-endung"}
	for _, f := range fremd {
		if err := os.MkdirAll(filepath.Join(ziel, f), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(ziel, "sicherung-0notiz.txt"), []byte("wichtig"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Zwei alte, aber echte Sicherungen (richtiger Name und Prüfsummendatei) und eine ohne Prüfsummen (halb).
	for _, echt := range []string{"sicherung-20250101-000001", "sicherung-20250101-000002"} {
		_ = os.MkdirAll(filepath.Join(ziel, echt), 0o700)
		_ = os.WriteFile(filepath.Join(ziel, echt, "pruefsummen.txt"), nil, 0o600)
	}
	_ = os.MkdirAll(filepath.Join(ziel, "sicherung-20250101-000003"), 0o700) // passt im Namen, hat aber keine Prüfsummen
	var letzte string
	for i := 0; i < 3; i++ {
		out, err := skript(t, []string{"sichern", ziel}, "SPEAKEASY_DATABASE_URL="+db, "SPEAKEASY_DATA_DIR="+dir, "SPEAKEASY_BACKUP_KEEP=2")
		if err != nil {
			t.Fatalf("sichern: %v\n%s", err, out)
		}
		letzte = filepath.Base(strings.TrimSpace(out[strings.LastIndex(out, "\n")+1:]))
		time.Sleep(1100 * time.Millisecond) // verschiedene Sekunden, damit die Namen verschieden sind
	}
	echte := 0
	for _, s := range sicherungen(t, ziel) {
		if _, err := os.Stat(filepath.Join(ziel, s, "pruefsummen.txt")); err == nil {
			echte++
		}
	}
	if echte != 2 {
		t.Errorf("erwartet genau 2 echte Sicherungen (KEEP=2), gefunden %d: %v", echte, sicherungen(t, ziel))
	}
	if _, err := os.Stat(filepath.Join(ziel, letzte, "pruefsummen.txt")); err != nil {
		t.Errorf("die neueste Sicherung %s muss erhalten bleiben", letzte)
	}
	for _, f := range append(fremd, "sicherung-0notiz.txt", "sicherung-20250101-000003") {
		if _, err := os.Stat(filepath.Join(ziel, f)); err != nil {
			t.Errorf("%s gehört nicht zu den Sicherungen und muss bleiben: %v", f, err)
		}
	}
}

// Befund 4: Nach einem harten Abbruch (SIGKILL) bleibt ein halber Arbeitsordner zurück, in dem ein halber Dump liegen
// kann. Der nächste Lauf räumt ihn weg. Bei SIGTERM räumt das Skript selbst auf.
func TestT13_RestNachHartemAbbruchWirdBeimNaechstenLaufEntfernt(t *testing.T) {
	pgProgramme(t)
	db := einfacheDatenbank(t)
	dir := t.TempDir()
	ziel := t.TempDir()
	rest := filepath.Join(ziel, ".neu-20250101-000000")
	if err := os.MkdirAll(rest, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rest, "datenbank.dump"), []byte("halb"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := skript(t, []string{"sichern", ziel}, "SPEAKEASY_DATABASE_URL="+db, "SPEAKEASY_DATA_DIR="+dir); err != nil {
		t.Fatalf("sichern: %v\n%s", err, out)
	}
	if _, err := os.Stat(rest); err == nil {
		t.Error("der Rest eines abgebrochenen Laufs muss beim nächsten Lauf entfernt werden")
	}
	if h, _ := filepath.Glob(filepath.Join(ziel, ".neu-*")); len(h) != 0 {
		t.Errorf("Arbeitsordner übrig: %v", h)
	}
}

func TestT13_TermAbbruchRaeumtAufUndBeendetMitFehler(t *testing.T) {
	echt := pgProgramme(t)
	hue := t.TempDir()
	// pg_dump wird durch ein langsames Programm ersetzt, damit das Signal sicher mitten im Lauf eintrifft. Es endet nach
	// SIGTERM mit ERFOLG (Code 0): So hängt das Ergebnis allein an der Falle des Skripts. Ein Programm, das nach dem
	// Signal mit Fehler endet, ließe `set -e` das Skript ohnehin abbrechen und die Falle bliebe ungeprüft.
	// Es legt die Dump-Datei an, damit ein Skript, das nach dem Signal weiterliefe, eine vollständige Sicherung
	// erzeugen würde und der Test das sähe.
	sk := "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in --file=*) : > \"${a#--file=}\";; esac; done\ntrap 'exit 0' TERM\nsleep 30 &\nwait\n"
	if err := os.WriteFile(filepath.Join(hue, "pg_dump"), []byte(sk), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"pg_restore", "psql"} {
		if err := os.Symlink(filepath.Join(echt, p), filepath.Join(hue, p)); err != nil {
			t.Fatal(err)
		}
	}
	ziel := t.TempDir()
	cmd := exec.Command("sh", skriptPfad(t), "sichern", ziel)
	cmd.Env = append(umgebung(), "SPEAKEASY_DATABASE_URL="+einfacheDatenbank(t), "SPEAKEASY_DATA_DIR="+t.TempDir(), "PGBIN="+hue)
	// Eigene Prozessgruppe: systemd schickt das Signal an die ganze Gruppe (KillMode=control-group), nicht nur an das
	// Skript. Ein `sh` schiebt ein Signal auf, solange sein Kindprogramm läuft; erst wenn das endet, läuft die Falle.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// warten, bis der Arbeitsordner existiert
	for i := 0; i < 100; i++ {
		if h, _ := filepath.Glob(filepath.Join(ziel, ".neu-*")); len(h) == 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if h, _ := filepath.Glob(filepath.Join(ziel, ".neu-*")); len(h) != 1 {
		t.Fatalf("Arbeitsordner nicht entstanden: %v", h)
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("nach SIGTERM muss das Skript mit Fehler enden")
		}
	case <-time.After(15 * time.Second):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		t.Fatal("das Skript reagiert nicht auf SIGTERM")
	}
	if h, _ := filepath.Glob(filepath.Join(ziel, ".neu-*")); len(h) != 0 {
		t.Errorf("nach SIGTERM darf kein Arbeitsordner bleiben: %v", h)
	}
	if s := sicherungen(t, ziel); len(s) != 0 {
		t.Errorf("nach SIGTERM darf keine Sicherung entstehen: %v", s)
	}
}

// Befund 8: Der Vergleichsstand steht in den Prüfsummen und wird beim Wiederherstellen kontrolliert.
func TestT13_VergleichsstandIstGeschuetzt(t *testing.T) {
	pgProgramme(t)
	db := einfacheDatenbank(t)
	ziel := t.TempDir()
	out, err := skript(t, []string{"sichern", ziel}, "SPEAKEASY_DATABASE_URL="+db, "SPEAKEASY_DATA_DIR="+t.TempDir())
	if err != nil {
		t.Fatalf("sichern: %v\n%s", err, out)
	}
	sich := strings.TrimSpace(out[strings.LastIndex(out, "\n")+1:])
	ps, err := os.ReadFile(filepath.Join(sich, "pruefsummen.txt"))
	if err != nil || !strings.Contains(string(ps), "verlauf.txt") {
		t.Fatalf("verlauf.txt muss in den Prüfsummen stehen: %v\n%s", err, ps)
	}
	f, err := os.OpenFile(filepath.Join(sich, "verlauf.txt"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("gefälscht\n")
	f.Close()
	o, err := skript(t, []string{"zurueck", sich}, "SPEAKEASY_DATABASE_URL="+neueDatenbank(t), "SPEAKEASY_DATA_DIR="+filepath.Join(t.TempDir(), "x"))
	if err == nil || !strings.Contains(o, "beschädigt") {
		t.Fatalf("veränderter Vergleichsstand muss erkannt werden: err=%v out=%s", err, o)
	}
}

// Befund 5: Ändert sich eine Datei, während tar sie liest (zum Beispiel ein Upload), scheitert die Sicherung nicht,
// sondern versucht es erneut.
func TestT13_TarWiederholtBeiGeaenderterDatei(t *testing.T) {
	echt := pgProgramme(t)
	hue := t.TempDir()
	zaehler := filepath.Join(t.TempDir(), "zaehler")
	// Das erste tar endet mit Code 1 (wie GNU tar bei „Datei hat sich beim Lesen geändert“), danach läuft das echte.
	echtesTar, err := exec.LookPath("tar")
	if err != nil {
		t.Fatal(err)
	}
	// Absoluter Pfad: Ein Aufruf über den Suchpfad fände das Hüllprogramm wieder und liefe endlos im Kreis.
	sk := fmt.Sprintf("#!/bin/sh\nif [ ! -e %q ]; then : > %q; %q \"$@\"; exit 1; fi\nexec %q \"$@\"\n", zaehler, zaehler, echtesTar, echtesTar)
	if err := os.WriteFile(filepath.Join(hue, "tar"), []byte(sk), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"pg_dump", "pg_restore", "psql"} {
		if err := os.Symlink(filepath.Join(echt, p), filepath.Join(hue, p)); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "datei"), []byte("x"), 0o600)
	ziel := t.TempDir()
	cmd := exec.Command("sh", skriptPfad(t), "sichern", ziel)
	cmd.Env = append(umgebung(), "SPEAKEASY_DATABASE_URL="+einfacheDatenbank(t), "SPEAKEASY_DATA_DIR="+dir, "PGBIN="+echt,
		"PATH="+hue+":"+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Sicherung muss nach einem Wiederholungsversuch gelingen: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "neuer Versuch") {
		t.Errorf("der Wiederholungsversuch muss gemeldet werden:\n%s", out)
	}
	if s := sicherungen(t, ziel); len(s) != 1 {
		t.Errorf("erwartet eine Sicherung: %v", s)
	}
}

// pwRolle legt eine Anmelde-Rolle mit dem Passwort pw an und räumt sie am Testende wieder ab.
func pwRolle(t *testing.T, pw string) string {
	t.Helper()
	rolle := fmt.Sprintf("bkpw_%d_%d", os.Getpid(), time.Now().UnixNano()%1_000_000_000)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, dbtest.BaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	esc := strings.ReplaceAll(pw, "'", "''")
	// SUPERUSER nur in der Testdatenbank: Die Rolle muss sichern (alle Tabellen lesen) und in eine frische Datenbank
	// zurückspielen dürfen, unabhängig davon, wem die Objekte gehören. Gezielte Rechte oder eine Übertragung des
	// Besitzes scheitern am Bootstrap-Benutzer des CI-Dienstes (REASSIGN OWNED: „required by the database system“).
	if _, err := admin.Exec(ctx, "CREATE ROLE "+rolle+" SUPERUSER LOGIN PASSWORD '"+esc+"'"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if a, err := pgxpool.New(ctx, dbtest.BaseURL(t)); err == nil {
			_, _ = a.Exec(ctx, "DROP OWNED BY "+rolle)
			_, _ = a.Exec(ctx, "DROP ROLE IF EXISTS "+rolle)
			a.Close()
		}
	})
	return rolle
}
