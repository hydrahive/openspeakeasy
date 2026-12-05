import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Realtime, RealtimeError, defaultBackoff, defaultUrl } from "./realtime";
import type { WireEvent } from "./api";

/** Eine steuerbare Verbindung: Der Test spielt den Server. */
class FakeSocket {
  static all: FakeSocket[] = [];
  sent: Record<string, unknown>[] = [];
  onmessage: ((e: { data: unknown }) => void) | null = null;
  onclose: (() => void) | null = null;
  onerror: (() => void) | null = null;
  closedByClient = false;
  constructor(public url: string) {
    FakeSocket.all.push(this);
  }
  send(data: string) {
    this.sent.push(JSON.parse(data) as Record<string, unknown>);
  }
  close() {
    this.closedByClient = true;
    this.onclose?.();
  }
  // vom Test aufgerufen
  deliver(m: Record<string, unknown>) {
    this.onmessage?.({ data: JSON.stringify({ v: 1, ...m }) });
  }
  drop() {
    this.onclose?.();
  }
  of(type: string) {
    return this.sent.filter((m) => m.type === type);
  }
}

const ev = (seq: number, body = "x"): WireEvent => ({
  event_id: "$" + "A".repeat(43),
  room_id: "!r:a.example.org",
  seq,
  sender: "@anna:a.example.org",
  device_id: "D0123456789abcdef",
  type: "chat.message.v1",
  content: { body },
  content_hash: "H".repeat(43),
  content_salt: "S".repeat(22),
  thread_root: "",
  target: "",
  enc: "clear",
  ts: 1700000000000 + seq,
  prev_hash: seq === 1 ? "" : "$" + "B".repeat(43),
  sig: "S".repeat(86),
});

const ROOM = "!r:a.example.org";

function make(extra: Partial<ConstructorParameters<typeof Realtime>[0]> = {}) {
  return new Realtime({ url: () => "ws://test.invalid/ws", WebSocketImpl: FakeSocket as unknown as new (u: string) => WebSocket, backoff: () => 100, ...extra });
}
const last = () => FakeSocket.all[FakeSocket.all.length - 1]!;

beforeEach(() => {
  FakeSocket.all = [];
  vi.useFakeTimers();
});
afterEach(() => vi.useRealTimers());

