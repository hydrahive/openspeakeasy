import { useState } from "react";
import { AgentBadge, Avatar, Button } from "../../components/ui";
import { Rich } from "../../components/Rich";
import { Attachments } from "../../components/Attachments";
import { type AttachmentRef } from "../../attachments";
import { type Message } from "../../timeline";
import { IconEdit, IconReply, IconTrash, IconWarning } from "../../icons/Icons";
import { shortName, timeOf } from "./shared";

export interface Outgoing {
  txn: string;
  body: string;
  /** Erwähnte Konten (Kennungen); bei „Erneut senden“ dieselben. */
  mentions?: string[];
  /** Angehängte Dateien (schon hochgeladen); bei „Erneut senden“ dieselben. */
  attachments?: AttachmentRef[];
  /** Antwort im Faden: Kennung der Ursprungsnachricht */
  thread?: string;
  state: "sending" | "failed";
  error?: string;
}

export function OutgoingView({ o, retry }: { o: Outgoing; retry: (o: Outgoing) => void }) {
  return (
    <article className={"msg mine " + o.state} aria-label="Wird gesendet">
      <div className="body">
        <span className="txt">{o.body}</span>
      </div>
      {o.attachments && o.attachments.length > 0 && (
        <p className="sub">
          {o.attachments.length === 1 ? "1 Datei: " : `${o.attachments.length} Dateien: `}
          {o.attachments.map((a) => a.name).join(", ")}
        </p>
      )}
      <p className="hint">
        {o.state === "sending" ? (
          "Wird gesendet …"
        ) : (
          <>
            Nicht gesendet: {o.error}{" "}
            <button className="linklike" onClick={() => retry(o)}>
              Erneut senden
            </button>
          </>
        )}
      </p>
    </article>
  );
}

/** Anzeigename aus der Mitgliederliste des Raums (Kennung → Name), Fallback Benutzername aus der Kennung
 * selbst, falls die Liste (noch) nicht geladen ist oder die Person nicht mehr Mitglied ist. */
export type NameFor = (sender: string) => string;

