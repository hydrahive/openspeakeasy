// Vertrag docs/entwicklung/agenten-s1-vertrag.md A5/A7: Abzeichen „Agent“ in der Nutzerkarte, dort
// zusätzlich „Agent von <Mensch>“ statt des Online-Status.
import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { UserCard } from "./UserCard";
import type { Member } from "../../api";

function member(partial: Partial<Member> = {}): Member {
  return { id: "@anna:srv", username: "anna", display_name: "Anna", owner: false, ...partial };
}

describe("UserCard: Abzeichen „Agent“", () => {
  const noneOnline = new Set<string>();

  it("zeigt kein Abzeichen für ein menschliches Konto", () => {
    render(<UserCard m={member()} online={noneOnline} me="till" isOwner={false} callBusy={false} onSignOut={vi.fn()} onClose={vi.fn()} e2eReady={false} />);
    expect(screen.queryByText("Agent")).toBeNull();
  });

  it("zeigt das Abzeichen und „Agent von <Mensch>“ für einen Agenten", () => {
    const m = member({ id: "@bot_von_till:srv", username: "bot_von_till", display_name: "Bot", kind: "agent", agent_owner: "till" });
    render(<UserCard m={m} online={noneOnline} me="anna" isOwner={false} callBusy={false} onSignOut={vi.fn()} onClose={vi.fn()} e2eReady={false} />);
    expect(screen.getByText("Agent")).toBeTruthy();
    expect(screen.getByText("Agent von till")).toBeTruthy();
  });
});
