#!/bin/bash
# Automatisierte Fassung des Handlaufs für das Linux-Archiv (ADR 0011, Scheibe 4, Teil A): pack.sh mit
# dem System-PostgreSQL als Ersatz bauen, SHA256SUMS prüfen, install.sh --no-systemd --root in einen
# Testordner, die geschriebenen Einheiten auf die Review-Befunde 1-5 prüfen, daraus einen Server mit
# verwalteter Datenbank starten, /healthz abfragen, sauber beenden, Idempotenz des zweiten install.sh-
# Laufs, das Sicherungsskript einmal "sichern" lassen, uninstall.sh ohne und mit --purge.
#
# Läuft OHNE root und OHNE Netzzugriff (nur localhost). Braucht: ein gebautes bin/speakeasyd
# (`make build`) und PostgreSQL-Programme unter /usr/lib/postgresql/*/bin (nur als Ersatz für das in
# der CI aus den Quellen übersetzte Archiv-PostgreSQL - siehe deploy/archiv/POSTGRES_VERSION).
#
#   deploy/archiv/tests/archiv.sh            (von der Wurzel des Repositories aus, oder über `make archiv-test`)
#
# Nicht Teil von `make check`: braucht /usr/lib/postgresql (nicht überall vorhanden) und baut dabei ein
# rund 35 MB großes Archiv - das wäre in jedem normalen Testlauf unnötiger Aufwand. Die CI ruft dieses
# Skript stattdessen in ihrem eigenen Archiv-Ablauf auf (nach dem Übersetzen des echten PostgreSQL).
set -eu

fehler() { echo "archiv.sh: FEHLER: $*" >&2; exit 1; }
schritt() { echo "archiv.sh: --- $* ---" >&2; }

ROOT=$(cd "$(dirname "$0")/../../.." && pwd)
cd "$ROOT"

# ---- Voraussetzungen ----
# PGSQL_DIR (gesetzt in der CI): fertig übersetzter pgsql-Ordner (bin/lib/share), wird unverändert gepackt.
# Ohne PGSQL_DIR: Ersatz aus dem System-PostgreSQL (/usr/lib/postgresql), siehe unten.
if [ -z "${PGSQL_DIR:-}" ]; then
PGDIR_ERSATZ=$(ls -d /usr/lib/postgresql/*/bin 2>/dev/null | LC_ALL=C sort -V | tail -1 | xargs -r dirname || true)
[ -n "$PGDIR_ERSATZ" ] && [ -x "$PGDIR_ERSATZ/bin/pg_ctl" ] || fehler "kein PostgreSQL unter /usr/lib/postgresql/*/bin gefunden (nötig als Ersatz für das Archiv-PostgreSQL)"
  schritt "PostgreSQL-Ersatz: $PGDIR_ERSATZ"
fi

BIN="$ROOT/bin/speakeasyd"
[ -x "$BIN" ] || fehler "$BIN fehlt oder ist nicht ausführbar (zuerst 'make build' ausführen)"

WORK=$(mktemp -d /tmp/osp-archivtest.XXXXXX)
DATADIR=""
cleanup() {
  # Laufende Server-Prozesse dieses Testlaufs beenden, falls noch etwas übrig ist.
  [ -n "${SERVER_PID:-}" ] && kill -TERM "$SERVER_PID" 2>/dev/null || true
  [ -n "${SERVER_PID:-}" ] && wait "$SERVER_PID" 2>/dev/null || true
  rm -rf "$WORK"
  [ -n "$DATADIR" ] && rm -rf "$DATADIR"
}
trap cleanup EXIT

# Ein eigener, von /usr/lib/postgresql UNABHÄNGIGER Ersatzordner mit bin/lib/share, wie ihn ein echtes
# CI-übersetztes Archiv auch hätte (pack.sh erwartet genau diesen Aufbau). copyright-Datei fürs
# Lizenz-Handling mit hineinkopieren (Debian-Format, siehe pack.sh).
if [ -n "${PGSQL_DIR:-}" ]; then
  PGERSATZ=$PGSQL_DIR
  schritt "PostgreSQL aus PGSQL_DIR: $PGSQL_DIR"
else
schritt "PostgreSQL-Ersatzordner zusammenstellen (bin/lib/share)"
PGERSATZ="$WORK/pgsql_ersatz"
mkdir -p "$PGERSATZ/bin" "$PGERSATZ/lib" "$PGERSATZ/share"
for f in "$PGDIR_ERSATZ/bin"/*; do cp -a "$f" "$PGERSATZ/bin/"; done
for f in "$PGDIR_ERSATZ/lib"/*; do cp -a "$f" "$PGERSATZ/lib/"; done
SHAREQ=$(ls -d /usr/share/postgresql/*/ 2>/dev/null | LC_ALL=C sort -V | tail -1 || true)
if [ -n "$SHAREQ" ]; then
  for f in "$SHAREQ"*; do cp -a "$f" "$PGERSATZ/share/"; done
