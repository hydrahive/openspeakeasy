package main

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/acme/autocert"

	"openspeakeasy/internal/config"
)

// SPEAKEASY_TLS=acme (ADR 0011, Scheibe 3, Teil B). Der ACME-Teststand des autocert-Moduls liegt in einem
// internal-Paket und ist von diesem Modul aus nicht importierbar. Die Tests beschränken sich deshalb auf das, was
// ohne echten ACME-Verkehr belegbar ist: buildACMETLSConfig liefert einen korrekt aufgebauten Manager, und seine
// HostPolicy weist einen fremden Host zurück, OHNE die (Stub-)Stelle zu kontaktieren.
// Eine echte Ausstellung ist NICHT geprüft.

func acmeValidCfg(t *testing.T) *config.Config {
	t.Helper()
	return &config.Config{
		ServerName:    "chat.example.org",
		PublicBaseURL: "https://chat.example.org",
		DataDir:       t.TempDir(),
		TLS:           "acme",
	}
}

// buildACMETLSConfig liefert einen Manager mit HostWhitelist (nur der konfigurierte Host), DirCache
// (Ordner <data_dir>/tls/acme, Rechte 0700) und ohne eigenes Client-Feld, wenn SPEAKEASY_ACME_DIRECTORY
// leer ist (Vorgabe 2: keine Adresse im eigenen Code, autocert nimmt seine Voreinstellung).
func TestBuildACMETLSConfig_ManagerAufgebaut(t *testing.T) {
	cfg := acmeValidCfg(t)
	tset, err := buildTLSConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if tset.config == nil {
		t.Fatal("tset.config ist nil")
	}
	if tset.config.MinVersion != tls.VersionTLS12 {
		t.Errorf("MinVersion: %v, erwartet TLS 1.2", tset.config.MinVersion)
	}
	m := tset.acmeManager
	if m == nil {
		t.Fatal("acmeManager ist nil")
	}
	if m.Client != nil {
		t.Error("ohne SPEAKEASY_ACME_DIRECTORY darf m.Client nicht gesetzt sein (autocert nutzt seine eigene Voreinstellung)")
	}
	cacheDir := filepath.Join(cfg.DataDir, "tls", "acme")
	fi, err := os.Stat(cacheDir)
	if err != nil {
		t.Fatalf("Cache-Ordner %s fehlt: %v", cacheDir, err)
	}
	if fi.Mode().Perm() != 0o700 {
		t.Errorf("Rechte des Cache-Ordners: %o, erwartet 0700", fi.Mode().Perm())
	}
	// Der Manager speichert Konto und Zertifikate genau dort (sonst würde nach jedem Neustart neu beantragt,
	// und die Ausgabestelle begrenzt die Zahl der Ausstellungen).
	if dc, ok := m.Cache.(autocert.DirCache); !ok || string(dc) != cacheDir {
		t.Errorf("Cache des Managers: %#v, erwartet DirCache(%q)", m.Cache, cacheDir)
	}
	// HostPolicy akzeptiert den konfigurierten Host, lehnt jeden anderen ab.
	if err := m.HostPolicy(t.Context(), "chat.example.org"); err != nil {
		t.Errorf("HostPolicy muss den konfigurierten Host erlauben: %v", err)
	}
	if err := m.HostPolicy(t.Context(), "fremd.example.org"); err == nil {
		t.Error("HostPolicy muss einen fremden Host ablehnen")
	}
	// NextProtos enthält "acme-tls/1" (TLS-ALPN-01), von m.TLSConfig() mitgebracht.
	found := false
	for _, p := range tset.config.NextProtos {
		if p == "acme-tls/1" {
			found = true
		}
	}
	if !found {
		t.Errorf("NextProtos ohne acme-tls/1: %v", tset.config.NextProtos)
	}
}

// Gegenprobe: Gesetztes SPEAKEASY_ACME_DIRECTORY ergibt ein m.Client mit genau dieser DirectoryURL
// (Vorgabe 2, Weg für eine Test-Stelle).
func TestBuildACMETLSConfig_ACMEDirectoryGesetzt(t *testing.T) {
	cfg := acmeValidCfg(t)
	cfg.ACMEDirectory = "https://acme-test.example.invalid/directory"
	tset, err := buildTLSConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if tset.acmeManager.Client == nil || tset.acmeManager.Client.DirectoryURL != cfg.ACMEDirectory {
		t.Errorf("Client.DirectoryURL nicht übernommen: %+v", tset.acmeManager.Client)
	}
}

// SPEAKEASY_ACME_EMAIL wird an den Manager durchgereicht.
func TestBuildACMETLSConfig_Email(t *testing.T) {
	cfg := acmeValidCfg(t)
	cfg.ACMEEmail = "admin@example.org"
	tset, err := buildTLSConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if tset.acmeManager.Email != "admin@example.org" {
		t.Errorf("Email nicht übernommen: %q", tset.acmeManager.Email)
	}
}

// GetCertificate für einen fremden SNI-Host scheitert (HostPolicy lehnt ab, bevor überhaupt eine
// Zertifikatsanfrage oder ein Cache-Zugriff für diesen Host stattfindet).
func TestACME_GetCertificateFremderHostScheitert(t *testing.T) {
	cfg := acmeValidCfg(t)
	tset, err := buildTLSConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, err = tset.config.GetCertificate(&tls.ClientHelloInfo{ServerName: "fremd.example.org"})
	if err == nil {
		t.Fatal("GetCertificate für einen fremden Host hätte scheitern müssen")
	}
	if !strings.Contains(err.Error(), "fremd.example.org") {
		t.Errorf("Fehlermeldung nennt den abgelehnten Host nicht: %v", err)
	}
}

