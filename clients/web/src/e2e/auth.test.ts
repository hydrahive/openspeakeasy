import { describe, expect, it } from "vitest";
import { defaultCredentialTypes } from "ts-mls";
import { createAuthenticationService } from "./auth";
import { generateDeviceKey } from "./device";
import type { VerifiedDeviceList } from "./deviceList";

const USER_ID = "@anna:example.org";

async function makeList(deviceId: string, deviceKey: Uint8Array): Promise<VerifiedDeviceList> {
  return {
    userId: USER_ID,
    accountKey: new Uint8Array(32).fill(1),
    version: 1,
    devices: [{ deviceId, deviceKey, displayName: "Firefox", addedAt: "2026-12-07T19:00:00Z" }],
  };
}

describe("Authentifizierungsdienst-Regel", () => {
  it("akzeptiert ein Credential, dessen device_id und signature_key in der geprüften Liste stehen", async () => {
    const deviceKey = await generateDeviceKey();
    const list = await makeList("gerät1", deviceKey.publicKey);
    const svc = createAuthenticationService(async (userId) => {
      expect(userId).toBe(USER_ID);
      return list;
    });
    const result = await svc.validateCredentialBatch([
      [{ credential: { credentialType: defaultCredentialTypes.basic, identity: new TextEncoder().encode(`${USER_ID}/gerät1`) }, signaturePublicKey: deviceKey.publicKey }],
    ]);
    expect(result.kind).toBe("ok");
  });

  it("lehnt ein Credential ab, dessen device_id NICHT in der Liste steht (unbekanntes Gerät)", async () => {
    const deviceKey = await generateDeviceKey();
    const list = await makeList("gerät1", deviceKey.publicKey);
    const svc = createAuthenticationService(async () => list);
    const result = await svc.validateCredentialBatch([
      [{ credential: { credentialType: defaultCredentialTypes.basic, identity: new TextEncoder().encode(`${USER_ID}/unbekanntes-gerät`) }, signaturePublicKey: deviceKey.publicKey }],
    ]);
    expect(result.kind).toBe("error");
  });

  it("lehnt ab, wenn der signaturePublicKey nicht zum device_key in der Liste passt (fremder Schlüssel für ein bekanntes Gerät)", async () => {
    const deviceKey = await generateDeviceKey();
    const fremderSchluessel = await generateDeviceKey();
    const list = await makeList("gerät1", deviceKey.publicKey);
    const svc = createAuthenticationService(async () => list);
    const result = await svc.validateCredentialBatch([
      [{ credential: { credentialType: defaultCredentialTypes.basic, identity: new TextEncoder().encode(`${USER_ID}/gerät1`) }, signaturePublicKey: fremderSchluessel.publicKey }],
    ]);
    expect(result.kind).toBe("error");
  });

  it("lehnt ein X.509-Credential ab (nur basic ist erlaubt)", async () => {
    const deviceKey = await generateDeviceKey();
    const svc = createAuthenticationService(async () => makeList("gerät1", deviceKey.publicKey));
    const result = await svc.validateCredentialBatch([[{ credential: { credentialType: defaultCredentialTypes.x509, certificates: [] }, signaturePublicKey: deviceKey.publicKey }]]);
    expect(result.kind).toBe("error");
  });

  it("gibt es keinen Rückfall auf ok, wenn die Geräteliste nicht geprüft werden kann", async () => {
    const deviceKey = await generateDeviceKey();
    const svc = createAuthenticationService(async () => {
      throw new Error("Server nicht erreichbar");
    });
    const result = await svc.validateCredentialBatch([
      [{ credential: { credentialType: defaultCredentialTypes.basic, identity: new TextEncoder().encode(`${USER_ID}/gerät1`) }, signaturePublicKey: deviceKey.publicKey }],
    ]);
    expect(result.kind).toBe("error");
  });
});
