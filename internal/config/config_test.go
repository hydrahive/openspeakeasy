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

// withSearch tauscht DefaultConfigFileSearch für die Dauer von f aus und stellt danach den
// ursprünglichen Wert wieder her (Tests dürfen nicht wirklich unter /etc schreiben).
func withSearch(t *testing.T, paths []string, f func()) {
	t.Helper()
	old := DefaultConfigFileSearch
	DefaultConfigFileSearch = paths
	defer func() { DefaultConfigFileSearch = old }()
	f()
}

// Die Suchreihenfolge greift nur, wenn SPEAKEASY_CONFIG_FILE NICHT gesetzt ist; die erste
// vorhandene Datei aus der Liste zählt.
func TestConfigFileSearchOrder(t *testing.T) {
	dir := t.TempDir()
	erste := filepath.Join(dir, "erste.env")
	zweite := filepath.Join(dir, "zweite.env")
	fehlend := filepath.Join(dir, "fehlt.env")
	body := func(name string) string {
		return "SPEAKEASY_SERVER_NAME=" + name + ".example.org\nSPEAKEASY_PUBLIC_BASE_URL=https://" + name + ".example.org\nSPEAKEASY_DATA_DIR=/tmp/x\nSPEAKEASY_DATABASE_URL=postgres://u:p@db.example.org/x\n"
	}
	if err := os.WriteFile(zweite, []byte(body("zweite")), 0o600); err != nil {
		t.Fatal(err)
	}
	// Nur die zweite existiert: Sie wird trotz Position 2 gelesen.
	withSearch(t, []string{fehlend, zweite}, func() {
		c, err := Load(nil)
		if err != nil || c.ServerName != "zweite.example.org" {
			t.Fatalf("Suchreihenfolge (nur zweite existiert): %v %+v", err, c)
		}
	})
	// Beide existieren: Die erste in der Liste gewinnt.
	if err := os.WriteFile(erste, []byte(body("erste")), 0o600); err != nil {
		t.Fatal(err)
	}
	withSearch(t, []string{erste, zweite}, func() {
		c, err := Load(nil)
		if err != nil || c.ServerName != "erste.example.org" {
			t.Fatalf("Suchreihenfolge (beide existieren): %v %+v", err, c)
		}
	})
	// SPEAKEASY_CONFIG_FILE hat Vorrang vor der Suchreihenfolge, auch wenn die eingetragene Datei fehlt
	// (dann meldet Load einen Fehler über die fehlende Datei, statt stillschweigend die Suche zu nutzen).
	withSearch(t, []string{erste, zweite}, func() {
		if _, err := Load(env(map[string]string{ConfigFileEnv: fehlend})); err == nil {
			t.Fatal("SPEAKEASY_CONFIG_FILE mit fehlender Datei muss melden, nicht auf die Suche zurückfallen")
		}
	})
	// Keine der Dateien existiert: Load liest nur aus der Umgebung (unverändertes Verhalten).
	withSearch(t, []string{fehlend}, func() {
		c, err := Load(env(valid()))
		if err != nil || c.ServerName != "chat.example.org" {
			t.Fatalf("ohne vorhandene Datei muss die Umgebung gelten: %v %+v", err, c)
		}
	})
}

