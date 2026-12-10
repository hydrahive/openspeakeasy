// Gemeinsamer In-Memory-"Server" für Fake-Fetch-Tests von group.test.ts (M2 S2) UND members.test.ts
// (M2 S3) — ausgelagert aus group.test.ts (Vertrag M2 S2 Auftrag: "Muster index.test.ts", hier als eine
// gemeinsame Datei statt zwei vollständigen Kopien, weil group.test.ts sonst zu groß würde). Nur Form- und
// Epochenordnung, keine MLS-Logik (wie der echte Server, Vertrag M2 S2 Abschnitt 2).
//
// M2 S3 Ergänzungen (docs/entwicklung/m2-s3-vertrag.md Abschnitt 2/3): `room.member.v1`-Ereignisse,
// `acks_member_seq` bei `POST …/mls/commits` (nur gültig, wenn es an der genannten `seq` wirklich ein
// `room.member.v1` mit `change: "removed"` gibt, sonst `400 invalid_input`, `acked_member_seq` steigt nur),
// `409 membership_pending` bei `chat.*` mit `enc="mls"`, solange die letzte Entfernung unquittiert ist.
//
// M2 S5 Ergänzungen (docs/entwicklung/m2-s5-vertrag.md Abschnitt 5/8): Sicherungsdatensätze
// (`e2e_backup_records`, Endpunkte 5a–5d) und Einpackungen (`e2e_backup_wraps`, Endpunkte 5e–5g). Nur
// Form/Ordnung wie der echte Server (Upsert über `(user_id,event_id)`, `create_only`, `password_reset_at`
// für `wrap_stale`), keine eigene Kryptoprüfung — der Client verschlüsselt/entschlüsselt selbst
// (backup.ts/backupKey.ts), der Fake liefert nur Rohdaten wie die echte Datenbank.

import { decode, mlsMessageDecoder, wireformats } from "ts-mls";
import { fromBase64Url } from "./base64url";
import type { MLSCommitEvent } from "./index";

interface FakeBackupRecord {
  eventId: string;
  roomId: string;
  eventSeq: number;
  ciphertext: string;
}
interface FakeBackupWrap {
  salt?: string;
  wrapped: string;
  kdfM?: number;
  kdfT?: number;
  kdfP?: number;
  updatedAt: number; // ms, Vergleich gegen passwordResetAt (Vertrag 4c: "updated_at liegt VOR dem letzten Reset")
}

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
  backupRecords: Map<string, FakeBackupRecord>; // key: event_id (Vertrag: "nur eine je (user_id, event_id)")
  backupWraps: Map<"password" | "recovery", FakeBackupWrap>;
  passwordResetAt: number | null; // ms (Vertrag 4c/8: users.password_reset_at)
  /** Sicherheitsreview Befund C3: Login-Passwort dieses Kontos, geprüft bei `PUT`/`DELETE …/wrap`
   * (`current_password` im Rumpf). Der Fake kennt (anders als der echte Server) kein Login — Konten
   * entstehen hier über `account_key`, nie über einen Benutzername/Passwort-Endpunkt — darum `null` als
   * Vorgabe: "noch kein festes Passwort gesetzt", JEDER Wert gilt dann als richtig (bestehende Tests
   * rufen `ensureBackupKey`/`putWrap` mit beliebigen Test-Passwörtern auf, ohne das Konzept zu kennen).
   * Erst `setAccountPassword` (Testhilfe für den NEUEN Falsch-Passwort-Test) macht die Prüfung scharf. */
  password: string | null;
}
interface FakeRoom {
  roomId: string;
  mlsEnabled: boolean;
  currentEpoch: number | null; // null = noch keine mls_groups-Zeile (Vertrag S2: "Für Epoche 0 legt der Server die Zeile an")
  ackedMemberSeq: number; // M2 S3 Abschnitt 3: mls_groups.acked_member_seq
  events: { seq: number; type: string; content: unknown; enc: string; deleted?: boolean }[];
  welcomesByDevice: Map<string, { epoch: number; welcome: string; claimed: boolean }[]>;
  txns: Map<string, { seq: number; type: string; content: unknown; enc: string }>;
}

/** M2 S6 Teil B: eine laufende Kopplungsanfrage (wie index.test.ts' eigener Fake, hier nur das Nötige für
 * members.test.ts/heal.test.ts — ein zweites/drittes Gerät desselben Kontos koppeln bzw. widerrufen). */
interface FakePairing {
  userId: string;
  deviceId: string;
  pairingKey: string;
  code: string;
  sealed: string | null;
  status: "pending" | "completed";
}

