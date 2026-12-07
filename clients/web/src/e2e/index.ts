// Client-Schnittstelle `E2E`/`createE2E` nach dem Vertrag M2 Scheibe 1 (Abschnitt „Client-Schnittstelle“).
// Der übrige Client importiert NUR dieses Modul (und die hier exportierten Typen), nie `ts-mls` direkt.

import { decode, encode, mlsMessageDecoder, privateKeyPackageEncoder, wireformats, type KeyPackage, type SignatureKeyPair } from "ts-mls";
import { createE2EApi, type E2EApi } from "./api";
import { fromBase64Url, toBase64Url } from "./base64url";
import { generateAccountKey, generateDeviceKey, generateOwnKeyPackage, randomDeviceId, SUITE_ID, type GeneratedKeyPackage } from "./device";
import { deviceListCanonicalBytes, signDeviceList, verifyDeviceList, type DeviceInfo, type DeviceId, type VerifiedDeviceList } from "./deviceList";
import { E2EError } from "./errors";
import { DeviceStorage } from "./storage";

export type { DeviceId, DeviceInfo, VerifiedDeviceList };
export { E2EError };

/** Wie viele normale KeyPackages `init` zu Beginn erzeugt und ab wann `replenishKeyPackages` nachlädt
 * (Vertrag: „25 KeyPackages + 1 Last-Resort“ bzw. „weniger als 10 Pakete übrig“). */
const INITIAL_KEY_PACKAGES = 25;
const REPLENISH_COUNT = 25;

export interface E2E {
  /** Öffnet bzw. legt den Gerätespeicher an. Beim ersten Mal: Geräte-, ggf. Kontoschlüssel, Registrierung (1),
   *  erste Geräteliste (5), 25 KeyPackages + 1 Last-Resort (2). Idempotent. */
  init(opts: { userId: string; displayName: string }): Promise<{ deviceId: DeviceId; isNewDevice: boolean }>;
  /** Lädt nach, wenn weniger als 10 Pakete übrig sind (auf e2e.key_packages_low). */
  replenishKeyPackages(): Promise<number>;
  /** Holt und prüft die Geräteliste (Signatur, Rollback, Kontoschlüssel gemerkt). Wirft E2EError. */
  fetchDeviceList(userId: string): Promise<VerifiedDeviceList>;
  /** Holt je Gerät eines Kontos ein KeyPackage (3); prüft jedes gegen die Geräteliste. Für S2. */
  claimKeyPackages(userId: string): Promise<{ deviceId: DeviceId; keyPackage: Uint8Array; lastResort: boolean }[]>;
  /** Löscht den lokalen Gerätespeicher (Abmelden mit „Gerät vergessen“). */
  wipe(): Promise<void>;
}

/** Unverschlüsselte Metadaten je Konto: die höchste gesehene `version` und der gemerkte `account_key`
 * (Vertrag: Rollback-Schutz, „Kontoschlüssel gewechselt“). Beides als base64url-Text in `meta`. */
interface SeenMeta {
  accountKey: string;
  maxVersion: number;
}

/** Serverkennung für den Datenbanknamen (Vertrag: `openspeakeasy-e2e-<serverkennung>-<user_id>`). In Tests
 * ohne echten Browserkontext (`location` undefiniert) ein fester Platzhalter. */
function serverId(): string {
  try {
    return location.host || "local";
  } catch {
    return "local";
  }
}

function bytesEqual(a: Uint8Array, b: Uint8Array): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
  return true;
}

class E2EImpl implements E2E {
  private storage: DeviceStorage | null = null;
  private userId = "";
  private deviceId = "";

  constructor(private api: E2EApi) {}

  private store(): DeviceStorage {
    if (!this.storage) throw new E2EError("storage", "init() wurde nicht aufgerufen.");
    return this.storage;
  }

