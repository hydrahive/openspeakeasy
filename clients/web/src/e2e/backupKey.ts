// Sicherungsschlüssel (Vertrag docs/entwicklung/m2-s5-vertrag.md Abschnitt 2/4): 32 zufällige
// AES-256-GCM-Bytes, zweimal einpackbar — mit dem Passwort (Argon2id-Ableitung, Abschnitt 4a) oder mit
// einem optionalen Wiederherstellungsschlüssel (direkt, kein KDF nötig, Abschnitt 4b). Nur dieser Ordner
// importiert `ts-mls`/kryptografische Primitiven; dieses Modul kennt weder `storage.ts` noch den Server
// (reine Byte-Funktionen, wie `pairing.ts`), damit es unabhängig vom Rest testbar bleibt.
//
// Argon2id kommt aus `@noble/hashes/argon2.js` (Paket `@noble/hashes` 2.4.0, schon Abhängigkeit für
// MLS/HKDF — keine neue Abhängigkeit nötig, siehe Bericht). AES-256-GCM kommt wie überall im Client aus
// `crypto.subtle` (WebCrypto), nicht aus `@noble/ciphers` (das importiert sonst nur `pairing.ts`/`ts-mls`
// für HPKE/MLS; `storage.ts` nutzt für sein eigenes AES-GCM ebenfalls `crypto.subtle`).

import { argon2id } from "@noble/hashes/argon2.js";
import { E2EError } from "./errors";

/** Argon2id-Parameter (Vertrag Abschnitt 4a): Startwert `m=65536` (64 MiB), `t=3`, `p=1`. Gemessen in
 * echtem Chromium (Headless, `playwright-core` `chromium.launch()`, Bericht): 3 Läufe mit 867–874 ms,
 * deutlich unter der 3-Sekunden-Schwelle des Vertrags — der Startwert bleibt darum unverändert, das
 * OWASP-Minimum (`m=19456`, `t=2`, `p=1`) wird NICHT gebraucht. */
export const DEFAULT_KDF_PARAMS: KdfParams = { m: 65536, t: 3, p: 1 };

export interface KdfParams {
  m: number;
  t: number;
  p: number;
}

/** Ausgabelänge des Sicherungsschlüssels und jeder Ableitung (Vertrag: "Ausgabe: 32 Byte"). */
const KEY_LEN = 32;
/** Länge der Einpackung (Vertrag 4a/4b: "iv (12) ‖ Chiffrat (32+16)" = 60 Byte). */
const WRAPPED_LEN = 60;
/** AAD-Domänentrenner je `kind` (Vertrag 4a/4b: `"openspeakeasy-backup-wrap-v1\x00" ‖ kind`). */
const WRAP_CONTEXT_PREFIX = "openspeakeasy-backup-wrap-v1\x00";

export type WrapKind = "password" | "recovery";

/** Eine Einpackung des Sicherungsschlüssels, wie sie der Server hält (Tabelle `e2e_backup_wraps`,
 * Vertrag Abschnitt 8). `salt`/`kdf*` nur bei `kind="password"` (Vertrag 5f: "nur bei kind=password"). */
export interface BackupWrap {
  kind: WrapKind;
  /** 16 Byte, nur `kind="password"`. */
  salt?: Uint8Array;
  /** 60 Byte (`iv ‖ Chiffrat`). */
  wrapped: Uint8Array;
  kdfM?: number;
  kdfT?: number;
  kdfP?: number;
}

/** Erzeugt einen neuen 32-Byte-Sicherungsschlüssel (Vertrag Abschnitt 2: "32 zufällige Byte"). */
export function generateBackupKey(): Uint8Array {
  return crypto.getRandomValues(new Uint8Array(KEY_LEN));
}

/** Erzeugt ein neues 16-Byte-Salz für die `password`-Ableitung (Vertrag 4a: "eigenes Salz … je Konto"). */
export function generateSalt(): Uint8Array {
  return crypto.getRandomValues(new Uint8Array(16));
}

/** Erzeugt einen neuen 32-Byte-Wiederherstellungsschlüssel (Vertrag 4b: "32 zufällige Byte"), roh — die
 * Textdarstellung liefert `formatRecoveryKey` unten. */
export function generateRecoveryKey(): Uint8Array {
  return crypto.getRandomValues(new Uint8Array(KEY_LEN));
}

/** Argon2id-Ableitung aus dem Passwort (Vertrag 4a). `password` als UTF-8-Text, `salt` 16 Byte,
 * `params` wie mit der Einpackung gespeichert (Abschnitt 4a: "Parameter werden MIT der Einpackung
 * gespeichert, damit sie sich später ändern lassen"). Liefert exakt 32 Byte. */
export function deriveKeyFromPassword(password: string, salt: Uint8Array, params: KdfParams = DEFAULT_KDF_PARAMS): Uint8Array {
  if (salt.length !== 16) throw new E2EError("storage", `Salz muss 16 Byte sein, nicht ${salt.length}.`);
  const pw = new TextEncoder().encode(password);
  return argon2id(pw, salt, { m: params.m, t: params.t, p: params.p, dkLen: KEY_LEN });
}

