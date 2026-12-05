import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";

// Ausgabe direkt in das Serverprogramm (Go bettet internal/webui/dist ein).
// Es gibt keine eingebaute Serveradresse: Der Client spricht immer mit der Herkunft, von der er geladen wurde.
export default defineConfig({
  plugins: [react()],
  build: {
    outDir: "../../internal/webui/dist",
    emptyOutDir: true,
    sourcemap: false,
    // Die Content-Security-Policy des Servers erlaubt keine eingebetteten Skripte und Stile
    assetsInlineLimit: 0,
    cssCodeSplit: false,
  },
  test: {
    environment: "jsdom",
    include: ["src/**/*.test.{ts,tsx}"],
    setupFiles: ["src/test-setup.ts"],
  },
});
