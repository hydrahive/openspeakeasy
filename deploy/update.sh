#!/usr/bin/env bash
# Aktualisiert eine mit deploy/install.sh installierte speakeasyd-Instanz auf den neuesten
# Stand aus dem GitHub-Release "nightly" (aus main gebaut, siehe .github/workflows/release-nightly.yml).
# Ein Befehl: lädt die Programmdatei, prüft die Prüfsumme, sichert, tauscht, startet neu, prüft
# /healthz. Schlägt der Start oder /healthz fehl, geht das Skript automatisch auf die alte Datei
# zurück und startet erneut.
#
#   Aktualisieren:  sudo deploy/update.sh
#   Probelauf:      deploy/update.sh -n          (lädt herunter, prüft die Summe, verändert nichts)
#   Feste Version:  sudo deploy/update.sh -v v0.3.1
#
# Einstellungen (Umgebungsvariablen, Standardwerte wie in deploy/install.sh):
#   REPO           GitHub-Repository (Standard: hydrahive/openspeakeasy)
#   DIENST         systemd-Diensteinheit (Standard: speakeasyd)
#   ZIEL           Pfad der Programmdatei (Standard: /usr/local/bin/speakeasyd)
#   SICHERUNG      Sicherungsskript, wird vor dem Tausch aufgerufen (Standard: daneben liegendes
#                  deploy/backup/speakeasy-backup.sh, braucht SPEAKEASY_DATA_DIR gesetzt)
#   SPEAKEASY_DATA_DIR  Datenverzeichnis für die Sicherung (Standard: /var/lib/speakeasy)
#   SICHERUNGSZIEL Ordner für die Sicherung vor dem Tausch (Standard: /var/backups/speakeasy, wie der
#                  Sicherungsdienst). Darf NICHT im Datenverzeichnis liegen, sonst wandern alte
#                  Sicherungen in jede neue (Sicherheitsreview 2026-12-10).
#   HERKUNFT_PRUEFEN  1 (Standard): Herkunftsnachweis mit `gh attestation verify` prüfen, bevor die
#                  geladene Datei überhaupt ausgeführt wird. 0 schaltet das ab (nicht empfohlen).
#   GESUNDHEIT     URL für die Health-Prüfung nach dem Neustart (Standard: http://127.0.0.1:8080/healthz)
#   WARTEN         Sekunden, die auf den Dienst und /healthz gewartet wird (Standard: 20)
set -euo pipefail

REPO=${REPO:-hydrahive/openspeakeasy}
DIENST=${DIENST:-speakeasyd}
ZIEL=${ZIEL:-/usr/local/bin/speakeasyd}
SPEAKEASY_DATA_DIR=${SPEAKEASY_DATA_DIR:-/var/lib/speakeasy}
hier=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
SICHERUNG=${SICHERUNG:-$hier/backup/speakeasy-backup.sh}
SICHERUNGSZIEL=${SICHERUNGSZIEL:-/var/backups/speakeasy}
HERKUNFT_PRUEFEN=${HERKUNFT_PRUEFEN:-1}
GESUNDHEIT=${GESUNDHEIT:-http://127.0.0.1:8080/healthz}
WARTEN=${WARTEN:-20}

version=nightly
probelauf=0

fehler() { echo "update.sh: Fehler: $*" >&2; exit 1; }

while [ $# -gt 0 ]; do
	case "$1" in
	-v)
		[ $# -ge 2 ] || fehler "-v braucht eine Version (z. B. -v v0.3.1)"
		version=$2
		shift 2
		;;
	-n)
		probelauf=1
		shift
		;;
	-h | --help)
		sed -n '2,20p' "$0"
		exit 0
		;;
	*)
		fehler "unbekannte Option: $1 (siehe -h)"
		;;
	esac
done

# run führt einen VERÄNDERNDEN Schritt aus (Sicherung, Tausch, Neustart). Im Probelauf wird er nur
# angezeigt. Download und Prüfsummenprüfung sind davon ausgenommen (siehe unten): Sie verändern
# nichts am installierten System (nur ein temporäres Verzeichnis) und laufen deshalb auch im
# Probelauf wirklich - so zeigt "-n" verlässlich, ob eine Version überhaupt ladbar und echt ist.
run() {
	if [ "$probelauf" = 1 ]; then
		echo "[probelauf] würde ausführen: $*"
	else
		"$@"
	fi
}

if [ "$probelauf" != 1 ] && [ "$(id -u)" != 0 ]; then
	fehler "bitte als root ausführen (sudo $0), außer im Probelauf (-n)"
fi
command -v systemctl >/dev/null || fehler "systemd fehlt; dieses Skript ist nur für Ubuntu/Debian mit systemd"
command -v curl >/dev/null || fehler "curl wird gebraucht"
command -v sha256sum >/dev/null || fehler "sha256sum wird gebraucht"

arbeitsordner=$(mktemp -d)
aufraeumen() { rm -rf "$arbeitsordner"; }
trap aufraeumen EXIT

