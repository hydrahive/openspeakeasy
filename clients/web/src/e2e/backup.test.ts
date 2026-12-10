// Vertrag docs/entwicklung/m2-s5-vertrag.md Abschnitt 11 "Vitest: backup.ts (Sicherungsdatensätze)":
// Verschlüsseln/Entschlüsseln Rundlauf mit Prüfwert; `aad` bindet an `room_id` und `event_id` (ein
// Chiffrat unter anderer `event_id` oder anderem Raum geöffnet → Fehler); Bearbeitung ersetzt `body`,
// Löschung entfernt den lokalen Eintrag vor dem Server-Aufruf (optimistisch) und nach Bestätigung
// endgültig. Zusätzlich gegen den erweiterten `fakeServer.ts` (5a–5g, die echten Endpunkte baut
// medien-backend parallel): API-Funktionen, Nachladen (3.4 Schritt 3), Lesen+Öffnen einer Raumsicherung.

import "fake-indexeddb/auto";
import { beforeEach, describe, expect, it } from "vitest";
import {
  BackupTargetDeletedError,
  BackupWrapExistsError,
  BackupWrapStaleError,
  createBackupApi,
  decryptBackupRecord,
  encryptBackupRecord,
  ensureBackupKey,
  migrateRoomFromCache,
  migrateRoomsResumable,
  readBackupProgress,
  readRoomBackupPage,
  type BackupRecordPlaintext,
} from "./backup";
import { generateBackupKey } from "./backupKey";
import { E2EError } from "./errors";
import { makeFakeServer } from "./fakeServer";
import { DeviceStorage } from "./storage";
import { toBase64Url } from "./base64url";

function record(partial: Partial<BackupRecordPlaintext> = {}): BackupRecordPlaintext {
  return {
    type: "openspeakeasy.backup_record.v1",
    event_id: "$abc",
    room_id: "!room:example.org",
    sender: "@anna:example.org",
    body: "hallo",
    edited: false,
    thread_root: "",
    ts: 1733600000000,
    ...partial,
  };
}

