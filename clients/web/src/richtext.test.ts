import { describe, expect, it } from "vitest";
import { blockSource, diffLines, highlight, languageOf, parseMessage, splitInlineCode, splitMentions, type Segment } from "./richtext";

const FENCE = "```";
const blocks = (s: Segment[]) => s.filter((x): x is Extract<Segment, { kind: "block" }> => x.kind === "block");

describe("parseMessage: Codeblöcke", () => {
  it("erkennt einen Block mit Sprache; der Quelltext ist byte-genau", () => {
    const code = "def f():\n\treturn  1   \n\n    # Einrückung\t\n";
    const segs = parseMessage(`Vorher\n${FENCE}python\n${code}\n${FENCE}\nNachher`);
    expect(segs.map((s) => s.kind)).toEqual(["text", "block", "text"]);
    const b = blocks(segs)[0]!;
    expect(b.lang).toBe("python");
    expect(blockSource(b)).toBe(code);
    expect(segs[0]).toEqual({ kind: "text", text: "Vorher" });
    expect(segs[2]).toEqual({ kind: "text", text: "Nachher" });
  });

  it("Block ohne Sprache; leerer Block", () => {
    expect(blocks(parseMessage(`${FENCE}\nx\n${FENCE}`))[0]).toEqual({ kind: "block", lang: "", code: "x" });
    expect(blocks(parseMessage(`${FENCE}\n${FENCE}`))[0]).toEqual({ kind: "block", lang: "", code: "" });
  });

  it("ohne Abschluss reicht der Block bis zum Ende, nichts geht verloren", () => {
    const b = blocks(parseMessage(`${FENCE}js\nlet a = 1;\nlet b = 2;`))[0]!;
    expect(b.code).toBe("let a = 1;\nlet b = 2;");
  });

  it("ohne Abschluss: der Text danach gehört noch zum Block und es folgt nichts mehr", () => {
    const segs = parseMessage(`vorher\n${FENCE}js\nlet a = 1;\nnoch Code`);
    expect(segs.map((x) => x.kind)).toEqual(["text", "block"]);
    expect(blocks(segs)[0]!.code).toBe("let a = 1;\nnoch Code");
    // ein Block, dessen Abschluss fehlt, endet am Ende der Nachricht: kein Rest, kein Abschneiden
    const only = parseMessage(`${FENCE}\nA\nB\nC`);
    expect(only).toEqual([{ kind: "block", lang: "", code: "A\nB\nC" }]);
  });

  it("ein Zaun, der exakt am Ende steht, ohne Zeilenumbruch danach", () => {
    expect(parseMessage(`${FENCE}\nx\n${FENCE}`)).toEqual([{ kind: "block", lang: "", code: "x" }]);
    // ein abschließender Zeilenumbruch hinter dem Zaun erzeugt keinen leeren Text
    expect(parseMessage(`${FENCE}\nx\n${FENCE}\n`)).toEqual([{ kind: "block", lang: "", code: "x" }]);
  });

  it("ein längerer Zaun schließt sich erst mit mindestens ebenso vielen; Zäune im Code bleiben Code", () => {
    const inner = `Text mit ${FENCE} mittendrin\n${FENCE}js\nverschachtelt\n${FENCE}`;
    const segs = parseMessage("````\n" + inner + "\n````");
    expect(segs).toHaveLength(1);
    expect(blocks(segs)[0]!.code).toBe(inner);
  });

  it("ein Zaun mit Text dahinter ist kein Zaun", () => {
    const segs = parseMessage(`${FENCE}js\nconst a = 1;\n${FENCE} nicht zu\nweiter`);
    // der Block bleibt offen: Die Zeile mit Text schließt ihn nicht
    expect(blocks(segs)[0]!.code).toBe("const a = 1;\n" + FENCE + " nicht zu\nweiter");
  });

  it("mehrere Blöcke und Text dazwischen", () => {
    const segs = parseMessage(`a\n${FENCE}go\nx\n${FENCE}\nb\n${FENCE}sh\ny\n${FENCE}\nc`);
    expect(segs.map((s) => (s.kind === "block" ? "B:" + s.lang : s.kind === "text" ? "T:" + s.text : "C"))).toEqual(["T:a", "B:go", "T:b", "B:sh", "T:c"]);
  });

  it("Windows-Zeilenenden: Zäune werden erkannt, der Code behält sein \\r", () => {
    const segs = parseMessage(`${FENCE}js\r\nline1\r\nline2\r\n${FENCE}\r\n`);
    expect(blocks(segs)[0]!.code).toBe("line1\r\nline2\r");
  });

  it("Sprache wird kleingeschrieben, Sonderzeichen in der Sprache sind erlaubt (c++, c#)", () => {
    expect(blocks(parseMessage(`${FENCE}C++\nx\n${FENCE}`))[0]!.lang).toBe("c++");
    expect(blocks(parseMessage(`${FENCE}c#\nx\n${FENCE}`))[0]!.lang).toBe("c#");
  });

  it("reiner Text ohne Zäune bleibt unverändert, auch mit Leerzeilen und <script>", () => {
    const s = "Zeile 1\n\n  Zeile 3 <script>alert(1)</script>\n";
    expect(parseMessage(s)).toEqual([{ kind: "text", text: s }]);
  });

  it("Eigenschaft: Quelltext in Block und Text ergeben zusammen nichts Fremdes; Blöcke sind byte-genau (zufällige Eingaben)", () => {
    let seed = 7;
    const rnd = (n: number) => ((seed = (seed * 1103515245 + 12345) % 2147483648), seed % n);
    const pieces = ["a", " ", "\t", "\n", "`", "``", "```", "x y", "\r\n", "é", "😀", "<b>", "+1", "-2"];
    for (let k = 0; k < 500; k++) {
      let code = "";
      for (let i = rnd(12); i > 0; i--) code += pieces[rnd(pieces.length)]!;
      // Der Code darf keine eigene Zaunzeile enthalten, sonst ist er per Definition kein einzelner Block
      if (code.split("\n").some((l) => /^`{3,}\s*$/.test(l.trimEnd()))) continue;
      const segs = parseMessage(`${FENCE}t\n${code}\n${FENCE}`);
      const bs = blocks(segs);
      expect(bs).toHaveLength(1);
      expect(bs[0]!.code).toBe(code);
    }
  });
});

describe("splitInlineCode", () => {
  it("erkennt Code zwischen Rückwärtsstrichen", () => {
    expect(splitInlineCode("nutze `npm ci` hier")).toEqual([
      { kind: "text", text: "nutze " },
      { kind: "code", text: "npm ci" },
      { kind: "text", text: " hier" },
    ]);
  });
  it("ein einzelner Strich ohne Gegenstück bleibt Text; leere Paare auch", () => {
    expect(splitInlineCode("a ` b")).toEqual([{ kind: "text", text: "a ` b" }]);
    expect(splitInlineCode("a `` b")).toEqual([{ kind: "text", text: "a `` b" }]);
  });
  it("kein Code über Zeilengrenzen", () => {
    expect(splitInlineCode("`a\nb`")).toEqual([{ kind: "text", text: "`a\nb`" }]);
  });
  it("Text bleibt vollständig (nichts geht verloren)", () => {
    const s = "x `a` y `b` z ` c";
    const joined = splitInlineCode(s).map((p) => (p.kind === "code" ? "`" + p.text + "`" : (p as { text: string }).text)).join("");
    expect(joined).toBe(s);
  });
  it("HTML im Code bleibt Text", () => {
    expect(splitInlineCode("`<script>x</script>`")).toEqual([{ kind: "code", text: "<script>x</script>" }]);
  });
});

describe("diffLines", () => {
  it("färbt + und -, Kopfzeilen und Hunks; der Text jeder Zeile bleibt unverändert", () => {
    const d = "--- a/x.go\n+++ b/x.go\n@@ -1,3 +1,3 @@\n kontext\n-alt\n+neu\n";
    const lines = diffLines(d);
    expect(lines.map((l) => l.kind)).toEqual(["meta", "meta", "hunk", "ctx", "del", "add", "ctx"]);
    expect(lines.map((l) => l.text).join("\n")).toBe(d);
  });
  it("eine Zeile, die mit --- im Text beginnt, aber ein Entfernen ist, wird als Kopf gewertet: bewusste Vereinfachung", () => {
    expect(diffLines("--- eine entfernte Zeile")[0]!.kind).toBe("meta");
  });
  it("Zeilenreste und leere Eingabe", () => {
    expect(diffLines("")).toEqual([{ kind: "ctx", text: "" }]);
    expect(diffLines("+x\n")[1]!.text).toBe("");
  });
});

describe("highlight", () => {
  const cases: [string, string][] = [
    ["js", 'const x = "a\\"b"; // Kommentar\n/* Block\n über Zeilen */ if (x) { return 1.5e3; }'],
    ["python", 'def f(a):\n    # Kommentar\n    return "s" if a else None  \n'],
    ["go", 'func main() {\n\tfmt.Println("hi") // x\n}\n'],
    ["bash", 'echo "a b" # c\nif [ -f x ]; then exit 1; fi'],
    ["sql", "SELECT a, b FROM t WHERE a = 'x' -- c\nORDER BY b;"],
    ["json", '{"a": [1, 2, true, null], "b": "x"}'],
    ["rust", 'fn main() { let mut x = 5; println!("{}", x); }'],
    ["unbekannt", "irgendein text <b> ` ``` \t \r\n"],
    ["js", ""],
    ["js", 'unbeendeter "string\nund weiter'],
    ["js", "/* nie geschlossen"],
    ["python", "😀 é ü \u0000 \t"],
  ];
  it("INVARIANTE: Die Teile ergeben aneinandergehängt genau den Eingabetext (nichts verändert, gelöscht oder ergänzt)", () => {
    for (const [lang, src] of cases) {
      expect(highlight(src, lang).map((t) => t.text).join("")).toBe(src);
    }
  });
  it("Eigenschaft: Invariante gilt auch für zufälligen Text in jeder Sprache", () => {
    let seed = 99;
    const rnd = (n: number) => ((seed = (seed * 1103515245 + 12345) % 2147483648), seed % n);
    const pieces = ["a", "1", " ", "\n", "\t", '"', "'", "`", "//", "/*", "*/", "#", "--", "\\", "if", "return", "é", "😀", "<", ">", "&", "{", "}", "0x1f", "1.5"];
    const langs = ["js", "py", "go", "sh", "sql", "json", "rust", "nix", ""];
    for (let k = 0; k < 800; k++) {
      let s = "";
      for (let i = rnd(30); i > 0; i--) s += pieces[rnd(pieces.length)]!;
      const lang = langs[rnd(langs.length)]!;
      expect(highlight(s, lang).map((t) => t.text).join("")).toBe(s);
    }
  });
  it("färbt Schlüsselwörter, Zeichenketten, Zahlen und Kommentare", () => {
    const kinds = (src: string, lang: string) => highlight(src, lang).filter((t) => t.kind !== "plain").map((t) => `${t.kind}:${t.text}`);
    expect(kinds('const a = "x"; // c', "js")).toEqual(["keyword:const", 'string:"x"', "comment:// c"]);
    expect(kinds("return 42", "go")).toEqual(["keyword:return", "number:42"]);
    expect(kinds("x = 1 # c", "py")).toEqual(["number:1", "comment:# c"]);
    expect(kinds("SELECT 1", "sql")).toEqual(["keyword:SELECT", "number:1"]);
  });
  it("Schlüsselwörter innerhalb von Namen werden nicht gefärbt", () => {
    expect(highlight("constant iffy format", "js").every((t) => t.kind === "plain")).toBe(true);
  });
  it("eine Zeichenkette endet am Zeilenende, auch ohne schließendes Zeichen", () => {
    const t = highlight('"offen\nnach', "js");
    expect(t[0]).toEqual({ kind: "string", text: '"offen' });
  });
  it("Sprachnamen und Aliase", () => {
    expect(languageOf("TypeScript")).toBe("js");
    expect(languageOf("golang")).toBe("go");
    expect(languageOf("bash")).toBe("sh");
    expect(languageOf("brainfuck")).toBe("");
    expect(languageOf("")).toBe("");
  });
});


describe("splitMentions", () => {
  const texts = (parts: ReturnType<typeof splitMentions>) => parts.map((p) => `${p.kind}:${p.text}`);
  it("markiert genannte Personen als ganzes Wort", () => {
    expect(texts(splitMentions("hallo @anna, schau mal", ["anna"]))).toEqual(["text:hallo ", "mention:@anna", "text:, schau mal"]);
  });
  it("ignoriert Personen, die nicht in der Liste stehen (sonst täuscht die Hervorhebung)", () => {
    expect(texts(splitMentions("hallo @bob", ["anna"]))).toEqual(["text:hallo @bob"]);
    expect(splitMentions("hallo @anna", [])).toEqual([{ kind: "text", text: "hallo @anna" }]);
  });
  it("trifft nicht mitten in einem längeren Namen", () => {
    expect(texts(splitMentions("@annabelle und @anna_x", ["anna"]))).toEqual(["text:@annabelle und @anna_x"]);
  });
  it("trifft nicht in Mailadressen oder Adressen", () => {
    expect(texts(splitMentions("schreib an mail@anna.example oder x@anna", ["anna"]))).toEqual(["text:schreib an mail@anna.example oder x@anna"]);
    expect(texts(splitMentions("@anna.example", ["anna"]))).toEqual(["text:@anna.example"]);
  });
  it("erlaubt Satzzeichen danach, auch einen Punkt am Satzende", () => {
    expect(texts(splitMentions("danke @anna.", ["anna"]))).toEqual(["text:danke ", "mention:@anna", "text:."]);
    expect(texts(splitMentions("(@anna)", ["anna"]))).toEqual(["text:(", "mention:@anna", "text:)"]);
  });
  it("ignoriert die Schreibweise und behält sie im Text", () => {
    expect(texts(splitMentions("Hi @Anna", ["anna"]))).toEqual(["text:Hi ", "mention:@Anna"]);
  });
  it("kennt mehrere Personen und wählt bei Überschneidung den längeren Namen", () => {
    expect(texts(splitMentions("@anna @anna-lena @bob", ["anna", "anna-lena", "bob"]))).toEqual(["mention:@anna", "text: ", "mention:@anna-lena", "text: ", "mention:@bob"]);
  });
  it("behandelt Punkt und Bindestrich im Namen nicht als Muster", () => {
    expect(texts(splitMentions("@a.b und @axb", ["a.b"]))).toEqual(["mention:@a.b", "text: und @axb"]);
    expect(texts(splitMentions("@a-b und @a+b", ["a-b"]))).toEqual(["mention:@a-b", "text: und @a+b"]);
  });
  it("weist Namen mit Sonderzeichen ab, statt sie in ein Muster zu setzen", () => {
    expect(splitMentions("@a.* @(x)", ["a.*", "(x)", ".*"])).toEqual([{ kind: "text", text: "@a.* @(x)" }]);
  });
  it("gibt den Text unverändert zurück, wenn kein @ vorkommt", () => {
    expect(splitMentions("nichts hier", ["anna"])).toEqual([{ kind: "text", text: "nichts hier" }]);
    expect(splitMentions("", ["anna"])).toEqual([{ kind: "text", text: "" }]);
  });
  it("fügt die Stücke wieder zum Original zusammen", () => {
    const t = "a @anna b @bob. c @anna-x @anna";
    expect(splitMentions(t, ["anna", "bob"]).map((p) => p.text).join("")).toBe(t);
  });
});
