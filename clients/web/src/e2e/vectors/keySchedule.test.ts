// Offizielle MLS-WG-Testvektoren "key-schedule" (test-vectors/key-schedule.json), nur Ciphersuite 1.
// Datei wird zur Laufzeit von tools/mls-vectors/fetch.sh geladen (siehe cryptoBasics.test.ts für die
// Begründung und loadVector.ts für den Mechanismus).
//
// ts-mls 2.0.0 exportiert initializeEpoch/deriveKeySchedule/initializeKeySchedule (die komplette
// InitSecret → EpochSecrets-Kette, die diese Vektoren eigentlich prüfen) nicht öffentlich. Öffentlich
// erreichbar sind nur mlsExporter() und die rohe HPKE-Schicht (impl.hpke.deriveKeyPair/exportPublicKey)
// — genau damit lassen sich zwei der im Vektor genannten Werte je Epoche wirklich nachrechnen:
// exporter_secret → exporter.secret (über mlsExporter) und external_secret → external_pub (über
// HPKE.DeriveKeyPair). Der Rest der Kette (init_secret, joiner_secret, sender_data_secret, …) bleibt
// it.skip, weil die dafür nötige Funktion intern ist.
import { expect, it } from "vitest";
import { defaultCryptoProvider, mlsExporter } from "ts-mls";
import { bytesToHex, hexToBytes } from "@noble/ciphers/utils.js";
import { describeWithVectorFile } from "./loadVector";

interface Exporter {
  context: string;
  label: string;
  length: number;
  secret: string;
}
interface Epoch {
  commit_secret: string;
  confirmation_key: string;
  confirmed_transcript_hash: string;
  encryption_secret: string;
  epoch_authenticator: string;
  exporter: Exporter;
  exporter_secret: string;
  external_pub: string;
  external_secret: string;
  group_context: string;
  init_secret: string;
  joiner_secret: string;
  membership_key: string;
  psk_secret: string;
  resumption_psk: string;
  sender_data_secret: string;
  tree_hash: string;
  welcome_secret: string;
}
interface KeyScheduleVector {
  cipher_suite: number;
  group_id: string;
  initial_init_secret: string;
  epochs: Epoch[];
}

describeWithVectorFile<KeyScheduleVector[]>("MLS-WG-Testvektoren: key-schedule", "key-schedule.json", (all) => {
  const v = all.find((x) => x.cipher_suite === 1);
  if (v === undefined) throw new Error("kein Vektor für Ciphersuite 1 in key-schedule.json");

  it("Ciphersuite 1 ist tatsächlich enthalten, mit mindestens einer Epoche", () => {
    expect(v.epochs.length).toBeGreaterThan(0);
  });

  it(`external_pub stimmt für jede der ${v.epochs.length} Epochen (HPKE.DeriveKeyPair(external_secret))`, async () => {
    const impl = await defaultCryptoProvider.getCiphersuiteImpl(1);
    for (const epoch of v.epochs) {
      const { publicKey } = await impl.hpke.deriveKeyPair(hexToBytes(epoch.external_secret));
      const pubBytes = await impl.hpke.exportPublicKey(publicKey);
      expect(bytesToHex(new Uint8Array(pubBytes))).toBe(epoch.external_pub);
    }
  });

  it(`exporter.secret stimmt für jede der ${v.epochs.length} Epochen (mlsExporter(exporter_secret, label, context, length))`, async () => {
    const impl = await defaultCryptoProvider.getCiphersuiteImpl(1);
    for (const epoch of v.epochs) {
      const out = await mlsExporter(
        hexToBytes(epoch.exporter_secret),
        epoch.exporter.label,
        hexToBytes(epoch.exporter.context),
        epoch.exporter.length,
        impl,
      );
      expect(bytesToHex(out)).toBe(epoch.exporter.secret);
    }
  });

  it.skip(
    "vollständige Schlüsselplan-Kette (initial_init_secret -> je Epoche init_secret, joiner_secret, " +
      "welcome_secret, sender_data_secret, encryption_secret, exporter_secret, external_secret, " +
      "confirmation_key, membership_key, resumption_psk, epoch_authenticator) — initializeEpoch/" +
      "deriveKeySchedule/initializeKeySchedule sind in ts-mls 2.0.0 nicht öffentlich exportiert (nur " +
      "intern in keySchedule.ts), ebenso groupContextEncoder zum Nachbilden des GroupContext je Epoche",
    () => {},
  );
});
