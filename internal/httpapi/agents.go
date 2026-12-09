package httpapi

// Agenten S1, Teil 2 (Vertrag docs/entwicklung/agenten-s1-vertrag.md A4): Ein Mensch verwaltet seine Agenten
// und deren Schlüssel; der Besitzer sieht alle Agenten und kann sie sperren. Agenten selbst dürfen keine
// dieser Routen (authHuman).

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"openspeakeasy/internal/accounts"
)

type agentKeyJSON struct {
	ID         int64  `json:"id"`
	Label      string `json:"label"`
	CreatedAt  int64  `json:"created_at"`
	LastUsedAt *int64 `json:"last_used_at"`
	ExpiresAt  *int64 `json:"expires_at"`
}

type agentJSON struct {
	ID          int64          `json:"id"`
	Username    string         `json:"username"`
	DisplayName string         `json:"display_name"`
	CreatedAt   int64          `json:"created_at"`
	Keys        []agentKeyJSON `json:"keys"`
}

func msPtr(t *time.Time) *int64 {
	if t == nil {
		return nil
	}
	v := t.UnixMilli()
	return &v
}

func keyView(k accounts.Key) agentKeyJSON {
	return agentKeyJSON{ID: k.ID, Label: k.Label, CreatedAt: k.CreatedAt.UnixMilli(), LastUsedAt: msPtr(k.LastUsedAt), ExpiresAt: msPtr(k.ExpiresAt)}
}

// pathID liest eine positive Zahl aus dem Pfad; sonst 404 (wie ein unbekannter Agent).
func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusNotFound, "not_found", "Nicht gefunden.")
		return 0, false
	}
	return id, true
}

func (s *Server) agentErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, accounts.ErrNameTaken):
		writeJSON(w, http.StatusConflict, map[string]any{"error": apiError{Code: "name_taken", Message: "Diesen Agentennamen gibt es schon.", Field: "name"}})
	case errors.Is(err, accounts.ErrTooManyAgents):
		writeErr(w, http.StatusConflict, "too_many_agents", "Du hast schon die höchste Zahl an Agenten (10).")
	case errors.Is(err, accounts.ErrTooManyKeys):
		writeErr(w, http.StatusConflict, "too_many_keys", "Dieser Agent hat schon die höchste Zahl aktiver Schlüssel (5).")
	default:
		s.handleServiceErr(w, r, err)
	}
}

