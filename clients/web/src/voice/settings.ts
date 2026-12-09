// Einstellungen für Sprachkanäle (M3 S1, Vertrag Abschnitt 3/4): Modus, PTT-Taste, Schwelle,
// gewähltes Mikrofon. Liegen in `localStorage` unter einem festen Schlüssel, mit Standardwerten
// und Validierung (kaputte/fremde Werte fallen auf den Standard zurück statt die App zu zerlegen).

import { DEFAULT_PTT_KEY, type TransmitMode } from "./transmit";

export interface VoiceSettings {
  mode: TransmitMode;
  /** `event.code` der PTT-Taste. */
  pttKey: string;
  /** Schwelle für die Sprecherkennung, 0..1. */
  threshold: number;
  /** `deviceId` des gewählten Mikrofons, oder `null` für "Standard". */
  micId: string | null;
}

export const VOICE_SETTINGS_KEY = "openspeakeasy.voice.settings.v1";

export const DEFAULT_VOICE_SETTINGS: VoiceSettings = {
  mode: "voice-activity",
  pttKey: DEFAULT_PTT_KEY,
  // RMS 0.02 ≈ −34 dBFS: normale Sprache am Headset/Laptop-Mikrofon liegt meist darüber, Raumrauschen
  // darunter. 0.1 (−20 dBFS) war zu hoch — leiseres Sprechen kam gar nicht durch.
  threshold: 0.02,
  micId: null,
};

function isTransmitMode(v: unknown): v is TransmitMode {
  return v === "voice-activity" || v === "push-to-talk";
}

/** Validiert einen rohen Wert (z. B. aus `JSON.parse`) und ergänzt fehlende/kaputte Felder mit den Standardwerten. */
export function validateVoiceSettings(raw: unknown): VoiceSettings {
  if (typeof raw !== "object" || raw === null) return { ...DEFAULT_VOICE_SETTINGS };
  const r = raw as Record<string, unknown>;
  const mode = isTransmitMode(r.mode) ? r.mode : DEFAULT_VOICE_SETTINGS.mode;
  const pttKey =
    typeof r.pttKey === "string" && r.pttKey.length > 0 ? r.pttKey : DEFAULT_VOICE_SETTINGS.pttKey;
  const threshold =
    typeof r.threshold === "number" && Number.isFinite(r.threshold) && r.threshold >= 0 && r.threshold <= 1
      ? r.threshold
      : DEFAULT_VOICE_SETTINGS.threshold;
  const micId = typeof r.micId === "string" && r.micId.length > 0 ? r.micId : null;
  return { mode, pttKey, threshold, micId };
}

/** Liest die Einstellungen aus `localStorage`. Fehlt der Eintrag oder ist er kaputt: Standardwerte. */
export function loadVoiceSettings(storage: Storage = localStorage): VoiceSettings {
  const raw = storage.getItem(VOICE_SETTINGS_KEY);
  if (raw === null) return { ...DEFAULT_VOICE_SETTINGS };
  try {
    return validateVoiceSettings(JSON.parse(raw));
  } catch {
    return { ...DEFAULT_VOICE_SETTINGS };
  }
}

/** Schreibt die Einstellungen (validiert) nach `localStorage`. */
export function saveVoiceSettings(settings: VoiceSettings, storage: Storage = localStorage): void {
  storage.setItem(VOICE_SETTINGS_KEY, JSON.stringify(validateVoiceSettings(settings)));
}
