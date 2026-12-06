package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openspeakeasy/internal/db/dbtest"
)

// caCertPEM liest die ca.crt, die der Server im Datenverzeichnis angelegt hat (wartet kurz, falls der
// Server noch nicht ganz durchgestartet ist).
func caCertPEM(t *testing.T, dataDir string) []byte {
	t.Helper()
	p := filepath.Join(dataDir, "tls", "ca.crt")
	var letzterFehler error
	for i := 0; i < 100; i++ {
		b, err := os.ReadFile(p)
		if err == nil {
			return b
		}
		letzterFehler = err
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s nicht lesbar: %v", p, letzterFehler)
	return nil
}

// tlsHTTPSServer ist wie testServer (backup_test.go), nur über https mit der eigenen Stelle: der
// Dialer biegt den Hostnamen (für Origin/Host/SNI) auf die tatsächliche Loopback-Adresse um, genau wie
// ein /etc/hosts-Eintrag im echten Betrieb.
type tlsHTTPSServer struct {
	base   string // https://<servername>:<port> (für Origin/Host)
	client *http.Client
	cmd    *exec.Cmd
}

func startTLSSelfServer(t *testing.T, bin, dir, dbURL, serverName, mediaPort string, extraEnv ...string) *tlsHTTPSServer {
	t.Helper()
	port := freierPort(t)
	env := umgebung(append([]string{
		"SPEAKEASY_SERVER_NAME=" + serverName,
		"SPEAKEASY_DATA_DIR=" + dir,
		"SPEAKEASY_DATABASE_URL=" + dbURL,
		"SPEAKEASY_LISTEN=127.0.0.1:" + port,
		"SPEAKEASY_MEDIA_PORT=" + mediaPort,
		"SPEAKEASY_TLS=self",
	}, extraEnv...)...)
	cmd, _ := starte(t, bin, env)
	pem := caCertPEM(t, dir)
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		t.Fatal("ca.crt nicht ins CertPool übernommen")
	}
	jar, _ := cookiejar.New(nil)
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: serverName},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			_, p, _ := net.SplitHostPort(addr)
			return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.1:"+p)
		},
	}
	s := &tlsHTTPSServer{base: "https://" + serverName + ":" + port, client: &http.Client{Jar: jar, Transport: tr, Timeout: 20 * time.Second}, cmd: cmd}
	// warten, bis der https-Dienst wirklich antwortet
	var letzterFehler error
	for i := 0; i < 100; i++ {
		resp, err := s.client.Get(s.base + "/healthz")
		if err == nil {
			resp.Body.Close()
			letzterFehler = nil
			break
		}
		letzterFehler = err
		time.Sleep(50 * time.Millisecond)
	}
	if letzterFehler != nil {
		t.Fatalf("https-Dienst unter %s nicht erreichbar: %v", s.base, letzterFehler)
	}
	return s
}

func (s *tlsHTTPSServer) stop() {
	_ = s.cmd.Process.Kill()
	_, _ = s.cmd.Process.Wait()
}

func (s *tlsHTTPSServer) do(t *testing.T, method, path string, body any) (int, map[string]any, *http.Response) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, s.base+path, rd)
	req.Header.Set("Origin", s.base)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	if m == nil {
		m = map[string]any{"_raw": string(raw)}
	}
	return resp.StatusCode, m, resp
}

