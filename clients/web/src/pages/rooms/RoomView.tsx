import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, ApiError, uploadFile, type RoomInfo, type User, type WireEvent } from "../../api";
import { Button, ErrorBox, errorText } from "../../components/ui";
import type { ConnState, Realtime } from "../../realtime";
import { RealtimeError } from "../../realtime";
import { canSend as canSendNow, checkFile, readyRefs, type Pending } from "../../attachments";
import { derive } from "../../timeline";
import { resolveMentions } from "../../mentions";
import { nextMark, type UnreadApi } from "../../unread";
import { isOnline, type Online } from "../../presence";
import { IconDirectMessage, IconLock, IconLockOpen, IconRoom } from "../../icons/Icons";
import type { E2E } from "../../e2e";
import { createInbox, sendEncrypted, MembershipNotHealedError, type Inbox } from "../../mlsRoom";
// `userIdFromUsername` kommt aus `./e2e/heal` statt `./e2e` (index.ts importiert ts-mls direkt, siehe
// mlsRoom.ts für die ausführliche Begründung der Bundle-Aufteilung) — RoomView wird nie dynamisch
// nachgeladen, aber jeder Import aus `./e2e` hier würde ts-mls trotzdem ins Startbundle ziehen.
import { userIdFromUsername, type MemberEvent } from "../../e2e/heal";
import { navigate } from "../../route";
import { joinWelcomes, onDeviceListChanged, onGroupsJoined } from "../../e2eDevice";
import { CallButton, Dot, EmptyState, newTxn, type StartCall, useSenderNames } from "./shared";
import { Composer } from "./Composer";
import { MessageView, OutgoingView, type Outgoing } from "./MessageView";
import { Members, LeaveRoomButton } from "./Members";

const PAGE = 50;

/** M2 S2 Vertrag Abschnitt 4 ("kein stilles Zurückfallen"): Senden in einem `mls_enabled`-Raum ohne
 * bereite eigene E2E-Sitzung (init() noch nicht fertig oder fehlgeschlagen) wird klar abgelehnt statt
 * versehentlich unverschlüsselt zu senden (das lehnt der Server ohnehin mit encryption_required ab,
 * aber der Client soll es gar nicht erst versuchen). */
/** Kurzer, nennbarer Grund für eine sonst allgemeine Fehlermeldung (Fehlercode der Verschlüsselung oder
 * die ersten Zeichen der Meldung) — damit ein Tester sagen kann, WAS nicht ging, statt nur „hat nicht geklappt“.
 * Enthält nie Nachrichteninhalt (die Fehler der Krypto-Schicht nennen nur Räume, Geräte, Epochen). */
function failReason(e: unknown): string {
  const code = typeof e === "object" && e !== null && "code" in e && typeof (e as { code: unknown }).code === "string" ? (e as { code: string }).code : "";
  const text = e instanceof Error ? e.message : String(e);
  const short = text.length > 80 ? text.slice(0, 80) + "…" : text;
  return code && !short.startsWith(code) ? `${code}: ${short}` : short || "unbekannter Fehler";
}

class E2EUnavailable extends Error {
  constructor() {
    super("Die Ende-zu-Ende-Verschlüsselung ist noch nicht bereit. Bitte kurz warten und erneut versuchen.");
  }
}

/** Hinweistext für das offene Schloss. Der Anfang "Nicht Ende-zu-Ende verschlüsselt" bleibt wörtlich (die
 * Playwright-Tests raeume/konten/zuletzt-ton suchen danach). */
function clearNoteText(kind: RoomInfo["kind"]): string {
  const who = kind === "dm" ? "diese Unterhaltung" : "diese Nachrichten";
  return `Nicht Ende-zu-Ende verschlüsselt: Der Betreiber dieses Servers kann ${who} technisch lesen.`;
}

