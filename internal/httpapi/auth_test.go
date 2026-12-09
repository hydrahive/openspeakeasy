package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/blobs"
	"openspeakeasy/internal/config"
	"openspeakeasy/internal/db"
	"openspeakeasy/internal/db/dbtest"
	"openspeakeasy/internal/e2e"
	"openspeakeasy/internal/password"
	"openspeakeasy/internal/rooms"
)

const (
	base = "https://a.example.org"
	pw   = "korrektes pferd batterie"
)

type env struct {
	t     *testing.T
	h     http.Handler
	acc   *accounts.Service
	rooms *rooms.Service
	srv   *Server
	db    *db.DB
	e2e   *e2e.Service
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvWith(t, func(*config.Config) {})
}

// newEnvWith baut die Testumgebung und lässt die Konfiguration vorher anpassen.
func newEnvWith(t *testing.T, mod func(*config.Config)) *env {
	t.Helper()
	d := dbtest.New(t)
	acc, err := accounts.New(d, accounts.Options{Params: password.Params{Memory: 8, Time: 1, Threads: 1, KeyLen: 32, SaltLen: 16}})
	if err != nil {
		t.Fatal(err)
	}
	rms, err := rooms.New(context.Background(), d, "a.example.org")
	if err != nil {
		t.Fatal(err)
	}
	store, err := blobs.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rms.SetBlobs(store)
	cfg := &config.Config{ServerName: "a.example.org", PublicBaseURL: base, SessionDays: 30, DataDir: "/x", Listen: ":0", LogLevel: "info"}
	mod(cfg)
	e2eSvc := e2e.New(d)
	srv := NewServer(Deps{Config: cfg, Accounts: acc, Rooms: rms, E2E: e2eSvc})
	return &env{t, srv.Handler(), acc, rms, srv, d, e2eSvc}
}

type resp struct{ *httptest.ResponseRecorder }

func (r resp) json() map[string]any {
	var m map[string]any
	_ = json.Unmarshal(r.Body.Bytes(), &m)
	return m
}

func (r resp) errCode() string {
	if e, ok := r.json()["error"].(map[string]any); ok {
		s, _ := e["code"].(string)
		return s
	}
	return ""
}

func (r resp) cookie() *http.Cookie {
	for _, c := range r.Result().Cookies() {
		if strings.Contains(c.Name, "speakeasy_session") {
			return c
		}
	}
	return nil
}

// do sendet eine Anfrage wie ein Browser der öffentlichen Herkunft.
func (e *env) do(method, path string, body any, cookie *http.Cookie, mods ...func(*http.Request)) resp {
	e.t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	r := httptest.NewRequest(method, path, rd)
	r.Header.Set("Content-Type", "application/json")
	if method != "GET" && method != "HEAD" {
		r.Header.Set("Origin", base)
	}
	r.RemoteAddr = "198.51.100.10:4000"
	if cookie != nil {
		r.AddCookie(cookie)
	}
	for _, m := range mods {
		m(r)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	return resp{rec}
}

// account legt über die Konten-Schicht ein Konto an und liefert das Sitzungs-Cookie.
func (e *env) account(role, name string) *http.Cookie {
	e.t.Helper()
	ctx := context.Background()
	_, tok, err := e.acc.CreateInvite(ctx, nil, role, 1, time.Hour, "")
	if err != nil {
		e.t.Fatal(err)
	}
	_, sess, err := e.acc.Register(ctx, tok, name, name, pw, "Test", "ua", "198.51.100.10")
	if err != nil {
		e.t.Fatal(err)
	}
	return &http.Cookie{Name: cookieSecure, Value: sess}
}

func TestRegisterLoginFlowWithCookieFlags(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")

	// Besitzer erstellt Einladung; Link kommt aus der konfigurierten Adresse, Token im Fragment
	r := e.do("POST", "/api/v1/invites", map[string]any{"max_uses": 1, "days": 7, "note": "für Anna"}, owner)
	if r.Code != 201 {
		t.Fatalf("Einladung: %d %s", r.Code, r.Body)
	}
	link, _ := r.json()["link"].(string)
	if !strings.HasPrefix(link, base+"/#/einladung/") {
		t.Fatalf("Link: %q", link)
	}
	tok := strings.TrimPrefix(link, base+"/#/einladung/")

	// Registrieren setzt ein sicheres Cookie
	r = e.do("POST", "/api/v1/register", map[string]any{"invite": tok, "username": "anna", "display_name": "Anna", "password": pw}, nil)
	if r.Code != 201 {
		t.Fatalf("Registrierung: %d %s", r.Code, r.Body)
	}
	c := r.cookie()
	if c == nil || c.Name != cookieSecure || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" || c.MaxAge != 30*24*3600 {
		t.Fatalf("Cookie-Eigenschaften falsch: %+v", c)
	}
	if u, _ := r.json()["user"].(map[string]any); u["id"] != "@anna:a.example.org" || u["role"] != "member" {
		t.Fatalf("Benutzer: %v", r.json())
	}
	if strings.Contains(r.Body.String(), tok) || strings.Contains(r.Body.String(), "password") {
		t.Fatal("Antwort enthält Geheimnisse")
	}

	// Mit dem Cookie ist man angemeldet
	if r = e.do("GET", "/api/v1/me", nil, c); r.Code != 200 {
		t.Fatalf("me: %d", r.Code)
	}
	// Abmelden wirkt sofort
	if r = e.do("POST", "/api/v1/logout", nil, c); r.Code != 204 {
		t.Fatalf("logout: %d", r.Code)
	}
	if cc := r.cookie(); cc == nil || cc.MaxAge >= 0 {
		t.Fatal("Cookie muss gelöscht werden")
	}
	if r = e.do("GET", "/api/v1/me", nil, c); r.Code != 401 {
		t.Fatalf("nach Logout muss 401 kommen: %d", r.Code)
	}
	// Erneut anmelden
	if r = e.do("POST", "/api/v1/login", map[string]any{"username": "Anna", "password": pw, "device_name": "Laptop"}, nil); r.Code != 200 || r.cookie() == nil {
		t.Fatalf("login: %d %s", r.Code, r.Body)
	}
}

