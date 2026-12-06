// Package config lädt und prüft die Betreiber-Konfiguration.
//
// Es gibt genau ein Register aller Einstellungen (Fields). Aus ihm entstehen das Laden,
// die Prüfung, die Handbuchseite „Konfigurationsreferenz“ und die Datei deploy/.env.example.
// Dadurch kann die Dokumentation nicht von der Software abweichen (siehe tools/gen-config-docs).
//
// Regel (Plan, Abschnitt 5.8): Pflichtwerte haben KEINEN Standardwert im Code. Standardwerte
// gibt es nur für Grenzen, Zeiten und Ports, nie für Adressen oder Namen.
package config

// Field beschreibt eine Einstellung.
type Field struct {
	Env      string // Name der Umgebungsvariable und des Schlüssels in der Konfigurationsdatei
	Required bool   // Pflichtwert: fehlt er, bricht der Start ab
	Default  string // nur für Nicht-Pflichtwerte; leer = kein Standard
	Secret   bool   // Wert wird nie ausgegeben oder protokolliert
	Example  string // reservierter Beispielwert für die Dokumentation (nur example.org/*.invalid usw.)
	Summary  string // ein Satz, was die Einstellung bewirkt
	Details  string // wann man sie ändert, Folgen, Besonderheiten
	Since    string // Meilenstein, in dem die Einstellung eingeführt wurde
}

