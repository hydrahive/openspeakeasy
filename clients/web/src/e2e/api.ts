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
  if (code === "unknown_device" || code === "device_required") return new E2EError("unknown_device", message);
  if (code === "key_mismatch" || code === "wrong_ciphersuite" || code === "invalid_key_package") return new E2EError("key_mismatch", message);
  if (code === "account_key_mismatch") return new E2EError("account_key_changed", message);
  if (code === "bad_signature") return new E2EError("bad_signature", message);
  return new E2EError("server", message);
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
  if (!res.ok) throw toE2EError(res.status, data as ApiErrorBody | null);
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

export interface E2EApi {
  registerDevice(req: RegisterDeviceRequest): Promise<RegisterDeviceResponse>;
  uploadKeyPackages(deviceId: string, req: UploadKeyPackagesRequest): Promise<UploadKeyPackagesResponse>;
  claimKeyPackages(userId: string): Promise<ClaimKeyPackagesResponse>;
  getDeviceList(userId: string): Promise<GetDeviceListResponse>;
  putDeviceList(req: PutDeviceListRequest): Promise<PutDeviceListResponse>;
}

/** Baut die API-Funktionen für die 5 Endpunkte, gegen eine beliebige `fetch`-Funktion (Vertrag: Client-Schnittstelle
 * `createE2E(api: { fetch: typeof fetch })`). */
export function createE2EApi(fetchFn: typeof fetch): E2EApi {
  return {
    registerDevice: (req) => call(fetchFn, "POST", "/api/v1/e2e/devices", req),
    uploadKeyPackages: (deviceId, req) => call(fetchFn, "POST", `/api/v1/e2e/devices/${encodeURIComponent(deviceId)}/key-packages`, req),
    claimKeyPackages: (userId) => call(fetchFn, "POST", `/api/v1/e2e/users/${encodeURIComponent(userId)}/key-packages/claim`, {}),
    getDeviceList: (userId) => call(fetchFn, "GET", `/api/v1/e2e/users/${encodeURIComponent(userId)}/devices`),
    putDeviceList: (req) => call(fetchFn, "PUT", "/api/v1/e2e/users/me/devices", req),
  };
}
