// Sprecherkennung für Sprachkanäle (M3 S1, Vertrag Abschnitt 3): WebAudio-Pegel → "spricht"/"spricht
// nicht" mit Verzögerung, damit kurze Ausreißer nicht flackern.
//
// `nextSpeakingState` ist eine reine Funktion (Zeit und Pegel als Parameter, keine echte Uhr) und
// damit ohne DOM/WebAudio testbar. `createSpeakingDetector` verbindet sie mit einem echten
// `MediaStream` über einen `AnalyserNode` und ruft `onChange` bei jedem Wechsel.

/** Ob der Pegel gerade als "spricht" gilt, plus seit wann der aktuelle (Noch-nicht-)Wechsel läuft. */
export interface SpeakingState {
  speaking: boolean;
  /**
   * Zeitpunkt (ms, gleiche Uhr wie `nowMs`), seit dem der Pegel ununterbrochen auf der "anderen"
   * Seite der Schwelle liegt (über ihr, wenn `speaking` false ist; unter ihr, wenn `speaking` true
   * ist). `null`, solange der Pegel auf der aktuellen Seite bleibt (kein laufender Wechsel).
   */
  since: number | null;
}

/** Anfangszustand: "spricht nicht", kein laufender Wechsel. */
export const initialSpeakingState: SpeakingState = { speaking: false, since: null };

/** "Spricht" erst nach 150 ms durchgehend über der Schwelle. */
export const SPEAKING_ON_MS = 150;
/** "Spricht nicht" erst nach 400 ms durchgehend unter der Schwelle. */
export const SPEAKING_OFF_MS = 400;

/**
 * Berechnet den nächsten Zustand aus dem aktuellen Pegel. Reine Funktion: `nowMs` ist die vom
 * Aufrufer übergebene Zeit (im Test beliebig wählbar, in echt `performance.now()`), `level` ist der
 * aktuelle RMS-Pegel (0..1), `threshold` die Schwelle (0..1).
 */
export function nextSpeakingState(
  state: SpeakingState,
  level: number,
  nowMs: number,
  threshold: number,
): SpeakingState {
  const over = level >= threshold;
  if (state.speaking) {
    if (over) return { speaking: true, since: null };
    const since = state.since ?? nowMs;
    if (nowMs - since >= SPEAKING_OFF_MS) return { speaking: false, since: null };
    return { speaking: true, since };
  }
  if (over) {
    const since = state.since ?? nowMs;
    if (nowMs - since >= SPEAKING_ON_MS) return { speaking: true, since: null };
    return { speaking: false, since };
  }
  return { speaking: false, since: null };
}

/** RMS (Effektivwert) der Zeitdomäne-Samples eines AnalyserNode, normiert auf 0..1. */
export function rmsLevel(timeDomain: Uint8Array): number {
  if (timeDomain.length === 0) return 0;
  let sumSquares = 0;
  for (let i = 0; i < timeDomain.length; i++) {
    const v = ((timeDomain[i] ?? 128) - 128) / 128; // Uint8Array-Samples sind um 128 zentriert.
    sumSquares += v * v;
  }
  return Math.sqrt(sumSquares / timeDomain.length);
}

export interface SpeakingDetectorOptions {
  /** Schwelle 0..1, ab der der Pegel als "spricht" gilt. */
  threshold: number;
  /** Wird bei jedem Wechsel von "spricht"/"spricht nicht" aufgerufen. */
  onChange: (speaking: boolean) => void;
  /** Für Tests: Zeitquelle statt `performance.now()`. */
  now?: () => number;
  /** Für Tests: AudioContext-Fabrik statt `new AudioContext()`. */
  createAudioContext?: () => AudioContext;
  /** Abtastintervall in ms (Standard ~50ms ≈ 20×/s). */
  pollMs?: number;
}

export interface SpeakingDetector {
  /** Letzter gemessener Pegel (0..1). */
  level: number;
  /** Aktueller Sprech-Zustand. */
  speaking: boolean;
  /** Schwelle live ändern (z. B. wenn der Nutzer den Regler bewegt). */
  setThreshold: (threshold: number) => void;
  /** Stoppt Abtastung und trennt vom AudioContext (AudioContext selbst wird geschlossen). */
  stop: () => void;
}

/**
 * Hängt einen AnalyserNode an den (ersten Audio-Track des) `MediaStream` und ruft periodisch
 * `nextSpeakingState` auf. Reagiert nicht auf DOM-Events — rein ziehend (Polling), damit es ohne
 * echten Browser-Rhythmus testbar bleibt (via `createAudioContext`/`now`-Injektion).
 */
export function createSpeakingDetector(
  stream: MediaStream,
  opts: SpeakingDetectorOptions,
): SpeakingDetector {
  const now = opts.now ?? (() => performance.now());
  const ctx = (opts.createAudioContext ?? (() => new AudioContext()))();
  const source = ctx.createMediaStreamSource(stream);
  const analyser = ctx.createAnalyser();
  analyser.fftSize = 1024;
  source.connect(analyser);
  const buf = new Uint8Array(analyser.fftSize);

  let threshold = opts.threshold;
  let state: SpeakingState = initialSpeakingState;
  const result: SpeakingDetector = {
    level: 0,
    speaking: false,
    setThreshold: (t) => {
      threshold = t;
    },
    stop: () => {
      clearInterval(timer);
      source.disconnect();
      void ctx.close();
    },
  };

  const tick = () => {
    analyser.getByteTimeDomainData(buf);
    result.level = rmsLevel(buf);
    const next = nextSpeakingState(state, result.level, now(), threshold);
    state = next;
    if (next.speaking !== result.speaking) {
      result.speaking = next.speaking;
      opts.onChange(next.speaking);
    }
  };
  const timer = setInterval(tick, opts.pollMs ?? 50);
  return result;
}
