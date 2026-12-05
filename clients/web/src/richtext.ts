// Zerlegt den Text einer Nachricht in Absätze, Codeblöcke und Code im Text (ADR 0005, Abschnitt 7).
//
// Der Server speichert Text; die Darstellung ist allein Sache des Clients. Nichts hier erzeugt HTML:
// Das Ergebnis sind einfache Datenstrukturen, aus denen die Oberfläche React-Elemente baut.
//
// Zusage für Codeblöcke: Der Quelltext eines Blocks ist **byte-genau** der Text zwischen den Zäunen
// (Zeilenumbrüche, Tabs, Leerzeichen am Zeilenende, auch Zeilen, die wie Zäune aussehen, wenn sie
// mehr Zeichen tragen als der öffnende Zaun).

export type Segment =
  | { kind: "text"; text: string }
  | { kind: "code"; text: string }
  | { kind: "block"; lang: string; code: string };

const FENCE_OPEN = /^(`{3,})[ \t]*([A-Za-z0-9_+.#-]*)[ \t]*$/;

/** Zerlegt in Blöcke (dreifache Zäune) und Text. Fehlt der Abschluss, reicht der Block bis zum Ende. */
export function parseMessage(body: string): Segment[] {
  const lines = body.split("\n");
  const out: Segment[] = [];
  let text: string[] = [];
  const flushText = () => {
    if (text.length === 0) return;
    const joined = text.join("\n");
    for (const s of splitInlineCode(joined)) out.push(s);
    text = [];
  };
  let i = 0;
  while (i < lines.length) {
    const raw = lines[i]!;
    const line = raw.endsWith("\r") ? raw.slice(0, -1) : raw;
    const open = FENCE_OPEN.exec(line);
    if (!open) {
      text.push(raw);
      i++;
      continue;
    }
    const fence = open[1]!;
    const lang = (open[2] ?? "").toLowerCase();
    // Block bis zu einer Zeile, die nur aus mindestens ebenso vielen Zäunen besteht
    let j = i + 1;
    const code: string[] = [];
    let closed = false;
    while (j < lines.length) {
      const l = lines[j]!;
      const t = (l.endsWith("\r") ? l.slice(0, -1) : l).trimEnd();
      if (/^`+$/.test(t) && t.length >= fence.length) {
        closed = true;
        break;
      }
      code.push(l);
      j++;
    }
    flushText();
    out.push({ kind: "block", lang, code: code.join("\n") });
    i = closed ? j + 1 : j;
  }
  flushText();
  return out;
}

/** Code im Text zwischen einzelnen Rückwärtsstrichen. Ein Rest ohne Gegenstück bleibt Text. */
export function splitInlineCode(s: string): Segment[] {
  const out: Segment[] = [];
  let i = 0;
  let buf = "";
  while (i < s.length) {
    if (s[i] === "`") {
      // gleich lange Folge von Strichen als Zaun, auch ``so``
      let n = 0;
      while (s[i + n] === "`") n++;
      const fence = "`".repeat(n);
      const end = s.indexOf(fence, i + n);
      if (n <= 2 && end > i + n && !s.slice(i + n, end).includes("\n")) {
        if (buf) out.push({ kind: "text", text: buf });
        buf = "";
        out.push({ kind: "code", text: s.slice(i + n, end) });
        i = end + n;
        continue;
      }
      buf += fence;
      i += n;
      continue;
    }
    buf += s[i];
    i++;
  }
  if (buf) out.push({ kind: "text", text: buf });
  return out;
}

/** Ein Stück Text, in dem Erwähnungen markiert sind. */
export type MentionPart = { kind: "text"; text: string } | { kind: "mention"; text: string };

/**
 * Zerlegt Text so, dass jede „@name“-Erwähnung einer der genannten Personen ein eigenes Stück ist. Eine
 * Erwähnung gilt nur als ganzes Wort: „@anna“ steht nicht in „@annabelle“ und nicht in „mail@anna.example“.
 * names sind Benutzernamen in Kleinbuchstaben; die Schreibweise im Text spielt keine Rolle.
 */
export function splitMentions(text: string, names: readonly string[]): MentionPart[] {
  const valid = names.filter((n) => /^[a-z0-9][a-z0-9._-]*$/.test(n));
  if (valid.length === 0 || !text.includes("@")) return [{ kind: "text", text }];
  const esc = (n: string) => n.replace(/[.-]/g, (c) => "\\" + c);
  const alt = valid
    .map(esc)
    .sort((a, b) => b.length - a.length)
    .join("|");
  // Davor kein Wortzeichen (sonst wäre es Teil einer Mailadresse), danach kein weiteres Namenszeichen
  // und kein Punkt mit Namenszeichen dahinter („@anna.example“ ist keine Erwähnung von anna).
  const re = new RegExp(`(?<![a-z0-9._@-])@(?:${alt})(?![a-z0-9_-]|\\.[a-z0-9_-])`, "gi");
  const out: MentionPart[] = [];
  let last = 0;
  for (const m of text.matchAll(re)) {
    const at = m.index ?? 0;
    if (at > last) out.push({ kind: "text", text: text.slice(last, at) });
    out.push({ kind: "mention", text: m[0] });
    last = at + m[0].length;
  }
  if (last < text.length) out.push({ kind: "text", text: text.slice(last) });
  return out.length > 0 ? out : [{ kind: "text", text }];
}

