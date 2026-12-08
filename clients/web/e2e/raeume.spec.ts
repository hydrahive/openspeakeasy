import { expect, test } from "@playwright/test";
import { createRoom, log, openRoom, person, write } from "./helpers";
import { state } from "./server";

// ACHTUNG Reihenfolge: Der erste Test erwartet einen Server ohne Räume. Playwright führt Dateien alphabetisch aus;
// Dateien, die offene Räume anlegen (verlauf-nachrichten.spec.ts), müssen deshalb NACH dieser heißen.
//
// Die Tests dieser Datei legen ihre Konten selbst per Einladung an und melden sich nie an:
// Die Sperre nach Fehlversuchen gilt je Adresse und würde sonst die Tests in anderen Dateien treffen.

test.describe.serial("Räume und Nachrichten im echten Browser", () => {
  test("T4: A schreibt, B sieht es binnen einer Sekunde; Neuladen zeigt den Verlauf; Hinweis zur Verschlüsselung", async ({ browser }) => {
    const a = await person(browser, "owner", "rita");
    const b = await person(browser, "member", "ben");
    await expect(b.getByText("Es gibt noch keinen Raum, den du sehen kannst.")).toBeVisible();
    await createRoom(a, "Allgemein", "community");
    // Hinweis zur Verschlüsselung steht im Raum als Schloss-Symbol mit Tooltip im Raumkopf.
    await expect(a.getByTitle("Nicht Ende-zu-Ende verschlüsselt: Der Betreiber dieses Servers kann diese Nachrichten technisch lesen.")).toBeVisible();

    await b.reload();
    await openRoom(b, "Allgemein");
    await expect(log(b).getByText("Raum angelegt.")).toBeVisible();

    const t0 = Date.now();
    await write(a, "Hallo Ben");
    await expect(log(b).getByText("Hallo Ben")).toBeVisible({ timeout: 1000 });
    expect(Date.now() - t0).toBeLessThan(1500);
    await expect(log(a).getByText("Hallo Ben")).toHaveCount(1); // keine Doppelanzeige beim Absender

    await write(b, "Hallo Rita");
    await expect(log(a).getByText("Hallo Rita")).toBeVisible({ timeout: 1000 });

    // Neuladen: derselbe Verlauf in derselben Reihenfolge
    await b.reload();
    await expect(log(b).locator("article.msg .body")).toHaveText(["Hallo Ben", "Hallo Rita"]);
    // Auf die fertige Ansicht warten (Systemzeile „Raum angelegt.“ an seq 1 erscheint nach dem Neuladen
    // nicht im selben Moment wie die Nachrichten), statt die Positionen einmalig und ggf. zu früh zu lesen.
    await expect(log(b).locator("[data-seq]")).toHaveCount(3);
    const seqs = await log(b).locator("[data-seq]").evaluateAll((els) => els.map((e) => Number(e.getAttribute("data-seq"))));
    expect(seqs).toEqual([1, 2, 3]);
  });

  test("Mehrzeilig mit Einrückung bleibt erhalten; Enter sendet, Umschalt+Enter macht eine neue Zeile", async ({ browser }) => {
    const a = await person(browser, "member", "mira");
    await a.goto(state().baseURL + "/");
    await openRoom(a, "Allgemein");
    const box = a.getByLabel("Nachricht", { exact: true });
    await box.fill("");
    await box.pressSequentially("erste Zeile");
    await box.press("Shift+Enter");
    await box.pressSequentially("\tzweite, eingerückt");
    await box.press("Enter");
    const body = log(a).locator("article.msg .body").last();
    await expect(body).toContainText("zweite, eingerückt");
    expect(await body.evaluate((e) => e.textContent)).toBe("erste Zeile\n\tzweite, eingerückt");
    await expect(box).toHaveValue(""); // Feld nach dem Senden leer
  });

  test("T7 (XSS): HTML und Skripte in Nachrichten werden als Text angezeigt und nie ausgeführt", async ({ browser }) => {
    const a = await person(browser, "member", "xena");
    const dialogs: string[] = [];
    a.on("dialog", (d) => {
      dialogs.push(d.message());
      void d.dismiss();
    });
    await a.goto(state().baseURL + "/");
    await openRoom(a, "Allgemein");
    const evil = `<script>alert(1)</script><img src=x onerror="alert(2)"><b>fett</b>`;
    await write(a, evil);
    const body = log(a).locator("article.msg .body").last();
    await expect(body).toHaveText(evil);
    // Es dürfen nur unsere eigenen Textelemente darin stehen, nie ein Element aus dem Nachrichtentext:
    const tags = await body.locator("*").evaluateAll((els) => els.map((x) => x.tagName.toLowerCase()));
    expect(tags.filter((t) => t !== "span")).toEqual([]);
    expect(await body.locator("script, img, b, iframe, svg, a").count()).toBe(0);
    await a.waitForTimeout(300);
    expect(dialogs).toEqual([]);
    // dasselbe nach dem Neuladen (Verlauf vom Server)
    await a.reload();
    await expect(log(a).locator("article.msg .body").last()).toHaveText(evil);
    expect(await log(a).locator("img, script, b").count()).toBe(0);
  });

  test("Private Räume: unsichtbar für Nicht-Mitglieder, Eintragen und Entfernen wirken sofort in der offenen Seite", async ({ browser }) => {
    const owner = await person(browser, "owner", "olga");
    const pia = await person(browser, "member", "pia");
    await createRoom(owner, "Projekt", "private");
    await write(owner, "nur für Mitglieder");
    const roomUrl = owner.url();

    // Pia sieht den Raum nicht in der Liste und nicht über die Adresse
    await expect(pia.getByRole("link", { name: "Projekt" })).toHaveCount(0);
    await pia.goto(roomUrl);
    await expect(pia.getByRole("heading", { name: "Raum nicht verfügbar" })).toBeVisible();
    await expect(pia.getByText("nur für Mitglieder")).toHaveCount(0);
    // Auch direkt an der Schnittstelle: 403 ohne Inhalt
    const roomId = decodeURIComponent(roomUrl.split("/raum/")[1]!);
    const denied = await pia.request.get(`${state().baseURL}/api/v1/rooms/${encodeURIComponent(roomId)}/events`);
    expect(denied.status()).toBe(403);
    expect(await denied.text()).not.toContain("nur für Mitglieder");

    // Besitzerin trägt Pia ein
    await owner.getByText("Mitglieder verwalten").click();
    await owner.getByLabel("Benutzername").fill("pia");
    await owner.getByRole("button", { name: "Hinzufügen" }).click();
    await expect(owner.getByRole("status").filter({ hasText: "pia ist jetzt Mitglied." })).toBeVisible();

    await pia.goto(state().baseURL + "/");
    await openRoom(pia, "Projekt");
    await expect(log(pia).getByText("nur für Mitglieder")).toBeVisible();
    await write(pia, "danke fürs Eintragen");
    await expect(log(owner).getByText("danke fürs Eintragen")).toBeVisible({ timeout: 1500 });

    // Entfernen: Pias offene Seite verliert den Zugriff, ohne dass sie etwas tut
    await owner.getByLabel("Benutzername").fill("pia");
    await owner.getByRole("button", { name: "Entfernen" }).click();
    await expect(owner.getByRole("status").filter({ hasText: "pia ist kein Mitglied mehr." })).toBeVisible();
    await expect(pia.getByRole("alert").filter({ hasText: "nicht mehr Mitglied" })).toBeVisible({ timeout: 3000 });
    await expect(pia.getByLabel("Nachricht", { exact: true })).toHaveCount(0);
    await write(owner, "Pia sollte das nicht mehr sehen");
    await pia.waitForTimeout(500);
    await expect(pia.getByText("Pia sollte das nicht mehr sehen")).toHaveCount(0);

    // Mitglieder (keine Besitzer) sehen die Verwaltung nie
    await expect(pia.getByText("Mitglieder verwalten")).toHaveCount(0);
  });

  test("Mitglieder legen keine Räume an; ungültige Raumnamen zeigen eine Meldung", async ({ browser }) => {
    const m = await person(browser, "member", "mona");
    // Mitglieder sehen den „+“-Knopf neben der Kategorie „Räume“ nicht (nur Besitzer dürfen Räume anlegen).
    await expect(m.getByRole("button", { name: "Raum anlegen" })).toHaveCount(0);
    const res = await m.request.post(`${state().baseURL}/api/v1/rooms`, {
      data: { name: "Schwarzmarkt", visibility: "community" },
      headers: { Origin: state().baseURL },
    });
    expect(res.status()).toBe(403);

    const o = await person(browser, "owner", "otto");
    await o.getByRole("button", { name: "Raum anlegen" }).click();
    await o.getByLabel("Raumname").fill("   ");
    await o.getByRole("button", { name: "Raum anlegen" }).last().click();
    await expect(o.getByRole("alert")).toContainText("Raumname muss 1 bis 64 Zeichen");
  });

  test("Verbindungsabbruch: Anzeige, automatisches Wiederverbinden, nichts geht verloren, nichts kommt doppelt", async ({ browser }) => {
    const ctx = await browser.newContext();
    const a = await ctx.newPage();
    let dropServer: (() => void) | null = null;
    let connections = 0;
    // Eigene Verbindung dazwischenschalten, damit der Test sie gezielt kappen kann
    await a.routeWebSocket(/\/api\/v1\/ws$/, (ws) => {
      connections++;
      const server = ws.connectToServer();
      dropServer = () => void server.close();
    });
    const { signUp } = await import("./helpers");
    await signUp(a, "owner", "walter");
    const b = await person(browser, "member", "bert");

    await createRoom(a, "Leitung", "community");
    await b.goto(state().baseURL + "/");
    await openRoom(b, "Leitung");
    await write(a, "vor dem Abbruch");
    await expect(log(b).getByText("vor dem Abbruch")).toBeVisible();
    await expect.poll(() => connections).toBeGreaterThanOrEqual(1);
    const before = connections;

    dropServer!();
    await expect(a.getByRole("status").filter({ hasText: /Keine Verbindung|Verbinde/ })).toBeVisible({ timeout: 3000 });

    // Während A getrennt ist, schreibt B
    await write(b, "während A weg ist 1");
    await write(b, "während A weg ist 2");

    // A verbindet sich selbst wieder (Wartezeit 1 s) und holt alles nach
    await expect(a.getByRole("status").filter({ hasText: /Keine Verbindung|Verbinde/ })).toHaveCount(0, { timeout: 8000 });
    expect(connections).toBeGreaterThan(before);
    await expect(log(a).getByText("während A weg ist 1")).toHaveCount(1);
    await expect(log(a).getByText("während A weg ist 2")).toHaveCount(1);
    await expect(log(a).getByText("vor dem Abbruch")).toHaveCount(1);

    // A kann danach wieder senden, und B sieht es genau einmal
    await write(a, "wieder da");
    await expect(log(b).getByText("wieder da")).toHaveCount(1, { timeout: 2000 });
    const seqs = await log(a).locator("[data-seq]").evaluateAll((els) => els.map((e) => Number(e.getAttribute("data-seq"))));
    expect(seqs).toEqual(seqs.map((_, i) => i + 1)); // lückenlos ab 1, keine Doppelten
  });

  test("Ältere Nachrichten werden auf Wunsch nachgeladen, lückenlos", async ({ browser }) => {
    const a = await person(browser, "owner", "nora");
    await createRoom(a, "Archiv", "community");
    // 60 Nachrichten über die Schnittstelle des Browsers: mehr als die erste Seite (50)
    const roomId = decodeURIComponent(a.url().split("/raum/")[1]!);
    await a.evaluate(
      async ([room, n]) => {
        for (let i = 1; i <= (n as number); i++) {
          const r = await fetch(`/api/v1/rooms/${encodeURIComponent(room as string)}/events`, {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ type: "chat.message.v1", content: { body: `Nachricht ${i}` }, txn_id: `bulk${i}` }),
          });
          if (!r.ok) throw new Error(String(r.status));
        }
      },
      [roomId, 60],
    );
    await a.reload();
    await expect(log(a).locator("article.msg")).toHaveCount(50);
    await expect(log(a).getByText("Nachricht 60", { exact: true })).toBeVisible();
    await expect(log(a).getByText("Nachricht 11", { exact: true })).toBeVisible();
    await expect(log(a).getByText("Nachricht 10", { exact: true })).toHaveCount(0);
    await log(a).getByRole("button", { name: "Ältere Nachrichten laden" }).click();
    await expect(log(a).locator("article.msg")).toHaveCount(60);
    await expect(log(a).getByRole("button", { name: "Ältere Nachrichten laden" })).toHaveCount(0); // ab seq 1 alles da
    await expect(log(a).getByText("Raum angelegt.")).toBeVisible();
    const texts = await log(a).locator("article.msg .body").allTextContents();
    expect(texts).toEqual(Array.from({ length: 60 }, (_, i) => `Nachricht ${i + 1}`));
  });
});
