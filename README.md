# shipit-connect

Selbst gehosteter Messenger für Coding-Communities: Text, Sprache, später Video, Bildschirmfreigabe, gemeinsamer Editor und Fernhilfe. Jeder Betreiber hostet seinen eigenen Server; langfristig teilen unabhängige Server Räume.

**Stand: Fundament (Meilenstein M1).** Es gibt einen startenden Server mit geprüfter Konfiguration. Es gibt **noch keine Clients, Konten oder Nachrichten.** Der genaue Stand je Seite steht im [Handbuch](docs/manual/README.md).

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
| `internal/` | Konfiguration, Kennungen, Servername, HTTP-Schnittstelle |
| `protocol/` | Schemata der Schnittstellen (folgen mit M1) |
| `clients/` | Web, Desktop, Mobil, Fernhilfe-Helfer (noch leer) |
| `deploy/` | Betriebsdateien; `.env.example` wird aus dem Code erzeugt |
| `tools/` | Prüfwerkzeuge: Adressregel, Handbuch, erzeugte Dokumentation |
| `docs/manual/` | Handbuch für Betreiber und Nutzer |
| `docs/entwicklung/` | Regeln für Mitwirkende |
| `docs/plan/` | Entwicklungsplan mit Begründungen und Roadmap |
| `docs/adr/` | Einzelne Entscheidungen mit Datum |

Das GitHub-Wiki ist eine automatisch erzeugte Spiegelung von `docs/` ([Pflege](docs/entwicklung/handbuch-pflege.md)); bearbeitet wird nur im Repository.

## Lizenz

[AGPL-3.0-or-later](LICENSE). Abhängigkeiten und ihre Lizenzen: [THIRD_PARTY.md](THIRD_PARTY.md).