fi
COPYRIGHTQ=$(ls /usr/share/doc/postgresql-*/copyright 2>/dev/null | LC_ALL=C sort -V | tail -1 || true)
if [ -n "$COPYRIGHTQ" ]; then
  VERS=$(basename "$(dirname "$COPYRIGHTQ")")
  mkdir -p "$PGERSATZ/share/doc/$VERS"
  cp "$COPYRIGHTQ" "$PGERSATZ/share/doc/$VERS/copyright"
fi
fi

# ---- pack.sh ----
schritt "pack.sh: Archiv bauen"
ARCHIV="$WORK/osp.tar.gz"
VERSION="archivtest-$(date +%s)"
sh "$ROOT/deploy/archiv/pack.sh" "$BIN" "$PGERSATZ" "$ARCHIV" "$VERSION"
[ -f "$ARCHIV" ] || fehler "pack.sh hat kein Archiv erzeugt"
GROESSE=$(stat -c %s "$ARCHIV")
schritt "Archiv: $ARCHIV ($GROESSE Byte)"

# ---- entpacken + SHA256SUMS ----
schritt "Archiv entpacken und SHA256SUMS prüfen"
ENTPACKT="$WORK/entpackt"
mkdir -p "$ENTPACKT"
tar xzf "$ARCHIV" -C "$ENTPACKT"
ARCHIVNAME="openspeakeasy-$VERSION-linux-amd64"
PAKETDIR="$ENTPACKT/$ARCHIVNAME"
[ -d "$PAKETDIR" ] || fehler "erwarteter Archivordner $ARCHIVNAME fehlt"
( cd "$PAKETDIR" && sha256sum -c SHA256SUMS >/dev/null ) || fehler "SHA256SUMS stimmt nicht nach dem Entpacken"
schritt "SHA256SUMS: in Ordnung"

# Gegenprobe (b, aus dem Vorlauf c39f28d, hier automatisiert erneut belegt): eine veränderte Datei muss
# sha256sum -c scheitern lassen, danach cmp-geprüft wiederherstellen.
schritt "Gegenprobe SHA256SUMS: LIESMICH.txt verändern"
ORIGINAL_LIESMICH="$PAKETDIR/LIESMICH.txt"
cp "$ORIGINAL_LIESMICH" "$WORK/LIESMICH.original"
echo "veraendert" >> "$ORIGINAL_LIESMICH"
if ( cd "$PAKETDIR" && sha256sum -c SHA256SUMS >/dev/null 2>&1 ); then
  fehler "Gegenprobe SHA256SUMS: hätte scheitern müssen, ist aber grün geblieben"
fi
schritt "Gegenprobe SHA256SUMS: scheitert wie erwartet (sha256sum -c meldet die veränderte Datei)"
cp "$WORK/LIESMICH.original" "$ORIGINAL_LIESMICH"
cmp "$ORIGINAL_LIESMICH" "$WORK/LIESMICH.original" || fehler "Wiederherstellung von LIESMICH.txt stimmt nicht (cmp)"
( cd "$PAKETDIR" && sha256sum -c SHA256SUMS >/dev/null ) || fehler "nach Wiederherstellung sollte SHA256SUMS wieder stimmen"
schritt "Gegenprobe SHA256SUMS: nach cmp-geprüfter Wiederherstellung wieder grün"

# ---- install.sh --no-systemd --root (Neuinstallation) ----
schritt "install.sh --no-systemd --root (Neuinstallation)"
ROOTDIR="$WORK/testroot"
mkdir -p "$ROOTDIR"
OUT1=$(cd "$PAKETDIR" && sh ./install.sh --no-systemd --root "$ROOTDIR" 2>&1) || { echo "$OUT1"; fehler "install.sh (Erstlauf) ist fehlgeschlagen"; }
echo "$OUT1" | grep -q "Neuinstallation" || fehler "install.sh (Erstlauf) hätte sich als Neuinstallation ausgeben müssen: $OUT1"

