// Tests für mlsRoom.ts mit einem Fake-E2E (Stub-Objekt): kein ts-mls, kein IndexedDB, keine echte Krypto
// nötig — createInbox/sendEncrypted kennen nur das MLSRoomE2E-Interface (ensureGroup/encrypt/decrypt/
// processCommit/sendWithEpochRetry), die hier durch Vitest-Mocks ersetzt sind.

import { describe, expect, it, vi } from "vitest";
import { createInbox, sendEncrypted } from "./mlsRoom";
import type { DecryptResult, MLSCiphertext } from "./e2e";
import { EpochConflictError } from "./e2e/api";
import type { WireEvent } from "./api";

/** Baut ein minimales WireEvent für die Tests (nur die Felder, die mlsRoom.ts/timeline.ts lesen). */
function ev(partial: Partial<WireEvent> & { seq: number; type: string }): WireEvent {
  return {
    event_id: "e" + partial.seq,
    room_id: "!room",
    sender: "@a:srv",
    device_id: "d1",
    content: {},
    content_hash: "h",
    content_salt: "s",
    thread_root: "",
    target: "",
    enc: "clear",
    ts: 1,
    prev_hash: "",
    sig: "",
    ...partial,
  };
}

/** Fake-E2E mit kontrollierbarem Verhalten je Test. */
function fakeE2E(opts?: { decrypt?: (e: MLSCiphertext) => Promise<DecryptResult>; processCommit?: (e: { seq: number; content: { commit: string } }) => Promise<void> }) {
  const calls = { processCommit: [] as number[], decrypt: [] as number[], ensureGroup: 0, sendWithEpochRetry: 0 };
  return {
    calls,
    e2e: {
      ensureGroup: vi.fn(async () => {
        calls.ensureGroup++;
        return { createdHere: false };
      }),
      encrypt: vi.fn(async () => ({ ciphertext: "ct" }) as MLSCiphertext),
      decrypt: vi.fn(async (_roomId: string, e: MLSCiphertext) => {
        return opts?.decrypt ? opts.decrypt(e) : ({ ok: true, plaintext: new TextEncoder().encode(JSON.stringify({ body: "ok" })) } as DecryptResult);
      }),
      processCommit: vi.fn(async (_roomId: string, e: { seq: number; content: { commit: string } }) => {
        calls.processCommit.push(e.seq);
        if (opts?.processCommit) await opts.processCommit(e);
      }),
      sendWithEpochRetry: vi.fn(async (_roomId: string, _bytes: Uint8Array, sendFn: (c: MLSCiphertext) => Promise<void>, catchUp: () => Promise<void>) => {
        calls.sendWithEpochRetry++;
        try {
          await sendFn({ ciphertext: "ct" });
        } catch (e) {
          if (!(e instanceof EpochConflictError)) throw e;
          await catchUp();
          await sendFn({ ciphertext: "ct2" });
        }
      }),
    },
  };
}

