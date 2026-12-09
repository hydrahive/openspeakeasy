import { expect, test, type Page } from "@playwright/test";
import { openAccountMenu, openDM, person, PW, signUp, write } from "./helpers";
import { clearLoginThrottle, pgDump, state } from "./server";

// M2 Scheibe 2, Abnahme-Test (Vertrag docs/entwicklung/m2-s2-vertrag.md Abschnitt 7): Zwei echte Browser
// tauschen über den echten Server verschlüsselte DMs aus. Eigene Konten, jedes nur in EINEM Profil
// (S2 kennt kein Mehrgerät, S1: ein zweites Gerät desselben Kontos scheitert mit account_key_mismatch).
//
// Grenze (wie m2-geraete.spec.ts): beide Browser laufen auf demselben Rechner; das belegt den Weg über
// den echten Server inklusive echter MLS-Kryptografie (ts-mls im Browser), nicht getrennte Netze.

/** Wartet, bis die stille Geräteregistrierung (init() in e2eDevice.ts) durchgelaufen ist — ERST danach
 * fordert "Direktnachricht beginnen" mit ?e2e=1 an (App.tsx: e2eReady = e2e !== null), siehe Muster
 * m2-geraete.spec.ts. */
async function waitForDevice(page: Page): Promise<void> {
  await page.waitForFunction(() => window.__e2e !== undefined, { timeout: 10_000 });
}

const lockClosed = (p: Page) => p.getByTitle(/^Ende-zu-Ende verschlüsselt/);