export function RoomView({
  roomId,
  user,
  rt,
  conn,
  unread,
  online,
  onCall,
  callBusy,
  e2e,
  paired = true,
}: {
  roomId: string;
  user: User;
  rt: Realtime;
  conn: ConnState;
  unread: UnreadApi;
  online: Online;
  onCall?: StartCall;
  callBusy: boolean;
  e2e: E2E | null;
  /** M2 S6 Vertrag Abschnitt 8: ist dieses Gerät (noch) nicht gekoppelt (`false`), zeigt ein verschlüsselter
   * Raum statt des Eingabefelds denselben Hinweis wie der globale Balken (kein „Senden hat nicht
   * geklappt“). `null`/`undefined` (noch keine Aussage) oder `true` ändern nichts am bisherigen Verhalten.
   * Optional mit Default `true` (nur App.tsx reicht ihn echt durch; bestehende Tests brauchen ihn nicht). */
  paired?: boolean | null;
}) {
  const [room, setRoom] = useState<RoomInfo | null>(null);
  const [missing, setMissing] = useState<string | null>(null);
  const [evs, setEvs] = useState<WireEvent[]>([]);
  const [openThread, setOpenThread] = useState<string | null>(null);
  const [out, setOut] = useState<Outgoing[]>([]);
  const [text, setText] = useState("");
  const [replyText, setReplyText] = useState("");
  // Dateien, die für die nächste Nachricht (Hauptfeld) bereitliegen; im Faden gibt es in M1 keine Anhänge.
  const [files, setFiles] = useState<Pending[]>([]);
  const [older, setOlder] = useState(false);
  const [loadingOlder, setLoadingOlder] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [ended, setEnded] = useState<string | null>(null);
  // M2 S3 Auftrag Punkt 4: dezente Systemzeilen für room.member.v1 ("X wurde hinzugefügt/entfernt/ist
  // ausgetreten"), getrennt von `evs` (timeline.ts bleibt rein, kennt room.member.v1 nicht — die Inbox
  // filtert es schon heraus, bevor es hierhin kommt, siehe mlsRoom.ts createInbox). Beim Rendern mit
  // `view.main` nach `seq` zusammengeführt.
  const [sysNotes, setSysNotes] = useState<{ seq: number; text: string }[]>([]);
  // M2 S3 Abschnitt 3 (Mismatch-Prüfung): sichtbarer Warnbalken, sobald ein Commit eine Entfernung
  // behauptet, die laut der lokalen Gruppe nicht zutrifft. Bleibt gesetzt, bis der Raum gewechselt wird
  // (kein automatisches Zurücksetzen — ein einmal aufgetretener Mismatch ist weiterhin meldenswert).
  const [mismatch, setMismatch] = useState(false);
  // M2 S3 Abschnitt 4: Mitglied laut room_members, aber (noch) ohne Gerät in der lokalen MLS-Gruppe.
  const [noDevice, setNoDevice] = useState(false);
  const view = useMemo(() => derive(evs), [evs]);
  // Systemzeilen (room.member.v1) zusammen mit den Nachrichten in seq-Reihenfolge; dezent wie der
  // bestehende "Raum angelegt."-Hinweis (timeline.ts), aber aus einer anderen Quelle (Auftrag Punkt 4:
  // "nicht als Nachricht anzeigen" betrifft nur die Herkunft, die Anzeigeform bleibt dieselbe). Dieser
  // Hook muss VOR jedem early return stehen (Regel der Reihenfolge von Hooks) — `view.main` ist dafür
  // schon vor den returns verfügbar.
  type MainItem = (typeof view.main)[number];
  const seqOf = (it: MainItem): number => (it.kind === "system" ? it.seq : it.msg.root.seq);
  const mainWithSysNotes: MainItem[] = useMemo(() => [...view.main, ...sysNotes.map((n) => ({ kind: "system" as const, text: n.text, seq: n.seq }))].sort((a, b) => seqOf(a) - seqOf(b)), [view.main, sysNotes]);
  const senderInfo = useSenderNames(roomId);
  const nameFor = senderInfo.name;
  const bottom = useRef<HTMLDivElement>(null);
  const seen = useRef(new Set<number>());
  // M2 S2: rohe seq, die schon einmal der Inbox übergeben wurden (auch mls.commit.v1, das nie in `seen`
  // landet, weil es nie angezeigt wird) — verhindert, dass ein nach Wiederverbindung erneut geliefertes
  // Commit-Ereignis processCommit ein zweites Mal aufruft (unschädlich, aber unnötige Arbeit).
  const rawSeen = useRef(new Set<number>());
  // Höchste rohe seq, die diese Ansicht je gesehen hat (auch mls.commit.v1) — Ausgangspunkt für
  // sendEncrypted/catchUp (Vertrag Auftrag Punkt 5: "fehlende Commits über die normale Ereigniskette
  // abholen"), unabhängig davon, was gerade angezeigt wird.
  const maxRawSeq = useRef(0);

  // M2 S2: In einem mls_enabled-Raum läuft jedes eingehende Ereignis zuerst durch die Inbox
  // (mlsRoom.ts) — sie wendet mls.commit.v1 an (nicht anzeigen) und entschlüsselt chat.*; eine neue
  // Inbox je Raum/e2e-Wechsel (sonst würde processCommit auf dem falschen Gruppenzustand laufen).
  const inbox = useRef<Inbox | null>(null);
  // `room` ändert sich erst nach dem Laden; addMany/add brauchen den aktuellen Wert auch aus Closures,
  // die vor diesem Render entstanden sind (Realtime-Handler), darum ein Ref statt direkt `room?.mls_enabled`.
  const mlsEnabledRef = useRef(false);
  // Tritt dieses Gerät einer Gruppe bei, während ein verschlüsselter Raum schon offen ist (Welcome kam
  // nach dem Öffnen), wird der Raum neu geladen: neue Inbox, erste Seite erneut entschlüsseln,
  // "kein Gerät" neu prüfen. Ohne das blieb die Ansicht bis zum Neuladen der Seite unlesbar.
  const [joinTick, setJoinTick] = useState(0);
  useEffect(() => onGroupsJoined(() => mlsEnabledRef.current && setJoinTick((t) => t + 1)), []);
  // M2 S6 Vertrag Abschnitt 5 ("Auslöser: e2e.device_list_changed … healRoom für jede betroffene Gruppe"):
  // NUR der gerade offene verschlüsselte Raum heilt sofort (andere Räume beim nächsten Öffnen/Senden, wie
  // im Vertrag vorgesehen). `healRoom` selbst prüft intern gegen die aktuellen Blätter/Listen — ein Aufruf
  // für ein Konto, das diese Gruppe gar nicht betrifft, findet dort nichts zu tun (kein unnötiger Commit).
  useEffect(
    () =>
      onDeviceListChanged(() => {
        const e2eForHeal = e2eRef.current;
        if (!e2eForHeal || !mlsEnabledRef.current) return;
        void e2eForHeal
          .healRoom(roomId, inbox.current?.memberEvents() ?? [], catchUpRef.current)
          .catch((err: unknown) => console.warn("healRoom (e2e.device_list_changed) fehlgeschlagen:", err));
      }),
    [roomId],
  );
  // Die E2E-Sitzung wird oft erst NACH dem Laden des Raums bereit (seit dem Umbinden des Geräts an die
  // Sitzung ein Netzwerk-Umlauf später). Der Haupteffekt liest sie deshalb über ein Ref und lädt nur in
  // einem VERSCHLÜSSELTEN Raum neu, wenn sie dazukommt — vorher leerte er auch Klartext-Räume einmal
  // komplett (sichtbares Flackern, Fund in Test T4).
  const e2eRef = useRef(e2e);
  e2eRef.current = e2e;
  const [e2eTick, setE2eTick] = useState(0);
  useEffect(() => {
    if (e2e && mlsEnabledRef.current) setE2eTick((t) => t + 1);
  }, [e2e]);

  /** M2 S3 Abschnitt 4: Prüft, ob das eigene Konto laut der lokalen MLS-Gruppe mit mindestens einem
   * Gerät Mitglied ist — fehlt es (Konto gerade erst hinzugefügt, eigenes Gerät noch nicht per `Add`-Commit
   * aufgenommen), zeigt RoomView "Du kannst diesen Raum noch nicht lesen (kein Gerät)" statt des Composers. */
  const checkNoDevice = useCallback(
    async (e2eForCheck: E2E, rid: string) => {
      const members = await e2eForCheck.groupMemberUserIds(rid).catch(() => null);
      if (members) setNoDevice(!members.includes(user.id));
    },
    [user.id],
  );

  /** M2 S3 Auftrag Punkt 4: `onMember` einer neuen Inbox — Systemzeile anhängen und sofort heilen
   * (`e2e.healRoom`), ohne auf den nächsten Sendeversuch zu warten (ein reiner Leser ohne eigenes
   * `sendEncrypted` würde sonst nie heilen). `onMismatch` setzt den Warnbalken (Abschnitt 3). */
  const inboxOptions = useCallback(
    (e2eForInbox: E2E, rid: string) => ({
      onMember: (ev: MemberEvent, sender: string) => {
        // Austritt (POST …/leave, Vertrag Abschnitt 5) und Entfernung durch den Besitzer schreiben
        // beides room.member.v1 removed — unterscheidbar nur daran, WER das Ereignis geschrieben hat
        // (Backend changeMemberTx/Leave: der Handelnde ist der sender): beim Austritt ist der Betroffene
        // selbst der sender.
        const wasSelfLeave = ev.change === "removed" && userIdFromUsername(rid, ev.username) === sender;
        const text = ev.change === "added" ? `${ev.username} wurde hinzugefügt.` : wasSelfLeave ? `${ev.username} ist ausgetreten.` : `${ev.username} wurde entfernt.`;
        setSysNotes((cur) => [...cur, { seq: ev.seq, text }]);
        void e2eForInbox
          .healRoom(rid, inbox.current?.memberEvents() ?? [ev], catchUpRef.current)
          .catch((err: unknown) => console.warn("healRoom (onMember) fehlgeschlagen:", err))
          .finally(() => void checkNoDevice(e2eForInbox, rid));
      },
      onMismatch: () => setMismatch(true),
    }),
    [checkNoDevice],
  );
  // `catchUp` selbst ist unten definiert (braucht addMany) — ein Ref löst die Zirkularität, `onMember`
  // oben kann vor der Definition von `catchUp` schon existieren.
  const catchUpRef = useRef<() => Promise<void>>(async () => {});

  // Nachträgliches Bereitwerden von `e2e` (die Sitzung war beim Öffnen des Raums noch nicht fertig): legt
  // dann eine Inbox an, falls der Haupteffekt unten (läuft bei jedem roomId-Wechsel) noch keine für diesen
  // Raum angelegt hat. WICHTIG: erzeugt NIE eine zweite Inbox für denselben `roomId` — sonst würde das
  // `setRoom(r)` im Haupteffekt (derselbe Tick, derselbe `roomId`) hier eine FRISCHE, LEERE Inbox über die
  // schon gefüllte (room.member.v1 der ersten Seite) legen und `memberEvents()` verliert sie wieder.
  const inboxRoomId = useRef<string | null>(null);
  useEffect(() => {
    mlsEnabledRef.current = room?.mls_enabled ?? false;
    if (inboxRoomId.current === roomId) return; // für diesen Raum schon angelegt (Haupteffekt oder dieser Effekt selbst)
    if (!e2e || !room?.mls_enabled) return;
    inboxRoomId.current = roomId;
    inbox.current = createInbox(e2e, roomId, inboxOptions(e2e, roomId));
  }, [e2e, roomId, room, inboxOptions]);

  /** Nimmt rohe Ereignisse einer Seite/eines Live-Pushs an: in einem mls_enabled-Raum zuerst durch die
   * Inbox (seq-Reihenfolge, `await`), sonst direkt. Mehrfach ankommende seq werden ignoriert, auch
   * mls.commit.v1 (das sonst nie in `seen` landet, weil es nie angezeigt wird). */
  const addMany = useCallback(async (list: readonly WireEvent[]) => {
    const fresh = list.filter((e) => !rawSeen.current.has(e.seq));
    if (fresh.length === 0) return;
    for (const e of fresh) {
      rawSeen.current.add(e.seq);
      if (e.seq > maxRawSeq.current) maxRawSeq.current = e.seq;
    }
    const out = mlsEnabledRef.current && inbox.current ? await inbox.current.push(fresh) : fresh;
    setEvs((cur) => {
      const extra = out.filter((e) => !seen.current.has(e.seq));
      for (const e of extra) seen.current.add(e.seq);
      return extra.length > 0 ? [...cur, ...extra] : cur;
    });
  }, []);
  const add = useCallback(
    (e: WireEvent) => {
      void addMany([e]);
    },
    [addMany],
  );

  useEffect(() => {
    let off = () => {};
    let alive = true;
    seen.current = new Set();
    rawSeen.current = new Set();
    setEvs([]);
    setOpenThread(null);
    setOut([]);
    setMissing(null);
    setEnded(null);
    setSysNotes([]);
    setMismatch(false);
    setNoDevice(false);
    inboxRoomId.current = null;
    (async () => {
      try {
        const list = (await api.rooms()).rooms;
        const r = list.find((x) => x.room_id === roomId);
        if (!alive) return;
        if (!r) {
          setMissing("Diesen Raum gibt es nicht, oder du darfst ihn nicht sehen.");
          return;
        }
        setRoom(r);
        // M2 S2: Die Inbox für diesen Raum muss VOR der ersten Seite stehen (sonst würde addMany unten
        // noch mit dem alten Raum/e2e-Stand laufen) — mlsEnabledRef/inbox hängen an einem eigenen Effekt
        // über [e2e, roomId, room], der mit setRoom oben synchron im selben Tick nachzieht.
        mlsEnabledRef.current = r.mls_enabled;
        const e2e = e2eRef.current;
        if (e2e && r.mls_enabled) {
          // Welcome dieses Raums ggf. noch nicht abgeholt (Weckruf verpasst oder noch unterwegs): vor der
          // ersten Seite selbst abholen, sonst wäre der Raum bis zum Neuladen unlesbar.
          await joinWelcomes(e2e, "Raum geöffnet", false);
          if (!alive) return;
          inbox.current = createInbox(e2e, roomId, inboxOptions(e2e, roomId));
          inboxRoomId.current = roomId; // verhindert, dass der separate e2e-Bereitwerden-Effekt sie gleich wieder ersetzt
          // M2 S3 Abschnitt 4 (Mitglied ohne Gerät) gilt nur für private Räume mit Mitgliederwechsel, NICHT
          // für eine DM (S2): deren MLS-Gruppe entsteht erst LAZY beim ersten `ensureGroup`/Senden, nicht
          // bei der Anlage — vorher liefert `groupMemberUserIds` leer, `checkNoDevice` würde fälschlich
          // "kein Gerät" zeigen und die erste Nachricht blockieren (Regressionsfund im Browser-Test).
          if (r.kind !== "dm") void checkNoDevice(e2e, roomId);
        } else {
          inbox.current = null;
          // `inboxRoomId.current` bleibt unverändert: Ist `e2e` noch nicht bereit, aber der Raum
          // mls_enabled, soll der separate Effekt unten die Inbox nachträglich anlegen können, sobald
          // `e2e` fertig wird — dafür darf dieser Raum hier noch nicht als "schon erledigt" markiert sein.
        }
        const first = await api.eventsBefore(roomId, 0, PAGE);
        if (!alive) return;
        await addMany(first.events);
        if (!alive) return;
        setOlder((first.events[0]?.seq ?? 1) > 1);
        off = rt.subscribe(roomId, first.last_seq, {
          event: (e) => alive && add(e),
          ahead: () => alive && setError("Der Server hat weniger Verlauf als du. Bitte lade die Seite neu."),
          ended: (reason) => alive && setEnded(reason === "forbidden" ? "Du bist in diesem Raum nicht mehr Mitglied." : "Der Raum ist nicht mehr verfügbar."),
        });
      } catch (e) {
        if (alive) setMissing(errorText(e));
      }
    })();
    return () => {
      alive = false;
      off();
    };
  }, [roomId, rt, add, addMany, inboxOptions, checkNoDevice, joinTick, e2eTick]);

  useEffect(() => {
    bottom.current?.scrollIntoView?.({ block: "end" });
  }, [evs.length, out.length]);

  // Lesemarke: Ist der Raum sichtbar und gibt es Neueres, als gemeldet wurde, wird gemeldet (die Marke steigt nur).
  // Sichtbar heißt: Tab im Vordergrund. Ein Raum im Hintergrund-Tab wird nicht als gelesen gemeldet.
  const maxSeq = evs.reduce((m, e) => Math.max(m, e.seq), 0);
  const marked = useRef(0);
  const [visible, setVisible] = useState(() => document.visibilityState !== "hidden");
  useEffect(() => {
    const f = () => setVisible(document.visibilityState !== "hidden");
    document.addEventListener("visibilitychange", f);
    return () => document.removeEventListener("visibilitychange", f);
  }, []);
  useEffect(() => {
    marked.current = 0;
  }, [roomId]);
  useEffect(() => {
    const seq = nextMark(maxSeq, marked.current, visible && !missing && room !== null);
    if (seq === null) return;
    marked.current = seq;
    unread.clear(roomId);
    api.markRead(roomId, seq).catch(() => {
      marked.current = 0; // beim nächsten Ereignis oder Sichtbarwerden erneut versuchen
    });
  }, [maxSeq, visible, roomId, missing, room, unread]);

  async function loadOlder() {
    const first = evs.reduce((m, e) => Math.min(m, e.seq), Infinity);
    if (!Number.isFinite(first)) return;
    setLoadingOlder(true);
    try {
      const r = await api.eventsBefore(roomId, first, PAGE);
      const fresh = r.events.filter((e) => !rawSeen.current.has(e.seq));
      for (const e of fresh) rawSeen.current.add(e.seq);
      // M2 S2: ältere Seiten laufen genauso durch die Inbox wie die erste (Commits einer vergangenen
      // Epoche anwenden, alte Nachrichten mit dem damaligen Schlüssel entschlüsseln).
      const out = mlsEnabledRef.current && inbox.current ? await inbox.current.push(fresh) : fresh;
      setEvs((cur) => {
        const have = new Set(cur.map((x) => x.seq));
        const extra = out.filter((e) => !have.has(e.seq));
        for (const e of extra) seen.current.add(e.seq);
        return [...extra, ...cur];
      });
      setOlder((r.events[0]?.seq ?? 1) > 1);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setLoadingOlder(false);
    }
  }

  /** M2 S2: Holt fehlende `mls.commit.v1` über die normale Ereigniskette (seit der höchsten bisher
   * gesehenen rohen Position) und wendet sie an — Grundlage für `sendEncrypted`s 409-Nachholen (Vertrag
   * Auftrag Punkt 5), ohne auf den nächsten Live-Push zu warten. */
  const catchUp = useCallback(async () => {
    const r = await api.eventsAfter(roomId, maxRawSeq.current, 100);
    await addMany(r.events);
  }, [roomId, addMany]);
  useEffect(() => {
    catchUpRef.current = catchUp;
  }, [catchUp]);

  async function deliver(o: Outgoing) {
    try {
      const content: Record<string, unknown> = o.thread ? { body: o.body, thread_root: o.thread } : { body: o.body };
      if (o.mentions && o.mentions.length > 0) content.mentions = o.mentions;
      if (o.attachments && o.attachments.length > 0) content.attachments = o.attachments;
      if (room?.mls_enabled) {
        // Vertrag M2 S2 Abschnitt 4: "kein stilles Zurückfallen" — ohne bereite eigene E2E-Sitzung wird
        // NICHT klartextweise gesendet, sondern klar abgelehnt (Auftrag Punkt 3).
        if (!e2e) throw new E2EUnavailable();
        // DM (genau zwei Mitglieder, S2): peerUserId steuert ensureGroup. Ein privater Raum mit mehr
        // Mitgliedern (M2 S3) hat keinen einzelnen Peer — die Gruppe besteht schon über foundGroup/addMembers.
        const peerUserId = room.kind === "dm" ? room.peer?.id : undefined;
        if (room.kind === "dm" && !peerUserId) throw new E2EUnavailable();
        await sendEncrypted({
          e2e,
          roomId,
          peerUserId,
          type: "chat.message.v1",
          plaintext: content,
          txn: o.txn,
          sendWire: async (c, txn, type, enc) => {
            const ack = await rt.send(roomId, c, txn, type, enc);
            add(ack.event);
            return ack.event; // M2 S5 Vertrag Abschnitt 3.1: event_id erst jetzt bekannt, Grundlage des Sicherungs-Hooks
          },
          catchUp,
          memberEvents: inbox.current?.memberEvents(),
        });
      } else {
        const ack = await rt.send(roomId, content, o.txn);
        add(ack.event); // falls der Kanal es noch nicht geliefert hat; doppelte Positionen werden ignoriert
      }
      setOut((cur) => cur.filter((x) => x.txn !== o.txn));
    } catch (e) {
      const msg = e instanceof RealtimeError ? e.message : e instanceof E2EUnavailable ? e.message : e instanceof MembershipNotHealedError ? "Senden nicht möglich, bis die Mitgliederliste abgeglichen ist." : `Senden hat nicht geklappt (${failReason(e)}).`;
      console.warn("Senden fehlgeschlagen:", e);
      setOut((cur) => cur.map((x) => (x.txn === o.txn ? { ...x, state: "failed", error: msg } : x)));
    }
  }

  // Aus der Liste gewählte Personen (Benutzername → Kennung); zählen nur, solange der Name im Text steht.
  const picked = useRef(new Map<string, string>());

  async function submit(thread?: string) {
    const body = thread ? replyText : text;
    const refs = thread ? [] : readyRefs(files);
    if (thread ? !body.trim() : !canSendNow(body, files)) return;
    if (thread) setReplyText("");
    else {
      setText("");
      setFiles([]);
    }
    // Namen mit @ im Text zu Kennungen auflösen. Die Abfrage bleibt auf die Leser dieses Raums beschränkt.
    // Vertrag M2 S2 Abschnitt 3: "keine serverseitig geprüften und gezählten Erwähnungen" in mls_enabled.
    const mentions = !room?.mls_enabled && body.includes("@") ? await resolveMentions(body, picked.current, async (q) => (await api.users(q, roomId)).users) : [];
    picked.current = new Map();
    const o: Outgoing = { txn: newTxn(), body, thread, mentions, attachments: refs, state: "sending" };
    setOut((cur) => [...cur, o]);
    void deliver(o);
  }

  // Laufende Uploads (zum Abbrechen), je lokaler Kennung.
  const uploads = useRef(new Map<string, AbortController>());
  useEffect(() => {
    const m = uploads.current;
    return () => {
      m.forEach((c) => c.abort()); // Raum gewechselt: nichts weiter hochladen
      m.clear();
    };
  }, [roomId]);
  useEffect(() => {
    setFiles([]);
  }, [roomId]);

  /** Nimmt gewählte, hineingezogene oder eingefügte Dateien an und lädt sie sofort hoch. */
  function addFiles(list: FileList | File[]) {
    const picked = Array.from(list);
    let count = files.length;
    const problems: string[] = [];
    for (const f of picked) {
      const why = checkFile(f, count);
      if (why) {
        problems.push(why);
        continue;
      }
      count++;
      const lid = newTxn();
      const ctl = new AbortController();
      uploads.current.set(lid, ctl);
      setFiles((cur) => [...cur, { localId: lid, name: f.name, size: f.size, progress: 0, state: "uploading" }]);
      uploadFile(roomId, f, (p) => setFiles((cur) => cur.map((x) => (x.localId === lid ? { ...x, progress: p } : x))), ctl.signal)
        .then((r) => setFiles((cur) => cur.map((x) => (x.localId === lid ? { ...x, state: "ready", progress: 1, ref: r } : x))))
        .catch((e) => {
          if (e instanceof ApiError && e.code === "aborted") return;
          setFiles((cur) => cur.map((x) => (x.localId === lid ? { ...x, state: "failed", error: errorText(e) } : x)));
        })
        .finally(() => uploads.current.delete(lid));
    }
    setError(problems.length > 0 ? problems.join(" ") : null);
  }

  /** Nimmt eine Datei wieder weg; eine schon hochgeladene wird auch auf dem Server entfernt. */
  function dropFile(lid: string) {
    const f = files.find((x) => x.localId === lid);
    uploads.current.get(lid)?.abort();
    setFiles((cur) => cur.filter((x) => x.localId !== lid));
    if (f?.ref) void api.deleteAttachment(f.ref.id).catch(() => undefined); // sonst räumt der Server nach einer Stunde auf
  }

  function retry(o: Outgoing) {
    const again: Outgoing = { ...o, state: "sending", error: undefined };
    setOut((cur) => cur.map((x) => (x.txn === o.txn ? again : x)));
    void deliver(again); // dieselbe txn_id: Kam die erste Sendung an, entsteht trotzdem nur ein Ereignis
  }

  /** Bearbeiten und Löschen sind Ereignisse; der Server prüft die Berechtigung. */
  async function change(type: "chat.edit.v1" | "chat.delete.v1", target: string, body?: string): Promise<string | null> {
    try {
      if (room?.mls_enabled) {
        // Vertrag M2 S2 Abschnitt 3: "target bleibt im Klartext der Hülle" — nicht Teil des Chiffrats,
        // darum ein eigenes Argument von sendEncrypted statt im plaintext-Objekt.
        if (!e2e) throw new E2EUnavailable();
        const peerUserId = room.kind === "dm" ? room.peer?.id : undefined;
        if (room.kind === "dm" && !peerUserId) throw new E2EUnavailable();
        // M2 S5 Vertrag Abschnitt 3.1/3.3: Für eine Bearbeitung braucht der Sicherungs-Hook die Metadaten
        // DER URSPRUNGSNACHRICHT (sender/thread_root/ts/Anhänge) — der Sender kann seine eigene Nachricht
        // nie über e2e.decrypt lesen, aber `view.byId` kennt sie aus der lokalen Verlaufsansicht (die
        // eigene, schon gesendete Nachricht steht dort wie jede andere). Ohne Treffer (sehr alte, nicht
        // geladene Nachricht) bleibt rootMeta undefined — sendEncrypted sichert dann einfach nicht.
        const rootMsg = type === "chat.edit.v1" ? view.byId.get(target) : undefined;
        await sendEncrypted({
          e2e,
          roomId,
          peerUserId,
          type,
          plaintext: type === "chat.edit.v1" ? { body: body ?? "" } : {},
          target,
          txn: newTxn(),
          sendWire: async (c, txn, t, enc) => {
            const ack = await rt.send(roomId, { ciphertext: c.ciphertext, target: c.target }, txn, t, enc);
            add(ack.event);
            return ack.event;
          },
          catchUp,
          memberEvents: inbox.current?.memberEvents(),
          rootMeta: rootMsg ? { sender: rootMsg.root.sender, threadRoot: rootMsg.threadRoot, ts: rootMsg.root.ts, attachments: rootMsg.attachments } : undefined,
        });
      } else {
        const content: Record<string, unknown> = type === "chat.edit.v1" ? { target, body: body ?? "" } : { target };
        const ack = await rt.send(roomId, content, newTxn(), type);
        add(ack.event);
      }
      return null;
    } catch (e) {
      console.warn("Ändern fehlgeschlagen:", e);
      return e instanceof RealtimeError ? e.message : e instanceof E2EUnavailable ? e.message : e instanceof MembershipNotHealedError ? "Senden nicht möglich, bis die Mitgliederliste abgeglichen ist." : `Das hat nicht geklappt (${failReason(e)}).`;
    }
  }

  if (missing)
    return (
      <section className="card">
        <h1>Raum nicht verfügbar</h1>
        <p>{missing}</p>
        <p>
          <a href="#/">Zur Übersicht</a>
        </p>
      </section>
    );
  if (!room)
    return (
      <section className="card">
        <p>Lade …</p>
      </section>
    );
  // M2 S3 Auftrag Punkt 4: Sendesperre, wenn ein noch unquittiertes room.member.v1 bekannt ist (reicht als
  // Vorab-Hinweis im Composer — sendEncrypted selbst entscheidet mit genauer Prüfung gegen die lokale
  // Gruppe, dieser Hinweis kann also auch zu früh oder vorsorglich erscheinen, nie falsch "alles gut").
  const canSend = room.capabilities["room.send"] && !ended;
  const threadRoot = openThread ? (view.byId.get(openThread) ?? null) : null;

  const title = room.kind === "dm" ? (room.peer?.display_name ?? room.name) : room.name;
  return (
    <section className="room">
      <div className="head">
        <h1>
          <span className="ic">{room.kind === "dm" ? <IconDirectMessage aria-hidden="true" size={18} /> : <IconRoom aria-hidden="true" size={18} />}</span> {title}
        </h1>
        {room.kind === "dm" ? (
          <span className="hint">
            Direktnachricht{room.peer ? " · " + room.peer.id : ""} · {room.peer && <Dot online={isOnline(online, room.peer.username)} />}
            {room.peer && isOnline(online, room.peer.username) ? "online" : "offline"}
          </span>
        ) : (
          <span className="hint">{room.visibility === "private" ? "privat" : "offen"}</span>
        )}
        <span className="sp" />
        {/* M2 S2: In einer verschlüsselten DM (mls_enabled) ein GESCHLOSSENES Schloss mit eigenem Label;
            sonst wie bisher das offene Schloss mit dem Hinweis, dass der Betreiber mitlesen kann
            (Wortlaut unverändert für Räume/Klartext-DMs, Vertrag Abschnitt 4: "sichtbar … ein Gerät fehlt"
            gilt hier allgemein für jede nicht verschlüsselte Unterhaltung). */}
        {room.mls_enabled ? (
          <span className="e2e-note" role="img" aria-label="Ende-zu-Ende verschlüsselt" title="Ende-zu-Ende verschlüsselt: Nur du und die Gegenseite können diese Nachrichten lesen.">
            <IconLock aria-hidden="true" size={15} />
          </span>
        ) : (
          <span
            className="e2e-note"
            role="img"
            aria-label={clearNoteText(room.kind)}
            title={clearNoteText(room.kind)}
          >
            <IconLockOpen aria-hidden="true" size={15} />
          </span>
        )}
        {room.kind === "dm" && room.peer && <CallButton username={room.peer.username} displayName={room.peer.display_name || room.peer.username} me={user.username} onCall={onCall} busy={callBusy} />}
        {conn !== "online" && (
          <span className="badge warn" role="status">
            {conn === "connecting" ? "Verbinde …" : "Keine Verbindung, wird erneut versucht"}
          </span>
        )}
      </div>
      <ErrorBox error={error} />
      {ended && (
        <p className="error-box" role="alert">
          {ended}
        </p>
      )}
      {/* M2 S3 Abschnitt 3 (Mismatch-Prüfung): sichtbarer Warnbalken, kein stilles Weiterlaufen. */}
      {mismatch && (
        <p className="error-box" role="alert">
          Mitgliederliste und Verschlüsselung stimmen nicht überein.
        </p>
      )}
      {room.capabilities["room.manage"] && room.visibility === "private" && room.kind !== "dm" && (
        <Members roomId={roomId} mlsEnabled={room.mls_enabled} e2e={e2e} catchUp={catchUp} getMemberEvents={() => inbox.current?.memberEvents() ?? []} />
      )}
      {room.visibility === "private" && room.kind !== "dm" && <LeaveRoomButton roomId={roomId} onLeft={() => navigate("/")} />}
      <div className="room-body">
        <div className="main-col">
          <div className="log" role="log" aria-label="Nachrichten" aria-live="polite">
            {older && (
              <Button onClick={() => void loadOlder()} busy={loadingOlder}>
                Ältere Nachrichten laden
              </Button>
            )}
            {!older && view.main.length === 0 && out.filter((o) => !o.thread).length === 0 && (
              <EmptyState icon="send" title="Noch keine Nachrichten" text="Hier ist es still. Schreib die erste Nachricht in diesem Raum." />
            )}
            {mainWithSysNotes.map((it) =>
              it.kind === "system" ? (
                <p key={"s" + it.seq} className="sys" data-seq={it.seq}>
                  {it.text}
                </p>
              ) : (
                <MessageView key={it.msg.root.seq} msg={it.msg} me={user.username} nameFor={nameFor} senderIsAgent={senderInfo.isAgent} agentOwner={senderInfo.agentOwner} change={change} onThread={() => setOpenThread(it.msg.root.event_id)} />
              ),
            )}
            {out
              .filter((o) => !o.thread)
              .map((o) => (
                <OutgoingView key={o.txn} o={o} retry={retry} />
              ))}
            <div ref={bottom} />
          </div>
          {/* M2 S3 Abschnitt 4: Mitglied laut room_members, aber ohne eigenes Gerät (noch) nicht in der
              lokalen MLS-Gruppe — kann nichts entschlüsseln/senden, bis ein anderes Gerät heilt.
              M2 S6 Abschnitt 8: DIESES Gerät ist (noch) nicht gekoppelt — derselbe Hinweis wie der globale
              Balken, statt des Eingabefelds (kein „Senden hat nicht geklappt“, der Composer kommt gar
              nicht erst zum Versuch). */}
          {room.mls_enabled && paired === false ? (
            <p className="hint">Dieses Gerät ist noch nicht gekoppelt – verschlüsselte Unterhaltungen sind hier nicht lesbar.</p>
          ) : noDevice ? (
            <p className="hint">Du kannst diesen Raum noch nicht lesen (kein Gerät).</p>
          ) : canSend ? (
            // Sicherheitsreview Befund C2: In mls_enabled-Räumen (verschlüsselt) gibt es noch keine
            // verschlüsselten Anhänge — onFiles/files bewusst undefined (kein Anhang-Knopf, kein
            // Drop/Paste-Upload), attachmentsDisabledHint zeigt stattdessen nur einen Text an.
            <Composer
              label="Nachricht schreiben"
              boxId="msg"
              boxLabel="Nachricht"
              value={text}
              onChange={setText}
              onSend={() => void submit()}
              roomId={roomId}
              onPick={(p) => picked.current.set(p.username, p.id)}
              files={room.mls_enabled ? undefined : files}
              onFiles={room.mls_enabled ? undefined : addFiles}
              onDropFile={room.mls_enabled ? undefined : dropFile}
              mentionsEnabled={!room.mls_enabled}
              attachmentsDisabledHint={room.mls_enabled ? "In verschlüsselten Räumen sind Anhänge noch nicht möglich." : undefined}
            />
          ) : (
            <p className="hint">{ended ? "" : "In diesem Raum darfst du nicht schreiben."}</p>
          )}
        </div>
        {threadRoot && (
          <aside className="thread" aria-label="Faden">
            <header>
              <h2>Faden</h2>
              <button type="button" className="linklike" onClick={() => setOpenThread(null)}>
                Faden schließen
              </button>
            </header>
            <MessageView msg={threadRoot} me={user.username} nameFor={nameFor} senderIsAgent={senderInfo.isAgent} agentOwner={senderInfo.agentOwner} change={change} onThread={undefined} inThread />
            <div className="replies" role="log" aria-label="Antworten">
              {(view.threads.get(threadRoot.root.event_id) ?? []).map((m) => (
                <MessageView key={m.root.seq} msg={m} me={user.username} nameFor={nameFor} senderIsAgent={senderInfo.isAgent} agentOwner={senderInfo.agentOwner} change={change} onThread={undefined} inThread />
              ))}
              {out
                .filter((o) => o.thread === threadRoot.root.event_id)
                .map((o) => (
                  <OutgoingView key={o.txn} o={o} retry={retry} />
                ))}
            </div>
            {room.mls_enabled && paired === false ? (
              <p className="hint">Dieses Gerät ist noch nicht gekoppelt – verschlüsselte Unterhaltungen sind hier nicht lesbar.</p>
            ) : canSend && !threadRoot.deleted ? (
              <Composer label="Antwort schreiben" boxId="reply" boxLabel="Antwort" value={replyText} onChange={setReplyText} onSend={() => void submit(threadRoot.root.event_id)} roomId={roomId} onPick={(p) => picked.current.set(p.username, p.id)} mentionsEnabled={!room.mls_enabled} />
            ) : (
              <p className="hint">{threadRoot.deleted ? "Die Ursprungsnachricht wurde gelöscht. Antworten sind nicht mehr möglich." : ""}</p>
            )}
          </aside>
        )}
      </div>
    </section>
  );
}