func TestAuthRequiredAndRolesEverywhere(t *testing.T) {
	e := newEnv(t)
	member := e.account(accounts.RoleMember, "anna")
	owner := e.account(accounts.RoleOwner, "chef")

	// Jede geschützte Route der Tabelle: ohne Anmeldung 401, als Mitglied je nach Rolle 403 oder erreichbar.
	// Der Test bricht, wenn eine neue Route nicht hier eingeordnet wurde (Test T3).
	geschuetzt := map[string]bool{ // true = nur Besitzer
		"POST /api/v1/logout": false, "GET /api/v1/me": false, "GET /api/v1/sessions": false,
		"DELETE /api/v1/sessions/{id}": false, "POST /api/v1/password": false,
		"GET /api/v1/invites": true, "POST /api/v1/invites": true, "DELETE /api/v1/invites/{id}": true,
		// Räume: Die Rechte je Raum prüft TestRoomRoutesDenyNonMembersEverywhere (T3, zweiter Teil).
		"GET /api/v1/rooms": false, "POST /api/v1/rooms": true,
		"GET /api/v1/rooms/{room}/events": false, "POST /api/v1/rooms/{room}/events": false,
		"PUT /api/v1/rooms/{room}/members/{username}": true, "DELETE /api/v1/rooms/{room}/members/{username}": true,
		"GET /api/v1/ws": false,
		// Direktnachrichten, Konten, Lesemarken (ADR 0006): jedes angemeldete Konto; den Raumzugriff prüft T3, zweiter Teil
		"GET /api/v1/users": false, "PUT /api/v1/dm/{username}": false, "PUT /api/v1/rooms/{room}/read": false,
		"GET /api/v1/rooms/{room}/members": false,
		// Anhänge (ADR 0009): Hochladen, Link holen, Entfernen mit Sitzung; den Raumzugriff prüft T3, zweiter Teil
		"POST /api/v1/rooms/{room}/attachments": false, "GET /api/v1/attachments/{id}/link": false,
		"DELETE /api/v1/attachments/{id}": false,
		// Verwaltungs-Schnittstelle (Admin-Konsole Stufe 1): nur Besitzer
		"GET /api/v1/admin/users": true, "POST /api/v1/admin/users/{username}/unlock": true,
		"POST /api/v1/admin/users/{username}/disable": true, "POST /api/v1/admin/users/{username}/enable": true,
		"POST /api/v1/admin/users/{username}/reset-password": true,
		"GET /api/v1/admin/users/{username}/sessions":        true, "DELETE /api/v1/admin/users/{username}/sessions": true,
		"GET /api/v1/admin/status": true,
		// Ende-zu-Ende-Verschlüsselung (M2 S1, ADR 0016): jedes angemeldete Konto; eigene Fehlercodes
		// (device_required etc.) prüft e2e_test.go im Detail.
		"POST /api/v1/e2e/devices": false, "GET /api/v1/e2e/users/{user_id}/devices": false,
		"PUT /api/v1/e2e/users/me/devices":                    false,
		"POST /api/v1/e2e/devices/{device_id}/key-packages":   false,
		"POST /api/v1/e2e/users/{user_id}/key-packages/claim": false,
		// Neu-Bindung eines Geräts an die aktuelle Sitzung (Nachtrag zu M2 S1): jedes angemeldete
		// Konto; die Prüfung von Besitz/Signatur/Umhängen übernimmt bind_test.go im Detail.
		"GET /api/v1/e2e/devices/{device_id}/session":  false,
		"POST /api/v1/e2e/devices/{device_id}/session": false,
		// Mehrere Geräte je Konto, Kopplung per Code (M2 S6, ADR 0016): jedes angemeldete Konto; die
		// Prüfung von Code/Signatur/Reset übernehmen pairing_test.go und revoke_test.go im Detail.
		"POST /api/v1/e2e/pairing":                       false,
		"POST /api/v1/e2e/pairing/lookup":                false,
		"POST /api/v1/e2e/pairing/{pairing_id}/complete": false,
		"GET /api/v1/e2e/pairing/{pairing_id}":           false,
		"DELETE /api/v1/e2e/devices/{device_id}":         false,
		"POST /api/v1/e2e/account/reset":                 false,
		// Verschlüsselte Direktnachrichten (M2 S2, ADR 0016): Mitglied des Raums, Gerät der Sitzung;
		// den Raumzugriff prüft T3, 409/epoch_conflict und Formfehler prüft mls_test.go im Detail.
		"POST /api/v1/rooms/{room}/mls/commits": false,
		"GET /api/v1/rooms/{room}/mls/welcomes": false,
		// Agenten S1 (Vertrag A4): Verwalten eigener Agenten (jedes Konto), Übersicht/Sperren nur Besitzer
		"GET /api/v1/agents": false, "POST /api/v1/agents": false, "DELETE /api/v1/agents/{id}": false,
		"POST /api/v1/agents/{id}/keys": false, "DELETE /api/v1/agents/{id}/keys/{key_id}": false,
		"GET /api/v1/admin/agents": true, "POST /api/v1/admin/agents/{id}/disable": true, "POST /api/v1/admin/agents/{id}/enable": true,
		"GET /api/v1/e2e/welcomes":        false,
		"POST /api/v1/rooms/{room}/leave": false,
		// Verlaufssicherung (M2 S5, Vertrag Abschnitt 5): nur Menschen (authHuman), da ein Agent
		// keinen eigenen Schlüsselbund hat, den er sichern könnte; den Raumzugriff je Datensatz prüft
		// backup_test.go im Detail.
		"POST /api/v1/e2e/backup/records":              false,
		"POST /api/v1/e2e/backup/records/batch":        false,
		"DELETE /api/v1/e2e/backup/records/{event_id}": false,
		"GET /api/v1/e2e/backup/records":               false,
		"GET /api/v1/e2e/backup/wrap":                  false,
		"PUT /api/v1/e2e/backup/wrap":                  false,
		"DELETE /api/v1/e2e/backup/wrap":               false,
		// MCP S1 (Vertrag Abschnitt 1): nur per Bearer (Agenten-Schlüssel); ein Mensch per Cookie
		// bekommt 401 wie ohne Anmeldung — Docs() listet nur den dokumentierten POST-Endpunkt
		// (GET/DELETE /mcp sind Transport-Fehler, nicht Teil der REST-Tabelle, siehe mcp_test.go).
		"POST /mcp": false,
	}
	oeffentlich := map[string]bool{
		"GET /healthz": true, "GET /config": true, "GET /.well-known/openspeakeasy/server": true,
		"POST /api/v1/register": true, "POST /api/v1/login": true,
		// Ohne Sitzung, aber nicht offen: Der Zugang ist der signierte, kurzlebige Link (ADR 0009). Ohne gültigen
		// Link liefert die Route 403; TestFilesNeedValidLink prüft das.
		"GET /api/v1/files/{id}": true,
	}
	for _, d := range Docs() {
		k := d.Method + " " + d.Path
		if _, ok := geschuetzt[k]; ok {
			continue
		}
		if !oeffentlich[k] {
			t.Errorf("Route %s ist weder als geschützt noch als öffentlich eingeordnet: Test T3 muss sie kennen", k)
		}
	}
	// Agenten S1 (Vertrag A3): JEDE geschützte Route ist für Agenten eingeordnet. agentGesperrt = Route lehnt
	// einen Agenten immer mit 403 agent_not_allowed ab (unabhängig vom Raum); alle anderen geschützten Routen
	// lassen einen Agenten bis zur normalen Rechteprüfung durch (Raum-, Rollen- und Mitgliedsrechte wie bei
	// einem Mitglied, siehe agents_test.go). Neue Routen ohne Einordnung lassen den Test scheitern.
	agentGesperrt := map[string]bool{
		"POST /api/v1/logout": true, "GET /api/v1/sessions": true, "DELETE /api/v1/sessions/{id}": true,
		"POST /api/v1/password":    true,
		"POST /api/v1/e2e/devices": true, "GET /api/v1/e2e/users/{user_id}/devices": true, "PUT /api/v1/e2e/users/me/devices": true,
		"POST /api/v1/e2e/devices/{device_id}/key-packages": true, "POST /api/v1/e2e/users/{user_id}/key-packages/claim": true,
		"GET /api/v1/e2e/devices/{device_id}/session": true, "POST /api/v1/e2e/devices/{device_id}/session": true,
		"POST /api/v1/e2e/pairing": true, "POST /api/v1/e2e/pairing/lookup": true, "POST /api/v1/e2e/pairing/{pairing_id}/complete": true,
		"GET /api/v1/e2e/pairing/{pairing_id}": true, "DELETE /api/v1/e2e/devices/{device_id}": true, "POST /api/v1/e2e/account/reset": true,
		"POST /api/v1/rooms/{room}/mls/commits": true, "GET /api/v1/rooms/{room}/mls/welcomes": true, "GET /api/v1/e2e/welcomes": true,
		"PUT /api/v1/dm/{username}": true, // rights.DMCreate lehnt Agenten ab (vor jeder Raumprüfung)
		"GET /api/v1/agents":        true, "POST /api/v1/agents": true, "DELETE /api/v1/agents/{id}": true,
		"POST /api/v1/agents/{id}/keys": true, "DELETE /api/v1/agents/{id}/keys/{key_id}": true,
		"POST /api/v1/e2e/backup/records": true, "POST /api/v1/e2e/backup/records/batch": true,
		"DELETE /api/v1/e2e/backup/records/{event_id}": true, "GET /api/v1/e2e/backup/records": true,
		"GET /api/v1/e2e/backup/wrap": true, "PUT /api/v1/e2e/backup/wrap": true, "DELETE /api/v1/e2e/backup/wrap": true,
	}
	agentDurch := map[string]bool{
		"GET /api/v1/me": true, "GET /api/v1/rooms": true, "GET /api/v1/rooms/{room}/events": true, "POST /api/v1/rooms/{room}/events": true,
		"GET /api/v1/ws": true, "GET /api/v1/users": true, "PUT /api/v1/rooms/{room}/read": true,
		"GET /api/v1/rooms/{room}/members": true, "POST /api/v1/rooms/{room}/attachments": true, "GET /api/v1/attachments/{id}/link": true,
		"DELETE /api/v1/attachments/{id}": true, "POST /api/v1/rooms/{room}/leave": true,
		"POST /mcp": true, // Agent kommt bis zu internal/mcp.Handle durch (dort scheitert das leere {} als JSON-RPC)
	}
	_, agentSecret, _ := e.agent("chef", "t3bot")
	for k, nurOwner := range geschuetzt {
		method, path, _ := strings.Cut(k, " ")
		path = strings.ReplaceAll(path, "{id}", "1")
		path = strings.ReplaceAll(path, "{room}", "!x:a.example.org")
		path = strings.ReplaceAll(path, "{username}", "nobody")
		path = strings.ReplaceAll(path, "{device_id}", "AAAAAAAAAAAAAAAA")
		path = strings.ReplaceAll(path, "{user_id}", "@nobody:a.example.org")
		path = strings.ReplaceAll(path, "{pairing_id}", "AAAAAAAAAAAAAAAA")
		path = strings.ReplaceAll(path, "{key_id}", "1")
		path = strings.ReplaceAll(path, "{event_id}", "$xEvent1")
		if r := e.do(method, path, map[string]any{}, nil); r.Code != 401 {
			t.Errorf("%s ohne Anmeldung: %d statt 401", k, r.Code)
		}
		ra := e.asAgent(method, path, map[string]any{}, agentSecret)
		switch {
		case nurOwner || agentGesperrt[k]:
			if ra.Code != 403 || ra.errCode() != "agent_not_allowed" {
				t.Errorf("%s als Agent: %d %s statt 403 agent_not_allowed", k, ra.Code, ra.errCode())
			}
		case agentDurch[k]:
			if ra.Code == 401 || ra.errCode() == "agent_not_allowed" {
				t.Errorf("%s als Agent: %d %s — Route muss Agenten bis zur Rechteprüfung durchlassen", k, ra.Code, ra.errCode())
			}
		default:
			t.Errorf("Route %s ist für Agenten nicht eingeordnet (agentGesperrt oder agentDurch, Vertrag A3)", k)
		}
		if nurOwner {
			if r := e.do(method, path, map[string]any{}, member); r.Code != 403 {
				t.Errorf("%s als Mitglied: %d statt 403", k, r.Code)
			}
			if r := e.do(method, path, map[string]any{"max_uses": 1, "days": 1}, owner); r.Code == 401 || r.Code == 403 {
				t.Errorf("%s als Besitzer: %d", k, r.Code)
			}
		}
	}
}

