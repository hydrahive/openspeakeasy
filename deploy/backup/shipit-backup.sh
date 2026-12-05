#!/bin/sh
# Sicherung und Wiederherstellung von shipit-connect (Test T13).
#
#   shipit-backup.sh sichern  ZIELORDNER
#   shipit-backup.sh zurueck  SICHERUNGSORDNER
#
# Gesichert wird ALLES, was zusammengehört (Datenbank, Datenverzeichnis mit identity.json und Anhängen):
# Eine Sicherung der Datenbank allein enthält keine Dateien, eine des Verzeichnisses allein keine Zuordnung.
#
# Einstellungen kommen aus der Umgebung, nicht aus dem Skript (Adressregel):
#   SHIPIT_DATABASE_URL   Datenbank (Pflicht, wie beim Server)
#   SHIPIT_DATA_DIR       Datenverzeichnis (Pflicht, wie beim Server)
#   SHIPIT_BACKUP_KEEP    wie viele Sicherungen bleiben (Standard 14, nur bei „sichern“)
#   PGBIN                 Ordner mit pg_dump, pg_restore und psql (Standard: aus dem Suchpfad)
#
# Die Sicherung enthält den privaten Signaturschlüssel des Servers und alle Nachrichten im Klartext:
# Lege sie nur dort ab, wo nur der Betreiber lesen darf. Das Skript setzt die Rechte 0700/0600.
set -eu
umask 077

fehler() { echo "shipit-backup: $*" >&2; exit 2; }
[ -n "${SHIPIT_DATABASE_URL:-}" ] || fehler "SHIPIT_DATABASE_URL fehlt"
[ -n "${SHIPIT_DATA_DIR:-}" ] || fehler "SHIPIT_DATA_DIR fehlt"
PGBIN=${PGBIN:-}
pgb() { if [ -n "$PGBIN" ]; then echo "$PGBIN/$1"; else echo "$1"; fi; }
for p in pg_dump pg_restore psql; do command -v "$(pgb $p)" >/dev/null 2>&1 || fehler "$p nicht gefunden (PGBIN setzen)"; done

# libpq liest die Verbindung aus einer URL; Passwörter erscheinen so nicht in der Prozessliste.
export PGCONNECT_TIMEOUT=15

modus=${1:-}
case "$modus" in
sichern)
  ziel=${2:-}; [ -n "$ziel" ] || fehler "Aufruf: $0 sichern ZIELORDNER"
  keep=${SHIPIT_BACKUP_KEEP:-14}
  case "$keep" in ''|*[!0-9]*) fehler "SHIPIT_BACKUP_KEEP muss eine Zahl sein";; esac
  [ "$keep" -ge 1 ] || fehler "SHIPIT_BACKUP_KEEP muss mindestens 1 sein"
  [ -d "$SHIPIT_DATA_DIR" ] || fehler "Datenverzeichnis $SHIPIT_DATA_DIR gibt es nicht"
  mkdir -p "$ziel"
  # Es läuft immer nur eine Sicherung je Zielordner. Wer zweimal gleichzeitig startet (zum Beispiel löst ein
  # Zeitgeber doppelt aus), wartet, bis die erste fertig ist. Ohne diese Sperre geraten gleichzeitige Läufe an
  # denselben Namen und räumen sich gegenseitig die Arbeitsordner weg (das trat im Test auf).
  command -v flock >/dev/null 2>&1 || fehler "flock nicht gefunden (Paket util-linux)"
  exec 9>"$ziel/.sperre"
  flock 9
  stamp=$(date +%Y%m%d-%H%M%S)
  # Zwei Sicherungen in derselben Sekunde bekommen verschiedene Namen (-2, -3, …).
  n=1; name=$stamp
  while [ -e "$ziel/sicherung-$name" ]; do n=$((n + 1)); name="$stamp-$n"; done
  tmp="$ziel/.neu-$name"; fin="$ziel/sicherung-$name"
  # Alles oder nichts: Bei einem Fehler bleibt keine halbe Sicherung liegen.
  trap 'rm -rf "$tmp"' EXIT INT TERM
  mkdir "$tmp"
  "$(pgb pg_dump)" --format=custom --no-owner --no-privileges --dbname="$SHIPIT_DATABASE_URL" --file="$tmp/datenbank.dump"
  # Datenverzeichnis: tar mit den Dateien ohne führenden Pfad.
  tar -C "$SHIPIT_DATA_DIR" -cf "$tmp/daten.tar" .
  # Prüfsummen, damit „zurueck“ eine beschädigte Sicherung erkennt.
  ( cd "$tmp" && sha256sum datenbank.dump daten.tar > pruefsummen.txt )
  # Zustand für den Vergleich nach der Wiederherstellung: je Raum Zahl, letzte Position und eine Prüfsumme über
  # alle Ereignis-Kennungen (die Kennung ist der Hash der Ereignisse, ein Unterschied fiele also auf).
  "$(pgb psql)" "$SHIPIT_DATABASE_URL" -X -A -t -c "SELECT r.room_id, count(*), max(e.seq), md5(string_agg(e.event_id, ',' ORDER BY e.seq)) FROM events e JOIN rooms r ON r.id = e.room_pk GROUP BY r.room_id ORDER BY r.room_id" > "$tmp/verlauf.txt"
  mv "$tmp" "$fin"
  trap - EXIT INT TERM
  # Alte Sicherungen entfernen, die neuesten $keep bleiben.
  ls -1d "$ziel"/sicherung-* 2>/dev/null | sort | head -n "-$keep" | while read -r alt; do rm -rf "$alt"; done
  echo "$fin"
  ;;
zurueck)
  von=${2:-}; [ -n "$von" ] || fehler "Aufruf: $0 zurueck SICHERUNGSORDNER"
  [ -f "$von/datenbank.dump" ] && [ -f "$von/daten.tar" ] && [ -f "$von/pruefsummen.txt" ] || fehler "$von ist keine vollständige Sicherung"
  ( cd "$von" && sha256sum -c pruefsummen.txt >/dev/null ) || fehler "Prüfsummen stimmen nicht: Die Sicherung ist beschädigt"
  # Nie über vorhandene Daten schreiben: Wiederherstellen geht nur auf eine frische, leere Instanz.
  n=$("$(pgb psql)" "$SHIPIT_DATABASE_URL" -X -A -t -c "SELECT count(*) FROM information_schema.tables WHERE table_schema = current_schema()")
  [ "$n" = "0" ] || fehler "Die Zieldatenbank ist nicht leer ($n Tabellen). Nimm eine frische Datenbank."
  if [ -d "$SHIPIT_DATA_DIR" ] && [ -n "$(ls -A "$SHIPIT_DATA_DIR" 2>/dev/null)" ]; then fehler "Das Zieldatenverzeichnis $SHIPIT_DATA_DIR ist nicht leer."; fi
  mkdir -p "$SHIPIT_DATA_DIR"; chmod 700 "$SHIPIT_DATA_DIR"
  "$(pgb pg_restore)" --no-owner --no-privileges --exit-on-error --dbname="$SHIPIT_DATABASE_URL" "$von/datenbank.dump"
  tar -C "$SHIPIT_DATA_DIR" -xf "$von/daten.tar"
  echo "wiederhergestellt: Datenbank und $SHIPIT_DATA_DIR"
  ;;
*)
  fehler "Aufruf: $0 sichern ZIELORDNER | zurueck SICHERUNGSORDNER"
  ;;
esac
