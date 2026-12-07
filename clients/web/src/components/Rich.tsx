import { Fragment, useState } from "react";
import { blockSource, diffLines, highlight, parseMessage, splitMentions, type Segment } from "../richtext";
import { IconCopy } from "../icons/Icons";

/**
 * Zeigt den Text einer Nachricht: Absätze, Code im Text, Codeblöcke mit Hervorhebung und Kopieren, Diffs.
 * Es wird nie HTML eingesetzt: Alles entsteht aus React-Elementen, der Text bleibt Text.
 */
export function Rich({ body, mentions = [], me }: { body: string; mentions?: readonly string[]; me?: string }) {
  const segs = parseMessage(body);
  return (
    <div className="body">
      {segs.map((s, i) => (
        <Fragment key={i}>{renderSegment(s, mentions, me)}</Fragment>
      ))}
    </div>
  );
}

/** Text mit markierten Erwähnungen. Es entstehen nur React-Elemente; der Text bleibt Text. */
function Text({ text, mentions, me }: { text: string; mentions: readonly string[]; me?: string }) {
  return (
    <span className="txt">
      {splitMentions(text, mentions).map((p, i) =>
        p.kind === "mention" ? (
          <mark key={i} className={"mention" + (me && p.text.slice(1).toLowerCase() === me ? " mention-self" : "")}>
            {p.text}
          </mark>
        ) : (
          <Fragment key={i}>{p.text}</Fragment>
        ),
      )}
    </span>
  );
}

function renderSegment(s: Segment, mentions: readonly string[], me?: string) {
  if (s.kind === "text") return <Text text={s.text} mentions={mentions} me={me} />;
  if (s.kind === "code") return <code className="inline">{s.text}</code>;
  return <CodeBlock seg={s} />;
}

function CodeBlock({ seg }: { seg: Extract<Segment, { kind: "block" }> }) {
  const [copied, setCopied] = useState<"" | "ok" | "fail">("");
  const isDiff = seg.lang === "diff" || seg.lang === "patch";

  async function copy() {
    try {
      // Genau der Quelltext, nicht der gefärbte Text und nicht das, was der Browser beim Markieren ergäbe.
      await navigator.clipboard.writeText(blockSource(seg));
      setCopied("ok");
    } catch {
      setCopied("fail");
    }
    setTimeout(() => setCopied(""), 2000);
  }

  return (
    <figure className="codeblock" data-lang={seg.lang || undefined}>
      <figcaption>
        <span className="lang">{seg.lang || "Text"}</span>
        <span className="codeblock-copy">
          <button type="button" className="icon-action" onClick={() => void copy()} title="Code kopieren" aria-label="Code kopieren">
            <IconCopy aria-hidden="true" size={14} />
          </button>
          {copied === "ok" && <span className="hint">Kopiert</span>}
          {copied === "fail" && <span className="hint">Kopieren nicht möglich</span>}
        </span>
      </figcaption>
      <pre tabIndex={0}>
        <code>
          {isDiff
            ? diffLines(seg.code).map((l, i, all) => (
                <Fragment key={i}>
                  <span className={"d-" + l.kind}>{l.text}</span>
                  {i < all.length - 1 ? "\n" : ""}
                </Fragment>
              ))
            : highlight(seg.code, seg.lang).map((t, i) => (
                <span key={i} className={t.kind === "plain" ? undefined : "t-" + t.kind}>
                  {t.text}
                </span>
              ))}
        </code>
      </pre>
    </figure>
  );
}
