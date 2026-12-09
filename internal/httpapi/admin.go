// Verwaltungs-Schnittstelle für Besitzer (Admin-Konsole Stufe 1, nur Backend): alles, was bisher nur
// auf der Kommandozeile ging (speakeasyd unlock/disable/enable/reset-password), jetzt auch über HTTP,
// plus Kontoübersicht, Sitzungen und ein Statusbild des Servers. Einladungen bleiben unter /api/v1/invites
// (siehe auth.go); diese Datei verdoppelt sie nicht.
//
// Jede Route hier ist Auth: "Sitzung, Rolle Besitzer" (s.auth(true, …)). Alle Aktionen (nicht die reinen
// Abfragen) gehen ins Server-Log: wer (Besitzer), was (Aktion), wen (Zielkonto). Die Drosselung je Konto
// (s.rates) gilt auch hier, wie bei den anderen ändernden Routen.
package httpapi

import (
	"net/http"
	"runtime"
	"time"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/buildinfo"
)

type adminUserJSON struct {
	ID             string     `json:"id"`
	Username       string     `json:"username"`
	DisplayName    string     `json:"display_name"`
	Owner          bool       `json:"owner"`
	Disabled       bool       `json:"disabled"`
	LockedUntil    *time.Time `json:"locked_until,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	LastLoginAt    *time.Time `json:"last_login_at,omitempty"`
	ActiveSessions int        `json:"active_sessions"`
	// HasRecoveryKey (M2 S5, Vertrag Abschnitt 9): "ein interner Weg, mit dem die Verwaltung
	// erfährt, ob ein Konto eine recovery-Einpackung hat" — Grundlage für die Admin-Warnung vor
	// reset-password (Abschnitt 4d). false auch, wenn e2e nicht verdrahtet ist (s.e2e == nil).
	HasRecoveryKey bool `json:"has_recovery_key"`
}

func (s *Server) adminUserView(u accounts.AdminUser, hasRecoveryKey bool) adminUserJSON {
	return adminUserJSON{
		ID: "@" + u.Username + ":" + s.cfg.ServerName, Username: u.Username, DisplayName: u.DisplayName,
		Owner: u.Role == accounts.RoleOwner, Disabled: u.Disabled, LockedUntil: u.LockedUntil,
		CreatedAt: u.CreatedAt, LastLoginAt: u.LastLoginAt, ActiveSessions: u.ActiveSessions,
		HasRecoveryKey: hasRecoveryKey,
	}
}

// adminSessionJSON ist dieselbe Sicht wie sessionJSON (auth.go), ohne das Feld „current“: Die Verwaltung
// sieht Sitzungen fremder Konten, keine davon ist „die aktuelle“ des Besitzers.
type adminSessionJSON struct {
	ID         int64     `json:"id"`
	DeviceName string    `json:"device_name"`
	UserAgent  string    `json:"user_agent"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
}

// adminTargetUser lädt das Zielkonto aus dem Pfad {username}; 404 bei unbekanntem Namen.
func (s *Server) adminTargetUser(w http.ResponseWriter, r *http.Request) (accounts.User, bool) {
	u, err := s.accounts.UserByUsername(r.Context(), r.PathValue("username"))
	if err != nil {
		s.handleServiceErr(w, r, err)
		return accounts.User{}, false
	}
	return u, true
}

// adminLog protokolliert eine Verwaltungsaktion: wer (Besitzer), was (Aktion), wen (Zielkonto).
func (s *Server) adminLog(r *http.Request, action, target string) {
	s.log.Info("Verwaltungsaktion", "wer", userFrom(r).Username, "was", action, "wen", target)
}

