#!/bin/sh
# Installiert OpenSpeakeasy aus diesem entpackten Archiv (ADR 0011, Scheibe 4, Teil A).
#
#   ./install.sh [--prefix DIR] [--data DIR] [--user NAME] [--pg-from-system]
#                [--no-systemd] [--root DIR]
#
#   --prefix DIR       wohin die Programmdateien kommen (Standard /opt/openspeakeasy). Gehört root:root;
#                      der Dienstbenutzer darf sein eigenes Programm NICHT austauschen können.
#   --data DIR          Datenverzeichnis des Servers (Standard /var/lib/speakeasy). Gehört dem Dienstbenutzer.
#   --user NAME          Systembenutzer, unter dem der Dienst läuft (Standard speakeasy)
#   --pg-from-system      die mitgebrachte pgsql/ im Archiv NICHT verwenden, sondern SPEAKEASY_PGBIN
#                         auf eine vorhandene, über die Paketverwaltung installierte PostgreSQL-Version
#                         setzen (Rückfall, ADR 0011 Antwort B) - siehe Abschnitt weiter unten
#   --no-systemd          systemctl/useradd NICHT aufrufen (für Tests ohne root); --root wird dann Pflicht
#   --root DIR            alle Zielpfade unter DIR ansiedeln (chroot-ähnliches Präfix, nur mit --no-systemd
#                         sinnvoll): aus /opt/openspeakeasy wird DIR/opt/openspeakeasy usw.
#
# Zweiter Lauf = Update: Die Programmdateien werden ersetzt, der laufende Dienst neu gestartet (ein
# gestoppter bleibt gestoppt), das Datenverzeichnis bleibt unberührt (idempotent).
#
# SPEAKEASY_PGBIN wird FEST als Environment= in beide geschriebenen Einheiten (speakeasyd.service und
# speakeasy-backup.service) eingetragen - eindeutig, unabhängig von pgmanaged.FindBin, und für das
# Sicherungsskript sichtbar (das dieselbe Variable liest). Es gibt KEIN /etc/speakeasy mehr: Die
# Konfiguration des Einrichtungsassistenten liegt in <data>/speakeasy.env (siehe speakeasyd.service).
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
# Sicherungsziel: bewusst nicht konfigurierbar über ein eigenes Flag (wie die Vorlage es vorsieht),
# damit die Einheit speakeasy-backup.service ohne weitere Parameter zusammenpasst.
BACKUPDIR=/var/backups/speakeasy

while [ $# -gt 0 ]; do
  case "$1" in
  --prefix) PREFIX=$2; shift 2 ;;
  --data) DATA=$2; shift 2 ;;
  --user) NUTZER=$2; shift 2 ;;
  --pg-from-system) PG_FROM_SYSTEM=1; shift ;;
  --no-systemd) NO_SYSTEMD=1; shift ;;
  --root) ROOTDIR=$2; shift 2 ;;
  -h | --help)
    sed -n '2,24p' "$0" | sed 's/^# \{0,1\}//'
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
ZBACKUP=$BACKUPDIR
ZSYSTEMD=/etc/systemd/system
if [ -n "$ROOTDIR" ]; then
  ZPREFIX="$ROOTDIR$PREFIX"
  ZDATA="$ROOTDIR$DATA"
  ZBACKUP="$ROOTDIR$BACKUPDIR"
  ZSYSTEMD="$ROOTDIR/etc/systemd/system"
fi

if [ "$NO_SYSTEMD" != "1" ]; then
  [ "$(id -u)" -eq 0 ] || fehler "als root ausführen (sudo ./install.sh), oder --no-systemd --root DIR für einen Testlauf ohne root"
fi

AKTUALISIERUNG=0
if [ -x "$ZPREFIX/speakeasyd" ]; then
  AKTUALISIERUNG=1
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
  # Fest (nicht über FindBin ermittelt): die Einheiten tragen Environment=SPEAKEASY_PGBIN=<prefix>/pgsql/bin,
  # eindeutig und unabhängig davon, ob pgmanaged.FindBin den Pfad auch ohne diese Einstellung fände.
  PGBIN_SETTING="$PREFIX/pgsql/bin"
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

