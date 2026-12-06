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
}

// ConfigFileEnv nennt die Umgebungsvariable, die auf eine optionale Konfigurationsdatei zeigt.
const ConfigFileEnv = "SPEAKEASY_CONFIG_FILE"

// Load liest zuerst die optionale Konfigurationsdatei (Zeilen `SCHLÜSSEL=Wert`), dann die
// Umgebungsvariablen. Umgebungsvariablen haben Vorrang. environ hat das Format von os.Environ()
// ("NAME=Wert") und ist für Tests austauschbar. Unbekannte SPEAKEASY_*-Namen (Tippfehler) werden gemeldet.
func Load(environ []string) (*Config, error) {
	envMap := map[string]string{}
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok {
			envMap[k] = v
		}
	}
	getenv := func(k string) string { return envMap[k] }
	values := map[string]string{}
	if path := getenv(ConfigFileEnv); path != "" {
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
		if u, err := normalizeBaseURL(c.PublicBaseURL, c.AllowInsecureHTTP); err != nil {
			problems = append(problems, fmt.Sprintf("SPEAKEASY_PUBLIC_BASE_URL %q: %v", c.PublicBaseURL, err))
		} else {
			c.PublicBaseURL = u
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

func normalizeBaseURL(raw string, allowHTTP bool) (string, error) {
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
