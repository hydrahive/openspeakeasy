package config

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"openspeakeasy/internal/servername"
)

// Config sind die geprüften Betreiber-Einstellungen.
type Config struct {
	ServerName        string
	PublicBaseURL     string // ohne abschließenden Schrägstrich; leer = Adresse aus der Anfrage (Host-Modus)
	DataDir           string
	Listen            string
	AllowInsecureHTTP bool
	LogLevel          string
	DatabaseURL       string // Geheimnis: nie ausgeben; leer = verwaltete PostgreSQL-Instanz (ADR 0011)
	PGBin             string // SPEAKEASY_PGBIN: nur wirksam, wenn DatabaseURL leer ist
	SessionDays       int
	ProxyHeader       string
	TrustedProxies    []*net.IPNet // Netze, deren Kopfzeilen (ProxyHeader, X-Forwarded-Proto) gelten; leer = nur Loopback

	// Medienserver (SFU, ADR 0010). Ein einzelner Port genügt sowohl für UDP als auch für TCP (Pion-Mux),
	// damit eine Firewall nur eine Regel braucht (Plan 5.7 N6, 7.2 E2 Schritt 4). Ohne öffentliche Adresse
	// ermittelt der Server die Adressen seiner Netzwerkschnittstellen selbst.
	MediaPort          int
	MediaPublicIPs     []string // leer = Adressen der Netzwerkschnittstellen verwenden
	MediaAllowLoopback bool     // nur für Tests und lokale Entwicklung: Loopback-Kandidaten zulassen

	// Drosselung je Konto (Prüfbericht M1, nur im Arbeitsspeicher, Token-Bucket): Rate als Ereignisse
	// je Sekunde (RatePerSec, kann <1 sein, z. B. 0.33 für „1 alle 3 s“), Burst als Puffergröße.
	RateMessagesPerSec float64
	RateMessagesBurst  int
	RateCallsPerSec    float64
	RateCallsBurst     int
	RateUploadsPerSec  float64
	RateUploadsBurst   int

	// Speicherkontingent für Anhänge je Konto (Prüfbericht M2).
	AttachQuotaMB   int // Tageskontingent je Konto in MiB
	AttachMinFreeMB int // Mindest-Freispeicher im Datenverzeichnis in MiB; Uploads darunter: 507

	// Einrichtungsassistent (ADR-Entwurf, Scheibe 1: nur Server). Setup erzwingt den Einrichtungsmodus
	// unabhängig davon, ob sonst alle Pflichtwerte da wären (zum Beispiel für eine erneute Einrichtung).
	// SetupListen ist die Adresse, auf der der Einrichtungsmodus NUR lauscht (Loopback-Pflicht wird von
	// cmd/speakeasyd geprüft, nicht hier: config kennt noch keine Netzwerkadressen-Semantik dieser Art).
	// TLS wird hier nur gespeichert (Scheibe 3 nutzt sie); Scheibe 1 wertet sie nicht aus.
	Setup       bool
	SetupListen string
	TLS         string // off|proxy|self|acme
	HTTPListen  string // SPEAKEASY_HTTP_LISTEN: leer = aus; nur mit TLS self/acme wirksam (ADR 0011, Scheibe 3 Teil A)

	// ACME (ADR 0011, Scheibe 3, Teil B; nur wirksam mit TLS=acme). ACMEDirectory ist standardmäßig
	// leer: Dann gilt die Voreinstellung von autocert (keine Adresse einer Ausgabestelle im eigenen
	// Code, Adressregel); gesetzt wird sie nur für eine eigene Test-Stelle oder in Tests.
	ACMEDirectory string
	ACMEEmail     string
}

// ConfigFileEnv nennt die Umgebungsvariable, die auf eine optionale Konfigurationsdatei zeigt.
const ConfigFileEnv = "SPEAKEASY_CONFIG_FILE"

// DefaultConfigFileSearch ist die Suchreihenfolge, wenn SPEAKEASY_CONFIG_FILE nicht gesetzt ist: Die
// erste vorhandene Datei wird gelesen. Als Variable (nicht Konstante), damit Tests sie überschreiben
// können, ohne echte Dateien unter /etc anzulegen.
var DefaultConfigFileSearch = []string{"/etc/speakeasy/speakeasy.env", "./speakeasy.env"}

