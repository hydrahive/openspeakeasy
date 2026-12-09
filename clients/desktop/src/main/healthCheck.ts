// Erreichbarkeitsprüfung einer Serveradresse vor dem Speichern (Festlegung Punkt 1):
// GET <adresse>/healthz muss mit Status 200 antworten. `fetchImpl` ist injizierbar, damit die
// Funktion ohne echtes Netzwerk testbar ist (node:test).

export type FetchLike = (url: string) => Promise<{ ok: boolean; status: number }>;

export interface HealthCheckResult {
  reachable: boolean;
  /** Nutzerlesbarer Grund, falls `reachable` false ist. */
  reason?: string;
}

/** Baut die Prüf-URL aus einem bereits validierten Ursprung (kein abschließender Schrägstrich). */
export function healthzUrl(origin: string): string {
  return `${origin}/healthz`;
}

/** Prüft `<origin>/healthz` per GET. Netzwerkfehler und Status != 200 gelten als nicht erreichbar. */
export async function checkHealthz(origin: string, fetchImpl: FetchLike): Promise<HealthCheckResult> {
  try {
    const res = await fetchImpl(healthzUrl(origin));
    if (res.ok && res.status === 200) {
      return { reachable: true };
    }
    return { reachable: false, reason: `Server antwortet mit Status ${res.status}.` };
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    return { reachable: false, reason: `Server nicht erreichbar: ${message}` };
  }
}
