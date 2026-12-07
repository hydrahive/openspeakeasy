# Abhängigkeiten von Dritten

Jede Abhängigkeit steht hier mit **Zweck** und **Lizenz**. Es wird kein Quelltext aus Referenzprojekten übernommen
(Referenzen dienten nur als Lesematerial, siehe [Entwicklungsplan](docs/plan/entwicklungsplan.md), Abschnitt 4).

## Go-Module (Server und Werkzeuge)

Der Server nutzt die Go-Standardbibliothek (Lizenz: BSD-3-Klausel, Go-Projekt) und die folgenden Module. **Go-Module sind als Abhängigkeit erlaubt, Softwarepakete als eigener Dienst nicht** (Entscheidung des Auftraggebers vom 2026-12-05; deshalb ist der Medienserver eigener Code auf Pion, siehe [ADR 0010](docs/adr/0010-medienserver.md)). Die Lizenz wurde bei jedem Modul an der Lizenzdatei im Quelltext gelesen (Stand 2026-12-05). Die Liste ist **vollständig gegen `go.mod`** und wird mit `go run ./tools/check-thirdparty` geprüft (Test T15; es prüft die Liste, nicht den Lizenztext).

| Modul | Version | Zweck | Lizenz |
|---|---|---|---|
| `github.com/coder/websocket` | v1.8.15 | WebSocket für den Echtzeit-Kanal | ISC |
| `github.com/jackc/pgx/v5` | v5.13.0 | PostgreSQL-Treiber und Verbindungspool | MIT |
| `github.com/jackc/pgpassfile` | v1.0.0 | Teil von pgx (Passwortdatei lesen) | MIT |
| `github.com/jackc/pgservicefile` | v0.0.0-20240606120523-5a60cdf6a761 | Teil von pgx (Dienstdatei lesen) | MIT |
| `github.com/jackc/puddle/v2` | v2.2.3 | Teil von pgx (Ressourcenpool) | MIT |
| `golang.org/x/crypto` | v0.60.0 | Argon2id für Passwort-Hashes; Kryptografie für Pion; ACME-Zertifikate (`acme/autocert`) | BSD-3-Klausel |
| `golang.org/x/sync` | v0.25.0 | Teil von pgx | BSD-3-Klausel |
| `golang.org/x/sys` | v0.50.0 | Teil von x/crypto | BSD-3-Klausel |
| `golang.org/x/text` | v0.44.0 | Teil von pgx | BSD-3-Klausel |
| `golang.org/x/net` | v0.63.0 | Netzwerkhilfen für Pion | BSD-3-Klausel |
| `golang.org/x/time` | v0.14.0 | Zeitsteuerung (Ratenbegrenzung) für Pion | BSD-3-Klausel |
| `github.com/pion/webrtc/v4` | v4.2.29 | WebRTC-Gegenstelle des Medienservers (Sitzungen, Tracks, Aushandlung) | MIT |
| `github.com/pion/ice/v4` | v4.4.9 | Verbindungsaufbau (ICE) über UDP und TCP | MIT |
| `github.com/pion/dtls/v3` | v3.1.16 | Verschlüsselter Schlüsselaustausch (DTLS) | MIT |
| `github.com/pion/srtp/v3` | v3.1.3 | Verschlüsselte Medienpakete (SRTP) | MIT |
| `github.com/pion/sctp` | v1.12.1 | Teil von Pion (Datenkanal-Transport) | MIT |
| `github.com/pion/datachannel` | v1.6.4 | Teil von Pion (Datenkanäle) | MIT |
| `github.com/pion/sdp/v3` | v3.0.20 | Sitzungsbeschreibung (SDP) lesen und schreiben | MIT |
| `github.com/pion/rtp` | v1.10.6 | Medienpakete (RTP) | MIT |
| `github.com/pion/rtcp` | v1.2.20 | Rückkanal der Medienpakete (RTCP) | MIT |
| `github.com/pion/interceptor` | v0.1.51 | Erweiterungen der Medienpfade (z. B. Wiederholungsanforderung) | MIT |
| `github.com/pion/stun/v4` | v4.0.1 | Adressermittlung (STUN) | MIT, teilweise BSD-3-Klausel |
| `github.com/pion/turn/v5` | v5.1.3 | Teil von Pion (Relay-Bausteine; **wir betreiben kein Relay**, siehe ADR 0010) | MIT |
| `github.com/pion/transport/v5` | v5.1.5 | Netzwerkhilfen von Pion | MIT, teilweise BSD-3-Klausel |
| `github.com/pion/mdns/v2` | v2.2.2 | Teil von Pion (Namensauflösung im Heimnetz; bei uns abgeschaltet) | MIT |
| `github.com/pion/logging` | v0.2.4 | Protokollierung von Pion | MIT |
| `github.com/pion/randutil` | v0.1.0 | Zufallshilfen von Pion | MIT |
| `github.com/google/uuid` | v1.6.0 | Kennungen (von Pion benutzt) | BSD-3-Klausel |
| `github.com/wlynxg/anet` | v0.0.5 | Netzwerkschnittstellen auf allen Plattformen (von Pion benutzt) | BSD-3-Klausel |

