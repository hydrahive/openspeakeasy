package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"openspeakeasy/internal/db/dbtest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// bauen baut die echte Programmdatei einmal pro Testlauf.
func bauen(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "speakeasyd")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Bauen fehlgeschlagen: %v\n%s", err, out)
	}
	return bin
}

func freierPort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return fmt.Sprint(l.Addr().(*net.TCPAddr).Port)
}

// freierMedienPort liefert einen Port, der für UDP UND TCP frei ist (der Medienserver belegt beides). Ein Port,
// der nur für TCP frei war, kollidierte im vollen Lauf mit einem anderen Test, der gerade UDP auf ihm hielt.
func freierMedienPort(t *testing.T) string {
	t.Helper()
	for i := 0; i < 50; i++ {
		u, err := net.ListenUDP("udp", &net.UDPAddr{})
		if err != nil {
			t.Fatal(err)
		}
		port := u.LocalAddr().(*net.UDPAddr).Port
		l, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
		_ = u.Close()
		if err == nil {
			_ = l.Close()
			return fmt.Sprint(port)
		}
	}
	t.Fatal("kein Port gefunden, der für UDP und TCP frei ist")
	return ""
}

// umgebung liefert eine saubere Umgebung ohne geerbte SPEAKEASY_*-Werte.
func umgebung(extra ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "SPEAKEASY_") {
			env = append(env, kv)
		}
	}
	return append(env, extra...)
}

func starte(t *testing.T, bin string, env []string) (*exec.Cmd, *bytes.Buffer) {
	t.Helper()
	cmd := exec.Command(bin)
	cmd.Env = env
	var log bytes.Buffer
	cmd.Stderr = &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
	return cmd, &log
}

func warteBis(t *testing.T, url string) map[string]any {
	t.Helper()
	var letzterFehler error
	for i := 0; i < 100; i++ {
		resp, err := http.Get(url)
		if err == nil {
			defer resp.Body.Close()
			b, _ := io.ReadAll(resp.Body)
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatalf("keine JSON-Antwort von %s: %s", url, b)
			}
			return m
		}
		letzterFehler = err
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("Server unter %s nicht erreichbar: %v", url, letzterFehler)
	return nil
}

// T17: Dieselbe Programmdatei läuft als zwei getrennte Server mit zwei Konfigurationen.
func TestT17_ZweiServerEinBuild(t *testing.T) {
	bin := bauen(t)
	type inst struct{ name, port, dir, dbURL string }
	var is []inst
	for _, n := range []string{"alpha.example.org", "beta.example.org"} {
		// Jede Instanz bekommt ihr eigenes Datenbankschema: zwei Server, zwei getrennte Datenbestände
		is = append(is, inst{n, freierPort(t), t.TempDir(), dbtest.NewSchema(t)})
	}
	for _, i := range is {
		starte(t, bin, umgebung(
			"SPEAKEASY_SERVER_NAME="+i.name,
			"SPEAKEASY_PUBLIC_BASE_URL=https://"+i.name,
			"SPEAKEASY_DATA_DIR="+i.dir,
			"SPEAKEASY_DATABASE_URL="+i.dbURL,
			"SPEAKEASY_LISTEN=127.0.0.1:"+i.port,
			// Zwei Server auf einem Rechner brauchen verschiedene Medienports (der Standard ist für beide derselbe).
			"SPEAKEASY_MEDIA_PORT="+freierMedienPort(t),
		))
	}
	for _, i := range is {
		m := warteBis(t, "http://127.0.0.1:"+i.port+"/.well-known/openspeakeasy/server")
		if m["server_name"] != i.name || m["base_url"] != "https://"+i.name {
			t.Errorf("Instanz %s liefert falsche Identität: %v", i.name, m)
		}
		id, err := os.ReadFile(filepath.Join(i.dir, "identity.json"))
		if err != nil || !strings.Contains(string(id), i.name) {
			t.Errorf("Instanz %s: identity.json fehlt oder falsch: %v %s", i.name, err, id)
		}
	}
	if a, _ := os.ReadFile(filepath.Join(is[0].dir, "identity.json")); strings.Contains(string(a), is[1].name) {
		t.Error("Instanz A darf nichts von Instanz B kennen")
	}

	// Ein Build für alle (Plan T17/T18): Beide Server liefern den Web-Client Byte für Byte gleich aus, und darin
	// steht keiner der beiden Servernamen. Adresse und Name holt der Client beim Start von GET /config.
	// Ist kein Web-Client eingebettet (nur API), entfällt der Teil; `make check` baut ihn vorher.
	holen := func(port, pfad string) (int, []byte) {
		resp, err := http.Get("http://127.0.0.1:" + port + pfad)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}
	codeA, indexA := holen(is[0].port, "/")
	if codeA == http.StatusOK && strings.Contains(strings.ToLower(string(indexA)), "<html") {
		_, indexB := holen(is[1].port, "/")
		if !bytes.Equal(indexA, indexB) {
			t.Error("beide Server müssen dieselbe Startseite ausliefern")
		}
		for _, teil := range skriptePfade(string(indexA)) {
			_, a := holen(is[0].port, teil)
			_, b := holen(is[1].port, teil)
			if len(a) == 0 || !bytes.Equal(a, b) {
				t.Errorf("%s: beide Server müssen dieselben Bytes liefern (Länge %d und %d)", teil, len(a), len(b))
			}
			for _, i := range is {
				if bytes.Contains(a, []byte(i.name)) {
					t.Errorf("%s enthält den Servernamen %s: Der Client-Build darf keine Serveradresse kennen", teil, i.name)
				}
			}
		}
	}
}

