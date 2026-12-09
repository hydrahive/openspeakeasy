// Prüfung und Normalisierung der vom Nutzer eingegebenen Serveradresse (Festlegung Punkt 1).
//
// Erlaubt sind https-Adressen uneingeschränkt; für die Entwicklung zusätzlich http-Loopback
// (localhost, 127.0.0.1) mit optionalem Port. Reine Funktionen, ohne Netzwerk/Electron, damit sie
// mit node:test ohne laufende App geprüft werden können. Die tatsächliche Erreichbarkeitsprüfung
// (GET <adresse>/healthz) macht main.ts mit `checkHealthz` (nimmt einen injizierbaren fetch).
//
// Die beiden Loopback-Namen sind hier eine Sicherheitsgrenze der Entwicklungs-Ausnahme (wie
// SPEAKEASY_SETUP_LISTEN im Server), keine Betreiberadresse: begründete Ausnahme siehe
// tools/check-addresses/ausnahmen.txt.

/** Ergebnis der Formprüfung einer eingegebenen Adresse. */
export type AddressParseResult = { ok: true; origin: string } | { ok: false; reason: string };

function isDevLoopbackHost(hostname: string): boolean {
  return hostname === "localhost" || hostname === "127.0.0.1";
}

/**
 * Prüft die Form einer eingegebenen Serveradresse (ohne Netzwerkzugriff). Erlaubt:
 * - Schema https, beliebiger Host
 * - Schema http, nur mit einem der beiden Entwicklungs-Loopback-Namen (optional mit Port)
 * Liefert bei Erfolg den normalisierten Ursprung ohne Pfad/Query/Fragment und ohne
 * abschließenden Schrägstrich.
 */
export function parseServerAddress(input: string): AddressParseResult {
  const trimmed = input.trim();
  if (trimmed === "") return { ok: false, reason: "Adresse darf nicht leer sein." };
  let url: URL;
  try {
    url = new URL(trimmed);
  } catch {
    return { ok: false, reason: "Keine gültige Adresse (Beispiel: https://example.org)." };
  }
  if (url.protocol === "https:") {
    return { ok: true, origin: url.origin };
  }
  if (url.protocol === "http:" && isDevLoopbackHost(url.hostname)) {
    return { ok: true, origin: url.origin };
  }
  return {
    ok: false,
    reason:
      "Nur Adressen mit Schema https erlaubt (für die Entwicklung zusätzlich http mit localhost oder 127.0.0.1).",
  };
}