describe("backup.ts: Verschlüsseln/Entschlüsseln Rundlauf mit Prüfwert (Vertrag 3.2)", () => {
  it("encryptBackupRecord -> decryptBackupRecord liefert denselben Klartext zurück", async () => {
    const key = generateBackupKey();
    const r = record();
    const ciphertext = await encryptBackupRecord(key, r);
    const opened = await decryptBackupRecord(key, r.room_id, r.event_id, ciphertext);
    expect(opened).toEqual(r);
  });

  it("Prüfwert: fester Schlüssel/Datensatz liefert ein Chiffrat, das sich wieder exakt zum Klartext öffnen lässt (AES-GCM ist für sich zufällig wegen iv, darum kein fixer Chiffrat-Bytevergleich — wie bei pairing.ts' Siegel)", async () => {
    const key = new Uint8Array(32).fill(7);
    const r = record({ event_id: "$fix", room_id: "!fix:example.org", body: "Prüfwert-Text" });
    const ciphertext = await encryptBackupRecord(key, r);
    expect(ciphertext.length).toBeGreaterThan(0);
    const opened = await decryptBackupRecord(key, r.room_id, r.event_id, ciphertext);
    expect(opened).toEqual(r);
  });

  it("aad bindet an room_id: Öffnen mit anderem Raum -> E2EError", async () => {
    const key = generateBackupKey();
    const r = record();
    const ciphertext = await encryptBackupRecord(key, r);
    await expect(decryptBackupRecord(key, "!anderer-raum:example.org", r.event_id, ciphertext)).rejects.toBeInstanceOf(E2EError);
  });

  it("aad bindet an event_id: Öffnen mit anderer event_id -> E2EError", async () => {
    const key = generateBackupKey();
    const r = record();
    const ciphertext = await encryptBackupRecord(key, r);
    await expect(decryptBackupRecord(key, r.room_id, "$andere-id", ciphertext)).rejects.toBeInstanceOf(E2EError);
  });

  it("falscher Sicherungsschlüssel -> E2EError, kein Absturz", async () => {
    const key = generateBackupKey();
    const other = generateBackupKey();
    const r = record();
    const ciphertext = await encryptBackupRecord(key, r);
    await expect(decryptBackupRecord(other, r.room_id, r.event_id, ciphertext)).rejects.toBeInstanceOf(E2EError);
  });

  it("Bearbeitung ersetzt body und setzt edited (dieselbe event_id, neuer Klartext überschreibt den alten Datensatz)", async () => {
    const key = generateBackupKey();
    const original = record({ body: "zuerst" });
    const edited = record({ body: "danach", edited: true });
    const ciphertext1 = await encryptBackupRecord(key, original);
    const opened1 = await decryptBackupRecord(key, original.room_id, original.event_id, ciphertext1);
    expect(opened1.body).toBe("zuerst");
    expect(opened1.edited).toBe(false);

    const ciphertext2 = await encryptBackupRecord(key, edited);
    const opened2 = await decryptBackupRecord(key, edited.room_id, edited.event_id, ciphertext2);
    expect(opened2.body).toBe("danach");
    expect(opened2.edited).toBe(true);
  });

  it("Anhänge fehlen ganz im Klartext, wenn es keine gibt (Vertrag: 'Fehlt, wenn keine Anhänge')", async () => {
    const key = generateBackupKey();
    const r = record();
    const ciphertext = await encryptBackupRecord(key, r);
    const opened = await decryptBackupRecord(key, r.room_id, r.event_id, ciphertext);
    expect(opened.attachments).toBeUndefined();
  });

  it("lehnt ein zu großes Chiffrat ab (Vertrag 5a: höchstens 32 KiB)", async () => {
    const key = generateBackupKey();
    const r = record({ body: "x".repeat(40 * 1024) });
    await expect(encryptBackupRecord(key, r)).rejects.toBeInstanceOf(E2EError);
  });
});

