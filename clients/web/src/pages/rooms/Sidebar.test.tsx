// M2 S3 Auftrag Punkt 7: Render-Test für den Schalter „Ende-zu-Ende verschlüsselt“ im Dialog „Raum
// anlegen“ — nur bei visibility "private" sichtbar, nur aktiv, wenn die E2E-Sitzung bereit ist (e2e !== null).

import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { CreateRoomDialogContent } from "./Sidebar";
import type { E2E } from "../../e2e";

function fakeE2E(): E2E {
  return { foundGroup: vi.fn(async () => undefined) } as unknown as E2E;
}

describe("CreateRoomDialogContent (M2 S3 Auftrag Punkt 1)", () => {
  it("zeigt den Schalter nicht bei visibility community", async () => {
    render(<CreateRoomDialogContent onDone={vi.fn()} e2e={fakeE2E()} />);
    const user = userEvent.setup();
    expect(screen.queryByLabelText("Ende-zu-Ende verschlüsselt")).toBeNull();
    await user.selectOptions(screen.getByLabelText("Sichtbarkeit"), "private");
    expect(screen.getByLabelText("Ende-zu-Ende verschlüsselt")).toBeTruthy();
  });

  it("der Schalter ist ausgegraut, solange die E2E-Sitzung nicht bereit ist (e2e === null)", async () => {
    render(<CreateRoomDialogContent onDone={vi.fn()} e2e={null} />);
    const user = userEvent.setup();
    await user.selectOptions(screen.getByLabelText("Sichtbarkeit"), "private");
    expect((screen.getByLabelText("Ende-zu-Ende verschlüsselt") as HTMLInputElement).disabled).toBe(true);
    expect(screen.getByText(/Erst möglich, sobald/)).toBeTruthy();
  });

  it("der Schalter ist aktiv, wenn die E2E-Sitzung bereit ist", async () => {
    render(<CreateRoomDialogContent onDone={vi.fn()} e2e={fakeE2E()} />);
    const user = userEvent.setup();
    await user.selectOptions(screen.getByLabelText("Sichtbarkeit"), "private");
    expect((screen.getByLabelText("Ende-zu-Ende verschlüsselt") as HTMLInputElement).disabled).toBe(false);
  });
});
