import { expect, test, type Page } from "@playwright/test";
import { person, signUp } from "./helpers";
import { state } from "./server";

// Scheibe 5 (ADR 0008), Test T9 aus dem Plan: Hartes Schließen des Tabs, Status „offline“ bei anderen nach
// höchstens 15 Sekunden. Läuft nach den anderen Dateien (z < …), eigene Konten.

const dot = (p: Page, name: string) => p.getByRole("list", { name: "Direktnachrichten" }).getByRole("listitem").filter({ hasText: name }).getByRole("img");

async function openDM(p: Page, username: string) {
  await p.goto(state().baseURL + "/#/");
  await p.getByLabel("Konto suchen", { exact: true }).fill(username);
  await p.getByRole("button", { name: "Suchen" }).click();
  await p.getByRole("button", { name: `Direktnachricht an ${username}` }).click();
  await expect(p.getByRole("heading", { level: 1 })).toContainText(username);
}

test.describe.serial("Anwesenheit im echten Browser", () => {
  test("T9: A sieht B online, B schließt den Tab hart, A sieht B nach höchstens 15 s offline; B kommt zurück", async ({ browser }) => {
    const a = await person(browser, "owner", "owpr1");
    const ctxB = await browser.newContext();
    const b = await ctxB.newPage();
    // B legt ein Konto an und öffnet die DM zu A, damit A die Unterhaltung in der Liste hat.
    await signUp(b, "member", "mepr1");
    await openDM(b, "owpr1");

    await a.goto(state().baseURL + "/#/");
    await expect(dot(a, "mepr1")).toHaveAttribute("aria-label", "online", { timeout: 5_000 });

    // Hart schließen: Der Kontext wird verworfen, die Verbindung reißt ohne ordentlichen Abschied.
    const saved = await ctxB.storageState();
    const t0 = Date.now();
    await ctxB.close();
    await expect(dot(a, "mepr1")).toHaveAttribute("aria-label", "offline", { timeout: 15_000 });
    const dauer = (Date.now() - t0) / 1000;
    expect(dauer).toBeLessThanOrEqual(15);
    console.log(`T9: offline nach ${dauer.toFixed(1)} s`);

    // B kommt mit seiner gespeicherten Sitzung zurück (wie ein Nutzer, der sein Gerät wieder öffnet). Eine neue
    // Anmeldung wäre hier falsch: Die Login-Sperre aus konten.spec.ts gilt für die gemeinsame Test-Adresse.
    const b2 = await (await browser.newContext({ storageState: saved })).newPage();
    await b2.goto(state().baseURL + "/#/");
    await expect(b2.getByRole("link", { name: "Geräte" })).toBeVisible();
    await expect(dot(a, "mepr1")).toHaveAttribute("aria-label", "online", { timeout: 5_000 });
  });

  test("Ein zweiter Tab desselben Kontos hält es online, wenn der erste schließt", async ({ browser }) => {
    const a = await person(browser, "owner", "owpr2");
    const ctxB = await browser.newContext();
    const b1 = await ctxB.newPage();
    await signUp(b1, "member", "mepr2");
    await openDM(b1, "owpr2");
    const b2 = await ctxB.newPage();
    await b2.goto(state().baseURL + "/#/");
    await expect(b2.getByRole("link", { name: "Geräte" })).toBeVisible();

    await a.goto(state().baseURL + "/#/");
    await expect(dot(a, "mepr2")).toHaveAttribute("aria-label", "online", { timeout: 5_000 });
    await b1.close();
    await a.waitForTimeout(6_000); // länger als die Schonfrist und ein Takt
    await expect(dot(a, "mepr2")).toHaveAttribute("aria-label", "online");
  });
});
