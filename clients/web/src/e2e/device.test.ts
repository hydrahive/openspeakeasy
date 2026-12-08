import { describe, expect, it } from "vitest";
import { decode, mlsMessageDecoder, wireformats } from "ts-mls";
import { generateDeviceKey, generateOwnKeyPackage, randomDeviceId, SUITE_ID } from "./device";

describe("Gerät: Schlüssel und device_id", () => {
  it("erzeugt einen Ed25519-Geräteschlüssel (32 Byte öffentlich)", async () => {
    const key = await generateDeviceKey();
    expect(key.publicKey).toHaveLength(32);
    expect(key.signKey.length).toBeGreaterThan(0);
  });

  it("randomDeviceId liefert 16 Zufallsbytes, nicht immer dieselben", () => {
    const a = randomDeviceId();
    const b = randomDeviceId();
    expect(a).toHaveLength(16);
    expect(a).not.toEqual(b);
  });
});

describe("KeyPackage mit festem Gerätesignaturschlüssel", () => {
  it("hat Ciphersuite 0x0001 und signature_key == device_key", async () => {
    const deviceKey = await generateDeviceKey();
    const { wire, publicPackage } = await generateOwnKeyPackage(deviceKey, "@anna:example.org/ZGV2aWNlMTIzNDU2");

    expect(publicPackage.cipherSuite).toBe(SUITE_ID);
    expect(publicPackage.cipherSuite).toBe(0x0001);
    expect(publicPackage.leafNode.signaturePublicKey).toEqual(deviceKey.publicKey);

    // Das TLS-kodierte MLSMessage lässt sich wieder lesen und zeigt dieselben Felder (wie es der Server tut).
    const decoded = decode(mlsMessageDecoder, wire);
    expect(decoded?.wireformat).toBe(wireformats.mls_key_package);
    if (decoded?.wireformat === wireformats.mls_key_package) {
      expect(decoded.keyPackage.cipherSuite).toBe(SUITE_ID);
      expect(decoded.keyPackage.leafNode.signaturePublicKey).toEqual(deviceKey.publicKey);
    }
  });

  it("zwei KeyPackages desselben Geräts haben denselben signature_key, aber unterschiedliche init-Schlüssel", async () => {
    const deviceKey = await generateDeviceKey();
    const a = await generateOwnKeyPackage(deviceKey, "@anna:example.org/dev1");
    const b = await generateOwnKeyPackage(deviceKey, "@anna:example.org/dev1");
    expect(a.publicPackage.leafNode.signaturePublicKey).toEqual(b.publicPackage.leafNode.signaturePublicKey);
    expect(a.publicPackage.initKey).not.toEqual(b.publicPackage.initKey);
  });
});

describe("withKeygenRetry (WebKit: X25519-Erzeugung scheitert gelegentlich)", () => {
  it("wiederholt eine fehlgeschlagene Schlüsselerzeugung und gibt nach drei Versuchen auf", async () => {
    const { withKeygenRetry, suite } = await import("./device");
    const real = await suite();
    let calls = 0;
    const flaky = {
      ...real,
      hpke: { ...real.hpke, generateKeyPair: async () => { calls++; if (calls < 3) throw new Error("OperationError"); return real.hpke.generateKeyPair(); } },
    };
    await expect(withKeygenRetry(flaky).hpke.generateKeyPair()).resolves.toBeTruthy();
    expect(calls).toBe(3);

    calls = 0;
    const broken = { ...real, hpke: { ...real.hpke, generateKeyPair: async () => { calls++; throw new Error("kaputt"); } } };
    await expect(withKeygenRetry(broken).hpke.generateKeyPair()).rejects.toThrow("kaputt");
    expect(calls).toBe(3);
  });
});