describe("backup.ts: API-Funktionen 5a–5g gegen fakeServer.ts", () => {
  let server: ReturnType<typeof makeFakeServer>;
  let n = 0;
  beforeEach(() => {
    server = makeFakeServer();
    n++;
  });

  async function setUpAccountWithRoom() {
    const userId = `@anna${n}:server${n}.example.org`;
    const fetchFn = server.fetchAs(userId);
    await fetchFn("/api/v1/e2e/devices", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ device_id: "d" + n, device_key: "k" + n, display_name: "Anna", account_key: "ak" + n }) });
    const roomId = `!room${n}:server${n}.example.org`;
    const sendRes = await fetchFn("/api/v1/rooms/" + encodeURIComponent(roomId) + "/events", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      // enc="clear" (statt "mls"): dieser Test braucht nur eine echte event_id vom Fake, kein lesbares
      // MLS-Ciphertext (der Fake prüft echte MLS-Hüllen nur bei enc="mls", was hier nicht das Testziel ist).
      body: JSON.stringify({ type: "chat.message.v1", content: { body: "irrelevant-fuer-den-fake" }, txn_id: "t1" }),
    });
    const sendBody = (await sendRes.json()) as { event: { event_id: string } };
    return { userId, fetchFn, roomId, eventId: sendBody.event.event_id };
  }

  it("5a: anlegen liefert 201, zweiter Aufruf mit derselben event_id ersetzt (200)", async () => {
    const { fetchFn, roomId, eventId } = await setUpAccountWithRoom();
    const api = createBackupApi(fetchFn);
    const r1 = await api.putRecord(roomId, eventId, "Y2lwaGVy");
    expect(r1.created).toBe(true);
    const r2 = await api.putRecord(roomId, eventId, "bmV1");
    expect(r2.created).toBe(false);
  });

  it("5a: event_id ohne zugehöriges Ereignis -> Fehler (kein Phantomdatensatz)", async () => {
    const { fetchFn, roomId } = await setUpAccountWithRoom();
    const api = createBackupApi(fetchFn);
    await expect(api.putRecord(roomId, "e9999", "Y2lwaGVy")).rejects.toBeInstanceOf(E2EError);
  });

  it("5a: auf eine gelöschte Nachricht -> BackupTargetDeletedError", async () => {
    const { fetchFn, roomId, eventId } = await setUpAccountWithRoom();
    server.deleteEventCascade(roomId, eventId);
    const api = createBackupApi(fetchFn);
    await expect(api.putRecord(roomId, eventId, "Y2lwaGVy")).rejects.toBeInstanceOf(BackupTargetDeletedError);
  });

  it("5b: Massen-Anlage liefert created/replaced getrennt", async () => {
    const { fetchFn, roomId, eventId } = await setUpAccountWithRoom();
    const api = createBackupApi(fetchFn);
    const res = await api.putRecordsBatch([{ event_id: eventId, room_id: roomId, ciphertext: "Y2lwaGVy" }]);
    expect(res.created).toBe(1);
    expect(res.replaced).toBe(0);
    expect(res.errors).toEqual([]);
  });

  it("5c: Löschen ist idempotent (zweimal ohne Fehler)", async () => {
    const { fetchFn, roomId, eventId } = await setUpAccountWithRoom();
    const api = createBackupApi(fetchFn);
    await api.putRecord(roomId, eventId, "Y2lwaGVy");
    await api.deleteRecord(eventId);
    await api.deleteRecord(eventId); // kein Fehler beim zweiten Mal
    const page = await api.getRecords(roomId);
    expect(page.records).toEqual([]);
  });

  it("5d: lesen liefert die eigenen Datensätze des Raums, älteste zuerst", async () => {
    const { fetchFn, roomId, eventId } = await setUpAccountWithRoom();
    const api = createBackupApi(fetchFn);
    await api.putRecord(roomId, eventId, "Y2lwaGVy");
    const page = await api.getRecords(roomId);
    expect(page.records).toEqual([{ event_id: eventId, room_id: roomId, seq: expect.any(Number), ciphertext: "Y2lwaGVy" }]);
    expect(page.hasMore).toBe(false);
  });

  it("5e: keine Einpackung -> undefined (kein Fehler)", async () => {
    const { fetchFn } = await setUpAccountWithRoom();
    const api = createBackupApi(fetchFn);
    expect(await api.getWrap("password")).toBeUndefined();
  });

  it("5f: create_only legt nur an, wenn noch keine existiert, sonst BackupWrapExistsError", async () => {
    const { fetchFn } = await setUpAccountWithRoom();
    const api = createBackupApi(fetchFn);
    await api.putWrap({ kind: "password", salt: toBase64Url(new Uint8Array(16)), wrapped: toBase64Url(new Uint8Array(60)), kdfM: 65536, kdfT: 3, kdfP: 1, createOnly: true, currentPassword: "pw" });
    await expect(api.putWrap({ kind: "recovery", wrapped: toBase64Url(new Uint8Array(60)), createOnly: true, currentPassword: "pw" })).rejects.toBeInstanceOf(BackupWrapExistsError);
  });

  it("5e/5f Rundlauf: schreiben, lesen liefert dieselben Felder", async () => {
    const { fetchFn } = await setUpAccountWithRoom();
    const api = createBackupApi(fetchFn);
    const salt = toBase64Url(new Uint8Array(16).fill(3));
    const wrapped = toBase64Url(new Uint8Array(60).fill(9));
    await api.putWrap({ kind: "password", salt, wrapped, kdfM: 65536, kdfT: 3, kdfP: 1, currentPassword: "pw" });
    const read = await api.getWrap("password");
    expect(read).toMatchObject({ salt, wrapped, kdf_m: 65536, kdf_t: 3, kdf_p: 1 });
  });

  it("5g: recovery-Einpackung löschen ist idempotent", async () => {
    const { fetchFn } = await setUpAccountWithRoom();
    const api = createBackupApi(fetchFn);
    await api.putWrap({ kind: "recovery", wrapped: toBase64Url(new Uint8Array(60)), currentPassword: "pw" });
    await api.deleteRecoveryWrap("pw");
    await api.deleteRecoveryWrap("pw");
    expect(await api.getWrap("recovery")).toBeUndefined();
  });

  it("wrap_stale (4c): nach setPasswordResetAt liefert getWrap('password') BackupWrapStaleError mit salt/wrapped/kdf", async () => {
    const { fetchFn, userId } = await setUpAccountWithRoom();
    const api = createBackupApi(fetchFn);
    const salt = toBase64Url(new Uint8Array(16).fill(1));
    const wrapped = toBase64Url(new Uint8Array(60).fill(2));
    await api.putWrap({ kind: "password", salt, wrapped, kdfM: 65536, kdfT: 3, kdfP: 1, currentPassword: "pw" });
    server.setPasswordResetAt(userId);
    await expect(api.getWrap("password")).rejects.toBeInstanceOf(BackupWrapStaleError);
    await expect(api.getWrap("password")).rejects.toMatchObject({ wrap: { salt, wrapped } });
  });

  // Sicherheitsreview Befund C3: current_password ist Pflicht bei PUT/DELETE .../wrap.
  it("C3: PUT .../wrap mit falschem current_password -> 400 invalid_input, field current_password (WrongCurrentPasswordError)", async () => {
    const { fetchFn, userId } = await setUpAccountWithRoom();
    server.setAccountPassword(userId, "richtig");
    const api = createBackupApi(fetchFn);
    await expect(
      api.putWrap({ kind: "password", salt: toBase64Url(new Uint8Array(16)), wrapped: toBase64Url(new Uint8Array(60)), kdfM: 65536, kdfT: 3, kdfP: 1, currentPassword: "falsch" }),
    ).rejects.toThrow(/aktuelle Passwort ist falsch/);
  });

  it("C3: DELETE .../wrap?kind=recovery mit falschem current_password -> 400, die Einpackung bleibt bestehen", async () => {
    const { fetchFn, userId } = await setUpAccountWithRoom();
    const api = createBackupApi(fetchFn);
    await api.putWrap({ kind: "recovery", wrapped: toBase64Url(new Uint8Array(60)), currentPassword: "richtig" });
    server.setAccountPassword(userId, "richtig");
    await expect(api.deleteRecoveryWrap("falsch")).rejects.toThrow(/aktuelle Passwort ist falsch/);
    expect(await api.getWrap("recovery")).toBeDefined(); // nicht gelöscht
  });
});

