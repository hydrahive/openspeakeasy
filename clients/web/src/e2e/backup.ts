// Sicherungsdatensätze (Vertrag docs/entwicklung/m2-s5-vertrag.md Abschnitt 3/5): Byte-genaues Format,
// Verschlüsselung/Entschlüsselung, Zugriff auf die Endpunkte 5a–5g, Nachladen nach 3.4 Schritt 3 und das
// Lesen/Öffnen einer gesicherten Raumhistorie (Abschnitt 6 Punkt 2/3). Reine Funktionen wie `pairing.ts`/
// `backupKey.ts` — kein eigener Zustand, der Aufrufer (index.ts später, hier noch nicht verdrahtet:
// Oberfläche ist ein eigener, nachgelagerter Auftrag) hält `DeviceStorage`/`E2EApi` und reicht sie durch.

import { canonicalize } from "./jcs";
import { E2EError } from "./errors";
import { cachedPlaintext } from "./group";
import { generateBackupKey, generateSalt, unwrapWithPassword, wrapWithPassword, type BackupWrap } from "./backupKey";
import type { DeviceStorage } from "./storage";
import type { AttachmentRef } from "../attachments";

// ---- 3.2 Byte-genaues Format des Sicherungsdatensatzes ----

/** Klartext eines Sicherungsdatensatzes (Vertrag 3.2), JCS-kanonisiert vor der Verschlüsselung. Felder
 * ohne Wert (keine Anhänge, kein Faden) fehlen ganz, statt `""`/`[]` zu sein (Vertrag-Beispiel zeigt
 * `attachments` nur, wenn es welche gibt) — `canonicalize` lässt `undefined`-Felder weg. */
export interface BackupRecordPlaintext {
  type: "openspeakeasy.backup_record.v1";
  event_id: string;
  room_id: string;
  sender: string;
  body: string;
  edited: boolean;
  thread_root: string;
  ts: number;
  attachments?: AttachmentRef[];
}

/** AAD-Domänentrenner (Vertrag 3.2): `"openspeakeasy-backup-v1\x00" ‖ room_id ‖ "\x00" ‖ event_id`. */
function backupAad(roomId: string, eventId: string): Uint8Array {
  return new TextEncoder().encode("openspeakeasy-backup-v1\x00" + roomId + "\x00" + eventId);
}

function toArrayBuffer(bytes: Uint8Array): ArrayBuffer {
  return bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength) as ArrayBuffer;
}

async function aesKeyFrom(backupKey: Uint8Array): Promise<CryptoKey> {
  if (backupKey.length !== 32) throw new E2EError("storage", `Sicherungsschlüssel muss 32 Byte sein, nicht ${backupKey.length}.`);
  return crypto.subtle.importKey("raw", toArrayBuffer(backupKey), { name: "AES-GCM" }, false, ["encrypt", "decrypt"]);
}

function toBase64UrlLocal(bytes: Uint8Array): string {
  let binary = "";
  for (let i = 0; i < bytes.length; i++) binary += String.fromCharCode(bytes[i]!);
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

function fromBase64UrlLocal(s: string): Uint8Array {
  const b64 = s.replace(/-/g, "+").replace(/_/g, "/");
  const pad = b64.length % 4 === 0 ? "" : "=".repeat(4 - (b64.length % 4));
  const binary = atob(b64 + pad);
  const out = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) out[i] = binary.charCodeAt(i);
  return out;
}

/** Höchstlänge des Chiffrats (Vertrag 5a: "höchstens 32 KiB"), roh (vor base64url). */
export const MAX_CIPHERTEXT_BYTES = 32 * 1024;

/** Verschlüsselt den Klartext eines Sicherungsdatensatzes (Vertrag 3.2): JCS-Kanonisierung, dann
 * AES-256-GCM mit 12 zufälligen Byte `iv`, AAD bindet an `room_id`/`event_id`. Ausgabe: base64url von
 * `iv (12) ‖ Chiffrat (inkl. 16-Byte-Tag)`, fertig für `POST .../backup/records` (5a/5b). Wirft
 * `E2EError("storage", …)`, wenn das Ergebnis `MAX_CIPHERTEXT_BYTES` überschreitet (Vertrag 5a). */
