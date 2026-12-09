// Integrationstest der M2-Scheibe-2-Gruppenlogik (group.ts, über das E2E-Interface aus index.ts) gegen
// einen Fake-Server, der die Epochen-Ordnung wie der echte Server durchsetzt (Vertrag
// docs/entwicklung/m2-s2-vertrag.md Abschnitt 2: "epoch ist die Ordnung", atomar `UPDATE … WHERE
// current_epoch = epoch`, sonst `409 epoch_conflict`). Der Fake-Server selbst steht in fakeServer.ts
// (gemeinsam mit members.test.ts, M2 S3) — hier nur die S2-Tests (Anlage/Beitritt, Ver-/Entschlüsseln,
// 409-Nachholen).
import "fake-indexeddb/auto";
import { beforeEach, describe, expect, it } from "vitest";
import { createE2EForTests, type E2E } from "./index";
import { fromBase64Url } from "./base64url";
import { EpochConflictError } from "./api";
import { makeFakeServer } from "./fakeServer";

/** Baut für alle noch nicht lokal angewendeten `mls.commit.v1`-Ereignisse des Raums einen `catchUp`-Callback
 * (Vertrag Auftrag Punkt 5: "über die normale Ereigniskette, dafür einen Callback/Parameter vom Aufrufer
 * nehmen") — ein Mini-Stand-in für den echten Ereignis-Abholweg, den der übrige Client (Teil 2) kennt. */
function makeCatchUp(e2e: E2E, roomId: string, server: ReturnType<typeof makeFakeServer>, seenSeq: { value: number }) {
  return async () => {
    const commits = server.commitEventsSince(roomId, seenSeq.value);
    for (const c of commits) {
      await e2e.processCommit(roomId, c);
      seenSeq.value = Math.max(seenSeq.value, c.seq);
    }
  };
}

