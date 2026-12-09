// Kopplungsschlüssel, Versiegeln und Öffnen des Kontoschlüssels (Vertrag M2 Scheibe 6, Abschnitt 3:
// "Kopplungscode und Versiegelung (Byte-genau)"). HPKE nach RFC 9180, Modus `base`, Suite DHKEM(X25519,
// HKDF-SHA256) / HKDF-SHA256 / AES-128-GCM — dieselbe wie MLS-Ciphersuite 0x0001, hier aber über `@hpke/core`
// direkt (nicht über ts-mls, das diese Suite für MLS selbst nutzt, aber kein eigenständiges HPKE-Siegeln
// außerhalb einer Gruppe anbietet). Wie jede Datei in diesem Ordner: nur hier wird `@hpke/core` importiert,
// der übrige Client sieht nur `./index.ts`.
//
// Geprüft gegen `internal/e2e/testdata/pairing-vector.json` (Go `crypto/hpke`, Prüfwert fürs ÖFFNEN, siehe
// Vertrag: "HPKE ist zufällig (enc); der Prüfwert prüft deshalb Öffnen, nicht Versiegeln"). Das Versiegeln
// selbst wird nur per Rundlauf getestet (sealAccountKey → openAccountKey liefert denselben Seed zurück).

import { CipherSuite, DhkemX25519HkdfSha256, HkdfSha256, Aes128Gcm } from "@hpke/core";
import { fromBase64Url } from "./base64url";
import { E2EError } from "./errors";

/** Domänentrenner des `info`-Felds (Vertrag Abschnitt 3), inklusive abschließendem Null-Byte. */
const PAIRING_CONTEXT = new TextEncoder().encode("openspeakeasy-pairing-v1\x00");

/** HPKE-Suite für die Kopplung: DHKEM(X25519, HKDF-SHA256) / HKDF-SHA256 / AES-128-GCM (Vertrag Abschnitt 3:
 * "KEM 0x0020, KDF 0x0001, AEAD 0x0001 — dieselbe wie Ciphersuite 0x0001 von MLS"). Einmalig gebaut: die
 * Suite selbst hält keinen Schlüsselzustand, nur die Algorithmus-Auswahl. */
let hpkeSuite: CipherSuite | null = null;
function pairingSuite(): CipherSuite {
  if (!hpkeSuite) hpkeSuite = new CipherSuite({ kem: new DhkemX25519HkdfSha256(), kdf: new HkdfSha256(), aead: new Aes128Gcm() });
  return hpkeSuite;
}

/** Ein frisches X25519-Schlüsselpaar nur für eine Kopplungsanfrage (Vertrag: "N erzeugt ein X25519-
 * Schlüsselpaar nur für diese Kopplung … und hält den privaten Teil nur im Speicher bis zur Abholung").
 * `publicKey`/`privateKey` sind die rohen 32 Byte (RFC 7748), wie `pairing_key` im Vertrag kodiert wird. */
export interface PairingKeyPair {
  publicKey: Uint8Array;
  privateKey: Uint8Array;
}

/** Erzeugt den Kopplungsschlüssel (auf N, Endpunkt 2b: `pairing_key` in der Anfrage). */
export async function generatePairingKeyPair(): Promise<PairingKeyPair> {
  const suite = pairingSuite();
  const kp = await suite.kem.generateKeyPair();
  const publicKey = new Uint8Array(await suite.kem.serializePublicKey(kp.publicKey));
  const privateKey = new Uint8Array(await suite.kem.serializePrivateKey(kp.privateKey));
  return { publicKey, privateKey };
}

/** Baut `info` = `"openspeakeasy-pairing-v1" ‖ 0x00 ‖ device_id(N, 16 Byte) ‖ user_id (UTF-8)` (Vertrag
 * Abschnitt 3). `deviceId` ist hier schon als Bytes übergeben (Aufrufer dekodiert aus base64url), nicht als
 * Text — die 16 Byte stehen roh im `info`, nicht ihre base64url-Darstellung. */
export function pairingInfo(deviceId: Uint8Array, userId: string): Uint8Array {
  const userIdBytes = new TextEncoder().encode(userId);
  const out = new Uint8Array(PAIRING_CONTEXT.length + deviceId.length + userIdBytes.length);
  out.set(PAIRING_CONTEXT, 0);
  out.set(deviceId, PAIRING_CONTEXT.length);
  out.set(userIdBytes, PAIRING_CONTEXT.length + deviceId.length);
  return out;
}

