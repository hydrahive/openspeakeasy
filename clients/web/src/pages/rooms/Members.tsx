import { useEffect, useState } from "react";
import { api, type Member, type User } from "../../api";
import { AgentBadge, Avatar, Button, errorText, Field, Form } from "../../components/ui";
import { isOnline, type Online } from "../../presence";
import { type UnreadApi } from "../../unread";
import type { E2E } from "../../e2e";
import type { MemberEvent } from "../../e2e/heal";
import { Dot, useRoomsState, type StartCall } from "./shared";
import { UserCard } from "./UserCard";

/** Kennung (`@name:server`) → lokaler Benutzername, für die Anzeige der "kein Gerät"-Meldung
 * (Auftrag Punkt 2). Umkehrung von `userIdFromUsername` (e2e/heal.ts); hier nicht importiert, um diese
 * Datei nicht unnötig an `./e2e/heal` zu koppeln — die Form ist einfach genug für eine eigene Regex. */
function localPartOf(userId: string): string {
  return /^@([^:]+):/.exec(userId)?.[1] ?? userId;
}

/** Mitgliederverwaltung des Besitzers. M2 S3 Auftrag Punkt 2: In einem `mls_enabled`-Raum zieht diese
 * Komponente nach einem erfolgreichen PUT/DELETE SOFORT selbst `healRoom` nach (statt auf den nächsten
 * Live-Push oder ein Neuladen zu warten) — `catchUp` holt dafür zuerst das soeben geschriebene
 * `room.member.v1` über die normale Ereigniskette (RoomView liefert `catchUp`/`getMemberEvents`, dieselben
 * wie bei `sendEncrypted`). Ein Konto ohne Gerät bleibt laut Vertrag Abschnitt 4 Mitglied, aber außerhalb
 * der MLS-Gruppe — `result.skipped` macht das hier sichtbar. */
export function Members({ roomId, mlsEnabled, e2e, catchUp, getMemberEvents }: { roomId: string; mlsEnabled: boolean; e2e: E2E | null; catchUp: () => Promise<void>; getMemberEvents: () => readonly MemberEvent[] }) {
  const [name, setName] = useState("");
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  async function act(add: boolean) {
    setMsg(null);
    const n = name.trim().toLowerCase();
    try {
      if (add) await api.addMember(roomId, name);
      else await api.removeMember(roomId, name);
      setMsg({ ok: true, text: add ? `${n} ist jetzt Mitglied.` : `${n} ist kein Mitglied mehr.` });
      setName("");
      if (mlsEnabled && e2e) {
        await catchUp(); // holt das soeben geschriebene room.member.v1 in die Inbox, bevor healRoom rechnet
        const result = await e2e.healRoom(roomId, getMemberEvents(), catchUp);
        if (result.skipped.length > 0) {
          const names = result.skipped.map(localPartOf);
          const text = names.map((x) => `${x} kann den Raum erst lesen, wenn ${x} sich einmal angemeldet hat.`).join(" ");
          setMsg({ ok: true, text });
        }
      }
    } catch (e) {
      setMsg({ ok: false, text: errorText(e) });
    }
  }
  return (
    <details className="member-list-manage">
      <summary>Mitglieder verwalten</summary>
      <Form label="Mitglied ändern" onSubmit={() => void act(true)}>
        <Field name="member_name" label="Benutzername" value={name} onChange={setName} />
        <div className="row">
          <Button type="submit" kind="primary" disabled={!name.trim()}>
            Hinzufügen
          </Button>
          <Button kind="danger" disabled={!name.trim()} onClick={() => void act(false)}>
            Entfernen
          </Button>
        </div>
        {msg && (
          <p className={msg.ok ? "ok-box" : "error-box"} role={msg.ok ? "status" : "alert"}>
            {msg.text}
          </p>
        )}
      </Form>
    </details>
  );
}

/** Knopf „Raum verlassen“ (M2 S3 Auftrag Punkt 3): nur für private Räume, die keine Direktnachricht sind
 * (RoomView zeigt diese Komponente entsprechend bedingt, siehe Vertrag Abschnitt 5: "eine DM verlässt man
 * nicht, man löscht sie"). Mit Bestätigung (zweiter Klick), wie „Sperren“/„Sitzungen beenden“ in
 * UserCard.tsx/Admin.tsx. Nach Erfolg navigiert der Aufrufer weg (`onLeft`) — diese Komponente kennt keine
 * Route. */
