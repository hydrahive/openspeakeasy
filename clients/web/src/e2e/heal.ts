// Heilen fehlender Mitgliederänderungen (M2 Scheibe 3, Vertrag docs/entwicklung/m2-s3-vertrag.md
// Abschnitt 2: "Jedes Mitgliedsgerät, das room.member.v1 … sieht und bei dem die Änderung lokal noch
// nicht angewendet ist, erzeugt selbst den fehlenden Commit und sendet ihn"). Ergänzt members.ts
// (addMembers/removeMembers/groupMemberUserIds) um den Soll-Ist-Vergleich; wie members.ts selbst nur
// dieser Ordner importiert ts-mls (hier indirekt über members.ts).
//
// Ausgelöst wird healRoom vom Aufrufer (mlsRoom.ts: Sendesperre; e2eDevice.ts/RoomView.tsx: bei
// e2e.device_list_changed, Vertrag Abschnitt 4) — diese Datei kennt keine Ereigniskette, nur die fertige
// Liste der gesehenen room.member.v1-Ereignisse.
//
// M2 Scheibe 6 (Teil B, Vertrag docs/entwicklung/m2-s6-vertrag.md Abschnitt 5): healRoom rechnet NACH der
// Konto-Ebene (oben, unverändert aus S3) zusätzlich auf GERÄTE-Ebene: Soll = alle Geräte aus der geprüften
// Liste jedes relevanten Kontos (laut room.member.v1 Mitglied, bei DMs beide Konten der Gruppe) PLUS die
// eigenen Geräte. Fehlende Geräte → gezieltes Add (addDevices, Endpunkt 2g); Blätter von Geräten, die nicht
// (mehr) in der Liste ihres Kontos stehen (widerrufen) → Remove OHNE acks_member_seq (removeDevices — das
// ist ein Geräte-, kein Konto-Widerruf, Abschnitt 3 gilt dafür nicht).

/** Ein gesehenes `room.member.v1`-Ereignis (Vertrag Abschnitt 2: `{"username":"…","change":"added"|"removed"}`,
 * dazu die `seq` aus der normalen Ereigniskette). `username` ist der lokale Teil ohne `@`/Servername (so
 * speichert der Server es, Vertrag Abschnitt 2 Beispiel) — `healRoom` bildet daraus `user_id` über
 * `serverName`. */
export interface MemberEvent {
  seq: number;
  username: string;
  change: "added" | "removed";
}

/** Ergebnis von `healRoom` (Vertrag Auftrag Punkt 4): was wirklich nachgezogen wurde. Leer in allen drei
 * Feldern heißt: die Gruppe entsprach schon dem Sollzustand, nichts zu tun (häufigster Fall — die meisten
 * `room.member.v1` sind längst durch den eigenen Commit des Auslösers quittiert). */
export interface HealResult {
  added: string[];
  removed: string[];
  skipped: string[];
}

/** Bildet aus den gesehenen `room.member.v1`-Ereignissen den Sollzustand: welche Konten laut der LETZTEN
 * für sie gesehenen Änderung Mitglied sein sollten (Vertrag Abschnitt 2: "den Sollzustand bilden"), und
 * die `seq` der jeweils letzten Entfernung je Konto (gebraucht für `acks_member_seq`, Abschnitt 3: "bei
 * mehreren Konten die höchste" — `healRoom` bildet daraus das Maximum über die tatsächlich entfernten
 * Konten, nicht über alle gesehenen Ereignisse, weil `acks_member_seq` eine echte Entfernung behaupten
 * muss, sonst lehnt der Server mit `400 invalid_input` ab). Bei mehreren Ereignissen für dasselbe Konto
 * gewinnt die mit der höchsten `seq` (zuletzt gesehene Änderung). */
function desiredState(memberEvents: readonly MemberEvent[]): { shouldBeIn: Set<string>; removalSeqByUsername: Map<string, number> } {
  const latestByUsername = new Map<string, MemberEvent>();
  for (const ev of memberEvents) {
    const prev = latestByUsername.get(ev.username);
    if (!prev || ev.seq > prev.seq) latestByUsername.set(ev.username, ev);
  }
  const shouldBeIn = new Set<string>();
  const removalSeqByUsername = new Map<string, number>();
  for (const ev of latestByUsername.values()) {
    if (ev.change === "added") shouldBeIn.add(ev.username);
    else removalSeqByUsername.set(ev.username, ev.seq);
  }
  return { shouldBeIn, removalSeqByUsername };
}

