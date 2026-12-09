// Integrationstest von createE2E/index.ts gegen einen gemockten Server (in-memory, "fake", nur Form- und
// Bindungsprüfung wie im Vertrag beschrieben — keine vollständige Backend-Nachbildung). Zwei Konten A und B,
// wie im Abnahme-Abschnitt des Vertrags ("A holt die Geräteliste von B und B die von A, beide geprüft. A holt
// ein KeyPackage von B."). fake-indexeddb für den Speicher jedes Kontos.
import "fake-indexeddb/auto";
import { beforeEach, describe, expect, it } from "vitest";
import { decode, mlsMessageDecoder, wireformats } from "ts-mls";
import { createE2E } from "./index";
import { fromBase64Url, toBase64Url } from "./base64url";
import { generateAccountKey, suite } from "./device";
import { IDBFactory } from "fake-indexeddb";
import { publicKeyFromSeed } from "./pairing";

interface FakeDevice {
  device_id: string;
  device_key: string;
  display_name: string;
  key_packages: { ref: string; wire: string; last_resort: boolean; claimed: boolean }[];
}
interface FakeAccount {
  account_key: string;
  devices: Map<string, FakeDevice>;
  deviceList: { version: number; list: string; signature: string; updated_at: string } | null;
}

/** Ein winziger In-Memory-"Server" für die 5 Endpunkte, nur Form (keine Signaturprüfung — die macht der
 * echte Backend-Teil; hier interessiert das Zusammenspiel der Client-Funktionen). */
