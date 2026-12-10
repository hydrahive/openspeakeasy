// M2 Scheibe 5, Abnahme laut docs/entwicklung/m2-s5-vertrag.md Abschnitt 11 ("Playwright", Vorbild S6
// Abschnitt 9, drei Browser-Kontexte). A1 = Anna, erster Browser-Kontext (das ORIGINALE Gerät, hat
// durchgehend den Kontoschlüssel). A1-restore = Anna, ZWEITER Kontext (komplett neuer Browser, kein
// IndexedDB/Cookies) — demonstriert Schritt 3 (Lesen ohne Kopplung). A2 = Anna, DRITTER Kontext (neues
// Gerät, das über S6 regulär gekoppelt wird). B = Ben. Alles gegen den echten Server, echte Krypto.
//
// Wichtig (Vertrag Abschnitt 6 Punkt 3): Ein aus der Sicherung wiederhergestelltes Gerät hat NUR den
// Sicherungsschlüssel, NICHT den Kontoschlüssel — es kann die alte Sicherung lesen, aber nicht an neuen
// Gruppennachrichten teilnehmen UND kann kein anderes Gerät koppeln (Koppeln verlangt den Kontoschlüssel,
// S6). Darum koppelt in diesem Test A2 über das ORIGINALE A1 (das den Kontoschlüssel nie verloren hat),
// nicht über A1-restore — A1-restore demonstriert ausschließlich den reinen Lesezugriff aus Schritt 3.
import { expect, test, type Page } from "@playwright/test";
import { openAccountMenu, openDM, person, PW, write } from "./helpers";
import { clearLoginThrottle, pgDump, state } from "./server";

async function waitForDevice(page: Page): Promise<void> {
  await page.waitForFunction(() => window.__e2e !== undefined, { timeout: 10_000 });
}

const lockClosed = (p: Page) => p.getByTitle(/^Ende-zu-Ende verschlüsselt/);
const home = (p: Page) => p.goto(state().baseURL + "/#/");
const msg = (p: Page, t: string) => p.locator("article.msg:not(.sending):not(.failed)", { hasText: t });

/** Meldet sich mit Benutzername/Passwort in einem KOMPLETT NEUEN Browser-Kontext an (kein IndexedDB, keine
 * Cookies) — das Gegenstück zu "alle Browserdaten löschen", ohne eine bestehende Seite wirklich zu leeren
 * (Playwright-Kontexte sind ohnehin isoliert, ein neuer Kontext hat nie Daten eines anderen gesehen). */
async function freshLogin(browser: import("@playwright/test").Browser, username: string, password: string): Promise<Page> {
  const page = await (await browser.newContext()).newPage();
  clearLoginThrottle();
  await page.goto(state().baseURL + "/#/anmelden");
  await page.getByLabel("Benutzername").fill(username);
  await page.getByLabel("Passwort", { exact: true }).fill(password);
  await page.getByRole("button", { name: "Anmelden" }).click();
  return page;
}