func (s *Server) routesAdmin() []Route {
	return []Route{
		{
			Method: "GET", Path: "/api/v1/admin/users", Auth: "Sitzung, Rolle Besitzer", Since: "M1",
			Summary: "Listet alle Konten mit Zustand: Rolle, Sperre, Anmeldesperre (`locked_until`, falls nach 10 Fehlversuchen in 10 Minuten gesperrt), Erstellung, letzte Anmeldung (`last_login_at`, falls schon einmal angemeldet), Zahl aktiver Sitzungen und `has_recovery_key` (M2 S5: ob eine Verlaufssicherung mit Wiederherstellungsschlüssel existiert, Grundlage für die Warnung vor `reset-password`).",
			handler: s.auth(true, func(w http.ResponseWriter, r *http.Request) {
				list, err := s.accounts.ListAdminUsers(r.Context())
				if err != nil {
					s.handleServiceErr(w, r, err)
					return
				}
				var hasRecovery map[int64]bool
				if s.e2e != nil {
					ids := make([]int64, 0, len(list))
					for _, u := range list {
						ids = append(ids, u.ID)
					}
					hasRecovery, err = s.e2e.HasRecoveryWrapForUsers(r.Context(), ids)
					if err != nil {
						s.handleServiceErr(w, r, err)
						return
					}
				}
				out := make([]adminUserJSON, 0, len(list))
				for _, u := range list {
					out = append(out, s.adminUserView(u, hasRecovery[u.ID]))
				}
				writeJSON(w, http.StatusOK, map[string]any{"users": out})
			}),
		},
		{
			Method: "POST", Path: "/api/v1/admin/users/{username}/unlock", Auth: "Sitzung, Rolle Besitzer", Since: "M1",
			Summary: "Hebt die Anmeldesperre eines Kontos auf (Fehlversuche löschen). Passwort und Sitzungen bleiben unverändert, wie bei `speakeasyd unlock`.",
			handler: s.auth(true, func(w http.ResponseWriter, r *http.Request) {
				if rateLimitedHTTP(w, s.rates.messages, userFrom(r).ID) {
					return
				}
				target, ok := s.adminTargetUser(w, r)
				if !ok {
					return
				}
				if _, err := s.accounts.Unlock(r.Context(), target.Username); err != nil {
					s.handleServiceErr(w, r, err)
					return
				}
				s.adminLog(r, "unlock", target.Username)
				w.WriteHeader(http.StatusNoContent)
			}),
		},
		{
			Method: "POST", Path: "/api/v1/admin/users/{username}/disable", Auth: "Sitzung, Rolle Besitzer", Since: "M1",
			Summary: "Sperrt ein Konto und beendet alle seine Sitzungen sofort, wie `speakeasyd disable`. Ein Besitzer kann sich nicht selbst sperren (409 `self_disable`); der letzte aktive Besitzer kann nicht gesperrt werden (409 `last_owner`).",
			handler: s.auth(true, func(w http.ResponseWriter, r *http.Request) {
				if rateLimitedHTTP(w, s.rates.messages, userFrom(r).ID) {
					return
				}
				target, ok := s.adminTargetUser(w, r)
				if !ok {
					return
				}
				if target.ID == userFrom(r).ID {
					writeErr(w, http.StatusConflict, "self_disable", "Du kannst dich nicht selbst sperren.")
					return
				}
				if err := s.accounts.Disable(r.Context(), target.Username); err != nil {
					s.handleServiceErr(w, r, err)
					return
				}
				s.adminLog(r, "disable", target.Username)
				w.WriteHeader(http.StatusNoContent)
			}),
		},
		{
			Method: "POST", Path: "/api/v1/admin/users/{username}/enable", Auth: "Sitzung, Rolle Besitzer", Since: "M1",
			Summary: "Hebt die Sperre eines Kontos wieder auf, wie `speakeasyd enable`. Bestehende (schon vorher beendete) Sitzungen bleiben beendet.",
			handler: s.auth(true, func(w http.ResponseWriter, r *http.Request) {
				if rateLimitedHTTP(w, s.rates.messages, userFrom(r).ID) {
					return
				}
				target, ok := s.adminTargetUser(w, r)
				if !ok {
					return
				}
				if err := s.accounts.Enable(r.Context(), target.Username); err != nil {
					s.handleServiceErr(w, r, err)
					return
				}
				s.adminLog(r, "enable", target.Username)
				w.WriteHeader(http.StatusNoContent)
			}),
		},
		{
			Method: "POST", Path: "/api/v1/admin/users/{username}/reset-password", Auth: "Sitzung, Rolle Besitzer", Since: "M1",
			Summary: "Setzt ein neues Zufallspasswort und meldet alle Geräte des Kontos ab, wie `speakeasyd reset-password`. Das neue Passwort steht einmalig in der Antwort (`password`) und wird nie wieder angezeigt.",
			handler: s.auth(true, func(w http.ResponseWriter, r *http.Request) {
				if rateLimitedHTTP(w, s.rates.messages, userFrom(r).ID) {
					return
				}
				target, ok := s.adminTargetUser(w, r)
				if !ok {
					return
				}
				pw, err := s.accounts.ResetPassword(r.Context(), target.Username)
				if err != nil {
					s.handleServiceErr(w, r, err)
					return
				}
				s.adminLog(r, "reset-password", target.Username)
				writeJSON(w, http.StatusOK, map[string]any{"password": pw})
			}),
		},
		{
			Method: "GET", Path: "/api/v1/admin/users/{username}/sessions", Auth: "Sitzung, Rolle Besitzer", Since: "M1",
			Summary: "Listet die aktiven Sitzungen (angemeldeten Geräte) eines Kontos.",
			handler: s.auth(true, func(w http.ResponseWriter, r *http.Request) {
				target, ok := s.adminTargetUser(w, r)
				if !ok {
					return
				}
				list, err := s.accounts.ListSessions(r.Context(), target.ID)
				if err != nil {
					s.handleServiceErr(w, r, err)
					return
				}
				out := make([]adminSessionJSON, 0, len(list))
				for _, x := range list {
					out = append(out, adminSessionJSON{x.ID, x.DeviceName, x.UserAgent, x.CreatedAt, x.LastSeenAt})
				}
				writeJSON(w, http.StatusOK, map[string]any{"sessions": out})
			}),
		},
		{
			Method: "DELETE", Path: "/api/v1/admin/users/{username}/sessions", Auth: "Sitzung, Rolle Besitzer", Since: "M1",
			Summary: "Beendet alle aktiven Sitzungen eines Kontos sofort (meldet alle seine Geräte ab, ohne das Konto zu sperren oder das Passwort zu ändern).",
			handler: s.auth(true, func(w http.ResponseWriter, r *http.Request) {
				if rateLimitedHTTP(w, s.rates.messages, userFrom(r).ID) {
					return
				}
				target, ok := s.adminTargetUser(w, r)
				if !ok {
					return
				}
				if _, err := s.accounts.RevokeAllSessions(r.Context(), target.ID); err != nil {
					s.handleServiceErr(w, r, err)
					return
				}
				s.adminLog(r, "revoke-sessions", target.Username)
				w.WriteHeader(http.StatusNoContent)
			}),
		},
		{
			Method: "GET", Path: "/api/v1/admin/status", Auth: "Sitzung, Rolle Besitzer", Since: "M1",
			Summary: "Statusbild des Servers: Version und Commit, ob die Datenbank erreichbar ist, laufende Medien-Sitzungen und Teilnehmer (falls Medienserver eingerichtet), freier Speicherplatz im Datenverzeichnis (falls ermittelbar) sowie die Zahl der Konten und Räume.",
			handler: s.auth(true, func(w http.ResponseWriter, r *http.Request) {
				out := map[string]any{
					"version":     buildinfo.Version,
					"commit":      buildinfo.Commit,
					"api_version": buildinfo.APIVersion,
					"go_version":  runtime.Version(),
				}
				dbOK := s.accounts.Ping(r.Context()) == nil
				out["database_ok"] = dbOK
				if n, err := s.accounts.CountUsers(r.Context()); err == nil {
					out["users"] = n
				}
				if s.rooms != nil {
					if n, err := s.rooms.CountRooms(r.Context()); err == nil {
						out["rooms"] = n
					}
					if free, ok := s.rooms.FreeDataBytes(); ok {
						out["data_dir_free_bytes"] = free
					}
				}
				if s.media != nil {
					sessions, participants := s.media.Stats()
					out["media"] = map[string]any{"sessions": sessions, "participants": participants}
				}
				writeJSON(w, http.StatusOK, out)
			}),
		},
	}
}