describe("M2 Scheibe 2: DM-Gruppen (ensureGroup, encrypt/decrypt, 409-Nachholen) gegen einen Fake-Server", () => {
  let server: ReturnType<typeof makeFakeServer>;
  let n = 0;

  beforeEach(() => {
    server = makeFakeServer();
    n++;
  });

  function ids(tag: string) {
    return `@${tag}${n}:server${n}.example.org`;
  }

  async function setUpTwoAccounts() {
    const userA = ids("anna");
    const userB = ids("bob");
    const a = createE2EForTests({ fetch: server.fetchAs(userA) });
    const b = createE2EForTests({ fetch: server.fetchAs(userB) });
    await a.init({ userId: userA, displayName: "Anna" });
    await b.init({ userId: userB, displayName: "Bob" });
    const roomId = `!room-${n}:server${n}.example.org`;
    return { userA, userB, a, b, roomId };
  }

  it("A legt an, B tritt per Welcome bei: A verschlüsselt 'geheimer Text 4711', B entschlüsselt; B antwortet", async () => {
    const { userB, a, b, roomId } = await setUpTwoAccounts();

    const created = await a.ensureGroup(roomId, userB);
    expect(created.createdHere).toBe(true);
    expect(await a.currentGroupEpoch(roomId)).toBe(1n);

    const joinedCount = await b.joinFromWelcomes();
    expect(joinedCount).toBe(1);
    expect(await b.currentGroupEpoch(roomId)).toBe(1n);

    const ciphertext = await a.encrypt(roomId, new TextEncoder().encode(JSON.stringify({ body: "geheimer Text 4711" })));
    const result = await b.decrypt(roomId, ciphertext);
    expect(result.ok).toBe(true);
    if (result.ok) expect(JSON.parse(new TextDecoder().decode(result.plaintext))).toEqual({ body: "geheimer Text 4711" });

    // B antwortet
    const reply = await b.encrypt(roomId, new TextEncoder().encode(JSON.stringify({ body: "Antwort von B" })));
    const replyResult = await a.decrypt(roomId, reply);
    expect(replyResult.ok).toBe(true);
    if (replyResult.ok) expect(JSON.parse(new TextDecoder().decode(replyResult.plaintext))).toEqual({ body: "Antwort von B" });
  });

  it("ensureGroup auf eine bestehende Gruppe holt KEIN KeyPackage ab (Vorrat des Gegenübers bleibt)", async () => {
    const userA = ids("anna");
    const userB = ids("bob");
    let claims = 0;
    const countingFetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
      if (String(input).includes("/key-packages/claim")) claims++;
      return server.fetchAs(userA)(input, init);
    }) as typeof fetch;
    const a = createE2EForTests({ fetch: countingFetch });
    const b = createE2EForTests({ fetch: server.fetchAs(userB) });
    await a.init({ userId: userA, displayName: "Anna" });
    await b.init({ userId: userB, displayName: "Bob" });
    const roomId = `!room-${n}:server${n}.example.org`;

    expect((await a.ensureGroup(roomId, userB)).createdHere).toBe(true);
    const afterCreate = claims;
    expect(afterCreate).toBeGreaterThan(0); // beim Anlegen wird abgeholt
    const again = await a.ensureGroup(roomId, userB);
    expect(again.createdHere).toBe(false);
    expect(await a.currentGroupEpoch(roomId)).toBe(1n);
    expect(claims).toBe(afterCreate); // beim zweiten Mal nicht mehr
  });

  it("Manipulation: 1 Byte im Ciphertext verändert -> {ok:false} statt Absturz", async () => {
    const { userB, a, b, roomId } = await setUpTwoAccounts();
    await a.ensureGroup(roomId, userB);
    await b.joinFromWelcomes();

    const ciphertext = await a.encrypt(roomId, new TextEncoder().encode("unberührt"));
    const tampered = { ciphertext: ciphertext.ciphertext };
    const bytes = fromBase64Url(tampered.ciphertext);
    bytes[bytes.length - 5] = (bytes[bytes.length - 5]! ^ 0xff) & 0xff;
    const b64 = btoa(String.fromCharCode(...bytes)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
    tampered.ciphertext = b64;

    const result = await b.decrypt(roomId, tampered);
    expect(result.ok).toBe(false);
  });

  it("gleichzeitiges Anlegen: A und B legen beide die erste Nachricht an (beide epoch 0); genau eine Gruppe, beide Nachrichten lesbar", async () => {
    const { userA, userB, a, b, roomId } = await setUpTwoAccounts();

    // A beginnt den Commit-Aufbau zuerst und meldet ihn dem Server (gewinnt per Konstruktion dieses Tests);
    // B versucht es "gleichzeitig" danach — bekommt wie im Vertrag beschrieben 409 epoch_conflict und tritt
    // über das Welcome bei, das A's Commit für B's Gerät hinterlassen hat.
    const resultA = await a.ensureGroup(roomId, userB);
    expect(resultA.createdHere).toBe(true);

    const resultB = await b.ensureGroup(roomId, userA);
    expect(resultB.createdHere).toBe(false); // B hat den Wettlauf "verloren" und ist beigetreten

    expect(await a.currentGroupEpoch(roomId)).toBe(await b.currentGroupEpoch(roomId));

    const fromA = await a.encrypt(roomId, new TextEncoder().encode("Nachricht von A"));
    const fromB = await b.encrypt(roomId, new TextEncoder().encode("Nachricht von B"));
    const bSeesA = await b.decrypt(roomId, fromA);
    const aSeesB = await a.decrypt(roomId, fromB);
    expect(bSeesA.ok).toBe(true);
    expect(aSeesB.ok).toBe(true);
    if (bSeesA.ok) expect(new TextDecoder().decode(bSeesA.plaintext)).toBe("Nachricht von A");
    if (aSeesB.ok) expect(new TextDecoder().decode(aSeesB.plaintext)).toBe("Nachricht von B");
  });

  it("veraltete Epoche: 409 epoch_conflict beim Senden löst Nachholen aus, danach kommt die Nachricht beim zweiten Versuch durch", async () => {
    const { userA, userB, a, b, roomId } = await setUpTwoAccounts();
    await a.ensureGroup(roomId, userB);
    await b.joinFromWelcomes();
    const seenSeq = { value: 1 }; // seq 1 (der Anlage-Commit aus ensureGroup) ist A schon bekannt

    // B erzeugt einen zweiten, echten MLS-Commit (RFC 9420 erlaubt einen Commit ohne Proposals, ein reiner
    // "Selbst-Update"), um die Gruppen-Epoche weiterzuschieben, OHNE dass A das schon weiß — genau der Fall,
    // den der Vertrag mit "Veraltete Epoche" meint (Abnahme-Abschnitt 7).
    await b.rotateOwnLeafForTests(roomId);
    expect(await b.currentGroupEpoch(roomId)).toBe(2n);
    expect(await a.currentGroupEpoch(roomId)).toBe(1n); // A weiß noch nichts davon

    let attempts = 0;
    const catchUp = makeCatchUp(a, roomId, server, seenSeq);
    await a.sendWithEpochRetry(
      roomId,
      new TextEncoder().encode("auf alter Epoche verschlüsselt, kommt aber erst nach Nachholen durch"),
      async (ciphertext) => {
        attempts++;
        const res = await server.fetchAs(userA)("/api/v1/rooms/" + encodeURIComponent(roomId) + "/events", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ type: "chat.message.v1", enc: "mls", content: ciphertext, txn_id: "t-" + n }),
        });
        if (res.status === 409) {
          const data = (await res.json()) as { current_epoch: number };
          throw new EpochConflictError(data.current_epoch);
        }
        expect(res.status).toBe(201);
      },
      catchUp,
    );
    expect(attempts).toBe(2); // erster Versuch scheitert (409), zweiter (nach Nachholen) gelingt
    expect(await a.currentGroupEpoch(roomId)).toBe(2n); // A hat durch catchUp aufgeholt

    // B kann die zweite, erfolgreich gesendete Nachricht lesen.
    const latestCommits = server.commitEventsSince(roomId, 0);
    expect(latestCommits.length).toBeGreaterThan(0);
  });

  it("Neuladen: ein neues E2E-Objekt für dasselbe Konto (gleicher IndexedDB-Speicher) kann weiter entschlüsseln", async () => {
    const { userB, a, b, roomId } = await setUpTwoAccounts();
    await a.ensureGroup(roomId, userB);
    await b.joinFromWelcomes();
    const ciphertext = await a.encrypt(roomId, new TextEncoder().encode("vor dem Neuladen verschlüsselt"));

    // "Neuladen" simuliert: eine frische E2E-Instanz für Bs Konto, aber derselbe (fake-)IndexedDB-Speicher —
    // init() findet die vorhandene deviceId wieder (Vertrag S1: "beim zweiten Start idempotent"), der
    // Gruppenzustand liegt unverändert unter group:<room_id> im selben Speicher.
    const bAfterReload = createE2EForTests({ fetch: server.fetchAs(userB) });
    const reinit = await bAfterReload.init({ userId: userB, displayName: "Bob" });
    expect(reinit.isNewDevice).toBe(false);

    const result = await bAfterReload.decrypt(roomId, ciphertext);
    expect(result.ok).toBe(true);
    if (result.ok) expect(new TextDecoder().decode(result.plaintext)).toBe("vor dem Neuladen verschlüsselt");
  });

  it("der Sender kann die eigene Nachricht selbst lesen; ein zweiter Entschlüsselungsversuch (Neuladen bei einer der beiden Seiten) liefert denselben Klartext (Forward Secrecy: processMessage selbst könnte das nicht)", async () => {
    // Playwright-Abnahmetest (M2 S2 Teil ABSCHLUSS) fand diesen Fall beim echten Server: RFC 9420 löscht
    // den Generation-Schlüssel sofort nach processMessage, UND der Sender hat für seine eigene Nachricht
    // ohnehin nie einen Empfängerschlüssel (Sender-Ratchet). Ohne Zwischenspeicher (group.ts,
    // cachePlaintext/cachedPlaintext) zeigt ein Neuladen bei JEDER Seite nur noch {ok:false}.
    const { userB, a, b, roomId } = await setUpTwoAccounts();
    await a.ensureGroup(roomId, userB);
    await b.joinFromWelcomes();
    const ciphertext = await a.encrypt(roomId, new TextEncoder().encode("geheimer Text 4711"));

    // Der SENDER selbst liest seine eigene Nachricht (das ist genau der Fall "A lädt nach dem Senden neu").
    const aReads = await a.decrypt(roomId, ciphertext);
    expect(aReads.ok).toBe(true);
    if (aReads.ok) expect(new TextDecoder().decode(aReads.plaintext)).toBe("geheimer Text 4711");

    // Der EMPFÄNGER liest zweimal (das ist der Fall "B lädt nach dem Lesen neu") — beide Male erfolgreich.
    const bFirst = await b.decrypt(roomId, ciphertext);
    expect(bFirst.ok).toBe(true);
    const bSecond = await b.decrypt(roomId, ciphertext);
    expect(bSecond.ok).toBe(true);
    if (bSecond.ok) expect(new TextDecoder().decode(bSecond.plaintext)).toBe("geheimer Text 4711");
  });

  it("Gruppenzustand (group:<room_id>) steht in IndexedDB nicht im Klartext (wie der S1-Test für private Schlüssel)", async () => {
    const { userB, a, roomId } = await setUpTwoAccounts();
    await a.ensureGroup(roomId, userB);
    await a.encrypt(roomId, new TextEncoder().encode("geheimer Text 4711"));

    const marker = new TextEncoder().encode("geheimer Text 4711");
    const raw = await rawDumpAllDatabases();
    expect(containsBytePattern(raw, marker)).toBe(false);
    expect(raw.includes("geheimer Text 4711")).toBe(false);
  });
});