# ---- Dateien nach prefix kopieren (idempotent: ein zweiter Lauf ersetzt sie einfach). Der Programmordner
# gehört root:root (0755/0644) - der Dienstbenutzer darf sein eigenes Programm nicht austauschen können. ----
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
  if [ -f "$SKRIPT_DIR/$f" ]; then
    cp "$SKRIPT_DIR/$f" "$ZPREFIX/$f"
    chmod 644 "$ZPREFIX/$f"
  fi
done
if [ -d "$SKRIPT_DIR/LICENSES" ]; then
  rm -rf "$ZPREFIX/LICENSES"
  cp -a "$SKRIPT_DIR/LICENSES" "$ZPREFIX/LICENSES"
  find "$ZPREFIX/LICENSES" -type f -exec chmod 644 {} +
fi
if [ "$NO_SYSTEMD" != "1" ]; then
  # Programmordner gehört root:root (Standard von useradd/mkdir als root); explizit zurücksetzen, falls er
  # aus einer älteren Installation noch dem Dienstbenutzer gehörte.
  chown -R root:root "$ZPREFIX"
fi
hinweis "Programmdateien nach $PREFIX kopiert (gehört root, nicht dem Dienstbenutzer)"

# ---- Datenverzeichnis: gehört dem Dienstbenutzer ----
if [ ! -d "$ZDATA" ]; then
  mkdir -p "$ZDATA"
  hinweis "Datenverzeichnis $DATA angelegt"
else
  hinweis "Datenverzeichnis $DATA ist schon vorhanden (Daten bleiben unverändert)"
fi
chmod 700 "$ZDATA"
if [ "$NO_SYSTEMD" != "1" ]; then
  chown -R "$NUTZER:$NUTZER" "$ZDATA"
fi

# ---- Sicherungsziel: gehört ebenfalls dem Dienstbenutzer (derselbe Benutzer führt den Sicherungs-Dienst aus) ----
if [ ! -d "$ZBACKUP" ]; then
  mkdir -p "$ZBACKUP"
  hinweis "Sicherungsziel $BACKUPDIR angelegt"
fi
chmod 700 "$ZBACKUP"
if [ "$NO_SYSTEMD" != "1" ]; then
  chown -R "$NUTZER:$NUTZER" "$ZBACKUP"
fi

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
    -e "s#/var/backups/speakeasy#$BACKUPDIR#g" \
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

# Befund 1: SPEAKEASY_PGBIN FEST in BEIDE Einheiten eintragen (eindeutig, unabhängig von FindBin, und
# für das Sicherungsskript sichtbar - es liest dieselbe Variable, siehe deploy/backup/speakeasy-backup.sh).
# Eingefügt direkt nach der [Service]-Zeile, vor den übrigen Environment=-Einträgen der Vorlage.
sed -i "/^\[Service\]/a Environment=SPEAKEASY_PGBIN=$PGBIN_SETTING" "$ZSYSTEMD/speakeasyd.service"
sed -i "/^\[Service\]/a Environment=SPEAKEASY_PGBIN=$PGBIN_SETTING" "$ZSYSTEMD/speakeasy-backup.service"

