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
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"shipit-connect/internal/db/dbtest"
)

// T13 (Plan 8.5): Die Wiederherstellung aus einer Sicherung auf einer frischen Instanz liefert denselben Verlauf, und
// ein Neustart des Servers verliert nichts. Der Test benutzt die echte Programmdatei, die echte Datenbank und das
// echte Sicherungsskript (deploy/backup/shipit-backup.sh), nichts davon ist nachgebaut.

func skriptPfad(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("../../deploy/backup/shipit-backup.sh")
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
		"SHIPIT_SERVER_NAME=sicherung.example.org",
		"SHIPIT_DATA_DIR="+dir,
		"SHIPIT_DATABASE_URL="+dbURL,
		"SHIPIT_LISTEN=127.0.0.1:"+port,
		"SHIPIT_ALLOW_INSECURE_HTTP=true",
		"SHIPIT_PUBLIC_BASE_URL=http://127.0.0.1:"+port,
		"SHIPIT_MEDIA_PORT="+mediaPort,
	)
	cmd, _ := starte(t, bin, env)
	jar, _ := cookiejar.New(nil)
	s := &testServer{base: "http://127.0.0.1:" + port, client: &http.Client{Jar: jar, Timeout: 20 * time.Second}, cmd: cmd, env: env}
	warteBis(t, s.base+"/healthz")
	return s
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
		"SHIPIT_SERVER_NAME=sicherung.example.org", "SHIPIT_DATA_DIR="+dirA, "SHIPIT_DATABASE_URL="+dbA,
		"SHIPIT_ALLOW_INSECURE_HTTP=true", "SHIPIT_PUBLIC_BASE_URL="+a.base,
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
	sich, err := skript(t, []string{"sichern", ziel}, "SHIPIT_DATABASE_URL="+dbA, "SHIPIT_DATA_DIR="+dirA)
	if err != nil {
		t.Fatalf("sichern: %v\n%s", err, sich)
	}
	sich = strings.TrimSpace(strings.Split(sich, "\n")[len(strings.Split(sich, "\n"))-1])
	a.stop()

	// ---- Wiederherstellung auf frischer Instanz (andere Datenbank, anderes Verzeichnis) ----
	dirB := filepath.Join(t.TempDir(), "neu")
	dbB := neueDatenbank(t)
	if out, err := skript(t, []string{"zurueck", sich}, "SHIPIT_DATABASE_URL="+dbB, "SHIPIT_DATA_DIR="+dirB); err != nil {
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
	sich, err := skript(t, []string{"sichern", ziel}, "SHIPIT_DATABASE_URL="+dbA, "SHIPIT_DATA_DIR="+dirA)
	if err != nil {
		t.Fatalf("sichern: %v\n%s", err, sich)
	}
	sich = strings.TrimSpace(strings.Split(sich, "\n")[len(strings.Split(sich, "\n"))-1])

	// Zieldatenbank nicht leer: Die Quelle selbst ist nicht leer.
	if out, err := skript(t, []string{"zurueck", sich}, "SHIPIT_DATABASE_URL="+dbA, "SHIPIT_DATA_DIR="+filepath.Join(t.TempDir(), "x")); err == nil || !strings.Contains(out, "nicht leer") {
		t.Fatalf("nicht leere Datenbank muss abgelehnt werden: err=%v out=%s", err, out)
	}
	// Zielverzeichnis nicht leer.
	if out, err := skript(t, []string{"zurueck", sich}, "SHIPIT_DATABASE_URL="+neueDatenbank(t), "SHIPIT_DATA_DIR="+dirA); err == nil || !strings.Contains(out, "nicht leer") {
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
	if out, err := skript(t, []string{"zurueck", kaputt}, "SHIPIT_DATABASE_URL="+dbC, "SHIPIT_DATA_DIR="+dirC); err == nil || !strings.Contains(out, "beschädigt") {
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
	if out, err := skript(t, []string{"sichern", ziel}, "SHIPIT_DATABASE_URL=", "SHIPIT_DATA_DIR="+dirA); err == nil || !strings.Contains(out, "SHIPIT_DATABASE_URL") {
		t.Fatalf("fehlende Datenbank muss gemeldet werden: err=%v out=%s", err, out)
	}
	if out, err := skript(t, []string{"sichern", ziel}, "SHIPIT_DATABASE_URL="+dbA, "SHIPIT_DATA_DIR="); err == nil || !strings.Contains(out, "SHIPIT_DATA_DIR") {
		t.Fatalf("fehlendes Verzeichnis muss gemeldet werden: err=%v out=%s", err, out)
	}
	// Die Datenbank hat noch keine Tabellen (kein Server lief): Die Sicherung scheitert, und es bleibt keine halbe Sicherung liegen.
	if _, err := skript(t, []string{"sichern", ziel}, "SHIPIT_DATABASE_URL="+dbA, "SHIPIT_DATA_DIR="+dirA); err == nil {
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
			out, err := skript(t, []string{"sichern", ziel}, "SHIPIT_DATABASE_URL="+db, "SHIPIT_DATA_DIR="+dir, "SHIPIT_BACKUP_KEEP=50")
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