/**
 * Versiegelt den Kontoschlüssel für N (auf A, Endpunkt 2d). `accountSeed` MUSS der 32-Byte-Ed25519-Seed
 * sein (Vertrag Abschnitt 3: "Klartext = privater Kontoschlüssel als 32-Byte-Ed25519-Seed … nicht die
 * 64-Byte-Form" — der Aufrufer (index.ts) zieht den Seed aus dem lokal gespeicherten Schlüssel, siehe
 * `seedFromSignKey` dort). `pairingPublicKey` ist `pairing_key` aus der nachgeschlagenen Anfrage (2c),
 * `info` kommt aus `pairingInfo(deviceIdOfN, userId)`.
 *
 * Ausgabe: `enc (32 Byte) ‖ Chiffrat (32 + 16 Byte)` = 80 Byte (Vertrag: "sealed_account_key"), roh — der
 * Aufrufer kodiert nach base64url für die Anfrage an den Server.
 */
export async function sealAccountKey(pairingPublicKey: Uint8Array, info: Uint8Array, accountSeed: Uint8Array): Promise<Uint8Array> {
  if (accountSeed.length !== 32) throw new E2EError("storage", `Kontoschlüssel-Seed muss 32 Byte sein, nicht ${accountSeed.length}.`);
  const suite = pairingSuite();
  const recipientPublicKey = await suite.kem.importKey("raw", toArrayBuffer(pairingPublicKey), true);
  const { enc, ct } = await suite.seal({ recipientPublicKey, info: toArrayBuffer(info) }, toArrayBuffer(accountSeed));
  const out = new Uint8Array(enc.byteLength + ct.byteLength);
  out.set(new Uint8Array(enc), 0);
  out.set(new Uint8Array(ct), enc.byteLength);
  return out;
}

/**
 * Öffnet den versiegelten Kontoschlüssel (auf N, nach Endpunkt 2e). `sealed` sind die 80 rohen Bytes
 * (`enc ‖ Chiffrat`, erste 32 Byte `enc`, Rest Chiffrat inkl. 16-Byte-Tag). Wirft `E2EError("storage", …)`
 * bei falscher Länge oder wenn das Öffnen selbst scheitert (falscher privater Schlüssel/`info`/manipuliert).
 * Prüft NICHT gegen `account_key` — das macht der Aufrufer (`openAccountKeyChecked`/index.ts), weil diese
 * Funktion den erwarteten Kontoschlüssel nicht kennen muss (Prüfwert-Test öffnet ohne diese Prüfung).
 */
export async function openAccountKey(pairingPrivateKey: Uint8Array, info: Uint8Array, sealed: Uint8Array): Promise<Uint8Array> {
  if (sealed.length !== 80) throw new E2EError("storage", `Versiegelter Kontoschlüssel muss 80 Byte sein, nicht ${sealed.length}.`);
  const suite = pairingSuite();
  const recipientKey = await suite.kem.importKey("raw", toArrayBuffer(pairingPrivateKey), false);
  const enc = sealed.slice(0, 32);
  const ct = sealed.slice(32);
  let pt: ArrayBuffer;
  try {
    pt = await suite.open({ recipientKey, enc: toArrayBuffer(enc), info: toArrayBuffer(info) }, toArrayBuffer(ct));
  } catch (e) {
    throw new E2EError("storage", `Versiegelter Kontoschlüssel konnte nicht geöffnet werden: ${String(e)}`);
  }
  return new Uint8Array(pt);
}

/** Kopiert `bytes` in einen eigenen `ArrayBuffer` (nicht nur eine View auf einen fremden Puffer) — `@hpke/core`
 * nimmt `ArrayBufferLike`, aber manche Aufrufer reichen ein `Uint8Array` mit `byteOffset !== 0` (z. B.
 * `sealed.slice(...)` ist zwar schon eine Kopie, andere Aufrufer könnten das nicht sein); auf der sicheren
 * Seite ein echter Kopiervorgang. */
function toArrayBuffer(bytes: Uint8Array): ArrayBuffer {
  return bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength) as ArrayBuffer;
}

/** Baut die PKCS8-Hülle für einen rohen 32-Byte-Ed25519-Seed (wie `ts-mls`' `makeNobleSignatureImpl.js`
 * intern tut, hier dupliziert statt importiert: `pairing.ts` soll unabhängig von `ts-mls`/`device.ts`
 * bleiben, weil sie in Tests ohne echte MLS-Suite geprüft wird, Vertrag Abschnitt 3 "Prüfwert"). Fester
 * ASN.1-Aufbau, keine Bibliothek nötig: `SEQUENCE { INTEGER 0, SEQUENCE { OID id-Ed25519 }, OCTET STRING {
 * OCTET STRING seed } }` (OID-Bytes siehe unten, `0x2b 0x65 0x70`, RFC 8410). */
