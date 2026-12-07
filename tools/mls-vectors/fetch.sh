#!/usr/bin/env bash
# Lädt die offiziellen MLS-WG-Testvektoren (mlswg/mls-implementations, Ordner test-vectors/) von
# einem fest gepinnten Commit nach clients/web/.mls-vectors/ und prüft jede Datei gegen eine fest
# eingetragene SHA-256-Summe. Grund: Das Repository hat keine erkennbare Lizenzdatei (GitHub meldet
# "license": null; LICENSE, LICENSE.md, LICENSE.txt, NOTICE, COPYING liefern alle 404, Stand
# 2026-12-07), die Dateien dürfen deshalb laut CONTRIBUTING.md nicht ins Repo übernommen werden.
# Stattdessen werden sie nur zur Laufzeit geladen (lokal einmalig, in der CI bei jedem Lauf, siehe
# .github/workflows/check.yml), landen nie im Git-Verlauf und werden vor jeder Verwendung erneut
# gegen den Hash geprüft.
#
#   Aufrufen:  tools/mls-vectors/fetch.sh
#
# Bei abweichendem Hash bricht das Skript ab, ohne die Datei zu verwenden (ein verändertes oder
# falsch zugestelltes File wird nie stillschweigend akzeptiert).
set -euo pipefail

COMMIT=66e31c515528f7e69c4ad440fcedb733f4b0bf33
ZIEL="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)/clients/web/.mls-vectors"

fehler() { echo "fetch.sh: Fehler: $*" >&2; exit 1; }

command -v curl >/dev/null || fehler "curl wird gebraucht"
command -v sha256sum >/dev/null || fehler "sha256sum wird gebraucht"

mkdir -p "$ZIEL"

# Datei | erwartete SHA-256-Summe (ermittelt am 2026-12-07 gegen genau diesen Commit)
dateien="
crypto-basics.json      17cfcf89af9f51d0f2aa7af77f6f9ec99376a039214b6d42a6f11646b83e8c29
key-schedule.json       05aa9a68bd2538ace72d8c53375984cc728ef62220ebf314df675708546d97a7
message-protection.json f7c1ae62ce63c3003e526d539c99f2b1444f65ee0a487d3a5667d46867526c45
welcome.json             06be9d5c99817ef2545e4b15b8e73fd9b604685a8e55b59ca168eda98e236502
tree-validation.json    b66a432d93b520623f0640835ed43b9dfc95e116b8be081d81581d7c11e67a37
"

basis="https://raw.githubusercontent.com/mlswg/mls-implementations/$COMMIT/test-vectors"

echo "fetch.sh: lade MLS-WG-Testvektoren von Commit $COMMIT nach $ZIEL ..."
echo "$dateien" | while read -r name hash; do
	[ -n "$name" ] || continue
	ziel_datei="$ZIEL/$name"
	tmp="$ziel_datei.tmp"
	curl -fsSL -o "$tmp" "$basis/$name" || fehler "Download fehlgeschlagen: $name"
	ist=$(sha256sum "$tmp" | awk '{print $1}')
	if [ "$ist" != "$hash" ]; then
		rm -f "$tmp"
		fehler "Prüfsumme stimmt nicht für $name (erwartet $hash, erhalten $ist) – nichts wurde übernommen"
	fi
	mv -f "$tmp" "$ziel_datei"
	echo "fetch.sh: $name geladen und geprüft (sha256 $ist)"
done

echo "fetch.sh: fertig, alle 5 Dateien liegen geprüft in $ZIEL"