func TestOriginProtection(t *testing.T) {
	e := newEnv(t)
	c := e.account(accounts.RoleOwner, "chef")
	fremd := func(r *http.Request) { r.Header.Set("Origin", "https://boese.example.net") }
	keine := func(r *http.Request) { r.Header.Del("Origin") }

	if r := e.do("POST", "/api/v1/logout", nil, c, fremd); r.Code != 403 || r.errCode() != "bad_origin" {
		t.Errorf("fremde Herkunft mit Cookie: %d %s", r.Code, r.Body)
	}
	if r := e.do("POST", "/api/v1/login", map[string]any{"username": "x", "password": "y"}, nil, fremd); r.Code != 403 {
		t.Errorf("Login von fremder Herkunft: %d", r.Code)
	}
	if r := e.do("POST", "/api/v1/logout", nil, c, keine); r.Code != 403 {
		t.Errorf("ändernde Anfrage ohne Origin, aber mit Cookie, muss abgelehnt werden: %d", r.Code)
	}
	// Ohne Origin und ohne Cookie (Programme) ist erlaubt
	if r := e.do("POST", "/api/v1/login", map[string]any{"username": "x", "password": "y"}, nil, keine); r.Code != 401 {
		t.Errorf("Programmzugriff ohne Cookie: %d", r.Code)
	}
	// Lesen geht ohne Origin
	if r := e.do("GET", "/api/v1/me", nil, c, keine); r.Code != 200 {
		t.Errorf("GET: %d", r.Code)
	}
	// Das Cookie allein reicht nicht: ein erfundener Wert
	if r := e.do("GET", "/api/v1/me", nil, &http.Cookie{Name: cookieSecure, Value: "erfunden"}); r.Code != 401 {
		t.Errorf("erfundenes Cookie: %d", r.Code)
	}
}

