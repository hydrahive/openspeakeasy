import { describe, expect, it } from "vitest";
import { canonicalize } from "./jcs";

describe("canonicalize (RFC 8785 JCS)", () => {
  it("liefert deterministische Bytes, exakt das feste Beispiel aus dem Vertrag (Signaturformat der Geräteliste)", () => {
    // Genau das Beispiel aus docs/entwicklung/m2-s1-vertrag.md, Abschnitt "Signaturformat der Geräteliste".
    const input = {
      account_key: "…",
      devices: [{ added_at: "2026-12-07T19:00:00Z", device_id: "…", device_key: "…", display_name: "…" }],
      type: "openspeakeasy.device_list.v1",
      user_id: "@anna:example.org",
      version: 8,
    };
    const expected =
      '{"account_key":"…","devices":[{"added_at":"2026-12-07T19:00:00Z","device_id":"…","device_key":"…","display_name":"…"}],"type":"openspeakeasy.device_list.v1","user_id":"@anna:example.org","version":8}';
    const bytes = canonicalize(input);
    expect(new TextDecoder().decode(bytes)).toBe(expected);
  });

  it("sortiert Schlüssel alphabetisch, unabhängig von der Eingabereihenfolge", () => {
    const a = canonicalize({ b: 1, a: 2, c: 3 });
    const b = canonicalize({ c: 3, a: 2, b: 1 });
    expect(new TextDecoder().decode(a)).toBe('{"a":2,"b":1,"c":3}');
    expect(a).toEqual(b);
  });

  it("ist deterministisch über mehrere Aufrufe mit derselben Eingabe", () => {
    const input = { z: [1, 2, { nested: true }], a: "x" };
    const x = canonicalize(input);
    const y = canonicalize(input);
    expect(x).toEqual(y);
  });

  it("lässt keine Leerzeichen in der Ausgabe", () => {
    const bytes = canonicalize({ a: 1, b: [1, 2, 3] });
    expect(new TextDecoder().decode(bytes)).not.toMatch(/\s/);
  });

  it("schreibt Ganzzahlen ohne Nachkommastellen", () => {
    const bytes = canonicalize({ version: 8 });
    expect(new TextDecoder().decode(bytes)).toBe('{"version":8}');
  });

  it("wirft bei Zahlen mit Nachkommastellen (im Vertrag kommen nur Ganzzahlen vor)", () => {
    expect(() => canonicalize({ version: 1.5 })).toThrow();
  });
});
