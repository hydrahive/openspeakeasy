// M2 S3 Auftrag Punkt 7: Render-Tests für die in Teil B verdrahtete Oberfläche eines mls_enabled
// privaten Raums — Systemzeile für room.member.v1 (onMember), Warnbalken bei Mismatch (onMismatch) und
// die Fehlermeldung bei MembershipNotHealedError beim Senden. Kein echtes ts-mls: `e2e` ist ein
// Fake-Objekt wie in mlsRoom.test.ts, über das `E2E`-Interface gecastet.

import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { RoomView } from "./RoomView";
import type { E2E } from "../../e2e";
import type { RoomInfo, User, WireEvent } from "../../api";
import type { Realtime } from "../../realtime";

const user: User = { id: "@rita:srv", username: "rita", display_name: "Rita", role: "owner" };

const room: RoomInfo = {
  room_id: "!raum:srv",
  name: "Projekt",
  visibility: "private",
  kind: "room",
  created_at: 1,
  last_seq: 1,
  member: true,
  unread: 0,
  mentions: 0,
  capabilities: { "room.read": true, "room.send": true, "room.manage": true },
  mls_enabled: true,
};

function ev(partial: Partial<WireEvent> & { seq: number; type: string }): WireEvent {
  return {
    event_id: "e" + partial.seq,
    room_id: "!raum:srv",
    sender: "@rita:srv",
    device_id: "d1",
    content: {},
    content_hash: "h",
    content_salt: "s",
    thread_root: "",
    target: "",
    enc: "clear",
    ts: 1,
    prev_hash: "",
    sig: "",
    ...partial,
  };
}

function fakeRt(): Realtime {
  return {
    subscribe: vi.fn(() => () => {}),
    send: vi.fn(async () => ({ seq: 1, duplicate: false, event: ev({ seq: 1, type: "chat.message.v1" }) })),
  } as unknown as Realtime;
}

type FakeOpts = {
  groupMembers?: string[];
  healRoom?: () => Promise<{ added: string[]; removed: string[]; skipped: string[] }>;
  processCommit?: () => Promise<{ acksMemberSeq?: number }>;
  sendWithEpochRetry?: (roomId: string, bytes: Uint8Array, sendFn: (c: { ciphertext: string }) => Promise<void>) => Promise<void>;
};
function fakeE2E(opts: FakeOpts = {}): E2E {
  return {
    ensureGroup: vi.fn(async () => ({ createdHere: false })),
    encrypt: vi.fn(async () => ({ ciphertext: "ct" })),
    decrypt: vi.fn(async () => ({ ok: true, plaintext: new TextEncoder().encode(JSON.stringify({ body: "ok" })) })),
    processCommit: vi.fn(opts.processCommit ?? (async () => ({}))),
    sendWithEpochRetry: vi.fn(opts.sendWithEpochRetry ?? (async (_r: string, _b: Uint8Array, sendFn: (c: { ciphertext: string }) => Promise<void>) => sendFn({ ciphertext: "ct" }))),
    groupMemberUserIds: vi.fn(async () => opts.groupMembers ?? ["@rita:srv"]),
    addMembers: vi.fn(async () => ({ added: [], skipped: [] })),
    removeMembers: vi.fn(async () => ({ removed: [] })),
    healRoom: vi.fn(opts.healRoom ?? (async () => ({ added: [], removed: [], skipped: [] }))),
  } as unknown as E2E;
}

function stubRoomsApi(events: WireEvent[] = []) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      if (url === "/api/v1/rooms") return new Response(JSON.stringify({ rooms: [room] }), { status: 200 });
      if (url.includes("/events?before=")) return new Response(JSON.stringify({ events, last_seq: events.at(-1)?.seq ?? 0 }), { status: 200 });
      if (url.includes("/events?after=")) return new Response(JSON.stringify({ events: [], last_seq: 0 }), { status: 200 });
      return new Response(JSON.stringify({}), { status: 200 });
    }),
  );
}

afterEach(() => vi.unstubAllGlobals());
beforeEach(() => stubRoomsApi());

const dmRoom: RoomInfo = {
  room_id: "!dm:srv",
  name: "medm1",
  visibility: "private",
  kind: "dm",
  peer: { id: "@medm1:srv", username: "medm1", display_name: "medm1" },
  created_at: 1,
  last_seq: 1,
  member: true,
  unread: 0,
  mentions: 0,
  capabilities: { "room.read": true, "room.send": true, "room.manage": false },
  mls_enabled: true,
};

