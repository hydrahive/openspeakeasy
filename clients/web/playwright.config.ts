import { defineConfig } from "@playwright/test";

// Ende-zu-Ende-Tests gegen das echte Serverprogramm mit echter Datenbank (siehe e2e/server.ts).
// Der Server läuft nur lokal; die Adresse des Tests wird erst zur Laufzeit gewählt (Adressregel).
export default defineConfig({
  testDir: "e2e",
  timeout: 60_000,
  fullyParallel: false,
  workers: 1,
  reporter: [["list"]],
  use: {
    // Bei Fehlern Bild und Ablauf aufheben (CI lädt test-results/ dann hoch); bei grünen Tests kostet das nichts.
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
    locale: "de-DE",
    timezoneId: "Europe/Berlin",
    // Anrufe brauchen ein Mikrofon: Chromium liefert mit diesen Schaltern ein simuliertes Gerät (Testton) und
    // fragt nicht nach der Freigabe. Gilt nur für die Tests, nicht für den Client.
    permissions: ["microphone"],
    launchOptions: { args: ["--use-fake-device-for-media-stream", "--use-fake-ui-for-media-stream"] },
  },
  globalSetup: "./e2e/global-setup.ts",
  globalTeardown: "./e2e/global-teardown.ts",
});
