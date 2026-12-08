// M2 Scheibe 6 Teil B: Gruppen auf GERÄTE-Ebene (Vertrag docs/entwicklung/m2-s6-vertrag.md Abschnitt 5),
// Integrationstest gegen den gemeinsamen Fake-Server (fakeServer.ts, wie members.test.ts/heal.test.ts).
// Anna hat zwei eigene Geräte (gekoppelt über startPairing/approvePairing/finishPairing, M2 S6 Kern), Ben
// eines — eine DM zwischen Anna und Ben nimmt beide Anna-Geräte als Blätter auf (Abschnitt 5: "Anlegen …
// ZUSÄTZLICH die anderen eigenen Geräte"); ein drittes gekoppeltes Gerät wird nachträglich per healRoom
// hinzugefügt, ein widerrufenes per healRoom entfernt.
import "fake-indexeddb/auto";
import { IDBFactory } from "fake-indexeddb";
import { beforeEach, describe, expect, it } from "vitest";
import { createE2EForTests, type E2E } from "./index";
import { makeFakeServer } from "./fakeServer";

/** Wie index.test.ts' `initOnOwnDevice`: zwei Geräte DESSELBEN Kontos brauchen getrennte IndexedDB-
 * Speicher — `init`/`finishPairing`/`approvePairing` öffnen die Datenbank über das globale `indexedDB`;
 * danach arbeitet die Instanz über ihre eigene offene Verbindung weiter (auch nach dem Zurücksetzen hier). */
async function onOwnDevice<T>(f: () => Promise<T>): Promise<T> {
  const saved = globalThis.indexedDB;
  globalThis.indexedDB = new IDBFactory();
  try {
    return await f();
  } finally {
    globalThis.indexedDB = saved;
  }
}

function makeCatchUpFrom(e2e: E2E, roomId: string, server: ReturnType<typeof makeFakeServer>) {
  return async () => {
    const commits = server.commitEventsSince(roomId, 0);
    for (const c of commits) {
      try {
        await e2e.processCommit(roomId, c);
      } catch {
        // schon angewendet — siehe members.test.ts, derselbe Kommentar.
      }
    }
  };
}