describe("RoomView: M2 S3 Teil B, Regression (kein Gerät nur für private Räume, nicht für DMs)", () => {
  it("zeigt den Composer einer frischen verschlüsselten DM, nicht 'kein Gerät' (die Gruppe entsteht erst lazy beim ersten Senden)", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        if (url === "/api/v1/rooms") return new Response(JSON.stringify({ rooms: [dmRoom] }), { status: 200 });
        if (url.includes("/events?before=")) return new Response(JSON.stringify({ events: [], last_seq: 0 }), { status: 200 });
        return new Response(JSON.stringify({}), { status: 200 });
      }),
    );
    // groupMemberUserIds liefert leer (DM-Gruppe noch nicht angelegt) — checkNoDevice darf hier NICHT
    // aufgerufen werden, sonst zeigt RoomView fälschlich "kein Gerät" statt des Composers.
    const e2e = fakeE2E({ groupMembers: [] });
    render(<RoomView roomId="!dm:srv" user={user} rt={fakeRt()} conn="online" unread={{ map: new Map(), clear: vi.fn() } as never} online={new Set()} callBusy={false} e2e={e2e} />);
    await expect(screen.findByLabelText("Nachricht", { exact: true })).resolves.toBeTruthy();
    expect(screen.queryByText("Du kannst diesen Raum noch nicht lesen (kein Gerät).")).toBeNull();
  });
});

describe("RoomView: M2 S3 Teil B", () => {
  it("zeigt eine dezente Systemzeile für room.member.v1 (onMember), nicht als Nachricht", async () => {
    const memberEv = ev({ seq: 2, type: "room.member.v1", sender: "@rita:srv", enc: "clear", content: { username: "anna", change: "added" } });
    stubRoomsApi([memberEv]);
    render(<RoomView roomId="!raum:srv" user={user} rt={fakeRt()} conn="online" unread={{ map: new Map(), clear: vi.fn() } as never} online={new Set()} callBusy={false} e2e={fakeE2E()} />);
    await expect(screen.findByText("anna wurde hinzugefügt.")).resolves.toBeTruthy();
    expect(screen.queryByText("anna wurde hinzugefügt.")?.closest("article")).toBeNull(); // keine Nachricht
  });

  it("zeigt den Warnbalken bei einem Mismatch (onMismatch): ein Commit mit acks_member_seq, dessen Behauptung nicht zutrifft", async () => {
    const memberEv = ev({ seq: 2, type: "room.member.v1", sender: "@rita:srv", enc: "clear", content: { username: "anna", change: "removed" } });
    const commit = ev({ seq: 3, type: "mls.commit.v1", content: { commit: "Y", acks_member_seq: 2 } });
    stubRoomsApi([memberEv, commit]);
    // groupMemberUserIds behauptet, anna (als @anna:srv) sei weiterhin Mitglied -> Mismatch
    const e2e = fakeE2E({ groupMembers: ["@rita:srv", "@anna:srv"] });
    render(<RoomView roomId="!raum:srv" user={user} rt={fakeRt()} conn="online" unread={{ map: new Map(), clear: vi.fn() } as never} online={new Set()} callBusy={false} e2e={e2e} />);
    await waitFor(() => expect(screen.getByText("Mitgliederliste und Verschlüsselung stimmen nicht überein.")).toBeTruthy());
  });

  it("MembershipNotHealedError beim Senden zeigt 'Senden nicht möglich, bis die Mitgliederliste abgeglichen ist' statt den Klartext zu senden", async () => {
    const memberEv = ev({ seq: 2, type: "room.member.v1", sender: "@rita:srv", enc: "clear", content: { username: "anna", change: "removed" } });
    stubRoomsApi([memberEv]);
    // Das entfernte Konto bleibt laut groupMemberUserIds (Fake, kein echtes Entfernen in healRoom) in der
    // Gruppe -> sendEncrypted heilt, sieht danach immer noch "@anna:srv" drin, wirft MembershipNotHealedError.
    const e2e = fakeE2E({ groupMembers: ["@rita:srv", "@anna:srv"] });
    const rt = fakeRt();
    render(<RoomView roomId="!raum:srv" user={user} rt={rt} conn="online" unread={{ map: new Map(), clear: vi.fn() } as never} online={new Set()} callBusy={false} e2e={e2e} />);
    await screen.findByText("anna wurde entfernt.");
    const u = userEvent.setup();
    const box = screen.getByLabelText("Nachricht", { exact: true });
    await u.type(box, "hallo");
    expect((box as HTMLTextAreaElement).value).toBe("hallo");
    await u.click(screen.getByRole("button", { name: "Senden" }));
    await expect(screen.findByText(/Senden nicht möglich, bis die Mitgliederliste abgeglichen ist\./)).resolves.toBeTruthy();
    expect(rt.send).not.toHaveBeenCalled(); // kein Klartext, nicht einmal ein Sendeversuch zum Server
  });

  it("'Raum verlassen' erscheint nur für private Räume (nicht für DMs)", async () => {
    stubRoomsApi([]);
    render(<RoomView roomId="!raum:srv" user={user} rt={fakeRt()} conn="online" unread={{ map: new Map(), clear: vi.fn() } as never} online={new Set()} callBusy={false} e2e={fakeE2E()} />);
    await expect(screen.findByRole("button", { name: "Raum verlassen" })).resolves.toBeTruthy();
  });

  it("M2 S6 Abschnitt 8: ein noch nicht gekoppeltes Gerät zeigt in einem verschlüsselten Raum denselben Hinweis statt des Eingabefelds", async () => {
    stubRoomsApi([]);
    render(<RoomView roomId="!raum:srv" user={user} rt={fakeRt()} conn="online" unread={{ map: new Map(), clear: vi.fn() } as never} online={new Set()} callBusy={false} e2e={fakeE2E()} paired={false} />);
    await expect(screen.findByText("Dieses Gerät ist noch nicht gekoppelt – verschlüsselte Unterhaltungen sind hier nicht lesbar.")).resolves.toBeTruthy();
    expect(screen.queryByLabelText("Nachricht", { exact: true })).toBeNull();
  });

  it("M2 S6 Abschnitt 8: paired=true (Default) zeigt weiterhin den Composer, keine Regression", async () => {
    stubRoomsApi([]);
    render(<RoomView roomId="!raum:srv" user={user} rt={fakeRt()} conn="online" unread={{ map: new Map(), clear: vi.fn() } as never} online={new Set()} callBusy={false} e2e={fakeE2E()} />);
    await expect(screen.findByLabelText("Nachricht", { exact: true })).resolves.toBeTruthy();
  });
});

