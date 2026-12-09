package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/e2e"
)

// Name des Sitzungs-Cookies. Das Präfix __Host- erzwingt: nur über https, Pfad /, ohne Domain.
// Bei lokaler Entwicklung über http gilt der Name ohne Präfix.
const (
	cookieSecure = "__Host-speakeasy_session"
	cookiePlain  = "speakeasy_session"
)

type ctxKey int

const (
	ctxUser ctxKey = iota
	ctxSession
	ctxKeyID // Agenten S1: ID des Bearer-Schlüssels bei Agenten-Anmeldung, sonst 0
)

// bearerToken liest den Agenten-Schlüssel aus dem Kopf "Authorization: Bearer ose_…" (Vertrag A2).
// Ein Kopf ohne das Präfix oder mit leerem Token gilt als „kein Bearer“ (false).
func bearerToken(r *http.Request) (string, bool) {
	const prefix = "Bearer "
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, prefix) {
		return "", false
	}
	tok := strings.TrimSpace(h[len(prefix):])
	return tok, tok != ""
}

func (s *Server) cookieName(r *http.Request) string {
	if s.cfg.AllowInsecureHTTP && !s.secure(r) {
		return cookiePlain
	}
	return cookieSecure
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(r), Value: token, Path: "/", HttpOnly: true,
		Secure:   s.secure(r),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   s.cfg.SessionDays * 24 * 3600,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(r), Value: "", Path: "/", HttpOnly: true,
		Secure:   s.secure(r),
		SameSite: http.SameSiteStrictMode, MaxAge: -1,
	})
}

// fromTrustedProxy sagt, ob die Verbindung von einem Proxy kommt, dessen Kopfzeilen gelten (SPEAKEASY_TRUSTED_PROXIES;
// ohne Einstellung nur Loopback). Ohne diese Prüfung könnte jeder, der den Server direkt erreicht, die Kopfzeilen
// fälschen und damit die Sperre je Adresse umgehen oder sich zu https erklären (Prüfbericht B4).
func (s *Server) fromTrustedProxy(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return s.cfg.TrustsProxy(net.ParseIP(host))
}

// clientIP liefert die Adresse des Besuchers für die Sperre nach Fehlversuchen.
func (s *Server) clientIP(r *http.Request) string {
	if h := s.cfg.ProxyHeader; h != "" && s.fromTrustedProxy(r) {
		if v := r.Header.Get(h); v != "" {
			parts := strings.Split(v, ",")
			// der letzte Eintrag stammt vom eigenen Proxy; frühere kann der Besucher fälschen
			if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// sameOrigin schützt Anfragen, die etwas ändern, vor fremden Webseiten (CSRF): Der Browser sendet
// bei solchen Anfragen Origin; er muss zur öffentlichen Adresse passen. Zusätzlich ist das Cookie
// SameSite=Strict. Anfragen ohne Origin (Programme, curl) tragen kein Cookie eines Browsers.
func (s *Server) sameOrigin(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	o := r.Header.Get("Origin")
	if o == "" {
		// Browser senden Origin bei jedem POST; fehlt es, darf auch kein Cookie im Spiel sein.
		return r.Header.Get("Cookie") == ""
	}
	return o == s.baseURL(r)
}

// API-Fehler: stabile Kennung für Clients plus lesbarer deutscher Text.
type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": apiError{Code: code, Message: msg}})
}

func writeInputErr(w http.ResponseWriter, ie accounts.ErrInput) {
	writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: ie.Msg, Field: ie.Field}})
}

