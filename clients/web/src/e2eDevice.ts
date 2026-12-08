// Stille Geräteregistrierung für die Ende-zu-Ende-Verschlüsselung (M2 Scheibe 1, ADR 0016, Vertrag
// docs/entwicklung/m2-s1-vertrag.md). Kein UI, kein Banner: Scheitert etwas, läuft die App normal weiter
// und es steht nur eine Warnung in der Konsole. Die eigentliche Krypto-Schicht steht in src/e2e/ (dort
// NICHT geändert, nur hier eingebunden) und wird per dynamischem `import()` geladen, damit ts-mls/HPKE/
// noble (ca. 25 KB gzip) nicht im Startbundle landen, sondern erst nach der Anmeldung nachgeladen werden.

import { useEffect, useRef, useState } from "react";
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

// Wer wissen muss, dass dieses Gerät gerade einer MLS-Gruppe beigetreten ist (RoomView: ein schon offener
// Raum, dessen Welcome erst NACH dem Öffnen ankam, zeigte sonst dauerhaft "kein Gerät" und
// "Konnte nicht entschlüsselt werden", bis die Seite neu geladen wurde — Fund im Abnahmetest M2 S3).
const joinedListeners = new Set<() => void>();
/** Meldet sich für "Gerät ist mindestens einer Gruppe neu beigetreten" an; Rückgabe meldet wieder ab. */
export function onGroupsJoined(f: () => void): () => void {
  joinedListeners.add(f);
  return () => {
    joinedListeners.delete(f);
  };
}
function notifyJoined(n: number): void {
  if (n > 0) for (const f of joinedListeners) f();
}

// M2 S6 Vertrag Abschnitt 5 ("Auslöser: e2e.device_list_changed für ein Konto, mit dem das Gerät eine
// Gruppe teilt … healRoom für jede betroffene Gruppe"): wie `onGroupsJoined`, aber mit dem betroffenen
// `userId` — RoomView entscheidet selbst, ob der gerade offene Raum dieses Konto als Mitglied hat (diese
// Datei kennt keine Räume/Gruppen, nur die Realtime-Meldung).
const deviceListChangedListeners = new Set<(userId: string) => void>();
/** Meldet sich für "die Geräteliste EINES Kontos hat sich geändert" an (Gerät gekoppelt/widerrufen);
 * Rückgabe meldet wieder ab. */
export function onDeviceListChanged(f: (userId: string) => void): () => void {
  deviceListChangedListeners.add(f);
  return () => {
    deviceListChangedListeners.delete(f);
  };
}
function notifyDeviceListChanged(userId: string): void {
  for (const f of deviceListChangedListeners) f(userId);
}

// Alle Welcome-Abholungen laufen NACHEINANDER (eine Kette je Tab): zwei parallele `joinFromWelcomes`
// würden dasselbe Welcome doppelt anwenden wollen. Jeder Aufruf holt nach dem vorigen neu ab, ein
// Weckruf während einer laufenden Abholung geht so nicht verloren.
let joinChain: Promise<unknown> = Promise.resolve();
/** Holt alle offenen Welcomes dieses Geräts ab (serialisiert). `notify`: neue Gruppen an RoomView melden. */
export function joinWelcomes(e2e: E2E, why: string, notify = true): Promise<number> {
  const run = joinChain.then(() => e2e.joinFromWelcomes());
  joinChain = run.catch(() => 0);
  return run.then(
    (n) => {
      if (notify) notifyJoined(n);
      return n;
    },
    (e: unknown) => {
      console.warn(`joinFromWelcomes (${why}) fehlgeschlagen:`, e);
      return 0;
    },
  );
}
/** Lädt `./e2e` einmalig nach (weitere Aufrufe bekommen dasselbe Versprechen zurück, kein Doppel-Laden). */
function loadE2EModule(): Promise<E2EModule> {
  if (!loadingModule) loadingModule = import("./e2e");
  return loadingModule;
}