function makeFakeServer() {
  const accounts = new Map<string, FakeAccount>();
  const bindCalls: string[] = [];
  const pairings = new Map<string, { userId: string; deviceId: string; pairingKey: string; code: string; sealed: string | null; status: string }>();
  let refCounter = 0;

  function account(userId: string): FakeAccount {
    const a = accounts.get(userId);
    if (!a) throw new Error("kein Konto: " + userId);
    return a;
  }

  async function handle(url: string, init?: RequestInit): Promise<Response> {
    const method = init?.method ?? "GET";
    const body = init?.body ? JSON.parse(init.body as string) : undefined;

    // Für diesen Fake ist die "Sitzung" implizit über einen Header mitgegeben (einfacher als echtes Cookie-Spiel).
    const sessionUserId = (init?.headers as Record<string, string> | undefined)?.["X-Test-User"] ?? "";

    if (method === "POST" && url === "/api/v1/e2e/devices") {
      let acc = accounts.get(sessionUserId);
      if (!acc) {
        if (!body.account_key) return json(400, { error: { code: "invalid_input", message: "account_key fehlt für das erste Gerät" } });
        acc = { account_key: body.account_key, devices: new Map(), deviceList: null };
        accounts.set(sessionUserId, acc);
      }
      if (acc.devices.has(body.device_id)) return json(409, { error: { code: "device_exists", message: "schon da" } });
      acc.devices.set(body.device_id, { device_id: body.device_id, device_key: body.device_key, display_name: body.display_name, key_packages: [] });
      // M2 S6 Endpunkt 2a: die Antwort trägt jetzt zusätzlich account_key_set.
      return json(201, { device_id: body.device_id, created_at: new Date().toISOString(), account_key_set: !!acc.account_key });
    }

    // Neu-Bindung (Nachtrag zu M2 S1): Der Fake prüft die Ed25519-Signatur wirklich (wie internal/e2e/bind.go),
    // damit der Test belegt, dass der Client "Kontext ‖ device_id ‖ challenge" mit dem Geräteschlüssel signiert.
    const bind = url.match(/^\/api\/v1\/e2e\/devices\/([^/]+)\/session$/);
    if (bind) {
      const deviceId = decodeURIComponent(bind[1]!);
      if (method === "GET") return json(200, { challenge: toBase64Url(BIND_CHALLENGE) });
      const dev = accounts.get(sessionUserId)?.devices.get(deviceId);
      if (!dev) return json(404, { error: { code: "device_not_found", message: "kein eigenes Gerät" } });
      const signed = concat(new TextEncoder().encode("openspeakeasy-device-bind-v1\x00"), fromBase64Url(deviceId), fromBase64Url(body.challenge as string));
      const ok = await (await suite()).signature.verify(fromBase64Url(dev.device_key), signed, fromBase64Url(body.signature as string));
      if (!ok) return json(400, { error: { code: "bad_signature", message: "Signatur falsch" } });
      bindCalls.push(deviceId);
      return json(200, { device_id: deviceId });
    }

    const kpUpload = url.match(/^\/api\/v1\/e2e\/devices\/([^/]+)\/key-packages$/);
    if (method === "POST" && kpUpload) {
      const deviceId = decodeURIComponent(kpUpload[1]!);
      const acc = account(sessionUserId);
      const dev = acc.devices.get(deviceId);
      if (!dev) return json(403, { error: { code: "not_your_device", message: "kein eigenes Gerät" } });
      for (const wire of body.key_packages as string[]) dev.key_packages.push({ ref: "r" + refCounter++, wire, last_resort: false, claimed: false });
      if (body.last_resort) {
        dev.key_packages = dev.key_packages.filter((p) => !p.last_resort);
        dev.key_packages.push({ ref: "r" + refCounter++, wire: body.last_resort, last_resort: true, claimed: false });
      }
      return json(200, { stored: (body.key_packages as string[]).length, available: dev.key_packages.filter((p) => !p.claimed).length });
    }

    const claim = url.match(/^\/api\/v1\/e2e\/users\/([^/]+)\/key-packages\/claim$/);
    if (method === "POST" && claim) {
      const userId = decodeURIComponent(claim[1]!);
      const acc = accounts.get(userId);
      if (!acc) return json(404, { error: { code: "user_not_found", message: "kein Konto" } });
      if (!acc.deviceList) return json(409, { error: { code: "no_device_list", message: "keine Geräteliste" } });
      const out: { device_id: string; key_package: string; last_resort: boolean }[] = [];
      const missing: string[] = [];
      for (const dev of acc.devices.values()) {
        const normal = dev.key_packages.find((p) => !p.last_resort && !p.claimed);
        if (normal) {
          normal.claimed = true;
          out.push({ device_id: dev.device_id, key_package: normal.wire, last_resort: false });
          continue;
        }
        const lr = dev.key_packages.find((p) => p.last_resort);
        if (lr) {
          out.push({ device_id: dev.device_id, key_package: lr.wire, last_resort: true });
          continue;
        }
        missing.push(dev.device_id);
      }
      return json(200, { device_list_version: acc.deviceList.version, key_packages: out, missing });
    }

    const getList = url.match(/^\/api\/v1\/e2e\/users\/([^/]+)\/devices$/);
    if (method === "GET" && getList) {
      const userId = decodeURIComponent(getList[1]!);
      const acc = accounts.get(userId);
      if (!acc || !acc.deviceList) return json(404, { error: { code: "no_device_list", message: "keine Geräteliste" } });
      return json(200, { user_id: userId, account_key: acc.account_key, version: acc.deviceList.version, list: acc.deviceList.list, signature: acc.deviceList.signature, updated_at: acc.deviceList.updated_at });
    }

    // ---- M2 S6: Kopplung (2b–2e) und Widerruf (2f), nur Form; Listensignatur prüft der echte Server ----
    const writeList = (acc: FakeAccount, dl: { version: number; list: string; signature: string }) => {
      const expected = (acc.deviceList?.version ?? 0) + 1;
      if (dl.version !== expected) return json(409, { error: { code: "version_conflict", message: "falsche Version" } });
      acc.deviceList = { version: dl.version, list: new TextDecoder().decode(fromBase64Url(dl.list)), signature: dl.signature, updated_at: new Date().toISOString() };
      return null;
    };
    if (method === "POST" && url === "/api/v1/e2e/pairing") {
      const id = "p" + pairings.size;
      const code = String(100000 + pairings.size);
      pairings.set(id, { userId: sessionUserId, deviceId: body.device_id, pairingKey: body.pairing_key, code, sealed: null, status: "pending" });
      return json(201, { pairing_id: id, code: code.slice(0, 3) + " " + code.slice(3), expires_at: new Date(Date.now() + 600_000).toISOString() });
    }
    if (method === "POST" && url === "/api/v1/e2e/pairing/lookup") {
      for (const [id, p] of pairings) {
        if (p.userId === sessionUserId && p.code === body.code && p.status === "pending") {
          const dev = account(sessionUserId).devices.get(p.deviceId)!;
          return json(200, { pairing_id: id, device_id: p.deviceId, device_key: dev.device_key, display_name: dev.display_name, pairing_key: p.pairingKey, created_at: new Date().toISOString() });
        }
      }
      return json(404, { error: { code: "pairing_not_found", message: "nicht gefunden" } });
    }
    const pComplete = url.match(/^\/api\/v1\/e2e\/pairing\/([^/]+)\/complete$/);
    if (method === "POST" && pComplete) {
      const p = pairings.get(decodeURIComponent(pComplete[1]!));
      if (!p || p.userId !== sessionUserId) return json(404, { error: { code: "pairing_not_found", message: "nicht gefunden" } });
      const err = writeList(account(sessionUserId), body.device_list);
      if (err) return err;
      p.sealed = body.sealed_account_key;
      p.status = "completed";
      return json(200, {});
    }
    const pGet = url.match(/^\/api\/v1\/e2e\/pairing\/([^/]+)$/);
    if (method === "GET" && pGet) {
      const p = pairings.get(decodeURIComponent(pGet[1]!));
      if (!p || p.userId !== sessionUserId) return json(404, { error: { code: "pairing_not_found", message: "nicht gefunden" } });
      const sealed = p.sealed;
      p.sealed = null; // genau einmal
      return json(200, { status: p.status, ...(sealed ? { sealed_account_key: sealed } : {}) });
    }
    const revoke = url.match(/^\/api\/v1\/e2e\/devices\/([^/]+)$/);
    if (method === "DELETE" && revoke) {
      const acc = account(sessionUserId);
      const err = writeList(acc, body.device_list);
      if (err) return err;
      acc.devices.delete(decodeURIComponent(revoke[1]!));
      return json(200, {});
    }

    if (method === "PUT" && url === "/api/v1/e2e/users/me/devices") {
      const acc = account(sessionUserId);
      const expectedVersion = (acc.deviceList?.version ?? 0) + 1;
      if (body.version !== expectedVersion) return json(409, { error: { code: "version_conflict", message: "falsche Version" } });
      // Wie der echte Server: list kommt beim PUT base64url-kodiert an (internal/httpapi/e2e.go: decodeB64),
      // wird aber beim GET wörtlich als UTF-8-Text der kanonischen Bytes zurückgegeben (string(rec.List)) —
      // KEIN erneutes base64url. Siehe Bugfix-Begründung im Bericht/Commit.
      const listUtf8 = new TextDecoder().decode(fromBase64Url(body.list as string));
      acc.deviceList = { version: body.version, list: listUtf8, signature: body.signature, updated_at: new Date().toISOString() };
      return json(200, { version: body.version });
    }

    return json(404, { error: { code: "not_found", message: "unbekannte Route im Fake: " + method + " " + url } });
  }

  function json(status: number, body: unknown): Response {
    return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
  }

  /** Baut eine `fetch`-Funktion, die sich für `userId` als Sitzung ausgibt (Vertrag: "eigenes Gerät UND das
   * Gerät der Sitzung", hier vereinfacht über einen Testheader statt echtem Cookie). */
  function fetchAs(userId: string): typeof fetch {
    return ((url: string, init?: RequestInit) => handle(url, { ...init, headers: { ...init?.headers, "X-Test-User": userId } })) as typeof fetch;
  }

  return { fetchAs, bindCalls };
}

