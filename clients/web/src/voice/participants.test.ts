import { describe, expect, it } from "vitest";
import { amIIn, applyVoiceParticipants, findSelf, isKicked, withLocalSelfState } from "./participants";
import type { VoiceParticipant } from "../api";

describe("applyVoiceParticipants", () => {
  it("ersetzt die Liste vollständig durch die neueste (keine Zusammenführung nötig)", () => {
    const prev: VoiceParticipant[] = [{ username: "a", muted: false, speaking: false }];
    const next: VoiceParticipant[] = [
      { username: "a", muted: true, speaking: false },
      { username: "b", muted: false, speaking: true },
    ];
    expect(applyVoiceParticipants(prev, next)).toEqual(next);
  });

  it("eine leere Liste bedeutet leer (Vertrag: 'leere Liste = leer')", () => {
    const prev: VoiceParticipant[] = [{ username: "a", muted: false, speaking: false }];
    expect(applyVoiceParticipants(prev, [])).toEqual([]);
  });
});

describe("withLocalSelfState", () => {
  it("überschreibt muted/speaking des eigenen Eintrags mit dem lokalen Stand", () => {
    const list: VoiceParticipant[] = [
      { username: "me", muted: false, speaking: false },
      { username: "other", muted: false, speaking: true },
    ];
    const out = withLocalSelfState(list, "me", { muted: true, speaking: false });
    expect(out).toEqual([
      { username: "me", muted: true, speaking: false },
      { username: "other", muted: false, speaking: true },
    ]);
  });

  it("lässt fremde Einträge unverändert", () => {
    const list: VoiceParticipant[] = [{ username: "other", muted: false, speaking: true }];
    const out = withLocalSelfState(list, "me", { muted: true, speaking: true });
    expect(out).toEqual(list);
  });

  it("gibt dieselbe Referenz zurück, wenn sich nichts ändert (keine unnötigen Re-Renders)", () => {
    const list: VoiceParticipant[] = [{ username: "me", muted: true, speaking: false }];
    const out = withLocalSelfState(list, "me", { muted: true, speaking: false });
    expect(out).toBe(list);
  });

  it("ist ein No-Op, wenn das eigene Konto (noch) nicht in der Liste ist", () => {
    const list: VoiceParticipant[] = [{ username: "other", muted: false, speaking: false }];
    const out = withLocalSelfState(list, "me", { muted: true, speaking: true });
    expect(out).toBe(list);
  });
});

describe("isKicked", () => {
  const me = "bob";
  const roomId = "r1";

  it("erkennt Rauswurf: eigener Kanal, Liste ohne mich", () => {
    const parts: VoiceParticipant[] = [{ username: "anna", muted: false, speaking: false }];
    expect(isKicked(roomId, roomId, parts, me)).toBe(true);
  });

  it("kein Rauswurf, wenn ich noch in der Liste stehe", () => {
    const parts: VoiceParticipant[] = [
      { username: "anna", muted: false, speaking: false },
      { username: me, muted: false, speaking: false },
    ];
    expect(isKicked(roomId, roomId, parts, me)).toBe(false);
  });

  it("kein Rauswurf, wenn die Nachricht einen ANDEREN Kanal betrifft", () => {
    const parts: VoiceParticipant[] = [{ username: "anna", muted: false, speaking: false }];
    expect(isKicked("anderer-raum", roomId, parts, me)).toBe(false);
  });

  it("kein Rauswurf bei leerer Liste, wenn ich auch leer bin und der Kanal gerade neu/leer ist (Grenzfall: eigener Kanal, Liste komplett leer, me nicht drin -> trotzdem Rauswurf laut Definition)", () => {
    // Bewusst dokumentiert: eine leere Liste für den eigenen Kanal zählt als Rauswurf, wenn man
    // vorher "drin" war (useVoiceChannel ruft isKicked nur auf, solange eine Session läuft).
    expect(isKicked(roomId, roomId, [], me)).toBe(true);
  });
});

describe("findSelf / amIIn", () => {
  const list: VoiceParticipant[] = [{ username: "me", muted: false, speaking: true }];

  it("findSelf findet den eigenen Eintrag", () => {
    expect(findSelf(list, "me")).toEqual({ username: "me", muted: false, speaking: true });
  });

  it("findSelf liefert undefined, wenn man nicht drin ist", () => {
    expect(findSelf(list, "andere")).toBeUndefined();
  });

  it("amIIn spiegelt findSelf als Bool", () => {
    expect(amIIn(list, "me")).toBe(true);
    expect(amIIn(list, "andere")).toBe(false);
    expect(amIIn([], "me")).toBe(false);
  });
});
