---
titel: Server installieren
zielgruppe: Server-Betreiber
stand: entwurf
seit: M1
---

# Server installieren

> **Status: Entwurf** – Es gibt noch keine Betriebsdateien (Docker Compose, Reverse-Proxy-Vorlage, Datensicherung) und keine fertigen Pakete. Diese Seite hält fest, was heute möglich ist und was noch fehlt. Sie wird zur vollständigen Anleitung, sobald der erste Meilenstein (M1) die Betriebsdateien enthält.

## Was heute möglich ist: aus dem Quelltext bauen und lokal starten

Voraussetzung: **Go 1.26** oder neuer.

```text
make build                      baut bin/shipitd
cp deploy/.env.example .env     Vorlage kopieren und eigene Werte eintragen
```

Die Datei `.env` ist deine Konfiguration. Die Vorlage `deploy/.env.example` enthält nur reservierte Platzhalter (`chat.example.org`); du trägst **deine** Werte ein. `.env` gehört nicht in Git.

Zum Ausprobieren auf dem eigenen Rechner:

```text
SHIPIT_SERVER_NAME=chat.example.org \
SHIPIT_PUBLIC_BASE_URL=http://chat.example.org \
SHIPIT_ALLOW_INSECURE_HTTP=true \
SHIPIT_DATA_DIR=/tmp/shipit-test \
SHIPIT_LISTEN=127.0.0.1:8080 \
./bin/shipitd
```

Danach antwortet `http://127.0.0.1:8080/healthz` mit `{"status":"ok"}`. Das ist **nur zum Ausprobieren**: Für den echten Betrieb ist `https` Pflicht.

## Was noch fehlt

| Baustein | Stand |
|---|---|
| Docker-Compose-Aufbau (Server, Datenbank, Medienserver, Reverse-Proxy) | geplant (M1) |
| Reverse-Proxy-Vorlage mit automatischem TLS | geplant (M1) |
| Datenbank-Anbindung (PostgreSQL) und Datensicherung | geplant (M1) |
| Medienserver (LiveKit) mit TURN | geplant (M1) |
| Fertige Pakete (Binärdateien je Plattform) | geplant |

Eine Anleitung für etwas, das es nicht gibt, schreiben wir nicht: Diese Seite wächst mit den Bausteinen.
