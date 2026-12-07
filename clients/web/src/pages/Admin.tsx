// Seite „Verwaltung“ (Task 90a6dbd4), Route #/verwaltung, nur für Besitzer. Kontentabelle (GET
// /api/v1/admin/users) mit Aktionen je Zeile, Serverstatus (GET /api/v1/admin/status) und ein Verweis
// auf die vorhandene Einladungsseite (keine zweite Verwaltung dafür).
import { useCallback, useEffect, useState } from "react";
import { adminApi, type AdminStatus, type AdminUser } from "../api";
import { Button, ErrorBox, errorText, formatTime } from "../components/ui";

export function Admin() {
  const [users, setUsers] = useState<AdminUser[] | null>(null);
  const [status, setStatus] = useState<AdminStatus | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      setUsers((await adminApi.users()).users);
    } catch (e) {
      setError(errorText(e));
    }
  }, []);
  useEffect(() => {
    void load();
    adminApi.status().then(setStatus).catch(() => undefined);
  }, [load]);

  return (
    <section className="card wide">
      <h1>Verwaltung</h1>
      <p className="lead">Konten sperren oder entsperren, Anmeldesperren aufheben, Passwörter zurücksetzen und Sitzungen beenden.</p>
      <ErrorBox error={error} />
      {status && <StatusBox status={status} />}
      <h2>Konten</h2>
      {users === null ? <p>Lade …</p> : <UserTable users={users} onChanged={load} />}
      <p className="hint">
        Einladungen verwaltet die eigene Seite: <a href="#/einladungen">Einladungen</a>.
      </p>
    </section>
  );
}

function StatusBox({ status }: { status: AdminStatus }) {
  const freeMB = status.data_dir_free_bytes !== undefined ? Math.round(status.data_dir_free_bytes / (1024 * 1024)) : undefined;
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
        {freeMB !== undefined && (
          <>
            <dt>Freier Speicher</dt>
            <dd>{freeMB} MB</dd>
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
  );
}

function UserRow({ u, onChanged }: { u: AdminUser; onChanged: () => Promise<void> }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [confirm, setConfirm] = useState<"disable" | "sessions" | null>(null);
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
        <td>{u.last_login_at ? formatTime(u.last_login_at) : "nie"}</td>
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
          <Button busy={busy} onClick={() => void resetPw()}>
            Passwort zurücksetzen
          </Button>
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
