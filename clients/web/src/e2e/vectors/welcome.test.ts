// Offizielle MLS-WG-Testvektoren "welcome" (test-vectors/welcome.json), nur Ciphersuite 1. Datei wird
// zur Laufzeit von tools/mls-vectors/fetch.sh geladen (siehe cryptoBasics.test.ts für die Begründung).
//
// ts-mls 2.0.0 exportiert decryptGroupSecrets/decryptGroupInfo/verifyGroupInfoSignature/
// verifyGroupInfoConfirmationTag (den eigentlichen Beitrittsschritt, den diese Vektoren prüfen)
// nicht öffentlich. Öffentlich erreichbar sind mlsMessageDecoder/-Encoder (für Welcome und
// KeyPackage) und makeKeyPackageRef — damit lässt sich wirklich prüfen, dass die Welcome-Nachricht
// korrekt decodiert, dass ihr `secrets`-Eintrag über den vom KeyPackage abgeleiteten
// KeyPackageRef gefunden wird (genau der erste Verifikationsschritt im Vertrag des MLS-WG-Formats)
// und dass die Nachricht byte-genau wieder encodiert. Das eigentliche Entschlüsseln der Gruppeninfo
// und die Signatur-/Tag-Prüfung bleiben it.skip.
import { expect, it } from "vitest";
import { defaultCryptoProvider, makeKeyPackageRef, mlsMessageDecoder, mlsMessageEncoder, encode, wireformats } from "ts-mls";
import { bytesToHex, hexToBytes } from "@noble/ciphers/utils.js";
import { describeWithVectorFile } from "./loadVector";

interface WelcomeVector {
  cipher_suite: number;
  init_priv: string;
  signer_pub: string;
  key_package: string;
  welcome: string;
}

function bytesEqual(a: Uint8Array, b: Uint8Array): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
  return true;
}

describeWithVectorFile<WelcomeVector[]>("MLS-WG-Testvektoren: welcome", "welcome.json", (all) => {
  const v = all.find((x) => x.cipher_suite === 1);
  if (v === undefined) throw new Error("kein Vektor für Ciphersuite 1 in welcome.json");

  it("Ciphersuite 1 ist tatsächlich enthalten (genau ein Eintrag)", () => {
    expect(all.filter((x) => x.cipher_suite === 1)).toHaveLength(1);
  });

  it("welcome dekodiert als MLSMessage(Welcome) und encodiert wieder byte-genau zurück", () => {
    const decoded = mlsMessageDecoder(hexToBytes(v.welcome), 0);
    expect(decoded).toBeDefined();
    const [msg, consumed] = decoded!;
    expect(consumed).toBe(hexToBytes(v.welcome).length);
    expect(msg.wireformat).toBe(wireformats.mls_welcome);
    expect(bytesToHex(encode(mlsMessageEncoder, msg))).toBe(v.welcome);
  });

  it("key_package dekodiert als MLSMessage(KeyPackage)", () => {
    const decoded = mlsMessageDecoder(hexToBytes(v.key_package), 0);
    expect(decoded).toBeDefined();
    const [msg] = decoded!;
    expect(msg.wireformat).toBe(wireformats.mls_key_package);
  });

  it("die KeyPackageRef des key_package findet genau einen Eintrag in welcome.secrets", async () => {
    const impl = await defaultCryptoProvider.getCiphersuiteImpl(1);
    const [kpMsg] = mlsMessageDecoder(hexToBytes(v.key_package), 0)!;
    if (kpMsg.wireformat !== wireformats.mls_key_package) throw new Error("kein KeyPackage");
    const [welcomeMsg] = mlsMessageDecoder(hexToBytes(v.welcome), 0)!;
    if (welcomeMsg.wireformat !== wireformats.mls_welcome) throw new Error("kein Welcome");

    const ref = await makeKeyPackageRef(kpMsg.keyPackage, impl.hash);
    const treffer = welcomeMsg.welcome.secrets.filter((s) => bytesEqual(s.newMember, ref));
    expect(treffer).toHaveLength(1);
  });

  it.skip(
    "die verschlüsselten Gruppengeheimnisse (EncryptedGroupSecrets) lassen sich mit init_priv " +
      "entschlüsseln, daraus die GroupInfo entschlüsseln, deren confirmation_tag und Signatur " +
      "(mit signer_pub) sind gültig — decryptGroupSecrets/decryptGroupInfo/verifyGroupInfoSignature/" +
      "verifyGroupInfoConfirmationTag sind in ts-mls 2.0.0 nicht öffentlich exportiert (nur intern in " +
      "welcome.ts/groupInfo.ts)",
    () => {},
  );
});
