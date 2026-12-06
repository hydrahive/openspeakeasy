---
titel: Server installieren
zielgruppe: Server-Betreiber
stand: entwurf
seit: M1
---

# Server installieren

> **Status: Entwurf** – Es gibt noch kein Docker Compose und keine fertigen Pakete. Vorlagen für Caddy und systemd liegen unter `deploy/` (siehe unten). Diese Seite hält fest, was heute möglich ist und was noch fehlt. Sie wird zur vollständigen Anleitung, sobald der erste Meilenstein (M1) die Betriebsdateien enthält.

## Was heute möglich ist: aus dem Quelltext bauen und lokal starten

Voraussetzungen:

- **Go 1.26** oder neuer.
- **PostgreSQL** (die Entwicklung läuft mit Version 18; andere Versionen sind **nicht geprüft**) mit einer leeren Datenbank und einem Benutzer, der darin Tabellen anlegen darf. Der Server legt beim Start die Tabellen selbst an (Migrationen).
- Zum Bauen der Weboberfläche **Node.js 22** und `npm`. Ohne sie baut der Server trotzdem, liefert dann aber keine Weboberfläche aus (nur die Programmschnittstelle).

```text
make web                        baut die Weboberfläche (clients/web) und bettet sie ein
make build                      baut bin/speakeasyd (mit eingebetteter Weboberfläche)
cp deploy/.env.example .env     Vorlage kopieren und eigene Werte eintragen
```

Die Datei `.env` ist deine Konfiguration. Die Vorlage `deploy/.env.example` enthält nur reservierte Platzhalter (`chat.example.org`); du trägst **deine** Werte ein. `.env` gehört nicht in Git. Für jede Variable steht ein Kommentar in der Vorlage; die vollständige Liste mit Standardwerten steht in der [Konfigurationsreferenz](konfigurationsreferenz.md) (dort auch `SPEAKEASY_RATE_*` für die Drosselung je Konto und `SPEAKEASY_ATTACH_QUOTA_MB`/`SPEAKEASY_ATTACH_MIN_FREE_MB` für das Anhangs-Kontingent, Prüfbericht M1/M2 — Näheres in [Betrieb](betrieb.md)).

Zum Ausprobieren auf dem eigenen Rechner:

```text
SPEAKEASY_SERVER_NAME=chat.example.org \
SPEAKEASY_PUBLIC_BASE_URL=http://chat.example.org \
SPEAKEASY_ALLOW_INSECURE_HTTP=true \
SPEAKEASY_DATA_DIR=/tmp/speakeasy-test \
SPEAKEASY_DATABASE_URL=postgres://<benutzer>:<passwort>@<host>/<datenbank> \
SPEAKEASY_LISTEN=127.0.0.1:8080 \
./bin/speakeasyd
```

Danach antwortet `http://127.0.0.1:8080/healthz` mit `{"status":"ok"}`. Das ist **nur zum Ausprobieren**: Für den echten Betrieb ist `https` Pflicht.

Anschließend legst du den ersten Besitzer an ([Server betreiben](betrieb.md), Abschnitt „Den ersten Besitzer anlegen“) und öffnest den Einladungslink im Browser.

## Ohne eigene Datenbank (verwaltete Datenbank)

Seit ADR 0011 braucht `speakeasyd` keinen eingerichteten Datenbankserver mehr. Ist `SPEAKEASY_DATABASE_URL` **nicht**
gesetzt, richtet der Server beim ersten Start selbst ein PostgreSQL im Datenverzeichnis ein und betreibt es:

- **Ort:** `<SPEAKEASY_DATA_DIR>/pg/data`; Protokoll in `<SPEAKEASY_DATA_DIR>/pg/server.log`.
- **Erreichbar nur über einen Unix-Socket** (kein Netzwerkport, kein Passwort). Der Socket liegt im kurzen
  Laufzeitverzeichnis des Benutzers (`$XDG_RUNTIME_DIR/speakeasy-pg-<Kennung>`, je Datenverzeichnis ein eigener Ordner), sonst in `<SPEAKEASY_DATA_DIR>/pg/s`. Der ganze Pfad darf
  höchstens 107 Byte lang sein (Grenze von PostgreSQL); sonst bricht der Start mit einer klaren Meldung ab. Wähle dann
  ein kürzeres Datenverzeichnis.
