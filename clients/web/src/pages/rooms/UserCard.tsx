// Nutzerkarte (Task 8975bbd0): Popover neben einem Mitglied, das per Klick/Enter auf MemberRow geöffnet
// wird. Zeigt Avatar, Namen, Online-Status und je nach Lage unterschiedliche Aktionen:
//  - Karte über das eigene Konto: dieselben Ziele wie das Zahnrad-Menü (Geräte, Passwort, Abmelden).
//  - Karte über ein fremdes Konto: "Nachricht senden" (öffnet die DM wie DirectSearch), "Anrufen" (wie
//    CallButton, nur wenn Anrufe laufen), und für Besitzer zusätzlich ein Bereich "Verwaltung" (Sperren/
//    Entsperren, Anmeldesperre aufheben, Sitzungen beenden).
import { useEffect, useRef, useState, type CSSProperties } from "react";
import { adminApi, api, type Member } from "../../api";
import { AgentBadge, Avatar, Button, errorText } from "../../components/ui";
import { navigate } from "../../route";
import { isOnline, presenceLabel, type Online } from "../../presence";
import type { StartCall } from "./shared";

export function UserCard({
  m,
  online,
  me,
  isOwner,
  onCall,
  callBusy,
  onSignOut,
  onClose,
  style,
  e2eReady,
}: {
  m: Member;
  online: Online;
  /** Benutzername des angemeldeten Kontos. */
  me: string;
  /** Ob das angemeldete Konto Besitzer ist (nur dann gibt es den Bereich "Verwaltung"). */
  isOwner: boolean;
  onCall?: StartCall;
  callBusy: boolean;
  onSignOut: () => void;
  onClose: () => void;
  /** Feste Bildschirmposition (top/right in px), neben dem angeklickten Eintrag. */
  style?: CSSProperties;
  /** `true`, wenn die eigene E2E-Sitzung bereit ist (M2 S2): "Nachricht senden" fordert dann `?e2e=1` an. */
  e2eReady: boolean;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const isSelf = m.username === me;
  const name = m.display_name || m.username;
  const on = isOnline(online, m.username);
  const isAgent = m.kind === "agent";

  // Schließen mit Esc und mit Klick daneben; Fokus geht beim Öffnen in die Karte.
  useEffect(() => {
    ref.current?.focus();
    function onKey(e: KeyboardEvent) {
      if (e.key === "Escape") onClose();
    }
    function onClick(e: MouseEvent) {
      if (ref.current && !ref.current.contains(e.target as Node)) onClose();
    }
    document.addEventListener("keydown", onKey);
    document.addEventListener("mousedown", onClick);
    return () => {
      document.removeEventListener("keydown", onKey);
      document.removeEventListener("mousedown", onClick);
    };
  }, [onClose]);

  async function sendMessage() {
    try {
      const { room } = await api.openDM(m.username, e2eReady);
      onClose();
      navigate("/raum/" + encodeURIComponent(room.room_id));
    } catch {
      /* Fehler bleibt in der aktuellen Ansicht sichtbar, die Karte schließt trotzdem nicht ungefragt */
    }
  }

  return (
    <div className="user-card" role="dialog" aria-label={`Konto von ${name}`} tabIndex={-1} ref={ref} style={style}>
      <div className="user-card-head">
        <Avatar name={name} size={40} />
        <div>
          <strong>{name}</strong> {isAgent && <AgentBadge />}
          <div className="hint">{m.id}</div>
          {isAgent ? <div className="hint">Agent von {m.agent_owner || "unbekannt"}</div> : <div className="hint">{presenceLabel(on)}</div>}
        </div>
      </div>
      {isSelf ? (
        <nav aria-label="Konto-Menü" className="user-card-menu">
          <a href="#/geraete" onClick={onClose}>
            Geräte
          </a>
          <a href="#/passwort" onClick={onClose}>
            Passwort
          </a>
          <a href="#/sicherung" onClick={onClose}>
            Sicherung
          </a>
          <button type="button" className="linklike" onClick={onSignOut}>
            Abmelden
          </button>
        </nav>
      ) : (
        <>
          <div className="row user-card-actions">
            <Button kind="primary" onClick={() => void sendMessage()}>
              Nachricht senden
            </Button>
            {onCall && (
              <Button disabled={callBusy} onClick={() => void onCall(m.username, name)}>
                Anrufen
              </Button>
            )}
          </div>
          {isOwner && <AdminActions username={m.username} onClose={onClose} />}
        </>
      )}
    </div>
  );
}

/** Verwaltungsaktionen in der Nutzerkarte: Sperren/Entsperren (mit Bestätigung), Anmeldesperre aufheben
 * (nur sichtbar, solange eine ansteht) und Sitzungen beenden (mit Bestätigung). Lädt den Sperrzustand
 * selbst nach, da die Mitgliederliste (Member) ihn nicht enthält. */
function AdminActions({ username, onClose }: { username: string; onClose: () => void }) {
  const [disabled, setDisabled] = useState<boolean | null>(null);
  const [lockedUntil, setLockedUntil] = useState<string | null>(null);
  const [confirm, setConfirm] = useState<"disable" | "sessions" | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [msg, setMsg] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let alive = true;
    adminApi
      .users()
      .then((r) => {
        if (!alive) return;
        const u = r.users.find((x) => x.username === username);
        setDisabled(u?.disabled ?? null);
        setLockedUntil(u?.locked_until ?? null);
      })
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, [username]);

  async function run(action: () => Promise<void>, doneText: string) {
    setBusy(true);
    setError(null);
    try {
      await action();
      setMsg(doneText);
      setConfirm(null);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  if (disabled === null) return null;
  return (
    <div className="user-card-admin">
      <h3>Verwaltung</h3>
      {error && (
        <p className="error-box" role="alert">
          {error}
        </p>
      )}
      {msg && (
        <p className="ok-box" role="status">
          {msg}
        </p>
      )}
      <div className="row">
        {disabled ? (
          <Button
            kind="primary"
            busy={busy}
            onClick={() =>
              void run(async () => {
                await adminApi.enable(username);
                setDisabled(false);
              }, "Konto entsperrt.")
            }
          >
            Entsperren
          </Button>
        ) : confirm === "disable" ? (
          <>
            <Button
              kind="danger"
              busy={busy}
              onClick={() =>
                void run(async () => {
                  await adminApi.disable(username);
                  setDisabled(true);
                }, "Konto gesperrt.")
              }
            >
              Wirklich sperren
            </Button>
            <Button onClick={() => setConfirm(null)}>Abbrechen</Button>
          </>
        ) : (
          <Button kind="danger" onClick={() => setConfirm("disable")}>
            Sperren
          </Button>
        )}
        {lockedUntil && (
          <Button
            busy={busy}
            onClick={() =>
              void run(async () => {
                await adminApi.unlock(username);
                setLockedUntil(null);
              }, "Anmeldesperre aufgehoben.")
            }
          >
            Anmeldesperre aufheben
          </Button>
        )}
      </div>
      {confirm === "sessions" ? (
        <div className="row">
          <Button
            kind="danger"
            busy={busy}
            onClick={() =>
              void run(async () => {
                await adminApi.endSessions(username);
              }, "Sitzungen beendet.")
            }
          >
            Wirklich beenden
          </Button>
          <Button onClick={() => setConfirm(null)}>Abbrechen</Button>
        </div>
      ) : (
        <Button onClick={() => setConfirm("sessions")}>Sitzungen beenden</Button>
      )}
      <p className="hint">
        <a href="#/verwaltung" onClick={onClose}>
          Zur Verwaltungsseite
        </a>
      </p>
    </div>
  );
}
