// Seite „Verwaltung“ (Task 90a6dbd4), Route #/verwaltung, nur für Besitzer. Kontentabelle (GET
// /api/v1/admin/users) mit Aktionen je Zeile, Serverstatus (GET /api/v1/admin/status) und ein Verweis
// auf die vorhandene Einladungsseite (keine zweite Verwaltung dafür).
import { useCallback, useEffect, useState } from "react";
import { adminApi, type AdminAgent, type AdminStatus, type AdminUser } from "../api";
import { Button, ErrorBox, errorText, formatTime } from "../components/ui";

export function Admin() {
  const [users, setUsers] = useState<AdminUser[] | null>(null);
  const [status, setStatus] = useState<AdminStatus | null>(null);
  const [agents, setAgents] = useState<AdminAgent[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      setUsers((await adminApi.users()).users);
    } catch (e) {
      setError(errorText(e));
    }
  }, []);
  const loadAgents = useCallback(async () => {
    try {
      setAgents((await adminApi.agents()).agents);
    } catch (e) {
      setError(errorText(e));
    }
  }, []);
  useEffect(() => {
    void load();
    void loadAgents();
    adminApi.status().then(setStatus).catch(() => undefined);
  }, [load, loadAgents]);

  return (
    <section className="card wide">
      <p className="lead">Konten sperren oder entsperren, Anmeldesperren aufheben, Passwörter zurücksetzen und Sitzungen beenden.</p>
      <ErrorBox error={error} />
      {status && <StatusBox status={status} />}
      <h2>Konten</h2>
      {users === null ? <p>Lade …</p> : <UserTable users={users} onChanged={load} />}
      <p className="hint">
        Einladungen verwaltet die eigene Seite: <a href="#/einladungen">Einladungen</a>.
      </p>
      <h2>Agenten</h2>
      {agents === null ? <p>Lade …</p> : <AgentTable agents={agents} onChanged={loadAgents} />}
    </section>
  );
}

/** Agenten-Tabelle der Verwaltung (Vertrag A5): Name, Mensch, Status, Sperren/Entsperren. Legt/löscht
 * keine Agenten (das macht jeder Mensch selbst auf #/agenten) — nur sperren/entsperren. */
function AgentTable({ agents, onChanged }: { agents: AdminAgent[]; onChanged: () => Promise<void> }) {
  if (agents.length === 0) return <p className="hint">Noch kein Agent auf diesem Server.</p>;
  return (
    <div className="admin-table-wrap">
      <table className="admin-users">
        <thead>
          <tr>
            <th>Name</th>
            <th>Mensch</th>
            <th>Status</th>
            <th>Angelegt</th>
            <th>Aktionen</th>
          </tr>
        </thead>
        <tbody>
          {agents.map((a) => (
            <AgentRow key={a.id} a={a} onChanged={onChanged} />
          ))}
        </tbody>
      </table>
    </div>
  );
}

