# Änderungsprotokoll

Format: neueste Version oben. Jede Version nennt, was sich für **Betreiber** und **Nutzer** ändert.
Handbuchseiten, die betroffen sind, werden im selben Eintrag genannt.

## [Unveröffentlicht] – M1 Fundament

### Neu
- Server `shipitd`: Start mit geprüfter Konfiguration, festgeschriebener Servername, Endpunkte `/healthz`, `/config`, `/.well-known/shipit/server`.
- Konfiguration nur über Umgebungsvariablen und optionale Datei; Pflichtwerte ohne Standard; Tippfehler in `SHIPIT_*`-Namen werden gemeldet.
- Kennungen `@name:servername` und `!zufall:servername`.
- Prüfwerkzeuge: Adressregel (`check-addresses`), Handbuch (`docs-check`), erzeugte Dokumentation (`gen-config-docs`).
- Handbuch-Gerüst für Server und alle vier Clients (Clients als „geplant“ gekennzeichnet).

### Handbuch
- [Server betreiben](docs/manual/server/betrieb.md), [Konfigurationsreferenz](docs/manual/server/konfigurationsreferenz.md), [Schnittstellen](docs/manual/server/schnittstellen.md), [Kennungen und Begriffe](docs/manual/konzepte/kennungen.md).
