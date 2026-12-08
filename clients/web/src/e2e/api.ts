// Zugriff auf die 5 E2E-Endpunkte des Vertrags (Abschnitt „HTTP-Endpunkte“). Eigene kleine Fetch-Hülle statt
// der aus ../api.ts: Dieser Ordner soll ohne Mehraufwand gegen eine gemockte `fetch`-Funktion in Tests laufen
// (siehe `createE2E(api: { fetch: typeof fetch })` in der Vertragsschnittstelle, index.ts) und bleibt so
// unabhängig vom Rest des Clients.

import { E2EError } from "./errors";

export interface ApiErrorBody {
  error: { code: string; message: string; field?: string };
}

/** Fehler eines E2E-Endpunkts: bildet den Server-Fehlercode nach `E2EError.code` ab, Rest als "server". */
function toE2EError(status: number, body: ApiErrorBody | null): E2EError {
  const code = body?.error.code;
  const message = body?.error.message ?? `Unerwartete Antwort des Servers (${status}).`;
  if (code === "unknown_device" || code === "device_required" || code === "device_not_found") return new E2EError("unknown_device", message);
  if (code === "key_mismatch" || code === "wrong_ciphersuite" || code === "invalid_key_package") return new E2EError("key_mismatch", message);
  if (code === "account_key_mismatch") return new E2EError("account_key_changed", message);
  if (code === "bad_signature") return new E2EError("bad_signature", message);
  return new E2EError("server", message);
}

/** `404 pairing_not_found` (Vertrag M2 S6 Endpunkt 2c): fremdes Konto oder falscher Code. Eigener Typ
 * (statt generisch "server"), damit `lookupPairing` (index.ts) gezielt eine verständliche Meldung zeigen
 * kann, ohne den Fehlertext des Servers zu parsen. */
export class PairingNotFoundError extends Error {
  constructor() {
    super("pairing_not_found: kein offener Kopplungscode für dieses Konto.");
    this.name = "PairingNotFoundError";
  }
}

/** `429 rate_limited` (Vertrag M2 S6 Endpunkt 2c): mehr als 5 Fehlversuche je Konto in 10 Minuten. */
export class PairingRateLimitedError extends Error {
  constructor() {
    super("rate_limited: zu viele Fehlversuche beim Code, bitte kurz warten.");
    this.name = "PairingRateLimitedError";
  }
}

/** `409 pairing_closed` (Vertrag M2 S6 Endpunkt 2d): die Anfrage ist abgelaufen oder schon erledigt. */
export class PairingClosedError extends Error {
  constructor() {
    super("pairing_closed: die Kopplungsanfrage ist abgelaufen oder schon erledigt.");
    this.name = "PairingClosedError";
  }
}

/** `409 version_conflict` (Vertrag M2 S6 Abschnitt 4): ein anderes Gerät hat gleichzeitig eine neue
 * Geräteliste geschrieben. Der Aufrufer (index.ts: `approvePairing`/`revokeDevice`) liest die Liste neu,
 * baut erneut und versucht genau einmal wieder (wie S3 bei `epoch_conflict`). */
export class DeviceListVersionConflictError extends Error {
  constructor() {
    super("version_conflict: die Geräteliste wurde zwischenzeitlich von einem anderen Gerät geändert.");
    this.name = "DeviceListVersionConflictError";
  }
}

/** `404 no_device_list` (noch keine Geräteliste für dieses Konto): kein Server-Fehler im eigentlichen
 * Sinn, sondern das Signal "dieses Konto hat noch keinen Kontoschlüssel" (M2 S6 Vertrag Abschnitt 1/
 * Endpunkt 2a). `index.ts`s `init()` fragt das VOR der eigenen Geräteregistrierung ab, um zu wissen, ob es
 * selbst einen Kontoschlüssel erzeugen darf (erstes Gerät) oder MUSS weglassen (weiteres Gerät, Vertrag:
 * "account_key jetzt weggelassen werden MUSS, wenn das Konto schon einen hat"). */
