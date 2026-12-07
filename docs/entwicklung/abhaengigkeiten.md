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

## Offen

- **Ab M2 (ADR 0016):** `ts-mls` 2.0.0 braucht außer `@hpke/core` auch `@noble/hashes` und `@noble/ciphers`. Ohne `@noble/hashes` scheitert schon der Import, obwohl das README es für Ciphersuite 1 nicht nennt. Alle exakt pinnen (ohne `^`) und in `THIRD_PARTY.md` unter npm-Pakete übernehmen, sobald sie in `package.json` stehen.

Ob die gebündelte Datei `internal/webui/dist/assets/*.js` die Lizenzhinweise von React enthält, ist **nicht geprüft**.
