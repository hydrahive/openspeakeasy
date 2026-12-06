// Kein Teil der Testsuite (eigener testDir, siehe playwright.shots.config.ts): erzeugt einmalig
// Bildschirmfotos der fertigen Ansichten für den Bericht des UI-Umbaus, nach _work/ui-umbau/bilder/.
import { mkdirSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, test, type Page } from "@playwright/test";
import { newInvite, state } from "../e2e/server";

const PW = "korrektes pferd batterie";
const outDir = resolve(dirname(fileURLToPath(import.meta.url)), "../../../_work/ui-umbau/bilder");
mkdirSync(outDir, { recursive: true });

async function register(page: Page, link: string, name: string, display: string) {
  await page.goto(link);
  await page.getByLabel("Benutzername").fill(name);
  await page.getByLabel("Anzeigename").fill(display);
  await page.getByLabel("Passwort", { exact: true }).fill(PW);
  await page.getByLabel("Passwort wiederholen").fill(PW);
  await page.getByRole("button", { name: "Konto anlegen" }).click();
  await expect(page.locator("main code", { hasText: "@" + name + ":" })).toBeVisible({ timeout: 10_000 });
}

async function send(page: Page, text: string) {
  await page.getByLabel("Nachricht", { exact: true }).fill(text);
  await page.getByRole("button", { name: "Senden", exact: true }).click();
}

test("Bildschirmfotos der fertigen Ansichten", async ({ browser }) => {
  const s = state();
  const ctxA = await browser.newContext({ viewport: { width: 1280, height: 800 }, permissions: ["microphone"] });
  const a = await ctxA.newPage();
  await register(a, s.ownerLink, "anna", "Anna");

  await a.getByLabel("Raumname").fill("Projekt X");
  await a.getByLabel("Sichtbarkeit").selectOption("community");
  await a.getByRole("button", { name: "Raum anlegen" }).click();
  await expect(a.getByRole("heading", { name: "Projekt X", level: 1 })).toBeVisible();

  const linkB = newInvite("member");
  const ctxB = await browser.newContext({ viewport: { width: 1280, height: 800 }, permissions: ["microphone"] });
  const b = await ctxB.newPage();
  await register(b, linkB, "boris", "Boris");
  await b.goto(s.baseURL + "/");
  await expect(b.getByRole("list", { name: "Räume" }).getByRole("link", { name: "Projekt X" })).toBeVisible({ timeout: 10_000 });
  await b.getByRole("list", { name: "Räume" }).getByRole("link", { name: "Projekt X" }).click();

  await send(a, "Mein Build bricht ab, sobald ich go vet laufen lasse. @boris hast du das schon gesehen?");
  await send(b, "```go\nfunc main() {\n\tsrv := New(cfg)\n}\n```\nProbier das mal.");
  await expect(a.getByText("Probier das mal.")).toBeVisible();
  await a.waitForTimeout(400);

  // Bild 1: Raumansicht (Verlauf, Eingabe, Mitgliederliste, Sidebar).
  await a.screenshot({ path: join(outDir, "01-raum.png") });

  // Bild 2: Direktnachricht.
  await a.goto(s.baseURL + "/#/");
  await a.getByLabel("Konto suchen", { exact: true }).fill("boris");
  await a.getByRole("button", { name: "Suchen" }).click();
  await a.getByRole("button", { name: "Direktnachricht an Boris" }).click();
  await expect(a.getByRole("heading", { level: 1 })).toContainText("Boris");
  await send(a, "Hast du kurz Zeit für ein Gespräch?");
  await a.waitForTimeout(300);
  await a.screenshot({ path: join(outDir, "02-direktnachricht.png") });

  // Bild 3: Anruf (Anrufleiste während des Gesprächs, Hinweis auf fehlende Ende-zu-Ende-Verschlüsselung).
  await a.getByRole("button", { name: "boris anrufen" }).click();
  await b.goto(s.baseURL + "/#/");
  await b.getByLabel("Konto suchen", { exact: true }).fill("anna");
  await b.getByRole("button", { name: "Suchen" }).click();
  await b.getByRole("button", { name: "Direktnachricht an Anna" }).click();
  await b.getByRole("alertdialog", { name: "Eingehender Anruf" }).getByRole("button", { name: "Annehmen" }).click();
  await expect(a.getByRole("region", { name: "Anrufleiste" })).toContainText(/Verbunden|Medienverbindung|Medienserver/, { timeout: 10_000 });
  await a.waitForTimeout(500);
  await a.screenshot({ path: join(outDir, "03-anruf.png") });
  await a.getByRole("region", { name: "Anrufleiste" }).getByRole("button", { name: "Auflegen" }).click();

  // Bild 4: Anmeldeseite (abgemeldeter Zustand).
  const ctxC = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const c = await ctxC.newPage();
  await c.goto(s.baseURL + "/#/anmelden");
  await expect(c.getByRole("heading", { name: "Anmelden" })).toBeVisible();
  await c.screenshot({ path: join(outDir, "04-anmeldung.png") });
  await ctxC.close();

  // Bild 5: schmales Fenster (Mobilansicht) auf der Raumseite.
  await a.setViewportSize({ width: 390, height: 844 });
  await a.goto(s.baseURL + "/#/");
  await a.getByRole("list", { name: "Räume" }).getByRole("link", { name: "Projekt X" }).click();
  await expect(a.getByRole("heading", { name: "Projekt X", level: 1 })).toBeVisible();
  await a.waitForTimeout(300);
  await a.screenshot({ path: join(outDir, "05-schmales-fenster.png") });

  await ctxA.close();
  await ctxB.close();
});
