import { expect, test } from "@playwright/test";
import { createRoom, openAccountMenu, openRoom, person } from "./helpers";

// Nutzerkarte (Task 8975bbd0) und Verwaltungsseite (Task 90a6dbd4).
//
// ACHTUNG Reihenfolge: raeume.spec.ts und zaehler-dm.spec.ts erwarten einen Server ohne community-Räume
// zu Beginn (alphabetisch läuft diese Datei vor beiden). Darum hier nur ein PRIVATER Raum mit explizit
// eingetragenem Mitglied, kein offener (community) Raum, der sonst für jedes Konto sichtbar würde.
//
// ACHTUNG Reihenfolge (2): Diese Datei heißt bewusst "admin-..." statt "nutzerkarte...", damit sie
// alphabetisch VOR konten.spec.ts läuft. Deren letzter Test erzeugt absichtlich zu viele Fehlversuche
// und sperrt damit die Anmeldung je Adresse serverweit für 10 Minuten (siehe accounts.ThrottleWindow) —
// das würde den echten Formular-Login unten (Sperren/Entsperren-Test) treffen, obwohl der Benutzername
// und das Passwort stimmen.

test.describe.serial("Nutzerkarte und Verwaltung im echten Browser", () => {
  test("Klick auf ein Mitglied öffnet die Karte; „Nachricht senden“ öffnet die DM", async ({ browser }) => {
    const a = await person(browser, "owner", "nkchef");
    const b = await person(browser, "member", "nkanna");
    await createRoom(a, "Treffpunkt", "private");
    await a.getByText("Mitglieder verwalten").click();
    await a.getByLabel("Benutzername").fill("nkanna");
    await a.getByRole("button", { name: "Hinzufügen" }).click();
    await expect(a.getByRole("status").filter({ hasText: "nkanna ist jetzt Mitglied." })).toBeVisible();
    await b.reload();
    await openRoom(b, "Treffpunkt");

    // B öffnet die Karte über A in der rechten Mitgliederliste.
    const row = b.getByRole("complementary", { name: "Mitglieder" }).getByRole("button", { name: /nkchef/ });
    await row.click();
    const card = b.getByRole("dialog", { name: /Konto von/ });
    await expect(card).toBeVisible();
    await expect(card.getByText("@nkchef:" + "e2e.example.org")).toBeVisible();

    await card.getByRole("button", { name: "Nachricht senden" }).click();
    await expect(b.getByRole("heading", { level: 1 })).toContainText("nkchef", { timeout: 5000 });

    // Esc schließt eine erneut geöffnete Karte.
    await openRoom(b, "Treffpunkt");
    await b.getByRole("complementary", { name: "Mitglieder" }).getByRole("button", { name: /nkchef/ }).click();
    await expect(b.getByRole("dialog", { name: /Konto von/ })).toBeVisible();
    await b.keyboard.press("Escape");
    await expect(b.getByRole("dialog", { name: /Konto von/ })).toHaveCount(0);
  });

  test("Besitzer sperrt auf der Verwaltungsseite ein Konto; es kann sich nicht mehr anmelden; danach entsperrt", async ({ browser }) => {
    const owner = await person(browser, "owner", "nkverw");
    const target = await person(browser, "member", "nksperr");

    await owner.goto(owner.url().split("#")[0] + "#/verwaltung");
    await expect(owner.getByRole("heading", { name: "Verwaltung" })).toBeVisible();
    const row = owner.locator("tr", { hasText: "nksperr" });
    await expect(row).toBeVisible();
    await row.getByRole("button", { name: "Sperren" }).click();
    await row.getByRole("button", { name: "Wirklich sperren" }).click();
    await expect(row.getByText("gesperrt")).toBeVisible();

    // Das gesperrte Konto wird sofort abgemeldet (Sitzungen enden) und kann sich nicht erneut anmelden.
    await target.reload();
    await expect(target.getByRole("heading", { name: "Anmelden" })).toBeVisible({ timeout: 5000 });
    await target.getByLabel("Benutzername").fill("nksperr");
    await target.getByLabel("Passwort", { exact: true }).fill("korrektes pferd batterie");
    await target.getByRole("button", { name: "Anmelden" }).click();
    await expect(target.getByRole("alert")).toBeVisible();

    await row.getByRole("button", { name: "Entsperren" }).click();
    await expect(row.getByText("aktiv")).toBeVisible();
    await target.getByLabel("Benutzername").fill("nksperr");
    await target.getByLabel("Passwort", { exact: true }).fill("korrektes pferd batterie");
    await target.getByRole("button", { name: "Anmelden" }).click();
    await expect(target.getByRole("button", { name: "Konto-Menü" })).toBeVisible({ timeout: 5000 });
  });

  test("Ein Nicht-Besitzer sieht keinen Menüeintrag „Verwaltung“", async ({ browser }) => {
    const member = await person(browser, "member", "nkmember");
    const menu = await openAccountMenu(member);
    await expect(menu.getByRole("link", { name: "Verwaltung" })).toHaveCount(0);
  });
});
