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

export PGCONNECT_TIMEOUT=15

# Das Passwort der Datenbank gehört nicht in die Argumente der PostgreSQL-Programme: Jeder Benutzer des Rechners sähe
# es mit `ps`. Steht es in der URL (postgres://<benutzer>:<passwort>@<adresse>/<datenbank>), nimmt das Skript es heraus und gibt
# es über PGPASSWORD weiter (die Umgebung eines Prozesses ist nur für ihn und den Besitzer lesbar). Das Passwort in
# der URL steht prozent-kodiert (zum Beispiel %40 für @); das Skript dekodiert es.
# Grenze: Nur die URL-Form wird umgeschrieben. Steht das Passwort als `password=…` im Suchteil oder in der
# Schlüssel=Wert-Schreibweise, warnt das Skript und das Passwort bleibt sichtbar: Dann PGPASSWORD selbst setzen.
db_url=$SHIPIT_DATABASE_URL
case "$db_url" in
postgres://*|postgresql://*)
  pw_kodiert=$(printf '%s' "$db_url" | sed -nE 's#^postgres(ql)?://[^:/@?]*:([^@/?]*)@.*#\2#p')
  if [ -n "$pw_kodiert" ]; then
    PGPASSWORD=$(printf '%s' "$pw_kodiert" | LC_ALL=C awk 'BEGIN { for (i = 1; i < 256; i++) h[sprintf("%02x", i)] = sprintf("%c", i); ORS = "" }
      { s = $0; out = ""
        while ((p = index(s, "%")) > 0) {
          out = out substr(s, 1, p - 1); hx = tolower(substr(s, p + 1, 2))
          if (length(hx) == 2 && (hx in h)) { out = out h[hx]; s = substr(s, p + 3) } else { out = out "%"; s = substr(s, p + 1) }
        }
        print out s }')
    export PGPASSWORD
    db_url=$(printf '%s' "$db_url" | sed -E 's#^(postgres(ql)?://[^:/@?]*):[^@/?]*@#\1@#')
  fi
  ;;
esac
case "$db_url" in
*password=*) echo "shipit-backup: Warnung: Das Passwort steht in den Argumenten der PostgreSQL-Programme und ist mit ps sichtbar. Setze PGPASSWORD und lass es in SHIPIT_DATABASE_URL weg." >&2 ;;
esac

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
  # Eine hängende Sicherung soll nicht alle folgenden für immer blockieren: Nach SHIPIT_BACKUP_LOCK_WAIT Sekunden
  # (Standard 7200) gibt die wartende auf und meldet es.
  flock -w "${SHIPIT_BACKUP_LOCK_WAIT:-7200}" 9 || fehler "Eine andere Sicherung läuft zu lange (Sperre $ziel/.sperre nicht frei geworden)"
  # Reste einer früher abgebrochenen Sicherung (kill -9, Speichermangel, Stromausfall) wegräumen: Darin kann ein halber
  # Dump mit dem Signaturschlüssel liegen. Wir halten die Sperre, es läuft also keine andere gerade.
  for rest in "$ziel"/.neu-*; do [ -d "$rest" ] && rm -rf "$rest"; done
  stamp=$(date +%Y%m%d-%H%M%S)
  # Zwei Sicherungen in derselben Sekunde bekommen verschiedene Namen (-002, -003, …; dreistellig, damit die
  # Reihenfolge nach Namen stimmt).
  n=1; name=$stamp
  while [ -e "$ziel/sicherung-$name" ]; do n=$((n + 1)); name="$stamp-$(printf '%03d' "$n")"; done
  tmp="$ziel/.neu-$name"; fin="$ziel/sicherung-$name"
  # Alles oder nichts: Bei einem Fehler oder Abbruch (TERM, INT) bleibt keine halbe Sicherung liegen. Bei SIGKILL
  # kann das Skript nicht aufräumen; das erledigt der nächste Lauf (siehe oben).
  trap 'rm -rf "$tmp"' EXIT
  trap 'exit 1' INT TERM
  mkdir "$tmp"
  "$(pgb pg_dump)" --format=custom --no-owner --no-privileges --dbname="$db_url" --file="$tmp/datenbank.dump"
  # Datenverzeichnis: tar mit den Dateien ohne führenden Pfad.
  # GNU tar endet mit 1, wenn sich eine Datei während des Lesens geändert hat (zum Beispiel ein Upload). Dann
  # versucht das Skript es bis zu dreimal; jeder andere Fehler (Code 2, voller Datenträger) bricht sofort ab.
  versuch=0
  while :; do
    versuch=$((versuch + 1)); rc=0
    tar -C "$SHIPIT_DATA_DIR" -cf "$tmp/daten.tar" . || rc=$?
    [ "$rc" -eq 0 ] && break
    [ "$rc" -eq 1 ] && [ "$versuch" -lt 3 ] || fehler "tar scheiterte (Code $rc) beim Sichern von $SHIPIT_DATA_DIR"
    echo "shipit-backup: Eine Datei hat sich beim Lesen geändert, neuer Versuch ($versuch von 3)." >&2
  done
  # Zustand für den Vergleich nach der Wiederherstellung: je Raum Zahl, letzte Position und eine Prüfsumme über
  # alle Ereignis-Kennungen (die Kennung ist der Hash der Ereignisse, ein Unterschied fiele also auf).
  "$(pgb psql)" "$db_url" -X -A -t -c "SELECT r.room_id, count(*), max(e.seq), md5(string_agg(e.event_id, ',' ORDER BY e.seq)) FROM events e JOIN rooms r ON r.id = e.room_pk GROUP BY r.room_id ORDER BY r.room_id" > "$tmp/verlauf.txt"
  # Prüfsummen, damit „zurueck“ eine beschädigte Sicherung erkennt (auch der Vergleichsstand ist geschützt).
  ( cd "$tmp" && sha256sum datenbank.dump daten.tar verlauf.txt > pruefsummen.txt )
  mv "$tmp" "$fin"
  trap - EXIT INT TERM
  # Alte Sicherungen entfernen, die neuesten $keep bleiben. Angefasst werden nur Ordner, die genau so heißen, wie das
  # Skript sie anlegt (sicherung-JJJJMMTT-HHMMSS, optional -NNN), UND eine Prüfsummendatei enthalten. Alles andere im
  # Zielordner (eigene Kopien, Notizen) bleibt unberührt und zählt nicht mit.
  for d in "$ziel"/sicherung-*; do
    case "${d##*/}" in
    sicherung-[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]-[0-9][0-9][0-9][0-9][0-9][0-9]|sicherung-[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]-[0-9][0-9][0-9][0-9][0-9][0-9]-[0-9][0-9][0-9]) ;;
    *) continue ;;
    esac
    [ -f "$d/pruefsummen.txt" ] && echo "$d"
  done | sort | head -n "-$keep" | while read -r alt; do rm -rf "$alt"; done
  echo "$fin"
  ;;