// Argon2id (64 MiB) in JavaScript dauert auf CI-Rechnern mehrere Sekunden (siehe backupKey.test.ts).
describe("backup.ts: ensureBackupKey (Vertrag 3.4 Schritte 1–2)", { timeout: 60_000 }, () => {
  let server: ReturnType<typeof makeFakeServer>;
  let n = 0;
  beforeEach(() => {
    server = makeFakeServer();
    n++;
  });

  async function freshStoreAndApi() {
    const userId = `@anna${n}:server${n}.example.org`;
    const fetchFn = server.fetchAs(userId);
    await fetchFn("/api/v1/e2e/devices", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ device_id: "d" + n, device_key: "k" + n, display_name: "Anna", account_key: "ak" + n }) });
    const store = await DeviceStorage.open(`server${n}.example.org`, userId);
    return { store, api: createBackupApi(fetchFn) };
  }

  it("legt einen neuen Schlüssel an, wenn es noch keine Einpackung gibt, und speichert ihn lokal", async () => {
    const { store, api } = await freshStoreAndApi();
    const key = await ensureBackupKey(store, api, "mein-passwort");
    expect(key.length).toBe(32);
    expect(await store.getBackupKey()).toEqual(key);
    expect(await api.getWrap("password")).toBeDefined();
  });

  it("ein zweiter Aufruf mit demselben Gerät/Speicher liefert denselben Schlüssel, ohne neu anzulegen (kein zweiter Schlüssel je Konto)", async () => {
    const { store, api } = await freshStoreAndApi();
    const key1 = await ensureBackupKey(store, api, "mein-passwort");
    const key2 = await ensureBackupKey(store, api, "mein-passwort");
    expect(key2).toEqual(key1);
  });

  it("ein ANDERES Gerät (eigener Speicher) übernimmt die vorhandene Einpackung mit demselben Passwort, statt einen zweiten Schlüssel anzulegen", async () => {
    const { store: storeA, api } = await freshStoreAndApi();
    const keyA = await ensureBackupKey(storeA, api, "mein-passwort");

    const userId = `@anna${n}:server${n}.example.org`;
    const storeB = await DeviceStorage.open(`server${n}.example.org`, userId + "-b"); // eigener lokaler Speicher = "anderes Gerät"
    const keyB = await ensureBackupKey(storeB, api, "mein-passwort");
    expect(keyB).toEqual(keyA);
  });
});

