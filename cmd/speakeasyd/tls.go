package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"openspeakeasy/internal/config"
	"openspeakeasy/internal/httpapi"
	"openspeakeasy/internal/tlsself"
)

// tlsSetup fasst zusammen, was main() aus der TLS-Einstellung braucht: eine *tls.Config für den
// Hauptserver (nil = kein TLS durch speakeasyd selbst) und optional einen Hinweistext fürs Protokoll
// (Pfad der Stelle und Fingerabdruck, Vorgabe 4).
type tlsSetup struct {
	config  *tls.Config // nil bei off/proxy
	logArgs []any       // zusätzliche Felder fürs Start-Protokoll, z. B. ca_cert_path, ca_fingerprint
}

// buildTLSConfig liefert zum gewählten Modus (cfg.TLS) eine *tls.Config oder nil. Dies ist die einzige
// Stelle, die B später erweitert: Dort hängt ein ACME-Lieferant als zweiter GetCertificate-Pfad ein
// (z. B. über ein eigenes tls.Config.GetCertificate, das abhängig vom SNI-Namen zwischen der eigenen
// Stelle und einem autocert.Manager wählt). off und proxy bleiben unverändert (kein TLS durch
// speakeasyd selbst - der Server lauscht dann weiter mit http.Server.ListenAndServe wie bisher).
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
		// config.Load bricht SPEAKEASY_TLS=acme bereits mit Exit-Code 2 ab (Vorgabe 5); dieser Zweig
		// wird darum im Normalbetrieb nie erreicht. Er bleibt als Schutz, falls buildTLSConfig künftig
		// auch ohne vorheriges Load() aufgerufen wird.
		return nil, fmt.Errorf("SPEAKEASY_TLS=acme ist noch nicht gebaut (ADR 0011, Scheibe 3, Teil B)")
	default:
		return nil, fmt.Errorf("SPEAKEASY_TLS=%q unbekannt", cfg.TLS)
	}
}

// isValidPublicHostname ist der zusätzliche Namensfilter für die eigene Stelle (siehe
// SetHostValidator in internal/tlsself): ein ausgestelltes Zertifikat soll nur für etwas gelten, das auch als
// Host in einer Anfrage angenommen würde (httpapi.ValidHost, dieselbe Regel wie transportOK).
func isValidPublicHostname(name string) bool {
	return httpapi.ValidHost(name)
}

// httpRedirectServer baut den kleinen Server für SPEAKEASY_HTTP_LISTEN (Vorgabe 3): jede Anfrage wird
// mit 308 auf https umgeleitet (Host aus der Anfrage, Port aus httpsPort, wenn dieser nicht 443 ist);
// /healthz antwortet direkt, ohne Weiterleitung. listenPort ist der Port aus SPEAKEASY_LISTEN (für die
// Zieladresse der Weiterleitung).
func httpRedirectServer(listenPort string) *http.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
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
	})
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
func runHTTPRedirect(ctx context.Context, log *slog.Logger, addr, listenPort string) <-chan error {
	errc := make(chan error, 1)
	srv := httpRedirectServer(listenPort)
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
