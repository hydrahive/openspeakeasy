import { defineConfig } from "@playwright/test";

// Eigene, einmalige Konfiguration nur für die Bildschirmfotos des UI-Umbaus (nicht Teil von `make e2e`).
export default defineConfig({
  testDir: "e2e-shots",
  timeout: 120_000,
  fullyParallel: false,
  workers: 1,
  reporter: [["list"]],
  use: {
    trace: "off",
    locale: "de-DE",
    timezoneId: "Europe/Berlin",
    permissions: ["microphone"],
    launchOptions: { args: ["--use-fake-device-for-media-stream", "--use-fake-ui-for-media-stream"] },
  },
  globalSetup: "./e2e/global-setup.ts",
  globalTeardown: "./e2e/global-teardown.ts",
});