// skriptePfade liefert die Pfade der Dateien unter /assets/, auf die die Startseite verweist.
func skriptePfade(html string) []string {
	var out []string
	for _, teil := range strings.Split(html, `"`) {
		if strings.HasPrefix(teil, "/assets/") {
			out = append(out, teil)
		}
	}
	return out
}

// T18: Pflichtwerte, Tippfehler und festgeschriebener Servername.
func TestT18_Pflichtwerte(t *testing.T) {
	bin := bauen(t)
	dir := t.TempDir()
	voll := []string{"SPEAKEASY_SERVER_NAME=a.example.org", "SPEAKEASY_PUBLIC_BASE_URL=https://a.example.org", "SPEAKEASY_DATA_DIR=" + dir, "SPEAKEASY_DATABASE_URL=" + dbtest.NewSchema(t)}

	// SPEAKEASY_DATABASE_URL ist seit ADR 0011 (verwaltete Datenbank) kein Pflichtwert mehr: Ohne sie betreibt speakeasyd
	// eine eigene PostgreSQL-Instanz im Datenverzeichnis.
	for i, fehlt := range []string{"SPEAKEASY_SERVER_NAME", "SPEAKEASY_DATA_DIR"} {
		var env []string
		for _, kv := range voll {
			if !strings.HasPrefix(kv, fehlt+"=") {
				env = append(env, kv)
			}
		}
		cmd := exec.Command(bin, "-check-config")
		cmd.Env = umgebung(env...)
		out, err := cmd.CombinedOutput()
		ee, ok := err.(*exec.ExitError)
		if !ok || ee.ExitCode() != 2 || !strings.Contains(string(out), fehlt) {
			t.Errorf("Fall %d: ohne %s muss mit Code 2 abbrechen und den Namen nennen: err=%v out=%s", i, fehlt, err, out)
		}
	}

	// Die feste Adresse ist kein Pflichtwert mehr (ADR 0007): Ohne sie startet der Server im Host-Modus. Ein
	// gesetzter, aber falscher Wert bricht weiter ab.
	var ohneAdresse []string
	for _, kv := range voll {
		if !strings.HasPrefix(kv, "SPEAKEASY_PUBLIC_BASE_URL=") {
			ohneAdresse = append(ohneAdresse, kv)
		}
	}
	cmd0 := exec.Command(bin, "-check-config")
	cmd0.Env = umgebung(ohneAdresse...)
	if out, err := cmd0.CombinedOutput(); err != nil {
		t.Errorf("ohne SPEAKEASY_PUBLIC_BASE_URL muss der Server starten (Host-Modus): %v %s", err, out)
	}
	cmd0 = exec.Command(bin, "-check-config")
	cmd0.Env = umgebung(append(ohneAdresse, "SPEAKEASY_PUBLIC_BASE_URL=https://a.example.org/pfad")...)
	if out, err := cmd0.CombinedOutput(); err == nil || !strings.Contains(string(out), "SPEAKEASY_PUBLIC_BASE_URL") {
		t.Errorf("falsche Basisadresse muss abbrechen: %v %s", err, out)
	}

	cmd := exec.Command(bin, "-check-config")
	cmd.Env = umgebung(append(voll, "SPEAKEASY_SERVER_NAMEE=tippfehler")...)
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "SPEAKEASY_SERVER_NAMEE") {
		t.Errorf("Tippfehler muss gemeldet werden: %v %s", err, out)
	}

	// Erster Start schreibt den Namen fest; zweiter Start mit anderem Namen wird verweigert.
	port := freierPort(t)
	cmd1, _ := starte(t, bin, umgebung(append(voll, "SPEAKEASY_LISTEN=127.0.0.1:"+port)...))
	warteBis(t, "http://127.0.0.1:"+port+"/healthz")
	_ = cmd1.Process.Kill()
	_, _ = cmd1.Process.Wait()

	cmd2 := exec.Command(bin)
	cmd2.Env = umgebung("SPEAKEASY_SERVER_NAME=andere.example.org", "SPEAKEASY_PUBLIC_BASE_URL=https://a.example.org", "SPEAKEASY_DATA_DIR="+dir, "SPEAKEASY_DATABASE_URL="+voll[3][len("SPEAKEASY_DATABASE_URL="):], "SPEAKEASY_LISTEN=127.0.0.1:"+freierPort(t))
	out, err := cmd2.CombinedOutput()
	ee, ok := err.(*exec.ExitError)
	if !ok || ee.ExitCode() != 2 || !strings.Contains(string(out), "weicht vom gespeicherten Namen ab") {
		t.Errorf("Namenswechsel muss mit Code 2 verweigert werden: err=%v out=%s", err, out)
	}
}
