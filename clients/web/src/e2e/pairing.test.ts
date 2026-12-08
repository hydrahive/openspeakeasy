// Prüft pairing.ts gegen den Go-Prüfwert (Vertrag M2 S6 Abschnitt 3, "Prüfwert") und per Rundlauf.
// internal/e2e/testdata/pairing-vector.json ist mit Go crypto/hpke erzeugt; "HPKE ist zufällig (enc);
// der Prüfwert prüft deshalb Öffnen, nicht Versiegeln" — das Versiegeln selbst läuft hier nur im Rundlauf.

import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { fromBase64Url, toBase64Url } from "./base64url";
import { generatePairingKeyPair, openAccountKey, openAccountKeyChecked, pairingInfo, publicKeyFromSeed, sealAccountKey } from "./pairing";
import { E2EError } from "./errors";

interface PairingVector {
  account_key: string;
  account_seed_hex: string;
  device_id: string;
  info_hex: string;
  pairing_key: string;
  pairing_private_hex: string;
  sealed_account_key: string;
  user_id: string;
}

function fromHex(s: string): Uint8Array {
  const out = new Uint8Array(s.length / 2);
  for (let i = 0; i < out.length; i++) out[i] = parseInt(s.slice(i * 2, i * 2 + 2), 16);
  return out;
}

const vectorPath = resolve(dirname(fileURLToPath(import.meta.url)), "../../../../internal/e2e/testdata/pairing-vector.json");
const vector = JSON.parse(readFileSync(vectorPath, "utf8")) as PairingVector;

describe("pairing.ts: Prüfwert internal/e2e/testdata/pairing-vector.json (Go crypto/hpke)", () => {
  it("öffnet den Go-Prüfwert und liefert exakt den erwarteten 32-Byte-Seed", async () => {
    const seed = await openAccountKey(fromHex(vector.pairing_private_hex), fromHex(vector.info_hex), fromBase64Url(vector.sealed_account_key));
    expect(seed.length).toBe(32);
    expect(Buffer.from(seed).toString("hex")).toBe(vector.account_seed_hex);
  });

  it("der aus dem Prüfwert-Seed abgeleitete öffentliche Schlüssel ist der account_key des Prüfwerts", async () => {
    const seed = fromHex(vector.account_seed_hex);
    const derived = await publicKeyFromSeed(seed);
    expect(toBase64Url(derived)).toBe(vector.account_key);
  });

  it("openAccountKeyChecked akzeptiert den Prüfwert mit dem richtigen account_key", async () => {
    const seed = await openAccountKeyChecked(fromHex(vector.pairing_private_hex), fromHex(vector.info_hex), fromBase64Url(vector.sealed_account_key), fromBase64Url(vector.account_key));
    expect(Buffer.from(seed).toString("hex")).toBe(vector.account_seed_hex);
  });

  it("pairingInfo baut exakt das info_hex aus dem Prüfwert (device_id des Prüfwerts, user_id des Prüfwerts)", () => {
    const info = pairingInfo(fromBase64Url(vector.device_id), vector.user_id);
    expect(Buffer.from(info).toString("hex")).toBe(vector.info_hex);
  });

  it("falscher account_key beim Öffnen -> E2EError (Vertrag: 'sonst verwerfen und Fehler anzeigen')", async () => {
    const falscherAccountKey = new Uint8Array(32).fill(9); // irgendein anderer 32-Byte-Schlüssel
    await expect(openAccountKeyChecked(fromHex(vector.pairing_private_hex), fromHex(vector.info_hex), fromBase64Url(vector.sealed_account_key), falscherAccountKey)).rejects.toMatchObject({
      code: "account_key_changed",
    });
  });
});

describe("pairing.ts: Rundlauf (Versiegeln ist zufällig, darum kein fester Prüfwert fürs Siegel selbst)", () => {
  it("sealAccountKey -> openAccountKey liefert denselben Seed zurück", async () => {
    const n = await generatePairingKeyPair();
    const deviceId = crypto.getRandomValues(new Uint8Array(16));
    const userId = "@test:example.org";
    const info = pairingInfo(deviceId, userId);
    const seed = crypto.getRandomValues(new Uint8Array(32));

    const sealed = await sealAccountKey(n.publicKey, info, seed);
    expect(sealed.length).toBe(80); // enc (32) ‖ Chiffrat (32 + 16)

    const opened = await openAccountKey(n.privateKey, info, sealed);
    expect(opened).toEqual(seed);
  });

  it("sealAccountKey -> openAccountKeyChecked mit dem passenden account_key gelingt im Rundlauf", async () => {
    const n = await generatePairingKeyPair();
    const deviceId = crypto.getRandomValues(new Uint8Array(16));
    const userId = "@test:example.org";
    const info = pairingInfo(deviceId, userId);
    const seed = crypto.getRandomValues(new Uint8Array(32));
    const accountKey = await publicKeyFromSeed(seed);

    const sealed = await sealAccountKey(n.publicKey, info, seed);
    const opened = await openAccountKeyChecked(n.privateKey, info, sealed, accountKey);
    expect(opened).toEqual(seed);
  });

  it("öffnet mit falschem privatem Kopplungsschlüssel -> E2EError (nicht lesbar)", async () => {
    const n = await generatePairingKeyPair();
    const other = await generatePairingKeyPair();
    const deviceId = crypto.getRandomValues(new Uint8Array(16));
    const info = pairingInfo(deviceId, "@test:example.org");
    const seed = crypto.getRandomValues(new Uint8Array(32));
    const sealed = await sealAccountKey(n.publicKey, info, seed);

    await expect(openAccountKey(other.privateKey, info, sealed)).rejects.toBeInstanceOf(E2EError);
  });

  it("sealAccountKey lehnt einen Seed falscher Länge ab", async () => {
    const n = await generatePairingKeyPair();
    const info = pairingInfo(crypto.getRandomValues(new Uint8Array(16)), "@test:example.org");
    await expect(sealAccountKey(n.publicKey, info, new Uint8Array(31))).rejects.toMatchObject({ code: "storage" });
  });

  it("openAccountKey lehnt ein sealed falscher Länge ab", async () => {
    const n = await generatePairingKeyPair();
    const info = pairingInfo(crypto.getRandomValues(new Uint8Array(16)), "@test:example.org");
    await expect(openAccountKey(n.privateKey, info, new Uint8Array(79))).rejects.toMatchObject({ code: "storage" });
  });
});
