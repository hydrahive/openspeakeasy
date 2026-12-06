package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

// Im Einrichtungsmodus darf /healthz nicht „ok“ melden: Der Assistent wartet nach dem Abschluss auf
// {"status":"ok"} des Normalbetriebs. Lieferte der Einrichtungsmodus hier die Weboberfläche mit 200, hielt er
// den Server zu früh für bereit (in der CI, Lauf 47702448249, scheiterte so die Anmeldung danach).
func TestSetupMuxHealthzMeldetSetup(t *testing.T) {
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html>")}}
	mux := setupMux(http.NotFoundHandler(), ui)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"status":"setup"`) {
		t.Fatalf("/healthz im Einrichtungsmodus: %d %q, erwartet 503 mit status setup", rec.Code, rec.Body.String())
	}
	// Gegenstück: Die Oberfläche selbst kommt weiter.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/ im Einrichtungsmodus: %d", rec.Code)
	}
}