/** `room.member.v1` kennt nur den lokalen Benutzernamen (Vertrag Abschnitt 2 Beispiel: `{"username":"anna",…}`),
 * die MLS-Gruppe (Credential-Identity, S1 auth.ts) aber die volle Kennung `"<user_id>/<device_id>"` mit
 * `user_id = "@name:servername"`. `roomId` hat dieselbe Form (`"!raum:servername"`, Backend
 * `internal/rooms/rooms.go`) — der Servername lässt sich daraus ableiten, ohne einen weiteren
 * Netzwerkaufruf zu brauchen (anders als z. B. über `/config`, das `healRoom` dafür nicht bräuchte). */
export function userIdFromUsername(roomId: string, username: string): string {
  const i = roomId.lastIndexOf(":");
  const serverName = i >= 0 ? roomId.slice(i + 1) : roomId;
  return `@${username}:${serverName}`;
}

/** Minimale Teilmenge von `E2E`, die `healRoom` braucht (wie `MLSRoomE2E` in mlsRoom.ts: erleichtert
 * Fake-Objekte in Tests, ohne echtes `createE2E`). M2 S6 Vertrag Abschnitt 5 ("Soll = Geräte aus den
 * Listen der Konten … PLUS die eigenen Geräte") ergänzt um die Geräte-Ebene: `groupMemberDevices`/
 * `fetchDeviceList`/`addDevices`/`removeDevices`, dazu `userId` (das eigene Konto gehört immer zum Soll,
 * unabhängig von `room.member.v1`). */
export interface HealE2E {
  userId: string;
  groupMemberUserIds(roomId: string): Promise<string[]>;
  groupMemberDevices(roomId: string): Promise<{ userId: string; deviceId: string }[]>;
  /** Wirft, wenn es für `userId` keine geprüfte Geräteliste gibt (Vertrag Abschnitt 5: "Ein Konto ohne
   * Liste wird übersprungen wie bisher") — `healRoom` fängt das ab. */
  fetchDeviceList(userId: string): Promise<{ devices: { deviceId: string }[] }>;
  addMembers(roomId: string, userIds: string[], catchUp: () => Promise<void>): Promise<{ added: string[]; skipped: string[] }>;
  removeMembers(roomId: string, userIds: string[], acksMemberSeq: number, catchUp: () => Promise<void>): Promise<{ removed: string[] }>;
  /** Fügt gezielt Geräte hinzu (Endpunkt 2g) — für fehlende Geräte bestehender Mitglieder, nicht für neue
   * Konten (die laufen weiterhin über `addMembers`). */
  addDevices(roomId: string, requests: { userId: string; deviceIds: string[] }[], catchUp: () => Promise<void>): Promise<{ added: string[]; skipped: string[] }>;
  /** Entfernt gezielt Geräte OHNE `acks_member_seq` (Vertrag Abschnitt 5: "bei reinem Geräte-Widerruf ohne
   * acks" — anders als ein per `room.member.v1` entferntes KONTO). */
  removeDevices(roomId: string, deviceIds: string[], catchUp: () => Promise<void>): Promise<{ removed: string[] }>;
}

/**
 * Grundlage der Sendesperre im Client (Vertrag Abschnitt 3, Buddy-Entscheidung: "Ein Gerät verschlüsselt
 * keine Nachricht, solange seine MLS-Gruppe ein Konto enthält, das laut den gesehenen `room.member.v1`
 * nicht mehr Mitglied ist"). `groupMemberUserIds` kommt vom Aufrufer (mlsRoom.ts kennt `e2e.groupMemberUserIds`
 * über `HealE2E`), damit diese Funktion unabhängig von einer konkreten Gruppe bleibt und einzeln testbar
 * ist. Dieselbe Logik wie die `excess`-Berechnung in `healRoom`, hier ohne Seiteneffekt (kein Commit).
 */
export function removedAccountsStillInGroup(roomId: string, memberEvents: readonly MemberEvent[], currentMembers: readonly string[]): string[] {
  const { shouldBeIn, removalSeqByUsername } = desiredState(memberEvents);
  const shouldBeInIds = new Set([...shouldBeIn].map((u) => userIdFromUsername(roomId, u)));
  const removedIds = new Set([...removalSeqByUsername.keys()].map((u) => userIdFromUsername(roomId, u)));
  return currentMembers.filter((u) => removedIds.has(u) && !shouldBeInIds.has(u));
}

