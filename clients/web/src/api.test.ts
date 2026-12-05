import { afterEach, describe, expect, it, vi } from "vitest";
import { api, ApiError, guessDeviceName } from "./api";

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

describe("guessDeviceName", () => {
  it("nennt Browser und System ohne Versionsnummern", () => {
    expect(guessDeviceName("Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/120.0 Safari/537.36")).toBe("Chrome auf Linux");
    expect(guessDeviceName("Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:120.0) Gecko/20100101 Firefox/120.0")).toBe("Firefox auf Windows");
    expect(guessDeviceName("curl/8")).toBe("Browser");
  });
});
