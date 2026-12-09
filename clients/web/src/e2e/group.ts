// Gruppenlogik für M2 Scheibe 2 (Vertrag docs/entwicklung/m2-s2-vertrag.md): Anlage/Beitritt einer DM-Gruppe,
// Ver-/Entschlüsseln von Nachrichten, Nachholen bei 409 epoch_conflict. Der übrige Client sieht diese Datei
// nicht direkt, nur über die Methoden, die index.ts im `E2E`-Interface ergänzt (Vertrag: "Nur dieser Ordner
// importiert ts-mls").
//
// Gruppenzustand (ClientState) liegt verschlüsselt in IndexedDB wie jedes andere Geheimnis aus S1
// (storage.ts, Store `secrets`, Name `group:<room_id>`), kodiert mit der öffentlichen ts-mls-API
// (`clientStateEncoder`/`clientStateDecoder`, Vertrag Scheibe 2 Auftrag Punkt 1).

import {
  clientStateDecoder,
  clientStateEncoder,
  createApplicationMessage,
  createCommit,
  createGroup,
  decode,
  defaultProposalTypes,
  encode,
  joinGroup,
  keyPackageDecoder,
  mlsMessageDecoder,
  mlsMessageEncoder,
  privateKeyPackageDecoder,
  processMessage,
  wireformats,
  type AuthenticationService,
  type ClientState,
  type KeyPackage,
  type MlsContext,
  type PrivateKeyPackage,
  type Proposal,
} from "ts-mls";
import type { E2EApi, RoomWelcome } from "./api";
import { EpochConflictError } from "./api";
import { fromBase64Url, toBase64Url } from "./base64url";
import { suite } from "./device";
import { E2EError } from "./errors";
import type { DeviceStorage } from "./storage";

/** Eine verschlüsselte Nachricht auf dem Draht (Vertrag Abschnitt 3: `content = {"ciphertext":"…"}`). */
export interface MLSCiphertext {
  ciphertext: string;
}

/** Ergebnis von `decrypt` — ein Entschlüsselungsfehler ist ein Wert, keine Exception (Vertrag Abschnitt 5:
 * "zeigt es mit sichtbarem Platzhalter an", der Aufrufer darf dafür nicht auf eine Exception angewiesen sein). */
export type DecryptResult = { ok: true; plaintext: Uint8Array } | { ok: false; reason: string };

/** Ein Ereignis `mls.commit.v1`, wie es über die normale Ereigniskette ankommt (Vertrag Abschnitt 2:
 * "Commits sind normale Ereignisse… laufen über dieselbe since-Fortsetzung"). Nur das hier Gebrauchte.
 * `acks_member_seq` (M2 S3 Abschnitt 3, optional, nur bei einem Remove-Commit): die `seq` des
 * `room.member.v1`-Ereignisses, das dieser Commit laut seinem Absender quittiert — vom Server nur
 * strukturell geprüft (zeigt auf ein echtes `removed`), NICHT kryptografisch; `processCommitEvent` prüft
 * nach dem Anwenden, ob das wirklich zutrifft (Vertrag: "Diese Lücke schließt der Client"). */
export interface MLSCommitEvent {
  seq: number;
  content: { commit: string; acks_member_seq?: number };
}

/** Ergebnis von `processCommitEvent` (Vertrag Abschnitt 3): reicht `acks_member_seq` nur durch, OHNE
 * selbst zu prüfen, ob die Behauptung zutrifft — group.ts kennt keine `room.member.v1`-Ereignisse (nur
 * die Ereigniskette/mlsRoom.ts kennt sie), die eigentliche Mismatch-Prüfung macht deshalb der Aufrufer
 * (mlsRoom.ts/createInbox): `groupMemberUserIds` NACH diesem Aufruf gegen das zu dieser `seq` gemeldete
 * Konto prüfen. */
export interface ProcessCommitResult {
  acksMemberSeq?: number;
}

/** Lädt den Gruppenzustand einer Gruppe aus `secrets` (`group:<room_id>`, S1-Speicher), oder `undefined`,
 * wenn es lokal noch keine gibt. */
