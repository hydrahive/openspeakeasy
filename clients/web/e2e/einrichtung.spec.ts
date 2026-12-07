// Ende-zu-Ende-Test des Einrichtungsassistenten (ADR 0011, Scheibe 2, Paket 2/3): startet speakeasyd
// komplett OHNE Konfiguration (kein SPEAKEASY_SERVER_NAME usw.), liest den Einrichtungscode aus dem
// Server-Protokoll (stderr), durchklickt den Assistenten im Browser (eigene, vom Server verwaltete
// PostgreSQL-Instanz) und meldet sich danach als der angelegte Besitzer an. Eigener Testlauf, kein Teil
// von e2e/server.ts (dort läuft der Server immer schon fertig eingerichtet).
import { execFileSync, spawn, type ChildProcess } from "node:child_process";
import { mkdtempSync, mkdirSync, rmSync, existsSync } from "node:fs";
import { createServer } from "node:net";
import { join, resolve, dirname } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, test } from "@playwright/test";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "../../..");
const bin = join(root, "bin/speakeasyd");

function freePort(): Promise<number> {
  return new Promise((res, rej) => {
    const s = createServer();
    s.listen(0, "127.0.0.1", () => {
      const p = (s.address() as { port: number }).port;
      s.close(() => res(p));
    });
    s.on("error", rej);
  });
}

/** Sucht alle laufenden PostgreSQL-Prozesse, deren Datenverzeichnis unter `dataDir` liegt (verwaltete
 * Instanz des Einrichtungsassistenten bzw. des Normalbetriebs danach). Nur für die Aufräum-Prüfung am
 * Ende des Tests — kein Teil des eigentlichen Ablaufs. */
function postgresPidsUnder(dataDir: string): string[] {
  try {
    const out = execFileSync("pgrep", ["-af", "postgres"], { encoding: "utf8" });
    return out
      .split("\n")
      .filter((l) => l.includes(dataDir))
      .map((l) => l.split(/\s+/)[0]!)
      .filter(Boolean);
  } catch {
    return []; // pgrep liefert Exit-Code 1, wenn nichts gefunden wird
  }
}

