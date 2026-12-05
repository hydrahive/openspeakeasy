import { expect, test, type Page } from "@playwright/test";
import { signUp } from "./helpers";
import { state } from "./server";

// Scheibe 6, Phase 2: Echtes Gespräch zwischen zwei Browsern über den Medienserver. Chromium liefert ein
// simuliertes Mikrofon (Testton, playwright.config.ts). Geprüft wird nicht die Anzeige, sondern, dass beim
// Gegenüber wirklich Audiodaten ankommen (WebRTC-Statistik: empfangene Bytes steigen).
// Grenze: beide Browser laufen auf demselben Rechner (Loopback). Das belegt den Weg über den Medienserver, aber
// weder getrennte Netze noch Firewalls (Plan E2 Schritt 1–5 verlangen echte getrennte Netze).

async function openDM(p: Page, username: string): Promise<void> {
  await p.goto(state().baseURL + "/#/");
  await p.getByLabel("Konto suchen", { exact: true }).fill(username);
  await p.getByRole("button", { name: "Suchen" }).click();
  await p.getByRole("button", { name: `Direktnachricht an ${username}` }).click();
  // Erst weitermachen, wenn die Unterhaltung offen ist (sonst wird der Anrufen-Knopf noch neu gezeichnet).
  await expect(p.getByRole("heading", { name: username, level: 1 })).toBeVisible();
}

const bar = (p: Page) => p.getByRole("region", { name: "Anrufleiste" });

/** Summe der empfangenen Audio-Bytes aller eingehenden RTP-Ströme des Browsers. */
async function receivedAudioBytes(p: Page): Promise<number> {
  return p.evaluate(async () => {
    const pcs = (window as unknown as { __pcs?: RTCPeerConnection[] }).__pcs ?? [];
    let total = 0;
    for (const pc of pcs) {
      const stats = await pc.getStats();
      stats.forEach((s) => {
        if (s.type === "inbound-rtp" && s.kind === "audio") total += Number(s.bytesReceived ?? 0);
      });
    }
    return total;
  });
}

async function trackPeerConnections(p: Page): Promise<void> {
  await p.addInitScript(() => {
    const O = window.RTCPeerConnection;
    const list: RTCPeerConnection[] = [];
    (window as unknown as { __pcs: RTCPeerConnection[] }).__pcs = list;
    window.RTCPeerConnection = function (...args: ConstructorParameters<typeof RTCPeerConnection>) {
      const pc = new O(...args);
      list.push(pc);
      return pc;
    } as unknown as typeof RTCPeerConnection;
    window.RTCPeerConnection.prototype = O.prototype;
  });
}

test.describe.serial("Gespräch mit Ton im echten Browser", () => {
  test("A ruft B an, B nimmt an: beide Seiten empfangen Audio über den Medienserver; Auflegen beendet alles", async ({ browser }) => {
    const ctxA = await browser.newContext({ permissions: ["microphone"] });
    const ctxB = await browser.newContext({ permissions: ["microphone"] });
    const a = await ctxA.newPage();
    const b = await ctxB.newPage();
    await trackPeerConnections(a);
    await trackPeerConnections(b);
    await signUp(a, "owner", "owto1");
    await signUp(b, "member", "meto1");
    await openDM(b, "owto1");
    await openDM(a, "meto1");

    await a.getByRole("button", { name: "meto1 anrufen" }).click();
    const tAnnahme = Date.now();
    await b.getByRole("alertdialog", { name: "Eingehender Anruf" }).getByRole("button", { name: "Annehmen" }).click();

    // Verbindung steht: Die Leiste zeigt „Verbunden“ und eine Route.
    await expect(bar(a)).toContainText("Verbunden", { timeout: 15_000 });
    await expect(bar(b)).toContainText("Verbunden", { timeout: 15_000 });

    // T14: Der Hinweis „nicht Ende-zu-Ende verschlüsselt“ steht auch während des Gesprächs sichtbar auf beiden Seiten.
    for (const p of [a, b]) {
      await expect(p.getByRole("contentinfo").getByText(/Nicht Ende-zu-Ende verschlüsselt/)).toBeVisible();
    }

    console.log(`Aufbau: „Verbunden“ nach ${((Date.now() - tAnnahme) / 1000).toFixed(2)} s nach „Annehmen“ (Plan T10: unter 3 s)`);

    // Es fließen wirklich Audiodaten, und zwar immer mehr.
    await expect.poll(() => receivedAudioBytes(a), { timeout: 15_000, message: "A empfängt kein Audio" }).toBeGreaterThan(2000);
    await expect.poll(() => receivedAudioBytes(b), { timeout: 15_000, message: "B empfängt kein Audio" }).toBeGreaterThan(2000);
    const vorher = await receivedAudioBytes(a);
    await a.waitForTimeout(1500);
    expect(await receivedAudioBytes(a)).toBeGreaterThan(vorher);

    // Die gewählte Route steht in der Anrufleiste (Plan E2 Schritt 3).
    await expect(bar(a)).toContainText(/Route: (direkt|Relay)/, { timeout: 10_000 });
    console.log("Route A: " + (await bar(a).locator(".call-route").innerText()) + " | Route B: " + (await bar(b).locator(".call-route").innerText()));

    // Auflegen: für beide zu Ende, Mikrofon frei, keine Audioelemente übrig.
    await bar(a).getByRole("button", { name: "Auflegen" }).click();
    await expect(bar(a)).toHaveCount(0, { timeout: 5_000 });
    await expect(bar(b)).toHaveCount(0, { timeout: 5_000 });
    await expect(a.locator("audio[data-shipit-call]")).toHaveCount(0, { timeout: 5_000 });
    await expect(b.locator("audio[data-shipit-call]")).toHaveCount(0, { timeout: 5_000 });
  });
});