// handleServiceErr übersetzt Fehler der Konten-Schicht in Antworten. Unerwartetes wird nicht
// preisgegeben, sondern nur protokolliert.
func (s *Server) handleServiceErr(w http.ResponseWriter, r *http.Request, err error) {
	var ie accounts.ErrInput
	var th accounts.ErrThrottled
	switch {
	case errors.As(err, &ie):
		writeInputErr(w, ie)
	case errors.As(err, &th):
		w.Header().Set("Retry-After", strconv.Itoa(int(th.RetryAfter.Seconds())+1))
		writeErr(w, http.StatusTooManyRequests, "throttled", th.Error())
	case errors.Is(err, accounts.ErrInvalidCredentials):
		writeErr(w, http.StatusUnauthorized, "invalid_credentials", "Benutzername oder Passwort falsch.")
	case errors.Is(err, accounts.ErrDisabled):
		writeErr(w, http.StatusForbidden, "account_disabled", "Dieses Konto ist deaktiviert. Bitte wende dich an den Betreiber.")
	case errors.Is(err, accounts.ErrInvalidInvite):
		writeErr(w, http.StatusForbidden, "invite_invalid", "Ohne gültige Einladung ist keine Registrierung möglich. Diese Einladung kennt der Server nicht, prüfe den Link.")
	case errors.Is(err, accounts.ErrInviteUnusable):
		writeErr(w, http.StatusGone, "invite_unusable", "Diese Einladung ist abgelaufen, schon verbraucht oder zurückgezogen. Bitte um eine neue.")
	case errors.Is(err, accounts.ErrUsernameTaken):
		writeJSON(w, http.StatusConflict, map[string]any{"error": apiError{Code: "username_taken", Message: "Dieser Benutzername ist schon vergeben.", Field: "username"}})
	case errors.Is(err, accounts.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found", "Nicht gefunden.")
	case errors.Is(err, accounts.ErrLastOwner):
		writeErr(w, http.StatusConflict, "last_owner", "Dieses Konto ist der letzte aktive Besitzer und kann nicht gesperrt werden. Lege zuerst einen weiteren Besitzer an.")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable", "Der Server ist gerade ausgelastet. Bitte versuche es gleich noch einmal.")
	default:
		s.log.Error("Anfrage fehlgeschlagen", "pfad", r.URL.Path, "fehler", err)
		writeErr(w, http.StatusInternalServerError, "internal", "Das hat nicht geklappt. Der Fehler wurde protokolliert.")
	}
}

// decode liest einen JSON-Rumpf mit Größenbegrenzung und ohne unbekannte Felder.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeWithLimit(w, r, v, 16<<10)
}

// decodeWithLimit wie decode, aber mit eigener Größenbegrenzung (für Anfragen, die laut Vertrag
// mehr als 16 KiB brauchen, z. B. bis zu 100 KeyPackages je höchstens 4 KiB).
func decodeWithLimit(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var mb *http.MaxBytesError
		if errors.As(err, &mb) {
			writeErr(w, http.StatusRequestEntityTooLarge, "too_large", "Die Anfrage ist zu groß.")
		} else {
			writeErr(w, http.StatusBadRequest, "bad_json", "Die Anfrage ist kein gültiges JSON in der erwarteten Form.")
		}
		return false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "bad_json", "Nach dem JSON-Dokument darf nichts folgen.")
		return false
	}
	return true
}

