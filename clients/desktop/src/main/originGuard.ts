// Navigations- und Link-Entscheidung (Festlegung Punkt 2): Innerhalb des eigenen Server-Ursprungs
// darf im Fenster navigiert werden (inkl. Einladungslinks unter "…/#/einladung/…", die reine
// Fragment-Navigation sind und denselben Ursprung behalten). Alles andere geht nach draußen (eigener
// Browser), aber nur http/https — kein "javascript:", "file:" o.ä. aus einem fremden Link.
//
// Reine Funktionen, ohne Electron (das Verdrahten mit will-navigate/setWindowOpenHandler macht
// main.ts).

/** Wie mit einer Ziel-URL umzugehen ist. */
export type NavigationDecision = "allow" | "open-external" | "deny";

/**
 * Entscheidet über eine Navigation (Adresszeilen-Wechsel im Fenster, Linkklick, `window.open`).
 * `targetUrl` ist das Ziel, `serverOrigin` der gespeicherte Server-Ursprung (aus config.json).
 * Ungültige URLs werden abgelehnt.
 */
export function decideNavigation(targetUrl: string, serverOrigin: string): NavigationDecision {
  let target: URL;
  let server: URL;
  try {
    target = new URL(targetUrl);
    server = new URL(serverOrigin);
  } catch {
    return "deny";
  }
  if (target.origin === server.origin) {
    return "allow";
  }
  if (target.protocol === "http:" || target.protocol === "https:") {
    return "open-external";
  }
  return "deny";
}

/** Gleicher Ursprung (Schema + Host + Port)? Für Prüfungen außerhalb der Navigations-Entscheidung. */
export function sameOrigin(a: string, b: string): boolean {
  try {
    return new URL(a).origin === new URL(b).origin;
  } catch {
    return false;
  }
}
