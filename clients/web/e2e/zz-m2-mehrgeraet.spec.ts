// M2 Scheibe 6 (Kern), Abnahme laut docs/entwicklung/m2-s6-vertrag.md Abschnitt 9: ein Konto mit zwei Geräten.
// A1 = Anna, erster Browser-Kontext (erstes Gerät, hat den Kontoschlüssel). A2 = Anna, ZWEITER Kontext (zweites
// Gerät, Anmeldung mit Benutzername/Passwort). B = Ben. Alles gegen den echten Server, echte Krypto.
import { expect, test, type Page } from "@playwright/test";
import { openAccountMenu, openDM, person, PW, write } from "./helpers";
import { clearLoginThrottle, pgDump, state } from "./server";

async function waitForDevice(page: Page): Promise<void> {
  await page.waitForFunction(() => window.__e2e !== undefined, { timeout: 10_000 });
}

const lockClosed = (p: Page) => p.getByTitle(/^Ende-zu-Ende verschlüsselt/);
const home = (p: Page) => p.goto(state().baseURL + "/#/");
const msg = (p: Page, t: string) => p.locator("article.msg:not(.sending):not(.failed)", { hasText: t });

test.describe.serial("M2 Scheibe 6: mehrere Geräte je Konto im echten Browser", () => {
  test("A2 wird per Code gekoppelt, liest und schreibt; alter Verlauf kommt aus der Sicherung; nach dem Entfernen liest A2 nichts Neues", async ({ browser }) => {
    const a1 = await person(browser, "owner", "mganna");
    const b = await person(browser, "member", "mgben");
    await waitForDevice(a1);
    await waitForDevice(b);

    // 1. A1 und B: verschlüsselte DM mit „vorher 111“.
    await openDM(a1, "mgben");
    await expect(lockClosed(a1)).toBeVisible();
    await write(a1, "vorher 111");
    await expect(msg(a1, "vorher 111")).toBeVisible({ timeout: 5000 });
    await openDM(b, "mganna");
    await expect(msg(b, "vorher 111")).toBeVisible({ timeout: 5000 });

    // B schließt die DM (Startseite), BEVOR gekoppelt wird: So verpasst B das e2e.device_list_changed im
    // offenen Raum und muss A2 beim Senden selbst aufnehmen (Fund: Desktop-App las eine DM nicht, Chrome schon).
    await home(b);

    // 2. A2 meldet sich an → Balken „nicht gekoppelt“, Code anzeigen.
    const a2 = await (await browser.newContext()).newPage();
    clearLoginThrottle();
    await a2.goto(state().baseURL + "/#/anmelden");
    await a2.getByLabel("Benutzername").fill("mganna");
    await a2.getByLabel("Passwort", { exact: true }).fill(PW);
    await a2.getByRole("button", { name: "Anmelden" }).click();
    await waitForDevice(a2);
    const banner = a2.getByRole("region", { name: "Gerät nicht gekoppelt" });
    await expect(banner).toBeVisible({ timeout: 10_000 });
    await banner.getByRole("button", { name: "Koppeln" }).click();
    const codeEl = a2.getByLabel("Kopplungscode");
    await expect(codeEl).toHaveText(/^\d{3} \d{3}$/);
    const code = (await codeEl.textContent())!.trim();

    // A1 koppelt unter „Meine Geräte“: Code eingeben, Gerätename prüfen, bestätigen.
    await (await openAccountMenu(a1)).getByRole("link", { name: "Geräte" }).click();
    await a1.getByRole("button", { name: "Gerät koppeln" }).click();
    const dlg = a1.getByRole("dialog", { name: "Gerät koppeln" });
    await dlg.getByLabel("Kopplungscode").fill(code);
    await dlg.getByRole("button", { name: /Weiter|Suchen|Prüfen/ }).click();
    await expect(dlg.getByText(/koppeln\?/)).toBeVisible();
    await dlg.getByRole("button", { name: "Koppeln", exact: true }).click();

    // 3. A2 meldet „Gekoppelt“, Balken weg.
    await expect(a2.getByText("Gekoppelt.")).toBeVisible({ timeout: 10_000 });
    await a2.getByRole("dialog", { name: "Gerät koppeln" }).getByRole("button", { name: "Schließen" }).click();
    await expect(banner).toHaveCount(0);

    // B öffnet die DM erst jetzt wieder und schreibt „nachher 222“ → A1 und A2 lesen es.
    await openDM(b, "mganna");
    await write(b, "nachher 222");
    await expect(msg(b, "nachher 222")).toBeVisible({ timeout: 5000 });
    await home(a1); // A1 steht noch auf „Meine Geräte“ (ohne Seitenleiste)
    await openDM(a1, "mgben");
    await expect(msg(a1, "nachher 222")).toBeVisible({ timeout: 5000 });
    await openDM(a2, "mgben");
    await expect(msg(a2, "nachher 222")).toBeVisible({ timeout: 5000 });

    // A2 schreibt „von A2 333“ → A1 und B lesen es.
    await write(a2, "von A2 333");
    await expect(msg(a2, "von A2 333")).toBeVisible({ timeout: 5000 });
    await expect(msg(a1, "von A2 333")).toBeVisible({ timeout: 5000 });
    await expect(msg(b, "von A2 333")).toBeVisible({ timeout: 5000 });

    // 4. Seit M2 S5 (Vertrag Abschnitt 6 Punkt 2): A2 liest „vorher 111“ aus der Verlaufssicherung, obwohl
    // MLS die alte Epoche nicht hergibt. A1 hat beim Anmelden die Sicherung eingerichtet und die Nachricht
    // gesichert; die Kopplung hat A2 den Sicherungsschlüssel mitgegeben. Vorher stand hier der Platzhalter.
    await expect(msg(a2, "vorher 111")).toBeVisible({ timeout: 10_000 });
    await expect(a2.getByText("Konnte nicht entschlüsselt werden.")).toHaveCount(0);

    // 5. A1 entfernt A2 unter „Meine Geräte“; B schreibt „nach Widerruf 444“ → A1 liest es, A2 nicht.
    await (await openAccountMenu(a1)).getByRole("link", { name: "Geräte" }).click();
    a1.once("dialog", (d) => void d.accept());
    const rowA2 = a1.locator("li").filter({ hasNotText: "dieses Gerät" }).filter({ has: a1.getByRole("button", { name: "Entfernen" }) });
    await rowA2.getByRole("button", { name: "Entfernen" }).click();
    await expect(rowA2).toHaveCount(0, { timeout: 5000 });

    await write(b, "nach Widerruf 444");
    await expect(msg(b, "nach Widerruf 444")).toBeVisible({ timeout: 10_000 });
    await home(a1);
    await openDM(a1, "mgben");
    await expect(msg(a1, "nach Widerruf 444")).toBeVisible({ timeout: 5000 });
    // Seit M2 S5 (Vertrag Abschnitt 10a) beendet der Widerruf auch die Sitzung des Geräts: A2 landet nach
    // dem Neuladen auf der Anmeldung und sieht gar nichts mehr, erst recht nicht „nach Widerruf 444“.
    await a2.reload();
    await expect(a2.getByRole("heading", { name: "Anmelden" })).toBeVisible({ timeout: 10_000 });
    await expect(a2.getByText("nach Widerruf 444")).toHaveCount(0);

    // 6. Dump: keine der Klartexte in der Datenbank.
    const dump = pgDump();
    for (const t of ["vorher 111", "nachher 222", "von A2 333", "nach Widerruf 444"]) expect(dump).not.toContain(t);
  });

  test("Ein NICHT gekoppeltes zweites Gerät des Gegenübers blockiert das Senden nicht (Fund: unknown_device in Chrome)", async ({ browser }) => {
    const a = await person(browser, "owner", "ugcarla");
    const b1 = await person(browser, "member", "ugdirk");
    await waitForDevice(a);
    await waitForDevice(b1);

    // Dirk meldet sich auf einem zweiten Gerät an und koppelt es NICHT. Das Gerät lädt trotzdem KeyPackages
    // hoch (Vertrag S6 Abschnitt 2a), steht aber in keiner signierten Liste.
    const b2 = await (await browser.newContext()).newPage();
    clearLoginThrottle();
    await b2.goto(state().baseURL + "/#/anmelden");
    await b2.getByLabel("Benutzername").fill("ugdirk");
    await b2.getByLabel("Passwort", { exact: true }).fill(PW);
    await b2.getByRole("button", { name: "Anmelden" }).click();
    await waitForDevice(b2);
    await expect(b2.getByRole("region", { name: "Gerät nicht gekoppelt" })).toBeVisible({ timeout: 10_000 });

    // Carla schreibt Dirk eine neue verschlüsselte DM: Sie geht raus und Dirks gekoppeltes Gerät liest sie.
    await openDM(a, "ugdirk");
    await expect(lockClosed(a)).toBeVisible();
    await write(a, "trotz ungekoppeltem Gerät 555");
    await expect(msg(a, "trotz ungekoppeltem Gerät 555")).toBeVisible({ timeout: 10_000 });
    await expect(a.getByText(/Nicht gesendet/)).toHaveCount(0);
    await openDM(b1, "ugcarla");
    await expect(msg(b1, "trotz ungekoppeltem Gerät 555")).toBeVisible({ timeout: 10_000 });
    // Und zurück: Dirk antwortet vom gekoppelten Gerät, Carla liest es.
    await write(b1, "Antwort 666");
    await expect(msg(a, "Antwort 666")).toBeVisible({ timeout: 10_000 });
  });
});