export class NoDeviceListError extends Error {
  constructor() {
    super("no_device_list: für dieses Konto gibt es noch keine Geräteliste.");
    this.name = "NoDeviceListError";
  }
}

/** `409 epoch_conflict` (Vertrag M2 S2 Abschnitt 2/3): trägt die jetzt gültige `current_epoch`, damit der
 * Aufrufer (group.ts) fehlende Commits nachholen und neu versuchen kann, statt wie jeder andere Fehler
 * einfach als `E2EError("server", …)` zu scheitern. */
export class EpochConflictError extends Error {
  constructor(public currentEpoch: number) {
    super(`epoch_conflict: aktuelle Epoche ist ${currentEpoch}`);
    this.name = "EpochConflictError";
  }
}

/** `409 membership_pending` (Vertrag M2 S3 Abschnitt 3): der Server lehnt `chat.*` mit `enc="mls"` ab,
 * solange die letzte Entfernung in diesem Raum noch nicht durch einen Commit quittiert ist. Eigener Typ
 * (statt generisch "server"), damit der Aufrufer (mlsRoom.ts, Teil B) gezielt heilen und erneut senden
 * kann, statt den Fehler nur anzuzeigen. */
export class MembershipPendingError extends Error {
  constructor() {
    super("membership_pending: eine Entfernung in diesem Raum ist noch nicht quittiert.");
    this.name = "MembershipPendingError";
  }
}

async function call<T>(fetchFn: typeof fetch, method: string, path: string, body?: unknown): Promise<T> {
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
    // 409 epoch_conflict (Vertrag M2 S2 Abschnitt 2/3): current_epoch steht neben error auf oberster Ebene.
    if (res.status === 409 && data && typeof (data as Record<string, unknown>).current_epoch === "number") {
      throw new EpochConflictError((data as { current_epoch: number }).current_epoch);
    }
    // 409 membership_pending (Vertrag M2 S3 Abschnitt 3): nur beim Senden von chat.*, kein current_epoch.
    if (res.status === 409 && (data as ApiErrorBody | null)?.error.code === "membership_pending") {
      throw new MembershipPendingError();
    }
    // M2 S6: eigene Fehlertypen für die Kopplungs-/Geräteliste-Endpunkte (2c/2d, Abschnitt 4), damit der
    // Aufrufer (index.ts) gezielt reagieren kann (neu lesen+versuchen bei version_conflict, verständliche
    // Meldung bei pairing_not_found/rate_limited/pairing_closed), statt jeden Fehler gleich zu behandeln.
    const errCode = (data as ApiErrorBody | null)?.error.code;
    if (res.status === 404 && errCode === "pairing_not_found") throw new PairingNotFoundError();
    if (res.status === 429 && errCode === "rate_limited") throw new PairingRateLimitedError();
    if (res.status === 409 && errCode === "pairing_closed") throw new PairingClosedError();
    if (res.status === 409 && errCode === "version_conflict") throw new DeviceListVersionConflictError();
    if (res.status === 404 && errCode === "no_device_list") throw new NoDeviceListError();
    throw toE2EError(res.status, data as ApiErrorBody | null);
  }
  return data as T;
}

// ---- 1. Gerät registrieren (M2 S6 Endpunkt 2a: account_key jetzt WEGLASSEN, wenn das Konto schon einen
// hat; Antwort bekommt zusätzlich account_key_set) ----
export interface RegisterDeviceRequest {
  device_id: string;
  device_key: string;
  display_name: string;
  account_key?: string;
}
export interface RegisterDeviceResponse {
  device_id: string;
  created_at: string;
  /** M2 S6 Endpunkt 2a: `true`, wenn das Konto schon einen Kontoschlüssel hat (dieses Gerät registriert
   * sich dann OHNE eigenen, siehe index.ts `init` bei vorhandenem Kontoschlüssel — Ergebnis `{paired:false}`). */
  account_key_set: boolean;
}

