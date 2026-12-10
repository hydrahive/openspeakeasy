---
titel: Server betreiben
zielgruppe: Server-Betreiber
stand: aktuell
geprüft: 2026-12-07
seit: M1
---

# Server betreiben

> **Umfang heute (M1):** Der Server startet, prüft seine Konfiguration, schreibt seinen Namen fest, verwaltet **Konten, Anmeldungen, Einladungen, Räume und Textnachrichten** in einer PostgreSQL-Datenbank, stellt Nachrichten über einen Echtzeit-Kanal (WebSocket) zu und liefert den [Web-Client](../clients/web.md) aus (siehe [Schnittstellen](schnittstellen.md)). Dazu kommen **Anhänge, Anwesenheit und private Sprachgespräche** mit einem eigenen Medienserver (siehe „Medienserver und Anrufe“). Die Abschnitte unten beschreiben ausschließlich, was es heute gibt.

## Starten und beenden

```text
speakeasyd            Server starten
speakeasyd -version   Version ausgeben
speakeasyd -check-config   Konfiguration prüfen, ohne zu starten und ohne etwas zu speichern
speakeasyd invite [-uses N] [-days N] [-role member|owner] [-note TEXT]   Einladung erstellen
speakeasyd reset-password BENUTZERNAME   Passwort eines Kontos neu setzen
speakeasyd unlock BENUTZERNAME       Anmeldesperre aufheben (Fehlversuche löschen)
speakeasyd disable BENUTZERNAME      Konto sperren, alle seine Sitzungen beenden
speakeasyd enable BENUTZERNAME       Sperre eines Kontos wieder aufheben
speakeasyd invites                   Einladungen auflisten
speakeasyd revoke-invite ID          Einladung zurückziehen
```

Alle Einstellungen kommen aus Umgebungsvariablen oder einer Konfigurationsdatei ([Konfigurationsreferenz](konfigurationsreferenz.md)). Der Server kennt keine eingebauten Adressen.

Beispiel einer Versionsausgabe:

```text
speakeasyd 0.0.1-dev (lokal), API 1
```

Das Beenden mit `SIGTERM` oder `Strg+C` ist sauber: laufende Anfragen werden bis zu 15 Sekunden zu Ende bearbeitet.

## Konfiguration prüfen

`speakeasyd -check-config` beendet sich mit Code `0` („Konfiguration in Ordnung.“) oder mit Code `2` und einer Liste aller Probleme. Beispiel ohne jede Einstellung:

```text
Konfiguration ungültig:
Pflichtwert SPEAKEASY_SERVER_NAME fehlt (kein Standardwert; siehe Konfigurationsreferenz im Handbuch)
Pflichtwert SPEAKEASY_DATABASE_URL fehlt (kein Standardwert; siehe Konfigurationsreferenz im Handbuch)
Pflichtwert SPEAKEASY_DATA_DIR fehlt (kein Standardwert; siehe Konfigurationsreferenz im Handbuch)
```

`-check-config` prüft nur die Einstellungen. Es baut **keine** Verbindung zur Datenbank auf; ob sie erreichbar ist, zeigt erst der Start.

## Einrichtungsmodus (erster Start ohne Konfiguration)

Fehlt die Einrichtung, startet `speakeasyd` nicht mit einer Fehlerliste, sondern im **Einrichtungsmodus** (ADR 0011):

- **Wann:** wenn ein Pflichtwert fehlt **und** keine Konfigurationsdatei vorhanden ist. Zeigt `SPEAKEASY_CONFIG_FILE`
  auf eine Datei, die es noch nicht gibt, zählt das als „nicht vorhanden“: Der Assistent schreibt die Datei dann genau
  dorthin. `SPEAKEASY_SETUP=1` erzwingt den Modus. `-check-config` und die Befehle (`invite`, …) gehen nie in den
  Einrichtungsmodus.
- **Nur lokal:** Der Modus lauscht auf `SPEAKEASY_SETUP_LISTEN` (Standard `127.0.0.1:8080`) und startet nur auf einer
  Loopback-Adresse (`127.0.0.0/8`, `::1`, `localhost`). Andere Adressen lehnt er mit Code `2` ab. Auf einem entfernten
  Server öffnest du vorher einen SSH-Tunnel, den Befehl nennt das Protokoll.
- **Einrichtungscode:** Beim Start steht im Protokoll ein einmaliger Code (12 Zeichen). Er gilt nur für diesen Lauf.
  Nach fünf falschen Eingaben sperrt der Server die Eingabe eine Minute lang. Anfragen von einer fremden `Origin`
  lehnt er ab.

  ```text
    OpenSpeakeasy ist noch nicht eingerichtet.
    Öffne im Browser:  http://127.0.0.1:8080/#/einrichtung
    Einrichtungscode:  <12 Zeichen>
    Auf einem entfernten Server zuerst einen Tunnel öffnen:  ssh -L 8080:127.0.0.1:8080 benutzer@server
  ```

- **Abschluss:** Zuerst prüft der Assistent, ob sich die Konfigurationsdatei schreiben lässt. Ziel ist
  `SPEAKEASY_CONFIG_FILE`, sonst `/etc/speakeasy/speakeasy.env`; geprüft wird mit einer Testdatei. Geht das nicht,
  bricht er mit einer klaren Meldung ab und ändert nichts. Einen Rückfallort gibt es nicht, weil ihn der nächste Start
  nicht fände. Danach legt er die Tabellen an, schreibt den Servernamen fest und erstellt den ersten Besitzer mit
  Passwort (ohne Einladung). **Die Konfigurationsdatei (Rechte `0600`) schreibt er zuletzt.** Scheitert vorher ein
  Datenbankschritt, bleibt also keine Datei zurück, die den nächsten Start halb eingerichtet hochfahren ließe. Dann
  wechselt `speakeasyd` **im selben Prozess** in den Normalbetrieb. Bei eigener Datenbank (ohne
  `SPEAKEASY_DATABASE_URL`) beendet der Assistent die dafür gestartete Instanz, und der Normalbetrieb startet sie neu.
- **Unter systemd** (`deploy/systemd/speakeasyd.service.example`): Die Einheit setzt
  `SPEAKEASY_CONFIG_FILE=/var/lib/speakeasy/speakeasy.env` fest, denn `ProtectSystem=strict` macht `/etc/speakeasy` für
  den Dienst schreibgeschützt (`ReadWritePaths` nennt nur `/var/lib/speakeasy`) — ohne diese Zeile bricht der
  Assistent jetzt mit einer klaren Meldung ab (siehe oben), statt in einen Rückfallpfad zu schreiben, den der nächste
  Start nicht findet. `EnvironmentFile=-/etc/speakeasy/speakeasy.env` (mit führendem `-`) bleibt für Betreiber, die von
  Hand konfigurieren wollen: Fehlt diese Datei, startet der Dienst trotzdem (eben im Einrichtungsmodus) statt gar nicht
  — eine frühere Fassung ohne das `-` ließ den Dienst beim allerersten Start scheitern. Code und Adresse stehen im
  Journal: `journalctl -u speakeasyd -f`.

