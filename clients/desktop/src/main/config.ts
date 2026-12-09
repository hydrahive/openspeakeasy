// Lesen/Schreiben von app.getPath("userData")/config.json (Festlegung Punkt 1 und 3): Server-
// Ursprung und zuletzt genutzte Fenstergröße. Die Datei-I/O ist hier bewusst von den reinen
// Entscheidungsfunktionen (serverAddress.ts, originGuard.ts, permissions.ts) getrennt, damit jene
// ohne Dateisystem testbar bleiben; dieses Modul selbst ist dünn (keine eigene Logik, nur Lesen/
// Validieren/Schreiben) und wird nicht gesondert mit node:test geprüft, sondern beim Start der App.

import { readFileSync, writeFileSync } from "node:fs";

export interface DesktopConfig {
  /** Gespeicherter Server-Ursprung (z. B. "https://chat.example.org"), oder null vor dem ersten Setup. */
  serverOrigin: string | null;
  /** Zuletzt genutzte Fenstergröße. */
  windowSize: { width: number; height: number };
}

export const DEFAULT_CONFIG: DesktopConfig = {
  serverOrigin: null,
  windowSize: { width: 1200, height: 800 },
};

/** Validiert einen rohen Wert (z. B. aus JSON.parse) und ergänzt fehlende/kaputte Felder mit Standardwerten. */
export function validateConfig(raw: unknown): DesktopConfig {
  if (typeof raw !== "object" || raw === null) return { ...DEFAULT_CONFIG };
  const r = raw as Record<string, unknown>;
  const serverOrigin = typeof r.serverOrigin === "string" && r.serverOrigin !== "" ? r.serverOrigin : null;
  const rawSize = typeof r.windowSize === "object" && r.windowSize !== null ? (r.windowSize as Record<string, unknown>) : {};
  const width = typeof rawSize.width === "number" && rawSize.width >= 400 ? Math.round(rawSize.width) : DEFAULT_CONFIG.windowSize.width;
  const height = typeof rawSize.height === "number" && rawSize.height >= 300 ? Math.round(rawSize.height) : DEFAULT_CONFIG.windowSize.height;
  return { serverOrigin, windowSize: { width, height } };
}

/** Liest die Konfigurationsdatei. Fehlt sie oder ist sie kaputt: Standardwerte (kein Absturz). */
export function loadConfig(path: string): DesktopConfig {
  try {
    const raw = readFileSync(path, "utf-8");
    return validateConfig(JSON.parse(raw));
  } catch {
    return { ...DEFAULT_CONFIG };
  }
}

/** Schreibt die Konfigurationsdatei (validiert). */
export function saveConfig(path: string, config: DesktopConfig): void {
  writeFileSync(path, JSON.stringify(validateConfig(config), null, 2), "utf-8");
}
