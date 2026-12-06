import { describe, expect, it } from "vitest";
import {
  buildFinishInput,
  canAdvance,
  initialSetupData,
  reachabilityProblem,
  serverDoesTLS,
  loginURL,
  nextStep,
  passwordMismatch,
  prevStep,
  SETUP_STEPS,
  stepIndex,
  TLS_CHOICES,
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

describe("TLS-Wahl (ADR 0011 Scheibe 3: alle vier gebaut)", () => {
  it("off, proxy und self brauchen keine Adresse", () => {
    for (const tls of ["off", "proxy", "self"] as const) {
      expect(reachabilityProblem({ tls, publicBaseURL: "" })).toBeNull();
    }
  });
  it("acme verlangt eine https-Adresse mit Domainnamen (wie config.Load im Server)", () => {
    expect(reachabilityProblem({ tls: "acme", publicBaseURL: "" })).toMatch(/öffentliche Adresse/);
    expect(reachabilityProblem({ tls: "acme", publicBaseURL: "http://chat.example.org" })).toMatch(/https/);
    expect(reachabilityProblem({ tls: "acme", publicBaseURL: "https://192.0.2.7" })).toMatch(/IP-Adresse/);
    expect(reachabilityProblem({ tls: "acme", publicBaseURL: "https://[2001:db8::1]" })).toMatch(/IP-Adresse/);
    expect(reachabilityProblem({ tls: "acme", publicBaseURL: "https://localhost" })).toMatch(/localhost/);
    expect(reachabilityProblem({ tls: "acme", publicBaseURL: "kein url" })).toMatch(/gültige/);
    expect(reachabilityProblem({ tls: "acme", publicBaseURL: " https://chat.example.org " })).toBeNull();
  });
  it("serverDoesTLS: nur self und acme", () => {
    expect(TLS_CHOICES.filter(serverDoesTLS)).toEqual(["self", "acme"]);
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
  it("Schritt 'reachability': acme nur mit passender Adresse", () => {
    expect(canAdvance("reachability", { ...initialSetupData(), tls: "off" })).toBe(true);
    expect(canAdvance("reachability", { ...initialSetupData(), tls: "self" })).toBe(true);
    expect(canAdvance("reachability", { ...initialSetupData(), tls: "acme" })).toBe(false);
    expect(canAdvance("reachability", { ...initialSetupData(), tls: "acme", publicBaseURL: "https://chat.example.org" })).toBe(true);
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

describe("loginURL (Knopf „Zur Anmeldung“ nach dem Abschluss)", () => {
  const loc = { protocol: "http:", host: "127.0.0.1:8080" };
  it("feste öffentliche Adresse gewinnt", () => {
    expect(loginURL({ tls: "acme", publicBaseURL: "https://chat.example.org/" }, loc)).toBe("https://chat.example.org/#/anmelden");
  });
  it("ohne Adresse, aber mit TLS im Server: dieselbe Adresse unter https", () => {
    expect(loginURL({ tls: "self", publicBaseURL: "" }, loc)).toBe("https://127.0.0.1:8080/#/anmelden");
  });
  it("ohne TLS im Server: relativ (wie bisher)", () => {
    expect(loginURL({ tls: "off", publicBaseURL: "" }, loc)).toBe("/#/anmelden");
    expect(loginURL({ tls: "proxy", publicBaseURL: "" }, loc)).toBe("/#/anmelden");
  });
});
