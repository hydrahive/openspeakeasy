---
titel: "ADR 0011: Installation durch Fremde"
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-06
seit: M1
---

# ADR 0011: Installation durch Fremde

> **Status: entschieden** (2026-12-06, 15:46). Gebaut ist davon noch nichts; die Scheiben unten werden einzeln umgesetzt. Ein Einrichtungsassistent und ein mitgelieferter Datenbankserver sind **Erweiterungen des Plans** auf Wunsch des Auftraggebers.

Datum: 2026-12-06

## Anlass

Der Auftraggeber testet die Sprachverbindung aus einem zweiten, getrennten Netz erst, wenn sich ein ihm unbekannter Nutzer die Software **selbst installieren** kann. Heute braucht ein Fremder acht Handgriffe (PostgreSQL und Caddy installieren, Datenbank anlegen, Einstellungsdatei und systemd-Einheit schreiben, ersten Besitzer auf der Kommandozeile anlegen, Ports freigeben). Das schafft ohne Linux-Kenntnisse niemand.

## Entscheidungen des Auftraggebers (2026-12-06)

1. **Plattform:** zunächst **Linux**. Windows und macOS sind nicht Teil dieses Schritts.
2. **Datenbank:** **PostgreSQL wird mitgebracht**, „alles, was für den Betrieb nötig ist". PostgreSQL bleibt Pflicht (ADR 0002); neu ist nur, dass der Server sie selbst einrichtet und betreibt, statt dass der Betreiber sie installiert. Eine fremde Datenbank über `SPEAKEASY_DATABASE_URL` bleibt möglich.
3. **HTTPS:** **beide Fälle** müssen gehen: mit eigener Domain (öffentliches Zertifikat) und im Heimnetz ohne Domain.
4. **B4** (Proxy-Kopfzeilen nur von vertrauenswürdigen Proxys) ist umgesetzt (Commit 54309ee).
5. **HTTPS macht `speakeasyd` selbst** (Frage 1, Antwort A, 15:46): mit Domain ein öffentliches Zertifikat über ACME (`acme/autocert` aus den schon eingebundenen Go-Erweiterungsmodulen), im Heimnetz ein selbst erzeugtes. Caddy entfällt als Voraussetzung; ein vorhandener Reverse-Proxy bleibt möglich.
6. **PostgreSQL kommt im Archiv mit** (Frage 2, Antwort A, 15:46): in der CI aus den Quellen übersetzt, mit möglichst wenigen Abhängigkeiten. Als Rückfall installiert der Installer PostgreSQL über die Paketverwaltung der Verteilung (zuerst Ubuntu/Debian).
   **Archiv verworfen am 07.12.2026, ersetzt durch deploy/install.sh.**

## Was geprüft ist (am 2026-12-06 auf dem Entwicklungsrechner und im Testcontainer)

- Ein PostgreSQL 18 lässt sich **ohne Netzwerkport** über einen Unix-Socket in einem eigenen Ordner betreiben (`initdb`, `pg_ctl`): Das macht `tools/devdb/devdb.sh` seit M1 für alle Tests. Ein solcher Betrieb braucht **kein Datenbankpasswort**, weil nur der Besitzer des Ordners (Rechte 0700) den Socket erreicht.
- Das Verzeichnis der PostgreSQL-Programme ist klein: Programme 16 MB, Bibliotheken 32 MB, Daten 4 MB.
- Die **Pakete der Linux-Verteilungen sind nicht übertragbar**: Das Programm `postgres` hängt an rund 30 Systembibliotheken (unter anderem ICU 78, OpenSSL 3, LDAP, Kerberos, PAM, systemd, liburing, libxml2). Ein Archiv, das aus dem Paket einer Verteilung gebaut wird, läuft auf einer anderen Verteilung oder Version nicht verlässlich.
- Der Testcontainer läuft mit Ubuntu 26.04, PostgreSQL 18.6 und Caddy 2.6.2.
- **Selbst erzeugtes Zertifikat und Mikrofon** (Probe mit einem kleinen Go-Server und echtem Chromium 153, Zertifikat von `crypto/x509` erzeugt, Adresse `127.0.0.1`): Ohne Ausnahme lädt die Seite **gar nicht** (`ERR_CERT_AUTHORITY_INVALID`). Hat der Nutzer die Warnung einmal bestätigt, ist die Seite ein **sicherer Kontext** (`isSecureContext` wahr) und das Mikrofon wird **erlaubt**. Damit funktioniert Sprache im Heimnetz mit einem selbst erzeugten Zertifikat, **wenn der Nutzer die Warnung bestätigt**. Das ist für Fremde eine Hürde, die der Assistent erklären muss (oder er führt zum Import des Wurzelzertifikats). **Nicht geprüft:** Firefox, Safari, Mobilgeräte, und das Verhalten bei einer Adresse, die kein Loopback ist (die Probe lief gegen `127.0.0.1`).