/** Der Text eines Blocks so, wie er kopiert wird: genau der Quelltext. */
export function blockSource(seg: Extract<Segment, { kind: "block" }>): string {
  return seg.code;
}

// ---- Hervorhebung ----

export type TokenKind = "plain" | "comment" | "string" | "number" | "keyword" | "add" | "del" | "meta" | "hunk";
export interface Token {
  kind: TokenKind;
  text: string;
}

/** Die Zeilen eines Diffs mit Art; das Zeichen am Zeilenanfang bleibt Teil des Texts. */
export function diffLines(code: string): { kind: "add" | "del" | "meta" | "hunk" | "ctx"; text: string }[] {
  return code.split("\n").map((l) => {
    if (l.startsWith("+++") || l.startsWith("---") || l.startsWith("diff ") || l.startsWith("index ")) return { kind: "meta", text: l };
    if (l.startsWith("@@")) return { kind: "hunk", text: l };
    if (l.startsWith("+")) return { kind: "add", text: l };
    if (l.startsWith("-")) return { kind: "del", text: l };
    return { kind: "ctx", text: l };
  });
}

const KEYWORDS: Record<string, readonly string[]> = {
  js: ["const", "let", "var", "function", "return", "if", "else", "for", "while", "class", "new", "import", "export", "from", "async", "await", "try", "catch", "throw", "true", "false", "null", "undefined", "typeof", "switch", "case", "break", "default"],
  py: ["def", "return", "if", "elif", "else", "for", "while", "class", "import", "from", "as", "with", "try", "except", "raise", "pass", "None", "True", "False", "lambda", "yield", "async", "await", "in", "not", "and", "or", "is"],
  go: ["func", "return", "if", "else", "for", "range", "switch", "case", "default", "type", "struct", "interface", "package", "import", "var", "const", "go", "defer", "chan", "select", "map", "nil", "true", "false", "break", "continue"],
  sh: ["if", "then", "else", "elif", "fi", "for", "do", "done", "while", "case", "esac", "function", "return", "export", "local", "echo", "cd", "exit"],
  json: ["true", "false", "null"],
  sql: ["select", "from", "where", "insert", "into", "values", "update", "set", "delete", "create", "table", "join", "on", "and", "or", "not", "null", "order", "by", "group", "limit", "as"],
  rust: ["fn", "let", "mut", "return", "if", "else", "for", "while", "loop", "match", "struct", "enum", "impl", "trait", "use", "pub", "mod", "true", "false", "self"],
};
const ALIAS: Record<string, string> = {
  javascript: "js", typescript: "js", ts: "js", tsx: "js", jsx: "js", node: "js",
  python: "py", py: "py", golang: "go", bash: "sh", shell: "sh", zsh: "sh", sh: "sh",
  json: "json", sql: "sql", rs: "rust", rust: "rust", go: "go", js: "js",
};
const COMMENT: Record<string, string> = { js: "//", go: "//", rust: "//", py: "#", sh: "#", sql: "--" };

/** Name der Sprache, die der Hervorheber kennt, oder "". */
export function languageOf(lang: string): string {
  return ALIAS[lang.toLowerCase()] ?? "";
}

/**
 * Teilt Quelltext in Teile mit Art. **Invariante:** Die Teile ergeben aneinandergehängt genau den Eingabetext.
 * Der Hervorheber verändert, löscht und ergänzt nie ein Zeichen; er färbt nur. Eine unbekannte Sprache liefert
 * den ganzen Text als einen Teil.
 */
export function highlight(code: string, lang: string): Token[] {
  const l = languageOf(lang);
  if (!l) return [{ kind: "plain", text: code }];
  const kw = new Set(KEYWORDS[l]);
  const line = COMMENT[l];
  const out: Token[] = [];
  const push = (kind: TokenKind, text: string) => {
    if (!text) return;
    const last = out[out.length - 1];
    if (last && last.kind === kind) last.text += text;
    else out.push({ kind, text });
  };
  let i = 0;
  while (i < code.length) {
    const c = code[i]!;
    if (line && code.startsWith(line, i)) {
      const end = code.indexOf("\n", i);
      const e = end === -1 ? code.length : end;
      push("comment", code.slice(i, e));
      i = e;
      continue;
    }
    if (l === "js" && code.startsWith("/*", i)) {
      const end = code.indexOf("*/", i + 2);
      const e = end === -1 ? code.length : end + 2;
      push("comment", code.slice(i, e));
      i = e;
      continue;
    }
    if (c === '"' || c === "'" || (c === "`" && l === "js")) {
      let j = i + 1;
      while (j < code.length && code[j] !== c && code[j] !== "\n") {
        if (code[j] === "\\") j++;
        j++;
      }
      const e = Math.min(j < code.length && code[j] === c ? j + 1 : j, code.length);
      push("string", code.slice(i, e));
      i = e;
      continue;
    }
    if (/[0-9]/.test(c) && !/[A-Za-z_]/.test(code[i - 1] ?? "")) {
      let j = i;
      while (j < code.length && /[0-9A-Za-z_.]/.test(code[j]!)) j++;
      push("number", code.slice(i, j));
      i = j;
      continue;
    }
    if (/[A-Za-z_]/.test(c)) {
      let j = i;
      while (j < code.length && /[A-Za-z0-9_]/.test(code[j]!)) j++;
      const w = code.slice(i, j);
      push(kw.has(l === "sql" ? w.toLowerCase() : w) ? "keyword" : "plain", w);
      i = j;
      continue;
    }
    push("plain", c);
    i++;
  }
  return out;
}
