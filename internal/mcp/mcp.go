// Package mcp ist ein kleiner MCP-Server (Model Context Protocol) für Agenten (Vertrag
// docs/entwicklung/mcp-s1-vertrag.md). Handle ist eine reine Funktion: Sie bekommt Kopfzeilen,
// Rumpf und ein Backend, kennt aber kein HTTP (keine Cookies, keine Origin-Prüfung, keine
// Anmeldung) — das macht internal/httpapi/mcp.go. Keine neue Abhängigkeit: JSON-RPC ist klein,
// encoding/json reicht (Vertrag Abschnitt 4).
package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"openspeakeasy/internal/buildinfo"
)

// Protokollversionen (Vertrag Abschnitt 0): 2026-07-28 ist die aktuelle, zustandslose Revision;
// 2025-11-25/2025-06-18 sind der Handshake-Altpfad (initialize/notifications/initialized).
const (
	VersionCurrent = "2026-07-28"
	VersionOld1    = "2025-11-25"
	VersionOld2    = "2025-06-18"
)

// SupportedVersions ist die Liste, die bei einer unbekannten Version mitgeschickt wird
// (data.supported, Vertrag Abschnitt 2).
var SupportedVersions = []string{VersionCurrent, VersionOld1, VersionOld2}

func isSupportedOld(v string) bool { return v == VersionOld1 || v == VersionOld2 }
func isSupported(v string) bool    { return v == VersionCurrent || isSupportedOld(v) }

// serverName ist der Name, den serverInfo/_meta ausweisen (Vertrag Abschnitt 3: "serverInfo:
// {name: \"openspeakeasy\", version}").
const serverName = "openspeakeasy"

func serverInfo() map[string]any {
	return map[string]any{"name": serverName, "version": buildinfo.Version}
}

// rpcError ist ein JSON-RPC-Fehlerobjekt.
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// rpcResponse ist eine JSON-RPC-Antwort (Erfolg oder Fehler, nie beides).
type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// result baut eine erfolgreiche Antwort (immer 200).
func result(id json.RawMessage, res any) (int, []byte, http.Header) {
	b, _ := json.Marshal(rpcResponse{JSONRPC: "2.0", ID: id, Result: res})
	return http.StatusOK, b, nil
}

// protocolError baut eine JSON-RPC-Fehlerantwort mit dem gegebenen HTTP-Status.
func protocolError(id json.RawMessage, status, code int, msg string, data any) (int, []byte, http.Header) {
	b, _ := json.Marshal(rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: msg, Data: data}})
	return status, b, nil
}

// TransportError baut eine JSON-RPC-Fehlerantwort ohne id (Vertrag Abschnitt 2: Anmeldefehler,
// zu großer Rumpf) — für internal/httpapi, das diese Fälle vor Handle selbst erkennt (Anmeldung,
// Rumpfgröße sind HTTP-Belange, kein JSON-RPC-Methodenaufruf).
func TransportError(status, code int, msg string) (int, []byte) {
	b, _ := json.Marshal(rpcResponse{JSONRPC: "2.0", ID: nil, Error: &rpcError{Code: code, Message: msg}})
	return status, b
}

// decodeMcpName dekodiert den Kopf Mcp-Name: entweder der Werkzeugname selbst oder, wenn er
// Zeichen außerhalb des für Kopfzeilen sicheren Bereichs enthalten müsste, die Sentinel-Form
// "=?base64?<b64>?=" (Vertrag Bekannt: "Base64-Sentinel =?base64?…?= dekodieren").
func decodeMcpName(h string) string {
	if h == "" {
		return ""
	}
	const prefix, suffix = "=?base64?", "?="
	if strings.HasPrefix(h, prefix) && strings.HasSuffix(h, suffix) {
		enc := h[len(prefix) : len(h)-len(suffix)]
		b, err := base64.StdEncoding.DecodeString(enc)
		if err != nil {
			return ""
		}
		return string(b)
	}
	return h
}