function seedToPKCS8(seed: Uint8Array): Uint8Array {
  const oid = new Uint8Array([0x06, 0x03, 0x2b, 0x65, 0x70]);
  const innerOctetString = new Uint8Array([0x04, 0x20, ...seed]);
  const privateKeyField = new Uint8Array([0x04, 0x22, ...innerOctetString]);
  const algorithmSeq = new Uint8Array([0x30, 0x05, ...oid]);
  const version = new Uint8Array([0x02, 0x01, 0x00]);
  const content = new Uint8Array([...version, ...algorithmSeq, ...privateKeyField]);
  return new Uint8Array([0x30, content.length, ...content]);
}

/**
 * Leitet aus einem 32-Byte-Ed25519-Seed den öffentlichen Schlüssel ab (für den Vergleich mit `account_key`
 * in Endpunkt 2e, Vertrag Abschnitt 3: "Der aus dem Seed abgeleitete öffentliche Schlüssel muss gleich dem
 * `account_key` des Kontos sein"). Nutzt `crypto.subtle` direkt (Ed25519 ist seit Firefox 141/Chrome 137/
 * Safari 26 verfügbar, dieselbe API wie `device.ts`/`ts-mls`s Signatur-Implementierung), statt `ts-mls`
 * dafür zu bemühen — `pairing.ts` bleibt so unabhängig testbar ohne echte MLS-Suite.
 */
export async function publicKeyFromSeed(seed: Uint8Array): Promise<Uint8Array> {
  if (seed.length !== 32) throw new E2EError("storage", `Ed25519-Seed muss 32 Byte sein, nicht ${seed.length}.`);
  const subtle = globalThis.crypto.subtle;
  const pkcs8 = seedToPKCS8(seed);
  const privateKey = await subtle.importKey("pkcs8", toArrayBuffer(pkcs8), "Ed25519", true, ["sign"]);
  const jwk = await subtle.exportKey("jwk", privateKey);
  if (typeof jwk.x !== "string") throw new E2EError("storage", "Öffentlicher Schlüssel konnte nicht aus dem Seed abgeleitet werden.");
  return fromBase64Url(jwk.x);
}

/** Byteweiser Vergleich (wie `deviceList.ts`), kein `===`-Vergleich von `Uint8Array`-Objekten. */
function bytesEqual(a: Uint8Array, b: Uint8Array): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
  return true;
}

/**
 * Öffnet den versiegelten Kontoschlüssel UND prüft ihn gegen den erwarteten `account_key` des Kontos
 * (Vertrag Abschnitt 3: "Dann: Der aus dem Seed abgeleitete öffentliche Schlüssel MUSS gleich dem
 * `account_key` des Kontos sein (S1 Endpunkt 4); sonst verwerfen und Fehler anzeigen"). Das ist die
 * Funktion, die `index.ts`/`finishPairing` tatsächlich aufruft — `openAccountKey` allein (ohne Prüfung)
 * bleibt für den reinen Prüfwert-Test exportiert (der Vektor hat keinen falschen `account_key` zu prüfen,
 * das prüft ein eigener Rundlauf-Test in `pairing.test.ts`).
 */
export async function openAccountKeyChecked(pairingPrivateKey: Uint8Array, info: Uint8Array, sealed: Uint8Array, expectedAccountKey: Uint8Array): Promise<Uint8Array> {
  const seed = await openAccountKey(pairingPrivateKey, info, sealed);
  const derived = await publicKeyFromSeed(seed);
  if (!bytesEqual(derived, expectedAccountKey)) {
    throw new E2EError("account_key_changed", "Der versiegelte Kontoschlüssel passt nicht zum Kontoschlüssel dieses Kontos.");
  }
  return seed;
}

// ==== M2 Scheibe 5 (Vertrag docs/entwicklung/m2-s5-vertrag.md Abschnitt 2a): erweiterte Versiegelung ====
//
// Eigene, NEUE Funktionen statt `sealAccountKey`/`openAccountKey` zu ändern: Diese beiden bleiben exakt
// wie in S6 (32-Byte-Klartext, 80 Byte Siegel) — `index.ts`s Kopplungsfluss (`finishPairing`/
// `approvePairing`) ruft weiterhin sie auf; die Verdrahtung des Sicherungsschlüssels in diesen Fluss ist
// Sache der Oberfläche (nachgelagerter Auftrag, Vertrag Abschnitt 12 "Oberfläche + Abnahme"). Diese
// Funktionen hier bieten das ERWEITERTE Format an, ohne den bestehenden S6-Pfad anzufassen.

/**
 * Versiegelt Kontoschlüssel-Seed UND Sicherungsschlüssel zusammen (Vertrag 2a): Klartext =
 * `account_key_seed (32 Byte) ‖ backup_key (32 Byte)` = 64 Byte. Ausgabe: `enc (32) ‖ Chiffrat (64+16)` =
 * 112 Byte (statt 80 bei `sealAccountKey`) — "sealed_account_key" in Endpunkt 2d/2e heißt laut Vertrag
 * unverändert so, ist jetzt aber 112 Byte lang.
 */
