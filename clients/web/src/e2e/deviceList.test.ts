import { beforeEach, describe, expect, it } from "vitest";
import { generateAccountKey, generateDeviceKey } from "./device";
import { checkAccountKeyUnchanged, checkRollback, deviceListCanonicalBytes, signDeviceList, verifyDeviceList, type DeviceInfo } from "./deviceList";
import { E2EError } from "./errors";

async function makeSignedList(version = 1) {
  const accountKey = await generateAccountKey();
  const deviceKey = await generateDeviceKey();
  const device: DeviceInfo = { deviceId: "ZGV2aWNlMTIzNDU2", deviceKey: deviceKey.publicKey, displayName: "Firefox am Laptop", addedAt: "2026-12-07T19:00:00Z" };
  const bytes = deviceListCanonicalBytes({ userId: "@anna:example.org", accountKey: accountKey.publicKey, version, devices: [device] });
  const signature = await signDeviceList(accountKey.signKey, bytes);
  return { accountKey, deviceKey, device, bytes, signature, version };
}

describe("Signatur der Geräteliste", () => {
  it("eine gültige Signatur lässt sich mit dem öffentlichen Kontoschlüssel prüfen", async () => {
    const { accountKey, bytes, signature, version } = await makeSignedList();
    const verified = await verifyDeviceList(
      { userId: "@anna:example.org", accountKey: accountKey.publicKey, version, list: bytes, signature },
      { version: null, accountKey: null },
    );
    expect(verified.userId).toBe("@anna:example.org");
    expect(verified.devices).toHaveLength(1);
  });

  it("ein verändertes Byte in der Signatur macht sie ungültig (bad_signature)", async () => {
    const { accountKey, bytes, signature, version } = await makeSignedList();
    const tampered = new Uint8Array(signature);
    tampered[0] = tampered[0]! ^ 0xff;
    await expect(
      verifyDeviceList({ userId: "@anna:example.org", accountKey: accountKey.publicKey, version, list: bytes, signature: tampered }, { version: null, accountKey: null }),
    ).rejects.toMatchObject({ code: "bad_signature" });
  });

  it("ein verändertes Byte in den signierten Bytes macht die Signatur ungültig (bad_signature)", async () => {
    const { accountKey, bytes, signature, version } = await makeSignedList();
    const tampered = new Uint8Array(bytes);
    tampered[0] = tampered[0]! ^ 0xff;
    await expect(
      verifyDeviceList({ userId: "@anna:example.org", accountKey: accountKey.publicKey, version, list: tampered, signature }, { version: null, accountKey: null }),
    ).rejects.toMatchObject({ code: "bad_signature" });
  });

  it("eine Signatur mit einem fremden Kontoschlüssel geprüft ist ungültig", async () => {
    const { bytes, signature, version } = await makeSignedList();
    const other = await generateAccountKey();
    await expect(verifyDeviceList({ userId: "@anna:example.org", accountKey: other.publicKey, version, list: bytes, signature }, { version: null, accountKey: null })).rejects.toThrow();
  });
});

describe("Rollback-Schutz", () => {
  it("eine kleinere Version als die gesehene wird abgelehnt (rollback)", () => {
    expect(() => checkRollback(5, 3)).toThrow(E2EError);
    try {
      checkRollback(5, 3);
    } catch (e) {
      expect((e as E2EError).code).toBe("rollback");
    }
  });

  it("eine gleich große oder größere Version ist erlaubt", () => {
    expect(() => checkRollback(5, 5)).not.toThrow();
    expect(() => checkRollback(5, 6)).not.toThrow();
  });

  it("ohne zuvor gesehene Version ist jede Version erlaubt", () => {
    expect(() => checkRollback(null, 1)).not.toThrow();
  });

  it("verifyDeviceList lehnt eine kleinere Version ab, wenn schon eine höhere gesehen wurde", async () => {
    const { accountKey, bytes, signature, version } = await makeSignedList(3);
    await expect(
      verifyDeviceList({ userId: "@anna:example.org", accountKey: accountKey.publicKey, version, list: bytes, signature }, { version: 5, accountKey: accountKey.publicKey }),
    ).rejects.toMatchObject({ code: "rollback" });
  });
});

describe("Kontoschlüssel-Wechsel", () => {
  it("ein anderer Kontoschlüssel als der gemerkte wird abgelehnt (account_key_changed)", () => {
    const a = new Uint8Array(32).fill(1);
    const b = new Uint8Array(32).fill(2);
    expect(() => checkAccountKeyUnchanged(a, b)).toThrow(E2EError);
    try {
      checkAccountKeyUnchanged(a, b);
    } catch (e) {
      expect((e as E2EError).code).toBe("account_key_changed");
    }
  });

  it("derselbe Kontoschlüssel ist erlaubt", () => {
    const a = new Uint8Array(32).fill(1);
    expect(() => checkAccountKeyUnchanged(a, new Uint8Array(a))).not.toThrow();
  });

  it("verifyDeviceList lehnt ab, wenn sich der Kontoschlüssel gegenüber dem gemerkten geändert hat", async () => {
    // Eine vollständig konsistente, gültig signierte Liste mit einem NEUEN Kontoschlüssel — die Signatur
    // allein ist in Ordnung, aber er weicht vom zuvor gemerkten account_key ab.
    const { accountKey, bytes, signature, version } = await makeSignedList(1);
    const previouslySeenAccountKey = new Uint8Array(32).fill(9); // irgendein ANDERER, zuvor gemerkter Schlüssel
    await expect(
      verifyDeviceList(
        { userId: "@anna:example.org", accountKey: accountKey.publicKey, version, list: bytes, signature },
        { version: null, accountKey: previouslySeenAccountKey },
      ),
    ).rejects.toMatchObject({ code: "account_key_changed" });
  });
});

describe("deviceListCanonicalBytes ist deterministisch", () => {
  let deviceKey: { publicKey: Uint8Array };
  beforeEach(async () => {
    deviceKey = await generateDeviceKey();
  });

  it("die Geräte werden unabhängig von der Eingabereihenfolge gleich sortiert (nach device_id)", () => {
    const d1: DeviceInfo = { deviceId: "bbbb", deviceKey: deviceKey.publicKey, displayName: "B", addedAt: "2026-01-01T00:00:00Z" };
    const d2: DeviceInfo = { deviceId: "aaaa", deviceKey: deviceKey.publicKey, displayName: "A", addedAt: "2026-01-01T00:00:00Z" };
    const accountKey = new Uint8Array(32).fill(7);
    const bytesA = deviceListCanonicalBytes({ userId: "@x:y", accountKey, version: 1, devices: [d1, d2] });
    const bytesB = deviceListCanonicalBytes({ userId: "@x:y", accountKey, version: 1, devices: [d2, d1] });
    expect(bytesA).toEqual(bytesB);
  });
});