// ---- 1b. Gerät an die aktuelle Sitzung binden (Nachtrag: nach erneutem Anmelden) ----
export interface BindChallengeResponse {
  challenge: string;
}
export interface BindDeviceRequest {
  challenge: string;
  signature: string;
}

// ---- 2. KeyPackages hochladen ----
export interface UploadKeyPackagesRequest {
  key_packages: string[];
  last_resort?: string;
}
export interface UploadKeyPackagesResponse {
  stored: number;
  available: number;
}

// ---- 3. Je Gerät eines Kontos ein KeyPackage abholen ----
export interface ClaimKeyPackagesResponse {
  device_list_version: number;
  key_packages: { device_id: string; key_package: string; last_resort: boolean }[];
  missing: string[];
}

// ---- 4. Geräteliste lesen ----
export interface GetDeviceListResponse {
  user_id: string;
  account_key: string;
  version: number;
  list: string;
  signature: string;
  updated_at: string;
}

// ---- 5. Geräteliste schreiben ----
export interface PutDeviceListRequest {
  version: number;
  list: string;
  signature: string;
}
export interface PutDeviceListResponse {
  version: number;
}

// ---- 6. Commit (+ Welcomes) an eine Gruppe senden (M2 S2 Abschnitt 2, M2 S3 Abschnitt 3: acks_member_seq) ----
export interface SendMLSCommitRequest {
  epoch: number;
  commit: string;
  welcomes: { device_id: string; welcome: string }[];
  /** Nur bei einem Remove-Commit gesetzt (M2 S3 Abschnitt 3): die `seq` des `room.member.v1`-Ereignisses
   * (`change: "removed"`), das dieser Commit quittiert — bei mehreren entfernten Konten die höchste. */
  acks_member_seq?: number;
}
export interface SendMLSCommitResponse {
  epoch: number;
}

// ---- 7. Welcomes abholen, mit und ohne Raumbezug (M2 S2 Abschnitt 2) ----
export interface RoomWelcome {
  epoch: number;
  welcome: string;
}
export interface GlobalWelcome extends RoomWelcome {
  room_id: string;
}

// ==== M2 Scheibe 6 (Kern): mehrere Geräte je Konto, Vertrag docs/entwicklung/m2-s6-vertrag.md ====

// ---- Endpunkt 2b: Kopplungsanfrage stellen (auf N) ----
export interface StartPairingRequest {
  device_id: string;
  /** X25519 öffentlich, 32 Byte, base64url (Vertrag Abschnitt 3: `pairing_key`). */
  pairing_key: string;
}
export interface StartPairingResponse {
  /** 6 Ziffern, Leerzeichen wie vom Server geliefert (Vertrag Beispiel: "483 921"). */
  code: string;
  expires_at: string;
  /** ABWEICHUNG vom Vertragstext (siehe Bericht Teil A): Der Vertrag beschreibt für 2b nur `code`/
   * `expires_at`, aber Endpunkt 2e (`GET /api/v1/e2e/pairing/{pairing_id}`) braucht `pairing_id` im Pfad —
   * ohne sie hätte N keinen Weg, seine eigene Anfrage abzuholen. Angenommen: der Server liefert sie
   * zusätzlich bei 2b mit (einzige konsistente Lesart). Fehlt sie (älterer/strikter Server), fällt
   * `startPairing` (index.ts) auf den normalisierten Code als Ersatzschlüssel zurück — das funktioniert
   * nur, solange Server und Client das genauso tun; siehe Bericht für die Bitte an den Backend-Teil, dies
   * im eigenen Vertragsabschnitt zu bestätigen oder zu korrigieren. */
  pairing_id?: string;
}

// ---- Endpunkt 2c: Kopplungsanfrage nachschlagen (auf A) ----
export interface LookupPairingRequest {
  code: string;
}
export interface LookupPairingResponse {
  pairing_id: string;
  device_id: string;
  device_key: string;
  display_name: string;
  /** X25519 öffentlich von N, 32 Byte, base64url — für `sealAccountKey` (pairing.ts). */
  pairing_key: string;
  created_at: string;
}

