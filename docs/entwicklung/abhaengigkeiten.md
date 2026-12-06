---
titel: Abhängigkeiten von Dritten (T15)
zielgruppe: Entwickler
stand: aktuell
geprüft: 2026-12-05
seit: M1
---

# Abhängigkeiten von Dritten

Jede Abhängigkeit steht in [THIRD_PARTY.md](../../THIRD_PARTY.md) mit **Zweck** und **Lizenz**. Das gilt für Go-Module und für npm-Pakete, direkt und indirekt (Plan, Test T15).

## Die Regel

- **Go-Module sind erlaubt, Softwarepakete als eigener Dienst nicht.** So hat der Auftraggeber es am 2026-12-05 entschieden. Deshalb läuft der Medienserver als eigener Code auf dem Go-Modul Pion und nicht als fremder Dienst ([ADR 0010](../adr/0010-medienserver.md)).
- Eine neue Abhängigkeit gehört **im selben Commit** in `THIRD_PARTY.md`, mit der Lizenz, die du **an der Lizenzdatei im Quelltext** gelesen hast (im Modulcache `…/pkg/mod/<modul>@<version>/LICENSE`, bei npm in `node_modules/<paket>/package.json` und der Lizenzdatei). Nicht aus dem Gedächtnis und nicht von einer Webseite.
- Liegen zwei Lizenzdateien im Modul (bei Pion `MIT.txt` und `BSD-3-Clause.txt`), steht beides in der Liste.

## Das Prüfwerkzeug

```
go run ./tools/check-thirdparty        # auch: make thirdparty, und als Teil von make check
```

Es liest `go.mod` (jedes `require`, auch indirekte) und `clients/web/package.json` (`dependencies` und `devDependencies`) und vergleicht mit den Tabellen in `THIRD_PARTY.md`:

- **Fehlt** ein Modul oder Paket in der Liste, schlägt die Prüfung fehl.
- **Steht** ein Eintrag in der Liste, den es nicht mehr gibt, schlägt sie ebenfalls fehl (verwaister Eintrag).
- Der Abschnitt „Geplant“ wird nicht geprüft: Dort steht, was noch nicht eingebunden ist.

**Was das Werkzeug nicht prüft:** ob die eingetragene **Lizenz stimmt**. Das bleibt Handarbeit an der Lizenzdatei. Es prüft auch nicht die Abhängigkeiten der Abhängigkeiten bei npm (`package-lock.json`), sondern nur die in `package.json` genannten. Die Gegenproben stehen in `tools/check-thirdparty/check_test.go`: Ein absichtlich gestrichener Eintrag muss gefunden werden.

## Mitgelieferte Programme (Linux-Archiv)

Seit dem Linux-Archiv (`deploy/archiv/`, [ADR 0011](../adr/0011-installation.md), Scheibe 4, Teil A) bringt das Projekt zusätzlich ein fertig übersetztes **Fremdprogramm** mit (PostgreSQL), statt es nur als Betriebsvoraussetzung zu nennen. Dafür gibt es in `THIRD_PARTY.md` den Abschnitt „Mitgelieferte Programme“ und in `deploy/archiv/POSTGRES_VERSION` eine einzeilige Datei mit der aktuell übersetzten Version (z. B. `18.7`), die die CI beim Bauen des Archivs verwendet.

`check-thirdparty` vergleicht **beide Angaben gegeneinander**:

- Steht in `THIRD_PARTY.md` eine PostgreSQL-Zeile, aber `deploy/archiv/POSTGRES_VERSION` fehlt oder ist leer (oder umgekehrt), ist das ein Fehler.
- Weichen die beiden Versionsangaben voneinander ab, ist das ebenfalls ein Fehler.
- Fehlen beide (kein Linux-Archiv-Eintrag und keine `POSTGRES_VERSION`-Datei), ist das **kein** Fehler.

So kann die Version des mitgelieferten PostgreSQL nicht unbemerkt auseinanderlaufen: Wer die eine Stelle ändert, muss die andere im selben Schritt mitändern, sonst schlägt die Prüfung fehl.

## Offen

Ob die gebündelte Datei `internal/webui/dist/assets/*.js` die Lizenzhinweise von React enthält, ist **nicht geprüft**.
