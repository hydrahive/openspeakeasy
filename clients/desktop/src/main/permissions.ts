// Rechte-Entscheidung für setPermissionRequestHandler (Festlegung Punkt 2): nur Mikrofon
// ("media") und Desktop-Benachrichtigungen ("notifications") werden gewährt, und nur, wenn die
// Anfrage vom eigenen Server-Ursprung kommt. Alles andere (Kamera, Bildschirm, Geolocation, USB,
// …) wird abgelehnt — auch "media" vom falschen Ursprung.
//
// Reine Funktion, ohne Electron (das Verdrahten mit session.setPermissionRequestHandler macht
// main.ts).

/** Die Electron-Permission-Namen, die hier überhaupt vorkommen können (Teilmenge). */
export type PermissionName = "media" | "notifications" | string;

/**
 * Entscheidet, ob eine Rechteanfrage gewährt wird. `requestingOrigin` ist der Ursprung des
 * Dokuments, das die Anfrage ausgelöst hat (von Electron mitgeliefert); `serverOrigin` der
 * gespeicherte Server-Ursprung.
 */
export function decidePermission(
  permission: PermissionName,
  requestingOrigin: string,
  serverOrigin: string,
  mediaTypes: readonly string[] = [],
): boolean {
  if (permission !== "media" && permission !== "notifications") return false;
  // "media" umfasst in Electron Mikrofon UND Kamera (details.mediaTypes): nur reines Audio zulassen.
  if (permission === "media" && (mediaTypes.length === 0 || mediaTypes.some((t) => t !== "audio"))) return false;
  try {
    return new URL(requestingOrigin).origin === new URL(serverOrigin).origin;
  } catch {
    return false;
  }
}
