#!/bin/sh
# Installiert OpenSpeakeasy aus diesem entpackten Archiv (ADR 0011, Scheibe 4, Teil A).
#
#   ./install.sh [--prefix DIR] [--data DIR] [--user NAME] [--pg-from-system]
#                [--no-systemd] [--root DIR]
#
#   --prefix DIR       wohin die Programmdateien kommen (Standard /opt/openspeakeasy)
#   --data DIR          Datenverzeichnis des Servers (Standard /var/lib/speakeasy)
#   --user NAME          Systembenutzer, unter dem der Dienst läuft (Standard speakeasy)
#   --pg-from-system      die mitgebrachte pgsql/ im Archiv NICHT verwenden, sondern SPEAKEASY_PGBIN
#                         auf eine vorhandene, über die Paketverwaltung installierte PostgreSQL-Version
#                         setzen (Rückfall, ADR 0011 Antwort B) - siehe Abschnitt weiter unten
#   --no-systemd          systemctl/useradd NICHT aufrufen (für Tests ohne root); --root wird dann Pflicht
#   --root DIR            alle Zielpfade unter DIR ansiedeln (chroot-ähnliches Präfix, nur mit --no-systemd
#                         sinnvoll): aus /opt/openspeakeasy wird DIR/opt/openspeakeasy usw.
#
# Zweiter Lauf = Update: Die Programmdateien werden ersetzt, der Dienst neu gestartet, das
# Datenverzeichnis bleibt unberührt (idempotent).
set -eu

fehler() { echo "install.sh: $*" >&2; exit 2; }
hinweis() { echo "install.sh: $*" >&2; }

SKRIPT_DIR=$(cd "$(dirname "$0")" && pwd)

PREFIX=/opt/openspeakeasy
DATA=/var/lib/speakeasy
NUTZER=speakeasy
PG_FROM_SYSTEM=0
NO_SYSTEMD=0
ROOTDIR=""

while [ $# -gt 0 ]; do
  case "$1" in
  --prefix) PREFIX=$2; shift 2 ;;
  --data) DATA=$2; shift 2 ;;
  --user) NUTZER=$2; shift 2 ;;
  --pg-from-system) PG_FROM_SYSTEM=1; shift ;;
  --no-systemd) NO_SYSTEMD=1; shift ;;
  --root) ROOTDIR=$2; shift 2 ;;
  -h | --help)
    sed -n '2,20p' "$0" | sed 's/^# \{0,1\}//'
    exit 0
    ;;
  *) fehler "unbekannte Option: $1 (siehe --help)" ;;
  esac
done

if [ "$NO_SYSTEMD" = "1" ] && [ -z "$ROOTDIR" ]; then
  fehler "--no-systemd braucht --root DIR (sonst würden echte Systempfade wie /opt verwendet)"
fi

# Pfade unter --root ansiedeln (nur für Tests gedacht: ein chroot-ähnliches Präfix ohne root-Rechte).
ZPREFIX=$PREFIX
ZDATA=$DATA
ZETC=/etc/speakeasy
ZSYSTEMD=/etc/systemd/system
if [ -n "$ROOTDIR" ]; then
  ZPREFIX="$ROOTDIR$PREFIX"
  ZDATA="$ROOTDIR$DATA"
  ZETC="$ROOTDIR/etc/speakeasy"
  ZSYSTEMD="$ROOTDIR/etc/systemd/system"
fi

if [ "$NO_SYSTEMD" != "1" ]; then
  [ "$(id -u)" -eq 0 ] || fehler "als root ausführen (sudo ./install.sh), oder --no-systemd --root DIR für einen Testlauf ohne root"
fi

# ---- Systembenutzer ----
if [ "$NO_SYSTEMD" != "1" ]; then
  if id "$NUTZER" >/dev/null 2>&1; then
    hinweis "Systembenutzer $NUTZER ist schon vorhanden"
  else
    useradd --system --home "$DATA" --create-home --shell /usr/sbin/nologin "$NUTZER"
    hinweis "Systembenutzer $NUTZER angelegt"
  fi
else
  hinweis "--no-systemd: Systembenutzer wird nicht angelegt (useradd übersprungen)"
fi

