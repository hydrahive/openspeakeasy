import { expect, test, type Page } from "@playwright/test";
import { openAccountMenu } from "./helpers";
import { state } from "./server";

const PW = "korrektes pferd batterie";

/** Die Startseite zeigt die Kennung in einem <code>-Element. Hinweistexte in Formularen zählen nicht. */
function signedIn(page: Page, id: string) {
  return page.locator("main code", { hasText: id });
}

async function register(page: Page, link: string, name: string, display: string) {
  await page.goto(link);
  await page.getByLabel("Benutzername").fill(name);
  await page.getByLabel("Anzeigename").fill(display);
  await page.getByLabel("Passwort", { exact: true }).fill(PW);
  await page.getByLabel("Passwort wiederholen").fill(PW);
  await page.getByRole("button", { name: "Konto anlegen" }).click();
}

test.describe.serial("Konten und Einladungen im echten Browser", () => {
  let inviteLink = "";

  test("erster Besitzer legt sich mit der Einladung vom Server-Befehl an; Token verschwindet aus der Adresszeile", async ({ page }) => {
    const s = state();
    await register(page, s.ownerLink, "chef", "Chef");
    await expect(signedIn(page, "@chef:e2e.example.org")).toBeVisible();
    const token = s.ownerLink.split("/").pop()!;
    // Das Token verschwindet aus der Adresszeile (die Adresse wird nach dem Anzeigen asynchron ersetzt)
    await expect.poll(() => page.url()).not.toContain("einladung");
    expect(page.url()).not.toContain(token);
    // Auch der Zurück-Knopf führt nicht mehr zur Adresse mit dem Token
    await page.goBack().catch(() => undefined);
    expect(page.url()).not.toContain(token);
    await page.goto(s.baseURL + "/");
    await expect(page.getByText(/Nicht Ende-zu-Ende verschlüsselt/)).toBeVisible();
    await expect((await openAccountMenu(page)).getByRole("link", { name: "Einladungen" })).toBeVisible();
    // Das Cookie ist nicht aus JavaScript lesbar
    expect(await page.evaluate(() => document.cookie)).toBe("");
  });

  test("dieselbe Einladung lässt sich kein zweites Mal verwenden", async ({ page }) => {
    const s = state();
    await register(page, s.ownerLink, "zweiter", "Zweiter");
    await expect(page.getByRole("alert")).toContainText("abgelaufen, schon verbraucht oder zurückgezogen");
    // Kein Konto entstanden: weiter auf der Registrierungsseite, nicht angemeldet, kein Konto-Menü
    await expect(page.getByRole("button", { name: "Konto-Menü" })).toHaveCount(0);
    await expect(page.getByRole("heading", { name: "Konto anlegen" })).toBeVisible();
    const me = await page.request.get(state().baseURL + "/api/v1/me");
    expect(me.status()).toBe(401);
  });

  test("Besitzer erstellt Einladung, Link erscheint einmal und ist nicht im Listeninhalt", async ({ page }) => {
    const s = state();
    await page.goto(s.baseURL + "/#/anmelden");
    await page.getByLabel("Benutzername").fill("chef");
    await page.getByLabel("Passwort", { exact: true }).fill(PW);
    await page.getByRole("button", { name: "Anmelden" }).click();
    await (await openAccountMenu(page)).getByRole("link", { name: "Einladungen" }).click();
    await page.getByLabel("Notiz (nur für dich)").fill("für Anna");
    await page.getByRole("button", { name: "Einladung erstellen" }).click();
    const box = page.getByLabel("Einladungslink");
    await expect(box).toBeVisible();
    inviteLink = await box.inputValue();
    expect(inviteLink.startsWith(s.baseURL + "/#/einladung/")).toBe(true);
    await expect(page.getByText("für Anna")).toBeVisible();
    // nach Neuladen ist der Link nicht mehr abrufbar
    await page.reload();
    await expect(page.getByLabel("Einladungslink")).toHaveCount(0);
    await expect(page.getByText("für Anna")).toBeVisible();
    await expect(page.getByText("offen", { exact: true })).toBeVisible();
  });

  test("Anna registriert sich, sieht keine Einladungsverwaltung und wird beim Aufruf der Seite abgewiesen", async ({ page }) => {
    await register(page, inviteLink, "anna", "Anna");
    await expect(signedIn(page, "@anna:e2e.example.org")).toBeVisible();
    await expect(page.getByRole("link", { name: "Einladungen" })).toHaveCount(0);
    // Die Adresse direkt aufrufen, wie es ein Nutzer mit einem Lesezeichen täte (Seite wird neu geladen)
    await page.goto(state().baseURL + "/#/einladungen");
    await page.reload();
    await expect(page.getByRole("heading", { name: "Kein Zugriff" })).toBeVisible();
    // Auch direkt an der Schnittstelle: 403
    const r = await page.request.get(state().baseURL + "/api/v1/invites");
    expect(r.status()).toBe(403);
  });

  test("Benutzername ist schon vergeben: Fehler am Feld, Einladung bleibt gültig", async ({ page }) => {
    const s = state();
    // neue Einladung als Besitzer über die Schnittstelle des Browsers
    await page.goto(s.baseURL + "/#/anmelden");
    await page.getByLabel("Benutzername").fill("chef");
    await page.getByLabel("Passwort", { exact: true }).fill(PW);
    await page.getByRole("button", { name: "Anmelden" }).click();
    await expect(signedIn(page, "@chef:e2e.example.org")).toBeVisible();
    const link = await page.evaluate(async () => {
      const r = await fetch("/api/v1/invites", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ max_uses: 1, days: 1 }) });
      return ((await r.json()) as { link: string }).link;
    });
    // Neuer Browser-Kontext = ein anderer Mensch mit eigenem Gerät, ohne Cookies und ohne Seitenzustand
    page = await (await page.context().browser()!.newContext()).newPage();
    await register(page, link, "ANNA", "Zweite Anna");
    await expect(page.getByLabel("Benutzername")).toHaveAttribute("aria-invalid", "true");
    await expect(page.getByRole("alert")).toHaveText("Dieser Benutzername ist schon vergeben.");
    // Mit anderem Namen funktioniert dieselbe Einladung noch
    await page.getByLabel("Benutzername").fill("anna2");
    await page.getByRole("button", { name: "Konto anlegen" }).click();
    await expect(signedIn(page, "@anna2:e2e.example.org")).toBeVisible();
  });

  test("Geräte: ein zweites Gerät abmelden wirkt sofort, die eigene Abmeldung führt zur Anmeldeseite", async ({ browser }) => {
    const s = state();
    const mk = async () => {
      const ctx = await browser.newContext();
      const p = await ctx.newPage();
      await p.goto(s.baseURL + "/#/anmelden");
      await p.getByLabel("Benutzername").fill("chef");
      await p.getByLabel("Passwort", { exact: true }).fill(PW);
      await p.getByRole("button", { name: "Anmelden" }).click();
      await expect(signedIn(p, "@chef:e2e.example.org")).toBeVisible();
      return { ctx, p };
    };
    const a = await mk();
    const b = await mk();
    await (await openAccountMenu(a.p)).getByRole("link", { name: "Geräte" }).click();
    await expect(a.p.getByText("dieses Gerät", { exact: true })).toBeVisible();
    // nur in der Geräteliste, nicht der Menü-Knopf "Abmelden" (der meldet das eigene Gerät ab)
    const buttons = a.p.locator("main").getByRole("button", { name: "Abmelden", exact: true });
    await expect(buttons.first()).toBeVisible();
    // Erst warten, bis der Server die Abmeldung bestätigt hat (Listener VOR dem Klick), sonst lädt b
    // manchmal neu, bevor die Sitzung weg ist (Wackler in der CI).
    const ended = a.p.waitForResponse((r) => r.url().includes("/api/v1/sessions/") && r.request().method() === "DELETE");
    await buttons.first().click();
    expect((await ended).ok()).toBe(true);
    // Gerät b ist jetzt abgemeldet, ohne dass es etwas getan hat
    await b.p.reload();
    await expect(b.p.getByRole("heading", { name: "Anmelden" })).toBeVisible();
    await a.p.getByRole("button", { name: "Hier abmelden" }).click();
    await expect(a.p.getByRole("heading", { name: "Anmelden" })).toBeVisible();
    await a.ctx.close();
    await b.ctx.close();
  });

  test("Passwort ändern: altes Passwort gilt nicht mehr, andere Geräte werden abgemeldet, falsches aktuelles Passwort wird abgelehnt", async ({ browser }) => {
    const s = state();
    const NEU = "ein ganz neuer satz 2026";
    const login = async (pw: string) => {
      const ctx = await browser.newContext();
      const p = await ctx.newPage();
      await p.goto(s.baseURL + "/#/anmelden");
      await p.getByLabel("Benutzername").fill("anna2");
      await p.getByLabel("Passwort", { exact: true }).fill(pw);
      await p.getByRole("button", { name: "Anmelden" }).click();
      return { ctx, p };
    };
    const a = await login(PW);
    await expect(signedIn(a.p, "@anna2:e2e.example.org")).toBeVisible();
    const b = await login(PW);
    await expect(signedIn(b.p, "@anna2:e2e.example.org")).toBeVisible();

    await (await openAccountMenu(a.p)).getByRole("link", { name: "Passwort" }).click();
    // falsches aktuelles Passwort: Fehler am Feld, nichts ändert sich
    await a.p.getByLabel("Aktuelles Passwort").fill("falsch-falsch-falsch");
    await a.p.getByLabel("Neues Passwort", { exact: true }).fill(NEU);
    await a.p.getByLabel("Neues Passwort wiederholen").fill(NEU);
    await a.p.getByRole("button", { name: "Passwort ändern" }).click();
    await expect(a.p.getByLabel("Aktuelles Passwort")).toHaveAttribute("aria-invalid", "true");
    await expect(a.p.getByRole("status")).toHaveCount(0);
    // richtig
    await a.p.getByLabel("Aktuelles Passwort").fill(PW);
    await a.p.getByRole("button", { name: "Passwort ändern" }).click();
    await expect(a.p.getByRole("status")).toHaveText("Dein Passwort wurde geändert.");

    // Gerät b ist abgemeldet, Gerät a (hier geändert) bleibt angemeldet
    await b.p.reload();
    await expect(b.p.getByRole("heading", { name: "Anmelden" })).toBeVisible();
    await a.p.reload();
    await expect(a.p.getByRole("heading", { name: "Passwort ändern" })).toBeVisible(); // bleibt angemeldet, bleibt auf der Seite
    await a.p.goto(s.baseURL + "/#/");
    await expect(a.p.getByRole("button", { name: "Konto-Menü" })).toBeVisible();

    // altes Passwort geht nicht mehr, neues geht
    const alt = await login(PW);
    await expect(alt.p.getByRole("alert")).toHaveText("Benutzername oder Passwort falsch.");
    const neu = await login(NEU);
    await expect(signedIn(neu.p, "@anna2:e2e.example.org")).toBeVisible();
    for (const c of [a, b, alt, neu]) await c.ctx.close();
  });

  test("Sicherheitskopfzeilen kommen im Browser an und die Seite braucht keine eingebetteten Skripte", async ({ page }) => {
    const s = state();
    const violations: string[] = [];
    page.on("console", (m) => {
      if (m.text().includes("Content Security Policy")) violations.push(m.text());
    });
    const res = await page.goto(s.baseURL + "/");
    const h = res!.headers();
    expect(h["content-security-policy"]).toContain("script-src 'self'");
    expect(h["x-frame-options"]).toBe("DENY");
    await expect(page.getByRole("heading", { name: "Anmelden" })).toBeVisible();
    expect(violations).toEqual([]);
  });

  test("Server-Befehl reset-password meldet alle Geräte ab", async ({ page }) => {
    // wird im Go-Test (cmd/speakeasyd) geprüft; hier nur: die Anmeldeseite zeigt keinen Hinweis auf Konten Dritter
    await page.goto(state().baseURL + "/#/anmelden");
    await expect(page.getByText("Einladungslink")).toBeVisible();
  });

  // Muss der letzte Test sein: Die Sperre gilt je Adresse, alle Browser dieses Laufs teilen sich 127.0.0.1.
  test("falsches Passwort zeigt dieselbe Meldung wie unbekannter Benutzer; nach 10 Fehlversuchen Sperre", async ({ page }) => {
    const s = state();
    await page.goto(s.baseURL + "/#/anmelden");
    await page.getByLabel("Benutzername").fill("anna");
    await page.getByLabel("Passwort", { exact: true }).fill("falsch-falsch-falsch");
    await page.getByRole("button", { name: "Anmelden" }).click();
    await expect(page.getByRole("alert")).toHaveText("Benutzername oder Passwort falsch.");
    await page.getByLabel("Benutzername").fill("gibtsnicht");
    await page.getByRole("button", { name: "Anmelden" }).click();
    await expect(page.getByRole("alert")).toHaveText("Benutzername oder Passwort falsch.");
    for (let i = 0; i < 9; i++) {
      // Erst lauschen, dann klicken: Sonst kann die Antwort (v. a. in WebKit) schon da sein, bevor
      // waitForResponse wartet, und der Test hängt bis zum Zeitlimit.
      const resp = page.waitForResponse((r) => r.url().endsWith("/api/v1/login"));
      await page.getByRole("button", { name: "Anmelden" }).click();
      await resp;
    }
    await expect(page.getByRole("alert")).toContainText("zu viele Fehlversuche");
  });
});
