// Fester Prüfwert für die Signatur beim Umbinden eines Geräts (Vertrag M2 S1, Abschnitt 1b). Dieselben Werte
// prüft der Server-Test internal/e2e/bind_vector_test.go — beide Seiten müssen Byte für Byte gleich rechnen.
import { describe, expect, it } from "vitest";
import { bindSignedBytes } from "./index";
import { suite } from "./device";
import { fromBase64Url, toBase64Url } from "./base64url";

const hex = (b: Uint8Array) => Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");

describe("Umbinden: signierte Bytes und Ed25519-Signatur (Prüfwert)", () => {
  const dev = Uint8Array.from({ length: 16 }, (_, i) => 0xd0 + i);
  const challenge = new Uint8Array(32).fill(0xc0);

  it("setzt Kontext ‖ device_id ‖ challenge zusammen", () => {
    expect(hex(bindSignedBytes(dev, challenge))).toBe(
      "6f70656e737065616b656173792d6465766963652d62696e642d763100d0d1d2d3d4d5d6d7d8d9dadbdcdddedf" + "c0".repeat(32),
    );
  });

  it("die Signatur des Prüfwerts lässt sich mit dem device_key verifizieren", async () => {
    const s = await suite();
    const pub = fromBase64Url("A6EHv_POEL4dcN0Y50vAmWfk1jCbpQ1fHdyGZBJVMbg");
    const sig = fromBase64Url("pXm1mJi8TSSIe7sXts-CVh9WHJf0RNKrayjeyzHTtiCLtZULjGAAn8GrIGV4h8ZrcOe-oolPx-pp1nNh5shVAw");
    expect(await s.signature.verify(pub, bindSignedBytes(dev, challenge), sig)).toBe(true);
    // Gegenprobe: ein anderes Gerät ergibt andere Bytes, dieselbe Signatur passt nicht.
    const other = Uint8Array.from(dev, (x, i) => (i === 0 ? x ^ 1 : x));
    expect(await s.signature.verify(pub, bindSignedBytes(other, challenge), sig)).toBe(false);
    expect(toBase64Url(dev)).toBe("0NHS09TV1tfY2drb3N3e3w");
  });
});
