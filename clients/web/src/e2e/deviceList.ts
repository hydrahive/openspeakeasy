// Kanonische Geräteliste, Signatur und Prüfung (Vertrag M2 Scheibe 1, Abschnitt „Signaturformat der
// Geräteliste“). Reine Funktionen, leicht einzeln zu testen; die Anbindung an den gemerkten Zustand
// (höchste gesehene Version, gemerkter Kontoschlüssel) steht in storage.ts/index.ts.

import { canonicalize } from "./jcs";
import { fromBase64Url, toBase64Url } from "./base64url";
import { suite } from "./device";
import { E2EError } from "./errors";

/** Kontext-Präfix der Signatur (Vertrag: „trennt diese Signatur von allen anderen“), inklusive NUL-Byte. */
const SIGNATURE_CONTEXT = new TextEncoder().encode("openspeakeasy device list v1\x00");

export type DeviceId = string; // base64url, 16 Byte

export interface DeviceInfo {
  deviceId: DeviceId;
  deviceKey: Uint8Array;
  displayName: string;
  addedAt: string;
}

export interface VerifiedDeviceList {
  userId: string;
  accountKey: Uint8Array;
  version: number;
  devices: DeviceInfo[];
}

/** Eingaben für die kanonischen Bytes, vor der Signatur. */
export interface DeviceListInput {
  userId: string;
  accountKey: Uint8Array;
  version: number;
  devices: DeviceInfo[];
}

/** Die Geräte sind aufsteigend nach `device_id` sortiert (Vertrag). Sortiert nach dem base64url-Text, der
 * auch in den kanonischen Bytes steht — eindeutig und deterministisch. */
function sortedDevices(devices: DeviceInfo[]): DeviceInfo[] {
  return [...devices].sort((a, b) => (a.deviceId < b.deviceId ? -1 : a.deviceId > b.deviceId ? 1 : 0));
}

/** Baut das kanonische JSON-Objekt (vor JCS), genau die Felder aus dem Vertrag. */
function toCanonicalObject(input: DeviceListInput): unknown {
  return {
    type: "openspeakeasy.device_list.v1",
    user_id: input.userId,
    account_key: toBase64Url(input.accountKey),
    version: input.version,
    devices: sortedDevices(input.devices).map((d) => ({
      device_id: d.deviceId,
      device_key: toBase64Url(d.deviceKey),
      display_name: d.displayName,
      added_at: d.addedAt,
    })),
  };
}

/** Kanonische Bytes nach RFC 8785 (JCS), wie sie signiert und übertragen werden. Deterministisch: gleiche
 * Eingabe liefert immer dieselben Bytes, unabhängig von der Reihenfolge der `devices` beim Aufruf. */
export function deviceListCanonicalBytes(input: DeviceListInput): Uint8Array {
  return canonicalize(toCanonicalObject(input));
}

/** Signatur über die kanonischen Bytes mit dem Kontext-Präfix: `Ed25519(account_key_privat, prefix || bytes)`. */
export async function signDeviceList(accountSignKey: Uint8Array, canonicalBytes: Uint8Array): Promise<Uint8Array> {
  const s = await suite();
  const message = new Uint8Array(SIGNATURE_CONTEXT.length + canonicalBytes.length);
  message.set(SIGNATURE_CONTEXT, 0);
  message.set(canonicalBytes, SIGNATURE_CONTEXT.length);
  return s.signature.sign(accountSignKey, message);
}

/** Prüft nur die Signatur über die wörtlich gelieferten Bytes (ohne Rollback/Kontoschlüssel-Prüfung). */
export async function verifyDeviceListSignature(accountPublicKey: Uint8Array, canonicalBytes: Uint8Array, signature: Uint8Array): Promise<boolean> {
  const s = await suite();
  const message = new Uint8Array(SIGNATURE_CONTEXT.length + canonicalBytes.length);
  message.set(SIGNATURE_CONTEXT, 0);
  message.set(canonicalBytes, SIGNATURE_CONTEXT.length);
  return s.signature.verify(accountPublicKey, message, signature);
}