async function loadGroupState(store: DeviceStorage, roomId: string): Promise<ClientState | undefined> {
  const bytes = await store.getSecret("group:" + roomId);
  if (!bytes) return undefined;
  const state = decode(clientStateDecoder, bytes);
  if (!state) throw new E2EError("storage", `Gruppenzustand von ${roomId} ist beschädigt.`);
  return state;
}

/** Speichert den Gruppenzustand (überschreibt den alten — es gibt immer nur einen gültigen Zustand je
 * Gruppe, genau wie der Server nur eine current_epoch kennt). */
async function saveGroupState(store: DeviceStorage, roomId: string, state: ClientState): Promise<void> {
  await store.putSecret("group:" + roomId, encode(clientStateEncoder, state));
}

/**
 * Klartext-Zwischenspeicher je Ciphertext (gefunden beim Playwright-Abnahmetest, Vertrag Abschnitt 7:
 * "A und B empfangen weiterhin die Nachrichten nach Neuladen"): Eine MLS-Application-Nachricht hat
 * Forward Secrecy — RFC 9420 löscht den Generation-Schlüssel sofort nach `processMessage`, ein zweiter
 * Versuch auf demselben Ciphertext schlägt mit AEAD-Fehler fehl (kein "noch einmal entschlüsseln"). Der
 * SENDER selbst kann seinen eigenen Ciphertext ohnehin nie über `processMessage` lesen (das ist
 * Sender-Ratchet-Material, kein Empfängerschlüssel). Beides macht einen lokalen Klartext-Cache nötig,
 * sonst zeigt ein Neuladen bei JEDER Seite (Sender wie Empfänger) nur noch "konnte nicht entschlüsselt
 * werden" — genau das Verhalten, das der Abnahmetest (E1 Schritt 3/4) beim echten Server zuerst gefunden
 * hat. Schlüssel ist der SHA-256-Hash des Ciphertext-Textes (stabil über Neuladen, ohne auf die erst vom
 * Server zugewiesene `event_id` angewiesen zu sein — die kennt `encryptForGroup` noch nicht); Wert liegt
 * verschlüsselt in `secrets` wie jedes andere Geheimnis (S1-Speicher), Name `pt:<hash>`.
 */
async function ciphertextCacheKey(ciphertextB64: string): Promise<string> {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(ciphertextB64));
  return "pt:" + toBase64Url(new Uint8Array(digest));
}

async function cachePlaintext(store: DeviceStorage, ciphertextB64: string, plaintext: Uint8Array): Promise<void> {
  // Eine eigene Kopie: putSecret leert sein Argument (S1-Vorgabe "plaintext danach löschen"); der
  // Aufrufer braucht seinen Wert (den Rückgabewert von decrypt bzw. den gerade verschlüsselten Klartext)
  // aber unangetastet.
  await store.putSecret(await ciphertextCacheKey(ciphertextB64), new Uint8Array(plaintext));
}

/** NUR für backup.ts (Vertrag M2 S5 Abschnitt 3.4 Schritt 3, "Nachladen am laufenden Konto"): Dieselbe
 * Nachschau wie beim zweiten Entschlüsselungsversuch oben, aber exportiert — backup.ts kennt beim
 * Nachladen nur den Ciphertext aus der normalen Ereigniskette (keine `event_id`-Zuordnung im
 * Zwischenspeicher selbst, siehe Vertrag), nicht das MLS-Modul. KEIN Teil des öffentlichen
 * `E2E`-Interface (index.ts exportiert diese Funktion nicht an den übrigen Client). */
export async function cachedPlaintext(store: DeviceStorage, ciphertextB64: string): Promise<Uint8Array | undefined> {
  return store.getSecret(await ciphertextCacheKey(ciphertextB64));
}

/** Das private UND das öffentliche KeyPackage, das `joinFromWelcomes` für den eigenen Beitritt braucht
 * (ts-mls verlangt beide getrennt als Argumente von `joinGroup`, auch wenn sie zusammengehören). Gefunden
 * über den `KeyPackageRef`, den das Welcome in `secrets[].newMember` nennt (RFC 9420 §16.8) — index.ts
 * legt seit dieser Scheibe genau unter diesem Ref (statt einem Zufallswert) ab, siehe Begründung dort. */
