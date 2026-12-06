# Entwicklungskonfiguration

Hier liegt Konfiguration **nur für lokale Entwicklung**. Loopback-Adressen sind hier nach der Adressregel erlaubt
(siehe [docs/entwicklung/adressregel.md](../../docs/entwicklung/adressregel.md)). Nichts hiervon gehört in den Betrieb.

Schnellstart:

```text
make build
SPEAKEASY_SERVER_NAME=dev.example.org SPEAKEASY_PUBLIC_BASE_URL=http://localhost:8080 \
SPEAKEASY_ALLOW_INSECURE_HTTP=true SPEAKEASY_DATA_DIR=/tmp/speakeasy-dev SPEAKEASY_LISTEN=localhost:8080 ./bin/speakeasyd
```