func TestSetupNeeded(t *testing.T) {
	dir := t.TempDir()
	vorhanden := filepath.Join(dir, "vorhanden.env")
	if err := os.WriteFile(vorhanden, []byte("SPEAKEASY_SERVER_NAME=x.example.org\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fehlend := filepath.Join(dir, "fehlt.env")

	// Vollständige Umgebung, keine Konfigurationsdatei gefunden: kein Einrichtungsmodus.
	withSearch(t, []string{fehlend}, func() {
		if SetupNeeded(env(valid())) {
			t.Error("vollständige Konfiguration darf keinen Einrichtungsmodus auslösen")
		}
	})
	// Ein Pflichtwert fehlt, keine Konfigurationsdatei gefunden: Einrichtungsmodus.
	withSearch(t, []string{fehlend}, func() {
		m := valid()
		delete(m, "SPEAKEASY_SERVER_NAME")
		if !SetupNeeded(env(m)) {
			t.Error("fehlender Pflichtwert ohne Konfigurationsdatei muss den Einrichtungsmodus auslösen")
		}
	})
	// Ein Pflichtwert fehlt, aber eine Konfigurationsdatei WURDE gefunden: kein Einrichtungsmodus (ob sie
	// den fehlenden Wert tatsächlich liefert, prüft dann Load — SetupNeeded fragt nur, ob überhaupt eine
	// Datei da ist, auf die man setzen kann).
	withSearch(t, []string{vorhanden}, func() {
		m := valid()
		delete(m, "SPEAKEASY_SERVER_NAME")
		if SetupNeeded(env(m)) {
			t.Error("eine gefundene Konfigurationsdatei darf den Einrichtungsmodus nicht auslösen")
		}
	})
	// SPEAKEASY_CONFIG_FILE zeigt auf eine noch nicht vorhandene Datei (erster Start eines Dienstes) und ein
	// Pflichtwert fehlt: Einrichtungsmodus, der Assistent schreibt die Datei genau dorthin.
	withSearch(t, []string{fehlend}, func() {
		m := valid()
		delete(m, "SPEAKEASY_SERVER_NAME")
		m["SPEAKEASY_CONFIG_FILE"] = filepath.Join(dir, "kommt-noch.env")
		if !SetupNeeded(env(m)) {
			t.Error("gesetzte, aber noch fehlende Konfigurationsdatei muss den Einrichtungsmodus auslösen")
		}
		if _, err := Load(env(m)); err == nil {
			t.Error("Load muss eine ausdrücklich genannte, fehlende Datei weiter als Fehler melden")
		}
	})
	// SPEAKEASY_SETUP=1 erzwingt den Modus, auch bei vollständiger Konfiguration.
	withSearch(t, []string{fehlend}, func() {
		m := valid()
		m["SPEAKEASY_SETUP"] = "1"
		if !SetupNeeded(env(m)) {
			t.Error("SPEAKEASY_SETUP=1 muss den Einrichtungsmodus erzwingen")
		}
		m["SPEAKEASY_SETUP"] = "true"
		if !SetupNeeded(env(m)) {
			t.Error("SPEAKEASY_SETUP=true muss den Einrichtungsmodus erzwingen")
		}
		m["SPEAKEASY_SETUP"] = "false"
		if SetupNeeded(env(m)) {
			t.Error("SPEAKEASY_SETUP=false darf den Einrichtungsmodus nicht erzwingen")
		}
	})
}

// Die neuen Felder (Setup, SetupListen, TLS) werden geladen und haben die dokumentierten Standardwerte.
func TestSetupFieldsLoadedWithDefaults(t *testing.T) {
	c, err := Load(env(valid()))
	if err != nil {
		t.Fatal(err)
	}
	if c.Setup {
		t.Error("Setup muss ohne Einstellung false sein")
	}
	if c.SetupListen != "127.0.0.1:8080" {
		t.Errorf("SetupListen Standard: %q", c.SetupListen)
	}
	if c.TLS != "off" {
		t.Errorf("TLS Standard: %q", c.TLS)
	}
	m := valid()
	m["SPEAKEASY_SETUP"] = "true"
	m["SPEAKEASY_SETUP_LISTEN"] = "127.0.0.1:9999"
	m["SPEAKEASY_TLS"] = "self"
	c, err = Load(env(m))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Setup || c.SetupListen != "127.0.0.1:9999" || c.TLS != "self" {
		t.Errorf("gesetzte Werte nicht übernommen: %+v", c)
	}
	m["SPEAKEASY_TLS"] = "unbekannt"
	if _, err := Load(env(m)); err == nil {
		t.Error("unbekannter TLS-Wert muss abgelehnt werden")
	}
}

// SPEAKEASY_TLS=acme (ADR 0011, Scheibe 3, Teil B): braucht eine feste, öffentliche https-Adresse mit
// einem Hostnamen (keine IP, kein Loopback). valid() setzt schon https://chat.example.org: das muss reichen.
func TestTLSAcmeBrauchtOeffentlicheHTTPSAdresse(t *testing.T) {
	// Ohne SPEAKEASY_PUBLIC_BASE_URL: Fehler.
	m := valid()
	m["SPEAKEASY_TLS"] = "acme"
	delete(m, "SPEAKEASY_PUBLIC_BASE_URL")
	if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), "SPEAKEASY_TLS=acme") {
		t.Fatalf("acme ohne SPEAKEASY_PUBLIC_BASE_URL muss abbrechen, war: %v", err)
	}

	// Mit http:// statt https://: Fehler (auch mit SPEAKEASY_ALLOW_INSECURE_HTTP, das ändert an der
	// ACME-Prüfung nichts: Eine öffentliche Stelle stellt für http:// kein Zertifikat aus).
	m = valid()
	m["SPEAKEASY_TLS"] = "acme"
	m["SPEAKEASY_PUBLIC_BASE_URL"] = "http://chat.example.org"
	m["SPEAKEASY_ALLOW_INSECURE_HTTP"] = "true"
	if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), "SPEAKEASY_TLS=acme") || !strings.Contains(err.Error(), "https") {
		t.Fatalf("acme mit http:// muss abbrechen, war: %v", err)
	}

	// Mit einer IP-Adresse: Fehler.
	m = valid()
	m["SPEAKEASY_TLS"] = "acme"
	m["SPEAKEASY_PUBLIC_BASE_URL"] = "https://203.0.113.5"
	if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), "SPEAKEASY_TLS=acme") || !strings.Contains(err.Error(), "IP-Adresse") {
		t.Fatalf("acme mit IP-Adresse muss abbrechen, war: %v", err)
	}

	// Mit localhost (Loopback-Name): Fehler.
	m = valid()
	m["SPEAKEASY_TLS"] = "acme"
	m["SPEAKEASY_PUBLIC_BASE_URL"] = "https://localhost"
	m["SPEAKEASY_ALLOW_INSECURE_HTTP"] = "false"
	if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), "SPEAKEASY_TLS=acme") || !strings.Contains(err.Error(), "lokale Adresse") {
		t.Fatalf("acme mit localhost muss abbrechen, war: %v", err)
	}

	// Mit https://chat.example.org (echter Hostname): in Ordnung.
	m = valid()
	m["SPEAKEASY_TLS"] = "acme"
	m["SPEAKEASY_PUBLIC_BASE_URL"] = "https://chat.example.org"
	c, err := Load(env(m))
	if err != nil {
		t.Fatalf("acme mit gültiger https-Domain sollte gehen: %v", err)
	}
	if c.TLS != "acme" {
		t.Errorf("TLS nicht übernommen: %+v", c)
	}
}

