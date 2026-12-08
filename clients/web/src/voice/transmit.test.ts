import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { computeTrackEnabled, createPushToTalk, isTypingTarget } from "./transmit";

describe("computeTrackEnabled", () => {
  it("Sprachaktivierung: enabled folgt 'speaking'", () => {
    expect(
      computeTrackEnabled({ mode: "voice-activity", muted: false, speaking: true, pttActive: false }),
    ).toBe(true);
    expect(
      computeTrackEnabled({ mode: "voice-activity", muted: false, speaking: false, pttActive: false }),
    ).toBe(false);
  });

  it("Push-to-Talk: enabled folgt 'pttActive', unabhängig von 'speaking'", () => {
    expect(
      computeTrackEnabled({ mode: "push-to-talk", muted: false, speaking: true, pttActive: false }),
    ).toBe(false);
    expect(
      computeTrackEnabled({ mode: "push-to-talk", muted: false, speaking: false, pttActive: true }),
    ).toBe(true);
  });

  it("Stumm schlägt beide Modi", () => {
    expect(
      computeTrackEnabled({ mode: "voice-activity", muted: true, speaking: true, pttActive: false }),
    ).toBe(false);
    expect(
      computeTrackEnabled({ mode: "push-to-talk", muted: true, speaking: false, pttActive: true }),
    ).toBe(false);
  });
});

describe("isTypingTarget", () => {
  it("erkennt Eingabefeld, Textarea, contenteditable", () => {
    expect(isTypingTarget(document.createElement("input"))).toBe(true);
    expect(isTypingTarget(document.createElement("textarea"))).toBe(true);
    // jsdom reflektiert `contentEditable`/`isContentEditable` nicht (bekannte Lücke), daher über
    // das Attribut direkt setzen — echte Browser liefern dasselbe Ergebnis über `isContentEditable`.
    const div = document.createElement("div");
    div.setAttribute("contenteditable", "true");
    expect(isTypingTarget(div)).toBe(true);
  });

  it("ignoriert normale Elemente und null", () => {
    expect(isTypingTarget(document.createElement("div"))).toBe(false);
    expect(isTypingTarget(null)).toBe(false);
  });
});

describe("createPushToTalk", () => {
  let target: EventTarget;

  beforeEach(() => {
    target = new EventTarget();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  function key(type: string, code: string, extra?: Partial<KeyboardEventInit>) {
    return new KeyboardEvent(type, { code, ...extra });
  }

  it("meldet gedrückt bei keydown und losgelassen bei keyup (Standardtaste Space)", () => {
    const onChange = vi.fn();
    createPushToTalk({ onChange, target });
    target.dispatchEvent(key("keydown", "Space"));
    expect(onChange).toHaveBeenCalledWith(true);
    onChange.mockClear();
    target.dispatchEvent(key("keyup", "Space"));
    expect(onChange).toHaveBeenCalledWith(false);
  });

  it("reagiert nur auf die konfigurierte Taste", () => {
    const onChange = vi.fn();
    createPushToTalk({ onChange, target, key: "KeyF" });
    target.dispatchEvent(key("keydown", "Space"));
    expect(onChange).not.toHaveBeenCalled();
    target.dispatchEvent(key("keydown", "KeyF"));
    expect(onChange).toHaveBeenCalledWith(true);
  });

  it("ignoriert Tastendruck, wenn der Fokus in einem Eingabefeld liegt", () => {
    // Für ein echtes "Fokus in Eingabefeld" braucht es Event-Bubbling bis zum Ziel (hier document),
    // damit event.target wirklich das Input-Element ist (bei einem reinen EventTarget als "target"
    // wäre event.target immer dieses selbst).
    const onChange = vi.fn();
    createPushToTalk({ onChange, target: document });
    const input = document.createElement("input");
    document.body.appendChild(input);
    input.dispatchEvent(key("keydown", "Space", { bubbles: true }));
    expect(onChange).not.toHaveBeenCalled();
    document.body.removeChild(input);
  });

  it("lässt beim Fensterverlassen (blur) die Taste los", () => {
    const onChange = vi.fn();
    createPushToTalk({ onChange, target });
    target.dispatchEvent(key("keydown", "Space"));
    expect(onChange).toHaveBeenCalledWith(true);
    onChange.mockClear();
    target.dispatchEvent(new Event("blur"));
    expect(onChange).toHaveBeenCalledWith(false);
  });

  it("ruft onChange nicht doppelt bei wiederholtem keydown (Taste gehalten)", () => {
    const onChange = vi.fn();
    createPushToTalk({ onChange, target });
    target.dispatchEvent(key("keydown", "Space"));
    target.dispatchEvent(key("keydown", "Space"));
    expect(onChange).toHaveBeenCalledTimes(1);
  });

  it("stop() entfernt die Listener", () => {
    const onChange = vi.fn();
    const handle = createPushToTalk({ onChange, target });
    handle.stop();
    target.dispatchEvent(key("keydown", "Space"));
    expect(onChange).not.toHaveBeenCalled();
  });
});