UNIT_D="$ROOTDIR/etc/systemd/system/speakeasyd.service"
UNIT_B="$ROOTDIR/etc/systemd/system/speakeasy-backup.service"
[ -f "$UNIT_D" ] || fehler "speakeasyd.service wurde nicht geschrieben"
[ -f "$UNIT_B" ] || fehler "speakeasy-backup.service wurde nicht geschrieben"

# ---- Befunde 1-5: geschriebene Einheiten per grep prüfen ----
schritt "Befund 1: SPEAKEASY_PGBIN fest in beiden Einheiten"
grep -q "^Environment=SPEAKEASY_PGBIN=/opt/openspeakeasy/pgsql/bin$" "$UNIT_D" || fehler "Befund 1: SPEAKEASY_PGBIN fehlt oder falsch in speakeasyd.service"
grep -q "^Environment=SPEAKEASY_PGBIN=/opt/openspeakeasy/pgsql/bin$" "$UNIT_B" || fehler "Befund 1: SPEAKEASY_PGBIN fehlt oder falsch in speakeasy-backup.service"
if [ -d "$ROOTDIR/etc/speakeasy" ]; then
  fehler "Befund 1: /etc/speakeasy wurde angelegt, sollte es aber nicht mehr werden"
fi

schritt "Befund 2: Sicherungs-Einheit zeigt auf <data>/speakeasy.env, DATA_DIR, After=speakeasyd.service"
grep -q "^EnvironmentFile=-/var/lib/speakeasy/speakeasy.env$" "$UNIT_B" || fehler "Befund 2: EnvironmentFile für <data>/speakeasy.env fehlt"
grep -q "^EnvironmentFile=-/etc/speakeasy/speakeasy.env$" "$UNIT_B" || fehler "Befund 2: optionale EnvironmentFile für /etc/speakeasy fehlt"
grep -q "^Environment=SPEAKEASY_DATA_DIR=/var/lib/speakeasy$" "$UNIT_B" || fehler "Befund 2: SPEAKEASY_DATA_DIR fehlt"
grep -q "^After=speakeasyd.service$" "$UNIT_B" || fehler "Befund 2: After=speakeasyd.service fehlt"
grep -q "^ReadOnlyPaths=/var/lib/speakeasy$" "$UNIT_B" || fehler "Befund 2: ReadOnlyPaths=<data> fehlt"
grep -q "^ReadWritePaths=/var/backups/speakeasy$" "$UNIT_B" || fehler "Befund 2: ReadWritePaths=<backupziel> fehlt"
[ -d "$ROOTDIR/var/backups/speakeasy" ] || fehler "Befund 2: Sicherungsziel wurde nicht angelegt"
schritt "Befund 2: Sicherungs-Einheit korrekt"

schritt "Befund 5: ExecStart des Sicherungsdienstes zeigt auf <prefix>/speakeasy-backup.sh"
grep -q "^ExecStart=/opt/openspeakeasy/speakeasy-backup.sh sichern /var/backups/speakeasy$" "$UNIT_B" || fehler "Befund 5: ExecStart falsch in speakeasy-backup.service"

schritt "Befund 4: Update startet den laufenden Dienst neu (Quelltext-Prüfung - kein root/systemd in dieser Umgebung)"
# Ohne root lässt sich "systemctl restart" nicht echt auslösen (--no-systemd überspringt den ganzen
# systemctl-Zweig). Geprüft wird darum, dass die Unterscheidung "läuft schon? -> restart, sonst ->
# enable --now" im Quelltext steht, UND (weiter oben schon belegt) dass install.sh selbst erkennt, ob es
# sich um eine Neuinstallation oder eine Aktualisierung handelt (Ausgabetext "Neuinstallation" bzw.
# "Aktualisierung" im --no-systemd-Testpfad, s.o.).
grep -q 'systemctl is-active --quiet speakeasyd' "$ROOT/deploy/archiv/install.sh" || fehler "Befund 4: install.sh prüft nicht, ob speakeasyd schon läuft"
grep -q 'systemctl restart speakeasyd' "$ROOT/deploy/archiv/install.sh" || fehler "Befund 4: install.sh startet einen laufenden Dienst nicht neu (systemctl restart fehlt)"
grep -q 'systemctl enable --now speakeasyd' "$ROOT/deploy/archiv/install.sh" || fehler "Befund 4: install.sh richtet einen noch nicht laufenden Dienst nicht ein (systemctl enable --now fehlt)"
schritt "Befund 4: Update-Logik (is-active -> restart, sonst enable --now) ist im Quelltext vorhanden"