> **Stand:** Die Schnittstelle (`/api/v1/setup/…`) und die Seite `#/einrichtung` im Web-Client sind beide gebaut
> (ADR 0011, Scheibe 2, Pakete 1 und 2); die Vorab-Prüfung der Beschreibbarkeit und das Schreiben der
> Konfigurationsdatei erst nach erfolgreicher Einrichtung (Paket 3, systemd-Nachbesserung) ebenfalls. Ruft der Browser
> eine beliebige Seite eines unkonfigurierten Servers auf, leitet der Client automatisch zur Einrichtung weiter.
> Geprüft (automatischer Browser-Test, Playwright, echte Programmdatei): kompletter Ablauf von `speakeasyd` ohne jede
> Konfiguration bis zur Anmeldung als neu angelegter Besitzer, über alle sechs Schritte der Seite, mit eigener (vom
> Server selbst betriebener) Datenbank; dabei auch falscher Code (Fehlertext), die Sperre von „acme“ ohne öffentliche
> Adresse, ein zweiter Durchlauf mit „self“ bis zur Anmeldung über `https`, und kein verbleibender PostgreSQL-Prozess
> nach dem Testlauf. Go-Tests im
> Paket `internal/setup`: falscher und richtiger Code, Sperre nach Fehlversuchen, fremde `Origin`, Abschluss mit
> fremder und mit eigener Datenbank (die eigene Instanz ist danach gestoppt), nicht beschreibbares Konfigurationsziel
> (mit und ohne explizit gesetztes `SPEAKEASY_CONFIG_FILE`, jeweils kein Besitzer und keine Datei irgendwo), ein
> Datenbankfehler nach bestandener Vorab-Prüfung (keine Konfigurationsdatei bleibt zurück, ein zweiter Versuch gelingt
> danach). Von Hand am Entwicklungsrechner mit der echten Programmdatei geprüft: `SPEAKEASY_CONFIG_FILE` auf einen
> beschreibbaren Pfad gesetzt, Einrichtung über die Schnittstelle (`env -i`, Code aus dem Protokoll, `POST finish` mit
> passender `Origin`-Kopfzeile), Neustart **ohne** Einrichtungsmodus liest dieselbe Datei.
> **Nicht geprüft:** ein vorhandenes (nicht vom Server verwaltetes) PostgreSQL als Ziel der Einrichtung, ein echter
> Lauf **unter systemd selbst** (kein `root`/`sudo` in dieser Umgebung verfügbar — die Unit-Datei ist nur gelesen,
> nicht ausgeführt worden), ein abgebrochener und neu gestarteter Assistent.

## Konten und Einladungen verwalten

Die Befehle `invite`, `reset-password`, `unlock`, `disable`, `enable`, `invites` und `revoke-invite` brauchen **dieselbe Konfiguration wie der Server** (Umgebungsvariablen oder `.env`), vor allem `SPEAKEASY_DATABASE_URL`. Sie laufen auf dem Server-Rechner und können neben dem laufenden Server benutzt werden.

### Den ersten Besitzer anlegen

Es gibt keine Anmeldung ohne Einladung, auch nicht für den ersten Nutzer. Lege deshalb nach der Installation eine Einladung für den ersten Besitzer an:

```text
$ speakeasyd invite -role owner -note "erster Besitzer"
Einladung 1 erstellt (owner, 1× verwendbar, gültig bis 12.12.2026 02:40).
Link (wird nur jetzt angezeigt, gespeichert wird nur ein Hash):
https://chat.example.org/#/einladung/<langer Code>
```

Öffne den Link im Browser und lege das Konto an ([Web-Client](../clients/web.md)). Der Link steht **nur in dieser Ausgabe**; der Server speichert nur einen Hash und kann ihn nicht erneut anzeigen. Ging er verloren, erstelle eine neue Einladung. Der Link beginnt mit der konfigurierten `SPEAKEASY_PUBLIC_BASE_URL`.

Optionen von `invite`:

| Option | Standard | Bedeutung |
|---|---|---|
| `-uses N` | `1` | wie oft die Einladung verwendbar ist |
| `-days N` | `7` | Gültigkeit in Tagen |
| `-role` | `member` | Rolle des neuen Kontos: `member` (Mitglied) oder `owner` (Besitzer) |
| `-note TEXT` | leer | Notiz für dich, z. B. für wen die Einladung ist |

Weitere Einladungen können Besitzer im Web-Client unter **Einladungen** selbst erstellen. **Besitzer** dürfen Einladungen erstellen und zurückziehen; **Mitglieder** nicht. Weitere Rechte und Rollen kommen mit M3.

### Passwort zurücksetzen

```text
$ speakeasyd reset-password anna
Neues Passwort (wird nur jetzt angezeigt; alle Geräte sind abgemeldet):
<Zufallspasswort>
```

Der Befehl setzt ein Zufallspasswort und meldet **alle Geräte** des Kontos ab. Gib das Passwort sicher an die Person weiter; sie sollte es sofort im Web-Client unter **Passwort** ändern. **Verschlüsselter Verlauf:** Der verschlüsselte Verlauf eines Kontos ist mit seinem Passwort gesichert ([Vertrag M2 S5](../../entwicklung/m2-s5-vertrag.md)). Nach einem Zurücksetzen öffnet ihn erst wieder ein schon gekoppeltes Gerät, das sich mit dem neuen Passwort anmeldet, oder der Wiederherstellungsschlüssel der Person oder ihr altes Passwort. Fehlt alles davon, ist der verschlüsselte Verlauf verloren; die Verwaltung zeigt deshalb an, ob ein Konto einen Wiederherstellungsschlüssel hat. Bei einem unbekannten Namen meldet der Befehl `Benutzer "…" gibt es nicht.` (Exit-Code `1`); ohne Namen gibt er den Aufruf aus (Exit-Code `2`).

### Anmeldesperre aufheben

```text
$ speakeasyd unlock anna
Anmeldesperre für "anna" aufgehoben (7 Fehlversuch(e) entfernt).
```

`unlock` löscht die vorgemerkten Fehlversuche (Tabelle `login_failures`, `kind = 'login'`) für diesen Benutzernamen — denselben Schritt, den `reset-password` nebenbei mitmacht. **Das Passwort bleibt unverändert, bestehende Sitzungen bleiben bestehen:** Anders als `reset-password` meldet `unlock` niemanden ab. Nützlich, wenn sich jemand vertippt hat und zu lange warten müsste, ohne dass ein neues Passwort nötig wäre. Bei einem unbekannten Namen: `Benutzer "…" gibt es nicht.` (Exit-Code `1`).

### Konto sperren und entsperren

```text
$ speakeasyd disable boris
Konto "boris" gesperrt. Alle seine Sitzungen sind beendet.

$ speakeasyd enable boris
Konto "boris" ist wieder entsperrt.
```

`disable` setzt `disabled_at` auf die aktuelle Zeit und beendet in derselben Transaktion **alle** Sitzungen dieses Kontos (sofort wirksam: eine offene Verbindung des Web-Clients wird spätestens bei der nächsten Sitzungsprüfung getrennt, siehe unten). Danach liefert `/api/v1/login` `403 account_disabled`; `/api/v1/me` liefert `401`. Das Passwort bleibt unverändert — ein entsperrtes Konto meldet sich mit dem alten Passwort wieder an. `enable` hebt die Sperre auf (`disabled_at = NULL`); vor der Sperre schon beendete Sitzungen bleiben beendet, das Konto meldet sich neu an.