function AgentRow({ a, onChanged }: { a: AdminAgent; onChanged: () => Promise<void> }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [confirm, setConfirm] = useState(false);

  async function run(action: () => Promise<void>) {
    setBusy(true);
    setError(null);
    try {
      await action();
      setConfirm(false);
      await onChanged();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <tr>
        <td>{a.display_name || a.username}</td>
        <td>{a.owner}</td>
        <td>{a.disabled ? "gesperrt" : "aktiv"}</td>
        <td className="nowrap">{formatTime(new Date(a.created_at).toISOString())}</td>
        <td className="admin-actions">
          {a.disabled ? (
            <Button busy={busy} onClick={() => void run(() => adminApi.enableAgent(a.id))}>
              Entsperren
            </Button>
          ) : confirm ? (
            <>
              <Button kind="danger" busy={busy} onClick={() => void run(() => adminApi.disableAgent(a.id))}>
                Wirklich sperren
              </Button>
              <Button onClick={() => setConfirm(false)}>Abbrechen</Button>
            </>
          ) : (
            <Button kind="danger" onClick={() => setConfirm(true)}>
              Sperren
            </Button>
          )}
        </td>
      </tr>
      {error && (
        <tr>
          <td colSpan={5}>
            <p className="error-box" role="alert">
              {error}
            </p>
          </td>
        </tr>
      )}
    </>
  );
}

function StatusBox({ status }: { status: AdminStatus }) {
  // Freier Speicher in GB mit deutschem Tausenderpunkt, eine Nachkommastelle (statt „15285606 MB“).
  const freeGB =
    status.data_dir_free_bytes !== undefined
      ? (status.data_dir_free_bytes / 1024 ** 3).toLocaleString("de-DE", { maximumFractionDigits: 1 })
      : undefined;
  return (
    <div className="card admin-status">
      <h2>Serverstatus</h2>
      <dl className="setup-summary">
        <dt>Version</dt>
        <dd>
          {status.version} ({status.commit})
        </dd>
        <dt>Datenbank</dt>
        <dd className={status.database_ok ? "ok-box" : "error-box"}>{status.database_ok ? "erreichbar" : "nicht erreichbar"}</dd>
        <dt>Konten</dt>
        <dd>{status.users ?? "unbekannt"}</dd>
        <dt>Räume</dt>
        <dd>{status.rooms ?? "unbekannt"}</dd>
        {freeGB !== undefined && (
          <>
            <dt>Freier Speicher</dt>
            <dd>{freeGB} GB</dd>
          </>
        )}
        {status.media && (
          <>
            <dt>Medienserver</dt>
            <dd>
              {status.media.sessions} Gespräche, {status.media.participants} Teilnehmer
            </dd>
          </>
        )}
      </dl>
    </div>
  );
}

function UserTable({ users, onChanged }: { users: AdminUser[]; onChanged: () => Promise<void> }) {
  if (users.length === 0) return <p className="hint">Keine Konten.</p>;
  return (
    <div className="admin-table-wrap">
      <table className="admin-users">
        <thead>
          <tr>
            <th>Name</th>
            <th>Rolle</th>
            <th>Status</th>
            <th>Letzte Anmeldung</th>
            <th>Sitzungen</th>
            <th>Aktionen</th>
          </tr>
        </thead>
        <tbody>
          {users.map((u) => (
            <UserRow key={u.id} u={u} onChanged={onChanged} />
          ))}
        </tbody>
      </table>
    </div>
  );
}

function UserRow({ u, onChanged }: { u: AdminUser; onChanged: () => Promise<void> }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [confirm, setConfirm] = useState<"disable" | "sessions" | "reset" | null>(null);
  const [newPassword, setNewPassword] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);

  async function run(action: () => Promise<void>) {
    setBusy(true);
    setError(null);
    try {
      await action();
      setConfirm(null);
      await onChanged();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  async function resetPw() {
    setConfirm(null);
    setBusy(true);
    setError(null);
    setNewPassword(null);
    setCopied(false);
    try {
      const r = await adminApi.resetPassword(u.username);
      setNewPassword(r.password);
      await onChanged();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  async function copy() {
    if (!newPassword) return;
    try {
      await navigator.clipboard.writeText(newPassword);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }

  const status = u.disabled ? "gesperrt" : u.locked_until ? `Anmeldesperre bis ${formatTime(u.locked_until)}` : "aktiv";
  return (
    <>
      <tr>
        <td>{u.display_name || u.username}</td>
        <td>{u.owner ? "Besitzer" : "Mitglied"}</td>
        <td>{status}</td>
        <td className="nowrap">{u.last_login_at ? formatTime(u.last_login_at) : "nie"}</td>
        <td>{u.active_sessions}</td>
        <td className="admin-actions">
          {u.disabled ? (
            <Button busy={busy} onClick={() => void run(() => adminApi.enable(u.username))}>
              Entsperren
            </Button>
          ) : confirm === "disable" ? (
            <>
              <Button kind="danger" busy={busy} onClick={() => void run(() => adminApi.disable(u.username))}>
                Wirklich sperren
              </Button>
              <Button onClick={() => setConfirm(null)}>Abbrechen</Button>
            </>
          ) : (
            <Button kind="danger" onClick={() => setConfirm("disable")}>
              Sperren
            </Button>
          )}
          {u.locked_until && (
            <Button busy={busy} onClick={() => void run(() => adminApi.unlock(u.username))}>
              Anmeldesperre aufheben
            </Button>
          )}
          {confirm === "reset" ? (
            <>
              <Button kind="danger" busy={busy} onClick={() => void resetPw()}>
                Wirklich zurücksetzen
              </Button>
              <Button onClick={() => setConfirm(null)}>Abbrechen</Button>
            </>
          ) : (
            <Button busy={busy} onClick={() => setConfirm("reset")}>
              Passwort zurücksetzen
            </Button>
          )}
          {confirm === "sessions" ? (
            <>
              <Button kind="danger" busy={busy} onClick={() => void run(() => adminApi.endSessions(u.username))}>
                Wirklich beenden
              </Button>
              <Button onClick={() => setConfirm(null)}>Abbrechen</Button>
            </>
          ) : (
            <Button onClick={() => setConfirm("sessions")}>Sitzungen beenden</Button>
          )}
        </td>
      </tr>
      {confirm === "reset" && (
        <tr>
          <td colSpan={6}>
            {/* M2 S5 Vertrag 4d/9: Warnung VOR der Bestätigung, kein Verbot. Als Zeile statt window.confirm,
                damit sie im Desktop-Client und im Browsertest sichtbar ist. */}
            <p className={u.has_recovery_key ? "hint" : "error-box"} role={u.has_recovery_key ? undefined : "alert"}>
              {u.has_recovery_key
                ? "Alle Geräte dieses Kontos werden abgemeldet. Der verschlüsselte Verlauf bleibt über den Wiederherstellungsschlüssel der Person lesbar."
                : "Dieses Konto hat keinen Wiederherstellungsschlüssel. Setzt du das Passwort zurück, kann der verschlüsselte Verlauf verloren gehen, falls sich kein bereits gekoppeltes Gerät dieses Kontos mehr anmeldet."}
            </p>
          </td>
        </tr>
      )}
      {(error || newPassword) && (
        <tr>
          <td colSpan={6}>
            {error && (
              <p className="error-box" role="alert">
                {error}
              </p>
            )}
            {newPassword && (
              <div className="link-box" role="status">
                <p>
                  <strong>Neues Passwort</strong> für {u.username} – wird nur jetzt angezeigt, der Server speichert nur einen Hash und kann es nicht erneut zeigen.
                </p>
                <input readOnly value={newPassword} aria-label={`Neues Passwort für ${u.username}`} onFocus={(e) => e.currentTarget.select()} />
                <Button onClick={() => void copy()}>{copied ? "Kopiert" : "Passwort kopieren"}</Button>
              </div>
            )}
          </td>
        </tr>
      )}
    </>
  );
}
