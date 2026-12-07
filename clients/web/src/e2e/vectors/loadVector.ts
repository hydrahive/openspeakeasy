// Lädt eine offizielle MLS-WG-Testvektordatei aus clients/web/.mls-vectors/ (von
// tools/mls-vectors/fetch.sh dort abgelegt, gegen SHA-256 geprüft). Die Datei gehört NICHT ins Repo
// (siehe .gitignore und THIRD_PARTY.md: das Quell-Repository hat keine erkennbare Lizenz) – wer
// lokal testet, ruft das Skript einmal selbst auf; die CI tut das vor jedem Lauf (siehe
// .github/workflows/check.yml).
//
// Fehlt die Datei lokal, wird die ganze Testdatei übersprungen (mit Hinweis, describe.skipIf).
// In der CI (process.env.CI gesetzt, GitHub Actions setzt das immer auf "true") ist ein Fehlen immer
// ein echter Fehler: Die Vektoren dürfen dort nie stillschweigend übersprungen werden.
import { describe, it } from "vitest";
import { existsSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const vectorsDir = join(dirname(fileURLToPath(import.meta.url)), "..", "..", "..", ".mls-vectors");

function vectorFilePath(name: string): string {
  return join(vectorsDir, name);
}

function loadVectorFile<T>(name: string): T {
  return JSON.parse(readFileSync(vectorFilePath(name), "utf8")) as T;
}

const inCI = process.env.CI === "true" || process.env.CI === "1";

/**
 * Lädt eine Vektordatei und ruft `run(vektoren)` innerhalb von `describe(titel, …)` auf.
 * Fehlt die Datei lokal, wird die Suite mit Hinweis übersprungen (describe.skip). In der CI führt
 * ein Fehlen stattdessen zu einem fehlschlagenden Test, statt den Lauf still grün zu lassen.
 */
export function describeWithVectorFile<T>(titel: string, datei: string, run: (vektoren: T) => void): void {
  if (existsSync(vectorFilePath(datei))) {
    describe(titel, () => run(loadVectorFile<T>(datei)));
    return;
  }
  if (inCI) {
    describe(titel, () => {
      it(`Testvektor-Datei ${datei} fehlt in der CI`, () => {
        throw new Error(
          `${datei} wurde nicht gefunden (clients/web/.mls-vectors/${datei}). ` +
            `In der CI lädt .github/workflows/check.yml die Datei vor den Tests mit tools/mls-vectors/fetch.sh; ` +
            `ein Fehlen hier ist ein echter Fehler (Netz, Cache oder Workflow-Schritt), kein Grund zum Überspringen.`,
        );
      });
    });
    return;
  }
  describe.skip(`${titel} (übersprungen: ${datei} fehlt lokal, zuerst tools/mls-vectors/fetch.sh ausführen)`, () => {});
}