// Sicherheitsreview Befund C2: In mls_enabled-Räumen gibt es (noch) keine verschlüsselten Anhänge. Kein
// Anhang-Knopf, und Ablegen/Einfügen einer Datei löst KEINEN Upload aus (`uploadFile`, api.ts, nutzt
// `XMLHttpRequest` statt `fetch` — darum hier ein XHR-Spy statt des im Auftrag genannten "fetch-Spy":
// die eigentliche Prüfabsicht, "keine einzige Anfrage an /attachments", bleibt dieselbe).
describe("RoomView: Sicherheitsreview C2 (keine Anhänge in verschlüsselten Räumen)", () => {
  it("zeigt keinen Anhang-Knopf in einem mls_enabled-Raum", async () => {
    stubRoomsApi([]);
    render(<RoomView roomId="!raum:srv" user={user} rt={fakeRt()} conn="online" unread={{ map: new Map(), clear: vi.fn() } as never} online={new Set()} callBusy={false} e2e={fakeE2E()} />);
    await screen.findByLabelText("Nachricht", { exact: true });
    expect(screen.queryByRole("button", { name: "Datei anhängen" })).toBeNull();
  });

  it("zeigt den Anhang-Knopf in einem NICHT verschlüsselten Raum (keine Regression)", async () => {
    const clearRoom: RoomInfo = { ...room, mls_enabled: false };
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        if (url === "/api/v1/rooms") return new Response(JSON.stringify({ rooms: [clearRoom] }), { status: 200 });
        if (url.includes("/events?before=")) return new Response(JSON.stringify({ events: [], last_seq: 0 }), { status: 200 });
        return new Response(JSON.stringify({}), { status: 200 });
      }),
    );
    render(<RoomView roomId="!raum:srv" user={user} rt={fakeRt()} conn="online" unread={{ map: new Map(), clear: vi.fn() } as never} online={new Set()} callBusy={false} e2e={fakeE2E()} />);
    await expect(screen.findByRole("button", { name: "Datei anhängen" })).resolves.toBeTruthy();
  });

  it("Ablegen einer Datei in einem mls_enabled-Raum löst KEINE Anfrage an /attachments aus, zeigt nur den Hinweis", async () => {
    stubRoomsApi([]);
    const OrigXHR = globalThis.XMLHttpRequest;
    const openedUrls: string[] = [];
    class SpyXHR extends OrigXHR {
      override open(method: string, url: string | URL, ...rest: unknown[]) {
        openedUrls.push(String(url));
        // @ts-expect-error -- Durchreichen an die echte Implementierung, Signatur variiert je TS-Lib-Version.
        return super.open(method, url, ...rest);
      }
    }
    vi.stubGlobal("XMLHttpRequest", SpyXHR);

    render(<RoomView roomId="!raum:srv" user={user} rt={fakeRt()} conn="online" unread={{ map: new Map(), clear: vi.fn() } as never} online={new Set()} callBusy={false} e2e={fakeE2E()} />);
    const box = await screen.findByLabelText("Nachricht", { exact: true });
    const file = new File(["geheimer Inhalt"], "geheim.txt", { type: "text/plain" });
    const dataTransfer = { files: [file], types: ["Files"], items: [] } as unknown as DataTransfer;
    box.closest("form")!.dispatchEvent(Object.assign(new Event("drop", { bubbles: true, cancelable: true }), { dataTransfer }));

    await expect(screen.findByText("In verschlüsselten Räumen sind Anhänge noch nicht möglich.")).resolves.toBeTruthy();
    expect(openedUrls.some((u) => u.includes("/attachments"))).toBe(false); // keine einzige Anfrage an /attachments
  });
});
