import { expect, type Browser, type Page } from "@playwright/test";
import { newInvite, state } from "./server";

export const PW = "korrektes pferd batterie";

/** Legt über einen frischen Einladungslink ein Konto an. Die Sitzung ist danach angemeldet. */
export async function signUp(page: Page, role: "owner" | "member", name: string): Promise<void> {
  await page.goto(newInvite(role));
  await page.getByLabel("Benutzername").fill(name);
  await page.getByLabel("Anzeigename").fill(name);
  await page.getByLabel("Passwort", { exact: true }).fill(PW);
  await page.getByLabel("Passwort wiederholen").fill(PW);
  await page.getByRole("button", { name: "Konto anlegen" }).click();
  await expect(page.locator("main code", { hasText: `@${name}:${state().serverName}` })).toBeVisible();
}

/** Ein eigener Browser-Kontext = ein anderer Mensch mit eigenem Gerät. */
export async function person(browser: Browser, role: "owner" | "member", name: string): Promise<Page> {
  const page = await (await browser.newContext()).newPage();
  await signUp(page, role, name);
  return page;
}

export function log(page: Page) {
  return page.getByRole("log", { name: "Nachrichten" });
}

export async function openRoom(page: Page, name: string): Promise<void> {
  await page.getByRole("list", { name: "Räume" }).getByRole("link", { name }).click();
  await expect(page.getByRole("heading", { name, level: 1 })).toBeVisible();
}

export async function write(page: Page, text: string): Promise<void> {
  await page.getByLabel("Nachricht", { exact: true }).fill(text);
  await page.getByRole("button", { name: "Senden", exact: true }).click();
}

/** Raum anlegen: Knopf „+“ neben der Kategorie „Räume“ öffnet den Dialog (Vorschau-Stil). `encrypted`
 * (M2 S3 Auftrag Punkt 1) setzt den Schalter „Ende-zu-Ende verschlüsselt“ — nur bei `visibility: "private"`
 * sichtbar, setzt also voraus, dass der Aufrufer `encrypted` nur zusammen mit `"private"` übergibt. */
export async function createRoom(page: Page, name: string, visibility: "community" | "private", encrypted = false): Promise<void> {
  await page.getByRole("button", { name: "Raum anlegen" }).click();
  await page.getByLabel("Raumname").fill(name);
  await page.getByLabel("Sichtbarkeit").selectOption(visibility);
  if (encrypted) await page.getByLabel("Ende-zu-Ende verschlüsselt").check();
  await page.getByRole("button", { name: "Raum anlegen" }).last().click();
  await expect(page.getByRole("heading", { name, level: 1 })).toBeVisible();
}

/** Öffnet das Konto-Menü (Zahnrad in der Nutzerleiste), das Geräte/Einladungen/Passwort/Abmelden trägt. */
export async function openAccountMenu(page: Page) {
  await page.getByRole("button", { name: "Konto-Menü" }).click();
  return page.getByRole("navigation", { name: "Hauptmenü" });
}

/** Öffnet die Direktnachricht an `username` über die Suche hinter „+“ bei „Direktnachrichten“. Navigiert
 * zur Startseite dieses Tabs, falls er noch keine Seite geladen hat (neuer Tab eines Kontexts). */
export async function openDM(page: Page, username: string, display: string = username): Promise<void> {
  if (page.url() === "about:blank") await page.goto(state().baseURL + "/#/");
  await page.getByRole("button", { name: "Direktnachricht beginnen" }).click();
  await page.getByLabel("Konto suchen", { exact: true }).fill(username);
  await page.getByRole("button", { name: "Suchen" }).click();
  await page.getByRole("button", { name: `Direktnachricht an ${display}` }).click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText(display);
}
