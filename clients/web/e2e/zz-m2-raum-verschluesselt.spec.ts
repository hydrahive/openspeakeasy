import { expect, test, type Page } from "@playwright/test";
import { createRoom, openDM, person, signUp, write } from "./helpers";
import { pgDump, state } from "./server";

// M2 Scheibe 3, Abnahme-Test (Vertrag docs/entwicklung/m2-s3-vertrag.md Abschnitt 6): drei echte Browser
// tauschen über den echten Server in einem verschlüsselten PRIVATEN RAUM (nicht nur DM, S2) Nachrichten
// aus; nach dem Entfernen eines Mitglieds kann es nichts mehr lesen. Eigene Konten, jedes nur in EINEM
// Profil (ein Gerät je Konto, wie m2-dm-verschluesselt.spec.ts).
//
// ACHTUNG Dateiname: "zz-" sorgt dafür, dass dieses Spec ALPHABETISCH NACH raeume.spec.ts läuft — das
// erwartet beim ersten Test einen Server ohne Räume, dieses Spec legt aber selbst Räume an.

/** Wartet, bis die stille Geräteregistrierung (init() in e2eDevice.ts) durchgelaufen ist (Muster
 * m2-dm-verschluesselt.spec.ts/m2-geraete.spec.ts). */
async function waitForDevice(page: Page): Promise<void> {
  await page.waitForFunction(() => window.__e2e !== undefined, { timeout: 10_000 });
}

const lockClosed = (p: Page) => p.getByTitle(/^Ende-zu-Ende verschlüsselt/);

/** Trägt `username` über „Mitglieder verwalten“ ein oder aus (gleicher Fluss wie raeume.spec.ts, hier mit
 * Rückgabe der sichtbaren Statusmeldung, falls ein Aufrufer sie prüfen will). */
async function manageMember(owner: Page, username: string, add: boolean): Promise<void> {
  await owner.getByLabel("Benutzername").fill(username);
  await owner.getByRole("button", { name: add ? "Hinzufügen" : "Entfernen" }).click();
  const expected = add ? `${username} ist jetzt Mitglied.` : `${username} ist kein Mitglied mehr.`;
  await expect(owner.getByRole("status").filter({ hasText: expected })).toBeVisible();
}

