// Kanonische JSON-Serialisierung nach RFC 8785 (JCS), für das Signaturformat der Geräteliste (Vertrag M2
// Scheibe 1, Abschnitt „Signaturformat der Geräteliste“): Schlüssel sortiert, keine Leerzeichen, Zahlen als
// Ganzzahlen. Nur das hier gebrauchte Minimum: Objekte, Arrays, Strings, Ganzzahlen (`number` ohne
// Nachkommastellen) und `boolean`/`null`, ausreichend für die Geräteliste. Keine fremde Bibliothek (die
// Eingabe ist klein und fest strukturiert, siehe deviceList.ts).
//
// RFC 8785 verlangt für Strings zusätzlich die genaue Fassung von ECMA-262 `JSON.stringify` (u. a.
// kanonische `\uXXXX`-Eskapierung); `JSON.stringify` einer einzelnen Zeichenkette liefert in jeder
// JS-Engine exakt das (bei den hier vorkommenden Daten: ASCII-Text und base64url, keine Exoten).

/** Kanonische UTF-8-Bytes von `value` nach RFC 8785. Wirft bei Zahlen mit Nachkommastellen oder `NaN`/`Infinity`
 * (im Vertrag kommen nur Ganzzahlen vor: `version`) sowie bei `undefined` innerhalb eines Arrays. */
export function canonicalize(value: unknown): Uint8Array {
  return new TextEncoder().encode(canon(value));
}

function canon(value: unknown): string {
  if (value === null) return "null";
  if (typeof value === "boolean") return value ? "true" : "false";
  if (typeof value === "number") {
    if (!Number.isFinite(value)) throw new Error("JCS: Zahl muss endlich sein");
    if (!Number.isInteger(value)) throw new Error("JCS: nur Ganzzahlen unterstützt");
    return String(value);
  }
  if (typeof value === "string") return JSON.stringify(value);
  if (Array.isArray(value)) return "[" + value.map((v) => canon(v === undefined ? null : v)).join(",") + "]";
  if (typeof value === "object") {
    const obj = value as Record<string, unknown>;
    const keys = Object.keys(obj)
      .filter((k) => obj[k] !== undefined)
      .sort();
    return "{" + keys.map((k) => JSON.stringify(k) + ":" + canon(obj[k])).join(",") + "}";
  }
  throw new Error("JCS: nicht unterstützter Typ " + typeof value);
}
