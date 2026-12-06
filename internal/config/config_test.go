package config

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(m map[string]string) []string {
	var out []string
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	return out
}

func valid() map[string]string {
	return map[string]string{
		"SPEAKEASY_SERVER_NAME":     "chat.example.org",
		"SPEAKEASY_PUBLIC_BASE_URL": "https://chat.example.org/",
		"SPEAKEASY_DATA_DIR":        "/tmp/x",
		"SPEAKEASY_DATABASE_URL":    "postgres://u:geheim@db.example.org/x",
	}
}

func TestLoadOK(t *testing.T) {
	c, err := Load(env(valid()))
	if err != nil {
		t.Fatal(err)
	}
	if c.PublicBaseURL != "https://chat.example.org" {
		t.Errorf("Basisadresse nicht normalisiert: %q", c.PublicBaseURL)
	}
	if c.Listen != ":8080" || c.LogLevel != "info" || c.AllowInsecureHTTP || c.SessionDays != 30 || c.ProxyHeader != "" {
		t.Errorf("Standardwerte falsch: %+v", c)
	}
}

// Jeder Pflichtwert muss einzeln fehlen können und dann den Start verhindern (T18).
func TestEveryRequiredValueIsRequired(t *testing.T) {
	n := 0
	for _, f := range Fields {
		if !f.Required {
			continue
		}
		n++
		m := valid()
		delete(m, f.Env)
		_, err := Load(env(m))
		if err == nil || !strings.Contains(err.Error(), f.Env) {
			t.Errorf("fehlendes %s muss den Start verhindern und genannt werden, war: %v", f.Env, err)
		}
	}
	if n == 0 {
		t.Fatal("das Register enthält keine Pflichtwerte")
	}
}

// Pflichtwerte dürfen keinen Standard haben (Adressregel 5.8).
func TestRequiredFieldsHaveNoDefault(t *testing.T) {
	for _, f := range Fields {
		if f.Required && f.Default != "" {
			t.Errorf("%s ist Pflichtwert und darf keinen Standardwert haben", f.Env)
		}
		if f.Summary == "" || f.Details == "" || f.Since == "" || f.Example == "" {
			t.Errorf("%s: Summary, Details, Since und Example sind Pflicht (Handbuch wird daraus erzeugt)", f.Env)
		}
	}
}

func TestRejects(t *testing.T) {
	cases := map[string]map[string]string{
		"http ohne Freigabe":   {"SPEAKEASY_PUBLIC_BASE_URL": "http://chat.example.org"},
		"Pfad in Basisadresse": {"SPEAKEASY_PUBLIC_BASE_URL": "https://chat.example.org/app"},
		"Servername mit IP":    {"SPEAKEASY_SERVER_NAME": "192.0.2.1"},
		"Servername Schema":    {"SPEAKEASY_SERVER_NAME": "https://chat.example.org"},
		"Tippfehler":           {"SPEAKEASY_SERVER_NAMEE": "x"},
		"Loglevel":             {"SPEAKEASY_LOG_LEVEL": "laut"},
		"Bool":                 {"SPEAKEASY_ALLOW_INSECURE_HTTP": "vielleicht"},
		"Datenbank Schema":     {"SPEAKEASY_DATABASE_URL": "mysql://u@db.invalid/x"},
		"Sitzungstage null":    {"SPEAKEASY_SESSION_DAYS": "0"},
		"Sitzungstage Text":    {"SPEAKEASY_SESSION_DAYS": "viele"},
	}
	for name, over := range cases {
		m := valid()
		for k, v := range over {
			m[k] = v
		}
		if _, err := Load(env(m)); err == nil {
			t.Errorf("%s: sollte abgelehnt werden", name)
		}
	}
	m := valid()
	m["SPEAKEASY_PUBLIC_BASE_URL"] = "http://chat.example.org"
	m["SPEAKEASY_ALLOW_INSECURE_HTTP"] = "true"
	if _, err := Load(env(m)); err != nil {
		t.Errorf("http mit Freigabe sollte gehen: %v", err)
	}
}

func TestConfigFileAndPrecedence(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.env")
	body := "# Kommentar\nSPEAKEASY_SERVER_NAME=file.example.org\nSPEAKEASY_PUBLIC_BASE_URL=\"https://file.example.org\"\nSPEAKEASY_DATA_DIR=/tmp/y\nSPEAKEASY_DATABASE_URL=postgres://u:p@db.example.org/y\n"
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(env(map[string]string{ConfigFileEnv: p}))
	if err != nil || c.ServerName != "file.example.org" {
		t.Fatalf("Datei: %v %+v", err, c)
	}
	c, err = Load(env(map[string]string{ConfigFileEnv: p, "SPEAKEASY_SERVER_NAME": "env.example.org"}))
	if err != nil || c.ServerName != "env.example.org" {
		t.Fatalf("Umgebung muss Vorrang haben: %v %+v", err, c)
	}
	if _, err := Load(env(map[string]string{ConfigFileEnv: p + ".fehlt"})); err == nil {
		t.Fatal("fehlende Datei muss melden")
	}
}

