package httpapi

import (
	"context"
	"crypto/tls"
	"net/http"
	"strings"
	"testing"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/config"
)

// Host-Modus (ADR 0007): Keine feste Adresse. Es gilt die Adresse der Anfrage.

func hostEnv(t *testing.T, mod ...func(*config.Config)) *env {
	return newEnvWith(t, func(c *config.Config) {
		c.PublicBaseURL = ""
		for _, m := range mod {
			m(c)
		}
	})
}

// at schickt eine Anfrage an eine bestimmte Adresse (Host, Schema über TLS-Zustand oder Proxy-Kopfzeile).
func (e *env) at(method, path, host string, body any, mods ...func(*http.Request)) resp {
	e.t.Helper()
	return e.do(method, path, body, nil, append([]func(*http.Request){func(r *http.Request) {
		r.Host = host
		r.Header.Del("Origin")
		if method != "GET" && method != "HEAD" {
			r.Header.Set("Origin", "https://"+host)
		}
	}}, mods...)...)
}

func TestHostModeConfigAndLinksFollowTheAddressOfTheRequest(t *testing.T) {
	e := hostEnv(t)
	for _, host := range []string{"192.0.2.10", "192.0.2.10:8443", "chat.example.org", "[2001:db8::1]:8443", "203.0.113.5"} {
		r := e.at("GET", "/config", host, nil, viaTLS)
		if r.Code != 200 || r.json()["public_base_url"] != "https://"+host {
			t.Errorf("%s: %d %s", host, r.Code, r.Body)
		}
		d := e.at("GET", "/.well-known/openspeakeasy/server", host, nil, viaTLS)
		if d.json()["base_url"] != "https://"+host {
			t.Errorf("%s: Erkennungsdokument: %s", host, d.Body)
		}
	}
}

var tlsConnState = tls.ConnectionState{HandshakeComplete: true}

func viaTLS(r *http.Request) { r.TLS = &tlsConnState }

func testCtx() context.Context { return context.Background() }

func TestHostModeInviteLinkAndRegistrationUnderAnyAddress(t *testing.T) {
	e := hostEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	for _, host := range []string{"192.0.2.10", "198.51.100.7:8443"} {
		r := e.do("POST", "/api/v1/invites", map[string]any{"max_uses": 1, "days": 1, "note": "x"}, owner, func(r *http.Request) {
			r.Host = host
			r.TLS = &tlsConnState
			r.Header.Set("Origin", "https://"+host)
		})
		if r.Code != 201 {
			t.Fatalf("%s: Einladung %d %s", host, r.Code, r.Body)
		}
		link := r.json()["link"].(string)
		if !strings.HasPrefix(link, "https://"+host+"/#/einladung/") {
			t.Errorf("%s: Link %q", host, link)
		}
		token := link[strings.LastIndex(link, "/")+1:]
		reg := e.at("POST", "/api/v1/register", host, map[string]any{"invite": token, "username": "u" + strings.NewReplacer(".", "", ":", "").Replace(host)[:6], "display_name": "U", "password": pw, "device_name": "T"}, viaTLS)
		if reg.Code != 201 {
			t.Fatalf("%s: Registrierung %d %s", host, reg.Code, reg.Body)
		}
		c := reg.cookie()
		if c == nil || c.Name != cookieSecure || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" {
			t.Errorf("%s: Cookie %+v", host, c)
		}
		if hsts := reg.Header().Get("Strict-Transport-Security"); hsts == "" {
			t.Errorf("%s: Strict-Transport-Security fehlt", host)
		}
	}
}