describe("createInbox", () => {
  it("wendet einen Commit vor der folgenden Nachricht an, auch wenn push() aufgerufen wird, bevor der erste Durchlauf fertig ist", async () => {
    const order: string[] = [];
    const { e2e } = fakeE2E({
      processCommit: async (e) => {
        order.push("commit:" + e.seq);
        await new Promise((r) => setTimeout(r, 5)); // absichtlich langsam: zweiter push() darf nicht überholen
      },
      decrypt: async () => {
        order.push("decrypt");
        return { ok: true, plaintext: new TextEncoder().encode(JSON.stringify({ body: "hi" })) };
      },
    });
    const inbox = createInbox(e2e, "!room");

    const commitEvent = ev({ seq: 1, type: "mls.commit.v1", content: { commit: "Y29tbWl0" } });
    const msgEvent = ev({ seq: 2, type: "chat.message.v1", enc: "mls", content: { ciphertext: "Y2lwaGVy" } });

    // Zwei parallele push()-Aufrufe (wie ein Live-Push, der ankommt, während die erste Seite noch läuft).
    const p1 = inbox.push([commitEvent]);
    const p2 = inbox.push([msgEvent]);
    const [r1, r2] = await Promise.all([p1, p2]);

    expect(order).toEqual(["commit:1", "decrypt"]); // commit zuerst, obwohl beide push() gleichzeitig starten
    expect(r1).toEqual([]); // Commit wird nicht angezeigt
    expect(r2).toHaveLength(1);
    expect(r2[0]!.content).toEqual({ body: "hi" });
  });

  it("Entschlüsselungsfehler ergibt einen Platzhalter an derselben seq, kein Absturz", async () => {
    const { e2e } = fakeE2E({ decrypt: async () => ({ ok: false, reason: "crypto_error" }) });
    const inbox = createInbox(e2e, "!room");
    const msgEvent = ev({ seq: 5, type: "chat.message.v1", enc: "mls", content: { ciphertext: "a2Fwdzd0" } });

    const out = await inbox.push([msgEvent]);

    expect(out).toHaveLength(1);
    expect(out[0]!.seq).toBe(5);
    expect(out[0]!.content).toEqual({ _e2e_failed: true });
  });

  it("ein Klartext-Ereignis (enc != mls) bleibt unverändert", async () => {
    const { e2e, calls } = fakeE2E();
    const inbox = createInbox(e2e, "!room");
    const plain = ev({ seq: 1, type: "chat.message.v1", enc: "clear", content: { body: "hallo" } });

    const out = await inbox.push([plain]);

    expect(out).toEqual([plain]);
    expect(calls.decrypt).toEqual([]);
    expect(e2e.decrypt).not.toHaveBeenCalled();
  });

  it("ein mls.commit.v1-Ereignis wird nie in der Rückgabe sichtbar", async () => {
    const { e2e, calls } = fakeE2E();
    const inbox = createInbox(e2e, "!room");
    const commit = ev({ seq: 3, type: "mls.commit.v1", content: { commit: "Y29tbWl0" } });

    const out = await inbox.push([commit]);

    expect(out).toEqual([]);
    expect(calls.processCommit).toEqual([3]);
  });

  it("ein Fehler von processCommit wird protokolliert, nicht geworfen (restliche Seite bleibt verarbeitbar)", async () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const { e2e } = fakeE2E({
      processCommit: async () => {
        throw new Error("kaputt");
      },
    });
    const inbox = createInbox(e2e, "!room");
    const commit = ev({ seq: 1, type: "mls.commit.v1", content: { commit: "Y29tbWl0" } });
    const msg = ev({ seq: 2, type: "chat.message.v1", enc: "mls", content: { ciphertext: "YWJj" } });

    const out = await inbox.push([commit, msg]);

    expect(out).toHaveLength(1); // die Nachricht wird trotzdem verarbeitet
    expect(warn).toHaveBeenCalled();
    warn.mockRestore();
  });
});

describe("sendEncrypted", () => {
  it("ruft ensureGroup und verschlüsselt/sendet einmal, wenn sendWire sofort klappt", async () => {
    const { e2e, calls } = fakeE2E();
    const sendWire = vi.fn(async () => undefined);
    const catchUp = vi.fn(async () => undefined);

    await sendEncrypted({
      e2e,
      roomId: "!room",
      peerUserId: "@b:srv",
      type: "chat.message.v1",
      plaintext: { body: "hallo" },
      txn: "t1",
      sendWire,
      catchUp,
    });

    expect(calls.ensureGroup).toBe(1);
    expect(sendWire).toHaveBeenCalledTimes(1);
    expect(sendWire).toHaveBeenCalledWith({ ciphertext: "ct", target: undefined }, "t1", "chat.message.v1", "mls");
    expect(catchUp).not.toHaveBeenCalled();
  });

  it("holt bei 409 epoch_conflict nach und sendet mit DERSELBEN txn erneut", async () => {
    const { e2e } = fakeE2E();
    let attempt = 0;
    const sendWire = vi.fn(async (_c: { ciphertext: string; target?: string }, _txn: string, _type: string, _enc: "mls") => {
      attempt++;
      if (attempt === 1) {
        const err = new Error("epoch_conflict") as Error & { code: string; currentEpoch: number };
        err.code = "epoch_conflict";
        err.currentEpoch = 3;
        throw err;
      }
    });
    const catchUp = vi.fn(async () => undefined);

    await sendEncrypted({
      e2e,
      roomId: "!room",
      peerUserId: "@b:srv",
      type: "chat.message.v1",
      plaintext: { body: "hallo" },
      txn: "gleiche-txn",
      sendWire,
      catchUp,
    });

    expect(catchUp).toHaveBeenCalledTimes(1);
    expect(sendWire).toHaveBeenCalledTimes(2);
    expect(sendWire.mock.calls[0]![1]).toBe("gleiche-txn");
    expect(sendWire.mock.calls[1]![1]).toBe("gleiche-txn"); // dieselbe txn beim Wiederholen, kein Duplikat
  });

  it("target bleibt bei edit/delete Klartext der Hülle (eigenes Argument, nicht im Chiffrat)", async () => {
    const { e2e } = fakeE2E();
    const sendWire = vi.fn(async () => undefined);

    await sendEncrypted({
      e2e,
      roomId: "!room",
      peerUserId: "@b:srv",
      type: "chat.edit.v1",
      plaintext: { body: "neuer Text" },
      target: "ev-123",
      txn: "t2",
      sendWire,
      catchUp: vi.fn(),
    });

    expect(sendWire).toHaveBeenCalledWith({ ciphertext: "ct", target: "ev-123" }, "t2", "chat.edit.v1", "mls");
  });
});
