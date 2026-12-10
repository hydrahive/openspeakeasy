import { expect, test, type Page } from "@playwright/test";
// Heißt „zz-…“: legt Konten/DMs an und läuft darum nach raeume.spec.ts (alphabetisch).
import { openDM, person } from "./helpers";
import { state } from "./server";

// Sicherheitsreview 2026-12-10, Befund 2: In einem verschlüsselten Raum gibt es (noch) keine verschlüsselten
// Anhänge. Die Oberfläche bietet keinen Anhang-Knopf an, und der Server lehnt einen Upload trotzdem ab.
async function waitForDevice(page: Page): Promise<void> {
  await page.waitForFunction(() => window.__e2e !== undefined, { timeout: 10_000 });
}
const lockClosed = (p: Page) => p.getByTitle(/^Ende-zu-Ende verschlüsselt/);

test("verschlüsselte DM: kein Anhang-Knopf, Server lehnt Upload ab", async ({ browser }) => {
  const a = await person(browser, "owner", "anhgsa");
  const b = await person(browser, "member", "anhgsb");
  await waitForDevice(a);
  await waitForDevice(b);
  await openDM(a, "anhgsb");
  await expect(lockClosed(a)).toBeVisible();
  await expect(a.getByRole("button", { name: "Datei anhängen" })).toHaveCount(0);

  // Gegenprobe Server: direkter Upload in denselben Raum mit der Sitzung von A → 403.
  const roomId = decodeURIComponent(a.url().split("#/raum/")[1] ?? "");
  expect(roomId).not.toBe("");
  const r = await a.request.post(`${state().baseURL}/api/v1/rooms/${encodeURIComponent(roomId)}/attachments?name=geheim.txt`, {
    data: "vertraulicher Inhalt",
    headers: { "Content-Type": "application/octet-stream", Origin: state().baseURL },
  });
  expect(r.status()).toBe(403);
  expect((await r.json()).error.code).toBe("encryption_attachments_unsupported");
});