export function LeaveRoomButton({ roomId, onLeft }: { roomId: string; onLeft: () => void }) {
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  async function leave() {
    setBusy(true);
    setErr(null);
    try {
      await api.leaveRoom(roomId);
      onLeft();
    } catch (e) {
      setErr(errorText(e));
      setBusy(false);
    }
  }
  return (
    <div className="leave-room">
      {confirm ? (
        <>
          <span>Diesen Raum wirklich verlassen?</span>
          <Button kind="danger" busy={busy} onClick={() => void leave()}>
            Wirklich verlassen
          </Button>
          <Button onClick={() => setConfirm(false)}>Abbrechen</Button>
        </>
      ) : (
        <Button onClick={() => setConfirm(true)}>Raum verlassen</Button>
      )}
      {err && (
        <p className="error-box" role="alert">
          {err}
        </p>
      )}
    </div>
  );
}

/** Rechte Mitgliederliste im Stil der Vorschau: Online zuerst, dann Offline, mit Avatar und Punkt.
 * Nutzt die schon vorhandene Schnittstelle GET /rooms/{room}/members; lädt beim Raumwechsel neu. Ein
 * Klick oder Enter auf einen Eintrag öffnet die Nutzerkarte (Task 8975bbd0). */
export function MemberPanel({ roomId, online, user, onCall, callBusy, onSignOut, e2eReady }: { roomId: string; online: Online; user: User; onCall?: StartCall; callBusy: boolean; onSignOut: () => void; e2eReady: boolean }) {
  const [members, setMembers] = useState<Member[] | null>(null);
  const [open, setOpen] = useState<{ m: Member; top: number; right: number } | null>(null);
  useEffect(() => {
    let alive = true;
    setMembers(null);
    api
      .members(roomId)
      .then((r) => alive && setMembers(r.members))
      .catch(() => alive && setMembers([]));
    return () => {
      alive = false;
    };
  }, [roomId]);
  if (members === null) return <aside className="members" aria-label="Mitglieder" />;
  const on = members.filter((m) => isOnline(online, m.username));
  const off = members.filter((m) => !isOnline(online, m.username));
  // Position fest an der Stelle des angeklickten Eintrags (nicht relativ zu .members, dessen
  // overflow:auto eine absolut positionierte Karte abschneiden würde).
  const openAt = (m: Member, el: HTMLElement) => {
    const r = el.getBoundingClientRect();
    setOpen({ m, top: r.top, right: window.innerWidth - r.left + 8 });
  };
  return (
    <aside className="members" aria-label="Mitglieder">
      {on.length > 0 && <div className="cat">Online — {on.length}</div>}
      {on.map((m) => (
        <MemberRow key={m.id} m={m} online onOpen={openAt} />
      ))}
      {off.length > 0 && <div className="cat">Offline — {off.length}</div>}
      {off.map((m) => (
        <MemberRow key={m.id} m={m} online={false} onOpen={openAt} />
      ))}
      {open && (
        <UserCard
          m={open.m}
          online={online}
          me={user.username}
          isOwner={user.role === "owner"}
          onCall={onCall}
          callBusy={callBusy}
          onSignOut={onSignOut}
          onClose={() => setOpen(null)}
          style={{ top: open.top + "px", right: open.right + "px" }}
          e2eReady={e2eReady}
        />
      )}
    </aside>
  );
}

/** Eigene Grid-Spalte ganz rechts (wie `aside.members` der Vorschau, volle Höhe), nicht Teil des
 * Flex-Inhalts von `main.room-main`. Zeigt nur bei Räumen (nicht bei Direktnachrichten) etwas. */
export function MembersColumn({
  roomId,
  unread,
  online,
  user,
  onCall,
  callBusy,
  onSignOut,
  e2eReady,
}: {
  roomId: string | null;
  unread: UnreadApi;
  online: Online;
  user: User;
  onCall?: StartCall;
  callBusy: boolean;
  onSignOut: () => void;
  e2eReady: boolean;
}) {
  const { rooms } = useRoomsState(unread);
  if (!roomId) return null;
  const room = (rooms ?? []).find((r) => r.room_id === roomId);
  if (!room || room.kind === "dm") return null;
  return <MemberPanel roomId={roomId} online={online} user={user} onCall={onCall} callBusy={callBusy} onSignOut={onSignOut} e2eReady={e2eReady} />;
}

function MemberRow({ m, online, onOpen }: { m: Member; online: boolean; onOpen: (m: Member, el: HTMLElement) => void }) {
  return (
    <div
      className="mem"
      role="button"
      tabIndex={0}
      aria-haspopup="dialog"
      onClick={(e) => onOpen(m, e.currentTarget)}
      onKeyDown={(e) => {
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          onOpen(m, e.currentTarget);
        }
      }}
    >
      <span className="av-wrap">
        <Avatar name={m.display_name || m.username} size={32} />
        <Dot online={online} asIcon />
      </span>
      <div>
        <b>{m.display_name || m.username}</b> {m.kind === "agent" && <AgentBadge title={m.agent_owner ? `Agent von ${m.agent_owner}` : "Agent"} />}
        {m.owner && <br />}
        {m.owner && <small>Besitzer</small>}
      </div>
    </div>
  );
}