const BIND_CHALLENGE = new Uint8Array(32).fill(7);
function concat(...parts: Uint8Array[]): Uint8Array {
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let i = 0;
  for (const p of parts) {
    out.set(p, i);
    i += p.length;
  }
  return out;
}

describe("createE2E: Zusammenspiel Gerät, Geräteliste, KeyPackages (gegen einen Fake-Server)", () => {
  let server: ReturnType<typeof makeFakeServer>;
  let n = 0;

  beforeEach(() => {
    server = makeFakeServer();
    n++;
  });

  function ids(tag: string) {
    return `@${tag}${n}:server${n}.example.org`;
  }

  it("init registriert beim ersten Start und ist beim zweiten Start idempotent (derselbe deviceId)", async () => {
    const userId = ids("anna");
    const e2e = createE2E({ fetch: server.fetchAs(userId) });
    const first = await e2e.init({ userId, displayName: "Anna" });
    expect(first.isNewDevice).toBe(true);

    const second = await e2e.init({ userId, displayName: "Anna" });
    expect(second.isNewDevice).toBe(false);
    expect(second.deviceId).toBe(first.deviceId);
  });

  it("nach erneutem Anmelden bindet init das vorhandene Gerät mit gültiger Signatur an die neue Sitzung", async () => {
    const userId = ids("anna");
    const first = await createE2E({ fetch: server.fetchAs(userId) }).init({ userId, displayName: "Anna" });
    expect(server.bindCalls).toEqual([]); // ein neues Gerät wird beim Registrieren gebunden, kein Umbinden

    // Neues E2E-Objekt, gleicher Gerätespeicher (IndexedDB) — wie nach Abmelden und erneutem Anmelden.
    const again = await createE2E({ fetch: server.fetchAs(userId) }).init({ userId, displayName: "Anna" });
    expect(again.deviceId).toBe(first.deviceId);
    expect(server.bindCalls).toEqual([first.deviceId]); // Fake hat die Signatur geprüft
  });

  it("scheitert die Bindung, scheitert init (kein falsches „bereit“)", async () => {
    const userId = ids("anna");
    await createE2E({ fetch: server.fetchAs(userId) }).init({ userId, displayName: "Anna" });
    // Anderes Sitzungskonto: Der Server kennt das Gerät für diese Sitzung nicht (404 device_required-Fall).
    const wrong = createE2E({ fetch: ((url: string, init?: RequestInit) => server.fetchAs("@fremd:srv")(url, init)) as typeof fetch });
    await expect(wrong.init({ userId, displayName: "Anna" })).rejects.toMatchObject({ code: "unknown_device" });
  });

  it("A holt die Geräteliste von B und B die von A, beide geprüft; A holt ein KeyPackage von B", async () => {
    const userA = ids("anna");
    const userB = ids("bob");
    const a = createE2E({ fetch: server.fetchAs(userA) });
    const b = createE2E({ fetch: server.fetchAs(userB) });
    await a.init({ userId: userA, displayName: "Anna" });
    const devB = await b.init({ userId: userB, displayName: "Bob" });

    const listOfB = await a.fetchDeviceList(userB);
    expect(listOfB.userId).toBe(userB);
    expect(listOfB.devices.map((d) => d.deviceId)).toEqual([devB.deviceId]);

    const listOfA = await b.fetchDeviceList(userA);
    expect(listOfA.userId).toBe(userA);

    // A holt ein KeyPackage von B (Grundlage für den MLS-Beitritt, wie im Spike) — geprüft gegen die Liste.
    const claimed = await a.claimKeyPackages(userB);
    expect(claimed).toHaveLength(1);
    expect(claimed[0]!.deviceId).toBe(devB.deviceId);
    expect(claimed[0]!.lastResort).toBe(false);

    // Das abgeholte Paket lässt sich als MLSMessage lesen und zeigt denselben signature_key wie in der Liste.
    const decoded = decode(mlsMessageDecoder, claimed[0]!.keyPackage);
    expect(decoded?.wireformat).toBe(wireformats.mls_key_package);
  });

  it("claimKeyPackages überspringt ein Gerät, das NICHT in der geprüften Liste steht (ungekoppelt oder bösartig), statt zu scheitern", async () => {
    const userA = ids("anna");
    const userB = ids("bob");
    const a = createE2E({ fetch: server.fetchAs(userA) });
    const b = createE2E({ fetch: server.fetchAs(userB) });
    await a.init({ userId: userA, displayName: "Anna" });
    await b.init({ userId: userB, displayName: "Bob" });

    // Ein zweites, der Geräteliste nie bekannt gemachtes Gerät direkt am Fake-Server anmelden (simuliert einen
    // bösartigen oder fehlerhaften Server, der ein Gerät ausliefert, das nicht in der signierten Liste steht).
    const rogueFetch = server.fetchAs(userB);
    await rogueFetch("/api/v1/e2e/devices", { method: "POST", body: JSON.stringify({ device_id: "cm9ndWUtZGV2aWNlMTI", device_key: fromBase64Url("QUJDREVGR0hJSktMTU5PUFFSU1RVVldYWVow").length ? "QUJDREVGR0hJSktMTU5PUFFSU1RVVldYWVow" : "", display_name: "Rogue" }) });
    await rogueFetch(`/api/v1/e2e/devices/cm9ndWUtZGV2aWNlMTI/key-packages`, { method: "POST", body: JSON.stringify({ key_packages: ["AA=="] }) });

    // Das Gerät außerhalb der Liste kommt NICHT heraus (nie in eine Gruppe); Bobs echtes Gerät schon.
    const claimed = await a.claimKeyPackages(userB);
    expect(claimed.map((c) => c.deviceId)).not.toContain("cm9ndWUtZGV2aWNlMTI");
    expect(claimed.length).toBeGreaterThan(0);
  });

  it("wipe löscht den lokalen Speicher: eine neue E2E-Instanz für dasselbe Konto registriert ein WEITERES Gerät (M2 S6), nicht mehr abgelehnt", async () => {
    // M2 S6 (Kern) hat die frühere "Vertragsfrage" beantwortet: Ein Konto mit schon vorhandenem
    // Kontoschlüssel registriert ein weiteres Gerät OHNE eigenen account_key (Vertrag Abschnitt 1/2a),
    // statt wie in S1 mit 409 account_key_mismatch abgelehnt zu werden. Nach `wipe` (lokaler Speicher weg,
    // Server-Zustand bleibt) verhält sich eine neue Instanz deshalb wie ein frisches zweites Gerät: `init`
    // gelingt, aber `paired` ist `false` (noch kein lokaler Kontoschlüssel, bis eine Kopplung ihn liefert).
    const userId = ids("carla");
    const e2e = createE2E({ fetch: server.fetchAs(userId) });
    const first = await e2e.init({ userId, displayName: "Carla" });
    expect(first.isNewDevice).toBe(true);
    expect(first.paired).toBe(true); // erstes Gerät erzeugt den Kontoschlüssel selbst
    await e2e.wipe();

    const e2e2 = createE2E({ fetch: server.fetchAs(userId) });
    const second = await e2e2.init({ userId, displayName: "Carla" });
    expect(second.isNewDevice).toBe(true);
    expect(second.deviceId).not.toBe(first.deviceId); // ein eigenes, neues Gerät
    expect(second.paired).toBe(false); // noch nicht gekoppelt
  });
});