# ---- Rückfall Paketverwaltung (ADR 0011, Antwort B) ----
# Nicht automatisch: Das Skript installiert selbst keine Pakete (kein unbemerkter Eingriff ins System).
# Es prüft nur, was vorhanden ist, und erklärt, was der Betreiber selbst ausführen muss.
PGBIN_SETTING=""
if [ "$PG_FROM_SYSTEM" = "1" ]; then
  SYSTEM_PG=$(ls -d /usr/lib/postgresql/*/bin 2>/dev/null | LC_ALL=C sort -V | tail -1 || true)
  [ -n "$SYSTEM_PG" ] && [ -x "$SYSTEM_PG/pg_ctl" ] || fehler "--pg-from-system: keine PostgreSQL-Installation unter /usr/lib/postgresql/*/bin gefunden. Installiere sie zuerst über die Paketverwaltung der Verteilung (z. B. apt install postgresql, dnf install postgresql-server) und starte install.sh erneut."
  PGBIN_SETTING=$SYSTEM_PG
  hinweis "--pg-from-system: verwende $PGBIN_SETTING (pgsql/ aus dem Archiv wird NICHT installiert)"
else
  if ! "$SKRIPT_DIR/pgsql/bin/postgres" --version >/dev/null 2>&1; then
    hinweis "WARNUNG: $SKRIPT_DIR/pgsql/bin/postgres lässt sich nicht ausführen (fehlende Bibliothek? falsche"
    hinweis "  Architektur?). Das mitgebrachte PostgreSQL im Archiv funktioniert auf diesem System nicht."
    hinweis "  Abhilfe: PostgreSQL über die Paketverwaltung installieren (z. B. apt install postgresql, dnf"
    hinweis "  install postgresql-server) und install.sh erneut mit --pg-from-system aufrufen."
    fehler "mitgebrachtes PostgreSQL nicht lauffähig (siehe Hinweise oben); Installation abgebrochen, nichts wurde verändert"
  fi
fi

# ---- Hauptversion der mitgebrachten/gewählten PostgreSQL gegen eine evtl. schon vorhandene Datenbank
# prüfen: pgmanaged prüft das beim Start ohnehin (PG_VERSION im Datenordner), hier geht es nur darum,
# nichts kaputtzumachen, wenn ein Update die Version wechselt, ohne dass der Betreiber es merkt. ----
pruefe_pg_version() {
  pgbin_pfad=$1
  vorhandene_version_datei="$ZDATA/pg/data/PG_VERSION"
  [ -f "$vorhandene_version_datei" ] || return 0
  alte_major=$(cat "$vorhandene_version_datei")
  neue_major=$("$pgbin_pfad/postgres" --version 2>/dev/null | sed -nE 's/.* ([0-9]+)(\.[0-9]+)*.*/\1/p')
  if [ -n "$neue_major" ] && [ "$alte_major" != "$neue_major" ]; then
    fehler "Die vorhandene Datenbank in $ZDATA/pg/data wurde mit PostgreSQL $alte_major angelegt, dieses Archiv bringt Version $neue_major mit. Ein Hauptversionswechsel ist kein automatischer Vorgang (siehe Handbuch: Sicherung, neue Version, Wiederherstellung). Installation abgebrochen, Datenverzeichnis unverändert."
  fi
}
if [ "$PG_FROM_SYSTEM" = "1" ]; then
  pruefe_pg_version "$PGBIN_SETTING"
else
  pruefe_pg_version "$SKRIPT_DIR/pgsql/bin"
fi

# ---- Dateien nach prefix kopieren (idempotent: ein zweiter Lauf ersetzt sie einfach) ----
mkdir -p "$ZPREFIX"
cp "$SKRIPT_DIR/speakeasyd" "$ZPREFIX/speakeasyd.neu"
chmod 755 "$ZPREFIX/speakeasyd.neu"
mv "$ZPREFIX/speakeasyd.neu" "$ZPREFIX/speakeasyd"
if [ "$PG_FROM_SYSTEM" != "1" ]; then
  rm -rf "$ZPREFIX/pgsql.alt"
  if [ -d "$ZPREFIX/pgsql" ]; then mv "$ZPREFIX/pgsql" "$ZPREFIX/pgsql.alt"; fi
  cp -a "$SKRIPT_DIR/pgsql" "$ZPREFIX/pgsql"
  rm -rf "$ZPREFIX/pgsql.alt"
fi
cp "$SKRIPT_DIR/speakeasy-backup.sh" "$ZPREFIX/speakeasy-backup.sh"
chmod 755 "$ZPREFIX/speakeasy-backup.sh"
for f in LICENSE THIRD_PARTY.md LIESMICH.txt; do
  [ -f "$SKRIPT_DIR/$f" ] && cp "$SKRIPT_DIR/$f" "$ZPREFIX/$f"
done
if [ -d "$SKRIPT_DIR/LICENSES" ]; then
  rm -rf "$ZPREFIX/LICENSES"
  cp -a "$SKRIPT_DIR/LICENSES" "$ZPREFIX/LICENSES"
fi
hinweis "Programmdateien nach $PREFIX kopiert"

# ---- Datenverzeichnis ----
if [ ! -d "$ZDATA" ]; then
  mkdir -p "$ZDATA"
  hinweis "Datenverzeichnis $DATA angelegt"
else
  hinweis "Datenverzeichnis $DATA ist schon vorhanden (Daten bleiben unverändert)"
fi
chmod 700 "$ZDATA"
if [ "$NO_SYSTEMD" != "1" ]; then
  chown -R "$NUTZER:$NUTZER" "$ZDATA" "$ZPREFIX"
fi

# ---- SPEAKEASY_PGBIN festschreiben, wenn der Rückfall gewählt wurde (--pg-from-system) ----
mkdir -p "$ZETC"
if [ "$PG_FROM_SYSTEM" = "1" ]; then
  if [ -f "$ZETC/speakeasy.env" ] && grep -q '^SPEAKEASY_PGBIN=' "$ZETC/speakeasy.env" 2>/dev/null; then
    hinweis "$ZETC/speakeasy.env enthält schon SPEAKEASY_PGBIN (nicht verändert)"
  else
    { [ -f "$ZETC/speakeasy.env" ] && cat "$ZETC/speakeasy.env"; echo "SPEAKEASY_PGBIN=$PGBIN_SETTING"; } > "$ZETC/speakeasy.env.neu"
    mv "$ZETC/speakeasy.env.neu" "$ZETC/speakeasy.env"
    hinweis "SPEAKEASY_PGBIN=$PGBIN_SETTING in $ZETC/speakeasy.env eingetragen"
  fi
fi
chmod 700 "$ZETC" 2>/dev/null || true

# ---- systemd-Einheiten mit den tatsächlichen Pfaden schreiben ----
if [ -n "$ROOTDIR" ] || [ "$NO_SYSTEMD" = "1" ]; then
  mkdir -p "$ZSYSTEMD"
fi
schreibe_unit() {
  quelle=$1; ziel=$2
  sed \
    -e "s#/usr/local/bin/speakeasyd#$PREFIX/speakeasyd#g" \
    -e "s#/usr/local/bin/speakeasy-backup.sh#$PREFIX/speakeasy-backup.sh#g" \
    -e "s#/var/lib/speakeasy#$DATA#g" \
    -e "s#User=speakeasy#User=$NUTZER#" \
    -e "s#Group=speakeasy#Group=$NUTZER#" \
    "$quelle" > "$ZSYSTEMD/$ziel"
}
schreibe_unit "$SKRIPT_DIR/speakeasyd.service" speakeasyd.service
schreibe_unit "$SKRIPT_DIR/speakeasy-backup.service" speakeasy-backup.service
schreibe_unit "$SKRIPT_DIR/speakeasy-backup.timer" speakeasy-backup.timer
# SPEAKEASY_CONFIG_FILE zeigt im Archiv auf das Datenverzeichnis (wie in der Vorlage), aber mit dem
# tatsächlich gewählten --data-Pfad statt des Vorlagen-Standards.
sed -i "s#SPEAKEASY_CONFIG_FILE=/var/lib/speakeasy/speakeasy.env#SPEAKEASY_CONFIG_FILE=$DATA/speakeasy.env#" "$ZSYSTEMD/speakeasyd.service"
hinweis "systemd-Einheiten nach $ZSYSTEMD geschrieben (ExecStart=$PREFIX/speakeasyd)"

if [ "$NO_SYSTEMD" != "1" ]; then
  systemctl daemon-reload
  systemctl enable --now speakeasyd
  hinweis "Dienst speakeasyd eingerichtet und gestartet"
  echo "install.sh: fertig." >&2
  echo "install.sh: Ohne vorhandene Konfiguration startet speakeasyd jetzt im Einrichtungsmodus." >&2
  echo "install.sh: Einrichtungscode und Adresse anzeigen:  journalctl -u speakeasyd -f" >&2
  echo "install.sh: Auf einem entfernten Server zuerst einen SSH-Tunnel öffnen (der genaue Befehl" >&2
  echo "install.sh: steht zusammen mit dem Code im Protokoll)." >&2
else
  hinweis "--no-systemd: systemctl wird nicht aufgerufen (daemon-reload/enable/start übersprungen)"
  echo "install.sh: fertig (Testlauf ohne systemd)." >&2
fi
