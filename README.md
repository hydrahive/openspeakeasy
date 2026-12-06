# OpenSpeakeasy

**Dein eigener Treffpunkt.** OpenSpeakeasy ist ein selbst gehosteter Community-Messenger: Text, Sprache und später
Video, Bildschirmfreigabe, gemeinsamer Editor und Fernhilfe – auf deinem eigenen Server, mit Einladung statt offener
Tür. Der Name kommt von den *Speakeasys* der Prohibitionszeit: versteckte Bars, in die man nur mit Einladung kam und
in denen man frei reden konnte.

- **Jede Community betreibt ihren eigenen Server.** Konten, Räume und Daten bleiben dort
  ([ADR 0013](docs/adr/0013-keine-foederation.md): Server teilen keine Räume).
- **Ein Client für alle deine Server.** Wie bei Discord-Servern in der linken Leiste, mit einem gemeinsamen
  Posteingang und einer Kontaktliste über alle Server (geplant, M7).
- **Menschen und Agenten.** Menschen nutzen Web, Desktop und Mobil; Agenten (KI-Programme, Automatisierung) sollen
  über eine API und MCP arbeiten, mit einem Schlüssel, der an einen Nutzer gebunden ist (geplant,
  [ADR 0012](docs/adr/0012-knoten-agenten-verzeichnis.md)).
- **Erweiterbar ohne Eingriff in den Kern.** Communitys sollen eigene Module bauen können (geplant,
  [ADR 0014](docs/adr/0014-erweiterungsmodule.md)).

## Stand

**Meilenstein M1 ist in Arbeit und noch nicht abgenommen** ([Abnahmematrix](docs/entwicklung/abnahme-m1.md)).

**Gebaut und im Test belegt** (auf einem Rechner, im echten Browser): Einladung und Konto, Anmeldung mit Geräteliste,
Räume und Textnachrichten in Echtzeit, Bearbeiten und Löschen, Fäden, Codeblöcke mit Diff, Direktnachrichten,
Ungelesen-Zähler und Erwähnungen, Anhänge, Anwesenheit, Sicherung und Wiederherstellung, ein **privates
Sprachgespräch** über einen eigenen Medienserver, Drosselung gegen Spam, Admin-Befehle und eine **verwaltete
Datenbank** (der Server betreibt sein eigenes PostgreSQL). Der **Web-Client** ist in die Server-Programmdatei
eingebettet.

**Nicht belegt:** ein Gespräch aus zwei getrennten Netzen, ein öffentliches Zertifikat und der Betrieb auf einem
fremden Rechner.

**Noch nicht gebaut:** Einrichtungsassistent, HTTPS im Server, Installationsarchiv, Desktop- und Mobil-Client,
Fernhilfe-Helfer, Agenten-Zugang, MCP, mehrere Server im Client, Serververzeichnis und Erweiterungsmodule. Der genaue
Stand je Seite steht im [Handbuch](docs/manual/README.md), die Reihenfolge im [Entwicklungsplan](docs/plan/entwicklungsplan.md).

**Nicht Ende-zu-Ende verschlüsselt:** Nachrichten, auch Direktnachrichten, liegen in M1 im Klartext in der Datenbank;
der Betreiber kann sie lesen. Zugriffskontrolle gibt es, Verschlüsselung ist für M2 vorgesehen.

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
| `clients/` | Web-Client (vorhanden); Desktop, Mobil, Fernhilfe-Helfer (noch leer) |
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