# Befund 2: die Vorlage speakeasy-backup.service.example geht noch von einer Konfiguration unter
# /etc/speakeasy/speakeasy.env aus (EnvironmentFile=..., ohne führendes "-", also PFLICHT) und startet
# nach postgresql.service. Mit dem Einrichtungsassistenten liegt die Konfiguration aber unter
# <data>/speakeasy.env (siehe speakeasyd.service oben), und es gibt gar kein postgresql.service mehr
# (verwaltete Datenbank). install.sh schreibt darum eine eigene, zu dieser Installation passende Fassung:
#   - EnvironmentFile=-<data>/speakeasy.env  (optional: Assistent)
#   - EnvironmentFile=-/etc/speakeasy/speakeasy.env  (optional: wer von Hand dort konfiguriert)
#   - Environment=SPEAKEASY_DATA_DIR=<data>  (das Sicherungsskript braucht es zwingend)
#   - After=speakeasyd.service  (statt postgresql.service: die verwaltete Datenbank lebt im Prozess
#     von speakeasyd; eine Sicherung kurz nach dessen Start liest ihren zuletzt benutzten Socket-Pfad)
#   - ReadOnlyPaths=<data>  (die Vorlage hat das schon als "ReadOnlyPaths=/var/lib/speakeasy"; die
#     generische Ersetzung oben in schreibe_unit() macht daraus bereits "ReadOnlyPaths=$DATA" - hier
#     nichts weiter nötig, nur die EnvironmentFile/After/DATA_DIR-Ergänzungen oben)
sed -i \
  -e "s#^EnvironmentFile=/etc/speakeasy/speakeasy.env#EnvironmentFile=-$DATA/speakeasy.env\nEnvironmentFile=-/etc/speakeasy/speakeasy.env#" \
  -e "/^\[Service\]/a Environment=SPEAKEASY_DATA_DIR=$DATA" \
  -e "s#^After=postgresql.service#After=speakeasyd.service#" \
  "$ZSYSTEMD/speakeasy-backup.service"

hinweis "systemd-Einheiten nach $ZSYSTEMD geschrieben (ExecStart=$PREFIX/speakeasyd, SPEAKEASY_PGBIN=$PGBIN_SETTING)"

if [ "$NO_SYSTEMD" != "1" ]; then
  systemctl daemon-reload
  if [ "$AKTUALISIERUNG" = "1" ] && systemctl is-active --quiet speakeasyd; then
    # Befund 4: ein zweiter Lauf tauscht das Programm aus; "enable --now" startet einen bereits
    # laufenden Dienst NICHT neu (systemd sieht ihn als schon aktiv an) - ohne restart liefe die alte
    # Programmdatei im Speicher weiter, bis der Dienst aus anderem Grund neu startet.
    systemctl restart speakeasyd
    hinweis "Dienst speakeasyd aktualisiert (Neustart mit der neuen Programmdatei)"
  else
    systemctl enable --now speakeasyd
    hinweis "Dienst speakeasyd installiert und gestartet"
  fi
  # Tägliche Sicherung: Die Vorlage (speakeasy-backup.timer.example) beschreibt das Aktivieren als
  # vorgesehenen, aber von Hand auszuführenden Schritt ("Aktivieren: systemctl enable --now ..."). Das
  # Archiv übernimmt diesen Schritt automatisch, damit ein frisch installierter Server von Anfang an
  # gesichert wird, ohne dass der Betreiber einen zusätzlichen Befehl braucht.
  systemctl enable --now speakeasy-backup.timer
  hinweis "Tägliche Sicherung (speakeasy-backup.timer) aktiviert"
  echo "install.sh: fertig." >&2
  if [ "$AKTUALISIERUNG" != "1" ]; then
    echo "install.sh: Ohne vorhandene Konfiguration startet speakeasyd jetzt im Einrichtungsmodus." >&2
    echo "install.sh: Einrichtungscode und Adresse anzeigen:  journalctl -u speakeasyd -f" >&2
    echo "install.sh: Auf einem entfernten Server zuerst einen SSH-Tunnel öffnen (der genaue Befehl" >&2
    echo "install.sh: steht zusammen mit dem Code im Protokoll)." >&2
  fi
else
  hinweis "--no-systemd: systemctl wird nicht aufgerufen (daemon-reload/enable/restart/start übersprungen)"
  if [ "$AKTUALISIERUNG" = "1" ]; then
    echo "install.sh: fertig (Testlauf ohne systemd, Aktualisierung)." >&2
  else
    echo "install.sh: fertig (Testlauf ohne systemd, Neuinstallation)." >&2
  fi
fi
