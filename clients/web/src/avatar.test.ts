import { describe, expect, it } from "vitest";
import { colorFor, initials } from "./avatar";

describe("initials", () => {
  it("nimmt die ersten zwei Zeichen groß geschrieben", () => {
    expect(initials("anna")).toBe("AN");
    expect(initials("Till")).toBe("TI");
  });
  it("liefert ein Fragezeichen für leeren Namen", () => {
    expect(initials("   ")).toBe("?");
  });
});

describe("colorFor", () => {
  it("liefert für denselben Namen immer dieselbe Farbe", () => {
    expect(colorFor("anna")).toBe(colorFor("anna"));
  });
  it("liefert eine gültige Hex-Farbe", () => {
    expect(colorFor("boris")).toMatch(/^#[0-9a-f]{6}$/);
  });
});
