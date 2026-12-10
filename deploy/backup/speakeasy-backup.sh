#!/bin/sh
# Sicherung und Wiederherstellung von OpenSpeakeasy (Test T13).
#
#   speakeasy-backup.sh sichern  ZIELORDNER
#   speakeasy-backup.sh zurueck  SICHERUNGSORDNER
#
# Gesichert wird ALLES, was zusammengehört (Datenbank, Datenverzeichnis mit identity.json und Anhängen):
# Eine Sicherung der Datenbank allein enthält keine Dateien, eine des Verzeichnisses allein keine Zuordnung.
#
# Einstellungen kommen aus der Umgebung, nicht aus dem Skript (Adressregel):
#   SPEAKEASY_DATABASE_URL   Datenbank; LEER lassen, wenn speakeasyd eine eigene PostgreSQL-Instanz betreibt
#                         (ADR 0011) - das Skript verbindet sich dann selbst über den Unix-Socket
#   SPEAKEASY_DATA_DIR       Datenverzeichnis (Pflicht, wie beim Server)
#   SPEAKEASY_BACKUP_KEEP    wie viele Sicherungen bleiben (Standard 14, nur bei „sichern“)
#   SPEAKEASY_PGBIN / PGBIN  Ordner mit initdb, pg_ctl, pg_dump, pg_restore, psql (Standard: aus dem Suchpfad)
#
# Verwaltete Datenbank (ADR 0011, Scheibe 1): Ist SPEAKEASY_DATABASE_URL leer, verbindet sich das Skript über
# den Unix-Socket, den speakeasyd zuletzt verwendet hat (Datei <SPEAKEASY_DATA_DIR>/pg/socket_dir, von speakeasyd
# beim Start geschrieben). Lief speakeasyd noch nie, gibt es diese Datei nicht - dann zuerst den Server einmal
# starten (er richtet die Datenbank beim ersten Start ein) und danach sichern. Die rohen PostgreSQL-Dateien
# (<SPEAKEASY_DATA_DIR>/pg/data) werden NICHT mit `tar` gesichert (das übernimmt pg_dump sauber und portabel);
# eine Wiederherstellung baut bei einer verwalteten Datenbank eine FRISCHE eigene Instanz auf.
#
# Die Sicherung enthält den privaten Signaturschlüssel des Servers und alle Nachrichten im Klartext:
# Lege sie nur dort ab, wo nur der Betreiber lesen darf. Das Skript setzt die Rechte 0700/0600.
set -eu
umask 077

fehler() { echo "speakeasy-backup: $*" >&2; exit 2; }
[ -n "${SPEAKEASY_DATA_DIR:-}" ] || fehler "SPEAKEASY_DATA_DIR fehlt"
PGBIN=${SPEAKEASY_PGBIN:-${PGBIN:-}}
pgb() { if [ -n "$PGBIN" ]; then echo "$PGBIN/$1"; else echo "$1"; fi; }
for p in pg_dump pg_restore psql; do command -v "$(pgb $p)" >/dev/null 2>&1 || fehler "$p nicht gefunden (SPEAKEASY_PGBIN/PGBIN setzen)"; done

export PGCONNECT_TIMEOUT=15

modus=${1:-}

