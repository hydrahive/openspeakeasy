// Authentifizierungsdienst-Regel (Vertrag M2 Scheibe 1, Abschnitt „Regel für den Authentifizierungsdienst“):
// ersetzt `unsafeTestingAuthenticationService` von ts-mls. Ein Credential gilt nur, wenn ALLE Bedingungen
// erfüllt sind:
//   1. credentialType = basic und identity = UTF-8 von "<user_id>/<device_id>".
//   2. Die Geräteliste von user_id ist geprüft (Signatur, kein Rollback, gleicher account_key) — das
//      übernimmt die übergebene `getVerifiedDeviceList`-Funktion (fetchDeviceList in index.ts).
//   3. device_id steht in der Liste, UND signaturePublicKey ist gleich dem device_key dort.
// Sonst „abgelehnt“, kein Rückfall auf „ok“.

import { defaultCredentialTypes, isDefaultCredential, type AuthenticationService, type CredentialBatchItem } from "ts-mls";
import type { VerifiedDeviceList } from "./deviceList";

function bytesEqual(a: Uint8Array, b: Uint8Array): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
  return true;
}

/** Zerlegt `"<user_id>/<device_id>"`; `null`, wenn die Form nicht passt (kein Schrägstrich oder leer). */
function parseIdentity(identity: Uint8Array): { userId: string; deviceId: string } | null {
  const text = new TextDecoder().decode(identity);
  const i = text.lastIndexOf("/");
  if (i <= 0 || i === text.length - 1) return null;
  return { userId: text.slice(0, i), deviceId: text.slice(i + 1) };
}

async function validateOne(item: CredentialBatchItem, getVerifiedDeviceList: (userId: string) => Promise<VerifiedDeviceList>): Promise<string | null> {
  const { credential, signaturePublicKey } = item;
  if (!isDefaultCredential(credential) || credential.credentialType !== defaultCredentialTypes.basic) return "Credential ist kein `basic`-Credential.";
  const parsed = parseIdentity(credential.identity);
  if (!parsed) return "Identity hat nicht die Form \"<user_id>/<device_id>\".";

  let list: VerifiedDeviceList;
  try {
    list = await getVerifiedDeviceList(parsed.userId);
  } catch (e) {
    return `Geräteliste von ${parsed.userId} konnte nicht geprüft werden: ${e instanceof Error ? e.message : String(e)}`;
  }

  const device = list.devices.find((d) => d.deviceId === parsed.deviceId);
  if (!device) return `Unbekanntes Gerät ${parsed.deviceId} für ${parsed.userId}.`;
  if (!bytesEqual(device.deviceKey, signaturePublicKey)) return `signaturePublicKey stimmt nicht mit dem device_key von ${parsed.deviceId} überein.`;
  return null;
}

/** Baut einen `AuthenticationService` für ts-mls, der die Vertragsregel oben umsetzt. `getVerifiedDeviceList`
 * muss intern Signatur, Rollback und Kontoschlüssel-Wechsel schon geprüft haben (siehe index.ts). */
export function createAuthenticationService(getVerifiedDeviceList: (userId: string) => Promise<VerifiedDeviceList>): AuthenticationService {
  return {
    batchSize: 32,
    async validateCredentialBatch(batches: CredentialBatchItem[][]) {
      for (const batch of batches) {
        for (const item of batch) {
          const err = await validateOne(item, getVerifiedDeviceList);
          if (err) return { kind: "error", error: err };
        }
      }
      return { kind: "ok" };
    },
  };
}
