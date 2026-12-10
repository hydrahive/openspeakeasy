// Stille Geräteregistrierung für die Ende-zu-Ende-Verschlüsselung (M2 Scheibe 1, ADR 0016, Vertrag
// docs/entwicklung/m2-s1-vertrag.md). Kein UI, kein Banner: Scheitert etwas, läuft die App normal weiter
// und es steht nur eine Warnung in der Konsole. Die eigentliche Krypto-Schicht steht in src/e2e/ (dort
// NICHT geändert, nur hier eingebunden) und wird per dynamischem `import()` geladen, damit ts-mls/HPKE/
// noble (ca. 25 KB gzip) nicht im Startbundle landen, sondern erst nach der Anmeldung nachgeladen werden.

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, guessDeviceName, type User } from "./api";
import type { Realtime } from "./realtime";
import type { BackupSourceEvent, E2E } from "./e2e";

// M2 S5 Vertrag Abschnitt 3.4 Schritt 0 ("Das Passwort ist nötig … Darum geschieht dieser Ablauf entweder
// direkt bei der nächsten Anmeldung"): Login.tsx/Register.tsx legen das Passwort hier kurz ab (NUR im
// Arbeitsspeicher dieses Tabs, NIE in IndexedDB/localStorage), BEVOR `onDone` (App.tsx setzt den
// Anmeldestatus, was `useE2EDevice` unten erst lostreten lässt) — direkt nach erfolgreicher Anmeldung/
// Registrierung ist das Passwort kurz da, genau der im Vertrag vorgesehene Moment. `takePendingBackupPassword`
// liest UND LÖSCHT in einem Schritt (nie zweimal verwendbar, kein Wiederanwenden bei einem erneuten Mount).
let pendingBackupPassword: string | null = null;
/** Nur von `Login.tsx`/`Register.tsx` aufgerufen, direkt vor `onDone`. */
export function setPendingBackupPassword(password: string): void {
  pendingBackupPassword = password;
}
function takePendingBackupPassword(): string | null {
  const p = pendingBackupPassword;
  pendingBackupPassword = null;
  return p;
}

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

/** M2 S5 Vertrag Abschnitt 3.4 Schritt 3 ("holt das Gerät je MLS-Raum die Ereignisse vom Server … Seite
 * für Seite"): lädt ALLE Ereignisse eines Raums aufsteigend (ältestes zuerst, wie `setupBackup`/
 * `migrateRoomFromCache` es erwartet), über `eventsBefore` von den jüngsten rückwärts, höchstens 2000
 * Ereignisse (praktische Grenze — ein Raum mit mehr Verlauf lässt die ältesten unmigriert, kein Fehler;
 * `setupBackup` läuft ohnehin bei jeder Anmeldung erneut, bis `hasBackupKey()` wahr ist, s. dort). */
export async function fetchRoomEventsForMigration(roomId: string): Promise<BackupSourceEvent[]> {
  const pages: BackupSourceEvent[][] = [];
  let before = 0;
  for (let i = 0; i < 20; i++) {
    const page = await api.eventsBefore(roomId, before, 100);
    if (page.events.length === 0) break;
    pages.unshift(page.events);
    before = page.events[0]!.seq;
    if (page.events.length < 100) break; // keine weitere Seite davor
  }
  return pages.flat();
}

/** Rückgabe von `useE2EDevice` (M2 S6 Vertrag Abschnitt 8: Grundlage für den Balken "nicht gekoppelt" und
 * die Code-Anzeige). `paired` ist `null`, solange `init` noch läuft/die Sitzung noch nicht bereit ist (noch
 * keine Aussage möglich — die Oberfläche zeigt dann weder Balken noch "Gekoppelt"), sonst der zuletzt von
 * `init`/`finishPairing`/`refreshPaired` gemeldete Stand. */
export interface E2EDeviceState {
  e2e: E2E | null;
  paired: boolean | null;
  /** `deviceId` DIESES Geräts (M2 S6 Vertrag Abschnitt 8: "dieses Gerät"-Markierung in der Geräteliste auf
   * `pages/Devices.tsx`) — `null`, solange `init` noch läuft/fehlgeschlagen ist. */
  deviceId: string | null;
  /** Fragt den aktuellen Kopplungsstand dieses Geräts erneut ab (ohne vollen `init`-Durchlauf) — für die
   * Code-Anzeige: nach jedem `e2e.pairing_completed`-Weckruf bzw. alle 3 s, solange sie offen ist (Vertrag
   * Abschnitt 2e). Ändert `paired` nur, wenn sich wirklich etwas geändert hat (kein unnötiges Rendern). */
  refreshPaired: () => Promise<boolean>;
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
 * desselben Namens sinnvoll parallel). Dazu `paired`/`refreshPaired` (M2 S6 Vertrag Abschnitt 8).
 */