// GEGENPROBE zu TestTLSAcmeBrauchtOeffentlicheHTTPSAdresse: self und off/proxy haben KEINE
// zusätzliche Anforderung an SPEAKEASY_PUBLIC_BASE_URL (bleibt optional).
func TestGegenprobeTLSSelfBrauchtKeinePublicBaseURL(t *testing.T) {
	for _, v := range []string{"self", "off", "proxy"} {
		m := valid()
		m["SPEAKEASY_TLS"] = v
		delete(m, "SPEAKEASY_PUBLIC_BASE_URL")
		if _, err := Load(env(m)); err != nil {
			t.Errorf("SPEAKEASY_TLS=%s ohne SPEAKEASY_PUBLIC_BASE_URL sollte weiterhin gehen: %v", v, err)
		}
	}
}

// SPEAKEASY_ACME_DIRECTORY und SPEAKEASY_ACME_EMAIL: leer per Standard, übernommen wenn gesetzt.
// Beide sind nur mit SPEAKEASY_TLS=acme wirksam, aber config.Load prüft das nicht gesondert (das
// Feld bleibt mit jedem TLS-Modus gesetzt verfügbar, so wie SPEAKEASY_HTTP_LISTEN auch).
func TestACMEDirectoryAndEmail(t *testing.T) {
	c, err := Load(env(valid()))
	if err != nil {
		t.Fatal(err)
	}
	if c.ACMEDirectory != "" || c.ACMEEmail != "" {
		t.Errorf("Standard sollte leer sein: %+v", c)
	}
	m := valid()
	m["SPEAKEASY_TLS"] = "acme"
	m["SPEAKEASY_ACME_DIRECTORY"] = "https://acme-test.example.invalid/directory"
	m["SPEAKEASY_ACME_EMAIL"] = "admin@example.org"
	c, err = Load(env(m))
	if err != nil {
		t.Fatal(err)
	}
	if c.ACMEDirectory != "https://acme-test.example.invalid/directory" || c.ACMEEmail != "admin@example.org" {
		t.Errorf("Werte nicht übernommen: %+v", c)
	}
}

// GEGENPROBE: self und off bleiben erlaubt (nicht etwa der ganze TLS-Mechanismus blockiert).
func TestGegenprobeTLSSelfUndOffBleibenErlaubt(t *testing.T) {
	for _, v := range []string{"self", "off", "proxy"} {
		m := valid()
		m["SPEAKEASY_TLS"] = v
		if _, err := Load(env(m)); err != nil {
			t.Errorf("SPEAKEASY_TLS=%s sollte erlaubt sein: %v", v, err)
		}
	}
}

// SPEAKEASY_HTTP_LISTEN: leer per Standard, übernommen wenn gesetzt.
func TestHTTPListen(t *testing.T) {
	c, err := Load(env(valid()))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPListen != "" {
		t.Errorf("HTTPListen Standard sollte leer sein, war %q", c.HTTPListen)
	}
	m := valid()
	m["SPEAKEASY_HTTP_LISTEN"] = ":80"
	c, err = Load(env(m))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPListen != ":80" {
		t.Errorf("HTTPListen nicht übernommen: %q", c.HTTPListen)
	}
}
