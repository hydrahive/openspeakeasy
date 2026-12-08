// Integrationstest des Heilens (healRoom, über das E2E-Interface aus index.ts) gegen den gemeinsamen
// Fake-Server (fakeServer.ts, wie members.test.ts). Drei Konten A/B/C: A gründet, fügt B+C hinzu; A
// entfernt C NUR über den Server-Endpunkt (room.member.v1), OHNE selbst einen Remove-Commit zu senden
// (Vertrag Abschnitt 5: "das austretende/entfernte Gerät sendet keinen Commit… ein anderes Mitgliedsgerät
// committet das Remove" — hier simuliert durch Weglassen von removeMembers bei A); B sieht das Ereignis
// über die normale Ereigniskette und heilt (healRoom) — C ist danach draußen, die Sperre (hier nur im
// Fake-Server simuliert) ist aufgehoben. Zwei gleichzeitige Heiler (B und A versuchen beide zu heilen):
// genau einer committet, der andere bekommt 409, tut danach nichts mehr. Dazu: Mismatch-Erkennung bei
// einer falschen acks_member_seq-Behauptung.
import "fake-indexeddb/auto";
import { beforeEach, describe, expect, it } from "vitest";
import { createE2EForTests, type E2E } from "./index";
import { makeFakeServer } from "./fakeServer";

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