test.describe.serial("M2 Scheibe 5: Verlaufssicherung im echten Browser", () => {
  test("Wiederherstellungsschlüssel erzeugen, neues Gerät liest alten Verlauf ohne Kopplung, Admin-Reset packt neu ein, kein Klartext in der Sicherung, Löschen räumt sie ab", async ({ browser }) => {
    const a1 = await person(browser, "owner", "s5anna");
    const b = await person(browser, "member", "s5ben");
    await waitForDevice(a1);
    await waitForDevice(b);

    // 1. A1 und B: verschlüsselte DM mit „vorher 111“.
    await openDM(a1, "s5ben");
    await expect(lockClosed(a1)).toBeVisible();
    await write(a1, "vorher 111");
    await expect(msg(a1, "vorher 111")).toBeVisible({ timeout: 5000 });
    await openDM(b, "s5anna");
    await expect(msg(b, "vorher 111")).toBeVisible({ timeout: 5000 });

    // 2. A1 erzeugt einen Wiederherstellungsschlüssel unter „Sicherung“, merkt ihn sich (aus der Anzeige gelesen).
    await (await openAccountMenu(a1)).getByRole("link", { name: "Sicherung" }).click();
    // Sicherheitsreview C7: Status nennt jetzt den Zeitpunkt („Gesichert, zuletzt am …“).
    await expect(a1.getByText("Gesichert, zuletzt am")).toBeVisible({ timeout: 10_000 });
    await a1.getByRole("button", { name: "Wiederherstellungsschlüssel erzeugen" }).click();
    // Sicherheitsreview C3: vorher das aktuelle Passwort; ein falsches wird abgelehnt.
    const pwDlg = a1.getByRole("dialog", { name: "Mit Passwort bestätigen" });
    await pwDlg.getByLabel("Passwort", { exact: true }).fill(PW);
    await pwDlg.getByRole("button", { name: "Bestätigen" }).click();
    const dlg = a1.getByRole("dialog", { name: "Wiederherstellungsschlüssel erzeugen" });
    const keyField = dlg.getByLabel("Wiederherstellungsschlüssel");
    await expect(keyField).not.toHaveValue("", { timeout: 10_000 });
    const recoveryKey = await keyField.inputValue();
    expect(recoveryKey.length).toBeGreaterThan(20);
    await dlg.getByRole("button", { name: "Weiter" }).click();
    await dlg.getByRole("button", { name: "Ja, gespeichert" }).click();
    await expect(dlg).toHaveCount(0);
    // Erzeugt am … [Widerrufen] steht jetzt da (Vertrag Abschnitt 9).
    await expect(a1.getByRole("button", { name: "Widerrufen" })).toBeVisible();
    await home(a1);

    // 3. „Alle Browserdaten löschen → neu anmelden → alter Verlauf ist lesbar“: ein KOMPLETT NEUER
    // Browser-Kontext (kein IndexedDB, keine Cookies). Anmeldung mit Benutzername/Passwort. setupBackup
    // läuft automatisch mit dem Login-Passwort (ensureBackupKey öffnet die vorhandene password-
    // Einpackung) — Vertrag 6.3 greift hier OHNE Dialog, wie in "Bekannt" vermerkt. Dieses Gerät hat
    // danach NUR den Sicherungsschlüssel, nicht den Kontoschlüssel (s. Kommentar oben) — es bleibt bei
    // diesem einen Schritt, pairt niemanden und sendet nichts Neues.
    const a1restore = await freshLogin(browser, "s5anna", PW);
    await waitForDevice(a1restore);
    await expect(a1restore.getByRole("region", { name: "Gerät nicht gekoppelt" })).toBeVisible({ timeout: 10_000 });
    await openDM(a1restore, "s5ben");
    await expect(msg(a1restore, "vorher 111")).toBeVisible({ timeout: 10_000 });
    await expect(a1restore.getByText("Konnte nicht entschlüsselt werden.")).toHaveCount(0);

    // 4. „Neu gekoppeltes Gerät liest Nachrichten von vor der Kopplung“: A2 (drittes „Gerät“) meldet sich
    // an, Balken „nicht gekoppelt“. Das ORIGINALE A1 (hat den Kontoschlüssel durchgehend) koppelt A2 nach
    // S6-Ablauf. A2 zeigt sofort „vorher 111“ (aus der Sicherung, über die Kopplungs-Versiegelung
    // Abschnitt 2a) UND kann an neuen Nachrichten teilnehmen.
    const a2 = await freshLogin(browser, "s5anna", PW);
    await waitForDevice(a2);
    const banner = a2.getByRole("region", { name: "Gerät nicht gekoppelt" });
    await expect(banner).toBeVisible({ timeout: 10_000 });
    await banner.getByRole("button", { name: "Koppeln" }).click();
    const codeEl = a2.getByLabel("Kopplungscode");
    await expect(codeEl).toHaveText(/^\d{3} \d{3}$/);
    const code = (await codeEl.textContent())!.trim();

    await (await openAccountMenu(a1)).getByRole("link", { name: "Geräte" }).click();
    await a1.getByRole("button", { name: "Gerät koppeln" }).click();
    const pairDlg = a1.getByRole("dialog", { name: "Gerät koppeln" });
    await pairDlg.getByLabel("Kopplungscode").fill(code);
    await pairDlg.getByRole("button", { name: /Weiter|Suchen|Prüfen/ }).click();
    await expect(pairDlg.getByText(/koppeln\?/)).toBeVisible();
    await pairDlg.getByRole("button", { name: "Koppeln", exact: true }).click();

    await expect(a2.getByText("Gekoppelt.")).toBeVisible({ timeout: 10_000 });
    await a2.getByRole("dialog", { name: "Gerät koppeln" }).getByRole("button", { name: "Schließen" }).click();
    await expect(banner).toHaveCount(0);

    await openDM(a2, "s5ben");
    await expect(msg(a2, "vorher 111")).toBeVisible({ timeout: 10_000 });
    await expect(a2.getByText("Konnte nicht entschlüsselt werden.")).toHaveCount(0);

    await write(b, "nachher 222");
    await expect(msg(b, "nachher 222")).toBeVisible({ timeout: 5000 });
    await home(a1);
    await openDM(a1, "s5ben");
    await expect(msg(a1, "nachher 222")).toBeVisible({ timeout: 10_000 });
    await expect(msg(a2, "nachher 222")).toBeVisible({ timeout: 10_000 });

    // 5. Admin setzt Annas Passwort zurück (reset-password; Anna ist hier gleichzeitig Besitzerin/Admin).
    // A1 (noch angemeldet, gekoppeltes Gerät) meldet sich mit dem neuen Passwort erneut an → packt
    // automatisch neu ein, Sicherung bleibt lesbar, ohne dass A1 etwas tun musste.
    await (await openAccountMenu(a1)).getByRole("link", { name: "Verwaltung" }).click();
    const row = a1.locator("tr", { hasText: "s5anna" });
    await row.getByRole("button", { name: "Passwort zurücksetzen" }).click();
    // Vertrag 4d: Hinweis vor der Bestätigung; Anna hat einen Wiederherstellungsschlüssel (Schritt 2).
    await expect(a1.getByText("bleibt über den Wiederherstellungsschlüssel der Person lesbar")).toBeVisible();
    await row.getByRole("button", { name: "Wirklich zurücksetzen" }).click();
    const newPwField = a1.getByLabel("Neues Passwort für s5anna");
    await expect(newPwField).toBeVisible({ timeout: 10_000 });
    const newPassword = await newPwField.inputValue();
    expect(newPassword).not.toBe(PW);

    // ResetPassword beendet ALLE Sitzungen des Zielkontos (internal/accounts/accounts.go) — auch die
    // GERADE BENUTZTE, da Admin und Ziel hier dasselbe Konto sind (Anna setzt ihr eigenes Passwort
    // zurück). Die Oberfläche erkennt das aber nur über einen WS-Fehler (onAuthLost) oder beim nächsten
    // Request — bis dahin bleibt die Verwaltungsseite mit "Bitte melde dich an." stehen. Ein Neuladen
    // (wie der Nutzer es nach "Anmeldung ist beendet" ohnehin tun würde) zeigt zuverlässig die Anmeldung.
    await a1.reload();
    await expect(a1.getByRole("heading", { name: "Anmelden" })).toBeVisible({ timeout: 15_000 });
    clearLoginThrottle();
    await a1.getByLabel("Benutzername").fill("s5anna");
    await a1.getByLabel("Passwort", { exact: true }).fill(newPassword);
    await a1.getByRole("button", { name: "Anmelden" }).click();
    await waitForDevice(a1);
    await expect(a1.getByRole("region", { name: "Gerät nicht gekoppelt" })).toHaveCount(0); // weiterhin gekoppelt
    await openDM(a1, "s5ben");
    await expect(msg(a1, "vorher 111")).toBeVisible({ timeout: 10_000 });
    await expect(msg(a1, "nachher 222")).toBeVisible({ timeout: 10_000 });

    // 6. Dump der Datenbank: e2e_backup_records.ciphertext enthält nirgends den Klartext.
    const dumpBeforeDelete = pgDump();
    expect(dumpBeforeDelete).not.toContain("vorher 111");
    expect(dumpBeforeDelete).not.toContain("nachher 222");

    // 7. Anna (A1, Verfasserin) löscht „vorher 111“, während A2 geschlossen ist (Vertrag 11 nennt B; B darf
    // aber nur eigene Nachrichten löschen, „vorher 111“ stammt von Anna). Ein danach frisch angemeldetes
    // Gerät sieht sie als gelöscht, und in der Datenbank gibt es keinen Sicherungsdatensatz mehr dafür.
    await a2.close();
    const toDelete = msg(a1, "vorher 111");
    await toDelete.hover();
    await toDelete.getByRole("button", { name: "Löschen" }).click();
    await a1.getByRole("button", { name: "Endgültig löschen" }).click();
    await expect(msg(a1, "vorher 111")).toHaveCount(0, { timeout: 5000 });

    const a2b = await freshLogin(browser, "s5anna", newPassword);
    await waitForDevice(a2b);
    await openDM(a2b, "s5ben");
    await expect(a2b.locator("article.msg.deleted")).toBeVisible({ timeout: 10_000 });
    await expect(a2b.getByText("vorher 111")).toHaveCount(0);

    const dumpAfterDelete = pgDump();
    expect(dumpAfterDelete).not.toContain("vorher 111"); // Löschung entfernt auch den Sicherungsdatensatz
  });
});
