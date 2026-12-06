# Änderungsprotokoll

Format: neueste Version oben. Jede Version nennt, was sich für **Betreiber** und **Nutzer** ändert.
Handbuchseiten, die betroffen sind, werden im selben Eintrag genannt.

## [Unveröffentlicht] – M1 Fundament

### Neu
- **Adresse aus der Anfrage (Host-Modus; [ADR 0007](docs/adr/0007-adresse-aus-der-anfrage.md)):** `SPEAKEASY_PUBLIC_BASE_URL` ist **nicht mehr Pflicht**. Ohne sie gilt die Adresse, unter der der Browser den Server aufruft: derselbe Build läuft in jedem Heimnetz (beliebige IP-Bereiche, IPv6, beliebige Namen) ohne Anpassung, auch wenn sich die IP ändert. Herkunftsprüfung, Cookie, Einladungslinks, `/config` und WebSocket folgen der Anfrage; `Host` wird geprüft (`bad_host`), und ohne `https` gibt es keine Anmeldung (`insecure_transport`). Mit gesetzter Adresse bleibt alles wie bisher. Neue Vorlage `deploy/caddy/Caddyfile.heimnetz.example`. **Für Betreiber:** Wer die Adresse schon gesetzt hat, muss nichts tun.
- **Direktnachrichten, Ungelesen-Zähler, Erwähnungen (M1, Scheibe 4; [ADR 0006](docs/adr/0006-direktnachrichten-ungelesen-erwaehnungen.md)):** Eine Direktnachricht ist ein privater Raum mit genau zwei Konten, einer je Paar; auch ein Besitzer kommt nicht heran. Kontensuche, Lesemarken (steigen nur), serverseitige Zähler für ungelesen und Erwähnungen, live über den Echtzeit-Kanal (`watch_unread` / `unread`) auf allen Geräten, Zahl im Tab-Titel. Erwähnungen mit Auswahl nach @, vom Server geprüft (Person muss im Text stehen und den Raum lesen dürfen). Ein Raum in einem verdeckten Tab gilt nicht als gelesen.
- **Migration 0004:** neue Spalten `rooms.kind`, `rooms.dm_key`, `room_members.joined_seq` und neue Tabellen `read_marks`, `event_mentions`. Neue Schnittstellen `GET /api/v1/users`, `PUT /api/v1/dm/{username}`, `PUT /api/v1/rooms/{room}/read`; `GET /api/v1/rooms` liefert `kind`, `peer`, `unread`, `mentions`. Neue Rechte `dm.create`, `user.list`. Handbuch: [Protokoll](docs/manual/konzepte/protokoll.md), [Web-Client](docs/manual/clients/web.md), [Schnittstellen](docs/manual/server/schnittstellen.md).
- **Betriebsvorlagen (`deploy/`):** Caddy-Vorlage und systemd-Einheit samt Einstellungsvorlage, am Testserver (Ubuntu 26.04, PostgreSQL 18.6, Caddy 2.6.2) geprüft: Anmeldung und Cookie über `https`, Echtzeit über `wss://`, `Origin`-Schutz und Login-Sperre hinter dem Proxy. Handbuch: [Server installieren](docs/manual/server/installation.md), [Server betreiben](docs/manual/server/betrieb.md). Nicht geprüft: öffentliches ACME-Zertifikat, andere Proxys.
- **Bearbeiten, Löschen, Fäden, Codeblöcke und Diff (M1, Scheibe 3; [ADR 0005](docs/adr/0005-loeschen-bearbeiten-threads.md)):** Nur der Verfasser darf eigene Nachrichten bearbeiten (`chat.edit.v1`, der alte Text bleibt abrufbar) und löschen (`chat.delete.v1`, entfernt Text und alle Fassungen wirklich; die Löschung ist selbst ein Ereignis). Antworten in Fäden (eine Ebene) mit Zähler am Ursprung. Codeblöcke mit einfacher Hervorhebung und Kopieren, Diff-Färbung; Darstellung nie als HTML.
- **Ereignis-Hülle geändert:** neue Felder `content_hash`, `content_salt`, `thread_root`, `target`. Die `event_id` wird über `content_hash` statt über den Inhalt gebildet, damit die Kette nach dem Löschen prüfbar bleibt. Neue Schemas `content-chat-edit.v1` und `content-chat-delete.v1`. Handbuch: [Protokoll](docs/manual/konzepte/protokoll.md), [Web-Client](docs/manual/clients/web.md), [Schnittstellen](docs/manual/server/schnittstellen.md).
- Neue Rechte `message.edit` und `message.delete` (nur Verfasser, auch Besitzer nicht).
- **Räume und Textnachrichten in Echtzeit (M1, Scheibe 2):** Offene und private Räume, Mitgliederliste für private Räume, Senden und Lesen, Nachladen älterer Nachrichten, automatisches Wiederverbinden mit lückenlosem Nachholen, Wiederholungsschutz über `txn_id`.
- **Ereignis-Hülle (N2):** Jede Nachricht ist ein vom Server mit Ed25519 signiertes, mit `prev_hash` verkettetes Ereignis mit lückenloser Position `seq` je Raum. Öffentlicher Schlüssel im Erkennungsdokument (`signing_key`). Kanonische Form und Prüfwert dokumentiert.
- **Rechte (N3):** eine einzige Funktion `rights.Can`; Antworten fertig an den Client (`capabilities`).
- **Echtzeit-Kanal (N4):** WebSocket `/api/v1/ws` mit Version 1, Fortsetzungsposition, Bestätigungen, Grenzen. Schemas unter `protocol/schemas/`, gegen echten Verkehr geprüft.
- Neue Abhängigkeit `github.com/coder/websocket` (ISC); `github.com/santhosh-tekuri/jsonschema/v6` nur für Tests.
- Neue Tabellen `server_keys`, `rooms`, `room_members`, `events` (Migration 0002). **Der private Signaturschlüssel liegt in der Datenbank; Sicherungen sind wie Geheimnisse zu behandeln.**
- **Konten, Anmeldung und Einladungen (M1, Scheibe 1):** Anmeldung nur mit Einladungslink; erster Besitzer über `speakeasyd invite -role owner`; Geräteliste mit sofortigem Abmelden; Passwort ändern (meldet andere Geräte ab); `speakeasyd reset-password`. Passwörter als Argon2id-Hash, Codes nur als SHA-256-Hash, Sperre nach 10 Fehlversuchen in 10 Minuten, Cookie `__Host-` mit `HttpOnly` und `SameSite=Strict`, Origin-Prüfung.
- **PostgreSQL ist Pflicht:** neue Pflichteinstellung `SPEAKEASY_DATABASE_URL` (geheim); neue Einstellung `SPEAKEASY_SESSION_DAYS` (Standard 30) und `SPEAKEASY_TRUSTED_PROXY_HEADER`. Der Server legt Tabellen beim Start selbst an (Migrationen).
- **Web-Client** (`clients/web`, React/TypeScript): Anmelden, Registrieren, Geräte, Passwort, Einladungen; wird ins Serverprogramm eingebettet (`make web`).
- Neue Schnittstellen unter `/api/v1/` (siehe Schnittstellen im Handbuch).
- Tests: Datenbanktests mit privater Testdatenbank (`tools/devdb`), Web-Tests (Vitest), Browser-Tests (Playwright, Chromium); `make check` führt alles aus.
- Adressprüfung: Go-Importpfade und Funktionsaufrufe (`api.me()`) gelten nicht mehr als Domains; E2E-Tests und CI-Abläufe zählen als Testumgebung.
- Server `speakeasyd`: Start mit geprüfter Konfiguration, festgeschriebener Servername, Endpunkte `/healthz`, `/config`, `/.well-known/openspeakeasy/server`.
- Konfiguration nur über Umgebungsvariablen und optionale Datei; Pflichtwerte ohne Standard; Tippfehler in `SPEAKEASY_*`-Namen werden gemeldet.
- Kennungen `@name:servername` und `!zufall:servername`.
- Prüfwerkzeuge: Adressregel (`check-addresses`), Handbuch (`docs-check`), erzeugte Dokumentation (`gen-config-docs`).
- Handbuch-Gerüst für Server und alle vier Clients (Clients als „geplant“ gekennzeichnet).

### Handbuch
- [Server betreiben](docs/manual/server/betrieb.md), [Konfigurationsreferenz](docs/manual/server/konfigurationsreferenz.md), [Schnittstellen](docs/manual/server/schnittstellen.md), [Kennungen und Begriffe](docs/manual/konzepte/kennungen.md).

### Für Betreiber: Umstellung
- **Migration 0003 bricht ab, wenn die Datenbank schon Ereignisse enthält** (die Kennungen ändern sich, die alte Kette lässt sich nicht umrechnen). Vor dem ersten Release betrifft das nur Entwicklungsdatenbanken: neu anlegen. Nach dem Löschen einer Nachricht enthalten **ältere Datenbanksicherungen den Text weiter**.
- `SPEAKEASY_DATABASE_URL` muss gesetzt sein, sonst startet der Server nicht. Eine Datenbank gehört genau zu einem Servernamen.
- Betroffene Handbuchseiten: [Server betreiben](docs/manual/server/betrieb.md), [Server installieren](docs/manual/server/installation.md), [Web-Client](docs/manual/clients/web.md), [Schnittstellen](docs/manual/server/schnittstellen.md), [Konfigurationsreferenz](docs/manual/server/konfigurationsreferenz.md).