// findConfigFile liefert den Pfad der zu verwendenden Konfigurationsdatei: SPEAKEASY_CONFIG_FILE, falls
// gesetzt, sonst die erste vorhandene Datei aus DefaultConfigFileSearch. found ist false, wenn keine
// vorhandene Datei bestimmt ist, auch wenn SPEAKEASY_CONFIG_FILE auf eine noch fehlende Datei zeigt
// (dann gilt die Einrichtung als offen, siehe SetupNeeded; Load meldet diesen Fall weiter als Fehler).
func findConfigFile(getenv func(string) string) (path string, found bool) {
	if p := getenv(ConfigFileEnv); p != "" {
		// Gesetzt heißt nicht vorhanden: Zeigt SPEAKEASY_CONFIG_FILE auf eine Datei, die es noch nicht gibt (typisch
		// beim ersten Start des Dienstes), gilt die Einrichtung als offen, und der Assistent schreibt genau dorthin.
		if _, err := os.Stat(p); err != nil {
			return p, false
		}
		return p, true
	}
	for _, p := range DefaultConfigFileSearch {
		if _, err := os.Stat(p); err == nil {
			return p, true
		}
	}
	return "", false
}

// SetupNeeded sagt, ob speakeasyd ohne weitere Prüfung in den Einrichtungsmodus starten soll: wahr,
// wenn SPEAKEASY_SETUP=1 (oder true/yes) gesetzt ist, ODER wenn ein Pflichtwert fehlt UND keine
// Konfigurationsdatei gefunden wurde (dann lohnt der genaue Fehlertext aus Load nicht: Es fehlt
// offensichtlich die gesamte Einrichtung, nicht nur ein einzelner Wert).
func SetupNeeded(environ []string) bool {
	envMap := map[string]string{}
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok {
			envMap[k] = v
		}
	}
	getenv := func(k string) string { return envMap[k] }
	switch strings.ToLower(getenv("SPEAKEASY_SETUP")) {
	case "1", "true", "yes":
		return true
	}
	if _, found := findConfigFile(getenv); found {
		return false
	}
	// Keine Konfigurationsdatei: Fehlt mindestens ein Pflichtwert in der Umgebung allein, ist Load()
	// zum Scheitern verurteilt — das ist der Fall, in dem der Einrichtungsmodus greifen soll.
	for _, f := range Fields {
		if f.Required && envMap[f.Env] == "" {
			return true
		}
	}
	return false
}

// SetupListenAddr liest SPEAKEASY_SETUP_LISTEN (Umgebung hat Vorrang vor der Konfigurationsdatei),
// OHNE die übrigen Prüfungen von Load: Der Einrichtungsmodus startet gerade deshalb, weil eine
// vollständige Load() noch nicht gelingen könnte (fehlende Pflichtwerte).
func SetupListenAddr(environ []string) string {
	envMap := map[string]string{}
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok {
			envMap[k] = v
		}
	}
	if v := envMap["SPEAKEASY_SETUP_LISTEN"]; v != "" {
		return v
	}
	getenv := func(k string) string { return envMap[k] }
	if path, found := findConfigFile(getenv); found {
		if fv, err := readEnvFile(path); err == nil && fv["SPEAKEASY_SETUP_LISTEN"] != "" {
			return fv["SPEAKEASY_SETUP_LISTEN"]
		}
	}
	return DefaultSetupListen
}

