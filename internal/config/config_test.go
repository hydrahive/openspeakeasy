package config

import (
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
		"SHIPIT_SERVER_NAME":     "chat.example.org",
		"SHIPIT_PUBLIC_BASE_URL": "https://chat.example.org/",
		"SHIPIT_DATA_DIR":        "/tmp/x",
		"SHIPIT_DATABASE_URL":    "postgres://u:geheim@db.example.org/x",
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
		"http ohne Freigabe":   {"SHIPIT_PUBLIC_BASE_URL": "http://chat.example.org"},
		"Pfad in Basisadresse": {"SHIPIT_PUBLIC_BASE_URL": "https://chat.example.org/app"},
		"Servername mit IP":    {"SHIPIT_SERVER_NAME": "192.0.2.1"},
		"Servername Schema":    {"SHIPIT_SERVER_NAME": "https://chat.example.org"},
		"Tippfehler":           {"SHIPIT_SERVER_NAMEE": "x"},
		"Loglevel":             {"SHIPIT_LOG_LEVEL": "laut"},
		"Bool":                 {"SHIPIT_ALLOW_INSECURE_HTTP": "vielleicht"},
		"Datenbank Schema":     {"SHIPIT_DATABASE_URL": "mysql://u@db.invalid/x"},
		"Sitzungstage null":    {"SHIPIT_SESSION_DAYS": "0"},
		"Sitzungstage Text":    {"SHIPIT_SESSION_DAYS": "viele"},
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
	m["SHIPIT_PUBLIC_BASE_URL"] = "http://chat.example.org"
	m["SHIPIT_ALLOW_INSECURE_HTTP"] = "true"
	if _, err := Load(env(m)); err != nil {
		t.Errorf("http mit Freigabe sollte gehen: %v", err)
	}
}

func TestConfigFileAndPrecedence(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.env")
	body := "# Kommentar\nSHIPIT_SERVER_NAME=file.example.org\nSHIPIT_PUBLIC_BASE_URL=\"https://file.example.org\"\nSHIPIT_DATA_DIR=/tmp/y\nSHIPIT_DATABASE_URL=postgres://u:p@db.example.org/y\n"
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(env(map[string]string{ConfigFileEnv: p}))
	if err != nil || c.ServerName != "file.example.org" {
		t.Fatalf("Datei: %v %+v", err, c)
	}
	c, err = Load(env(map[string]string{ConfigFileEnv: p, "SHIPIT_SERVER_NAME": "env.example.org"}))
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
	m["SHIPIT_DATABASE_URL"] = "mysql://u:geheim@db.invalid/x"
	if _, err := Load(env(m)); err == nil || strings.Contains(err.Error(), "geheim") {
		t.Errorf("Fehlermeldung darf das Passwort nicht enthalten: %v", err)
	}
}

// Ohne SHIPIT_PUBLIC_BASE_URL startet der Server im Host-Modus (ADR 0007): kein Pflichtwert, keine Adresse im Code.
func TestPublicBaseURLIsOptionalAndEmptyMeansHostMode(t *testing.T) {
	m := valid()
	delete(m, "SHIPIT_PUBLIC_BASE_URL")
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
		m["SHIPIT_PUBLIC_BASE_URL"] = v
		if _, err := Load(env(m)); err == nil {
			t.Errorf("%s: %q muss abgelehnt werden", name, v)
		}
	}
	// Ein leerer Wert zählt wie nicht gesetzt
	m = valid()
	m["SHIPIT_PUBLIC_BASE_URL"] = ""
	if c, err := Load(env(m)); err != nil || c.PublicBaseURL != "" {
		t.Errorf("leerer Wert: %v %+v", err, c)
	}
}