/** Kopiert `bytes` in einen eigenen `ArrayBuffer` (wie `pairing.ts`s `toArrayBuffer`: `crypto.subtle`
 * nimmt keine Views mit `byteOffset !== 0` zuverlässig über alle Engines, und `bytes.slice(...)` von
 * anderswo ist nicht garantiert eine frische Kopie). */
function toArrayBuffer(bytes: Uint8Array): ArrayBuffer {
  return bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength) as ArrayBuffer;
}

async function aesKeyFrom(rawKey: Uint8Array): Promise<CryptoKey> {
  return crypto.subtle.importKey("raw", toArrayBuffer(rawKey), { name: "AES-GCM" }, false, ["encrypt", "decrypt"]);
}

/** Verpackt `backupKey` (32 Byte) unter `wrapKey` (32 Byte: entweder die Argon2id-Ableitung aus dem
 * Passwort, oder direkt der Wiederherstellungsschlüssel, Vertrag 4a/4b). Ausgabe: `iv (12) ‖ Chiffrat
 * (32+16)` = 60 Byte, roh (der Aufrufer kodiert nach base64url für die Anfrage an den Server). */
async function wrapBackupKey(wrapKey: Uint8Array, backupKey: Uint8Array, kind: WrapKind): Promise<Uint8Array> {
  if (wrapKey.length !== KEY_LEN) throw new E2EError("storage", `Einpack-Schlüssel muss 32 Byte sein, nicht ${wrapKey.length}.`);
  if (backupKey.length !== KEY_LEN) throw new E2EError("storage", `Sicherungsschlüssel muss 32 Byte sein, nicht ${backupKey.length}.`);
  const key = await aesKeyFrom(wrapKey);
  const iv = crypto.getRandomValues(new Uint8Array(12));
  const aad = new TextEncoder().encode(WRAP_CONTEXT_PREFIX + kind);
  const ct = await crypto.subtle.encrypt({ name: "AES-GCM", iv, additionalData: aad }, key, toArrayBuffer(backupKey));
  const out = new Uint8Array(iv.length + ct.byteLength);
  out.set(iv, 0);
  out.set(new Uint8Array(ct), iv.length);
  return out;
}

/** Öffnet eine Einpackung (60 Byte) mit `wrapKey` (32 Byte) und liefert den 32-Byte-Sicherungsschlüssel.
 * Wirft `E2EError("storage", …)` bei falscher Länge oder falschem Schlüssel (Vertrag 4c: "Das Öffnen
 * scheitert clientseitig … Fehlermeldung 'Dieser Schlüssel öffnet die Sicherung nicht.'"). */
async function unwrapBackupKey(wrapKey: Uint8Array, wrapped: Uint8Array, kind: WrapKind): Promise<Uint8Array> {
  if (wrapKey.length !== KEY_LEN) throw new E2EError("storage", `Einpack-Schlüssel muss 32 Byte sein, nicht ${wrapKey.length}.`);
  if (wrapped.length !== WRAPPED_LEN) throw new E2EError("storage", `Einpackung muss ${WRAPPED_LEN} Byte sein, nicht ${wrapped.length}.`);
  const key = await aesKeyFrom(wrapKey);
  const iv = wrapped.slice(0, 12);
  const ct = wrapped.slice(12);
  const aad = new TextEncoder().encode(WRAP_CONTEXT_PREFIX + kind);
  try {
    const pt = await crypto.subtle.decrypt({ name: "AES-GCM", iv: toArrayBuffer(iv), additionalData: aad }, key, toArrayBuffer(ct));
    return new Uint8Array(pt);
  } catch {
    throw new E2EError("storage", "Dieser Schlüssel öffnet die Sicherung nicht.");
  }
}

/** Packt den Sicherungsschlüssel mit dem Passwort ein (Vertrag 4a): leitet mit Argon2id ab, verpackt mit
 * AES-256-GCM. `salt` muss der Aufrufer beim erstmaligen Einpacken neu erzeugen (`generateSalt`); beim
 * Neu-Einpacken nach einer Passwortänderung ebenfalls NEU (Vertrag 4a: "packt er mit dem neuen Passwort
 * neu ein (neues Salz)"). */
export async function wrapWithPassword(password: string, salt: Uint8Array, backupKey: Uint8Array, params: KdfParams = DEFAULT_KDF_PARAMS): Promise<BackupWrap> {
  const derived = deriveKeyFromPassword(password, salt, params);
  const wrapped = await wrapBackupKey(derived, backupKey, "password");
  return { kind: "password", salt, wrapped, kdfM: params.m, kdfT: params.t, kdfP: params.p };
}

/** Öffnet eine `password`-Einpackung und liefert den Sicherungsschlüssel. `wrap.salt`/`wrap.kdf*` MÜSSEN
 * gesetzt sein (vom Server mitgeliefert, Vertrag 5e). */
