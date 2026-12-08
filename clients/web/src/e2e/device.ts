// Gerät (Ed25519-Signaturschlüssel, device_id, KeyPackages) und Kontoschlüssel (Ed25519), nach dem Vertrag
// M2 Scheibe 1 ("Begriffe und Kodierung"). Nur dieser Ordner importiert ts-mls.

import {
  defaultCapabilities,
  defaultCredentialTypes,
  defaultLifetime,
  encode,
  generateKeyPackageWithKey,
  getCiphersuiteImpl,
  mlsMessageEncoder,
  wireformats,
  protocolVersions,
  type CiphersuiteImpl,
  type KeyPackage,
  type PrivateKeyPackage,
  type SignatureKeyPair,
} from "ts-mls";

/** Ciphersuite 0x0001 (`MLS_128_DHKEMX25519_AES128GCM_SHA256_Ed25519`), die Pflicht-Suite des RFC (ADR 0016). */
export const SUITE_NAME = "MLS_128_DHKEMX25519_AES128GCM_SHA256_Ed25519" as const;
export const SUITE_ID = 0x0001;

let impl: CiphersuiteImpl | null = null;
/** Lädt die Ciphersuite-Implementierung einmalig (wird von mehreren Funktionen gebraucht). */
export async function suite(): Promise<CiphersuiteImpl> {
  if (!impl) impl = withKeygenRetry(await getCiphersuiteImpl(SUITE_NAME));
  return impl;
}

/** Wie oft eine zufällige Schlüsselerzeugung höchstens versucht wird. */
const KEYGEN_ATTEMPTS = 3;

/**
 * WebKit (Safari, auch auf dem iPhone) lässt `crypto.subtle.generateKey({name: "X25519"})` gelegentlich mit
 * „OperationError: The operation failed for an operation-specific reason“ scheitern: im Container mit WebKit
 * 26.6 gemessen 16 von 6000 Aufrufen, ein zweiter Versuch gelang immer. Bei 26 Schlüsselpaketen je
 * Geräteregistrierung traf das rund jede vierte Anmeldung (Gerät fehlt, keine verschlüsselten DMs).
 * Die Erzeugung ist zufällig und ohne Seiteneffekt; ein neuer Versuch ist deshalb unbedenklich. Gilt nur für die
 * Erzeugung frischer Schlüssel, nicht für Ableitung, Import oder Ver-/Entschlüsselung.
 */
export function withKeygenRetry(cs: CiphersuiteImpl): CiphersuiteImpl {
  const retry = async <T>(fn: () => Promise<T>): Promise<T> => {
    for (let i = 1; ; i++) {
      try {
        return await fn();
      } catch (e) {
        if (i >= KEYGEN_ATTEMPTS) throw e;
      }
    }
  };
  const hpke = cs.hpke;
  const signature = cs.signature;
  return {
    ...cs,
    hpke: { ...hpke, generateKeyPair: () => retry(() => hpke.generateKeyPair()) },
    signature: { ...signature, keygen: () => retry(() => signature.keygen()) },
  };
}

/** 16 zufällige Bytes als `device_id` (Vertrag: 16 Byte, base64url ohne Auffüllung = 22 Zeichen). */
export function randomDeviceId(): Uint8Array {
  return crypto.getRandomValues(new Uint8Array(16));
}

/** Ein frisch erzeugter Ed25519-Geräteschlüssel (`device_key`). Signiert alle KeyPackages dieses Geräts. */
export async function generateDeviceKey(): Promise<SignatureKeyPair> {
  const s = await suite();
  return s.signature.keygen();
}

/** Der Kontoschlüssel (Ed25519, `account_key`), erzeugt auf dem ersten Gerät (Vertrag: „Kontoschlüssel“). */
export async function generateAccountKey(): Promise<SignatureKeyPair> {
  const s = await suite();
  return s.signature.keygen();
}

export interface GeneratedKeyPackage {
  /** TLS-kodierte `MLSMessage` mit `wire_format = mls_key_package` (Endpunkt 2 des Vertrags). */
  wire: Uint8Array;
  publicPackage: KeyPackage;
  privatePackage: PrivateKeyPackage;
}

/**
 * Erzeugt ein KeyPackage mit festem Gerätesignaturschlüssel (`generateKeyPackageWithKey`, Vertrag: „Dieser
 * Schlüssel signiert alle KeyPackages des Geräts“). `identity` ist `"<user_id>/<device_id>"` (base64url),
 * passend zur Authentifizierungsdienst-Regel in auth.ts.
 */
export async function generateOwnKeyPackage(deviceKey: SignatureKeyPair, identity: string): Promise<GeneratedKeyPackage> {
  const s = await suite();
  const { publicPackage, privatePackage } = await generateKeyPackageWithKey({
    credential: { credentialType: defaultCredentialTypes.basic, identity: new TextEncoder().encode(identity) },
    capabilities: defaultCapabilities(),
    lifetime: defaultLifetime(),
    signatureKeyPair: deviceKey,
    cipherSuite: s,
  });
  const wire = encode(mlsMessageEncoder, { wireformat: wireformats.mls_key_package, keyPackage: publicPackage, version: protocolVersions.mls10 });
  return { wire, publicPackage, privatePackage };
}