func TestLoginThrottleReturns429WithRetryAfter(t *testing.T) {
	e := newEnv(t)
	e.account(accounts.RoleMember, "anna")
	for i := 0; i < accounts.ThrottleMax; i++ {
		if r := e.do("POST", "/api/v1/login", map[string]any{"username": "anna", "password": "falsch-falsch"}, nil); r.Code != 401 {
			t.Fatalf("Versuch %d: %d", i, r.Code)
		}
	}
	r := e.do("POST", "/api/v1/login", map[string]any{"username": "anna", "password": pw}, nil)
	if r.Code != 429 || r.errCode() != "throttled" || r.Header().Get("Retry-After") == "" {
		t.Fatalf("Sperre: %d %s %v", r.Code, r.Body, r.Header())
	}
}

func TestErrorsDoNotLeak(t *testing.T) {
	e := newEnv(t)
	e.account(accounts.RoleMember, "anna")
	a := e.do("POST", "/api/v1/login", map[string]any{"username": "anna", "password": "falsch-falsch"}, nil)
	b := e.do("POST", "/api/v1/login", map[string]any{"username": "gibtsnicht", "password": "falsch-falsch"}, nil)
	if a.Code != b.Code || a.Body.String() != b.Body.String() {
		t.Errorf("falsches Passwort und unbekannter Benutzer müssen gleich antworten:\n%s\n%s", a.Body, b.Body)
	}
	// Kaputte und zu große Eingaben
	if r := e.do("POST", "/api/v1/login", nil, nil, func(r *http.Request) { r.Body = http.NoBody }); r.Code != 400 {
		t.Errorf("leerer Rumpf: %d", r.Code)
	}
	if r := e.do("POST", "/api/v1/login", map[string]any{"username": "a", "password": "b", "extra": 1}, nil); r.Code != 400 || r.errCode() != "bad_json" {
		t.Errorf("unbekanntes Feld: %d %s", r.Code, r.Body)
	}
	gross := map[string]any{"username": "a", "password": strings.Repeat("x", 20000)}
	if r := e.do("POST", "/api/v1/login", gross, nil); r.Code != 413 {
		t.Errorf("zu großer Rumpf: %d", r.Code)
	}
	if r := e.do("GET", "/api/v1/gibt-es-nicht", nil, nil); r.Code != 404 || r.errCode() != "not_found" {
		t.Errorf("unbekannter API-Pfad: %d %s", r.Code, r.Body)
	}
}

