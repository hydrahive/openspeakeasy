---
titel: "Vertrag MCP S1: OpenSpeakeasy als MCP-Server für Agenten"
zielgruppe: Entwickler
stand: entwurf
seit: M3
---

# Vertrag MCP S1: OpenSpeakeasy als MCP-Server

> **Status: Entwurf** – Vertrag vor dem Bau (2026-12-09). Grundlage: [Agenten S1](agenten-s1-vertrag.md) (Konten,
> Schlüssel, Rechte – gebaut), Entwurf [ADR 0012](../adr/0012-knoten-agenten-verzeichnis.md) („MCP als Teil von
> speakeasyd, derselbe Agenten-Schlüssel“).

## 0. Grundlage: gelesene Spezifikation

Gelesen am 2026-12-09 auf der offiziellen Seite des Model Context Protocol (Quelle, nicht im Repo gespiegelt):

- **Aktuelle Revision: `2026-07-28`** (Seite „Versioning“: „The current protocol version is 2026-07-28“).
- Gegenüber `2025-11-25` grundlegend geändert (Changelog 2026-07-28): **zustandslos** – kein `initialize`-Handshake,
  keine `Mcp-Session-Id`, kein GET-Stream. Jede Anfrage trägt Version und Client-Fähigkeiten in
  `params._meta` (`io.modelcontextprotocol/protocolVersion`, `…/clientCapabilities`, `…/clientInfo`).
  `server/discover` ist Pflicht. Alle Ergebnisse tragen `resultType` (`"complete"`).
- **Streamable HTTP 2026-07-28:** ein Endpunkt, nur `POST`; Antwort `application/json` (oder SSE je Anfrage);
  Pflicht-Kopfzeilen `MCP-Protocol-Version`, `Mcp-Method`, bei `tools/call` `Mcp-Name`; Kopf und Rumpf müssen
  übereinstimmen, sonst `400` mit JSON-RPC-Fehler `-32020` (HeaderMismatch); unbekannte Version `400`
  UnsupportedProtocolVersionError (`-32022`) mit Liste der unterstützten Versionen; unbekannte Methode `404` mit
  `-32601`; `Origin` prüfen (ungültig → `403`); `GET`/`DELETE` → `405`.
- Werkzeuge (`server/tools`): `tools/list` (deterministische Reihenfolge, `ttlMs`/`cacheScope` Pflicht),
  `tools/call` → `content[]` + optional `structuredContent`; fachliche Fehler als `isError: true` im Ergebnis,
  Protokollfehler als JSON-RPC-Fehler (unbekanntes Werkzeug `-32602`).

**Entscheidung:** S1 spricht **`2026-07-28`** (zustandslos, passt zu unserem Bearer-Modell: jede Anfrage einzeln
geprüft) **und zusätzlich den Handshake-Pfad von `2025-11-25` und `2025-06-18`**: Ein Client, der `initialize`
schickt, bekommt die angefragte Version zurück (wenn eine der beiden), danach `notifications/initialized` → `202`,
`tools/list`/`tools/call` wie unten. **Ohne Sitzungen:** Der Server vergibt keine `Mcp-Session-Id` (laut 2025-11-25
optional) und bietet keinen GET-Stream (`405`). Begründung: Welche Revision gängige Clients heute sprechen, kann ich
nicht belegen; der Altpfad kostet wenig und vermeidet, dass der erste echte Test an der Version scheitert. Ältere
Revisionen (`2025-03-26`, HTTP+SSE `2024-11-05`) nicht.

## 1. Was S1 liefert / nicht liefert

- **Ja:** Endpunkt `POST /mcp` in `speakeasyd`, Anmeldung mit dem **Agenten-Schlüssel** (`Authorization: Bearer
  ose_…`). Methoden `server/discover`, `tools/list`, `tools/call`. Werkzeuge zum Lesen und Schreiben in Räumen (Abschnitt
  3). Ein Werkzeug darf nie mehr als die REST-Schnittstelle: Es ruft dieselben Dienste (`rooms.Service` mit dem
  Agenten als `Actor`), Rechte über `rights.Can`.
- **Nein (später):** SSE-Antworten, `subscriptions/listen` (Live-Ereignisse – Agenten nutzen dafür den WebSocket),
  Ressourcen, Prompts, MRTR/Elicitation, stdio-Transport, Sitzungen der Altrevisionen, OAuth (Agenten-Schlüssel reichen:
  Sie sind an einen Menschen gebunden und widerrufbar).
- Menschen (Cookie) nutzen `/mcp` **nicht**: Cookie-Anfragen → `401` (MCP ist für Programme).

## 2. Transport