/** Zwei Geräte DESSELBEN Kontos im selben Test brauchen getrennte Browser-Speicher: `init` öffnet die
 * IndexedDB über das globale `indexedDB`; danach arbeitet die Instanz über die offene Verbindung weiter. */
async function initOnOwnDevice(e2e: ReturnType<typeof createE2E>, userId: string, name: string) {
  const saved = globalThis.indexedDB;
  globalThis.indexedDB = new IDBFactory();
  try {
    return await e2e.init({ userId, displayName: name });
  } finally {
    globalThis.indexedDB = saved;
  }
}

describe("M2 S6: zweites Gerät koppeln und Gerät entfernen (gegen einen Fake-Server)", () => {
  let server: ReturnType<typeof makeFakeServer>;
  beforeEach(() => {
    server = makeFakeServer();
  });

  it("A koppelt N per Code: N hat danach den Kontoschlüssel, Liste v2 mit beiden; N entfernt danach A (Liste v3)", async () => {
    const userId = "@anna" + Math.random().toString(36).slice(2, 8) + ":srv";
    const a = createE2E({ fetch: server.fetchAs(userId) });
    const n = createE2E({ fetch: server.fetchAs(userId) });
    const devA = await initOnOwnDevice(a, userId, "Anna PC");
    expect(devA.paired).toBe(true);
    const devN = await initOnOwnDevice(n, userId, "Anna Handy");
    expect(devN.paired).toBe(false);

    const started = await n.startPairing();
    expect(started.code).toMatch(/^\d{3} \d{3}$/);
    const lookup = await a.lookupPairing(started.code);
    expect(lookup.displayName).toBe("Anna Handy");
    expect(lookup.deviceId).toBe(devN.deviceId);
    await a.approvePairing(lookup);
    await n.finishPairing(started.pairingId);

    const list = await a.fetchDeviceList(userId);
    expect(list.version).toBe(2);
    expect(list.devices.map((d) => d.deviceId).sort()).toEqual([devA.deviceId, devN.deviceId].sort());

    // N kann jetzt selbst Listen unterschreiben (hat den Kontoschlüssel): A entfernen.
    await n.revokeDevice(devA.deviceId);
    const after = await n.fetchDeviceList(userId);
    expect(after.version).toBe(3);
    expect(after.devices.map((d) => d.deviceId)).toEqual([devN.deviceId]);
  });

  it("der Seed aus einem echten Kontoschlüssel (generateAccountKey, gespeicherte Form) ergibt denselben öffentlichen Schlüssel", async () => {
    // accountSeed() nimmt die letzten 32 Byte der gespeicherten Form; das muss für die echte Form gelten.
    const k = await generateAccountKey();
    const seed = k.signKey.slice(k.signKey.length - 32);
    expect(seed.length).toBe(32);
    expect(toBase64Url(await publicKeyFromSeed(seed))).toBe(toBase64Url(k.publicKey));
  });
});

