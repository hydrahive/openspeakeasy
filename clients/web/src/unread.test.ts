import { describe, expect, it } from "vitest";
import { clearUnread, countFor, formatCount, mergeUnread, nextMark, titleFor, totals, type UnreadMap } from "./unread";

const m = (...rows: [string, number, number, number][]): UnreadMap => new Map(rows.map(([id, unread, mentions, last]) => [id, { unread, mentions, last_seq: last }]));

describe("mergeUnread", () => {
  it("übernimmt gemeldete Räume und lässt die übrigen unverändert", () => {
    const cur = m(["!a", 1, 0, 5], ["!b", 2, 1, 9]);
    const next = mergeUnread(cur, [{ room_id: "!a", last_seq: 6, unread: 4, mentions: 2 }]);
    expect(next.get("!a")).toEqual({ unread: 4, mentions: 2, last_seq: 6 });
    expect(next.get("!b")).toEqual({ unread: 2, mentions: 1, last_seq: 9 });
  });
  it("legt neue Räume an (neue Direktnachricht)", () => {
    const next = mergeUnread(m(), [{ room_id: "!dm", last_seq: 1, unread: 0, mentions: 0 }]);
    expect([...next.keys()]).toEqual(["!dm"]);
  });
  it("verändert das alte Objekt nicht und gibt bei leerer Meldung dasselbe zurück", () => {
    const cur = m(["!a", 1, 0, 5]);
    const same = mergeUnread(cur, []);
    expect(same).toBe(cur);
    const next = mergeUnread(cur, [{ room_id: "!a", last_seq: 6, unread: 9, mentions: 0 }]);
    expect(next).not.toBe(cur);
    expect(cur.get("!a")!.unread).toBe(1);
  });
});

describe("clearUnread", () => {
  it("setzt beide Zähler eines Raums auf 0 und behält die Position", () => {
    const next = clearUnread(m(["!a", 3, 2, 7]), "!a");
    expect(next.get("!a")).toEqual({ unread: 0, mentions: 0, last_seq: 7 });
  });
  it("lässt andere Räume unberührt", () => {
    const next = clearUnread(m(["!a", 3, 2, 7], ["!b", 5, 0, 1]), "!a");
    expect(next.get("!b")!.unread).toBe(5);
  });
  it("gibt dieselbe Map zurück, wenn nichts zu tun ist (kein unnötiges Neuzeichnen)", () => {
    const cur = m(["!a", 0, 0, 7]);
    expect(clearUnread(cur, "!a")).toBe(cur);
    expect(clearUnread(cur, "!unbekannt")).toBe(cur);
  });
});

describe("totals und countFor", () => {
  it("summiert über alle Räume", () => {
    expect(totals(m(["!a", 3, 1, 1], ["!b", 4, 2, 1]))).toEqual({ unread: 7, mentions: 3 });
    expect(totals(m())).toEqual({ unread: 0, mentions: 0 });
  });
  it("bevorzugt die Meldung des Kanals vor dem Stand beim Laden der Liste", () => {
    const room = { room_id: "!a", unread: 5, mentions: 1 };
    expect(countFor(room, m(["!a", 0, 0, 9]))).toEqual({ unread: 0, mentions: 0 });
    expect(countFor(room, m())).toEqual({ unread: 5, mentions: 1 });
  });
});

describe("nextMark", () => {
  it("meldet nur, wenn der Raum sichtbar ist und es etwas Neues gibt", () => {
    expect(nextMark(10, 5, true)).toBe(10);
    expect(nextMark(10, 5, false)).toBeNull(); // Tab im Hintergrund: nicht als gelesen melden
    expect(nextMark(10, 10, true)).toBeNull(); // nichts Neues
    expect(nextMark(5, 10, true)).toBeNull(); // die Marke geht nie zurück
    expect(nextMark(0, 0, true)).toBeNull();
  });
});

describe("Anzeige", () => {
  it("kürzt ab 100", () => {
    expect(formatCount(0)).toBe("0");
    expect(formatCount(99)).toBe("99");
    expect(formatCount(100)).toBe("99+");
  });
  it("setzt die Zahl in den Titel des Tabs", () => {
    expect(titleFor("shipit-connect", 0)).toBe("shipit-connect");
    expect(titleFor("shipit-connect", 3)).toBe("(3) shipit-connect");
    expect(titleFor("shipit-connect", 250)).toBe("(99+) shipit-connect");
  });
});
