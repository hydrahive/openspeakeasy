import { describe, expect, it } from "vitest";
import { parseRoute, replace } from "./route";

describe("parseRoute", () => {
  it("erkennt die Seiten", () => {
    expect(parseRoute("")).toEqual({ name: "home" });
    expect(parseRoute("#/")).toEqual({ name: "home" });
    expect(parseRoute("#/anmelden")).toEqual({ name: "login" });
    expect(parseRoute("#/geraete")).toEqual({ name: "devices" });
    expect(parseRoute("#/einladungen")).toEqual({ name: "invites" });
    expect(parseRoute("#/passwort")).toEqual({ name: "password" });
    expect(parseRoute("#/verwaltung")).toEqual({ name: "admin" });
    expect(parseRoute("#/einrichtung")).toEqual({ name: "setup" });
  });
  it("liest das Einladungstoken aus dem Fragment", () => {
    expect(parseRoute("#/einladung/abc_DEF-123")).toEqual({ name: "invite", token: "abc_DEF-123" });
    expect(parseRoute("#/einladung/a%2Fb")).toEqual({ name: "invite", token: "a/b" });
  });
  it("unbekannte Adressen führen zur Startseite", () => {
    expect(parseRoute("#/gibt-es-nicht")).toEqual({ name: "home" });
  });
});

describe("replace", () => {
  it("ersetzt den Verlaufseintrag, damit ein Einladungstoken nicht über Zurück erreichbar bleibt", () => {
    window.location.hash = "#/einladung/geheim";
    const before = history.length;
    replace("/");
    expect(window.location.hash).toBe("#/");
    expect(history.length).toBe(before);
    expect(window.location.href).not.toContain("geheim");
  });
});