## Was nicht geprüft werden kann

- Auf dem Entwicklungsrechner sind Downloads, Binär-Installationen und das Übersetzen fremder Quellen gesperrt. Ein **übertragbares PostgreSQL-Archiv** lässt sich deshalb hier **nicht bauen und nicht prüfen**. Es kann nur in der CI (GitHub Actions) entstehen und dort geprüft werden. Ich kann den Ablauf schreiben, aber nicht am Rechner ausprobieren.
- Windows und macOS: nicht Teil dieses Schritts, also auch nicht geprüft.

## Umsetzung (beschlossen)

Scheiben, jede mit Test, Handbuch und Beleg:

1. **Verwaltete Datenbank:** `speakeasyd` richtet bei Bedarf ein eigenes PostgreSQL im Datenverzeichnis ein (nur Unix-Socket, kein Passwort), startet und beendet es mit sich und prüft vor dem Start die Version. Testbar auf dem Entwicklungsrechner mit den vorhandenen Programmen (`PGBIN`).
2. **Einrichtungsassistent im Browser:** Ohne Konfiguration startet `speakeasyd` im Einrichtungsmodus und lauscht nur auf der eigenen Maschine. Der Assistent fragt Servername und Erreichbarkeit ab, legt die Datenbank an, erzeugt den ersten Besitzer und zeigt den ersten Einladungslink. Browser-Test mit echtem Chromium.
3. **HTTPS im Server:** ACME für Domains (Ports 80/443 direkt am Server), selbst erzeugtes Zertifikat im Heimnetz, Betrieb hinter einem Proxy weiter möglich.
4. **Archiv für Linux** mit Dienstanlage (systemd) und dem Datenbankserver. Das Archiv wird in der CI gebaut und dort geprüft.
5. **Erreichbarkeitsprüfung:** Der Assistent sagt klar, was fehlt (Ports, Zertifikat, Medienport).

Grenzen, die schon feststehen: Ein **Hauptversionswechsel** des mitgelieferten PostgreSQL ist kein automatischer Vorgang (Weg: Sicherung, neue Version, Wiederherstellung mit dem vorhandenen Skript). Hinter einem Heimrouter muss der Nutzer Ports weiterleiten; das kann kein Programm für ihn tun.

## Entschiedene Fragen

- **Frage 1, wer macht HTTPS?** Antwort A: `speakeasyd` selbst. Begründung: ein Programm weniger für Fremde; Caddy aus
  der Verteilung (2.6.2) ist nicht verlässlich vorhanden. Das ändert den Plan an der Stelle „Reverse-Proxy-Vorlage
  für Caddy“: Die Vorlage bleibt als Möglichkeit, ist aber keine Voraussetzung mehr.
- **Frage 2, woher kommt PostgreSQL?** Antwort A: im Archiv mitgebracht, in der CI übersetzt; Rückfall B über die
  Paketverwaltung.

## Folgen

- Die Lizenz von PostgreSQL (eigene, freizügige Lizenz) kommt in `THIRD_PARTY.md` und in den Archivinhalt. Der Prüfer `check-thirdparty` erfasst bisher nur Go-Module und npm-Pakete; ein mitgeliefertes Programm braucht eine eigene Zeile und eine Prüfung.
- Die Adressregel gilt weiter: Weder Assistent noch Archiv enthalten feste Adressen.
- `docs/manual/server/installation.md` bleibt **Entwurf**, bis ein Fremder die Installation ohne Hilfe schafft. Das ist die Abnahme dieses Schritts, nicht ein Test von mir.