// Fields ist das vollständige Register. Neue Einstellungen werden NUR hier ergänzt;
// danach `make docs` ausführen (aktualisiert Handbuch und .env.example).
var Fields = []Field{
	{
		Env:      "SPEAKEASY_SERVER_NAME",
		Required: true,
		Example:  "chat.example.org",
		Summary:  "Logische Identität dieses Servers.",
		Details: "Steckt in jeder Kennung (`@anna:chat.example.org`). Wird beim ersten Start in `identity.json` im " +
			"Datenverzeichnis festgeschrieben und danach nur noch verglichen: Eine spätere Änderung verhindert den Start. " +
			"Erlaubt: kleingeschriebener Hostname mit mindestens zwei Teilen, optional mit Port. Keine IP-Adresse, kein Schema, kein Pfad. " +
			"Der Name muss nicht mit der erreichbaren Adresse übereinstimmen (siehe `SPEAKEASY_PUBLIC_BASE_URL`).",
		Since: "M1",
	},
	{
		Env:     "SPEAKEASY_PUBLIC_BASE_URL",
		Default: "",
		Example: "https://chat.example.org",
		Summary: "Feste Adresse, unter der Clients diesen Server erreichen (optional).",
		Details: "**Leer lassen**, wenn der Server unter wechselnden Adressen erreichbar sein soll (Heimnetz, IP-Adresse, mehrere Namen): " +
			"Dann gilt die Adresse, unter der der Browser den Server aufgerufen hat (`Host` der Anfrage), und das Schema ergibt sich aus der " +
			"Verbindung (hinter einem Proxy aus `X-Forwarded-Proto`, wenn `SPEAKEASY_TRUSTED_PROXY_HEADER` gesetzt ist). Die Prüfung gegen fremde Webseiten " +
			"bleibt: `Origin` muss zu dieser Adresse passen. **Setzen** für einen öffentlichen Server mit fester Domain: Dann ist nur genau diese " +
			"Adresse erlaubt, und Einladungslinks auf der Kommandozeile (`speakeasyd invite`) tragen sie. Nur Schema, Host und optional Port, ohne Pfad. " +
			"Muss `https` sein, außer `SPEAKEASY_ALLOW_INSECURE_HTTP=true` ist gesetzt. Darf sich ändern (anders als der Servername).",
		Since: "M1",
	},
	{
		Env:      "SPEAKEASY_DATA_DIR",
		Required: true,
		Example:  "/var/lib/speakeasy",
		Summary:  "Verzeichnis für alle Daten des Servers (Identität, später Anhänge).",
		Details: "Wird beim ersten Start angelegt (Rechte 0700). Gehört in die Datensicherung. " +
			"Ein Pflichtwert, damit niemals unbemerkt in ein flüchtiges Verzeichnis geschrieben wird.",
		Since: "M1",
	},
	{
		Env:     "SPEAKEASY_DATABASE_URL",
		Secret:  true,
		Default: "",
		Example: "postgres://speakeasy:CHANGE-ME@db.example.org/speakeasy",
		Summary: "Adresse der PostgreSQL-Datenbank (enthält das Datenbankpasswort). Leer: `speakeasyd` betreibt eine eigene PostgreSQL-Instanz.",
		Details: "Üblicher Aufbau: `postgres://<benutzer>:<passwort>@<host>/<datenbank>`. Der Server legt beim Start fehlende Tabellen an und " +
			"führt neue Schema-Änderungen selbst aus (Migrationen). Die Adresse enthält ein Geheimnis: Sie steht nur in deiner `.env`, " +
			"wird nie ausgegeben oder protokolliert und gehört nicht in Git. Die Datenbank gehört in die Datensicherung. " +
			"Eine Datenbank gehört genau zu einem Servernamen: Wird sie unter einem anderen Namen betrieben, startet der Server nicht. " +
			"**Leer lassen** (ADR 0011, Scheibe 1): Dann richtet `speakeasyd` eine eigene PostgreSQL-Instanz in `<SPEAKEASY_DATA_DIR>/pg/data` " +
			"ein und betreibt sie (nur über einen Unix-Socket, ohne Passwort, ohne Netzwerkport). Voraussetzung dafür sind vorhandene " +
			"PostgreSQL-Programme (siehe `SPEAKEASY_PGBIN`); fehlen sie, nennt der Server, was zu tun ist.",
		Since: "M1",
	},
	{
		Env:     "SPEAKEASY_PGBIN",
		Default: "",
		Example: "/usr/lib/postgresql/18/bin",
		Summary: "Ordner mit den PostgreSQL-Programmen (initdb, pg_ctl, postgres, psql, createdb) für die eigene Datenbank (ADR 0011).",
		Details: "Nur wirksam, wenn `SPEAKEASY_DATABASE_URL` leer ist. Leer (Standard): Der Server sucht zuerst neben seiner eigenen " +
			"Programmdatei (Ordner `pgsql/bin`, so bringt das Linux-Archiv PostgreSQL mit), danach `/usr/lib/postgresql/*/bin` " +
			"(höchste gefundene Version). Setze diese Einstellung nur, wenn PostgreSQL an einem anderen Ort liegt (zum Beispiel " +
			"über die Paketverwaltung installiert, aber unter einem abweichenden Pfad). Ohne auffindbare Programme startet der " +
			"Server mit einer Fehlermeldung, was zu installieren oder einzutragen ist.",
		Since: "M1",
	},
	{
		Env:     "SPEAKEASY_SESSION_DAYS",
		Default: "30",
		Example: "30",
		Summary: "Wie lange eine Anmeldung auf einem Gerät gültig bleibt, in Tagen (1 bis 365).",
		Details: "Danach muss sich der Nutzer auf diesem Gerät neu anmelden. Nutzer können Geräte jederzeit selbst abmelden; " +
			"das wirkt sofort. Ein Zurücksetzen des Passworts beendet alle Anmeldungen.",
		Since: "M1",
	},
	{
		Env:     "SPEAKEASY_TRUSTED_PROXY_HEADER",
		Default: "",
		Example: "X-Forwarded-For",
		Summary: "Kopfzeile, aus der die Adresse des Besuchers gelesen wird, wenn ein Reverse-Proxy davor steht.",
		Details: "Leer (Standard): Es zählt die Adresse der Verbindung. Hinter einem Reverse-Proxy ist das die Adresse des Proxys, " +
			"und die Sperre nach Fehlversuchen würde alle Besucher gemeinsam treffen. Setze dann den Namen der Kopfzeile, die dein Proxy setzt " +
			"(bei Caddy `X-Forwarded-For`). **Nur setzen, wenn ausschließlich der Proxy den Server erreichen kann**, sonst kann jeder " +
			"die Zeile fälschen und die Sperre umgehen. Es wird der letzte Eintrag der Zeile verwendet (der vom Proxy angefügte). " +
			"**Zusätzlich glaubt der Server die Kopfzeile nur, wenn die Verbindung von einem vertrauenswürdigen Proxy kommt** " +
			"(siehe `SPEAKEASY_TRUSTED_PROXIES`): Wer den Server direkt erreicht, kann die Zeile nicht mehr fälschen.",
		Since: "M1",
	},
	{
		Env:     "SPEAKEASY_TRUSTED_PROXIES",
		Default: "",
		Example: "<adresse-oder-bereich-deines-proxys>",
		Summary: "Adressen oder Bereiche der Reverse-Proxys, deren Kopfzeilen der Server glaubt (optional, kommagetrennt).",
		Details: "Gilt nur zusammen mit `SPEAKEASY_TRUSTED_PROXY_HEADER`. Der Server liest `X-Forwarded-For` (Adresse des Besuchers) und " +
			"`X-Forwarded-Proto` (https oder http) nur, wenn die **Verbindung selbst** von einer der hier genannten Adressen kommt. " +
			"Eine Verbindung von jeder anderen Adresse bekommt keinen Glauben: Dort zählt die Adresse der Verbindung, und " +
			"`X-Forwarded-Proto` wird ignoriert. **Leer (Standard): nur Verbindungen von der eigenen Maschine** (Loopback, also ein Proxy " +
			"auf demselben Rechner, wie in der Anleitung). Läuft der Proxy auf einem anderen Rechner, trage hier dessen Adresse oder " +
			"Netz ein (Einzeladresse oder Bereich mit `/`, IPv4 und IPv6). Fehlt der Eintrag, sieht der Server dann die Adresse des Proxys " +
			"statt der des Besuchers: Das ist die sichere Richtung (die Sperre trifft alle gemeinsam), nicht die gefährliche.",
		Since: "M1",
	},
	{
		Env:     "SPEAKEASY_LISTEN",
		Default: ":8080",
		Example: ":8080",
		Summary: "Lokale Adresse und Port, auf dem der Server lauscht.",
		Details: "Üblicherweise lauscht der Server nur hinter einem Reverse-Proxy (z. B. Caddy), der TLS übernimmt. " +
			"Nur ein Port (`:8080`) bedeutet: alle Schnittstellen. Eine Schnittstelle einzuschränken ist Sache des Betreibers in dieser Einstellung, " +
			"nicht des Codes.",
		Since: "M1",
	},
	{
		Env:     "SPEAKEASY_ALLOW_INSECURE_HTTP",
		Default: "false",
		Example: "false",
		Summary: "Erlaubt eine `http://`-Adresse als öffentliche Adresse (nur für lokale Entwicklung).",
		Details: "Im Betrieb nie auf `true` setzen: Browser verweigern dann Mikrofon- und Bildschirmfreigabe, " +
			"und Anmeldedaten laufen unverschlüsselt.",
		Since: "M1",
	},
	{
		Env:     "SPEAKEASY_LOG_LEVEL",
		Default: "info",
		Example: "info",
		Summary: "Ausführlichkeit der Protokolle: `debug`, `info`, `warn` oder `error`.",
		Details: "Protokolle enthalten nie Passwörter, Token oder Nachrichteninhalte.",
		Since:   "M1",
	},
	{
		Env:     "SPEAKEASY_MEDIA_PORT",
		Default: "7881",
		Example: "7881",
		Summary: "Port des Medienservers (SFU, ADR 0010): gilt gleichzeitig für UDP und TCP.",
		Details: "Ein einziger Port genügt für beide Transportarten (Pion-ICE-Mux), damit die Firewall nur eine Regel braucht. " +
			"UDP ist der übliche Weg; TCP ist der Rückfall für Netze, die UDP sperren (Plan 7.2 E2 Schritt 4). " +
			"Ein TURN-Relay über TCP/443 ist damit **nicht** eingerichtet (Caddy belegt 443 bereits mit TLS); siehe ADR 0010.",
		Since: "M1",
	},
	{
		Env:     "SPEAKEASY_MEDIA_PUBLIC_IPS",
		Default: "",
		Example: "<öffentliche-IP-deines-Servers>",
		Summary: "Öffentliche Adresse(n) des Medienservers, kommagetrennt (optional).",
		Details: "Leer (Standard): Der Medienserver ermittelt seine Kandidaten aus den Adressen der Netzwerkschnittstellen " +
			"(host-Kandidaten). Hinter einer NAT (z. B. Cloud-Anbieter mit privater und öffentlicher Adresse) hier die " +
			"öffentliche(n) Adresse(n) eintragen (IPv4 und/oder IPv6), damit Clients außerhalb des Netzes den Server erreichen.",
		Since: "M1",
	},
	{
		Env:     "SPEAKEASY_MEDIA_ALLOW_LOOPBACK",
		Default: "false",
		Example: "false",
		Summary: "Erlaubt Loopback-Adressen (die Adresse des eigenen Rechners) als ICE-Kandidaten des Medienservers.",
		Details: "Nur für lokale Entwicklung und Tests: Ohne diese Einstellung verwirft der Medienserver Loopback-Kandidaten, " +
			"weil sie im echten Betrieb nie erreichbar sind und nur zur Verwirrung führen würden. Im Betrieb nie auf `true` setzen.",
		Since: "M1",
	},
	{
		Env:     "SPEAKEASY_RATE_MESSAGES_PER_SEC",
		Default: "5",
		Example: "5",
		Summary: "Drosselung für Nachrichten je Konto: erlaubte Rate in Nachrichten je Sekunde (Token-Bucket, Prüfbericht M1).",
		Details: "Nur im Arbeitsspeicher, nicht persistiert; ein Neustart setzt die Zähler zurück. Gilt je Konto, nicht je " +
			"Adresse (mehrere Konten können sich eine Adresse teilen). Wird die Rate überschritten, antwortet die " +
			"HTTP-Schnittstelle mit 429 und `Retry-After`, der Echtzeit-Kanal mit dem Fehlercode `rate_limited`. Der " +
			"Puffer (`SPEAKEASY_RATE_MESSAGES_BURST`) lässt kurze Bursts zu (schnelles Tippen mehrerer Nachrichten); erst " +
			"dauerhaftes Überschreiten der Rate wird gebremst.",
		Since: "M1",
	},
	{
		Env:     "SPEAKEASY_RATE_MESSAGES_BURST",
		Default: "20",
		Example: "20",
		Summary: "Drosselung für Nachrichten je Konto: Puffergröße (wie viele Nachrichten auf einen Schlag erlaubt sind).",
		Details: "Siehe `SPEAKEASY_RATE_MESSAGES_PER_SEC`.",
		Since:   "M1",
	},
	{
		Env:     "SPEAKEASY_RATE_CALLS_PER_SEC",
		Default: "0.3333333333333333",
		Example: "0.3333333333333333",
		Summary: "Drosselung für Anrufe (call_start) je Konto: erlaubte Rate in Anrufversuchen je Sekunde.",
		Details: "Standard entspricht einem Anrufversuch alle 3 Sekunden. Bremst wiederholtes Anklingeln (Dauerklingeln " +
			"eines fremden Kontos). Siehe `SPEAKEASY_RATE_MESSAGES_PER_SEC` für die Funktionsweise.",
		Since: "M1",
	},
	{
		Env:     "SPEAKEASY_RATE_CALLS_BURST",
		Default: "3",
		Example: "3",
		Summary: "Drosselung für Anrufe je Konto: Puffergröße.",
		Details: "Siehe `SPEAKEASY_RATE_CALLS_PER_SEC`.",
		Since:   "M1",
	},
	{
		Env:     "SPEAKEASY_RATE_UPLOADS_PER_SEC",
		Default: "2",
		Example: "2",
		Summary: "Drosselung für Uploads je Konto: erlaubte Rate in Uploads je Sekunde.",
		Details: "Siehe `SPEAKEASY_RATE_MESSAGES_PER_SEC` für die Funktionsweise. Ergänzt, nicht ersetzt, die Grenze von " +
			"20 gleichzeitig ungesendeten Uploads je Konto (`MaxPendingUploads`) und das Tageskontingent " +
			"(`SPEAKEASY_ATTACH_QUOTA_MB`).",
		Since: "M1",
	},
	{
		Env:     "SPEAKEASY_RATE_UPLOADS_BURST",
		Default: "10",
		Example: "10",
		Summary: "Drosselung für Uploads je Konto: Puffergröße.",
		Details: "Siehe `SPEAKEASY_RATE_UPLOADS_PER_SEC`.",
		Since:   "M1",
	},
	{
		Env:     "SPEAKEASY_ATTACH_QUOTA_MB",
		Default: "500",
		Example: "500",
		Summary: "Tageskontingent für Anhänge je Konto in MiB (Prüfbericht M2).",
		Details: "Zählt die Größe aller Anhänge, die ein Konto in den letzten 24 Stunden hochgeladen hat (gleitendes " +
			"Fenster, nicht Kalendertag). Ist das Kontingent erreicht, lehnt der Server weitere Uploads mit 429 ab. " +
			"Das Kontingent gilt auch bei gleichzeitigen Uploads (Platz wird vor dem Speichern vorgemerkt, wie bei " +
			"der Grenze `MaxPendingUploads`, Prüfbericht A1).",
		Since: "M1",
	},
	{
		Env:     "SPEAKEASY_ATTACH_MIN_FREE_MB",
		Default: "1024",
		Example: "1024",
		Summary: "Mindest-Freispeicher im Datenverzeichnis in MiB, unterhalb dessen Uploads abgelehnt werden (Prüfbericht M2).",
		Details: "Vor jedem Upload prüft der Server den freien Speicher im Anhangs-Verzeichnis (`SPEAKEASY_DATA_DIR`). " +
			"Ist weniger als dieser Wert frei, antwortet der Server mit 507 (Insufficient Storage), unabhängig vom " +
			"Kontingent des Kontos: Das schützt die Platte selbst, wenn viele Konten gemeinsam nah an ihr Kontingent " +
			"kommen oder andere Daten des Servers (Datenbank, Protokolle) Platz brauchen.",
		Since: "M1",
	},
	{
		Env:     "SPEAKEASY_SETUP",
		Default: "false",
		Example: "false",
		Summary: "Erzwingt den Einrichtungsmodus, auch wenn sonst alle Pflichtwerte gesetzt wären.",
		Details: "Ohne diese Einstellung startet `speakeasyd` normalerweise genau dann im Einrichtungsmodus, wenn ein " +
			"Pflichtwert fehlt und keine Konfigurationsdatei gefunden wurde (weder `SPEAKEASY_CONFIG_FILE` noch " +
			"`/etc/speakeasy/speakeasy.env` noch `./speakeasy.env`) — der übliche Fall bei einer frischen Installation. " +
			"Zeigt `SPEAKEASY_CONFIG_FILE` auf eine Datei, die es noch nicht gibt, zählt das als „nicht gefunden“; der " +
			"Assistent schreibt die Datei dann genau dorthin. (Außerhalb des Einrichtungsmodus bleibt eine genannte, " +
			"fehlende Datei ein Fehler.) " +
			"`true` zwingt den Einrichtungsmodus unabhängig davon, zum Beispiel um die Einrichtung erneut zu durchlaufen. " +
			"Im Einrichtungsmodus lauscht der Server NUR auf `SPEAKEASY_SETUP_LISTEN` (Loopback-Pflicht) und liefert " +
			"ausschließlich die Einrichtungsschnittstelle und den Web-Client aus, keine der sonstigen Routen.",
		Since: "ADR 0011, Scheibe 2",
	},
	{
		Env:     "SPEAKEASY_SETUP_LISTEN",
		Default: DefaultSetupListen,
		Example: DefaultSetupListen,
		Summary: "Adresse, auf der der Einrichtungsmodus lauscht (muss Loopback sein).",
		Details: "Eine nicht-loopback Adresse lässt `speakeasyd` mit einem Fehler abbrechen (Exit-Code 2): Der " +
			"Einrichtungsassistent legt den ersten Besitzer mit Klartext-Passwort an und ist nur für den Zugriff " +
			"über eine SSH-Tunnel-Weiterleitung (`ssh -L 8080:127.0.0.1:8080 benutzer@server`) oder direkt auf dem " +
			"Server-Rechner gedacht, nie für das offene Netz.",
		Since: "ADR 0011, Scheibe 2",
	},
	{
		Env:     "SPEAKEASY_TLS",
		Default: "off",
		Example: "off",
		Summary: "Wie der Server zu `https` kommt: `off`, `proxy`, `self` oder `acme`.",
		Details: "`off`: kein TLS im Server, `SPEAKEASY_LISTEN` spricht `http` (Normalfall hinter einem Reverse-Proxy). " +
			"`proxy`: wirkt wie `off`, als bewusste Angabe. `self`: Der Server legt beim ersten Start eine eigene " +
			"Zertifizierungsstelle an (`<SPEAKEASY_DATA_DIR>/tls/ca.crt` und `ca.key`) und stellt sich damit Zertifikate " +
			"für den aufgerufenen Namen oder die IP aus; `SPEAKEASY_LISTEN` spricht dann `https`. Gedacht fürs Heimnetz " +
			"ohne Domain. Der Browser kennt die Stelle nicht: Warnung einmal bestätigen oder `ca.crt` importieren " +
			"(Fingerabdruck im Startprotokoll). `acme`: öffentliches Zertifikat für eine eigene Domain über das " +
			"ACME-Protokoll; verlangt eine gesetzte `SPEAKEASY_PUBLIC_BASE_URL` " +
			"mit `https://` und einem echten Hostnamen (keine IP-Adresse, kein `localhost`). Zertifikate liegen in " +
			"`<SPEAKEASY_DATA_DIR>/tls/acme/` (Rechte `0700`, von `autocert.DirCache` selbst angelegt) und werden " +
			"automatisch erneuert. Ausstellung läuft über TLS-ALPN-01 (Port aus `SPEAKEASY_LISTEN` muss von außen auf " +
			"443 erreichbar sein) oder, zusätzlich zu `SPEAKEASY_HTTP_LISTEN` gesetzt, über HTTP-01 (Port 80 muss " +
			"erreichbar sein). `SPEAKEASY_ACME_EMAIL` und `SPEAKEASY_ACME_DIRECTORY` sind optionale Zusatzeinstellungen " +
			"dafür (siehe dort).",
		Since: "ADR 0011, Scheibe 2 (`self`: Scheibe 3 Teil A; `acme`: Scheibe 3 Teil B)",
	},
	{
		Env:     "SPEAKEASY_HTTP_LISTEN",
		Default: "",
		Example: ":80",
		Summary: "Zusätzliche Adresse für eine reine `http`-Weiterleitung auf `https` (optional, nur mit aktivem TLS).",
		Details: "Leer (Standard): aus, kein zweiter Listener. Gesetzt und `SPEAKEASY_TLS` ungleich `off`/`proxy`: Ein " +
			"kleiner zusätzlicher Server lauscht auf dieser Adresse. Mit `SPEAKEASY_TLS=self` beantwortet er JEDE " +
			"Anfrage mit `308 Permanent Redirect` auf dieselbe Adresse unter `https` (Host aus der Anfrage, Port aus " +
			"`SPEAKEASY_LISTEN`, wenn dieser nicht `443` ist). Mit `SPEAKEASY_TLS=acme` übernimmt stattdessen " +
			"`autocert` diesen Listener: Anfragen unter `/.well-known/acme-challenge/` beantwortet es selbst (für die " +
			"HTTP-01-Challenge), jede andere Anfrage leitet es ebenso mit `308` auf `https` weiter. In beiden Fällen " +
			"antwortet `/healthz` dort direkt, ohne Weiterleitung, damit eine Überwachung ohne TLS-Vertrauen prüfen " +
			"kann, ob der Prozess läuft. Gedacht für Port 80, damit Besucher, die `http://` eintippen, nicht auf eine " +
			"Fehlerseite laufen, und (mit `acme`) damit die ACME-Stelle den Server über HTTP-01 erreichen kann. Mit " +
			"`SPEAKEASY_TLS=off` oder `proxy` wird diese Einstellung ignoriert (kein `https`, auf das umgeleitet " +
			"werden könnte) - setze sie dann im Reverse-Proxy. **Ohne `SPEAKEASY_HTTP_LISTEN` mit `SPEAKEASY_TLS=acme`** " +
			"funktioniert nur TLS-ALPN-01: Dann muss `SPEAKEASY_LISTEN` selbst von außen auf Port 443 erreichbar sein.",
		Since: "ADR 0011, Scheibe 3, Teil A (`acme`-Challenge: Teil B)",
	},
	{
		Env:     "SPEAKEASY_ACME_DIRECTORY",
		Default: "",
		Example: "<adresse-deiner-acme-test-stelle>",
		Summary: "Adresse der ACME-Stelle für `SPEAKEASY_TLS=acme` (optional; leer = Voreinstellung von `autocert`).",
		Details: "**Leer lassen im Normalbetrieb:** `autocert` verwendet dann seine eingebaute Voreinstellung (eine " +
			"öffentliche ACME-Stelle). Diese Einstellung ist für eine abweichende, selbst betriebene oder zum Testen " +
			"gedachte ACME-Stelle gedacht (zum Beispiel eine Testumgebung, die keine echten Zertifikate ausstellt). " +
			"Nur wirksam mit `SPEAKEASY_TLS=acme`.",
		Since: "ADR 0011, Scheibe 3, Teil B",
	},
	{
		Env:     "SPEAKEASY_ACME_EMAIL",
		Default: "",
		Example: "<deine-kontakt-adresse>",
		Summary: "Kontakt-E-Mail-Adresse für die ACME-Stelle (optional, nur mit `SPEAKEASY_TLS=acme`).",
		Details: "Manche ACME-Stellen benachrichtigen über diese Adresse, wenn mit einem ausgestellten Zertifikat " +
			"etwas nicht stimmt (zum Beispiel ein bald bevorstehender Ablauf, der nicht automatisch verlängert werden " +
			"konnte). Wird nur beim ERSTEN Registrieren des Kontos bei der Stelle verwendet; ist das Konto schon " +
			"registriert, hat eine spätere Änderung hier keine Wirkung mehr. Optional: ohne sie funktioniert ACME " +
			"genauso.",
		Since: "ADR 0011, Scheibe 3, Teil B",
	},
}

// DefaultSetupListen ist der Standard für SPEAKEASY_SETUP_LISTEN, wenn nichts gesetzt ist. Er steht hier (und nicht
// in config.go), weil er zugleich Standard und Beispiel des Feldes ist; die Ausnahme von der Adressregel gilt nur für
// diese Datei (tools/check-addresses/ausnahmen.txt): eine Sicherheitsgrenze (nur Loopback), keine Betreiberadresse.
const DefaultSetupListen = "127.0.0.1:8080"
