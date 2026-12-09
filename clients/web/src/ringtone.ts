// Klingelton (beim Angerufenen) und Freizeichen (beim Anrufer), erzeugt per WebAudio
// (OscillatorNode) — keine Audiodatei (Auftrag d8c498f1). Genau EIN AudioContext für die ganze
// App: er wird beim ersten Start eines Tons angelegt (lazy) und danach wiederverwendet.
//
// Takte (Auftrag):
//  - Klingeln (incoming, beim Angerufenen): Zweiklang, 1 s an, 2 s aus, wiederholt.
//  - Freizeichen (outgoing, beim Anrufer): 425 Hz, 1 s an, 4 s aus, wiederholt.
//
// Autoplay-Sperre: Browser erlauben Ton erst nach einer echten Nutzerinteraktion. installAutoplayUnlock()
// hängt dafür einmalige Hörer auf pointerdown/keydown ein, die den AudioContext entsperren (`resume()`).
// Bis dahin läuft der Ton stumm (die Knoten laufen, aber ohne hörbare Ausgabe) — die Oberfläche kann mit
// isAudioUnlocked()/onAudioUnlocked() zusätzlich etwas rein Sichtbares anbieten (z. B. einen blinkenden
// Tab-Titel), siehe components/Calls.tsx.

export type RingtoneKind = "incoming" | "outgoing";

interface Pattern {
  /** Ein Ton (Freizeichen) oder zwei gleichzeitig (Zweiklang beim Klingeln). */
  freqs: number[];
  onMs: number;
  offMs: number;
}

const PATTERNS: Record<RingtoneKind, Pattern> = {
  incoming: { freqs: [440, 480], onMs: 1000, offMs: 2000 },
  outgoing: { freqs: [425], onMs: 1000, offMs: 4000 },
};

const GAIN_LEVEL = 0.2;

let ctx: AudioContext | null = null;

function context(): AudioContext {
  if (!ctx) ctx = new AudioContext();
  return ctx;
}

interface Playing {
  kind: RingtoneKind;
  oscillators: OscillatorNode[];
  gain: GainNode;
  timer: ReturnType<typeof setTimeout>;
}

let playing: Playing | null = null;

/**
 * Startet den Ton für `kind`. Läuft schon derselbe Ton, passiert nichts (idempotent). Läuft ein anderer
 * Ton (z. B. Freizeichen während schon geklingelt wird), wird er sofort beendet, kein Überlappen.
 */
export function startRingtone(kind: RingtoneKind): void {
  if (playing?.kind === kind) return;
  stopRingtone();

  const c = context();
  if (c.state === "suspended") void c.resume(); // schadet nicht, falls schon entsperrt oder noch gesperrt
  const pattern = PATTERNS[kind];

  const gain = c.createGain();
  gain.gain.value = 0;
  gain.connect(c.destination);
  const oscillators = pattern.freqs.map((f) => {
    const osc = c.createOscillator();
    osc.type = "sine";
    osc.frequency.value = f;
    osc.connect(gain);
    osc.start();
    return osc;
  });

  let on = false;
  const tick = () => {
    on = !on;
    gain.gain.value = on ? GAIN_LEVEL : 0;
    if (playing) playing.timer = setTimeout(tick, on ? pattern.onMs : pattern.offMs);
  };
  playing = { kind, oscillators, gain, timer: setTimeout(tick, 0) };
}

/** Beendet den laufenden Ton sofort, egal welcher. Mehrfacher und voraussetzungsloser Aufruf ist sicher. */
export function stopRingtone(): void {
  if (!playing) return;
  clearTimeout(playing.timer);
  playing.gain.gain.value = 0;
  for (const osc of playing.oscillators) {
    try {
      osc.stop();
    } catch {
      /* schon gestoppt */
    }
    osc.disconnect();
  }
  playing.gain.disconnect();
  playing = null;
}

/**
 * Kurzer Hinweiston für neue Nachrichten: zwei Töne (wichtig: höher und lauter), gut 0,3 s, über denselben
 * AudioContext wie der Klingelton. Läuft gerade ein Klingelton, bleibt es still (Anruf hat Vorrang). Vor der
 * ersten Nutzerinteraktion sperrt der Browser Ton; dann passiert einfach nichts.
 */
export function playNotifySound(important: boolean): void {
  if (playing || !interacted) return;
  const c = context();
  if (c.state === "suspended") void c.resume();
  const gain = c.createGain();
  gain.connect(c.destination);
  const t0 = c.currentTime;
  const freqs = important ? [880, 1175] : [660, 880];
  const level = important ? GAIN_LEVEL : GAIN_LEVEL * 0.6;
  freqs.forEach((f, i) => {
    const osc = c.createOscillator();
    osc.frequency.value = f;
    osc.connect(gain);
    const start = t0 + i * 0.16;
    gain.gain.setValueAtTime(level, start);
    gain.gain.setValueAtTime(0, start + 0.13);
    osc.start(start);
    osc.stop(start + 0.14);
  });
  setTimeout(() => gain.disconnect(), 600);
}

/** Welcher Ton läuft gerade (für Tests und Diagnose), oder `null`. */
export function currentRingtone(): RingtoneKind | null {
  return playing?.kind ?? null;
}

let interacted = false;
const unlockListeners = new Set<() => void>();

function handleFirstInteraction(): void {
  if (interacted) return;
  interacted = true;
  if (ctx?.state === "suspended") void ctx.resume();
  for (const cb of unlockListeners) cb();
  unlockListeners.clear();
}

/**
 * Hängt einmalige Hörer auf die erste Nutzerinteraktion (pointerdown/keydown) ein, die den AudioContext
 * entsperren. Mehrfacher Aufruf hängt nicht mehrfach ein (eigene `installed`-Sperre). Gibt eine Funktion
 * zurück, die die Hörer wieder entfernt (für das Aufräumen in Tests; die App selbst ruft sie nie auf).
 */
let installed = false;
export function installAutoplayUnlock(): () => void {
  if (installed) return () => undefined;
  installed = true;
  document.addEventListener("pointerdown", handleFirstInteraction, { once: true });
  document.addEventListener("keydown", handleFirstInteraction, { once: true });
  return () => {
    installed = false;
    document.removeEventListener("pointerdown", handleFirstInteraction);
    document.removeEventListener("keydown", handleFirstInteraction);
  };
}

/** Hat der Nutzer schon interagiert (AudioContext-Entsperrung angestoßen)? */
export function isAudioUnlocked(): boolean {
  return interacted;
}

/** Ruft `cb` genau einmal auf, sobald entsperrt ist (sofort, falls das schon passiert ist). Gibt eine
 * Funktion zurück, die die Anmeldung wieder entfernt (z. B. wenn der Anruf vorher schon endet). */
export function onAudioUnlocked(cb: () => void): () => void {
  if (interacted) {
    cb();
    return () => undefined;
  }
  unlockListeners.add(cb);
  return () => unlockListeners.delete(cb);
}
