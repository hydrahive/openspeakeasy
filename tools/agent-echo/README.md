# agent-echo – Beispiel-Agent

Ein kleiner Agent, der auf Erwähnungen antwortet. Vorlage für eigene Agenten, siehe
[Agenten anbinden](../../docs/manual/anleitungen/agenten.md).

1. Im Web-Client: Menü → **Agenten** → Agent anlegen (z. B. `echo`), dann **Schlüssel anlegen** und kopieren.
   Ohne Oberfläche geht das auch per API (`POST /api/v1/agents`, `POST /api/v1/agents/{id}/keys`).
2. Starten (Go 1.26):
   ```sh
   SPEAKEASY_URL=https://chat.example.org SPEAKEASY_AGENT_KEY=ose_… go run ./tools/agent-echo
   ```
3. In einem Raum, den der Agent lesen darf (offene Räume, private nur als Mitglied), `@echo_von_<du>` erwähnen.
   Der Agent antwortet im Faden.

Verschlüsselte Räume und Direktnachrichten liest ein Agent in dieser Version nicht.