// auth schützt eine Route: nur mit gültiger Sitzung (Cookie) oder gültigem Agenten-Schlüssel
// (Bearer, Agenten S1, Vertrag A2); für ändernde Cookie-Anfragen zusätzlich Origin-Prüfung — Bearer
// braucht keine Origin-Prüfung, der Browser sendet den Kopf nie von selbst. Beides zusammen (Bearer
// UND Cookie) ist mehrdeutig und wird abgelehnt (400 ambiguous_auth), bevor überhaupt geprüft wird,
// ob eines der beiden gültig ist. Ist ownerOnly gesetzt, ist die Rolle „Besitzer“ nötig — ein Agent
// erfüllt das nie (403 agent_not_allowed, auch wenn sein Mensch Besitzer ist, Vertrag A3).
func (s *Server) auth(ownerOnly bool, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.transportAllowed(w, r) {
			return
		}
		bearer, isBearer := bearerToken(r)
		c, cookieErr := r.Cookie(s.cookieName(r))
		hasCookie := cookieErr == nil
		if isBearer && hasCookie {
			writeErr(w, http.StatusBadRequest, "ambiguous_auth", "Eine Anfrage darf nicht gleichzeitig ein Bearer-Token und ein Sitzungs-Cookie tragen.")
			return
		}
		if isBearer {
			u, k, err := s.accounts.AuthenticateKey(r.Context(), bearer)
			if err != nil {
				if errors.Is(err, accounts.ErrNotFound) {
					writeErr(w, http.StatusUnauthorized, "unauthenticated", "Bitte melde dich an.")
					return
				}
				s.handleServiceErr(w, r, err)
				return
			}
			if ownerOnly {
				writeErr(w, http.StatusForbidden, "agent_not_allowed", "Das darf nur ein Mensch, nicht ein Agent.")
				return
			}
			ctx := context.WithValue(r.Context(), ctxUser, u)
			ctx = context.WithValue(ctx, ctxSession, accounts.Session{ID: 0, UserID: u.ID})
			ctx = context.WithValue(ctx, ctxKeyID, k.ID)
			h(w, r.WithContext(ctx))
			return
		}
		if !s.sameOrigin(r) {
			writeErr(w, http.StatusForbidden, "bad_origin", "Anfrage von einer fremden Herkunft abgelehnt.")
			return
		}
		if !hasCookie {
			writeErr(w, http.StatusUnauthorized, "unauthenticated", "Bitte melde dich an.")
			return
		}
		u, se, err := s.accounts.Authenticate(r.Context(), c.Value)
		if err != nil {
			if errors.Is(err, accounts.ErrNotFound) {
				s.clearSessionCookie(w, r)
				writeErr(w, http.StatusUnauthorized, "unauthenticated", "Bitte melde dich an.")
				return
			}
			s.handleServiceErr(w, r, err)
			return
		}
		if ownerOnly && u.Role != accounts.RoleOwner {
			writeErr(w, http.StatusForbidden, "forbidden", "Dafür fehlt dir die Berechtigung.")
			return
		}
		ctx := context.WithValue(r.Context(), ctxUser, u)
		ctx = context.WithValue(ctx, ctxSession, se)
		h(w, r.WithContext(ctx))
	}
}

// authHuman wie auth, aber zusätzlich: Ein Agenten-Konto bekommt immer 403 agent_not_allowed, auch
// wenn es angemeldet ist (Vertrag A3: E2E-Routen, mls-Nachrichten, Anrufe, Sprachkanäle, Einladungen
// usw. — alles, was kein rights.Resource mit Raumbezug hat und darum nicht schon über rights.Can
// abgelehnt wird). Für Routen, deren Ablehnung schon über rights.Can läuft (room.send in MLS-Räume,
// dm.create, call.*, voice.*), reicht der normale auth — die doppelte Ablehnung wäre nicht falsch,
// aber überflüssig.
func (s *Server) authHuman(ownerOnly bool, h http.HandlerFunc) http.HandlerFunc {
	return s.auth(ownerOnly, func(w http.ResponseWriter, r *http.Request) {
		if userFrom(r).Kind == accounts.KindAgent {
			writeErr(w, http.StatusForbidden, "agent_not_allowed", "Das darf nur ein Mensch, nicht ein Agent.")
			return
		}
		h(w, r)
	})
}

// asE2EInput erkennt e2e.ErrInput, das ChangePassword durchreichen kann, wenn backup_wrap ungültig
// ist (Vertrag M2 S5 Abschnitt 4a: KDF-Untergrenze, Feldlängen) — ChangePassword selbst liefert nur
// accounts.ErrInput, darum übersetzt der Aufrufer hier zwischen den beiden Fehlertypen.
func asE2EInput(err error) (e2e.ErrInput, bool) {
	var ie e2e.ErrInput
	ok := errors.As(err, &ie)
	return ie, ok
}

func userFrom(r *http.Request) accounts.User { return r.Context().Value(ctxUser).(accounts.User) }
func sessionFrom(r *http.Request) accounts.Session {
	return r.Context().Value(ctxSession).(accounts.Session)
}

// keyIDFrom liefert die ID des Agenten-Schlüssels bei Bearer-Anmeldung, sonst (0, false).
func keyIDFrom(r *http.Request) (int64, bool) {
	id, ok := r.Context().Value(ctxKeyID).(int64)
	return id, ok
}