async function findOwnKeyPackageByRef(
  store: DeviceStorage,
  ref: Uint8Array,
): Promise<{ privName: string; pubName: string; privateKeyPackage: PrivateKeyPackage; publicPackage: KeyPackage } | undefined> {
  const refStr = toBase64Url(ref);
  const privBytes = await store.getSecret("kp:" + refStr);
  const pubBytes = await store.getSecret("kp-pub:" + refStr);
  if (!privBytes || !pubBytes) return undefined;
  const privateKeyPackage = decode(privateKeyPackageDecoder, privBytes);
  const publicPackage = decode(keyPackageDecoder, pubBytes);
  if (!privateKeyPackage || !publicPackage) return undefined;
  return { privName: "kp:" + refStr, pubName: "kp-pub:" + refStr, privateKeyPackage, publicPackage };
}

/** Baut den `MlsContext`, den jede ts-mls-Operation braucht (Vertrag ADR 0016: Ciphersuite 0x0001, eigener
 * Authentifizierungsdienst statt `unsafeTestingAuthenticationService`, S1 auth.ts). */
async function makeContext(authService: AuthenticationService): Promise<MlsContext> {
  return { cipherSuite: await suite(), authService };
}

/** Eine eigene, öffentliche KeyPackage/privates-Paar, wie `ensureGroup` es für die eigene Mitgliedschaft in
 * einer neu angelegten Gruppe braucht (das lokal gerade erst erzeugte "erste" KeyPackage des Geräts, Vertrag
 * Abschnitt 1: "erzeugt lokal die Gruppe … alle geclaimten Geräte per Add-Proposals"). */
export interface OwnKeyPackage {
  publicPackage: KeyPackage;
  privatePackage: PrivateKeyPackage;
}

/** Ergebnis von `ensureGroup`: Die Gruppe ist lokal nutzbar (entweder frisch angelegt und dem Server
 * gemeldet, oder — bei einem verlorenen Wettlauf — über ein Welcome beigetreten). */
export interface EnsureGroupResult {
  state: ClientState;
  /** `true`, wenn DIESES Gerät den Commit war, der die Gruppe angelegt hat (Epoche 0 → 1). `false`, wenn es
   * stattdessen einem fremden Commit beigetreten ist (409 epoch_conflict, Vertrag Abschnitt 1) oder die
   * Gruppe lokal schon bestand. */
  createdHere: boolean;
}

/**
 * Legt die Gruppe für `roomId` an, falls es lokal noch keine gibt (Vertrag Abschnitt 1): erzeugt lokal die
 * Gruppe mit dem eigenen frisch generierten KeyPackage (`own`), fügt alle Peer-Geräte (`peerKeyPackages`,
 * vom Aufrufer über `claimKeyPackages` + Prüfung gegen die Geräteliste schon geholt, S1 Endpunkt 3) in
 * einem Commit hinzu und meldet Commit + Welcomes in einer Anfrage an den Server (`POST …/mls/commits`,
 * `epoch: 0`). Bekommt der Server stattdessen `409 epoch_conflict` (der Peer war mit seinem eigenen ersten
 * Commit schneller), verwirft diese Funktion die gerade erzeugte lokale Gruppe und tritt stattdessen über
 * das Welcome bei, das der Peer für dieses Gerät geschickt hat (`GET …/mls/welcomes`, Vertrag Abschnitt 1:
 * "beide legen gleichzeitig an").
 *
 * Existiert lokal schon ein Gruppenzustand, gibt die Funktion ihn unverändert zurück (keine neue Anlage,
 * kein Netzwerkzugriff) — Wiederholungssicherheit für den Aufrufer (z. B. erneuter Sendeversuch).
 */
