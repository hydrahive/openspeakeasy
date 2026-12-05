---
titel: Handbuch shipit-connect
zielgruppe: alle
stand: aktuell
geprüft: 2026-12-05
seit: M1
---

# Handbuch shipit-connect

shipit-connect ist ein selbst gehosteter Messenger für Coding-Communities: Text, Sprache und später Video, Bildschirmfreigabe, gemeinsamer Editor und Fernhilfe. Jeder Betreiber hostet seinen eigenen Server; langfristig können unabhängige Server Räume teilen.

> **Wo steht das Projekt?** Es ist im Aufbau (Meilenstein M1, Scheibe 1 von mehreren). Heute gibt es: einen Server mit geprüfter Konfiguration, festgeschriebenem Servernamen, PostgreSQL-Anbindung, **Konten, Anmeldung und Einladungen** sowie einen **Web-Client** dafür. Es gibt **noch keine Nachrichten, Kanäle und Anrufe.** Jede Seite trägt im Kopf ihren Stand; Seiten über Nichtvorhandenes sind als **geplant** gekennzeichnet. Der Gesamtfahrplan steht im [Entwicklungsplan](../plan/entwicklungsplan.md).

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
