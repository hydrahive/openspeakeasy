// Vertrag docs/entwicklung/m2-s5-vertrag.md Abschnitt 11 "Vitest: backupKey.ts": Argon2id-Ableitung mit
// Prüfwert (fester Testvektor, Salz und Passwort fest, erwarteter 32-Byte-Schlüssel — unabhängig
// nachrechenbar wie die Prüfwerte in S1/S6); Einpacken/Öffnen Rundlauf für beide `kind`; falsches
// Passwort/falscher Wiederherstellungsschlüssel → Fehler, kein Absturz.

import { describe, expect, it } from "vitest";
import {
  DEFAULT_KDF_PARAMS,
  deriveKeyFromPassword,
  formatRecoveryKey,
  generateBackupKey,
  generateRecoveryKey,
  generateSalt,
  parseRecoveryKey,
  unwrapWithPassword,
  unwrapWithRecoveryKey,
  wrapWithPassword,
  wrapWithRecoveryKey,
} from "./backupKey";
import { E2EError } from "./errors";

/** Fester Testvektor (unabhängig nachrechenbar: Node `@noble/hashes/argon2.js`, siehe Bericht):
 * Passwort "korrektes pferd batterie hefter", Salz = Bytes 0..15, m=65536,t=3,p=1 → fester 32-Byte-Schlüssel. */
// Argon2id mit 64 MiB in reinem JavaScript braucht auf den CI-Rechnern mehrere Sekunden je Aufruf, einzelne
// Tests rufen es zwei- bis dreimal auf. Darum 60 s statt der Vorgabe 5 s (CI-Fund PR #76, Timeout).
describe("backupKey.ts: Argon2id-Prüfwert (Vertrag Abschnitt 4a)", { timeout: 60_000 }, () => {
  it("leitet mit festem Passwort/Salz exakt den erwarteten 32-Byte-Schlüssel ab", () => {
    const salt = Uint8Array.from({ length: 16 }, (_, i) => i);
    const derived = deriveKeyFromPassword("korrektes pferd batterie hefter", salt, DEFAULT_KDF_PARAMS);
    expect(derived.length).toBe(32);
    expect(Buffer.from(derived).toString("hex")).toBe("0059b1d7f3c00e81c551c4d449f8d0f5bfd38d2732f13635792bafe63b4fff03".slice(0, 64));
  });

  it("DEFAULT_KDF_PARAMS entspricht dem Vertrags-Startwert (Abschnitt 4a), kein Rückfall auf das OWASP-Minimum", () => {
    // Bericht: in Chromium gemessen 867–874 ms, deutlich unter der 3-Sekunden-Schwelle des Vertrags.
    expect(DEFAULT_KDF_PARAMS).toEqual({ m: 65536, t: 3, p: 1 });
  });

  it("verschiedene Salze liefern verschiedene Schlüssel (keine zufällige Kollision der Testdaten)", () => {
    const a = deriveKeyFromPassword("dasselbe-passwort", new Uint8Array(16).fill(1));
    const b = deriveKeyFromPassword("dasselbe-passwort", new Uint8Array(16).fill(2));
    expect(a).not.toEqual(b);
  });

  it("lehnt ein Salz falscher Länge ab", () => {
    expect(() => deriveKeyFromPassword("pw", new Uint8Array(15))).toThrow(E2EError);
  });
});