export async function ensureGroup(
  store: DeviceStorage,
  api: E2EApi,
  authService: AuthenticationService,
  roomId: string,
  own: OwnKeyPackage,
  peerKeyPackages: { deviceId: string; keyPackage: Uint8Array }[],
): Promise<EnsureGroupResult> {
  const existing = await loadGroupState(store, roomId);
  if (existing) return { state: existing, createdHere: false };

  const context = await makeContext(authService);
  const groupId = new TextEncoder().encode(roomId);
  let state = await createGroup({ context, groupId, keyPackage: own.publicPackage, privateKeyPackage: own.privatePackage });

  const extraProposals: Proposal[] = [];
  const deviceIds: string[] = [];
  for (const peer of peerKeyPackages) {
    const decoded = decode(mlsMessageDecoder, peer.keyPackage);
    if (!decoded || decoded.wireformat !== wireformats.mls_key_package) {
      throw new E2EError("key_mismatch", `KeyPackage von Gerät ${peer.deviceId} ist nicht lesbar.`);
    }
    deviceIds.push(peer.deviceId);
    extraProposals.push({ proposalType: defaultProposalTypes.add, add: { keyPackage: decoded.keyPackage } });
  }

  const { newState, commit, welcome } = await createCommit({
    context,
    state,
    extraProposals,
    // Das Welcome muss den Ratchet-Tree selbst mitbringen (Vertrag Abschnitt 3 im Auftrag: "falls ts-mls ihn
    // im Welcome braucht"): Ein neues Mitglied kennt sonst keinen Baum, von dem es den eigenen Pfad ableiten
    // könnte — `joinGroup` liest ihn über `ratchetTreeFromExtension` automatisch aus dem Welcome zurück.
    ratchetTreeExtension: true,
  });
  state = newState;
  if (!welcome) throw new E2EError("server", "createCommit hat kein Welcome erzeugt (Add-Proposal fehlt?).");

  const commitWire = encode(mlsMessageEncoder, commit);
  const welcomeWire = toBase64Url(encode(mlsMessageEncoder, welcome));
  // Dasselbe Welcome geht an JEDES neue Geräte (Vertrag Abschnitt 2: "ein Welcome ist nicht an die Gruppe
  // gerichtet, sondern an ein neues Mitglied" — eines je Gerät, aber inhaltlich identisch, weil es für alle
  // neuen Mitglieder in diesem einen Commit zugleich gilt).
  const welcomesOut = deviceIds.map((deviceId) => ({ device_id: deviceId, welcome: welcomeWire }));

  try {
    await api.sendMLSCommit(roomId, { epoch: 0, commit: toBase64Url(commitWire), welcomes: welcomesOut });
  } catch (e) {
    if (e instanceof EpochConflictError) {
      // Vertrag Abschnitt 1: "Der Verlierer bekommt 409 epoch_conflict, verwirft seine lokale Gruppe und
      // tritt über sein Welcome bei." Die eben erzeugte Gruppe ist nutzlos (der Server hat sie nie gesehen);
      // es gab noch nichts zu verwerfen (sie wurde nie gespeichert), einfach nicht speichern reicht.
      const joined = await joinFromWelcomesForRoom(store, api, authService, roomId);
      if (!joined) throw new E2EError("server", "409 epoch_conflict, aber kein eigenes Welcome für diesen Raum gefunden (Vertrag Abschnitt 1).");
      return { state: joined, createdHere: false };
    }
    throw e;
  }

  await saveGroupState(store, roomId, state);
  return { state, createdHere: true };
}

/** Wendet alle noch nicht abgeholten Welcomes dieses Geräts an, für die lokal noch keine Gruppe besteht
 * (Vertrag Abschnitt 2: `GET /api/v1/e2e/welcomes`, "init ruft nur diesen Endpunkt auf"). Gibt die Anzahl
 * neu beigetretener Gruppen zurück. */
export async function joinFromWelcomes(store: DeviceStorage, api: E2EApi, authService: AuthenticationService): Promise<number> {
  const welcomes = await api.getAllWelcomes();
  let joined = 0;
  for (const w of welcomes) {
    if (await loadGroupState(store, w.room_id)) continue; // schon Mitglied (z. B. durch ensureGroup selbst)
    const state = await applyWelcome(store, authService, w.room_id, w);
    if (state) {
      await saveGroupState(store, w.room_id, state);
      joined++;
    }
  }
  return joined;
}

