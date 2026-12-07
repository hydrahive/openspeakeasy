import { expect, test, type Page } from "@playwright/test";
import { person } from "./helpers";
import { state } from "./server";

// M2 Scheibe 1, Client-Einbindung (Auftrag "M2 S1, Client-Einbindung"): still registrierte Geräte nach dem
// Login. Noch kein UI; die echte Krypto-Schicht im Browser wird über `window.__e2e` angesprochen
// (Diagnose-Hook, nur für Tests, siehe src/e2eDevice.ts). Läuft gegen den echten Server (die 5
// e2e-Endpunkte, Backend-PRs #11/#12), eigene Konten, siehe helpers.ts für die Login-Drosselung.

/** Wartet, bis die stille Geräteregistrierung (init() in e2eDevice.ts) durchgelaufen ist: window.__e2e
 * existiert erst, NACHDEM init() erfolgreich war (siehe e2eDevice.ts). */
async function waitForDevice(page: Page): Promise<void> {
  await page.waitForFunction(() => window.__e2e !== undefined, { timeout: 10_000 });
}

interface DeviceListJson {
  userId: string;
  version: number;
  devices: { deviceId: string; displayName: string }[];
}

async function fetchDeviceList(page: Page, userId: string): Promise<DeviceListJson> {
  return page.evaluate(async (uid) => {
    const list = await window.__e2e!.fetchDeviceList(uid);
    return { userId: list.userId, version: list.version, devices: list.devices.map((d) => ({ deviceId: d.deviceId, displayName: d.displayName })) };
  }, userId);
}

test.describe.serial("M2 Scheibe 1: stille Geräteregistrierung im echten Browser", () => {
  test("A und B registrieren sich beide still; A liest die Geräteliste von B und B die von A (beide geprüft); A claimt ein KeyPackage von B", async ({ browser }) => {
    const a = await person(browser, "owner", "owge1");
    const b = await person(browser, "member", "mege1");

    // Beide Tabs haben sich schon angemeldet (person() meldet über die Einladung an); die Geräteregistrierung
    // läuft im Hintergrund direkt nach dem Login, hier wird nur abgewartet, bis sie durch ist.
    await waitForDevice(a);
    await waitForDevice(b);

    const serverName = state().serverName;
    const userA = `@owge1:${serverName}`;
    const userB = `@mege1:${serverName}`;

    // A liest die Geräteliste von B (Signatur, Rollback und Kontoschlüssel werden dabei geprüft, siehe
    // src/e2e/deviceList.ts; ein Fehler würfe hier eine E2EError und ließe das evaluate() ablehnen).
    const listOfBFromA = await fetchDeviceList(a, userB);
    expect(listOfBFromA.userId).toBe(userB);
    expect(listOfBFromA.version).toBe(1);
    expect(listOfBFromA.devices).toHaveLength(1);
    expect(listOfBFromA.devices[0]!.displayName).toBeTruthy();

    // B liest die Geräteliste von A, ebenfalls geprüft.
    const listOfAFromB = await fetchDeviceList(b, userA);
    expect(listOfAFromB.userId).toBe(userA);
    expect(listOfAFromB.version).toBe(1);
    expect(listOfAFromB.devices).toHaveLength(1);

    // A claimt ein KeyPackage von B: wird gegen die geprüfte Geräteliste validiert (Suite 0x0001,
    // signature_key == device_key), siehe src/e2e/index.ts claimKeyPackages().
    const claimed = await a.evaluate(async (uid) => {
      const r = await window.__e2e!.claimKeyPackages(uid);
      return r.map((x) => ({ deviceId: x.deviceId, lastResort: x.lastResort, length: x.keyPackage.length }));
    }, userB);
    expect(claimed).toHaveLength(1);
    expect(claimed[0]!.deviceId).toBe(listOfBFromA.devices[0]!.deviceId);
    expect(claimed[0]!.lastResort).toBe(false);
    expect(claimed[0]!.length).toBeGreaterThan(0);
  });

  test("ein zweiter Start (Neuladen) ist idempotent: dieselbe deviceId, kein zweites Gerät", async ({ browser }) => {
    const a = await person(browser, "owner", "owge2");
    await waitForDevice(a);

    const serverName = state().serverName;
    const userId = `@owge2:${serverName}`;
    const beforeReload = await fetchDeviceList(a, userId);
    expect(beforeReload.devices).toHaveLength(1);
    const deviceIdBefore = beforeReload.devices[0]!.deviceId;

    await a.reload();
    await waitForDevice(a);
    const afterReload = await fetchDeviceList(a, userId);
    // Immer noch genau ein Gerät mit derselben deviceId: init() hat auf dem zweiten Start nichts Neues
    // registriert (isNewDevice wäre false, siehe e2e/index.test.ts "init registriert ... idempotent").
    expect(afterReload.devices).toHaveLength(1);
    expect(afterReload.devices[0]!.deviceId).toBe(deviceIdBefore);
  });
});
