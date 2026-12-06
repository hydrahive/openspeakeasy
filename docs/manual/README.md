---
titel: Handbuch OpenSpeakeasy
zielgruppe: alle
stand: aktuell
geprüft: 2026-12-05
seit: M1
---

# Handbuch OpenSpeakeasy

OpenSpeakeasy ist ein selbst gehostetes Kommunikationssystem, das mehrere Teams auf eigenen Servern installieren können. Jeder Server ist ein **Knoten** mit eigenen Konten, Räumen und Daten. Menschen nutzen ihn im Web (Desktop- und Mobil-Clients sind geplant); Agenten sollen ihn über eine API und MCP benutzen (**geplant**, Entwurf: [ADR 0012](../adr/0012-knoten-agenten-verzeichnis.md)). Funktionen: Text, Sprache und später Video, Bildschirmfreigabe, gemeinsamer Editor und Fernhilfe. Jeder Betreiber hostet seinen eigenen Server; Server teilen keine Räume ([ADR 0013](../adr/0013-keine-foederation.md)), ein Client verbindet sich aber mit mehreren Servern (geplant, M7).

> **Wo steht das Projekt?** Es ist im Aufbau (Meilenstein M1, noch nicht abgenommen: [Abnahmematrix](../entwicklung/abnahme-m1.md)). Heute gibt es einen Server (Knoten) mit Konten, Einladungen, Anmeldung, Räumen, Textnachrichten in Echtzeit, Direktnachrichten, Anhängen, Anwesenheit, Sicherung und einem **privaten Sprachgespräch** zwischen zwei Nutzern, dazu einen **Web-Client**. Das alles ist auf **einem Rechner** im Test belegt; ein Gespräch aus zwei getrennten Netzen und der Betrieb auf einem fremden Rechner sind **nicht** belegt. **Noch nicht gebaut** sind der Installationsassistent, Desktop- und Mobil-Clients, der Agenten-Zugang, MCP und der Austausch zwischen Knoten. Jede Seite trägt im Kopf ihren Stand; Seiten über Nichtvorhandenes sind als **geplant** gekennzeichnet. Der Gesamtfahrplan steht im [Entwicklungsplan](../plan/entwicklungsplan.md).

## Ich betreibe einen Server

| Seite | Stand |
|---|---|
| [Server installieren](server/installation.md) | Entwurf |
| [Konfigurationsreferenz](server/konfigurationsreferenz.md) | erzeugt aus dem Code |
| [Server betreiben](server/betrieb.md) | aktuell |
| [Schnittstellen des Servers](server/schnittstellen.md) | erzeugt aus dem Code |

## Ich benutze einen Client

| Client | Seite | Stand |
|---|---|---|
| Browser (Desktop) | [Web-Client](clients/web.md) | aktuell (Konten; Nachrichten und Anrufe noch nicht gebaut) |
| Windows, Linux, macOS | [Desktop-Client](clients/desktop.md) | geplant (M6) |
| Android, iPhone | [Mobile Clients](clients/mobil.md) | geplant (M9) |
| Hilfe für fremde Rechner | [Fernhilfe-Helfer](clients/fernhilfe-helfer.md) | geplant (M6) |

## Aufgaben (Schritt für Schritt)

Hier entstehen Anleitungen, sobald die Funktionen existieren, zum Beispiel „Jemandem bei einem Fehler helfen“ oder „Eine Fernhilfesitzung beenden“. Siehe [Anleitungen](anleitungen/README.md).

## Wie das System gedacht ist

| Seite | Stand |
|---|---|
| [Kennungen und Begriffe](konzepte/kennungen.md) | aktuell |
| [Protokoll und Schnittstellen im Überblick](konzepte/protokoll.md) | aktuell |

## Für Mitwirkende

- [Wie das Handbuch gepflegt wird](../entwicklung/handbuch-pflege.md)
- [Adressregel: keine festen Adressen im Code](../entwicklung/adressregel.md)
- [Abhängigkeiten von Dritten (T15)](../entwicklung/abhaengigkeiten.md)
- [Mitmachen](../../CONTRIBUTING.md)

## So liest du den Stand einer Seite

| Stand | Bedeutung |
|---|---|
| **aktuell** | gegen die laufende Software geprüft, Prüfdatum im Kopf der Seite |
| **erzeugt** | entsteht automatisch aus dem Code und kann nicht abweichen |
| **geplant** | beschreibt eine Funktion, die es noch nicht gibt |
| **Entwurf** | unvollständig oder ungeprüft |
