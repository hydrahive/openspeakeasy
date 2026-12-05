---
titel: Schnittstellen des Servers
zielgruppe: Entwickler, Betreiber
stand: erzeugt
seit: M1
---

<!-- ERZEUGT von tools/gen-config-docs. NICHT von Hand ändern: Änderungen gehen verloren und fallen in der Prüfung auf. -->

# Schnittstellen des Servers

Alle Antworten sind JSON und werden nicht zwischengespeichert. Diese Liste entsteht aus dem Code (`internal/httpapi`); sie enthält genau die Endpunkte, die der Server tatsächlich anbietet.

| Methode | Pfad | Anmeldung | Seit | Beschreibung |
|---|---|---|---|---|
| GET | `/healthz` | keine | M1 | Lebenszeichen für Reverse-Proxy und Überwachung. Verrät keine Konfiguration. |
| GET | `/config` | keine | M1 | Client-Konfiguration: Servername, öffentliche Adresse und Versionen. Hier holt jeder Client alles, was nicht im Build steht (keine Geheimnisse). |
| GET | `/.well-known/shipit/server` | keine | M1 | Erkennungsdokument: Clients und später andere Server erfahren hier, wer hinter einem Servernamen steckt und wo er erreichbar ist. |
