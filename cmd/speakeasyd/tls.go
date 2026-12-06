package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"

	"openspeakeasy/internal/config"
	"openspeakeasy/internal/httpapi"
	"openspeakeasy/internal/tlsself"
)

// tlsSetup fasst zusammen, was main() aus der TLS-Einstellung braucht: eine *tls.Config für den
// Hauptserver (nil = kein TLS durch speakeasyd selbst), optional einen Hinweistext fürs Protokoll
// (Pfad der Stelle und Fingerabdruck bei self, Modus und Cache-Ordner bei acme) und optional den
// autocert.Manager (nur bei acme gesetzt): main() braucht ihn, um SPEAKEASY_HTTP_LISTEN mit
// m.HTTPHandler statt der reinen 308-Weiterleitung zu bedienen (Vorgabe 4).
type tlsSetup struct {
	config      *tls.Config // nil bei off/proxy
	logArgs     []any       // zusätzliche Felder fürs Start-Protokoll, z. B. ca_cert_path, ca_fingerprint
	acmeManager *autocert.Manager
}

// buildTLSConfig liefert zum gewählten Modus (cfg.TLS) eine *tls.Config oder nil. off und proxy
// bleiben unverändert (kein TLS durch speakeasyd selbst - der Server lauscht dann weiter mit
// http.Server.ListenAndServe wie bisher).
func buildTLSConfig(cfg *config.Config) (*tlsSetup, error) {
	switch cfg.TLS {
	case "", "off", "proxy":
		return &tlsSetup{}, nil
	case "self":
		ca, err := tlsself.Load(cfg.DataDir, cfg.ServerName)
		if err != nil {
			return nil, fmt.Errorf("eigene Zertifizierungsstelle (SPEAKEASY_TLS=self): %w", err)
		}
		ca.SetHostValidator(isValidPublicHostname)
		tc := &tls.Config{GetCertificate: ca.GetCertificate, MinVersion: tls.VersionTLS12}
		return &tlsSetup{
			config: tc,
			logArgs: []any{
				"tls_ca_cert", ca.CertPath(),
				"tls_ca_fingerprint_sha256", ca.Fingerprint(),
			},
		}, nil
	case "acme":
		return buildACMETLSConfig(cfg, slog.Default())
	default:
		return nil, fmt.Errorf("SPEAKEASY_TLS=%q unbekannt", cfg.TLS)
	}
}

// buildACMETLSConfig baut den autocert.Manager für SPEAKEASY_TLS=acme (ADR 0011, Scheibe 3, Teil B).
// config.Load hat schon geprüft, dass SPEAKEASY_PUBLIC_BASE_URL eine https-Adresse mit einem echten
// Hostnamen ist (keine IP, kein localhost); dieser Code verlässt sich darauf, prüft den Host hier
// aber trotzdem noch einmal (defensiv, falls buildTLSConfig künftig auch ohne vorheriges Load()
// aufgerufen wird - wie es der Kommentar bei "self" schon vorher vorsah).
func buildACMETLSConfig(cfg *config.Config, log *slog.Logger) (*tlsSetup, error) {
	if cfg.PublicBaseURL == "" {
		return nil, fmt.Errorf("SPEAKEASY_TLS=acme verlangt eine gesetzte SPEAKEASY_PUBLIC_BASE_URL")
	}
	host, err := acmeHostFromBaseURL(cfg.PublicBaseURL)
	if err != nil {
		return nil, fmt.Errorf("SPEAKEASY_TLS=acme: %w", err)
	}
	cacheDir := filepath.Join(cfg.DataDir, "tls", "acme")
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return nil, fmt.Errorf("ACME-Cache-Ordner %s: %w", cacheDir, err)
	}
	m := &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		Cache:      autocert.DirCache(cacheDir),
		HostPolicy: autocert.HostWhitelist(host),
		Email:      cfg.ACMEEmail,
	}
	if cfg.ACMEDirectory != "" {
		m.Client = &acme.Client{DirectoryURL: cfg.ACMEDirectory}
	}
	tc := m.TLSConfig() // bringt NextProtos inkl. "acme-tls/1" (TLS-ALPN-01) mit
	tc.MinVersion = tls.VersionTLS12
	// Vorgabe 5: Fehler bei der Ausstellung dürfen nur den jeweiligen Handshake scheitern lassen, nicht
	// den Server beenden. autocert gibt solche Fehler aus GetCertificate zurück (crypto/tls fängt sie
	// pro Verbindung ab); dieser Wrapper ergänzt nur das Protokoll, ändert das Verhalten nicht.
	inner := tc.GetCertificate
	tc.GetCertificate = func(hi *tls.ClientHelloInfo) (*tls.Certificate, error) {
		cert, err := inner(hi)
		// Nur für den eigenen Host warnen: Anfragen mit fremdem Namen (Scanner im Netz) lehnt die HostPolicy
		// ohnehin ab; sie zu protokollieren, würde das Protokoll fluten.
		if err != nil && strings.EqualFold(strings.TrimSuffix(hi.ServerName, "."), host) {
			log.Warn("ACME-Zertifikat nicht erhalten", "host", hi.ServerName, "fehler", err)
		}
		return cert, err
	}
	return &tlsSetup{
		config:      tc,
		acmeManager: m,
		logArgs: []any{
			"tls_acme_host", host,
			"tls_acme_cache_dir", cacheDir,
		},
	}, nil
}