export async function encryptBackupRecord(backupKey: Uint8Array, record: BackupRecordPlaintext): Promise<string> {
  const key = await aesKeyFrom(backupKey);
  const iv = crypto.getRandomValues(new Uint8Array(12));
  const aad = backupAad(record.room_id, record.event_id);
  const plaintext = canonicalize(record);
  const ct = await crypto.subtle.encrypt({ name: "AES-GCM", iv: toArrayBuffer(iv), additionalData: toArrayBuffer(aad) }, key, toArrayBuffer(plaintext));
  const out = new Uint8Array(iv.length + ct.byteLength);
  out.set(iv, 0);
  out.set(new Uint8Array(ct), iv.length);
  if (out.length > MAX_CIPHERTEXT_BYTES) {
    throw new E2EError("storage", `Sicherungsdatensatz ist ${out.length} Byte, erlaubt sind höchstens ${MAX_CIPHERTEXT_BYTES}.`);
  }
  return toBase64UrlLocal(out);
}

/** Entschlüsselt einen Sicherungsdatensatz (Vertrag 3.2) und prüft danach, dass `event_id`/`room_id` im
 * Klartext mit den erwarteten übereinstimmen ("Zusätzlich prüft der Client nach dem Öffnen … sonst wird
 * der Datensatz verworfen") — bindet zusätzlich zum AAD noch einmal inhaltlich, falls der Server (oder
 * ein künftiger Bug) Metadaten und Chiffrat je auseinanderlaufen ließe. Wirft `E2EError("storage", …)`
 * bei falscher Länge, falschem Schlüssel/AAD (AEAD-Tag passt nicht) oder einem Mismatch nach dem
 * Öffnen — nie eine andere Exception, der Aufrufer (Nachladen/Wiederherstellen) braucht einen
 * durchgängigen Fehlerpfad je Datensatz, ohne die ganze Liste abzubrechen. */
export async function decryptBackupRecord(backupKey: Uint8Array, roomId: string, eventId: string, ciphertextB64: string): Promise<BackupRecordPlaintext> {
  const key = await aesKeyFrom(backupKey);
  let raw: Uint8Array;
  try {
    raw = fromBase64UrlLocal(ciphertextB64);
  } catch {
    throw new E2EError("storage", "Sicherungsdatensatz ist nicht lesbar (ungültiges base64url).");
  }
  if (raw.length < 12 + 16) throw new E2EError("storage", `Sicherungsdatensatz ist zu kurz (${raw.length} Byte).`);
  const iv = raw.slice(0, 12);
  const ct = raw.slice(12);
  const aad = backupAad(roomId, eventId);
  let ptBuf: ArrayBuffer;
  try {
    ptBuf = await crypto.subtle.decrypt({ name: "AES-GCM", iv: toArrayBuffer(iv), additionalData: toArrayBuffer(aad) }, key, toArrayBuffer(ct));
  } catch {
    throw new E2EError("storage", "Sicherungsdatensatz konnte nicht entschlüsselt werden.");
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(new TextDecoder().decode(ptBuf));
  } catch {
    throw new E2EError("storage", "Sicherungsdatensatz enthält kein gültiges JSON.");
  }
  if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) {
    throw new E2EError("storage", "Sicherungsdatensatz hat eine ungültige Form.");
  }
  const record = parsed as BackupRecordPlaintext;
  if (record.event_id !== eventId || record.room_id !== roomId) {
    throw new E2EError("storage", "Sicherungsdatensatz gehört nicht zu dieser event_id/diesem Raum (Mismatch nach dem Öffnen).");
  }
  return record;
}

// ---- 5. API-Zugriff (5a–5g) ----
//
// Eigene kleine Fetch-Hülle statt der aus `../api.ts`, wie `e2e/api.ts` (Vertrag: dieser Ordner bleibt
// unabhängig testbar gegen eine gemockte `fetch`-Funktion, kein Abhängigkeit zum Rest des Clients).

export interface ServerBackupWrap {
  salt?: string; // base64url, 16 Byte, nur kind="password"
  wrapped: string; // base64url, 60 Byte
  kdf_m?: number;
  kdf_t?: number;
  kdf_p?: number;
  updated_at: string;
}

export interface BackupRecordRow {
  event_id: string;
  room_id: string;
  /** seq des zugrundeliegenden Ereignisses (5d, Nachtrag): Grundlage für das Weiterblättern über before_seq. */
  seq: number;
  ciphertext: string; // base64url
}

