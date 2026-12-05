---
titel: Server installieren
zielgruppe: Server-Betreiber
stand: entwurf
seit: M1
---

# Server installieren

> **Status: Entwurf** – Es gibt noch kein Docker Compose, keine Datensicherung und keine fertigen Pakete. Vorlagen für Caddy und systemd liegen unter `deploy/` (siehe unten). Diese Seite hält fest, was heute möglich ist und was noch fehlt. Sie wird zur vollständigen Anleitung, sobald der erste Meilenstein (M1) die Betriebsdateien enthält.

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

## Auf einem Linux-Server ohne Docker (geprüft am Testserver)

Diese Schritte entsprechen dem Testserver (Ubuntu 26.04 als Container, PostgreSQL 18, Caddy). Statt `chat.example.org` setzt du deine Adresse ein. **Nicht geprüft:** andere Linux-Verteilungen, ein echtes öffentliches Zertifikat.

1. **Pakete:** `postgresql` und `caddy` installieren (bei Ubuntu 26.04 in den Quellen der Verteilung).
2. **Datenbank:** Rolle `shipit` mit Passwort und Datenbank `shipit` anlegen (Besitzer `shipit`). Das Passwort kommt aus einem Zufallsgenerator.
3. **Programm:** `shipitd` bauen (`make web`, dann `make build`, siehe oben) und nach `/usr/local/bin/shipitd` kopieren. Die Binärdatei enthält den Web-Client und braucht keine weiteren Dateien.
4. **Benutzer und Einstellungen:** Systembenutzer `shipit` anlegen, `/etc/shipit/shipit.env` aus `deploy/systemd/shipit.env.example` erstellen (Rechte 640, Besitzer `root:shipit`). Die Vorlage enthält Platzhalter in spitzen Klammern (`<passwort>`, `<datenbank-adresse>`, `<adresse:port>`), die du ersetzt: Die Adressregel erlaubt in Betriebsdateien keine festen Adressen. Beim Testserver lauschte `shipitd` auf der lokalen Schleife des Containers (Port 8080), und die Datenbank lag im selben Container.
5. **Dienst:** `deploy/systemd/shipitd.service.example` nach `/etc/systemd/system/shipitd.service` kopieren, dann `systemctl enable --now shipitd`. Beim ersten Start legt der Server die Tabellen selbst an (Migrationen).
6. **Proxy:** `deploy/caddy/Caddyfile.example` nach `/etc/caddy/Caddyfile` kopieren, deine Adresse eintragen und `<shipitd-adresse>` durch den Wert von `SHIPIT_LISTEN` ersetzen, dann `systemctl reload caddy`. Die Vorlage selbst wurde mit eingesetzten Werten geprüft, nicht mit den Platzhaltern.
7. **Ersten Besitzer anlegen:** als Benutzer `shipit` mit geladener Einstellungsdatei `shipitd invite -role owner` ([Server betreiben](betrieb.md)).

Kontrolle: `https://<deine-adresse>/healthz` antwortet mit `{"status":"ok"}`, und `/.well-known/shipit/server` nennt deinen Servernamen. Was der Testlauf hinter dem Proxy ergeben hat, steht unter [Hinter einem Reverse-Proxy](betrieb.md#hinter-einem-reverse-proxy).

## Was noch fehlt

| Baustein | Stand |
|---|---|
| Docker-Compose-Aufbau (Server, Datenbank, Medienserver, Reverse-Proxy) | geplant (M1) |
| Reverse-Proxy-Vorlage für Caddy | gebaut und mit `tls internal` geprüft; **automatisches TLS über ein öffentliches Zertifikat nicht geprüft** |
| Datenbank-Anbindung (PostgreSQL) | gebaut (Server legt Tabellen selbst an); Betrieb **ohne** Anleitung für Einrichtung des Datenbankservers |
| Datensicherung (Datenbank und `identity.json`) | geplant (M1) |
| Medienserver (LiveKit) mit TURN | geplant (M1) |
| Fertige Pakete (Binärdateien je Plattform) | geplant |

Eine Anleitung für etwas, das es nicht gibt, schreiben wir nicht: Diese Seite wächst mit den Bausteinen.
