import { useEffect, useState } from "react";
import { api, type Member, type User } from "../../api";
import { Avatar, Button, errorText, Field, Form } from "../../components/ui";
import { isOnline, type Online } from "../../presence";
import { type UnreadApi } from "../../unread";
import { Dot, useRoomsState, type StartCall } from "./shared";
import { UserCard } from "./UserCard";

export function Members({ roomId }: { roomId: string }) {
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
        <b>{m.display_name || m.username}</b>
        {m.owner && <br />}
        {m.owner && <small>Besitzer</small>}
      </div>
    </div>
  );
}