func TestHostModeOriginMustMatchTheHostOfTheRequest(t *testing.T) {
	e := hostEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	post := func(host, origin string) resp {
		return e.do("POST", "/api/v1/logout", nil, owner, func(r *http.Request) {
			r.Host = host
			r.TLS = &tlsConnState
			r.Header.Set("Origin", origin)
		})
	}
	// Eine fremde Webseite kann nicht im Namen des Nutzers handeln, auch wenn sie unter derselben IP läge
	for name, c := range map[string]struct{ host, origin string }{
		"fremde Webseite":      {"192.0.2.10", "https://boese.invalid"},
		"anderer Port":         {"192.0.2.10", "https://192.0.2.10:9999"},
		"anderes Schema":       {"192.0.2.10", "http://192.0.2.10"},
		"andere Adresse":       {"192.0.2.10", "https://192.0.2.11"},
		"Origin null":          {"192.0.2.10", "null"},
		"Origin mit Pfad":      {"192.0.2.10", "https://192.0.2.10/x"},
		"Host mit Endpunkt":    {"chat.example.org", "https://chat.example.org."},
		"Gleicher Name groß":   {"chat.example.org", "https://CHAT.example.org"},
		"Unterdomain":          {"chat.example.org", "https://evil.chat.example.org"},
		"Domain als Anhängsel": {"chat.example.org", "https://chat.example.org.boese.invalid"},
	} {
		if r := post(c.host, c.origin); r.Code != 403 || r.errCode() != "bad_origin" {
			t.Errorf("%s: %d %s (erwartet 403 bad_origin)", name, r.Code, r.Body)
		}
	}
	if r := post("192.0.2.10", "https://192.0.2.10"); r.Code != 204 {
		t.Errorf("passende Herkunft: %d %s", r.Code, r.Body)
	}
}

func TestHostModeRejectsMalformedHostLines(t *testing.T) {
	e := hostEnv(t)
	for _, host := range []string{"", "a b", "evil.invalid/x", "a@b", "x.invalid:99999999", "a.invalid\r\nX: y", "[::1", "ä.invalid", "a..b:", "-", "a/b", "http://x.invalid"} {
		r := e.do("POST", "/api/v1/login", map[string]any{"username": "x", "password": "y"}, nil, func(r *http.Request) {
			r.Host = host
			r.TLS = &tlsConnState
			r.Header.Set("Origin", "https://"+host)
		})
		if r.Code != 400 || r.errCode() != "bad_host" {
			t.Errorf("Host %q: %d %s (erwartet 400 bad_host)", host, r.Code, r.Body)
		}
	}
}

func TestHostModeNeedsHTTPSUnlessAllowed(t *testing.T) {
	e := hostEnv(t)
	// über http: Das Cookie trüge „Secure“ und ginge im Browser verloren; besser klar ablehnen
	r := e.at("POST", "/api/v1/login", "192.0.2.10", map[string]any{"username": "x", "password": "y"})
	if r.Code != 400 || r.errCode() != "insecure_transport" {
		t.Errorf("http ohne Freigabe: %d %s", r.Code, r.Body)
	}
	// dasselbe geschützte Routen
	owner := e.account(accounts.RoleOwner, "chef")
	r = e.do("GET", "/api/v1/me", nil, owner, func(r *http.Request) { r.Host = "192.0.2.10" })
	if r.Code != 400 || r.errCode() != "insecure_transport" {
		t.Errorf("geschützte Route über http: %d %s", r.Code, r.Body)
	}
	// mit Freigabe geht es, mit schlichtem Cookie
	e2 := hostEnv(t, func(c *config.Config) { c.AllowInsecureHTTP = true })
	inv, tok, err := e2.acc.CreateInvite(testCtx(), nil, accounts.RoleMember, 1, 3600e9, "")
	_ = inv
	if err != nil {
		t.Fatal(err)
	}
	reg := e2.at("POST", "/api/v1/register", "192.0.2.10:8080", map[string]any{"invite": tok, "username": "anna", "display_name": "A", "password": pw, "device_name": "T"}, func(r *http.Request) { r.Header.Set("Origin", "http://192.0.2.10:8080") })
	if reg.Code != 201 {
		t.Fatalf("http mit Freigabe: %d %s", reg.Code, reg.Body)
	}
	if c := reg.cookie(); c == nil || c.Name != cookiePlain || c.Secure {
		t.Errorf("Cookie über http: %+v", c)
	}
	if reg.Header().Get("Strict-Transport-Security") != "" {
		t.Error("HSTS über http gesetzt")
	}
}

