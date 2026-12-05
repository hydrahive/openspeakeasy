import { defineConfig } from "@playwright/test";

// Ende-zu-Ende-Tests gegen das echte Serverprogramm mit echter Datenbank (siehe e2e/server.ts).
// Der Server läuft nur lokal; die Adresse des Tests wird erst zur Laufzeit gewählt (Adressregel).
export default defineConfig({
  testDir: "e2e",
  timeout: 60_000,
  fullyParallel: false,
  workers: 1,
  reporter: [["list"]],
  use: { trace: "off", locale: "de-DE", timezoneId: "Europe/Berlin" },
  globalSetup: "./e2e/global-setup.ts",
  globalTeardown: "./e2e/global-teardown.ts",
});