export function MessageView(props: {
  msg: Message;
  me: string;
  nameFor?: NameFor;
  /** Agenten S1 (Vertrag A5): Abzeichen „Agent“ am Absender. Ohne diese Prop (z. B. ältere
   * Aufrufer/Tests) erscheint einfach kein Abzeichen. */
  senderIsAgent?: (sender: string) => boolean;
  /** Mensch, dem der Agent gehört (null bei Menschen). Damit darf der Mensch die Nachrichten SEINER Agenten
   * löschen (nicht bearbeiten); der Server prüft dasselbe (Vertrag docs/entwicklung/agenten-s1-vertrag.md). */
  agentOwner?: (sender: string) => string | null;
  change: (type: "chat.edit.v1" | "chat.delete.v1", target: string, body?: string) => Promise<string | null>;
  onThread: (() => void) | undefined;
  inThread?: boolean;
}) {
  const { msg, me } = props;
  const root = msg.root;
  const mine = root.sender.startsWith("@" + me + ":");
  const senderName = props.nameFor ? props.nameFor(root.sender) : shortName(root.sender);
  const senderIsAgent = props.senderIsAgent?.(root.sender) ?? false;
  const [mode, setMode] = useState<"view" | "edit" | "confirm">("view");
  const [draft, setDraft] = useState(msg.body);
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function run(type: "chat.edit.v1" | "chat.delete.v1", body?: string) {
    setBusy(true);
    setErr(null);
    const problem = await props.change(type, root.event_id, body);
    setBusy(false);
    if (problem) setErr(problem);
    else setMode("view");
  }

  // Der Link unten zeigt nur noch bestehende Antworten an (erst sichtbar, wenn es welche gibt); zum
  // Antworten selbst gibt es den Knopf in der Hover-Leiste (showReplyAction), auch bei noch 0 Antworten.
  const showThreadLink = props.onThread && !props.inThread && msg.replyCount > 0;
  const showReplyAction = props.onThread && !props.inThread && !msg.deleted;
  const ownAgent = senderIsAgent && props.agentOwner?.(root.sender) === me;
  const showEdit = mine && !msg.deleted && mode === "view";
  const showDelete = (mine || ownAgent) && !msg.deleted && mode === "view";
  const showEditDelete = showEdit || showDelete;

  return (
    <article className={"msg" + (mine ? " mine" : "") + (msg.deleted ? " deleted" : "")} data-seq={root.seq} data-event={root.event_id}>
      <Avatar name={senderName} size={32} />
      <div className="msg-main">
        <header>
          <strong>{senderName}</strong> {senderIsAgent && <AgentBadge />} <time dateTime={new Date(root.ts).toISOString()}>{timeOf(root.ts)}</time>
          {msg.edited && !msg.deleted && <span className="badge">bearbeitet</span>}
          {mode === "view" && (showEditDelete || showReplyAction) && (
            <span className="msg-actions">
              {showReplyAction && (
                <button type="button" className="icon-action" title="Antworten" aria-label="Antworten" onClick={props.onThread}>
                  <IconReply aria-hidden="true" size={15} />
                </button>
              )}
              {showEdit && (
                <button
                  type="button"
                  className="icon-action"
                  title="Bearbeiten"
                  aria-label="Bearbeiten"
                  onClick={() => {
                    setDraft(msg.body);
                    setMode("edit");
                  }}
                >
                  <IconEdit aria-hidden="true" size={15} />
                </button>
              )}
              {showDelete && (
                <button type="button" className="icon-action" title="Löschen" aria-label="Löschen" onClick={() => setMode("confirm")}>
                  <IconTrash aria-hidden="true" size={15} />
                </button>
              )}
            </span>
          )}
        </header>
        {msg.deleted ? (
          <p className="body gone">Diese Nachricht wurde gelöscht.</p>
        ) : msg.decryptFailed ? (
          // M2 S2 Vertrag Abschnitt 5: Manipulation/falsche Epoche wird sichtbar gemacht, nicht
          // verworfen — an genau dieser Stelle im Verlauf (gleiche seq), dezent mit Warn-Symbol.
          <p className="body e2e-failed">
            <IconWarning aria-hidden="true" size={15} /> Konnte nicht entschlüsselt werden.
          </p>
        ) : mode === "edit" ? (
          <form
            aria-label="Nachricht bearbeiten"
            className="editor"
            onSubmit={(event) => {
              event.preventDefault();
              if (draft.trim()) void run("chat.edit.v1", draft);
            }}
          >
            <label htmlFor={"edit-" + root.seq} className="sr-only">
              Neuer Text
            </label>
            <textarea id={"edit-" + root.seq} value={draft} rows={3} maxLength={16000} onChange={(event) => setDraft(event.target.value)} />
            <p className="hint">Der bisherige Text bleibt gespeichert und abrufbar, bis die Nachricht gelöscht wird. Zum Entfernen eines Geheimnisses: Nachricht löschen.</p>
            <div className="row">
              <Button type="submit" kind="primary" busy={busy} disabled={!draft.trim()}>
                Speichern
              </Button>
              <Button
                onClick={() => {
                  setMode("view");
                  setDraft(msg.body);
                  setErr(null);
                }}
              >
                Abbrechen
              </Button>
            </div>
          </form>
        ) : (
          <>
            {msg.body.trim() !== "" && <Rich body={msg.body} mentions={msg.mentions} me={me} />}
            <Attachments items={msg.attachments} />
          </>
        )}
        {err && (
          <p className="error-box" role="alert">
            {err}
          </p>
        )}
        {!msg.deleted && mode === "confirm" && (
          <div className="confirm" role="alertdialog" aria-label="Löschen bestätigen">
            <p>Diese Nachricht wirklich löschen? Der Text wird endgültig entfernt, auch frühere Fassungen. Wer ihn schon gelesen hat, behält ihn.</p>
            <div className="row">
              <Button kind="danger" busy={busy} onClick={() => void run("chat.delete.v1")}>
                Endgültig löschen
              </Button>
              <Button onClick={() => setMode("view")}>Abbrechen</Button>
            </div>
          </div>
        )}
        {showThreadLink && (
          <footer className="actions">
            <button type="button" className="linklike thread-link" onClick={props.onThread}>
              <IconReply aria-hidden="true" size={14} /> {msg.replyCount === 1 ? "1 Antwort" : `${msg.replyCount} Antworten`}
            </button>
          </footer>
        )}
      </div>
    </article>
  );
}
