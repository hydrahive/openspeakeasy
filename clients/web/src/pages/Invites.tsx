import { useCallback, useEffect, useState } from "react";
import { api, type Invite } from "../api";
import { Button, ErrorBox, errorText, Field, fieldError, Form, formatTime } from "../components/ui";

export function Invites() {
  const [list, setList] = useState<Invite[] | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [uses, setUses] = useState("1");
  const [days, setDays] = useState("7");
  const [note, setNote] = useState("");
  const [role, setRole] = useState<"member" | "owner">("member");
  const [link, setLink] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [copied, setCopied] = useState(false);

  const load = useCallback(async () => {
    try {
      setList((await api.invites()).invites);
    } catch (e) {
      setError(e);
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  async function create() {
    setBusy(true);
    setError(null);
    setLink(null);
    setCopied(false);
    try {
      const r = await api.createInvite({ role, max_uses: Number(uses), days: Number(days), note });
      setLink(r.link);
      setNote("");
      await load();
    } catch (e) {
      setError(e);
    } finally {
      setBusy(false);
    }
  }

  async function revoke(i: Invite) {
    setError(null);
    try {
      await api.revokeInvite(i.id);
      await load();
    } catch (e) {
      setError(e);
    }
  }

  async function copy() {
    if (!link) return;
    try {
      await navigator.clipboard.writeText(link);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }

  const general = error && !fieldError(error, "max_uses") && !fieldError(error, "days") && !fieldError(error, "note") && !fieldError(error, "role") ? errorText(error) : null;
  return (
    <section className="card wide">
      <h1>Einladungen</h1>
      <p className="lead">Nur wer einen Einladungslink hat, kann sich auf diesem Server ein Konto anlegen.</p>

      <Form label="Einladung erstellen" onSubmit={create}>
        <div className="row">
          <Field name="max_uses" label="Wie oft verwendbar" type="number" value={uses} onChange={setUses} error={fieldError(error, "max_uses")} />
          <Field name="days" label="Gültig (Tage)" type="number" value={days} onChange={setDays} error={fieldError(error, "days")} />
        </div>
        <Field name="note" label="Notiz (nur für dich)" value={note} onChange={setNote} required={false} error={fieldError(error, "note")} />
        <div className="field">
          <label htmlFor="role">Rolle des neuen Kontos</label>
          <select id="role" value={role} onChange={(e) => setRole(e.target.value as "member" | "owner")}>
            <option value="member">Mitglied</option>
            <option value="owner">Besitzer (darf Einladungen verwalten)</option>
          </select>
        </div>
        <ErrorBox error={general} />
        <Button type="submit" kind="primary" busy={busy}>
          Einladung erstellen
        </Button>
      </Form>

      {link && (
        <div className="link-box" role="status">
          <p>
            <strong>Einladungslink</strong> – wird nur jetzt angezeigt. Der Server speichert nur einen Hash und kann ihn nicht erneut zeigen.
          </p>
          <input readOnly value={link} aria-label="Einladungslink" onFocus={(e) => e.currentTarget.select()} />
          <Button onClick={() => void copy()}>{copied ? "Kopiert" : "Link kopieren"}</Button>
        </div>
      )}

      <h2>Bisherige Einladungen</h2>
      {list === null ? (
        <p>Lade …</p>
      ) : list.length === 0 ? (
        <p className="hint">Noch keine Einladung erstellt.</p>
      ) : (
        <ul className="list">
          {list.map((i) => (
            <li key={i.id}>
              <div>
                <strong>{i.note || `Einladung ${i.id}`}</strong> <span className={`badge status-${i.status}`}>{i.status}</span>
                <div className="hint">
                  {i.role === "owner" ? "Besitzer" : "Mitglied"} · {i.uses} von {i.max_uses} verwendet · gültig bis {formatTime(i.expires_at)}
                </div>
              </div>
              {i.status === "offen" && (
                <Button kind="danger" onClick={() => void revoke(i)}>
                  Zurückziehen
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