/** `410 wrap_stale` (Vertrag 4c): die Einpackung existiert, ist aber seit einem Admin-Passwort-Reset
 * veraltet. Trägt trotzdem `salt`/`wrapped`/`kdf_*` (Vertrag: "Die Antwort 410 enthält dafür trotzdem
 * salt, wrapped und die kdf_*-Parameter"), damit der Aufrufer "kennst du dein ALTES Passwort noch?"
 * anbieten kann, ohne einen zweiten Abruf zu brauchen. */
export class BackupWrapStaleError extends Error {
  constructor(public wrap: ServerBackupWrap) {
    super("wrap_stale: die Einpackung ist seit einem Admin-Passwort-Reset veraltet.");
    this.name = "BackupWrapStaleError";
  }
}

/** `409 wrap_exists` (Vertrag 5f/3.4 Schritt 2): ein anderes Gerät war mit `create_only` schneller. */
export class BackupWrapExistsError extends Error {
  constructor() {
    super("wrap_exists: für dieses Konto gibt es schon eine Einpackung.");
    this.name = "BackupWrapExistsError";
  }
}

/** `409 target_deleted` (Vertrag 5a/3.3): das Ereignis wurde zwischenzeitlich gelöscht, kein Anlegen mehr möglich. */
export class BackupTargetDeletedError extends Error {
  constructor() {
    super("target_deleted: die Nachricht wurde gelöscht, kein Sicherungsdatensatz mehr möglich.");
    this.name = "BackupTargetDeletedError";
  }
}

/** `404 not_found` bei 5e (Vertrag: "es gibt keine dieser Art" — kein Fehlerfall im eigentlichen Sinn,
 * sondern das Signal "noch keine Einpackung dieser Art", `getWrap` fängt das selbst ab und liefert
 * `undefined`; exportiert nur, weil `call`/`callStatus` ihn als Zwischenschritt braucht). */
class BackupWrapNotFoundError extends Error {
  constructor() {
    super("not_found: keine Einpackung dieser Art.");
    this.name = "BackupWrapNotFoundError";
  }
}

/** Sicherheitsreview Befund C3: `PUT …/wrap` und `DELETE …/wrap?kind=recovery` verlangen jetzt
 * `current_password` im Rumpf (dasselbe Muster wie `POST /api/v1/password`: `400 invalid_input` mit
 * `field: "current_password"`, Nachricht "Das aktuelle Passwort ist falsch.", `internal/accounts/
 * accounts.go` `ChangePassword`). Eigener Fehlertyp, damit die Oberfläche gezielt eine Feldmeldung am
 * Passwortfeld zeigen kann statt eines allgemeinen Fehlers. */
export class WrongCurrentPasswordError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "WrongCurrentPasswordError";
  }
}

interface ApiErrorBody {
  error: { code: string; message: string; field?: string };
}

/** Wie `call`, liefert aber zusätzlich den HTTP-Statuscode (gebraucht für 5a: 200 "ersetzt" vs. 201
 * "neu angelegt" unterscheidet sich NUR am Statuscode, nicht am Antwortkörper, Vertrag 5a). */
