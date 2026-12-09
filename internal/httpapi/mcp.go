// MCP S1 (Vertrag docs/entwicklung/mcp-s1-vertrag.md): POST /mcp bietet Agenten denselben Zugriff
// wie die REST-Schnittstelle, über einen kleinen, selbst geschriebenen MCP-Server
// (internal/mcp). Dieses Paket ist nur der HTTP-/Adapter-Teil: Anmeldung, Transport-Fehler vor
// internal/mcp.Handle, und der Backend-Adapter auf rooms.Service/accounts.Service.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"openspeakeasy/internal/accounts"
	"openspeakeasy/internal/events"
	"openspeakeasy/internal/mcp"
	"openspeakeasy/internal/rights"
	"openspeakeasy/internal/rooms"
)

// mcpMaxBodyBytes ist die größte erlaubte Rumpfgröße (Vertrag Abschnitt 2: "Rumpf > 256 KiB ... 400").
const mcpMaxBodyBytes = 256 * 1024

func (s *Server) routesMCP() []Route {
	return []Route{{
		Method: "POST", Path: "/mcp", Auth: "Agenten-Schlüssel (Bearer); kein Cookie", Since: "M3",
		Summary: "MCP-Server (Model Context Protocol, Revision 2026-07-28 plus Handshake-Pfad 2025-11-25/2025-06-18) für Agenten: Werkzeuge `list_rooms`, `read_messages`, `send_message`, `delete_message`, `search_users`, `whoami` über dieselbe REST-Schnittstelle wie ein Mensch (Rechte über rights.Can, Agent als Actor). Ein Mensch per Cookie bekommt 401 (MCP ist für Programme). `GET`/`DELETE /mcp` liefern 405.",
		handler: s.handleMCP,
	}}
}

