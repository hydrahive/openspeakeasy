// Tests für die Einbindung der stillen Geräteregistrierung (M2 Scheibe 1, Auftrag "M2 S1, Client-Einbindung").
// Nutzt dieselbe FakeSocket-Technik wie realtime.test.ts, damit echte e2e.key_packages_low-Nachrichten über
// einen echten Realtime-Client laufen. Die Krypto-Schicht selbst läuft echt (ts-mls, fake-indexeddb aus
// test-setup.ts), nur der Server ist ein In-Memory-Fake (wie in src/e2e/index.test.ts).
import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Realtime } from "./realtime";
import { useE2EDevice } from "./e2eDevice";
import type { User } from "./api";

class FakeSocket {
  static all: FakeSocket[] = [];
  sent: Record<string, unknown>[] = [];
  onmessage: ((e: { data: unknown }) => void) | null = null;
  onclose: (() => void) | null = null;
  onerror: (() => void) | null = null;
  constructor(public url: string) {
    FakeSocket.all.push(this);
  }
  send(data: string) {
    this.sent.push(JSON.parse(data) as Record<string, unknown>);
  }
  close() {
    this.onclose?.();
  }
  deliver(m: Record<string, unknown>) {
    this.onmessage?.({ data: JSON.stringify({ v: 1, ...m }) });
  }
}
const last = () => FakeSocket.all[FakeSocket.all.length - 1]!;

function makeRt() {
  return new Realtime({ url: () => "ws://test.invalid/ws", WebSocketImpl: FakeSocket as unknown as new (u: string) => WebSocket, backoff: () => 100 });
}

const user = (id: string, username: string): User => ({ id, username, display_name: username, role: "member" });

/** Ein winziger In-Memory-"Server" für die 5 E2E-Endpunkte, genug für init()/replenishKeyPackages() (keine
 * vollständige Backend-Nachbildung, wie in src/e2e/index.test.ts). */
function makeFakeE2EServer() {
  const accounts = new Map<string, { account_key: string; devices: Map<string, unknown> }>();
  return async (url: string, init?: RequestInit): Promise<Response> => {
    const method = init?.method ?? "GET";
    const body = init?.body ? (JSON.parse(init.body as string) as Record<string, unknown>) : undefined;
    const json = (status: number, b: unknown) => new Response(JSON.stringify(b), { status, headers: { "Content-Type": "application/json" } });

    // M2 S6 Endpunkt 2a: init() fragt jetzt VOR der Registrierung einmal nach, ob für dieses Konto schon
    // eine Geräteliste besteht (Entscheidung erstes vs. weiteres Gerät) — dieser Fake kennt in diesem Test
    // nur je EIN Konto (Benutzername aus `freshUserId`), nie ein bestehendes, darum immer "noch keine".
    if (method === "GET" && url.match(/\/api\/v1\/e2e\/users\/[^/]+\/devices$/)) {
      return json(404, { error: { code: "no_device_list", message: "keine Geräteliste" } });
    }
    if (method === "POST" && url === "/api/v1/e2e/devices") {
      // Jeder Aufruf hier ist ein neues "Konto" aus Sicht dieses Fakes, identifiziert über device_key (reicht
      // für diesen Test: wir prüfen nur, dass init() genau einmal läuft und seine Werte weiterverwendet).
      const deviceId = body!.device_id as string;
      accounts.set(deviceId, { account_key: body!.account_key as string, devices: new Map() });
      return json(201, { device_id: deviceId, created_at: new Date().toISOString(), account_key_set: true });
    }
    if (method === "POST" && url.match(/\/key-packages$/)) {
      const kps = (body!.key_packages as string[]) ?? [];
      return json(200, { stored: kps.length, available: kps.length });
    }
    if (method === "PUT" && url === "/api/v1/e2e/users/me/devices") {
      return json(200, { version: body!.version });
    }
    return json(404, { error: { code: "not_found", message: "im Test-Fake nicht gebraucht: " + method + " " + url } });
  };
}

let n = 0;
/** fake-indexeddb ist global über alle Tests dieser Datei; ein frischer userId je Test verhindert, dass ein
 * zweiter Test die deviceId eines vorigen Tests im Speicher findet und init() übersprungen wird. */
function freshUserId(tag: string): string {
  n++;
  return `@${tag}${n}:example.org`;
}

