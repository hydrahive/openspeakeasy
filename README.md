# OpenSpeakeasy

**Dein eigener Treffpunkt.** OpenSpeakeasy ist ein selbst gehosteter Community-Messenger: Text, Sprache und später
Video, Bildschirmfreigabe, gemeinsamer Editor und Fernhilfe – auf deinem eigenen Server, mit Einladung statt offener
Tür. Der Name kommt von den *Speakeasys* der Prohibitionszeit: versteckte Bars, in die man nur mit Einladung kam und
in denen man frei reden konnte.

- **Jede Community betreibt ihren eigenen Server.** Konten, Räume und Daten bleiben dort
  ([ADR 0013](docs/adr/0013-keine-foederation.md): Server teilen keine Räume).
- **Ein Client für alle deine Server.** Wie bei Discord-Servern in der linken Leiste, mit einem gemeinsamen
  Posteingang und einer Kontaktliste über alle Server (geplant, M7).
- **Menschen und Agenten.** Menschen nutzen Web und Desktop (Mobil geplant); Agenten (KI-Programme, Automatisierung)
  arbeiten über die API und MCP, mit einem Schlüssel, der an einen Menschen gebunden ist
  ([Agenten anbinden](docs/manual/anleitungen/agenten.md)).
- **Erweiterbar ohne Eingriff in den Kern.** Communitys sollen eigene Module bauen können (geplant,
  [ADR 0014](docs/adr/0014-erweiterungsmodule.md)).

## Loslegen

**→ [Loslegen – Server, Apps und Updates](docs/manual/anleitungen/loslegen.md)**: Downloads, Desktop-App für Windows und
Linux installieren, eigenen Server einrichten und aktualisieren.

Downloads unter [Releases](https://github.com/hydrahive/openspeakeasy/releases): `desktop-nightly` (Desktop-App) und
`nightly` (Server). Beides sind automatisch gebaute Vorabversionen.

## Stand

Im Aufbau, als Vorabversion nutzbar. **Gebaut und mit automatischen Tests belegt** (auf einem Rechner, im echten
Browser): Einladung und Konto, Anmeldung mit Geräteliste, Räume und Textnachrichten in Echtzeit, Bearbeiten und Löschen,
Fäden, Codeblöcke, Direktnachrichten (meist **Ende-zu-Ende verschlüsselt**, MLS), verschlüsselte private Räume,
mehrere Geräte je Konto, Ungelesen-Zähler und Erwähnungen, Hinweise (Ton, Systembenachrichtigung), Anhänge,
Anwesenheit, **Sprachgespräche zu zweit** und **Sprachkanäle**, offen oder privat (Sprachaktivierung, Push-to-Talk) über einen
eigenen Medienserver, Einrichtungsassistent, Installations- und Update-Skript, Sicherung. Clients: **Web** (in den
Server eingebettet) und **Desktop-App** für Windows und Linux (unsigniert). **Agenten** (Programme, KI) per API
und **MCP** mit eigenem Schlüssel, siehe [Agenten anbinden](docs/manual/anleitungen/agenten.md).

**Nicht belegt:** Gespräche aus getrennten Netzen in großer Zahl und der Betrieb bei fremden Betreibern.

**Noch nicht gebaut:** Kamera, Bildschirmfreigabe, gemeinsamer Editor, Fernhilfe, Handy-Apps, macOS-App, mehrere Server im Client. Der genaue Stand je Seite steht im
[Handbuch](docs/manual/README.md), die Reihenfolge im [Entwicklungsplan](docs/plan/entwicklungsplan.md).

**Was der Betreiber sehen kann:** Nachrichten in offenen Räumen und unverschlüsselten Direktnachrichten liegen im
Klartext in der Datenbank. Sprache läuft über den Medienserver des Betreibers und ist nicht Ende-zu-Ende verschlüsselt.

## Grundsätze

- **Keine festen Adressen im Code.** Alle Adressen sind Konfiguration; derselbe Build läuft bei jedem Betreiber
  ([Adressregel](docs/entwicklung/adressregel.md)).
- **Selbst gebaut statt zusammengesteckt.** Der Medienserver ist eigener Code (Go-Module wie Pion sind erlaubt, keine
  fertigen Server wie LiveKit).
- **Das Handbuch ist Teil der Software.** Codeänderungen brauchen eine Handbuchänderung, sonst scheitert der Commit
  ([Pflege](docs/entwicklung/handbuch-pflege.md)).
- **Ehrlicher Stand.** Dokumentation über Nichtvorhandenes ist als *geplant* gekennzeichnet.

## Schnellstart für Entwickler

Voraussetzung: Go 1.26 oder neuer, für den Web-Client Node.js 22.

```text
make hooks     Git-Hooks einrichten (einmalig)
make check     alles prüfen, was auch die CI prüft
make web       Web-Client bauen (wird in den Server eingebettet)
make build     Server bauen: bin/speakeasyd
```

`make help` listet alle Aufgaben. Einen Server einrichten: [Server installieren](docs/manual/server/installation.md).

## Aufbau

| Ordner | Inhalt |
|---|---|
| `cmd/speakeasyd` | Startprogramm des Servers und Admin-Befehle |
| `internal/` | Konten, Räume und Ereignisse, Rechte, Anrufe, Medienserver, verwaltete Datenbank, Konfiguration, HTTP- und WebSocket-Schnittstelle |
| `protocol/` | JSON-Schemata der Schnittstellen |
| `clients/` | Web-Client und Desktop-App (Electron); Mobil und Fernhilfe-Helfer noch nicht gebaut |
| `deploy/` | Betriebsdateien (systemd, Caddy, Sicherung); `.env.example` wird aus dem Code erzeugt |
| `tools/` | Prüfwerkzeuge: Adressregel, Handbuch, erzeugte Dokumentation |
| `docs/manual/` | Handbuch für Betreiber und Nutzer |
| `docs/entwicklung/` | Regeln für Mitwirkende |
| `docs/plan/` | Entwicklungsplan mit Begründungen und Roadmap |
| `docs/adr/` | Einzelne Entscheidungen mit Datum |

Das GitHub-Wiki ist eine automatisch erzeugte Spiegelung von `docs/` ([Pflege](docs/entwicklung/handbuch-pflege.md));
bearbeitet wird nur im Repository.

## Lizenz

[AGPL-3.0-or-later](LICENSE). Protokollschemata und das künftige Bot-SDK: Apache-2.0. Abhängigkeiten und ihre
Lizenzen: [THIRD_PARTY.md](THIRD_PARTY.md).
