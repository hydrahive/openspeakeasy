import { beforeEach, describe, expect, it } from "vitest";
import {
  DEFAULT_VOICE_SETTINGS,
  VOICE_SETTINGS_KEY,
  loadVoiceSettings,
  saveVoiceSettings,
  validateVoiceSettings,
} from "./settings";

describe("validateVoiceSettings", () => {
  it("übernimmt gültige Werte unverändert", () => {
    const v = { mode: "push-to-talk", pttKey: "KeyF", threshold: 0.3, micId: "abc" };
    expect(validateVoiceSettings(v)).toEqual(v);
  });

  it("fällt bei fehlendem/kaputtem Objekt komplett auf den Standard zurück", () => {
    expect(validateVoiceSettings(null)).toEqual(DEFAULT_VOICE_SETTINGS);
    expect(validateVoiceSettings(undefined)).toEqual(DEFAULT_VOICE_SETTINGS);
    expect(validateVoiceSettings("kaputt")).toEqual(DEFAULT_VOICE_SETTINGS);
    expect(validateVoiceSettings(42)).toEqual(DEFAULT_VOICE_SETTINGS);
  });

  it("ersetzt einzelne kaputte Felder durch Standardwerte, behält gültige Felder", () => {
    const v = validateVoiceSettings({ mode: "schraeg", pttKey: 5, threshold: 2, micId: {} });
    expect(v).toEqual(DEFAULT_VOICE_SETTINGS);
  });

  it("akzeptiert threshold-Grenzen 0 und 1, lehnt außerhalb liegende Werte ab", () => {
    expect(validateVoiceSettings({ threshold: 0 }).threshold).toBe(0);
    expect(validateVoiceSettings({ threshold: 1 }).threshold).toBe(1);
    expect(validateVoiceSettings({ threshold: 1.5 }).threshold).toBe(DEFAULT_VOICE_SETTINGS.threshold);
    expect(validateVoiceSettings({ threshold: -0.1 }).threshold).toBe(DEFAULT_VOICE_SETTINGS.threshold);
    expect(validateVoiceSettings({ threshold: NaN }).threshold).toBe(DEFAULT_VOICE_SETTINGS.threshold);
  });

  it("micId: leerer String oder Nicht-String wird zu null", () => {
    expect(validateVoiceSettings({ micId: "" }).micId).toBe(null);
    expect(validateVoiceSettings({ micId: 5 }).micId).toBe(null);
    expect(validateVoiceSettings({ micId: "dev-1" }).micId).toBe("dev-1");
  });
});

describe("loadVoiceSettings/saveVoiceSettings", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it("liefert Standardwerte, wenn nichts gespeichert ist", () => {
    expect(loadVoiceSettings()).toEqual(DEFAULT_VOICE_SETTINGS);
  });

  it("speichert und lädt Einstellungen unter dem festen Schlüssel", () => {
    const settings = { mode: "push-to-talk" as const, pttKey: "KeyF", threshold: 0.4, micId: "mic-2" };
    saveVoiceSettings(settings);
    expect(localStorage.getItem(VOICE_SETTINGS_KEY)).not.toBeNull();
    expect(loadVoiceSettings()).toEqual(settings);
  });

  it("fällt bei kaputtem JSON im Speicher auf den Standard zurück", () => {
    localStorage.setItem(VOICE_SETTINGS_KEY, "{kaputt");
    expect(loadVoiceSettings()).toEqual(DEFAULT_VOICE_SETTINGS);
  });

  it("fällt bei einem gültigen, aber falsch geformten JSON-Wert auf den Standard zurück", () => {
    localStorage.setItem(VOICE_SETTINGS_KEY, JSON.stringify("nur ein string"));
    expect(loadVoiceSettings()).toEqual(DEFAULT_VOICE_SETTINGS);
  });

  it("validiert auch beim Speichern (kaputte Werte werden nicht roh persistiert)", () => {
    saveVoiceSettings({ mode: "egal" as never, pttKey: "", threshold: 99, micId: "" });
    expect(loadVoiceSettings()).toEqual(DEFAULT_VOICE_SETTINGS);
  });
});