// TLS-Test: SPEAKEASY_TLS=self - echter TLS-Handshake per Name (SNI) und per IP (Loopback, ohne SNI), mit
// einem x509.CertPool NUR aus der vom Server selbst erzeugten ca.crt (kein InsecureSkipVerify).
func TestTLSSelf_HandshakePerNameUndIP(t *testing.T) {
	bin := bauen(t)
	dir := t.TempDir()
	port := freierPort(t)
	name := "chat.example.org"
	starte(t, bin, umgebung(
		"SPEAKEASY_SERVER_NAME="+name, "SPEAKEASY_DATA_DIR="+dir, "SPEAKEASY_DATABASE_URL="+dbtest.NewSchema(t),
		"SPEAKEASY_LISTEN=127.0.0.1:"+port, "SPEAKEASY_MEDIA_PORT="+freierMedienPort(t), "SPEAKEASY_TLS=self",
	))
	pem := caCertPEM(t, dir)
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		t.Fatal("ca.crt nicht ins CertPool übernommen")
	}

	// Per Name (SNI): wie ein Browser, der den konfigurierten Servernamen anfragt.
	var connName *tls.Conn
	var err error
	for i := 0; i < 100; i++ {
		connName, err = tls.Dial("tcp", "127.0.0.1:"+port, &tls.Config{RootCAs: pool, ServerName: name})
		if err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("Handshake per Name fehlgeschlagen: %v", err)
	}
	connName.Close()

	// Per IP ohne SNI (Loopback): Zertifikat muss auf die IP ausgestellt sein.
	connIP, err := tls.Dial("tcp", "127.0.0.1:"+port, &tls.Config{RootCAs: pool, ServerName: ""})
	if err != nil {
		t.Fatalf("Handshake per IP ohne SNI fehlgeschlagen: %v", err)
	}
	cs := connIP.ConnectionState()
	if len(cs.PeerCertificates) == 0 {
		t.Fatal("kein Zertifikat erhalten")
	}
	if err := cs.PeerCertificates[0].VerifyHostname("127.0.0.1"); err != nil {
		t.Errorf("Zertifikat passt nicht zur IP 127.0.0.1: %v", err)
	}
	connIP.Close()
}

// GEGENPROBE zu TLS-Test: ohne das eigene ca.crt im Pool (leeres Pool) scheitert derselbe Handshake - belegt,
// dass der obige Test wirklich die ausgestellte Kette prüft.
func TestTLSSelfNegativ_OhneEigeneStelleScheitertHandshake(t *testing.T) {
	bin := bauen(t)
	dir := t.TempDir()
	port := freierPort(t)
	name := "chat.example.org"
	starte(t, bin, umgebung(
		"SPEAKEASY_SERVER_NAME="+name, "SPEAKEASY_DATA_DIR="+dir, "SPEAKEASY_DATABASE_URL="+dbtest.NewSchema(t),
		"SPEAKEASY_LISTEN=127.0.0.1:"+port, "SPEAKEASY_MEDIA_PORT="+freierMedienPort(t), "SPEAKEASY_TLS=self",
	))
	caCertPEM(t, dir) // warten, bis der Server durchgestartet ist

	leeresPool := x509.NewCertPool()
	var letzterFehler error
	ok := false
	for i := 0; i < 40; i++ {
		_, err := tls.Dial("tcp", "127.0.0.1:"+port, &tls.Config{RootCAs: leeresPool, ServerName: name})
		if err == nil {
			ok = true
			break
		}
		letzterFehler = err
		time.Sleep(50 * time.Millisecond)
	}
	if ok {
		t.Fatal("Handshake ohne vertrauenswürdige Stelle im Pool hätte scheitern müssen")
	}
	t.Logf("erwarteter Fehler: %v", letzterFehler)
}

// fingerprintAus sucht "tls_ca_fingerprint_sha256=WERT" im Protokolltext (slog-Textformat: Schlüssel=Wert).
func fingerprintAus(log *bytes.Buffer) string {
	text := log.String()
	idx := strings.Index(text, "tls_ca_fingerprint_sha256=")
	if idx < 0 {
		return ""
	}
	rest := text[idx+len("tls_ca_fingerprint_sha256="):]
	end := strings.IndexAny(rest, " \n")
	if end < 0 {
		end = len(rest)
	}
	return rest[:end]
}

// warteBisTLSReady wartet, bis der Server auf port per https antwortet (geprüft gegen die eigene ca.crt).
// Die Startzeile mit dem Fingerabdruck steht dann sicher im Protokoll: Sie wird vor dem Lauschen geschrieben.
// Ein festes Warten nach dem Anlegen von ca.crt reichte auf der langsameren CI nicht (Lauf 47696202304).
func warteBisTLSReady(t *testing.T, dataDir, port string) {
	t.Helper()
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caCertPEM(t, dataDir)) {
		t.Fatal("ca.crt nicht ins CertPool übernommen")
	}
	c := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	var letzter error
	for i := 0; i < 300; i++ {
		resp, err := c.Get("https://127.0.0.1:" + port + "/healthz")
		if err == nil {
			resp.Body.Close()
			return
		}
		letzter = err
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("https auf Port %s nicht bereit: %v", port, letzter)
}