// handleMCP prüft Anmeldung (nur Bearer; Cookie → 401; beides → 400 ambiguous_auth, wie s.auth),
// Herkunft (Origin vorhanden und ≠ öffentliche Adresse → 403) und Rumpfgröße, bevor internal/mcp
// die eigentliche JSON-RPC-Anfrage verarbeitet. Fehler hier sind HTTP-/Transport-Belange (Vertrag
// Abschnitt 2), kein Methodenaufruf — darum eigene, kleinere Prüfung statt s.auth (das würde bei
// fehlendem Bearer eine normale REST-401-Antwort schreiben, hier aber eine JSON-RPC-Fehlerantwort
// ohne id nötig ist, und Cookie-Anfragen sollen hier IMMER 401 bekommen, nicht nur ohne Bearer).
func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMCPTransportErr(w, http.StatusMethodNotAllowed, -32601, fmt.Sprintf("Method not found: nur POST wird unterstützt (%s).", r.Method))
		return
	}
	if !s.transportAllowed(w, r) {
		return
	}
	if o := r.Header.Get("Origin"); o != "" && o != s.baseURL(r) {
		writeErr(w, http.StatusForbidden, "bad_origin", "Anfrage von einer fremden Herkunft abgelehnt.")
		return
	}
	bearer, isBearer := bearerToken(r)
	_, cookieErr := r.Cookie(s.cookieName(r))
	hasCookie := cookieErr == nil
	if isBearer && hasCookie {
		writeErr(w, http.StatusBadRequest, "ambiguous_auth", "Eine Anfrage darf nicht gleichzeitig ein Bearer-Token und ein Sitzungs-Cookie tragen.")
		return
	}
	if !isBearer {
		// Auch ohne Bearer, aber mit Cookie (ein Mensch): dieselbe 401, MCP ist für Programme
		// (Vertrag Abschnitt 1: "Menschen (Cookie) nutzen /mcp NICHT: Cookie-Anfragen → 401").
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeMCPTransportErr(w, http.StatusUnauthorized, -32000, "Agenten-Schlüssel fehlt oder ist ungültig.")
		return
	}
	u, k, err := s.accounts.AuthenticateKey(r.Context(), bearer)
	if err != nil {
		if errors.Is(err, accounts.ErrNotFound) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeMCPTransportErr(w, http.StatusUnauthorized, -32000, "Agenten-Schlüssel fehlt oder ist ungültig.")
			return
		}
		s.handleServiceErr(w, r, err)
		return
	}
	actor := rooms.Actor{UserID: u.ID, Username: u.Username, Role: u.Role, SessionID: 0, Agent: u.Kind == accounts.KindAgent}
	if rateLimitedMCP(w, s.rates.mcp, u.ID) {
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, mcpMaxBodyBytes+1))
	if err != nil {
		writeMCPTransportErr(w, http.StatusBadRequest, -32700, "Parse error: der Rumpf ließ sich nicht lesen.")
		return
	}
	if len(body) > mcpMaxBodyBytes {
		writeMCPTransportErr(w, http.StatusBadRequest, -32700, "Parse error: der Rumpf ist größer als 256 KiB.")
		return
	}
	backend := &mcpBackend{srv: s, ctx: r.Context(), actor: actor, agentID: u.ID, keyID: k.ID}
	status, respBody, extraHeaders := mcp.Handle(r.Context(), r.Header, body, backend)
	for key, vals := range extraHeaders {
		for _, v := range vals {
			w.Header().Add(key, v)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if len(respBody) > 0 {
		_, _ = w.Write(respBody)
	}
}

// writeMCPTransportErr schreibt eine JSON-RPC-Fehlerantwort ohne id (Transport-Fehler VOR
// internal/mcp.Handle: Anmeldung, Methode, Rumpfgröße — Vertrag Abschnitt 2).
func writeMCPTransportErr(w http.ResponseWriter, status, code int, msg string) {
	s, b := mcp.TransportError(status, code, msg)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(s)
	_, _ = w.Write(b)
}

// rateLimitedMCP wie rateLimitedHTTP, aber mit einer JSON-RPC-Fehlerantwort ohne id (MCP S1,
// Vertrag Abschnitt 2: "zusätzlich höchstens 20 MCP-Anfragen/s je Schlüssel, 429 mit Retry-After").
func rateLimitedMCP(w http.ResponseWriter, rl *rateLimiter, userID int64) bool {
	ok, retryAfter := rl.Allow(userID)
	if ok {
		return false
	}
	w.Header().Set("Retry-After", fmt.Sprintf("%d", int(retryAfter.Seconds())))
	writeMCPTransportErr(w, http.StatusTooManyRequests, -32000, "Zu viele Anfragen in kurzer Zeit. Bitte warte kurz und versuche es erneut.")
	return true
}

// mcpBackend implementiert mcp.Backend über rooms.Service/accounts.Service, mit dem Agenten als
// Actor — dieselben Dienste und Rechte wie die REST-Schnittstelle (Vertrag Abschnitt 1: "Ein
// Werkzeug darf nie mehr als die REST-Schnittstelle").
type mcpBackend struct {
	srv     *Server
	ctx     context.Context
	actor   rooms.Actor
	agentID int64
	keyID   int64
}

func (b *mcpBackend) ListRooms(ctx context.Context) ([]mcp.RoomInfo, error) {
	list, err := b.srv.rooms.List(ctx, b.actor)
	if err != nil {
		return nil, toolErrFromRoomErr(err)
	}
	out := make([]mcp.RoomInfo, 0, len(list))
	for _, r := range list {
		// Vertrag Abschnitt 3: "keine Sprachkanäle, keine MLS-Räume" — list_rooms zeigt nur Räume,
		// die ein Agent über MCP sinnvoll nutzen kann (Senden/Lesen von Text).
		if r.Kind == rights.KindVoice || r.MLSEnabled {
			continue
		}
		out = append(out, mcp.RoomInfo{RoomID: r.RoomID, Name: r.Name, Kind: r.Kind, Visibility: r.Visibility, Unread: r.Unread, Mentions: r.Mentions})
	}
	return out, nil
}

func (b *mcpBackend) ReadMessages(ctx context.Context, roomID string, limit int, beforeSeq int64) ([]mcp.MessageInfo, bool, error) {
	evs, _, err := b.srv.rooms.EventsBefore(ctx, b.actor, roomID, beforeSeq, limit+1)
	if err != nil {
		return nil, false, toolErrFromRoomErr(err)
	}
	hasMore := false
	if len(evs) > limit {
		// EventsBefore liefert aufsteigend (älteste zuerst); die ältesten (am Anfang) sind die, die
		// NICHT mehr ins Ergebnis passen, wenn mehr als limit zurückkamen.
		evs = evs[len(evs)-limit:]
		hasMore = true
	}
	msgs, err := timelineMessages(evs, b.srv.cfg.ServerName)
	if err != nil {
		return nil, false, err
	}
	return msgs, hasMore, nil
}

func (b *mcpBackend) SendMessage(ctx context.Context, roomID, body, threadRoot string, mentions []string) (string, int64, error) {
	if rateLimitedForMCPSend(b.srv.rates.messages, b.agentID) {
		return "", 0, mcp.ToolError{Code: "rate_limited", Msg: "Zu viele Nachrichten in kurzer Zeit. Bitte warte kurz."}
	}
	content := map[string]any{"body": body}
	if threadRoot != "" {
		content["thread_root"] = threadRoot
	}
	if len(mentions) > 0 {
		ids := make([]string, 0, len(mentions))
		for _, m := range mentions {
			ids = append(ids, "@"+strings.ToLower(strings.TrimSpace(m))+":"+b.srv.cfg.ServerName)
		}
		content["mentions"] = ids
	}
	raw, err := json.Marshal(content)
	if err != nil {
		return "", 0, err
	}
	txn, _, err := accounts.NewToken()
	if err != nil {
		return "", 0, err
	}
	ap, err := b.srv.rooms.SendEnc(ctx, b.actor, roomID, rooms.TypeMessage, events.EncClear, raw, txn)
	if err != nil {
		return "", 0, toolErrFromRoomErr(err)
	}
	return ap.Event.EventID, ap.Event.Seq, nil
}

// rateLimitedForMCPSend prüft dieselbe Drosselung wie POST /rooms/{room}/events (Vertrag Abschnitt
// 2: "derselbe Begrenzer wie Nachrichten je Konto für schreibende Werkzeuge"); gilt auch für
// delete_message (Nachtrag „agent-loeschen“: "Es gilt der Begrenzer für schreibende Werkzeuge").
func rateLimitedForMCPSend(rl *rateLimiter, userID int64) bool {
	ok, _ := rl.Allow(userID)
	return !ok
}

// DeleteMessage löscht eine eigene Nachricht des Agenten (chat.delete.v1, Nachtrag
// „agent-loeschen“). rights.Can prüft IsAuthor über denselben Weg wie POST
// /rooms/{room}/events — der Agent kann über dieses Werkzeug NUR seine eigenen Nachrichten
// löschen, nicht die seines Menschen oder fremde (dafür bräuchte er AuthorIsOwnAgent, das nur ein
// Mensch bekommt).
func (b *mcpBackend) DeleteMessage(ctx context.Context, roomID, eventID string) error {
	if rateLimitedForMCPSend(b.srv.rates.messages, b.agentID) {
		return mcp.ToolError{Code: "rate_limited", Msg: "Zu viele Anfragen in kurzer Zeit. Bitte warte kurz."}
	}
	raw, err := json.Marshal(map[string]any{"target": eventID})
	if err != nil {
		return err
	}
	txn, _, err := accounts.NewToken()
	if err != nil {
		return err
	}
	_, err = b.srv.rooms.SendEnc(ctx, b.actor, roomID, rooms.TypeDelete, events.EncClear, raw, txn)
	if err != nil {
		return toolErrFromRoomErr(err)
	}
	return nil
}

func (b *mcpBackend) SearchUsers(ctx context.Context, query, roomID string) ([]mcp.UserInfo, error) {
	hits, err := b.srv.rooms.ListUsers(ctx, b.actor, query, roomID)
	if err != nil {
		return nil, toolErrFromRoomErr(err)
	}
	out := make([]mcp.UserInfo, 0, len(hits))
	for _, h := range hits {
		out = append(out, mcp.UserInfo{Username: h.Username, DisplayName: h.DisplayName, Kind: h.Kind})
	}
	return out, nil
}

func (b *mcpBackend) Whoami(ctx context.Context) (mcp.WhoamiInfo, error) {
	who := mcp.WhoamiInfo{Username: b.actor.Username, ServerName: b.srv.cfg.ServerName}
	u, err := b.srv.accounts.UserByUsername(ctx, b.actor.Username)
	if err != nil {
		return mcp.WhoamiInfo{}, err
	}
	who.DisplayName = u.DisplayName
	if u.Kind == accounts.KindAgent {
		if _, owner, found := strings.Cut(u.Username, "_von_"); found {
			who.Owner = owner
		}
	}
	return who, nil
}

// toolErrFromRoomErr übersetzt einen rooms-Fehler in mcp.ToolError mit demselben stabilen Code wie
// die REST-Schnittstelle (Vertrag Abschnitt 3: "dem stabilen Code der REST-Schnittstelle").
func toolErrFromRoomErr(err error) error {
	var fb rooms.ErrForbidden
	var ie rooms.ErrInput
	switch {
	case errors.As(err, &fb):
		if fb.Reason == rights.ReasonAgentNotAllowed {
			return mcp.ToolError{Code: rights.ReasonAgentNotAllowed, Msg: "Das darf nur ein Mensch, nicht ein Agent."}
		}
		return mcp.ToolError{Code: "forbidden", Msg: "Dafür fehlt dir die Berechtigung."}
	case errors.Is(err, rooms.ErrNotFound):
		return mcp.ToolError{Code: "not_found", Msg: "Diesen Raum gibt es nicht."}
	case errors.Is(err, rooms.ErrUnknown):
		return mcp.ToolError{Code: "user_not_found", Msg: "Dieses Konto gibt es nicht."}
	case errors.As(err, &ie):
		return mcp.ToolError{Code: ie.Code, Msg: ie.Msg}
	default:
		return err
	}
}
