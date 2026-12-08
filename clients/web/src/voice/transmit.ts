// Sendesteuerung für Sprachkanäle (M3 S1, Vertrag Abschnitt 3): entscheidet, ob der ausgehende
// Mikrofon-Track aktiv ist (`track.enabled`), je nach Modus (Sprachaktivierung/Push-to-Talk) und
// Stummschaltung. Stumm schlägt beide Modi immer.
//
// `computeTrackEnabled` ist eine reine Funktion (testbar ohne DOM). `createPushToTalk` bindet die
// Taste an `window`-Events (keydown/keyup/blur) und ignoriert Tastendrücke, wenn der Fokus in einem
// Eingabefeld liegt.

export type TransmitMode = "voice-activity" | "push-to-talk";

/** Eingaben, aus denen sich ergibt, ob der Mikrofon-Track gerade senden soll. */
export interface TransmitInputs {
  mode: TransmitMode;
  muted: boolean;
  /** Nur für `voice-activity`: Ergebnis der Sprecherkennung (`speaking.ts`). */
  speaking: boolean;
  /** Nur für `push-to-talk`: ob die PTT-Taste gerade gehalten wird. */
  pttActive: boolean;
}

/** Reine Funktion: soll der Track gerade `enabled` sein? Stumm schlägt beide Modi. */
export function computeTrackEnabled(inputs: TransmitInputs): boolean {
  if (inputs.muted) return false;
  if (inputs.mode === "push-to-talk") return inputs.pttActive;
  return inputs.speaking;
}

/** Standard-PTT-Taste, wenn der Nutzer keine eigene gewählt hat. */
export const DEFAULT_PTT_KEY = "Space";

/**
 * Prüft, ob `target` ein Eingabefeld ist, in dem Tasten normal eingegeben werden sollen.
 *
 * Nutzt zusätzlich zu `isContentEditable` das Attribut `contenteditable` direkt, weil jsdom (Tests)
 * `isContentEditable` nicht berechnet (bekannte Lücke) — echte Browser liefern beides konsistent.
 */
export function isTypingTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return true;
  if (target.isContentEditable) return true;
  const attr = target.getAttribute("contenteditable");
  return attr === "" || attr === "true";
}

export interface PushToTalkOptions {
  /** `event.code` der PTT-Taste, z. B. `"Space"` (Standard) oder `"KeyF"`. */
  key?: string;
  /** Wird mit `true`/`false` aufgerufen, wenn sich der gehaltene Zustand ändert. */
  onChange: (active: boolean) => void;
  /** Für Tests: alternatives Zielobjekt statt `window`. */
  target?: EventTarget;
}

export interface PushToTalkHandle {
  /** Entfernt alle Listener. */
  stop: () => void;
}

/**
 * Hört auf `keydown`/`keyup` am `window` (bzw. `target`, für Tests) und meldet, ob die PTT-Taste
 * gerade gehalten wird. Ignoriert Tastendrücke, wenn der Fokus in einem Eingabefeld liegt
 * (`isTypingTarget`). Beim Verlassen des Fensters (`blur`) wird die Taste als losgelassen gewertet,
 * damit ein Nutzer nicht "stecken bleibt", wenn er den Tab wechselt, während er die Taste hält.
 */
export function createPushToTalk(opts: PushToTalkOptions): PushToTalkHandle {
  const key = opts.key ?? DEFAULT_PTT_KEY;
  const target = opts.target ?? window;
  let active = false;

  const setActive = (next: boolean) => {
    if (active === next) return;
    active = next;
    opts.onChange(next);
  };

  const onKeyDown = (ev: Event) => {
    const e = ev as KeyboardEvent;
    if (e.code !== key) return;
    if (isTypingTarget(e.target)) return;
    e.preventDefault?.();
    setActive(true);
  };
  const onKeyUp = (ev: Event) => {
    const e = ev as KeyboardEvent;
    if (e.code !== key) return;
    setActive(false);
  };
  const onBlur = () => setActive(false);

  target.addEventListener("keydown", onKeyDown);
  target.addEventListener("keyup", onKeyUp);
  target.addEventListener("blur", onBlur);

  return {
    stop: () => {
      target.removeEventListener("keydown", onKeyDown);
      target.removeEventListener("keyup", onKeyUp);
      target.removeEventListener("blur", onBlur);
    },
  };
}
