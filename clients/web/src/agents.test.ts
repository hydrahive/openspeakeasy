import { describe, expect, it } from "vitest";
import { agentOwnerFromUsername, isAgentUsername } from "./agents";

describe("isAgentUsername", () => {
  it("erkennt einen reinen Benutzernamen mit _von_", () => {
    expect(isAgentUsername("bot_von_till")).toBe(true);
  });

  it("erkennt eine volle Kennung (@name:server) mit _von_", () => {
    expect(isAgentUsername("@bot_von_till:example.org")).toBe(true);
  });

  it("lehnt einen normalen Benutzernamen ab", () => {
    expect(isAgentUsername("anna")).toBe(false);
    expect(isAgentUsername("@anna:example.org")).toBe(false);
  });

  it("lehnt einen leeren String ab", () => {
    expect(isAgentUsername("")).toBe(false);
  });
});

describe("agentOwnerFromUsername", () => {
  it("liefert den Menschen aus einem Agentennamen", () => {
    expect(agentOwnerFromUsername("bot_von_till")).toBe("till");
  });

  it("funktioniert auch mit voller Kennung", () => {
    expect(agentOwnerFromUsername("@bot_von_till:example.org")).toBe("till");
  });

  it("liefert null für einen normalen Namen", () => {
    expect(agentOwnerFromUsername("anna")).toBe(null);
  });

  it("nimmt den Teil NACH dem ersten _von_ (Agentenname selbst darf kein weiteres _von_ enthalten, aber der Code ist robust gegen mehrfaches Vorkommen)", () => {
    expect(agentOwnerFromUsername("a_von_b_von_c")).toBe("b_von_c");
  });
});
