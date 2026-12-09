import { expect, test } from "@playwright/test";
// Heißt „zuletzt-…“: legt einen offenen Raum an und muss darum nach raeume.spec.ts laufen (alphabetisch).
import { createRoom, log, openAccountMenu, openRoom, person } from "./helpers";
import { state } from "./server";

// Agenten S1 (Vertrag docs/entwicklung/agenten-s1-vertrag.md A5/A7): Ein Mensch legt über die Seite einen
// Agenten und einen Schlüssel an. Ein „Programm“ (hier: fetch aus dem Testprozess mit Bearer-Kopf, wie ein
// echter Agent) sendet damit in einen offenen Raum. Im Browser erscheint die Nachricht mit Abzeichen „Agent“.
// Nach dem Widerruf lehnt der Server den Schlüssel ab.

async function asAgent(key: string, path: string, init: RequestInit = {}): Promise<Response> {
  return fetch(state().baseURL + path, { ...init, headers: { ...(init.headers ?? {}), Authorization: "Bearer " + key, "Content-Type": "application/json" } });
}

test.describe.serial("Agenten im echten Browser", () => {
  test("Agent und Schlüssel anlegen, Programm sendet mit Bearer, Abzeichen „Agent“, Widerruf sperrt", async ({ browser }) => {
    const a = await person(browser, "owner", "agtill");
    await createRoom(a, "werkstatt", "community");

    await (await openAccountMenu(a)).getByRole("link", { name: "Agenten" }).click();
    await expect(a.getByRole("heading", { name: "Agenten", level: 1 })).toBeVisible();
    await a.getByLabel("Name", { exact: true }).fill("helfer");
    await expect(a.getByText("helfer_von_agtill")).toBeVisible(); // Vorschau des Kontonamens
    await a.getByRole("button", { name: "Agent anlegen" }).click();
    await expect(a.locator("li.agent-row", { hasText: "helfer_von_agtill" })).toBeVisible();

    const row = a.locator("li.agent-row", { hasText: "helfer_von_agtill" });
    await row.getByLabel("Bezeichnung").fill("Testlauf");
    await row.getByRole("button", { name: "Schlüssel anlegen" }).click();
    const secretField = a.getByLabel("Neuer Schlüssel für helfer_von_agtill");
    await expect(secretField).toHaveValue(/^ose_/);
    const key = await secretField.inputValue();
    // Einmal sichtbar: nach „Schließen“ ist der Klartext weg, die Liste zeigt nur die Bezeichnung.
    await row.getByRole("button", { name: "Schließen" }).click();
    await expect(secretField).toHaveCount(0);
    await expect(row.getByText("Testlauf")).toBeVisible();
    await expect(a.locator("body")).not.toContainText(key);

    // Das „Programm“ sendet in den offenen Raum.
    const rooms = (await (await asAgent(key, "/api/v1/rooms")).json()) as { rooms: { room_id: string; name: string }[] };
    const room = rooms.rooms.find((r) => r.name === "werkstatt");
    expect(room, "Agent sieht den offenen Raum").toBeTruthy();
    const sent = await asAgent(key, `/api/v1/rooms/${encodeURIComponent(room!.room_id)}/events`, {
      method: "POST",
      body: JSON.stringify({ type: "chat.message.v1", txn_id: "agent-e2e-1", content: { body: "Hallo, ich bin der Helfer" } }),
    });
    expect(sent.status).toBeLessThan(300);

    // Der Mensch sieht die Nachricht mit Abzeichen „Agent“.
    await a.goto(state().baseURL + "/#/");
    await openRoom(a, "werkstatt");
    const msg = log(a).locator("article.msg", { hasText: "Hallo, ich bin der Helfer" });
    await expect(msg).toBeVisible({ timeout: 5000 });
    await expect(msg.locator(".agent-badge")).toHaveText("Agent");

    // Der Mensch löscht die Nachricht SEINES Agenten (Vertrag agenten-s1, Rechte: message.delete); Bearbeiten gibt es nicht.
    await msg.hover();
    await expect(msg.getByRole("button", { name: "Bearbeiten" })).toHaveCount(0);
    await msg.getByRole("button", { name: "Löschen" }).click();
    await a.getByRole("button", { name: "Endgültig löschen" }).click();
    await expect(log(a).getByText("Hallo, ich bin der Helfer")).toHaveCount(0, { timeout: 5000 });

    // Widerrufen → der Schlüssel gilt nicht mehr.
    await (await openAccountMenu(a)).getByRole("link", { name: "Agenten" }).click();
    await a.locator("li.agent-row", { hasText: "helfer_von_agtill" }).getByRole("button", { name: "Widerrufen" }).click();
    await expect(a.locator("li.agent-row", { hasText: "helfer_von_agtill" }).getByText("Testlauf")).toHaveCount(0, { timeout: 5000 });
    expect((await asAgent(key, "/api/v1/me")).status).toBe(401);
  });
});
