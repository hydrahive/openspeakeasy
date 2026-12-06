#!/bin/sh
# Baut das Linux-Archiv von OpenSpeakeasy (ADR 0011, Scheibe 4, Teil A).
#
#   pack.sh <speakeasyd> <pgsql-dir> <ausgabe.tar.gz> <version>
#
#   <speakeasyd>   fertig gebaute Programmdatei (mit eingebettetem Web-Client, `make build`)
#   <pgsql-dir>    Ordner mit bin/, lib/, share/ einer übersetzten PostgreSQL-Installation
#   <ausgabe.tar.gz>  wohin das Archiv geschrieben wird
#   <version>      Versionskennung für den Ordnernamen (z. B. aus `git describe`)
#
# Reproduzierbar: feste Reihenfolge der Dateien (tar liest die Liste von find -> sort), feste Rechte
# und Eigentümer (--owner=0 --group=0 --numeric-owner), mtime aus SOURCE_DATE_EPOCH (gesetzt: fest,
# sonst der aktuelle Zeitpunkt - dann ist NUR dieser eine Lauf nicht reproduzierbar, nicht das Skript).
set -eu

fehler() { echo "pack.sh: $*" >&2; exit 2; }

[ $# -eq 4 ] || fehler "Aufruf: pack.sh <speakeasyd> <pgsql-dir> <ausgabe.tar.gz> <version>"
BIN=$1
PGDIR=$2
OUT=$3
VERSION=$4

[ -f "$BIN" ] || fehler "$BIN (Programmdatei) nicht gefunden"
[ -x "$BIN" ] || fehler "$BIN ist nicht ausführbar"
[ -d "$PGDIR/bin" ] || fehler "$PGDIR/bin nicht gefunden (PostgreSQL-Programme)"
[ -x "$PGDIR/bin/pg_ctl" ] || fehler "$PGDIR/bin/pg_ctl nicht gefunden oder nicht ausführbar"

# Wurzel des Repositories: zwei Ordner über diesem Skript (deploy/archiv/pack.sh).
SKRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$SKRIPT_DIR/../.." && pwd)

NAME="openspeakeasy-$VERSION-linux-amd64"
WORK=$(mktemp -d /tmp/osp-pack.XXXXXX)
trap 'rm -rf "$WORK"' EXIT
STAGE="$WORK/$NAME"
mkdir -p "$STAGE"

echo "pack.sh: Programmdatei" >&2
cp "$BIN" "$STAGE/speakeasyd"
chmod 755 "$STAGE/speakeasyd"

echo "pack.sh: PostgreSQL (bin/lib/share)" >&2
mkdir -p "$STAGE/pgsql"
for teil in bin lib share; do
  if [ -d "$PGDIR/$teil" ]; then
    cp -a "$PGDIR/$teil" "$STAGE/pgsql/$teil"
  fi
done

echo "pack.sh: Sicherungsskript" >&2
cp "$ROOT/deploy/backup/speakeasy-backup.sh" "$STAGE/speakeasy-backup.sh"
chmod 755 "$STAGE/speakeasy-backup.sh"

echo "pack.sh: install.sh / uninstall.sh" >&2
cp "$SKRIPT_DIR/install.sh" "$STAGE/install.sh"
cp "$SKRIPT_DIR/uninstall.sh" "$STAGE/uninstall.sh"
chmod 755 "$STAGE/install.sh" "$STAGE/uninstall.sh"

echo "pack.sh: systemd-Einheiten (aus den .example-Vorlagen, Platzhalter durch Archiv-Pfade ersetzt)" >&2
# Die .example-Vorlagen gelten für eine Installation von Hand (deploy/.env.example-Stil, Platzhalter in
# Kommentaren). Im Archiv ersetzt install.sh beim Einrichten ExecStart/Environment/ReadWritePaths ohnehin
# mit den tatsächlichen --prefix/--data-Werten (siehe install.sh); hier werden nur die Dateinamen ohne die
# Endung ".example" abgelegt, damit install.sh sie direkt nach /etc/systemd/system schreiben kann.
cp "$ROOT/deploy/systemd/speakeasyd.service.example" "$STAGE/speakeasyd.service"
cp "$ROOT/deploy/systemd/speakeasy-backup.service.example" "$STAGE/speakeasy-backup.service"
cp "$ROOT/deploy/systemd/speakeasy-backup.timer.example" "$STAGE/speakeasy-backup.timer"

echo "pack.sh: Lizenzen" >&2
cp "$ROOT/LICENSE" "$STAGE/LICENSE"
cp "$ROOT/THIRD_PARTY.md" "$STAGE/THIRD_PARTY.md"
mkdir -p "$STAGE/LICENSES"
if [ -d "$ROOT/LICENSES" ]; then
  cp -a "$ROOT/LICENSES/." "$STAGE/LICENSES/"
fi
# PostgreSQL-Lizenz: COPYRIGHT liegt im Quellbaum, der gebaute Ordner <pgsql-dir> enthält sie meist unter
# share/doc/postgresql/COPYRIGHT; beide Orte werden versucht, damit pack.sh sowohl mit einem frisch
# übersetzten Baum als auch mit einem installierten Ordner (z. B. /usr/lib/postgresql/18, Testersatz)
# funktioniert.
PG_COPYRIGHT=""
for kandidat in "$PGDIR/COPYRIGHT" "$PGDIR/share/doc/postgresql/COPYRIGHT" "$PGDIR/share/COPYRIGHT"; do
  if [ -f "$kandidat" ]; then
    PG_COPYRIGHT=$kandidat
    break
  fi
done
if [ -z "$PG_COPYRIGHT" ]; then
  # Testersatz / Debian-artige Installation: share/doc/postgresql-<version>/copyright (Debian-Format der
  # machine-readable copyright-Datei, enthält denselben PostgreSQL-Lizenztext in einem der Abschnitte).
  for kandidat in "$PGDIR"/share/doc/postgresql*/copyright; do
    if [ -f "$kandidat" ]; then
      PG_COPYRIGHT=$kandidat
      break
    fi
  done
fi
if [ -n "$PG_COPYRIGHT" ]; then
  cp "$PG_COPYRIGHT" "$STAGE/LICENSES/PostgreSQL.txt"
else
  echo "pack.sh: WARNUNG: PostgreSQL-COPYRIGHT nicht gefunden (gesucht unter $PGDIR/COPYRIGHT und share/doc/postgresql/COPYRIGHT); LICENSES/PostgreSQL.txt fehlt im Archiv" >&2
fi

echo "pack.sh: LIESMICH.txt" >&2
cat > "$STAGE/LIESMICH.txt" <<'EOF'
OpenSpeakeasy – Linux-Archiv
=============================

1. Dieses Archiv an einen beliebigen Ort entpacken (z. B. mit tar).
2. Im entpackten Ordner als root ausführen:  sudo ./install.sh
   Das Programm kommt dann nach /opt/openspeakeasy, die Daten nach /var/lib/speakeasy,
   ein Systemdienst "speakeasyd" wird eingerichtet und gestartet.
3. Ohne vorhandene Konfiguration startet speakeasyd im Einrichtungsmodus. Den einmaligen
   Einrichtungscode findest du im Protokoll:  journalctl -u speakeasyd -f
   Auf einem entfernten Server zuerst einen SSH-Tunnel öffnen (die genaue Befehlszeile
   nennt das Protokoll zusammen mit dem Code).
4. Zum Entfernen:  sudo ./uninstall.sh  (Daten bleiben erhalten, außer mit --purge)

Ausführliche Anleitung: Handbuch, Abschnitt "Server installieren" → "Mit dem Linux-Archiv".
EOF

echo "pack.sh: SHA256SUMS und Archiv schreiben" >&2
# SHA256SUMS zuerst, damit auch sie Teil des reproduzierbar sortierten tar ist.
(
  cd "$STAGE"
  find . -type f ! -name SHA256SUMS -print | LC_ALL=C sort | sed 's#^\./##' | xargs -r sha256sum > SHA256SUMS
)

MTIME_ARGS=""
if [ -n "${SOURCE_DATE_EPOCH:-}" ]; then
  MTIME_ARGS="--mtime=@$SOURCE_DATE_EPOCH"
fi

mkdir -p "$(dirname "$OUT")"
# OUT absolut machen: Im folgenden Unterprozess wird nach $WORK gewechselt, ein relativer Pfad würde
# dann falsch aufgelöst.
case "$OUT" in
/*) ;;
*) OUT=$(pwd)/$OUT ;;
esac
(
  cd "$WORK"
  # Feste Reihenfolge: find -> sort, nicht die (nicht garantierte) Reihenfolge des Dateisystems.
  find "$NAME" -print | LC_ALL=C sort > "$WORK/dateiliste.txt"
  # shellcheck disable=SC2086
  tar --owner=0 --group=0 --numeric-owner --no-recursion $MTIME_ARGS \
    -czf "$OUT" -T "$WORK/dateiliste.txt"
)

echo "pack.sh: fertig: $OUT" >&2