/** Liest die kanonischen Bytes (gültiges JSON, auch wenn kanonisch geschrieben) zurück in die Felder. */
function parseCanonicalBytes(bytes: Uint8Array): DeviceListInput {
  const obj = JSON.parse(new TextDecoder().decode(bytes)) as {
    type: string;
    user_id: string;
    account_key: string;
    version: number;
    devices: { device_id: string; device_key: string; display_name: string; added_at: string }[];
  };
  if (obj.type !== "openspeakeasy.device_list.v1") throw new E2EError("bad_signature", "Unbekannter Listentyp.");
  return {
    userId: obj.user_id,
    accountKey: fromBase64Url(obj.account_key),
    version: obj.version,
    devices: obj.devices.map((d) => ({ deviceId: d.device_id, deviceKey: fromBase64Url(d.device_key), displayName: d.display_name, addedAt: d.added_at })),
  };
}

/** Byteweiser Vergleich, für den Kontoschlüssel-Vergleich (keine Zeichenkette, keine `===`-Falle). */
function bytesEqual(a: Uint8Array, b: Uint8Array): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
  return true;
}

/** Wirft `rollback`, wenn `incoming` kleiner als die zuvor gesehene Version ist. `seen === null` heißt: noch
 * nie gesehen, immer erlaubt (Vertrag: „Jeder Client merkt sich je Konto die höchste gesehene version“). */
export function checkRollback(seenVersion: number | null, incomingVersion: number): void {
  if (seenVersion !== null && incomingVersion < seenVersion) {
    throw new E2EError("rollback", `Geräteliste zurückgesetzt: Version ${incomingVersion} ist kleiner als die zuvor gesehene ${seenVersion}.`);
  }
}

/** Wirft `account_key_changed`, wenn sich der Kontoschlüssel gegenüber dem gemerkten geändert hat. */
export function checkAccountKeyUnchanged(seenAccountKey: Uint8Array | null, incomingAccountKey: Uint8Array): void {
  if (seenAccountKey !== null && !bytesEqual(seenAccountKey, incomingAccountKey)) {
    throw new E2EError("account_key_changed", "Der Kontoschlüssel hat sich geändert.");
  }
}

/**
 * Prüft eine vom Server gelieferte Geräteliste vollständig: Signatur über die wörtlichen Bytes, dass die
 * eingebetteten Felder (`user_id`, `account_key`, `version`) zur Antwort passen, Rollback-Schutz und
 * Kontoschlüssel-Wechsel gegen den gemerkten Zustand. Wirft `E2EError` mit passendem Code, sonst `ok`.
 */
export async function verifyDeviceList(
  response: { userId: string; accountKey: Uint8Array; version: number; list: Uint8Array; signature: Uint8Array },
  seen: { version: number | null; accountKey: Uint8Array | null },
): Promise<VerifiedDeviceList> {
  const ok = await verifyDeviceListSignature(response.accountKey, response.list, response.signature);
  if (!ok) throw new E2EError("bad_signature", "Die Signatur der Geräteliste stimmt nicht.");

  const parsed = parseCanonicalBytes(response.list);
  if (parsed.userId !== response.userId) throw new E2EError("bad_signature", "Die Geräteliste gehört zu einem anderen Konto.");
  if (parsed.version !== response.version) throw new E2EError("bad_signature", "Die Version in den Bytes stimmt nicht mit der Antwort überein.");
  if (!bytesEqual(parsed.accountKey, response.accountKey)) throw new E2EError("bad_signature", "Der Kontoschlüssel in den Bytes stimmt nicht mit der Antwort überein.");

  checkAccountKeyUnchanged(seen.accountKey, response.accountKey);
  checkRollback(seen.version, response.version);

  return { userId: parsed.userId, accountKey: response.accountKey, version: response.version, devices: parsed.devices };
}