func stringField(m map[string]json.RawMessage, key string) string {
	raw, ok := m[key]
	if !ok {
		return ""
	}
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

func objectField(m map[string]json.RawMessage, key string) map[string]json.RawMessage {
	raw, ok := m[key]
	if !ok {
		return nil
	}
	var o map[string]json.RawMessage
	if json.Unmarshal(raw, &o) != nil {
		return nil
	}
	return o
}

// metaProtocolVersion liest params._meta["io.modelcontextprotocol/protocolVersion"].
func metaProtocolVersion(params map[string]json.RawMessage) string {
	meta := objectField(params, "_meta")
	if meta == nil {
		return ""
	}
	return stringField(meta, "io.modelcontextprotocol/protocolVersion")
}

// Handle verarbeitet eine einzelne JSON-RPC-Anfrage (Streamable HTTP 2026-07-28 plus Handshake
// 2025-11-25/2025-06-18, Vertrag Abschnitt 0/2). Reine Funktion: kein HTTP-Zustand, keine
// Anmeldung — backend ist bereits der richtige Actor (Agent). ctx geht nur an backend durch.
func Handle(ctx context.Context, headers http.Header, body []byte, backend Backend) (status int, respBody []byte, extraHeaders http.Header) {
	if len(body) == 0 {
		return protocolError(nil, http.StatusBadRequest, -32700, "Parse error: der Rumpf ist leer.", nil)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return protocolError(nil, http.StatusBadRequest, -32700, "Parse error: kein gültiges JSON.", nil)
	}
	idRaw, hasID := raw["id"]
	var id json.RawMessage
	if hasID {
		id = idRaw
	}
	jsonrpcVersion := stringField(raw, "jsonrpc")
	method := stringField(raw, "method")
	if jsonrpcVersion != "2.0" || method == "" {
		return protocolError(id, http.StatusBadRequest, -32600, `Invalid Request: "jsonrpc" muss "2.0" sein und "method" angeben.`, nil)
	}
	var params map[string]json.RawMessage
	if pr, ok := raw["params"]; ok && len(pr) > 0 && string(pr) != "null" {
		if err := json.Unmarshal(pr, &params); err != nil {
			return protocolError(id, http.StatusBadRequest, -32600, `Invalid Request: "params" muss ein Objekt sein.`, nil)
		}
	}

	// Eine Benachrichtigung (kein "id"-Feld, JSON-RPC 2.0) bekommt immer 202 ohne Rumpf — das
	// deckt notifications/initialized (Altpfad) genauso ab wie jede andere Benachrichtigung.
	if !hasID {
		return http.StatusAccepted, nil, nil
	}

	if method == "initialize" {
		return handleInitialize(id, params)
	}

	headerVersion := headers.Get("Mcp-Protocol-Version")
	if headerVersion == "" {
		return protocolError(id, http.StatusBadRequest, -32020, "HeaderMismatch: Der Kopf Mcp-Protocol-Version fehlt.", nil)
	}
	if !isSupported(headerVersion) {
		return protocolError(id, http.StatusBadRequest, -32022, "UnsupportedProtocolVersion: Diese Version wird nicht unterstützt.", map[string]any{"supported": SupportedVersions})
	}
	if headerVersion == VersionCurrent {
		if headers.Get("Mcp-Method") != method {
			return protocolError(id, http.StatusBadRequest, -32020, "HeaderMismatch: Der Kopf Mcp-Method passt nicht zu method.", nil)
		}
		if metaProtocolVersion(params) != headerVersion {
			return protocolError(id, http.StatusBadRequest, -32020, "HeaderMismatch: Mcp-Protocol-Version passt nicht zu params._meta.", nil)
		}
		if method == "tools/call" {
			name := stringField(params, "name")
			headerName := decodeMcpName(headers.Get("Mcp-Name"))
			if headerName == "" || headerName != name {
				return protocolError(id, http.StatusBadRequest, -32020, "HeaderMismatch: Der Kopf Mcp-Name passt nicht zu params.name.", nil)
			}
		}
	}
	// Altpfad (2025-11-25/2025-06-18): Mcp-Method/Mcp-Name sind dort nicht Pflicht, _meta ohne
	// Version ist erlaubt (Vertrag Abschnitt 2) — keine weitere Prüfung nötig.

	switch method {
	case "server/discover":
		return result(id, discoverResult())
	case "tools/list":
		return result(id, toolsListResult())
	case "tools/call":
		return handleToolsCall(ctx, id, params, backend)
	default:
		return protocolError(id, http.StatusNotFound, -32601, fmt.Sprintf("Method not found: %q.", method), nil)
	}
}

// handleInitialize behandelt den Handshake-Altpfad (Vertrag Abschnitt 0/2): Der Client schickt die
// gewünschte Version in params.protocolVersion; kennt der Server sie (2025-11-25/2025-06-18),
// bekommt er sie unverändert zurück. Sonst antwortet er laut Lebenszyklus der Altrevisionen mit
// einer eigenen unterstützten Version (der neuesten Handshake-Version) — der Client entscheidet, ob er
// damit weitermacht. Ein Fehler wäre dort nicht vorgesehen.
func handleInitialize(id json.RawMessage, params map[string]json.RawMessage) (int, []byte, http.Header) {
	version := stringField(params, "protocolVersion")
	if !isSupportedOld(version) {
		version = VersionOld1
	}
	return result(id, map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{}},
		"serverInfo":      serverInfo(),
	})
}

// discoverResult ist das Ergebnis von server/discover (Vertrag Abschnitt 3).
func discoverResult() map[string]any {
	return map[string]any{
		"resultType":        "complete",
		"supportedVersions": []string{VersionCurrent},
		"capabilities":      map[string]any{"tools": map[string]any{}},
		"_meta":             map[string]any{"io.modelcontextprotocol/serverInfo": serverInfo()},
		"instructions":      "Dieser Server bietet Werkzeuge, um Räume zu lesen, Nachrichten zu lesen und zu senden und Konten zu suchen.",
		"ttlMs":             3600000,
		"cacheScope":        "private",
	}
}