export async function sealAccountAndBackupKey(pairingPublicKey: Uint8Array, info: Uint8Array, accountSeed: Uint8Array, backupKey: Uint8Array): Promise<Uint8Array> {
  if (accountSeed.length !== 32) throw new E2EError("storage", `Kontoschlüssel-Seed muss 32 Byte sein, nicht ${accountSeed.length}.`);
  if (backupKey.length !== 32) throw new E2EError("storage", `Sicherungsschlüssel muss 32 Byte sein, nicht ${backupKey.length}.`);
  const plaintext = new Uint8Array(64);
  plaintext.set(accountSeed, 0);
  plaintext.set(backupKey, 32);
  const suite = pairingSuite();
  const recipientPublicKey = await suite.kem.importKey("raw", toArrayBuffer(pairingPublicKey), true);
  const { enc, ct } = await suite.seal({ recipientPublicKey, info: toArrayBuffer(info) }, toArrayBuffer(plaintext));
  const out = new Uint8Array(enc.byteLength + ct.byteLength);
  out.set(new Uint8Array(enc), 0);
  out.set(new Uint8Array(ct), enc.byteLength);
  return out;
}

/** Ergebnis von `openAccountAndBackupKey`: `backupKey` fehlt, wenn `sealed` nur 80 Byte lang war (altes
 * Gerät ohne S5, Vertrag 2a: "Ein altes Gerät … liefert kein backup_key — das neue Gerät verfährt dann
 * wie in Abschnitt 3.4"). KEIN Fehler in diesem Fall, siehe Funktion unten. */
export interface OpenedAccountAndBackupKey {
  accountSeed: Uint8Array;
  backupKey?: Uint8Array;
}

/**
 * Öffnet ein Siegel, das entweder 80 Byte (S6, nur Kontoschlüssel) oder 112 Byte (S5, Kontoschlüssel UND
 * Sicherungsschlüssel, Abschnitt 2a) lang ist — "Ein altes Gerät, das nur 80 Byte versiegelt, liefert
 * kein backup_key — das neue Gerät verfährt dann wie in Abschnitt 3.4 (erst vorhandene Einpackung holen)".
 * Liefert `{accountSeed}` (ohne `backupKey`) bei 80 Byte, `{accountSeed, backupKey}` bei 112 Byte. Jede
 * ANDERE Länge bleibt ein Fehler (`E2EError("storage", …)`) wie bisher — nur 80 und 112 sind gültig.
 */
export async function openAccountAndBackupKey(pairingPrivateKey: Uint8Array, info: Uint8Array, sealed: Uint8Array): Promise<OpenedAccountAndBackupKey> {
  if (sealed.length !== 80 && sealed.length !== 112) {
    throw new E2EError("storage", `Versiegelter Kontoschlüssel muss 80 oder 112 Byte sein, nicht ${sealed.length}.`);
  }
  const suite = pairingSuite();
  const recipientKey = await suite.kem.importKey("raw", toArrayBuffer(pairingPrivateKey), false);
  const enc = sealed.slice(0, 32);
  const ct = sealed.slice(32);
  let pt: ArrayBuffer;
  try {
    pt = await suite.open({ recipientKey, enc: toArrayBuffer(enc), info: toArrayBuffer(info) }, toArrayBuffer(ct));
  } catch (e) {
    throw new E2EError("storage", `Versiegelter Kontoschlüssel konnte nicht geöffnet werden: ${String(e)}`);
  }
  const bytes = new Uint8Array(pt);
  if (bytes.length === 32) return { accountSeed: bytes }; // 80-Byte-Siegel: Rückfall (altes Gerät ohne S5)
  return { accountSeed: bytes.slice(0, 32), backupKey: bytes.slice(32, 64) }; // 112-Byte-Siegel: beide Seeds getrennt
}

/** Wie `openAccountKeyChecked`, aber für das erweiterte Siegel (Vertrag 2a). Prüft den Kontoschlüssel
 * genauso gegen `expectedAccountKey`; `backupKey` wird unverändert durchgereicht (fehlt bei einem
 * 80-Byte-Siegel, siehe `openAccountAndBackupKey`). */
export async function openAccountAndBackupKeyChecked(pairingPrivateKey: Uint8Array, info: Uint8Array, sealed: Uint8Array, expectedAccountKey: Uint8Array): Promise<OpenedAccountAndBackupKey> {
  const opened = await openAccountAndBackupKey(pairingPrivateKey, info, sealed);
  const derived = await publicKeyFromSeed(opened.accountSeed);
  if (!bytesEqual(derived, expectedAccountKey)) {
    throw new E2EError("account_key_changed", "Der versiegelte Kontoschlüssel passt nicht zum Kontoschlüssel dieses Kontos.");
  }
  return opened;
}
