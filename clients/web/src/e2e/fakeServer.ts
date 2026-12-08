// Gemeinsamer In-Memory-"Server" für Fake-Fetch-Tests von group.test.ts (M2 S2) UND members.test.ts
// (M2 S3) — ausgelagert aus group.test.ts (Vertrag M2 S2 Auftrag: "Muster index.test.ts", hier als eine
// gemeinsame Datei statt zwei vollständigen Kopien, weil group.test.ts sonst zu groß würde). Nur Form- und
// Epochenordnung, keine MLS-Logik (wie der echte Server, Vertrag M2 S2 Abschnitt 2).
//
// M2 S3 Ergänzungen (docs/entwicklung/m2-s3-vertrag.md Abschnitt 2/3): `room.member.v1`-Ereignisse,
// `acks_member_seq` bei `POST …/mls/commits` (nur gültig, wenn es an der genannten `seq` wirklich ein
// `room.member.v1` mit `change: "removed"` gibt, sonst `400 invalid_input`, `acked_member_seq` steigt nur),
// `409 membership_pending` bei `chat.*` mit `enc="mls"`, solange die letzte Entfernung unquittiert ist.

import { decode, mlsMessageDecoder, wireformats } from "ts-mls";
import { fromBase64Url } from "./base64url";
import type { MLSCommitEvent } from "./index";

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
  currentEpoch: number | null; // null = noch keine mls_groups-Zeile (Vertrag S2: "Für Epoche 0 legt der Server die Zeile an")
  ackedMemberSeq: number; // M2 S3 Abschnitt 3: mls_groups.acked_member_seq
  events: { seq: number; type: string; content: unknown; enc: string }[];
  welcomesByDevice: Map<string, { epoch: number; welcome: string; claimed: boolean }[]>;
  txns: Map<string, { seq: number; type: string; content: unknown; enc: string }>;
}

/** Zwei Konten reichen für S2 (DM), S3-Tests (A/B/C) brauchen mehr als ein gemeinsames Konto-Paar — die
 * Factory kennt beliebig viele, ein Raum wird bei Bedarf angelegt (`room(roomId)`). */
export function makeFakeServer() {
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
      r = { roomId, mlsEnabled: true, currentEpoch: null, ackedMemberSeq: 0, events: [], welcomesByDevice: new Map(), txns: new Map() };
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

  /** Letzte `room.member.v1`-Entfernung dieses Raums (Vertrag Abschnitt 3: "die letzte … noch nicht
   * quittiert"), oder `undefined`, wenn es nie eine gab. */
  function lastRemoval(r: FakeRoom): { seq: number } | undefined {
    for (let i = r.events.length - 1; i >= 0; i--) {
      const e = r.events[i]!;
      if (e.type === "room.member.v1" && (e.content as { change: string }).change === "removed") return { seq: e.seq };
    }
    return undefined;
  }

  /** `room.member.v1` mit `seq` genau `seq` existiert in `r` und hat `change: "removed"` (Vertrag
   * Abschnitt 3: "nimmt den Wert nur an, wenn an dieser seq … wirklich ein room.member.v1 mit
   * change: removed steht, sonst 400 invalid_input"). */
  function hasRemovalAtSeq(r: FakeRoom, seq: number): boolean {
    return r.events.some((e) => e.seq === seq && e.type === "room.member.v1" && (e.content as { change: string }).change === "removed");
  }

  let bindCalls = 0;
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

    // Neu-Bindung nach erneutem Anmelden (Nachtrag zu M2 S1): feste Challenge; die Signatur prüft nur der
    // echte Server (bind_test.go). Hier zählt, dass ein eigenes, bekanntes Gerät gebunden wird.
    const bind = url.match(/^\/api\/v1\/e2e\/devices\/([^/]+)\/session$/);
    if (bind) {
      const deviceId = decodeURIComponent(bind[1]!);
      if (method === "GET") return json(200, { challenge: "Y2hhbGxlbmdl" });
      if (!accounts.get(sessionUserId)?.devices.has(deviceId)) return json(404, { error: { code: "device_not_found", message: "kein eigenes Gerät" } });
      bindCalls++;
      return json(200, { device_id: deviceId });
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

    // ---- M2 Scheibe 2 (Commit) + M2 Scheibe 3 (acks_member_seq, Vertrag Abschnitt 3) ----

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
      const acksMemberSeq = body.acks_member_seq as number | undefined;
      if (acksMemberSeq !== undefined && !hasRemovalAtSeq(r, acksMemberSeq)) {
        return json(400, { error: { code: "invalid_input", message: "acks_member_seq muss auf ein room.member.v1 mit change removed in diesem Raum zeigen.", field: "acks_member_seq" } });
      }
      r.currentEpoch = current + 1;
      const commitContent: Record<string, unknown> = { commit: body.commit };
      if (acksMemberSeq !== undefined) {
        commitContent.acks_member_seq = acksMemberSeq;
        r.ackedMemberSeq = Math.max(r.ackedMemberSeq, acksMemberSeq); // GREATEST (Vertrag: "steigt nur")
      }
      r.events.push({ seq: ++seqCounter, type: "mls.commit.v1", content: commitContent, enc: "mls" });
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
        // M2 S3 Abschnitt 3: Sperre, solange die letzte Entfernung unquittiert ist (nur beim Senden von chat.*).
        const removal = lastRemoval(r);
        if (removal && removal.seq > r.ackedMemberSeq) {
          return json(409, { error: { code: "membership_pending", message: "Eine Entfernung in diesem Raum ist noch nicht quittiert." } });
        }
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

  /** Alle Ereignisse eines Raums mit `seq` größer als `after` (Vertrag M2 S3: Grundlage für Heilen/Teil B
   * — hier gebraucht von members.test.ts, um `room.member.v1` wie über die normale Ereigniskette zu
   * lesen). */
  function eventsSince(roomId: string, after: number): { seq: number; type: string; content: unknown; enc: string }[] {
    const r = room(roomId);
    return r.events.filter((e) => e.seq > after);
  }

  /** Testhilfe: meldet ein `room.member.v1` (Vertrag Abschnitt 2), ohne den vollen Rechte-/HTTP-Pfad des
   * echten Servers (`PUT`/`DELETE …/members/{username}`) nachzubauen — members.test.ts ruft das direkt
   * auf, wie ein Server-Aufruf, der dieses Ereignis "nebenbei" in der Transaktion schreibt. */
  function addMemberEvent(roomId: string, username: string, change: "added" | "removed"): number {
    const r = room(roomId);
    const ev = { seq: ++seqCounter, type: "room.member.v1", content: { username, change }, enc: "clear" };
    r.events.push(ev);
    return ev.seq;
  }

  function tamperLastEvent(roomId: string): void {
    const r = room(roomId);
    const last = r.events[r.events.length - 1];
    if (!last || last.enc !== "mls") throw new Error("kein manipulierbares mls-Ereignis");
    const content = last.content as { ciphertext: string };
    const bytes = fromBase64Url(content.ciphertext);
    bytes[bytes.length - 5] = (bytes[bytes.length - 5]! ^ 0xff) & 0xff;
    const b64 = btoa(String.fromCharCode(...bytes)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
    (last.content as { ciphertext: string }).ciphertext = b64;
  }

  return { fetchAs, commitEventsSince, eventsSince, addMemberEvent, tamperLastEvent, bindCount: () => bindCalls };
}