// public schützt Routen ohne Anmeldung, die etwas ändern, per Origin-Prüfung.
func (s *Server) public(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.transportAllowed(w, r) {
			return
		}
		if !s.sameOrigin(r) {
			writeErr(w, http.StatusForbidden, "bad_origin", "Anfrage von einer fremden Herkunft abgelehnt.")
			return
		}
		h(w, r)
	}
}

type userJSON struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
	// Agenten S1 (Vertrag A4, letzter Absatz): Kind ist immer gesetzt ("human" oder "agent"); Owner
	// nur bei Agenten (ihr Mensch, als Benutzername, nicht die vollständige Kennung).
	Kind  string `json:"kind"`
	Owner string `json:"owner,omitempty"`
}

// agentOwnerUsername liefert den Benutzernamen des Menschen aus dem Agentennamen
// "<agent>_von_<mensch>" (Vertrag A1: dieses Schema ist eindeutig, weil "_von_" Menschen
// verboten ist, ValidateUsername) — ohne eigenen Datenbankzugriff für jede Anzeige.
func agentOwnerUsername(agentUsername string) string {
	_, owner, found := strings.Cut(agentUsername, "_von_")
	if !found {
		return ""
	}
	return owner
}

func (s *Server) userView(u accounts.User) userJSON {
	j := userJSON{ID: "@" + u.Username + ":" + s.cfg.ServerName, Username: u.Username, DisplayName: u.DisplayName, Role: u.Role, Kind: u.Kind}
	if u.Kind == accounts.KindAgent {
		j.Owner = agentOwnerUsername(u.Username)
	}
	return j
}

type sessionJSON struct {
	ID         int64     `json:"id"`
	DeviceName string    `json:"device_name"`
	UserAgent  string    `json:"user_agent"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	Current    bool      `json:"current"`
}

type inviteJSON struct {
	ID        int64      `json:"id"`
	Role      string     `json:"role"`
	MaxUses   int        `json:"max_uses"`
	Uses      int        `json:"uses"`
	Note      string     `json:"note"`
	Status    string     `json:"status"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
}

func inviteView(i accounts.Invite) inviteJSON {
	return inviteJSON{i.ID, i.Role, i.MaxUses, i.Uses, i.Note, i.Status(), i.CreatedAt, i.ExpiresAt, i.RevokedAt}
}

// inviteLink baut den Einladungslink aus der konfigurierten öffentlichen Adresse. Das Token steht
// im Fragment (#): Es wird vom Browser nie an den Server oder in Protokolle gesendet.
func (s *Server) inviteLink(r *http.Request, token string) string {
	return s.baseURL(r) + "/#/einladung/" + url.PathEscape(token)
}

// transportAllowed antwortet mit 400, wenn die Anfrage unter einer unzulässigen Adresse eingeht (siehe base.go).
func (s *Server) transportAllowed(w http.ResponseWriter, r *http.Request) bool {
	if ok, code, msg := s.transportOK(r); !ok {
		writeErr(w, http.StatusBadRequest, code, msg)
		return false
	}
	return true
}

func deviceName(r *http.Request, given string) string {
	if strings.TrimSpace(given) != "" {
		return given
	}
	return "Browser"
}

