# Testdaten: echte MLS-KeyPackages (M2 Scheibe 1)

Diese Dateien sind **eigene Testdaten**, einmalig erzeugt mit dem Spike `_work/m2/spike/`
(Node 22, `ts-mls` 2.0.0, MIT-Lizenz, siehe `THIRD_PARTY.md`). Es sind **keine** MLS-WG-Testvektoren
und kein Fremdcode — nur mit der öffentlichen API von `ts-mls` erzeugte Beispieldaten für die
Go-Tests von `internal/e2e`. Sie enthalten keine Geheimnisse, die der Server je zu sehen bekäme: Die
privaten Schlüssel (`*-priv.bin`) dienen ausschließlich dazu, dass Go-Tests selbst signierte
KeyPackages oder Gegenproben erzeugen können; der Server bekommt in echtem Betrieb nur öffentliche
Schlüssel und von Clients signierte KeyPackages.

## Dateien

- `device<N>.bin`: roher Ed25519-Public-Key (32 Byte), entspricht `device_key` im Vertrag und
  `signature_key` im `LeafNode` der zugehörigen KeyPackages.
- `device<N>-priv.bin`: roher Ed25519-Private-Key (32-Byte-Seed, kompatibel mit Go `crypto/ed25519`).
  Nur für Tests; nie an den Server gesendet.
- `device<N>-kp<M>.bin`: eine `MLSMessage` mit `wire_format = mls_key_package`, TLS-kodiert,
  Ciphersuite 0x0001, `signature_key` = `device<N>.bin`.
- `device<N>-kp-bad-suite.bin`: dieselbe Form, aber mit umgeschriebenem `cipher_suite`-Feld (0x0002
  statt 0x0001) — für den Negativtest „falsche Suite → 400 wrong_ciphersuite“.

## Erzeugung (nur einmalig von Hand nötig, Ergebnis ist Teil des Commits)

Node löst ESM-Importe (`import ... from "ts-mls"`) relativ zum Pfad der ausgeführten Datei auf, nicht
zum Arbeitsverzeichnis — `gen.mjs` muss also neben (oder mit `node_modules` erreichbar von) dem Ort
liegen, an dem `ts-mls` installiert ist. Einfachster Weg: Datei kurz nach `_work/m2/spike/` kopieren,
dort ausführen, Ausgabe landet per Pfad direkt wieder hier:

```sh
cp internal/e2e/testdata/gen.mjs _work/m2/spike/gen-testdata-tmp.mjs
cd _work/m2/spike
sed -i 's#join(dirname(fileURLToPath(import.meta.url)))#"<absoluter Pfad zu>/internal/e2e/testdata"#' gen-testdata-tmp.mjs
node gen-testdata-tmp.mjs
rm gen-testdata-tmp.mjs
```

`gen.mjs` braucht nichts außer dem, was im Spike schon installiert ist (keine neue Node-Abhängigkeit
im Projekt selbst; der Server (Go) hat ohnehin keine Laufzeit-Abhängigkeit zu `ts-mls`).
