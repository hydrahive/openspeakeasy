# Entwicklungskonfiguration

Hier liegt Konfiguration **nur für lokale Entwicklung**. Loopback-Adressen sind hier nach der Adressregel erlaubt
(siehe [docs/entwicklung/adressregel.md](../../docs/entwicklung/adressregel.md)). Nichts hiervon gehört in den Betrieb.

Schnellstart:

```text
make build
SHIPIT_SERVER_NAME=dev.example.org SHIPIT_PUBLIC_BASE_URL=http://localhost:8080 \
SHIPIT_ALLOW_INSECURE_HTTP=true SHIPIT_DATA_DIR=/tmp/shipit-dev SHIPIT_LISTEN=localhost:8080 ./bin/shipitd
```
