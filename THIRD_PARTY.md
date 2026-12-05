# Abhängigkeiten von Dritten

Jede Abhängigkeit steht hier mit **Zweck** und **Lizenz**. Es wird kein Quelltext aus Referenzprojekten übernommen
(Referenzen dienten nur als Lesematerial, siehe [Entwicklungsplan](docs/plan/entwicklungsplan.md), Abschnitt 4).

## Go-Module (Server und Werkzeuge)

Der Server nutzt die Go-Standardbibliothek (Lizenz: BSD-3-Klausel, Go-Projekt) und die folgenden Module. Die Lizenz wurde jeweils an der Datei `LICENSE` der heruntergeladenen Version gelesen (geprüft 2026-12-05). Die Liste der Laufzeit-Module entspricht `go list -deps ./cmd/shipitd`.

| Modul | Version | Zweck | Lizenz |
|---|---|---|---|
| `github.com/coder/websocket` | 1.8.15 | WebSocket für den Echtzeit-Kanal | ISC |
| `github.com/jackc/pgx/v5` | 5.13.0 | PostgreSQL-Treiber und Verbindungspool | MIT |
| `github.com/jackc/pgpassfile` | 1.0.0 | Teil von pgx (Passwortdatei lesen) | MIT |
| `github.com/jackc/pgservicefile` | 2024-06-06 (Pseudo-Version) | Teil von pgx (Dienstdatei lesen) | MIT |
| `github.com/jackc/puddle/v2` | 2.2.3 | Teil von pgx (Ressourcenpool) | MIT |
| `golang.org/x/crypto` | 0.60.0 | Argon2id für Passwort-Hashes | BSD-3-Klausel |
| `golang.org/x/sync` | 0.25.0 | Teil von pgx | BSD-3-Klausel |
| `golang.org/x/sys` | 0.50.0 | Teil von x/crypto | BSD-3-Klausel |
| `golang.org/x/text` | 0.44.0 | Teil von pgx | BSD-3-Klausel |

**Nur für Tests** (nicht im Serverprogramm; am gebauten Programm nachgeprüft):

| Modul | Version | Zweck | Lizenz |
|---|---|---|---|
| `github.com/santhosh-tekuri/jsonschema/v6` | 6.0.3 | Prüfung der Schemas unter `protocol/schemas/` gegen echte Nachrichten | Apache-2.0 |

Die ISC-Lizenz von `coder/websocket` wurde an der Datei `LICENSE.txt` gelesen (Erlaubnistext „Permission to use, copy, modify, and distribute this software for any purpose with or without fee …“); Apache-2.0 an der Datei `LICENSE` von `jsonschema`. Die BSD-Lizenzen wurden anhand der Klauseln im Text gelesen („Redistributions of source code must retain …“, „Neither the name of Google …“). Beim Weitergeben des Programms sind die Lizenztexte beizulegen; das ist **noch nicht automatisiert** (offen).

## npm-Pakete (Web-Client, `clients/web`)

Lizenz laut Feld `license` in der `package.json` des installierten Pakets und vorhandener Lizenzdatei (geprüft 2026-12-05). Die Versionen sind genau festgelegt (`package-lock.json`). Diese Liste nennt die **direkten** Abhängigkeiten; die indirekten (rund 90 weitere Pakete) stehen in `package-lock.json` und wurden **noch nicht einzeln geprüft**.

| Paket | Version | Zweck | Lizenz | Im ausgelieferten Client |
|---|---|---|---|---|
| `react`, `react-dom` | 19.3.1 | Oberfläche | MIT | ja |
| `vite` | 8.4.1 | Bauwerkzeug | MIT | nein |
| `@vitejs/plugin-react` | 6.3.1 | Bauwerkzeug | MIT | nein |
| `typescript` | 7.0.2 | Typprüfung | Apache-2.0 | nein |
| `vitest` | 5.1.2 | Unit-Tests | MIT | nein |
| `jsdom` | 29.0.0 | Browser-Nachbildung für Unit-Tests | MIT | nein |
| `@testing-library/dom`, `/react`, `/user-event` | 10.4.2, 16.3.3, 14.6.14 | Unit-Tests | MIT | nein |
| `@playwright/test` | 1.63.0 | Browser-Tests | Apache-2.0 | nein |
| `@types/node`, `@types/react`, `@types/react-dom` | 22.20.7, 19.3.3, 19.3.0 | Typdefinitionen | MIT | nein |

Offen: Ob die gebündelte Datei `internal/webui/dist/assets/*.js` die Lizenzhinweise von React enthält, wurde **nicht geprüft**.

## Geplant (noch nicht eingebunden)

Diese Bausteine sind im Plan vorgeschlagen. **Die Lizenz ist vor der Aufnahme zu prüfen**; die Angaben unten sind nicht geprüft.

| Baustein | Zweck | Lizenz (Angabe aus dem Plan) | Geprüft |
|---|---|---|---|
| LiveKit-Server | Medienweiterleitung (SFU) und TURN | Apache-2.0 (Datei `LICENSE` im Repository gelesen) | ja, 2026-12-05 |
| `livekit-client` | Medienverbindung im Browser | nach Wissen Apache-2.0 | **nein** |
| `livekit/server-sdk-go` | Token ausstellen, Raumverwaltung | nach Wissen Apache-2.0 | **nein** |
| Yjs | Zusammenführung gemeinsamer Texte | MIT (Datei `LICENSE` im Repository gelesen) | ja, 2026-12-05 |
| `y-protocols` | Cursor und Anwesenheit im Editor | nach Wissen MIT | **nein** |
| PostgreSQL (Datenbankserver, vom Betreiber installiert, nicht Teil unserer Auslieferung) | Datenbank | PostgreSQL-Lizenz (nach Wissen) | **nein** |
| MLS-Bibliothek (z. B. OpenMLS) | Gruppenschlüssel (ab M2) | offen | **nein** |

## Lizenz dieses Projekts

Eigener Code: **AGPL-3.0-or-later** ([LICENSE](LICENSE)). Schemata und Bot-SDK (später): **Apache-2.0** ([LICENSES/Apache-2.0.txt](LICENSES/Apache-2.0.txt)).
Die Lizenztexte sind die unveränderten Standardtexte.