beforeEach(() => {
  FakeSocket.all = [];
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("useE2EDevice: Einbindung nach dem Login", () => {
  it("ruft init() genau einmal auf, sobald ein Konto angemeldet ist", async () => {
    const fetchFn = vi.fn(makeFakeE2EServer());
    vi.stubGlobal("fetch", fetchFn);

    const { rerender, result } = renderHook(({ u }: { u: User | null }) => useE2EDevice(null, u), { initialProps: { u: null as User | null } });
    expect(fetchFn).not.toHaveBeenCalled();
    expect(result.current.paired).toBeNull(); // noch keine Sitzung, keine Aussage möglich

    const anna = user(freshUserId("anna"), "anna");
    rerender({ u: anna });
    await waitFor(() => expect(fetchFn.mock.calls.some((c) => c[0] === "/api/v1/e2e/devices")).toBe(true));
    const registerCalls = fetchFn.mock.calls.filter((c) => c[0] === "/api/v1/e2e/devices");
    await waitFor(() => expect(fetchFn.mock.calls.some((c) => (c[0] as string) === "/api/v1/e2e/users/me/devices")).toBe(true));
    await waitFor(() => expect(result.current.paired).toBe(true)); // erstes Gerät: erzeugt den Kontoschlüssel selbst

    // Erneutes Rendern mit demselben Nutzer löst KEIN zweites init() aus.
    rerender({ u: anna });
    rerender({ u: anna });
    await new Promise((r) => setTimeout(r, 10));
    expect(fetchFn.mock.calls.filter((c) => c[0] === "/api/v1/e2e/devices")).toHaveLength(registerCalls.length);
  });

  it("ein Fehler bei init() (z. B. account_key_mismatch für ein Zweitgerät) bricht nichts ab, nur eine Konsolen-Warnung, kein Wiederholen", async () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => undefined);
    const fetchFn = vi.fn(async (url: string) => {
      // M2 S6 Endpunkt 2a: init() fragt vorher nach, ob schon eine Geräteliste besteht; dieser Test
      // simuliert ein Konto, das zwar schon einen Kontoschlüssel hat, aber (anders als in S6 vorgesehen)
      // die Registrierung trotzdem mit account_key_mismatch ablehnt — der alte S1-Fehlerfall bleibt damit
      // weiterhin geprüft, auch nach der S6-Erweiterung von init().
      if (url.match(/\/api\/v1\/e2e\/users\/[^/]+\/devices$/)) return new Response(JSON.stringify({ error: { code: "no_device_list", message: "keine Geräteliste" } }), { status: 404 });
      if (url === "/api/v1/e2e/devices") return new Response(JSON.stringify({ error: { code: "account_key_mismatch", message: "Kontoschlüssel weicht ab." } }), { status: 409 });
      return new Response(JSON.stringify({ error: { code: "not_found", message: "x" } }), { status: 404 });
    });
    vi.stubGlobal("fetch", fetchFn);

    const anna = user(freshUserId("anna"), "anna");
    const { rerender } = renderHook(({ u }: { u: User | null }) => useE2EDevice(null, u), { initialProps: { u: anna } });

    await waitFor(() => expect(warn).toHaveBeenCalled());
    const callsAfterFirst = fetchFn.mock.calls.filter((c) => c[0] === "/api/v1/e2e/devices").length;
    expect(callsAfterFirst).toBe(1);

    // Erneutes Rendern mit demselben Nutzer wiederholt den fehlgeschlagenen Versuch NICHT.
    rerender({ u: anna });
    rerender({ u: anna });
    await new Promise((r) => setTimeout(r, 10));
    expect(fetchFn.mock.calls.filter((c) => c[0] === "/api/v1/e2e/devices")).toHaveLength(1);
  });

  it("e2e.key_packages_low für das eigene Gerät löst replenishKeyPackages() aus, nicht parallel gestapelt", async () => {
    let uploadCount = 0;
    const fetchFn = vi.fn(async (url: string, init?: RequestInit) => {
      const json = (status: number, b: unknown) => new Response(JSON.stringify(b), { status, headers: { "Content-Type": "application/json" } });
      // M2 S6 Endpunkt 2a: init() fragt vorher nach, ob schon eine Geräteliste besteht.
      if ((init?.method ?? "GET") === "GET" && url.match(/\/api\/v1\/e2e\/users\/[^/]+\/devices$/)) return json(404, { error: { code: "no_device_list", message: "keine Geräteliste" } });
      if (init?.method === "POST" && url === "/api/v1/e2e/devices") {
        const body = JSON.parse(init.body as string) as { device_id: string };
        return json(201, { device_id: body.device_id, created_at: new Date().toISOString() });
      }
      if (init?.method === "PUT" && url === "/api/v1/e2e/users/me/devices") {
        const body = JSON.parse(init.body as string) as { version: number };
        return json(200, { version: body.version });
      }
      if (init?.method === "POST" && url.match(/\/key-packages$/)) {
        uploadCount++;
        return json(200, { stored: 25, available: 25 });
      }
      return json(404, { error: { code: "not_found", message: "x" } });
    });
    vi.stubGlobal("fetch", fetchFn);

    const rt = makeRt();
    const anna = user(freshUserId("anna"), "anna");
    renderHook(() => useE2EDevice(rt, anna));

    // init() lädt einmal hoch (25 normale + 1 last_resort in EINEM Aufruf von uploadKeyPackages).
    await waitFor(() => expect(uploadCount).toBe(1));

    const socket = last();
    const deviceIdCall = fetchFn.mock.calls.find((c) => c[0] === "/api/v1/e2e/devices");
    const deviceId = (JSON.parse((deviceIdCall![1] as RequestInit).body as string) as { device_id: string }).device_id;

    act(() => socket.deliver({ type: "e2e.key_packages_low", device_id: deviceId }));
    await waitFor(() => expect(uploadCount).toBe(2));

    // Zwei Ereignisse kurz hintereinander: kein paralleles Stapeln, aber beide werden irgendwann bedient
    // (das zweite, NACHDEM das erste fertig ist) — hier reicht der Nachweis, dass nicht mehr als nötig läuft.
    act(() => {
      socket.deliver({ type: "e2e.key_packages_low", device_id: deviceId });
      socket.deliver({ type: "e2e.key_packages_low", device_id: deviceId });
    });
    await new Promise((r) => setTimeout(r, 20));
    // Höchstens ein zusätzlicher Durchlauf während des Fensters, kein Stapeln auf drei.
    expect(uploadCount).toBeLessThanOrEqual(3);
  });

  it("e2e.key_packages_low für ein FREMDES Gerät löst nichts aus", async () => {
    let uploadCount = 0;
    const fetchFn = vi.fn(async (url: string, init?: RequestInit) => {
      const json = (status: number, b: unknown) => new Response(JSON.stringify(b), { status, headers: { "Content-Type": "application/json" } });
      // M2 S6 Endpunkt 2a: init() fragt vorher nach, ob schon eine Geräteliste besteht.
      if ((init?.method ?? "GET") === "GET" && url.match(/\/api\/v1\/e2e\/users\/[^/]+\/devices$/)) return json(404, { error: { code: "no_device_list", message: "keine Geräteliste" } });
      if (init?.method === "POST" && url === "/api/v1/e2e/devices") {
        const body = JSON.parse(init.body as string) as { device_id: string };
        return json(201, { device_id: body.device_id, created_at: new Date().toISOString() });
      }
      if (init?.method === "PUT" && url === "/api/v1/e2e/users/me/devices") return json(200, { version: 1 });
      if (init?.method === "POST" && url.match(/\/key-packages$/)) {
        uploadCount++;
        return json(200, { stored: 25, available: 25 });
      }
      return json(404, { error: { code: "not_found", message: "x" } });
    });
    vi.stubGlobal("fetch", fetchFn);

    const rt = makeRt();
    const anna = user(freshUserId("anna"), "anna");
    renderHook(() => useE2EDevice(rt, anna));
    await waitFor(() => expect(uploadCount).toBe(1));

    const socket = last();
    act(() => socket.deliver({ type: "e2e.key_packages_low", device_id: "ein-ganz-anderes-geraet" }));
    await new Promise((r) => setTimeout(r, 20));
    expect(uploadCount).toBe(1);
  });

  it("M2 S6: e2e.pairing_completed für eine FREMDE/unbekannte pairingId löst keinen Fehler für das UI aus (finishPairing wirft intern, wird verschluckt)", async () => {
    const fetchFn = vi.fn(makeFakeE2EServer());
    vi.stubGlobal("fetch", fetchFn);

    const rt = makeRt();
    const anna = user(freshUserId("anna"), "anna");
    const { result } = renderHook(() => useE2EDevice(rt, anna));
    await waitFor(() => expect(result.current.paired).toBe(true));

    const socket = last();
    // Diese Instanz hat NIE startPairing() aufgerufen (hat schon einen Kontoschlüssel, erstes Gerät) —
    // ein pairing_completed-Weckruf für irgendeine pairingId darf trotzdem nicht nach außen werfen.
    act(() => socket.deliver({ type: "e2e.pairing_completed", pairing_id: "p-irgendwas" }));
    await new Promise((r) => setTimeout(r, 10));
    expect(result.current.paired).toBe(true); // unverändert, keine Exception hat den Hook zum Absturz gebracht
  });

  it("M2 S6: refreshPaired() liefert den aktuellen Stand (lokal, ohne Netzwerkzugriff)", async () => {
    const fetchFn = vi.fn(makeFakeE2EServer());
    vi.stubGlobal("fetch", fetchFn);

    const rt = makeRt();
    const anna = user(freshUserId("anna"), "anna");
    const { result } = renderHook(() => useE2EDevice(rt, anna));
    await waitFor(() => expect(result.current.paired).toBe(true));

    const callsBefore = fetchFn.mock.calls.length;
    const p = await result.current.refreshPaired();
    expect(p).toBe(true);
    expect(fetchFn.mock.calls.length).toBe(callsBefore); // kein zusätzlicher Netzwerkzugriff
  });
});