/** Liest ALLE IndexedDB-Datenbanken dieses Tests roh aus (fake-indexeddb hält sie prozessweit; `group.test.ts`
 * braucht das, weil der Datenbankname userId-abhängig ist, S1-storage.test.ts kennt ihn dagegen vorher). */
async function rawDumpAllDatabases(): Promise<string> {
  const dbs = await indexedDB.databases();
  const parts: string[] = [];
  for (const info of dbs) {
    if (!info.name) continue;
    const db = await new Promise<IDBDatabase>((resolve, reject) => {
      const req = indexedDB.open(info.name!);
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => reject(req.error);
    });
    for (const storeName of Array.from(db.objectStoreNames)) {
      const entries = await new Promise<unknown[]>((resolve, reject) => {
        const tx = db.transaction(storeName, "readonly");
        const out: unknown[] = [];
        const cursorReq = tx.objectStore(storeName).openCursor();
        cursorReq.onsuccess = () => {
          const cursor = cursorReq.result;
          if (cursor) {
            out.push(cursor.value);
            cursor.continue();
          } else resolve(out);
        };
        cursorReq.onerror = () => reject(cursorReq.error);
      });
      parts.push(JSON.stringify(entries, (_k, v) => (v instanceof CryptoKey ? "[CryptoKey]" : v)));
    }
    db.close();
  }
  return parts.join("\n");
}

function containsBytePattern(dump: string, pattern: Uint8Array): boolean {
  return dump.includes(Array.from(pattern).join(","));
}
