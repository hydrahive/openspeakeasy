---
titel: Handbuch OpenSpeakeasy
zielgruppe: alle
stand: aktuell
geprüft: 2026-12-09
seit: M1
---

# Handbuch OpenSpeakeasy

> **Neu hier?** → **[Loslegen – Server, Apps und Updates](anleitungen/loslegen.md)**: wo es die Desktop-App für
> Windows und Linux gibt, wie man sie installiert, wie man einen Server aufsetzt und aktuell hält.

OpenSpeakeasy ist ein selbst gehostetes Kommunikationssystem, das mehrere Teams auf eigenen Servern installieren können. Jeder Server ist ein **Knoten** mit eigenen Konten, Räumen und Daten. Menschen nutzen ihn im Browser oder in der Desktop-App für Windows und Linux (Handy-Apps sind geplant); Agenten sollen ihn über eine API und MCP benutzen (**geplant**, Entwurf: [ADR 0012](../adr/0012-knoten-agenten-verzeichnis.md)). Jeder Betreiber hostet seinen eigenen Server; Server teilen keine Räume ([ADR 0013](../adr/0013-keine-foederation.md)), ein Client verbindet sich aber mit mehreren Servern (geplant, M7).

> **Wo steht das Projekt?** Es ist im Aufbau und erst als Vorabversion verfügbar. **Gebaut** sind: Server mit Einrichtungsassistent und Installationsskript, Konten und Einladungen, Räume und Textnachrichten in Echtzeit, Direktnachrichten (meist Ende-zu-Ende verschlüsselt), verschlüsselte private Räume, mehrere Geräte je Konto, Anhänge, Anwesenheit, Hinweise bei neuen Nachrichten, **Sprachgespräche zu zweit** und **offene Sprachkanäle** mit Push-to-Talk, dazu Web-Client und Desktop-App. Geprüft ist das mit automatischen Tests auf **einem Rechner**; Gespräche aus getrennten Netzen und der Betrieb bei fremden Betreibern sind **nicht** systematisch belegt. **Noch nicht gebaut:** Kamera, Bildschirmfreigabe, Editor, Fernhilfe, Handy-Apps, macOS-App, Agenten-Zugang und MCP. Jede Seite trägt im Kopf ihren Stand; Seiten über Nichtvorhandenes sind als **geplant** gekennzeichnet. Der Gesamtfahrplan steht im [Entwicklungsplan](../plan/entwicklungsplan.md).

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
| Browser (Desktop) | [Web-Client](clients/web.md) | aktuell (Nachrichten, Direktnachrichten, Anrufe, Sprachkanäle, Hinweise) |
| Windows, Linux | [Desktop-Client](clients/desktop.md) | aktuell (erste Version, unsigniert; macOS geplant) |
| Android, iPhone | [Mobile Clients](clients/mobil.md) | geplant (M9) |
| Hilfe für fremde Rechner | [Fernhilfe-Helfer](clients/fernhilfe-helfer.md) | geplant (M6) |

## Aufgaben (Schritt für Schritt)

[Loslegen – Server, Apps und Updates](anleitungen/loslegen.md). Weitere Anleitungen entstehen mit den Funktionen, siehe [Anleitungen](anleitungen/README.md).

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