describe("Realtime", () => {
  it("fordert Zähler erst nach ready an, meldet sie an Zuhörer und fordert sie nach dem Wiederverbinden neu an", () => {
    const rt = make();
    const got: unknown[] = [];
    const off = rt.watchUnread((r) => got.push(r));
    const s = last();
    expect(s.of("watch_unread")).toEqual([]); // vor ready nichts
    s.deliver({ type: "ready" });
    expect(s.of("watch_unread")).toHaveLength(1);
    s.deliver({ type: "unread", rooms: [{ room_id: ROOM, last_seq: 3, unread: 2, mentions: 1 }] });
    expect(got).toEqual([[{ room_id: ROOM, last_seq: 3, unread: 2, mentions: 1 }]]);
    s.drop();
    vi.advanceTimersByTime(200);
    const s2 = last();
    expect(s2).not.toBe(s);
    s2.deliver({ type: "ready" });
    expect(s2.of("watch_unread")).toHaveLength(1);
    off();
    s2.deliver({ type: "unread", rooms: [{ room_id: ROOM, last_seq: 4, unread: 3, mentions: 0 }] });
    expect(got).toHaveLength(1); // nach dem Abmelden kommt nichts mehr an
  });

  it("fordert ohne Zuhörer keine Zähler an und übersteht eine fehlerhafte unread-Nachricht", () => {
    const rt = make();
    rt.subscribe(ROOM, 1, { event() {} });
    const s = last();
    s.deliver({ type: "ready" });
    expect(s.of("watch_unread")).toEqual([]);
    const got: unknown[] = [];
    rt.watchUnread((r) => got.push(r));
    s.deliver({ type: "unread" }); // ohne rooms
    s.deliver({ type: "unread", rooms: "kaputt" });
    expect(got).toEqual([[], []]);
  });

  it("fordert die Anwesenheit erst nach ready an, meldet die Liste und fordert sie nach dem Wiederverbinden neu an", () => {
    const rt = make();
    const got: unknown[] = [];
    rt.watchPresence((o) => got.push(o));
    const s = last();
    expect(s.of("watch_presence")).toEqual([]);
    s.deliver({ type: "ready" });
    expect(s.of("watch_presence")).toHaveLength(1);
    s.deliver({ type: "presence", online: ["anna", "bob"] });
    s.deliver({ type: "presence", online: "kaputt" });
    s.deliver({ type: "presence", online: ["anna", 5, null] });
    expect(got).toEqual([["anna", "bob"], [], ["anna"]]);
    s.drop();
    vi.advanceTimersByTime(200);
    const s2 = last();
    s2.deliver({ type: "ready" });
    expect(s2.of("watch_presence")).toHaveLength(1);
  });

  it("schickt ohne Zuhörer nie watch_presence", () => {
    const rt = make();
    rt.watchUnread(() => undefined);
    last().deliver({ type: "ready" });
    expect(last().of("watch_presence")).toEqual([]);
  });

  it("baut die Adresse aus der Herkunft der Seite: ws bei http, wss bei https, nie ein fester Host", () => {
    const real = window.location;
    const withLocation = (protocol: string, host: string) => {
      vi.stubGlobal("location", { protocol, host });
      try {
        return defaultUrl();
      } finally {
        vi.unstubAllGlobals();
      }
    };
    expect(withLocation("http:", "chat.example.org")).toBe("ws://chat.example.org/api/v1/ws");
    expect(withLocation("https:", "chat.example.org")).toBe("wss://chat.example.org/api/v1/ws");
    expect(withLocation("https:", "a.example.org:8443")).toBe("wss://a.example.org:8443/api/v1/ws");
    expect(window.location).toBe(real);
  });

  it("sendet subscribe erst nach ready und mit der gemerkten Position", () => {
    const rt = make();
    rt.subscribe(ROOM, 7, { event() {} });
    const s = last();
    expect(s.sent).toEqual([]); // vor ready nichts
    s.deliver({ type: "ready" });
    expect(s.of("subscribe")).toEqual([{ v: 1, type: "subscribe", id: "s:" + ROOM, room_id: ROOM, since: 7 }]);
    expect(rt.connection).toBe("online");
  });

  it("liefert Ereignisse in Reihenfolge und ignoriert schon gesehene", () => {
    const rt = make();
    const got: number[] = [];
    rt.subscribe(ROOM, 1, { event: (e) => got.push(e.seq) });
    const s = last();
    s.deliver({ type: "ready" });
    s.deliver({ type: "event", room_id: ROOM, event: ev(2) });
    s.deliver({ type: "event", room_id: ROOM, event: ev(2) }); // doppelt
    s.deliver({ type: "event", room_id: ROOM, event: ev(1) }); // älter
    s.deliver({ type: "event", room_id: ROOM, event: ev(3) });
    expect(got).toEqual([2, 3]);
  });

  it("erkennt eine Lücke, liefert nichts Falsches und abonniert ab der letzten bekannten Position neu", () => {
    const rt = make();
    const got: number[] = [];
    rt.subscribe(ROOM, 1, { event: (e) => got.push(e.seq) });
    const s = last();
    s.deliver({ type: "ready" });
    s.deliver({ type: "event", room_id: ROOM, event: ev(2) });
    s.deliver({ type: "event", room_id: ROOM, event: ev(4) }); // 3 fehlt
    expect(got).toEqual([2]);
    const subs = s.of("subscribe");
    expect(subs[subs.length - 1]).toMatchObject({ since: 2 });
  });

  it("verbindet nach Abbruch mit Wartezeit neu und abonniert ab der zuletzt gelieferten Position", () => {
    const rt = make();
    const states: string[] = [];
    rt.onState((s) => states.push(s));
    rt.subscribe(ROOM, 0, { event() {} });
    last().deliver({ type: "ready" });
    last().deliver({ type: "event", room_id: ROOM, event: ev(1) });
    last().deliver({ type: "event", room_id: ROOM, event: ev(2) });
    const first = last();
    first.drop();
    expect(rt.connection).toBe("offline");
    expect(FakeSocket.all.length).toBe(1); // noch nicht: Wartezeit läuft
    vi.advanceTimersByTime(99);
    expect(FakeSocket.all.length).toBe(1);
    vi.advanceTimersByTime(1);
    expect(FakeSocket.all.length).toBe(2);
    last().deliver({ type: "ready" });
    expect(last().of("subscribe")[0]).toMatchObject({ room_id: ROOM, since: 2 });
    expect(states).toEqual(["offline", "connecting", "online", "offline", "connecting", "online"]);
  });

  it("steigert die Wartezeit bis zu einer Obergrenze und setzt sie nach ready zurück", () => {
    expect([0, 1, 2, 3, 4, 5, 10].map(defaultBackoff)).toEqual([1000, 2000, 4000, 8000, 15000, 15000, 15000]);
    const waits: number[] = [];
    const rt = new Realtime({ url: () => "ws://test.invalid/ws", WebSocketImpl: FakeSocket as unknown as new (u: string) => WebSocket, backoff: (n) => (waits.push(n), 50) });
    rt.start();
    last().drop();
    vi.advanceTimersByTime(50);
    last().drop();
    vi.advanceTimersByTime(50);
    last().deliver({ type: "ready" });
    last().drop();
    expect(waits).toEqual([0, 1, 0]); // nach ready wieder von vorn
  });

  it("send: Bestätigung erfüllt das Versprechen; duplicate wird durchgereicht", async () => {
    const rt = make();
    rt.start();
    last().deliver({ type: "ready" });
    const p = rt.send(ROOM, { body: "Hallo" }, "t1");
    const m = last().of("send")[0]!;
    expect(m).toMatchObject({ id: "m:t1", room_id: ROOM, event_type: "chat.message.v1", content: { body: "Hallo" }, txn_id: "t1" });
    last().deliver({ type: "ack", id: "m:t1", room_id: ROOM, seq: 5, event: ev(5), duplicate: true });
    await expect(p).resolves.toMatchObject({ seq: 5, duplicate: true });
  });

  it("send ohne Verbindung wartet und geht nach ready hinaus", async () => {
    const rt = make();
    const p = rt.send(ROOM, { body: "früh" }, "t1");
    expect(last().sent).toEqual([]);
    last().deliver({ type: "ready" });
    expect(last().of("send")).toHaveLength(1);
    last().deliver({ type: "ack", id: "m:t1", seq: 2, event: ev(2), duplicate: false });
    await expect(p).resolves.toMatchObject({ seq: 2 });
  });

  it("send, Abbruch vor der Bestätigung: Nach dem Wiederverbinden wird mit derselben txn_id erneut gesendet", async () => {
    const rt = make();
    rt.start();
    last().deliver({ type: "ready" });
    const p = rt.send(ROOM, { body: "genau einmal" }, "t9");
    expect(last().of("send")).toHaveLength(1);
    last().drop(); // Verbindung weg, Bestätigung unbekannt
    vi.advanceTimersByTime(100);
    last().deliver({ type: "ready" });
    const again = last().of("send");
    expect(again).toHaveLength(1);
    expect(again[0]).toMatchObject({ txn_id: "t9", content: { body: "genau einmal" } });
    last().deliver({ type: "ack", id: "m:t9", seq: 3, event: ev(3), duplicate: true });
    await expect(p).resolves.toMatchObject({ duplicate: true });
  });

  it("send: Fehler des Servers lehnen das Versprechen mit Code und Text ab", async () => {
    const rt = make();
    rt.start();
    last().deliver({ type: "ready" });
    const p = rt.send(ROOM, { body: "x" }, "t1");
    last().deliver({ type: "error", id: "m:t1", code: "forbidden", message: "Dafür fehlt dir die Berechtigung." });
    await expect(p).rejects.toMatchObject({ code: "forbidden", message: "Dafür fehlt dir die Berechtigung." });
    await expect(p).rejects.toBeInstanceOf(RealtimeError);
  });

  it("send mit gleicher txn_id gleichzeitig wird abgelehnt (kein Doppelversand aus der Oberfläche)", async () => {
    const rt = make();
    rt.start();
    last().deliver({ type: "ready" });
    void rt.send(ROOM, { body: "a" }, "t1");
    await expect(rt.send(ROOM, { body: "a" }, "t1")).rejects.toMatchObject({ code: "duplicate_txn" });
    expect(last().of("send")).toHaveLength(1);
  });

  it("meldet since_ahead, synced und den Entzug der Mitgliedschaft an die Oberfläche", () => {
    const rt = make();
    const calls: string[] = [];
    rt.subscribe(ROOM, 9, {
      event() {},
      synced: (n) => calls.push("synced " + n),
      ahead: (n) => calls.push("ahead " + n),
      ended: (r) => calls.push("ended " + r),
    });
    const s = last();
    s.deliver({ type: "ready" });
    s.deliver({ type: "since_ahead", room_id: ROOM, last_seq: 4 });
    s.deliver({ type: "synced", room_id: ROOM, seq: 4 });
    s.deliver({ type: "unsubscribed", room_id: ROOM, reason: "forbidden" });
    expect(calls).toEqual(["ahead 4", "synced 4", "ended forbidden"]);
    // nach dem Entzug wird dieser Raum beim Wiederverbinden nicht mehr abonniert
    s.drop();
    vi.advanceTimersByTime(100);
    last().deliver({ type: "ready" });
    expect(last().of("subscribe")).toHaveLength(0);
  });

  it("ein abgelehntes Abonnement wird der Oberfläche gemeldet und nicht wiederholt", () => {
    const rt = make();
    const ended: string[] = [];
    rt.subscribe(ROOM, 0, { event() {}, ended: (r) => ended.push(r) });
    last().deliver({ type: "ready" });
    last().deliver({ type: "error", id: "s:" + ROOM, code: "forbidden", message: "x" });
    expect(ended).toEqual(["forbidden"]);
    last().drop();
    vi.advanceTimersByTime(100);
    last().deliver({ type: "ready" });
    expect(last().of("subscribe")).toHaveLength(0);
  });

  it("unsubscribe sendet ab und entfernt das Abo; ein neueres Abo desselben Raums bleibt unberührt", () => {
    const rt = make();
    const a = { event: vi.fn() };
    const off = rt.subscribe(ROOM, 0, a);
    last().deliver({ type: "ready" });
    const b = { event: vi.fn() };
    rt.subscribe(ROOM, 0, b); // ersetzt das erste (z. B. Raum erneut geöffnet)
    off(); // das alte Abo darf das neue nicht beenden
    last().deliver({ type: "event", room_id: ROOM, event: ev(1) });
    expect(b.event).toHaveBeenCalledTimes(1);
    expect(a.event).not.toHaveBeenCalled();
    expect(last().of("unsubscribe")).toHaveLength(0);
  });

  it("meldet den Verlust der Anmeldung", () => {
    const lost = vi.fn();
    const rt = make({ onAuthLost: lost });
    rt.start();
    last().deliver({ type: "ready" });
    last().deliver({ type: "error", id: "m:x", code: "unauthenticated", message: "Deine Anmeldung ist beendet." });
    expect(lost).toHaveBeenCalledTimes(1);
  });

  it("close beendet, lehnt offene Sendungen ab und verbindet nie wieder", async () => {
    const rt = make();
    rt.start();
    last().deliver({ type: "ready" });
    const p = rt.send(ROOM, { body: "x" }, "t1");
    rt.close();
    await expect(p).rejects.toMatchObject({ code: "closed" });
    vi.advanceTimersByTime(60_000);
    expect(FakeSocket.all.length).toBe(1);
    expect(rt.connection).toBe("offline");
  });

  it("close während der Wartezeit vor dem Wiederverbinden verhindert das Wiederverbinden", () => {
    const rt = make();
    rt.subscribe(ROOM, 0, { event() {} });
    last().deliver({ type: "ready" });
    last().drop(); // Wartezeit läuft
    rt.close();
    vi.advanceTimersByTime(60_000);
    expect(FakeSocket.all.length).toBe(1);
  });

  it("nach close verbinden weder start noch subscribe noch send erneut", async () => {
    const rt = make();
    rt.start();
    last().deliver({ type: "ready" });
    rt.close();
    rt.start();
    rt.subscribe(ROOM, 0, { event() {} });
    await expect(rt.send(ROOM, { body: "x" }, "t1")).rejects.toMatchObject({ code: "closed" }); // wartet nicht endlos
    vi.advanceTimersByTime(60_000);
    expect(FakeSocket.all.length).toBe(1);
  });

  it("ignoriert Nachrichten einer alten Verbindung und Müll", () => {
    const rt = make();
    const got: number[] = [];
    rt.subscribe(ROOM, 0, { event: (e) => got.push(e.seq) });
    const old = last();
    old.deliver({ type: "ready" });
    old.drop();
    vi.advanceTimersByTime(100);
    const cur = last();
    cur.deliver({ type: "ready" });
    old.deliver({ type: "event", room_id: ROOM, event: ev(1) }); // Nachzügler der toten Verbindung
    cur.onmessage?.({ data: "kein json" });
    cur.onmessage?.({ data: new ArrayBuffer(4) });
    cur.deliver({ type: "event", room_id: "!fremd:a.example.org", event: ev(1) }); // nicht abonniert
    expect(got).toEqual([]);
    cur.deliver({ type: "event", room_id: ROOM, event: ev(1) });
    expect(got).toEqual([1]);
  });
});
