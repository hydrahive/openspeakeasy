// Hilfsfunktionen zur Agenten-Erkennung (Vertrag docs/entwicklung/agenten-s1-vertrag.md A5): reine
// Funktionen, ohne DOM/Netzwerk, damit sie überall (Mitgliederliste, Nachrichten,
// Erwähnungsauswahl, Nutzerkarte) ohne eigenen Netzwerkaufruf genutzt werden können.
//
// Bevorzugte Quelle ist IMMER `kind`/`owner`/`agent_owner`, wie vom Server mitgeliefert (GET
// /api/v1/me, GET /api/v1/users, GET /rooms/{room}/members, WS ready). `isAgentUsername` ist nur
// ein RÜCKFALL für Stellen, die (noch) kein `kind`-Feld haben (z. B. der rohe `sender` eines
// Ereignisses, bevor die Mitgliederliste geladen ist).

/** Erkennt einen Agentennamen am Muster `<agent>_von_<mensch>` (Server: ValidateUsername sperrt
 * "_von_" für Menschen, das Muster ist also eindeutig). Nimmt einen Benutzernamen ODER eine volle
 * Kennung (`@name:server`) entgegen. */
export function isAgentUsername(username: string): boolean {
  const local = username.startsWith("@") ? username.slice(1).split(":")[0] ?? "" : username;
  return local.includes("_von_");
}

/** Liefert den Benutzernamen des Menschen aus einem Agentennamen (Rückfall, siehe oben), oder
 * `null`, wenn es kein Agentenname ist. */
export function agentOwnerFromUsername(username: string): string | null {
  const local = username.startsWith("@") ? username.slice(1).split(":")[0] ?? "" : username;
  const i = local.indexOf("_von_");
  if (i < 0) return null;
  return local.slice(i + "_von_".length);
}
