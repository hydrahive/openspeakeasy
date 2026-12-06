import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";

const cfg = { server_name: "chat.example.org", public_base_url: "https://chat.example.org", api_version: "1", server_version: "test" };
const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status });

type Handler = (url: string, init?: RequestInit) => Response | Promise<Response>;
function stub(h: Handler) {
  const f = vi.fn((url: string, init?: RequestInit) => Promise.resolve(h(url, init)));
  vi.stubGlobal("fetch", f);
  return f;
}
beforeEach(() => {
  window.location.hash = "";
  window.localStorage.clear();
});
afterEach(() => vi.unstubAllGlobals());

describe("App", () => {
  it("zeigt ohne Anmeldung das Anmeldeformular mit Servernamen", async () => {
    stub((url) => (url === "/config" ? json(200, cfg) : json(401, { error: { code: "unauthenticated", message: "Bitte melde dich an." } })));
    render(<App />);
    expect(await screen.findByRole("heading", { name: "Anmelden" })).toBeTruthy();
    expect(screen.getByText("chat.example.org", { selector: "strong" })).toBeTruthy();
    // Der E2E-Hinweis steht wie in der Vorschau im Hauptbereich (Startseite/Raum/Anruf), nicht mehr in
    // einer app-weiten Fußzeile; auf der Anmeldeseite (noch kein Raum möglich) erscheint er darum nicht.
  });

  it("zeigt Fehler beim Anmelden und verrät nicht, ob der Benutzer existiert", async () => {
    stub((url) => {
      if (url === "/config") return json(200, cfg);
      if (url === "/api/v1/login") return json(401, { error: { code: "invalid_credentials", message: "Benutzername oder Passwort falsch." } });
      return json(401, { error: { code: "unauthenticated", message: "x" } });
    });
    render(<App />);
    const user = userEvent.setup();
    await user.type(await screen.findByLabelText("Benutzername"), "anna");
    await user.type(screen.getByLabelText("Passwort"), "falsch-falsch");
    await user.click(screen.getByRole("button", { name: "Anmelden" }));
    expect((await screen.findByRole("alert")).textContent).toBe("Benutzername oder Passwort falsch.");
  });

  it("meldet nach erfolgreichem Login an und zeigt die Kennung", async () => {
    let loggedIn = false;
    stub((url) => {
      if (url === "/config") return json(200, cfg);
      if (url === "/api/v1/login") {
        loggedIn = true;
        return json(200, { user: { id: "@anna:chat.example.org", username: "anna", display_name: "Anna", role: "member" } });
      }
      if (url === "/api/v1/rooms") return json(200, { rooms: [] });
      return loggedIn ? json(200, { user: {} }) : json(401, { error: { code: "unauthenticated", message: "x" } });
    });
    render(<App />);
    const user = userEvent.setup();
    await user.type(await screen.findByLabelText("Benutzername"), "anna");
    await user.type(screen.getByLabelText("Passwort"), "korrektes pferd batterie");
    await user.click(screen.getByRole("button", { name: "Anmelden" }));
    expect(await screen.findByText("@anna:chat.example.org")).toBeTruthy();
    await user.click(await screen.findByRole("button", { name: "Konto-Menü" }));
    const menu = screen.getByRole("navigation", { name: "Hauptmenü" });
    expect(within(menu).queryByRole("link", { name: "Einladungen" })).toBeNull(); // Mitglied sieht keine Einladungsverwaltung
    expect(screen.queryByRole("link", { name: "Einladungen" })).toBeNull(); // und auch keinen Hinweis im Text
  });

  it("zeigt Besitzern den Menüpunkt Einladungen", async () => {
    stub((url) => {
      if (url === "/config") return json(200, cfg);
      if (url === "/api/v1/rooms") return json(200, { rooms: [] });
      return json(200, { user: { id: "@chef:chat.example.org", username: "chef", display_name: "Chef", role: "owner" } });
    });
    render(<App />);
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: "Konto-Menü" }));
    const menu = screen.getByRole("navigation", { name: "Hauptmenü" });
    expect(within(menu).getByRole("link", { name: "Einladungen" })).toBeTruthy();
  });

  it("prüft bei der Registrierung, dass beide Passwörter gleich sind, ohne den Server zu fragen", async () => {
    window.location.hash = "#/einladung/tok123";
    const f = stub((url) => (url === "/config" ? json(200, cfg) : json(401, { error: { code: "unauthenticated", message: "x" } })));
    render(<App />);
    const user = userEvent.setup();
    await user.type(await screen.findByLabelText("Benutzername"), "anna");
    await user.type(screen.getByLabelText("Anzeigename"), "Anna");
    await user.type(screen.getByLabelText("Passwort"), "korrektes pferd batterie");
    await user.type(screen.getByLabelText("Passwort wiederholen"), "etwas anderes ganz anderes");
    await user.click(screen.getByRole("button", { name: "Konto anlegen" }));
    expect((await screen.findByRole("alert")).textContent).toContain("stimmen nicht überein");
    expect(f.mock.calls.some((c) => c[0] === "/api/v1/register")).toBe(false);
  });

  it("zeigt Feldfehler des Servers am richtigen Feld", async () => {
    window.location.hash = "#/einladung/tok123";
    stub((url) => {
      if (url === "/config") return json(200, cfg);
      if (url === "/api/v1/register") return json(409, { error: { code: "username_taken", message: "Dieser Benutzername ist schon vergeben.", field: "username" } });
      return json(401, { error: { code: "unauthenticated", message: "x" } });
    });
    render(<App />);
    const user = userEvent.setup();
    await user.type(await screen.findByLabelText("Benutzername"), "anna");
    await user.type(screen.getByLabelText("Anzeigename"), "Anna");
    await user.type(screen.getByLabelText("Passwort"), "korrektes pferd batterie");
    await user.type(screen.getByLabelText("Passwort wiederholen"), "korrektes pferd batterie");
    await user.click(screen.getByRole("button", { name: "Konto anlegen" }));
    await waitFor(() => expect(screen.getByLabelText("Benutzername").getAttribute("aria-invalid")).toBe("true"));
    expect(screen.getByRole("alert").textContent).toBe("Dieser Benutzername ist schon vergeben.");
  });

  it("zeigt bei nicht erreichbarem Server eine Meldung mit Wiederholen", async () => {
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("Failed to fetch")));
    render(<App />);
    expect(await screen.findByRole("heading", { name: "Server nicht erreichbar" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Erneut versuchen" })).toBeTruthy();
  });

  // ADR 0011, Scheibe 2: Solange der Server noch nicht eingerichtet ist, liefert jede /api/v1/*-Anfrage
  // außer den Setup-Routen 503 setup_required; die App soll dann automatisch zur Einrichtung wechseln,
  // auch wenn der Aufruf "/" (Route "home") war.
  describe("Einrichtungsmodus", () => {
    it("wechselt bei setup_required automatisch zu #/einrichtung, auch vom Aufruf der Startseite aus", async () => {
      stub((url) => (url === "/config" ? json(503, { error: { code: "setup_required", message: "noch nicht eingerichtet" } }) : json(503, { error: { code: "setup_required", message: "noch nicht eingerichtet" } })));
      render(<App />);
      await waitFor(() => expect(window.location.hash).toBe("#/einrichtung"));
      expect(await screen.findByRole("heading", { name: "Server einrichten" })).toBeTruthy();
    });

    it("zeigt die Einrichtungsseite direkt unter #/einrichtung, ohne vorherigen Anmeldeversuch abzuwarten", async () => {
      window.location.hash = "#/einrichtung";
      stub((url) => (url === "/config" ? json(503, { error: { code: "setup_required", message: "x" } }) : json(503, { error: { code: "setup_required", message: "x" } })));
      render(<App />);
      expect(await screen.findByRole("heading", { name: "Server einrichten" })).toBeTruthy();
    });
  });

  // Punkt 9 (Entscheidung des Auftraggebers, siehe _work/ui-umbau2/ergaenzung-geplante-funktionen.md):
  // Geplante Einträge sind sichtbar (Voreinstellung an), aber nicht navigierbar, und der Schalter im
  // Zahnrad-Menü blendet sie aus.
  describe("Vorschau geplanter Funktionen", () => {
    function stubSignedIn() {
      return stub((url) => {
        if (url === "/config") return json(200, cfg);
        if (url === "/api/v1/rooms") return json(200, { rooms: [] });
        return json(200, { user: { id: "@anna:chat.example.org", username: "anna", display_name: "Anna", role: "member" } });
      });
    }

    it("zeigt geplante Einträge gedämpft mit Meilenstein-Schild, aber ohne Link", async () => {
      stubSignedIn();
      render(<App />);
      const row = (await screen.findByText("Hilfe")).closest("li");
      expect(row).toBeTruthy();
      // Kein <a>, also kein navigierbarer Link innerhalb des Eintrags.
      expect(row!.querySelector("a")).toBeNull();
      expect(within(row as HTMLElement).getByText("M3")).toBeTruthy();
    });

    it("ein Klick auf einen geplanten Eintrag zeigt nur einen Hinweis, keine Navigation", async () => {
      stubSignedIn();
      render(<App />);
      const user = userEvent.setup();
      const btn = await screen.findByRole("button", { name: "Hilfe" });
      await user.click(btn);
      expect(await screen.findByText(/Kommt mit Meilenstein M3.*Noch nicht gebaut\./)).toBeTruthy();
      expect(window.location.hash).toBe(""); // keine Navigation ausgelöst
    });

    it("der Schalter „Geplante Funktionen anzeigen“ blendet sie aus, Voreinstellung ist an", async () => {
      stubSignedIn();
      render(<App />);
      expect(await screen.findByText("Hilfe")).toBeTruthy();
      const user = userEvent.setup();
      await user.click(await screen.findByRole("button", { name: "Konto-Menü" }));
      const toggle = screen.getByRole("button", { name: /Geplante Funktionen anzeigen/ });
      expect(toggle.getAttribute("aria-pressed")).toBe("true");
      await user.click(toggle);
      expect(screen.queryByText("Hilfe")).toBeNull();
      expect(screen.queryByText("Moderation & Bots")).toBeNull();
      expect(window.localStorage.getItem("speakeasy.showPlanned")).toBe("0");
    });

    it("zeigt auch die geplante zweite Server-Kachel und die Kachel „+“ (M7)", async () => {
      stubSignedIn();
      render(<App />);
      await screen.findByText("Hilfe");
      expect(screen.getByRole("button", { name: /Zweiter Server/ })).toBeTruthy();
      expect(screen.getByRole("button", { name: /Weiteren Server anschließen/ })).toBeTruthy();
    });
  });
});
