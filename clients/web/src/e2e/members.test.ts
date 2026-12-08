// Integrationstest der M2-Scheibe-3-Mitgliederlogik (members.ts, über das E2E-Interface aus index.ts)
// gegen den gemeinsamen Fake-Server (fakeServer.ts, wie group.test.ts für M2 S2). Drei Konten A/B/C:
// A gründet einen Raum lokal (`foundGroup`), fügt B und C per EINEM Commit hinzu (`addMembers`), alle drei
// lesen eine Nachricht von A; A entfernt C mit `acks_member_seq` (`removeMembers`) — C kann eine danach
// gesendete Nachricht NICHT mehr entschlüsseln, B weiterhin. Außerdem: ein Konto ohne Gerät wird beim
// Hinzufügen übersprungen (Vertrag Abschnitt 4, "skipped"), kein Fehler.
//
// Heilen, die Mismatch-Prüfung beim Anwenden eines Commits mit `acks_member_seq` und die Sendesperre im
// Client (mlsRoom.ts) sind Teil B dieses Auftrags und NICHT hier.
import "fake-indexeddb/auto";
import { beforeEach, describe, expect, it } from "vitest";
import { createE2EForTests, type E2E } from "./index";
import { makeFakeServer } from "./fakeServer";

/** Wie group.test.ts' `makeCatchUp`, aber ohne Kenntnis eines vorab bekannten `seenSeq`-Startwerts: für
 * Mitgliederwechsel-Tests reicht es, bei jedem Aufruf ALLE noch nicht angewendeten Commits ab der lokal
 * bekannten Epoche nachzuholen (einfacher als group.test.ts' Variante, weil hier mehrere Clients
 * gleichzeitig heilen/committen und ein gemeinsamer `seenSeq`-Zähler pro Test unhandlich wäre). */
function makeCatchUpFrom(e2e: E2E, roomId: string, server: ReturnType<typeof makeFakeServer>) {
  return async () => {
    const commits = server.commitEventsSince(roomId, 0);
    for (const c of commits) {
      try {
        await e2e.processCommit(roomId, c);
      } catch {
        // schon angewendet (eigener oder bekannter Commit) — group.ts überspringt das selbst größtenteils,
        // ein paar Randfälle (z. B. doppeltes Anwenden nach einem Wettlauf) werfen hier, das ist für
        // "alle vorhandenen Commits einmal versuchen" harmlos.
      }
    }
  };
}

