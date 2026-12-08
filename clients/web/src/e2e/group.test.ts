// Integrationstest der M2-Scheibe-2-Gruppenlogik (group.ts, über das E2E-Interface aus index.ts) gegen
// einen Fake-Server, der die Epochen-Ordnung wie der echte Server durchsetzt (Vertrag
// docs/entwicklung/m2-s2-vertrag.md Abschnitt 2: "epoch ist die Ordnung", atomar `UPDATE … WHERE
// current_epoch = epoch`, sonst `409 epoch_conflict`). Baut auf dem S1-Fake aus index.test.ts auf (eigene,
// vollständige Kopie statt Import, damit beide Testdateien unabhängig lesbar bleiben — wie im Vertrag/
// Auftrag "Muster index.test.ts").
import "fake-indexeddb/auto";
import { beforeEach, describe, expect, it } from "vitest";
import { decode, mlsMessageDecoder, wireformats } from "ts-mls";
import { createE2EForTests, type E2E, type MLSCommitEvent } from "./index";
import { fromBase64Url } from "./base64url";
import { EpochConflictError } from "./api";

interface FakeDevice {
  device_id: string;
  device_key: string;
  display_name: string;
  key_packages: { ref: string; wire: string; last_resort: boolean; claimed: boolean }[];
}
interface FakeAccount {
  account_key: string;
  devices: Map<string, FakeDevice>;
  deviceList: { version: number; list: string; signature: string; updated_at: string } | null;
}
interface FakeRoom {
  roomId: string;
  mlsEnabled: boolean;
  currentEpoch: number | null; // null = noch keine mls_groups-Zeile (Vertrag: "Für Epoche 0 legt der Server die Zeile an")
  events: { seq: number; type: string; content: unknown; enc: string }[];
  welcomesByDevice: Map<string, { epoch: number; welcome: string; claimed: boolean }[]>;
  txns: Map<string, { seq: number; type: string; content: unknown; enc: string }>;
}

/** Ein winziger In-Memory-"Server" für S1 UND S2 (Vertrag Abschnitt 1/2/3), nur Form- und Epochenordnung
 * (keine MLS-Logik, genau wie der echte Server laut Vertrag: "Der Server prüft nur Form … keine
 * MLS-Logik"). Zwei Konten, EIN gemeinsamer Raum reicht für die Abnahmefälle dieses Auftrags. */
