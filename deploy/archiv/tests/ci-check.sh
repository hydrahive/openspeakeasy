#!/bin/bash
# Prüft das Linux-Archiv in einem fremden System (läuft in der CI in Containern verschiedener Verteilungen,
# als normaler Benutzer, ohne Netz nach außen). Aufruf: ci-check.sh <ordner-mit-archiv>
# Belegt: Archiv entpackt sich, SHA256SUMS stimmen, das mitgelieferte PostgreSQL startet, speakeasyd richtet
# damit seine eigene Datenbank ein und beantwortet /healthz. Kein curl nötig (bash /dev/tcp).
set -euo pipefail
src=$1
work=$(mktemp -d /tmp/ac.XXXX)
cd "$work"
tar xzf "$src"/openspeakeasy-*-linux-amd64.tar.gz
cd openspeakeasy-*-linux-amd64
echo "== Prüfsummen"; sha256sum -c SHA256SUMS --quiet
echo "== System"; (grep -E '^(PRETTY_NAME)=' /etc/os-release || true); ldd --version 2>&1 | head -1 || true
echo "== PostgreSQL"; ./pgsql/bin/postgres --version
./speakeasyd -version

data=/tmp/d$$
port=18080
env -i PATH=/usr/bin:/bin HOME=/tmp \
  SPEAKEASY_SERVER_NAME=archiv.example.org SPEAKEASY_DATA_DIR="$data" \
  SPEAKEASY_LISTEN=127.0.0.1:$port SPEAKEASY_ALLOW_INSECURE_HTTP=true \
  SPEAKEASY_MEDIA_PORT=17881 SPEAKEASY_MEDIA_ALLOW_LOOPBACK=true \
  ./speakeasyd > "$work/log" 2>&1 &
pid=$!
ok=""
for i in $(seq 1 120); do
  if ! kill -0 $pid 2>/dev/null; then break; fi
  if { exec 3<>/dev/tcp/127.0.0.1/$port; } 2>/dev/null; then
    printf 'GET /healthz HTTP/1.0\r\nHost: archiv.example.org\r\n\r\n' >&3
    if grep -q '"status":"ok"' <&3; then ok=1; exec 3>&-; break; fi
    exec 3>&-
  fi
  sleep 0.5
done
kill -TERM $pid 2>/dev/null || true
for i in $(seq 1 60); do kill -0 $pid 2>/dev/null || break; sleep 0.5; done
echo "== Protokoll (Auszug)"; grep -E 'PostgreSQL|pgbin|Start|level=ERROR' "$work/log" | cut -c1-220 || true
if [ -z "$ok" ]; then echo "FEHLER: /healthz nicht erreicht"; cat "$work/log"; exit 1; fi
grep -q "$(pwd)/pgsql/bin" "$work/log" || { echo "FEHLER: Der Server hat nicht das mitgelieferte PostgreSQL benutzt"; exit 1; }
# Ohne pgrep (nicht in jedem Abbild): postmaster.pid verschwindet beim sauberen Ende.
if [ -e "$data/pg/data/postmaster.pid" ]; then echo "FEHLER: PostgreSQL läuft nach dem Beenden weiter"; exit 1; fi
echo "OK: Archiv läuft auf diesem System"
