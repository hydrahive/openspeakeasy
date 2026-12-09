// Vertrag docs/entwicklung/m2-s5-vertrag.md Abschnitt 11 "Vitest: S6-Erweiterung": sealAccountKey/
// openAccountKey mit 64-Byte-Klartext (statt 32) liefert beide Seeds korrekt getrennt zurück; ein
// 80-Byte-Siegel (altes Gerät ohne S5) wird beim Öffnen erkannt und erzeugt KEINEN Fehler, sondern löst
// Abschnitt 3.4 Fall 2 aus (Aufrufer bekommt undefined für backupKey, nicht eine Exception).
//
// Eigene Testdatei statt pairing.test.ts zu erweitern: Die bestehende Datei prüft ausschließlich die
// S6-Funktionen `sealAccountKey`/`openAccountKey`/`openAccountKeyChecked` (32/80 Byte, UNVERÄNDERT,
// siehe Begründung in pairing.ts) gegen den Go-Prüfwert; diese Datei prüft NUR die neuen S5-Funktionen.

import { describe, expect, it } from "vitest";
import {
  generatePairingKeyPair,
  openAccountAndBackupKey,
  openAccountAndBackupKeyChecked,
  openAccountKey,
  pairingInfo,
  publicKeyFromSeed,
  sealAccountAndBackupKey,
  sealAccountKey,
} from "./pairing";
import { E2EError } from "./errors";

describe("pairing.ts (M2 S5 Erweiterung, Vertrag Abschnitt 2a): 64-Byte-Klartext", () => {
  it("sealAccountAndBackupKey -> openAccountAndBackupKey liefert beide 32-Byte-Seeds korrekt getrennt zurück", async () => {
    const n = await generatePairingKeyPair();
    const deviceId = crypto.getRandomValues(new Uint8Array(16));
    const userId = "@test:example.org";
    const info = pairingInfo(deviceId, userId);
    const accountSeed = crypto.getRandomValues(new Uint8Array(32));
    const backupKey = crypto.getRandomValues(new Uint8Array(32));

    const sealed = await sealAccountAndBackupKey(n.publicKey, info, accountSeed, backupKey);
    expect(sealed.length).toBe(112); // enc (32) ‖ Chiffrat (64 + 16), Vertrag 2a

    const opened = await openAccountAndBackupKey(n.privateKey, info, sealed);
    expect(opened.accountSeed).toEqual(accountSeed);
    expect(opened.backupKey).toEqual(backupKey);
  });

  it("openAccountAndBackupKeyChecked prüft den Kontoschlüssel wie openAccountKeyChecked und liefert beide Seeds", async () => {
    const n = await generatePairingKeyPair();
    const deviceId = crypto.getRandomValues(new Uint8Array(16));
    const userId = "@test:example.org";
    const info = pairingInfo(deviceId, userId);
    const accountSeed = crypto.getRandomValues(new Uint8Array(32));
    const backupKey = crypto.getRandomValues(new Uint8Array(32));
    const accountKey = await publicKeyFromSeed(accountSeed);

    const sealed = await sealAccountAndBackupKey(n.publicKey, info, accountSeed, backupKey);
    const opened = await openAccountAndBackupKeyChecked(n.privateKey, info, sealed, accountKey);
    expect(opened.accountSeed).toEqual(accountSeed);
    expect(opened.backupKey).toEqual(backupKey);
  });

  it("falscher account_key beim erweiterten Öffnen -> E2EError wie bei der S6-Funktion", async () => {
    const n = await generatePairingKeyPair();
    const info = pairingInfo(crypto.getRandomValues(new Uint8Array(16)), "@test:example.org");
    const accountSeed = crypto.getRandomValues(new Uint8Array(32));
    const backupKey = crypto.getRandomValues(new Uint8Array(32));
    const sealed = await sealAccountAndBackupKey(n.publicKey, info, accountSeed, backupKey);
    const falscherAccountKey = new Uint8Array(32).fill(9);
    await expect(openAccountAndBackupKeyChecked(n.privateKey, info, sealed, falscherAccountKey)).rejects.toMatchObject({ code: "account_key_changed" });
  });

  it("sealAccountAndBackupKey lehnt falsche Längen ab", async () => {
    const n = await generatePairingKeyPair();
    const info = pairingInfo(crypto.getRandomValues(new Uint8Array(16)), "@test:example.org");
    await expect(sealAccountAndBackupKey(n.publicKey, info, new Uint8Array(31), new Uint8Array(32))).rejects.toMatchObject({ code: "storage" });
    await expect(sealAccountAndBackupKey(n.publicKey, info, new Uint8Array(32), new Uint8Array(31))).rejects.toMatchObject({ code: "storage" });
  });
});