// Load liest zuerst die optionale Konfigurationsdatei (Zeilen `SCHLÜSSEL=Wert`), dann die
// Umgebungsvariablen. Umgebungsvariablen haben Vorrang. environ hat das Format von os.Environ()
// ("NAME=Wert") und ist für Tests austauschbar. Unbekannte SPEAKEASY_*-Namen (Tippfehler) werden gemeldet.
// Ist SPEAKEASY_CONFIG_FILE nicht gesetzt, wird DefaultConfigFileSearch durchsucht (erste vorhandene
// Datei zählt); fehlt auch dort jede Datei, liest Load nur aus der Umgebung (wie bisher).
func Load(environ []string) (*Config, error) {
	envMap := map[string]string{}
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok {
			envMap[k] = v
		}
	}
	getenv := func(k string) string { return envMap[k] }
	values := map[string]string{}
	// Eine ausdrücklich genannte Datei (SPEAKEASY_CONFIG_FILE) muss lesbar sein, sonst gilt das als Fehler (wie
	// bisher). findConfigFile meldet sie zwar als „nicht gefunden“, damit SetupNeeded den Assistenten startet; hier
	// soll ein Tippfehler im Pfad aber nicht still übergangen werden.
	path, found := findConfigFile(getenv)
	if !found && getenv(ConfigFileEnv) != "" {
		found = true
	}
	if found {
		fileVals, err := readEnvFile(path)
		if err != nil {
			return nil, fmt.Errorf("Konfigurationsdatei %s: %w", path, err)
		}
		for k, v := range fileVals {
			values[k] = v
		}
	}
	known := map[string]bool{}
	for _, f := range Fields {
		known[f.Env] = true
	}
	for k, v := range envMap {
		if strings.HasPrefix(k, "SPEAKEASY_") && v != "" {
			values[k] = v
		}
	}

	var problems []string
	for k := range values {
		if strings.HasPrefix(k, "SPEAKEASY_") && !known[k] && k != ConfigFileEnv {
			problems = append(problems, fmt.Sprintf("unbekannte Einstellung %s (Tippfehler? siehe Konfigurationsreferenz im Handbuch)", k))
		}
	}
	get := func(f Field) string {
		if v, ok := values[f.Env]; ok && v != "" {
			return v
		}
		return f.Default
	}
	for _, f := range Fields {
		if f.Required && get(f) == "" {
			problems = append(problems, fmt.Sprintf("Pflichtwert %s fehlt (kein Standardwert; siehe Konfigurationsreferenz im Handbuch)", f.Env))
		}
	}
	if len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "\n"))
	}

	c := &Config{}
	for _, f := range Fields {
		v := get(f)
		switch f.Env {
		case "SPEAKEASY_SERVER_NAME":
			c.ServerName = v
		case "SPEAKEASY_PUBLIC_BASE_URL":
			c.PublicBaseURL = v
		case "SPEAKEASY_DATA_DIR":
			c.DataDir = v
		case "SPEAKEASY_LISTEN":
			c.Listen = v
		case "SPEAKEASY_ALLOW_INSECURE_HTTP":
			switch strings.ToLower(v) {
			case "true", "1", "yes":
				c.AllowInsecureHTTP = true
			case "false", "0", "no":
			default:
				problems = append(problems, fmt.Sprintf("%s: erwartet true oder false, war %q", f.Env, v))
			}
		case "SPEAKEASY_LOG_LEVEL":
			c.LogLevel = strings.ToLower(v)
		case "SPEAKEASY_DATABASE_URL":
			c.DatabaseURL = v
		case "SPEAKEASY_PGBIN":
			c.PGBin = v
		case "SPEAKEASY_SESSION_DAYS":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 365 {
				problems = append(problems, fmt.Sprintf("%s: erwartet eine ganze Zahl von 1 bis 365, war %q", f.Env, v))
			}
			c.SessionDays = n
		case "SPEAKEASY_TRUSTED_PROXY_HEADER":
			c.ProxyHeader = http.CanonicalHeaderKey(strings.TrimSpace(v))
		case "SPEAKEASY_TRUSTED_PROXIES":
			c.TrustedProxies = nil
			for _, e := range strings.Split(v, ",") {
				e = strings.TrimSpace(e)
				if e == "" {
					continue
				}
				n, err := ParseProxyNet(e)
				if err != nil {
					problems = append(problems, fmt.Sprintf("SPEAKEASY_TRUSTED_PROXIES: %q ist keine IP-Adresse und kein Bereich (z. B. Adresse oder Adresse/Länge)", e))
					continue
				}
				c.TrustedProxies = append(c.TrustedProxies, n)
			}
		case "SPEAKEASY_MEDIA_PORT":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 65535 {
				problems = append(problems, fmt.Sprintf("%s: erwartet einen Port von 1 bis 65535, war %q", f.Env, v))
			}
			c.MediaPort = n
		case "SPEAKEASY_MEDIA_PUBLIC_IPS":
			c.MediaPublicIPs = nil
			for _, ip := range strings.Split(v, ",") {
				ip = strings.TrimSpace(ip)
				if ip == "" {
					continue
				}
				c.MediaPublicIPs = append(c.MediaPublicIPs, ip)
			}
		case "SPEAKEASY_MEDIA_ALLOW_LOOPBACK":
			switch strings.ToLower(v) {
			case "true", "1", "yes":
				c.MediaAllowLoopback = true
			case "false", "0", "no", "":
			default:
				problems = append(problems, fmt.Sprintf("%s: erwartet true oder false, war %q", f.Env, v))
			}
		case "SPEAKEASY_RATE_MESSAGES_PER_SEC":
			n, err := strconv.ParseFloat(v, 64)
			if err != nil || n <= 0 {
				problems = append(problems, fmt.Sprintf("%s: erwartet eine Zahl größer 0, war %q", f.Env, v))
			}
			c.RateMessagesPerSec = n
		case "SPEAKEASY_RATE_MESSAGES_BURST":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				problems = append(problems, fmt.Sprintf("%s: erwartet eine ganze Zahl ab 1, war %q", f.Env, v))
			}
			c.RateMessagesBurst = n
		case "SPEAKEASY_RATE_CALLS_PER_SEC":
			n, err := strconv.ParseFloat(v, 64)
			if err != nil || n <= 0 {
				problems = append(problems, fmt.Sprintf("%s: erwartet eine Zahl größer 0, war %q", f.Env, v))
			}
			c.RateCallsPerSec = n
		case "SPEAKEASY_RATE_CALLS_BURST":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				problems = append(problems, fmt.Sprintf("%s: erwartet eine ganze Zahl ab 1, war %q", f.Env, v))
			}
			c.RateCallsBurst = n
		case "SPEAKEASY_RATE_UPLOADS_PER_SEC":
			n, err := strconv.ParseFloat(v, 64)
			if err != nil || n <= 0 {
				problems = append(problems, fmt.Sprintf("%s: erwartet eine Zahl größer 0, war %q", f.Env, v))
			}
			c.RateUploadsPerSec = n
		case "SPEAKEASY_RATE_UPLOADS_BURST":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				problems = append(problems, fmt.Sprintf("%s: erwartet eine ganze Zahl ab 1, war %q", f.Env, v))
			}
			c.RateUploadsBurst = n
		case "SPEAKEASY_ATTACH_QUOTA_MB":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				problems = append(problems, fmt.Sprintf("%s: erwartet eine ganze Zahl ab 1, war %q", f.Env, v))
			}
			c.AttachQuotaMB = n
		case "SPEAKEASY_ATTACH_MIN_FREE_MB":
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				problems = append(problems, fmt.Sprintf("%s: erwartet eine ganze Zahl ab 0, war %q", f.Env, v))
			}
			c.AttachMinFreeMB = n
		case "SPEAKEASY_SETUP":
			switch strings.ToLower(v) {
			case "true", "1", "yes":
				c.Setup = true
			case "false", "0", "no", "":
			default:
				problems = append(problems, fmt.Sprintf("%s: erwartet true oder false, war %q", f.Env, v))
			}
		case "SPEAKEASY_SETUP_LISTEN":
			c.SetupListen = v
		case "SPEAKEASY_TLS":
			switch v {
			case "off", "proxy", "self", "acme":
				c.TLS = v
			default:
				problems = append(problems, fmt.Sprintf("%s: erwartet off, proxy, self oder acme, war %q", f.Env, v))
			}
		case "SPEAKEASY_HTTP_LISTEN":
			c.HTTPListen = v
		case "SPEAKEASY_ACME_DIRECTORY":
			c.ACMEDirectory = v
		case "SPEAKEASY_ACME_EMAIL":
			c.ACMEEmail = v
		}
	}
	// Leer ist erlaubt: Dann richtet speakeasyd eine eigene PostgreSQL-Instanz ein (ADR 0011, Scheibe 1).
	if c.DatabaseURL != "" {
		if u, err := url.Parse(c.DatabaseURL); err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
			problems = append(problems, "SPEAKEASY_DATABASE_URL: muss mit postgres:// oder postgresql:// beginnen (der Wert wird aus Sicherheitsgründen nicht angezeigt)")
		}
	}
	if err := servername.Validate(c.ServerName); err != nil {
		problems = append(problems, fmt.Sprintf("SPEAKEASY_SERVER_NAME %q: %v", c.ServerName, err))
	}
	if c.PublicBaseURL != "" {
		if u, err := NormalizeBaseURL(c.PublicBaseURL, c.AllowInsecureHTTP); err != nil {
			problems = append(problems, fmt.Sprintf("SPEAKEASY_PUBLIC_BASE_URL %q: %v", c.PublicBaseURL, err))
		} else {
			c.PublicBaseURL = u
		}
	}
	// SPEAKEASY_TLS=acme (ADR 0011, Scheibe 3, Teil B) braucht eine feste, öffentlich erreichbare
	// Adresse: Ohne sie wüsste autocert nicht, für welchen Host es ein Zertifikat beantragen soll
	// (HostWhitelist), und eine ACME-Stelle kann ohnehin nur einen Hostnamen prüfen, keine IP und
	// keine Loopback-Adresse (dafür gibt es SPEAKEASY_TLS=self). Diese Prüfung läuft erst NACH der
	// Normalisierung oben, damit sie den geprüften, auf Schema+Host gekürzten Wert sieht.
	if c.TLS == "acme" {
		if c.PublicBaseURL == "" {
			problems = append(problems, "SPEAKEASY_TLS=acme verlangt eine gesetzte SPEAKEASY_PUBLIC_BASE_URL (https://<dein-servername>): "+
				"autocert muss wissen, für welchen Host es ein öffentliches Zertifikat beantragen soll.")
		} else if u, err := url.Parse(c.PublicBaseURL); err != nil {
			problems = append(problems, fmt.Sprintf("SPEAKEASY_TLS=acme: SPEAKEASY_PUBLIC_BASE_URL %q ungültig: %v", c.PublicBaseURL, err))
		} else if u.Scheme != "https" {
			problems = append(problems, "SPEAKEASY_TLS=acme verlangt SPEAKEASY_PUBLIC_BASE_URL mit https:// (eine öffentliche ACME-Stelle stellt kein Zertifikat für http:// aus).")
		} else {
			host := u.Hostname()
			switch {
			case net.ParseIP(host) != nil:
				problems = append(problems, fmt.Sprintf("SPEAKEASY_TLS=acme: SPEAKEASY_PUBLIC_BASE_URL %q ist eine IP-Adresse, keine Domain. Eine öffentliche ACME-Stelle stellt nur für einen Hostnamen aus; für eine IP-Adresse oder das Heimnetz SPEAKEASY_TLS=self verwenden.", c.PublicBaseURL))
			case host == "localhost":
				problems = append(problems, fmt.Sprintf("SPEAKEASY_TLS=acme: SPEAKEASY_PUBLIC_BASE_URL %q ist eine lokale Adresse, keine öffentliche Domain.", c.PublicBaseURL))
			}
		}
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		problems = append(problems, fmt.Sprintf("SPEAKEASY_LOG_LEVEL: erwartet debug, info, warn oder error, war %q", c.LogLevel))
	}
	for _, ip := range c.MediaPublicIPs {
		if net.ParseIP(ip) == nil {
			problems = append(problems, fmt.Sprintf("SPEAKEASY_MEDIA_PUBLIC_IPS: %q ist keine gültige IP-Adresse", ip))
		}
	}
	if len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "\n"))
	}
	return c, nil
}

