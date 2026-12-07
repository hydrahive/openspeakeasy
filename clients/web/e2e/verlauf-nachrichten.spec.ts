import { expect, test, type Page } from "@playwright/test";
import { createRoom, log, openRoom, person, write } from "./helpers";
import { state } from "./server";

// Eigene Konten je Test, keine Anmeldung (siehe raeume.spec.ts).

async function twoInRoom(browser: import("@playwright/test").Browser, tag: string, roomName: string) {
  const a = await person(browser, "owner", "own" + tag);
  const b = await person(browser, "member", "mem" + tag);
  await createRoom(a, roomName, "community");
  await b.reload();
  await openRoom(b, roomName);
  return { a, b };
}

const msgOf = (p: Page, text: string) => log(p).locator("article.msg", { hasText: text });

test.describe.serial("Bearbeiten, Löschen, Fäden und Code im echten Browser", () => {
  test("T5: Nur die Verfasserin sieht Bearbeiten und Löschen; Bearbeitung erscheint bei beiden mit Vermerk", async ({ browser }) => {
    const { a, b } = await twoInRoom(browser, "t5a", "Bearbeiten");
    await write(a, "Erste Fassung");
    await expect(msgOf(b, "Erste Fassung")).toBeVisible();

    // Fremde sehen keine Knöpfe
    await expect(msgOf(b, "Erste Fassung").getByRole("button", { name: "Bearbeiten" })).toHaveCount(0);
    await expect(msgOf(b, "Erste Fassung").getByRole("button", { name: "Löschen" })).toHaveCount(0);

    await msgOf(a, "Erste Fassung").getByRole("button", { name: "Bearbeiten" }).click();
    await expect(a.getByText("Der bisherige Text bleibt gespeichert und abrufbar")).toBeVisible();
    await a.getByLabel("Neuer Text").fill("Zweite Fassung");
    await a.getByRole("button", { name: "Speichern" }).click();

    await expect(msgOf(b, "Zweite Fassung")).toBeVisible({ timeout: 1500 });
    await expect(b.getByText("Erste Fassung")).toHaveCount(0);
    await expect(msgOf(b, "Zweite Fassung").getByText("bearbeitet")).toBeVisible();
    await expect(msgOf(a, "Zweite Fassung").getByText("bearbeitet")).toBeVisible();
    // Neuladen: dasselbe
    await b.reload();
    await expect(msgOf(b, "Zweite Fassung").getByText("bearbeitet")).toBeVisible();
    await expect(log(b).locator("article.msg")).toHaveCount(1); // Bearbeitung ist keine eigene Nachricht
  });

  test("T5: Fremde Nachrichten sind auch über die Schnittstelle nicht änderbar (403), auch nicht für den Besitzer", async ({ browser }) => {
    const { a, b } = await twoInRoom(browser, "t5b", "Fremd");
    await write(b, "Bens Nachricht");
    await expect(msgOf(a, "Bens Nachricht")).toBeVisible();
    const id = await msgOf(a, "Bens Nachricht").getAttribute("data-event");
    const roomId = decodeURIComponent(a.url().split("/raum/")[1]!);
    for (const type of ["chat.delete.v1", "chat.edit.v1"]) {
      const res = await a.evaluate(
        async ([room, target, t]) => {
          const kind = String(t);
          const r = await fetch(`/api/v1/rooms/${encodeURIComponent(room as string)}/events`, {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ type: t, content: kind === "chat.edit.v1" ? { target, body: "gehackt" } : { target }, txn_id: "x" + kind.length }),
          });
          return r.status;
        },
        [roomId, id, type],
      );
      expect(res).toBe(403);
    }
    await expect(msgOf(b, "Bens Nachricht")).toBeVisible();
    await a.reload();
    await expect(msgOf(a, "Bens Nachricht")).toBeVisible();
  });

  test("T5: Löschen verschwindet bei beiden, auch nach Neuladen; vorher gibt es eine Rückfrage", async ({ browser }) => {
    const { a, b } = await twoInRoom(browser, "t5c", "Loeschen");
    const secret = "AKIAGEHEIMER-TOKEN-7731";
    await write(a, `mein Token ${secret}`);
    await expect(msgOf(b, secret)).toBeVisible();

    await msgOf(a, secret).getByRole("button", { name: "Löschen" }).click();
    await expect(a.getByRole("alertdialog", { name: "Löschen bestätigen" })).toContainText("endgültig entfernt");
    await a.getByRole("button", { name: "Abbrechen" }).click();
    await expect(msgOf(a, secret)).toBeVisible(); // abgebrochen: nichts passiert
    await expect(msgOf(b, secret)).toBeVisible();

    await msgOf(a, secret).getByRole("button", { name: "Löschen" }).click();
    await a.getByRole("button", { name: "Endgültig löschen" }).click();
    await expect(log(b).getByText("Diese Nachricht wurde gelöscht.")).toBeVisible({ timeout: 1500 });
    await expect(log(a).getByText("Diese Nachricht wurde gelöscht.")).toBeVisible();
    await expect(b.getByText(secret)).toHaveCount(0);
    await expect(a.getByText(secret)).toHaveCount(0);

    // Neuladen und Schnittstelle: der Text ist weg
    await b.reload();
    await expect(b.getByText(secret)).toHaveCount(0);
    await expect(log(b).getByText("Diese Nachricht wurde gelöscht.")).toBeVisible();
    const roomId = decodeURIComponent(a.url().split("/raum/")[1]!);
    for (const q of ["", "?before=0&limit=100", "?after=0"]) {
      const r = await b.request.get(`${state().baseURL}/api/v1/rooms/${encodeURIComponent(roomId)}/events${q}`);
      expect(await r.text()).not.toContain(secret);
    }
    // Eine gelöschte Nachricht bietet keine Knöpfe mehr an
    await expect(log(a).locator("article.msg.deleted").getByRole("button", { name: /Bearbeiten|Löschen/ })).toHaveCount(0);
  });

  test("T6: Antwort erscheint nur im Faden, der Zähler am Ursprung stimmt bei beiden Browsern", async ({ browser }) => {
    const { a, b } = await twoInRoom(browser, "t6a", "Faeden");
    await write(a, "Wie starte ich den Server?");
    await expect(msgOf(b, "Wie starte ich den Server?")).toBeVisible();
    await expect(msgOf(b, "Wie starte ich den Server?").getByRole("button", { name: "Antworten" })).toBeVisible();

    // B antwortet im Faden
    await msgOf(b, "Wie starte ich den Server?").getByRole("button", { name: "Antworten" }).click();
    const thread = b.getByRole("complementary", { name: "Faden" });
    await expect(thread).toBeVisible();
    await b.getByLabel("Antwort", { exact: true }).fill("Mit make build und dann ./bin/speakeasyd");
    await b.getByRole("button", { name: "Senden", exact: true }).last().click();
    await expect(thread.getByText("Mit make build und dann ./bin/speakeasyd")).toBeVisible();

    // Im Hauptverlauf beider Browser steht die Antwort NICHT, nur der Zähler
    await expect(log(b).getByText("Mit make build")).toHaveCount(0);
    await expect(log(a).getByText("Mit make build")).toHaveCount(0);
    await expect(msgOf(a, "Wie starte ich den Server?").getByRole("button", { name: "1 Antwort" })).toBeVisible({ timeout: 1500 });
    await expect(msgOf(b, "Wie starte ich den Server?").getByRole("button", { name: "1 Antwort" })).toBeVisible();

    // A öffnet den Faden und antwortet; der Zähler steigt bei beiden auf 2
    await msgOf(a, "Wie starte ich den Server?").getByRole("button", { name: "1 Antwort" }).click();
    const threadA = a.getByRole("complementary", { name: "Faden" });
    await expect(threadA.getByText("Mit make build")).toBeVisible();
    await a.getByLabel("Antwort", { exact: true }).fill("Danke!");
    await a.getByRole("button", { name: "Senden", exact: true }).last().click();
    await expect(msgOf(b, "Wie starte ich den Server?").getByRole("button", { name: "2 Antworten" })).toBeVisible({ timeout: 1500 });
    await expect(msgOf(a, "Wie starte ich den Server?").getByRole("button", { name: "2 Antworten" })).toBeVisible();
    await expect(log(a).getByText("Danke!")).toHaveCount(0); // auch nicht im Hauptverlauf des Absenders

    // Neuladen: Zähler und Verteilung bleiben
    await b.reload();
    await expect(msgOf(b, "Wie starte ich den Server?").getByRole("button", { name: "2 Antworten" })).toBeVisible();
    await expect(log(b).locator("article.msg")).toHaveCount(1);
    await msgOf(b, "Wie starte ich den Server?").getByRole("button", { name: "2 Antworten" }).click();
    await expect(b.getByRole("complementary", { name: "Faden" }).getByRole("log", { name: "Antworten" }).locator("article.msg")).toHaveCount(2);
  });

  test("T6: Eine gelöschte Antwort zählt nicht mehr und bleibt im Faden ohne Text; im Hauptverlauf nie", async ({ browser }) => {
    const { a, b } = await twoInRoom(browser, "t6b", "FadenLoeschen");
    await write(a, "Frage");
    await msgOf(b, "Frage").getByRole("button", { name: "Antworten" }).click();
    for (const t of ["Antwort eins", "Antwort zwei"]) {
      await b.getByLabel("Antwort", { exact: true }).fill(t);
      await b.getByRole("button", { name: "Senden", exact: true }).last().click();
      await expect(b.getByRole("complementary", { name: "Faden" }).getByText(t)).toBeVisible();
    }
    await expect(msgOf(a, "Frage").getByRole("button", { name: "2 Antworten" })).toBeVisible({ timeout: 1500 });
    const replies = b.getByRole("complementary", { name: "Faden" }).getByRole("log", { name: "Antworten" });
    await replies.locator("article.msg", { hasText: "Antwort eins" }).getByRole("button", { name: "Löschen" }).click();
    await b.getByRole("button", { name: "Endgültig löschen" }).click();
    await expect(replies.getByText("Diese Nachricht wurde gelöscht.")).toBeVisible();
    await expect(msgOf(a, "Frage").getByRole("button", { name: "1 Antwort" })).toBeVisible({ timeout: 1500 });
    await expect(log(a).getByText("Diese Nachricht wurde gelöscht.")).toHaveCount(0); // nie im Hauptverlauf
    await expect(log(b).getByText("Diese Nachricht wurde gelöscht.")).toHaveCount(0);
    await a.reload();
    await expect(log(a).getByText("Diese Nachricht wurde gelöscht.")).toHaveCount(0);
    await expect(msgOf(a, "Frage").getByRole("button", { name: "1 Antwort" })).toBeVisible();
    await expect(a.getByText("Antwort eins")).toHaveCount(0);
  });

  test("T6: Wird die Ursprungsnachricht gelöscht, bleiben die Antworten, neue sind nicht mehr möglich", async ({ browser }) => {
    const { a, b } = await twoInRoom(browser, "t6c", "Ursprung");
    await write(a, "Ursprung");
    await msgOf(b, "Ursprung").getByRole("button", { name: "Antworten" }).click();
    await b.getByLabel("Antwort", { exact: true }).fill("Eine Antwort");
    await b.getByRole("button", { name: "Senden", exact: true }).last().click();
    await expect(b.getByRole("complementary", { name: "Faden" }).getByText("Eine Antwort")).toBeVisible();

    await msgOf(a, "Ursprung").getByRole("button", { name: "Löschen" }).click();
    await a.getByRole("button", { name: "Endgültig löschen" }).click();
    await expect(log(b).getByText("Diese Nachricht wurde gelöscht.")).toBeVisible({ timeout: 1500 });
    // Der Faden bleibt erreichbar (über den Zähler), die Antwort steht noch da, Schreiben ist gesperrt
    await expect(b.getByRole("complementary", { name: "Faden" }).getByText("Die Ursprungsnachricht wurde gelöscht. Antworten sind nicht mehr möglich.")).toBeVisible();
    await expect(b.getByRole("complementary", { name: "Faden" }).getByText("Eine Antwort")).toBeVisible();
    await expect(b.getByLabel("Antwort", { exact: true })).toHaveCount(0);
    await expect(log(b).getByRole("button", { name: "1 Antwort" })).toBeVisible();
  });

  test("T7: Codeblock mit Sprache wird hervorgehoben, Kopieren liefert exakt den Quelltext (Zeilenumbrüche, Tabs, Leerzeichen am Zeilenende)", async ({ browser, context }) => {
    const a = await person(browser, "owner", "own" + "t7a");
    const ctx = a.context();
    await ctx.grantPermissions(["clipboard-read", "clipboard-write"], { origin: state().baseURL });
    await createRoom(a, "Code", "community");
    const code = 'func main() {\n\tfmt.Println("Hallo") // Gruss  \n\n\t\treturn 42\n}\n';
    await write(a, "Schau mal:\n```go\n" + code + "\n```\nund `make check` danach");

    const block = log(a).locator("figure.codeblock");
    await expect(block).toHaveCount(1);
    await expect(block.locator("figcaption .lang")).toHaveText("go");
    // hervorgehoben: Schlüsselwörter, Zeichenketten, Zahlen, Kommentare haben eigene Klassen
    await expect(block.locator("pre .t-keyword", { hasText: "func" })).toBeVisible();
    await expect(block.locator("pre .t-string", { hasText: '"Hallo"' })).toBeVisible();
    await expect(block.locator("pre .t-comment", { hasText: "// Gruss" })).toBeVisible();
    await expect(block.locator("pre .t-number", { hasText: "42" })).toBeVisible();
    // angezeigter Text = Quelltext
    expect(await block.locator("pre code").evaluate((el) => el.textContent)).toBe(code);
    // Code im Text
    await expect(log(a).locator("code.inline", { hasText: "make check" })).toBeVisible();
    await expect(log(a).getByText("Schau mal:")).toBeVisible();

    // Kopieren: genau der Quelltext in der Zwischenablage
    await block.getByRole("button", { name: "Code kopieren" }).click();
    await expect(block.getByText("Kopiert")).toBeVisible();
    const clip = await a.evaluate(() => navigator.clipboard.readText());
    expect(clip).toBe(code);
    expect(clip.includes("\t")).toBe(true);
    expect(clip.includes("Gruss  \n")).toBe(true); // Leerzeichen am Zeilenende bleiben
    // nach Neuladen aus dem Verlauf dasselbe
    await a.reload();
    await block.getByRole("button", { name: "Code kopieren" }).click();
    expect(await a.evaluate(() => navigator.clipboard.readText())).toBe(code);
    void context;
  });

  test("T7: Diff färbt Hinzugefügtes und Entferntes; der Text bleibt unverändert", async ({ browser }) => {
    const a = await person(browser, "owner", "own" + "t7b");
    await a.context().grantPermissions(["clipboard-read", "clipboard-write"], { origin: state().baseURL });
    await createRoom(a, "Diff", "community");
    const diff = "--- a/x.go\n+++ b/x.go\n@@ -1,3 +1,3 @@\n kontext\n-alt\n+neu\n";
    await write(a, "```diff\n" + diff + "```");
    const block = log(a).locator("figure.codeblock");
    await expect(block.locator(".d-add")).toHaveText("+neu");
    await expect(block.locator(".d-del")).toHaveText("-alt");
    await expect(block.locator(".d-hunk")).toHaveText("@@ -1,3 +1,3 @@");
    await expect(block.locator(".d-meta")).toHaveCount(2);
    // Farbe kommt wirklich an (nicht nur eine Klasse): Hintergründe von + und - unterscheiden sich vom Rest
    const bg = async (sel: string) => block.locator(sel).first().evaluate((el) => getComputedStyle(el).backgroundColor);
    const [add, del, ctx] = [await bg(".d-add"), await bg(".d-del"), await block.locator("pre").evaluate((el) => getComputedStyle(el).backgroundColor)];
    expect(add).not.toBe(del);
    expect(add).not.toBe(ctx);
    expect(del).not.toBe(ctx);
    expect(await block.locator("pre code").evaluate((el) => el.textContent)).toBe(diff.replace(/\n$/, ""));
    await block.getByRole("button", { name: "Code kopieren" }).click();
    expect(await a.evaluate(() => navigator.clipboard.readText())).toBe(diff.replace(/\n$/, ""));
  });

  test("T7 (XSS): <script>, <img onerror>, javascript:-Links und HTML in Code und Bearbeitungen bleiben Text", async ({ browser }) => {
    const a = await person(browser, "owner", "own" + "t7c");
    const dialogs: string[] = [];
    a.on("dialog", (d) => {
      dialogs.push(d.message());
      void d.dismiss();
    });
    await createRoom(a, "Xss", "community");
    const evil = '<script>alert(1)</script><img src=x onerror="alert(2)"><a href="javascript:alert(3)">klick</a>';
    await write(a, "Text " + evil + "\n```html\n" + evil + "\n```\nund `" + evil + "`");
    await a.waitForTimeout(300);
    // Echtes HTML aus Nutzereingabe darf nie entstehen. Die eigenen Bedienungs-Symbole (Bearbeiten/Löschen/
    // Antworten/Kopieren) sind SVGs mit aria-hidden="true" und zählen hier bewusst nicht mit; ein über die
    // Nachricht eingeschleustes <svg> hätte dieses Attribut nicht.
    const injected = "script, img, iframe, svg:not([aria-hidden='true']), a, b";
    expect(await msgOf(a, "Text ").locator(injected).count()).toBe(0);
    await expect(log(a).locator("figure.codeblock pre code")).toHaveText(evil);
    await expect(log(a).locator("code.inline")).toHaveText(evil);
    // auch in einer Bearbeitung
    await msgOf(a, "Text ").getByRole("button", { name: "Bearbeiten" }).click();
    await a.getByLabel("Neuer Text").fill("neu " + evil);
    await a.getByRole("button", { name: "Speichern" }).click();
    await expect(msgOf(a, "neu ").getByText("bearbeitet")).toBeVisible();
    expect(await msgOf(a, "neu ").locator(injected).count()).toBe(0);
    await a.waitForTimeout(300);
    expect(dialogs).toEqual([]);
  });

  test("Bearbeiten: Abbrechen verwirft die Eingabe; leerer Text lässt sich nicht speichern", async ({ browser }) => {
    const a = await person(browser, "owner", "own" + "t5d");
    await createRoom(a, "Abbruch", "community");
    await write(a, "Original");
    await msgOf(a, "Original").getByRole("button", { name: "Bearbeiten" }).click();
    await a.getByLabel("Neuer Text").fill("   ");
    await expect(a.getByRole("button", { name: "Speichern" })).toBeDisabled();
    await a.getByLabel("Neuer Text").fill("Verworfen");
    await a.getByRole("button", { name: "Abbrechen" }).click();
    await expect(msgOf(a, "Original")).toBeVisible();
    await expect(a.getByText("Verworfen")).toHaveCount(0);
    await expect(msgOf(a, "Original").getByText("bearbeitet")).toHaveCount(0);
  });
});