describe("pairing.ts (M2 S5 Erweiterung, Vertrag Abschnitt 2a): Rückfall bei einem 80-Byte-Siegel (altes Gerät ohne S5)", () => {
  it("openAccountAndBackupKey öffnet ein mit der S6-Funktion versiegeltes (80-Byte, nur accountSeed) Siegel OHNE Fehler und liefert backupKey===undefined", async () => {
    const n = await generatePairingKeyPair();
    const deviceId = crypto.getRandomValues(new Uint8Array(16));
    const userId = "@test:example.org";
    const info = pairingInfo(deviceId, userId);
    const accountSeed = crypto.getRandomValues(new Uint8Array(32));

    // Ein "altes Gerät ohne S5": versiegelt mit der UNVERÄNDERTEN S6-Funktion (32-Byte-Klartext, 80-Byte-Siegel).
    const sealed80 = await sealAccountKey(n.publicKey, info, accountSeed);
    expect(sealed80.length).toBe(80);

    const opened = await openAccountAndBackupKey(n.privateKey, info, sealed80);
    expect(opened.accountSeed).toEqual(accountSeed);
    expect(opened.backupKey).toBeUndefined(); // Vertrag 3.4 Fall 2: kein Fehler, nur kein backup_key
  });

  it("openAccountAndBackupKeyChecked verhält sich beim 80-Byte-Rückfall ebenso (kein Fehler, backupKey undefined)", async () => {
    const n = await generatePairingKeyPair();
    const info = pairingInfo(crypto.getRandomValues(new Uint8Array(16)), "@test:example.org");
    const accountSeed = crypto.getRandomValues(new Uint8Array(32));
    const accountKey = await publicKeyFromSeed(accountSeed);
    const sealed80 = await sealAccountKey(n.publicKey, info, accountSeed);

    const opened = await openAccountAndBackupKeyChecked(n.privateKey, info, sealed80, accountKey);
    expect(opened.accountSeed).toEqual(accountSeed);
    expect(opened.backupKey).toBeUndefined();
  });

  it("die UNVERÄNDERTE S6-Funktion openAccountKey öffnet weiterhin nur 80-Byte-Siegel (Gegenprobe: 112 Byte bleibt für sie ein Fehler)", async () => {
    const n = await generatePairingKeyPair();
    const info = pairingInfo(crypto.getRandomValues(new Uint8Array(16)), "@test:example.org");
    const sealed112 = await sealAccountAndBackupKey(n.publicKey, info, crypto.getRandomValues(new Uint8Array(32)), crypto.getRandomValues(new Uint8Array(32)));
    await expect(openAccountKey(n.privateKey, info, sealed112)).rejects.toBeInstanceOf(E2EError);
  });

  it("eine Länge außer 80/112 bleibt ein Fehler (nicht jede beliebige Länge wird als Rückfall akzeptiert)", async () => {
    const n = await generatePairingKeyPair();
    const info = pairingInfo(crypto.getRandomValues(new Uint8Array(16)), "@test:example.org");
    await expect(openAccountAndBackupKey(n.privateKey, info, new Uint8Array(81))).rejects.toMatchObject({ code: "storage" });
    await expect(openAccountAndBackupKey(n.privateKey, info, new Uint8Array(32))).rejects.toMatchObject({ code: "storage" });
  });
});