test.describe.serial("M2 Scheibe 2: verschlüsselte Direktnachrichten im echten Browser", () => {
  test("A öffnet eine verschlüsselte DM mit B, sendet und bekommt eine Antwort; Neuladen bleibt lesbar; der Klartext steht nicht in der Datenbank", async ({ browser }) => {
    const a = await person(browser, "owner", "owdm1");
    const b = await person(browser, "member", "medm1");
    // Beide Geräte müssen registriert sein, BEVOR "Direktnachricht beginnen" gedrückt wird — sonst würde
    // die Oberfläche ohne ?e2e=1 öffnen (Vertrag Abschnitt 4: Entscheidung fällt beim Anlegen, endgültig).
    await waitForDevice(a);
    await waitForDevice(b);

    await openDM(a, "medm1");
    // Schloss "Ende-zu-Ende verschlüsselt" sichtbar (RoomView.tsx, mls_enabled) — NICHT das offene Schloss
    // mit "Nicht Ende-zu-Ende verschlüsselt" (Startzustand vor Scheibe 2, Klartext-Raum).
    await expect(lockClosed(a)).toBeVisible();

    const t0 = Date.now();
    await write(a, "geheimer Text 4711");

    // B öffnet dieselbe DM (hat sie noch nicht offen) über denselben Weg; mls.welcome weckt B ggf. vorher
    // schon (e2eDevice.ts), joinFromWelcomes tritt der Gruppe bei.
    await openDM(b, "owdm1");
    await expect(lockClosed(b)).toBeVisible();
    await expect(b.locator("article.msg", { hasText: "geheimer Text 4711" })).toBeVisible({ timeout: 2000 });
    const deliveredMs = Date.now() - t0;
    console.log(`M2 S2 E1 Schritt 3: Zustellung "geheimer Text 4711" bei B nach ${deliveredMs} ms (verlangt: < 2000 ms)`);
    expect(deliveredMs).toBeLessThan(2000);

    // B antwortet, A sieht es.
    await write(b, "Antwort von B, auch geheim");
    await expect(a.locator("article.msg", { hasText: "Antwort von B, auch geheim" })).toBeVisible({ timeout: 2000 });

    // (b) Neuladen bei B: beide Nachrichten weiterhin lesbar (Gruppenzustand liegt in IndexedDB, Vertrag
    // Scheibe 1 Speicher, kein erneuter Beitritt nötig).
    await b.reload();
    await waitForDevice(b);
    await expect(b.locator("article.msg", { hasText: "geheimer Text 4711" })).toBeVisible({ timeout: 5000 });
    await expect(b.locator("article.msg", { hasText: "Antwort von B, auch geheim" })).toBeVisible();

    // (c) DB-Prüfung (E1 Schritt 4): Der Klartext steht nirgends in der Datenbank — wie
    // TestMLSPlaintextNotInDatabaseDump (internal/httpapi/mls_test.go), hier aber mit echter
    // ts-mls-Verschlüsselung im Browser statt nur formgeprüften Bytes.
    const dumpAfterEncrypted = pgDump();
    expect(dumpAfterEncrypted).not.toContain("geheimer Text 4711");
    expect(dumpAfterEncrypted).not.toContain("Antwort von B, auch geheim");

    // Gegenprobe im selben Test (ohne sie könnte ein leerer/falscher Dump die Hauptaussage vortäuschen):
    // eine Klartext-Nachricht mit einem ANDEREN Marker in einer UNVERSCHLÜSSELTEN Direktnachricht taucht
    // im Dump auf. KEIN eigener Raum hier: raeume.spec.ts (läuft alphabetisch NACH diesem Spec) erwartet
    // zu Beginn einen Server ohne Räume (Datei-Kommentar dort: "ACHTUNG Reihenfolge").
    //
    // Die stille Geräteregistrierung (e2eDevice.ts) wird für dieses Konto-Paar ABSICHTLICH blockiert
    // (Endpunkt 1 schlägt fehl) — sonst wäre es ein Wettlauf, ob "Direktnachricht beginnen" vor oder nach
    // der (üblicherweise sehr schnellen) Registrierung geklickt wird, und die Gegenprobe bräuchte dann
    // zufällig eine verschlüsselte statt einer Klartext-DM.
    const ctxC = await browser.newContext();
    const c = await ctxC.newPage();
    await ctxC.route("**/api/v1/e2e/devices", (route) => route.abort());
    await signUp(c, "owner", "owdm1c");
    await person(browser, "member", "medm1d");

    await openDM(c, "medm1d");
    const plainMarker = "klartext-marker-8822";
    await write(c, plainMarker);
    await expect(c.locator("article.msg", { hasText: plainMarker })).toBeVisible();
    // „sichtbar“ gilt schon für die eigene, noch laufende Sendung (article.msg mine sending) — erst warten,
    // bis der Server sie bestätigt hat, sonst liest der Dump unter Last manchmal vor dem Speichern.
    await expect(c.locator("article.msg.sending", { hasText: plainMarker })).toHaveCount(0);
    const dumpWithPlain = pgDump();
    expect(dumpWithPlain).toContain(plainMarker);
  });

  test("Manipulation: ein verändertes Byte im ciphertext einer eingehenden Nachricht zeigt den Platzhalter, keine Lücke, kein Absturz", async ({ browser }) => {
    const a = await person(browser, "owner", "owdm2");
    const ctxB = await browser.newContext();
    const b = await ctxB.newPage();

    // Die Verbindung von B wird abgefangen: GENAU DIE ERSTE eingehende "event"-Nachricht mit einer
    // verschlüsselten chat.message.v1 bekommt ein verändertes Byte im ciphertext (Vertrag Abschnitt 5:
    // "Manipulation ist ausschließlich eine Client-Prüfung beim Entschlüsseln" — der Server prüft/
    // signiert die Hülle vorher schon, das Verändern NACH der Hülle simuliert einen Angreifer zwischen
    // Server und Browser). Nur die erste, damit die zweite, unveränderte Nachricht als Gegenprobe dient.
    // Genau EINE Nachricht wird verändert: die ZWEITE verschiedene verschlüsselte chat.message.v1 (nach seq).
    // Bei der ersten tritt B der Gruppe gerade erst bei; die dritte dient als unveränderte Gegenprobe.
    // Verändert wird auf BEIDEN Wegen, auf denen B Nachrichten bekommt — live über den WebSocket UND beim
    // Nachladen über HTTP (RoomView lädt nach einem Gruppenbeitritt neu). Vorher nur der WebSocket: Kam die
    // Nachricht je nach Timing über HTTP, war sie unverändert und der Test rot, ohne Fehler im Produkt.
    let tamperedCount = 0;
    const encSeqs: number[] = [];
    type Ev = { type?: string; enc?: string; seq?: number; content?: { ciphertext?: string } };
    const tamper = (ev: Ev | undefined): boolean => {
      if (!ev || ev.type !== "chat.message.v1" || ev.enc !== "mls" || typeof ev.seq !== "number" || typeof ev.content?.ciphertext !== "string") return false;
      if (!encSeqs.includes(ev.seq)) {
        encSeqs.push(ev.seq);
        encSeqs.sort((x, y) => x - y);
      }
      if (encSeqs.length < 2 || ev.seq !== encSeqs[1]) return false;
      const ct = ev.content.ciphertext;
      // Ein Byte in der Mitte des base64url-Textes kippen (anderes Zeichen aus demselben Alphabet).
      const i = Math.floor(ct.length / 2);
      ev.content.ciphertext = ct.slice(0, i) + (ct[i] === "A" ? "B" : "A") + ct.slice(i + 1);
      tamperedCount++;
      return true;
    };
    await ctxB.routeWebSocket(/\/api\/v1\/ws$/, (ws) => {
      const server = ws.connectToServer();
      server.onMessage((raw) => {
        const text = typeof raw === "string" ? raw : raw.toString("utf8");
        try {
          const msg = JSON.parse(text) as { type?: string; event?: Ev };
          if (msg.type === "event" && tamper(msg.event)) {
            ws.send(JSON.stringify(msg));
            return;
          }
        } catch {
          /* keine JSON-Nachricht oder kein passendes Ereignis: unverändert weiterleiten */
        }
        ws.send(text);
      });
    });
    await ctxB.route(/\/api\/v1\/rooms\/[^/]+\/events(\?|$)/, async (route) => {
      if (route.request().method() !== "GET") return route.continue();
      const res = await route.fetch();
      const body = (await res.json()) as { events?: Ev[] };
      for (const ev of body.events ?? []) tamper(ev);
      await route.fulfill({ response: res, json: body });
    });

    await signUp(b, "member", "medm2");
    await waitForDevice(b);
    await waitForDevice(a);

    await openDM(a, "medm2");
    await expect(lockClosed(a)).toBeVisible();

    // B öffnet die (noch leere) DM ZUERST, bevor A sendet — die Nachricht kommt bei B also über den
    // live WebSocket-Kanal an (der abgefangen wird), nicht über die erste Seite (api.eventsBefore, HTTP
    // GET, von der WebSocket-Route nicht berührt). Der ensureGroup-Wettlauf (Vertrag Abschnitt 1) ist
    // hier unkritisch: A hat die Gruppe oben über das Senden implizit schon angelegt… eigentlich erst mit
    // dem write() unten; b tritt per mls.welcome/joinFromWelcomes bei, sobald A den Commit meldet.
    await openDM(b, "owdm2");

    await write(a, "vorab unverändert");
    await expect(lockClosed(b)).toBeVisible();
    await expect(b.locator("article.msg", { hasText: "vorab unverändert" })).toBeVisible({ timeout: 5000 });

    await write(a, "manipulierte Nachricht 123");
    // B zeigt den Platzhalter, keine Lücke (das Ereignis bleibt an seiner seq), keinen Absturz der Seite.
    await expect(b.getByText("Konnte nicht entschlüsselt werden.")).toBeVisible({ timeout: 5000 });
    expect(tamperedCount).toBeGreaterThan(0);
    // Die Seite lebt weiter: eine zweite, unveränderte Nachricht bleibt normal lesbar.
    await write(a, "diese kommt unverändert an");
    await expect(b.locator("article.msg", { hasText: "diese kommt unverändert an" })).toBeVisible({ timeout: 5000 });
    // Kein Fehlerbildschirm/Absturz: Die Kopfzeile des Raums ist weiterhin da.
    await expect(b.getByRole("heading", { level: 1 })).toBeVisible();
  });

  test("Nach Abmelden und erneutem Anmelden im selben Browser (gleiche Websitedaten) gehen verschlüsselte DMs weiter", async ({ browser }) => {
    const a = await person(browser, "owner", "owdm3");
    const b = await person(browser, "member", "medm3");
    await waitForDevice(a);
    await waitForDevice(b);

    // A meldet sich ab und wieder an, OHNE die Seite neu zu laden und ohne Websitedaten zu löschen: neue
    // Sitzung, dasselbe Gerät in IndexedDB. Vorher bekam die neue Sitzung 403 device_required.
    await (await openAccountMenu(a)).getByRole("button", { name: "Abmelden" }).click();
    await a.goto(state().baseURL + "/#/anmelden");
    clearLoginThrottle(); // konten.spec.ts sperrt das Formular für 127.0.0.1 (läuft alphabetisch vorher)
    await a.getByLabel("Benutzername").fill("owdm3");
    await a.getByLabel("Passwort", { exact: true }).fill(PW);
    await a.getByRole("button", { name: "Anmelden" }).click();
    await waitForDevice(a);

    await openDM(a, "medm3");
    await expect(lockClosed(a)).toBeVisible();
    await write(a, "nach dem Neuanmelden 3141");
    // Vorher: „Nicht gesendet: Senden hat nicht geklappt.“ (403 device_required beim Abholen von Bs KeyPackages).
    await expect(a.locator("article.msg:not(.sending):not(.failed)", { hasText: "nach dem Neuanmelden 3141" })).toBeVisible({ timeout: 5000 });
    await expect(a.locator("article.msg.failed")).toHaveCount(0);

    await openDM(b, "owdm3");
    await expect(b.locator("article.msg", { hasText: "nach dem Neuanmelden 3141" })).toBeVisible({ timeout: 5000 });
  });
});
