---
titel: Adressregel – keine festen Adressen im Code
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-06
seit: M1
---

# Adressregel: keine festen Adressen im Code

**Entschieden:** Das Projekt liegt öffentlich in Git und soll von beliebigen Betreibern auf beliebigen Servern laufen. Im Repository steht deshalb **keine feste IP-Adresse und keine feste Domain eines Betreibers**. Begründung: [Entwicklungsplan, Abschnitt 5.8](../plan/entwicklungsplan.md).

## Die Regeln

1. **Alle Adressen sind Konfiguration.** Sie kommen aus Umgebungsvariablen oder der Konfigurationsdatei, nie aus dem Code.
2. **Pflichtwerte haben keinen Standardwert** (`SPEAKEASY_SERVER_NAME`, `SPEAKEASY_PUBLIC_BASE_URL`, `SPEAKEASY_DATA_DIR`, `SPEAKEASY_DATABASE_URL`). Fehlt einer, bricht der Start ab. Standardwerte gibt es nur für Grenzen, Zeiten und Ports.
3. **Servername und Adresse sind getrennt.** Der Servername ist die Identität (steckt in Kennungen, danach fest), die Adresse darf sich ändern.
4. **Web-Client:** relative Adressen; alles Übrige holt er beim Start von `GET /config`. Ein Build gilt für alle Betreiber.
5. **Desktop- und Mobil-Clients:** kein eingebauter Server. Der Nutzer gibt eine Adresse ein oder öffnet einen Einladungslink. Die Serverliste sind Nutzerdaten.
6. **Serververzeichnis:** Es gibt keine Föderation ([ADR 0013](../adr/0013-keine-foederation.md)); ein Server wird höchstens zum **Entdecken und Auswählen** über eine abonnierte Serverliste gefunden (Vorschlag, Variante offen, Entwicklungsplan Abschnitt 3.8). Es gibt keine eingebaute Serverliste und keine eingebaute Verzeichnisadresse.
7. **Geheimnisse und `.env` kommen nie ins Repository** (`.gitignore`).

## Erlaubte Ausnahmen

| Wo | Was ist erlaubt |
|---|---|
| Tests, Dokumentation, Beispiele, **Ende-zu-Ende-Tests (`e2e/`) und CI-Abläufe (`.github/workflows/`)** | reservierte Namen: `example.org`, `example.com`, `example.net`, `*.example`, `*.invalid`, `*.test` |
| Tests, Dokumentation, Entwicklungskonfiguration (`deploy/dev/`), Ende-zu-Ende-Tests, CI-Abläufe | Loopback (`localhost`, `127.0.0.1`, `::1`) |
| Tests, Dokumentation | Dokumentationsbereiche für IP-Adressen: `192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`, `2001:db8::/32` |
| Anwendungscode, Betriebsdateien, Client-Quellen | **nichts**; auch kein Loopback |
| Go-Importzeilen der Modulquellen, die in `importQuellen` in `tools/check-addresses/scan.go` stehen | Modulpfade sind keine Betreiberadressen. Nur genau in einer Importzeile und nur für diese Quellen; dieselbe Zeichenkette an anderer Stelle bleibt ein Verstoß |
| Funktionsaufrufe wie `api.me()` | Ein Name direkt vor `(` gilt nicht als Domain. Eine URL mit Schema innerhalb eines Aufrufs wird weiterhin gefunden (Gegenprobe in `scan_test.go`) |
| Sonderfälle | Einzeln begründete Zeile in `tools/check-addresses/ausnahmen.txt` (derzeit u. a. Abhängigkeits-Manifeste `go.mod`, `go.sum`, `package-lock.json`, `THIRD_PARTY.md`, `CHANGELOG.md` und `docs/adr/0004-…`: Paketquellen und Modulpfade, keine Betreiberadressen; in `protocol/schemas/*.json` die standardisierte Kennung des JSON-Schema-Metaschemas im Feld `$schema`) |

## Wie die Regel durchgesetzt wird

`go run ./tools/check-addresses` (auch: `make check`, Git-Hook, CI) durchsucht **alle versionierten und neuen Dateien** nach IP-Adressen, Domainnamen und URLs mit Host.