// Das Datenbankpasswort darf in keiner Ausgabe der Konfiguration auftauchen.
func TestSecretsNotInRedacted(t *testing.T) {
	c, err := Load(env(valid()))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range c.Redacted() {
		if strings.Contains(v, "geheim") || strings.Contains(v, "postgres://") {
			t.Errorf("Redacted()[%s] enthält ein Geheimnis: %q", k, v)
		}
	}
	m := valid()
	m["SPEAKEASY_DATABASE_URL"] = "mysql://u:geheim@db.invalid/x"
	if _, err := Load(env(m)); err == nil || strings.Contains(err.Error(), "geheim") {
		t.Errorf("Fehlermeldung darf das Passwort nicht enthalten: %v", err)
	}
}

// Ohne SPEAKEASY_PUBLIC_BASE_URL startet der Server im Host-Modus (ADR 0007): kein Pflichtwert, keine Adresse im Code.
func TestPublicBaseURLIsOptionalAndEmptyMeansHostMode(t *testing.T) {
	m := valid()
	delete(m, "SPEAKEASY_PUBLIC_BASE_URL")
	c, err := Load(env(m))
	if err != nil {
		t.Fatalf("ohne Basisadresse muss der Server starten: %v", err)
	}
	if c.PublicBaseURL != "" {
		t.Errorf("Host-Modus heißt leere Basisadresse, war %q", c.PublicBaseURL)
	}
	// Ein gesetzter, aber falscher Wert wird weiter abgelehnt (kein stilles Zurückfallen in den Host-Modus)
	for name, v := range map[string]string{"Pfad": "https://chat.example.org/x", "Schema": "ftp://chat.example.org", "http ohne Freigabe": "http://chat.example.org", "ohne Host": "https://"} {
		m := valid()
		m["SPEAKEASY_PUBLIC_BASE_URL"] = v
		if _, err := Load(env(m)); err == nil {
			t.Errorf("%s: %q muss abgelehnt werden", name, v)
		}
	}
	// Ein leerer Wert zählt wie nicht gesetzt
	m = valid()
	m["SPEAKEASY_PUBLIC_BASE_URL"] = ""
	if c, err := Load(env(m)); err != nil || c.PublicBaseURL != "" {
		t.Errorf("leerer Wert: %v %+v", err, c)
	}
}

func TestTrustedProxies(t *testing.T) {
	c := &Config{}
	for ip, want := range map[string]bool{"127.0.0.1": true, "::1": true, "198.51.100.5": false, "203.0.113.1": false} {
		if got := c.TrustsProxy(net.ParseIP(ip)); got != want {
			t.Errorf("ohne Liste %s: %v statt %v", ip, got, want)
		}
	}
	if c.TrustsProxy(nil) {
		t.Error("keine Adresse ist kein Proxy")
	}
	// Eingetragen: eine Einzeladresse (198.51.100.5), ein IPv4-Bereich (203.0.113.0/25) und ein IPv6-Bereich (2001:db8:1::/48).
	for _, e := range []string{"198.51.100.5", "203.0.113.0/25", "2001:db8::1", "2001:db8:1::/48"} {
		n, err := ParseProxyNet(e)
		if err != nil {
			t.Fatalf("%s: %v", e, err)
		}
		c.TrustedProxies = append(c.TrustedProxies, n)
	}
	for ip, want := range map[string]bool{
		"198.51.100.5": true, "198.51.100.6": false, // Einzeladresse trifft nur sich selbst
		"203.0.113.1": true, "203.0.113.127": true, "203.0.113.128": false, // Bereichsgrenze /25
		"2001:db8::1": true, "2001:db8::2": false,
		"2001:db8:1::7": true, "2001:db8:2::7": false,
		"127.0.0.1": false, // mit eingetragener Liste gilt Loopback nicht mehr automatisch
	} {
		if got := c.TrustsProxy(net.ParseIP(ip)); got != want {
			t.Errorf("mit Liste %s: %v statt %v", ip, got, want)
		}
	}
	for _, schlecht := range []string{"nicht-ip", "300.1.1.1", "198.51.100.0/99", "198.51.100.0/"} {
		if _, err := ParseProxyNet(schlecht); err == nil {
			t.Errorf("%q muss abgelehnt werden", schlecht)
		}
	}
}