| Anfrage | Antwort |
|---|---|
| `POST /mcp` mit gültigem Bearer, Kopfzeilen passend, Rumpf JSON-RPC-Anfrage | `200 application/json` mit JSON-RPC-Antwort |
| ohne/ungültigen Schlüssel | `401` (JSON-RPC-Fehler ohne `id`, Text „Agenten-Schlüssel fehlt oder ist ungültig“), Kopf `WWW-Authenticate: Bearer` |
| Cookie (auch zusammen mit Bearer) | `401` bzw. `400 ambiguous_auth` wie bei REST |
| `Origin` vorhanden und ≠ öffentliche Adresse | `403` |
| fehlende/abweichende Kopfzeilen | `400`, Fehler `-32020` |
| Version unbekannt (Kopf oder `_meta`) | `400`, Fehler `-32022`, `data: {supported: ["2026-07-28", "2025-11-25", "2025-06-18"]}` |
| Altpfad: `initialize` mit `protocolVersion` 2025-11-25/2025-06-18 | `200`, Ergebnis mit dieser Version, `capabilities: {tools: {}}`, `serverInfo`; keine `Mcp-Session-Id` |
| Altpfad: Folgeanfragen | `MCP-Protocol-Version`-Kopf mit der Altversion; `Mcp-Method`/`Mcp-Name` dort **nicht** Pflicht; `_meta` ohne Version erlaubt |
| JSON-RPC-Benachrichtigung (ohne `id`) | `202` ohne Rumpf |
| unbekannte Methode | `404`, Fehler `-32601` |
| `GET` / `DELETE` | `405` |
| Rumpf > 256 KiB oder kein JSON | `400`, Fehler `-32700`/`-32600` |

Ratenbegrenzung: derselbe Begrenzer wie Nachrichten je Konto für schreibende Werkzeuge; zusätzlich höchstens 20
MCP-Anfragen/s je Schlüssel (`429` mit `Retry-After`).

## 3. Werkzeuge (`tools/list`, feste Reihenfolge)

| Name | Eingabe | Ergebnis (`structuredContent`) |
|---|---|---|
| `list_rooms` | – | `{rooms: [{room_id, name, kind, visibility, unread, mentions}]}` (nur lesbare, keine Sprachkanäle, keine MLS-Räume) |
| `read_messages` | `room_id`, optional `limit` (1–100, Standard 30), `before_seq` | `{messages: [{seq, event_id, sender, sender_kind, body, thread_root, mentions, ts}], has_more}` (älteste zuerst; nur `chat.message.v1`, Bearbeitungen eingerechnet, gelöschte weggelassen); `mentions` (Benutzernamen) nur, wenn die Nachricht welche hat |
| `send_message` | `room_id`, `body` (1–16384 Bytes), optional `thread_root`, `mentions` (Benutzernamen) | `{event_id, seq}` |
| `delete_message` | `room_id`, `event_id` | `{event_id}`; löscht nur **eigene** Nachrichten des Agenten (`chat.delete.v1`, sonst `forbidden`/`not_found`); Begrenzer wie `send_message` |
| `search_users` | optional `query`, `room_id` | `{users: [{username, display_name, kind}]}` Ohne `query` liefert es alle Konten bis zur Grenze – gewollt, dasselbe Recht `user.list` wie bei jedem Menschen (ADR 0006). |
| `whoami` | – | `{username, display_name, owner, server_name}` |

Jedes Ergebnis hat zusätzlich einen `text`-Inhalt (kurze lesbare Zusammenfassung bzw. das JSON), wie die Spezifikation
für Abwärtsverträglichkeit empfiehlt. Fachliche Fehler (kein Zugriff, Raum unbekannt, MLS-Raum, Drosselung) kommen als
`isError: true` mit deutschem Text und dem stabilen Code der REST-Schnittstelle (`forbidden`, `not_found`,
`agent_not_allowed`, `rate_limited`). `tools/list` gilt mit `ttlMs: 3600000`, `cacheScope: "private"`.

`server/discover` → `supportedVersions: ["2026-07-28"]`, `capabilities: {tools: {}}`, `_meta.serverInfo:
{name: "openspeakeasy", version}`, `instructions` (ein kurzer deutscher Satz, was der Server kann), `ttlMs`,
`cacheScope: "private"`.

## 4. Umsetzung

- Paket `internal/mcp`: JSON-RPC-Hülle, Kopf-/Versionsprüfung, Werkzeug-Tabelle (reine Funktionen gegen eine kleine
  Schnittstelle `Backend` – kein Wissen über HTTP-Cookies).
- `internal/httpapi/mcp.go`: Route `POST /mcp` (Bearer-Anmeldung aus `auth`, Agent als Actor), Adapter `Backend` auf
  `rooms.Service`/`accounts.Service`. Route in T3 eingeordnet (Agent: durch; Mensch per Cookie: 401).
- Keine neue Abhängigkeit (kein MCP-SDK): JSON-RPC ist klein, `encoding/json` reicht. `THIRD_PARTY.md` unverändert.

## 5. Abnahme (Go)

- Transport: alle Zeilen der Tabelle in Abschnitt 2 als Test.
- `server/discover`, `tools/list` (Reihenfolge stabil, Schema gültiges JSON Schema).
- `list_rooms` zeigt offene und eigene private Räume, keine fremden privaten, keine Sprachkanäle, keine MLS-Räume.
- `send_message` + `read_messages`: Nachricht erscheint im Raum (auch über REST/WS für Menschen), Faden und Erwähnung
  funktionieren; MLS-Raum → `isError` `agent_not_allowed`; fremder privater Raum → `isError` `forbidden`/`not_found`.
- Widerrufener Schlüssel → `401`.

## 6. Abnahme (echter Client)

Ein vorhandener MCP-Client (z. B. Tills HydraHive oder ein Kommandozeilen-Client) bindet `https://<server>/mcp` mit dem
Agenten-Schlüssel ein, listet die Werkzeuge und schreibt eine Nachricht. Go-Tests decken beide Pfade (2026-07-28 und
Handshake 2025-11-25) mit Beispielanfragen aus der Spezifikation ab; ob ein bestimmter Client damit klarkommt, zeigt
erst dieser Test.
