package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openspeakeasy/internal/config"
)

func testConfig(name string) *config.Config {
	return &config.Config{ServerName: name, PublicBaseURL: "https://" + name, DataDir: "/tmp/x", Listen: ":0", LogLevel: "info", SessionDays: 30}
}

func newTestHandler(c *config.Config) http.Handler {
	return NewServer(Deps{Config: c}).Handler()
}

func get(t *testing.T, h http.Handler, path string) (int, map[string]any, http.Header) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	var m map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &m)
	return rec.Code, m, rec.Header()
}

func TestEndpoints(t *testing.T) {
	h := newTestHandler(testConfig("a.example.org"))
	code, m, hdr := get(t, h, "/healthz")
	if code != 200 || m["status"] != "ok" || hdr.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("healthz: %d %v %v", code, m, hdr)
	}
	code, m, _ = get(t, h, "/config")
	if code != 200 || m["server_name"] != "a.example.org" || m["public_base_url"] != "https://a.example.org" || m["api_version"] != "1" {
		t.Errorf("config: %d %v", code, m)
	}
	code, m, _ = get(t, h, "/.well-known/openspeakeasy/server")
	if code != 200 || m["server_name"] != "a.example.org" || m["base_url"] != "https://a.example.org" {
		t.Errorf("well-known: %d %v", code, m)
	}
	if code, _, _ := get(t, h, "/gibt-es-nicht"); code != 404 {
		t.Errorf("unbekannter Pfad: %d", code)
	}
}

// T17 im Kleinen: Derselbe Code mit zwei Konfigurationen liefert zwei getrennte Identitäten.
func TestTwoInstancesOneBuild(t *testing.T) {
	a, b := newTestHandler(testConfig("a.example.org")), newTestHandler(testConfig("b.example.org"))
	_, ma, _ := get(t, a, "/config")
	_, mb, _ := get(t, b, "/config")
	if ma["server_name"] == mb["server_name"] {
		t.Fatal("zwei Instanzen müssen verschiedene Identitäten haben")
	}
}

// /config darf keine Geheimnisse enthalten (Feldnamen aus dem Register mit Secret=true).
func TestConfigHasNoSecrets(t *testing.T) {
	rec := httptest.NewRecorder()
	newTestHandler(testConfig("a.example.org")).ServeHTTP(rec, httptest.NewRequest("GET", "/config", nil))
	for _, f := range config.Fields {
		if f.Secret && strings.Contains(rec.Body.String(), f.Env) {
			t.Errorf("/config enthält Geheimnis %s", f.Env)
		}
	}
	if strings.Contains(rec.Body.String(), "/tmp/x") {
		t.Error("/config darf das Datenverzeichnis nicht verraten")
	}
}

// Jede Route muss für das Handbuch vollständig beschrieben sein.
func TestRoutesAreDocumented(t *testing.T) {
	if len(Docs()) == 0 {
		t.Fatal("keine Routen")
	}
	for _, d := range Docs() {
		if d.Summary == "" || d.Auth == "" || d.Since == "" {
			t.Errorf("%s %s: Summary, Auth und Since sind Pflicht", d.Method, d.Path)
		}
	}
}