// TLS-Test: Zweiter Start mit demselben Datenverzeichnis nutzt dieselbe Stelle (Fingerabdruck im Protokoll
// unverändert).
func TestTLSSelf_ZweiterStartNutztDieselbeStelle(t *testing.T) {
	bin := bauen(t)
	dir := t.TempDir()
	name := "chat.example.org"
	dbURL := dbtest.NewSchema(t)

	port1 := freierPort(t)
	cmd1, log1 := starte(t, bin, umgebung(
		"SPEAKEASY_SERVER_NAME="+name, "SPEAKEASY_DATA_DIR="+dir, "SPEAKEASY_DATABASE_URL="+dbURL,
		"SPEAKEASY_LISTEN=127.0.0.1:"+port1, "SPEAKEASY_MEDIA_PORT="+freierMedienPort(t), "SPEAKEASY_TLS=self",
	))
	warteBisTLSReady(t, dir, port1)
	// Erst den Prozess beenden und sein Ende abwarten (cmd.Wait schließt den Schreiber des Puffers ab),
	// dann den Puffer lesen: Solange der Prozess noch läuft, schreibt eine Hintergrund-Goroutine (siehe
	// starte() in e2e_test.go, io.Copy von Stderr) weiter in denselben Puffer - gleichzeitiges Lesen wäre
	// ein Datenrennen (von -race zu Recht gemeldet).
	_ = cmd1.Process.Kill()
	_ = cmd1.Wait()
	fp1 := fingerprintAus(log1)

	port2 := freierPort(t)
	cmd2, log2 := starte(t, bin, umgebung(
		"SPEAKEASY_SERVER_NAME="+name, "SPEAKEASY_DATA_DIR="+dir, "SPEAKEASY_DATABASE_URL="+dbURL,
		"SPEAKEASY_LISTEN=127.0.0.1:"+port2, "SPEAKEASY_MEDIA_PORT="+freierMedienPort(t), "SPEAKEASY_TLS=self",
	))
	warteBisTLSReady(t, dir, port2)
	_ = cmd2.Process.Kill()
	_ = cmd2.Wait()
	fp2 := fingerprintAus(log2)

	if fp1 == "" || fp2 == "" {
		t.Fatalf("Fingerabdruck nicht im Protokoll gefunden: %q / %q", log1.String(), log2.String())
	}
	if fp1 != fp2 {
		t.Errorf("zweiter Start hat eine andere Stelle benutzt: %s != %s", fp1, fp2)
	}
}

// GEGENPROBE zu TLS-Test: ein ANDERES Datenverzeichnis bekommt eine ANDERE Stelle (belegt, dass der
// Fingerabdruck wirklich vom Datenverzeichnis abhängt und nicht konstant im Programm steht).
func TestTLSSelfNegativ_AnderesDatenverzeichnisAndereStelle(t *testing.T) {
	bin := bauen(t)
	name := "chat.example.org"
	dbURL := dbtest.NewSchema(t)

	dirA := t.TempDir()
	portA := freierPort(t)
	cmdA, logA := starte(t, bin, umgebung(
		"SPEAKEASY_SERVER_NAME="+name, "SPEAKEASY_DATA_DIR="+dirA, "SPEAKEASY_DATABASE_URL="+dbURL,
		"SPEAKEASY_LISTEN=127.0.0.1:"+portA, "SPEAKEASY_MEDIA_PORT="+freierMedienPort(t), "SPEAKEASY_TLS=self",
	))
	warteBisTLSReady(t, dirA, portA)
	_ = cmdA.Process.Kill()
	_ = cmdA.Wait()
	fpA := fingerprintAus(logA)

	dirB := t.TempDir()
	portB := freierPort(t)
	cmdB, logB := starte(t, bin, umgebung(
		"SPEAKEASY_SERVER_NAME="+name, "SPEAKEASY_DATA_DIR="+dirB, "SPEAKEASY_DATABASE_URL="+dbtest.NewSchema(t),
		"SPEAKEASY_LISTEN=127.0.0.1:"+portB, "SPEAKEASY_MEDIA_PORT="+freierMedienPort(t), "SPEAKEASY_TLS=self",
	))
	warteBisTLSReady(t, dirB, portB)
	_ = cmdB.Process.Kill()
	_ = cmdB.Wait()
	fpB := fingerprintAus(logB)

	if fpA == "" || fpB == "" {
		t.Fatalf("Fingerabdruck nicht gefunden: %q / %q", fpA, fpB)
	}
	if fpA == fpB {
		t.Error("zwei verschiedene Datenverzeichnisse hätten verschiedene Stellen erzeugen müssen")
	}
}

