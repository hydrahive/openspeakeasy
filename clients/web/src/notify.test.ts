import { describe, expect, it } from "vitest";
import { DEFAULT_SETTINGS, hintsFor, loadSettings, saveSettings, type NotifySettings } from "./notify";
import type { UnreadInfo } from "./unread";

const m = (entries: [string, Partial<UnreadInfo>][]) => new Map(entries.map(([k, v]) => [k, { unread: 0, mentions: 0, last_seq: 0, ...v }]));
const meta = (id: string) => ({ "!a": { name: "allgemein", dm: false }, "!d": { name: "anna", dm: true } })[id];
const all: NotifySettings = { ...DEFAULT_SETTINGS, level: "all" };

describe("hintsFor", () => {
  it("erster Stand nach dem Verbinden löst nichts aus (Altbestand)", () => {
    expect(hintsFor(null, m([["!a", { unread: 5 }]]), all, meta, null)).toEqual([]);
  });

  it("„mentions“: neue Nachricht in einem Raum → nichts, Erwähnung → Hinweis, DM → Hinweis", () => {
    const s = DEFAULT_SETTINGS; // level mentions
    expect(hintsFor(m([]), m([["!a", { unread: 1 }]]), s, meta, null)).toEqual([]);
    expect(hintsFor(m([]), m([["!a", { unread: 1, mentions: 1 }]]), s, meta, null)).toEqual([{ roomId: "!a", title: "Erwähnung in #allgemein", important: true }]);
    expect(hintsFor(m([]), m([["!d", { unread: 1 }]]), s, meta, null)).toEqual([{ roomId: "!d", title: "Neue Nachricht von anna", important: true }]);
  });

  it("„all“: jede neue Nachricht, aber nur bei steigenden Zählern", () => {
    expect(hintsFor(m([["!a", { unread: 1 }]]), m([["!a", { unread: 2 }]]), all, meta, null)).toEqual([{ roomId: "!a", title: "Neue Nachricht in #allgemein", important: false }]);
    expect(hintsFor(m([["!a", { unread: 2 }]]), m([["!a", { unread: 0 }]]), all, meta, null)).toEqual([]); // gelesen
  });

  it("offener, sichtbarer Raum und „off“ lösen nichts aus", () => {
    expect(hintsFor(m([]), m([["!d", { unread: 1 }]]), all, meta, "!d")).toEqual([]);
    expect(hintsFor(m([]), m([["!d", { unread: 1 }]]), { ...all, level: "off" }, meta, null)).toEqual([]);
  });

  it("unbekannter Raum (noch nicht in der Liste) bekommt einen neutralen Titel", () => {
    expect(hintsFor(m([]), m([["!x", { unread: 1 }]]), all, meta, null)[0]!.title).toBe("Neue Nachricht in #einem Raum");
  });
});

describe("Einstellungen", () => {
  it("speichern und laden; kaputte Werte → Standard", () => {
    const store = new Map<string, string>();
    const st = { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => void store.set(k, v) };
    expect(loadSettings(st)).toEqual(DEFAULT_SETTINGS);
    saveSettings({ level: "all", sound: false, desktop: true }, st);
    expect(loadSettings(st)).toEqual({ level: "all", sound: false, desktop: true });
    store.set("openspeakeasy.notify.v1", '{"level":"laut","sound":"ja"}');
    expect(loadSettings(st)).toEqual(DEFAULT_SETTINGS);
    store.set("openspeakeasy.notify.v1", "kein json");
    expect(loadSettings(st)).toEqual(DEFAULT_SETTINGS);
  });
});
