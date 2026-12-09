// Verschlüsselter Gerätespeicher in IndexedDB (Vertrag M2 Scheibe 1, Abschnitt „Speicher in IndexedDB“).
// Datenbank `openspeakeasy-e2e-<serverkennung>-<user_id>`, drei Stores: `wrap` (der AES-GCM-Schlüssel
// selbst, nicht exportierbar), `secrets` (verschlüsselte private Schlüssel) und `meta` (unverschlüsselt:
// eigene Geräte-ID, je Konto die höchste gesehene Version und der gemerkte Kontoschlüssel).

import { E2EError } from "./errors";

const WRAP_STORE = "wrap";
const SECRETS_STORE = "secrets";
const META_STORE = "meta";
const WRAP_KEY_NAME = "key";

function openDb(name: string): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(name, 1);
    req.onupgradeneeded = () => {
      const db = req.result;
      if (!db.objectStoreNames.contains(WRAP_STORE)) db.createObjectStore(WRAP_STORE);
      if (!db.objectStoreNames.contains(SECRETS_STORE)) db.createObjectStore(SECRETS_STORE);
      if (!db.objectStoreNames.contains(META_STORE)) db.createObjectStore(META_STORE);
    };
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(new E2EError("storage", "IndexedDB konnte nicht geöffnet werden: " + String(req.error)));
  });
}

function idbGet<T>(db: IDBDatabase, store: string, key: string): Promise<T | undefined> {
  return new Promise((resolve, reject) => {
    const tx = db.transaction(store, "readonly");
    const req = tx.objectStore(store).get(key);
    req.onsuccess = () => resolve(req.result as T | undefined);
    req.onerror = () => reject(new E2EError("storage", "Lesen aus IndexedDB fehlgeschlagen: " + String(req.error)));
  });
}

function idbPut(db: IDBDatabase, store: string, key: string, value: unknown): Promise<void> {
  return new Promise((resolve, reject) => {
    const tx = db.transaction(store, "readwrite");
    tx.objectStore(store).put(value, key);
    tx.oncomplete = () => resolve();
    tx.onerror = () => reject(new E2EError("storage", "Schreiben in IndexedDB fehlgeschlagen: " + String(tx.error)));
  });
}

/** Kopiert in einen frischen `ArrayBuffer` (TypeScript lässt `SubtleCrypto` keine Views auf `SharedArrayBuffer`
 * zu; unsere Bytes sind nie geteilt, aber der Typ von `Uint8Array` lässt das offen). */
function toArrayBufferView(bytes: Uint8Array): Uint8Array<ArrayBuffer> {
  const copy = new Uint8Array(bytes.length);
  copy.set(bytes);
  return copy;
}

function idbDeleteDatabase(name: string): Promise<void> {
  return new Promise((resolve, reject) => {
    const req = indexedDB.deleteDatabase(name);
    req.onsuccess = () => resolve();
    req.onerror = () => reject(new E2EError("storage", "Löschen der Datenbank fehlgeschlagen: " + String(req.error)));
    req.onblocked = () => resolve(); // andere Tabs halten sie noch offen; der Inhalt verschwindet trotzdem
  });
}

interface EncryptedSecret {
  v: 1;
  iv: number[]; // 12 Byte, als Array (IndexedDB speichert Uint8Array ohnehin strukturiert, aber so bleibt es einfach überprüfbar)
  ct: number[];
}

/** Ein geöffneter Gerätespeicher: kapselt die IndexedDB-Verbindung und den AES-GCM-Wickelschlüssel. */
export class DeviceStorage {
  private constructor(
    private db: IDBDatabase,
    private wrapKey: CryptoKey,
  ) {}

  /** Öffnet (und legt beim ersten Mal an) den Speicher für `userId` auf diesem Server. Der Wickelschlüssel
   * wird beim allerersten Öffnen erzeugt (`extractable: false`) und danach wiederverwendet. */
  static async open(serverId: string, userId: string): Promise<DeviceStorage> {
    const dbName = `openspeakeasy-e2e-${serverId}-${userId}`;
    const db = await openDb(dbName);
    let wrapKey = await idbGet<CryptoKey>(db, WRAP_STORE, WRAP_KEY_NAME);
    if (!wrapKey) {
      wrapKey = await crypto.subtle.generateKey({ name: "AES-GCM", length: 256 }, false, ["encrypt", "decrypt"]);
      await idbPut(db, WRAP_STORE, WRAP_KEY_NAME, wrapKey);
    }
    return new DeviceStorage(db, wrapKey);
  }

  /** Verschlüsselt `plaintext` unter einem frischen zufälligen `iv`, AAD = UTF-8 von `name` (bindet den
   * Geheimnisnamen an den Geheimtext, Vertrag). Leert `plaintext` danach (`zeroOutUint8Array`-Vorgabe). */
  async putSecret(name: string, plaintext: Uint8Array): Promise<void> {
    const iv = crypto.getRandomValues(new Uint8Array(12));
    const aad = new TextEncoder().encode(name);
    const ctBuf = await crypto.subtle.encrypt({ name: "AES-GCM", iv, additionalData: aad }, this.wrapKey, toArrayBufferView(plaintext));
    const entry: EncryptedSecret = { v: 1, iv: Array.from(iv), ct: Array.from(new Uint8Array(ctBuf)) };
    await idbPut(this.db, SECRETS_STORE, name, entry);
    plaintext.fill(0xff);
    plaintext.fill(0x00);
  }