**Offene WebSocket-Verbindung eines gesperrten Kontos:** Die Sitzungsprüfung bei Weckrufen (Prüfbericht W1, `wsSessionCheckEvery`, höchstens einmal je Sekunde) fragt dieselbe `Authenticate`-Abfrage ab, die auch `disabled_at IS NULL` verlangt. Ein gesperrtes Konto wird deshalb genauso behandelt wie ein abgemeldetes: Spätestens beim nächsten Ereignis in einem abonnierten Raum (oder beim Takt, standardmäßig alle 7 Sekunden) schließt der Server die Verbindung. Geprüft mit einer Abwandlung von `TestWSLoggedOutSessionGetsNoMoreEventsOnWake` (`disabled_at = now()` statt Abmelden): Kein Ereignis kam nach der Sperre noch an, die Verbindung wurde geschlossen.

**Der letzte aktive Besitzer kann nicht gesperrt werden:**

```text
$ speakeasyd disable anna
Dieses Konto ist der letzte aktive Besitzer und kann nicht gesperrt werden: Es müsste zuerst einen weiteren Besitzer geben.
```

Ohne diese Prüfung gäbe es nach dem Sperren keinen Besitzer mehr, der Konten oder Einladungen verwalten könnte. Lege zuerst einen zweiten Besitzer an (Einladung mit `-role owner`, oder die Rolle eines bestehenden Mitglieds ändern), dann lässt sich der erste sperren. Bei einem unbekannten Namen: `Benutzer "…" gibt es nicht.` (Exit-Code `1`).

**Sperren statt eines SQL-Befehls:** Frühere Betreiber mussten ein Konto von Hand mit `UPDATE users SET disabled_at = now()` sperren (direkt in der Datenbank, am laufenden Server vorbei). `disable` ersetzt das: Es widerruft zusätzlich die Sitzungen (das tat der SQL-Befehl allein nicht) und schützt vor dem letzten Besitzer. Ein SQL-Zugriff auf die Datenbank ist für das Sperren eines Kontos nicht mehr nötig.

### Einladungen verwalten

```text
$ speakeasyd invites
ID     Rolle    Nutzung    Gültig bis          Status        Notiz
3      member   1/5        20.12.2026 10:00    offen         für Team B
2      owner    1/1        19.12.2026 09:00    verbraucht    erster Besitzer
1      member   0/1        05.12.2026 08:00    abgelaufen

$ speakeasyd revoke-invite 3
Einladung 3 zurückgezogen.
```

`invites` listet alle Einladungen (neueste zuerst, höchstens 200), `revoke-invite ID` zieht eine davon zurück; bereits angelegte Konten bleiben davon unberührt. Beide nutzen dieselbe Logik wie die Verwaltung **Einladungen** im Web-Client (nur Besitzer sehen sie dort). Bei einer unbekannten oder schon zurückgezogenen ID: `Einladung … gibt es nicht oder ist schon zurückgezogen.` (Exit-Code `1`).

### Verwaltung über HTTP (Admin-Konsole Stufe 1, nur Schnittstelle)

Dieselben Aktionen wie `unlock`, `disable`, `enable`, `reset-password` und die Geräteliste gibt es auch als Schnittstelle für Besitzer, unter `/api/v1/admin/…` (Methode, Pfad und JSON-Felder: [Schnittstellen](schnittstellen.md)). Eine eigene Oberfläche dafür baut der Web-Client erst in einem späteren Schritt; bis dahin lässt sich die Schnittstelle direkt ansprechen (z. B. mit `curl`, mit demselben Sitzungs-Cookie wie der Web-Client). Zusätzlich zur Kommandozeile liefert sie eine Kontoübersicht (`GET /api/v1/admin/users`, mit Anmeldesperre, letzter Anmeldung und Zahl aktiver Sitzungen), Sitzungen eines fremden Kontos ansehen und beenden (`GET`/`DELETE /api/v1/admin/users/{username}/sessions`) und ein Statusbild des Servers (`GET /api/v1/admin/status`: Version, Datenbank, Medienserver, freier Speicher, Zahl der Konten und Räume). Dieselben Schutzregeln wie auf der Kommandozeile gelten auch hier: Ein Besitzer kann sich nicht selbst sperren (409 `self_disable`), der letzte aktive Besitzer kann nicht gesperrt werden (409 `last_owner`), und jede Aktion steht im Server-Log (wer, was, wen). Einladungen bleiben unter `/api/v1/invites` (schon vorhanden, M1).

### Wie Konten geschützt sind

| Maßnahme | Wirkung |
|---|---|
| Passwörter nur als Argon2id-Hash (64 MiB, 3 Durchläufe, 4 Threads) | Aus der Datenbank lässt sich kein Passwort lesen |
| Anmelde- und Einladungscodes nur als SHA-256-Hash | Ein Datenbankabzug enthält keine nutzbaren Codes |
| Sperre nach 10 Fehlversuchen in 10 Minuten, je Benutzername **und** je Adresse; ebenso für falsche „aktuelle Passwörter“ bei der Passwortänderung (je Konto) | Erschwert Raten; dieselbe Meldung für unbekannte Benutzer und falsche Passwörter. **Auch bei gleichzeitigen Anfragen** (siehe unten) |
| Bei unbekanntem Benutzer rechnet der Server mit einem Platzhalter-Hash (gleicher Rechenaufwand wie bei falschem Passwort) | Soll verhindern, dass sich Konten über die Antwortzeit erraten lassen. Der Aufwand ist gleich, **gemessen** wurde die Antwortzeit bisher nicht |
| Cookie `__Host-…`, `HttpOnly`, `SameSite=Strict`, `Secure` bei `https` | Kein Zugriff durch Skripte, kein Mitsenden an fremde Seiten |
| Prüfung des `Origin` bei ändernden Anfragen | Schutz vor Anfragen fremder Webseiten (CSRF) |
| Zeitangaben aus der Datenbankuhr | Ablauf und Sperrfenster hängen nicht an der Serveruhr |

**Sperre bei gleichzeitigen Anfragen (belegt, Prüfbericht B1/B2):** Der Server merkt jeden Versuch **vor** der Passwortprüfung vor und gibt den Platz bei richtiger Anmeldung zurück. Früher wurde erst nach der Prüfung gezählt: Dann sahen 60 gleichzeitige Anfragen alle noch null Fehlversuche, und alle 60 Passwörter wurden geprüft statt höchstens 10 (vom unabhängigen Prüfer gemessen). Jetzt scheitert dieser Test (`TestLoginThrottleHoldsUnderParallelAttempts`), wenn die Sperre fehlt, ebenso `TestChangePasswordCountsWrongAttempts` für die Passwortänderung. **Grenze:** Hinter derselben Adresse (zum Beispiel ein Büronetz) kann eine **richtige** Anmeldung für einen Augenblick gesperrt sein, wenn dort gerade gleichzeitig falsche Versuche laufen. **Bekannt und nicht geändert (Entscheidung offen):** Wer den Benutzernamen kennt, kann das Konto mit 10 falschen Anmeldungen je 10 Minuten aussperren (die Sperre je Name gilt von jeder Adresse aus).

