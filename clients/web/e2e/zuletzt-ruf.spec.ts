import { expect, test, type Page } from "@playwright/test";
import { openDM, person, signUp } from "./helpers";
import { state } from "./server";

// Scheibe 6, Phase 1 (Plan M1 Nr. 7, Protokoll call_*): privates 1:1-Gespräch, nur Klingeln,
// Annehmen/Ablehnen, Auflegen, Stumm-Anzeige. Der Medienserver ist im Testserver noch nicht
// verdrahtet (siehe e2e/server.ts): media_join liefert media_unavailable, darum wird hier nur die
// Steuerung geprüft, nicht der eigentliche Audiofluss (Phase 2, später).
// Läuft nach den anderen Dateien (z < …, "ruf" nach "anwesenheit"), eigene Konten.

const callBtn = (p: Page, name: string) => p.getByRole("button", { name: `${name} anrufen` });
const banner = (p: Page) => p.getByRole("alertdialog", { name: "Eingehender Anruf" });
const bar = (p: Page) => p.getByRole("region", { name: "Anrufleiste" });

test.describe.serial("Privates 1:1-Gespräch im echten Browser (T11, Phase 1)", () => {
  test.beforeAll(async () => {
    // Phase-1-Grenze (Auftrag): cmd/speakeasyd/main.go verdrahtet den Medienserver noch nicht (folgt vom
    // Auftraggeber selbst), darum liefert der Testserver aktuell `calls_enabled: false` und die
    // "Anrufen"-Schaltfläche bleibt absichtlich verborgen (Auftrag: nur zeigen, wenn calls_enabled).
    // Diese Tests werden dann übersprungen statt falsch rot zu laufen; sobald main.go einen
    // Medienserver (auch nur eine Attrappe für media_unavailable) liefert, laufen sie unverändert.
    const cfg = (await (await fetch(state().baseURL + "/config")).json()) as { calls_enabled: boolean };
    test.skip(!cfg.calls_enabled, "Server meldet calls_enabled: false (Medienserver noch nicht in main.go verdrahtet, siehe Bericht)");
  });

  test("T11: B hat zwei Tabs, A ruft an, beide Tabs klingeln; Annehmen in Tab 1 lässt Tab 2 sofort aufhören; Ablehnen; besetzt; nicht online", async ({ browser }) => {
    const a = await person(browser, "owner", "owru1");
    const ctxB = await browser.newContext();
    const b1 = await ctxB.newPage();
    await signUp(b1, "member", "meru1");
    // B öffnet die DM zu A auf Tab 1, damit A die Unterhaltung in seiner Liste hat (wie in den anderen Tests).
    await openDM(b1, "owru1");
    const b2 = await ctxB.newPage();
    await openDM(b2, "owru1");

    await a.goto(state().baseURL + "/#/");
    await openDM(a, "meru1");

    // A ruft an.
    await callBtn(a, "meru1").click();

    // Beide Tabs von B zeigen "ruft an" (das rein sichtbare Klingeln, kein Ton).
    await expect(banner(b1)).toBeVisible({ timeout: 5_000 });
    await expect(banner(b1)).toContainText("owru1");
    await expect(banner(b2)).toBeVisible({ timeout: 5_000 });
    await expect(banner(b2)).toContainText("owru1");
    // A (Anrufer) sieht in der Anrufleiste "Ruft an …"; der Angerufene sieht "Klingelt …" (Calls.tsx).
    await expect(bar(a)).toContainText("Ruft an");
    // Klingelton/Freizeichen (Auftrag d8c498f1): das Merkmal an der Anrufleiste, kein Ton im Test hörbar.
    await expect(bar(a)).toHaveAttribute("data-ringing", "outgoing");
    await expect(bar(b1)).toHaveAttribute("data-ringing", "incoming");

    // Annehmen in Tab 1: Tab 2 soll binnen höchstens 1 s nicht mehr klingeln (answered_elsewhere).
    const t0 = Date.now();
    await banner(b1).getByRole("button", { name: "Annehmen" }).click();
    await expect(banner(b2)).toBeHidden({ timeout: 1_000 });
    // Das Merkmal verschwindet sofort bei beiden, sobald der Anruf aktiv ist (kein hängender Ton).
    await expect(bar(a)).not.toHaveAttribute("data-ringing");
    await expect(bar(b1)).not.toHaveAttribute("data-ringing");
    const dauer = (Date.now() - t0) / 1000;
    console.log(`T11: Tab 2 hörte nach ${dauer.toFixed(2)} s auf zu klingeln`);
    expect(dauer).toBeLessThanOrEqual(1);
    // Tab 2 zeigt den Anruf gar nicht mehr als "seinen" (kein Banner, keine Anrufleiste mit Annehmen/Ablehnen).
    await expect(bar(b2).getByRole("button", { name: "Annehmen" })).toHaveCount(0);

    // A sieht "Verbunden" oder zumindest einen aktiven Zustand (Medienserver fehlt im Testserver:
    // "Medienserver nicht verfügbar" ist dann der erwartete, nicht-stille Hinweis statt eines
    // klingelnden oder hängenden Zustands).
    await expect(bar(a)).toContainText(/Medienserver nicht verfügbar|Verbunden|Medienverbindung wird aufgebaut/, { timeout: 5_000 });
    await expect(bar(b1)).toContainText(/Medienserver nicht verfügbar|Verbunden|Medienverbindung wird aufgebaut/, { timeout: 5_000 });

    // Auflegen (B1) beendet den Anruf für beide.
    await bar(b1).getByRole("button", { name: "Auflegen" }).click();
    // Das Ende zeigt ein eigener Hinweis (Rolle „status“), die Anrufleiste verschwindet.
    await expect(a.getByRole("status").filter({ hasText: "Anruf beendet" })).toBeVisible({ timeout: 5_000 });
    await expect(bar(a)).toHaveCount(0);
    await expect(bar(b1)).toHaveCount(0);
  });

  test("Ablehnen: B lehnt ab, A sieht 'abgelehnt'", async ({ browser }) => {
    const a = await person(browser, "owner", "owru2");
    const b = await person(browser, "member", "meru2");
    await openDM(b, "owru2");
    await a.goto(state().baseURL + "/#/");
    await openDM(a, "meru2");

    await callBtn(a, "meru2").click();
    await expect(banner(b)).toBeVisible({ timeout: 5_000 });
    await banner(b).getByRole("button", { name: "Ablehnen" }).click();
    await expect(a.getByRole("status").filter({ hasText: "Anruf abgelehnt" })).toBeVisible({ timeout: 5_000 });
    await expect(banner(b)).toBeHidden();
  });

  test("besetzt: C ruft B an, während B schon mit A spricht", async ({ browser }) => {
    const a = await person(browser, "owner", "owru3");
    const b = await person(browser, "member", "meru3");
    const c = await person(browser, "member", "ceru3");
    await openDM(b, "owru3");
    await openDM(c, "owru3");
    await a.goto(state().baseURL + "/#/");
    await openDM(a, "meru3");

    await callBtn(a, "meru3").click();
    await expect(banner(b)).toBeVisible({ timeout: 5_000 });
    await banner(b).getByRole("button", { name: "Annehmen" }).click();
    await expect(bar(a)).toContainText(/Medienserver nicht verfügbar|Verbunden|Medienverbindung wird aufgebaut/, { timeout: 5_000 });

    await c.goto(state().baseURL + "/#/");
    await openDM(c, "meru3");
    await callBtn(c, "meru3").click();
    await expect(c.getByText("meru3 ist gerade in einem Gespräch.")).toBeVisible({ timeout: 5_000 });
  });

  test("nicht online: A ruft B an, nachdem B sich abgemeldet hat", async ({ browser }) => {
    const a = await person(browser, "owner", "owru4");
    const ctxB = await browser.newContext();
    const b = await ctxB.newPage();
    await signUp(b, "member", "meru4");
    await openDM(b, "owru4");
    await a.goto(state().baseURL + "/#/");
    await openDM(a, "meru4");

    await ctxB.close(); // B ist nicht mehr verbunden (hartes Schließen, wie in T9)
    await a.waitForTimeout(16_000); // Anwesenheit braucht bis zu 15 s (siehe T9), danach ist B sicher offline
    await callBtn(a, "meru4").click();
    await expect(a.getByText("meru4 ist gerade nicht online.")).toBeVisible({ timeout: 5_000 });
  });
});
