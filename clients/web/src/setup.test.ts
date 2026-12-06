import { describe, expect, it } from "vitest";
import {
  buildFinishInput,
  canAdvance,
  initialSetupData,
  isTLSSelectable,
  nextStep,
  passwordMismatch,
  prevStep,
  SETUP_STEPS,
  stepIndex,
  TLS_COMING_LATER,
  usernamePreview,
  type SetupData,
} from "./setup";

describe("Schrittfolge", () => {
  it("geht in der festen Reihenfolge vorwärts und rückwärts, bleibt an den Enden stehen", () => {
    expect(SETUP_STEPS[0]).toBe("code");
    expect(SETUP_STEPS[SETUP_STEPS.length - 1]).toBe("done");
    expect(nextStep("code")).toBe("servername");
    expect(nextStep("servername")).toBe("reachability");
    expect(nextStep("reachability")).toBe("database");
    expect(nextStep("database")).toBe("owner");
    expect(nextStep("owner")).toBe("summary");
    expect(nextStep("summary")).toBe("done");
    expect(nextStep("done")).toBe("done"); // am Ende bleibt es stehen
    expect(prevStep("code")).toBe("code"); // am Anfang bleibt es stehen
    expect(prevStep("servername")).toBe("code");
  });
  it("stepIndex liefert die Position in der festen Reihenfolge", () => {
    expect(stepIndex("code")).toBe(0);
    expect(stepIndex("done")).toBe(SETUP_STEPS.length - 1);
  });
});

describe("TLS-Wahl (nur off und proxy sind gebaut, Scheibe 3 bringt self/acme)", () => {
  it("off und proxy sind wählbar, self und acme (noch) nicht", () => {
    expect(isTLSSelectable("off")).toBe(true);
    expect(isTLSSelectable("proxy")).toBe(true);
    expect(isTLSSelectable("self")).toBe(false);
    expect(isTLSSelectable("acme")).toBe(false);
  });
  it("TLS_COMING_LATER nennt genau self und acme", () => {
    expect(TLS_COMING_LATER).toEqual(["self", "acme"]);
  });
});

describe("passwordMismatch", () => {
  it("meldet einen Unterschied", () => {
    const d = { ...initialSetupData(), ownerPassword: "a", ownerPasswordRepeat: "b" };
    expect(passwordMismatch(d)).toBe("Die beiden Passwörter stimmen nicht überein.");
  });
  it("ist null, wenn beide gleich sind (auch leer)", () => {
    expect(passwordMismatch(initialSetupData())).toBeNull();
    const d = { ...initialSetupData(), ownerPassword: "x", ownerPasswordRepeat: "x" };
    expect(passwordMismatch(d)).toBeNull();
  });
});

describe("usernamePreview", () => {
  it("baut die Kennung aus Benutzername und Servername, klein geschrieben", () => {
    expect(usernamePreview("Anna", "chat.example.org")).toBe("@anna:chat.example.org");
  });
  it("zeigt Platzhalter, solange die Felder leer sind", () => {
    expect(usernamePreview("", "")).toBe("@name:servername");
  });
});

describe("buildFinishInput", () => {
  it("trimmt Textfelder und lässt die Datenbankadresse bei managed_db leer", () => {
    const d: SetupData = {
      ...initialSetupData(),
      serverName: "  chat.example.org  ",
      publicBaseURL: "  ",
      dataDir: " /var/lib/speakeasy ",
      managedDB: true,
      databaseURL: "postgres://rest-von-vorher.example.org/db", // darf NICHT im Ergebnis landen
      ownerUsername: " Anna ",
      ownerDisplayName: " Anna B. ",
      ownerPassword: "korrektes pferd batterie",
    };
    const out = buildFinishInput(d);
    expect(out).toEqual({
      server_name: "chat.example.org",
      public_base_url: "",
      tls: "off",
      data_dir: "/var/lib/speakeasy",
      managed_db: true,
      database_url: "",
      owner_username: "Anna",
      owner_display_name: "Anna B.",
      owner_password: "korrektes pferd batterie",
    });
  });
  it("übernimmt die Datenbankadresse (getrimmt), wenn managed_db aus ist", () => {
    const d: SetupData = { ...initialSetupData(), serverName: "chat.example.org", dataDir: "/x", managedDB: false, databaseURL: " postgres://db.example.org/x " };
    expect(buildFinishInput(d).database_url).toBe("postgres://db.example.org/x");
  });
});

describe("canAdvance (reine Formprüfung je Schritt, keine Serverantwort)", () => {
  it("Schritt 'code' braucht einen nicht-leeren Code", () => {
    expect(canAdvance("code", initialSetupData())).toBe(false);
    expect(canAdvance("code", { ...initialSetupData(), code: "ABCD1234" })).toBe(true);
    expect(canAdvance("code", { ...initialSetupData(), code: "   " })).toBe(false);
  });
  it("Schritt 'servername' braucht einen nicht-leeren Servernamen", () => {
    expect(canAdvance("servername", initialSetupData())).toBe(false);
    expect(canAdvance("servername", { ...initialSetupData(), serverName: "chat.example.org" })).toBe(true);
  });
  it("Schritt 'reachability' lässt nur eine wählbare TLS-Option zu", () => {
    expect(canAdvance("reachability", { ...initialSetupData(), tls: "off" })).toBe(true);
    expect(canAdvance("reachability", { ...initialSetupData(), tls: "proxy" })).toBe(true);
    expect(canAdvance("reachability", { ...initialSetupData(), tls: "self" })).toBe(false);
    expect(canAdvance("reachability", { ...initialSetupData(), tls: "acme" })).toBe(false);
  });
  it("Schritt 'database' braucht ein Datenverzeichnis, und bei fremder DB auch eine Adresse", () => {
    expect(canAdvance("database", initialSetupData())).toBe(false); // dataDir fehlt
    expect(canAdvance("database", { ...initialSetupData(), dataDir: "/x" })).toBe(true); // managedDB default true
    expect(canAdvance("database", { ...initialSetupData(), dataDir: "/x", managedDB: false })).toBe(false); // Adresse fehlt
    expect(canAdvance("database", { ...initialSetupData(), dataDir: "/x", managedDB: false, databaseURL: "postgres://db.example.org/y" })).toBe(true);
  });
  it("Schritt 'owner' braucht alle Felder und gleiche Passwörter", () => {
    const base = { ...initialSetupData(), ownerUsername: "anna", ownerDisplayName: "Anna", ownerPassword: "korrektes pferd batterie" };
    expect(canAdvance("owner", base)).toBe(false); // Wiederholung fehlt noch
    expect(canAdvance("owner", { ...base, ownerPasswordRepeat: "korrektes pferd batterie" })).toBe(true);
    expect(canAdvance("owner", { ...base, ownerPasswordRepeat: "etwas anderes" })).toBe(false);
  });
  it("Schritt 'summary' und 'done' sind immer fortsetzbar", () => {
    expect(canAdvance("summary", initialSetupData())).toBe(true);
    expect(canAdvance("done", initialSetupData())).toBe(true);
  });
});