test.describe.serial("M2 Scheibe 3: verschlüsselte private Räume im echten Browser", () => {
  test("A legt einen verschlüsselten Raum an, fügt B/C hinzu; A entfernt C; B liest weiter, C nicht mehr; DB ohne Klartext; Nichtmitglied 403; B verlässt den Raum", async ({ browser }) => {
    const a = await person(browser, "owner", "raum3a");
    const b = await person(browser, "member", "raum3b");
    // C: Websocket-Rahmen ab der Anmeldung mitschreiben (Fall c, unten) — der Listener muss VOR der
    // ersten Verbindung (die schon während signUp entsteht, sobald die Anmeldung durch ist) hängen,
    // sonst verpasst `page.on("websocket")` die einzige Verbindung dieser Seite.
    const ctxC = await browser.newContext();
    const c = await ctxC.newPage();
    const cFrames: string[] = [];
    c.on("websocket", (ws) => {
      ws.on("framereceived", (f) => cFrames.push(typeof f.payload === "string" ? f.payload : f.payload.toString()));
    });
    await signUp(c, "member", "raum3c");
    // D: Konto des Servers, wird NIE Mitglied dieses Raums (Fall e).
    const d = await person(browser, "member", "raum3d");

    await waitForDevice(a);
    await waitForDevice(b);
    await waitForDevice(c);

    // a) Raum anlegen (Schalter „Ende-zu-Ende verschlüsselt“), B und C hinzufügen.
    await createRoom(a, "Geheimprojekt", "private", true);
    await expect(lockClosed(a)).toBeVisible();
    const roomId = decodeURIComponent(a.url().split("/raum/")[1]!);

    await a.getByText("Mitglieder verwalten").click();
    await manageMember(a, "raum3b", true);
    await manageMember(a, "raum3c", true);

    // b) A schreibt, B und C lesen entschlüsselt (< 2 s).
    const t0 = Date.now();
    await write(a, "geheimer Text 4711");

    await b.goto(state().baseURL + "/#/raum/" + encodeURIComponent(roomId));
    await expect(lockClosed(b)).toBeVisible();
    await expect(b.locator("article.msg", { hasText: "geheimer Text 4711" })).toBeVisible({ timeout: 2000 });
    const bMs = Date.now() - t0;
    console.log(`M2 S3 Fall b: Zustellung "geheimer Text 4711" bei B nach ${bMs} ms (verlangt: < 2000 ms)`);
    expect(bMs).toBeLessThan(2000);

    const t1 = Date.now();
    await c.goto(state().baseURL + "/#/raum/" + encodeURIComponent(roomId));
    await expect(lockClosed(c)).toBeVisible();
    await expect(c.locator("article.msg", { hasText: "geheimer Text 4711" })).toBeVisible({ timeout: 2000 });
    const cMs = Date.now() - t1;
    console.log(`M2 S3 Fall b: Zustellung "geheimer Text 4711" bei C nach ${cMs} ms (verlangt: < 2000 ms)`);
    expect(cMs).toBeLessThan(2000);

    // c) A entfernt C: Systemzeile bei A und B, A schreibt danach, B liest es, C NICHT (weder entschlüsselt
    // noch überhaupt ein Rahmen mit diesem Ereignis — C ist nach dem Remove-Commit kein WS-Abonnent des
    // Raums mehr, der Server stellt ihm nichts mehr zu, Vertrag Abschnitt 6: "Cs WebSocket-Verkehr enthält
    // das Ereignis nicht").
    cFrames.length = 0; // nur Rahmen NACH dem Entfernen zählen
    await manageMember(a, "raum3c", false);
    await expect(a.getByText("raum3c wurde entfernt.")).toBeVisible();
    await expect(b.getByText("raum3c wurde entfernt.")).toBeVisible({ timeout: 3000 });

    await write(a, "nach dem Entfernen 0815");
    await expect(b.locator("article.msg", { hasText: "nach dem Entfernen 0815" })).toBeVisible({ timeout: 2000 });
    // C: entweder verliert die offene Seite den Zugriff (ended-Hinweis, Vertrag "Raum nicht mehr
    // verfügbar"/"nicht mehr Mitglied") oder zeigt die Nachricht jedenfalls nicht entschlüsselt an.
    await c.waitForTimeout(1500); // derselbe Zeitrahmen wie der 1,5s-Check in raeume.spec.ts (Verbindungsabbruch)
    await expect(c.getByText("nach dem Entfernen 0815")).toHaveCount(0);
    expect(cFrames.some((f) => f.includes("nach dem Entfernen 0815"))).toBe(false);

    // d) DB-Prüfung: weder "geheimer Text 4711" noch "nach dem Entfernen 0815" im Klartext.
    const dump = pgDump();
    expect(dump).not.toContain("geheimer Text 4711");
    expect(dump).not.toContain("nach dem Entfernen 0815");

    // Gegenprobe (wie m2-dm-verschluesselt.spec.ts): eine Klartext-DM mit eigenem Marker, Geräteregistrierung
    // blockiert, taucht im Dump auf — belegt, dass pgDump() tatsächlich den aktuellen Inhalt zeigt.
    const ctxPlain = await browser.newContext();
    const plainPage = await ctxPlain.newPage();
    await ctxPlain.route("**/api/v1/e2e/devices", (route) => route.abort());
    await signUp(plainPage, "owner", "raum3e");
    await person(browser, "member", "raum3f");
    await openDM(plainPage, "raum3f");
    const plainMarker = "klartext-marker-raum3-9931";
    await write(plainPage, plainMarker);
    await expect(plainPage.locator("article.msg", { hasText: plainMarker })).toBeVisible();
    // „sichtbar“ gilt schon für die eigene, noch laufende Sendung (article.msg mine sending) — erst warten,
    // bis der Server sie bestätigt hat, sonst liest der Dump unter Last manchmal vor dem Speichern.
    await expect(plainPage.locator("article.msg.sending", { hasText: plainMarker })).toHaveCount(0);
    expect(pgDump()).toContain(plainMarker);

    // e) Nichtmitglied D: GET .../events über Ds eigene Sitzung -> 403.
    const denied = await d.request.get(`${state().baseURL}/api/v1/rooms/${encodeURIComponent(roomId)}/events`);
    expect(denied.status()).toBe(403);
    expect(await denied.text()).not.toContain("geheimer Text 4711");

    // f) B verlässt den Raum über „Raum verlassen“; A schreibt danach; B kann nicht mehr lesen.
    await b.getByRole("button", { name: "Raum verlassen" }).click();
    await b.getByRole("button", { name: "Wirklich verlassen" }).click();
    await expect(b.getByRole("heading", { name: "Noch kein Raum gewählt" })).toBeVisible();
    // Die Sidebar-Raumliste lädt nur bei neuen Ungelesen-Zählern nach (shared.tsx useRoomsState), nicht
    // automatisch bei einer Mitgliedschaftsänderung ohne neue Nachricht — ein Neuladen zeigt den
    // tatsächlichen (serverseitigen) Stand, wie raeume.spec.ts es bei ähnlichen Fällen auch tut.
    await b.reload();
    await expect(b.getByRole("list", { name: "Räume" }).getByRole("link", { name: "Geheimprojekt" })).toHaveCount(0);

    await write(a, "nach Bs Austritt 2206");
    await b.goto(state().baseURL + "/#/raum/" + encodeURIComponent(roomId));
    await expect(b.getByRole("heading", { name: "Raum nicht verfügbar" })).toBeVisible();
    await expect(b.getByText("nach Bs Austritt 2206")).toHaveCount(0);
    expect(pgDump()).not.toContain("nach Bs Austritt 2206");
  });
});