describe("M2 Scheibe 3: Mitgliederwechsel (foundGroup, addMembers, removeMembers) gegen einen Fake-Server", () => {
  let server: ReturnType<typeof makeFakeServer>;
  let n = 0;

  beforeEach(() => {
    server = makeFakeServer();
    n++;
  });

  function ids(tag: string) {
    return `@${tag}${n}:server${n}.example.org`;
  }

  /** Richtet A, B, C mit je einem Gerät ein (`init`), noch ohne Gruppe. `withoutDevice` steuert, ob für
   * eine zusätzliche Kennung D (Vertrag Abschnitt 4: "Mitglied ohne Gerät") KEIN `init()` aufgerufen wird
   * — dann hat D lokal gar keinen Account im Fake-Server, `claimKeyPackages` liefert für D leer zurück. */
  async function setUpThreeAccounts() {
    const userA = ids("anna");
    const userB = ids("bob");
    const userC = ids("carl");
    const a = createE2EForTests({ fetch: server.fetchAs(userA) });
    const b = createE2EForTests({ fetch: server.fetchAs(userB) });
    const c = createE2EForTests({ fetch: server.fetchAs(userC) });
    await a.init({ userId: userA, displayName: "Anna" });
    await b.init({ userId: userB, displayName: "Bob" });
    await c.init({ userId: userC, displayName: "Carl" });
    const roomId = `!room-${n}:server${n}.example.org`;
    return { userA, userB, userC, a, b, c, roomId };
  }

  it("A gründet lokal, fügt B und C per EINEM Commit hinzu; alle drei lesen 'geheimer Text 4711' von A", async () => {
    const { userA, userB, userC, a, b, c, roomId } = await setUpThreeAccounts();

    await a.foundGroup(roomId);
    expect(await a.currentGroupEpoch(roomId)).toBe(0n); // nur lokal, Vertrag Abschnitt 4: "ohne Commit an den Server"

    const result = await a.addMembers(roomId, [userB, userC], makeCatchUpFrom(a, roomId, server));
    expect(result).toEqual({ added: [userB, userC], skipped: [] });
    expect(await a.currentGroupEpoch(roomId)).toBe(1n); // genau EIN Commit für beide Adds

    expect(await b.joinFromWelcomes()).toBe(1);
    expect(await c.joinFromWelcomes()).toBe(1);

    const ciphertext = await a.encrypt(roomId, new TextEncoder().encode(JSON.stringify({ body: "geheimer Text 4711" })));
    const bResult = await b.decrypt(roomId, ciphertext);
    const cResult = await c.decrypt(roomId, ciphertext);
    expect(bResult.ok).toBe(true);
    expect(cResult.ok).toBe(true);
    if (bResult.ok) expect(JSON.parse(new TextDecoder().decode(bResult.plaintext))).toEqual({ body: "geheimer Text 4711" });
    if (cResult.ok) expect(JSON.parse(new TextDecoder().decode(cResult.plaintext))).toEqual({ body: "geheimer Text 4711" });

    // groupMemberUserIds liest ALLE Leafs, auch das eigene (Vertrag Abschnitt 2 Grundlage): A, B und C.
    const members = (await a.groupMemberUserIds(roomId)).sort();
    expect(members).toEqual([userA, userB, userC].sort());
  });

  it("A entfernt C mit acks_member_seq: C kann eine danach gesendete Nachricht NICHT entschlüsseln, B weiterhin", async () => {
    const { userB, userC, a, b, c, roomId } = await setUpThreeAccounts();
    await a.foundGroup(roomId);
    await a.addMembers(roomId, [userB, userC], makeCatchUpFrom(a, roomId, server));
    await b.joinFromWelcomes();
    await c.joinFromWelcomes();

    // Server-seitiges room.member.v1 (Vertrag Abschnitt 2: "schreibt dabei zusätzlich ein Klartext-
    // Ereignis"); der Fake schreibt es direkt (kein Rechte-Pfad nötig für diesen Test), wie es der echte
    // Server bei DELETE …/members/{username} in derselben Transaktion täte.
    const removalSeq = server.addMemberEvent(roomId, "carl" + n, "removed");

    const removeResult = await a.removeMembers(roomId, [userC], removalSeq, makeCatchUpFrom(a, roomId, server));
    expect(removeResult).toEqual({ removed: [userC] });
    expect(await a.groupMemberUserIds(roomId)).not.toContain(userC);

    // B muss den Remove-Commit noch anwenden (normale Ereigniskette, hier über denselben catchUp-Helfer).
    await makeCatchUpFrom(b, roomId, server)();

    const ciphertext = await a.encrypt(roomId, new TextEncoder().encode(JSON.stringify({ body: "nach dem Entfernen 0815" })));
    const bResult = await b.decrypt(roomId, ciphertext);
    expect(bResult.ok).toBe(true);

    // C hat den Remove-Commit NIE gesehen/angewendet (entfernte Mitglieder bekommen laut Server keine
    // weiteren Ereignisse mehr zugestellt — hier simuliert dadurch, dass C schlicht nicht catchUp macht)
    // und kann wegen der neuen Epoche (ab dem Remove-Commit) ohnehin nicht mehr entschlüsseln.
    const cResult = await c.decrypt(roomId, ciphertext);
    expect(cResult.ok).toBe(false);
  });

  it("ein Konto ohne Gerät wird beim Hinzufügen übersprungen (kein Fehler, skipped statt added)", async () => {
    const { userB, a, b, roomId } = await setUpThreeAccounts();
    const userD = ids("dora"); // NIE init() aufgerufen: kein Konto, keine Geräteliste im Fake-Server
    await a.foundGroup(roomId);

    const result = await a.addMembers(roomId, [userB, userD], makeCatchUpFrom(a, roomId, server));
    expect(result).toEqual({ added: [userB], skipped: [userD] });

    expect(await b.joinFromWelcomes()).toBe(1);
    const members = (await a.groupMemberUserIds(roomId)).sort();
    expect(members.includes(userD)).toBe(false);
  });

  it("ein Konto, das zwischen zwei addMembers-Aufrufen schon hinzugefügt wurde, wird im zweiten Aufruf übersprungen statt doppelt committet (Grundlage des Heilen-Verhaltens aus Teil B: 'danach erneut prüfen, ob die Änderung jetzt schon drin ist')", async () => {
    const { userB, userC, a, b, roomId } = await setUpThreeAccounts();
    await a.foundGroup(roomId);

    await a.addMembers(roomId, [userB], makeCatchUpFrom(a, roomId, server));
    expect(await a.currentGroupEpoch(roomId)).toBe(1n);

    // Ein zweiter Aufruf mit [B, C]: B steht schon in der Gruppe (vorheriger Commit) — addMembers committet
    // NICHT noch einmal für B, nur für C (derselbe Soll-Ist-Vergleich, den removeMembers/addMembers auch
    // nach einem 409 epoch_conflict machen, Vertrag Abschnitt 2).
    const result = await a.addMembers(roomId, [userB, userC], makeCatchUpFrom(a, roomId, server));
    expect(result.added).toEqual([userC]);
    expect(await a.currentGroupEpoch(roomId)).toBe(2n); // genau ein weiterer Commit, nur für C

    expect(await b.joinFromWelcomes()).toBe(1);
  });
});