- Treffer, die oben nicht erlaubt sind, lassen die Prüfung scheitern. Ausgabe: Datei, Zeile, gefundener Wert, Grund.
- **Ausnahmen** stehen in `tools/check-addresses/ausnahmen.txt` im Format `Pfadmuster | Wert | Begründung`. Eine Zeile ohne Begründung wird abgelehnt.
- Eine Ausnahme, die auf nichts mehr wirkt, lässt die Prüfung ebenfalls scheitern: Die Liste wird nicht unbemerkt länger.
- Der Prüfer hat **Gegenproben** (`tools/check-addresses/scan_test.go`): Eine absichtlich eingefügte feste Adresse muss gefunden werden. So fällt auf, wenn der Prüfer blind wird.

### Grenzen der Prüfung

- Der Prüfer kennt eine **Liste häufiger Domain-Endungen**. Eine ungewöhnliche Endung (z. B. `.shop`) würde nicht erkannt. Bewusst nicht in der Liste sind `.name`, `.pro` und `.int`, weil sie als Feldnamen im Code ständig vorkommen (`i.name`). Die Liste steht in `tools/check-addresses/scan.go` und lässt sich erweitern; URLs mit Schema und alle IP-Adressen werden unabhängig davon immer erkannt.
- Die Importregel erkennt eine Importzeile an ihrer Form (ein einzelner Pfad in Anführungszeichen, optional mit Alias). Eine ungewöhnlich formatierte Importzeile würde als Verstoß gemeldet, nicht stillschweigend durchgelassen; der sichere Fehler ist die Meldung. Gegenproben dafür stehen in `scan_test.go`.
- Sehr kurze IPv6-Schreibweisen wie `a::b` gelten nicht als Adresse, damit Bezeichner keine Fehlalarme auslösen.
- Der Prüfer kann **zusammengesetzte** Adressen nicht sehen (Teile einer Adresse, die erst zur Laufzeit zusammengesetzt werden). Das fällt im Review auf; die Regel gilt trotzdem.
- Binärdateien werden nicht geprüft.
- **Der gebaute Web-Client wird mitgeprüft** (Plan T16 und T18): `make addresses` baut den Client (`make web`) und ruft `check-addresses -build internal/webui/dist` auf. Im Build ist der Prüfer **strenger als im Quellcode**: Alles gilt dort als Anwendungscode (ein Dateiname mit `.dev.`/`.test.` stellt nichts frei), eine Ausnahme gilt nur für den **genau eingetragenen Wert** (eine URL und ein Name ohne Schema sind zwei Werte), eine Datei, die sich nicht als Text lesen lässt (NUL-Byte, Bild, Archiv), ist ein Verstoß (`<binär>`) und braucht eine ausdrückliche Ausnahme, und sehr lange Zeilen (Bündel!) werden vollständig geprüft. Der Build hat eine **eigene Ausnahmeliste** (`tools/check-addresses/ausnahmen-build.txt`), damit eine Ausnahme für den Build nie den Quellcode freistellt. Ohne Build bricht der Prüfer mit Fehler ab, statt still zu bestehen. Die Liste nennt vier Werte (mit und ohne Schema sechs Einträge), alle aus gebündelten Bibliotheken: die XML-Namensräume des W3C (SVG, MathML) und der Verweis in Reacts Fehlertexten auf die Fehlerseite der React-Entwickler sowie zwei Fehlalarme in minimiertem Code (Eigenschaftsnamen, die wie Domains aussehen). Die genauen Werte stehen mit Begründung in der Liste selbst. **Das sind Kennungen und Texte, keine Verbindungsziele**; der Build enthält keine Serveradresse. Aktualisierst du React oder fügst eine Bibliothek hinzu, kann ein neuer Treffer erscheinen: Dann den Treffer ansehen und nur bei einer Kennung oder einem Text mit Begründung eintragen, sonst die Ursache beheben. Der Pre-Commit-Hook prüft den Build nicht (er wäre dafür zu langsam), die CI schon.

## Neue Einstellung hinzufügen

1. Eintrag im Register `internal/config/register.go` (Name, Pflicht oder Standard, Beispiel mit reserviertem Wert, Beschreibung, Meilenstein).
2. Laden in `internal/config/config.go`.
3. `make docs` ausführen: aktualisiert die Konfigurationsreferenz und `deploy/.env.example`.
4. Tests ergänzen; das Handbuch (`docs/manual/server/konfigurationsreferenz.md`) ist durch Schritt 3 aktuell.

## Eigene Schema-Kennungen

Die Schemas unter `protocol/schemas/` tragen als `$id` einen Namen unter `schemas.invalid` (reservierter Bereich). Er dient nur dazu, dass sich die Schemas untereinander finden; es gibt dort keinen Server. Die Kennung ist **kein** Aufruf, und ein Betreiber ersetzt sie nicht.