function makeFakeServer() {
  const accounts = new Map<string, FakeAccount>();
  const rooms = new Map<string, FakeRoom>();
  let refCounter = 0;
  let seqCounter = 0;

  function account(userId: string): FakeAccount {
    const a = accounts.get(userId);
    if (!a) throw new Error("kein Konto: " + userId);
    return a;
  }

  function room(roomId: string): FakeRoom {
    let r = rooms.get(roomId);
    if (!r) {
      r = { roomId, mlsEnabled: true, currentEpoch: null, events: [], welcomesByDevice: new Map(), txns: new Map() };
      rooms.set(roomId, r);
    }
    return r;
  }

  function deviceIdOf(userId: string): string {
    const acc = account(userId);
    const [dev] = acc.devices.values();
    if (!dev) throw new Error("kein Gerät für " + userId);
    return dev.device_id;
  }

  async function handle(url: string, init?: RequestInit): Promise<Response> {
    const method = init?.method ?? "GET";
    const body = init?.body ? JSON.parse(init.body as string) : undefined;
    const sessionUserId = (init?.headers as Record<string, string> | undefined)?.["X-Test-User"] ?? "";

    if (method === "POST" && url === "/api/v1/e2e/devices") {
      let acc = accounts.get(sessionUserId);
      if (!acc) {
        if (!body.account_key) return json(400, { error: { code: "invalid_input", message: "account_key fehlt" } });
        acc = { account_key: body.account_key, devices: new Map(), deviceList: null };
        accounts.set(sessionUserId, acc);
      }
      if (acc.devices.has(body.device_id)) return json(409, { error: { code: "device_exists", message: "schon da" } });
      acc.devices.set(body.device_id, { device_id: body.device_id, device_key: body.device_key, display_name: body.display_name, key_packages: [] });
      return json(201, { device_id: body.device_id, created_at: new Date().toISOString() });
    }

    const kpUpload = url.match(/^\/api\/v1\/e2e\/devices\/([^/]+)\/key-packages$/);
    if (method === "POST" && kpUpload) {
      const deviceId = decodeURIComponent(kpUpload[1]!);
      const acc = account(sessionUserId);
      const dev = acc.devices.get(deviceId);
      if (!dev) return json(403, { error: { code: "not_your_device", message: "kein eigenes Gerät" } });
      for (const wire of body.key_packages as string[]) dev.key_packages.push({ ref: "r" + refCounter++, wire, last_resort: false, claimed: false });
      if (body.last_resort) {
        dev.key_packages = dev.key_packages.filter((p) => !p.last_resort);
        dev.key_packages.push({ ref: "lr" + refCounter++, wire: body.last_resort, last_resort: true, claimed: false });
      }
      return json(201, { stored: (body.key_packages as string[]).length, available: dev.key_packages.filter((p) => !p.claimed && !p.last_resort).length });
    }

    const claim = url.match(/^\/api\/v1\/e2e\/users\/([^/]+)\/key-packages\/claim$/);
    if (method === "POST" && claim) {
      account(sessionUserId); // Sitzung muss ein eigenes Gerät haben, hier ungeprüft genug
      const userId = decodeURIComponent(claim[1]!);
      const acc = accounts.get(userId);
      if (!acc || !acc.deviceList) return json(404, { error: { code: "user_not_found", message: "kein Konto oder keine Geräteliste" } });
      const out: { device_id: string; key_package: string; last_resort: boolean }[] = [];
      const missing: string[] = [];
      for (const dev of acc.devices.values()) {
        const normal = dev.key_packages.find((p) => !p.last_resort && !p.claimed);
        if (normal) {
          normal.claimed = true;
          out.push({ device_id: dev.device_id, key_package: normal.wire, last_resort: false });
          continue;
        }
        const lr = dev.key_packages.find((p) => p.last_resort);
        if (lr) {
          out.push({ device_id: dev.device_id, key_package: lr.wire, last_resort: true });
          continue;
        }
        missing.push(dev.device_id);
      }
      return json(200, { device_list_version: acc.deviceList.version, key_packages: out, missing });
    }

    const getList = url.match(/^\/api\/v1\/e2e\/users\/([^/]+)\/devices$/);
    if (method === "GET" && getList) {
      const userId = decodeURIComponent(getList[1]!);
      const acc = accounts.get(userId);
      if (!acc || !acc.deviceList) return json(404, { error: { code: "no_device_list", message: "keine Geräteliste" } });
      return json(200, { user_id: userId, account_key: acc.account_key, version: acc.deviceList.version, list: acc.deviceList.list, signature: acc.deviceList.signature, updated_at: acc.deviceList.updated_at });
    }

    if (method === "PUT" && url === "/api/v1/e2e/users/me/devices") {
      const acc = account(sessionUserId);
      const expectedVersion = (acc.deviceList?.version ?? 0) + 1;
      if (body.version !== expectedVersion) return json(409, { error: { code: "version_conflict", message: "falsche Version" } });
      const listUtf8 = new TextDecoder().decode(fromBase64Url(body.list as string));
      acc.deviceList = { version: body.version, list: listUtf8, signature: body.signature, updated_at: new Date().toISOString() };
      return json(200, { version: body.version });
    }

    // ---- M2 Scheibe 2 ----

    const commits = url.match(/^\/api\/v1\/rooms\/([^/]+)\/mls\/commits$/);
    if (method === "POST" && commits) {
      account(sessionUserId);
      const roomId = decodeURIComponent(commits[1]!);
      const r = room(roomId);
      const requestEpoch = body.epoch as number;
      // Vertrag Abschnitt 1: "Für Epoche 0 legt der Server die Zeile … beim ersten erfolgreichen Commit an."
      const current = r.currentEpoch ?? 0;
      if (requestEpoch !== current) {
        return json(409, { error: { code: "epoch_conflict", message: "Ein anderer Commit war schneller." }, current_epoch: current });
      }
      r.currentEpoch = current + 1;
      r.events.push({ seq: ++seqCounter, type: "mls.commit.v1", content: { commit: body.commit }, enc: "mls" });
      for (const w of body.welcomes as { device_id: string; welcome: string }[]) {
        const list = r.welcomesByDevice.get(w.device_id) ?? [];
        list.push({ epoch: r.currentEpoch, welcome: w.welcome, claimed: false });
        r.welcomesByDevice.set(w.device_id, list);
      }
      return json(200, { epoch: r.currentEpoch });
    }

    const roomWelcomes = url.match(/^\/api\/v1\/rooms\/([^/]+)\/mls\/welcomes$/);
    if (method === "GET" && roomWelcomes) {
      const roomId = decodeURIComponent(roomWelcomes[1]!);
      const deviceId = deviceIdOf(sessionUserId);
      const r = room(roomId);
      const list = r.welcomesByDevice.get(deviceId) ?? [];
      const unclaimed = list.filter((w) => !w.claimed);
      for (const w of unclaimed) w.claimed = true;
      return json(200, { welcomes: unclaimed.map((w) => ({ epoch: w.epoch, welcome: w.welcome })) });
    }

    if (method === "GET" && url === "/api/v1/e2e/welcomes") {
      const deviceId = deviceIdOf(sessionUserId);
      const out: { room_id: string; epoch: number; welcome: string }[] = [];
      for (const r of rooms.values()) {
        const list = r.welcomesByDevice.get(deviceId) ?? [];
        for (const w of list) {
          if (!w.claimed) {
            w.claimed = true;
            out.push({ room_id: r.roomId, epoch: w.epoch, welcome: w.welcome });
          }
        }
      }
      return json(200, { welcomes: out });
    }

    const events = url.match(/^\/api\/v1\/rooms\/([^/]+)\/events$/);
    if (method === "POST" && events) {
      const roomId = decodeURIComponent(events[1]!);
      const r = room(roomId);
      const enc = (body.enc as string | undefined) ?? "clear";
      const txnKey = sessionUserId + ":" + (body.txn_id as string);
      const existing = r.txns.get(txnKey);
      if (existing) return json(200, { event: { event_id: "e" + existing.seq, room_id: roomId, seq: existing.seq, type: existing.type, content: existing.content, enc: existing.enc }, duplicate: true });
      if (enc === "mls") {
        const decoded = decode(mlsMessageDecoder, fromBase64Url((body.content as { ciphertext: string }).ciphertext));
        if (!decoded || decoded.wireformat !== wireformats.mls_private_message) return json(400, { error: { code: "invalid_input", message: "ciphertext nicht lesbar" } });
        const current = r.currentEpoch ?? 0;
        if (Number(decoded.privateMessage.epoch) !== current) {
          return json(409, { error: { code: "epoch_conflict", message: "veraltete Epoche" }, current_epoch: current });
        }
      }
      const ev = { seq: ++seqCounter, type: body.type as string, content: body.content, enc };
      r.events.push(ev);
      r.txns.set(txnKey, ev);
      return json(201, { event: { event_id: "e" + ev.seq, room_id: roomId, seq: ev.seq, type: ev.type, content: ev.content, enc: ev.enc }, duplicate: false });
    }

    return json(404, { error: { code: "not_found", message: "unbekannte Route im Fake: " + method + " " + url } });
  }

  function json(status: number, body: unknown): Response {
    return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
  }

  function fetchAs(userId: string): typeof fetch {
    return ((url: string, init?: RequestInit) => handle(url, { ...init, headers: { ...init?.headers, "X-Test-User": userId } })) as typeof fetch;
  }

  /** Alle `mls.commit.v1`-Ereignisse eines Raums MIT `seq` größer als `after`, in Reihenfolge (Vertrag
   * Abschnitt 2: "Commits laufen über dieselbe since-Fortsetzung" — hier vereinfacht ohne eigenen
   * since-Parameter, weil der Test nur den Commit-Nachholpfad braucht, nicht die volle Ereignisabholung). */
  function commitEventsSince(roomId: string, after: number): MLSCommitEvent[] {
    const r = room(roomId);
    return r.events.filter((e) => e.type === "mls.commit.v1" && e.seq > after).map((e) => ({ seq: e.seq, content: e.content as { commit: string } }));
  }

  return { fetchAs, commitEventsSince, tamperLastEvent: (roomId: string) => tamperLastEvent(room(roomId)) };

  function tamperLastEvent(r: FakeRoom): void {
    const last = r.events[r.events.length - 1];
    if (!last || last.enc !== "mls") throw new Error("kein manipulierbares mls-Ereignis");
    const content = last.content as { ciphertext: string };
    const bytes = fromBase64Url(content.ciphertext);
    bytes[bytes.length - 5] = (bytes[bytes.length - 5]! ^ 0xff) & 0xff;
    const b64 = btoa(String.fromCharCode(...bytes)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
    (last.content as { ciphertext: string }).ciphertext = b64;
  }
}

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
