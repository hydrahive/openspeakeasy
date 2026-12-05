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

export async function createRoom(page: Page, name: string, visibility: "community" | "private"): Promise<void> {
  await page.getByLabel("Raumname").fill(name);
  await page.getByLabel("Sichtbarkeit").selectOption(visibility);
  await page.getByRole("button", { name: "Raum anlegen" }).click();
  await expect(page.getByRole("heading", { name, level: 1 })).toBeVisible();
}