export function useE2EDevice(rt: Realtime | null, user: User | null): E2EDeviceState {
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
  // M2 S6 Vertrag Abschnitt 8: `null` = noch keine Aussage möglich (init läuft noch); `false`/`true` danach
  // der zuletzt bekannte Stand. Eigener State statt aus `ready` abgeleitet, weil `refreshPaired` ihn auch
  // ändern muss, OHNE `ready` (die E2E-Instanz selbst) neu zu setzen.
  const [paired, setPaired] = useState<boolean | null>(null);
  const [deviceId, setDeviceId] = useState<string | null>(null);

  useEffect(() => {
    if (!user) {
      // Abgemeldet: Beim nächsten Anmelden (auch im selben Tab, ohne Neuladen) muss init() erneut laufen,
      // denn erst init() bindet das vorhandene Gerät an die NEUE Sitzung (sonst 403 device_required).
      session.current = null;
      setReady(null);
      setPaired(null);
      setDeviceId(null);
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
        setPaired(result.paired);
        setDeviceId(result.deviceId);
        // M2 S5 Vertrag Abschnitt 3.4 ("Erstkontakt eines Geräts mit S5"): Nur, wenn gerade ein Passwort da
        // ist (frische Anmeldung/Registrierung, `setPendingBackupPassword`) — ohne Passwort sichert dieses
        // Gerät einfach noch nicht (Schritt 0: "Bis dahin sichert das Gerät nicht", kein Fehler, kein
        // Hinweis). `setupBackup` selbst ist idempotent und holt seit Befund C7 bei vorhandenem Schlüssel
        // intern fehlende Räume nach (kein Passwort mehr nötig) — unbedenklich bei jeder Anmeldung erneut
        // aufgerufen.
        //
        // Sicherheitsreview Befund C7 ("das passiert bei jedem App-Start, sobald ein Schlüssel da ist"):
        // OHNE frisches Login-Passwort (z. B. eine fortbestehende Sitzung nach Neuladen der Seite, kein
        // neuer Login) ruft dieser Zweig stattdessen `resumeBackup` auf — braucht kein Passwort, weil der
        // Schlüssel schon lokal liegt (Auftrag: "ein Passwort braucht es dafür nicht"). Ist noch gar kein
        // Schlüssel da, ist `resumeBackup` ein No-op (kein Fehler, kein Hinweis — wie Schritt 0 oben).
        const password = takePendingBackupPassword();
        void (async () => {
          try {
            const { rooms } = await api.rooms();
            const mlsRoomIds = rooms.filter((r) => r.mls_enabled).map((r) => r.room_id);
            const result = password ? await e2e.setupBackup(password, mlsRoomIds, fetchRoomEventsForMigration) : await e2e.resumeBackup(mlsRoomIds, fetchRoomEventsForMigration);
            if (result.failedRoomIds.length > 0) {
              console.warn(`Verlaufssicherung: ${result.failedRoomIds.length} Raum/Räume konnten nicht gesichert werden (wird beim nächsten App-Start erneut versucht):`, result.failedRoomIds);
            }
          } catch (err) {
            // Vertrag 4c (falsches Passwort kann hier eigentlich nicht auftreten: derselbe Login-Vorgang
            // hat das Passwort schon gegen den Server geprüft) bzw. ein Netzwerkfehler — kein Blocker für
            // die normale Nutzung, nur Konsole (wie jede andere stille E2E-Hintergrundaufgabe hier).
            console.warn("Einrichten/Fortsetzen der Verlaufssicherung fehlgeschlagen (App läuft normal weiter):", err);
          }
        })();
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
      // M2 S6 Vertrag Abschnitt 2d/8: Weckruf an GENAU Ns Sitzung, sobald A die Kopplung beglaubigt hat —
      // sofort `finishPairing` versuchen (die Oberfläche ruft `startPairing` selbst auf und kennt die
      // `pairingId`; dieser Hook merkt sich keine, `finishPairing` prüft das selbst gegen `pendingPairing`
      // und wirft harmlos, falls es eine ANDERE/keine laufende Anfrage betrifft).
      if (msg.type === "e2e.pairing_completed") {
        void s.e2e
          .finishPairing(msg.pairingId)
          .then(() => s.e2e.isPaired())
          .then(setPaired)
          .catch(() => undefined); // noch nicht die eigene/noch nicht fertige Anfrage: kein Fehler fürs UI
      }
    });
  }, [rt, user]);

  const refreshPaired = useCallback(async (): Promise<boolean> => {
    const e2e = session.current?.e2e;
    if (!e2e) return false;
    const p = await e2e.isPaired();
    setPaired(p);
    return p;
  }, []);

  return useMemo(() => ({ e2e: ready, paired, deviceId, refreshPaired }), [ready, paired, deviceId, refreshPaired]);
}