/** Zwei Konten reichen für S2 (DM), S3-Tests (A/B/C) brauchen mehr als ein gemeinsames Konto-Paar — die
 * Factory kennt beliebig viele, ein Raum wird bei Bedarf angelegt (`room(roomId)`). */
export function makeFakeServer() {
  const accounts = new Map<string, FakeAccount>();
  const rooms = new Map<string, FakeRoom>();
  const pairings = new Map<string, FakePairing>();
  let refCounter = 0;
  let seqCounter = 0;
  // Monoton steigender "Zeitstempel" statt Date.now() (M2 S5, Vertrag 4c: wrap_stale-Vergleich): zwei
  // Aufrufe in derselben Millisekunde dürfen sich nicht gleichsetzen, sonst gilt "updated_at < password_reset_at"
  // fälschlich als falsch (gefunden beim Schreiben von backup.test.ts).
  let clockCounter = 0;
  function tick(): number {
    return ++clockCounter;
  }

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

  /** Das Sitzungsgerät: `sessionDeviceId` (gesetzt über `fetchAs(userId, deviceId)`, M2 S6 Mehrgeräte-Tests)
   * hat Vorrang; ohne das weiterhin "das erste Gerät" (Rückwärtskompatibilität für bestehende S2/S3-Tests
   * mit genau einem Gerät je Konto). */
  function deviceIdOf(userId: string, sessionDeviceId?: string): string {
    const acc = account(userId);
    if (sessionDeviceId) {
      if (!acc.devices.has(sessionDeviceId)) throw new Error("Sitzungsgerät nicht gefunden: " + sessionDeviceId);
      return sessionDeviceId;
    }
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

  /** Sucht ein Ereignis per `(room_id, event_id)` (im Fake ist `event_id` immer `"e" + seq`, wie bei der
   * echten Sende-Antwort oben) — für 5a/5b (Vertrag: "event_id muss zu einem Ereignis gehören, das es in
   * diesem Raum gibt"/"409 target_deleted"). */
  function eventById(roomId: string, eventId: string): { found: boolean; deleted: boolean; seq: number } {
    const r = rooms.get(roomId);
    if (!r) return { found: false, deleted: false, seq: 0 };
    const seq = Number(eventId.replace(/^e/, ""));
    const ev = r.events.find((e) => e.seq === seq);
    if (!ev) return { found: false, deleted: false, seq: 0 };
    return { found: true, deleted: ev.deleted === true, seq: ev.seq };
  }

  /** Testhilfe (M2 S5, Vertrag Abschnitt 3.3): simuliert die Löschkaskade des echten Servers — "Der
   * Server löscht in derselben Transaktion … die Sicherungsdatensätze ALLER Konten für target in diesem
   * Raum". Markiert das Ereignis selbst als gelöscht (für `eventById`/5a: `409 target_deleted`) UND
   * entfernt den Backup-Datensatz jedes Kontos für diese `event_id`. */
  function deleteEventCascade(roomId: string, eventId: string): void {
    const r = room(roomId);
    const seq = Number(eventId.replace(/^e/, ""));
    const ev = r.events.find((e) => e.seq === seq);
    if (ev) ev.deleted = true;
    for (const acc of accounts.values()) acc.backupRecords.delete(eventId);
  }

  /** Testhilfe (M2 S5, Vertrag 4a/4c): simuliert `POST /api/v1/admin/users/{username}/reset-password`,
   * das `password_reset_at` auf `now()` setzt — macht die VORHANDENE `password`-Einpackung `wrap_stale`. */
  function setPasswordResetAt(userId: string): void {
    account(userId).passwordResetAt = tick();
  }

  /** Testhilfe (Sicherheitsreview Befund C3): setzt das Login-Passwort dieses Kontos auf einen anderen
   * Wert als die Vorgabe `"pw"` — für den Test "falsches current_password -> 400". */
  function setAccountPassword(userId: string, password: string): void {
    account(userId).password = password;
  }

  let bindCalls = 0;
  async function handle(url: string, init?: RequestInit): Promise<Response> {
    const method = init?.method ?? "GET";
    const body = init?.body ? JSON.parse(init.body as string) : undefined;
    const sessionUserId = (init?.headers as Record<string, string> | undefined)?.["X-Test-User"] ?? "";
    const sessionDeviceId = (init?.headers as Record<string, string> | undefined)?.["X-Test-Device"];

    if (method === "POST" && url === "/api/v1/e2e/devices") {
      let acc = accounts.get(sessionUserId);
      if (!acc) {
        if (!body.account_key) return json(400, { error: { code: "invalid_input", message: "account_key fehlt" } });
        acc = { account_key: body.account_key, devices: new Map(), deviceList: null, backupRecords: new Map(), backupWraps: new Map(), passwordResetAt: null, password: null };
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
      const ownDeviceId = deviceIdOf(sessionUserId, sessionDeviceId); // Sitzung muss ein eigenes Gerät haben
      const userId = decodeURIComponent(claim[1]!);
      const deviceIds = body?.device_ids as string[] | undefined;
      // M2 S6 Abschnitt 2g (Server internal/httpapi/e2e.go): das EIGENE Konto nur MIT device_ids und ohne
      // das Gerät der Sitzung darunter, sonst 400 self_claim (hier wie der echte Server nachgebildet,
      // damit ensureGroup/foundGroup/addMembers den eigenen "andere Geräte"-Claim genauso testen können).
      if (userId === sessionUserId) {
        if (!deviceIds || deviceIds.includes(ownDeviceId)) return json(400, { error: { code: "self_claim", message: "Das eigene Konto kann nicht beansprucht werden." } });
      }
      const acc = accounts.get(userId);
      if (!acc || !acc.deviceList) return json(404, { error: { code: "user_not_found", message: "kein Konto oder keine Geräteliste" } });
      const targetDevices = deviceIds ? deviceIds.map((id) => acc.devices.get(id)).filter((d): d is FakeDevice => !!d) : [...acc.devices.values()];
      const foundIds = new Set(targetDevices.map((d) => d.device_id));
      const out: { device_id: string; key_package: string; last_resort: boolean }[] = [];
      const missing: string[] = [...(deviceIds ?? [])].filter((id) => !foundIds.has(id));
      for (const dev of targetDevices) {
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

    // ---- M2 S6: Kopplung (2b–2e) und Widerruf (2f), nur Form — Listensignatur prüft der echte Server.
    // Gebraucht von members.test.ts/heal.test.ts, um ein zweites/drittes Gerät desselben Kontos zu koppeln
    // bzw. ein Gerät zu widerrufen (Vertrag Abschnitt 5: "Geräte-Ebene"). ----
    const writeDeviceList = (acc: FakeAccount, dl: { version: number; list: string; signature: string }) => {
      const expected = (acc.deviceList?.version ?? 0) + 1;
      if (dl.version !== expected) return json(409, { error: { code: "version_conflict", message: "falsche Version" } });
      acc.deviceList = { version: dl.version, list: new TextDecoder().decode(fromBase64Url(dl.list)), signature: dl.signature, updated_at: new Date().toISOString() };
      return null;
    };
    if (method === "POST" && url === "/api/v1/e2e/pairing") {
      const id = "p" + pairings.size;
      const code = String(100000 + pairings.size);
      pairings.set(id, { userId: sessionUserId, deviceId: body.device_id, pairingKey: body.pairing_key, code, sealed: null, status: "pending" });
      return json(201, { pairing_id: id, code: code.slice(0, 3) + " " + code.slice(3), expires_at: new Date(Date.now() + 600_000).toISOString() });
    }
    if (method === "POST" && url === "/api/v1/e2e/pairing/lookup") {
      for (const [id, p] of pairings) {
        if (p.userId === sessionUserId && p.code === (body.code as string).replace(/\s+/g, "") && p.status === "pending") {
          const dev = account(sessionUserId).devices.get(p.deviceId)!;
          return json(200, { pairing_id: id, device_id: p.deviceId, device_key: dev.device_key, display_name: dev.display_name, pairing_key: p.pairingKey, created_at: new Date().toISOString() });
        }
      }
      return json(404, { error: { code: "pairing_not_found", message: "nicht gefunden" } });
    }
    const pComplete = url.match(/^\/api\/v1\/e2e\/pairing\/([^/]+)\/complete$/);
    if (method === "POST" && pComplete) {
      const p = pairings.get(decodeURIComponent(pComplete[1]!));
      if (!p || p.userId !== sessionUserId) return json(404, { error: { code: "pairing_not_found", message: "nicht gefunden" } });
      const err = writeDeviceList(account(sessionUserId), body.device_list);
      if (err) return err;
      p.sealed = body.sealed_account_key;
      p.status = "completed";
      return json(200, {});
    }
    const pGet = url.match(/^\/api\/v1\/e2e\/pairing\/([^/]+)$/);
    if (method === "GET" && pGet) {
      const p = pairings.get(decodeURIComponent(pGet[1]!));
      if (!p || p.userId !== sessionUserId) return json(404, { error: { code: "pairing_not_found", message: "nicht gefunden" } });
      const sealed = p.sealed;
      p.sealed = null; // genau einmal abholbar
      return json(200, { status: p.status, ...(sealed ? { sealed_account_key: sealed } : {}) });
    }
    const revoke = url.match(/^\/api\/v1\/e2e\/devices\/([^/]+)$/);
    if (method === "DELETE" && revoke) {
      const acc = account(sessionUserId);
      const err = writeDeviceList(acc, body.device_list);
      if (err) return err;
      acc.devices.delete(decodeURIComponent(revoke[1]!));
      return json(200, {});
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
      const deviceId = deviceIdOf(sessionUserId, sessionDeviceId);
      const r = room(roomId);
      const list = r.welcomesByDevice.get(deviceId) ?? [];
      const unclaimed = list.filter((w) => !w.claimed);
      for (const w of unclaimed) w.claimed = true;
      return json(200, { welcomes: unclaimed.map((w) => ({ epoch: w.epoch, welcome: w.welcome })) });
    }

    if (method === "GET" && url === "/api/v1/e2e/welcomes") {
      const deviceId = deviceIdOf(sessionUserId, sessionDeviceId);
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

    // ---- M2 Scheibe 5 (Vertrag docs/entwicklung/m2-s5-vertrag.md Abschnitt 5): Sicherungsdatensätze/-wraps ----

    if (method === "POST" && url === "/api/v1/e2e/backup/records") {
      const acc = account(sessionUserId);
      const r = eventById(body.room_id as string, body.event_id as string);
      if (!r.found) return json(404, { error: { code: "not_found", message: "Ereignis unbekannt." } });
      if (r.deleted) return json(409, { error: { code: "target_deleted", message: "Die Nachricht wurde gelöscht." } });
      const existing = acc.backupRecords.has(body.event_id as string);
      acc.backupRecords.set(body.event_id as string, { eventId: body.event_id as string, roomId: body.room_id as string, eventSeq: r.seq, ciphertext: body.ciphertext as string });
      return json(existing ? 200 : 201, {});
    }

    if (method === "POST" && url === "/api/v1/e2e/backup/records/batch") {
      const acc = account(sessionUserId);
      const records = body.records as { event_id: string; room_id: string; ciphertext: string }[];
      let created = 0;
      let replaced = 0;
      const errors: { event_id: string; code: string }[] = [];
      for (const rec of records) {
        const r = eventById(rec.room_id, rec.event_id);
        if (!r.found) {
          errors.push({ event_id: rec.event_id, code: "not_found" });
          continue;
        }
        if (r.deleted) {
          errors.push({ event_id: rec.event_id, code: "target_deleted" });
          continue;
        }
        const existing = acc.backupRecords.has(rec.event_id);
        acc.backupRecords.set(rec.event_id, { eventId: rec.event_id, roomId: rec.room_id, eventSeq: r.seq, ciphertext: rec.ciphertext });
        if (existing) replaced++;
        else created++;
      }
      return json(200, { created, replaced, errors });
    }

    const deleteRecord = url.match(/^\/api\/v1\/e2e\/backup\/records\/([^/]+)$/);
    if (method === "DELETE" && deleteRecord) {
      const acc = account(sessionUserId);
      acc.backupRecords.delete(decodeURIComponent(deleteRecord[1]!));
      return json(204, null);
    }

    if (method === "GET" && url.startsWith("/api/v1/e2e/backup/records?")) {
      const acc = account(sessionUserId);
      const params = new URLSearchParams(url.slice(url.indexOf("?") + 1));
      const roomIdFilter = params.get("room_id") ?? "";
      const beforeSeq = params.get("before_seq") ? Number(params.get("before_seq")) : undefined;
      const limit = params.get("limit") ? Number(params.get("limit")) : 100;
      let rows = [...acc.backupRecords.values()].filter((row) => row.roomId === roomIdFilter);
      if (beforeSeq !== undefined) rows = rows.filter((row) => row.eventSeq < beforeSeq);
      // Wie der echte Server: die JÜNGSTEN `limit` vor before_seq, ausgeliefert älteste zuerst (Vertrag 5d).
      rows.sort((a, b) => a.eventSeq - b.eventSeq);
      const hasMore = rows.length > limit;
      const page = rows.slice(Math.max(0, rows.length - limit));
      return json(200, { records: page.map((row) => ({ event_id: row.eventId, room_id: row.roomId, seq: row.eventSeq, ciphertext: row.ciphertext })), has_more: hasMore });
    }

    if (method === "GET" && url.startsWith("/api/v1/e2e/backup/wrap?kind=")) {
      const acc = account(sessionUserId);
      const kind = url.slice(url.indexOf("kind=") + 5) as "password" | "recovery";
      const wrap = acc.backupWraps.get(kind);
      if (!wrap) return json(404, { error: { code: "not_found", message: "keine Einpackung dieser Art." } });
      const body2 = { salt: wrap.salt, wrapped: wrap.wrapped, kdf_m: wrap.kdfM, kdf_t: wrap.kdfT, kdf_p: wrap.kdfP, updated_at: new Date(1700000000000 + wrap.updatedAt).toISOString() };
      if (kind === "password" && acc.passwordResetAt !== null && wrap.updatedAt < acc.passwordResetAt) {
        return json(410, { ...body2, error: { code: "wrap_stale", message: "Die Einpackung ist seit einem Admin-Passwort-Reset veraltet." } });
      }
      return json(200, body2);
    }

    if (method === "PUT" && url === "/api/v1/e2e/backup/wrap") {
      const acc = account(sessionUserId);
      // Sicherheitsreview Befund C3: current_password ist Pflicht (wie POST /api/v1/password,
      // internal/accounts/accounts.go ChangePassword), hier als Formfehler nachgebaut — kein echtes
      // Hashing, nur ein String-Vergleich (der Fake prüft ohnehin keine echte Kryptografie, s. Dateikopf).
      // acc.password === null: noch kein festes Testpasswort gesetzt (Vorgabe, s. FakeAccount) — jeder
      // Wert gilt dann als richtig, solange nur IRGENDEIN current_password mitgeschickt wurde.
      if (typeof body.current_password !== "string" || (acc.password !== null && body.current_password !== acc.password)) {
        return typeof body?.current_password !== "string"
          ? json(400, { error: { code: "invalid_input", message: "current_password ist Pflicht.", field: "current_password" } })
          : json(403, { error: { code: "password_mismatch", message: "Das aktuelle Passwort ist falsch." } });
      }
      const kind = body.kind as "password" | "recovery";
      if (body.create_only && (acc.backupWraps.get("password") || acc.backupWraps.get("recovery"))) {
        return json(409, { error: { code: "wrap_exists", message: "Für dieses Konto gibt es schon eine Einpackung." } });
      }
      acc.backupWraps.set(kind, { salt: body.salt as string | undefined, wrapped: body.wrapped as string, kdfM: body.kdf_m as number | undefined, kdfT: body.kdf_t as number | undefined, kdfP: body.kdf_p as number | undefined, updatedAt: tick() });
      return json(200, {});
    }

    if (method === "DELETE" && url === "/api/v1/e2e/backup/wrap?kind=recovery") {
      const acc = account(sessionUserId);
      if (typeof body?.current_password !== "string" || (acc.password !== null && body.current_password !== acc.password)) {
        return typeof body?.current_password !== "string"
          ? json(400, { error: { code: "invalid_input", message: "current_password ist Pflicht.", field: "current_password" } })
          : json(403, { error: { code: "password_mismatch", message: "Das aktuelle Passwort ist falsch." } });
      }
      acc.backupWraps.delete("recovery");
      return json(204, null);
    }

    return json(404, { error: { code: "not_found", message: "unbekannte Route im Fake: " + method + " " + url } });
  }

  function json(status: number, body: unknown): Response {
    // 204 darf im Fetch-Standard keinen Body haben (auch nicht "null") — sonst wirft die echte fetch-
    // Implementierung beim Konstruieren der Response (Fund beim Schreiben von backup.test.ts, M2 S5).
    if (status === 204) return new Response(undefined, { status });
    return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
  }

  /** `deviceId` (M2 S6 Mehrgeräte-Tests): welches Gerät dieses Kontos die Sitzung "ist" — ohne Angabe wie
   * bisher das erste. Gebraucht z. B. für `revokeDevice`/`addDevices`, wo das Sitzungsgerät selbst nie
   * Ziel des eigenen Claims sein darf (Endpunkt 2g: "ohne das Gerät der Sitzung"). */
  function fetchAs(userId: string, deviceId?: string): typeof fetch {
    return ((url: string, init?: RequestInit) =>
      handle(url, { ...init, headers: { ...init?.headers, "X-Test-User": userId, ...(deviceId ? { "X-Test-Device": deviceId } : {}) } })) as typeof fetch;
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

  return { fetchAs, commitEventsSince, eventsSince, addMemberEvent, tamperLastEvent, bindCount: () => bindCalls, deleteEventCascade, setPasswordResetAt, setAccountPassword };
}