test.describe.serial("Einrichtungsassistent #/einrichtung (eigene, vom Server verwaltete Datenbank)", () => {
  // Kurzer Pfad unter /tmp: Der Unix-Socket von PostgreSQL darf höchstens 107 Byte lang sein (gilt für
  // die vom Server selbst gestartete, "eigene Datenbank"-Instanz in <dataDir>/pg).
  let dataDir: string;
  let child: ChildProcess | null = null;
  let configFile: string;
  let listen: string;
  let stderrLog = "";

  test.beforeAll(async () => {
    if (!existsSync(bin)) throw new Error(`${bin} fehlt: erst \`make build\` ausführen`);
    dataDir = mkdtempSync(join("/tmp", "sp-setup-"));
    configFile = join(dataDir, "speakeasy.env"); // existiert bewusst noch nicht: config.findConfigFile -> found=false
    const port = await freePort();
    listen = `127.0.0.1:${port}`;
    const mediaPort = await freePort();
    const env: NodeJS.ProcessEnv = {
      PATH: process.env.PATH,
      SPEAKEASY_SETUP_LISTEN: listen,
      SPEAKEASY_CONFIG_FILE: configFile,
      // Gleicher Port für Setup und Normalbetrieb: geht, weil setupmode.go den Setup-Listener schließt
      // (http.Server.Shutdown wartet auf den finish-Handler), bevor withConfigFile(...) den Normalbetrieb
      // mit genau dieser Adresse startet.
      SPEAKEASY_LISTEN: listen,
      SPEAKEASY_ALLOW_INSECURE_HTTP: "true",
      SPEAKEASY_MEDIA_PORT: String(mediaPort),
      SPEAKEASY_MEDIA_ALLOW_LOOPBACK: "true",
    };
    child = spawn(bin, [], { env, stdio: ["ignore", "ignore", "pipe"] });
    child.stderr?.on("data", (d) => {
      stderrLog += d.toString();
    });
    // Auf die Protokollzeile mit dem Code warten (Einrichtungsmodus braucht einen Moment zum Starten).
    const deadline = Date.now() + 10_000;
    while (!stderrLog.includes("Einrichtungscode:") && Date.now() < deadline) {
      await new Promise((r) => setTimeout(r, 100));
      if (child.exitCode !== null) throw new Error("speakeasyd ist vorzeitig beendet:\n" + stderrLog);
    }
    if (!stderrLog.includes("Einrichtungscode:")) throw new Error("Kein Einrichtungscode im Protokoll gefunden:\n" + stderrLog);
  });

  test.afterAll(async () => {
    // speakeasyd beendet mit SIGTERM auch seine eigene PostgreSQL-Instanz; das dauert einige Sekunden.
    // Deshalb großzügig warten und erst danach hart abbrechen.
    if (child && child.exitCode === null) {
      child.kill("SIGTERM");
      for (let i = 0; i < 200 && child.exitCode === null; i++) await new Promise((r) => setTimeout(r, 100));
      if (child.exitCode === null) child.kill("SIGKILL");
    }
    const left = postgresPidsUnder(dataDir);
    // Harte Absicherung: Bleibt trotz des eigenen pg.Stop() ein PostgreSQL unter diesem Datenverzeichnis
    // übrig, wird es hier beendet, damit der Testlauf nichts zurücklässt; der Test scheitert trotzdem.
    for (const pid of left) {
      try {
        process.kill(Number(pid), "SIGTERM");
      } catch {
        /* schon beendet */
      }
    }
    rmSync(dataDir, { recursive: true, force: true });
    expect(left, "nach dem Beenden von speakeasyd darf kein PostgreSQL übrig sein").toEqual([]);
  });

  function readCode(): string {
    const m = stderrLog.match(/Einrichtungscode:\s*([A-Za-z0-9]+)/);
    if (!m) throw new Error("Code nicht im Protokoll gefunden:\n" + stderrLog);
    return m[1]!;
  }

  test("Code eingeben, Servername, Erreichbarkeit, eigene Datenbank, Besitzer anlegen, danach anmelden", async ({ page }) => {
    const outDir = resolve(root, "_work/setup-ui");
    mkdirSync(outDir, { recursive: true });
    const shot = (name: string) => page.screenshot({ path: join(outDir, name) });

    const code = readCode();
    await page.goto(`http://${listen}/#/einrichtung`);

    // ---- Schritt 1: Code ----
    await expect(page.getByRole("heading", { name: "Server einrichten" })).toBeVisible();
    await shot("01-code.png");
    // Falscher Code zuerst: zeigt den Fehlertext, bevor der richtige Code geprüft wird.
    await page.getByLabel("Einrichtungscode").fill("FALSCHER-CODE");
    await page.getByRole("button", { name: "Weiter" }).click();
    await expect(page.getByRole("alert")).toContainText("falsch");
    await page.getByLabel("Einrichtungscode").fill(code);
    await page.getByRole("button", { name: "Weiter" }).click();

    // ---- Schritt 2: Servername ----
    await expect(page.getByRole("heading", { name: "Servername" })).toBeVisible();
    await shot("02-servername.png");
    await page.getByLabel("Servername", { exact: true }).fill("setup.example.org");
    await page.getByRole("button", { name: "Weiter" }).click();

    // ---- Schritt 3: Erreichbarkeit ----
    await expect(page.getByRole("heading", { name: "Erreichbarkeit" })).toBeVisible();
    await shot("03-erreichbarkeit.png");
    // Alle vier TLS-Wahlen sind wählbar (Scheibe 3). acme ohne öffentliche Adresse sperrt "Weiter" mit Hinweis.
    await page.getByRole("radio", { name: /Automatisches Zertifikat für eine eigene Domain/ }).check();
    await expect(page.getByRole("note")).toContainText("öffentliche Adresse");
    await expect(page.getByRole("button", { name: "Weiter" })).toBeDisabled();
    // Zurück auf "off" (dieser Durchlauf prüft den http-Weg); "off" war die Voreinstellung.
    await page.getByRole("radio", { name: /Kein TLS/ }).check();
    await expect(page.getByRole("note")).toHaveCount(0);
    await page.getByRole("button", { name: "Weiter" }).click();

    // ---- Schritt 4: Datenverzeichnis und Datenbank (eigene Datenbank, Voreinstellung) ----
    await expect(page.getByRole("heading", { name: "Datenverzeichnis und Datenbank" })).toBeVisible();
    await page.getByLabel("Datenverzeichnis", { exact: true }).fill(dataDir);
    await shot("04-datenbank.png");
    await page.getByRole("button", { name: "Weiter" }).click();

    // ---- Schritt 5: Erster Besitzer ----
    await expect(page.getByRole("heading", { name: "Erster Besitzer" })).toBeVisible();
    await page.getByLabel("Benutzername").fill("anna");
    await page.getByLabel("Anzeigename").fill("Anna");
    await page.getByLabel("Passwort", { exact: true }).fill("korrektes pferd batterie");
    await page.getByLabel("Passwort wiederholen").fill("korrektes pferd batterie");
    await shot("05-besitzer.png");
    await page.getByRole("button", { name: "Weiter" }).click();

    // ---- Schritt 6: Zusammenfassung ----
    await expect(page.getByRole("heading", { name: "Zusammenfassung" })).toBeVisible();
    await expect(page.getByText("setup.example.org", { exact: true })).toBeVisible();
    await shot("06-zusammenfassung.png");
    await page.getByRole("button", { name: "Einrichtung abschließen" }).click();

    // ---- Abschluss: config_path, Warten auf Normalbetrieb, Weiterleitung zur Anmeldung ----
    await expect(page.getByRole("heading", { name: "Einrichtung abgeschlossen" })).toBeVisible({ timeout: 10_000 });
    await expect(page.locator("code")).toContainText(dataDir); // Rückfallpfad der Konfigurationsdatei liegt im Datenverzeichnis
    await shot("07-fertig.png");
    await expect(page.getByRole("status").filter({ hasText: "Der Server läuft." })).toBeVisible({ timeout: 20_000 });
    await shot("08-normalbetrieb.png");

    await page.getByRole("link", { name: "Zur Anmeldung" }).click();
    await expect(page.getByRole("heading", { name: "Anmelden" })).toBeVisible();
    await shot("09-anmeldung.png");

    // ---- Als der neu angelegte Besitzer anmelden ----
    await page.getByLabel("Benutzername").fill("anna");
    await page.getByLabel("Passwort", { exact: true }).fill("korrektes pferd batterie");
    await page.getByRole("button", { name: "Anmelden" }).click();
    await expect(page.getByRole("button", { name: "Konto-Menü" })).toBeVisible({ timeout: 10_000 });
    await shot("10-angemeldet.png");
  });
});