describe("backup.ts: migrateRoomFromCache (Vertrag 3.4 Schritt 3, Nachladen am laufenden Konto)", () => {
  let server: ReturnType<typeof makeFakeServer>;
  let n = 0;
  beforeEach(() => {
    server = makeFakeServer();
    n++;
  });

  /** Legt im `pt:`-Zwischenspeicher (group.ts-Schema, hier dupliziert statt importiert — reiner Store-Zugriff,
   * kein Grund, group.ts/ts-mls dafür zu laden) einen Klartext für `ciphertextB64` ab, wie `cachePlaintext`
   * es täte. */
  async function cacheLikeGroupTs(store: DeviceStorage, ciphertextB64: string, plaintext: Record<string, unknown>): Promise<void> {
    const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(ciphertextB64));
    const key = "pt:" + toBase64Url(new Uint8Array(digest));
    await store.putSecret(key, new TextEncoder().encode(JSON.stringify(plaintext)));
  }

  /** Legt ein ECHTES Ereignis beim Fake-Server an (5a/5b prüfen `event_id` gegen real existierende
   * Ereignisse, siehe `eventById` in fakeServer.ts) und liefert die vom Fake vergebene `event_id` zurück.
   * `enc="clear"` mit beliebigem `ciphertext`-Feld im Klartext-Inhalt: Das Ereignis selbst muss nicht
   * "echt" MLS-verschlüsselt sein (der Fake prüft das nur bei `enc="mls"`), dieser Test prüft nur, dass
   * `migrateRoomFromCache` den `pt:`-Zwischenspeicher richtig trifft — nicht die MLS-Hülle. */
  async function postEvent(fetchFn: typeof fetch, roomId: string, type: string, target: string, ciphertext: string, txnId: string): Promise<string> {
    const res = await fetchFn("/api/v1/rooms/" + encodeURIComponent(roomId) + "/events", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ type, content: { ciphertext }, target, txn_id: txnId }),
    });
    const data = (await res.json()) as { event: { event_id: string } };
    return data.event.event_id;
  }

  it("sichert nur Nachrichten, die im Zwischenspeicher stehen; andere stehen in notCached", async () => {
    const userId = `@anna${n}:server${n}.example.org`;
    const fetchFn = server.fetchAs(userId);
    await fetchFn("/api/v1/e2e/devices", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ device_id: "d" + n, device_key: "k" + n, display_name: "Anna", account_key: "ak" + n }) });
    const store = await DeviceStorage.open(`server${n}.example.org`, userId);
    await ensureBackupKey(store, createBackupApi(fetchFn), "pw");

    const roomId = `!room${n}:server${n}.example.org`;
    await cacheLikeGroupTs(store, "ct-gesehen", { body: "ich wurde gelesen" });
    // "ct-nicht-gesehen" bleibt bewusst ohne Zwischenspeicher-Eintrag.
    const e1 = await postEvent(fetchFn, roomId, "chat.message.v1", "", "ct-gesehen", "t1");
    const e2 = await postEvent(fetchFn, roomId, "chat.message.v1", "", "ct-nicht-gesehen", "t2");

    const events = [
      { event_id: e1, room_id: roomId, seq: 1, sender: userId, type: "chat.message.v1", content: { ciphertext: "ct-gesehen" }, enc: "mls", thread_root: "", target: "", ts: 1000 },
      { event_id: e2, room_id: roomId, seq: 2, sender: userId, type: "chat.message.v1", content: { ciphertext: "ct-nicht-gesehen" }, enc: "mls", thread_root: "", target: "", ts: 1001 },
    ];
    const result = await migrateRoomFromCache(store, createBackupApi(fetchFn), roomId, events);
    expect(result.uploaded).toBe(1);
    expect(result.createdRecords).toBe(1);
    expect(result.notCached).toEqual([e2]);

    const page = await readRoomBackupPage(createBackupApi(fetchFn), (await store.getBackupKey())!, roomId);
    expect(page.records).toHaveLength(1);
    expect(page.records[0]!.body).toBe("ich wurde gelesen");
  });

  it("eine spätere Bearbeitung im Zwischenspeicher ersetzt body/edited der Ursprungsnachricht VOR dem Hochladen (ein Datensatz, nicht zwei)", async () => {
    const userId = `@anna${n}:server${n}.example.org`;
    const fetchFn = server.fetchAs(userId);
    await fetchFn("/api/v1/e2e/devices", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ device_id: "d" + n, device_key: "k" + n, display_name: "Anna", account_key: "ak" + n }) });
    const store = await DeviceStorage.open(`server${n}.example.org`, userId);
    const backupApi = createBackupApi(fetchFn);
    await ensureBackupKey(store, backupApi, "pw");

    const roomId = `!room${n}:server${n}.example.org`;
    await cacheLikeGroupTs(store, "ct-original", { body: "zuerst" });
    await cacheLikeGroupTs(store, "ct-edit", { body: "danach" });
    const e1 = await postEvent(fetchFn, roomId, "chat.message.v1", "", "ct-original", "t1");
    const e2 = await postEvent(fetchFn, roomId, "chat.edit.v1", e1, "ct-edit", "t2");

    const events = [
      { event_id: e1, room_id: roomId, seq: 1, sender: userId, type: "chat.message.v1", content: { ciphertext: "ct-original" }, enc: "mls", thread_root: "", target: "", ts: 1000 },
      { event_id: e2, room_id: roomId, seq: 2, sender: userId, type: "chat.edit.v1", content: { ciphertext: "ct-edit" }, enc: "mls", thread_root: "", target: e1, ts: 1002 },
    ];
    const result = await migrateRoomFromCache(store, backupApi, roomId, events);
    expect(result.uploaded).toBe(1); // nur EIN Datensatz (die Ursprungsnachricht, nicht die Bearbeitung)

    const page = await readRoomBackupPage(backupApi, (await store.getBackupKey())!, roomId);
    expect(page.records).toHaveLength(1);
    expect(page.records[0]!.body).toBe("danach");
    expect(page.records[0]!.edited).toBe(true);
  });

  it("mehr als 200 Datensätze werden in mehreren Anfragen hochgeladen (Vertrag 5b: höchstens 200 je Anfrage)", async () => {
    const userId = `@anna${n}:server${n}.example.org`;
    const fetchFn = server.fetchAs(userId);
    await fetchFn("/api/v1/e2e/devices", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ device_id: "d" + n, device_key: "k" + n, display_name: "Anna", account_key: "ak" + n }) });
    const store = await DeviceStorage.open(`server${n}.example.org`, userId);
    const backupApi = createBackupApi(fetchFn);
    await ensureBackupKey(store, backupApi, "pw");

    const roomId = `!room${n}:server${n}.example.org`;
    const events = [];
    const COUNT = 205;
    for (let i = 1; i <= COUNT; i++) {
      await cacheLikeGroupTs(store, `ct-${i}`, { body: `Nachricht ${i}` });
      const eventId = await postEvent(fetchFn, roomId, "chat.message.v1", "", `ct-${i}`, `t${i}`);
      events.push({ event_id: eventId, room_id: roomId, seq: i, sender: userId, type: "chat.message.v1", content: { ciphertext: `ct-${i}` }, enc: "mls", thread_root: "", target: "", ts: 1000 + i });
    }
    const result = await migrateRoomFromCache(store, backupApi, roomId, events);
    expect(result.uploaded).toBe(COUNT);
    expect(result.createdRecords).toBe(COUNT);
  }, 20000);
});