func TestSessionsOwnershipOverHTTP(t *testing.T) {
	e := newEnv(t)
	a := e.account(accounts.RoleMember, "anna")
	b := e.account(accounts.RoleMember, "bob")
	ra := e.do("GET", "/api/v1/sessions", nil, a)
	list, _ := ra.json()["sessions"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["current"] != true {
		t.Fatalf("Sitzungsliste: %s", ra.Body)
	}
	id := int(list[0].(map[string]any)["id"].(float64))
	path := "/api/v1/sessions/" + itoa(id)
	if r := e.do("DELETE", path, nil, b); r.Code != 404 {
		t.Errorf("fremde Sitzung beenden: %d", r.Code)
	}
	if r := e.do("GET", "/api/v1/me", nil, a); r.Code != 200 {
		t.Error("Sitzung von anna muss weiter gelten")
	}
	if r := e.do("DELETE", path, nil, a); r.Code != 204 {
		t.Errorf("eigene Sitzung beenden: %d", r.Code)
	}
	if r := e.do("GET", "/api/v1/me", nil, a); r.Code != 401 {
		t.Errorf("beendete Sitzung: %d", r.Code)
	}
}

func itoa(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}

// T1 (Plan 8.5): Registrierung nur mit Einladung. Ohne oder mit unbekanntem Token 403, mit abgelaufenem, verbrauchtem
// und zurückgezogenem 410, mit gültigem 201, und der Zähler der Einladung steigt nur bei Erfolg.
func TestT1_RegistrationOnlyWithInvite(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	reg := func(tok, name string) resp {
		return e.do("POST", "/api/v1/register", map[string]any{"invite": tok, "username": name, "display_name": name, "password": pw}, nil)
	}
	newInvite := func(uses int) (string, int) {
		r := e.do("POST", "/api/v1/invites", map[string]any{"max_uses": uses, "days": 3}, owner)
		if r.Code != 201 {
			t.Fatalf("Einladung anlegen: %d %s", r.Code, r.Body)
		}
		link := r.json()["link"].(string)
		return link[strings.LastIndex(link, "/")+1:], int(r.json()["invite"].(map[string]any)["id"].(float64))
	}
	usesOf := func(id int) int {
		var n int
		if err := e.db.Pool.QueryRow(context.Background(), "SELECT uses FROM invites WHERE id = $1", id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Ohne Token und mit unbekanntem Token: 403, kein Konto.
	for name, tok := range map[string]string{"leer": "", "unbekannt": "gibt-es-nicht"} {
		if r := reg(tok, "u"+name); r.Code != 403 || r.errCode() != "invite_invalid" {
			t.Errorf("%s: %d %s (erwartet 403 invite_invalid)", name, r.Code, r.Body)
		}
	}
	// Gültig: 201, der Zähler steigt von 0 auf 1; die einmalig nutzbare Einladung ist danach verbraucht (410).
	tok, id := newInvite(1)
	if usesOf(id) != 0 {
		t.Fatal("neue Einladung muss Zähler 0 haben")
	}
	if r := reg(tok, "anna"); r.Code != 201 {
		t.Fatalf("gültig: %d %s", r.Code, r.Body)
	}
	if usesOf(id) != 1 {
		t.Fatalf("Zähler nach Erfolg: %d", usesOf(id))
	}
	if r := reg(tok, "berta"); r.Code != 410 || r.errCode() != "invite_unusable" {
		t.Fatalf("verbraucht: %d %s (erwartet 410)", r.Code, r.Body)
	}
	if usesOf(id) != 1 {
		t.Fatalf("Zähler darf nach Abweisung nicht steigen: %d", usesOf(id))
	}
	// Abgelaufen: 410.
	tok2, id2 := newInvite(1)
	if _, err := e.db.Pool.Exec(context.Background(), "UPDATE invites SET expires_at = now() - interval '1 second' WHERE id = $1", id2); err != nil {
		t.Fatal(err)
	}
	if r := reg(tok2, "carla"); r.Code != 410 {
		t.Fatalf("abgelaufen: %d %s (erwartet 410)", r.Code, r.Body)
	}
	if usesOf(id2) != 0 {
		t.Fatal("Zähler einer abgelaufenen Einladung darf nicht steigen")
	}
	// Zurückgezogen: 410.
	tok3, id3 := newInvite(1)
	if r := e.do("DELETE", "/api/v1/invites/"+itoa(id3), nil, owner); r.Code != 204 {
		t.Fatal(r.Code)
	}
	if r := reg(tok3, "dora"); r.Code != 410 {
		t.Fatalf("zurückgezogen: %d %s (erwartet 410)", r.Code, r.Body)
	}
}

func TestInviteStatusOverHTTPAndRevoke(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	r := e.do("POST", "/api/v1/invites", map[string]any{"max_uses": 2, "days": 3}, owner)
	id := int(r.json()["invite"].(map[string]any)["id"].(float64))
	list := e.do("GET", "/api/v1/invites", nil, owner)
	if strings.Contains(list.Body.String(), "token") || strings.Contains(list.Body.String(), "#/einladung") {
		t.Fatal("die Liste darf kein Token und keinen Link enthalten")
	}
	if r := e.do("DELETE", "/api/v1/invites/"+itoa(id), nil, owner); r.Code != 204 {
		t.Fatalf("zurückziehen: %d", r.Code)
	}
	list = e.do("GET", "/api/v1/invites", nil, owner)
	if !strings.Contains(list.Body.String(), `"status":"zurückgezogen"`) {
		t.Fatalf("Status: %s", list.Body)
	}
	if r := e.do("DELETE", "/api/v1/invites/99999", nil, owner); r.Code != 404 {
		t.Fatalf("unbekannte Einladung: %d", r.Code)
	}
}

func TestSecurityHeaders(t *testing.T) {
	e := newEnv(t)
	r := e.do("GET", "/healthz", nil, nil)
	for k, want := range map[string]string{
		"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY", "Referrer-Policy": "no-referrer",
		"Cross-Origin-Opener-Policy": "same-origin", "Cache-Control": "no-store",
	} {
		if got := r.Header().Get(k); got != want {
			t.Errorf("%s = %q, erwartet %q", k, got, want)
		}
	}
	csp := r.Header().Get("Content-Security-Policy")
	for _, w := range []string{"default-src 'self'", "script-src 'self'", "frame-ancestors 'none'", "object-src 'none'"} {
		if !strings.Contains(csp, w) {
			t.Errorf("CSP enthält nicht %q: %s", w, csp)
		}
	}
	if strings.Contains(csp, "unsafe-inline") || strings.Contains(csp, "unsafe-eval") {
		t.Error("CSP darf kein unsafe-inline/unsafe-eval erlauben")
	}
	if !strings.Contains(r.Header().Get("Strict-Transport-Security"), "max-age") {
		t.Error("HSTS fehlt bei https")
	}
}