zurueck)
  von=${2:-}; [ -n "$von" ] || fehler "Aufruf: $0 zurueck SICHERUNGSORDNER"
  [ -f "$von/datenbank.dump" ] && [ -f "$von/daten.tar" ] && [ -f "$von/pruefsummen.txt" ] || fehler "$von ist keine vollständige Sicherung"
  ( cd "$von" && sha256sum -c pruefsummen.txt >/dev/null ) || fehler "Prüfsummen stimmen nicht: Die Sicherung ist beschädigt"
  # Nie über vorhandene Daten schreiben: Wiederherstellen geht nur auf eine frische, leere Instanz.
  # Gezählt wird alles Eigene in ALLEN Schemata (Tabellen, Sichten, Folgen) und jedes Schema außer public.
  n=$("$(pgb psql)" "$db_url" -X -A -t -c "SELECT (SELECT count(*) FROM pg_class c JOIN pg_namespace s ON s.oid = c.relnamespace WHERE s.nspname NOT IN ('pg_catalog', 'information_schema') AND s.nspname NOT LIKE 'pg_toast%' AND s.nspname NOT LIKE 'pg_temp%' AND c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f')) + (SELECT count(*) FROM pg_namespace WHERE nspname NOT IN ('public', 'pg_catalog', 'information_schema') AND nspname NOT LIKE 'pg_%')")
  [ "$n" = "0" ] || fehler "Die Zieldatenbank ist nicht leer ($n Tabellen, Sichten, Folgen oder Schemata). Nimm eine frische Datenbank."
  if [ -d "$SHIPIT_DATA_DIR" ] && [ -n "$(ls -A "$SHIPIT_DATA_DIR" 2>/dev/null)" ]; then fehler "Das Zieldatenverzeichnis $SHIPIT_DATA_DIR ist nicht leer."; fi
  mkdir -p "$SHIPIT_DATA_DIR"; chmod 700 "$SHIPIT_DATA_DIR"
  "$(pgb pg_restore)" --no-owner --no-privileges --single-transaction --dbname="$db_url" "$von/datenbank.dump"
  tar -C "$SHIPIT_DATA_DIR" -xf "$von/daten.tar"
  # Vergleichsstand: Die Datenbank hält denselben Verlauf wie zum Zeitpunkt der Sicherung. Eine Abweichung ist eine
  # Warnung und kein Abbruch: Der Stand wird kurz NACH dem Dump erhoben, eine Nachricht dazwischen würde ihn ändern.
  jetzt=$("$(pgb psql)" "$db_url" -X -A -t -c "SELECT r.room_id, count(*), max(e.seq), md5(string_agg(e.event_id, ',' ORDER BY e.seq)) FROM events e JOIN rooms r ON r.id = e.room_pk GROUP BY r.room_id ORDER BY r.room_id")
  if [ "$jetzt" != "$(cat "$von/verlauf.txt")" ]; then
    echo "shipit-backup: Warnung: Der Verlauf der wiederhergestellten Datenbank weicht von verlauf.txt ab (kamen während der Sicherung Nachrichten hinzu?). Prüfe die Räume." >&2
  fi
  echo "wiederhergestellt: Datenbank und $SHIPIT_DATA_DIR"
  ;;
*)
  fehler "Aufruf: $0 sichern ZIELORDNER | zurueck SICHERUNGSORDNER"
  ;;
esac
