import { expect, test, type Browser, type Page } from "@playwright/test";
import { createRoom, openAccountMenu, openDM, openRoom, signUp, write } from "./helpers";
import { state } from "./server";

// Bahn C: Hinweise (Ton, Systembenachrichtigung) bei neuen Nachrichten. Die Systembenachrichtigung wird im
// Test durch eine Attrappe ersetzt, die nur mitschreibt (echte Benachrichtigungen kann Playwright nicht
// sehen), und der Tab gilt als „im Hintergrund“. Geprüft wird also die Entscheidung des Clients, nicht das
// Betriebssystem.

const fakeNotifications = () => {
  const seen: { title: string; body: string }[] = [];
  (window as unknown as { __notes: typeof seen }).__notes = seen;
  class FakeNotification {
    static permission = "granted";
    static requestPermission = async () => "granted";
    onclick: (() => void) | null = null;
    constructor(title: string, opts?: { body?: string }) {
      seen.push({ title, body: opts?.body ?? "" });
    }
    close() {}
  }
  Object.defineProperty(window, "Notification", { value: FakeNotification, configurable: true });
  Object.defineProperty(document, "visibilityState", { get: () => "hidden", configurable: true });
};

async function hiddenPerson(browser: Browser, role: "owner" | "member", name: string): Promise<Page> {
  const ctx = await browser.newContext();
  await ctx.addInitScript(fakeNotifications);
  const page = await ctx.newPage();
  await signUp(page, role, name);
  await page.goto(state().baseURL + "/#/");
  await expect(page.getByRole("button", { name: "Konto-Menü" })).toBeVisible();
  return page;
}

async function plainPerson(browser: Browser, role: "owner" | "member", name: string): Promise<Page> {
  const page = await (await browser.newContext()).newPage();
  await signUp(page, role, name);
  return page;
}

const notes = (p: Page) => p.evaluate(() => (window as unknown as { __notes: { title: string; body: string }[] }).__notes);

test.describe.serial("Hinweise bei neuen Nachrichten", () => {
  test("DM und Erwähnung → Systembenachrichtigung ohne Text; gewöhnliche Nachricht nicht (Voreinstellung)", async ({ browser }) => {
    const a = await plainPerson(browser, "owner", "owh1");
    const b = await hiddenPerson(browser, "member", "meh1");
    await createRoom(a, "hinweisraum", "community");
    await b.goto(state().baseURL + "/#/");
    await openRoom(b, "hinweisraum"); // B tritt bei, dann zurück zur Startseite (Raum nicht offen)
    await b.goto(state().baseURL + "/#/");
    await expect(b.getByRole("list", { name: "Räume" })).toBeVisible();

    await write(a, "ganz normale Nachricht");
    await write(a, "hallo @meh1 schau mal");
    await expect.poll(() => notes(b), { timeout: 5000 }).toEqual([{ title: "Erwähnung in #hinweisraum", body: "OpenSpeakeasy" }]);

    await openDM(a, "meh1");
    await write(a, "geheimer Text der nie im Hinweis steht");
    await expect.poll(async () => (await notes(b)).map((n) => n.title), { timeout: 5000 }).toEqual(["Erwähnung in #hinweisraum", "Neue Nachricht von owh1"]);
    expect(JSON.stringify(await notes(b))).not.toContain("geheimer");
  });

  test("Einstellung „Keine Hinweise“ unter Menü → Hinweise schaltet ab", async ({ browser }) => {
    const a = await plainPerson(browser, "owner", "owh2");
    const b = await hiddenPerson(browser, "member", "meh2");
    await (await openAccountMenu(b)).getByRole("link", { name: "Hinweise" }).click();
    await expect(b.getByRole("heading", { name: "Hinweise", level: 1 })).toBeVisible();
    await b.getByLabel("Keine Hinweise").check();
    await b.goto(state().baseURL + "/#/");

    await openDM(a, "meh2");
    await write(a, "sollte still bleiben");
    await expect(b.getByRole("list", { name: "Direktnachrichten" }).getByLabel("1 ungelesen")).toBeVisible({ timeout: 4000 });
    expect(await notes(b)).toEqual([]);
  });
});
