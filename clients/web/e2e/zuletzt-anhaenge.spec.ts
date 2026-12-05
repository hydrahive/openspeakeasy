import { expect, test, type Page } from "@playwright/test";
import { createRoom, log, openRoom, person } from "./helpers";
import { state } from "./server";

// Scheibe 5 (ADR 0009): Anhänge im echten Browser. Läuft nach den anderen Dateien (z < …), weil raeume.spec.ts
// einen Server ohne Räume erwartet. Eigene Konten und Räume je Test.

// 1×1-PNG, damit der Browser wirklich ein Bild dekodieren muss.
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");

const picker = (p: Page) => p.getByLabel("Dateien auswählen", { exact: true });
const msgOf = (p: Page, text: string) => log(p).locator("article.msg", { hasText: text });
const send = (p: Page) => p.getByRole("button", { name: "Senden", exact: true });

test.describe.serial("Anhänge im echten Browser", () => {
  test("Bild und Datei: A hängt an, B sieht das Bild und lädt die Datei herunter", async ({ browser }) => {
    const a = await person(browser, "owner", "owan1");
    const b = await person(browser, "member", "mean1");
    await createRoom(a, "Anhang-Dateien", "community");
    await openRoom(b, "Anhang-Dateien");

    await picker(a).setInputFiles([
      { name: "katze.png", mimeType: "image/png", buffer: PNG },
      { name: "notizen.txt", mimeType: "text/plain", buffer: Buffer.from("Zeile 1\nZeile 2\n") },
    ]);
    const pending = a.getByRole("list", { name: "Dateien für diese Nachricht" });
    await expect(pending.getByText("katze.png")).toBeVisible();
    await expect(pending.getByText("bereit")).toHaveCount(2);

    await a.getByLabel("Nachricht", { exact: true }).fill("Schau mal");
    await send(a).click();

    // B sieht beides ohne Neuladen; das Bild ist wirklich dekodiert (nicht nur ein kaputtes Symbol).
    const mb = msgOf(b, "Schau mal");
    const img = mb.getByRole("img", { name: "katze.png" });
    await expect(img).toBeVisible();
    await expect.poll(() => img.evaluate((el) => (el as HTMLImageElement).naturalWidth)).toBe(1);
    await expect(mb.getByText("notizen.txt")).toBeVisible();

    const dl = b.waitForEvent("download");
    await mb.getByRole("button", { name: "notizen.txt herunterladen" }).click();
    const d = await dl;
    expect(d.suggestedFilename()).toBe("notizen.txt");
    const path = await d.path();
    expect((await import("node:fs")).readFileSync(path, "utf8")).toBe("Zeile 1\nZeile 2\n");
  });

  test("Nur eine Datei ohne Text lässt sich senden; ohne beides ist Senden gesperrt", async ({ browser }) => {
    const a = await person(browser, "owner", "owan2");
    await createRoom(a, "Anhang-Nurdatei", "community");
    await expect(send(a)).toBeDisabled();
    await picker(a).setInputFiles({ name: "x.png", mimeType: "image/png", buffer: PNG });
    await expect(a.getByText("bereit")).toBeVisible();
    await expect(send(a)).toBeEnabled();
    await send(a).click();
    await expect(log(a).getByRole("img", { name: "x.png" })).toBeVisible();
    // das Feld ist danach leer, die Dateiliste auch
    await expect(a.getByRole("list", { name: "Dateien für diese Nachricht" })).toHaveCount(0);
  });

  test("Zu große Datei wird vor dem Hochladen abgelehnt, mit verständlichem Text", async ({ browser }) => {
    const a = await person(browser, "owner", "owan3");
    await createRoom(a, "Anhang-Gross", "community");
    const requests: string[] = [];
    a.on("request", (r) => r.url().includes("/attachments") && requests.push(r.method()));
    await picker(a).setInputFiles({ name: "riesig.bin", mimeType: "application/octet-stream", buffer: Buffer.alloc(25 * 1024 * 1024 + 1) });
    await expect(a.getByRole("alert")).toContainText("riesig.bin");
    await expect(a.getByRole("alert")).toContainText("zu groß");
    await expect(a.getByRole("list", { name: "Dateien für diese Nachricht" })).toHaveCount(0);
    expect(requests).toEqual([]); // nichts wurde hochgeladen
  });

  test("Eine Datei vor dem Senden wieder entfernen", async ({ browser }) => {
    const a = await person(browser, "owner", "owan4");
    await createRoom(a, "Anhang-Weg", "community");
    await picker(a).setInputFiles({ name: "doch-nicht.txt", mimeType: "text/plain", buffer: Buffer.from("x") });
    await expect(a.getByText("bereit")).toBeVisible();
    const del = a.waitForResponse((r) => r.url().includes("/api/v1/attachments/") && r.request().method() === "DELETE");
    await a.getByRole("button", { name: "doch-nicht.txt entfernen" }).click();
    expect((await del).status()).toBe(204);
    await expect(a.getByRole("list", { name: "Dateien für diese Nachricht" })).toHaveCount(0);
  });

  test("Löschen der Nachricht entfernt die Datei für alle; der alte Link liefert nichts mehr", async ({ browser }) => {
    const a = await person(browser, "owner", "owan5");
    const b = await person(browser, "member", "mean5");
    await createRoom(a, "Anhang-Loeschen", "community");
    await openRoom(b, "Anhang-Loeschen");
    await picker(a).setInputFiles({ name: "geheim.png", mimeType: "image/png", buffer: PNG });
    await a.getByLabel("Nachricht", { exact: true }).fill("Vertraulich");
    await send(a).click();
    const img = msgOf(b, "Vertraulich").getByRole("img", { name: "geheim.png" });
    await expect(img).toBeVisible();
    const src = await img.getAttribute("src");
    expect(src).toContain("/api/v1/files/");

    await msgOf(a, "Vertraulich").getByRole("button", { name: "Löschen" }).click();
    await a.getByRole("button", { name: "Endgültig löschen" }).click();
    await expect(b.getByText("Diese Nachricht wurde gelöscht.")).toBeVisible();
    await expect(b.getByRole("img", { name: "geheim.png" })).toHaveCount(0);
    const r = await b.request.get(state().baseURL + src!);
    expect(r.status()).toBe(404);
  });

  test("Dateiname mit HTML bleibt Text; eine HTML-Datei wird nur heruntergeladen, nie angezeigt", async ({ browser }) => {
    const a = await person(browser, "owner", "owan6");
    await createRoom(a, "Anhang-Boese", "community");
    const alerts: string[] = [];
    a.on("dialog", (dlg) => {
      alerts.push(dlg.message());
      void dlg.dismiss();
    });
    await picker(a).setInputFiles({ name: "<img src=x onerror=alert(1)>.html", mimeType: "text/html", buffer: Buffer.from("<script>alert(2)</script>") });
    await expect(a.getByText("bereit")).toBeVisible();
    await a.getByLabel("Nachricht", { exact: true }).fill("Datei");
    await send(a).click();
    const m = msgOf(a, "Datei");
    await expect(m.getByText("<img src=x onerror=alert(1)>.html")).toBeVisible(); // als Text
    await expect(m.getByRole("img")).toHaveCount(0);
    const dl = a.waitForEvent("download");
    await m.getByRole("button", { name: /herunterladen/ }).click();
    await dl;
    expect(alerts).toEqual([]);
  });

  test("Wer nicht im privaten Raum ist, bekommt weder Link noch Datei und kann den Link eines Mitglieds nicht umschreiben", async ({ browser }) => {
    const a = await person(browser, "owner", "owan7");
    const c = await person(browser, "member", "mean7");
    await createRoom(a, "Anhang-Privat", "private");
    await picker(a).setInputFiles({ name: "intern.png", mimeType: "image/png", buffer: PNG });
    await a.getByLabel("Nachricht", { exact: true }).fill("Intern");
    await send(a).click();
    const src = await msgOf(a, "Intern").getByRole("img", { name: "intern.png" }).getAttribute("src");
    expect(src).toBeTruthy();
    const base = state().baseURL;
    // Das Mitglied a bekommt die Datei.
    expect((await a.request.get(base + src!)).status()).toBe(200);
    // Der Link trägt die Kennung von a; c kann ihn nicht auf sich umschreiben (Signatur) …
    const [path, tok] = src!.split("?t=");
    const parts = tok!.split(".");
    parts[1] = "999999";
    expect((await c.request.get(base + path + "?t=" + parts.join("."))).status()).toBe(403);
    // … und c selbst bekommt weder einen Link vom Server noch die Datei ohne Link.
    const id = path!.split("/").pop()!;
    const lk = await c.request.get(base + "/api/v1/attachments/" + id + "/link");
    expect(lk.status()).toBe(403);
    expect((await c.request.get(base + path)).status()).toBe(403);
  });
});