// TLS-Test: SPEAKEASY_HTTP_LISTEN leitet mit 308 auf https weiter (Host aus der Anfrage, Port aus
// SPEAKEASY_LISTEN); /healthz antwortet dort direkt.
func TestTLSSelf_HTTPWeiterleitungAuf308(t *testing.T) {
	bin := bauen(t)
	dir := t.TempDir()
	name := "chat.example.org"
	httpsPort := freierPort(t)
	httpPort := freierPort(t)
	starte(t, bin, umgebung(
		"SPEAKEASY_SERVER_NAME="+name, "SPEAKEASY_DATA_DIR="+dir, "SPEAKEASY_DATABASE_URL="+dbtest.NewSchema(t),
		"SPEAKEASY_LISTEN=127.0.0.1:"+httpsPort, "SPEAKEASY_MEDIA_PORT="+freierMedienPort(t), "SPEAKEASY_TLS=self",
		"SPEAKEASY_HTTP_LISTEN=127.0.0.1:"+httpPort,
	))
	caCertPEM(t, dir)

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var resp *http.Response
	var err error
	for i := 0; i < 100; i++ {
		resp, err = client.Get("http://127.0.0.1:" + httpPort + "/pfad?x=1")
		if err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("http-Weiterleiter nicht erreichbar: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPermanentRedirect {
		t.Errorf("Status: erwartet 308, war %d", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	want := "https://127.0.0.1:" + httpsPort + "/pfad?x=1"
	if loc != want {
		t.Errorf("Location: erwartet %q, war %q", want, loc)
	}

	// /healthz antwortet DIREKT (keine Weiterleitung).
	hresp, err := http.Get("http://127.0.0.1:" + httpPort + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer hresp.Body.Close()
	if hresp.StatusCode != http.StatusOK {
		t.Errorf("/healthz über http-Weiterleiter: erwartet 200, war %d", hresp.StatusCode)
	}
	b, _ := io.ReadAll(hresp.Body)
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil || m["status"] != "ok" {
		t.Errorf("/healthz-Antwort unerwartet: %s", b)
	}
}

// GEGENPROBE zu TLS-Test: ohne SPEAKEASY_HTTP_LISTEN lauscht dort niemand.
func TestTLSSelfNegativ_OhneHTTPListenKeineWeiterleitung(t *testing.T) {
	bin := bauen(t)
	dir := t.TempDir()
	name := "chat.example.org"
	httpsPort := freierPort(t)
	httpPort := freierPort(t) // bewusst NICHT an SPEAKEASY_HTTP_LISTEN übergeben
	starte(t, bin, umgebung(
		"SPEAKEASY_SERVER_NAME="+name, "SPEAKEASY_DATA_DIR="+dir, "SPEAKEASY_DATABASE_URL="+dbtest.NewSchema(t),
		"SPEAKEASY_LISTEN=127.0.0.1:"+httpsPort, "SPEAKEASY_MEDIA_PORT="+freierMedienPort(t), "SPEAKEASY_TLS=self",
	))
	caCertPEM(t, dir)
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+httpPort, 500*time.Millisecond)
	if err == nil {
		conn.Close()
		t.Fatal("ohne SPEAKEASY_HTTP_LISTEN sollte dort niemand lauschen")
	}
}

// TLS-Test: Anmeldung über https im Host-Modus (keine SPEAKEASY_PUBLIC_BASE_URL) mit SPEAKEASY_TLS=self
// gelingt ohne SPEAKEASY_ALLOW_INSECURE_HTTP, und das Sitzungs-Cookie trägt Secure.
func TestTLSSelf_LoginUeberHTTPSHostModusMitSecureCookie(t *testing.T) {
	bin := bauen(t)
	dir := t.TempDir()
	name := "chat.example.org"
	dbURL := dbtest.NewSchema(t)
	mediaPort := freierMedienPort(t)
	s := startTLSSelfServer(t, bin, dir, dbURL, name, mediaPort)

	// Einladung wie ein Betreiber: `speakeasyd invite -role owner` mit derselben Konfiguration.
	cmdInv := exec.Command(bin, "invite", "-role", "owner", "-uses", "1")
	cmdInv.Env = umgebung("SPEAKEASY_SERVER_NAME="+name, "SPEAKEASY_DATA_DIR="+dir, "SPEAKEASY_DATABASE_URL="+dbURL)
	out, err := cmdInv.CombinedOutput()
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

	code, m, resp := s.do(t, "POST", "/api/v1/register", map[string]any{
		"invite": invite, "username": "besitzerin", "display_name": "Besitzerin", "password": "korrektes pferd batterie bleistift",
	})
	if code != http.StatusCreated {
		t.Fatalf("Registrierung: %d %v", code, m)
	}
	var sessionCookie *http.Cookie
	for _, c := range resp.Cookies() {
		if strings.Contains(c.Name, "speakeasy_session") {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatal("kein Sitzungs-Cookie gesetzt")
	}
	if !sessionCookie.Secure {
		t.Error("Sitzungs-Cookie muss Secure tragen (https, kein SPEAKEASY_ALLOW_INSECURE_HTTP)")
	}
	if !strings.HasPrefix(sessionCookie.Name, "__Host-") {
		t.Errorf("Cookie-Name erwartet Präfix __Host- (echtes https ohne Ausnahme), war %q", sessionCookie.Name)
	}

	// /api/v1/me mit dem Cookie bestätigt die Anmeldung.
	code2, m2, _ := s.do(t, "GET", "/api/v1/me", nil)
	if code2 != http.StatusOK || m2["user"] == nil {
		t.Fatalf("/api/v1/me nach Anmeldung: %d %v", code2, m2)
	}
	s.stop()
}

// GEGENPROBE zu TLS-Test: über den reinen http-Weiterleiter (SPEAKEASY_HTTP_LISTEN, keine TLS-Verbindung,
// kein Programmschnittstellen-Pfad außer /healthz) ist /api/v1/me NICHT erreichbar - der Weiterleiter
// kennt nur / (Weiterleitung) und /healthz (Vorgabe 3), keine Programmschnittstelle.
func TestTLSSelfNegativ_UeberHTTPWeiterleiterKeineAnmeldung(t *testing.T) {
	bin := bauen(t)
	dir := t.TempDir()
	name := "chat.example.org"
	httpsPort := freierPort(t)
	httpPort := freierPort(t)
	starte(t, bin, umgebung(
		"SPEAKEASY_SERVER_NAME="+name, "SPEAKEASY_DATA_DIR="+dir, "SPEAKEASY_DATABASE_URL="+dbtest.NewSchema(t),
		"SPEAKEASY_LISTEN=127.0.0.1:"+httpsPort, "SPEAKEASY_MEDIA_PORT="+freierMedienPort(t), "SPEAKEASY_TLS=self",
		"SPEAKEASY_HTTP_LISTEN=127.0.0.1:"+httpPort,
	))
	caCertPEM(t, dir)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var resp *http.Response
	var err error
	for i := 0; i < 100; i++ {
		resp, err = client.Get("http://127.0.0.1:" + httpPort + "/api/v1/me")
		if err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("http-Weiterleiter nicht erreichbar: %v", err)
	}
	defer resp.Body.Close()
	// Der Weiterleiter kennt /api/v1/me nicht als eigene Route: er liefert die allgemeine
	// Weiterleitung (308) auf https, NICHT die JSON-Antwort der Programmschnittstelle.
	if resp.StatusCode != http.StatusPermanentRedirect {
		t.Errorf("erwartet 308 (Weiterleitung, keine Anmeldung über http möglich), war %d", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if strings.Contains(ct, "application/json") {
		t.Errorf("über den http-Weiterleiter hätte keine JSON-Programmantwort kommen dürfen, Content-Type: %s", ct)
	}
}