// ---- Endpunkt 2d: Kopplung abschließen (auf A) ----
export interface CompletePairingRequest {
  device_list: { version: number; list: string; signature: string };
  /** 80 Byte (`enc ‖ Chiffrat`), base64url (Vertrag Abschnitt 3: `sealed_account_key`). */
  sealed_account_key: string;
}

// ---- Endpunkt 2e: Kontoschlüssel abholen (auf N) ----
export interface GetPairingResponse {
  status: "pending" | "completed" | "expired";
  /** Nur bei `status === "completed"`; nach dem ersten Abruf löscht der Server ihn (einmalige Zustellung). */
  sealed_account_key?: string;
}

// ---- Endpunkt 2f: Gerät entfernen (Widerruf) ----
export interface RevokeDeviceRequest {
  device_list: { version: number; list: string; signature: string };
}

// ---- Endpunkt 2g: Gezieltes Abholen für einzelne Geräte (Erweiterung von claimKeyPackages) ----
export interface ClaimKeyPackagesRequest {
  /** Fehlt: wie bisher alle Geräte. Gesetzt: nur diese (unbekannte/widerrufene stehen in `missing`,
   * Vertrag Endpunkt 2g). Für das EIGENE Konto Pflicht (sonst weiterhin `400 self_claim`). */
  device_ids?: string[];
}

// ---- Endpunkt 7: Kein gekoppeltes Gerät mehr (Kontoschlüssel zurücksetzen) ----
export interface ResetAccountRequest {
  password: string;
}

// ---- 8. Ereignis senden (chat.message.v1 u. a., enc="mls" möglich; vorhandener Endpunkt aus M1, hier nur
// der Ausschnitt, den die Krypto-Schicht für Senden/409-Nachholen braucht) ----
export interface SendEventRequest {
  type: string;
  content: unknown;
  txn_id: string;
  enc?: "clear" | "mls";
}
export interface SendEventResponse {
  event: { event_id: string; room_id: string; seq: number; type: string; content: unknown; enc: string };
  duplicate: boolean;
}

export interface E2EApi {
  registerDevice(req: RegisterDeviceRequest): Promise<RegisterDeviceResponse>;
  /** Holt die aktuell gültige Challenge, um `deviceId` an diese Sitzung zu binden (GET). */
  getBindChallenge(deviceId: string): Promise<BindChallengeResponse>;
  /** Bindet `deviceId` (Besitznachweis per Signatur über die Challenge) an diese Sitzung. */
  bindDevice(deviceId: string, req: BindDeviceRequest): Promise<void>;
  uploadKeyPackages(deviceId: string, req: UploadKeyPackagesRequest): Promise<UploadKeyPackagesResponse>;
  /** `deviceIds` (M2 S6 Endpunkt 2g): gezielt diese Geräte abholen; fehlt es, wie bisher alle. Für das
   * eigene Konto (`userId === this.userId`, index.ts prüft das) ist `deviceIds` Pflicht (Vertrag: "nur mit
   * `device_ids` und ohne das Gerät der Sitzung"), sonst weiterhin `400 self_claim` vom Server. */
  claimKeyPackages(userId: string, deviceIds?: string[]): Promise<ClaimKeyPackagesResponse>;
  getDeviceList(userId: string): Promise<GetDeviceListResponse>;
  putDeviceList(req: PutDeviceListRequest): Promise<PutDeviceListResponse>;
  sendMLSCommit(roomId: string, req: SendMLSCommitRequest): Promise<SendMLSCommitResponse>;
  getRoomWelcomes(roomId: string): Promise<RoomWelcome[]>;
  getAllWelcomes(): Promise<GlobalWelcome[]>;
  sendEvent(roomId: string, req: SendEventRequest): Promise<SendEventResponse>;

  // ---- M2 Scheibe 6 (Kern) ----

