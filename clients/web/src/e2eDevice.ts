// Stille Geräteregistrierung für die Ende-zu-Ende-Verschlüsselung (M2 Scheibe 1, ADR 0016, Vertrag
// docs/entwicklung/m2-s1-vertrag.md). Kein UI, kein Banner: Scheitert etwas, läuft die App normal weiter
// und es steht nur eine Warnung in der Konsole. Die eigentliche Krypto-Schicht steht in src/e2e/ (dort
// NICHT geändert, nur hier eingebunden) und wird per dynamischem `import()` geladen, damit ts-mls/HPKE/
// noble (ca. 25 KB gzip) nicht im Startbundle landen, sondern erst nach der Anmeldung nachgeladen werden.

import { useEffect, useRef } from "react";
import { guessDeviceName, type User } from "./api";
import type { Realtime } from "./realtime";
import type { E2E } from "./e2e";

declare global {
  interface Window {
    /** Diagnose-Zugriff auf die E2E-Sitzung des angemeldeten Kontos, nur unter Browser-Automatisierung (navigator.webdriver) gesetzt, für Playwright-Tests
     * (e2e/m2-geraete.spec.ts): echte Krypto-Schicht im Browser, gegen den echten Server, inklusive
     * Signaturprüfung. Kein Teil der eigentlichen Oberfläche, kein Ersatz für ein UI. */
    __e2e?: E2E;
  }
}

/** Nur das Nötige aus `./e2e`, damit dieses Modul selbst `ts-mls` nicht referenziert (TypeScript löst
 * `import type` zur Bauzeit auf, ohne das Modul auszuführen — der dynamische `import()` unten bleibt die
 * einzige Stelle, die den Code tatsächlich lädt). */
type E2EModule = typeof import("./e2e");

let loadingModule: Promise<E2EModule> | null = null;
/** Lädt `./e2e` einmalig nach (weitere Aufrufe bekommen dasselbe Versprechen zurück, kein Doppel-Laden). */
function loadE2EModule(): Promise<E2EModule> {
  if (!loadingModule) loadingModule = import("./e2e");
  return loadingModule;
}

/**
 * Registriert das Gerät still, sobald ein Konto angemeldet ist, und füllt KeyPackages nach, wenn der
 * Server `e2e.key_packages_low` meldet. `user` ist `null`, solange niemand angemeldet ist (dann passiert
 * nichts; insbesondere KEIN `wipe()` beim Abmelden, Auftrag Punkt 4 — der Gerätespeicher bleibt bestehen).
 */
export function useE2EDevice(rt: Realtime | null, user: User | null): void {
  // Verhindert ein zweites init() für dasselbe Konto in dieser Tab-Lebenszeit (StrictMode doppelt mountet,
  // erneutes Rendern mit demselben Nutzer usw.) — init() selbst ist idempotent, aber ein zweiter Lauf wäre
  // unnötige Arbeit (neue KeyPackages generieren kostet Zeit). Hält außerdem EINE E2E-Instanz je Konto:
  // replenishKeyPackages() braucht denselben (schon über init() geöffneten) Gerätespeicher wie init().
  const session = useRef<{ userId: string; e2e: E2E; deviceId: string | null; failed: boolean } | null>(null);
  // Verhindert paralleles Nachladen: läuft schon ein replenishKeyPackages(), wird ein weiteres
  // key_packages_low-Ereignis in der Zwischenzeit ignoriert (Auftrag Punkt 3: "einmal gleichzeitig, nicht
  // parallel stapeln").
  const replenishing = useRef(false);

  useEffect(() => {
    if (!user) return;
    if (session.current?.userId === user.id) return; // schon versucht (erfolgreich oder nicht) für dieses Konto
    const entry: { userId: string; e2e: E2E | null; deviceId: string | null; failed: boolean } = { userId: user.id, e2e: null, deviceId: null, failed: false };
    let cancelled = false;

    void (async () => {
      try {
        const { createE2E } = await loadE2EModule();
        const e2e = createE2E({ fetch });
        const result = await e2e.init({ userId: user.id, displayName: guessDeviceName() });
        if (cancelled) return;
        entry.e2e = e2e;
        entry.deviceId = result.deviceId;
        session.current = entry as { userId: string; e2e: E2E; deviceId: string | null; failed: boolean };
        // Nur unter Browser-Automatisierung (Playwright setzt navigator.webdriver) für die Diagnose freigeben,
        // im normalen Betrieb hängt die Sitzung nicht am window-Objekt.
        if (navigator.webdriver) window.__e2e = e2e;
      } catch (e) {
        if (cancelled) return;
        // Zweitgerät eines bestehenden Kontos (Server antwortet account_key_mismatch, in src/e2e/api.ts auf
        // E2EError("account_key_changed", …) abgebildet) ist in Scheibe 1 laut Vertrag noch nicht vorgesehen
        // (Abschnitt "Kontoschlüssel": kommt erst S5/S6). Sauber abfangen, warnen, KEIN Wiederholen in einer
        // Schleife (entry.failed bleibt gesetzt, session.current zeigt für dieses Konto nie wieder her) —
        // die App läuft normal weiter.
        entry.failed = true;
        console.warn("E2E-Geräteregistrierung fehlgeschlagen (App läuft normal weiter):", e);
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [user]);

  useEffect(() => {
    if (!rt || !user) return;
    return rt.watchE2E((msg) => {
      if (msg.type !== "e2e.key_packages_low") return;
      const s = session.current;
      if (!s || s.userId !== user.id || s.deviceId !== msg.deviceId) return; // nicht das eigene Gerät/Konto
      if (replenishing.current) return; // schon ein Nachladen im Gang
      replenishing.current = true;
      void s.e2e
        .replenishKeyPackages()
        .catch((e: unknown) => console.warn("Nachladen von KeyPackages fehlgeschlagen:", e))
        .finally(() => {
          replenishing.current = false;
        });
    });
  }, [rt, user]);
}