func (s *Server) routesAgents() []Route {
	return []Route{
		{
			Method: "GET", Path: "/api/v1/agents", Auth: "Sitzung (nur Menschen)", Since: "M3",
			Summary: "Eigene Agenten mit ihren aktiven Schlüsseln (ohne Klartext): `{agents: [{id, username, display_name, created_at, keys: [{id, label, created_at, last_used_at, expires_at}]}]}`.",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				u := userFrom(r)
				list, err := s.accounts.ListAgents(r.Context(), u.ID)
				if err != nil {
					s.handleServiceErr(w, r, err)
					return
				}
				out := make([]agentJSON, 0, len(list))
				for _, a := range list {
					keys, err := s.accounts.ListAgentKeys(r.Context(), u.ID, a.ID)
					if err != nil {
						s.handleServiceErr(w, r, err)
						return
					}
					kj := make([]agentKeyJSON, 0, len(keys))
					for _, k := range keys {
						kj = append(kj, keyView(k))
					}
					out = append(out, agentJSON{ID: a.ID, Username: a.Username, DisplayName: a.DisplayName, CreatedAt: a.CreatedAt.UnixMilli(), Keys: kj})
				}
				writeJSON(w, http.StatusOK, map[string]any{"agents": out})
			}),
		},
		{
			Method: "POST", Path: "/api/v1/agents", Auth: "Sitzung (nur Menschen)", Since: "M3",
			Summary: "Legt einen Agenten an: `{name, display_name}` → `201 {agent}`. Das Konto heißt `<name>_von_<eigener Benutzername>` (name: 2–16 Zeichen a–z, 0–9, -, am Anfang ein Buchstabe). Fehler `invalid_input` (Feld `name`), `409 name_taken`, `409 too_many_agents` (höchstens 10).",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				var in struct {
					Name        string `json:"name"`
					DisplayName string `json:"display_name"`
				}
				if !decode(w, r, &in) {
					return
				}
				a, err := s.accounts.CreateAgent(r.Context(), userFrom(r).ID, in.Name, in.DisplayName)
				if err != nil {
					s.agentErr(w, r, err)
					return
				}
				writeJSON(w, http.StatusCreated, map[string]any{"agent": agentJSON{ID: a.ID, Username: a.Username, DisplayName: a.DisplayName, CreatedAt: a.CreatedAt.UnixMilli(), Keys: []agentKeyJSON{}}})
			}),
		},
		{
			Method: "DELETE", Path: "/api/v1/agents/{id}", Auth: "Sitzung (nur Menschen, nur eigene Agenten)", Since: "M3",
			Summary: "Löscht einen eigenen Agenten samt Schlüsseln; seine Nachrichten bleiben mit Namen stehen. Fremde oder unbekannte Agenten: `404 not_found`.",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				id, ok := pathID(w, r, "id")
				if !ok {
					return
				}
				if err := s.accounts.DeleteAgent(r.Context(), userFrom(r).ID, id); err != nil {
					s.agentErr(w, r, err)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}),
		},
		{
			Method: "POST", Path: "/api/v1/agents/{id}/keys", Auth: "Sitzung (nur Menschen, nur eigene Agenten)", Since: "M3",
			Summary: "Legt einen Schlüssel an: `{label, expires_in_days?}` → `201 {key, secret}`. `secret` (`ose_…`) steht **nur in dieser Antwort**, gespeichert wird nur ein Hash. Programme melden sich damit per `Authorization: Bearer <secret>` an (REST und WebSocket). `409 too_many_keys` (höchstens 5 aktive).",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				id, ok := pathID(w, r, "id")
				if !ok {
					return
				}
				var in struct {
					Label         string `json:"label"`
					ExpiresInDays int    `json:"expires_in_days"`
				}
				if !decode(w, r, &in) {
					return
				}
				if in.ExpiresInDays < 0 || in.ExpiresInDays > 3650 {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "expires_in_days muss zwischen 0 (läuft nicht ab) und 3650 liegen.", Field: "expires_in_days"}})
					return
				}
				k, secret, err := s.accounts.CreateAgentKey(r.Context(), userFrom(r).ID, id, in.Label, in.ExpiresInDays)
				if err != nil {
					s.agentErr(w, r, err)
					return
				}
				w.Header().Set("Cache-Control", "no-store")
				writeJSON(w, http.StatusCreated, map[string]any{"key": keyView(k), "secret": secret})
			}),
		},
		{
			Method: "DELETE", Path: "/api/v1/agents/{id}/keys/{key_id}", Auth: "Sitzung (nur Menschen, nur eigene Agenten)", Since: "M3",
			Summary: "Widerruft einen Schlüssel sofort; offene Echtzeit-Verbindungen mit diesem Schlüssel werden geschlossen.",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				id, ok := pathID(w, r, "id")
				if !ok {
					return
				}
				keyID, ok := pathID(w, r, "key_id")
				if !ok {
					return
				}
				if err := s.accounts.RevokeAgentKey(r.Context(), userFrom(r).ID, id, keyID); err != nil {
					s.agentErr(w, r, err)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}),
		},
		{
			Method: "GET", Path: "/api/v1/admin/agents", Auth: "Sitzung, Rolle Besitzer", Since: "M3",
			Summary: "Alle Agenten des Servers mit ihrem Menschen: `{agents: [{id, username, display_name, owner, disabled, created_at}]}`.",
			handler: s.authHuman(true, func(w http.ResponseWriter, r *http.Request) {
				list, err := s.accounts.ListAllAgents(r.Context())
				if err != nil {
					s.handleServiceErr(w, r, err)
					return
				}
				out := make([]map[string]any, 0, len(list))
				for _, a := range list {
					out = append(out, map[string]any{"id": a.ID, "username": a.Username, "display_name": a.DisplayName, "owner": a.Owner, "disabled": a.Disabled, "created_at": a.CreatedAt.UnixMilli()})
				}
				writeJSON(w, http.StatusOK, map[string]any{"agents": out})
			}),
		},
		{
			Method: "POST", Path: "/api/v1/admin/agents/{id}/disable", Auth: "Sitzung, Rolle Besitzer", Since: "M3",
			Summary: "Sperrt einen Agenten: Seine Schlüssel gelten sofort nicht mehr (auch offene Verbindungen).",
			handler: s.authHuman(true, func(w http.ResponseWriter, r *http.Request) { s.setAgentDisabled(w, r, true) }),
		},
		{
			Method: "POST", Path: "/api/v1/admin/agents/{id}/enable", Auth: "Sitzung, Rolle Besitzer", Since: "M3",
			Summary: "Entsperrt einen Agenten.",
			handler: s.authHuman(true, func(w http.ResponseWriter, r *http.Request) { s.setAgentDisabled(w, r, false) }),
		},
	}
}

func (s *Server) setAgentDisabled(w http.ResponseWriter, r *http.Request, disabled bool) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := s.accounts.SetAgentDisabled(r.Context(), id, disabled); err != nil {
		s.agentErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