// NormalizeBaseURL prüft und normalisiert eine öffentliche Basisadresse (Schema, Host, optional
// Port; kein Pfad, keine Anfrage, keine Benutzerangabe). https ist Pflicht, außer allowHTTP ist
// gesetzt. Auch vom Einrichtungsassistenten genutzt (internal/setup), damit dieselbe Prüfung gilt.
func NormalizeBaseURL(raw string, allowHTTP bool) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !allowHTTP {
			return "", errors.New("http ist nur mit SPEAKEASY_ALLOW_INSECURE_HTTP=true erlaubt")
		}
	default:
		return "", errors.New("Schema muss https sein")
	}
	if u.Host == "" || u.Hostname() == "" {
		return "", errors.New("Host fehlt")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", errors.New("nur Schema, Host und optional Port erlaubt (kein Pfad, keine Anfrage, keine Benutzerangabe)")
	}
	return u.Scheme + "://" + u.Host, nil
}

func readEnvFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("Zeile %d: erwartet SCHLÜSSEL=Wert", n)
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
			v = v[1 : len(v)-1]
		}
		out[strings.TrimSpace(k)] = v
	}
	return out, sc.Err()
}

// Redacted liefert eine Beschreibung der Konfiguration ohne Geheimnisse (für das Startprotokoll).
func (c *Config) Redacted() map[string]string {
	return map[string]string{
		"server_name":        c.ServerName,
		"public_base_url":    c.PublicBaseURL,
		"data_dir":           c.DataDir,
		"listen":             c.Listen,
		"log_level":          c.LogLevel,
		"database":           databaseRedacted(c.DatabaseURL),
		"session_days":       strconv.Itoa(c.SessionDays),
		"proxy_header":       c.ProxyHeader,
		"trusted_proxies":    strconv.Itoa(len(c.TrustedProxies)) + " Eintrag/Einträge (leer: nur Loopback)",
		"media_port":         strconv.Itoa(c.MediaPort),
		"media_public_ips":   strings.Join(c.MediaPublicIPs, ","),
		"rate_messages":      fmt.Sprintf("%g/s Puffer %d", c.RateMessagesPerSec, c.RateMessagesBurst),
		"rate_calls":         fmt.Sprintf("%g/s Puffer %d", c.RateCallsPerSec, c.RateCallsBurst),
		"rate_uploads":       fmt.Sprintf("%g/s Puffer %d", c.RateUploadsPerSec, c.RateUploadsBurst),
		"attach_quota_mb":    strconv.Itoa(c.AttachQuotaMB),
		"attach_min_free_mb": strconv.Itoa(c.AttachMinFreeMB),
		"setup":              strconv.FormatBool(c.Setup),
		"setup_listen":       c.SetupListen,
		"tls":                c.TLS,
		"http_listen":        c.HTTPListen,
	}
}

