// Tests für mlsRoom.ts mit einem Fake-E2E (Stub-Objekt): kein ts-mls, kein IndexedDB, keine echte Krypto
// nötig — createInbox/sendEncrypted kennen nur das MLSRoomE2E-Interface (ensureGroup/encrypt/decrypt/
// processCommit/sendWithEpochRetry/groupMemberUserIds/addMembers/removeMembers/healRoom), die hier durch
// Vitest-Mocks ersetzt sind.

import { describe, expect, it, vi } from "vitest";
import { createInbox, sendEncrypted, MembershipNotHealedError } from "./mlsRoom";
import type { BackupRecordPlaintext, DecryptResult, MLSCiphertext, OpenedBackupPage } from "./e2e";
import { EpochConflictError, MembershipPendingError } from "./e2e/api";
import type { MemberEvent } from "./e2e/heal";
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

/** Fake-E2E mit kontrollierbarem Verhalten je Test. `groupMembers` ist ein veränderliches Set (Vertrag
 * M2 S3): `healRoom` im Fake entfernt daraus, was laut den übergebenen `memberEvents` entfernt gehört —
 * genug für die Sendesperre/Heilen-Tests von mlsRoom.ts, ohne echtes members.ts/ts-mls zu brauchen. */
function fakeE2E(opts?: {
  decrypt?: (e: MLSCiphertext) => Promise<DecryptResult>;
  processCommit?: (e: { seq: number; content: { commit: string } }) => Promise<void>;
  groupMembers?: Set<string>;
}) {
  const calls = { processCommit: [] as number[], decrypt: [] as number[], ensureGroup: 0, sendWithEpochRetry: 0, healRoom: 0, addMembers: 0, removeMembers: 0 };
  const groupMembers = opts?.groupMembers ?? new Set<string>();
  return {
    calls,
    groupMembers,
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
        return {};
      }),
      // sendWithEpochRetry simuliert hier NUR den epoch_conflict-Pfad (wie bisher) — der
      // membership_pending-Pfad wird in mlsRoom.ts selbst um sendOnce herum behandelt, DIESE Fake-Funktion
      // bildet dafür nur den rohen sendWire-Aufruf nach (sendWireFailsOnce).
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
      groupMemberUserIds: vi.fn(async () => [...groupMembers]),
      addMembers: vi.fn(async (_roomId: string, userIds: string[]) => {
        calls.addMembers++;
        for (const u of userIds) groupMembers.add(u);
        return { added: userIds, skipped: [] };
      }),
      removeMembers: vi.fn(async (_roomId: string, userIds: string[]) => {
        calls.removeMembers++;
        for (const u of userIds) groupMembers.delete(u);
        return { removed: userIds };
      }),
      healRoom: vi.fn(async (roomId: string, memberEvents: readonly MemberEvent[]): Promise<{ added: string[]; removed: string[]; skipped: string[] }> => {
        calls.healRoom++;
        // Minimaler Nachbau des echten healRoom (heal.ts): entfernt aus groupMembers, was laut der
        // LETZTEN gesehenen Änderung je Konto entfernt gehört (reicht für diese Tests, kein echtes
        // members.ts nötig).
        const latest = new Map<string, MemberEvent>();
        for (const e of memberEvents) {
          const prev = latest.get(e.username);
          if (!prev || e.seq > prev.seq) latest.set(e.username, e);
        }
        for (const e of latest.values()) {
          if (e.change !== "removed") continue;
          const userId = `@${e.username}:${roomId.includes(":") ? roomId.slice(roomId.lastIndexOf(":") + 1) : "srv"}`;
          groupMembers.delete(userId);
        }
        return { added: [], removed: [], skipped: [] };
      }),
      // M2 S6 Teil B: Diese Tests prüfen keine Geräte-Widerrufe (eigener Testbereich in heal.test.ts/
      // mlsRoom.test.ts-Erweiterung unten) — leere Geräteliste heißt "keine Blätter, also nie widerrufen"
      // (revokedDevicesIn/revokedDevicesStillInGroup liefern dann immer []).
      groupMemberDevices: vi.fn(async (): Promise<{ userId: string; deviceId: string }[]> => []),
      fetchDeviceList: vi.fn(async (): Promise<{ devices: { deviceId: string }[] }> => ({ devices: [] })),
      // M2 S5: Diese Tests prüfen den Sicherungs-Hook NICHT (eigener Testbereich unten,
      // "Verlaufssicherung") — ohne lokalen Sicherungsschlüssel ist jeder Aufruf hier ein No-op/leere
      // Seite (wie die echte Implementierung, index.ts: "kein Sicherungsschlüssel, kein Fehler").
      hasBackupKey: vi.fn(async (): Promise<boolean> => false),
      backupRecord: vi.fn(async (_roomId: string, _eventId: string, _record: BackupRecordPlaintext): Promise<void> => undefined),
      readBackup: vi.fn(async (_roomId: string, _opts?: { beforeSeq?: number; limit?: number }): Promise<OpenedBackupPage> => ({ records: [], errors: [], hasMore: false, nextBeforeSeq: undefined })),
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

  it("room.member.v1 erscheint nie als Nachricht in der Rückgabe, geht aber an onMember (M2 S3 Auftrag Punkt 4)", async () => {
    const { e2e } = fakeE2E();
    const onMember = vi.fn();
    const inbox = createInbox(e2e, "!room:srv", { onMember });
    const memberEv = ev({ seq: 7, type: "room.member.v1", enc: "clear", sender: "@owner:srv", content: { username: "carl", change: "removed" } });

    const out = await inbox.push([memberEv]);

    expect(out).toEqual([]); // keine Nachricht
    expect(onMember).toHaveBeenCalledWith({ seq: 7, username: "carl", change: "removed" }, "@owner:srv");
    expect(inbox.memberEvents()).toEqual([{ seq: 7, username: "carl", change: "removed" }]);
  });

  it("Mismatch: ein Commit mit acks_member_seq, dessen Konto laut Gruppe weiterhin Mitglied ist, löst onMismatch aus (M2 S3 Abschnitt 3)", async () => {
    const { e2e } = fakeE2E({ groupMembers: new Set(["@carl:srv"]) }); // C bleibt trotz "entfernt" drin: falsche Quittung
    const onMismatch = vi.fn();
    const inbox = createInbox(e2e, "!room:srv", { onMismatch });

    const memberEv = ev({ seq: 5, type: "room.member.v1", enc: "clear", content: { username: "carl", change: "removed" } });
    await inbox.push([memberEv]);

    const commit = ev({ seq: 6, type: "mls.commit.v1", content: { commit: "Y29tbWl0", acks_member_seq: 5 } });
    await inbox.push([commit]);

    expect(onMismatch).toHaveBeenCalledWith("carl");
  });

  it("kein Mismatch, wenn das entfernte Konto nach dem Commit wirklich draußen ist", async () => {
    const { e2e, groupMembers } = fakeE2E({ groupMembers: new Set(["@carl:srv"]) });
    const onMismatch = vi.fn();
    const inbox = createInbox(e2e, "!room:srv", { onMismatch });

    await inbox.push([ev({ seq: 5, type: "room.member.v1", enc: "clear", content: { username: "carl", change: "removed" } })]);
    groupMembers.delete("@carl:srv"); // der Commit hat C wirklich entfernt (wie removeMembers es täte)
    await inbox.push([ev({ seq: 6, type: "mls.commit.v1", content: { commit: "Y29tbWl0", acks_member_seq: 5 } })]);

    expect(onMismatch).not.toHaveBeenCalled();
  });

  it("kein Mismatch, wenn das zugehörige room.member.v1 (noch) nicht gesehen wurde (nicht prüfbar statt falsch-positiv)", async () => {
    const { e2e } = fakeE2E({ groupMembers: new Set(["@carl:srv"]) });
    const onMismatch = vi.fn();
    const inbox = createInbox(e2e, "!room:srv", { onMismatch });

    // KEIN room.member.v1 vorher gesehen — trotzdem ein Commit mit acks_member_seq auf eine unbekannte seq.
    await inbox.push([ev({ seq: 6, type: "mls.commit.v1", content: { commit: "Y29tbWl0", acks_member_seq: 5 } })]);

    expect(onMismatch).not.toHaveBeenCalled();
  });
});

