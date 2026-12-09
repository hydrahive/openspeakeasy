import { describe, expect, it } from "vitest";
import { amIIn, applyVoiceParticipants, findSelf, withLocalSelfState } from "./participants";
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
