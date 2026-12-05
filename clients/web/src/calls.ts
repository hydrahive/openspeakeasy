// Zustandsmaschine für private 1:1-Gespräche (Scheibe 6, Plan M1 Nr. 7, Protokoll call_*/media_*).
//
// Reine Funktionen und Typen, ohne DOM und ohne WebSocket: Der Reducer verarbeitet die vom Server
// gelieferten Nachrichten (`call_ring`, `call_state`) und hält den Anzeigezustand EINES Tabs. Jeder
// Tab hat seine eigene Instanz; der Server entscheidet mit `reason: "answered_elsewhere"`, auf
// welchem Tab das Klingeln aufhört, ohne dass der Anruf dort "seiner" wird (siehe reduceCall).
//
// Die WebRTC-Logik (eigentliche Medienverbindung) steht getrennt in media.ts.

/** Wie im Protokoll (`call` in ws.server.v1.schema.json). */
export type CallState = "ringing" | "active" | "ended";

/** Gründe, mit denen ein Anruf endet (Protokoll). Leerer String: kein bekannter Grund (z. B. normales ack). */
export type CallReason = "" | "hangup" | "declined" | "timeout" | "gone" | "cancelled" | "answered_elsewhere";

export interface Call {
  call_id: string;
  caller: string;
  callee: string;
  state: CallState;
  /** Benutzername → stumm. */
  muted: Record<string, boolean>;
  /** Unix-Zeit in Millisekunden. */
  started: number;
}

/** Vom Server gelieferte Anruf-Nachricht (`call_ring` nur beim Angerufenen, `call_state` an beide). */
export interface CallMessage {
  type: "call_ring" | "call_state";
  call: Call;
  reason?: CallReason;
}

/** Anzeigezustand eines Tabs. */
export interface CallViewState {
  /** Der Anruf, den DIESER Tab gerade zeigt (klingelnd oder aktiv), oder `null`. */
  call: Call | null;
  /**
   * Letzter Beendigungsgrund, solange das UI ihn noch anzeigt (z. B. "Anruf nicht angenommen").
   * `dismissEnded` löscht ihn wieder. Bei `answered_elsewhere` wird hier NICHTS gesetzt: Das
   * Verschwinden des Klingelns auf einem anderen Tab ist kein eigenes "Ende" für den Nutzer.
   */
  endedReason: CallReason | null;
}

export const initialCallState: CallViewState = { call: null, endedReason: null };

/**
 * Verarbeitet eine Server-Nachricht. `me` ist der eigene Benutzername (für `answered_elsewhere`:
 * der Server schickt diese Nachricht nur an Tabs des Angerufenen, die ihn nicht angenommen haben).
 *
 * Regeln (Auftrag):
 * - `call_ring`: neuer eingehender Anruf, dieser Tab zeigt das Klingel-Banner.
 * - `call_state` mit `reason: "answered_elsewhere"`: NUR die Anzeige dieses Tabs endet (Klingeln
 *   hört auf), der Anruf bleibt "nicht ihrer" — kein `endedReason`, kein Zustandswechsel darüber
 *   hinaus. Betrifft nur, wenn es wirklich der Anruf ist, den dieser Tab gerade zeigt.
 * - `call_state` mit `call.state === "ended"`: der Anruf endet für diesen Tab, der Grund wird
 *   gemerkt (für die Anzeige "Anruf beendet: …", "Anruf nicht angenommen" usw.).
 * - sonst (ringing/active ohne besonderen Grund, auch beim ersten Laden eines neuen Tabs mit
 *   laufendem/klingelndem Anruf): der Anruf wird (fort-)geführt, inklusive aktualisiertem `muted`.
 */
export function reduceCall(state: CallViewState, msg: CallMessage, me: string): CallViewState {
  const reason = msg.reason ?? "";
  if (msg.type === "call_state" && reason === "answered_elsewhere") {
    if (state.call?.call_id === msg.call.call_id) return { call: null, endedReason: null };
    return state;
  }
  if (msg.type === "call_state" && msg.call.state === "ended") {
    // Nur zurücksetzen, wenn es der Anruf ist, den dieser Tab kennt (oder noch keiner bekannt war —
    // ein neuer Tab kann auch ein sofort geliefertes "ended" nie sehen, das ist defensiv).
    return { call: null, endedReason: reason === "" ? null : reason };
  }
  // call_ring oder laufendes/klingelndes call_state (inkl. Lieferung an einen neu geöffneten Tab).
  void me;
  return { call: msg.call, endedReason: null };
}

/** Löscht den gemerkten Beendigungsgrund (z. B. wenn der Nutzer den Hinweis geschlossen hat). */
export function dismissEnded(state: CallViewState): CallViewState {
  if (state.endedReason === null) return state;
  return { ...state, endedReason: null };
}

/** Klingelt dieser Anruf gerade für `me` (also: bin ich der Angerufene)? */
export function isRingingFor(call: Call, me: string): boolean {
  return call.state === "ringing" && call.callee === me;
}

/** Die Gegenseite von `me` in diesem Anruf. */
export function otherParty(call: Call, me: string): string {
  return call.caller === me ? call.callee : call.caller;
}

/** Ist `username` in diesem Anruf stumm (fehlender Eintrag = nicht stumm)? */
export function isMuted(call: Call, username: string): boolean {
  return call.muted[username] === true;
}

/** Deutscher Text zu einem Beendigungsgrund, für die Anzeige im UI. */
export function reasonText(reason: CallReason | null): string {
  switch (reason) {
    case "hangup":
      return "Anruf beendet.";
    case "declined":
      return "Anruf abgelehnt.";
    case "timeout":
      return "Anruf nicht angenommen.";
    case "gone":
      return "Verbindung zur Gegenseite verloren.";
    case "cancelled":
      return "Anruf zurückgenommen.";
    default:
      return "Anruf beendet.";
  }
}

/** Deutscher Text zu einem Fehlercode des Protokolls (`error.code`). `target` ist der Anzeigename der Gegenseite. */
export function callErrorText(code: string, target?: string): string {
  const who = target ?? "Dieses Konto";
  switch (code) {
    case "call_self":
      return "Ein Anruf an dich selbst ist nicht möglich.";
    case "call_offline":
      return `${who} ist gerade nicht online.`;
    case "call_busy":
      return `${who} ist gerade in einem Gespräch.`;
    case "forbidden":
      return "Dafür fehlt dir die Berechtigung.";
    case "call_not_found":
      return "Diesen Anruf gibt es nicht (mehr).";
    case "call_not_callee":
      return "Nur der Angerufene darf das.";
    case "call_not_participant":
      return "Du bist an diesem Anruf nicht beteiligt.";
    case "call_wrong_state":
      return "Der Anruf ist nicht im passenden Zustand dafür.";
    case "media_unavailable":
      return "Der Medienserver ist nicht verfügbar.";
    case "media_join_failed":
      return "Der Beitritt zum Medienserver ist fehlgeschlagen.";
    case "media_not_joined":
      return "Erst dem Medienserver beitreten, dann signalisieren.";
    case "media_signal_failed":
      return "Die Signalisierung ist fehlgeschlagen.";
    case "invalid_input":
      return "Diese Anfrage war ungültig.";
    default:
      return "Das hat nicht geklappt.";
  }
}