  async init(opts: { userId: string; displayName: string }): Promise<{ deviceId: DeviceId; isNewDevice: boolean }> {
    this.userId = opts.userId;
    this.storage = await DeviceStorage.open(serverId(), opts.userId);

    const existingDeviceId = await this.storage.getMeta<string>("deviceId");
    if (existingDeviceId) {
      this.deviceId = existingDeviceId;
      return { deviceId: existingDeviceId, isNewDevice: false };
    }

    // Neues Gerät: Geräteschlüssel, device_id, ggf. Kontoschlüssel (dieses Gerät erzeugt ihn nur, wenn das
    // Konto noch keinen hat — in S1 hat ohnehin nur das erste Gerät eines Kontos den privaten Kontoschlüssel).
    const deviceKey = await generateDeviceKey();
    const deviceIdStr = toBase64Url(randomDeviceId());
    await this.storage.putSecret("device", new Uint8Array(deviceKey.signKey));
    await this.storage.putMeta("devicePublicKey", toBase64Url(deviceKey.publicKey));

    const accountKey = await generateAccountKey();
    await this.storage.putSecret("account", new Uint8Array(accountKey.signKey));
    await this.storage.putMeta("accountPublicKey", toBase64Url(accountKey.publicKey));

    try {
      await this.api.registerDevice({
        device_id: deviceIdStr,
        device_key: toBase64Url(deviceKey.publicKey),
        display_name: opts.displayName,
        account_key: toBase64Url(accountKey.publicKey),
      });
    } catch (e) {
      throw e instanceof E2EError ? e : new E2EError("server", String(e));
    }

    await this.storage.putMeta("deviceId", deviceIdStr);
    this.deviceId = deviceIdStr;

    // Erste Geräteliste (nur dieses eine Gerät), Version 1 (Endpunkt 5).
    const deviceInfo: DeviceInfo = { deviceId: deviceIdStr, deviceKey: deviceKey.publicKey, displayName: opts.displayName, addedAt: new Date().toISOString() };
    const canonicalBytes = deviceListCanonicalBytes({ userId: opts.userId, accountKey: accountKey.publicKey, version: 1, devices: [deviceInfo] });
    const signature = await signDeviceList(accountKey.signKey, canonicalBytes);
    await this.api.putDeviceList({ version: 1, list: toBase64Url(canonicalBytes), signature: toBase64Url(signature) });
    await this.storage.putMeta<SeenMeta>("seen:" + opts.userId, { accountKey: toBase64Url(accountKey.publicKey), maxVersion: 1 });

    // KeyPackages + Last-Resort (Endpunkt 2). identity = "<user_id>/<device_id>" (Auth-Regel, auth.ts).
    await this.generateAndUpload(deviceKey, INITIAL_KEY_PACKAGES);

    return { deviceId: deviceIdStr, isNewDevice: true };
  }

  /** Erzeugt `count` normale KeyPackages plus ein Last-Resort-Paket, speichert die privaten Teile lokal und
   * lädt die öffentlichen hoch (Endpunkt 2). */
  private async generateAndUpload(deviceKey: SignatureKeyPair, count: number): Promise<number> {
    const store = this.store();
    const identity = `${this.userId}/${this.deviceId}`;
    const packages: GeneratedKeyPackage[] = [];
    for (let i = 0; i < count; i++) packages.push(await generateOwnKeyPackage(deviceKey, identity));
    const lastResort = await generateOwnKeyPackage(deviceKey, identity);

    for (const pkg of [...packages, lastResort]) {
      // Lokaler Name für den privaten Teil: ein Zähler reicht in S1 (es gibt noch keinen echten `ref`-Abgleich
      // mit dem Server-KeyPackageRef, das kommt mit der Verwendung der Pakete in S2).
      const localRef = toBase64Url(crypto.getRandomValues(new Uint8Array(8)));
      const encoded = encode(privateKeyPackageEncoder, pkg.privatePackage);
      await store.putSecret("kp:" + localRef, encoded);
    }
    await this.api.uploadKeyPackages(this.deviceId, {
      key_packages: packages.map((p) => toBase64Url(p.wire)),
      last_resort: toBase64Url(lastResort.wire),
    });
    return packages.length;
  }