- **Programme:** `SPEAKEASY_PGBIN`, sonst `pgsql/bin` neben `speakeasyd` (so bringt es das spätere Archiv mit), sonst
  `/usr/lib/postgresql/<höchste Version>/bin`. Fehlen sie, nennt der Start, was zu tun ist.
- **Start und Ende:** Der Server startet die Datenbank mit sich und beendet sie sauber mit sich. Stürzt die Datenbank
  im Betrieb ab, beendet sich auch `speakeasyd` mit Fehler; systemd (`Restart=on-failure`) startet ihn neu.
- **Befehle** wie `speakeasyd invite` funktionieren damit auch: Läuft der Server, nutzen sie seine Datenbank; läuft er
  nicht, starten sie sie kurz selbst und beenden sie wieder.
- **Versionswechsel:** Passt die Datenbank im Datenordner nicht zur Hauptversion der Programme, startet der Server
  nicht und erklärt den Weg (Sicherung, neue Version, Wiederherstellung, siehe [Server betreiben](betrieb.md#sicherung-und-wiederherstellung)).
  Es gibt keine automatische Umstellung.

Geprüft auf dem Entwicklungsrechner mit PostgreSQL 18 aus der Verteilung: Erststart, Neustart mit vorhandenen Daten,
sauberes Ende, harter Abbruch von `speakeasyd` (die Datenbank läuft weiter, der nächste Start übernimmt sie), Absturz der
Datenbank (speakeasyd beendet sich), falsche Version, fehlende Programme, zu langer Socket-Pfad, `invite` mit und ohne
laufenden Server, Sicherung und Wiederherstellung. **Nicht geprüft:** ein mitgeliefertes PostgreSQL im Archiv
(kommt mit ADR 0011, Scheibe 4) und andere Verteilungen.

## Auf einem Linux-Server ohne Docker (geprüft am Testserver)

Diese Schritte entsprechen dem Testserver (Ubuntu 26.04 als Container, PostgreSQL 18, Caddy). Statt `chat.example.org` setzt du deine Adresse ein. **Nicht geprüft:** andere Linux-Verteilungen, ein echtes öffentliches Zertifikat.

1. **Pakete:** `postgresql` und `caddy` installieren (bei Ubuntu 26.04 in den Quellen der Verteilung).
2. **Datenbank:** Rolle `speakeasy` mit Passwort und Datenbank `speakeasy` anlegen (Besitzer `speakeasy`). Das Passwort kommt aus einem Zufallsgenerator.
3. **Programm:** `speakeasyd` bauen (`make web`, dann `make build`, siehe oben) und nach `/usr/local/bin/speakeasyd` kopieren. Die Binärdatei enthält den Web-Client und braucht keine weiteren Dateien.
4. **Benutzer und Einstellungen – zwei Wege:**
   - **Von Hand** (wie bisher): Systembenutzer `speakeasy` anlegen, `/etc/speakeasy/speakeasy.env` aus `deploy/systemd/speakeasy.env.example` erstellen (Rechte 640, Besitzer `root:speakeasy`). Die Vorlage enthält Platzhalter in spitzen Klammern (`<passwort>`, `<datenbank-adresse>`, `<adresse:port>`), die du ersetzt: Die Adressregel erlaubt in Betriebsdateien keine festen Adressen. Beim Testserver lauschte `speakeasyd` auf der lokalen Schleife des Containers (Port 8080), und die Datenbank lag im selben Container.
   - **Über den Einrichtungsassistenten** (ADR 0011, Scheibe 2): Systembenutzer `speakeasy` anlegen, aber `/etc/speakeasy/speakeasy.env` **weglassen**. Der Dienst startet dann beim ersten Mal im Einrichtungsmodus (nur auf `SPEAKEASY_SETUP_LISTEN`, Standard `127.0.0.1:8080`) und schreibt am Ende selbst eine vollständige Konfigurationsdatei nach `/var/lib/speakeasy/speakeasy.env` (so legt es die Unit-Datei fest, siehe unten). Einrichtungscode und Adresse stehen im Journal (`journalctl -u speakeasyd -f`); auf einem entfernten Server öffnest du zuerst einen Tunnel (`ssh -L 8080:127.0.0.1:8080 benutzer@server`) und dann `http://127.0.0.1:8080/#/einrichtung` im **eigenen** Browser. Näheres: [Server betreiben, Einrichtungsmodus](betrieb.md#einrichtungsmodus-erster-start-ohne-konfiguration). **Nicht geprüft:** dieser Weg unter einem echten systemd (siehe unten, „Was noch fehlt“); geprüft ist nur der Assistent selbst (ohne systemd) und die Unit-Datei wurde gelesen, nicht ausgeführt.
5. **Dienst:** `deploy/systemd/speakeasyd.service.example` nach `/etc/systemd/system/speakeasyd.service` kopieren, dann `systemctl enable --now speakeasyd`. Beim ersten Start legt der Server die Tabellen selbst an (Migrationen) — entweder sofort (Konfiguration von Hand vorhanden) oder nach Abschluss des Einrichtungsassistenten (siehe Schritt 4).
6. **Proxy:** `deploy/caddy/Caddyfile.example` nach `/etc/caddy/Caddyfile` kopieren, deine Adresse eintragen und `<speakeasyd-adresse>` durch den Wert von `SPEAKEASY_LISTEN` ersetzen, dann `systemctl reload caddy`. Die Vorlage selbst wurde mit eingesetzten Werten geprüft, nicht mit den Platzhaltern.
7. **Ersten Besitzer anlegen:** als Benutzer `speakeasy` mit geladener Einstellungsdatei `speakeasyd invite -role owner` ([Server betreiben](betrieb.md)).
8. **Medienport freigeben (für Sprachgespräche):** Der Server startet einen eigenen Medienserver auf **einem Port für UDP und TCP** (`SPEAKEASY_MEDIA_PORT`, Standard 7881; in `deploy/.env.example` beschrieben). Gib diesen Port in der Firewall des Servers für **beide Protokolle** von außen frei. Er läuft **nicht** über Caddy. Steht der Server hinter NAT, trage die öffentliche Adresse in `SPEAKEASY_MEDIA_PUBLIC_IPS` ein. Ohne diese Freigabe funktionieren Text, Dateien und Anwesenheit, aber **keine Gespräche** (der Client zeigt „Medienverbindung fehlgeschlagen.“). Näheres: [Medienserver und Anrufe](betrieb.md#medienserver-und-anrufe). **Nicht geprüft:** die Freigabe und ein Gespräch am Testserver aus einem anderen Netz.

**Proxy auf einem anderen Rechner:** Die Anleitung geht davon aus, dass Caddy auf demselben Rechner läuft und an `127.0.0.1` weiterleitet. Der Server glaubt die Kopfzeilen des Proxys (`X-Forwarded-For`, `X-Forwarded-Proto`) nur von dort. Steht der Proxy auf einem anderen Rechner, trage dessen Adresse oder Netz in `SPEAKEASY_TRUSTED_PROXIES` ein (siehe [Server betreiben](betrieb.md), „Adresse für die Sperre hinter einem Reverse-Proxy“). **Nicht geprüft:** ein Proxy auf einem anderen Rechner am Testserver.

**Ohne eigene Domain (Heimnetz, beliebiges Netz):** Lass `SPEAKEASY_PUBLIC_BASE_URL` **weg**. Der Server nimmt dann die Adresse, unter der du ihn im Browser aufrufst (IP, Name im Heimnetz, mehrere Namen), und braucht **keine Anpassung an dein Netz**: Ob `192.168.0.x`, `192.168.12.x`, `10.x` oder IPv6, und auch wenn sich die IP ändert, ändert sich nichts an der Einstellung (siehe [ADR 0007](../../adr/0007-adresse-aus-der-anfrage.md)). Setze zusätzlich `SPEAKEASY_TRUSTED_PROXY_HEADER=X-Forwarded-For`, damit der Server hinter dem Proxy erkennt, dass die Verbindung `https` ist. Als Proxy dient `deploy/caddy/Caddyfile.heimnetz.example`: Er nimmt jede Adresse an und stellt das Zertifikat beim ersten Aufruf selbst aus (eigene Stelle).

Am Testserver geprüft (Ubuntu 26.04, Caddy 2.6.2, Chromium 153): derselbe Server, **ohne Änderung**, über die IP des Rechners und über einen frei erfundenen Namen, der auf sie zeigt: Konto anlegen, Cookie (`__Host-`, `Secure`, `HttpOnly`, `SameSite=Strict`), Echtzeit über `wss://`, Löschen live. Einladungen aus der Weboberfläche tragen die Adresse, unter der du gerade eingeloggt bist.

**Grenzen im Heimnetz:**
- **Zertifikat:** Ohne Domain gibt es kein öffentliches Zertifikat. Der Browser meldet die eigene Stelle von Caddy als unbekannt, bis du deren Wurzelzertifikat (`pki/authorities/local/root.crt` im Datenverzeichnis von Caddy) importierst oder die Warnung bestätigst. Das ist eine Grenze des Heimnetzes, keine der Software.
- **Der Servername** (`SPEAKEASY_SERVER_NAME`) bleibt ein Pflichtwert und ein Name, keine IP (Kennungen sind `@name:servername`). Er erscheint in keiner Adresse, die ein Browser aufruft; für ein Heimnetz genügt ein ausgedachter Name. **Er lässt sich nach dem ersten Start nicht mehr ändern.**
- **Ohne `https` keine Anmeldung:** Über `http` lehnt der Server im Host-Modus ab (`insecure_transport`), sonst ginge das `Secure`-Cookie im Browser verloren. Nur zum Entwickeln gibt es `SPEAKEASY_ALLOW_INSECURE_HTTP=true`.
- **Eine Anmeldung gilt für eine Adresse:** Wer denselben Server über zwei Adressen öffnet (die IP-Adresse und einen Namen), meldet sich zweimal an. Konten und Räume sind dieselben.
- **`speakeasyd invite` auf der Kommandozeile** kennt die Adresse nicht und zeigt `<Adresse des Servers>/#/einladung/…`: Setze vorn die Adresse ein, unter der du den Server öffnest. Einladungen aus der Weboberfläche haben immer die richtige.
- **`ask` im Caddyfile** lässt Caddy Zertifikate nur ausstellen, wenn der Server antwortet. Es schützt nicht davor, dass jeder im Netz beliebige Namen anfragt: Nur für ein Netz verwenden, dem du vertraust.

Kontrolle: `https://<deine-adresse>/healthz` antwortet mit `{"status":"ok"}`, und `/.well-known/openspeakeasy/server` nennt deinen Servernamen. Was der Testlauf hinter dem Proxy ergeben hat, steht unter [Hinter einem Reverse-Proxy](betrieb.md#hinter-einem-reverse-proxy).

## HTTPS ohne Reverse-Proxy im Heimnetz (`SPEAKEASY_TLS=self`)

Mit `SPEAKEASY_TLS=self` spricht der Server auf `SPEAKEASY_LISTEN` selbst `https`, ohne Caddy und ohne Domain:

- Beim ersten Start legt er eine eigene Zertifizierungsstelle an: `<SPEAKEASY_DATA_DIR>/tls/ca.crt` und `ca.key`
  (Ordner `0700`, Dateien `0600`). Spätere Starts verwenden dieselbe Stelle.
- Für jeden aufgerufenen Namen (oder die IP, wenn der Browser keinen Namen schickt) stellt er sich ein Zertifikat aus,
  90 Tage gültig, rechtzeitig erneuert. Namen mit Unterstrich, Platzhalter (`*`) und ähnliche lehnt er ab.
- Im Startprotokoll stehen der Pfad von `ca.crt` und ihr SHA-256-Fingerabdruck (`tls_ca_fingerprint_sha256`). Damit
  prüfst du, ob die Warnung im Browser wirklich zu deinem Server gehört.
- **Browser:** Die Stelle ist ihm unbekannt. Entweder die Warnung einmal bestätigen oder `ca.crt` als Wurzelzertifikat
  importieren. Nach der Bestätigung gilt die Seite als sicher, und das Mikrofon funktioniert (Probe mit Chromium 153,
  siehe ADR 0011).
- **Optional `SPEAKEASY_HTTP_LISTEN`:** Ein zweiter Listener leitet jede `http`-Anfrage mit `308` auf `https` um;
  `/healthz` antwortet dort direkt.
- **Ports unter 1024** (die Standardports für `https` und `http`) darf der unprivilegierte Dienst nur mit
  `AmbientCapabilities=CAP_NET_BIND_SERVICE` öffnen. Die Zeile steht auskommentiert in der systemd-Vorlage.
- Die Sicherung (`speakeasy-backup.sh`) nimmt den Ordner `tls/` mit. `ca.key` ist ein Geheimnis wie der
  Signaturschlüssel. Geht er verloren, entsteht eine neue Stelle und jeder Browser warnt erneut.

Geprüft (Go-Tests mit echter Programmdatei, `cmd/speakeasyd/tls_e2e_test.go`, und von Hand): Handshake per Name und
per IP mit Prüfung gegen `ca.crt`, Ablehnung ohne `ca.crt`, gleiche Stelle beim zweiten Start, Ablehnung unzulässiger
Namen, Rechte, Weiterleitung `308`, Anmeldung über `https` ohne `SPEAKEASY_ALLOW_INSECURE_HTTP` (Cookie `Secure`),
keine Anmeldung über den `http`-Weiterleiter. **Nicht geprüft:** ein echter Browser gegen diesen Server (nur die Probe
aus ADR 0011 mit einem kleinen Testserver), der Import von `ca.crt` in Browser und Betriebssysteme, systemd mit
`CAP_NET_BIND_SERVICE`.

## HTTPS mit eigener Domain (`SPEAKEASY_TLS=acme`)

Mit `SPEAKEASY_TLS=acme` holt sich der Server selbst ein öffentliches Zertifikat (ACME-Protokoll, wie es zum Beispiel
Let's Encrypt anbietet) und erneuert es automatisch. Kein Caddy nötig, keine Browserwarnung.

- **Voraussetzungen:** `SPEAKEASY_PUBLIC_BASE_URL=https://<deine-domain>` (ein Hostname, keine IP). Der DNS-Eintrag
  der Domain zeigt auf den Server. Sonst bricht der Start mit einer klaren Meldung ab (Code 2).
- **Erreichbarkeit für die Prüfung durch die Ausgabestelle**, eines von beiden:
  - `SPEAKEASY_LISTEN` ist von außen auf Port 443 erreichbar (Prüfung TLS-ALPN-01), oder
  - zusätzlich `SPEAKEASY_HTTP_LISTEN` auf Port 80 (Prüfung HTTP-01). Dort beantwortet der Server die Prüfanfragen
    selbst und leitet alles andere mit `308` auf `https` um.
- **Ports unter 1024** braucht der unprivilegierte Dienst `AmbientCapabilities=CAP_NET_BIND_SERVICE` (auskommentiert
  in der systemd-Vorlage).
- **Speicherort:** Konto und Zertifikate liegen in `<SPEAKEASY_DATA_DIR>/tls/acme/` (Ordner `0700`) und gehören in die
  Sicherung. Ohne diesen Ordner beantragt der Server nach jedem Neustart neu, und Ausgabestellen begrenzen die Zahl der
  Ausstellungen.
- **Nur für die eigene Domain:** Anfragen mit einem anderen Namen bekommen kein Zertifikat und lösen keine Anfrage bei
  der Ausgabestelle aus.
- Optional: `SPEAKEASY_ACME_EMAIL` (Kontakt für die Ausgabestelle), `SPEAKEASY_ACME_DIRECTORY` (andere Ausgabestelle,
  etwa eine Testumgebung; leer lassen im Normalbetrieb).
- Scheitert eine Ausstellung, steht das im Protokoll (`ACME-Zertifikat nicht erhalten`). Der Server läuft weiter, nur
  die Verbindung scheitert.

Geprüft (Go-Tests): Prüfung der Konfiguration (ohne Adresse, mit `http://`, mit IP, mit `localhost`), Zertifikat nur für
die eigene Domain (eine fremde löst keinen Kontakt zur Stelle aus), Speicherort und Rechte, abweichende Ausgabestelle,
Prüfanfragen auf dem `http`-Port gehen an die ACME-Logik, alles andere bekommt `308`. **Nicht geprüft:** eine echte
Ausstellung. Dafür braucht es eine öffentlich erreichbare Domain; das kann erst auf dem VPS geschehen.

## Mit dem Installationsskript (Ubuntu/Debian, empfohlen)

`deploy/install.sh` richtet einen Server in einem Schritt ein, als root:

```sh
make build && sudo deploy/install.sh            # oder: sudo deploy/install.sh /pfad/zu/speakeasyd
```

Es installiert PostgreSQL per `apt` (nur wenn noch keins da ist; speakeasyd betreibt damit seine eigene, verwaltete
Datenbank), legt den Benutzer `speakeasy`, `/var/lib/speakeasy` und `/usr/local/bin/speakeasyd` an, schreibt
`/etc/systemd/system/speakeasyd.service`, startet den Dienst und zeigt Adresse, Einrichtungscode und SSH-Tunnel-Befehl
des Einrichtungsassistenten. **Aktualisieren:** dasselbe noch einmal aufrufen; es tauscht das Programm und startet den
Dienst neu (die Einheit bleibt, wie sie ist). **Probelauf:** `DRY_RUN=1 deploy/install.sh` zeigt nur die Schritte.

Geprüft: Probelauf (Erstinstallation und Update) und der Einrichtungsmodus mit derselben Umgebung wie in der Einheit.
**Nicht geprüft:** ein echter Lauf als root auf einem frischen Server.

## Mit dem Linux-Archiv

> **Geparkt (07.12.):** Das Archiv wird vorerst nicht weiterverfolgt; stattdessen gilt das Installationsskript oben.
>
> **Stand:** Das Archiv ist **noch nicht veröffentlicht**. Die Skripte darunter (`deploy/archiv/`) sind
> gebaut und **lokal mit dem System-PostgreSQL als Ersatz** geprüft (siehe unten, was genau). Das
> eigentliche, aus den Quellen übersetzte, übertragbare PostgreSQL entsteht erst in der
> Build-Umgebung (GitHub Actions) und ist **dort noch nicht geprüft** ([ADR 0011](../../adr/0011-installation.md), Scheibe 4).

Das Linux-Archiv (`openspeakeasy-<version>-linux-amd64.tar.gz`) bringt alles mit, was ein fremder Betreiber
sonst einzeln besorgen müsste: das Programm (mit eingebettetem Web-Client), ein eigenes PostgreSQL
(`pgsql/bin`, `pgsql/lib`, `pgsql/share`) und die Installationsskripte.

- **Aufbau des Archivs:** `speakeasyd`, `pgsql/`, `speakeasy-backup.sh`, `install.sh`, `uninstall.sh`,
  die systemd-Einheiten (`speakeasyd.service`, `speakeasy-backup.service`, `speakeasy-backup.timer`),
  `LICENSE`, `THIRD_PARTY.md`, `LICENSES/` (inklusive `LICENSES/PostgreSQL.txt`), `LIESMICH.txt` und
  `SHA256SUMS`. Gebaut wird es reproduzierbar (feste Dateireihenfolge, feste Rechte/Eigentümer,
  `mtime` aus `SOURCE_DATE_EPOCH`) mit `deploy/archiv/pack.sh <speakeasyd> <pgsql-dir> <ausgabe.tar.gz> <version>`.
- **Installieren:** Archiv entpacken, darin als root `./install.sh` ausführen. Richtet einen
  Systembenutzer ein (Standard `speakeasy`), kopiert die Programmdateien nach `/opt/openspeakeasy`
  (`--prefix`, **gehört root:root** - der Dienstbenutzer darf sein eigenes Programm nicht austauschen
  können), legt das Datenverzeichnis an (Standard `/var/lib/speakeasy`, `--data`, Rechte `0700`, gehört
  dem Dienstbenutzer) sowie ein Sicherungsziel (`/var/backups/speakeasy`, ebenfalls `0700`, Dienstbenutzer),
  schreibt die systemd-Einheiten mit den gewählten Pfaden nach `/etc/systemd/system` und richtet Dienst
  und tägliche Sicherung ein. Ein zweiter Lauf ist ein **Update**: Programmdateien werden ersetzt; lief
  `speakeasyd` schon, startet `install.sh` ihn mit `systemctl restart` neu (ein bereits laufender Dienst
  würde sonst mit der alten Programmdatei weiterlaufen), sonst mit `systemctl enable --now`. Das
  Datenverzeichnis bleibt in jedem Fall unverändert.
- **`SPEAKEASY_PGBIN` fest in beiden Einheiten:** `install.sh` trägt `Environment=SPEAKEASY_PGBIN=…` fest
  sowohl in `speakeasyd.service` als auch in `speakeasy-backup.service` ein (Pfad zu `pgsql/bin` im
  Archiv, oder bei `--pg-from-system` die gefundene System-Installation) - eindeutig, unabhängig davon,
  ob `pgmanaged.FindBin` den Pfad auch ohne diese Einstellung fände, und für das Sicherungsskript
  sichtbar (das dieselbe Variable liest). Es gibt **kein** `/etc/speakeasy` mehr, das `install.sh` anlegt:
  Die vom Einrichtungsassistenten geschriebene Konfiguration liegt unter `<data>/speakeasy.env`.
- **Tägliche Sicherung funktioniert ab Installation:** `speakeasy-backup.service` liest die Konfiguration
  optional aus `<data>/speakeasy.env` (dort legt sie der Einrichtungsassistent ab) und weiterhin optional
  aus `/etc/speakeasy/speakeasy.env` (wer von Hand konfiguriert), startet nach `speakeasyd.service` (statt
  nach einem nicht mehr vorhandenen `postgresql.service` - die verwaltete Datenbank lebt im Prozess von
  `speakeasyd`), und `install.sh` aktiviert `speakeasy-backup.timer` gleich mit (`systemctl enable --now`),
  damit ein frisch installierter Server von Anfang an gesichert wird.
- **Einrichtungscode finden:** Ohne vorhandene Konfiguration startet `speakeasyd` im Einrichtungsmodus
  wie gewohnt. `install.sh` nennt bei einer Neuinstallation am Ende den Befehl, mit dem man ihn im
  Protokoll findet (`journalctl -u speakeasyd -f`), und erinnert an den SSH-Tunnel auf einem entfernten
  Server.
- **Entfernen:** `./uninstall.sh` (aus dem Archiv oder einer Kopie) stoppt den Dienst und entfernt
  Programmordner und Einheiten. Datenverzeichnis und Sicherungsziel bleiben **erhalten**, außer mit
  `--purge` (fragt vorher nach, außer mit `--yes`).
- **Rückfall auf die Paketverwaltung** ([ADR 0011](../../adr/0011-installation.md), Antwort B): Lässt
  sich das mitgebrachte `pgsql/bin/postgres` auf dem Zielsystem nicht ausführen (fehlende
  Systembibliothek, andere Architektur), bricht `install.sh` klar ab und erklärt die Abhilfe: PostgreSQL
  über die Paketverwaltung der Verteilung installieren (`apt install postgresql` oder
  `dnf install postgresql-server` - **das muss der Betreiber selbst ausführen**, `install.sh` installiert
  keine Pakete) und danach erneut mit `--pg-from-system` aufrufen. Dann setzt `install.sh`
  `SPEAKEASY_PGBIN` in beiden Einheiten auf die gefundene System-Installation, statt `pgsql/` aus dem
  Archiv zu verwenden. Vor einem Hauptversionswechsel gegenüber einer schon vorhandenen Datenbank bricht
  `install.sh` ebenfalls ab (ein solcher Wechsel ist kein automatischer Vorgang, siehe oben, Abschnitt
  „Ohne eigene Datenbank“).
- **Für Tests ohne root:** `install.sh --no-systemd --root <ordner>` (und ebenso bei `uninstall.sh`)
  siedelt alle Zielpfade unter einem Testordner an und ruft weder `systemctl` noch `useradd` auf.

**Lokal geprüft** (`deploy/archiv/tests/archiv.sh`, automatisiert über `make archiv-test`; System-PostgreSQL 18
als Ersatz für das noch fehlende, in der CI übersetzte Archiv-PostgreSQL; **ohne root**): Ein Archiv
bauen, `SHA256SUMS` prüfen, mit `install.sh --no-systemd --root` in einen Testordner einrichten, die
geschriebenen Einheiten auf `SPEAKEASY_PGBIN`, die Sicherungs-Einstellungen und `ExecStart` prüfen, daraus
`speakeasyd` mit einer verwalteten Datenbank und einem kurzen Datenverzeichnis unter `/tmp` starten,
`/healthz` erfolgreich abfragen, das Sicherungsskript einmal `sichern` lassen (erzeugt `datenbank.dump`
und `daten.tar`), sauber beenden (kein PostgreSQL-Rest). Ein zweiter `install.sh`-Lauf lässt eine
vorhandene Konfigurationsdatei unverändert (Prüfsumme gleich) und gibt sich als „Aktualisierung“ aus.
`uninstall.sh` ohne und mit `--purge --yes`. Gegenproben (je mit Quelltext zurückgenommen, Testlauf
scheitert an der erwarteten Stelle, dann wiederhergestellt): `SPEAKEASY_PGBIN` fehlt in den Einheiten,
die Sicherungs-Einheit zeigt noch auf die alte `/etc/speakeasy`-Vorlage, der Programmordner würde dem
Dienstbenutzer gehören, die Update-Erkennung (`systemctl is-active` → `restart`) fehlt; außerdem ein
nicht ausführbares `pgsql/bin/postgres` (bricht `install.sh` mit einer klaren Meldung ab) und eine nach
dem Bauen veränderte Archivdatei (`sha256sum -c SHA256SUMS` scheitert, nach Wiederherstellung wieder
erfolgreich). **Nicht geprüft:** das eigentliche, aus den Quellen übersetzte, übertragbare PostgreSQL (nur
in der CI möglich), ein echter Lauf von `install.sh`/`uninstall.sh` mit echtem `systemd` und `root` (kein
`root` in der Prüfumgebung verfügbar - die Neustart-Logik bei einem Update ist nur per Quelltext-Prüfung
belegt, nicht durch einen echten `systemctl restart`), ein echter Hauptversionswechsel, andere
Linux-Verteilungen und -Architekturen, ein echter täglicher Lauf der Sicherung über den Timer.

## Was noch fehlt

| Baustein | Stand |
|---|---|
| Docker-Compose-Aufbau (Server, Datenbank, Medienserver, Reverse-Proxy) | geplant (M1) |
| Reverse-Proxy-Vorlage für Caddy | gebaut und mit `tls internal` geprüft; **automatisches TLS über ein öffentliches Zertifikat nicht geprüft** |
| Datenbank-Anbindung (PostgreSQL) | gebaut (Server legt Tabellen selbst an); Betrieb **ohne** Anleitung für Einrichtung des Datenbankservers |
| Datensicherung (Datenbank, `identity.json` und Anhänge) | **gebaut und geprüft** (Skript und tägliche systemd-Einheit, siehe [Sicherung und Wiederherstellung](betrieb.md#sicherung-und-wiederherstellung)); ein echter nächtlicher Lauf unter systemd ist nicht geprüft; die Einheit bricht eine hängende Sicherung nach vier Stunden ab, meldet einen Fehlschlag aber nicht von selbst (Benachrichtigung selbst einrichten) |
| Medienserver für Sprachgespräche | **gebaut** (eigener Code, kein LiveKit, [ADR 0010](../../adr/0010-medienserver.md)); auf einem Rechner geprüft, **nicht aus getrennten Netzen** |
| Relay für Netze, die nur Port 443 erlauben (TURN) | **nicht gebaut, Entscheidung offen** (der Plan sah es über LiveKit vor) |
| Fertige Pakete (Binärdateien je Plattform) | **Linux-Archiv mit Installer: Skripte gebaut und lokal mit System-PostgreSQL als Ersatz geprüft** ([ADR 0011](../../adr/0011-installation.md), Scheibe 4, Teil A; siehe oben, „Mit dem Linux-Archiv“); **nicht veröffentlicht**, in der CI übersetztes PostgreSQL noch nicht geprüft |
| Einrichtungsassistent (Browser, `#/einrichtung`) | **Server-Teil gebaut**: Schnittstelle, Oberfläche, Go-Tests mit Gegenprobe, Playwright-Lauf ohne systemd ([ADR 0011](../../adr/0011-installation.md), Scheibe 2). Die systemd-Unit-Datei wurde an den Assistenten angepasst (Umgebungsvariablen, Kommentar), aber **nicht unter einem echten systemd ausgeführt** (kein `root`/`sudo` in der Prüfumgebung verfügbar) |

Eine Anleitung für etwas, das es nicht gibt, schreiben wir nicht: Diese Seite wächst mit den Bausteinen.