func TestHostModeProxyHeaderIsTrustedOnlyWhenConfigured(t *testing.T) {
	forwarded := func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "https") }
	// Ohne SPEAKEASY_TRUSTED_PROXY_HEADER darf ein Besucher sich nicht selbst zu https erklären
	e := hostEnv(t)
	r := e.at("GET", "/config", "192.0.2.10", nil, forwarded)
	if r.json()["public_base_url"] != "http://192.0.2.10" {
		t.Errorf("fremdes X-Forwarded-Proto wurde geglaubt: %s", r.Body)
	}
	if r := e.at("POST", "/api/v1/login", "192.0.2.10", map[string]any{"username": "x", "password": "y"}, forwarded); r.errCode() != "insecure_transport" {
		t.Errorf("Login mit gefälschtem X-Forwarded-Proto: %d %s", r.Code, r.Body)
	}
	// Mit dem Proxy-Kopf zählt der LETZTE Eintrag (der des eigenen Proxys), sofern die Verbindung von einem
	// vertrauenswürdigen Proxy kommt (ohne Einstellung: Loopback, ein Proxy auf demselben Rechner).
	p := hostEnv(t, func(c *config.Config) { c.ProxyHeader = "X-Forwarded-For" })
	vonLoopback := func(r *http.Request) { r.RemoteAddr = "127.0.0.1:4000" }
	for val, want := range map[string]string{"https": "https", "http": "http", "http, https": "https", "https, http": "http", "HTTPS": "https", "": "http", "ftp": "http"} {
		r := p.at("GET", "/config", "192.0.2.10", nil, vonLoopback, func(r *http.Request) {
			if val != "" {
				r.Header.Set("X-Forwarded-Proto", val)
			}
		})
		if got := strings.SplitN(r.json()["public_base_url"].(string), ":", 2)[0]; got != want {
			t.Errorf("X-Forwarded-Proto %q: Schema %s statt %s", val, got, want)
		}
	}
}

func TestFixedAddressStillWinsAndIgnoresTheHostLine(t *testing.T) {
	e := newEnv(t) // feste Adresse https://a.example.org
	r := e.at("GET", "/config", "192.0.2.10", nil)
	if r.json()["public_base_url"] != base {
		t.Errorf("feste Adresse verdrängt: %s", r.Body)
	}
	// Eine fremde Host-Zeile ändert die Herkunftsprüfung nicht
	owner := e.account(accounts.RoleOwner, "chef")
	r = e.do("POST", "/api/v1/logout", nil, owner, func(r *http.Request) { r.Host = "192.0.2.10"; r.Header.Set("Origin", "https://192.0.2.10") })
	if r.Code != 403 || r.errCode() != "bad_origin" {
		t.Errorf("fremde Herkunft bei fester Adresse: %d %s", r.Code, r.Body)
	}
	// Bei fester Adresse zählt die Host-Zeile nicht: Auch ein seltsamer Host ändert nichts an der Prüfung
	// (hier hinter einem Proxy, der den Host umschreibt) und führt nicht zu bad_host oder insecure_transport.
	for _, host := range []string{"a b", "intern", "203.0.113.1:8080"} {
		r := e.do("POST", "/api/v1/login", map[string]any{"username": "x", "password": "y"}, nil, func(r *http.Request) { r.Host = host })
		if r.Code != 401 || r.errCode() != "invalid_credentials" {
			t.Errorf("Host %q bei fester Adresse: %d %s (erwartet die normale Anmeldeprüfung)", host, r.Code, r.Body)
		}
	}
}

func TestHostModeWebSocketOriginFollowsTheHost(t *testing.T) {
	e := newWSEnvWith(t, func(c *config.Config) { c.PublicBaseURL = ""; c.AllowInsecureHTTP = true })
	anna := e.account(accounts.RoleMember, "anna")
	cookie := &http.Cookie{Name: cookiePlain, Value: anna.Value}
	host := strings.TrimPrefix(e.url, "ws://")
	host = host[:strings.Index(host, "/")]
	for origin, want := range map[string]bool{
		"http://" + host:        true,
		"http://" + host + ".x": false,
		"https://" + host:       false,
		"http://boese.invalid":  false,
		"http://127.0.0.2:1":    false,
	} {
		c, resp, err := e.dial(cookie, origin)
		got := err == nil
		if got != want {
			code := 0
			if resp != nil {
				code = resp.StatusCode
			}
			t.Errorf("Origin %s: angenommen=%v, erwartet %v (HTTP %d)", origin, got, want, code)
		}
		_ = c
	}
}