**Adresse für die Sperre hinter einem Reverse-Proxy:** Ohne Einstellung zählt der Server die Adresse der Verbindung. Hinter einem Proxy wäre das immer der Proxy; setze dann `SPEAKEASY_TRUSTED_PROXY_HEADER` ([Konfigurationsreferenz](konfigurationsreferenz.md)). **Der Server glaubt die Kopfzeilen des Proxys (`X-Forwarded-For`, `X-Forwarded-Proto`) nur, wenn die Verbindung selbst von einem vertrauenswürdigen Proxy kommt** (belegt, Prüfbericht B4, Test `TestProxyHeadersAreIgnoredFromUntrustedConnections`):
- **Ohne weitere Einstellung** gelten nur Verbindungen von der **eigenen Maschine** (Loopback). Das ist der Normalfall der Anleitung: Der Proxy läuft auf demselben Rechner und leitet an `127.0.0.1` weiter. Wer den Server von außen **direkt** erreicht, kann die Zeilen nicht mehr fälschen, um die Sperre je Adresse zu umgehen oder sich zu `https` zu erklären.
- **Läuft der Proxy auf einem anderen Rechner,** trage dessen Adresse oder Netz in `SPEAKEASY_TRUSTED_PROXIES` ein (Einzeladresse oder Bereich, IPv4 und IPv6, kommagetrennt). Sobald die Einstellung gesetzt ist, zählt **nur noch diese Liste**, Loopback gilt dann nicht mehr automatisch.
- **Vergisst du den Eintrag,** sieht der Server die Adresse des Proxys statt der des Besuchers: Die Sperre trifft dann alle gemeinsam und im Host-Modus bleibt das Schema `http` (Anmeldung wird mit `insecure_transport` abgelehnt). Das ist die sichere Richtung und fällt sofort auf.
- **Grenze:** Gilt ein Proxy als vertrauenswürdig, glaubt der Server den **letzten** Eintrag der Kopfzeile. Ein zweiter Proxy davor (zum Beispiel ein CDN) ist nicht vorgesehen. Es bleibt auch dabei, dass der Server so eingerichtet sein sollte, dass er nur vom Proxy erreichbar ist (Firewall oder `SPEAKEASY_LISTEN` auf Loopback): Das ist der zweite Riegel.

## Räume, Nachrichten und der Signaturschlüssel

- **Nachrichten stehen im Klartext in der Datenbank.** Der Betreiber kann sie lesen; die Clients weisen darauf hin. Bearbeiten legt ein neues Ereignis an (der alte Text bleibt). **Löscht ein Nutzer eine Nachricht, entfernt der Server den Text und den aller Bearbeitungen aus der Datenbank** (`content` wird `{}`, Salz leer; Hash, Signatur und Kette bleiben). **Ältere Datenbanksicherungen und Schreibprotokolle enthalten den Text weiter**; wer Löschwünsche ernst nimmt, muss Sicherungen entsprechend befristen. Details: [Protokoll](../konzepte/protokoll.md).
- **Migration 0003** (Löschen, Bearbeiten, Fäden) bricht ab, wenn schon Ereignisse in der Datenbank stehen, weil sich die Kennungen ändern. Vor dem ersten Release: Entwicklungsdatenbank neu anlegen.
- **Jedes Ereignis ist vom Server signiert** (Ed25519) und verkettet. Den öffentlichen Schlüssel liefert `GET /.well-known/openspeakeasy/server` (`signing_key`).
- **Der private Signaturschlüssel steht in der Datenbank** (Tabelle `server_keys`). Er wird beim ersten Start erzeugt. **Jeder Datenbankabzug enthält ihn**; behandle Sicherungen deshalb wie Geheimnisse und gib sie nicht weiter. Geht die Datenbank verloren, geht auch der Schlüssel verloren, und die Ereignisse einer Sicherung lassen sich nur mit dem Schlüssel aus **derselben** Sicherung prüfen.
- **Räume anlegen** können nur Besitzer, im Web-Client auf der Startseite. Einen Befehl auf der Kommandozeile dafür gibt es nicht.
- **Echtzeit-Kanal hinter einem Reverse-Proxy:** Der Pfad `/api/v1/ws` braucht eine WebSocket-Weiterleitung (HTTP-Upgrade) und darf nicht nach kurzer Zeit getrennt werden. Der Server prüft die `Origin`: Sie muss genau `SPEAKEASY_PUBLIC_BASE_URL` entsprechen, sonst antwortet er mit 403. Der Proxy darf die Kopfzeile `Origin` also nicht verändern. Mit **Caddy 2.6.2** ist das ohne Zusatzeinstellung erfüllt (siehe unten, „Hinter einem Reverse-Proxy“). Andere Proxys sind **nicht geprüft**.
- **Lese-Fristen:** Eine Anfrage, deren Rumpf nur tröpfelt, hielt früher eine Verbindung beliebig lange offen (gemessen: Der Server schloss sie auch nach 6 s nicht). Jetzt gilt für JSON-Anfragen eine Lese-Frist von **30 Sekunden**, für den Dateiupload **15 Minuten** (für die ganze Übertragung, nicht je Stück), für die Echtzeit-Verbindung keine. Belegt in `TestSlowBodyIsCutOff` mit echtem Netz und verkürzten Fristen. **Grenze:** Die 15 Minuten gelten als Obergrenze der ganzen Übertragung; wer 25 MiB über eine Leitung unter etwa 230 kbit/s schickt, wird abgebrochen (zur Zahl: 25 MiB in 900 s sind rund 0,23 Mbit/s). Das ist nicht an einer langsamen Leitung gemessen. Der **Antwort**-Teil hat weiterhin kein Schreibzeitlimit außer in der Echtzeit-Verbindung (10 s).
- **Abgemeldete Sitzung und Echtzeit:** Meldet sich jemand ab oder wird gesperrt, wird die offene Echtzeit-Verbindung beim nächsten Weckruf (höchstens eine Sekunde später, sonst nach dem 7-Sekunden-Takt) geschlossen; bis dahin gelieferte Ereignisse sind nicht zurückholbar. Belegt in `TestWSLoggedOutSessionGetsNoMoreEventsOnWake`.
- **Grenzen je Konto:** höchstens 20 gleichzeitige Echtzeit-Verbindungen. Wer mehr braucht (viele offene Tabs und Geräte), erhält ab der 21. den Fehler 429.
- **Drosselung je Konto (Prüfbericht M1):** Nachrichten, Anrufversuche (`call_start`) und Uploads sind je Konto begrenzt (Token-Bucket, nur im Arbeitsspeicher, kein Datenbankzugriff). Standardwerte: Nachrichten `SPEAKEASY_RATE_MESSAGES_PER_SEC=5` mit Puffer `SPEAKEASY_RATE_MESSAGES_BURST=20`, Anrufversuche `SPEAKEASY_RATE_CALLS_PER_SEC` (≈0,33, ein Versuch alle 3 s) mit Puffer `SPEAKEASY_RATE_CALLS_BURST=3`, Uploads `SPEAKEASY_RATE_UPLOADS_PER_SEC=2` mit Puffer `SPEAKEASY_RATE_UPLOADS_BURST=10`. Der Puffer lässt kurze Bursts zu (schnelles Tippen mehrerer Nachrichten, mehrere Bilder auf einmal einfügen); erst dauerhaftes Überschreiten der Rate wird gebremst. Wird die Grenze überschritten, antwortet die HTTP-Schnittstelle mit 429 und der Kopfzeile `Retry-After`, der Echtzeit-Kanal mit dem Fehlercode `rate_limited` (keine eigene Kopfzeile, WebSocket-Nachrichten tragen keine). **Gemessen (Gegenprobe, `TestMessageRateLimitReturns429`):** Ohne die Drosselung nahm der Server 300 Nachrichten in 346 ms an (Prüfbericht); mit Standard-Puffer stört ein normaler Tester nicht (belegt in `TestMessageRateLimitDoesNotBlockNormalChatting`, 15 Nachrichten am Stück). **Grenze:** Die Zähler liegen im Arbeitsspeicher **eines** Prozesses und je Konto, nicht je Adresse (mehrere Konten können sich eine Adresse teilen, z. B. NAT); ein Neustart setzt sie zurück.