/** M2 S6 Vertrag Abschnitt 5 ("Sendesperre … solange die Gruppe ein widerrufenes Gerät enthält"): volle
 * Identitäten (`"<user_id>/<device_id>"`) aus `currentDevices`, deren Gerät NICHT (mehr) in der geprüften
 * Liste seines Kontos steht (`deviceListsByUser`, von `fetchDeviceList` je im Blatt vorkommenden Konto).
 * Ein Konto ganz ohne Eintrag in `deviceListsByUser` (der Aufrufer konnte keine Liste holen, z. B.
 * Netzwerkfehler) gilt NICHT als widerrufen — "kein Mismatch feststellbar" statt das Gegenteil anzunehmen,
 * dieselbe Vorsicht wie `usernameForRemovalSeq`. */
export function revokedDevicesStillInGroup(currentDevices: readonly { userId: string; deviceId: string }[], deviceListsByUser: ReadonlyMap<string, ReadonlySet<string>>): string[] {
  const out: string[] = [];
  for (const d of currentDevices) {
    const allowed = deviceListsByUser.get(d.userId);
    if (allowed && !allowed.has(d.deviceId)) out.push(`${d.userId}/${d.deviceId}`);
  }
  return out;
}

/** Konten, die laut den gesehenen `room.member.v1` Mitglied sein sollen, in der lokalen MLS-Gruppe aber
 * fehlen (Add-Commit noch nicht da). Wer hier vor dem Senden nicht heilt, verschlüsselt für eine Gruppe
 * ohne diese Konten — sie könnten die Nachricht nie lesen (Fund im Abnahmetest M2 S3: A schrieb direkt
 * nach dem Hinzufügen, B/C sahen „Konnte nicht entschlüsselt werden“). */
export function addedAccountsMissingFromGroup(roomId: string, memberEvents: readonly MemberEvent[], currentMembers: readonly string[]): string[] {
  const { shouldBeIn } = desiredState(memberEvents);
  const current = new Set(currentMembers);
  return [...shouldBeIn].map((u) => userIdFromUsername(roomId, u)).filter((u) => !current.has(u));
}

/** Findet den `username`, auf den ein `room.member.v1` mit genau dieser `seq` und `change: "removed"`
 * zeigt (Vertrag Abschnitt 3: "nimmt den Wert nur an, wenn an dieser seq … wirklich ein room.member.v1 mit
 * change removed steht" — serverseitig geprüft; hier dieselbe Suche auf der Client-Seite, Grundlage der
 * Mismatch-Prüfung in mlsRoom.ts). `undefined`, wenn dieses Gerät das Ereignis (noch) nicht gesehen hat —
 * dann lässt sich nicht einmal die Behauptung selbst nachvollziehen, erst recht nicht prüfen, ob sie
 * zutrifft; der Aufrufer behandelt das wie "kein Mismatch feststellbar", nicht wie "Mismatch". */
export function usernameForRemovalSeq(memberEvents: readonly MemberEvent[], seq: number): string | undefined {
  return memberEvents.find((ev) => ev.seq === seq && ev.change === "removed")?.username;
}

/**
 * Vergleicht den Sollzustand aus `memberEvents` mit der lokalen MLS-Gruppe von `roomId` und zieht
 * fehlende Änderungen nach (Vertrag Abschnitt 2: "erzeugt selbst den fehlenden Commit und sendet ihn").
 * Fehlende Mitglieder (sollen laut `room.member.v1` drin sein, sind es lokal nicht) gehen über
 * `addMembers`; überzählige (lokal noch drin, laut der LETZTEN gesehenen Änderung aber entfernt) über
 * `removeMembers` mit der höchsten zugehörigen `removed`-`seq` als `acksMemberSeq` (Abschnitt 3).
 *
 * **Gleichzeitige Heiler:** `addMembers`/`removeMembers` holen bei `409 epoch_conflict` selbst über
 * `catchUp` nach und prüfen danach erneut (Teil A) — hier zusätzlich eine äußere Schleife (höchstens 3
 * Runden, Vertrag: "ein Verlierer … kein zweiter Versuch", hier etwas großzügiger, weil `healRoom` sowohl
 * Adds als auch Removes in einem Aufruf abdecken kann und ein zweiter Commit-Typ nach dem ersten
 * zusätzlich einen weiteren Versuch bräuchte): nach jeder Runde wird der Soll-Ist-Vergleich neu gebildet;
 * entspricht die Gruppe schon dem Sollzustand, ist die Funktion fertig, ohne weiter zu committen.
 */
