---
titel: Server betreiben
zielgruppe: Server-Betreiber
stand: aktuell
geprüft: 2026-12-05
seit: M1
---

# Server betreiben

> **Umfang heute (M1-Fundament):** Der Server startet, prüft seine Konfiguration, schreibt seinen Namen fest und beantwortet drei Anfragen (siehe [Schnittstellen](schnittstellen.md)). Konten, Nachrichten, Anhänge und Anrufe sind noch **nicht** gebaut. Die Abschnitte unten beschreiben ausschließlich, was es heute gibt.

## Starten und beenden

```text
shipitd            Server starten
shipitd -version   Version ausgeben
shipitd -check-config   Konfiguration prüfen, ohne zu starten und ohne etwas zu speichern
```

Alle Einstellungen kommen aus Umgebungsvariablen oder einer Konfigurationsdatei ([Konfigurationsreferenz](konfigurationsreferenz.md)). Der Server kennt keine eingebauten Adressen.

Beispiel einer Versionsausgabe:

```text
shipitd 0.0.1-dev (lokal), API 1
```

Das Beenden mit `SIGTERM` oder `Strg+C` ist sauber: laufende Anfragen werden bis zu 15 Sekunden zu Ende bearbeitet.

## Konfiguration prüfen

`shipitd -check-config` beendet sich mit Code `0` („Konfiguration in Ordnung.“) oder mit Code `2` und einer Liste aller Probleme. Beispiel ohne jede Einstellung:

```text
Konfiguration ungültig:
Pflichtwert SHIPIT_SERVER_NAME fehlt (kein Standardwert; siehe Konfigurationsreferenz im Handbuch)
Pflichtwert SHIPIT_PUBLIC_BASE_URL fehlt (kein Standardwert; siehe Konfigurationsreferenz im Handbuch)
Pflichtwert SHIPIT_DATA_DIR fehlt (kein Standardwert; siehe Konfigurationsreferenz im Handbuch)
```

## Der Servername ist fest

Beim **ersten Start** schreibt der Server `SHIPIT_SERVER_NAME` in die Datei `identity.json` im Datenverzeichnis. Ab dann vergleicht er bei jedem Start:

```text
servername weicht vom gespeicherten Namen ab: gespeichert "chat.example.org", konfiguriert "neu.example.org" (siehe Handbuch, Servername)
```

Der Server startet dann nicht (Exit-Code `2`). **Grund:** Der Servername steckt in jeder Kennung (`@anna:chat.example.org`). Ändert er sich, sind alle Kennungen ungültig.

- Du kannst **die erreichbare Adresse** ändern (`SHIPIT_PUBLIC_BASE_URL`), ohne dass etwas bricht. Name und Adresse sind absichtlich getrennt.
- Den **Servernamen** zu ändern ist **nicht vorgesehen**. Wähle ihn zu Beginn mit Bedacht. Ein Umzug auf einen neuen Namen wird erst mit der Kontoumzug-Funktion (Meilenstein M9) möglich.
- `identity.json` gehört in die Datensicherung. Fehlt die Datei, schreibt der Server beim nächsten Start den *konfigurierten* Namen neu fest. Stelle deshalb bei einer Wiederherstellung sicher, dass der Name zur wiederhergestellten Datenbank passt.

## Dateien und Rechte

| Pfad | Inhalt | Rechte |
|---|---|---|
| `<SHIPIT_DATA_DIR>/` | alle Daten des Servers | `0700` (nur der Benutzer des Servers) |
| `<SHIPIT_DATA_DIR>/identity.json` | festgeschriebener Servername und Zeitpunkt | `0600` |

Der Server läuft **nicht als root**. Lege einen eigenen Benutzer an und gib ihm nur das Datenverzeichnis.

## Protokolle

Der Server schreibt Textprotokolle nach `stderr` (bei systemd: ins Journal). Die Ausführlichkeit steuert `SHIPIT_LOG_LEVEL`. Beim Start erscheint eine Zeile mit der Konfiguration; sie enthält **keine** Geheimnisse. Protokolle enthalten nie Passwörter, Token oder Nachrichteninhalte.

## Hinter einem Reverse-Proxy

Der Server spricht nur Klartext-HTTP auf `SHIPIT_LISTEN` und ist dafür gedacht, **hinter einem Reverse-Proxy** zu laufen, der TLS übernimmt. Der Proxy leitet alle Pfade weiter und muss `https` nach außen anbieten, sonst verweigern Browser Mikrofon und Bildschirmfreigabe. Eine Beispielkonfiguration für Caddy folgt mit der Installationsanleitung (siehe [Installation](installation.md)).

## Fehlerbehebung

| Meldung oder Verhalten | Ursache | Abhilfe |
|---|---|---|
| `Pflichtwert … fehlt` | Pflichteinstellung nicht gesetzt | Wert setzen ([Konfigurationsreferenz](konfigurationsreferenz.md)) |
| `unbekannte Einstellung SHIPIT_…` | Tippfehler im Namen | Schreibweise prüfen; die Referenz listet alle gültigen Namen |
| `servername weicht vom gespeicherten Namen ab` | Name wurde nach dem ersten Start geändert | Alten Namen zurücksetzen ([Der Servername ist fest](#der-servername-ist-fest)) |
| `http ist nur mit SHIPIT_ALLOW_INSECURE_HTTP=true erlaubt` | Öffentliche Adresse beginnt mit `http://` | `https://` verwenden; `http` nur für lokale Entwicklung |
| `ungültiger Servername … IP-Adressen sind als Servername nicht erlaubt` | Servername ist eine IP-Adresse | Einen Hostnamen verwenden, z. B. `chat.example.org` |
| Exit-Code `2` beim Start | Konfiguration ungültig oder Namenskonflikt | Die Ausgabe nennt jedes Problem einzeln |
