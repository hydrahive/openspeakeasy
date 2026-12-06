// Kleine, reine Hilfsfunktionen für Avatare: Initialen aus einem Namen und eine zu ihm passende,
// stabile Farbe aus einer festen Palette (dieselbe Person sieht in jeder Ansicht gleich aus).

const PALETTE = ["#5b8def", "#c2569b", "#d98a2b", "#2f9e8f", "#8a6fd1", "#e0616a", "#3fb27f", "#4098c7"];

/** Bis zu zwei Buchstaben, groß geschrieben; funktioniert auch mit Umlauten und Emoji-freien Namen. */
export function initials(name: string): string {
  const trimmed = name.trim();
  if (trimmed === "") return "?";
  return Array.from(trimmed).slice(0, 2).join("").toUpperCase();
}

/** Deterministischer Index in die Farbpalette, aus dem Namen abgeleitet (kein Zufall, keine Zeit). */
export function colorFor(name: string): string {
  let h = 0;
  for (const ch of name) h = (h * 31 + ch.codePointAt(0)!) >>> 0;
  return PALETTE[h % PALETTE.length]!;
}