export async function unwrapWithPassword(password: string, wrap: BackupWrap): Promise<Uint8Array> {
  if (!wrap.salt) throw new E2EError("storage", "Einpackung vom Typ 'password' ohne Salz.");
  if (wrap.kdfM === undefined || wrap.kdfT === undefined || wrap.kdfP === undefined) {
    throw new E2EError("storage", "Einpackung vom Typ 'password' ohne Argon2id-Parameter.");
  }
  const derived = deriveKeyFromPassword(password, wrap.salt, { m: wrap.kdfM, t: wrap.kdfT, p: wrap.kdfP });
  return unwrapBackupKey(derived, wrap.wrapped, "password");
}

/** Packt den Sicherungsschlüssel mit dem Wiederherstellungsschlüssel ein (Vertrag 4b: "derselbe Weg wie
 * 4a, aber OHNE Argon2id … AES-256-GCM direkt mit dem Wiederherstellungsschlüssel"). */
export async function wrapWithRecoveryKey(recoveryKey: Uint8Array, backupKey: Uint8Array): Promise<BackupWrap> {
  const wrapped = await wrapBackupKey(recoveryKey, backupKey, "recovery");
  return { kind: "recovery", wrapped };
}

/** Öffnet eine `recovery`-Einpackung und liefert den Sicherungsschlüssel. */
export async function unwrapWithRecoveryKey(recoveryKey: Uint8Array, wrap: BackupWrap): Promise<Uint8Array> {
  return unwrapBackupKey(recoveryKey, wrap.wrapped, "recovery");
}

// ---- Textdarstellung des Wiederherstellungsschlüssels ----
//
// Entscheidung (Bericht begründet sie ausführlich): base64url der 32 rohen Bytes, in Sechsergruppen mit
// LEERZEICHEN getrennt (43 Zeichen base64url → 8 Gruppen: 7×6 + 1×1 Zeichen), NICHT mit Bindestrich: Das
// base64url-Alphabet selbst enthält `-` (ersetzt `+`, RFC 4648 §5) — ein Bindestrich als Trenner wäre mit
// einem inhaltlichen `-` des Schlüssels nicht mehr unterscheidbar, und `parseRecoveryKey` (das beim
// Einfügen großzügig überflüssige Trenner entfernt) würde dann echten Schlüsselinhalt verwerfen. Ein
// Leerzeichen kommt im base64url-Alphabet nicht vor, also keine Kollision möglich. Keine neue
// Abhängigkeit (BIP-39 bräuchte eine 2048-Wörter-Liste als zusätzliches Datum); kürzer zum Abschreiben
// als 24 Wörter; dieselbe Kodierung wie der Agenten-Schlüssel (Vertrag Agenten S1 A2: `ose_<base64url>`)
// und wie jedes andere Binärfeld dieses Clients (Vertrag M2 S1 "Binärfelder in JSON: base64url ohne
// Auffüllung") — eine einzige Darstellungsregel im ganzen Projekt, kein zweites Format (Wortliste) nur
// für diesen einen Fall.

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

/** Formatiert einen 32-Byte-Wiederherstellungsschlüssel als lesbaren Text: base64url (43 Zeichen, kein
 * Auffüllen) in Gruppen von 6 Zeichen, mit LEERZEICHEN getrennt (z. B. "AbCdEf 23XyZ9 …" — kein
 * Bindestrich, siehe Begründung oben: `-` ist selbst Teil des base64url-Alphabets). */
export function formatRecoveryKey(bytes: Uint8Array): string {
  if (bytes.length !== KEY_LEN) throw new E2EError("storage", `Wiederherstellungsschlüssel muss 32 Byte sein, nicht ${bytes.length}.`);
  const b64 = toBase64UrlLocal(bytes);
  const groups: string[] = [];
  for (let i = 0; i < b64.length; i += 6) groups.push(b64.slice(i, i + 6));
  return groups.join(" ");
}

/** Liest einen formatierten Wiederherstellungsschlüssel zurück in 32 Byte (überflüssiger Leerraum wird
 * entfernt, damit ein Nutzer ihn beim Abschreiben/Einfügen frei setzen oder weglassen kann — ein
 * inhaltliches `-` bleibt dabei unangetastet, siehe Begründung oben). Wirft `E2EError("storage", …)`,
 * wenn das Ergebnis nicht genau 32 Byte lang oder nicht gültiges base64url ist. */
export function parseRecoveryKey(text: string): Uint8Array {
  const compact = text.replace(/\s+/g, "");
  let bytes: Uint8Array;
  try {
    bytes = fromBase64UrlLocal(compact);
  } catch {
    throw new E2EError("storage", "Das sieht nicht wie ein Wiederherstellungsschlüssel aus.");
  }
  if (bytes.length !== KEY_LEN) throw new E2EError("storage", "Das sieht nicht wie ein Wiederherstellungsschlüssel aus.");
  return bytes;
}
