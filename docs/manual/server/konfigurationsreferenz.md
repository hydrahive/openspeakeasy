---
titel: Konfigurationsreferenz
zielgruppe: Server-Betreiber
stand: erzeugt
seit: M1
---

<!-- ERZEUGT von tools/gen-config-docs. NICHT von Hand ändern: Änderungen gehen verloren und fallen in der Prüfung auf. -->

# Konfigurationsreferenz

Der Server liest seine Einstellungen aus **Umgebungsvariablen** und optional aus einer **Konfigurationsdatei** (`SPEAKEASY_CONFIG_FILE=/pfad/zur/datei`, Zeilen der Form `NAME=Wert`). Umgebungsvariablen haben Vorrang.

Es gibt **keine eingebauten Adressen**: Pflichtwerte haben keinen Standard. Fehlt einer, startet der Server nicht und nennt den Namen. Unbekannte Einstellungen mit dem Präfix `SPEAKEASY_` werden als Tippfehler gemeldet.

Konfiguration prüfen, ohne zu starten: `speakeasyd -check-config`.

| Einstellung | Pflicht | Standard | Seit |
|---|---|---|---|
| [`SPEAKEASY_SERVER_NAME`](#speakeasy_server_name) | **ja** | – | M1 |
| [`SPEAKEASY_PUBLIC_BASE_URL`](#speakeasy_public_base_url) | nein | – | M1 |
| [`SPEAKEASY_DATA_DIR`](#speakeasy_data_dir) | **ja** | – | M1 |
| [`SPEAKEASY_DATABASE_URL`](#speakeasy_database_url) | nein | – | M1 |
| [`SPEAKEASY_PGBIN`](#speakeasy_pgbin) | nein | – | M1 |
| [`SPEAKEASY_SESSION_DAYS`](#speakeasy_session_days) | nein | `30` | M1 |
| [`SPEAKEASY_TRUSTED_PROXY_HEADER`](#speakeasy_trusted_proxy_header) | nein | – | M1 |
| [`SPEAKEASY_TRUSTED_PROXIES`](#speakeasy_trusted_proxies) | nein | – | M1 |
| [`SPEAKEASY_LISTEN`](#speakeasy_listen) | nein | `:8080` | M1 |
| [`SPEAKEASY_ALLOW_INSECURE_HTTP`](#speakeasy_allow_insecure_http) | nein | `false` | M1 |
| [`SPEAKEASY_LOG_LEVEL`](#speakeasy_log_level) | nein | `info` | M1 |
| [`SPEAKEASY_MEDIA_PORT`](#speakeasy_media_port) | nein | `7881` | M1 |
| [`SPEAKEASY_MEDIA_PUBLIC_IPS`](#speakeasy_media_public_ips) | nein | – | M1 |
| [`SPEAKEASY_MEDIA_ALLOW_LOOPBACK`](#speakeasy_media_allow_loopback) | nein | `false` | M1 |
| [`SPEAKEASY_RATE_MESSAGES_PER_SEC`](#speakeasy_rate_messages_per_sec) | nein | `5` | M1 |
| [`SPEAKEASY_RATE_MESSAGES_BURST`](#speakeasy_rate_messages_burst) | nein | `20` | M1 |
| [`SPEAKEASY_RATE_CALLS_PER_SEC`](#speakeasy_rate_calls_per_sec) | nein | `0.3333333333333333` | M1 |
| [`SPEAKEASY_RATE_CALLS_BURST`](#speakeasy_rate_calls_burst) | nein | `3` | M1 |
| [`SPEAKEASY_RATE_UPLOADS_PER_SEC`](#speakeasy_rate_uploads_per_sec) | nein | `2` | M1 |
| [`SPEAKEASY_RATE_UPLOADS_BURST`](#speakeasy_rate_uploads_burst) | nein | `10` | M1 |
| [`SPEAKEASY_ATTACH_QUOTA_MB`](#speakeasy_attach_quota_mb) | nein | `500` | M1 |
| [`SPEAKEASY_ATTACH_MIN_FREE_MB`](#speakeasy_attach_min_free_mb) | nein | `1024` | M1 |
| [`SPEAKEASY_SETUP`](#speakeasy_setup) | nein | `false` | ADR 0011, Scheibe 2 |
| [`SPEAKEASY_SETUP_LISTEN`](#speakeasy_setup_listen) | nein | `127.0.0.1:8080` | ADR 0011, Scheibe 2 |
| [`SPEAKEASY_TLS`](#speakeasy_tls) | nein | `off` | ADR 0011, Scheibe 2 (`self`: Scheibe 3 Teil A; `acme`: Scheibe 3 Teil B) |
| [`SPEAKEASY_HTTP_LISTEN`](#speakeasy_http_listen) | nein | – | ADR 0011, Scheibe 3, Teil A (`acme`-Challenge: Teil B) |
| [`SPEAKEASY_ACME_DIRECTORY`](#speakeasy_acme_directory) | nein | – | ADR 0011, Scheibe 3, Teil B |
| [`SPEAKEASY_ACME_EMAIL`](#speakeasy_acme_email) | nein | – | ADR 0011, Scheibe 3, Teil B |

## speakeasy_server_name

**`SPEAKEASY_SERVER_NAME`** – Logische Identität dieses Servers.

Steckt in jeder Kennung (`@anna:chat.example.org`). Wird beim ersten Start in `identity.json` im Datenverzeichnis festgeschrieben und danach nur noch verglichen: Eine spätere Änderung verhindert den Start. Erlaubt: kleingeschriebener Hostname mit mindestens zwei Teilen, optional mit Port. Keine IP-Adresse, kein Schema, kein Pfad. Der Name muss nicht mit der erreichbaren Adresse übereinstimmen (siehe `SPEAKEASY_PUBLIC_BASE_URL`).

- Pflichtwert, kein Standard.
- Beispiel: `SPEAKEASY_SERVER_NAME=chat.example.org`
- Eingeführt in: M1

## speakeasy_public_base_url

**`SPEAKEASY_PUBLIC_BASE_URL`** – Feste Adresse, unter der Clients diesen Server erreichen (optional).

**Leer lassen**, wenn der Server unter wechselnden Adressen erreichbar sein soll (Heimnetz, IP-Adresse, mehrere Namen): Dann gilt die Adresse, unter der der Browser den Server aufgerufen hat (`Host` der Anfrage), und das Schema ergibt sich aus der Verbindung (hinter einem Proxy aus `X-Forwarded-Proto`, wenn `SPEAKEASY_TRUSTED_PROXY_HEADER` gesetzt ist). Die Prüfung gegen fremde Webseiten bleibt: `Origin` muss zu dieser Adresse passen. **Setzen** für einen öffentlichen Server mit fester Domain: Dann ist nur genau diese Adresse erlaubt, und Einladungslinks auf der Kommandozeile (`speakeasyd invite`) tragen sie. Nur Schema, Host und optional Port, ohne Pfad. Muss `https` sein, außer `SPEAKEASY_ALLOW_INSECURE_HTTP=true` ist gesetzt. Darf sich ändern (anders als der Servername).

- Standard: ``
- Beispiel: `SPEAKEASY_PUBLIC_BASE_URL=https://chat.example.org`
- Eingeführt in: M1

## speakeasy_data_dir

**`SPEAKEASY_DATA_DIR`** – Verzeichnis für alle Daten des Servers (Identität, später Anhänge).

Wird beim ersten Start angelegt (Rechte 0700). Gehört in die Datensicherung. Ein Pflichtwert, damit niemals unbemerkt in ein flüchtiges Verzeichnis geschrieben wird.

- Pflichtwert, kein Standard.
- Beispiel: `SPEAKEASY_DATA_DIR=/var/lib/speakeasy`
- Eingeführt in: M1

## speakeasy_database_url

**`SPEAKEASY_DATABASE_URL`** – Adresse der PostgreSQL-Datenbank (enthält das Datenbankpasswort). Leer: `speakeasyd` betreibt eine eigene PostgreSQL-Instanz.

Üblicher Aufbau: `postgres://<benutzer>:<passwort>@<host>/<datenbank>`. Der Server legt beim Start fehlende Tabellen an und führt neue Schema-Änderungen selbst aus (Migrationen). Die Adresse enthält ein Geheimnis: Sie steht nur in deiner `.env`, wird nie ausgegeben oder protokolliert und gehört nicht in Git. Die Datenbank gehört in die Datensicherung. Eine Datenbank gehört genau zu einem Servernamen: Wird sie unter einem anderen Namen betrieben, startet der Server nicht. **Leer lassen** (ADR 0011, Scheibe 1): Dann richtet `speakeasyd` eine eigene PostgreSQL-Instanz in `<SPEAKEASY_DATA_DIR>/pg/data` ein und betreibt sie (nur über einen Unix-Socket, ohne Passwort, ohne Netzwerkport). Voraussetzung dafür sind vorhandene PostgreSQL-Programme (siehe `SPEAKEASY_PGBIN`); fehlen sie, nennt der Server, was zu tun ist.

- Standard: ``
- Beispiel: `SPEAKEASY_DATABASE_URL=postgres://speakeasy:CHANGE-ME@db.example.org/speakeasy`
- Eingeführt in: M1
- Geheimnis: wird nie ausgegeben oder protokolliert.

## speakeasy_pgbin

**`SPEAKEASY_PGBIN`** – Ordner mit den PostgreSQL-Programmen (initdb, pg_ctl, postgres, psql, createdb) für die eigene Datenbank (ADR 0011).

Nur wirksam, wenn `SPEAKEASY_DATABASE_URL` leer ist. Leer (Standard): Der Server sucht zuerst neben seiner eigenen Programmdatei (Ordner `pgsql/bin`, so bringt das Linux-Archiv PostgreSQL mit), danach `/usr/lib/postgresql/*/bin` (höchste gefundene Version). Setze diese Einstellung nur, wenn PostgreSQL an einem anderen Ort liegt (zum Beispiel über die Paketverwaltung installiert, aber unter einem abweichenden Pfad). Ohne auffindbare Programme startet der Server mit einer Fehlermeldung, was zu installieren oder einzutragen ist.

- Standard: ``
- Beispiel: `SPEAKEASY_PGBIN=/usr/lib/postgresql/18/bin`
- Eingeführt in: M1

## speakeasy_session_days

**`SPEAKEASY_SESSION_DAYS`** – Wie lange eine Anmeldung auf einem Gerät gültig bleibt, in Tagen (1 bis 365).

Danach muss sich der Nutzer auf diesem Gerät neu anmelden. Nutzer können Geräte jederzeit selbst abmelden; das wirkt sofort. Ein Zurücksetzen des Passworts beendet alle Anmeldungen.

- Standard: `30`
- Beispiel: `SPEAKEASY_SESSION_DAYS=30`
- Eingeführt in: M1

## speakeasy_trusted_proxy_header

**`SPEAKEASY_TRUSTED_PROXY_HEADER`** – Kopfzeile, aus der die Adresse des Besuchers gelesen wird, wenn ein Reverse-Proxy davor steht.

Leer (Standard): Es zählt die Adresse der Verbindung. Hinter einem Reverse-Proxy ist das die Adresse des Proxys, und die Sperre nach Fehlversuchen würde alle Besucher gemeinsam treffen. Setze dann den Namen der Kopfzeile, die dein Proxy setzt (bei Caddy `X-Forwarded-For`). **Nur setzen, wenn ausschließlich der Proxy den Server erreichen kann**, sonst kann jeder die Zeile fälschen und die Sperre umgehen. Es wird der letzte Eintrag der Zeile verwendet (der vom Proxy angefügte). **Zusätzlich glaubt der Server die Kopfzeile nur, wenn die Verbindung von einem vertrauenswürdigen Proxy kommt** (siehe `SPEAKEASY_TRUSTED_PROXIES`): Wer den Server direkt erreicht, kann die Zeile nicht mehr fälschen.

- Standard: ``
- Beispiel: `SPEAKEASY_TRUSTED_PROXY_HEADER=X-Forwarded-For`
- Eingeführt in: M1

## speakeasy_trusted_proxies

**`SPEAKEASY_TRUSTED_PROXIES`** – Adressen oder Bereiche der Reverse-Proxys, deren Kopfzeilen der Server glaubt (optional, kommagetrennt).

Gilt nur zusammen mit `SPEAKEASY_TRUSTED_PROXY_HEADER`. Der Server liest `X-Forwarded-For` (Adresse des Besuchers) und `X-Forwarded-Proto` (https oder http) nur, wenn die **Verbindung selbst** von einer der hier genannten Adressen kommt. Eine Verbindung von jeder anderen Adresse bekommt keinen Glauben: Dort zählt die Adresse der Verbindung, und `X-Forwarded-Proto` wird ignoriert. **Leer (Standard): nur Verbindungen von der eigenen Maschine** (Loopback, also ein Proxy auf demselben Rechner, wie in der Anleitung). Läuft der Proxy auf einem anderen Rechner, trage hier dessen Adresse oder Netz ein (Einzeladresse oder Bereich mit `/`, IPv4 und IPv6). Fehlt der Eintrag, sieht der Server dann die Adresse des Proxys statt der des Besuchers: Das ist die sichere Richtung (die Sperre trifft alle gemeinsam), nicht die gefährliche.

- Standard: ``
- Beispiel: `SPEAKEASY_TRUSTED_PROXIES=<adresse-oder-bereich-deines-proxys>`
- Eingeführt in: M1

## speakeasy_listen

**`SPEAKEASY_LISTEN`** – Lokale Adresse und Port, auf dem der Server lauscht.

Üblicherweise lauscht der Server nur hinter einem Reverse-Proxy (z. B. Caddy), der TLS übernimmt. Nur ein Port (`:8080`) bedeutet: alle Schnittstellen. Eine Schnittstelle einzuschränken ist Sache des Betreibers in dieser Einstellung, nicht des Codes.

- Standard: `:8080`
- Beispiel: `SPEAKEASY_LISTEN=:8080`
- Eingeführt in: M1

## speakeasy_allow_insecure_http

**`SPEAKEASY_ALLOW_INSECURE_HTTP`** – Erlaubt eine `http://`-Adresse als öffentliche Adresse (nur für lokale Entwicklung).

Im Betrieb nie auf `true` setzen: Browser verweigern dann Mikrofon- und Bildschirmfreigabe, und Anmeldedaten laufen unverschlüsselt.

- Standard: `false`
- Beispiel: `SPEAKEASY_ALLOW_INSECURE_HTTP=false`
- Eingeführt in: M1

## speakeasy_log_level

**`SPEAKEASY_LOG_LEVEL`** – Ausführlichkeit der Protokolle: `debug`, `info`, `warn` oder `error`.

Protokolle enthalten nie Passwörter, Token oder Nachrichteninhalte.

- Standard: `info`
- Beispiel: `SPEAKEASY_LOG_LEVEL=info`
- Eingeführt in: M1

## speakeasy_media_port

**`SPEAKEASY_MEDIA_PORT`** – Port des Medienservers (SFU, ADR 0010): gilt gleichzeitig für UDP und TCP.

Ein einziger Port genügt für beide Transportarten (Pion-ICE-Mux), damit die Firewall nur eine Regel braucht. UDP ist der übliche Weg; TCP ist der Rückfall für Netze, die UDP sperren (Plan 7.2 E2 Schritt 4). Ein TURN-Relay über TCP/443 ist damit **nicht** eingerichtet (Caddy belegt 443 bereits mit TLS); siehe ADR 0010.

- Standard: `7881`
- Beispiel: `SPEAKEASY_MEDIA_PORT=7881`
- Eingeführt in: M1

## speakeasy_media_public_ips

**`SPEAKEASY_MEDIA_PUBLIC_IPS`** – Öffentliche Adresse(n) des Medienservers, kommagetrennt (optional).

Leer (Standard): Der Medienserver ermittelt seine Kandidaten aus den Adressen der Netzwerkschnittstellen (host-Kandidaten). Hinter einer NAT (z. B. Cloud-Anbieter mit privater und öffentlicher Adresse) hier die öffentliche(n) Adresse(n) eintragen (IPv4 und/oder IPv6), damit Clients außerhalb des Netzes den Server erreichen.

- Standard: ``
- Beispiel: `SPEAKEASY_MEDIA_PUBLIC_IPS=<öffentliche-IP-deines-Servers>`
- Eingeführt in: M1

## speakeasy_media_allow_loopback

**`SPEAKEASY_MEDIA_ALLOW_LOOPBACK`** – Erlaubt Loopback-Adressen (die Adresse des eigenen Rechners) als ICE-Kandidaten des Medienservers.

Nur für lokale Entwicklung und Tests: Ohne diese Einstellung verwirft der Medienserver Loopback-Kandidaten, weil sie im echten Betrieb nie erreichbar sind und nur zur Verwirrung führen würden. Im Betrieb nie auf `true` setzen.

- Standard: `false`
- Beispiel: `SPEAKEASY_MEDIA_ALLOW_LOOPBACK=false`
- Eingeführt in: M1

## speakeasy_rate_messages_per_sec

**`SPEAKEASY_RATE_MESSAGES_PER_SEC`** – Drosselung für Nachrichten je Konto: erlaubte Rate in Nachrichten je Sekunde (Token-Bucket, Prüfbericht M1).

Nur im Arbeitsspeicher, nicht persistiert; ein Neustart setzt die Zähler zurück. Gilt je Konto, nicht je Adresse (mehrere Konten können sich eine Adresse teilen). Wird die Rate überschritten, antwortet die HTTP-Schnittstelle mit 429 und `Retry-After`, der Echtzeit-Kanal mit dem Fehlercode `rate_limited`. Der Puffer (`SPEAKEASY_RATE_MESSAGES_BURST`) lässt kurze Bursts zu (schnelles Tippen mehrerer Nachrichten); erst dauerhaftes Überschreiten der Rate wird gebremst.

- Standard: `5`
- Beispiel: `SPEAKEASY_RATE_MESSAGES_PER_SEC=5`
- Eingeführt in: M1

## speakeasy_rate_messages_burst

**`SPEAKEASY_RATE_MESSAGES_BURST`** – Drosselung für Nachrichten je Konto: Puffergröße (wie viele Nachrichten auf einen Schlag erlaubt sind).

Siehe `SPEAKEASY_RATE_MESSAGES_PER_SEC`.

- Standard: `20`
- Beispiel: `SPEAKEASY_RATE_MESSAGES_BURST=20`
- Eingeführt in: M1

## speakeasy_rate_calls_per_sec

**`SPEAKEASY_RATE_CALLS_PER_SEC`** – Drosselung für Anrufe (call_start) je Konto: erlaubte Rate in Anrufversuchen je Sekunde.

Standard entspricht einem Anrufversuch alle 3 Sekunden. Bremst wiederholtes Anklingeln (Dauerklingeln eines fremden Kontos). Siehe `SPEAKEASY_RATE_MESSAGES_PER_SEC` für die Funktionsweise.

- Standard: `0.3333333333333333`
- Beispiel: `SPEAKEASY_RATE_CALLS_PER_SEC=0.3333333333333333`
- Eingeführt in: M1

## speakeasy_rate_calls_burst

**`SPEAKEASY_RATE_CALLS_BURST`** – Drosselung für Anrufe je Konto: Puffergröße.

Siehe `SPEAKEASY_RATE_CALLS_PER_SEC`.

- Standard: `3`
- Beispiel: `SPEAKEASY_RATE_CALLS_BURST=3`
- Eingeführt in: M1

## speakeasy_rate_uploads_per_sec

**`SPEAKEASY_RATE_UPLOADS_PER_SEC`** – Drosselung für Uploads je Konto: erlaubte Rate in Uploads je Sekunde.

Siehe `SPEAKEASY_RATE_MESSAGES_PER_SEC` für die Funktionsweise. Ergänzt, nicht ersetzt, die Grenze von 20 gleichzeitig ungesendeten Uploads je Konto (`MaxPendingUploads`) und das Tageskontingent (`SPEAKEASY_ATTACH_QUOTA_MB`).

- Standard: `2`
- Beispiel: `SPEAKEASY_RATE_UPLOADS_PER_SEC=2`
- Eingeführt in: M1

## speakeasy_rate_uploads_burst

**`SPEAKEASY_RATE_UPLOADS_BURST`** – Drosselung für Uploads je Konto: Puffergröße.

Siehe `SPEAKEASY_RATE_UPLOADS_PER_SEC`.

- Standard: `10`
- Beispiel: `SPEAKEASY_RATE_UPLOADS_BURST=10`
- Eingeführt in: M1

## speakeasy_attach_quota_mb

**`SPEAKEASY_ATTACH_QUOTA_MB`** – Tageskontingent für Anhänge je Konto in MiB (Prüfbericht M2).

Zählt die Größe aller Anhänge, die ein Konto in den letzten 24 Stunden hochgeladen hat (gleitendes Fenster, nicht Kalendertag). Ist das Kontingent erreicht, lehnt der Server weitere Uploads mit 429 ab. Das Kontingent gilt auch bei gleichzeitigen Uploads (Platz wird vor dem Speichern vorgemerkt, wie bei der Grenze `MaxPendingUploads`, Prüfbericht A1).

- Standard: `500`
- Beispiel: `SPEAKEASY_ATTACH_QUOTA_MB=500`
- Eingeführt in: M1

## speakeasy_attach_min_free_mb

**`SPEAKEASY_ATTACH_MIN_FREE_MB`** – Mindest-Freispeicher im Datenverzeichnis in MiB, unterhalb dessen Uploads abgelehnt werden (Prüfbericht M2).

Vor jedem Upload prüft der Server den freien Speicher im Anhangs-Verzeichnis (`SPEAKEASY_DATA_DIR`). Ist weniger als dieser Wert frei, antwortet der Server mit 507 (Insufficient Storage), unabhängig vom Kontingent des Kontos: Das schützt die Platte selbst, wenn viele Konten gemeinsam nah an ihr Kontingent kommen oder andere Daten des Servers (Datenbank, Protokolle) Platz brauchen.

- Standard: `1024`
- Beispiel: `SPEAKEASY_ATTACH_MIN_FREE_MB=1024`
- Eingeführt in: M1

## speakeasy_setup

**`SPEAKEASY_SETUP`** – Erzwingt den Einrichtungsmodus, auch wenn sonst alle Pflichtwerte gesetzt wären.

Ohne diese Einstellung startet `speakeasyd` normalerweise genau dann im Einrichtungsmodus, wenn ein Pflichtwert fehlt und keine Konfigurationsdatei gefunden wurde (weder `SPEAKEASY_CONFIG_FILE` noch `/etc/speakeasy/speakeasy.env` noch `./speakeasy.env`) — der übliche Fall bei einer frischen Installation. Zeigt `SPEAKEASY_CONFIG_FILE` auf eine Datei, die es noch nicht gibt, zählt das als „nicht gefunden“; der Assistent schreibt die Datei dann genau dorthin. (Außerhalb des Einrichtungsmodus bleibt eine genannte, fehlende Datei ein Fehler.) `true` zwingt den Einrichtungsmodus unabhängig davon, zum Beispiel um die Einrichtung erneut zu durchlaufen. Im Einrichtungsmodus lauscht der Server NUR auf `SPEAKEASY_SETUP_LISTEN` (Loopback-Pflicht) und liefert ausschließlich die Einrichtungsschnittstelle und den Web-Client aus, keine der sonstigen Routen.

- Standard: `false`
- Beispiel: `SPEAKEASY_SETUP=false`
- Eingeführt in: ADR 0011, Scheibe 2

## speakeasy_setup_listen

**`SPEAKEASY_SETUP_LISTEN`** – Adresse, auf der der Einrichtungsmodus lauscht (muss Loopback sein).

Eine nicht-loopback Adresse lässt `speakeasyd` mit einem Fehler abbrechen (Exit-Code 2): Der Einrichtungsassistent legt den ersten Besitzer mit Klartext-Passwort an und ist nur für den Zugriff über eine SSH-Tunnel-Weiterleitung (`ssh -L 8080:127.0.0.1:8080 benutzer@server`) oder direkt auf dem Server-Rechner gedacht, nie für das offene Netz.

- Standard: `127.0.0.1:8080`
- Beispiel: `SPEAKEASY_SETUP_LISTEN=127.0.0.1:8080`
- Eingeführt in: ADR 0011, Scheibe 2

## speakeasy_tls

**`SPEAKEASY_TLS`** – Wie der Server zu `https` kommt: `off`, `proxy`, `self` oder `acme`.

`off`: kein TLS im Server, `SPEAKEASY_LISTEN` spricht `http` (Normalfall hinter einem Reverse-Proxy). `proxy`: wirkt wie `off`, als bewusste Angabe. `self`: Der Server legt beim ersten Start eine eigene Zertifizierungsstelle an (`<SPEAKEASY_DATA_DIR>/tls/ca.crt` und `ca.key`) und stellt sich damit Zertifikate für den aufgerufenen Namen oder die IP aus; `SPEAKEASY_LISTEN` spricht dann `https`. Gedacht fürs Heimnetz ohne Domain. Der Browser kennt die Stelle nicht: Warnung einmal bestätigen oder `ca.crt` importieren (Fingerabdruck im Startprotokoll). `acme`: öffentliches Zertifikat für eine eigene Domain über das ACME-Protokoll; verlangt eine gesetzte `SPEAKEASY_PUBLIC_BASE_URL` mit `https://` und einem echten Hostnamen (keine IP-Adresse, kein `localhost`). Zertifikate liegen in `<SPEAKEASY_DATA_DIR>/tls/acme/` (Rechte `0700`, von `autocert.DirCache` selbst angelegt) und werden automatisch erneuert. Ausstellung läuft über TLS-ALPN-01 (Port aus `SPEAKEASY_LISTEN` muss von außen auf 443 erreichbar sein) oder, zusätzlich zu `SPEAKEASY_HTTP_LISTEN` gesetzt, über HTTP-01 (Port 80 muss erreichbar sein). `SPEAKEASY_ACME_EMAIL` und `SPEAKEASY_ACME_DIRECTORY` sind optionale Zusatzeinstellungen dafür (siehe dort).

- Standard: `off`
- Beispiel: `SPEAKEASY_TLS=off`
- Eingeführt in: ADR 0011, Scheibe 2 (`self`: Scheibe 3 Teil A; `acme`: Scheibe 3 Teil B)

## speakeasy_http_listen

**`SPEAKEASY_HTTP_LISTEN`** – Zusätzliche Adresse für eine reine `http`-Weiterleitung auf `https` (optional, nur mit aktivem TLS).

Leer (Standard): aus, kein zweiter Listener. Gesetzt und `SPEAKEASY_TLS` ungleich `off`/`proxy`: Ein kleiner zusätzlicher Server lauscht auf dieser Adresse. Mit `SPEAKEASY_TLS=self` beantwortet er JEDE Anfrage mit `308 Permanent Redirect` auf dieselbe Adresse unter `https` (Host aus der Anfrage, Port aus `SPEAKEASY_LISTEN`, wenn dieser nicht `443` ist). Mit `SPEAKEASY_TLS=acme` übernimmt stattdessen `autocert` diesen Listener: Anfragen unter `/.well-known/acme-challenge/` beantwortet es selbst (für die HTTP-01-Challenge), jede andere Anfrage leitet es ebenso mit `308` auf `https` weiter. In beiden Fällen antwortet `/healthz` dort direkt, ohne Weiterleitung, damit eine Überwachung ohne TLS-Vertrauen prüfen kann, ob der Prozess läuft. Gedacht für Port 80, damit Besucher, die `http://` eintippen, nicht auf eine Fehlerseite laufen, und (mit `acme`) damit die ACME-Stelle den Server über HTTP-01 erreichen kann. Mit `SPEAKEASY_TLS=off` oder `proxy` wird diese Einstellung ignoriert (kein `https`, auf das umgeleitet werden könnte) - setze sie dann im Reverse-Proxy. **Ohne `SPEAKEASY_HTTP_LISTEN` mit `SPEAKEASY_TLS=acme`** funktioniert nur TLS-ALPN-01: Dann muss `SPEAKEASY_LISTEN` selbst von außen auf Port 443 erreichbar sein.

- Standard: ``
- Beispiel: `SPEAKEASY_HTTP_LISTEN=:80`
- Eingeführt in: ADR 0011, Scheibe 3, Teil A (`acme`-Challenge: Teil B)

## speakeasy_acme_directory

**`SPEAKEASY_ACME_DIRECTORY`** – Adresse der ACME-Stelle für `SPEAKEASY_TLS=acme` (optional; leer = Voreinstellung von `autocert`).

**Leer lassen im Normalbetrieb:** `autocert` verwendet dann seine eingebaute Voreinstellung (eine öffentliche ACME-Stelle). Diese Einstellung ist für eine abweichende, selbst betriebene oder zum Testen gedachte ACME-Stelle gedacht (zum Beispiel eine Testumgebung, die keine echten Zertifikate ausstellt). Nur wirksam mit `SPEAKEASY_TLS=acme`.

- Standard: ``
- Beispiel: `SPEAKEASY_ACME_DIRECTORY=<adresse-deiner-acme-test-stelle>`
- Eingeführt in: ADR 0011, Scheibe 3, Teil B

## speakeasy_acme_email

**`SPEAKEASY_ACME_EMAIL`** – Kontakt-E-Mail-Adresse für die ACME-Stelle (optional, nur mit `SPEAKEASY_TLS=acme`).

Manche ACME-Stellen benachrichtigen über diese Adresse, wenn mit einem ausgestellten Zertifikat etwas nicht stimmt (zum Beispiel ein bald bevorstehender Ablauf, der nicht automatisch verlängert werden konnte). Wird nur beim ERSTEN Registrieren des Kontos bei der Stelle verwendet; ist das Konto schon registriert, hat eine spätere Änderung hier keine Wirkung mehr. Optional: ohne sie funktioniert ACME genauso.

- Standard: ``
- Beispiel: `SPEAKEASY_ACME_EMAIL=<deine-kontakt-adresse>`
- Eingeführt in: ADR 0011, Scheibe 3, Teil B
