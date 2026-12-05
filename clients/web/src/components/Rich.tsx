import { Fragment, useState } from "react";
import { blockSource, diffLines, highlight, parseMessage, type Segment } from "../richtext";

/**
 * Zeigt den Text einer Nachricht: Absätze, Code im Text, Codeblöcke mit Hervorhebung und Kopieren, Diffs.
 * Es wird nie HTML eingesetzt: Alles entsteht aus React-Elementen, der Text bleibt Text.
 */
export function Rich({ body }: { body: string }) {
  const segs = parseMessage(body);
  return (
    <div className="body">
      {segs.map((s, i) => (
        <Fragment key={i}>{renderSegment(s)}</Fragment>
      ))}
    </div>
  );
}

function renderSegment(s: Segment) {
  if (s.kind === "text") return <span className="txt">{s.text}</span>;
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
        <button type="button" className="linklike" onClick={() => void copy()} aria-label="Code kopieren">
          {copied === "ok" ? "Kopiert" : copied === "fail" ? "Kopieren nicht möglich" : "Kopieren"}
        </button>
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
