// Offizielle MLS-WG-Testvektoren "tree-validation" (test-vectors/tree-validation.json), nur
// Ciphersuite 1 (14 Bäume). Datei wird zur Laufzeit von tools/mls-vectors/fetch.sh geladen (siehe
// cryptoBasics.test.ts für die Begründung).
//
// Das Feld `tree` ist ein TLS-serialisierter RatchetTree (dieselbe Form wie die ratchet_tree-
// Extension). ts-mls 2.0.0 exportiert dafür keinen öffentlichen Decoder (ratchetTreeDecoder ist
// intern in ratchetTree.ts) und auch keine der Prüffunktionen, die dieser Vektor eigentlich
// verlangt: resolution(), treeHash(), verifyLeafNodeSignature(), verifyParentHashes() sind alle
// nicht öffentlich exportiert (siehe node_modules/ts-mls/dist/src/index.d.ts). Ohne einen
// öffentlichen Weg, den Baum überhaupt zu decodieren, bleibt die gesamte Suite it.skip — ein
// Nachbau des TLS-Codecs für RatchetTree im Testcode wäre kein Test von ts-mls mehr, sondern
// eigener (unveröffentlichter) Code, der zusätzlich gegen die Vektoren verifiziert werden müsste.
//
// Was sich trotzdem ohne ts-mls prüfen lässt: Die geladene Datei hat die erwartete Form (hex-Strings,
// zueinander passende Längen von resolutions/tree_hashes). Das ist kein MLS-Funktionstest, aber ein
// Beleg, dass die Datei wirklich geladen und nicht beschädigt oder leer ist.
import { expect, it } from "vitest";
import { hexToBytes } from "@noble/ciphers/utils.js";
import { describeWithVectorFile } from "./loadVector";

interface TreeValidationVector {
  cipher_suite: number;
  tree: string;
  group_id: string;
  tree_hashes: string[];
  resolutions: number[][];
}

describeWithVectorFile<TreeValidationVector[]>("MLS-WG-Testvektoren: tree-validation", "tree-validation.json", (all) => {
  const suite1 = all.filter((x) => x.cipher_suite === 1);

  it("enthält mehrere Bäume für Ciphersuite 1", () => {
    expect(suite1.length).toBeGreaterThan(0);
  });

  it.each(suite1.map((v, i) => [i, v] as const))(
    "Baum %i: tree ist gültiges Hex, tree_hashes passt in der Länge zu resolutions",
    (_i, v) => {
      expect(() => hexToBytes(v.tree)).not.toThrow();
      expect(hexToBytes(v.tree).length).toBeGreaterThan(0);
      expect(v.tree_hashes.length).toBe(v.resolutions.length);
      for (const h of v.tree_hashes) expect(() => hexToBytes(h)).not.toThrow();
    },
  );

  it.skip(
    "resolution(tree, i) == resolutions[i] für jeden Knoten — resolution() ist in ts-mls 2.0.0 nicht " +
      "öffentlich exportiert (nur intern in ratchetTree.ts), und es gibt keinen öffentlichen " +
      "ratchetTreeDecoder, um `tree` überhaupt zu decodieren",
    () => {},
  );
  it.skip(
    "treeHash(tree, i) == tree_hashes[i] für jeden Knoten — treeHash() ist in ts-mls 2.0.0 nicht " +
      "öffentlich exportiert (nur intern in treeHash.ts), dieselbe Decoder-Lücke wie oben",
    () => {},
  );
  it.skip(
    "verifyParentHashes(tree) == true und jede Blattsignatur ist mit group_id gültig " +
      "(verifyLeafNodeSignature) — beide Funktionen sind in ts-mls 2.0.0 nicht öffentlich exportiert " +
      "(parentHash.ts, leafNode.ts), dieselbe Decoder-Lücke wie oben",
    () => {},
  );
});
