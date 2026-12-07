// jsdom hat kein IndexedDB; fake-indexeddb/auto hängt eine Nachbildung an globalThis (Vertrag Punkt 4: "fake-
// indexeddb, falls nötig, als Dev-Abhängigkeit"). Muss vor dem Import von storage.ts geladen sein.
import "fake-indexeddb/auto";
import { describe, expect, it } from "vitest";
import { DeviceStorage } from "./storage";

describe("DeviceStorage (verschlüsselter Speicher in IndexedDB)", () => {
  let n = 0;
  function freshIds() {
    n++;
    return { server: `server${n}.example.org`, user: `@nutzer${n}:server${n}.example.org` };
  }

  it("der AES-GCM-Wickelschlüssel ist nicht exportierbar und bleibt es nach dem Wiederöffnen", async () => {
    const { server, user } = freshIds();
    const store1 = await DeviceStorage.open(server, user);
    expect(store1.wrapKeyForTests.extractable).toBe(false);
    expect(store1.wrapKeyForTests.algorithm.name).toBe("AES-GCM");
    store1.close();

    const store2 = await DeviceStorage.open(server, user); // derselbe Speicher, Schlüssel wiederverwendet
    expect(store2.wrapKeyForTests.extractable).toBe(false);
  });

  it("ein gespeichertes Geheimnis lässt sich wieder entschlüsseln, mit demselben Inhalt", async () => {
    const { server, user } = freshIds();
    const store = await DeviceStorage.open(server, user);
    const secret = new Uint8Array([1, 2, 3, 4, 5, 250, 251, 252]);
    const copy = new Uint8Array(secret); // putSecret leert sein Argument, Vergleich braucht eine Kopie
    await store.putSecret("device", copy);
    const got = await store.getSecret("device");
    expect(got).toEqual(secret);
  });

  it("putSecret leert das übergebene Uint8Array danach (Vertrag: zeroOutUint8Array nach Gebrauch)", async () => {
    const { server, user } = freshIds();
    const store = await DeviceStorage.open(server, user);
    const secret = new Uint8Array([9, 9, 9, 9]);
    await store.putSecret("device", secret);
    expect(secret).toEqual(new Uint8Array([0, 0, 0, 0]));
  });

  it("ein unbekanntes Geheimnis liefert undefined, keinen Fehler", async () => {
    const { server, user } = freshIds();
    const store = await DeviceStorage.open(server, user);
    expect(await store.getSecret("nie-gespeichert")).toBeUndefined();
  });

  it("meta ist unverschlüsselt und direkt lesbar (eigene Geräte-ID, gesehene Version)", async () => {
    const { server, user } = freshIds();
    const store = await DeviceStorage.open(server, user);
    await store.putMeta("deviceId", "ZGV2aWNlMTIzNDU2");
    expect(await store.getMeta<string>("deviceId")).toBe("ZGV2aWNlMTIzNDU2");
  });

  it("der gespeicherte Zustand in IndexedDB enthält den privaten Schlüssel nicht im Klartext", async () => {
    const { server, user } = freshIds();
    const store = await DeviceStorage.open(server, user);
    const privateKey = new Uint8Array(32).fill(42); // ein erkennbares Muster, das NICHT im Speicher auftauchen darf
    await store.putSecret("device", new Uint8Array(privateKey));

    // Rohdump der gesamten Datenbank: keine Zeichenkette/kein Byte-Array im Dump darf das Klartextmuster enthalten.
    const dbName = `openspeakeasy-e2e-${server}-${user}`;
    const raw = await rawDump(dbName);
    expect(containsBytePattern(raw, privateKey)).toBe(false);
  });
});

/** Liest jeden Eintrag jedes Object Stores der Datenbank als rohen String/Zahlen-Dump (für die Klartext-Prüfung). */
async function rawDump(dbName: string): Promise<string> {
  const db = await new Promise<IDBDatabase>((resolve, reject) => {
    const req = indexedDB.open(dbName);
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error);
  });
  const parts: string[] = [];
  for (const storeName of Array.from(db.objectStoreNames)) {
    const entries = await new Promise<unknown[]>((resolve, reject) => {
      const tx = db.transaction(storeName, "readonly");
      const out: unknown[] = [];
      const cursorReq = tx.objectStore(storeName).openCursor();
      cursorReq.onsuccess = () => {
        const cursor = cursorReq.result;
        if (cursor) {
          out.push(cursor.value);
          cursor.continue();
        } else resolve(out);
      };
      cursorReq.onerror = () => reject(cursorReq.error);
    });
    parts.push(JSON.stringify(entries, (_k, v) => (v instanceof CryptoKey ? "[CryptoKey]" : v)));
  }
  db.close();
  return parts.join("\n");
}

/** Sucht die Byte-Folge `pattern` als zusammenhängende Ziffernfolge im Dump (deckt `ct`/`iv`-Arrays aus Zahlen ab). */
function containsBytePattern(dump: string, pattern: Uint8Array): boolean {
  return dump.includes(Array.from(pattern).join(","));
}