  /** Endpunkt 2b (auf N): Kopplungsanfrage stellen, Code zurück. */
  startPairing(req: StartPairingRequest): Promise<StartPairingResponse>;
  /** Endpunkt 2c (auf A): Kopplungsanfrage per Code nachschlagen. */
  lookupPairing(req: LookupPairingRequest): Promise<LookupPairingResponse>;
  /** Endpunkt 2d (auf A): Kopplung abschließen (neue Geräteliste + versiegelter Kontoschlüssel). */
  completePairing(pairingId: string, req: CompletePairingRequest): Promise<void>;
  /** Endpunkt 2e (auf N): Status/versiegelten Kontoschlüssel der eigenen Kopplungsanfrage abholen. */
  getPairing(pairingId: string): Promise<GetPairingResponse>;
  /** Endpunkt 2f: Gerät widerrufen (neue Geräteliste ohne dieses Gerät). */
  revokeDevice(deviceId: string, req: RevokeDeviceRequest): Promise<void>;
  /** Endpunkt 7: Kontoschlüssel/Geräteliste zurücksetzen (Passwort-Bestätigung Pflicht). */
  resetAccount(req: ResetAccountRequest): Promise<void>;
}

/** Baut die API-Funktionen für die 5 Endpunkte, gegen eine beliebige `fetch`-Funktion (Vertrag: Client-Schnittstelle
 * `createE2E(api: { fetch: typeof fetch })`). */
export function createE2EApi(fetchFn: typeof fetch): E2EApi {
  return {
    registerDevice: (req) => call(fetchFn, "POST", "/api/v1/e2e/devices", req),
    getBindChallenge: (deviceId) => call(fetchFn, "GET", `/api/v1/e2e/devices/${encodeURIComponent(deviceId)}/session`),
    bindDevice: (deviceId, req) => call(fetchFn, "POST", `/api/v1/e2e/devices/${encodeURIComponent(deviceId)}/session`, req),
    uploadKeyPackages: (deviceId, req) => call(fetchFn, "POST", `/api/v1/e2e/devices/${encodeURIComponent(deviceId)}/key-packages`, req),
    claimKeyPackages: (userId, deviceIds) => call(fetchFn, "POST", `/api/v1/e2e/users/${encodeURIComponent(userId)}/key-packages/claim`, deviceIds ? { device_ids: deviceIds } : {}),
    getDeviceList: (userId) => call(fetchFn, "GET", `/api/v1/e2e/users/${encodeURIComponent(userId)}/devices`),
    putDeviceList: (req) => call(fetchFn, "PUT", "/api/v1/e2e/users/me/devices", req),
    sendMLSCommit: (roomId, req) => call(fetchFn, "POST", `/api/v1/rooms/${encodeURIComponent(roomId)}/mls/commits`, req),
    getRoomWelcomes: (roomId) => call<{ welcomes: RoomWelcome[] }>(fetchFn, "GET", `/api/v1/rooms/${encodeURIComponent(roomId)}/mls/welcomes`).then((r) => r.welcomes),
    getAllWelcomes: () => call<{ welcomes: GlobalWelcome[] }>(fetchFn, "GET", "/api/v1/e2e/welcomes").then((r) => r.welcomes),
    sendEvent: (roomId, req) => call(fetchFn, "POST", `/api/v1/rooms/${encodeURIComponent(roomId)}/events`, req),

    // ---- M2 Scheibe 6 (Kern) ----
    startPairing: (req) => call(fetchFn, "POST", "/api/v1/e2e/pairing", req),
    lookupPairing: (req) => call(fetchFn, "POST", "/api/v1/e2e/pairing/lookup", req),
    completePairing: (pairingId, req) => call(fetchFn, "POST", `/api/v1/e2e/pairing/${encodeURIComponent(pairingId)}/complete`, req),
    getPairing: (pairingId) => call(fetchFn, "GET", `/api/v1/e2e/pairing/${encodeURIComponent(pairingId)}`),
    revokeDevice: (deviceId, req) => call(fetchFn, "DELETE", `/api/v1/e2e/devices/${encodeURIComponent(deviceId)}`, req),
    resetAccount: (req) => call(fetchFn, "POST", "/api/v1/e2e/account/reset", req),
  };
}
