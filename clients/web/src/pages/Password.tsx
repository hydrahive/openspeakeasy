import { useState } from "react";
import { api } from "../api";
import type { E2E } from "../e2e";
import { Button, ErrorBox, errorText, Field, fieldError, Form } from "../components/ui";

/** `e2e` (M2 S5, Vertrag 4a): Ist die Verlaufssicherung eingerichtet, wird ihr Schlüssel mit dem neuen
 * Passwort neu eingepackt und in DERSELBEN Anfrage mitgeschickt. Ohne `e2e` ändert sich nur das Passwort. */
export function PasswordPage({ e2e }: { e2e?: E2E | null }) {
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
      const wrap = e2e ? await e2e.rewrapForPasswordChange(current, next).catch(() => undefined) : undefined;
      await api.changePassword(current, next, wrap);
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