/**
 * Registriert das Gerät still, sobald ein Konto angemeldet ist, füllt KeyPackages nach, wenn der Server
 * `e2e.key_packages_low` meldet, und holt neue Welcomes ab (nach `init` einmal, dann bei jedem `mls.welcome`-
 * Weckruf, Vertrag M2 S2 Abschnitt 2). `user` ist `null`, solange niemand angemeldet ist (dann passiert
 * nichts; insbesondere KEIN `wipe()` beim Abmelden, Auftrag Punkt 4 — der Gerätespeicher bleibt bestehen).
 *
 * Gibt die bereite `E2E`-Sitzung zurück (oder `null`, solange `init` noch läuft oder fehlgeschlagen ist),
 * damit die Oberfläche (RoomView, M2 S2 Teil 2) verschlüsseln/entschlüsseln kann, ohne selbst eine zweite
 * Sitzung zu öffnen (ein Gerätespeicher je Konto und Tab, IndexedDB erlaubt keine zwei offenen Instanzen
 * desselben Namens sinnvoll parallel).
 */
export function useE2EDevice(rt: Realtime | null, user: User | null): E2E | null {
  // Verhindert ein zweites init() für dasselbe Konto in dieser Tab-Lebenszeit (StrictMode doppelt mountet,
  // erneutes Rendern mit demselben Nutzer usw.) — init() selbst ist idempotent, aber ein zweiter Lauf wäre
  // unnötige Arbeit (neue KeyPackages generieren kostet Zeit). Hält außerdem EINE E2E-Instanz je Konto:
  // replenishKeyPackages() braucht denselben (schon über init() geöffneten) Gerätespeicher wie init().
  const session = useRef<{ userId: string; e2e: E2E; deviceId: string | null; failed: boolean } | null>(null);
  // Verhindert paralleles Nachladen: läuft schon ein replenishKeyPackages(), wird ein weiteres
  // key_packages_low-Ereignis in der Zwischenzeit ignoriert (Auftrag Punkt 3: "einmal gleichzeitig, nicht
  // parallel stapeln").
  const replenishing = useRef(false);
  // joinFromWelcomes läuft über `joinWelcomes` (Kette auf Modulebene, nie parallel).
  const [ready, setReady] = useState<E2E | null>(null);

  useEffect(() => {
    if (!user) {
      // Abgemeldet: Beim nächsten Anmelden (auch im selben Tab, ohne Neuladen) muss init() erneut laufen,
      // denn erst init() bindet das vorhandene Gerät an die NEUE Sitzung (sonst 403 device_required).
      session.current = null;
      setReady(null);
      return;
    }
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
        // M2 S2 Abschnitt 2: "init ruft nur diesen Endpunkt auf" — alle über ALLE Räume noch nicht
        // abgeholten Welcomes gleich nach init beitreten (z. B. eine Gruppe, die entstand, während dieses
        // Gerät offline war).
        await joinWelcomes(e2e, "nach init");
        if (cancelled) return;
        setReady(e2e);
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
      const s = session.current;
      if (!s || s.userId !== user.id) return; // nicht dieses Konto
      if (msg.type === "e2e.key_packages_low") {
        if (s.deviceId !== msg.deviceId) return; // nicht das eigene Gerät
        if (replenishing.current) return; // schon ein Nachladen im Gang
        replenishing.current = true;
        void s.e2e
          .replenishKeyPackages()
          .catch((e: unknown) => console.warn("Nachladen von KeyPackages fehlgeschlagen:", e))
          .finally(() => {
            replenishing.current = false;
          });
        return;
      }
      if (msg.type === "mls.welcome") void joinWelcomes(s.e2e, "mls.welcome");
      if (msg.type === "e2e.device_list_changed") notifyDeviceListChanged(msg.userId);
    });
  }, [rt, user]);

  return ready;
}
