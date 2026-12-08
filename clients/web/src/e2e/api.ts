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
    throw toE2EError(res.status, data as ApiErrorBody | null);
  }
  return data as T;
}

// ---- 1. Gerät registrieren ----
export interface RegisterDeviceRequest {
  device_id: string;
  device_key: string;
  display_name: string;
  account_key?: string;
}
export interface RegisterDeviceResponse {
  device_id: string;
  created_at: string;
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
  claimKeyPackages(userId: string): Promise<ClaimKeyPackagesResponse>;
  getDeviceList(userId: string): Promise<GetDeviceListResponse>;
  putDeviceList(req: PutDeviceListRequest): Promise<PutDeviceListResponse>;
  sendMLSCommit(roomId: string, req: SendMLSCommitRequest): Promise<SendMLSCommitResponse>;
  getRoomWelcomes(roomId: string): Promise<RoomWelcome[]>;
  getAllWelcomes(): Promise<GlobalWelcome[]>;
  sendEvent(roomId: string, req: SendEventRequest): Promise<SendEventResponse>;
}

/** Baut die API-Funktionen für die 5 Endpunkte, gegen eine beliebige `fetch`-Funktion (Vertrag: Client-Schnittstelle
 * `createE2E(api: { fetch: typeof fetch })`). */
export function createE2EApi(fetchFn: typeof fetch): E2EApi {
  return {
    registerDevice: (req) => call(fetchFn, "POST", "/api/v1/e2e/devices", req),
    getBindChallenge: (deviceId) => call(fetchFn, "GET", `/api/v1/e2e/devices/${encodeURIComponent(deviceId)}/session`),
    bindDevice: (deviceId, req) => call(fetchFn, "POST", `/api/v1/e2e/devices/${encodeURIComponent(deviceId)}/session`, req),
    uploadKeyPackages: (deviceId, req) => call(fetchFn, "POST", `/api/v1/e2e/devices/${encodeURIComponent(deviceId)}/key-packages`, req),
    claimKeyPackages: (userId) => call(fetchFn, "POST", `/api/v1/e2e/users/${encodeURIComponent(userId)}/key-packages/claim`, {}),
    getDeviceList: (userId) => call(fetchFn, "GET", `/api/v1/e2e/users/${encodeURIComponent(userId)}/devices`),
    putDeviceList: (req) => call(fetchFn, "PUT", "/api/v1/e2e/users/me/devices", req),
    sendMLSCommit: (roomId, req) => call(fetchFn, "POST", `/api/v1/rooms/${encodeURIComponent(roomId)}/mls/commits`, req),
    getRoomWelcomes: (roomId) => call<{ welcomes: RoomWelcome[] }>(fetchFn, "GET", `/api/v1/rooms/${encodeURIComponent(roomId)}/mls/welcomes`).then((r) => r.welcomes),
    getAllWelcomes: () => call<{ welcomes: GlobalWelcome[] }>(fetchFn, "GET", "/api/v1/e2e/welcomes").then((r) => r.welcomes),
    sendEvent: (roomId, req) => call(fetchFn, "POST", `/api/v1/rooms/${encodeURIComponent(roomId)}/events`, req),
  };
}
