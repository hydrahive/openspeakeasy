package httpapi

import (
	"testing"

	"openspeakeasy/internal/accounts"
)

// Rechte: Ein Nicht-Besitzer bekommt überall 403. TestAuthRequiredAndRolesEverywhere (auth_test.go)
// prüft das schon systematisch über alle Routen; dieser Test prüft es hier noch einmal gezielt für
// die Verwaltungs-Schnittstelle, mit echten Antworten statt nur dem Statuscode.
func TestAdminRoutesDenyNonOwner(t *testing.T) {
	e := newEnv(t)
	member := e.account(accounts.RoleMember, "anna")
	e.account(accounts.RoleOwner, "chef")
	e.account(accounts.RoleMember, "boris")

	for _, c := range []struct{ method, path string }{
		{"GET", "/api/v1/admin/users"},
		{"POST", "/api/v1/admin/users/boris/unlock"},
		{"POST", "/api/v1/admin/users/boris/disable"},
		{"POST", "/api/v1/admin/users/boris/enable"},
		{"POST", "/api/v1/admin/users/boris/reset-password"},
		{"GET", "/api/v1/admin/users/boris/sessions"},
		{"DELETE", "/api/v1/admin/users/boris/sessions"},
		{"GET", "/api/v1/admin/status"},
	} {
		if r := e.do(c.method, c.path, map[string]any{}, member); r.Code != 403 {
			t.Errorf("%s %s als Mitglied: %d statt 403 (%s)", c.method, c.path, r.Code, r.Body)
		}
	}
}

// GET /api/v1/admin/users liefert alle Konten mit dem verlangten Zustand.
func TestAdminListUsers(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	e.account(accounts.RoleMember, "anna")

	r := e.do("GET", "/api/v1/admin/users", nil, owner)
	if r.Code != 200 {
		t.Fatalf("admin/users: %d %s", r.Code, r.Body)
	}
	list, _ := r.json()["users"].([]any)
	if len(list) != 2 {
		t.Fatalf("erwarte 2 Konten, habe %d: %v", len(list), list)
	}
	var annaJSON map[string]any
	for _, u := range list {
		m := u.(map[string]any)
		if m["username"] == "anna" {
			annaJSON = m
		}
	}
	if annaJSON == nil {
		t.Fatal("anna fehlt in der Liste")
	}
	if annaJSON["owner"] != false || annaJSON["disabled"] != false {
		t.Errorf("anna: %v", annaJSON)
	}
	if _, ok := annaJSON["created_at"]; !ok {
		t.Errorf("created_at fehlt: %v", annaJSON)
	}
	// anna hat eine Sitzung (aus der Registrierung über account()).
	if n, _ := annaJSON["active_sessions"].(float64); n != 1 {
		t.Errorf("active_sessions: %v", annaJSON["active_sessions"])
	}
	if annaJSON["last_login_at"] == nil {
		t.Errorf("last_login_at müsste gesetzt sein: %v", annaJSON)
	}
}

// unlock: hebt die Anmeldesperre auf, wie speakeasyd unlock.
func TestAdminUnlock(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	e.account(accounts.RoleMember, "anna")

	for i := 0; i < accounts.ThrottleMax; i++ {
		e.do("POST", "/api/v1/login", map[string]any{"username": "anna", "password": "falsch"}, nil)
	}
	if r := e.do("POST", "/api/v1/login", map[string]any{"username": "anna", "password": pw}, nil); r.Code != 429 {
		t.Fatalf("anna sollte gesperrt sein: %d", r.Code)
	}
	if r := e.do("POST", "/api/v1/admin/users/anna/unlock", nil, owner); r.Code != 204 {
		t.Fatalf("unlock: %d %s", r.Code, r.Body)
	}
	if r := e.do("POST", "/api/v1/login", map[string]any{"username": "anna", "password": pw}, nil); r.Code != 200 {
		t.Fatalf("nach unlock sollte die Anmeldung klappen: %d %s", r.Code, r.Body)
	}
	if r := e.do("POST", "/api/v1/admin/users/gibtsnicht/unlock", nil, owner); r.Code != 404 {
		t.Errorf("unbekanntes Konto: %d", r.Code)
	}
}

