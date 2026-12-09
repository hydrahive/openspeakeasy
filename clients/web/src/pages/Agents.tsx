// Seite „Agenten“ (Vertrag docs/entwicklung/agenten-s1-vertrag.md A5), Route #/agenten, für jedes
// angemeldete Konto (Menschen; Agenten selbst dürfen diese Seite serverseitig ohnehin nicht
// erreichen). Liste eigener Agenten mit ihren Schlüsseln, Agent/Schlüssel anlegen, Schlüssel
// widerrufen, Agent löschen. Muster: Admin.tsx (Bestätigung, Tabelle), Invites.tsx (Schlüssel/Link
// einmal sichtbar mit Kopieren).
import { useCallback, useEffect, useState } from "react";
import { agentsApi, type Agent, type AgentKey } from "../api";
import { Button, ErrorBox, errorText, fieldError, Field, Form, formatTime } from "../components/ui";

export function AgentsPage({ me }: { me: string }) {
  const [agents, setAgents] = useState<Agent[] | null>(null);
  const [error, setError] = useState<unknown>(null);

  const load = useCallback(async () => {
    try {
      setAgents((await agentsApi.list()).agents);
    } catch (e) {
      setError(e);
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  return (
    <section className="card wide">
      <h1>Agenten</h1>
      <p className="lead">
        Agenten sind Konten für Programme: Mit einem Schlüssel spricht ein Programm dieselbe Schnittstelle wie der Web-Client (Räume lesen, Nachrichten senden
        und empfangen). Wie du ein Programm anbindest, steht in der Anleitung „Agenten anbinden“ (Handbuch, docs/manual/anleitungen/agenten.md).
      </p>
      <CreateAgentForm me={me} onCreated={load} />
      <ErrorBox error={error ? errorText(error) : null} />
      <h2>Deine Agenten</h2>
      {agents === null ? (
        <p>Lade …</p>
      ) : agents.length === 0 ? (
        <p className="hint">Noch kein Agent angelegt.</p>
      ) : (
        <ul className="list agent-list">
          {agents.map((a) => (
            <AgentRow key={a.id} agent={a} onChanged={load} />
          ))}
        </ul>
      )}
    </section>
  );
}

function CreateAgentForm({ me, onCreated }: { me: string; onCreated: () => Promise<void> }) {
  const [name, setName] = useState("");
  const [displayName, setDisplayName] = useState("");
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);

  async function create() {
    setBusy(true);
    setError(null);
    try {
      await agentsApi.create(name, displayName || name);
      setName("");
      setDisplayName("");
      await onCreated();
    } catch (e) {
      setError(e);
    } finally {
      setBusy(false);
    }
  }

  const general = error && !fieldError(error, "name") && !fieldError(error, "display_name") ? errorText(error) : null;
  return (
    <Form label="Agent anlegen" onSubmit={create}>
      <h2>Agent anlegen</h2>
      <Field name="agent_name" label="Name" value={name} onChange={setName} error={fieldError(error, "name")} hint="2–16 Zeichen, Kleinbuchstaben/Ziffern/Bindestrich, beginnt mit einem Buchstaben." />
      <Field name="agent_display_name" label="Anzeigename" value={displayName} onChange={setDisplayName} required={false} hint="Leer lassen übernimmt den Namen." />
      {name.trim() && (
        <p className="hint">
          Das Konto heißt <code>
            {name.trim()}_von_{me}
          </code>
          .
        </p>
      )}
      <ErrorBox error={general} />
      <Button type="submit" kind="primary" busy={busy}>
        Agent anlegen
      </Button>
    </Form>
  );
}

/** Ein Agent mit seinen Schlüsseln: anlegen (Bezeichnung, optional Ablauf in Tagen) zeigt den neuen
 * Schlüssel EINMAL (Muster Invites.tsx/Admin.tsx: link-box mit Kopieren, verschwindet beim Schließen
 * oder nach dem nächsten Neuladen der Liste). Löschen mit Bestätigung (Muster Admin.tsx/Members.tsx). */
function AgentRow({ agent, onChanged }: { agent: Agent; onChanged: () => Promise<void> }) {
  const [label, setLabel] = useState("");
  const [days, setDays] = useState("");
  const [newSecret, setNewSecret] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);

  async function createKey() {
    setBusy(true);
    setError(null);
    try {
      const r = await agentsApi.createKey(agent.id, label, days.trim() ? Number(days) : undefined);
      setNewSecret(r.secret);
      setCopied(false);
      setLabel("");
      setDays("");
      await onChanged();
    } catch (e) {
      setError(e);
    } finally {
      setBusy(false);
    }
  }

  async function revoke(keyId: number) {
    setError(null);
    try {
      await agentsApi.revokeKey(agent.id, keyId);
      await onChanged();
    } catch (e) {
      setError(e);
    }
  }

  async function removeAgent() {
    setBusy(true);
    setError(null);
    try {
      await agentsApi.remove(agent.id);
      await onChanged();
    } catch (e) {
      setError(e);
      setBusy(false);
    }
  }

  async function copy() {
    if (!newSecret) return;
    try {
      await navigator.clipboard.writeText(newSecret);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }

  const general = error && !fieldError(error, "label") && !fieldError(error, "expires_in_days") ? errorText(error) : null;
  return (
    <li className="agent-row">
      <div className="row">
        <strong>{agent.display_name || agent.username}</strong>
        <code className="hint">{agent.username}</code>
        <span className="sp" />
        {confirmDelete ? (
          <>
            <Button kind="danger" busy={busy} onClick={() => void removeAgent()}>
              Wirklich löschen
            </Button>
            <Button onClick={() => setConfirmDelete(false)}>Abbrechen</Button>
          </>
        ) : (
          <Button kind="danger" onClick={() => setConfirmDelete(true)}>
            Agent löschen
          </Button>
        )}
      </div>

      <h3>Schlüssel</h3>
      {agent.keys.length === 0 ? (
        <p className="hint">Noch kein Schlüssel.</p>
      ) : (
        <ul className="list">
          {agent.keys.map((k) => (
            <KeyRow key={k.id} k={k} onRevoke={() => void revoke(k.id)} />
          ))}
        </ul>
      )}

      <Form label={`Schlüssel für ${agent.username} anlegen`} onSubmit={createKey}>
        <div className="row">
          <Field name={`key_label_${agent.id}`} label="Bezeichnung" value={label} onChange={setLabel} error={fieldError(error, "label")} hint="z. B. der Rechner oder Dienst, der den Schlüssel benutzt." />
          <Field name={`key_days_${agent.id}`} label="Läuft ab in (Tage)" type="number" value={days} onChange={setDays} required={false} error={fieldError(error, "expires_in_days")} hint="Leer = läuft nicht ab." />
        </div>
        <ErrorBox error={general} />
        <Button type="submit" busy={busy}>
          Schlüssel anlegen
        </Button>
      </Form>

      {newSecret && (
        <div className="link-box" role="status">
          <p>
            <strong>Neuer Schlüssel</strong> – nur jetzt sichtbar. Der Server speichert nur einen Hash und kann ihn nicht erneut zeigen.
          </p>
          <input readOnly value={newSecret} aria-label={`Neuer Schlüssel für ${agent.username}`} onFocus={(e) => e.currentTarget.select()} />
          <Button onClick={() => void copy()}>{copied ? "Kopiert" : "Kopieren"}</Button>
          <Button onClick={() => setNewSecret(null)}>Schließen</Button>
        </div>
      )}
    </li>
  );
}

function KeyRow({ k, onRevoke }: { k: AgentKey; onRevoke: () => void }) {
  return (
    <li>
      <strong>{k.label}</strong>
      <span className="hint">
        {" "}
        angelegt {formatTime(new Date(k.created_at).toISOString())}
        {k.last_used_at ? `, zuletzt benutzt ${formatTime(new Date(k.last_used_at).toISOString())}` : ", noch nie benutzt"}
        {k.expires_at ? `, läuft ab ${formatTime(new Date(k.expires_at).toISOString())}` : ""}
      </span>{" "}
      <Button kind="danger" onClick={onRevoke}>
        Widerrufen
      </Button>
    </li>
  );
}
