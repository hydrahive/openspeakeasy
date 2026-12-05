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
		Env:      "SHIPIT_SERVER_NAME",
		Required: true,
		Example:  "chat.example.org",
		Summary:  "Logische Identität dieses Servers.",
		Details: "Steckt in jeder Kennung (`@anna:chat.example.org`). Wird beim ersten Start in `identity.json` im " +
			"Datenverzeichnis festgeschrieben und danach nur noch verglichen: Eine spätere Änderung verhindert den Start. " +
			"Erlaubt: kleingeschriebener Hostname mit mindestens zwei Teilen, optional mit Port. Keine IP-Adresse, kein Schema, kein Pfad. " +
			"Der Name muss nicht mit der erreichbaren Adresse übereinstimmen (siehe `SHIPIT_PUBLIC_BASE_URL`).",
		Since: "M1",
	},
	{
		Env:      "SHIPIT_PUBLIC_BASE_URL",
		Required: true,
		Example:  "https://chat.example.org",
		Summary:  "Adresse, unter der Clients diesen Server erreichen.",
		Details: "Nur Schema, Host und optional Port, ohne Pfad. Daraus entstehen Einladungslinks und die erlaubten Herkünfte " +
			"für Browser-Anfragen. Muss `https` sein, außer `SHIPIT_ALLOW_INSECURE_HTTP=true` ist gesetzt. " +
			"Darf sich ändern (anders als der Servername), z. B. beim Umzug auf eine andere Domain.",
		Since: "M1",
	},
	{
		Env:      "SHIPIT_DATA_DIR",
		Required: true,
		Example:  "/var/lib/shipit-connect",
		Summary:  "Verzeichnis für alle Daten des Servers (Identität, später Anhänge).",
		Details: "Wird beim ersten Start angelegt (Rechte 0700). Gehört in die Datensicherung. " +
			"Ein Pflichtwert, damit niemals unbemerkt in ein flüchtiges Verzeichnis geschrieben wird.",
		Since: "M1",
	},
	{
		Env:     "SHIPIT_LISTEN",
		Default: ":8080",
		Example: ":8080",
		Summary: "Lokale Adresse und Port, auf dem der Server lauscht.",
		Details: "Üblicherweise lauscht der Server nur hinter einem Reverse-Proxy (z. B. Caddy), der TLS übernimmt. " +
			"Nur ein Port (`:8080`) bedeutet: alle Schnittstellen. Eine Schnittstelle einzuschränken ist Sache des Betreibers in dieser Einstellung, " +
			"nicht des Codes.",
		Since: "M1",
	},
	{
		Env:     "SHIPIT_ALLOW_INSECURE_HTTP",
		Default: "false",
		Example: "false",
		Summary: "Erlaubt eine `http://`-Adresse als öffentliche Adresse (nur für lokale Entwicklung).",
		Details: "Im Betrieb nie auf `true` setzen: Browser verweigern dann Mikrofon- und Bildschirmfreigabe, " +
			"und Anmeldedaten laufen unverschlüsselt.",
		Since: "M1",
	},
	{
		Env:     "SHIPIT_LOG_LEVEL",
		Default: "info",
		Example: "info",
		Summary: "Ausführlichkeit der Protokolle: `debug`, `info`, `warn` oder `error`.",
		Details: "Protokolle enthalten nie Passwörter, Token oder Nachrichteninhalte.",
		Since:   "M1",
	},
}
