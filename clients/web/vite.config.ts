import { defineConfig } from "vitest/config";
import type { ProxyOptions } from "vite";
import react from "@vitejs/plugin-react";

// Ausgabe direkt in das Serverprogramm (Go bettet internal/webui/dist ein).
// Es gibt keine eingebaute Serveradresse: Der Client spricht immer mit der Herkunft, von der er geladen wurde.
//
// Entwicklung gegen einen entfernten Server (docs/entwicklung/client-entwicklung.md): Ist
// SPEAKEASY_DEV_BACKEND gesetzt (z. B. https://dein-testserver.example), leitet `vite dev` alles,
// was sonst dieser Server selbst beantworten würde (/api, /config, /.well-known), real dorthin
// weiter — inklusive des WebSocket-Upgrades für /api/v1/ws. Ohne die Variable ist nichts anders als
// vorher; dieser Pfad läuft nie im gebauten Produkt (nur `vite dev`, nicht `vite build`).
//
// Der Server prüft die Kopfzeile Origin exakt gegen seine eigene Adresse (internal/httpapi/auth.go
// sameOrigin, internal/httpapi/ws.go wsOriginOK) — das ist KEIN Fehler, den der Proxy umgehen darf,
// sondern genau der CSRF-Schutz, den die Server-Sicherheit braucht. `changeOrigin` sorgt dafür, dass
// Origin und Host-Kopfzeile der weitergeleiteten Anfrage auf den Backend-Server zeigen, damit diese
// Prüfung mit einer echten Browser-Anfrage vom lokalen Entwicklungsserver aus genauso besteht wie
// eine Anfrage, die der Browser direkt an den Backend-Server geschickt hätte.
const devBackend = process.env.SPEAKEASY_DEV_BACKEND;

function backendProxy(): Record<string, ProxyOptions> | undefined {
  if (!devBackend) return undefined;
  const target = devBackend.replace(/\/$/, "");
  const common: ProxyOptions = {
    target,
    changeOrigin: true,
    // Das Sitzungs-Cookie ist __Host-… (Secure, SameSite=Strict, kein Domain-Attribut): Es gilt für
    // genau die aufrufende Adresse. Mit changeOrigin bekommt der Backend-Server als Host genau seine
    // eigene Adresse zu sehen und setzt das Cookie dafür; der Browser speichert es unter der Adresse,
    // von der die Antwort kam — also localhost. Eine Cookie-Umschreibung ist dafür NICHT nötig.
    // (verifiziert: Secure-Cookies gelten laut Fetch-Spezifikation für den lokalen
    // Entwicklungsserver auch über http als "potentially trustworthy", siehe Testprotokoll im PR.)
    //
    // changeOrigin schreibt nur die Host-Kopfzeile der ausgehenden Anfrage um, NICHT die Kopfzeile
    // Origin selbst (die der Browser setzt und die internal/httpapi/auth.go sameOrigin bzw.
    // internal/httpapi/ws.go wsOriginOK exakt gegen die eigene Adresse prüfen). Ohne diese
    // Umschreibung lehnt der Server jede ändernde Anfrage und jeden WebSocket-Aufbau mit
    // `bad_origin` ab (am echten Server verifiziert, siehe Testprotokoll im PR). Für den
    // WebSocket-Aufbau bringt Vite dafür schon rewriteWsOrigin mit; für normale Anfragen (POST,
    // PUT, DELETE) schreiben wir die Kopfzeile selbst im configure-Hook um.
    rewriteWsOrigin: true,
    configure(proxy) {
      proxy.on("proxyReq", (proxyReq) => {
        if (proxyReq.getHeader("origin")) proxyReq.setHeader("origin", target);
      });
    },
  };
  return {
    "/api": { ...common, ws: true },
    "/config": common,
    "/.well-known": common,
  };
}

export default defineConfig({
  plugins: [react()],
  server: {
    proxy: backendProxy(),
  },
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
