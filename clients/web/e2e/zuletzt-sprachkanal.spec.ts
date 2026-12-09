import { expect, test, type Browser, type Page } from "@playwright/test";
import { signUp } from "./helpers";
import { state } from "./server";

// M3 Scheibe 1 (Vertrag Abschnitt 6): offener Sprachkanal mit drei Sprechern und einem Zuschauer. Chromium
// liefert ein simuliertes Mikrofon (Dauerton, playwright.config.ts). Geprüft wird über die WebRTC-Statistik,
// dass wirklich hörbarer Ton ankommt — je Absender (eingehende Ströme einzeln, Audio-Energie), nicht nur Pakete.
// Grenze: alle Browser auf demselben Rechner (Loopback), kein echtes Netz.

const side = (p: Page) => p.getByRole("navigation", { name: "Kanäle" });
const voiceList = (p: Page) => side(p).getByRole("list", { name: "Sprachkanäle" });
const people = (p: Page, channel: string) => side(p).getByRole("list", { name: `Teilnehmer in ${channel}` });
const bar = (p: Page) => p.getByRole("region", { name: "Sprachleiste" });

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

/** Je eingehendem Strom (Schlüssel: trackIdentifier) die bisher empfangene Audio-Energie (totalAudioEnergy).
 * Bytes taugen nicht: Ein abgeschalteter Track (track.enabled = false) sendet weiter RTP, nur eben Stille. */
async function inbound(p: Page): Promise<Record<string, number>> {
  return p.evaluate(async () => {
    const pcs = (window as unknown as { __pcs?: RTCPeerConnection[] }).__pcs ?? [];
    const out: Record<string, number> = {};
    for (const pc of pcs) {
      if (pc.connectionState === "closed") continue;
      const stats = await pc.getStats();
      stats.forEach((s) => {
        if (s.type === "inbound-rtp" && s.kind === "audio") out[String(s.trackIdentifier ?? s.id)] = Number(s.totalAudioEnergy ?? 0);
      });
    }
    return out;
  });
}

/** Wie viele eingehende Ströme tragen gerade hörbaren Ton (Energie wächst spürbar)? */
async function flowing(p: Page, ms = 1500): Promise<number> {
  const a = await inbound(p);
  await p.waitForTimeout(ms);
  const b = await inbound(p);
  return Object.keys(b).filter((k) => b[k]! - (a[k] ?? 0) > 1e-4).length;
}

async function person(browser: Browser, role: "owner" | "member", name: string): Promise<Page> {
  const ctx = await browser.newContext({ permissions: ["microphone"] });
  const p = await ctx.newPage();
  await trackPeerConnections(p);
  // Das simulierte Mikrofon ist sehr leise (RMS ≈ 0,005–0,015, gemessen); die Schwelle wird darum wie ein
  // Nutzer in den Einstellungen niedrig gesetzt, damit die Sprachaktivierung durchschaltet.
  await p.addInitScript(() => {
    localStorage.setItem("openspeakeasy.voice.settings.v1", JSON.stringify({ mode: "voice-activity", pttKey: "Space", threshold: 0.002, micId: null }));
  });
  await signUp(p, role, name);
  await p.goto(state().baseURL + "/#/");
  await expect(side(p)).toBeVisible();
  return p;
}

async function join(p: Page, channel: string) {
  await voiceList(p).getByRole("button", { name: channel }).click();
  await expect(bar(p)).toContainText("Verbunden", { timeout: 15_000 });
}

test.describe.serial("Offener Sprachkanal im echten Browser", () => {
  test("drei Sprecher hören sich gegenseitig, Zuschauer sieht sie, Stumm und Verlassen werden überall sichtbar, PTT", async ({ browser }) => {
    test.setTimeout(120_000);
    const a = await person(browser, "owner", "svanna");
    const b = await person(browser, "member", "svbert");
    const c = await person(browser, "member", "svcarl");
    const d = await person(browser, "member", "svdora");

    // A legt „Lounge“ an; alle sehen den Kanal.
    await side(a).getByRole("button", { name: "Sprachkanal anlegen" }).click();
    await a.getByRole("dialog", { name: "Sprachkanal anlegen" }).getByLabel("Name").fill("Lounge");
    await a.getByRole("dialog", { name: "Sprachkanal anlegen" }).getByRole("button", { name: "Sprachkanal anlegen" }).click();
    for (const p of [b, c, d]) {
      await p.reload();
      await expect(voiceList(p).getByRole("button", { name: "Lounge" })).toBeVisible();
    }
    // Mitglieder haben kein „+“ für Sprachkanäle.
    await expect(side(b).getByRole("button", { name: "Sprachkanal anlegen" })).toHaveCount(0);

    for (const p of [a, b, c]) await join(p, "Lounge");
    await expect(bar(a).getByTitle(/Nicht Ende-zu-Ende verschlüsselt/)).toBeVisible();

    // D (nicht drin) sieht alle drei in der Seitenleiste.
    for (const n of ["svanna", "svbert", "svcarl"]) await expect(people(d, "Lounge").getByText(n, { exact: true })).toBeVisible({ timeout: 5000 });

    // Jeder empfängt Ton von den beiden anderen (zwei wachsende eingehende Ströme). Simuliertes Mikrofon ist
    // ein Dauerton, die Sprachaktivierung schaltet also durch.
    for (const p of [a, b, c]) await expect.poll(() => flowing(p), { timeout: 20_000, message: "nicht beide anderen hörbar" }).toBe(2);

    // B schaltet stumm → bei A und D sichtbar; A hört nur noch C.
    await bar(b).getByRole("button", { name: "Stummschalten" }).click();
    for (const p of [a, d]) {
      await expect(people(p, "Lounge").getByRole("listitem").filter({ hasText: "svbert" }).getByRole("img", { name: "Stumm" })).toBeVisible({ timeout: 5000 });
    }
    await expect.poll(() => flowing(a), { timeout: 10_000 }).toBe(1);
    await bar(b).getByRole("button", { name: "Stumm aufheben" }).click();

    // C verlässt → bei A und D verschwunden.
    await bar(c).getByRole("button", { name: "Verlassen" }).click();
    await expect(bar(c)).toHaveCount(0);
    for (const p of [a, d]) await expect(people(p, "Lounge").getByText("svcarl", { exact: true })).toHaveCount(0, { timeout: 5000 });

    // PTT bei B: ohne Taste kein Ton von B bei A, mit gehaltener Taste Ton.
    await bar(b).getByRole("button", { name: "Einstellungen" }).click();
    await b.getByLabel("Modus").selectOption("push-to-talk");
    await b.getByRole("dialog", { name: "Spracheinstellungen" }).getByRole("button", { name: "Schließen" }).click();
    await b.locator("body").click({ position: { x: 5, y: 5 } }); // Fokus raus aus Eingabefeldern
    await expect.poll(() => flowing(a), { timeout: 10_000 }).toBe(0);
    await b.keyboard.down("Space");
    await expect.poll(() => flowing(a, 1000), { timeout: 10_000 }).toBe(1);
    await b.keyboard.up("Space");
    await expect.poll(() => flowing(a), { timeout: 10_000 }).toBe(0);

    // Alle raus: Kanal leer, keine Audioelemente übrig.
    for (const p of [a, b]) await bar(p).getByRole("button", { name: "Verlassen" }).click();
    await expect(people(d, "Lounge")).toHaveCount(0, { timeout: 5000 });
    for (const p of [a, b, c]) await expect(p.locator("audio[data-speakeasy-voice]")).toHaveCount(0);
  });
});
