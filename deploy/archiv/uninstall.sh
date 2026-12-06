#!/bin/sh
# Entfernt eine mit install.sh eingerichtete OpenSpeakeasy-Installation.
#
#   ./uninstall.sh [--prefix DIR] [--data DIR] [--purge] [--yes]
#                  [--no-systemd] [--root DIR]
#
#   --prefix DIR   wie bei install.sh (Standard /opt/openspeakeasy)
#   --data DIR      wie bei install.sh (Standard /var/lib/speakeasy)
#   --purge         auch Datenverzeichnis UND Sicherungsziel (/var/backups/speakeasy) löschen (sonst
#                   bleiben beide erhalten). Ohne --yes wird vorher auf der Konsole nachgefragt.
#   --yes           Rückfrage für --purge überspringen (z. B. für Skripte)
#   --no-systemd    systemctl NICHT aufrufen (für Tests ohne root); --root wird dann Pflicht
#   --root DIR      wie bei install.sh (chroot-ähnliches Präfix)
set -eu

fehler() { echo "uninstall.sh: $*" >&2; exit 2; }
hinweis() { echo "uninstall.sh: $*" >&2; }

PREFIX=/opt/openspeakeasy
DATA=/var/lib/speakeasy
BACKUPDIR=/var/backups/speakeasy
PURGE=0
YES=0
NO_SYSTEMD=0
ROOTDIR=""

while [ $# -gt 0 ]; do
  case "$1" in
  --prefix) PREFIX=$2; shift 2 ;;
  --data) DATA=$2; shift 2 ;;
  --purge) PURGE=1; shift ;;
  --yes) YES=1; shift ;;
  --no-systemd) NO_SYSTEMD=1; shift ;;
  --root) ROOTDIR=$2; shift 2 ;;
  -h | --help)
    sed -n '2,14p' "$0" | sed 's/^# \{0,1\}//'
    exit 0
    ;;
  *) fehler "unbekannte Option: $1 (siehe --help)" ;;
  esac
done

if [ "$NO_SYSTEMD" = "1" ] && [ -z "$ROOTDIR" ]; then
  fehler "--no-systemd braucht --root DIR (sonst würden echte Systempfade wie /opt verwendet)"
fi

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
  [ "$(id -u)" -eq 0 ] || fehler "als root ausführen (sudo ./uninstall.sh), oder --no-systemd --root DIR für einen Testlauf ohne root"
  systemctl stop speakeasyd 2>/dev/null || true
  systemctl disable speakeasyd 2>/dev/null || true
  systemctl stop speakeasy-backup.timer 2>/dev/null || true
  systemctl disable speakeasy-backup.timer 2>/dev/null || true
  for unit in speakeasyd.service speakeasy-backup.service speakeasy-backup.timer; do
    rm -f "$ZSYSTEMD/$unit"
  done
  systemctl daemon-reload
  hinweis "Dienst(e) gestoppt und entfernt"
else
  hinweis "--no-systemd: systemctl wird nicht aufgerufen"
  for unit in speakeasyd.service speakeasy-backup.service speakeasy-backup.timer; do
    rm -f "$ZSYSTEMD/$unit"
  done
fi

if [ -d "$ZPREFIX" ]; then
  rm -rf "$ZPREFIX"
  hinweis "Programmordner $PREFIX entfernt"
else
  hinweis "Programmordner $PREFIX war nicht vorhanden"
fi

if [ "$PURGE" = "1" ]; then
  if [ ! -d "$ZDATA" ] && [ ! -d "$ZBACKUP" ]; then
    hinweis "Datenverzeichnis $DATA und Sicherungsziel $BACKUPDIR waren nicht vorhanden"
  else
    if [ "$YES" != "1" ]; then
      printf 'uninstall.sh: Datenverzeichnis %s UND Sicherungsziel %s WIRKLICH loeschen (alle Konten, Nachrichten, Anhaenge, Sicherungen)? [j/N] ' "$DATA" "$BACKUPDIR" >&2
      read -r antwort
      case "$antwort" in
      j | J | ja | Ja | JA) ;;
      *) fehler "abgebrochen: Datenverzeichnis $DATA und Sicherungsziel $BACKUPDIR bleiben erhalten" ;;
      esac
    fi
    rm -rf "$ZDATA" "$ZBACKUP"
    hinweis "Datenverzeichnis $DATA und Sicherungsziel $BACKUPDIR gelöscht (--purge)"
  fi
else
  hinweis "Datenverzeichnis $DATA und Sicherungsziel $BACKUPDIR bleiben erhalten (ohne --purge)"
fi

echo "uninstall.sh: fertig." >&2