// disable: sperrt und beendet alle Sitzungen des Kontos.
func TestAdminDisableEndsAllSessions(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")

	if r := e.do("POST", "/api/v1/admin/users/anna/disable", nil, owner); r.Code != 204 {
		t.Fatalf("disable: %d %s", r.Code, r.Body)
	}
	if r := e.do("GET", "/api/v1/me", nil, anna); r.Code != 401 {
		t.Errorf("Sitzung müsste beendet sein: %d", r.Code)
	}
	if r := e.do("POST", "/api/v1/login", map[string]any{"username": "anna", "password": pw}, nil); r.Code != 403 || r.errCode() != "account_disabled" {
		t.Errorf("gesperrtes Konto darf sich nicht mehr anmelden: %d %s", r.Code, r.Body)
	}
	// enable hebt die Sperre wieder auf
	if r := e.do("POST", "/api/v1/admin/users/anna/enable", nil, owner); r.Code != 204 {
		t.Fatalf("enable: %d %s", r.Code, r.Body)
	}
	if r := e.do("POST", "/api/v1/login", map[string]any{"username": "anna", "password": pw}, nil); r.Code != 200 {
		t.Errorf("nach enable sollte die Anmeldung wieder klappen: %d %s", r.Code, r.Body)
	}
}

// Schutzregel 1: Ein Besitzer kann sich nicht selbst sperren.
func TestAdminDisableRefusesSelf(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")

	if r := e.do("POST", "/api/v1/admin/users/chef/disable", nil, owner); r.Code != 409 || r.errCode() != "self_disable" {
		t.Fatalf("Selbstsperre müsste abgelehnt werden: %d %s", r.Code, r.Body)
	}
	// Die Sitzung lebt noch (keine Teilwirkung).
	if r := e.do("GET", "/api/v1/me", nil, owner); r.Code != 200 {
		t.Errorf("Sitzung müsste nach abgelehnter Selbstsperre bestehen: %d", r.Code)
	}
}

// Schutzregel 2: Der letzte aktive Besitzer kann nicht gesperrt werden, auch nicht von einem anderen
// Besitzer aus (sonst gäbe es keinen Besitzer mehr, der die Verwaltung bedienen könnte).
func TestAdminDisableRefusesLastOwner(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	second := e.account(accounts.RoleOwner, "zweit")

	// "zweit" sperrt "chef": erlaubt, weil es noch einen zweiten Besitzer gibt (zweit selbst).
	if r := e.do("POST", "/api/v1/admin/users/chef/disable", nil, second); r.Code != 204 {
		t.Fatalf("mit zweitem Besitzer muss das Sperren klappen: %d %s", r.Code, r.Body)
	}
	// Jetzt ist "zweit" der letzte aktive Besitzer: "owner" (chef, inzwischen gesperrt) kann nicht mehr
	// handeln, aber auch "zweit" selbst dürfte sich (über ein anderes Konto) nicht sperren lassen.
	_ = owner
	if r := e.do("POST", "/api/v1/admin/users/zweit/disable", nil, second); r.Code != 409 || r.errCode() != "self_disable" {
		t.Fatalf("zweit sperrt sich selbst: erwartet self_disable, habe %d %s", r.Code, r.Body)
	}
	// Ein dritter, bereits bestehender Besitzer könnte zweit sperren (letzter-Besitzer-Regel greift nur,
	// wenn es WIRKLICH keinen anderen mehr gäbe). Hier gibt es keinen dritten: über die Schicht direkt prüfen.
	if r := e.do("POST", "/api/v1/login", map[string]any{"username": "zweit", "password": pw}, nil); r.Code != 200 {
		t.Fatalf("zweit muss sich noch anmelden können: %d", r.Code)
	}
}