/** Wie `joinFromWelcomes`, aber nur für EINEN Raum (Vertrag Abschnitt 2: `GET …/mls/welcomes`, gebraucht von
 * `ensureGroup` direkt nach einem `409 epoch_conflict` in genau diesem Raum). */
async function joinFromWelcomesForRoom(
  store: DeviceStorage,
  api: E2EApi,
  authService: AuthenticationService,
  roomId: string,
): Promise<ClientState | undefined> {
  const welcomes = await api.getRoomWelcomes(roomId);
  for (const w of welcomes) {
    const state = await applyWelcome(store, authService, roomId, w);
    if (state) {
      await saveGroupState(store, roomId, state);
      return state;
    }
  }
  return undefined;
}

/** Gemeinsamer Kern von `joinFromWelcomes`/`joinFromWelcomesForRoom`: dekodiert das Welcome, findet das
 * passende eigene KeyPackage über dessen öffentlichen `KeyPackageRef` und tritt bei. `undefined`, wenn
 * dieses Welcome zu keinem lokal bekannten KeyPackage passt (kommt bei einem Weckruf für dieses Gerät
 * nicht vor, aber ein Fremdserver-Fehler soll trotzdem keine Exception auslösen). */
async function applyWelcome(store: DeviceStorage, authService: AuthenticationService, roomId: string, w: RoomWelcome): Promise<ClientState | undefined> {
  const wire = fromBase64Url(w.welcome);
  const decoded = decode(mlsMessageDecoder, wire);
  if (!decoded || decoded.wireformat !== wireformats.mls_welcome) {
    throw new E2EError("key_mismatch", `Welcome für ${roomId} ist nicht lesbar.`);
  }

  let own: { privName: string; pubName: string; privateKeyPackage: PrivateKeyPackage; publicPackage: KeyPackage } | undefined;
  for (const secretEntry of decoded.welcome.secrets) {
    own = await findOwnKeyPackageByRef(store, secretEntry.newMember);
    if (own) break;
  }
  if (!own) return undefined;

  const context = await makeContext(authService);
  const state = await joinGroup({ context, welcome: decoded.welcome, keyPackage: own.publicPackage, privateKeys: own.privateKeyPackage });

  // Das KeyPackage ist jetzt verbraucht (RFC 9420 §16.8: einmalig) — lokal entsprechend entfernen, damit es
  // nicht fälschlich noch einmal gefunden wird (S1 hat sonst keine Aufräumlogik für verbrauchte Namen).
  await store.deleteSecret(own.privName);
  await store.deleteSecret(own.pubName);
  return state;
}

/** Verschlüsselt `plaintextJSON` als MLS-Application-Nachricht für die Gruppe `roomId` (Vertrag Abschnitt 3:
 * `content = {"ciphertext":"<base64url>"}`). Die Gruppe muss lokal schon bestehen (`ensureGroup` zuvor). */
export async function encryptForGroup(store: DeviceStorage, authService: AuthenticationService, roomId: string, plaintextJSON: Uint8Array): Promise<MLSCiphertext> {
  const state = await loadGroupState(store, roomId);
  if (!state) throw new E2EError("storage", `Keine lokale Gruppe für ${roomId} (ensureGroup zuerst aufrufen).`);
  const context = await makeContext(authService);
  // Eine Kopie für createApplicationMessage: plaintextJSON gehört dem Aufrufer (sendEncrypted verschlüsselt
  // bei einem 409-Nachholen denselben Klartext ein zweites Mal), ts-mls/putSecret könnten ihn sonst leeren.
  const plaintextCopy = new Uint8Array(plaintextJSON);
  const { newState, message } = await createApplicationMessage({ context, state, message: plaintextCopy });
  await saveGroupState(store, roomId, newState);
  const ciphertext = toBase64Url(encode(mlsMessageEncoder, message));
  // Cache SOFORT, nicht erst beim (nie eintretenden) eigenen decrypt: der Sender kann seine eigene
  // Nachricht nie über processMessage lesen (Sender-Ratchet), siehe cachePlaintext-Kommentar.
  await cachePlaintext(store, ciphertext, plaintextJSON);
  return { ciphertext };
}

