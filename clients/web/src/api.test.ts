import { afterEach, describe, expect, it, vi } from "vitest";
import { api, ApiError, guessDeviceName, setupApi } from "./api";

function mockFetch(status: number, body: unknown, headers: Record<string, string> = {}) {
  const f = vi.fn().mockResolvedValue(new Response(status === 204 ? null : JSON.stringify(body), { status, headers }));
  vi.stubGlobal("fetch", f);
  return f;
}
afterEach(() => vi.unstubAllGlobals());

describe("api", () => {
  it("nutzt nur relative Adressen und das Cookie derselben Herkunft", async () => {
    const f = mockFetch(200, { user: { id: "@a:b.example.org", username: "a", display_name: "A", role: "member" } });
    await api.me();
    const [url, init] = f.mock.calls[0] as [string, RequestInit];
    expect(url).toBe("/api/v1/me");
    expect(url).not.toMatch(/^[a-z]+:\/\//i);
    expect(init.credentials).toBe("same-origin");
  });
  it("sendet bei der Registrierung das Einladungstoken im Rumpf, nicht in der Adresse", async () => {
    const f = mockFetch(201, { user: {} });
    await api.register("geheimes-token", "anna", "Anna", "korrektes pferd batterie");
    const [url, init] = f.mock.calls[0] as [string, RequestInit];
    expect(url).toBe("/api/v1/register");
    expect(String(init.body)).toContain("geheimes-token");
  });
  it("macht aus Fehlerantworten einen ApiError mit Code, Text und Feld", async () => {
    mockFetch(409, { error: { code: "username_taken", message: "Dieser Benutzername ist schon vergeben.", field: "username" } });
    await expect(api.login("a", "b")).rejects.toMatchObject({ status: 409, code: "username_taken", field: "username" });
  });
  it("liest Retry-After bei Sperre", async () => {
    mockFetch(429, { error: { code: "throttled", message: "zu viele" } }, { "Retry-After": "120" });
    const e = await api.login("a", "b").catch((x: unknown) => x);
    expect(e).toBeInstanceOf(ApiError);
    expect((e as ApiError).retryAfter).toBe(120);
  });
  it("meldet fehlende Verbindung verständlich", async () => {
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("Failed to fetch")));
    await expect(api.me()).rejects.toMatchObject({ code: "network" });
  });
  it("erkennt 204 ohne Rumpf", async () => {
    mockFetch(204, null);
    await expect(api.logout()).resolves.toBeUndefined();
  });
});

describe("setupApi", () => {
  it("check-code trägt den Code im Rumpf, nicht im Kopf (den gibt es noch nicht zu prüfen)", async () => {
    const f = mockFetch(200, { ok: true });
    await setupApi.checkCode("ABCD1234");
    const [url, init] = f.mock.calls[0] as [string, RequestInit];
    expect(url).toBe("/api/v1/setup/check-code");
    expect(String(init.body)).toContain("ABCD1234");
    expect((init.headers as Record<string, string> | undefined)?.["X-Setup-Code"]).toBeUndefined();
  });
  it("check-servername, test-database und finish tragen den geprüften Code im Kopf X-Setup-Code", async () => {
    const f = mockFetch(200, { ok: true });
    await setupApi.checkServername("ABCD1234", "chat.example.org");
    let [, init] = f.mock.calls[0] as [string, RequestInit];
    expect((init.headers as Record<string, string>)["X-Setup-Code"]).toBe("ABCD1234");

    await setupApi.testDatabase("ABCD1234", "postgres://db.example.org/y");
    [, init] = f.mock.calls[1] as [string, RequestInit];
    expect((init.headers as Record<string, string>)["X-Setup-Code"]).toBe("ABCD1234");

    await setupApi.finish("ABCD1234", {
      server_name: "chat.example.org",
      public_base_url: "",
      tls: "off",
      data_dir: "/var/lib/x",
      managed_db: true,
      database_url: "",
      owner_username: "anna",
      owner_display_name: "Anna",
      owner_password: "korrektes pferd batterie",
    });
    [, init] = f.mock.calls[2] as [string, RequestInit];
    expect((init.headers as Record<string, string>)["X-Setup-Code"]).toBe("ABCD1234");
    expect(String(init.body)).toContain("chat.example.org");
  });
  it("wrong_code und throttled kommen als ApiError mit stabilem Code durch", async () => {
    mockFetch(403, { error: { code: "wrong_code", message: "Der Einrichtungscode ist falsch." } });
    await expect(setupApi.checkCode("falsch")).rejects.toMatchObject({ status: 403, code: "wrong_code" });

    mockFetch(429, { error: { code: "throttled", message: "Zu viele falsche Codes. Bitte kurz warten." } }, { "Retry-After": "60" });
    const e = await setupApi.checkCode("falsch").catch((x: unknown) => x);
    expect(e).toMatchObject({ status: 429, code: "throttled", retryAfter: 60 });
  });
  it("check-servername mit ok:false liefert eine normale 200-Antwort, keinen ApiError", async () => {
    mockFetch(200, { ok: false, error: "muss mindestens einen Punkt enthalten" });
    const r = await setupApi.checkServername("ABCD1234", "nur-ein-teil");
    expect(r).toEqual({ ok: false, error: "muss mindestens einen Punkt enthalten" });
  });
});

describe("guessDeviceName", () => {
  it("nennt Browser und System ohne Versionsnummern", () => {
    expect(guessDeviceName("Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/120.0 Safari/537.36")).toBe("Chrome auf Linux");
    expect(guessDeviceName("Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:120.0) Gecko/20100101 Firefox/120.0")).toBe("Firefox auf Windows");
    expect(guessDeviceName("curl/8")).toBe("Browser");
  });
});