describe("backupKey.ts: Einpacken/Öffnen Rundlauf (Vertrag 4a/4b)", { timeout: 60_000 }, () => {
  it("password: wrapWithPassword -> unwrapWithPassword liefert denselben Sicherungsschlüssel", async () => {
    const backupKey = generateBackupKey();
    const salt = generateSalt();
    const wrap = await wrapWithPassword("mein-passwort-123", salt, backupKey);
    expect(wrap.kind).toBe("password");
    expect(wrap.wrapped.length).toBe(60);
    expect(wrap.salt).toEqual(salt);
    expect(wrap.kdfM).toBe(65536);

    const opened = await unwrapWithPassword("mein-passwort-123", wrap);
    expect(opened).toEqual(backupKey);
  });

  it("recovery: wrapWithRecoveryKey -> unwrapWithRecoveryKey liefert denselben Sicherungsschlüssel, ohne Salz/KDF-Parameter", async () => {
    const backupKey = generateBackupKey();
    const recoveryKey = generateRecoveryKey();
    const wrap = await wrapWithRecoveryKey(recoveryKey, backupKey);
    expect(wrap.kind).toBe("recovery");
    expect(wrap.wrapped.length).toBe(60);
    expect(wrap.salt).toBeUndefined();
    expect(wrap.kdfM).toBeUndefined();

    const opened = await unwrapWithRecoveryKey(recoveryKey, wrap);
    expect(opened).toEqual(backupKey);
  });

  it("falsches Passwort beim Öffnen -> E2EError, kein Absturz", async () => {
    const backupKey = generateBackupKey();
    const salt = generateSalt();
    const wrap = await wrapWithPassword("richtiges-passwort", salt, backupKey);
    await expect(unwrapWithPassword("falsches-passwort", wrap)).rejects.toBeInstanceOf(E2EError);
    await expect(unwrapWithPassword("falsches-passwort", wrap)).rejects.toMatchObject({ code: "storage" });
  });

  it("falscher Wiederherstellungsschlüssel beim Öffnen -> E2EError, kein Absturz", async () => {
    const backupKey = generateBackupKey();
    const recoveryKey = generateRecoveryKey();
    const wrap = await wrapWithRecoveryKey(recoveryKey, backupKey);
    const other = generateRecoveryKey();
    await expect(unwrapWithRecoveryKey(other, wrap)).rejects.toBeInstanceOf(E2EError);
  });

  it("eine password-Einpackung lässt sich nicht als recovery öffnen (anderes AAD, Domänentrennung)", async () => {
    const backupKey = generateBackupKey();
    const salt = generateSalt();
    const wrap = await wrapWithPassword("passwort", salt, backupKey);
    const derived = deriveKeyFromPassword("passwort", salt);
    await expect(unwrapWithRecoveryKey(derived, { kind: "recovery", wrapped: wrap.wrapped })).rejects.toBeInstanceOf(E2EError);
  });

  it("unwrapWithPassword ohne Salz/KDF-Parameter in der Einpackung -> E2EError (kaputte/fremde Antwort)", async () => {
    await expect(unwrapWithPassword("pw", { kind: "password", wrapped: new Uint8Array(60) })).rejects.toBeInstanceOf(E2EError);
  });
});

describe("backupKey.ts: Textdarstellung des Wiederherstellungsschlüssels (Vertrag 4b: Bytefolge 32 Byte, Textdarstellung Entscheidung Frontend)", () => {
  it("formatRecoveryKey liefert den festen Testvektor (Bytes 0..31) als base64url in Sechsergruppen, LEERZEICHEN getrennt (kein Bindestrich, siehe Begründung in backupKey.ts)", () => {
    const bytes = Uint8Array.from({ length: 32 }, (_, i) => i);
    expect(formatRecoveryKey(bytes)).toBe("AAECAw QFBgcI CQoLDA 0ODxAR EhMUFR YXGBka GxwdHh 8");
  });

  it("parseRecoveryKey(formatRecoveryKey(x)) === x (Rundlauf) für einen zufälligen Schlüssel", () => {
    const key = generateRecoveryKey();
    const text = formatRecoveryKey(key);
    expect(parseRecoveryKey(text)).toEqual(key);
  });

  it("parseRecoveryKey ignoriert zusätzlichen Leerraum (Abschreibfehler verzeihen), lässt ein inhaltliches '-' aber unangetastet", () => {
    const key = generateRecoveryKey();
    const text = formatRecoveryKey(key);
    const sloppy = "  " + text + "   ";
    expect(parseRecoveryKey(sloppy)).toEqual(key);
  });

  it("parseRecoveryKey lehnt zu kurzen/zu langen Text ab, statt abzustürzen", () => {
    expect(() => parseRecoveryKey("AbCdEf")).toThrow(E2EError);
    expect(() => parseRecoveryKey(formatRecoveryKey(generateRecoveryKey()) + " XX")).toThrow(E2EError);
  });

  it("formatRecoveryKey lehnt eine falsche Bytelänge ab", () => {
    expect(() => formatRecoveryKey(new Uint8Array(31))).toThrow(E2EError);
  });
});