// Sicherheitsreview Befund C7 ("Ehrlicher Sicherungsstatus"): Fortschritt je Raum, idempotentes Fortsetzen.
describe("backup.ts: migrateRoomsResumable (Sicherheitsreview Befund C7)", () => {
  let server: ReturnType<typeof makeFakeServer>;
  let n = 0;
  beforeEach(() => {
    server = makeFakeServer();
    n++;
  });

  async function cacheLikeGroupTs(store: DeviceStorage, ciphertextB64: string, plaintext: Record<string, unknown>): Promise<void> {
    const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(ciphertextB64));
    const key = "pt:" + toBase64Url(new Uint8Array(digest));
    await store.putSecret(key, new TextEncoder().encode(JSON.stringify(plaintext)));
  }

  async function postEvent(fetchFn: typeof fetch, roomId: string, ciphertext: string, txnId: string): Promise<string> {
    const res = await fetchFn("/api/v1/rooms/" + encodeURIComponent(roomId) + "/events", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ type: "chat.message.v1", content: { ciphertext }, txn_id: txnId }),
    });
    const data = (await res.json()) as { event: { event_id: string } };
    return data.event.event_id;
  }

  it("bricht das Nachladen EINES Raums ab -> der Status ist unvollständig (failedRoomIds); nach der Wiederaufnahme ist er vollständig und der fehlende Raum ist hochgeladen", async () => {
    const userId = `@anna${n}:server${n}.example.org`;
    const fetchFn = server.fetchAs(userId);
    await fetchFn("/api/v1/e2e/devices", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ device_id: "d" + n, device_key: "k" + n, display_name: "Anna", account_key: "ak" + n }) });
    const store = await DeviceStorage.open(`server${n}.example.org`, userId);
    const backupApi = createBackupApi(fetchFn);
    await ensureBackupKey(store, backupApi, "pw");

    const roomOk = `!room-ok${n}:server${n}.example.org`;
    const roomBroken = `!room-broken${n}:server${n}.example.org`;
    await cacheLikeGroupTs(store, "ct-ok", { body: "im guten Raum" });
    await cacheLikeGroupTs(store, "ct-broken", { body: "im kaputten Raum" });
    const eventOk = await postEvent(fetchFn, roomOk, "ct-ok", "t1");
    const eventBroken = await postEvent(fetchFn, roomBroken, "ct-broken", "t2");

    const eventsByRoom: Record<string, { event_id: string; room_id: string; seq: number; sender: string; type: string; content: Record<string, unknown>; enc: string; thread_root: string; target: string; ts: number }[]> = {
      [roomOk]: [{ event_id: eventOk, room_id: roomOk, seq: 1, sender: userId, type: "chat.message.v1", content: { ciphertext: "ct-ok" }, enc: "mls", thread_root: "", target: "", ts: 1000 }],
      [roomBroken]: [{ event_id: eventBroken, room_id: roomBroken, seq: 1, sender: userId, type: "chat.message.v1", content: { ciphertext: "ct-broken" }, enc: "mls", thread_root: "", target: "", ts: 1000 }],
    };
    // "Bricht das Nachladen ab" (Auftrag): fetchRoomEvents wirft für roomBroken, wie ein Netzwerkfehler
    // mitten im Durchlauf.
    const fetchRoomEventsFailingForBroken = async (roomId: string) => {
      if (roomId === roomBroken) throw new Error("Netzwerkfehler (simuliert)");
      return eventsByRoom[roomId]!;
    };

    const first = await migrateRoomsResumable(store, backupApi, [roomOk, roomBroken], fetchRoomEventsFailingForBroken, () => 111);
    expect(first.migratedRooms).toBe(1); // nur roomOk
    expect(first.failedRoomIds).toEqual([roomBroken]); // Status ist unvollständig: roomBroken fehlt

    let progress = await readBackupProgress(store);
    expect(progress.map((p) => p.roomId)).toEqual([roomOk]); // roomBroken NICHT fälschlich als fertig markiert

    // Wiederaufnahme: diesmal klappt roomBroken auch (der "Netzwerkfehler" ist vorbei). roomOk wird NICHT
    // erneut hochgeladen (idempotent) — fetchRoomEventsFailingForBroken wirft nicht mehr.
    const fetchRoomEventsNowWorking = async (roomId: string) => eventsByRoom[roomId]!;
    const second = await migrateRoomsResumable(store, backupApi, [roomOk, roomBroken], fetchRoomEventsNowWorking, () => 222);
    expect(second.migratedRooms).toBe(1); // nur der NEU fertig gewordene roomBroken
    expect(second.uploaded).toBe(1);
    expect(second.failedRoomIds).toEqual([]); // jetzt vollständig

    progress = await readBackupProgress(store);
    expect(progress.map((p) => p.roomId).sort()).toEqual([roomBroken, roomOk].sort()); // beide fertig

    // Der fehlende Raum ist tatsächlich hochgeladen (nicht nur als "fertig" markiert, ohne Inhalt).
    const page = await readRoomBackupPage(backupApi, (await store.getBackupKey())!, roomBroken);
    expect(page.records).toHaveLength(1);
    expect(page.records[0]!.body).toBe("im kaputten Raum");
  });
});