# Verwaltete Datenbank: keine SPEAKEASY_DATABASE_URL gesetzt -> Socket-Pfad verwenden, den speakeasyd zuletzt
# benutzt hat (Datei <SPEAKEASY_DATA_DIR>/pg/socket_dir, von speakeasyd beim Start geschrieben). Fester Benutzer
# "speakeasy", keine Authentifizierung nötig (nur über den Socket erreichbar, siehe ADR 0011).
#   - Beim SICHERN muss die Instanz schon existieren (speakeasyd lief mindestens einmal). Läuft sie gerade
#     nicht (Server gestoppt), startet dieses Skript sie kurz selbst und beendet sie am Ende wieder -
#     genauso, wie `speakeasyd invite` es für Admin-Befehle tut.
#   - Beim ZURUECK gibt es noch KEINE Instanz (das Zieldatenverzeichnis muss leer sein); das Skript baut
#     sie dort unten im entsprechenden Zweig selbst frisch auf (initdb), bevor es etwas wiederherstellt.
verwaltet=0
eigene_pg_gestartet=0
pgdata="$SPEAKEASY_DATA_DIR/pg/data"
aufraeumen_eigene_pg() {
  if [ "$eigene_pg_gestartet" = "1" ]; then
    "$(pgb pg_ctl)" -D "$pgdata" -m fast stop >/dev/null 2>&1 || true
  fi
}
if [ -z "${SPEAKEASY_DATABASE_URL:-}" ]; then
  verwaltet=1
  if [ "$modus" = "sichern" ]; then
    sockdatei="$SPEAKEASY_DATA_DIR/pg/socket_dir"
    [ -f "$sockdatei" ] || fehler "SPEAKEASY_DATABASE_URL ist leer (verwaltete Datenbank, ADR 0011), aber $sockdatei fehlt. Starte speakeasyd einmal (es richtet die Datenbank beim ersten Start ein), dann sichern."
    sockdir=$(head -n1 "$sockdatei")
    [ -n "$sockdir" ] || fehler "$sockdatei ist leer"
    SPEAKEASY_DATABASE_URL="postgres://speakeasy@/speakeasy?host=$sockdir"
    if ! "$(pgb pg_ctl)" -D "$pgdata" status >/dev/null 2>&1; then
      command -v "$(pgb pg_ctl)" >/dev/null 2>&1 || fehler "pg_ctl nicht gefunden (SPEAKEASY_PGBIN/PGBIN setzen)"
      mkdir -p "$sockdir"; chmod 700 "$sockdir"
      "$(pgb pg_ctl)" -D "$pgdata" -l "$SPEAKEASY_DATA_DIR/pg/server.log" -w -o "-c listen_addresses='' -c unix_socket_directories='$sockdir'" start >/dev/null \
        || fehler "die verwaltete PostgreSQL-Instanz ließ sich nicht kurz starten (Protokoll: $SPEAKEASY_DATA_DIR/pg/server.log)"
      eigene_pg_gestartet=1
    fi
  fi
  # Im Modus "zurueck" wird SPEAKEASY_DATABASE_URL erst im entsprechenden Zweig gesetzt, nachdem die frische
  # Instanz aufgebaut wurde; db_url (unten) wäre vorher ohnehin nur ein Platzhalter.
fi

# Das Passwort der Datenbank gehört nicht in die Argumente der PostgreSQL-Programme: Jeder Benutzer des Rechners sähe
# es mit `ps`. Steht es in der URL (postgres://<benutzer>:<passwort>@<adresse>/<datenbank>), nimmt das Skript es heraus und gibt
# es über PGPASSWORD weiter (die Umgebung eines Prozesses ist nur für ihn und den Besitzer lesbar). Das Passwort in
# der URL steht prozent-kodiert (zum Beispiel %40 für @); das Skript dekodiert es.
# Grenze: Nur die URL-Form wird umgeschrieben. Steht das Passwort als `password=…` im Suchteil oder in der
# Schlüssel=Wert-Schreibweise, warnt das Skript und das Passwort bleibt sichtbar: Dann PGPASSWORD selbst setzen.
umschreiben_db_url() {
  db_url=$SPEAKEASY_DATABASE_URL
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
  *password=*) echo "speakeasy-backup: Warnung: Das Passwort steht in den Argumenten der PostgreSQL-Programme und ist mit ps sichtbar. Setze PGPASSWORD und lass es in SPEAKEASY_DATABASE_URL weg." >&2 ;;
  esac
}
if [ -n "${SPEAKEASY_DATABASE_URL:-}" ]; then umschreiben_db_url; fi

