// M2 S2: Render-Test für den Platzhalter "Konnte nicht entschlüsselt werden" (Vertrag Abschnitt 5).

import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { MessageView } from "./MessageView";
import { derive, type Message } from "../../timeline";
import type { WireEvent } from "../../api";

function ev(partial: Partial<WireEvent> & { seq: number }): WireEvent {
  return {
    event_id: "e" + partial.seq,
    room_id: "!room",
    sender: "@a:srv",
    device_id: "d1",
    type: "chat.message.v1",
    content: {},
    content_hash: "h",
    content_salt: "s",
    thread_root: "",
    target: "",
    enc: "mls",
    ts: 1,
    prev_hash: "",
    sig: "",
    ...partial,
  };
}

function msgOf(e: WireEvent): Message {
  const view = derive([e]);
  return view.byId.get(e.event_id)!;
}

describe("MessageView: M2 S2 Entschlüsselungsfehler", () => {
  it("zeigt den Platzhalter 'Konnte nicht entschlüsselt werden', wenn decryptFailed gesetzt ist", () => {
    const e = ev({ seq: 1, content: { _e2e_failed: true } });
    const msg = msgOf(e);
    expect(msg.decryptFailed).toBe(true);

    render(<MessageView msg={msg} me="a" change={vi.fn()} onThread={undefined} />);

    expect(screen.getByText("Konnte nicht entschlüsselt werden.")).toBeTruthy();
  });

  it("zeigt den normalen Text, wenn die Entschlüsselung geklappt hat", () => {
    const e = ev({ seq: 1, content: { body: "geheimer Text 4711" } });
    const msg = msgOf(e);
    expect(msg.decryptFailed).toBe(false);

    render(<MessageView msg={msg} me="a" change={vi.fn()} onThread={undefined} />);

    expect(screen.getByText("geheimer Text 4711")).toBeTruthy();
    expect(screen.queryByText("Konnte nicht entschlüsselt werden.")).toBeNull();
  });
});

describe("MessageView: Abzeichen „Agent“ (Vertrag docs/entwicklung/agenten-s1-vertrag.md A5/A7)", () => {
  it("zeigt das Abzeichen, wenn senderIsAgent true liefert", () => {
    const e = ev({ seq: 1, sender: "@bot_von_till:srv", content: { body: "Hallo" } });
    const msg = msgOf(e);
    render(<MessageView msg={msg} me="till" senderIsAgent={() => true} change={vi.fn()} onThread={undefined} />);
    expect(screen.getByText("Agent")).toBeTruthy();
  });

  it("zeigt kein Abzeichen ohne senderIsAgent-Prop (Rückwärtskompatibilität)", () => {
    const e = ev({ seq: 1, content: { body: "Hallo" } });
    const msg = msgOf(e);
    render(<MessageView msg={msg} me="a" change={vi.fn()} onThread={undefined} />);
    expect(screen.queryByText("Agent")).toBeNull();
  });

  it("zeigt kein Abzeichen, wenn senderIsAgent false liefert", () => {
    const e = ev({ seq: 1, content: { body: "Hallo" } });
    const msg = msgOf(e);
    render(<MessageView msg={msg} me="a" senderIsAgent={() => false} change={vi.fn()} onThread={undefined} />);
    expect(screen.queryByText("Agent")).toBeNull();
  });
});

describe("MessageView: Nachrichten des eigenen Agenten löschen (Vertrag docs/entwicklung/agenten-s1-vertrag.md, Rechte)", () => {
  it("der Mensch sieht bei seinem Agenten „Löschen“, aber nicht „Bearbeiten“", () => {
    const msg = msgOf(ev({ seq: 1, sender: "@bot_von_till:srv", content: { body: "Test" } }));
    render(<MessageView msg={msg} me="till" senderIsAgent={() => true} agentOwner={() => "till"} change={vi.fn()} onThread={undefined} />);
    expect(screen.getByRole("button", { name: "Löschen" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Bearbeiten" })).toBeNull();
  });

  it("ein anderer Mensch sieht beim fremden Agenten keinen Löschknopf", () => {
    const msg = msgOf(ev({ seq: 1, sender: "@bot_von_till:srv", content: { body: "Test" } }));
    render(<MessageView msg={msg} me="anna" senderIsAgent={() => true} agentOwner={() => "till"} change={vi.fn()} onThread={undefined} />);
    expect(screen.queryByRole("button", { name: "Löschen" })).toBeNull();
  });
});
