import { useCallback, useEffect, useState } from "react";
import { api, type SessionInfo } from "../api";
import { Button, ErrorBox, errorText, formatTime } from "../components/ui";

export function Devices({ onEndedCurrent }: { onEndedCurrent: () => void }) {
  const [list, setList] = useState<SessionInfo[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      setList((await api.sessions()).sessions);
    } catch (e) {
      setError(errorText(e));
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  async function end(s: SessionInfo) {
    setError(null);
    try {
      await api.endSession(s.id);
      if (s.current) onEndedCurrent();
      else await load();
    } catch (e) {
      setError(errorText(e));
    }
  }

  return (
    <section className="card">
      <h1>Meine Geräte</h1>
      <p className="lead">Auf diesen Geräten bist du angemeldet. Ein Gerät, das du nicht kennst, solltest du abmelden und danach dein Passwort ändern.</p>
      <ErrorBox error={error} />
      {list === null ? (
        <p>Lade …</p>
      ) : (
        <ul className="list">
          {list.map((s) => (
            <li key={s.id}>
              <div>
                <strong>{s.device_name}</strong> {s.current && <span className="badge">dieses Gerät</span>}
                <div className="hint">
                  Angemeldet {formatTime(s.created_at)} · zuletzt aktiv {formatTime(s.last_seen_at)}
                </div>
              </div>
              <Button kind="danger" onClick={() => void end(s)}>
                {s.current ? "Hier abmelden" : "Abmelden"}
              </Button>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