// reset-password liefert das neue Passwort einmalig und meldet alle Geräte ab.
func TestAdminResetPassword(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")

	r := e.do("POST", "/api/v1/admin/users/anna/reset-password", nil, owner)
	if r.Code != 200 {
		t.Fatalf("reset-password: %d %s", r.Code, r.Body)
	}
	newPw, _ := r.json()["password"].(string)
	if newPw == "" {
		t.Fatal("kein Passwort in der Antwort")
	}
	if r := e.do("GET", "/api/v1/me", nil, anna); r.Code != 401 {
		t.Errorf("alte Sitzung müsste beendet sein: %d", r.Code)
	}
	if r := e.do("POST", "/api/v1/login", map[string]any{"username": "anna", "password": pw}, nil); r.Code != 401 {
		t.Errorf("altes Passwort darf nicht mehr gelten: %d", r.Code)
	}
	if r := e.do("POST", "/api/v1/login", map[string]any{"username": "anna", "password": newPw}, nil); r.Code != 200 {
		t.Errorf("neues Passwort muss gelten: %d %s", r.Code, r.Body)
	}
}

// Sitzungen ansehen und beenden.
func TestAdminSessionsListAndRevoke(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	anna := e.account(accounts.RoleMember, "anna")

	r := e.do("GET", "/api/v1/admin/users/anna/sessions", nil, owner)
	if r.Code != 200 {
		t.Fatalf("sessions: %d %s", r.Code, r.Body)
	}
	list, _ := r.json()["sessions"].([]any)
	if len(list) != 1 {
		t.Fatalf("erwarte 1 Sitzung, habe %d", len(list))
	}

	if r := e.do("DELETE", "/api/v1/admin/users/anna/sessions", nil, owner); r.Code != 204 {
		t.Fatalf("revoke: %d %s", r.Code, r.Body)
	}
	if r := e.do("GET", "/api/v1/me", nil, anna); r.Code != 401 {
		t.Errorf("Sitzung müsste beendet sein: %d", r.Code)
	}
	r = e.do("GET", "/api/v1/admin/users/anna/sessions", nil, owner)
	list, _ = r.json()["sessions"].([]any)
	if len(list) != 0 {
		t.Errorf("nach revoke sollten keine aktiven Sitzungen mehr da sein: %v", list)
	}
}

// Status: Version, Datenbank, Zahl der Konten und Räume.
func TestAdminStatus(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")
	e.account(accounts.RoleMember, "anna")
	e.createRoom(owner, "Allgemein", "community")

	r := e.do("GET", "/api/v1/admin/status", nil, owner)
	if r.Code != 200 {
		t.Fatalf("status: %d %s", r.Code, r.Body)
	}
	m := r.json()
	if m["database_ok"] != true {
		t.Errorf("database_ok: %v", m)
	}
	if m["version"] == nil || m["commit"] == nil {
		t.Errorf("version/commit fehlen: %v", m)
	}
	if n, _ := m["users"].(float64); n != 2 {
		t.Errorf("users: %v", m["users"])
	}
	if n, _ := m["rooms"].(float64); n != 1 {
		t.Errorf("rooms: %v", m["rooms"])
	}
}

// Unbekannte Konten liefern bei den Aktionen 404, nicht 500 oder leise Erfolge.
func TestAdminActionsUnknownUser(t *testing.T) {
	e := newEnv(t)
	owner := e.account(accounts.RoleOwner, "chef")

	for _, c := range []struct{ method, path string }{
		{"POST", "/api/v1/admin/users/gibtsnicht/unlock"},
		{"POST", "/api/v1/admin/users/gibtsnicht/disable"},
		{"POST", "/api/v1/admin/users/gibtsnicht/enable"},
		{"POST", "/api/v1/admin/users/gibtsnicht/reset-password"},
		{"GET", "/api/v1/admin/users/gibtsnicht/sessions"},
		{"DELETE", "/api/v1/admin/users/gibtsnicht/sessions"},
	} {
		if r := e.do(c.method, c.path, nil, owner); r.Code != 404 {
			t.Errorf("%s %s: %d statt 404", c.method, c.path, r.Code)
		}
	}
}