// databaseRedacted beschreibt die Datenbankeinstellung ohne das Geheimnis.
func databaseRedacted(dbURL string) string {
	if dbURL == "" {
		return "eigene PostgreSQL-Instanz (verwaltet, ADR 0011)"
	}
	return "gesetzt"
}

// ParseProxyNet liest eine Einzeladresse oder einen Bereich (Adresse/Länge).
func ParseProxyNet(e string) (*net.IPNet, error) {
	if strings.Contains(e, "/") {
		_, n, err := net.ParseCIDR(e)
		return n, err
	}
	ip := net.ParseIP(e)
	if ip == nil {
		return nil, errors.New("keine IP-Adresse")
	}
	if v4 := ip.To4(); v4 != nil {
		return &net.IPNet{IP: v4, Mask: net.CIDRMask(32, 32)}, nil
	}
	return &net.IPNet{IP: ip, Mask: net.CIDRMask(128, 128)}, nil
}

// TrustsProxy sagt, ob eine Verbindung von dieser Adresse einem Proxy gehört, dessen Kopfzeilen gelten. Ohne
// Einstellung sind das nur Verbindungen von der eigenen Maschine (Loopback): Ein Proxy auf demselben Rechner ist der
// Normalfall, und von dort kann sich niemand von außen als Proxy ausgeben.
func (c *Config) TrustsProxy(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if len(c.TrustedProxies) == 0 {
		return ip.IsLoopback()
	}
	for _, n := range c.TrustedProxies {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}
