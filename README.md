# shipit-connect

Selbst gehostetes Kommunikationssystem, das **mehrere Teams auf eigenen Servern** installieren können. Jeder Server ist ein **Knoten** mit eigenen Konten, Räumen und Daten. Menschen nutzen ihn im **Web** und (geplant) mit **Desktop- und Mobil-Clients**; **Agenten** (KI-Programme und andere Automatisierung) sollen ihn über eine **API** und **MCP** benutzen, mit einem Schlüssel, der an einen Nutzer gebunden ist. Gebaut ist heute der Knoten mit Web-Client; Agenten-Zugang, MCP und der Austausch zwischen Knoten sind **geplant** und im Entwurf [ADR 0012](docs/adr/0012-knoten-agenten-verzeichnis.md) beschrieben. Text, Sprache, später Video, Bildschirmfreigabe, gemeinsamer Editor und Fernhilfe sind die Funktionen; langfristig teilen unabhängige Knoten Räume.

**Stand: Meilenstein M1 ist in Arbeit und noch nicht abgenommen** ([Abnahmematrix](docs/entwicklung/abnahme-m1.md)). Gebaut und im Test belegt (auf einem Rechner, im echten Browser): Einladung und Konto, Anmeldung mit Geräteliste, Räume und Textnachrichten in Echtzeit, Bearbeiten und Löschen, Fäden, Codeblöcke mit Diff, Direktnachrichten, Ungelesen-Zähler und Erwähnungen, Anhänge, Anwesenheit, Sicherung und Wiederherstellung sowie ein **privates Sprachgespräch** zwischen zwei Nutzern über einen eigenen Medienserver. Es gibt einen **Web-Client** (in die Server-Binärdatei eingebettet). **Nicht belegt:** ein Gespräch aus zwei getrennten Netzen und der Betrieb auf einem fremden Rechner. **Noch nicht gebaut:** Installationsassistent, Desktop- und Mobil-Client, Fernhilfe-Helfer, Agenten-Zugang, MCP und der Austausch zwischen Knoten. Der genaue Stand je Seite steht im [Handbuch](docs/manual/README.md), die Reihenfolge im [Entwicklungsplan](docs/plan/entwicklungsplan.md).

**Nicht Ende-zu-Ende verschlüsselt:** Nachrichten, auch Direktnachrichten, liegen in M1 im Klartext in der Datenbank; der Betreiber kann sie lesen. Zugriffskontrolle gibt es, Verschlüsselung ist für M2 vorgesehen.

## Grundsätze

- **Keine festen Adressen im Code.** Alle Adressen sind Konfiguration; derselbe Build läuft bei jedem Betreiber ([Adressregel](docs/entwicklung/adressregel.md)).
- **Das Handbuch ist Teil der Software.** Codeänderungen brauchen eine Handbuchänderung, sonst scheitert der Commit ([Pflege](docs/entwicklung/handbuch-pflege.md)).
- **Ehrlicher Stand.** Dokumentation über Nichtvorhandenes ist als *geplant* gekennzeichnet.

## Schnellstart für Entwickler

Voraussetzung: Go 1.26 oder neuer.

```text
make hooks     Git-Hooks einrichten (einmalig)
make check     alles prüfen, was auch die CI prüft
make build     Server bauen: bin/shipitd
```

`make help` listet alle Aufgaben.

## Aufbau

| Ordner | Inhalt |
|---|---|
| `cmd/shipitd` | Startprogramm des Servers |
| `internal/` | Konten, Räume und Ereignisse, Rechte, Datenbank, Konfiguration, HTTP- und WebSocket-Schnittstelle |
| `protocol/` | JSON-Schemata der Schnittstellen |
| `clients/` | Web-Client (vorhanden); Desktop, Mobil, Fernhilfe-Helfer (noch leer) |
| `deploy/` | Betriebsdateien; `.env.example` wird aus dem Code erzeugt |
| `tools/` | Prüfwerkzeuge: Adressregel, Handbuch, erzeugte Dokumentation |
| `docs/manual/` | Handbuch für Betreiber und Nutzer |
| `docs/entwicklung/` | Regeln für Mitwirkende |
| `docs/plan/` | Entwicklungsplan mit Begründungen und Roadmap |
| `docs/adr/` | Einzelne Entscheidungen mit Datum |

Das GitHub-Wiki ist eine automatisch erzeugte Spiegelung von `docs/` ([Pflege](docs/entwicklung/handbuch-pflege.md)); bearbeitet wird nur im Repository.

## Lizenz

[AGPL-3.0-or-later](LICENSE). Abhängigkeiten und ihre Lizenzen: [THIRD_PARTY.md](THIRD_PARTY.md).
