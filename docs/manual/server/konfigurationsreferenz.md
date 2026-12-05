---
titel: Konfigurationsreferenz
zielgruppe: Server-Betreiber
stand: erzeugt
seit: M1
---

<!-- ERZEUGT von tools/gen-config-docs. NICHT von Hand ändern: Änderungen gehen verloren und fallen in der Prüfung auf. -->

# Konfigurationsreferenz

Der Server liest seine Einstellungen aus **Umgebungsvariablen** und optional aus einer **Konfigurationsdatei** (`SHIPIT_CONFIG_FILE=/pfad/zur/datei`, Zeilen der Form `NAME=Wert`). Umgebungsvariablen haben Vorrang.

Es gibt **keine eingebauten Adressen**: Pflichtwerte haben keinen Standard. Fehlt einer, startet der Server nicht und nennt den Namen. Unbekannte Einstellungen mit dem Präfix `SHIPIT_` werden als Tippfehler gemeldet.

Konfiguration prüfen, ohne zu starten: `shipitd -check-config`.

| Einstellung | Pflicht | Standard | Seit |
|---|---|---|---|
| [`SHIPIT_SERVER_NAME`](#shipit_server_name) | **ja** | – | M1 |
| [`SHIPIT_PUBLIC_BASE_URL`](#shipit_public_base_url) | **ja** | – | M1 |
| [`SHIPIT_DATA_DIR`](#shipit_data_dir) | **ja** | – | M1 |
| [`SHIPIT_LISTEN`](#shipit_listen) | nein | `:8080` | M1 |
| [`SHIPIT_ALLOW_INSECURE_HTTP`](#shipit_allow_insecure_http) | nein | `false` | M1 |
| [`SHIPIT_LOG_LEVEL`](#shipit_log_level) | nein | `info` | M1 |

## shipit_server_name

**`SHIPIT_SERVER_NAME`** – Logische Identität dieses Servers.

Steckt in jeder Kennung (`@anna:chat.example.org`). Wird beim ersten Start in `identity.json` im Datenverzeichnis festgeschrieben und danach nur noch verglichen: Eine spätere Änderung verhindert den Start. Erlaubt: kleingeschriebener Hostname mit mindestens zwei Teilen, optional mit Port. Keine IP-Adresse, kein Schema, kein Pfad. Der Name muss nicht mit der erreichbaren Adresse übereinstimmen (siehe `SHIPIT_PUBLIC_BASE_URL`).

- Pflichtwert, kein Standard.
- Beispiel: `SHIPIT_SERVER_NAME=chat.example.org`
- Eingeführt in: M1

## shipit_public_base_url

**`SHIPIT_PUBLIC_BASE_URL`** – Adresse, unter der Clients diesen Server erreichen.

Nur Schema, Host und optional Port, ohne Pfad. Daraus entstehen Einladungslinks und die erlaubten Herkünfte für Browser-Anfragen. Muss `https` sein, außer `SHIPIT_ALLOW_INSECURE_HTTP=true` ist gesetzt. Darf sich ändern (anders als der Servername), z. B. beim Umzug auf eine andere Domain.

- Pflichtwert, kein Standard.
- Beispiel: `SHIPIT_PUBLIC_BASE_URL=https://chat.example.org`
- Eingeführt in: M1

## shipit_data_dir

**`SHIPIT_DATA_DIR`** – Verzeichnis für alle Daten des Servers (Identität, später Anhänge).

Wird beim ersten Start angelegt (Rechte 0700). Gehört in die Datensicherung. Ein Pflichtwert, damit niemals unbemerkt in ein flüchtiges Verzeichnis geschrieben wird.

- Pflichtwert, kein Standard.
- Beispiel: `SHIPIT_DATA_DIR=/var/lib/shipit-connect`
- Eingeführt in: M1

## shipit_listen

**`SHIPIT_LISTEN`** – Lokale Adresse und Port, auf dem der Server lauscht.

Üblicherweise lauscht der Server nur hinter einem Reverse-Proxy (z. B. Caddy), der TLS übernimmt. Nur ein Port (`:8080`) bedeutet: alle Schnittstellen. Eine Schnittstelle einzuschränken ist Sache des Betreibers in dieser Einstellung, nicht des Codes.

- Standard: `:8080`
- Beispiel: `SHIPIT_LISTEN=:8080`
- Eingeführt in: M1

## shipit_allow_insecure_http

**`SHIPIT_ALLOW_INSECURE_HTTP`** – Erlaubt eine `http://`-Adresse als öffentliche Adresse (nur für lokale Entwicklung).

Im Betrieb nie auf `true` setzen: Browser verweigern dann Mikrofon- und Bildschirmfreigabe, und Anmeldedaten laufen unverschlüsselt.

- Standard: `false`
- Beispiel: `SHIPIT_ALLOW_INSECURE_HTTP=false`
- Eingeführt in: M1

## shipit_log_level

**`SHIPIT_LOG_LEVEL`** – Ausführlichkeit der Protokolle: `debug`, `info`, `warn` oder `error`.

Protokolle enthalten nie Passwörter, Token oder Nachrichteninhalte.

- Standard: `info`
- Beispiel: `SHIPIT_LOG_LEVEL=info`
- Eingeführt in: M1
