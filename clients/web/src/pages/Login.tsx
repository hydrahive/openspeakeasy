import { useState } from "react";
import { api, ApiError, type User } from "../api";
import { Button, ErrorBox, errorText, Field, Form } from "../components/ui";
import { setPendingBackupPassword } from "../e2eDevice";

export function Login({ serverName, onDone }: { serverName: string; onDone: (u: User) => void }) {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function submit() {
    setBusy(true);
    setError(null);
    try {
      const r = await api.login(username, password);
      // M2 S5 (Vertrag 3.4/4a): Passwort EINMAL an die Verlaufssicherung reichen; sie verwirft es danach.
      setPendingBackupPassword(password);
      onDone(r.user);
    } catch (e) {
      setError(e instanceof ApiError && e.code === "throttled" ? e.message : errorText(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="card">
      <h1>Anmelden</h1>
      <p className="lead">
        Server: <strong>{serverName}</strong>
      </p>
      <Form label="Anmelden" onSubmit={submit}>
        <Field name="username" label="Benutzername" value={username} onChange={setUsername} autoComplete="username" />
        <Field name="password" label="Passwort" type="password" value={password} onChange={setPassword} autoComplete="current-password" revealable />
        <ErrorBox error={error} />
        <Button type="submit" kind="primary" busy={busy} className="full-width">
          Anmelden
        </Button>
      </Form>
      <p className="hint">Du hast noch kein Konto? Du brauchst einen Einladungslink von jemandem, der diesen Server betreibt.</p>
    </section>
  );
}