// HostPolicy löst KEINEN Kontakt zur ACME-Stelle aus: ein Test-ACME-Server (httptest), der jeden
// Aufruf zählt, bleibt bei null Aufrufen, wenn GetCertificate mit einem fremden SNI aufgerufen wird.
// Das belegt direkt die im Auftrag verlangte Eigenschaft ("löst keinen Kontakt zur Stelle aus").
func TestACME_HostPolicyKontaktiertStelleNicht(t *testing.T) {
	var calls atomic.Int64
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer ts.Close()

	cfg := acmeValidCfg(t)
	cfg.ACMEDirectory = ts.URL + "/directory"
	tset, err := buildTLSConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}

	// Fremder Host: GetCertificate muss an der HostPolicy scheitern, BEVOR irgendein Netzwerkzugriff
	// auf die (Test-)Stelle erfolgt.
	if _, err := tset.config.GetCertificate(&tls.ClientHelloInfo{ServerName: "fremd.example.org"}); err == nil {
		t.Fatal("GetCertificate für einen fremden Host hätte scheitern müssen")
	}
	if n := calls.Load(); n != 0 {
		t.Errorf("die Test-Stelle wurde %d-mal kontaktiert, erwartet 0 (HostPolicy hätte vorher ablehnen müssen)", n)
	}

	// Gegenprobe (zeigt, dass der Test-Server grundsätzlich erreichbar und zählend ist): der
	// KONFIGURIERTE Host passiert die HostPolicy und versucht als Nächstes, die Stelle zu kontaktieren
	// (Discover/Verzeichnis). Der Stub liefert kein gültiges ACME-Verzeichnis (Status 500), also
	// scheitert autocert mit Backoff und Wiederholungen über mehrere Minuten (GetCertificate hat
	// intern einen 5-Minuten-Timeout) - für den Test genügt es zu sehen, dass der erste Request
	// ankommt; auf das (ohnehin scheiternde) Ende wird NICHT gewartet, der Test läuft im Hintergrund
	// weiter und wird mit dem Prozess beendet.
	go func() { _, _ = tset.config.GetCertificate(&tls.ClientHelloInfo{ServerName: "chat.example.org"}) }()
	deadline := time.Now().Add(5 * time.Second)
	for calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := calls.Load(); n == 0 {
		t.Error("für den konfigurierten Host hätte mindestens ein Versuch die Test-Stelle erreichen müssen (zum Vergleich mit dem Fall oben)")
	}
}

// SPEAKEASY_HTTP_LISTEN mit acme (Vorgabe 4): Eine Anfrage auf /.well-known/acme-challenge/x landet
// bei autocert (Antwort ist NICHT die 308-Weiterleitung - ohne vorbereiteten Token liefert
// m.HTTPHandler dafür 404 "no token at ..."), jede andere Anfrage bekommt weiterhin 308. /healthz
// bleibt unverändert direkt erreichbar. httpRedirectServer wird hier ohne echten Serverstart über
// httptest.NewServer geprüft (schneller als ein ganzer speakeasyd-Prozess, prüft aber denselben Code).
func TestACME_HTTPListenChallengeLandetBeiAutocertSonst308(t *testing.T) {
	cfg := acmeValidCfg(t)
	tset, err := buildTLSConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httpRedirectServer("443", tset.acmeManager)
	ts := httptest.NewServer(srv.Handler)
	defer ts.Close()

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// autocert.HTTPHandler prüft die HostPolicy auch für den ACME-Pfad (r.Host): Der Host der Anfrage
	// muss zum konfigurierten Servernamen passen, sonst 403 (nicht 404) - das ist ein Detail von
	// autocert selbst, nicht Teil dieses Auftrags. Der Host-Header wird deshalb passend gesetzt.
	get := func(path string) *http.Response {
		req, err := http.NewRequest("GET", ts.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = cfg.ServerName
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// ACME-HTTP-01-Pfad: landet bei autocert (kein vorbereiteter Token -> 404, NICHT 308).
	resp := get("/.well-known/acme-challenge/x")
	resp.Body.Close()
	if resp.StatusCode == http.StatusPermanentRedirect {
		t.Error("die ACME-Challenge darf nicht auf https weitergeleitet werden")
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("ohne vorbereiteten Token erwartet autocert 404, war %d", resp.StatusCode)
	}

	// Jede andere Anfrage: weiterhin 308 (Fallback).
	resp2 := get("/pfad?x=1")
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusPermanentRedirect {
		t.Errorf("andere Anfrage: erwartet 308, war %d", resp2.StatusCode)
	}

	// /healthz bleibt direkt erreichbar.
	resp3 := get("/healthz")
	defer resp3.Body.Close()
	if resp3.StatusCode != http.StatusOK {
		t.Errorf("/healthz: erwartet 200, war %d", resp3.StatusCode)
	}
}

// GEGENPROBE: Ohne acmeManager (nil, wie bei SPEAKEASY_TLS=self) landet AUCH der ACME-Pfad bei der
// reinen 308-Weiterleitung (unverändertes Verhalten von vorher).
func TestGegenprobeACME_OhneManagerAuchChallengePfad308(t *testing.T) {
	srv := httpRedirectServer("443", nil)
	ts := httptest.NewServer(srv.Handler)
	defer ts.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(ts.URL + "/.well-known/acme-challenge/x")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPermanentRedirect {
		t.Errorf("ohne acmeManager erwartet 308 auch für den ACME-Pfad, war %d", resp.StatusCode)
	}
}