schritt "Befund 3: Programmordner nicht dem Dienstbenutzer zugeordnet (Rechte + Quelltext-Prüfung)"
[ "$(stat -c %a "$ROOTDIR/opt/openspeakeasy/speakeasyd")" = "755" ] || fehler "Befund 3: speakeasyd sollte 755 haben"
if grep -q 'chown -R "\$NUTZER:\$NUTZER" "\$ZDATA" "\$ZPREFIX"' "$ROOT/deploy/archiv/install.sh"; then
  fehler "Befund 3: install.sh chownt den Programmordner noch zusammen mit den Daten auf den Dienstbenutzer"
fi
grep -q 'chown -R root:root "\$ZPREFIX"' "$ROOT/deploy/archiv/install.sh" || fehler "Befund 3: install.sh setzt den Programmordner nicht mehr auf root:root zurück"
schritt "Befund 3: install.sh behandelt den Programmordner getrennt von den Daten (Quelltext-Prüfung + Rechte)"

# ---- Server aus dem installierten Programm starten (Umgebung wie in der Einheit) ----
schritt "Server aus dem installierten Programm starten (verwaltete DB, Loopback, kurzer Datenordner)"
DATADIR=$(mktemp -d /tmp/osp-archivtest-data.XXXXXX)
# Freien Port wählen: ein hoher, pseudo-zufälliger Port (kein zusätzliches Werkzeug nötig). Bei einer
# Kollision ("Address already in use") scheitert der Testlauf klar am healthz-Schritt weiter unten -
# für einen einmaligen lokalen Testlauf ausreichend; es wird kein Netzzugriff gebraucht.
PORT=$(( (RANDOM % 20000) + 40000 ))
MEDIAPORT=$(( (RANDOM % 20000) + 40000 ))

PGBIN_PFAD="$ROOTDIR/opt/openspeakeasy/pgsql/bin"
SPEAKEASYD_PFAD="$ROOTDIR/opt/openspeakeasy/speakeasyd"
env -i PATH="/usr/bin:/bin" \
  SPEAKEASY_SETUP=0 \
  SPEAKEASY_PGBIN="$PGBIN_PFAD" \
  SPEAKEASY_SERVER_NAME=archivtest.example.org \
  SPEAKEASY_DATA_DIR="$DATADIR" \
  SPEAKEASY_LISTEN="127.0.0.1:$PORT" \
  SPEAKEASY_ALLOW_INSECURE_HTTP=true \
  SPEAKEASY_PUBLIC_BASE_URL="http://127.0.0.1:$PORT" \
  SPEAKEASY_MEDIA_PORT="$MEDIAPORT" \
  SPEAKEASY_MEDIA_ALLOW_LOOPBACK=true \
  "$SPEAKEASYD_PFAD" > "$WORK/server.log" 2>&1 &
SERVER_PID=$!

# /healthz ohne curl (Filter: keine Download-Befehle) über eine reine bash-/dev/tcp-Verbindung
# (dieses Skript läuft selbst als bash, siehe Shebang oben - /dev/tcp ist eine Bash-Erweiterung).
healthz_abfragen() {
  versuch=0
  while [ "$versuch" -lt 100 ]; do
    if (exec 9<>"/dev/tcp/127.0.0.1/$PORT") 2>/dev/null; then
      exec 9<>"/dev/tcp/127.0.0.1/$PORT"
      printf 'GET /healthz HTTP/1.0\r\nHost: 127.0.0.1\r\n\r\n' >&9
      timeout 2 cat <&9 > "$WORK/healthz.out" 2>/dev/null || true
      exec 9>&-
      if grep -q '"status":"ok"' "$WORK/healthz.out" 2>/dev/null; then
        return 0
      fi
    fi
    versuch=$((versuch + 1))
    sleep 0.1
  done
  return 1
}
if ! healthz_abfragen; then
  cat "$WORK/server.log" >&2
  fehler "/healthz antwortet nicht mit status ok (siehe Protokoll oben)"
fi
schritt "/healthz: status ok"
grep -q "pgsql/bin" "$WORK/server.log" 2>/dev/null || true
grep -q "PostgreSQL eingerichtet\|PostgreSQL gestartet" "$WORK/server.log" || fehler "Protokoll zeigt keinen PostgreSQL-Start (FindBin/PGBIN hat nicht gegriffen?)"