  async replenishKeyPackages(): Promise<number> {
    const store = this.store();
    const deviceKeyBytes = await store.getSecret("device");
    const devicePublicKeyStr = await store.getMeta<string>("devicePublicKey");
    if (!deviceKeyBytes || !devicePublicKeyStr) throw new E2EError("storage", "Kein Geräteschlüssel gespeichert.");
    const deviceKey: SignatureKeyPair = { signKey: deviceKeyBytes, publicKey: fromBase64Url(devicePublicKeyStr) };
    return this.generateAndUpload(deviceKey, REPLENISH_COUNT);
  }

  async fetchDeviceList(userId: string): Promise<VerifiedDeviceList> {
    const store = this.store();
    const res = await this.api.getDeviceList(userId);
    const seenMeta = await store.getMeta<SeenMeta>("seen:" + userId);
    const accountKey = fromBase64Url(res.account_key);
    // Bugfix (Playwright-Test gegen den echten Server, siehe Bericht): GET liefert `list` WÖRTLICH als
    // UTF-8-Text der kanonischen Bytes (Vertrag: "Die Bytes werden wörtlich geliefert"; Server-Test
    // internal/httpapi/e2e_test.go prüft `m["list"] != string(canon)`), NICHT base64url — anders als beim
    // PUT-Endpunkt, der `list` base64url-kodiert erwartet. Nur UTF-8-Kodierung, kein fromBase64Url hier.
    const listBytes = new TextEncoder().encode(res.list);
    const verified = await verifyDeviceList(
      { userId: res.user_id, accountKey, version: res.version, list: listBytes, signature: fromBase64Url(res.signature) },
      { version: seenMeta?.maxVersion ?? null, accountKey: seenMeta ? fromBase64Url(seenMeta.accountKey) : null },
    );
    await store.putMeta<SeenMeta>("seen:" + userId, { accountKey: res.account_key, maxVersion: Math.max(seenMeta?.maxVersion ?? 0, res.version) });
    return verified;
  }

  async claimKeyPackages(userId: string): Promise<{ deviceId: DeviceId; keyPackage: Uint8Array; lastResort: boolean }[]> {
    // Gegen die geprüfte Geräteliste validieren (Vertrag: „prüft jedes gegen die Geräteliste“, Grundlage für S2).
    const list = await this.fetchDeviceList(userId);
    const res = await this.api.claimKeyPackages(userId);
    const out: { deviceId: DeviceId; keyPackage: Uint8Array; lastResort: boolean }[] = [];
    for (const item of res.key_packages) {
      const device = list.devices.find((d) => d.deviceId === item.device_id);
      if (!device) throw new E2EError("unknown_device", `Gerät ${item.device_id} steht nicht in der geprüften Geräteliste.`);
      const wireBytes = fromBase64Url(item.key_package);
      const msg = decode(mlsMessageDecoder, wireBytes);
      if (!msg) throw new E2EError("key_mismatch", "KeyPackage konnte nicht gelesen werden.");
      if (msg.wireformat !== wireformats.mls_key_package) throw new E2EError("key_mismatch", "Antwort ist kein KeyPackage.");
      const kp: KeyPackage = msg.keyPackage;
      if (kp.cipherSuite !== SUITE_ID) throw new E2EError("key_mismatch", "Falsche Ciphersuite im KeyPackage.");
      if (!bytesEqual(kp.leafNode.signaturePublicKey, device.deviceKey)) throw new E2EError("key_mismatch", "signature_key des KeyPackages stimmt nicht mit dem device_key überein.");
      out.push({ deviceId: item.device_id, keyPackage: wireBytes, lastResort: item.last_resort });
    }
    return out;
  }

  async wipe(): Promise<void> {
    if (this.storage) this.storage.close();
    this.storage = null;
    await DeviceStorage.wipe(serverId(), this.userId);
  }
}

export function createE2E(api: { fetch: typeof fetch }): E2E {
  return new E2EImpl(createE2EApi(api.fetch));
}