// Prüfbericht B4: Die Kopfzeilen des Proxys gelten nur für Verbindungen von einem vertrauenswürdigen Proxy. Wer den
// Server direkt erreicht, kann weder die Adresse (Sperre) fälschen noch sich zu https erklären.
func TestProxyHeadersAreIgnoredFromUntrustedConnections(t *testing.T) {
	versuche := func(e *env, remote string) (sperreBlockiert bool, schema string) {
		// 12 falsche Anmeldungen, jede mit anderer gefälschter Besucheradresse. Wird sie geglaubt, trifft die Sperre nie.
		var th int
		for i := 0; i < 12; i++ {
			r := e.at("POST", "/api/v1/login", "192.0.2.10", map[string]any{"username": "gibtsnicht" + itoa(i), "password": "falsch-falsch-falsch"},
				func(r *http.Request) {
					r.RemoteAddr = remote
					r.Header.Set("X-Forwarded-For", "203.0.113."+itoa(i+1))
					// Die Anmeldung braucht https. Hier trägt die Verbindung selbst TLS, damit der Test die Sperre
					// prüft und nicht schon an „nur über https“ scheitert; X-Forwarded-Proto bleibt davon unabhängig.
					viaTLS(r)
				})
			if r.Code == 429 {
				th++
			}
		}
		c := e.at("GET", "/config", "192.0.2.10", nil, func(r *http.Request) {
			r.RemoteAddr = remote
			r.Header.Set("X-Forwarded-Proto", "https")
		})
		return th > 0, strings.SplitN(c.json()["public_base_url"].(string), ":", 2)[0]
	}
	proxy := func(c *config.Config) { c.ProxyHeader = "X-Forwarded-For" }

	// Fremde Verbindung, keine Einstellung: Die Kopfzeilen werden nicht geglaubt. Die Sperre greift (alle Versuche
	// zählen für die Adresse der Verbindung), und das Schema bleibt http.
	gesperrt, schema := versuche(hostEnv(t, proxy), "198.51.100.77:4000")
	if !gesperrt {
		t.Error("gefälschtes X-Forwarded-For wurde geglaubt: Die Sperre je Adresse ließ sich umgehen")
	}
	if schema != "http" {
		t.Errorf("gefälschtes X-Forwarded-Proto wurde geglaubt: %s", schema)
	}
	// Proxy auf demselben Rechner (Loopback, ohne Einstellung): Kopfzeilen gelten. Jede gefälschte Adresse ist hier die
	// „Adresse des Besuchers“, also greift die Sperre nicht, und das Schema ist https.
	gesperrt, schema = versuche(hostEnv(t, proxy), "127.0.0.1:4000")
	if gesperrt || schema != "https" {
		t.Errorf("Loopback-Proxy: Kopfzeilen müssen gelten (gesperrt=%v, Schema=%s)", gesperrt, schema)
	}
	// IPv6-Loopback zählt ebenso.
	if _, schema = versuche(hostEnv(t, proxy), "[::1]:4000"); schema != "https" {
		t.Errorf("IPv6-Loopback-Proxy: Schema %s", schema)
	}
	// Konfigurierter Proxy in einem anderen Netz: gilt; Loopback gilt dann NICHT mehr (nur die Liste zählt).
	mit := func(c *config.Config) {
		c.ProxyHeader = "X-Forwarded-For"
		n, err := config.ParseProxyNet("198.51.100.0/24")
		if err != nil {
			t.Fatal(err)
		}
		c.TrustedProxies = append(c.TrustedProxies, n)
	}
	if _, schema = versuche(hostEnv(t, mit), "198.51.100.77:4000"); schema != "https" {
		t.Errorf("Proxy aus dem eingetragenen Netz: Schema %s", schema)
	}
	if _, schema = versuche(hostEnv(t, mit), "127.0.0.1:4000"); schema != "http" {
		t.Errorf("mit eingetragener Liste gilt Loopback nicht mehr automatisch: Schema %s", schema)
	}
	if gesperrt, _ = versuche(hostEnv(t, mit), "203.0.113.200:4000"); !gesperrt {
		t.Error("Verbindung außerhalb der Liste: Kopfzeile wurde geglaubt")
	}
}