describe("backup.ts: readRoomBackupPage (Vertrag Abschnitt 6 Punkt 3: Sicherung lesen und öffnen)", () => {
  let server: ReturnType<typeof makeFakeServer>;
  let n = 0;
  beforeEach(() => {
    server = makeFakeServer();
    n++;
  });

  it("öffnet alle lesbaren Datensätze; ein manipulierter Datensatz landet in errors statt die Seite abzubrechen", async () => {
    const userId = `@anna${n}:server${n}.example.org`;
    const fetchFn = server.fetchAs(userId);
    await fetchFn("/api/v1/e2e/devices", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ device_id: "d" + n, device_key: "k" + n, display_name: "Anna", account_key: "ak" + n }) });
    const roomId = `!room${n}:server${n}.example.org`;
    const sendRes1 = await fetchFn("/api/v1/rooms/" + encodeURIComponent(roomId) + "/events", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ type: "chat.message.v1", content: { body: "x" }, txn_id: "t1" }) });
    const ev1 = ((await sendRes1.json()) as { event: { event_id: string } }).event.event_id;
    const sendRes2 = await fetchFn("/api/v1/rooms/" + encodeURIComponent(roomId) + "/events", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ type: "chat.message.v1", content: { body: "y" }, txn_id: "t2" }) });
    const ev2 = ((await sendRes2.json()) as { event: { event_id: string } }).event.event_id;

    const key = generateBackupKey();
    const api = createBackupApi(fetchFn);
    const good = await encryptBackupRecord(key, record({ event_id: ev1, room_id: roomId }));
    await api.putRecord(roomId, ev1, good);
    const otherKey = generateBackupKey();
    const bad = await encryptBackupRecord(otherKey, record({ event_id: ev2, room_id: roomId }));
    await api.putRecord(roomId, ev2, bad);

    const page = await readRoomBackupPage(api, key, roomId);
    expect(page.records).toHaveLength(1);
    expect(page.records[0]!.event_id).toBe(ev1);
    expect(page.errors).toHaveLength(1);
    expect(page.errors[0]!.event_id).toBe(ev2);
  });
});
