import { describe, expect, it } from "vitest";
import { isOnline, presenceLabel } from "./presence";

describe("Anwesenheit", () => {
  it("kennt nur die gemeldeten Konten als online", () => {
    const set = new Set(["anna"]);
    expect(isOnline(set, "anna")).toBe(true);
    expect(isOnline(set, "bob")).toBe(false);
    expect(isOnline(set, undefined)).toBe(false);
    expect(isOnline(new Set(), "anna")).toBe(false);
  });
  it("beschriftet für Bildschirmleser", () => {
    expect(presenceLabel(true)).toBe("online");
    expect(presenceLabel(false)).toBe("offline");
  });
});