/** M2 S5: `sendWire` liefert jetzt das bestätigte `WireEvent` (für den Sicherungs-Hook, `backupOwnSend`) —
 * diese Tests prüfen den Hook selbst nicht (eigener Testbereich "Verlaufssicherung" unten), brauchen aber
 * IRGENDEIN gültiges `WireEvent` als Rückgabewert, sonst würde `sendEncrypted` beim `backupRecord`-Aufruf
 * auf `undefined.event_id` stolpern (Fake-`backupRecord` oben ist ein No-op, prüft das Argument aber nicht
 * weiter, trotzdem muss die Form stimmen). */
function fakeSentEvent(partial?: Partial<WireEvent>): WireEvent {
  return ev({ seq: 0, type: "chat.message.v1", ...partial });
}

describe("sendEncrypted", () => {
  it("ruft ensureGroup und verschlüsselt/sendet einmal, wenn sendWire sofort klappt", async () => {
    const { e2e, calls } = fakeE2E();
    const sendWire = vi.fn(async () => fakeSentEvent());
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
      return fakeSentEvent();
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
    const sendWire = vi.fn(async () => fakeSentEvent());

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

  it("Sendesperre: ein laut memberEvents entferntes, aber weiterhin in der Gruppe stehendes Konto verhindert das Senden, AUCH wenn der Server (sendWire) keine Sperre setzt (M2 S3 Abschnitt 3, Buddy-Entscheidung)", async () => {
    // C bleibt in groupMembers, egal was healRoom (das Fake) versucht — simuliert einen Heilversuch, der
    // aus irgendeinem Grund nicht durchkommt (z. B. kein KeyPackage mehr abholbar für den Remove selbst
    // nötig wäre das nicht, aber der Test prüft die Sperre unabhängig vom WARUM).
    const { e2e } = fakeE2E({ groupMembers: new Set(["@carl:srv"]) });
    e2e.healRoom = vi.fn(async () => ({ added: [], removed: [], skipped: [] })); // heilt NICHT wirklich
    const sendWire = vi.fn(async () => fakeSentEvent());
    const memberEvents: MemberEvent[] = [{ seq: 5, username: "carl", change: "removed" }];

    await expect(
      sendEncrypted({
        e2e,
        roomId: "!room:srv",
        peerUserId: "@b:srv",
        type: "chat.message.v1",
        plaintext: { body: "nach dem Entfernen 0815" },
        txn: "t3",
        sendWire,
        catchUp: vi.fn(),
        memberEvents,
      }),
    ).rejects.toThrow(MembershipNotHealedError);

    expect(sendWire).not.toHaveBeenCalled(); // kein Senden, obwohl der Fake-Server (sendWire) gar keine Sperre hätte
  });

  it("Sendesperre löst sich durch erfolgreiches Heilen: danach wird normal verschlüsselt und gesendet", async () => {
    const { e2e, groupMembers } = fakeE2E({ groupMembers: new Set(["@carl:srv"]) });
    // healRoom entfernt C wirklich (wie removeMembers es im echten System täte).
    const originalHealRoom = e2e.healRoom;
    e2e.healRoom = vi.fn(async (roomId: string, memberEvents: readonly MemberEvent[]) => {
      groupMembers.delete("@carl:srv");
      return originalHealRoom(roomId, memberEvents);
    });
    const sendWire = vi.fn(async () => fakeSentEvent());
    const memberEvents: MemberEvent[] = [{ seq: 5, username: "carl", change: "removed" }];

    await sendEncrypted({
      e2e,
      roomId: "!room:srv",
      peerUserId: "@b:srv",
      type: "chat.message.v1",
      plaintext: { body: "nach dem Heilen wieder sendbar" },
      txn: "t4",
      sendWire,
      catchUp: vi.fn(),
      memberEvents,
    });

    expect(e2e.healRoom).toHaveBeenCalledTimes(1);
    expect(sendWire).toHaveBeenCalledTimes(1);
  });

  it("M2 S6 Abschnitt 5: ein widerrufenes Gerät in der Gruppe verhindert das Senden, bis healRoom es wirklich entfernt", async () => {
    const { e2e } = fakeE2E();
    // @carl:srv hat laut Blatt noch "d-alt" in der Gruppe, seine geprüfte Liste kennt dieses Gerät aber
    // nicht mehr (Widerruf) — healRoom im Fake entfernt es NICHT wirklich beim ersten Aufruf.
    e2e.groupMemberDevices = vi.fn(async () => [{ userId: "@carl:srv", deviceId: "d-alt" }]);
    e2e.fetchDeviceList = vi.fn(async () => ({ devices: [] })); // d-alt steht nicht (mehr) in der Liste
    e2e.healRoom = vi.fn(async () => ({ added: [], removed: [], skipped: [] })); // heilt NICHT wirklich
    const sendWire = vi.fn(async () => fakeSentEvent());

    await expect(
      sendEncrypted({ e2e, roomId: "!room:srv", peerUserId: "@b:srv", type: "chat.message.v1", plaintext: { body: "x" }, txn: "t-dev1", sendWire, catchUp: vi.fn(), memberEvents: [] }),
    ).rejects.toThrow(MembershipNotHealedError);

    expect(sendWire).not.toHaveBeenCalled();
    expect(e2e.healRoom).toHaveBeenCalledTimes(1);
  });

  it("M2 S6 Abschnitt 5: ein neu gekoppeltes Gerät fehlt in der Gruppe → vor dem Senden aufnehmen (Desktop-App las DM nicht)", async () => {
    const { e2e } = fakeE2E();
    let healed = false;
    // Ben hat d1 in der Gruppe; seine Liste kennt zusätzlich das neu gekoppelte d2 (z. B. die Desktop-App).
    e2e.groupMemberDevices = vi.fn(async () => [{ userId: "@ben:srv", deviceId: "d1" }, ...(healed ? [{ userId: "@ben:srv", deviceId: "d2" }] : [])]);
    e2e.fetchDeviceList = vi.fn(async () => ({ devices: [{ deviceId: "d1" }, { deviceId: "d2" }] }));
    e2e.healRoom = vi.fn(async (): Promise<{ added: string[]; removed: string[]; skipped: string[] }> => {
      healed = true;
      return { added: ["@ben:srv/d2"], removed: [], skipped: [] };
    });
    const sendWire = vi.fn(async () => fakeSentEvent());

    await sendEncrypted({ e2e, roomId: "!room:srv", peerUserId: "@ben:srv", type: "chat.message.v1", plaintext: { body: "x" }, txn: "t-dev3", sendWire, catchUp: vi.fn(), memberEvents: [] });

    expect(e2e.healRoom).toHaveBeenCalledTimes(1);
    expect(sendWire).toHaveBeenCalledTimes(1);
  });

  it("M2 S6 Abschnitt 5: scheitert das Aufnehmen fehlender Geräte, wird trotzdem gesendet (keine Sperre)", async () => {
    const { e2e } = fakeE2E();
    e2e.groupMemberDevices = vi.fn(async () => [{ userId: "@ben:srv", deviceId: "d1" }]);
    e2e.fetchDeviceList = vi.fn(async () => ({ devices: [{ deviceId: "d1" }, { deviceId: "d2" }] }));
    e2e.healRoom = vi.fn(async () => {
      throw new Error("kein KeyPackage");
    });
    const sendWire = vi.fn(async () => fakeSentEvent());

    await sendEncrypted({ e2e, roomId: "!room:srv", peerUserId: "@ben:srv", type: "chat.message.v1", plaintext: { body: "x" }, txn: "t-dev4", sendWire, catchUp: vi.fn(), memberEvents: [] });

    expect(sendWire).toHaveBeenCalledTimes(1);
  });

  it("vollständige Gruppe: kein zusätzliches Heilen vor dem Senden", async () => {
    const { e2e } = fakeE2E();
    e2e.groupMemberDevices = vi.fn(async () => [{ userId: "@ben:srv", deviceId: "d1" }]);
    e2e.fetchDeviceList = vi.fn(async () => ({ devices: [{ deviceId: "d1" }] }));
    const heal = vi.fn(async () => ({ added: [], removed: [], skipped: [] }));
    e2e.healRoom = heal;
    const sendWire = vi.fn(async () => fakeSentEvent());

    await sendEncrypted({ e2e, roomId: "!room:srv", peerUserId: "@ben:srv", type: "chat.message.v1", plaintext: { body: "x" }, txn: "t-dev5", sendWire, catchUp: vi.fn(), memberEvents: [] });

    expect(heal).not.toHaveBeenCalled();
    expect(sendWire).toHaveBeenCalledTimes(1);
  });

  it("M2 S6 Abschnitt 5: löst sich die Geräte-Sendesperre durch erfolgreiches Heilen, wird normal gesendet", async () => {
    const { e2e } = fakeE2E();
    let revoked = true;
    e2e.groupMemberDevices = vi.fn(async () => (revoked ? [{ userId: "@carl:srv", deviceId: "d-alt" }] : []));
    e2e.fetchDeviceList = vi.fn(async () => ({ devices: [] }));
    e2e.healRoom = vi.fn(async (): Promise<{ added: string[]; removed: string[]; skipped: string[] }> => {
      revoked = false; // heilt wirklich: das widerrufene Blatt verschwindet
      return { added: [], removed: ["@carl:srv/d-alt"], skipped: [] };
    });
    const sendWire = vi.fn(async () => fakeSentEvent());

    await sendEncrypted({ e2e, roomId: "!room:srv", peerUserId: "@b:srv", type: "chat.message.v1", plaintext: { body: "x" }, txn: "t-dev2", sendWire, catchUp: vi.fn(), memberEvents: [] });

    expect(e2e.healRoom).toHaveBeenCalledTimes(1);
    expect(sendWire).toHaveBeenCalledTimes(1);
  });

  it("Neu hinzugefügte Konten, die in der Gruppe noch fehlen, werden VOR dem Verschlüsseln aufgenommen (sonst könnten sie die Nachricht nie lesen)", async () => {
    const { e2e, groupMembers } = fakeE2E({ groupMembers: new Set(["@anna:srv"]) });
    const order: string[] = [];
    e2e.healRoom = vi.fn(async () => {
      order.push("heal");
      groupMembers.add("@bob:srv");
      return { added: [], removed: [], skipped: [] };
    });
    const sendWire = vi.fn(async () => {
      order.push("send");
      return fakeSentEvent();
    });
    const memberEvents: MemberEvent[] = [{ seq: 2, username: "bob", change: "added" }];

    await sendEncrypted({ e2e, roomId: "!room:srv", type: "chat.message.v1", plaintext: { body: "geheimer Text 4711" }, txn: "t5", sendWire, catchUp: vi.fn(), memberEvents });

    expect(order).toEqual(["heal", "send"]);
  });

  it("Scheitert das Aufnehmen neuer Konten, wird trotzdem gesendet (keine Sperre wie beim Entfernen)", async () => {
    const { e2e } = fakeE2E({ groupMembers: new Set(["@anna:srv"]) });
    e2e.healRoom = vi.fn(async () => {
      throw new Error("kein KeyPackage");
    });
    const sendWire = vi.fn(async () => fakeSentEvent());
    const memberEvents: MemberEvent[] = [{ seq: 2, username: "bob", change: "added" }];

    await sendEncrypted({ e2e, roomId: "!room:srv", type: "chat.message.v1", plaintext: { body: "x" }, txn: "t6", sendWire, catchUp: vi.fn(), memberEvents });

    expect(e2e.healRoom).toHaveBeenCalledTimes(1);
    expect(sendWire).toHaveBeenCalledTimes(1);
  });

  it("409 membership_pending vom Server: heilt und sendet GENAU EIN weiteres Mal mit derselben txn", async () => {
    const { e2e } = fakeE2E(); // Gruppe hat KEIN entferntes Konto -> die Vor-Prüfung lässt direkt durch
    let attempt = 0;
    const sendWire = vi.fn(async (_c: { ciphertext: string; target?: string }, _txn: string) => {
      attempt++;
      if (attempt === 1) {
        const err = new Error("membership_pending") as Error & { code: string };
        err.code = "membership_pending";
        throw err;
      }
      return fakeSentEvent();
    });

    await sendEncrypted({
      e2e,
      roomId: "!room:srv",
      peerUserId: "@b:srv",
      type: "chat.message.v1",
      plaintext: { body: "hallo" },
      txn: "gleiche-txn-2",
      sendWire,
      catchUp: vi.fn(),
      memberEvents: [],
    });

    expect(e2e.healRoom).toHaveBeenCalledTimes(1);
    expect(sendWire).toHaveBeenCalledTimes(2);
    expect(sendWire.mock.calls[0]![1]).toBe("gleiche-txn-2");
    expect(sendWire.mock.calls[1]![1]).toBe("gleiche-txn-2");
  });

  it("ein ZWEITER 409 membership_pending nach dem Heilen ist endgültig (kein drittes Senden)", async () => {
    const { e2e } = fakeE2E();
    const sendWire = vi.fn(async () => {
      const err = new Error("membership_pending") as Error & { code: string };
      err.code = "membership_pending";
      throw err;
    });

    await expect(
      sendEncrypted({
        e2e,
        roomId: "!room:srv",
        peerUserId: "@b:srv",
        type: "chat.message.v1",
        plaintext: { body: "hallo" },
        txn: "t5",
        sendWire,
        catchUp: vi.fn(),
        memberEvents: [],
      }),
    ).rejects.toThrow(MembershipPendingError);

    expect(sendWire).toHaveBeenCalledTimes(2); // genau zwei Versuche, kein dritter
  });
});

describe("Verlaufssicherung (M2 S5, Vertrag 3.1/6)", () => {
  const rec = (id: string, body: string) => ({ type: "openspeakeasy.backup_record.v1" as const, event_id: id, room_id: "!room", sender: "@a:srv", body, edited: false, thread_root: "", ts: 1 });

  it("eine lokal nicht entschlüsselbare Nachricht wird aus der Sicherung gefüllt; dabei werden alle Seiten gelesen", async () => {
    const { e2e } = fakeE2E({ decrypt: async () => ({ ok: false, reason: "crypto_error" }) });
    e2e.hasBackupKey = vi.fn(async () => true);
    const old = ev({ seq: 3, type: "chat.message.v1", enc: "mls", content: { ciphertext: "YWx0" } });
    // Seite 1 (jüngste) enthält die gesuchte Nachricht NICHT, erst Seite 2 über nextBeforeSeq.
    e2e.readBackup = vi.fn(async (_room: string, opts?: { beforeSeq?: number; limit?: number }): Promise<OpenedBackupPage> =>
      opts?.beforeSeq === undefined
        ? { records: [rec("$neuer", "neu")], errors: [], hasMore: true, nextBeforeSeq: 10 }
        : { records: [rec(old.event_id, "vorher 111")], errors: [], hasMore: false, nextBeforeSeq: 3 },
    );
    const out = await createInbox(e2e, "!room").push([old]);
    expect(out[0]!.content).toMatchObject({ body: "vorher 111", _from_backup: true });
    expect(e2e.readBackup).toHaveBeenCalledTimes(2);
  });

  it("ohne Datensatz in der Sicherung bleibt der Platzhalter", async () => {
    const { e2e } = fakeE2E({ decrypt: async () => ({ ok: false, reason: "crypto_error" }) });
    e2e.hasBackupKey = vi.fn(async () => true);
    const out = await createInbox(e2e, "!room").push([ev({ seq: 4, type: "chat.message.v1", enc: "mls", content: { ciphertext: "eA" } })]);
    expect(out[0]!.content).toEqual({ _e2e_failed: true });
  });

  it("eine empfangene, entschlüsselte Nachricht wird gesichert (event_id, Text)", async () => {
    const { e2e } = fakeE2E();
    const m = ev({ seq: 6, type: "chat.message.v1", enc: "mls", content: { ciphertext: "Y3Q" } });
    await createInbox(e2e, "!room").push([m]);
    await new Promise((r) => setTimeout(r, 0));
    expect(e2e.backupRecord).toHaveBeenCalledWith("!room", m.event_id, expect.objectContaining({ event_id: m.event_id, body: "ok", edited: false }));
  });

  it("die eigene gesendete Nachricht wird mit der vom Server vergebenen event_id gesichert", async () => {
    const { e2e } = fakeE2E();
    const sent = fakeSentEvent();
    await sendEncrypted({ e2e, roomId: "!room", peerUserId: "@b:srv", type: "chat.message.v1", plaintext: { body: "hallo" }, txn: "t9", sendWire: vi.fn(async () => sent), catchUp: vi.fn(async () => undefined) });
    await new Promise((r) => setTimeout(r, 0));
    expect(e2e.backupRecord).toHaveBeenCalledWith("!room", sent.event_id, expect.objectContaining({ body: "hallo" }));
  });
});
