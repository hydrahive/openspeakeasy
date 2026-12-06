#!/usr/bin/env bash
# Einfaches Installationsskript für speakeasyd auf Ubuntu/Debian (als root).
#
#   Erstinstallation:   sudo deploy/install.sh [PFAD/ZU/speakeasyd]
#   Aktualisieren:      dasselbe noch einmal aufrufen (tauscht das Programm, startet den Dienst neu)
#   Probelauf:          DRY_RUN=1 deploy/install.sh   (zeigt nur, was passieren würde)
#
# Ohne Pfad nimmt das Skript bin/speakeasyd aus diesem Repository (vorher "make build").
# PostgreSQL kommt aus der Paketverwaltung; speakeasyd betreibt damit seine eigene, verwaltete Datenbank im
# Datenverzeichnis (nur Unix-Socket, kein Passwort). Der Systemdienst "postgresql" wird dafür nicht gebraucht.
# Die Einrichtung (Servername, TLS, Besitzer) macht danach der Einrichtungsassistent im Browser.
set -euo pipefail

DIENST=speakeasyd
BENUTZER=speakeasy
DATEN=/var/lib/speakeasy
ZIEL=/usr/local/bin/speakeasyd
EINHEIT=/etc/systemd/system/$DIENST.service
DRY_RUN=${DRY_RUN:-0}

hier=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
QUELLE=${1:-$hier/../bin/speakeasyd}

fehler() { echo "Fehler: $*" >&2; exit 1; }
run() {
	if [ "$DRY_RUN" = 1 ]; then echo "[probelauf] $*"; else "$@"; fi
}

# --- Vorprüfungen -------------------------------------------------------------------------------------------------
if [ "$DRY_RUN" != 1 ] && [ "$(id -u)" != 0 ]; then
	fehler "bitte als root ausführen (sudo $0)"
fi
command -v systemctl >/dev/null || fehler "systemd fehlt; dieses Skript ist nur für Ubuntu/Debian mit systemd"
[ -f "$QUELLE" ] || fehler "Programm nicht gefunden: $QUELLE (erst 'make build' oder den Pfad als Argument angeben)"
"$QUELLE" -version >/dev/null 2>&1 || fehler "$QUELLE lässt sich nicht ausführen (falsche Architektur?)"

if [ -f "$EINHEIT" ]; then MODUS=update; else MODUS=neu; fi
echo "speakeasyd: $( "$QUELLE" -version 2>&1 | head -n1 )  (Modus: $MODUS)"

# --- PostgreSQL-Programme (nur wenn noch keine da sind) -------------------------------------------------------------
if ! ls /usr/lib/postgresql/*/bin/pg_ctl >/dev/null 2>&1; then
	command -v apt-get >/dev/null || fehler "kein apt-get gefunden: PostgreSQL bitte selbst installieren"
	echo "PostgreSQL wird über apt installiert ..."
	run apt-get update -q
	run env DEBIAN_FRONTEND=noninteractive apt-get install -y -q postgresql
else
	echo "PostgreSQL-Programme vorhanden: $(ls -d /usr/lib/postgresql/*/bin | tail -n1)"
fi

# --- Systembenutzer und Datenverzeichnis ----------------------------------------------------------------------------
if ! id "$BENUTZER" >/dev/null 2>&1; then
	run useradd --system --home "$DATEN" --shell /usr/sbin/nologin "$BENUTZER"
fi
run install -d -m 750 -o "$BENUTZER" -g "$BENUTZER" "$DATEN"
run install -d -m 750 -o root -g "$BENUTZER" /etc/speakeasy

# --- Programm (atomar ersetzen, gehört root, der Dienst kann es nicht verändern) -------------------------------------
run install -m 755 -o root -g root "$QUELLE" "$ZIEL.neu"
run mv -f "$ZIEL.neu" "$ZIEL"

# --- systemd-Einheit (nur bei der Erstinstallation; eigene Änderungen bleiben bei Updates erhalten) -----------------
if [ "$MODUS" = neu ]; then
	einheit=$(cat <<EOF
# Angelegt von deploy/install.sh. Eigene Einstellungen: /etc/speakeasy/speakeasy.env (optional).
[Unit]
Description=OpenSpeakeasy Server
After=network-online.target
Wants=network-online.target

[Service]
User=$BENUTZER
Group=$BENUTZER
# Hierhin schreibt der Einrichtungsassistent die Konfiguration; jeder spätere Start liest sie.
Environment=SPEAKEASY_CONFIG_FILE=$DATEN/speakeasy.env
EnvironmentFile=-/etc/speakeasy/speakeasy.env
ExecStart=$ZIEL
Restart=on-failure
RestartSec=3
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=$DATEN
# Erlaubt die Standardports für http/https (SPEAKEASY_TLS=self/acme) ohne root-Rechte.
AmbientCapabilities=CAP_NET_BIND_SERVICE

[Install]
WantedBy=multi-user.target
EOF
)
	if [ "$DRY_RUN" = 1 ]; then
		echo "[probelauf] schreibe $EINHEIT:"; echo "$einheit" | sed 's/^/    /'
	else
		printf '%s\n' "$einheit" > "$EINHEIT"
	fi
	run systemctl daemon-reload
	run systemctl enable "$DIENST"
fi

seit=$(date '+%Y-%m-%d %H:%M:%S')
run systemctl restart "$DIENST"
if [ "$DRY_RUN" = 1 ]; then echo "Probelauf beendet, nichts verändert."; exit 0; fi

# --- Ergebnis --------------------------------------------------------------------------------------------------------
# Der Server nennt Adresse und Einrichtungscode selbst im Protokoll (keine feste Adresse in diesem Skript).
for i in $(seq 1 20); do
	log=$(journalctl -u "$DIENST" --since "$seit" --no-pager -o cat 2>/dev/null || true)
	if grep -q "Öffne im Browser" <<<"$log"; then
		echo
		grep -A3 "noch nicht eingerichtet" <<<"$log" | tail -n4
		echo
		echo "Danach beendet sich der Assistent und der Dienst läuft im Normalbetrieb weiter."
		exit 0
	fi
	if [ "$i" -ge 5 ] && systemctl is-active -q "$DIENST"; then
		echo "Dienst läuft (bereits eingerichtet)."
		echo "Protokoll:  journalctl -u $DIENST -f"
		exit 0
	fi
	sleep 1
done
systemctl --no-pager status "$DIENST" | head -n 15 || true
fehler "Dienst meldet sich nicht wie erwartet. Protokoll: journalctl -u $DIENST -n 50"