## Sicherung und Wiederherstellung

**Mit verwalteter Datenbank** (ohne `SPEAKEASY_DATABASE_URL`, siehe [Installation](installation.md#ohne-eigene-datenbank-verwaltete-datenbank)):
Das Sicherungsskript findet die Datenbank selbst über den Socket, den `speakeasyd` beim Start in
`<SPEAKEASY_DATA_DIR>/pg/socket_dir` hinterlegt. Läuft der Server nicht, startet das Skript die Datenbank kurz und
beendet sie danach wieder. Die Dateien der Datenbank selbst (`pg/`) sichert es nicht mit `tar`, sondern sauber über
`pg_dump`. Bei `zurueck` in ein leeres Datenverzeichnis legt das Skript die Datenbank neu an und spielt die
Sicherung ein. Das ist auch der Weg bei einem **Wechsel der PostgreSQL-Hauptversion**: mit der alten Version sichern,
neue Programme bereitstellen, in ein leeres Verzeichnis zurückspielen.


Das Skript `deploy/backup/speakeasy-backup.sh` sichert **alles, was zusammengehört**: die Datenbank (`pg_dump`) und das Datenverzeichnis mit `identity.json` und den Anhängen. Eine Sicherung nur der Datenbank enthält keine Dateien, eine nur des Verzeichnisses keine Zuordnung.

**Sichern:**

```text
SPEAKEASY_DATABASE_URL=… SPEAKEASY_DATA_DIR=… deploy/backup/speakeasy-backup.sh sichern /var/backups/speakeasy
```

Die Einstellungen sind dieselben wie beim Server (am einfachsten lädst du die Datei `/etc/speakeasy/speakeasy.env`). Das Skript legt im Zielordner einen Ordner `sicherung-JJJJMMTT-HHMMSS` an (bei zwei Sicherungen in derselben Sekunde mit angehängtem `-002`, `-003`, …), mit `datenbank.dump`, `daten.tar`, `verlauf.txt` (je Raum Zahl der Ereignisse, letzte Position und eine Prüfsumme über alle Ereignis-Kennungen) und `pruefsummen.txt` (Prüfsummen der drei anderen Dateien). Die Dateien bekommen die Rechte 0700 und 0600. Das Skript braucht `pg_dump`, `pg_restore`, `psql`, `tar`, `sha256sum` und `flock` (Paket `util-linux`).

- **Aufbewahrung:** Das Skript behält die neuesten `SPEAKEASY_BACKUP_KEEP` Sicherungen (Standard 14). **Angefasst werden nur Ordner, die genau so heißen, wie das Skript sie anlegt, und eine `pruefsummen.txt` enthalten.** Eigene Kopien oder Notizen im Zielordner (`sicherung-manuell`, `sicherung-0notiz.txt`) bleiben unberührt und zählen nicht mit.
- **Zielordner außerhalb der Daten:** Liegt der Zielordner (nach Auflösen von Symlinks) im Datenverzeichnis, bricht das Skript ab. Sonst würde jede Sicherung alle älteren mit einpacken.
- **Eine Sicherung je Zielordner:** Startet eine zweite gleichzeitig (zum Beispiel doppelt ausgelöster Zeitgeber), wartet sie auf die erste (Sperrdatei `.sperre`, leer und keine Sicherung). Sie gibt nach `SPEAKEASY_BACKUP_LOCK_WAIT` Sekunden (Standard 7200) auf und meldet es, damit eine hängende Sicherung nicht alle folgenden für immer blockiert.
- **Abbruch:** Scheitert etwas oder wird das Skript beendet (`SIGTERM`, `SIGINT`), bleibt keine halbe Sicherung liegen; es endet mit Fehler. Bei hartem Abbruch (`SIGKILL`, Speichermangel, Stromausfall) kann das Skript nicht aufräumen: Ein halber Arbeitsordner `.neu-…` (darin kann ein halber Dump mit dem Signaturschlüssel liegen) bleibt dann liegen, und **der nächste Lauf entfernt ihn**. Bis dahin liegt er mit den Rechten 0700.
- **Passwort der Datenbank:** Steht es in `SPEAKEASY_DATABASE_URL` (`postgres://<benutzer>:<passwort>@<adresse>/<datenbank>`), nimmt das Skript es heraus und übergibt es über `PGPASSWORD`, damit es **nicht in den Argumenten** der PostgreSQL-Programme (`ps`) steht. Das Passwort steht in der Adresse prozent-kodiert. **Grenze:** Nur diese Form wird umgeschrieben. Steht es als `password=…` im Suchteil oder in der Schlüssel-Wert-Schreibweise, warnt das Skript, und das Passwort bleibt sichtbar: Setze dann `PGPASSWORD` selbst. Zusätze, die nur der Server kennt (`pool_max_conns` und ähnliche), versteht `pg_dump` nicht und die Sicherung scheitert laut.
- **Datei ändert sich beim Lesen:** Ändert sich eine Datei im Datenverzeichnis, während `tar` sie liest (Upload), versucht das Skript es bis zu dreimal und meldet es; jeder andere Fehler bricht sofort ab.

**Täglich automatisch (systemd):** Kopiere `speakeasy-backup.service.example` und `speakeasy-backup.timer.example` aus `deploy/systemd/` nach `/etc/systemd/system/` (ohne `.example`), das Skript nach `/usr/local/bin/speakeasy-backup.sh`, lege `/var/backups/speakeasy` an (Besitzer `speakeasy`, Rechte 700) und starte `systemctl enable --now speakeasy-backup.timer`. Der Zeitgeber löst täglich gegen 03:30 aus und holt eine verpasste Sicherung nach dem nächsten Start nach. **Geprüft** ist, dass `systemd-analyze` die Dateien und den Zeitplan akzeptiert. **Nicht geprüft** ist ein tatsächlicher nächtlicher Lauf unter systemd.

**Wiederherstellen** (nur auf eine **frische, leere** Instanz):

```text
SPEAKEASY_DATABASE_URL=<neue leere Datenbank> SPEAKEASY_DATA_DIR=<neues leeres Verzeichnis> deploy/backup/speakeasy-backup.sh zurueck /var/backups/speakeasy/sicherung-…
```

Das Skript prüft zuerst die Prüfsummen (auch die von `verlauf.txt`) und **bricht ab**, wenn die Sicherung beschädigt ist. Es **weigert sich**, in eine Datenbank zu schreiben, in der **irgendetwas** liegt (Tabellen, Sichten oder Folgen in **jedem** Schema, oder ein eigenes Schema), und in ein nicht leeres Verzeichnis. Die Wiederherstellung der Datenbank läuft in **einer Transaktion**: Scheitert sie, bleibt die Zieldatenbank leer. Zum Schluss vergleicht das Skript den Verlauf der Datenbank mit `verlauf.txt` und **warnt** bei einer Abweichung (die Sicherung der Datenbank und der Vergleichsstand werden über zwei Verbindungen kurz nacheinander erhoben; kam dazwischen eine Nachricht, weicht er ab). Danach startest du den Server mit denselben Einstellungen wie zuvor, insbesondere **demselben `SPEAKEASY_SERVER_NAME`**.

**Was belegt ist (Test T13, mit echter Programmdatei, echter Datenbank und dem echten Skript):** Nach der Wiederherstellung auf einer frischen Instanz gilt dieselbe Anmeldung, der Verlauf ist **Zeile für Zeile gleich** (Position, Typ, Text), eine hochgeladene Datei mit Binärdaten kommt **Byte für Byte** zurück, und `identity.json` stimmt. Ein Neustart des Servers verliert keine Nachricht. Sechs gleichzeitig gestartete Sicherungen enden alle vollständig. Absichtlich eingebaute Fehler im Skript (Verzeichnis nicht gesichert, Prüfsummen nicht geprüft, Schutz vor nicht leerem Ziel entfernt, halbe Sicherung bleibt liegen, Sperre entfernt, Passwort bleibt in der Adresse, Prüfung nur im Standardschema, Aufbewahrung löscht Fremdes, Rest nach hartem Abbruch bleibt, `SIGTERM` ohne Abbruch, Vergleichsstand ohne Prüfsumme, `tar` ohne Wiederholung) lassen den Test scheitern.

**Was nicht belegt ist:**

- Die Wiederherstellung **auf einem anderen Rechner** und mit einer **anderen PostgreSQL-Hauptversion**. Getestet ist dieselbe Version auf demselben Rechner.
- Die **Dauer** bei großen Datenmengen. Getestet sind einige Nachrichten und eine kleine Datei.
- **Gleichzeitiges Schreiben** während der Sicherung: `pg_dump` liefert einen in sich stimmigen Stand der Datenbank, das Verzeichnis wird aber mit `tar` kopiert, während der Server läuft. Eine Datei, die genau in diesem Moment hochgeladen wird, kann in der Datenbank stehen und im Verzeichnis fehlen (oder umgekehrt). Für eine strenge Sicherung den Server kurz anhalten.
- **Voller Datenträger:** Das Skript bricht dann ab (`set -e`, die Programme melden einen Fehler). Das ist **nicht** durch einen Test belegt, nur durch Lesen des Skripts und eine Probe des Prüfers.
- **Sperre und Zeitlimit unter systemd:** Ein echter Lauf unter systemd (`ProtectSystem=strict`, Verbindung über einen Unix-Socket) ist nicht geprüft. Die Beispieldatei hat kein `TimeoutStartSec` und kein `OnFailure`: Ein Fehlschlag bleibt dort still, bis du `systemctl status speakeasy-backup.service` ansiehst. Richte eine Benachrichtigung ein, wenn dir das nicht genügt.
- **Mehr als 999 Sicherungen in einer Sekunde** und eine andere Spracheinstellung (`LC_COLLATE`) als die Standardsprache sind nicht geprüft.
- **Verschlüsselung der Sicherung.** Sie liegt im Klartext. Sie enthält den **privaten Signaturschlüssel** des Servers und **alle Nachrichten im Klartext**: Lege sie nur dort ab, wo nur du lesen darfst, und kopiere sie nicht ungeschützt auf fremde Speicher.
- **Gelöschte Nachrichten** stehen in älteren Sicherungen weiter (siehe oben).

## Ein Build für alle Betreiber

Die Programmdatei und der darin eingebettete Web-Client sind für alle Server **dieselben Bytes**. Name und Adresse kommen allein aus der Konfiguration. **Belegt** (Test T17 mit der echten Programmdatei): Zwei Server mit verschiedenen Namen liefern die Startseite und beide Dateien des Web-Clients **Byte für Byte gleich** aus, und in den Dateien steht **keiner der beiden Servernamen**. Der Client holt Namen und Adresse beim Start von `GET /config`. Außerdem prüft `make check` den gebauten Web-Client auf feste IP-Adressen und Domains (Prüfer `check-addresses -build`). Die Treffer, die er erlaubt (sechs Einträge für vier Werte), stammen aus der eingebundenen Bibliothek React (Kennungen und ein Fehlertext, keine Verbindungsziele) und stehen mit Begründung in [Adressregel](../../entwicklung/adressregel.md). Im Build gilt eine Ausnahme **nur für den genau eingetragenen Wert**; Dateien, die der Prüfer nicht als Text lesen kann, und Dateinamen mit `.dev.` oder `.test.` stellen dort nichts frei. **Grenze:** Vom Pfad einer URL sieht der Prüfer nichts: Ein Aufruf einer anderen Adresse auf einem der erlaubten Hosts (W3C-Namensräume, Fehlerseite von React) ginge durch.

**Nicht belegt:** dass auch ein auf einem anderen Rechner gebauter Client dieselben Bytes ergibt (der Build ist nicht reproduzierbar festgelegt), und dass keine Bibliothek zur Laufzeit eine fremde Adresse aufruft. Geprüft ist nur der Text der Dateien.

## Der Servername ist fest

Beim **ersten Start** schreibt der Server `SPEAKEASY_SERVER_NAME` in die Datei `identity.json` im Datenverzeichnis. Ab dann vergleicht er bei jedem Start:

```text
servername weicht vom gespeicherten Namen ab: gespeichert "chat.example.org", konfiguriert "neu.example.org" (siehe Handbuch, Servername)
```

Der Server startet dann nicht (Exit-Code `2`). **Grund:** Der Servername steckt in jeder Kennung (`@anna:chat.example.org`). Ändert er sich, sind alle Kennungen ungültig.

- **Die erreichbare Adresse** ist keine Pflicht: Ohne `SPEAKEASY_PUBLIC_BASE_URL` gilt die Adresse, unter der der Browser den Server aufruft ([ADR 0007](../../adr/0007-adresse-aus-der-anfrage.md)). Mit gesetztem Wert gilt genau diese und du kannst sie jederzeit ändern. Name und Adresse sind absichtlich getrennt.
- Den **Servernamen** zu ändern ist **nicht vorgesehen**. Wähle ihn zu Beginn mit Bedacht. Ein Umzug auf einen neuen Namen wird erst mit der Kontoumzug-Funktion (Meilenstein M9) möglich.
- `identity.json` gehört in die Datensicherung. Fehlt die Datei, schreibt der Server beim nächsten Start den *konfigurierten* Namen neu fest. Stelle deshalb bei einer Wiederherstellung sicher, dass der Name zur wiederhergestellten Datenbank passt.

## Anhänge und Anwesenheit

- **Anhänge** liegen im Klartext unter `<SPEAKEASY_DATA_DIR>/anhaenge/`. Eine Sicherung der Datenbank allein enthält **keine** Dateien, eine des Verzeichnisses allein keine Zuordnung: **sichere beides gemeinsam**. Eine Datei, deren Nachricht gelöscht wurde, ist aus dem Verzeichnis entfernt; **ältere Sicherungen enthalten sie weiter**.
- **Größe:** höchstens 25 MiB je Datei.
- **Tageskontingent je Konto (Prüfbericht M2):** `SPEAKEASY_ATTACH_QUOTA_MB`, Standard 500 MiB je 24 Stunden (gleitendes Fenster seit dem Upload, nicht Kalendertag). Ist das Kontingent erreicht, lehnt der Server weitere Uploads mit 429 (`quota_exceeded`) ab; der Platz wird **vor** dem Speichern vorgemerkt (gleiches Muster wie die Grenze der ungesendeten Uploads, Prüfbericht A1), damit es auch bei gleichzeitigen Uploads gilt (belegt: `TestAttachQuotaHoldsUnderConcurrency`, 20 parallele Uploads à 1 MiB gegen ein Kontingent von 10 MiB ergeben genau 10 angenommene). **Gemessen (Prüfbericht):** Ohne Kontingent speicherte ein Konto 200 MiB in 3,4 s, ohne an eine Grenze zu stoßen.
- **Mindest-Freispeicher (Prüfbericht M2):** `SPEAKEASY_ATTACH_MIN_FREE_MB`, Standard 1024 MiB (1 GiB). Unterschreitet der freie Speicherplatz im Datenverzeichnis diesen Wert, lehnt der Server **jeden** Upload mit 507 (Insufficient Storage) ab, unabhängig vom Kontingent des einzelnen Kontos: Das schützt die Platte selbst (Datenbank, Protokolle brauchen ebenfalls Platz). Lässt sich der freie Speicher nicht ermitteln (nur auf Linux unterstützt), wird nur diese Prüfung übersprungen, das Kontingent gilt unverändert weiter.
- **Grenze:** Beide Werte liegen im Arbeitsspeicher **eines** Prozesses (wie die Grenze der ungesendeten Uploads); mehrere Server-Prozesse an einer Datenbank werden ohnehin nicht unterstützt.
- **Ungesendete Uploads:** höchstens 20 je Konto. Die Grenze gilt **auch bei gleichzeitigen Uploads** (belegt, Prüfbericht A1: früher wurden 100 von 100 gleichzeitigen Uploads angenommen, weil der Server zuerst zählte und danach speicherte; Test `TestPendingUploadLimitHoldsUnderParallelUploads`). Ein gescheiterter Upload (zu groß, leer, abgebrochen) gibt seinen Platz zurück (`TestFailedUploadsReleaseTheirSlot`). **Grenze:** Die Zählung der gerade laufenden Uploads liegt im Arbeitsspeicher **eines** Prozesses; mehrere Server-Prozesse an einer Datenbank werden ohnehin nicht unterstützt (siehe Anwesenheit).
- **Aufräumen:** Der Server entfernt alle 10 Minuten hochgeladene Dateien, die seit über einer Stunde an keiner Nachricht hängen, sowie Dateien ohne Eintrag in der Datenbank **und unfertige Dateien (`.tmp-…`), die ein harter Abbruch (`kill -9`, Stromausfall) zurückgelassen hat und die älter als eine Stunde sind** (Prüfbericht A3; Test `TestCleanupOrphansAlsoSweepsOldTempFiles`; ein echter Absturz wurde nicht nachgestellt, nur die zurückgebliebene Datei) (laut Programmtext erscheint dann die Meldung „Anhänge aufgeräumt“ im Protokoll; am laufenden Server nicht geprüft). Die Aufräumfunktion ist in Tests belegt, nicht unter Last.
- **Keine Virenprüfung.** Der Server prüft Dateien nicht auf Schadsoftware.
- **Anwesenheit** liegt nur im Arbeitsspeicher des Prozesses. Ein Neustart vergisst sie; die Clients holen sie beim Wiederverbinden neu. Mehrere Server-Prozesse hinter einem Verteiler werden nicht unterstützt (jeder kennt nur seine Verbindungen).

## Medienserver und Anrufe

Der Server enthält einen **eigenen Medienserver** für private Sprachgespräche ([ADR 0010](../../adr/0010-medienserver.md)). Er läuft im selben Prozess, braucht keinen zusätzlichen Dienst und keine zusätzliche Software.

- **Port freigeben:** Der Medienserver belegt **einen Port für UDP und für TCP** (`SPEAKEASY_MEDIA_PORT`, Standard 7881). In der Firewall des Servers müssen **beide Protokolle** auf diesem Port von außen erreichbar sein. Er läuft **nicht** hinter Caddy: Der Reverse-Proxy leitet nur das Web (HTTPS und WebSocket), der Medienport wird direkt erreicht.
- **Hinter NAT** (zum Beispiel ein Anbieter mit privater und öffentlicher Adresse): Trage die öffentliche Adresse in `SPEAKEASY_MEDIA_PUBLIC_IPS` ein. Ohne die Einstellung meldet der Server die Adressen seiner Netzwerkschnittstellen; Clients außerhalb des Netzes erreichen ihn dann nicht.
- **Start:** Ist der Port belegt, bricht der Server mit einer klaren Meldung ab (`Medienserver`, mit Port). Beim Start steht „Medienserver bereit“ mit dem Port im Protokoll. Befehle wie `speakeasyd invite` starten den Medienserver nicht und stören ihn nicht.
- **Protokoll:** Bei jedem Gespräch schreibt der Server je Teilnehmer die gewählte Route (`Medienroute`, zum Beispiel `host/udp`). So siehst du, ob ein Gespräch direkt über UDP oder über TCP läuft.
- **Nur im Arbeitsspeicher:** Laufende Anrufe und Medien-Sitzungen überleben keinen Neustart. Mehrere Server-Prozesse hinter einem Verteiler werden nicht unterstützt.
- **Daten:** Der Server speichert keinen Ton und keine Aufzeichnung. Die Gespräche sind **nicht** Ende-zu-Ende verschlüsselt; der Server ist die Gegenstelle der Browser und könnte technisch mithören.

**Nicht geprüft und noch nicht möglich:**

- Gespräche **aus getrennten Netzen**, durch Firewalls und NAT. Geprüft ist bisher nur: zwei Browser auf demselben Rechner, Ton fließt über den Medienserver, Auflegen räumt alles auf.
- **Relay hinter strengen Firewalls:** Ein Netz, das ausgehend nur Port 443 erlaubt, erreicht den Medienport nicht, das Gespräch scheitert dort. Ob ein Relay gebaut wird, ist nicht entschieden. Der Plan sah dafür LiveKit mit TURN auf 443 vor; diese Zusage ist **nicht** erfüllt.
- Verhalten bei vielen gleichzeitigen Gesprächen und der tatsächliche Bedarf an Rechenzeit und Bandbreite: nicht gemessen.

## Dateien und Rechte

| Pfad | Inhalt | Rechte |
|---|---|---|
| `<SPEAKEASY_DATA_DIR>/` | alle Daten des Servers | `0700` (nur der Benutzer des Servers) |
| `<SPEAKEASY_DATA_DIR>/identity.json` | festgeschriebener Servername und Zeitpunkt | `0600` |
| `<SPEAKEASY_DATA_DIR>/anhaenge/` | hochgeladene Dateien, je Datei eine zufällige Kennung, in Unterordnern nach den ersten zwei Zeichen | `0700` |
| `<SPEAKEASY_DATA_DIR>/tls/` | nur mit `SPEAKEASY_TLS=self`: eigene Zertifizierungsstelle (`ca.crt`, `ca.key`) | Ordner `0700`, Dateien `0600` |
| `<SPEAKEASY_DATA_DIR>/tls/acme/` | nur mit `SPEAKEASY_TLS=acme`: Konto bei der Ausgabestelle und Zertifikate | Ordner `0700` |

Der Server läuft **nicht als root**. Lege einen eigenen Benutzer an und gib ihm nur das Datenverzeichnis.

## Protokolle

Der Server schreibt Textprotokolle nach `stderr` (bei systemd: ins Journal). Die Ausführlichkeit steuert `SPEAKEASY_LOG_LEVEL`. Beim Start erscheint eine Zeile mit der Konfiguration; sie enthält **keine** Geheimnisse. Protokolle enthalten nie Passwörter, Token oder Nachrichteninhalte.

## Hinter einem Reverse-Proxy

Der Server spricht nur Klartext-HTTP auf `SPEAKEASY_LISTEN` und ist dafür gedacht, **hinter einem Reverse-Proxy** zu laufen, der TLS übernimmt. Der Proxy leitet alle Pfade weiter und muss `https` nach außen anbieten, sonst verweigern Browser Mikrofon und Bildschirmfreigabe. Die Vorlage für Caddy steht in `deploy/caddy/Caddyfile.example`: ein einziger Block mit `reverse_proxy 127.0.0.1:8080`.

**Geprüft** (Testserver: Ubuntu 26.04, Caddy 2.6.2, PostgreSQL 18.6, Chromium 153 als Client im Heimnetz, Zertifikat von Caddys eigener Zertifizierungsstelle `tls internal`):

- Konto anlegen und anmelden über `https`; das Cookie trägt `__Host-`, `Secure`, `HttpOnly`, `SameSite=Strict`, Pfad `/`; `document.cookie` ist leer.
- Echtzeit läuft über `wss://`. Eine Nachricht kam bei einem zweiten Browser nach 81 ms an, das Löschen ebenfalls live. Nach 70 Sekunden ohne Verkehr kam die nächste Nachricht noch an (keine Trennung durch den Proxy; **längere Ruhezeiten wurden nicht geprüft**).
- Die Sicherheits-Kopfzeilen des Servers (`Content-Security-Policy`) kommen durch den Proxy.
- `Origin`-Schutz durch den Proxy: richtige Origin am WebSocket 101, fremde Origin 403, falsches Schema (`http://` statt `https://`) 403, ohne Origin (Programme ohne Browser) 101. Ein `POST` mit fremder Origin: 403.
- **Login-Sperre:** Mit `SPEAKEASY_TRUSTED_PROXY_HEADER=X-Forwarded-For` sieht der Server die Adresse des **Clients**, nicht die des Proxys (in der Datenbank steht die Client-Adresse). Nach 10 Fehlversuchen kam 429. Gefälschte `X-Forwarded-For`-Werte, die ein Client mitschickt, umgingen die Sperre **nicht**: Caddy ersetzt die Kopfzeile von Clients, denen es nicht vertraut (Standardverhalten von Caddy, hier gemessen). Seit Prüfbericht B4 prüft zusätzlich der Server selbst, dass die Verbindung von einem vertrauenswürdigen Proxy kommt (siehe oben); diese Messung am Testserver stammt noch aus der Zeit davor und wurde danach **nicht** wiederholt.
- Alle Migrationen (0001 bis 0003) laufen auf PostgreSQL 18.6 aus Ubuntu.

**Nicht geprüft:** Zertifikate über öffentliches ACME (der Testname `chat.example.org` ist reserviert, dafür gibt es kein öffentliches Zertifikat), andere Proxys (nginx, Traefik), Betrieb im offenen Internet, Lastverhalten und Verbindungen länger als 70 Sekunden ohne Verkehr.

## Fehlerbehebung

| Meldung oder Verhalten | Ursache | Abhilfe |
|---|---|---|
| `Pflichtwert … fehlt` | Pflichteinstellung nicht gesetzt | Wert setzen ([Konfigurationsreferenz](konfigurationsreferenz.md)) |
| `unbekannte Einstellung SPEAKEASY_…` | Tippfehler im Namen | Schreibweise prüfen; die Referenz listet alle gültigen Namen |
| `servername weicht vom gespeicherten Namen ab` | Name wurde nach dem ersten Start geändert | Alten Namen zurücksetzen ([Der Servername ist fest](#der-servername-ist-fest)) |
| `http ist nur mit SPEAKEASY_ALLOW_INSECURE_HTTP=true erlaubt` | Öffentliche Adresse beginnt mit `http://` | `https://` verwenden; `http` nur für lokale Entwicklung |
| `ungültiger Servername … IP-Adressen sind als Servername nicht erlaubt` | Servername ist eine IP-Adresse | Einen Hostnamen verwenden, z. B. `chat.example.org` |
| Exit-Code `2` beim Start | Konfiguration ungültig oder Namenskonflikt | Die Ausgabe nennt jedes Problem einzeln |
| Nutzer meldet „zu viele Fehlversuche“ | Sperre nach 10 Fehlversuchen in 10 Minuten | Warten (die Meldung nennt die Minuten). Hinter einem Proxy ohne `SPEAKEASY_TRUSTED_PROXY_HEADER` teilen sich **alle** Nutzer eine Adresse und sperren sich gegenseitig |
| Einladungslink verloren | Der Link wird nur einmal angezeigt | Neue Einladung erstellen |
| Besitzer ausgesperrt | Passwort vergessen | `speakeasyd reset-password NAME` |
| Nutzer meldet, sich nicht anmelden zu können, obwohl das Passwort stimmt und 10 Minuten vergangen sind | Anmeldesperre (10 Fehlversuche in 10 Minuten je Name) hängt noch | `speakeasyd unlock NAME` |
| Konto soll kein Zugriff mehr haben (z. B. Mitarbeiter ausgeschieden) | — | `speakeasyd disable NAME`; Rückgängig mit `speakeasyd enable NAME` |
| Browser meldet bei der Echtzeit-Verbindung 403 | `Origin` passt nicht zur Adresse des Servers (bei gesetztem `SPEAKEASY_PUBLIC_BASE_URL` diese; sonst Schema und Host der Anfrage): falsche Adresse, Proxy verändert `Host` oder `Origin`, http statt https | Adresse und Proxy prüfen; ohne feste Adresse muss der Proxy `Host` unverändert weiterreichen |
| Anmeldung scheitert mit `insecure_transport` (400) | Der Server ist ohne feste Adresse über `http` aufgerufen worden | Über `https` aufrufen; hinter einem Proxy `SPEAKEASY_TRUSTED_PROXY_HEADER` setzen, damit `X-Forwarded-Proto` gilt |
| Anmeldung scheitert mit `bad_host` (400) | Die Host-Zeile der Anfrage ist keine gültige Adresse | Den Proxy prüfen, der den Host verändert |
| Die Echtzeit-Verbindung eines Nutzers wird mit 429 abgelehnt, Nachrichten kommen nicht live an | mehr als 20 gleichzeitige Echtzeit-Verbindungen für dieses Konto (jeder offene Tab und jedes Gerät zählt eine) | Nicht benötigte Tabs und Geräte schließen |
| Beim Start: `Medienserver … address already in use` (Exit-Code `2`) | Der Medienport ist schon belegt (UDP oder TCP) | Einen anderen Port in `SPEAKEASY_MEDIA_PORT` setzen oder das andere Programm beenden |
| Nutzer sehen „Medienverbindung fehlgeschlagen.“ | Der Medienport ist von ihrem Netz aus nicht erreichbar (Firewall, fehlende Freigabe für UDP **und** TCP) oder `SPEAKEASY_MEDIA_PUBLIC_IPS` fehlt hinter NAT | Port für UDP und TCP freigeben; hinter NAT die öffentliche Adresse eintragen |
| Nutzer sehen „Medienserver nicht verfügbar.“ | Der Medienserver läuft nicht oder ist nicht angebunden | Beim Start nach „Medienserver bereit“ im Protokoll suchen |
| Gespräche klappen im Heimnetz, aber nicht von unterwegs | Das mobile Netz oder ein Firmennetz sperrt den Medienport; ein Relay über 443 gibt es nicht | Anderes Netz versuchen; der Plan-Punkt „TURN über 443“ ist offen |