export async function healRoom(e2e: HealE2E, roomId: string, memberEvents: readonly MemberEvent[], catchUp: () => Promise<void>): Promise<HealResult> {
  const { shouldBeIn, removalSeqByUsername } = desiredState(memberEvents);
  const shouldBeInIds = new Set([...shouldBeIn].map((u) => userIdFromUsername(roomId, u)));
  const removalSeqByUserId = new Map([...removalSeqByUsername].map(([u, seq]) => [userIdFromUsername(roomId, u), seq] as const));

  const totalAdded = new Set<string>();
  const totalRemoved = new Set<string>();
  const totalSkipped = new Set<string>();

  for (let round = 0; round < 3; round++) {
    const current = new Set(await e2e.groupMemberUserIds(roomId));
    const missing = [...shouldBeInIds].filter((u) => !current.has(u));
    // Überzählig: lokal Mitglied, aber laut der zuletzt gesehenen Änderung für dieses Konto entfernt.
    // Ein Konto ohne JEDES room.member.v1 (z. B. der Gründer selbst) gilt nicht als überzählig — es gibt
    // für diese Betrachtung keine gesehene Änderung dazu.
    const excess = [...current].filter((u) => removalSeqByUserId.has(u) && !shouldBeInIds.has(u));

    if (missing.length === 0 && excess.length === 0) break; // Sollzustand erreicht, nichts mehr zu tun

    if (missing.length > 0) {
      const result = await e2e.addMembers(roomId, missing, catchUp);
      for (const u of result.added) totalAdded.add(u);
      for (const u of result.skipped) totalSkipped.add(u);
    }
    if (excess.length > 0) {
      const highestSeq = Math.max(...excess.map((u) => removalSeqByUserId.get(u)!));
      const result = await e2e.removeMembers(roomId, excess, highestSeq, catchUp);
      for (const u of result.removed) totalRemoved.add(u);
    }
  }

  // M2 S6 Vertrag Abschnitt 5: Geräte-Ebene, NACH der Konto-Ebene (oben unverändert aus S3). "Soll = Geräte
  // aus den Listen der Konten, die laut room.member.v1 Mitglied sind, PLUS die eigenen Geräte." Für eine DM
  // gibt es kein room.member.v1 (`memberEvents` bleibt leer) — dort bleiben "wie bisher die beiden Konten
  // aus der Gruppe" (die aktuellen Mitglieder NACH der Konto-Ebene oben) relevant.
  const accountsAfterRound = new Set(await e2e.groupMemberUserIds(roomId));
  const relevantAccounts = new Set(memberEvents.length > 0 ? [...shouldBeInIds].filter((u) => accountsAfterRound.has(u)) : accountsAfterRound);
  relevantAccounts.add(e2e.userId); // "PLUS die eigenen Geräte", auch wenn kein room.member.v1 je das eigene Konto nennt

  for (let round = 0; round < 3; round++) {
    const currentDevices = await e2e.groupMemberDevices(roomId);
    const addRequests: { userId: string; deviceIds: string[] }[] = [];
    const removeDeviceIds: string[] = [];

    for (const userId of relevantAccounts) {
      let list: { devices: { deviceId: string }[] };
      try {
        list = await e2e.fetchDeviceList(userId);
      } catch {
        continue; // Konto ohne Liste wird übersprungen wie bisher (Vertrag Abschnitt 5)
      }
      const shouldDeviceIds = new Set(list.devices.map((d) => d.deviceId));
      const currentDeviceIds = new Set(currentDevices.filter((d) => d.userId === userId).map((d) => d.deviceId));

      const missingDeviceIds = [...shouldDeviceIds].filter((id) => !currentDeviceIds.has(id));
      if (missingDeviceIds.length > 0) addRequests.push({ userId, deviceIds: missingDeviceIds });

      for (const id of currentDeviceIds) if (!shouldDeviceIds.has(id)) removeDeviceIds.push(`${userId}/${id}`);
    }

    if (addRequests.length === 0 && removeDeviceIds.length === 0) break; // Sollzustand erreicht

    if (addRequests.length > 0) {
      const result = await e2e.addDevices(roomId, addRequests, catchUp);
      for (const id of result.added) totalAdded.add(id);
      for (const id of result.skipped) totalSkipped.add(id);
    }
    if (removeDeviceIds.length > 0) {
      const result = await e2e.removeDevices(roomId, removeDeviceIds, catchUp);
      for (const id of result.removed) totalRemoved.add(id);
    }
  }

  return { added: [...totalAdded], removed: [...totalRemoved], skipped: [...totalSkipped] };
}
