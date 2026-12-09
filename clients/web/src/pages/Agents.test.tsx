// Vertrag docs/entwicklung/agenten-s1-vertrag.md A7 ("Vitest: Agenten-Seite (Schlüssel einmal
// sichtbar, Widerruf), Abzeichen"): Schlüssel wird nur einmal nach dem Anlegen angezeigt und
// verschwindet nach „Schließen“; „Widerrufen“ ruft die API mit der richtigen Agenten-/Schlüssel-ID.
// Fake-fetch wie Devices.test.tsx (kein echter Server).
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AgentsPage } from "./Agents";
import type { Agent } from "../api";

// 204 darf im Fetch-Standard keinen Body haben (im Gegensatz zu "null"/"{}") — undefined, nicht null.
function json(status: number, body: unknown) {
  return new Response(status === 204 ? undefined : JSON.stringify(body), { status });
}

const method = (init?: RequestInit) => init?.method ?? "GET";

afterEach(() => vi.unstubAllGlobals());

function agent(partial: Partial<Agent> = {}): Agent {
  return { id: 1, username: "bot_von_till", display_name: "Bot", created_at: 1, keys: [], ...partial };
}

describe("AgentsPage (Vertrag A5/A7)", () => {
  it("zeigt die eigenen Agenten und ihre Schlüssel", async () => {
    const fetchFn = vi.fn(async (url: string, init?: RequestInit) => {
      if (url === "/api/v1/agents" && method(init) === "GET") return json(200, { agents: [agent({ keys: [{ id: 5, label: "Server A", created_at: 1, last_used_at: null, expires_at: null }] })] });
      return json(404, { error: { code: "not_found", message: "unerwartet: " + method(init) + " " + url } });
    });
    vi.stubGlobal("fetch", fetchFn);
    render(<AgentsPage me="till" />);

    await expect(screen.findByText("Bot")).resolves.toBeTruthy();
    expect(await screen.findByText("Server A")).toBeTruthy();
    expect(screen.getByText(/noch nie benutzt/)).toBeTruthy();
  });

  it("zeigt einen neuen Schlüssel nur EINMAL und er verschwindet nach „Schließen“", async () => {
    const user = userEvent.setup();
    const fetchFn = vi.fn(async (url: string, init?: RequestInit) => {
      if (url === "/api/v1/agents" && method(init) === "GET") return json(200, { agents: [agent()] });
      if (url === "/api/v1/agents/1/keys" && method(init) === "POST") {
        return json(201, { key: { id: 9, label: "Neu", created_at: 2, last_used_at: null, expires_at: null }, secret: "ose_geheim123" });
      }
      return json(404, { error: { code: "not_found", message: "unerwartet: " + method(init) + " " + url } });
    });
    vi.stubGlobal("fetch", fetchFn);
    render(<AgentsPage me="till" />);
    await screen.findByText("Bot");

    await user.type(screen.getByLabelText("Bezeichnung"), "Neu");
    await user.click(screen.getByRole("button", { name: "Schlüssel anlegen" }));

    const secretField = await screen.findByLabelText(/Neuer Schlüssel für/);
    expect((secretField as HTMLInputElement).value).toBe("ose_geheim123");
    expect(screen.getByText(/[Nn]ur jetzt sichtbar/)).toBeTruthy();

    await user.click(screen.getByRole("button", { name: "Schließen" }));
    expect(screen.queryByLabelText(/Neuer Schlüssel für/)).toBeNull();
  });

  it("„Widerrufen“ ruft die API mit Agenten- und Schlüssel-ID auf und lädt die Liste neu", async () => {
    const user = userEvent.setup();
    let revoked = false;
    const fetchFn = vi.fn(async (url: string, init?: RequestInit) => {
      if (url === "/api/v1/agents" && method(init) === "GET") {
        const keys = revoked ? [] : [{ id: 5, label: "Server A", created_at: 1, last_used_at: null, expires_at: null }];
        return json(200, { agents: [agent({ keys })] });
      }
      if (url === "/api/v1/agents/1/keys/5" && method(init) === "DELETE") {
        revoked = true;
        return json(204, undefined);
      }
      return json(404, { error: { code: "not_found", message: "unerwartet: " + method(init) + " " + url } });
    });
    vi.stubGlobal("fetch", fetchFn);
    render(<AgentsPage me="till" />);
    await screen.findByText("Server A");

    await user.click(screen.getByRole("button", { name: "Widerrufen" }));

    await waitFor(() => {
      expect(fetchFn).toHaveBeenCalledWith("/api/v1/agents/1/keys/5", expect.objectContaining({ method: "DELETE" }));
    });
    await waitFor(() => expect(screen.queryByRole("button", { name: "Widerrufen" })).toBeNull());
  });
});
