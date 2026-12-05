import { useState } from "react";
import { api } from "../api";
import { Button, ErrorBox, errorText, Field, fieldError, Form } from "../components/ui";

export function PasswordPage() {
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [repeat, setRepeat] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [local, setLocal] = useState<string | null>(null);
  const [done, setDone] = useState(false);

  async function submit() {
    setLocal(null);
    setDone(false);
    if (next !== repeat) {
      setLocal("Die beiden neuen Passwörter stimmen nicht überein.");
      return;
    }
    setBusy(true);
    setError(null);
    try {
      await api.changePassword(current, next);
      setDone(true);
      setCurrent("");
      setNext("");
      setRepeat("");
    } catch (e) {
      setError(e);
    } finally {
      setBusy(false);
    }
  }

  const general = error && !fieldError(error, "current_password") && !fieldError(error, "new_password") ? errorText(error) : null;
  return (
    <section className="card">
      <h1>Passwort ändern</h1>
      <p className="lead">Alle anderen Geräte werden dabei abgemeldet.</p>
      <Form label="Passwort ändern" onSubmit={submit}>
        <Field name="current_password" label="Aktuelles Passwort" type="password" value={current} onChange={setCurrent} autoComplete="current-password" error={fieldError(error, "current_password")} />
        <Field name="new_password" label="Neues Passwort" type="password" value={next} onChange={setNext} autoComplete="new-password" hint="Mindestens 10 Zeichen." error={fieldError(error, "new_password")} />
        <Field name="new_password_repeat" label="Neues Passwort wiederholen" type="password" value={repeat} onChange={setRepeat} autoComplete="new-password" error={local ?? undefined} />
        <ErrorBox error={general} />
        {done && (
          <p className="ok-box" role="status">
            Dein Passwort wurde geändert.
          </p>
        )}
        <Button type="submit" kind="primary" busy={busy}>
          Passwort ändern
        </Button>
      </Form>
    </section>
  );
}