// Zweiter Durchlauf (ADR 0011, Scheibe 3, Teil C): Der Assistent wählt "Selbst erzeugtes Zertifikat". Nach dem
// Abschluss spricht der Server auf derselben Adresse https mit eigener Stelle; die Anmeldung gelingt dort OHNE
// SPEAKEASY_ALLOW_INSECURE_HTTP. Der Browser bestätigt die unbekannte Stelle per ignoreHTTPSErrors (entspricht
// dem einmaligen Bestätigen der Warnung durch den Nutzer).
test.describe.serial("Einrichtungsassistent mit selbst erzeugtem Zertifikat", () => {
  let dataDir: string;
  let child: ChildProcess | null = null;
  let listen: string;
  let stderrLog = "";

  test.beforeAll(async () => {
    if (!existsSync(bin)) throw new Error(`${bin} fehlt: erst \`make build\` ausführen`);
    dataDir = mkdtempSync(join("/tmp", "sp-setls-"));
    const port = await freePort();
    listen = `127.0.0.1:${port}`;
    const env: NodeJS.ProcessEnv = {
      PATH: process.env.PATH,
      SPEAKEASY_SETUP_LISTEN: listen,
      SPEAKEASY_CONFIG_FILE: join(dataDir, "speakeasy.env"),
      SPEAKEASY_LISTEN: listen,
      SPEAKEASY_MEDIA_PORT: String(await freePort()),
      SPEAKEASY_MEDIA_ALLOW_LOOPBACK: "true",
    };
    child = spawn(bin, [], { env, stdio: ["ignore", "ignore", "pipe"] });
    child.stderr?.on("data", (d) => {
      stderrLog += d.toString();
    });
    const deadline = Date.now() + 10_000;
    while (!stderrLog.includes("Einrichtungscode:") && Date.now() < deadline) {
      await new Promise((r) => setTimeout(r, 100));
      if (child.exitCode !== null) throw new Error("speakeasyd ist vorzeitig beendet:\n" + stderrLog);
    }
    if (!stderrLog.includes("Einrichtungscode:")) throw new Error("Kein Einrichtungscode im Protokoll gefunden:\n" + stderrLog);
  });

  test.afterAll(async () => {
    if (child && child.exitCode === null) {
      child.kill("SIGTERM");
      for (let i = 0; i < 200 && child.exitCode === null; i++) await new Promise((r) => setTimeout(r, 100));
      if (child.exitCode === null) child.kill("SIGKILL");
    }
    const left = postgresPidsUnder(dataDir);
    for (const pid of left) {
      try {
        process.kill(Number(pid), "SIGTERM");
      } catch {
        /* schon beendet */
      }
    }
    rmSync(dataDir, { recursive: true, force: true });
    expect(left, "nach dem Beenden von speakeasyd darf kein PostgreSQL übrig sein").toEqual([]);
  });

  test("TLS self wählen, danach Anmeldung über https", async ({ browser }) => {
    const context = await browser.newContext({ ignoreHTTPSErrors: true });
    const page = await context.newPage();
    const code = stderrLog.match(/Einrichtungscode:\s*([A-Za-z0-9]+)/)![1]!;
    await page.goto(`http://${listen}/#/einrichtung`);
    await page.getByLabel("Einrichtungscode").fill(code);
    await page.getByRole("button", { name: "Weiter" }).click();
    await page.getByLabel("Servername", { exact: true }).fill("heim.example.org");
    await page.getByRole("button", { name: "Weiter" }).click();
    await expect(page.getByRole("heading", { name: "Erreichbarkeit" })).toBeVisible();
    await page.getByRole("radio", { name: /Selbst erzeugtes Zertifikat/ }).check();
    await expect(page.getByText(/eigenen Zertifizierungsstelle/)).toBeVisible();
    await page.getByRole("button", { name: "Weiter" }).click();
    await page.getByLabel("Datenverzeichnis", { exact: true }).fill(join(dataDir, "d"));
    await page.getByRole("button", { name: "Weiter" }).click();
    await page.getByLabel("Benutzername").fill("berta");
    await page.getByLabel("Anzeigename").fill("Berta");
    await page.getByLabel("Passwort", { exact: true }).fill("korrektes pferd batterie");
    await page.getByLabel("Passwort wiederholen").fill("korrektes pferd batterie");
    await page.getByRole("button", { name: "Weiter" }).click();
    await page.getByRole("button", { name: "Einrichtung abschließen" }).click();
    await expect(page.getByRole("heading", { name: "Einrichtung abgeschlossen" })).toBeVisible({ timeout: 10_000 });

    // Der Normalbetrieb spricht jetzt https; die Seite (noch über http geladen) kann /healthz nicht mehr per http
    // erreichen. Der Knopf führt zur https-Adresse. Erst warten, bis der Server dort antwortet.
    const httpsBase = `https://${listen}`;
    await expect
      .poll(async () => (await context.request.get(`${httpsBase}/healthz`).then((r) => r.status(), () => 0)), { timeout: 30_000 })
      .toBe(200);
    await expect(page.getByRole("link", { name: "Zur Anmeldung" })).toHaveAttribute("href", `${httpsBase}/#/anmelden`, { timeout: 30_000 });
    await page.goto(`${httpsBase}/#/anmelden`);
    await expect(page.getByRole("heading", { name: "Anmelden" })).toBeVisible();
    await page.getByLabel("Benutzername").fill("berta");
    await page.getByLabel("Passwort", { exact: true }).fill("korrektes pferd batterie");
    await page.getByRole("button", { name: "Anmelden" }).click();
    await expect(page.getByRole("button", { name: "Konto-Menü" })).toBeVisible({ timeout: 10_000 });
    // Die Stelle liegt im Datenverzeichnis, ihr Fingerabdruck steht im Protokoll.
    expect(existsSync(join(dataDir, "d", "tls", "ca.crt"))).toBe(true);
    expect(stderrLog).toContain("tls_ca_fingerprint_sha256=");
    await context.close();
  });
});
