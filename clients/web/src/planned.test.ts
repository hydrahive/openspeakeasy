import { afterEach, describe, expect, it } from "vitest";
import { loadShowPlanned, plannedHint, PLANNED_CHANNELS, PLANNED_SERVER_MILESTONE, saveShowPlanned } from "./planned";

afterEach(() => window.localStorage.clear());

describe("planned", () => {
  it("ist standardmäßig an, wenn noch nichts gespeichert wurde", () => {
    expect(loadShowPlanned()).toBe(true);
  });

  it("merkt sich die Wahl in localStorage", () => {
    saveShowPlanned(false);
    expect(loadShowPlanned()).toBe(false);
    saveShowPlanned(true);
    expect(loadShowPlanned()).toBe(true);
  });

  it("enthält genau die vorgegebenen Einträge, keine Föderation", () => {
    const names = PLANNED_CHANNELS.map((c) => c.name);
    expect(names).toEqual(["hilfe (Forum)", "Hilfe", "Lounge", "Bildschirm teilen", "Gemeinsamer Editor", "Fernhilfe", "Moderation & Bots"]);
    expect(names).not.toContain("gemeinsam-mit-beta");
    expect(PLANNED_CHANNELS.every((c) => c.milestone >= 1)).toBe(true);
  });

  it("formuliert den Hinweis wie vorgegeben, ohne Navigation zu versprechen", () => {
    expect(plannedHint(3, "Sprachkanäle")).toBe("Kommt mit Meilenstein M3 (Sprachkanäle). Noch nicht gebaut.");
  });

  it("die zweite Server-Kachel ist für M7 vorgesehen", () => {
    expect(PLANNED_SERVER_MILESTONE).toBe(7);
  });
});