// acmeHostFromBaseURL liefert den Hostnamen aus SPEAKEASY_PUBLIC_BASE_URL für autocert.HostWhitelist
// und lehnt eine IP-Adresse oder localhost ab (dieselbe Prüfung wie in config.Load, hier als
// zusätzliche Absicherung an der Stelle, die den Host wirklich verwendet).
func acmeHostFromBaseURL(baseURL string) (string, error) {
	host, err := hostOfURL(baseURL)
	if err != nil {
		return "", err
	}
	if net.ParseIP(host) != nil {
		return "", fmt.Errorf("SPEAKEASY_PUBLIC_BASE_URL %q ist eine IP-Adresse, keine Domain", baseURL)
	}
	if host == "localhost" {
		return "", fmt.Errorf("SPEAKEASY_PUBLIC_BASE_URL %q ist eine lokale Adresse, keine öffentliche Domain", baseURL)
	}
	return host, nil
}

// hostOfURL liefert den Hostnamen (ohne Port) einer geprüften Basisadresse wie "https://chat.example.org".
func hostOfURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("SPEAKEASY_PUBLIC_BASE_URL %q ungültig: %w", raw, err)
	}
	if u.Hostname() == "" {
		return "", fmt.Errorf("SPEAKEASY_PUBLIC_BASE_URL %q ohne Host", raw)
	}
	return u.Hostname(), nil
}

// isValidPublicHostname ist der zusätzliche Namensfilter für die eigene Stelle (siehe
// SetHostValidator in internal/tlsself): ein ausgestelltes Zertifikat soll nur für etwas gelten, das auch als
// Host in einer Anfrage angenommen würde (httpapi.ValidHost, dieselbe Regel wie transportOK).
func isValidPublicHostname(name string) bool {
	return httpapi.ValidHost(name)
}

// redirectToHTTPSHandler baut den eigentlichen 308-Weiterleitungs-Handler (Host aus der Anfrage, Port
// aus listenPort, wenn dieser nicht 443 ist). Eigene Funktion, weil er mit SPEAKEASY_TLS=acme als
// "fallback" von autocert.Manager.HTTPHandler weiterverwendet wird (Vorgabe 4): Anfragen, die KEINE
// ACME-HTTP-01-Challenge sind, landen weiterhin hier.
func redirectToHTTPSHandler(listenPort string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host // kein Port in der Host-Kopfzeile
		}
		target := "https://" + host
		if listenPort != "" && listenPort != "443" {
			target += ":" + listenPort
		}
		target += r.URL.RequestURI()
		http.Redirect(w, r, target, http.StatusPermanentRedirect)
	}
}

// httpRedirectServer baut den kleinen Server für SPEAKEASY_HTTP_LISTEN (Vorgabe 3 und 4): jede
// Anfrage wird mit 308 auf https umgeleitet (Host aus der Anfrage, Port aus httpsPort, wenn dieser
// nicht 443 ist); /healthz antwortet direkt, ohne Weiterleitung. listenPort ist der Port aus
// SPEAKEASY_LISTEN (für die Zieladresse der Weiterleitung). Ist acmeManager gesetzt (SPEAKEASY_TLS=acme),
// übernimmt m.HTTPHandler diesen Listener für die HTTP-01-Challenge (Pfad `/.well-known/acme-challenge/`)
// und leitet jede andere Anfrage mit demselben 308-Handler weiter (als "fallback"); ohne acmeManager
// (SPEAKEASY_TLS=self) bleibt es bei der reinen Weiterleitung wie bisher.
func httpRedirectServer(listenPort string, acmeManager *autocert.Manager) *http.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	redirect := redirectToHTTPSHandler(listenPort)
	if acmeManager != nil {
		mux.Handle("/", acmeManager.HTTPHandler(redirect))
	} else {
		mux.HandleFunc("/", redirect)
	}
	return &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
}

// listenPortOf liefert den Port aus einer Listen-Adresse wie ":8080" oder "<adresse>:443" (ohne führenden
// Doppelpunkt). Leer, wenn keiner ermittelbar ist.
func listenPortOf(addr string) string {
	if _, p, err := net.SplitHostPort(addr); err == nil {
		return p
	}
	// ":8080" lässt sich mit SplitHostPort auch parsen (Host leer); dieser Zweig ist nur ein Rückfall
	// für unerwartete Formen.
	if i := strings.LastIndex(addr, ":"); i >= 0 {
		return addr[i+1:]
	}
	return ""
}

// runHTTPRedirect startet den Weiterleitungs-Server und beendet ihn, wenn ctx fertig ist. Fehler beim
// Start werden über errc gemeldet (asynchron, wie der Hauptserver in main()).
func runHTTPRedirect(ctx context.Context, log *slog.Logger, addr, listenPort string, acmeManager *autocert.Manager) <-chan error {
	errc := make(chan error, 1)
	srv := httpRedirectServer(listenPort, acmeManager)
	srv.Addr = addr
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	go func() {
		log.Info("http-Weiterleitung auf https bereit", "adresse", addr)
		err := srv.ListenAndServe()
		if err != nil && err != http.ErrServerClosed {
			errc <- err
			return
		}
		errc <- nil
	}()
	return errc
}
