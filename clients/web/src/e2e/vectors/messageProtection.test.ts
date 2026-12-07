// Offizielle MLS-WG-Testvektoren "message-protection" (test-vectors/message-protection.json), nur
// Ciphersuite 1. Datei wird zur Laufzeit von tools/mls-vectors/fetch.sh geladen (siehe
// cryptoBasics.test.ts für die Begründung).
//
// ts-mls 2.0.0 exportiert protect/unprotectPrivateMessage/protectApplicationData/protectProposal/
// protectPublicMessage/unprotectPublicMessage/createSecretTree (die eigentliche Verschlüsselung/
// Entschlüsselung dieser Nachrichten) nicht öffentlich. Öffentlich erreichbar ist aber der volle
// MLSMessage-Codec (mlsMessageDecoder/-Encoder): Jedes der fünf mitgelieferten Wire-Formate
// (proposal_pub/_priv, commit_pub/_priv, application_priv) lässt sich damit wirklich decodieren,
// dem richtigen Wireformat zuordnen und byte-genau wieder encodieren (Rundlauf). Das prüft den
// TLS-Codec der Nachrichtenhüllen; die AEAD-Entschlüsselung selbst bleibt it.skip.
import { expect, it } from "vitest";
import { mlsMessageDecoder, mlsMessageEncoder, encode, wireformats } from "ts-mls";
import { bytesToHex, hexToBytes } from "@noble/ciphers/utils.js";
import { describeWithVectorFile } from "./loadVector";

interface MessageProtectionVector {
  cipher_suite: number;
  group_id: string;
  epoch: number;
  tree_hash: string;
  confirmed_transcript_hash: string;
  signature_priv: string;
  signature_pub: string;
  encryption_secret: string;
  sender_data_secret: string;
  membership_key: string;
  proposal: string;
  proposal_priv: string;
  proposal_pub: string;
  commit: string;
  commit_priv: string;
  commit_pub: string;
  application: string;
  application_priv: string;
}

describeWithVectorFile<MessageProtectionVector[]>(
  "MLS-WG-Testvektoren: message-protection",
  "message-protection.json",
  (all) => {
    const v = all.find((x) => x.cipher_suite === 1);
    if (v === undefined) throw new Error("kein Vektor für Ciphersuite 1 in message-protection.json");

    it("Ciphersuite 1 ist tatsächlich enthalten (genau ein Eintrag)", () => {
      expect(all.filter((x) => x.cipher_suite === 1)).toHaveLength(1);
    });

    const felder: { feld: keyof MessageProtectionVector; wireformat: number }[] = [
      { feld: "proposal_pub", wireformat: wireformats.mls_public_message },
      { feld: "proposal_priv", wireformat: wireformats.mls_private_message },
      { feld: "commit_pub", wireformat: wireformats.mls_public_message },
      { feld: "commit_priv", wireformat: wireformats.mls_private_message },
      { feld: "application_priv", wireformat: wireformats.mls_private_message },
    ];

    it.each(felder)(
      "$feld: dekodiert mit dem richtigen Wireformat und encodiert wieder byte-genau zurück",
      ({ feld, wireformat }) => {
        const bytes = hexToBytes(v[feld] as string);
        const decoded = mlsMessageDecoder(bytes, 0);
        expect(decoded).toBeDefined();
        const [msg, consumed] = decoded!;
        expect(consumed).toBe(bytes.length);
        expect(msg.wireformat).toBe(wireformat);
        const reencoded = encode(mlsMessageEncoder, msg);
        expect(bytesToHex(reencoded)).toBe(v[feld] as string);
      },
    );

    it.skip(
      "proposal/commit/application entschlüsselt aus *_priv stimmt mit dem Klartextfeld überein — " +
        "unprotectPrivateMessage und createSecretTree sind in ts-mls 2.0.0 nicht öffentlich exportiert " +
        "(nur intern in messageProtection.ts/secretTree.ts)",
      () => {},
    );
    it.skip(
      "frisches protect()/unprotectPrivateMessage() mit demselben Secret-Tree ergibt wieder den " +
        "Originalinhalt (Hin- und Rückweg) — dieselbe Ursache: protect/protectApplicationData/" +
        "protectProposal sind nicht öffentlich exportiert",
      () => {},
    );
    it.skip(
      "eine mit membership_key signierte PublicMessage mit Anwendungsdaten wird abgelehnt " +
        "(UsageError) — protectPublicMessage ist nicht öffentlich exportiert",
      () => {},
    );
  },
);
