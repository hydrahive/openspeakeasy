// M2 S3 Auftrag Punkt 7: Render-Tests für Members.tsx — nach Hinzufügen/Entfernen in einem mls_enabled-Raum
// wird geheilt (healRoom), ein übersprungenes Konto (kein Gerät) wird sichtbar gemacht; LeaveRoomButton
// erscheint nur nach Bestätigung und ruft dann api.leaveRoom.

import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Members, LeaveRoomButton } from "./Members";
import type { E2E } from "../../e2e";

function json(status: number, body: unknown) {
  return new Response(JSON.stringify(body), { status });
}

afterEach(() => vi.unstubAllGlobals());

describe("Members (M2 S3 Auftrag Punkt 2)", () => {
  it("heilt nach erfolgreichem Hinzufügen in einem mls_enabled-Raum und zeigt ein übersprungenes Konto", async () => {
    const healRoom = vi.fn(async () => ({ added: [], removed: [], skipped: ["@bob:srv"] }));
    const e2e = { healRoom } as unknown as E2E;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        if (url.includes("/members/bob")) return json(204, undefined);
        if (url.includes("/events?after=")) return json(200, { events: [], last_seq: 0 });
        return json(200, {});
      }),
    );
    render(<Members roomId="!raum:srv" mlsEnabled e2e={e2e} catchUp={vi.fn(async () => {})} getMemberEvents={() => []} />);
    const user = userEvent.setup();
    await user.click(screen.getByText("Mitglieder verwalten"));
    await user.type(screen.getByLabelText("Benutzername"), "bob");
    await user.click(screen.getByRole("button", { name: "Hinzufügen" }));
    await expect(screen.findByText(/bob kann den Raum erst lesen, wenn bob sich einmal angemeldet hat\./)).resolves.toBeTruthy();
    expect(healRoom).toHaveBeenCalled();
  });

  it("heilt NICHT in einem Raum ohne Ende-zu-Ende-Verschlüsselung", async () => {
    const healRoom = vi.fn();
    const e2e = { healRoom } as unknown as E2E;
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => json(204, undefined)),
    );
    render(<Members roomId="!raum:srv" mlsEnabled={false} e2e={e2e} catchUp={vi.fn(async () => {})} getMemberEvents={() => []} />);
    const user = userEvent.setup();
    await user.click(screen.getByText("Mitglieder verwalten"));
    await user.type(screen.getByLabelText("Benutzername"), "bob");
    await user.click(screen.getByRole("button", { name: "Hinzufügen" }));
    await expect(screen.findByText("bob ist jetzt Mitglied.")).resolves.toBeTruthy();
    expect(healRoom).not.toHaveBeenCalled();
  });
});

describe("LeaveRoomButton (M2 S3 Auftrag Punkt 3)", () => {
  it("ruft api.leaveRoom erst nach Bestätigung auf", async () => {
    const onLeft = vi.fn();
    const fetchFn = vi.fn(async (url: string) => (url.includes("/leave") ? json(204, undefined) : json(200, {})));
    vi.stubGlobal("fetch", fetchFn);
    render(<LeaveRoomButton roomId="!raum:srv" onLeft={onLeft} />);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Raum verlassen" }));
    expect(fetchFn).not.toHaveBeenCalled(); // erst die Bestätigung anzeigen, noch nicht senden
    await user.click(screen.getByRole("button", { name: "Wirklich verlassen" }));
    await vi.waitFor(() => expect(onLeft).toHaveBeenCalled());
    expect(fetchFn).toHaveBeenCalledWith("/api/v1/rooms/!raum%3Asrv/leave", expect.anything());
  });

  it("Abbrechen verwirft die Bestätigung ohne zu senden", async () => {
    const fetchFn = vi.fn(async () => json(204, undefined));
    vi.stubGlobal("fetch", fetchFn);
    render(<LeaveRoomButton roomId="!raum:srv" onLeft={vi.fn()} />);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Raum verlassen" }));
    await user.click(screen.getByRole("button", { name: "Abbrechen" }));
    expect(screen.queryByRole("button", { name: "Wirklich verlassen" })).toBeNull();
    expect(fetchFn).not.toHaveBeenCalled();
  });
});