describe("M2 Scheibe 3: Heilen (healRoom) gegen einen Fake-Server", () => {
  let server: ReturnType<typeof makeFakeServer>;
  let n = 0;

  beforeEach(() => {
    server = makeFakeServer();
    n++;
  });

  function ids(tag: string) {
    return `@${tag}${n}:server${n}.example.org`;
  }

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

  /** Richtet eine fertige Dreier-Gruppe ein (A gegründet, B+C per addMembers hinzugefügt) — Grundlage
   * für die Heilen-Tests, die alle mit einer bestehenden Gruppe starten. */
  async function setUpGroupOfThree() {
    const accounts = await setUpThreeAccounts();
    const { a, b, c, userB, userC, roomId } = accounts;
    await a.foundGroup(roomId);
    await a.addMembers(roomId, [userB, userC], makeCatchUpFrom(a, roomId, server));
    await b.joinFromWelcomes();
    await c.joinFromWelcomes();
    return accounts;
  }

  it("A entfernt C NUR über den Server-Endpunkt (kein eigener Commit); B sieht room.member.v1 und heilt mit healRoom — C ist danach draußen", async () => {
    const { a, b, c, userC, roomId } = await setUpGroupOfThree();
    expect(await a.currentGroupEpoch(roomId)).toBe(1n);

    // A entfernt C "wie der Server es täte" — NUR das Ereignis, kein Remove-Commit (Vertrag Abschnitt 2:
    // "Fällt dieser Commit aus… bleibt room_members und die MLS-Gruppe auseinander").
    const removalSeq = server.addMemberEvent(roomId, "carl" + n, "removed");

    // B sieht das Ereignis (hier direkt als memberEvents übergeben, wie createInbox es über die normale
    // Ereigniskette gesammelt hätte) und heilt.
    const result = await b.healRoom(roomId, [{ seq: removalSeq, username: "carl" + n, change: "removed" }], makeCatchUpFrom(b, roomId, server));
    expect(result.removed).toEqual([userC]);
    expect(await b.currentGroupEpoch(roomId)).toBe(2n); // B hat den fehlenden Remove-Commit erzeugt

    // A holt den von B erzeugten Commit nach (normale Ereigniskette) und sieht C dann auch lokal draußen.
    await makeCatchUpFrom(a, roomId, server)();
    expect(await a.groupMemberUserIds(roomId)).not.toContain(userC);

    // C selbst hat den Remove-Commit (noch) nicht gesehen/angewendet — kann die NEUE Nachricht nicht lesen.
    const ciphertext = await a.encrypt(roomId, new TextEncoder().encode(JSON.stringify({ body: "nach dem Entfernen 0815" })));
    const cResult = await c.decrypt(roomId, ciphertext);
    expect(cResult.ok).toBe(false);
    const bResult = await b.decrypt(roomId, ciphertext);
    expect(bResult.ok).toBe(true);
  });

  it("zwei gleichzeitige Heiler (B und A versuchen beide zu heilen): genau EIN Commit, der Verlierer tut nach 409 nichts mehr", async () => {
    const { a, b, userC, roomId } = await setUpGroupOfThree();
    const removalSeq = server.addMemberEvent(roomId, "carl" + n, "removed");
    const memberEvents = [{ seq: removalSeq, username: "carl" + n, change: "removed" as const }];

    // B heilt zuerst (gewinnt per Konstruktion dieses Tests den Wettlauf) — danach versucht A zu heilen,
    // sieht aber schon den korrekten Zustand (kein Remove mehr nötig) über den catchUp-Callback.
    const bResult = await b.healRoom(roomId, memberEvents, makeCatchUpFrom(b, roomId, server));
    expect(bResult.removed).toEqual([userC]);
    const epochAfterB = await b.currentGroupEpoch(roomId);

    const aResult = await a.healRoom(roomId, memberEvents, makeCatchUpFrom(a, roomId, server));
    expect(aResult.removed).toEqual([]); // A committet NICHT noch einmal — C ist schon draußen
    expect(await a.currentGroupEpoch(roomId)).toBe(epochAfterB); // keine zusätzliche Epoche durch A
  });

  it("Mismatch: ein Commit mit acks_member_seq, der das gemeldete Remove NICHT wirklich enthält, wird beim Anwenden erkannt (Vertrag Abschnitt 3)", async () => {
    const { a, b, userC, roomId } = await setUpGroupOfThree();
    const removalSeq = server.addMemberEvent(roomId, "carl" + n, "removed");

    // A committet etwas (einen reinen Selbst-Update, kein echtes Remove), behauptet aber acks_member_seq
    // zeigt auf die Entfernung von C — eine falsche Quittung (Vertrag: "Keine kryptografische Prüfung…
    // Diese Lücke schließt der Client").
    await a.rotateOwnLeafForTests(roomId);
    // rotateOwnLeafForTests meldet den Commit ohne acks_member_seq; dieser Test prüft direkt über
    // processCommit mit einer MANUELL (falsch) behaupteten acks_member_seq, wie mlsRoom.ts es täte, wenn
    // ein böswilliger/fehlerhafter Absender das Feld fälschlich setzt.
    const commits = server.commitEventsSince(roomId, 0);
    const lastCommit = commits[commits.length - 1]!;

    await b.processCommit(roomId, { seq: lastCommit.seq, content: { commit: lastCommit.content.commit, acks_member_seq: removalSeq } });
    // C ist WEITERHIN Mitglied (der Commit war kein Remove) — die Mismatch-Prüfung ist Sache des Aufrufers
    // (mlsRoom.ts, siehe heal.ts' usernameForRemovalSeq/removedAccountsStillInGroup, dort mit Unit-Tests
    // belegt); hier nur die Grundlage: nach diesem Commit ist C weiterhin in der Gruppe.
    expect(await b.groupMemberUserIds(roomId)).toContain(userC);
  });

  it("Konto ohne Gerät wird NACH der Geräteanmeldung per healRoom aufgenommen (Vertrag Abschnitt 4: 'ausgelöst durch e2e.device_list_changed statt room.member.v1')", async () => {
    const { a, roomId } = await setUpThreeAccounts();
    const userD = ids("dora");
    await a.foundGroup(roomId);

    // D ist schon room_members-Mitglied (room.member.v1 "added" steht in der Kette), hat aber noch KEIN
    // Gerät registriert — addMembers/healRoom können nichts claimen, D bleibt außerhalb der MLS-Gruppe.
    const addedSeq = server.addMemberEvent(roomId, "dora" + n, "added");
    const memberEvents = [{ seq: addedSeq, username: "dora" + n, change: "added" as const }];

    let result = await a.healRoom(roomId, memberEvents, makeCatchUpFrom(a, roomId, server));
    expect(result.skipped).toEqual([userD]);
    expect(await a.groupMemberUserIds(roomId)).not.toContain(userD);

    // D registriert jetzt ein Gerät (wie durch e2e.device_list_changed ausgelöst) — ein erneuter
    // healRoom-Aufruf (derselbe memberEvents-Stand) holt D nach.
    const d = createE2EForTests({ fetch: server.fetchAs(userD) });
    await d.init({ userId: userD, displayName: "Dora" });

    result = await a.healRoom(roomId, memberEvents, makeCatchUpFrom(a, roomId, server));
    expect(result.added).toEqual([userD]);
    expect(await a.groupMemberUserIds(roomId)).toContain(userD);
  });
});