case "$modus" in
sichern)
  ziel=${2:-}; [ -n "$ziel" ] || fehler "Aufruf: $0 sichern ZIELORDNER"
  keep=${SPEAKEASY_BACKUP_KEEP:-14}
  case "$keep" in ''|*[!0-9]*) fehler "SPEAKEASY_BACKUP_KEEP muss eine Zahl sein";; esac
  [ "$keep" -ge 1 ] || fehler "SPEAKEASY_BACKUP_KEEP muss mindestens 1 sein"
  [ -d "$SPEAKEASY_DATA_DIR" ] || fehler "Datenverzeichnis $SPEAKEASY_DATA_DIR gibt es nicht"
  mkdir -p "$ziel"
  # Das Ziel darf nicht im Datenverzeichnis liegen, sonst landet jede alte Sicherung in der nächsten
  # (Sicherheitsreview 2026-12-10). Echte Pfade vergleichen (Symlinks aufgelöst).
  echt_ziel=$(realpath "$ziel"); echt_daten=$(realpath "$SPEAKEASY_DATA_DIR")
  case "$echt_ziel/" in "$echt_daten"/*) fehler "Zielordner $ziel liegt im Datenverzeichnis $SPEAKEASY_DATA_DIR; bitte einen Ordner außerhalb wählen (z. B. /var/backups/speakeasy)";; esac
  # Es läuft immer nur eine Sicherung je Zielordner. Wer zweimal gleichzeitig startet (zum Beispiel löst ein
  # Zeitgeber doppelt aus), wartet, bis die erste fertig ist. Ohne diese Sperre geraten gleichzeitige Läufe an
  # denselben Namen und räumen sich gegenseitig die Arbeitsordner weg (das trat im Test auf).
  command -v flock >/dev/null 2>&1 || fehler "flock nicht gefunden (Paket util-linux)"
  exec 9>"$ziel/.sperre"
  # Eine hängende Sicherung soll nicht alle folgenden für immer blockieren: Nach SPEAKEASY_BACKUP_LOCK_WAIT Sekunden
  # (Standard 7200) gibt die wartende auf und meldet es.
  flock -w "${SPEAKEASY_BACKUP_LOCK_WAIT:-7200}" 9 || fehler "Eine andere Sicherung läuft zu lange (Sperre $ziel/.sperre nicht frei geworden)"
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
  # kann das Skript nicht aufräumen; das erledigt der nächste Lauf (siehe oben). Eine selbst gestartete
  # verwaltete PostgreSQL-Instanz (siehe oben) wird in jedem Fall mit beendet.
  trap 'rm -rf "$tmp"; aufraeumen_eigene_pg' EXIT
  trap 'exit 1' INT TERM
  mkdir "$tmp"
  "$(pgb pg_dump)" --format=custom --no-owner --no-privileges --dbname="$db_url" --file="$tmp/datenbank.dump"
  # Datenverzeichnis: tar mit den Dateien ohne führenden Pfad. Bei einer verwalteten Datenbank (ADR 0011)
  # wird der Ordner pg/ (Rohdateien des PostgreSQL-Clusters) AUSGESCHLOSSEN: Diese Dateien sind an die
  # genaue PostgreSQL-Version gebunden und werden schon vollständig und portabel über pg_dump gesichert;
  # eine Wiederherstellung baut bei einer verwalteten Datenbank immer eine FRISCHE eigene Instanz auf.
  # Der Ordner tls/ (eigene Zertifizierungsstelle, SPEAKEASY_TLS=self, ADR 0011 Scheibe 3 Teil A) wird
  # dagegen NICHT ausgeschlossen und landet darum mit in diesem tar: ca.key ist ebenso ein Geheimnis wie
  # der private Signaturschlüssel in der Datenbank (siehe Dateikopf) und muss mitgesichert werden, sonst
  # verlangt jeder Browser nach einer Wiederherstellung die Vertrauens-Warnung erneut (neue Stelle, neuer
  # Fingerabdruck).
  tar_ausschluss=""
  [ "$verwaltet" = "1" ] && tar_ausschluss="--exclude=./pg"
  # GNU tar endet mit 1, wenn sich eine Datei während des Lesens geändert hat (zum Beispiel ein Upload). Dann
  # versucht das Skript es bis zu dreimal; jeder andere Fehler (Code 2, voller Datenträger) bricht sofort ab.
  versuch=0
  while :; do
    versuch=$((versuch + 1)); rc=0
    tar -C "$SPEAKEASY_DATA_DIR" $tar_ausschluss -cf "$tmp/daten.tar" . || rc=$?
    [ "$rc" -eq 0 ] && break
    [ "$rc" -eq 1 ] && [ "$versuch" -lt 3 ] || fehler "tar scheiterte (Code $rc) beim Sichern von $SPEAKEASY_DATA_DIR"
    echo "speakeasy-backup: Eine Datei hat sich beim Lesen geändert, neuer Versuch ($versuch von 3)." >&2
  done
  # Zustand für den Vergleich nach der Wiederherstellung: je Raum Zahl, letzte Position und eine Prüfsumme über
  # alle Ereignis-Kennungen (die Kennung ist der Hash der Ereignisse, ein Unterschied fiele also auf).
  "$(pgb psql)" "$db_url" -X -A -t -c "SELECT r.room_id, count(*), max(e.seq), md5(string_agg(e.event_id, ',' ORDER BY e.seq)) FROM events e JOIN rooms r ON r.id = e.room_pk GROUP BY r.room_id ORDER BY r.room_id" > "$tmp/verlauf.txt"
  # Prüfsummen, damit „zurueck“ eine beschädigte Sicherung erkennt (auch der Vergleichsstand ist geschützt).
  ( cd "$tmp" && sha256sum datenbank.dump daten.tar verlauf.txt > pruefsummen.txt )
  mv "$tmp" "$fin"
  trap 'aufraeumen_eigene_pg' EXIT
  trap - INT TERM
  aufraeumen_eigene_pg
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
  if [ -d "$SPEAKEASY_DATA_DIR" ] && [ -n "$(ls -A "$SPEAKEASY_DATA_DIR" 2>/dev/null)" ]; then fehler "Das Zieldatenverzeichnis $SPEAKEASY_DATA_DIR ist nicht leer."; fi

  if [ "$verwaltet" = "1" ]; then
    # Bei der verwalteten Datenbank liegt die Instanz IM Datenverzeichnis: Es muss hier angelegt werden.
    mkdir -p "$SPEAKEASY_DATA_DIR"; chmod 700 "$SPEAKEASY_DATA_DIR"
    # Verwaltete Datenbank (ADR 0011): Es gibt noch keine Instanz (SPEAKEASY_DATA_DIR war leer, siehe oben) -
    # das Skript baut sie selbst auf, genau wie speakeasyd es beim ersten eigenen Start täte (initdb, trust
    # nur über Unix-Socket, keine Passwörter), restored dann hinein und beendet sie danach wieder sauber:
    # Der nächste `speakeasyd`-Start findet eine fertige, zu seiner Version passende Instanz vor.
    pgsock="$SPEAKEASY_DATA_DIR/pg/s"
    for p in initdb pg_ctl createdb; do command -v "$(pgb $p)" >/dev/null 2>&1 || fehler "$p nicht gefunden (SPEAKEASY_PGBIN/PGBIN setzen)"; done
    sockpath_len=$(printf '%s' "$pgsock/.s.PGSQL.5432" | wc -c)
    [ "$sockpath_len" -le 107 ] || fehler "Socket-Pfad $pgsock wäre zu lang ($sockpath_len Byte, PostgreSQL erlaubt 107). Ein kürzeres SPEAKEASY_DATA_DIR verwenden."
    mkdir -p "$(dirname "$pgdata")"
    "$(pgb initdb)" -D "$pgdata" -U speakeasy --auth=trust -E UTF8 --locale=C.UTF-8 >/dev/null \
      || "$(pgb initdb)" -D "$pgdata" -U speakeasy --auth=trust -E UTF8 --locale=C >/dev/null \
      || fehler "initdb fehlgeschlagen"
    mkdir -p "$pgsock"; chmod 700 "$pgsock"
    "$(pgb pg_ctl)" -D "$pgdata" -l "$SPEAKEASY_DATA_DIR/pg/server.log" -w -o "-c listen_addresses='' -c unix_socket_directories='$pgsock'" start >/dev/null \
      || fehler "PostgreSQL-Start für die Wiederherstellung fehlgeschlagen (Protokoll: $SPEAKEASY_DATA_DIR/pg/server.log)"
    eigene_pg_gestartet=1
    trap 'aufraeumen_eigene_pg' EXIT
    "$(pgb createdb)" -h "$pgsock" -U speakeasy speakeasy
    SPEAKEASY_DATABASE_URL="postgres://speakeasy@/speakeasy?host=$pgsock"
    db_url=$SPEAKEASY_DATABASE_URL
  fi

  # Nie über vorhandene Daten schreiben: Wiederherstellen geht nur auf eine frische, leere Instanz.
  # Gezählt wird alles Eigene in ALLEN Schemata (Tabellen, Sichten, Folgen) und jedes Schema außer public.
  n=$("$(pgb psql)" "$db_url" -X -A -t -c "SELECT (SELECT count(*) FROM pg_class c JOIN pg_namespace s ON s.oid = c.relnamespace WHERE s.nspname NOT IN ('pg_catalog', 'information_schema') AND s.nspname NOT LIKE 'pg_toast%' AND s.nspname NOT LIKE 'pg_temp%' AND c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f')) + (SELECT count(*) FROM pg_namespace WHERE nspname NOT IN ('public', 'pg_catalog', 'information_schema') AND nspname NOT LIKE 'pg_%')")
  [ "$n" = "0" ] || fehler "Die Zieldatenbank ist nicht leer ($n Tabellen, Sichten, Folgen oder Schemata). Nimm eine frische Datenbank."
  # Fremde Datenbank: Das Datenverzeichnis erst anlegen, nachdem die Datenbank als leer geprüft ist (T13: eine
  # abgelehnte Wiederherstellung hinterlässt nichts).
  mkdir -p "$SPEAKEASY_DATA_DIR"; chmod 700 "$SPEAKEASY_DATA_DIR"
  "$(pgb pg_restore)" --no-owner --no-privileges --single-transaction --dbname="$db_url" "$von/datenbank.dump"
  tar -C "$SPEAKEASY_DATA_DIR" -xf "$von/daten.tar"
  # Vergleichsstand: Die Datenbank hält denselben Verlauf wie zum Zeitpunkt der Sicherung. Eine Abweichung ist eine
  # Warnung und kein Abbruch: Der Stand wird kurz NACH dem Dump erhoben, eine Nachricht dazwischen würde ihn ändern.
  jetzt=$("$(pgb psql)" "$db_url" -X -A -t -c "SELECT r.room_id, count(*), max(e.seq), md5(string_agg(e.event_id, ',' ORDER BY e.seq)) FROM events e JOIN rooms r ON r.id = e.room_pk GROUP BY r.room_id ORDER BY r.room_id")
  if [ "$jetzt" != "$(cat "$von/verlauf.txt")" ]; then
    echo "speakeasy-backup: Warnung: Der Verlauf der wiederhergestellten Datenbank weicht von verlauf.txt ab (kamen während der Sicherung Nachrichten hinzu?). Prüfe die Räume." >&2
  fi
  if [ "$verwaltet" = "1" ]; then
    "$(pgb pg_ctl)" -D "$pgdata" -m fast -w stop >/dev/null
    eigene_pg_gestartet=0
    echo "wiederhergestellt: eigene PostgreSQL-Instanz in $SPEAKEASY_DATA_DIR/pg und $SPEAKEASY_DATA_DIR (als nächstes speakeasyd normal starten)"
  else
    echo "wiederhergestellt: Datenbank und $SPEAKEASY_DATA_DIR"
  fi
  ;;
*)
  fehler "Aufruf: $0 sichern ZIELORDNER | zurueck SICHERUNGSORDNER"
  ;;
esac