describe("M2 Scheibe 6 Teil B: Gruppen auf Geräte-Ebene gegen einen Fake-Server", () => {
  let server: ReturnType<typeof makeFakeServer>;
  let n = 0;

  beforeEach(() => {
    server = makeFakeServer();
    n++;
  });

  function ids(tag: string) {
    return `@${tag}${n}:server${n}.example.org`;
  }

  /** Ein Gerät = eigene Sitzung (Fake: Header X-Test-Device), eigene IndexedDB. Die deviceId steht erst nach
   * `init` fest, darum liest `fetch` sie zur Laufzeit aus `dev.id`. */
  async function device(userId: string, name: string): Promise<{ e2e: E2E; id: string }> {
    const dev = { e2e: null as unknown as E2E, id: "" };
    const f = ((url: string, init?: RequestInit) => server.fetchAs(userId, dev.id || undefined)(url, init)) as typeof fetch;
    dev.e2e = createE2EForTests({ fetch: f });
    await onOwnDevice(async () => {
      dev.id = (await dev.e2e.init({ userId, displayName: name })).deviceId;
    });
    return dev;
  }

  async function pair(newDev: { e2e: E2E }, oldDev: { e2e: E2E }) {
    const started = await newDev.e2e.startPairing();
    await oldDev.e2e.approvePairing(await oldDev.e2e.lookupPairing(started.code));
    await newDev.e2e.finishPairing(started.pairingId);
  }

  const enc = (t: string) => new TextEncoder().encode(t);
  const text = (r: { ok: boolean; plaintext?: Uint8Array }) => (r.ok && r.plaintext ? new TextDecoder().decode(r.plaintext) : null);

  it("(a) DM: Anna hat zwei Geräte, Ben eines → drei Blätter; beide Anna-Geräte lesen Ben", async () => {
    const userA = ids("anna");
    const userB = ids("bob");
    const a1 = await device(userA, "Anna PC");
    const a2 = await device(userA, "Anna Handy");
    await pair(a2, a1);
    const b = await device(userB, "Ben");
    const roomId = `!dm-${n}:server${n}.example.org`;

    await b.e2e.ensureGroup(roomId, userA);
    const leaves = await b.e2e.groupMemberDevices(roomId);
    expect(leaves.map((l) => `${l.userId}/${l.deviceId}`).sort()).toEqual([`${userA}/${a1.id}`, `${userA}/${a2.id}`, `${userB}/${b.id}`].sort());

    await a1.e2e.joinFromWelcomes();
    await a2.e2e.joinFromWelcomes();
    const ct = await b.e2e.encrypt(roomId, enc("an beide Geräte 222"));
    expect(text(await a1.e2e.decrypt(roomId, ct))).toBe("an beide Geräte 222");
    expect(text(await a2.e2e.decrypt(roomId, ct))).toBe("an beide Geräte 222");
  });

  it("(b) ein später gekoppeltes drittes Gerät kommt per healRoom hinein; (c) ein widerrufenes fliegt raus und liest nichts Neues; (e) Sollzustand → kein Commit", async () => {
    const userA = ids("anna");
    const userB = ids("bob");
    const a1 = await device(userA, "Anna PC");
    const b = await device(userB, "Ben");
    const roomId = `!dm-${n}:server${n}.example.org`;
    await b.e2e.ensureGroup(roomId, userA);
    await a1.e2e.joinFromWelcomes();

    const a3 = await device(userA, "Anna Laptop");
    await pair(a3, a1);
    const catchUpB = makeCatchUpFrom(b.e2e, roomId, server);
    const healed = await b.e2e.healRoom(roomId, [], catchUpB);
    expect(healed.added).toEqual([`${userA}/${a3.id}`]);
    await a3.e2e.joinFromWelcomes();
    // a1 ist online und wendet den Add-Commit live an (wie über die Ereigniskette).
    const catchUpA1 = makeCatchUpFrom(a1.e2e, roomId, server);
    await catchUpA1();
    const ct1 = await b.e2e.encrypt(roomId, enc("auch für den Laptop 333"));
    expect(text(await a3.e2e.decrypt(roomId, ct1))).toBe("auch für den Laptop 333");

    // (e) nichts mehr zu tun: kein weiterer Commit
    const commitsBefore = server.commitEventsSince(roomId, 0).length;
    const nothing = await b.e2e.healRoom(roomId, [], catchUpB);
    expect(nothing).toEqual({ added: [], removed: [], skipped: [] });
    expect(server.commitEventsSince(roomId, 0).length).toBe(commitsBefore);

    // (c) Anna widerruft den Laptop → Ben heilt → Laptop-Blatt weg, neue Nachricht für ihn unlesbar
    await a1.e2e.revokeDevice(a3.id);
    const removed = await b.e2e.healRoom(roomId, [], catchUpB);
    expect(removed.removed).toEqual([`${userA}/${a3.id}`]);
    const leaves = await b.e2e.groupMemberDevices(roomId);
    expect(leaves.some((l) => l.deviceId === a3.id)).toBe(false);
    const ct2 = await b.e2e.encrypt(roomId, enc("nach Widerruf 444"));
    await makeCatchUpFrom(a3.e2e, roomId, server)().catch(() => undefined);
    expect((await a3.e2e.decrypt(roomId, ct2)).ok).toBe(false);
    await catchUpA1();
    expect(text(await a1.e2e.decrypt(roomId, ct2))).toBe("nach Widerruf 444");
    // BEKANNTE LÜCKE (Task, Vertrag S6 Abschnitt 5a): Ein Gerät, das Add UND Widerruf verpasst hat, scheitert
    // beim Nachholen am Add-Commit, weil die Auth-Prüfung nur die AKTUELLE Liste kennt. Wird separat gelöst.
  });
});