func (s *Server) routesAuth() []Route {
	return []Route{
		{
			Method: "POST", Path: "/api/v1/register", Auth: "keine (Einladung nötig)", Since: "M1",
			Summary: "Legt mit einer Einladung ein Konto an und meldet das Gerät an (setzt das Sitzungs-Cookie). Ohne oder mit unbekannter Einladung antwortet der Server mit 403, mit abgelaufener, verbrauchter oder zurückgezogener mit 410.",
			handler: s.public(func(w http.ResponseWriter, r *http.Request) {
				var in struct {
					Invite      string `json:"invite"`
					Username    string `json:"username"`
					DisplayName string `json:"display_name"`
					Password    string `json:"password"`
					DeviceName  string `json:"device_name"`
				}
				if !decode(w, r, &in) {
					return
				}
				u, tok, err := s.accounts.Register(r.Context(), in.Invite, in.Username, in.DisplayName, in.Password,
					deviceName(r, in.DeviceName), r.UserAgent(), s.clientIP(r))
				if err != nil {
					s.handleServiceErr(w, r, err)
					return
				}
				s.setSessionCookie(w, r, tok)
				writeJSON(w, http.StatusCreated, map[string]any{"user": s.userView(u)})
			}),
		},
		{
			Method: "POST", Path: "/api/v1/login", Auth: "keine", Since: "M1",
			Summary: "Meldet mit Benutzername und Passwort an (setzt das Sitzungs-Cookie). Nach 10 Fehlversuchen in 10 Minuten je Benutzername und je Adresse Sperre (HTTP 429, Kopfzeile Retry-After).",
			handler: s.public(func(w http.ResponseWriter, r *http.Request) {
				var in struct {
					Username   string `json:"username"`
					Password   string `json:"password"`
					DeviceName string `json:"device_name"`
				}
				if !decode(w, r, &in) {
					return
				}
				u, tok, err := s.accounts.Login(r.Context(), in.Username, in.Password, deviceName(r, in.DeviceName), r.UserAgent(), s.clientIP(r))
				if err != nil {
					s.handleServiceErr(w, r, err)
					return
				}
				s.setSessionCookie(w, r, tok)
				writeJSON(w, http.StatusOK, map[string]any{"user": s.userView(u)})
			}),
		},
		{
			Method: "POST", Path: "/api/v1/logout", Auth: "Sitzung", Since: "M1",
			Summary: "Beendet die aktuelle Sitzung sofort und löscht das Cookie.",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				if err := s.accounts.RevokeSession(r.Context(), userFrom(r).ID, sessionFrom(r).ID); err != nil {
					s.handleServiceErr(w, r, err)
					return
				}
				s.clearSessionCookie(w, r)
				w.WriteHeader(http.StatusNoContent)
			}),
		},
		{
			Method: "GET", Path: "/api/v1/me", Auth: "Sitzung", Since: "M1",
			Summary: "Liefert das angemeldete Konto. Der Client nutzt das beim Start, um zu erfahren, ob eine Anmeldung besteht.",
			handler: s.auth(false, func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, http.StatusOK, map[string]any{"user": s.userView(userFrom(r))})
			}),
		},
		{
			Method: "GET", Path: "/api/v1/sessions", Auth: "Sitzung", Since: "M1",
			Summary: "Listet die angemeldeten Geräte des Kontos.",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				list, err := s.accounts.ListSessions(r.Context(), userFrom(r).ID)
				if err != nil {
					s.handleServiceErr(w, r, err)
					return
				}
				cur := sessionFrom(r).ID
				out := make([]sessionJSON, 0, len(list))
				for _, x := range list {
					out = append(out, sessionJSON{x.ID, x.DeviceName, x.UserAgent, x.CreatedAt, x.LastSeenAt, x.ID == cur})
				}
				writeJSON(w, http.StatusOK, map[string]any{"sessions": out})
			}),
		},
		{
			Method: "DELETE", Path: "/api/v1/sessions/{id}", Auth: "Sitzung", Since: "M1",
			Summary: "Meldet ein eigenes Gerät ab. Wirkt sofort. Fremde Sitzungen lassen sich nicht beenden (404).",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
				if err != nil {
					writeErr(w, http.StatusNotFound, "not_found", "Nicht gefunden.")
					return
				}
				if err := s.accounts.RevokeSession(r.Context(), userFrom(r).ID, id); err != nil {
					s.handleServiceErr(w, r, err)
					return
				}
				if id == sessionFrom(r).ID {
					s.clearSessionCookie(w, r)
				}
				w.WriteHeader(http.StatusNoContent)
			}),
		},
		{
			Method: "POST", Path: "/api/v1/password", Auth: "Sitzung", Since: "M1",
			Summary: "Ändert das Passwort. Alle anderen Geräte werden dabei abgemeldet. Optional `backup_wrap: {salt, wrapped, kdf_m, kdf_t, kdf_p}` (M2 S5, Vertrag Abschnitt 4a): Der Client packt den Sicherungsschlüssel mit dem neuen Passwort neu ein und schickt die Einpackung mit; Passwort und Einpackung werden in einer Transaktion geschrieben.",
			handler: s.authHuman(false, func(w http.ResponseWriter, r *http.Request) {
				var in struct {
					Current    string `json:"current_password"`
					New        string `json:"new_password"`
					BackupWrap *struct {
						Salt    string `json:"salt"`
						Wrapped string `json:"wrapped"`
						KDFM    int32  `json:"kdf_m"`
						KDFT    int32  `json:"kdf_t"`
						KDFP    int32  `json:"kdf_p"`
					} `json:"backup_wrap,omitempty"`
				}
				if !decode(w, r, &in) {
					return
				}
				var wrap *e2e.PutBackupWrapInput
				if in.BackupWrap != nil {
					salt, ok1 := decodeB64(in.BackupWrap.Salt)
					wrapped, ok2 := decodeB64(in.BackupWrap.Wrapped)
					if !ok1 || !ok2 {
						writeJSON(w, http.StatusBadRequest, map[string]any{"error": apiError{Code: "invalid_input", Message: "backup_wrap.salt/wrapped lassen sich nicht als base64url lesen.", Field: "backup_wrap"}})
						return
					}
					wrap = &e2e.PutBackupWrapInput{Kind: "password", Salt: salt, Wrapped: wrapped, KDFMemory: in.BackupWrap.KDFM, KDFTime: in.BackupWrap.KDFT, KDFParts: in.BackupWrap.KDFP}
				}
				if err := s.accounts.ChangePassword(r.Context(), userFrom(r).ID, in.Current, in.New, sessionFrom(r).ID, wrap); err != nil {
					if ie, ok := asE2EInput(err); ok {
						writeInputErr(w, accounts.ErrInput{Field: ie.Field, Msg: ie.Msg})
						return
					}
					s.handleServiceErr(w, r, err)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}),
		},
		{
			Method: "GET", Path: "/api/v1/invites", Auth: "Sitzung, Rolle Besitzer", Since: "M1",
			Summary: "Listet alle Einladungen mit Zustand (offen, verbraucht, abgelaufen, zurückgezogen). Die Token selbst sind nicht abrufbar.",
			handler: s.auth(true, func(w http.ResponseWriter, r *http.Request) {
				list, err := s.accounts.ListInvites(r.Context())
				if err != nil {
					s.handleServiceErr(w, r, err)
					return
				}
				out := make([]inviteJSON, 0, len(list))
				for _, i := range list {
					out = append(out, inviteView(i))
				}
				writeJSON(w, http.StatusOK, map[string]any{"invites": out})
			}),
		},
		{
			Method: "POST", Path: "/api/v1/invites", Auth: "Sitzung, Rolle Besitzer", Since: "M1",
			Summary: "Erstellt eine Einladung und liefert den Einladungslink genau einmal. Das Token wird nur als Hash gespeichert.",
			handler: s.auth(true, func(w http.ResponseWriter, r *http.Request) {
				var in struct {
					Role    string `json:"role"`
					MaxUses int    `json:"max_uses"`
					Days    int    `json:"days"`
					Note    string `json:"note"`
				}
				if !decode(w, r, &in) {
					return
				}
				if in.Role == "" {
					in.Role = accounts.RoleMember
				}
				uid := userFrom(r).ID
				inv, tok, err := s.accounts.CreateInvite(r.Context(), &uid, in.Role, in.MaxUses, time.Duration(in.Days)*24*time.Hour, in.Note)
				if err != nil {
					s.handleServiceErr(w, r, err)
					return
				}
				writeJSON(w, http.StatusCreated, map[string]any{"invite": inviteView(inv), "link": s.inviteLink(r, tok)})
			}),
		},
		{
			Method: "DELETE", Path: "/api/v1/invites/{id}", Auth: "Sitzung, Rolle Besitzer", Since: "M1",
			Summary: "Zieht eine Einladung zurück. Schon angelegte Konten bleiben bestehen.",
			handler: s.auth(true, func(w http.ResponseWriter, r *http.Request) {
				id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
				if err != nil {
					writeErr(w, http.StatusNotFound, "not_found", "Nicht gefunden.")
					return
				}
				if err := s.accounts.RevokeInvite(r.Context(), id); err != nil {
					s.handleServiceErr(w, r, err)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}),
		},
	}
}
