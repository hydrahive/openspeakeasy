import { expect, test, type Browser, type Page } from "@playwright/test";
import { createRoom, log, openRoom, person, write } from "./helpers";
import { state } from "./server";

// Scheibe 4 (ADR 0006): Direktnachrichten, Ungelesen-Zähler, Erwähnungen. Eigene Konten je Test, keine Anmeldung.
// ACHTUNG Reihenfolge: raeume.spec.ts erwartet einen Server ohne Räume und muss vorher laufen (alphabetisch: r < z).

/** Adresse des Testservers (wird erst zur Laufzeit gewählt, siehe server.ts). */
const go = (p: Page, hash: string) => p.goto(state().baseURL + "/" + hash);

const roomLink = (p: Page, name: string) => p.getByRole("list", { name: "Räume" }).getByRole("listitem").filter({ hasText: name });
const dmLink = (p: Page, name: string) => p.getByRole("list", { name: "Direktnachrichten" }).getByRole("listitem").filter({ hasText: name });
const msgOf = (p: Page, text: string) => log(p).locator("article.msg", { hasText: text });

/** Öffnet die Direktnachricht an `username` über die Suche der Startseite. */
async function openDM(p: Page, username: string, display: string) {
  await go(p, "#/");
  await p.getByLabel("Konto suchen", { exact: true }).fill(username);
  await p.getByRole("button", { name: "Suchen" }).click();
  await p.getByRole("button", { name: `Direktnachricht an ${display}` }).click();
  await expect(p.getByRole("heading", { level: 1 })).toContainText(display);
}

async function two(browser: Browser, tag: string) {
  const a = await person(browser, "owner", "ow" + tag);
  const b = await person(browser, "member", "me" + tag);
  return { a, b, an: "ow" + tag, bn: "me" + tag };
}

