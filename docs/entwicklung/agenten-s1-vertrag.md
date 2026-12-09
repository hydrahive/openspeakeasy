---
titel: "Vertrag Agenten S1 und Sprachkanäle S2: Agenten-Zugang per API, private Sprachkanäle"
zielgruppe: Entwickler
stand: entwurf
seit: M3
---

# Vertrag Agenten S1 und Sprachkanäle S2

> **Status: Entwurf** – Vertrag vor dem Bau (2026-12-09). Till: „Gruppensprachchats und Agenten-Anbindung per API
> wären wichtig zum Testen, damit wir schon mal in die Richtung gehen, um die Technik zu testen.“

Zwei unabhängige Bahnen. Grundlage für A ist der Entwurf [ADR 0012](../adr/0012-knoten-agenten-verzeichnis.md);
dieser Vertrag legt die erste, kleine Scheibe fest. Für B ist alles in
[M3 S1, Abschnitt 7](m3-s1-vertrag.md#7-privat-später-vorbereitet) vorbereitet.

---

## A. Agenten-Zugang (Agenten S1)

### A0. Was S1 liefert / nicht liefert

- **Ja:** Ein angemeldeter Mensch legt **Agenten** an (z. B. `bot` → Konto `bot_von_till`). Jeder Agent bekommt
  **Schlüssel** (einmal angezeigt, widerrufbar). Mit dem Schlüssel spricht ein Programm **dieselbe REST- und
  WebSocket-Schnittstelle** wie der Web-Client: Räume lesen, Verlauf lesen, Nachrichten senden, Echtzeit-Ereignisse
  empfangen. Agenten sind in der Oberfläche als **Agent** erkennbar. Ein Beispiel-Agent im Repo antwortet auf
  Erwähnungen.
- **Nein (später):** MCP (eigene Scheibe nach Lesen der aktuellen Spezifikation), Agenten in Sprachkanälen oder
  Anrufen, Agenten in Ende-zu-Ende-Räumen (MLS), Bereiche je Schlüssel (nur bestimmte Räume), Agenten anderer
  Server.

### A1. Datenmodell (Migration `0013_agenten.sql`)

```sql
ALTER TABLE users ADD COLUMN kind text NOT NULL DEFAULT 'human' CHECK (kind IN ('human', 'agent'));
ALTER TABLE users ADD COLUMN owner_id bigint REFERENCES users (id) ON DELETE CASCADE;
ALTER TABLE users ADD CONSTRAINT users_agent_owner CHECK ((kind = 'agent') = (owner_id IS NOT NULL));

CREATE TABLE agent_keys (
    id          bigserial   PRIMARY KEY,
    agent_id    bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    label       text        NOT NULL,
    key_hash    bytea       NOT NULL UNIQUE,      -- SHA-256 wie bei Sitzungen (accounts.HashToken)
    created_at  timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    expires_at  timestamptz,                      -- NULL = läuft nicht ab
    revoked_at  timestamptz
);
```

- Ein Agent ist ein **Konto** (`users`) mit `kind = 'agent'`, `role = 'member'` (immer, auch wenn sein Mensch
  Besitzer ist), `owner_id` = sein Mensch, **ohne** benutzbares Passwort (`password_hash` = fester, nie passender
  Wert, z. B. leere Zeichenkette — `Login` lehnt `kind = 'agent'` ausdrücklich ab).
- **Name:** `<agent>_von_<mensch>`. `<agent>`: 2–16 Zeichen `a-z 0-9 -` (kein `_`, kein `.`), am Anfang ein Buchstabe.
  Das Ganze muss die vorhandene Benutzernamen-Regel erfüllen (≤ 32 Zeichen); ist der Mensch-Name zu lang, schlägt das
  Anlegen mit `400 invalid_input` (Feld `name`) fehl.
- **Vortäuschen verhindern:** Ab jetzt darf **kein Mensch** einen Benutzernamen mit `_von_` haben
  (`ValidateUsername` für Registrierung und Einrichtung). Bestehende Konten bleiben, wie sie sind.
- **Grenze:** höchstens 10 Agenten je Mensch, höchstens 5 aktive Schlüssel je Agent.
- **Sperren:** Ist der Mensch gesperrt (`disabled_at`), gilt jeder seiner Agenten als gesperrt (Prüfung bei jeder
  Anfrage, wie bei Sitzungen). Ein Agent kann zusätzlich selbst gesperrt werden (gleiche Spalte `disabled_at`).

### A2. Schlüssel und Anmeldung

- Schlüssel = `ose_` + 43 Zeichen base64url (256 Bit Zufall). Gespeichert nur der Hash. Antwort beim Anlegen
  enthält ihn **einmal**.
- Anfrage mit Kopf `Authorization: Bearer ose_…`. **Gilt nicht zusammen mit einem Cookie** (beides → `400
  ambiguous_auth`). Bearer-Anfragen brauchen **keine** Origin-Prüfung (der Browser sendet den Kopf nie von selbst),
  `sameOrigin` bleibt für Cookie-Anfragen unverändert.
- `s.auth` erkennt Bearer, prüft Schlüssel (nicht widerrufen, nicht abgelaufen), Agent nicht gesperrt, Mensch nicht
  gesperrt; setzt `last_used_at` höchstens alle 5 Minuten. Im Kontext steht der **Agent als Nutzer** und eine
  Pseudo-Sitzung mit `SessionID = 0`, `KeyID` = Schlüssel-ID (für Protokoll und Widerruf).
- **WebSocket** `GET /api/v1/ws`: dieselbe Bearer-Anmeldung (Programme setzen den Kopf beim Verbindungsaufbau).
  `requireSessionAlive`/`sessionAlive` prüfen bei Bearer den **Schlüssel** neu statt der Sitzung (Widerruf wirkt
  sofort auf offene Verbindungen, wie Abmelden bei Sitzungen).
- Fehlercodes: `401 unauthenticated` (unbekannt/widerrufen/abgelaufen — nicht unterscheiden), `403
  account_disabled` gibt es nicht extra (auch 401).

### A3. Rechte (`rights.Can`)

`Subject` bekommt `Agent bool`. Für Agenten gilt zusätzlich zu den normalen Regeln:

| Aktion | Agent |
|---|---|
| `room.read`, `room.send`, `message.edit` (eigene), `attachment.*` | wie Mitglied: Community-Räume ja, private nur als Mitglied |
| `message.delete` | eigene, UND der Mensch (`owner_id`) darf die Nachrichten seines Agenten löschen (Nachtrag „agent-loeschen“: `rights.Resource.AuthorIsOwnAgent`); bearbeiten bleibt ausschließlich dem Verfasser selbst vorbehalten |
| `dm.create` | **nein** in S1 (Spam-Kanal; ein Mensch kann eine DM mit dem Agenten beginnen — das ist erlaubt) |
| `user.list` | ja (Erwähnungen auflösen) |
| `room.create`, `room.manage`, Einladungen, Verwaltung, Passwort, Sitzungen, Schlüssel | **nein** (auch nicht, wenn der Mensch Besitzer ist) |
| `call.start/answer`, `voice.connect/speak` | **nein** in S1 |
| E2E-Routen (`/api/v1/e2e/...`), `mls`-Nachrichten | **nein** (`403 agent_not_allowed`); ein Agent sendet in einen `mls_enabled`-Raum → `403` |

Neuer stabiler Grund: `agent_not_allowed`. **Jede** bestehende Route ist für Agenten einzuordnen; der Test T3
(`TestAuthRequiredAndRolesEverywhere`) bekommt eine dritte Spalte „Agent erlaubt?“ und bricht bei neuen Routen ohne
Einordnung.

### A4. Schnittstellen (neu)

| Route | Wer | Inhalt |
|---|---|---|
| `GET /api/v1/agents` | Mensch (Sitzung) | eigene Agenten mit Schlüsseln (ohne Klartext): `{agents: [{id, username, display_name, created_at, disabled, keys: [{id, label, created_at, last_used_at, expires_at}]}]}` |
| `POST /api/v1/agents` | Mensch | `{name, display_name}` → `201 {agent}`; Fehler `invalid_input` (Feld `name`), `name_taken`, `too_many_agents` |
| `DELETE /api/v1/agents/{id}` | Mensch (nur eigene) | Agent löschen (Konto + Schlüssel; seine Nachrichten bleiben mit Name) |
| `POST /api/v1/agents/{id}/keys` | Mensch (nur eigene) | `{label, expires_in_days?}` → `201 {key: {id, label, …}, secret: "ose_…"}` (Klartext nur hier) |
| `DELETE /api/v1/agents/{id}/keys/{key_id}` | Mensch (nur eigene) | Schlüssel widerrufen |
| `GET /api/v1/admin/agents` | Besitzer | alle Agenten mit Mensch; `POST …/admin/agents/{id}/disable` und `…/enable` |

Fremde Agenten-IDs → `404 not_found` (nicht verraten, dass es sie gibt). Agenten selbst dürfen keine dieser Routen.

**Kennzeichnung:** `GET /api/v1/me`, `GET /api/v1/users`, `GET /rooms/{room}/members` und das `ready` der WS
liefern zusätzlich `kind: "human" | "agent"` und bei Agenten `owner: "<username>"`. Ereignisse bleiben unverändert
(`sender` ist die Kennung; Clients schlagen `kind` über die Mitglieder-/Konto-Liste nach).

**Drosselung:** Agenten nutzen dieselben Ratenbegrenzer wie Menschen (je Konto). Keine Sonderregel in S1.

### A5. Web-Client

- Menü der Nutzerleiste → **Agenten** (`#/agenten`): Liste eigener Agenten, „Agent anlegen“ (Name, Anzeigename),
  je Agent Schlüssel anlegen (Bezeichnung, optional Ablauf in Tagen) → Schlüssel **einmal** anzeigen mit „Kopieren“,
  widerrufen, Agent löschen (mit Rückfrage).
- Agenten erscheinen in Mitgliederliste, Nutzerkarte, Nachrichten und Erwähnungsauswahl mit Abzeichen **Agent**
  (und „von <mensch>“ in der Nutzerkarte).
- Besitzer: `#/verwaltung` zeigt Agenten in einer eigenen Tabelle (Mensch, Sperren/Entsperren).

### A6. Beispiel-Agent

`tools/agent-echo/` (Go, nur Standardbibliothek + vorhandenes WebSocket-Modul): liest `SPEAKEASY_URL` und
`SPEAKEASY_AGENT_KEY` aus der Umgebung, verbindet per WS, abonniert alle lesbaren Räume, antwortet auf jede Nachricht,
die ihn erwähnt, im selben Raum (Faden) mit „Hallo @<absender>, ich bin <agent> und habe gelesen: <ersten 80
Zeichen>“. Eigene Nachrichten ignoriert er. README im Ordner mit drei Zeilen Anleitung.

### A7. Abnahme

**Go:** Agent anlegen (Name, `_von_`, Grenzen, Kollision); Mensch kann nicht `x_von_y` registrieren; Login als Agent
unmöglich; Schlüssel einmal, nur Hash in DB; Bearer gilt für REST und WS; Bearer + Cookie → 400; widerrufener /
abgelaufener Schlüssel → 401, offene WS wird geschlossen; Mensch gesperrt → Agent 401; T3 mit Agenten-Spalte über
**alle** Routen; Agent darf nicht: Raum anlegen, Einladung, DM beginnen, Anruf, Sprachkanal, E2E, Schlüssel
verwalten; Agent darf: Community-Raum lesen/senden, privaten Raum nur als Mitglied; fremde Agenten → 404.
**Vitest:** Agenten-Seite (Schlüssel einmal sichtbar, Widerruf), Abzeichen.
**Playwright:** Mensch legt Agent + Schlüssel an; ein Node-Skript im Test (WS mit Bearer) liest eine Erwähnung und
antwortet; Mensch sieht die Antwort mit Abzeichen „Agent“; Schlüssel widerrufen → Skript fliegt raus.

---

## B. Private Sprachkanäle (Sprachkanäle S2)

- `POST /api/v1/rooms` mit `kind: "voice"` erlaubt jetzt auch `visibility: "private"` (nicht `e2e: true`: Ton ist
  ohnehin nicht E2E). Wer anlegt, ist Mitglied (wie bei privaten Räumen).
- Mitglieder verwalten: vorhandene Routen `PUT/DELETE /rooms/{room}/members/{username}` (Besitzer) und `POST
  /rooms/{room}/leave` gelten unverändert auch für private Sprachkanäle.
- Sichtbarkeit: `GET /rooms` liefert private Sprachkanäle nur an Mitglieder; `voice_participants` nur an
  Verbindungen mit `RoomRead` (schon so gebaut). `voice_join` ohne Mitgliedschaft → `forbidden`.
- **Entfernen während des Gesprächs:** Wird ein Mitglied entfernt oder verlässt den Raum, während es im Kanal ist,
  wirft der Server es sofort aus dem Kanal (voice.Manager.Leave + Medien-Teilnehmer schließen) und schickt ihm
  `voice_participants` ohne sich selbst; der Client räumt dann auf (Sprachleiste weg, Hinweis „Du wurdest aus dem
  Kanal entfernt.“).
- **Client:** Dialog „Sprachkanal anlegen“ bekommt die Wahl offen/privat (wie bei Räumen). Bei privaten
  Sprachkanälen Schloss-Symbol in der Seitenleiste. Mitglieder verwalten: Klick auf das Zahnrad neben dem Kanal
  (nur Besitzer) öffnet dieselbe Mitgliederverwaltung wie bei privaten Räumen (Komponente wiederverwenden).
- **Abnahme Go:** privat anlegen; Nicht-Mitglied sieht ihn nicht, `voice_join` → forbidden, bekommt kein
  `voice_participants`; Mitglied entfernen während des Gesprächs → aus Kanal und Medien geworfen.
  **Playwright:** A legt privaten Kanal an, fügt B hinzu; C sieht ihn nicht; A und B hören sich; A entfernt B → B
  fliegt raus.

---

## C. Schnitt in Aufträge

| Teil | Inhalt | Dateien |
|---|---|---|
| **A Backend** | Migration 0013, accounts (Agenten, Schlüssel, `_von_`-Sperre), auth (Bearer), rights (Agent), Routen A4, Kennzeichnung, WS-Prüfung, T3-Erweiterung, Go-Tests, Beispiel-Agent | `internal/accounts`, `internal/rights`, `internal/httpapi`, `tools/agent-echo` |
| **A Frontend** | `#/agenten`, Abzeichen, Verwaltung, Vitest, Playwright, Handbuch | `clients/web` |
| **B** | private Sprachkanäle Server + Client + Tests + Handbuch | `internal/rooms`, `internal/httpapi/ws_voice.go`, `clients/web/src/pages/rooms/Sidebar.tsx`, `voice/` |

A Backend und B laufen **parallel**. B fasst in `internal/httpapi` nur `ws_voice.go`, `rooms.go` (die Stelle beim
Entfernen von Mitgliedern) an; A Backend nicht. A Frontend startet nach dem Merge von A Backend.
