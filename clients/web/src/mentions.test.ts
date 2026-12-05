import { describe, expect, it, vi } from "vitest";
import { activeToken, applyPick, resolveMentions, typedNames } from "./mentions";
import type { Peer } from "./api";

const peer = (u: string): Peer => ({ id: `@${u}:a.example.org`, username: u, display_name: u.toUpperCase() });

describe("activeToken", () => {
  it("findet das angefangene @name vor dem Cursor", () => {
    expect(activeToken("hallo @an", 9)).toEqual({ start: 6, query: "an" });
    expect(activeToken("@", 1)).toEqual({ start: 0, query: "" });
    expect(activeToken("(@Ann", 5)).toEqual({ start: 1, query: "ann" });
  });
  it("findet nichts mitten im Wort, in Mailadressen oder nach Leerzeichen", () => {
    expect(activeToken("mail@anna", 9)).toBeNull();
    expect(activeToken("@anna fertig", 12)).toBeNull();
    expect(activeToken("kein at", 7)).toBeNull();
    expect(activeToken("@@an", 4)).toBeNull();
  });
  it("richtet sich nach dem Cursor, nicht nach dem Textende", () => {
    expect(activeToken("hallo @an und mehr", 9)).toEqual({ start: 6, query: "an" });
    expect(activeToken("hallo @an und mehr", 18)).toBeNull();
  });
  it("findet in mehrzeiligem Text das @ der aktuellen Zeile", () => {
    expect(activeToken("erste\n@ben", 10)).toEqual({ start: 6, query: "ben" });
  });
});

describe("applyPick", () => {
  it("ersetzt den angefangenen Namen und setzt den Cursor hinter ein Leerzeichen", () => {
    const text = "hi @an";
    const t = activeToken(text, 6)!;
    expect(applyPick(text, 6, t, "anna")).toEqual({ text: "hi @anna ", caret: 9 });
  });
  it("fügt kein zweites Leerzeichen ein, wenn schon eines folgt, und springt dahinter", () => {
    const text = "hi @an und mehr";
    const t = activeToken(text, 6)!;
    expect(applyPick(text, 6, t, "anna")).toEqual({ text: "hi @anna und mehr", caret: 9 }); // Index 9 liegt direkt hinter dem vorhandenen Leerzeichen
  });
  it("behandelt einen Zeilenumbruch dahinter wie Leerraum", () => {
    const text = "@b\nzweite Zeile";
    const t = activeToken(text, 2)!;
    expect(applyPick(text, 2, t, "bob")).toEqual({ text: "@bob\nzweite Zeile", caret: 5 });
  });
  it("funktioniert am Textende", () => {
    const t = activeToken("@b", 2)!;
    expect(applyPick("@b", 2, t, "bob")).toEqual({ text: "@bob ", caret: 5 });
  });
});

describe("typedNames", () => {
  it("sammelt Namen in Reihenfolge ohne Wiederholung, in Kleinbuchstaben", () => {
    expect(typedNames("@Anna und @bob und @anna")).toEqual(["anna", "bob"]);
  });
  it("übergeht Mailadressen, zu kurze Namen und Sonderzeichen", () => {
    expect(typedNames("x@anna.example @ab @a_ @ @@bob")).toEqual([]);
  });
  it("begrenzt auf 20", () => {
    const t = Array.from({ length: 30 }, (_, i) => `@nutzer${String(i).padStart(2, "0")}`).join(" ");
    expect(typedNames(t)).toHaveLength(20);
  });
});

describe("resolveMentions", () => {
  const lookup = (known: string[]) => vi.fn(async (q: string) => known.filter((k) => k.startsWith(q)).map(peer));

  it("löst getippte Namen auf, die es gibt, und ignoriert unbekannte", async () => {
    const l = lookup(["anna", "bob"]);
    expect(await resolveMentions("hi @anna und @niemand", new Map(), l)).toEqual(["@anna:a.example.org"]);
  });
  it("verlangt einen genauen Treffer, nicht nur einen Anfang", async () => {
    const l = lookup(["annabelle"]);
    expect(await resolveMentions("@anna", new Map(), l)).toEqual([]);
  });
  it("übernimmt gewählte Personen ohne Abfrage, solange der Name noch im Text steht", async () => {
    const l = lookup([]);
    const picked = new Map([["anna", "@anna:a.example.org"]]);
    expect(await resolveMentions("hi @anna", picked, l)).toEqual(["@anna:a.example.org"]);
    expect(l).not.toHaveBeenCalled();
    expect(await resolveMentions("Name wieder gelöscht", picked, l)).toEqual([]);
    expect(await resolveMentions("hi @annabelle", picked, l)).toEqual([]); // anderer Name, nicht „anna“
  });
  it("erkennt einen Namen vor einem Satzpunkt", async () => {
    const l = lookup(["anna"]);
    expect(await resolveMentions("danke @anna.", new Map(), l)).toEqual(["@anna:a.example.org"]);
  });
  it("fragt jeden Namen nur einmal und nie mehr als nötig", async () => {
    const l = lookup(["anna"]);
    await resolveMentions("@anna @anna @anna", new Map(), l);
    expect(l).toHaveBeenCalledTimes(1);
  });
  it("sendet bei einem Fehler der Abfrage trotzdem, nur mit den gewählten Personen", async () => {
    const l = vi.fn(async () => {
      throw new Error("offline");
    });
    const picked = new Map([["bob", "@bob:a.example.org"]]);
    expect(await resolveMentions("@bob und @anna", picked, l)).toEqual(["@bob:a.example.org"]);
  });
  it("begrenzt auf 20 Erwähnungen", async () => {
    const names = Array.from({ length: 30 }, (_, i) => `nutzer${String(i).padStart(2, "0")}`);
    const l = lookup(names);
    const got = await resolveMentions(names.map((n) => "@" + n).join(" "), new Map(), l);
    expect(got).toHaveLength(20);
  });
  it("begrenzt auch gewählte Personen auf 20 (der Server lehnt mehr ab)", async () => {
    const names = Array.from({ length: 25 }, (_, i) => `nutzer${String(i).padStart(2, "0")}`);
    const picked = new Map(names.map((n) => [n, `@${n}:a.example.org`] as const));
    const got = await resolveMentions(names.map((n) => "@" + n).join(" "), picked, lookup([]));
    expect(got).toHaveLength(20);
    expect(got[0]).toBe("@nutzer00:a.example.org"); // die ersten bleiben, in der Reihenfolge der Wahl
  });
  it("liefert ohne @ im Text nichts und fragt nichts ab", async () => {
    const l = lookup(["anna"]);
    expect(await resolveMentions("kein at", new Map(), l)).toEqual([]);
    expect(l).not.toHaveBeenCalled();
  });
});