async function callStatus<T>(fetchFn: typeof fetch, method: string, path: string, body?: unknown): Promise<{ status: number; data: T }> {
  let res: Response;
  try {
    res = await fetchFn(path, {
      method,
      credentials: "same-origin",
      headers: body === undefined ? undefined : { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new E2EError("server", "Der Server ist nicht erreichbar.");
  }
  let data: unknown = null;
  try {
    data = await res.json();
  } catch {
    /* keine JSON-Antwort, z. B. bei 204 */
  }
  if (!res.ok) {
    const errCode = (data as ApiErrorBody | null)?.error.code;
    // Nur beim Pfad .../backup/wrap bedeutet 404 "keine Einpackung dieser Art" (Vertrag 5e) — bei 5a/5b/5d
    // bedeutet 404 "Ereignis unbekannt/nicht lesbar" (Vertrag 5a), ein echter Fehler, kein "undefined"-Fall.
    if (res.status === 404 && errCode === "not_found" && path.includes("/backup/wrap")) throw new BackupWrapNotFoundError();
    if (res.status === 410 && errCode === "wrap_stale") throw new BackupWrapStaleError(data as ServerBackupWrap);
    if (res.status === 409 && errCode === "wrap_exists") throw new BackupWrapExistsError();
    if (res.status === 409 && errCode === "target_deleted") throw new BackupTargetDeletedError();
    // C3: 400 invalid_input mit field="current_password" NUR bei PUT/DELETE .../backup/wrap (das falsche
    // current_password beim Ändern/Löschen der Einpackung) — bei anderen Endpunkten dieses Moduls käme
    // dasselbe Feld nie vor, der Pfad-Filter verhindert eine falsche Zuordnung bei einem anderen 400.
    // Server (PR sec-backend): falsches Passwort → 403 password_mismatch; fehlendes → 400 mit field.
    if (res.status === 403 && errCode === "password_mismatch" && path.includes("/backup/wrap")) {
      throw new WrongCurrentPasswordError((data as ApiErrorBody).error.message);
    }
    if (res.status === 400 && errCode === "invalid_input" && (data as ApiErrorBody | null)?.error.field === "current_password" && path.includes("/backup/wrap")) {
      throw new WrongCurrentPasswordError((data as ApiErrorBody).error.message);
    }
    const message = (data as ApiErrorBody | null)?.error.message ?? `Unerwartete Antwort des Servers (${res.status}).`;
    throw new E2EError("server", message);
  }
  return { status: res.status, data: data as T };
}

async function call<T>(fetchFn: typeof fetch, method: string, path: string, body?: unknown): Promise<T> {
  return (await callStatus<T>(fetchFn, method, path, body)).data;
}

export interface BackupApi {
  /** 5a: Datensatz anlegen/ersetzen (Upsert über `(user_id, event_id)`). */
  putRecord(roomId: string, eventId: string, ciphertext: string): Promise<{ created: boolean }>;
  /** 5b: Massen-Anlage, höchstens 200 je Anfrage (Vertrag: "wie KeyPackages S1 Endpunkt 2"). */
  putRecordsBatch(records: { event_id: string; room_id: string; ciphertext: string }[]): Promise<{ created: number; replaced: number; errors: { event_id: string; code: string }[] }>;
  /** 5c: Datensatz löschen, idempotent. */
  deleteRecord(eventId: string): Promise<void>;
  /** 5d: Sicherung eines Raums lesen, älteste zuerst. */
  getRecords(roomId: string, opts?: { beforeSeq?: number; limit?: number }): Promise<{ records: BackupRecordRow[]; hasMore: boolean }>;
  /** 5e: Einpackung lesen. `undefined`, wenn es keine dieser Art gibt (404). Wirft `BackupWrapStaleError` (410, nur password). */
  getWrap(kind: "password" | "recovery"): Promise<ServerBackupWrap | undefined>;
  /** 5f: Einpackung schreiben. Wirft `BackupWrapExistsError` bei `create_only: true` und vorhandener
   * Einpackung (409). Sicherheitsreview Befund C3: `currentPassword` ist PFLICHT außer beim allerersten
   * Anlegen (`createOnly: true`, Vertrag 3.4 Schritt 2 — zu diesem Zeitpunkt hat das Konto noch gar keine
   * Einpackung, "aktuelles Passwort" wäre dort sinnlos verlangt; der Server prüft das serverseitig nicht
   * anders, aber `ensureBackupKey` unten ruft `createOnly` nur im Erstkontakt auf, wo das Passwort ohnehin
   * gerade im Speicher ist und mitgeschickt wird). Wirft `WrongCurrentPasswordError` bei falschem Passwort. */
  putWrap(req: { kind: "password" | "recovery"; salt?: string; wrapped: string; kdfM?: number; kdfT?: number; kdfP?: number; createOnly?: boolean; currentPassword: string }): Promise<void>;
  /** 5g: Wiederherstellungsschlüssel-Einpackung löschen (nur `kind="recovery"`), idempotent. Wirft
   * `WrongCurrentPasswordError` bei falschem Passwort (Befund C3). */
  deleteRecoveryWrap(currentPassword: string): Promise<void>;
}

/** Baut die API-Funktionen für 5a–5g gegen eine beliebige `fetch`-Funktion (Muster `e2e/api.ts`s
 * `createE2EApi`). Die Endpunkte selbst entstehen parallel im Backend-Auftrag — gegen den Server getestet
 * wird hier über `fakeServer.ts` (dieser Auftrag erweitert ihn), nicht gegen einen echten Server. */
export function createBackupApi(fetchFn: typeof fetch): BackupApi {
  return {
    async putRecord(roomId, eventId, ciphertext) {
      const { status } = await callStatus<unknown>(fetchFn, "POST", "/api/v1/e2e/backup/records", { event_id: eventId, room_id: roomId, ciphertext });
      return { created: status === 201 }; // Vertrag 5a: "Antwort: 201 (neu) oder 200 (ersetzt)"
    },
    async putRecordsBatch(records) {
      if (records.length > 200) throw new E2EError("storage", `Höchstens 200 Datensätze je Anfrage, nicht ${records.length}.`);
      return call(fetchFn, "POST", "/api/v1/e2e/backup/records/batch", { records });
    },
    async deleteRecord(eventId) {
      await call<void>(fetchFn, "DELETE", `/api/v1/e2e/backup/records/${encodeURIComponent(eventId)}`);
    },
    async getRecords(roomId, opts) {
      const params = new URLSearchParams({ room_id: roomId });
      if (opts?.beforeSeq !== undefined) params.set("before_seq", String(opts.beforeSeq));
      if (opts?.limit !== undefined) params.set("limit", String(opts.limit));
      const res = await call<{ records: BackupRecordRow[]; has_more: boolean }>(fetchFn, "GET", `/api/v1/e2e/backup/records?${params.toString()}`);
      return { records: res.records, hasMore: res.has_more };
    },
    async getWrap(kind) {
      try {
        return await call<ServerBackupWrap>(fetchFn, "GET", `/api/v1/e2e/backup/wrap?kind=${kind}`);
      } catch (e) {
        if (e instanceof BackupWrapNotFoundError) return undefined;
        throw e;
      }
    },
    async putWrap(req) {
      await call<void>(fetchFn, "PUT", "/api/v1/e2e/backup/wrap", {
        kind: req.kind,
        salt: req.salt,
        wrapped: req.wrapped,
        kdf_m: req.kdfM,
        kdf_t: req.kdfT,
        kdf_p: req.kdfP,
        create_only: req.createOnly ?? false,
        current_password: req.currentPassword,
      });
    },
    async deleteRecoveryWrap(currentPassword) {
      await call<void>(fetchFn, "DELETE", "/api/v1/e2e/backup/wrap?kind=recovery", { current_password: currentPassword });
    },
  };
}

// ---- Umwandlung Server-Einpackung (base64url-Felder) <-> BackupWrap (Bytes), für backupKey.ts ----

function serverWrapToBackupWrap(wrap: ServerBackupWrap): BackupWrap {
  return {
    kind: wrap.salt !== undefined ? "password" : "recovery",
    salt: wrap.salt !== undefined ? fromBase64UrlLocal(wrap.salt) : undefined,
    wrapped: fromBase64UrlLocal(wrap.wrapped),
    kdfM: wrap.kdf_m,
    kdfT: wrap.kdf_t,
    kdfP: wrap.kdf_p,
  };
}

function backupWrapToPutRequest(wrap: BackupWrap, createOnly: boolean, currentPassword: string): Parameters<BackupApi["putWrap"]>[0] {
  return {
    kind: wrap.kind,
    salt: wrap.salt ? toBase64UrlLocal(wrap.salt) : undefined,
    wrapped: toBase64UrlLocal(wrap.wrapped),
    kdfM: wrap.kdfM,
    kdfT: wrap.kdfT,
    kdfP: wrap.kdfP,
    createOnly,
    currentPassword,
  };
}

// ---- 3.4 Erstkontakt eines Geräts mit S5 (Migration am laufenden Konto) ----

/**
 * Vertrag 3.4 Schritte 1–2: Holt den Sicherungsschlüssel dieses Kontos, falls dieses Gerät ihn noch nicht
 * lokal hat (`store.getBackupKey()` leer). Hat das Gerät ihn schon, wird nichts getan (idempotent,
 * kein Netzwerkzugriff). Reihenfolge wie im Vertrag: 1. vorhandene `password`-Einpackung öffnen; 2. gibt es
 * keine, einen neuen Schlüssel erzeugen und NUR ANLEGEND speichern (`create_only`); verliert dieses Gerät
 * den Wettlauf (`BackupWrapExistsError`), macht es mit Schritt 1 weiter. "Erst nach erfolgreichem Anlegen
 * oder Übernehmen wird gesichert" — der Aufrufer darf `backup_key` erst NACH dieser Funktion fürs Sichern
 * benutzen. Speichert den Schlüssel in `store` (Name `backup_key`, wie jedes andere Geheimnis aus S1).
 * Lässt `BackupWrapStaleError` unverändert durch (Vertrag 4c: Aufrufer bietet "altes Passwort?" an).
 */
export async function ensureBackupKey(store: DeviceStorage, api: BackupApi, password: string): Promise<Uint8Array> {
  const existing = await store.getBackupKey();
  if (existing) return existing;

  const wrap = await api.getWrap("password"); // wirft BackupWrapStaleError unverändert weiter (4c)
  if (wrap) {
    const backupKey = await unwrapWithPassword(password, serverWrapToBackupWrap(wrap));
    await store.putBackupKey(new Uint8Array(backupKey));
    return backupKey;
  }

  const newKey = generateBackupKey();
  const salt = generateSalt();
  const newWrap = await wrapWithPassword(password, salt, newKey);
  try {
    // C3: current_password ist hier formal dasselbe Login-Passwort, mit dem gerade erst erfolgreich
    // angemeldet wurde — der Server verlangt es trotzdem konsequent bei JEDEM PUT .../wrap (kein
    // Sonderfall nur für create_only, siehe BackupApi.putWrap-Doku oben).
    await api.putWrap(backupWrapToPutRequest(newWrap, true, password));
  } catch (e) {
    if (!(e instanceof BackupWrapExistsError)) throw e;
    // Ein anderes Gerät war schneller (Vertrag: "verwirft es seinen Schlüssel und macht mit Schritt 1 weiter").
    const raceWrap = await api.getWrap("password");
    if (!raceWrap) throw new E2EError("server", "wrap_exists, aber keine Einpackung lesbar (unerwarteter Wettlauf-Zustand).");
    const backupKey = await unwrapWithPassword(password, serverWrapToBackupWrap(raceWrap));
    await store.putBackupKey(new Uint8Array(backupKey));
    return backupKey;
  }
  await store.putBackupKey(new Uint8Array(newKey));
  return newKey;
}

/** Minimale Teilmenge eines `WireEvent` (`../api.ts`), die das Nachladen braucht (Vertrag 3.4 Schritt 3) —
 * ein eigener, kleinerer Typ statt des Imports von `../api.ts`, damit `backup.ts` wie `pairing.ts`/
 * `group.ts` ohne den übrigen Client testbar bleibt (nur dieser Ordner kennt das volle `WireEvent`). */
export interface BackupSourceEvent {
  event_id: string;
  room_id: string;
  seq: number;
  sender: string;
  type: string;
  content: Record<string, unknown>;
  enc: string;
  thread_root: string;
  target: string;
  ts: number;
}

/**
 * Vertrag 3.4 Schritt 3: "Danach lädt das Gerät NACH, was es lokal schon entschlüsselt hat." Durchläuft
 * `events` (muss nach `seq` aufsteigend sortiert sein, wie beim normalen Verlauf) EINES Raums, sucht für
 * jedes `chat.message.v1`/`chat.edit.v1` mit `enc="mls"` den lokalen Klartext-Zwischenspeicher
 * (`group.ts`, `pt:<SHA-256 des Chiffrats>` — "Es entschlüsselt nichts neu"), baut daraus die
 * Sicherungsdatensätze (jüngster `body` nach allen im Zwischenspeicher gefundenen Bearbeitungen, wie
 * `timeline.ts`s `derive`) und sichert die Treffer über `putRecordsBatch` (5b, höchstens 200 je Anfrage).
 * Liefert, wie viele Datensätze hochgeladen wurden und für welche `event_id`s kein Treffer im
 * Zwischenspeicher lag (nicht von diesem Gerät gelesen — kein Fehler, nur zur Diagnose).
 */
export async function migrateRoomFromCache(store: DeviceStorage, api: BackupApi, roomId: string, events: readonly BackupSourceEvent[]): Promise<{ uploaded: number; createdRecords: number; replacedRecords: number; notCached: string[] }> {
  const records = new Map<string, BackupRecordPlaintext>();
  const notCached: string[] = [];

  for (const e of events) {
    if (e.enc !== "mls") continue;
    const ciphertext = e.content.ciphertext;
    if (typeof ciphertext !== "string") continue;
    const cached = await cachedPlaintext(store, ciphertext);
    if (!cached) {
      if (e.type === "chat.message.v1") notCached.push(e.event_id);
      continue;
    }
    let parsed: unknown;
    try {
      parsed = JSON.parse(new TextDecoder().decode(cached));
    } catch {
      continue;
    }
    if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) continue;
    const content = parsed as Record<string, unknown>;

    if (e.type === "chat.message.v1") {
      const attachments = Array.isArray(content.attachments) ? (content.attachments as AttachmentRef[]) : undefined;
      records.set(e.event_id, {
        type: "openspeakeasy.backup_record.v1",
        event_id: e.event_id,
        room_id: roomId,
        sender: e.sender,
        body: typeof content.body === "string" ? content.body : "",
        edited: false,
        thread_root: e.thread_root,
        ts: e.ts,
        ...(attachments && attachments.length > 0 ? { attachments } : {}),
      });
    } else if (e.type === "chat.edit.v1") {
      const target = records.get(e.target);
      if (target && target.sender === e.sender) {
        target.body = typeof content.body === "string" ? content.body : "";
        target.edited = true;
      }
    }
  }

  const toUpload = [...records.values()];
  let created = 0;
  let replaced = 0;
  const CHUNK = 200;
  for (let i = 0; i < toUpload.length; i += CHUNK) {
    const chunk = toUpload.slice(i, i + CHUNK);
    const encoded = await Promise.all(chunk.map(async (r) => ({ event_id: r.event_id, room_id: r.room_id, ciphertext: await encryptBackupRecordWithStoredKey(store, r) })));
    const res = await api.putRecordsBatch(encoded);
    created += res.created;
    replaced += res.replaced;
  }
  return { uploaded: toUpload.length, createdRecords: created, replacedRecords: replaced, notCached };
}

/** Holt `backup_key` aus `store` und verschlüsselt `record` damit (Vertrag 3.2). Wirft `E2EError("storage", …)`,
 * wenn dieses Gerät (noch) keinen Sicherungsschlüssel hat — darf laut Vertrag 3.4 nie vor `ensureBackupKey`
 * aufgerufen werden. */
async function encryptBackupRecordWithStoredKey(store: DeviceStorage, record: BackupRecordPlaintext): Promise<string> {
  const backupKey = await store.getBackupKey();
  if (!backupKey) throw new E2EError("storage", "Dieses Gerät hat (noch) keinen Sicherungsschlüssel (ensureBackupKey zuerst aufrufen).");
  return encryptBackupRecord(backupKey, record);
}

// ---- Sicherheitsreview Befund C7 ("Ehrlicher Sicherungsstatus") ----
//
// Bisher hieß "Dein Verlauf ist gesichert" nur: Es gibt einen lokalen backup_key. Scheitert das Nachladen
// EINES Raums (z. B. Netzwerkfehler mitten im Durchlauf), kehrt `setupBackup` beim nächsten Aufruf sofort
// zurück (`store.getBackupKey()` ist ja schon gesetzt) — der fehlgeschlagene Raum wird NIE nachgeholt,
// ohne dass irgendwo sichtbar wäre, dass überhaupt etwas fehlgeschlagen ist. Diese Sektion hält den
// Fortschritt JE RAUM im Gerätespeicher fest (meta-Store, unverschlüsselt wie Versionen/Gerätekennungen
// — Raum-IDs sind kein Geheimnis, sie stehen im Protokoll ohnehin offen) und macht fehlende Räume beim
// nächsten Aufruf idempotent fertig, ohne schon fertige erneut hochzuladen.

const BACKUP_PROGRESS_META_KEY = "backup_progress";

/** Eine Zeile Fortschritt je Raum (Befund C7: "Raum fertig, Zeitpunkt"). `doneAt` ist der `tick()`/
 * `Date.now()`-Wert des AUFRUFERS (dieses Modul kennt keine Uhr, der Aufrufer reicht sie durch die
 * Default-Funktion `() => Date.now()` unten) — nur zur Anzeige ("zuletzt am …"), keine Ordnungsfunktion
 * innerhalb dieses Moduls selbst. */
export interface BackupRoomProgress {
  roomId: string;
  doneAt: number;
}

/** Liefert den gespeicherten Fortschritt (Vorgabe: leere Liste, kein Fehler — ein Gerät von vor C7 hat
 * noch keinen Eintrag). Exportiert für `index.ts`s `backupStatus()` (Befund C7, drei Zustände dort
 * dokumentiert — `BackupStatus` selbst lebt in `index.ts`, nicht hier, damit es nur EINE Definition gibt). */
export async function readBackupProgress(store: DeviceStorage): Promise<BackupRoomProgress[]> {
  return (await store.getMeta<BackupRoomProgress[]>(BACKUP_PROGRESS_META_KEY)) ?? [];
}

async function markRoomDone(store: DeviceStorage, roomId: string, now: number): Promise<void> {
  const progress = await readBackupProgress(store);
  const existing = progress.find((p) => p.roomId === roomId);
  if (existing) existing.doneAt = now;
  else progress.push({ roomId, doneAt: now });
  await store.putMeta(BACKUP_PROGRESS_META_KEY, progress);
}

/** Vertrag-übergreifende Kernfunktion für `setupBackup`/`resumeBackup` (Befund C7): Migriert genau die
 * Räume aus `roomIds`, die laut dem gespeicherten Fortschritt noch NICHT fertig sind (idempotent — ein
 * schon fertiger Raum wird nie erneut hochgeladen, außer der Aufrufer löscht den Fortschritt). Ein
 * fehlschlagender Raum (Netzwerkfehler, Server-Fehler) wird protokolliert und ÜBERSPRUNGEN, nicht
 * geworfen — die anderen Räume laufen weiter, der fehlgeschlagene bleibt beim nächsten Aufruf "pending"
 * (kein stilles Verschlucken: der Aufrufer bekommt `failedRoomIds` zurück). */
export async function migrateRoomsResumable(
  store: DeviceStorage,
  api: BackupApi,
  roomIds: readonly string[],
  fetchRoomEvents: (roomId: string) => Promise<readonly BackupSourceEvent[]>,
  now: () => number,
): Promise<{ migratedRooms: number; uploaded: number; failedRoomIds: string[] }> {
  const progress = await readBackupProgress(store);
  const done = new Set(progress.map((p) => p.roomId));
  const pending = roomIds.filter((id) => !done.has(id));

  let migratedRooms = 0;
  let uploaded = 0;
  const failedRoomIds: string[] = [];
  for (const roomId of pending) {
    try {
      const events = await fetchRoomEvents(roomId);
      const result = await migrateRoomFromCache(store, api, roomId, events);
      if (result.uploaded > 0) migratedRooms++;
      uploaded += result.uploaded;
      await markRoomDone(store, roomId, now());
    } catch (e) {
      // C7: "fehlende Räume … idempotent fertig machen" — ein Fehler bei EINEM Raum darf die anderen
      // nicht aufhalten UND darf diesen Raum nicht fälschlich als "fertig" markieren (kein markRoomDone).
      console.warn(`Verlaufssicherung für Raum ${roomId} fehlgeschlagen (wird beim nächsten Versuch nachgeholt):`, e);
      failedRoomIds.push(roomId);
    }
  }
  return { migratedRooms, uploaded, failedRoomIds };
}

// ---- Abschnitt 6 Punkt 3: Sicherung eines Raums lesen und öffnen ----

/** Eine Seite gelesener UND geöffneter Sicherungsdatensätze eines Raums (Vertrag 5d + 3.2 Öffnen).
 * Datensätze, die sich nicht entschlüsseln lassen (falscher Schlüssel, manipuliert, Mismatch nach dem
 * Öffnen), landen in `errors` statt die ganze Seite abzubrechen — ein einzelner kaputter Datensatz darf
 * nicht den restlichen wiederhergestellten Verlauf verschlucken. */
export interface OpenedBackupPage {
  records: BackupRecordPlaintext[];
  errors: { event_id: string; error: unknown }[];
  hasMore: boolean;
  /** `before_seq` für die nächste (ältere) Seite: kleinste seq dieser Seite; `undefined`, wenn sie leer ist. */
  nextBeforeSeq: number | undefined;
}

/**
 * Liest EINE Seite der Sicherung eines Raums (5d) und öffnet jeden Datensatz sofort mit `backupKey`
 * (Abschnitt 6 Punkt 3: "Es lädt die Sicherung aller Räume … und zeigt sofort auch den Verlauf von vor
 * der Kopplung"). Weitere (ältere) Seiten holt der Aufrufer mit
 * `opts.beforeSeq = nextBeforeSeq`, solange `hasMore` gilt.
 */
export async function readRoomBackupPage(api: BackupApi, backupKey: Uint8Array, roomId: string, opts?: { beforeSeq?: number; limit?: number }): Promise<OpenedBackupPage> {
  const page = await api.getRecords(roomId, opts);
  const records: BackupRecordPlaintext[] = [];
  const errors: { event_id: string; error: unknown }[] = [];
  for (const row of page.records) {
    try {
      records.push(await decryptBackupRecord(backupKey, row.room_id, row.event_id, row.ciphertext));
    } catch (e) {
      errors.push({ event_id: row.event_id, error: e });
    }
  }
  const seqs = page.records.map((r) => r.seq).filter((n) => typeof n === "number");
  return { records, errors, hasMore: page.hasMore, nextBeforeSeq: seqs.length > 0 ? Math.min(...seqs) : undefined };
}