Bei `stun` und `transport` liegen zwei Lizenzdateien: Die MIT-Lizenz gilt für das Modul, einzelne Dateien (z. B. `internal/hmac`, `utils/xor`) tragen den Vermerk BSD-3-Klausel. Beide Lizenzen sind zulässig und mit AGPL-3.0-or-later vereinbar (nach unserem Wissen; **keine Rechtsberatung, juristisch nicht geprüft**).

**Nur für Tests** (nicht im Serverprogramm; am gebauten Programm nachgeprüft):

| Modul | Version | Zweck | Lizenz |
|---|---|---|---|
| `github.com/santhosh-tekuri/jsonschema/v6` | v6.0.3 | Prüfung der Schemas unter `protocol/schemas/` gegen echte Nachrichten | Apache-2.0 |

Die ISC-Lizenz von `coder/websocket` wurde an der Datei `LICENSE.txt` gelesen (Erlaubnistext „Permission to use, copy, modify, and distribute this software for any purpose with or without fee is hereby granted“).

## npm-Pakete (Web-Client, `clients/web`)

Lizenz laut Feld `license` in der `package.json` des installierten Pakets und vorhandener Lizenzdatei (geprüft 2026-12-05). Die Versionen sind genau festgelegt (`package-lock.json`). Diese Liste nennt die **direkten** Abhängigkeiten; die indirekten (rund 90 weitere Pakete) stehen in `package-lock.json` und wurden **noch nicht einzeln geprüft**.

| Paket | Version | Zweck | Lizenz | Im ausgelieferten Client |
|---|---|---|---|---|
| `react` | 19.3.1 | Oberfläche | MIT | ja |
| `react-dom` | 19.3.1 | Oberfläche | MIT | ja |
| `vite` | 8.4.1 | Bauwerkzeug | MIT | nein |
| `@vitejs/plugin-react` | 6.3.1 | Bauwerkzeug | MIT | nein |
| `typescript` | 7.0.2 | Typprüfung | Apache-2.0 | nein |
| `vitest` | 5.1.2 | Unit-Tests | MIT | nein |
| `jsdom` | 29.0.0 | Browser-Nachbildung für Unit-Tests | MIT | nein |
| `@testing-library/dom` | 10.4.2 | Unit-Tests | MIT | nein |
| `@testing-library/react` | 16.3.3 | Unit-Tests | MIT | nein |
| `@testing-library/user-event` | 14.6.14 | Unit-Tests | MIT | nein |
| `@playwright/test` | 1.63.0 | Browser-Tests | Apache-2.0 | nein |
| `@types/node` | 22.20.7 | Typdefinitionen | MIT | nein |
| `@types/react` | 19.3.3 | Typdefinitionen | MIT | nein |
| `@types/react-dom` | 19.3.0 | Typdefinitionen | MIT | nein |
| `ts-mls` 2.0.0, exakt gepinnt ([ADR 0016](docs/adr/0016-gruppenverschluesselung-mls.md)) | Gruppenschlüssel (MLS, ab M2), nur `clients/web/src/e2e/` | MIT (`package.json` und `LICENSE` des Pakets gelesen) | ja, 2026-12-07 |
| `@hpke/core` 1.10.1 | HPKE für `ts-mls` | MIT (`package.json` und `LICENSE` gelesen) | ja, 2026-12-07 |
| `@noble/hashes` 2.4.0 | Hashfunktionen für `ts-mls` | MIT (`package.json` und `LICENSE` gelesen) | ja, 2026-12-07 |
| `@noble/ciphers` 2.4.0 | AES-GCM für `ts-mls` | MIT (`package.json` und `LICENSE` gelesen) | ja, 2026-12-07 |
| `fake-indexeddb` 6.2.9 | IndexedDB-Nachbildung für Unit-Tests (`e2e`-Speicher) | Apache-2.0 (`package.json` und `LICENSE` gelesen) | ja, 2026-12-07 |

