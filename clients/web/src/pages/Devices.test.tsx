// M2 Scheibe 6 Oberfläche (Vertrag Abschnitt 8): Render-Tests für den Abschnitt "Verschlüsselte Geräte" auf
// Meine Geräte — Liste mit "dieses Gerät"-Markierung, Entfernen (mit Rückfrage), Koppeln (Codefeld → Name
// → Bestätigen), und der Hinweis + "Verschlüsselung zurücksetzen", solange dieses Gerät nicht gekoppelt ist.
// Fake-E2E (kein echtes ts-mls), wie Members.test.tsx/mlsRoom.test.ts.

import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Devices } from "./Devices";
import type { DeviceInfo, E2E, PairingLookup } from "../e2e";

function json(status: number, body: unknown) {
  return new Response(JSON.stringify(body), { status });
}

afterEach(() => vi.unstubAllGlobals());

function stubSessions() {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => json(200, { sessions: [] })),
  );
}

describe("Devices: Abschnitt „Verschlüsselte Geräte“ (M2 S6 Vertrag Abschnitt 8)", () => {
  it("zeigt die Geräteliste mit „dieses Gerät“-Markierung, solange paired=true", async () => {
    stubSessions();
    const devices: DeviceInfo[] = [
      { deviceId: "d1", deviceKey: new Uint8Array(32), displayName: "Anna PC", addedAt: "2026-01-01T00:00:00Z" },
      { deviceId: "d2", deviceKey: new Uint8Array(32), displayName: "Anna Handy", addedAt: "2026-02-01T00:00:00Z" },
    ];
    const e2e = { userId: "@anna:srv", fetchDeviceList: vi.fn(async () => ({ devices })) } as unknown as E2E;
    render(<Devices onEndedCurrent={vi.fn()} e2e={e2e} paired={true} deviceId="d1" refreshPaired={vi.fn()} />);

    await expect(screen.findByText("Anna PC")).resolves.toBeTruthy();
    expect(await screen.findByText("Anna Handy")).toBeTruthy();
    // "dieses Gerät" steht nur beim eigenen Eintrag (d1), nicht bei d2.
    const badges = screen.getAllByText("dieses Gerät");
    expect(badges).toHaveLength(1);
  });

  it("entfernt ein Gerät erst nach Bestätigung (window.confirm)", async () => {
    stubSessions();
    const devices: DeviceInfo[] = [{ deviceId: "d2", deviceKey: new Uint8Array(32), displayName: "Anna Handy", addedAt: "2026-02-01T00:00:00Z" }];
    const revokeDevice = vi.fn(async () => undefined);
    const e2e = { userId: "@anna:srv", fetchDeviceList: vi.fn(async () => ({ devices })), revokeDevice } as unknown as E2E;
    vi.spyOn(window, "confirm").mockReturnValue(false);
    render(<Devices onEndedCurrent={vi.fn()} e2e={e2e} paired={true} deviceId="d1" refreshPaired={vi.fn()} />);

    await screen.findByText("Anna Handy");
    const u = userEvent.setup();
    await u.click(screen.getByRole("button", { name: "Entfernen" }));
    expect(revokeDevice).not.toHaveBeenCalled(); // confirm() hat "false" geliefert

    vi.spyOn(window, "confirm").mockReturnValue(true);
    await u.click(screen.getByRole("button", { name: "Entfernen" }));
    expect(revokeDevice).toHaveBeenCalledWith("d2");
  });

  it("Koppeln: Codefeld → Gerätename anzeigen → bestätigen ruft approvePairing", async () => {
    stubSessions();
    const lookup: PairingLookup = { pairingId: "p1", deviceId: "d2", deviceKey: new Uint8Array(32), displayName: "Anna Handy", pairingKey: new Uint8Array(32) };
    const approvePairing = vi.fn(async () => undefined);
    const e2e = {
      userId: "@anna:srv",
      fetchDeviceList: vi.fn(async () => ({ devices: [] as DeviceInfo[] })),
      lookupPairing: vi.fn(async () => lookup),
      approvePairing,
    } as unknown as E2E;
    render(<Devices onEndedCurrent={vi.fn()} e2e={e2e} paired={true} deviceId="d1" refreshPaired={vi.fn()} />);

    const u = userEvent.setup();
    await u.click(await screen.findByRole("button", { name: "Gerät koppeln" }));
    await u.type(screen.getByLabelText("Kopplungscode"), "123 456");
    await u.click(screen.getByRole("button", { name: "Weiter" }));
    // Text ist durch <strong>Anna Handy</strong> aufgebrochen — über getByText (Element-Text als Ganzes).
    await expect(screen.findByText((_, el) => el?.tagName === "P" && (el.textContent ?? "").includes("Anna Handy") && (el.textContent ?? "").includes("koppeln?"))).resolves.toBeTruthy();
    await u.click(screen.getByRole("button", { name: "Koppeln" }));
    await expect(screen.findByText(/„Anna Handy“ ist jetzt gekoppelt\./)).resolves.toBeTruthy();
    expect(approvePairing).toHaveBeenCalledWith(lookup);
  });

  it("paired=false: zeigt Hinweis + „Verschlüsselung zurücksetzen“ statt der Geräteliste", async () => {
    stubSessions();
    const e2e = { userId: "@anna:srv", fetchDeviceList: vi.fn() } as unknown as E2E;
    render(<Devices onEndedCurrent={vi.fn()} e2e={e2e} paired={false} deviceId="d2" refreshPaired={vi.fn()} />);

    await expect(screen.findByRole("button", { name: "Verschlüsselung zurücksetzen" })).resolves.toBeTruthy();
    expect(screen.queryByRole("button", { name: "Gerät koppeln" })).toBeNull();
    expect(e2e.fetchDeviceList).not.toHaveBeenCalled(); // keine Liste ohne Kontoschlüssel abrufbar
  });

  it("Verschlüsselung zurücksetzen warnt deutlich und verlangt das Passwort", async () => {
    stubSessions();
    const resetAccount = vi.fn(async () => ({ deviceId: "d-neu", paired: true }));
    const refreshPaired = vi.fn(async () => true);
    const e2e = { userId: "@anna:srv", fetchDeviceList: vi.fn(), resetAccount } as unknown as E2E;
    render(<Devices onEndedCurrent={vi.fn()} e2e={e2e} paired={false} deviceId={null} refreshPaired={refreshPaired} />);

    const u = userEvent.setup();
    await u.click(await screen.findByRole("button", { name: "Verschlüsselung zurücksetzen" }));
    // M2 S5 Vertrag Abschnitt 7: account/reset erhält jetzt die Sicherung, der Warntext ändert sich
    // entsprechend. Der Text ist über mehrere <strong>-Hervorhebungen verteilt (kein einzelner Textknoten),
    // darum über den Inhalt des ganzen <p> prüfen statt über einen Teilstring (Muster: exact: false + eigener
    // Matcher auf textContent, TestingLibrary-übliche Lösung für über Tags verteilten Text).
    await vi.waitFor(() => {
      const warn = document.querySelector("p.warn");
      expect(warn?.textContent).toContain("Dein bisheriger Verlauf bleibt über dein Passwort oder deinen Wiederherstellungsschlüssel lesbar.");
    });
    await u.type(screen.getByLabelText("Passwort zur Bestätigung"), "geheim123");
    await u.click(screen.getByRole("button", { name: "Zurücksetzen" }));
    await vi.waitFor(() => expect(resetAccount).toHaveBeenCalledWith("geheim123", expect.any(String)));
    await vi.waitFor(() => expect(refreshPaired).toHaveBeenCalled());
  });
});