  /** Entschlüsselt ein zuvor gespeichertes Geheimnis, oder `undefined`, wenn es keines gibt. */
  async getSecret(name: string): Promise<Uint8Array | undefined> {
    const entry = await idbGet<EncryptedSecret>(this.db, SECRETS_STORE, name);
    if (!entry) return undefined;
    const iv = new Uint8Array(entry.iv);
    const ct = new Uint8Array(entry.ct);
    const aad = new TextEncoder().encode(name);
    try {
      const ptBuf = await crypto.subtle.decrypt({ name: "AES-GCM", iv, additionalData: aad }, this.wrapKey, ct);
      return new Uint8Array(ptBuf);
    } catch {
      throw new E2EError("storage", `Geheimnis "${name}" konnte nicht entschlüsselt werden.`);
    }
  }

  /** Alle Schlüssel in `secrets`, deren Name mit `prefix` beginnt (S2: private KeyPackages `kp:<lokale
   * Kennung>` wiederfinden, siehe Begründung in index.ts/group.ts — S1 kannte dafür keinen Bedarf, weil
   * nichts die privaten Pakete je wieder einzeln brauchte). Nur Namen, keine Werte (die bleiben verschlüsselt,
   * bis `getSecret` sie einzeln entschlüsselt). */
  async listSecretNames(prefix: string): Promise<string[]> {
    return new Promise((resolve, reject) => {
      const tx = this.db.transaction(SECRETS_STORE, "readonly");
      const req = tx.objectStore(SECRETS_STORE).getAllKeys();
      req.onsuccess = () => resolve((req.result as string[]).filter((k) => k.startsWith(prefix)));
      req.onerror = () => reject(new E2EError("storage", "Auflisten der Schlüssel in IndexedDB fehlgeschlagen: " + String(req.error)));
    });
  }

  /** Löscht ein einzelnes Geheimnis (S2: ein privates KeyPackage ist nach dem Beitritt verbraucht, Vertrag
   * RFC 9420 §16.8 „ein KeyPackage wird nur einmal verwendet“ — Last-Resort ausgenommen, das bleibt liegen
   * und wird deshalb über diese Methode nie entfernt, siehe group.ts). */
  async deleteSecret(name: string): Promise<void> {
    return new Promise((resolve, reject) => {
      const tx = this.db.transaction(SECRETS_STORE, "readwrite");
      tx.objectStore(SECRETS_STORE).delete(name);
      tx.oncomplete = () => resolve();
      tx.onerror = () => reject(new E2EError("storage", "Löschen in IndexedDB fehlgeschlagen: " + String(tx.error)));
    });
  }

  async getMeta<T>(key: string): Promise<T | undefined> {
    return idbGet<T>(this.db, META_STORE, key);
  }

  async putMeta<T>(key: string, value: T): Promise<void> {
    await idbPut(this.db, META_STORE, key, value);
  }

  /** Der nicht exportierbare Wickelschlüssel, nur für Tests (`extractable === false` prüfen). */
  get wrapKeyForTests(): CryptoKey {
    return this.wrapKey;
  }

  // ---- M2 Scheibe 5 (Vertrag docs/entwicklung/m2-s5-vertrag.md Abschnitt 2): Sicherungsschlüssel ----
  //
  // `backup_key` liegt wie jedes andere Geheimnis in `secrets` (Vertrag: "als Geheimnis backup_key im
  // secrets-Store von storage.ts (DeviceStorage.putSecret('backup_key', …))") — diese drei Methoden sind
  // nur benannte, typsichere Hüllen um `putSecret`/`getSecret`/`deleteSecret`, kein neuer Mechanismus.

  /** Speichert den 32-Byte-Sicherungsschlüssel (Vertrag Abschnitt 2). Leert `backupKey` danach (wie `putSecret`). */
  async putBackupKey(backupKey: Uint8Array): Promise<void> {
    if (backupKey.length !== 32) throw new E2EError("storage", `Sicherungsschlüssel muss 32 Byte sein, nicht ${backupKey.length}.`);
    await this.putSecret("backup_key", backupKey);
  }

  /** Liefert den lokal gespeicherten Sicherungsschlüssel, oder `undefined`, wenn dieses Gerät (noch)
   * keinen hat (Vertrag 3.4: vor der Migration/Kopplung). */
  async getBackupKey(): Promise<Uint8Array | undefined> {
    return this.getSecret("backup_key");
  }

  /** Schließt die Verbindung (nötig vor `wipe`, sonst bleibt die Löschung auf diesem Tab blockiert). */
  close(): void {
    this.db.close();
  }

  /** Löscht den gesamten lokalen Gerätespeicher (Vertrag: `wipe`, „Gerät vergessen“). */
  static async wipe(serverId: string, userId: string): Promise<void> {
    await idbDeleteDatabase(`openspeakeasy-e2e-${serverId}-${userId}`);
  }
}