echo "update.sh: lade $version von $REPO ..."
basis="https://github.com/$REPO/releases/download/$version"
curl -fsSL -o "$arbeitsordner/speakeasyd-linux-amd64" "$basis/speakeasyd-linux-amd64"
curl -fsSL -o "$arbeitsordner/SHA256SUMS" "$basis/SHA256SUMS"
if [ "$HERKUNFT_PRUEFEN" = 1 ]; then
	curl -fsSL -o "$arbeitsordner/nachweis.sigstore.json" "$basis/speakeasyd-linux-amd64.sigstore.json" \
		|| fehler "dieses Release hat keinen Herkunftsnachweis (speakeasyd-linux-amd64.sigstore.json); nichts wurde verändert"
fi
( cd "$arbeitsordner" && sha256sum -c --ignore-missing SHA256SUMS ) \
	|| fehler "Prüfsumme stimmt nicht, nichts wurde verändert"

# Herkunft (Sicherheitsreview 2026-12-10, Befund 1): Die Prüfsumme erkennt nur kaputte Übertragungen;
# wer das Release austauscht, tauscht SHA256SUMS mit. Darum VOR jeder Ausführung den signierten
# Herkunftsnachweis prüfen: gebaut vom Workflow release-nightly.yml dieses Repositorys aus main.
# Gilt auch im Probelauf.
if [ "$HERKUNFT_PRUEFEN" = 1 ]; then
	command -v gh >/dev/null || fehler "gh (GitHub CLI) wird für die Herkunftsprüfung gebraucht (oder HERKUNFT_PRUEFEN=0, nicht empfohlen)"
	gh attestation verify "$arbeitsordner/speakeasyd-linux-amd64" --bundle "$arbeitsordner/nachweis.sigstore.json" --repo "$REPO" \
		--signer-workflow "$REPO/.github/workflows/release-nightly.yml" --source-ref refs/heads/main >/dev/null \
		|| fehler "Herkunftsnachweis fehlt oder passt nicht, die Datei wird NICHT ausgeführt, nichts wurde verändert"
	echo "update.sh: Herkunft geprüft (release-nightly.yml aus main von $REPO)"
else
	echo "update.sh: Warnung: Herkunftsprüfung abgeschaltet (HERKUNFT_PRUEFEN=0)" >&2
fi
chmod 755 "$arbeitsordner" "$arbeitsordner/speakeasyd-linux-amd64"

# Die Versionsabfrage startet die neue Datei. Nicht als root: als nobody, wenn möglich.
probe() {
	if [ "$(id -u)" = 0 ] && command -v setpriv >/dev/null; then
		setpriv --reuid=nobody --regid=nogroup --clear-groups --no-new-privs "$arbeitsordner/speakeasyd-linux-amd64" -version
	else
		"$arbeitsordner/speakeasyd-linux-amd64" -version
	fi
}
probe >/dev/null 2>&1 \
	|| fehler "die geladene Programmdatei lässt sich nicht ausführen (falsche Architektur?)"
echo "update.sh: geladen und geprüft: $(probe 2>&1)"

echo "update.sh: sichere vorher den laufenden Stand ..."
if [ -x "$SICHERUNG" ]; then
	run env SPEAKEASY_DATA_DIR="$SPEAKEASY_DATA_DIR" "$SICHERUNG" sichern "$SICHERUNGSZIEL"
else
	echo "update.sh: Warnung: Sicherungsskript $SICHERUNG nicht gefunden oder nicht ausführbar, überspringe die Sicherung." >&2
fi

alter_commit=unbekannt
if [ -x "$ZIEL" ]; then
	alter_commit=$("$ZIEL" -version 2>&1 | sed -n 's/.*(\([^)]*\)).*/\1/p')
	[ -n "$alter_commit" ] || alter_commit=unbekannt
fi
sicherungsdatei="${ZIEL}.vor-${alter_commit}-$(date '+%Y%m%d-%H%M%S')"

if [ "$probelauf" = 1 ]; then
	echo "[probelauf] würde $ZIEL ersetzen (alte Datei bliebe als $sicherungsdatei erhalten)"
	echo "[probelauf] würde systemctl restart $DIENST ausführen"
	echo "[probelauf] würde $GESUNDHEIT abfragen (höchstens ${WARTEN}s)"
	echo "Probelauf beendet, nichts verändert."
	exit 0
fi

zurueck() {
	echo "update.sh: Fehler nach dem Tausch, gehe zurück auf die alte Datei ..." >&2
	if [ -f "$sicherungsdatei" ]; then
		cp -f "$sicherungsdatei" "$ZIEL"
		systemctl restart "$DIENST" || true
	fi
	exit 1
}

echo "update.sh: tausche $ZIEL (alte Datei bleibt als $sicherungsdatei erhalten) ..."
if [ -f "$ZIEL" ]; then
	cp -f "$ZIEL" "$sicherungsdatei"
fi
install -m 755 -o root -g root "$arbeitsordner/speakeasyd-linux-amd64" "$ZIEL.neu"
mv -f "$ZIEL.neu" "$ZIEL"

echo "update.sh: starte $DIENST neu ..."
systemctl restart "$DIENST" || zurueck

echo "update.sh: warte auf /healthz ($GESUNDHEIT) ..."
ok=0
i=0
while [ "$i" -lt "$WARTEN" ]; do
	if curl -fsS -m 2 "$GESUNDHEIT" >/dev/null 2>&1; then
		ok=1
		break
	fi
	i=$((i + 1))
	sleep 1
done
if [ "$ok" != 1 ]; then
	zurueck
fi

echo "update.sh: fertig. $("$ZIEL" -version 2>&1)"
