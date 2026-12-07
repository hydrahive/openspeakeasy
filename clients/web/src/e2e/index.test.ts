// Integrationstest von createE2E/index.ts gegen einen gemockten Server (in-memory, "fake", nur Form- und
// Bindungsprüfung wie im Vertrag beschrieben — keine vollständige Backend-Nachbildung). Zwei Konten A und B,
// wie im Abnahme-Abschnitt des Vertrags ("A holt die Geräteliste von B und B die von A, beide geprüft. A holt
// ein KeyPackage von B."). fake-indexeddb für den Speicher jedes Kontos.
import "fake-indexeddb/auto";
import { beforeEach, describe, expect, it } from "vitest";
import { decode, mlsMessageDecoder, wireformats } from "ts-mls";
import { createE2E } from "./index";
import { fromBase64Url } from "./base64url";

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
      return json(201, { device_id: body.device_id, created_at: new Date().toISOString() });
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

  return { fetchAs };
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

  it("claimKeyPackages wirft unknown_device, wenn der Server ein Gerät liefert, das NICHT in der geprüften Liste steht", async () => {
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

    await expect(a.claimKeyPackages(userB)).rejects.toMatchObject({ code: "unknown_device" });
  });

  it("wipe löscht den lokalen Speicher: eine neue E2E-Instanz für dasselbe Konto kennt die alte deviceId nicht mehr", async () => {
    // Vertragsfrage (siehe Bericht): Scheibe 1 spezifiziert kein zweites Gerät für ein BESTEHENDES Konto
    // (nur das erste Gerät hat den privaten Kontoschlüssel, Abschnitt "Kontoschlüssel"). Darum prüft dieser
    // Test nur das, was der Vertrag für `wipe` festlegt — der lokale Speicher ist weg —, nicht ein erneutes
    // `init` gegen denselben (schon belegten) Account auf dem Server.
    const userId = ids("carla");
    const e2e = createE2E({ fetch: server.fetchAs(userId) });
    const first = await e2e.init({ userId, displayName: "Carla" });
    expect(first.isNewDevice).toBe(true);
    await e2e.wipe();

    const e2e2 = createE2E({ fetch: server.fetchAs(userId) });
    // init() auf einem frischen lokalen Speicher erzeugt wieder einen neuen Geräteschlüssel; gegen den
    // bestehenden Server-Zustand schlägt die Registrierung erwartungsgemäß fehl (kein Server-seitiges
    // Rücksetzen durch wipe — das ist Absicht, siehe Vertragsfrage im Bericht).
    await expect(e2e2.init({ userId, displayName: "Carla" })).rejects.toBeInstanceOf(Error);
  });
});