test.describe.serial("Direktnachrichten, Zähler und Erwähnungen im echten Browser", () => {
  test("DM: A sucht B, schreibt; B sieht die Unterhaltung ohne Neuladen mit Zähler; Antwort geht zurück", async ({ browser }) => {
    const { a, b, an, bn } = await two(browser, "d1");
    await go(b, "#/");
    await expect(b.getByText("Noch keine Direktnachricht")).toBeVisible();

    await openDM(a, bn, bn);
    await expect(a.getByText(`Direktnachricht · @${bn}:`)).toBeVisible();
    await write(a, "Hallo B, das ist privat");

    // B sieht die neue Unterhaltung von selbst, mit dem Namen von A und der Zahl 1
    await expect(dmLink(b, an)).toBeVisible({ timeout: 4000 });
    // Der Link trägt den Namen des Gegenübers, nicht „Direktnachricht“
    await expect(b.getByRole("list", { name: "Direktnachrichten" }).getByRole("link", { name: an, exact: true })).toBeVisible();
    await expect(dmLink(b, an).getByLabel("1 ungelesen")).toBeVisible();
    // Öffnen, lesen, antworten
    await dmLink(b, an).getByRole("link").click();
    await expect(msgOf(b, "Hallo B, das ist privat")).toBeVisible();
    await write(b, "Hallo A");
    await expect(msgOf(a, "Hallo A")).toBeVisible({ timeout: 2000 });
    // Gegenrichtung: derselbe Raum, kein zweiter
    await openDM(b, an, an);
    await expect(msgOf(b, "Hallo B, das ist privat")).toBeVisible();
  });

  test("DM: Der Besitzer und Dritte kommen nicht heran, weder über die Liste noch über die Adresse", async ({ browser }) => {
    const { a, b, bn } = await two(browser, "d2");
    const c = await person(browser, "member", "dr" + "d2");
    await openDM(a, bn, bn);
    await write(a, "nur für B");
    await expect(msgOf(a, "nur für B")).toBeVisible();
    const roomId = decodeURIComponent(a.url().split("/raum/")[1]!);

    for (const [name, who] of [["Dritte", c]] as const) {
      await go(who, "#/");
      await expect(who.getByText("Noch keine Direktnachricht")).toBeVisible();
      await go(who, "#/raum/" + encodeURIComponent(roomId));
      await expect(who.getByRole("heading", { name: "Raum nicht verfügbar" }), name).toBeVisible();
      await expect(who.getByText("nur für B")).toHaveCount(0);
    }
    // Ein Besitzer, der nicht Teilnehmer ist, bekommt über die Schnittstelle 403
    const other = await person(browser, "owner", "bs" + "d2");
    const status = await other.evaluate(async (room) => (await fetch(`/api/v1/rooms/${encodeURIComponent(room)}/events`)).status, roomId);
    expect(status).toBe(403);
    await go(b, "#/");
    await expect(dmLink(b, "ow" + "d2")).toBeVisible();
  });

  test("Zähler: steigen im Hintergrund, zeigen sich in der Liste und im Tab-Titel, fallen beim Lesen auf allen Geräten", async ({ browser }) => {
    const { a, b } = await two(browser, "z1");
    await createRoom(a, "Zählraum", "community");
    await go(a, "#/");
    // B hat zwei Geräte (zwei Browser-Kontexte, gleiches Konto): hier zwei Tabs im selben Kontext
    await go(b, "#/");
    const b2 = await b.context().newPage();
    await go(b2, "#/");
    await expect(roomLink(b, "Zählraum")).toBeVisible();

    await openRoom(a, "Zählraum").catch(async () => {
      await go(a, "#/");
      await openRoom(a, "Zählraum");
    });
    await write(a, "eins");
    await write(a, "zwei");
    await write(a, "drei");

    for (const p of [b, b2]) {
      await expect(roomLink(p, "Zählraum").getByLabel("3 ungelesen")).toBeVisible({ timeout: 4000 });
      await expect(p).toHaveTitle("(3) shipit-connect");
    }
    // B liest in Tab 1: beide Tabs zeigen 0, der Titel ist wieder sauber
    await roomLink(b, "Zählraum").getByRole("link").click();
    await expect(msgOf(b, "drei")).toBeVisible();
    await expect(b2.getByLabel("3 ungelesen")).toHaveCount(0, { timeout: 4000 });
    await expect(b2).toHaveTitle("shipit-connect");
    // Neuladen: bleibt gelesen
    await go(b, "#/");
    await b.reload();
    await expect(roomLink(b, "Zählraum")).toBeVisible();
    await expect(roomLink(b, "Zählraum").getByLabel(/ungelesen/)).toHaveCount(0);
    // Eigene Nachrichten zählen nicht
    await write(a, "vier");
    await expect(roomLink(b, "Zählraum").getByLabel("1 ungelesen")).toBeVisible({ timeout: 4000 });
    await go(a, "#/");
    await expect(roomLink(a, "Zählraum").getByLabel(/ungelesen/)).toHaveCount(0);
  });

  test("Zähler: Ein offener Raum in einem verdeckten Tab gilt nicht als gelesen", async ({ browser }) => {
    const { a, b } = await two(browser, "z2");
    await createRoom(a, "Verdeckt", "community");
    await go(b, "#/");
    await roomLink(b, "Verdeckt").getByRole("link").click();
    await expect(b.getByRole("heading", { name: "Verdeckt", level: 1 })).toBeVisible();
    // Tab verdecken: sichtbar-Zustand wie bei einem Wechsel zu einem anderen Tab
    await b.evaluate(() => {
      Object.defineProperty(document, "visibilityState", { value: "hidden", configurable: true });
      document.dispatchEvent(new Event("visibilitychange"));
    });
    await write(a, "während du weg warst");
    await expect(msgOf(b, "während du weg warst")).toBeVisible({ timeout: 3000 });
    const b2 = await b.context().newPage();
    await go(b2, "#/");
    await expect(roomLink(b2, "Verdeckt").getByLabel("1 ungelesen")).toBeVisible({ timeout: 4000 });
    // wieder sichtbar: jetzt gilt es als gelesen
    await b.evaluate(() => {
      Object.defineProperty(document, "visibilityState", { value: "visible", configurable: true });
      document.dispatchEvent(new Event("visibilitychange"));
    });
    await expect(b2.getByLabel(/ungelesen/)).toHaveCount(0, { timeout: 4000 });
  });

  test("Erwähnung: Auswahl nach @ mit Tastatur, hervorgehoben, Zähler @1 beim Erwähnten, nicht bei anderen", async ({ browser }) => {
    const { a, b, bn } = await two(browser, "e1");
    const c = await person(browser, "member", "ce" + "e1");
    await createRoom(a, "Erwähnungen", "community");
    await go(b, "#/");
    await go(c, "#/");
    await expect(roomLink(b, "Erwähnungen")).toBeVisible();

    const box = a.getByLabel("Nachricht", { exact: true });
    await box.fill("hallo @" + bn.slice(0, 4));
    const list = a.getByRole("listbox", { name: "Personen erwähnen" });
    await expect(list).toBeVisible();
    await expect(list.getByRole("option", { name: new RegExp("@" + bn) })).toBeVisible();
    // das eigene Konto wird nicht vorgeschlagen
    await expect(list.getByRole("option", { name: new RegExp("@ow") })).toHaveCount(0);
    await box.press("Enter"); // wählt, sendet nicht
    await expect(box).toHaveValue(`hallo @${bn} `);
    await expect(log(a).locator("article.msg", { hasText: "hallo @" })).toHaveCount(0);
    await box.pressSequentially("schau mal");
    await box.press("Enter"); // jetzt senden

    await expect(msgOf(a, "schau mal").locator("mark.mention")).toHaveText("@" + bn);
    // B: hervorgehobene Zahl @1 und 1 ungelesen; C: nur 1 ungelesen
    await expect(roomLink(b, "Erwähnungen").getByLabel("1 Erwähnungen")).toBeVisible({ timeout: 4000 });
    await expect(roomLink(b, "Erwähnungen").getByLabel("1 ungelesen")).toBeVisible();
    await expect(roomLink(c, "Erwähnungen").getByLabel("1 ungelesen")).toBeVisible({ timeout: 4000 });
    await expect(roomLink(c, "Erwähnungen").getByLabel(/Erwähnungen/)).toHaveCount(0);
    // B öffnet: eigene Erwähnung ist stärker markiert, Zähler weg
    await roomLink(b, "Erwähnungen").getByRole("link").click();
    await expect(msgOf(b, "schau mal").locator("mark.mention-self")).toHaveText("@" + bn);
    await go(b, "#/");
    await expect(roomLink(b, "Erwähnungen").getByLabel(/Erwähnungen|ungelesen/)).toHaveCount(0);
  });

  test("Erwähnung: Ein von Hand getippter Name zählt; ein unbekannter Name bleibt Text; Escape schließt die Auswahl", async ({ browser }) => {
    const { a, b, bn } = await two(browser, "e2");
    await createRoom(a, "Getippt", "community");
    await go(b, "#/");
    await expect(roomLink(b, "Getippt")).toBeVisible();

    const box = a.getByLabel("Nachricht", { exact: true });
    await box.fill("@");
    await expect(a.getByRole("listbox", { name: "Personen erwähnen" })).toBeVisible();
    await box.press("Escape");
    await expect(a.getByRole("listbox")).toHaveCount(0);

    await write(a, `ping @${bn}, und @niemandbekannt dazu`);
    await expect(msgOf(a, "ping").locator("mark.mention")).toHaveCount(1);
    await expect(msgOf(a, "ping").getByText("@niemandbekannt dazu", { exact: false })).toBeVisible();
    await expect(roomLink(b, "Getippt").getByLabel("1 Erwähnungen")).toBeVisible({ timeout: 4000 });
  });

  test("Erwähnung: In einem privaten Raum werden nur Mitglieder vorgeschlagen und erwähnt", async ({ browser }) => {
    const { a, b, bn } = await two(browser, "e3");
    await createRoom(a, "Intern", "private");
    const box = a.getByLabel("Nachricht", { exact: true });
    await box.fill("@" + bn.slice(0, 4));
    await a.waitForTimeout(500);
    await expect(a.getByRole("listbox")).toHaveCount(0); // B ist kein Mitglied

    // Namen trotzdem getippt: Die Erwähnung entsteht nicht, die Nachricht geht normal hinaus
    await write(a, `@${bn} bist du da?`);
    await expect(msgOf(a, "bist du da?")).toBeVisible();
    await expect(msgOf(a, "bist du da?").locator("mark.mention")).toHaveCount(0);
    await go(b, "#/");
    await expect(b.getByRole("link", { name: "Intern" })).toHaveCount(0);

    // Nach dem Eintragen wird B vorgeschlagen
    const roomId = decodeURIComponent(a.url().split("/raum/")[1]!);
    expect(await a.evaluate(async ([r, u]) => (await fetch(`/api/v1/rooms/${encodeURIComponent(r!)}/members/${u}`, { method: "PUT" })).status, [roomId, bn])).toBe(204);
    await box.fill("@" + bn.slice(0, 4));
    await expect(a.getByRole("listbox", { name: "Personen erwähnen" }).getByRole("option", { name: new RegExp("@" + bn) })).toBeVisible();
  });

  test("XSS: Anzeigename, Erwähnung und Direktnachricht bleiben Text", async ({ browser }) => {
    const { a, bn } = await two(browser, "x1");
    await openDM(a, bn, bn);
    await write(a, `<img src=x onerror="window.__pwned=1"> @${bn} <script>window.__pwned=2</script>`);
    await expect(msgOf(a, "<img src=x")).toBeVisible();
    expect(await a.evaluate(() => (window as unknown as { __pwned?: number }).__pwned)).toBeUndefined();
    await expect(log(a).locator("img")).toHaveCount(0);
  });
});
