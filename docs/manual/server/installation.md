---
titel: Server installieren
zielgruppe: Server-Betreiber
stand: entwurf
seit: M1
---

# Server installieren

> **Status: Entwurf** – Es gibt noch keine Betriebsdateien (Docker Compose, Reverse-Proxy-Vorlage, Datensicherung) und keine fertigen Pakete. Diese Seite hält fest, was heute möglich ist und was noch fehlt. Sie wird zur vollständigen Anleitung, sobald der erste Meilenstein (M1) die Betriebsdateien enthält.

## Was heute möglich ist: aus dem Quelltext bauen und lokal starten

Voraussetzungen:

- **Go 1.26** oder neuer.
- **PostgreSQL** (die Entwicklung läuft mit Version 18; andere Versionen sind **nicht geprüft**) mit einer leeren Datenbank und einem Benutzer, der darin Tabellen anlegen darf. Der Server legt beim Start die Tabellen selbst an (Migrationen).
- Zum Bauen der Weboberfläche **Node.js 22** und `npm`. Ohne sie baut der Server trotzdem, liefert dann aber keine Weboberfläche aus (nur die Programmschnittstelle).

```text
make web                        baut die Weboberfläche (clients/web) und bettet sie ein
make build                      baut bin/shipitd (mit eingebetteter Weboberfläche)
cp deploy/.env.example .env     Vorlage kopieren und eigene Werte eintragen
```

Die Datei `.env` ist deine Konfiguration. Die Vorlage `deploy/.env.example` enthält nur reservierte Platzhalter (`chat.example.org`); du trägst **deine** Werte ein. `.env` gehört nicht in Git.

Zum Ausprobieren auf dem eigenen Rechner:

```text
SHIPIT_SERVER_NAME=chat.example.org \
SHIPIT_PUBLIC_BASE_URL=http://chat.example.org \
SHIPIT_ALLOW_INSECURE_HTTP=true \
SHIPIT_DATA_DIR=/tmp/shipit-test \
SHIPIT_DATABASE_URL=postgres://<benutzer>:<passwort>@<host>/<datenbank> \
SHIPIT_LISTEN=127.0.0.1:8080 \
./bin/shipitd
```

Danach antwortet `http://127.0.0.1:8080/healthz` mit `{"status":"ok"}`. Das ist **nur zum Ausprobieren**: Für den echten Betrieb ist `https` Pflicht.

Anschließend legst du den ersten Besitzer an ([Server betreiben](betrieb.md), Abschnitt „Den ersten Besitzer anlegen“) und öffnest den Einladungslink im Browser.

## Was noch fehlt

| Baustein | Stand |
|---|---|
| Docker-Compose-Aufbau (Server, Datenbank, Medienserver, Reverse-Proxy) | geplant (M1) |
| Reverse-Proxy-Vorlage mit automatischem TLS | geplant (M1) |
| Datenbank-Anbindung (PostgreSQL) | gebaut (Server legt Tabellen selbst an); Betrieb **ohne** Anleitung für Einrichtung des Datenbankservers |
| Datensicherung (Datenbank und `identity.json`) | geplant (M1) |
| Medienserver (LiveKit) mit TURN | geplant (M1) |
| Fertige Pakete (Binärdateien je Plattform) | geplant |

Eine Anleitung für etwas, das es nicht gibt, schreiben wir nicht: Diese Seite wächst mit den Bausteinen.