/** Entschlüsselt ein `chat.message.v1`/`chat.edit.v1`-Ereignis mit `enc="mls"` (Vertrag Abschnitt 3/5).
 * Liefert `{ok:false, reason}` statt eine Exception zu werfen (Vertrag Abschnitt 5: "verwirft der Client das
 * Ereignis nicht, sondern zeigt es mit sichtbarem Platzhalter an" — der Aufrufer braucht dafür einen Wert,
 * keinen Fehlerpfad). Deckt sowohl eine kaputte Hülle (kein lesbares MLSMessage) als auch eine
 * fehlgeschlagene AEAD-Prüfung ab (ts-mls wirft bei Letzterem `CryptoError`, siehe Testprotokoll). */
export async function decryptForGroup(store: DeviceStorage, authService: AuthenticationService, roomId: string, ciphertext: MLSCiphertext): Promise<DecryptResult> {
  // Vorrang: schon einmal gelesen (eigene gesendete Nachricht ODER ein zweiter Entschlüsselungsversuch
  // nach einem Neuladen) — siehe cachePlaintext-Kommentar: Forward Secrecy lässt ein zweites
  // processMessage auf demselben Ciphertext grundsätzlich fehlschlagen, das ist kein Manipulationsfall.
  const cached = await cachedPlaintext(store, ciphertext.ciphertext);
  if (cached) return { ok: true, plaintext: cached };

  const state = await loadGroupState(store, roomId);
  if (!state) return { ok: false, reason: "no_group" };
  let wire: Uint8Array;
  try {
    wire = fromBase64Url(ciphertext.ciphertext);
  } catch {
    return { ok: false, reason: "invalid_base64url" };
  }
  const decoded = decode(mlsMessageDecoder, wire);
  if (!decoded || decoded.wireformat !== wireformats.mls_private_message) return { ok: false, reason: "not_readable" };

  const context = await makeContext(authService);
  try {
    const result = await processMessage({ context, state, message: decoded });
    if (result.kind !== "applicationMessage") return { ok: false, reason: "not_application_message" };
    await saveGroupState(store, roomId, result.newState);
    // Für ein künftiges Neuladen cachen, BEVOR result.message durch putSecret geleert wird (siehe
    // cachePlaintext: der Cache bekommt eine eigene Kopie, der Rückgabewert hier bleibt unberührt).
    await cachePlaintext(store, ciphertext.ciphertext, result.message);
    return { ok: true, plaintext: result.message };
  } catch (e) {
    // AEAD-Prüfung fehlgeschlagen (falsches Chiffrat), falsche Epoche, kein passender privater Schlüssel
    // (Vertrag Abschnitt 5) — alles Varianten von "konnte nicht entschlüsselt werden", kein Absturz.
    return { ok: false, reason: e instanceof Error ? e.message : String(e) };
  }
}

/**
 * Wendet ein Ereignis `mls.commit.v1` auf den lokalen Gruppenzustand an (Vertrag Abschnitt 2: Commits
 * laufen in der normalen `seq`-Reihenfolge der Ereigniskette). Commits, die diese Instanz selbst erzeugt
 * hat und schon angewendet hat (die eigene `epoch` ist schon mindestens so hoch, wie der Commit sie
 * bringen würde), werden ohne Fehler übersprungen (Vertrag Auftrag Punkt 4: "eigene Commits überspringen,
 * die schon angewendet sind") — wichtig, weil `ensureGroup`/der Sende-Pfad den eigenen Commit sofort lokal
 * anwendet und ihn später noch einmal über die normale Ereigniskette zugestellt bekommt.
 */
