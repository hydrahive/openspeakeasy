import { describe, expect, it } from "vitest";
import { initialSpeakingState, nextSpeakingState, rmsLevel, type SpeakingState } from "./speaking";

describe("nextSpeakingState", () => {
  const threshold = 0.1;

  it("bleibt still, solange der Pegel unter der Schwelle liegt", () => {
    let state = initialSpeakingState;
    state = nextSpeakingState(state, 0.05, 0, threshold);
    state = nextSpeakingState(state, 0.02, 1000, threshold);
    expect(state.speaking).toBe(false);
  });

  it("wird erst nach 150ms über der Schwelle 'spricht'", () => {
    let state = initialSpeakingState;
    state = nextSpeakingState(state, 0.5, 0, threshold); // Start über Schwelle bei t=0
    expect(state.speaking).toBe(false);
    state = nextSpeakingState(state, 0.5, 100, threshold); // t=100: noch nicht 150ms
    expect(state.speaking).toBe(false);
    state = nextSpeakingState(state, 0.5, 149, threshold); // t=149: noch nicht
    expect(state.speaking).toBe(false);
    state = nextSpeakingState(state, 0.5, 150, threshold); // t=150: genau 150ms erreicht
    expect(state.speaking).toBe(true);
  });

  it("ein kurzer Ausreißer unter die Schwelle setzt die 150ms-Uhr zurück", () => {
    let state = initialSpeakingState;
    state = nextSpeakingState(state, 0.5, 0, threshold);
    state = nextSpeakingState(state, 0.5, 100, threshold); // 100ms über Schwelle
    state = nextSpeakingState(state, 0.02, 120, threshold); // kurz drunter -> zurück zu "still", since=null
    expect(state.speaking).toBe(false);
    expect(state.since).toBe(null);
    state = nextSpeakingState(state, 0.5, 130, threshold); // neue Uhr startet bei 130
    state = nextSpeakingState(state, 0.5, 270, threshold); // 140ms seit 130, noch nicht 150
    expect(state.speaking).toBe(false);
    state = nextSpeakingState(state, 0.5, 280, threshold); // 150ms seit 130
    expect(state.speaking).toBe(true);
  });

  it("bleibt 'spricht', solange der Pegel über der Schwelle bleibt", () => {
    let state: SpeakingState = { speaking: true, since: null };
    state = nextSpeakingState(state, 0.9, 1000, threshold);
    expect(state.speaking).toBe(true);
    expect(state.since).toBe(null);
  });

  it("wird erst nach 400ms unter der Schwelle 'spricht nicht'", () => {
    let state = { speaking: true, since: null as number | null };
    state = nextSpeakingState(state, 0.02, 0, threshold);
    expect(state.speaking).toBe(true); // noch nicht abgelaufen
    state = nextSpeakingState(state, 0.02, 399, threshold);
    expect(state.speaking).toBe(true);
    state = nextSpeakingState(state, 0.02, 400, threshold);
    expect(state.speaking).toBe(false);
  });

  it("ein kurzes Hochschnellen über die Schwelle setzt die 400ms-Uhr zurück", () => {
    let state = { speaking: true, since: null as number | null };
    state = nextSpeakingState(state, 0.02, 0, threshold);
    state = nextSpeakingState(state, 0.02, 300, threshold); // 300ms unter Schwelle
    state = nextSpeakingState(state, 0.5, 320, threshold); // kurz drüber -> zurück zu "spricht", since=null
    expect(state.speaking).toBe(true);
    expect(state.since).toBe(null);
    state = nextSpeakingState(state, 0.02, 330, threshold); // neue Uhr ab 330
    state = nextSpeakingState(state, 0.02, 700, threshold); // 370ms seit 330, noch nicht 400
    expect(state.speaking).toBe(true);
    state = nextSpeakingState(state, 0.02, 730, threshold); // 400ms seit 330
    expect(state.speaking).toBe(false);
  });
});

describe("rmsLevel", () => {
  it("liefert 0 für stille (alle Samples bei 128)", () => {
    expect(rmsLevel(new Uint8Array([128, 128, 128, 128]))).toBe(0);
  });

  it("liefert 0 für ein leeres Array", () => {
    expect(rmsLevel(new Uint8Array([]))).toBe(0);
  });

  it("liefert 1 für eine volle Rechteckwelle (0/255)", () => {
    expect(rmsLevel(new Uint8Array([0, 255]))).toBeCloseTo(1, 1);
  });
});
