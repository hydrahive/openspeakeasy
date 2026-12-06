#!/bin/sh
# Private Entwicklungs-Datenbank: eigene PostgreSQL-Instanz nur über einen Unix-Socket, ohne Netzwerkport.
# Sie ist von jeder anderen Datenbank auf dem Rechner getrennt. Nur für Tests und lokale Entwicklung.
#
#   tools/devdb/devdb.sh start     startet (legt beim ersten Mal an) und gibt die Verbindung aus
#   tools/devdb/devdb.sh stop      stoppt
#   tools/devdb/devdb.sh url       gibt SPEAKEASY_TEST_DATABASE_URL aus
#   tools/devdb/devdb.sh reset     löscht die Daten
#
# Ort: $SPEAKEASY_DEVDB_DIR, sonst ./_work/pg (liegt in .gitignore).
set -eu
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
BASE=${SPEAKEASY_DEVDB_DIR:-$ROOT/_work/pg}
DATA=$BASE/data
SOCK=$BASE/sock
PGBIN=${PGBIN:-$(ls -d /usr/lib/postgresql/*/bin 2>/dev/null | sort -V | tail -1)}
[ -x "$PGBIN/pg_ctl" ] || { echo "PostgreSQL-Programme nicht gefunden (PGBIN setzen)" >&2; exit 2; }
url() { printf 'postgres://speakeasy@/speakeasy_test?host=%s\n' "$SOCK"; }
case "${1:-}" in
  start)
    mkdir -p "$SOCK"
    if [ ! -d "$DATA" ]; then
      "$PGBIN/initdb" -D "$DATA" -U speakeasy --auth=trust -E UTF8 --locale=C.UTF-8 >/dev/null
    fi
    if ! "$PGBIN/pg_ctl" -D "$DATA" status >/dev/null 2>&1; then
      "$PGBIN/pg_ctl" -D "$DATA" -l "$BASE/server.log" -w -o "-c listen_addresses='' -c unix_socket_directories='$SOCK' -c fsync=off -c synchronous_commit=off -c full_page_writes=off" start >/dev/null
    fi
    "$PGBIN/psql" -h "$SOCK" -U speakeasy -d postgres -tAc "SELECT 1 FROM pg_database WHERE datname='speakeasy_test'" | grep -q 1 \
      || "$PGBIN/createdb" -h "$SOCK" -U speakeasy speakeasy_test
    url ;;
  stop)  [ -d "$DATA" ] && "$PGBIN/pg_ctl" -D "$DATA" -m fast stop >/dev/null 2>&1 || true ;;
  url)   url ;;
  reset) "$0" stop; rm -rf "$DATA" "$SOCK" ;;
  *) echo "Aufruf: $0 start|stop|url|reset" >&2; exit 2 ;;
esac
