---
titel: Kennungen und Begriffe
zielgruppe: alle
stand: aktuell
geprüft: 2026-12-06
seit: M1
---

# Kennungen und Begriffe

## Kennungen

Jede Person und jeder Raum hat eine Kennung, die den **Server nennt, auf dem sie zu Hause ist**:

| Art | Form | Beispiel |
|---|---|---|
| Benutzer | `@name:servername` | `@anna:chat.example.org` |
| Raum | `!zufall:servername` | `!k3j2h5g6f7d8s9a0:chat.example.org` |

Regeln, die der Server prüft:

- Der lokale Teil (vor dem Doppelpunkt) besteht aus Kleinbuchstaben, Ziffern und `. _ = -`, 1 bis 64 Zeichen.
- Der Servername ist ein kleingeschriebener Hostname mit mindestens zwei Teilen, optional mit Port (`chat.example.org:8443`). IP-Adressen, `localhost`, Schemata und Pfade sind **nicht** erlaubt.
- Räume bekommen 128 Bit Zufall; sie lassen sich nicht erraten.

## Warum der Servername in der Kennung steckt

Das System ist von Anfang an für **mehrere unabhängige Server** gebaut. Wenn später zwei Communitys einen Raum teilen, muss jede Kennung eindeutig sagen, welcher Server dafür zuständig ist. Darum steckt der Name von Anfang an in jeder Kennung, auch wenn es heute nur einen Server gibt.

**Name und Adresse sind getrennt:**

- Der **Servername** ist die Identität. Er steht in Kennungen und ist nach dem ersten Start fest ([Server betreiben](../server/betrieb.md#der-servername-ist-fest)).
- Die **öffentliche Adresse** ist, wo Clients den Server erreichen. Sie darf sich ändern. Wer `SPEAKEASY_PUBLIC_BASE_URL` nicht setzt, braucht gar keine: Es gilt die Adresse, unter der der Browser den Server aufruft ([ADR 0007](../../adr/0007-adresse-aus-der-anfrage.md)).

## Keine festen Adressen

Weder Server noch Clients enthalten feste IP-Adressen oder Domains. Ein Client hat **keinen eingebauten Server**: Man gibt eine Serveradresse ein oder öffnet einen Einladungslink. Alle Betreiber bauen dieselbe Software, nur die Konfiguration unterscheidet sich. Die Regel und ihre Durchsetzung stehen in [Adressregel](../../entwicklung/adressregel.md).

## Wörterverzeichnis

Diese Wörter bedeuten im ganzen Handbuch immer dasselbe.

| Begriff | Bedeutung |
|---|---|
| **Server** | Eine Installation von `speakeasyd` mit eigener Datenbank und eigenem Servernamen |
| **Community** | Eine Gruppe von Mitgliedern auf einem Server, mit Kanälen und Rollen |
| **Kanal** | Ein dauerhafter Text- oder Sprachraum innerhalb einer Community |
| **Thread** | Eine Unterhaltung zu einer Nachricht, getrennt vom Hauptkanal (z. B. eine Supportfrage) |
| **Raum** | Technischer Oberbegriff für Kanal, Thread und Direktnachricht |
| **Server** (eines Raums) | Der Server, auf dem ein Raum liegt und der für ihn maßgeblich ist (Mitgliedschaft, Rollen, Reihenfolge). Server reden nicht miteinander (keine Föderation). |
| **Gerät** | Eine Anmeldung eines Nutzers auf einem Browser oder einer App |
| **Client** | Programm des Nutzers: Web-App, Desktop-App, Mobil-App |
| **Fernhilfe-Helfer** | Kleines Programm auf dem Rechner, der freigibt; nötig für Fernsteuerung (siehe [Fernhilfe-Helfer](../clients/fernhilfe-helfer.md)) |
| **Fähigkeit** | Eine einzeln erteilbare Erlaubnis in einer Fernhilfesitzung: Ansicht, Maus und Tastatur, Zwischenablage, Dateien |
