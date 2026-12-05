# Änderungsprotokoll

Format: neueste Version oben. Jede Version nennt, was sich für **Betreiber** und **Nutzer** ändert.
Handbuchseiten, die betroffen sind, werden im selben Eintrag genannt.

## [Unveröffentlicht] – M1 Fundament

### Neu
- **Räume und Textnachrichten in Echtzeit (M1, Scheibe 2):** Offene und private Räume, Mitgliederliste für private Räume, Senden und Lesen, Nachladen älterer Nachrichten, automatisches Wiederverbinden mit lückenlosem Nachholen, Wiederholungsschutz über `txn_id`.
- **Ereignis-Hülle (N2):** Jede Nachricht ist ein vom Server mit Ed25519 signiertes, mit `prev_hash` verkettetes Ereignis mit lückenloser Position `seq` je Raum. Öffentlicher Schlüssel im Erkennungsdokument (`signing_key`). Kanonische Form und Prüfwert dokumentiert.
- **Rechte (N3):** eine einzige Funktion `rights.Can`; Antworten fertig an den Client (`capabilities`).
- **Echtzeit-Kanal (N4):** WebSocket `/api/v1/ws` mit Version 1, Fortsetzungsposition, Bestätigungen, Grenzen. Schemas unter `protocol/schemas/`, gegen echten Verkehr geprüft.
- Neue Abhängigkeit `github.com/coder/websocket` (ISC); `github.com/santhosh-tekuri/jsonschema/v6` nur für Tests.
- Neue Tabellen `server_keys`, `rooms`, `room_members`, `events` (Migration 0002). **Der private Signaturschlüssel liegt in der Datenbank; Sicherungen sind wie Geheimnisse zu behandeln.**
- **Konten, Anmeldung und Einladungen (M1, Scheibe 1):** Anmeldung nur mit Einladungslink; erster Besitzer über `shipitd invite -role owner`; Geräteliste mit sofortigem Abmelden; Passwort ändern (meldet andere Geräte ab); `shipitd reset-password`. Passwörter als Argon2id-Hash, Codes nur als SHA-256-Hash, Sperre nach 10 Fehlversuchen in 10 Minuten, Cookie `__Host-` mit `HttpOnly` und `SameSite=Strict`, Origin-Prüfung.
- **PostgreSQL ist Pflicht:** neue Pflichteinstellung `SHIPIT_DATABASE_URL` (geheim); neue Einstellung `SHIPIT_SESSION_DAYS` (Standard 30) und `SHIPIT_TRUSTED_PROXY_HEADER`. Der Server legt Tabellen beim Start selbst an (Migrationen).
- **Web-Client** (`clients/web`, React/TypeScript): Anmelden, Registrieren, Geräte, Passwort, Einladungen; wird ins Serverprogramm eingebettet (`make web`).
- Neue Schnittstellen unter `/api/v1/` (siehe Schnittstellen im Handbuch).
- Tests: Datenbanktests mit privater Testdatenbank (`tools/devdb`), Web-Tests (Vitest), Browser-Tests (Playwright, Chromium); `make check` führt alles aus.
- Adressprüfung: Go-Importpfade und Funktionsaufrufe (`api.me()`) gelten nicht mehr als Domains; E2E-Tests und CI-Abläufe zählen als Testumgebung.
- Server `shipitd`: Start mit geprüfter Konfiguration, festgeschriebener Servername, Endpunkte `/healthz`, `/config`, `/.well-known/shipit/server`.
- Konfiguration nur über Umgebungsvariablen und optionale Datei; Pflichtwerte ohne Standard; Tippfehler in `SHIPIT_*`-Namen werden gemeldet.
- Kennungen `@name:servername` und `!zufall:servername`.
- Prüfwerkzeuge: Adressregel (`check-addresses`), Handbuch (`docs-check`), erzeugte Dokumentation (`gen-config-docs`).
- Handbuch-Gerüst für Server und alle vier Clients (Clients als „geplant“ gekennzeichnet).

### Handbuch
- [Server betreiben](docs/manual/server/betrieb.md), [Konfigurationsreferenz](docs/manual/server/konfigurationsreferenz.md), [Schnittstellen](docs/manual/server/schnittstellen.md), [Kennungen und Begriffe](docs/manual/konzepte/kennungen.md).

### Für Betreiber: Umstellung
- `SHIPIT_DATABASE_URL` muss gesetzt sein, sonst startet der Server nicht. Eine Datenbank gehört genau zu einem Servernamen.
- Betroffene Handbuchseiten: [Server betreiben](docs/manual/server/betrieb.md), [Server installieren](docs/manual/server/installation.md), [Web-Client](docs/manual/clients/web.md), [Schnittstellen](docs/manual/server/schnittstellen.md), [Konfigurationsreferenz](docs/manual/server/konfigurationsreferenz.md).