Offen: Ob die gebündelte Datei `internal/webui/dist/assets/*.js` die Lizenzhinweise von React enthält, wurde **nicht geprüft**.

## Geplant (noch nicht eingebunden)

LiveKit ist **nicht mehr vorgesehen**: Der Medienserver ist eigener Code auf Pion ([ADR 0010](docs/adr/0010-medienserver.md)).

Diese Bausteine sind im Plan vorgeschlagen. **Die Lizenz ist vor der Aufnahme zu prüfen**; die Angaben unten sind nicht geprüft.

| Baustein | Zweck | Lizenz (Angabe aus dem Plan) | Geprüft |
|---|---|---|---|
| Yjs | Zusammenführung gemeinsamer Texte | MIT (Datei `LICENSE` im Repository gelesen) | ja, 2026-12-05 |
| `y-protocols` | Cursor und Anwesenheit im Editor | nach Wissen MIT | **nein** |

## MLS-WG-Testvektoren: nur zur Laufzeit geladen, nicht im Repo (geprüft 2026-12-07)

Die offizielle Testvektor-Suite der MLS-Arbeitsgruppe (`mlswg/mls-implementations`, Ordner `test-vectors/`,
Abnahme-Abschnitt in [`docs/entwicklung/m2-s1-vertrag.md`](docs/entwicklung/m2-s1-vertrag.md)) hat **keine
erkennbare Lizenzdatei**: GitHub meldet für das Repository `"license": null`, und die üblichen Pfade
(`LICENSE`, `LICENSE.md`, `LICENSE.txt`, `NOTICE`, `COPYING`) liefern alle HTTP 404 (geprüft 2026-12-07). Laut
`CONTRIBUTING.md` wird kein Quelltext aus anderen Projekten übernommen; dasselbe gilt hier für Daten ohne
geklärte Lizenz. Die 5 Dateien, die `clients/web/src/e2e/vectors/*.test.ts` braucht (`crypto-basics.json`,
`key-schedule.json`, `message-protection.json`, `welcome.json`, `tree-validation.json`), stehen deshalb **nicht
im Repository** (`.gitignore`: `clients/web/.mls-vectors/`), sondern werden von `tools/mls-vectors/fetch.sh`
von einem fest gepinnten Commit (`66e31c515528f7e69c4ad440fcedb733f4b0bf33`) geladen und vor jeder Verwendung
gegen eine im Skript hinterlegte SHA-256-Summe geprüft (bei Abweichung bricht das Skript ab, ohne die Datei zu
verwenden). Lokal ruft man das Skript einmal selbst auf; die CI tut es vor jedem Lauf
(`.github/workflows/check.yml`, mit `actions/cache` auf den Commit als Schlüssel). Die Vektoren selbst sind
reine Testdaten (Eingabe/Ausgabe-Zahlenwerte für kryptografische Funktionen), kein ausführbarer Code und
landen nie im gebauten Client.

## Projektgrafiken (kein Material von Dritten)

| Datei | Herkunft | Zweck |
|---|---|---|
| `clients/web/src/assets/speakeasy-1672.webp`, `speakeasy-960.webp` | Von Till (Auftraggeber) selbst mit ChatGPT erzeugt; eigene Erstellung, keine Lizenzfrage | Hintergrund-Illustration der Anmelde-/Registrierungs-/Einrichtungsseite (`AuthScreen`) |

## Lizenz dieses Projekts

Eigener Code: **AGPL-3.0-or-later** ([LICENSE](LICENSE)). Schemata und Bot-SDK (später): **Apache-2.0** ([LICENSES/Apache-2.0.txt](LICENSES/Apache-2.0.txt)).
Die Lizenztexte sind die unveränderten Standardtexte.