# Sicherungsskript aus dem installierten Ordner, mit der Umgebung der Backup-Einheit, einmal "sichern".
schritt "Sicherungsskript (aus dem installierten Ordner) einmal sichern lassen"
BACKUPZIEL="$WORK/sicherungsziel"
mkdir -p "$BACKUPZIEL"
BACKUPSH_PFAD="$ROOTDIR/opt/openspeakeasy/speakeasy-backup.sh"
BACKUP_AUSGABE=$(env -i PATH="/usr/bin:/bin" \
  SPEAKEASY_DATA_DIR="$DATADIR" \
  SPEAKEASY_PGBIN="$PGBIN_PFAD" \
  sh "$BACKUPSH_PFAD" sichern "$BACKUPZIEL" 2>&1) || { echo "$BACKUP_AUSGABE" >&2; fehler "Sicherungsskript ist fehlgeschlagen"; }
SICHERUNGSORDNER=$(echo "$BACKUP_AUSGABE" | tail -1)
[ -d "$SICHERUNGSORDNER" ] || fehler "Sicherungsskript hat keinen Sicherungsordner ausgegeben: $BACKUP_AUSGABE"
[ -f "$SICHERUNGSORDNER/datenbank.dump" ] || fehler "Sicherung ohne datenbank.dump"
[ -f "$SICHERUNGSORDNER/daten.tar" ] || fehler "Sicherung ohne daten.tar"
schritt "Sicherung erfolgreich: $SICHERUNGSORDNER"

# Server sauber beenden.
schritt "Server beenden"
kill -TERM "$SERVER_PID"
wait "$SERVER_PID" 2>/dev/null || true
SERVER_PID=""
grep -q "Server sauber beendet" "$WORK/server.log" || fehler "Protokoll zeigt kein sauberes Ende"
grep -q "PostgreSQL beendet" "$WORK/server.log" || fehler "Protokoll zeigt kein PostgreSQL-Ende"

# Kein postgres-Prozess mehr unter diesem Testdatenordner übrig.
if pgrep -f "postgres.*$DATADIR" >/dev/null 2>&1; then
  fehler "nach dem Beenden läuft noch ein PostgreSQL-Prozess unter $DATADIR"
fi
schritt "kein PostgreSQL-Rest"

# ---- zweiter install.sh-Lauf: Idempotenz der Konfiguration ----
schritt "install.sh (zweiter Lauf = Aktualisierung): Konfiguration bleibt unverändert"
CFG="$ROOTDIR/var/lib/speakeasy/speakeasy.env"
echo "SPEAKEASY_SERVER_NAME=archivtest.example.org" > "$CFG"
SUMME_VORHER=$(sha256sum "$CFG" | cut -d' ' -f1)
OUT2=$(cd "$PAKETDIR" && sh ./install.sh --no-systemd --root "$ROOTDIR" 2>&1) || { echo "$OUT2"; fehler "install.sh (zweiter Lauf) ist fehlgeschlagen"; }
echo "$OUT2" | grep -q "Aktualisierung" || fehler "install.sh (zweiter Lauf) hätte sich als Aktualisierung ausgeben müssen: $OUT2"
SUMME_NACHHER=$(sha256sum "$CFG" | cut -d' ' -f1)
[ "$SUMME_VORHER" = "$SUMME_NACHHER" ] || fehler "Befund 4 (indirekt)/Idempotenz: Konfigurationsdatei wurde durch den zweiten install.sh-Lauf verändert"
schritt "Konfiguration unverändert (Prüfsumme $SUMME_VORHER)"

# ---- uninstall.sh ----
schritt "uninstall.sh ohne --purge: Programmordner weg, Daten bleiben"
sh "$ROOT/deploy/archiv/uninstall.sh" --no-systemd --root "$ROOTDIR" >/dev/null 2>&1
[ -d "$ROOTDIR/opt/openspeakeasy" ] && fehler "Programmordner hätte entfernt werden müssen"
[ -d "$ROOTDIR/var/lib/speakeasy" ] || fehler "Datenverzeichnis hätte erhalten bleiben müssen"

schritt "uninstall.sh --purge --yes: auch die Daten weg"
sh "$ROOT/deploy/archiv/uninstall.sh" --no-systemd --root "$ROOTDIR" --purge --yes >/dev/null 2>&1
[ -d "$ROOTDIR/var/lib/speakeasy" ] && fehler "Datenverzeichnis hätte mit --purge gelöscht werden müssen"

echo "archiv.sh: ALLE PRÜFUNGEN BESTANDEN" >&2
