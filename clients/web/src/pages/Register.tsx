import { useState } from "react";
import { setPendingBackupPassword } from "../e2eDevice";
import { api, ApiError, type User } from "../api";
import { Button, ErrorBox, errorText, Field, fieldError, Form } from "../components/ui";

export function Register({ token, serverName, onDone }: { token: string; serverName: string; onDone: (u: User) => void }) {
  const [username, setUsername] = useState("");
  const [displayName, setDisplayName] = useState("");
  const [password, setPassword] = useState("");
  const [repeat, setRepeat] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [local, setLocal] = useState<string | null>(null);

  async function submit() {
    setLocal(null);
    if (password !== repeat) {
      setLocal("Die beiden Passwörter stimmen nicht überein.");
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const r = await api.register(token, username, displayName, password);
      // M2 S5 (Vertrag 3.4/4a): Passwort EINMAL an die Verlaufssicherung reichen; sie verwirft es danach.
      setPendingBackupPassword(password);
      onDone(r.user);
    } catch (e) {
      setError(e);
    } finally {
      setBusy(false);
    }
  }

  const general = error instanceof ApiError && !error.field ? errorText(error) : null;
  return (
    <section className="card">
      <h1>Konto anlegen</h1>
      <p className="lead">
        Du wurdest zu <strong>{serverName}</strong> eingeladen.
      </p>
      <Form label="Konto anlegen" onSubmit={submit}>
        <Field
          name="username"
          label="Benutzername"
          value={username}
          onChange={setUsername}
          autoComplete="username"
          hint={`Deine Kennung wird @${username.trim().toLowerCase() || "name"}:${serverName}`}
          error={fieldError(error, "username")}
        />
        <Field name="display_name" label="Anzeigename" value={displayName} onChange={setDisplayName} autoComplete="nickname" error={fieldError(error, "display_name")} />
        <Field
          name="password"
          label="Passwort"
          type="password"
          value={password}
          onChange={setPassword}
          autoComplete="new-password"
          hint="Mindestens 10 Zeichen. Ein langer Satz ist besser als ein kurzes Passwort mit Sonderzeichen."
          error={fieldError(error, "password")}
        />
        <Field name="password_repeat" label="Passwort wiederholen" type="password" value={repeat} onChange={setRepeat} autoComplete="new-password" error={local ?? undefined} />
        <ErrorBox error={general} />
        <Button type="submit" kind="primary" busy={busy}>
          Konto anlegen
        </Button>
      </Form>
    </section>
  );
}