export async function processCommitEvent(store: DeviceStorage, authService: AuthenticationService, roomId: string, event: MLSCommitEvent): Promise<ProcessCommitResult> {
  const state = await loadGroupState(store, roomId);
  if (!state) throw new E2EError("storage", `Kein Gruppenzustand für ${roomId}, kann Commit nicht anwenden (erst ensureGroup/joinFromWelcomes).`);

  const wire = fromBase64Url(event.content.commit);
  const decoded = decode(mlsMessageDecoder, wire);
  if (!decoded || decoded.wireformat !== wireformats.mls_private_message) {
    throw new E2EError("key_mismatch", `mls.commit.v1 (seq ${event.seq}) in ${roomId} ist nicht lesbar.`);
  }
  if (decoded.privateMessage.epoch < state.groupContext.epoch) {
    return {}; // eigener oder schon bekannter Commit einer vergangenen Epoche: nichts zu tun
  }

  const context = await makeContext(authService);
  const result = await processMessage({ context, state, message: decoded });
  if (result.kind !== "newState") throw new E2EError("key_mismatch", `mls.commit.v1 (seq ${event.seq}) in ${roomId} war keine neue Epoche.`);
  await saveGroupState(store, roomId, result.newState);
  return { acksMemberSeq: event.content.acks_member_seq };
}

/** Aktuelle Epoche der lokalen Gruppe, oder `undefined`, wenn es lokal keine gibt (für Diagnose/Tests). */
export async function currentEpoch(store: DeviceStorage, roomId: string): Promise<bigint | undefined> {
  const state = await loadGroupState(store, roomId);
  return state?.groupContext.epoch;
}

/** NUR für Tests (group.test.ts, "veraltete Epoche"): erzeugt einen Commit ohne Proposals (ein reiner
 * Selbst-Update, RFC 9420 erlaubt das jedem Mitglied jederzeit) und meldet ihn dem Server — simuliert eine
 * zweite, unabhängige Epochenänderung, wie sie in echt durch ein zweites Gerät desselben oder des anderen
 * Kontos entstehen würde (S6), ohne die dafür nötige Infrastruktur (Teil dieser Scheibe ist das nicht)
 * vorwegzunehmen. Kein Teil des öffentlichen `E2E`-Interface (index.ts exportiert diese Funktion nicht). */
export async function rotateOwnLeafForTests(store: DeviceStorage, api: E2EApi, authService: AuthenticationService, roomId: string): Promise<void> {
  const state = await loadGroupState(store, roomId);
  if (!state) throw new E2EError("storage", `Keine lokale Gruppe für ${roomId}.`);
  const context = await makeContext(authService);
  const { newState, commit } = await createCommit({ context, state, extraProposals: [] });
  await saveGroupState(store, roomId, newState);
  const commitWire = toBase64Url(encode(mlsMessageEncoder, commit));
  await api.sendMLSCommit(roomId, { epoch: Number(state.groupContext.epoch), commit: commitWire, welcomes: [] });
}

/**
 * Sendet eine Nachricht über `sendFn` (Vertrag Auftrag Punkt 5: "Hilfsfunktion, die bei 409 epoch_conflict
 * fehlende Commits nachholt… neu verschlüsselt und mit derselben txn_id erneut sendet"). `catchUp` liefert
 * der Aufrufer (die fehlenden `mls.commit.v1`-Ereignisse über die normale Ereigniskette abholen und mit
 * `processCommitEvent` anwenden ist Sache des Aufrufers, der die Ereigniskette schon kennt — diese Funktion
 * kennt nur die Gruppen-/Krypto-Schicht, keine Ereignisabholung). Nach `catchUp` wird `plaintextJSON` mit
 * dem jetzt aktuellen Gruppenzustand neu verschlüsselt und `sendFn` ein zweites Mal aufgerufen; ein zweiter
 * Konflikt gilt als endgültiger Fehler (kein unbegrenztes Wiederholen).
 */
export async function sendWithEpochRetry(
  store: DeviceStorage,
  authService: AuthenticationService,
  roomId: string,
  plaintextJSON: Uint8Array,
  sendFn: (ciphertext: MLSCiphertext) => Promise<void>,
  catchUp: () => Promise<void>,
): Promise<void> {
  const first = await encryptForGroup(store, authService, roomId, plaintextJSON);
  try {
    await sendFn(first);
    return;
  } catch (e) {
    if (!(e instanceof EpochConflictError)) throw e;
  }
  await catchUp();
  const second = await encryptForGroup(store, authService, roomId, plaintextJSON);
  await sendFn(second); // ein zweiter 409 ist hier ein endgültiger Fehler, kein weiteres Nachholen
}
