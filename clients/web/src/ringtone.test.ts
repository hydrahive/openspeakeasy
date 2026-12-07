import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// jsdom kennt kein AudioContext/OscillatorNode: ein schlanker Fake genügt für die Zustandslogik
// (Start/Stop/kein Überlappen), die eigentliche Tonerzeugung braucht einen echten Browser.
class FakeOscillator {
  type = "sine";
  frequency = { value: 0 };
  started = false;
  stopped = false;
  connect() {
    /* keine echte Verkabelung nötig */
  }
  disconnect() {
    /* keine echte Verkabelung nötig */
  }
  start() {
    this.started = true;
  }
  stop() {
    this.stopped = true;
  }
}

class FakeGain {
  gain = { value: 0 };
  connect() {
    /* keine echte Verkabelung nötig */
  }
  disconnect() {
    /* keine echte Verkabelung nötig */
  }
}

class FakeAudioContext {
  static created = 0;
  state: "suspended" | "running" = "suspended";
  destination = {};
  constructor() {
    FakeAudioContext.created++;
  }
  createOscillator() {
    return new FakeOscillator();
  }
  createGain() {
    return new FakeGain();
  }
  resume() {
    this.state = "running";
    return Promise.resolve();
  }
}

beforeEach(() => {
  vi.useFakeTimers();
  FakeAudioContext.created = 0;
  vi.stubGlobal("AudioContext", FakeAudioContext);
});

afterEach(async () => {
  const { stopRingtone } = await import("./ringtone");
  stopRingtone();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.resetModules();
});

describe("startRingtone/stopRingtone", () => {
  it("startet genau einen AudioContext für die ganze App, auch über mehrere Töne hinweg", async () => {
    const { startRingtone, stopRingtone } = await import("./ringtone");
    startRingtone("incoming");
    stopRingtone();
    startRingtone("outgoing");
    expect(FakeAudioContext.created).toBe(1);
  });

  it("currentRingtone meldet den laufenden Ton, null ohne laufenden Ton", async () => {
    const { startRingtone, stopRingtone, currentRingtone } = await import("./ringtone");
    expect(currentRingtone()).toBeNull();
    startRingtone("incoming");
    expect(currentRingtone()).toBe("incoming");
    stopRingtone();
    expect(currentRingtone()).toBeNull();
  });

  it("derselbe Ton zweimal gestartet läuft nur einmal (idempotent, kein doppelter Oszillator)", async () => {
    const { startRingtone, currentRingtone } = await import("./ringtone");
    startRingtone("incoming");
    startRingtone("incoming");
    expect(currentRingtone()).toBe("incoming");
    expect(FakeAudioContext.created).toBe(1);
  });

  it("ein Wechsel auf einen anderen Ton beendet den vorigen sofort, kein Überlappen", async () => {
    const { startRingtone, currentRingtone } = await import("./ringtone");
    startRingtone("incoming");
    startRingtone("outgoing");
    expect(currentRingtone()).toBe("outgoing");
  });

  it("stopRingtone ohne laufenden Ton ist sicher (kein Fehler)", async () => {
    const { stopRingtone } = await import("./ringtone");
    expect(() => stopRingtone()).not.toThrow();
  });

  it("Pegel pulsiert zwischen an und aus im richtigen Takt (incoming: 1s an, 2s aus)", async () => {
    const { startRingtone } = await import("./ringtone");
    const AC = globalThis.AudioContext as unknown as typeof FakeAudioContext;
    const gains: FakeGain[] = [];
    const origCreateGain = AC.prototype.createGain;
    AC.prototype.createGain = function (this: FakeAudioContext) {
      const g = origCreateGain.call(this) as FakeGain;
      gains.push(g);
      return g;
    };
    startRingtone("incoming");
    vi.advanceTimersByTime(0);
    const gain = gains[0]!;
    expect(gain.gain.value).toBeGreaterThan(0); // sofort an
    vi.advanceTimersByTime(1000);
    expect(gain.gain.value).toBe(0); // nach 1s an -> aus
    vi.advanceTimersByTime(2000);
    expect(gain.gain.value).toBeGreaterThan(0); // nach 2s aus -> wieder an
    AC.prototype.createGain = origCreateGain;
  });
});

describe("Autoplay-Entsperrung", () => {
  it("installAutoplayUnlock entsperrt bei pointerdown und ruft wartende Zuhörer genau einmal auf", async () => {
    const { installAutoplayUnlock, isAudioUnlocked, onAudioUnlocked } = await import("./ringtone");
    expect(isAudioUnlocked()).toBe(false);
    const remove = installAutoplayUnlock();
    let calls = 0;
    const off = onAudioUnlocked(() => calls++);
    expect(calls).toBe(0);
    document.dispatchEvent(new Event("pointerdown"));
    expect(isAudioUnlocked()).toBe(true);
    expect(calls).toBe(1);
    // Ein zweites Ereignis löst nichts erneut aus (einmalig).
    document.dispatchEvent(new Event("pointerdown"));
    expect(calls).toBe(1);
    off();
    remove();
  });

  it("onAudioUnlocked ruft sofort auf, wenn schon entsperrt", async () => {
    const { installAutoplayUnlock, onAudioUnlocked } = await import("./ringtone");
    installAutoplayUnlock();
    document.dispatchEvent(new Event("keydown"));
    let calls = 0;
    onAudioUnlocked(() => calls++);
    expect(calls).toBe(1);
  });
});
