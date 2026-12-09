import assert from "node:assert/strict";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { DEFAULT_CONFIG, loadConfig, saveConfig, validateConfig } from "./config";

test("validateConfig liefert Standardwerte für kaputte Eingaben", () => {
  assert.deepEqual(validateConfig(null), DEFAULT_CONFIG);
  assert.deepEqual(validateConfig("kaputt"), DEFAULT_CONFIG);
  assert.deepEqual(validateConfig({}), DEFAULT_CONFIG);
});

test("validateConfig übernimmt gültige Werte", () => {
  const v = validateConfig({ serverOrigin: "https://example.org", windowSize: { width: 1000, height: 700 } });
  assert.deepEqual(v, { serverOrigin: "https://example.org", windowSize: { width: 1000, height: 700 } });
});

test("validateConfig verwirft zu kleine Fenstergrößen", () => {
  const v = validateConfig({ windowSize: { width: 10, height: 10 } });
  assert.deepEqual(v.windowSize, DEFAULT_CONFIG.windowSize);
});

test("validateConfig: leerer serverOrigin wird zu null", () => {
  assert.equal(validateConfig({ serverOrigin: "" }).serverOrigin, null);
});

test("loadConfig liefert Standardwerte, wenn die Datei fehlt", () => {
  const dir = mkdtempSync(join(tmpdir(), "desktop-cfg-"));
  try {
    assert.deepEqual(loadConfig(join(dir, "config.json")), DEFAULT_CONFIG);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("saveConfig schreibt, loadConfig liest zurück", () => {
  const dir = mkdtempSync(join(tmpdir(), "desktop-cfg-"));
  const path = join(dir, "config.json");
  try {
    const cfg = { serverOrigin: "https://example.org", windowSize: { width: 900, height: 600 } };
    saveConfig(path, cfg);
    assert.deepEqual(loadConfig(path), cfg);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("loadConfig liefert Standardwerte bei kaputtem JSON in der Datei", () => {
  const dir = mkdtempSync(join(tmpdir(), "desktop-cfg-"));
  const path = join(dir, "config.json");
  try {
    saveConfig(path, DEFAULT_CONFIG);
    // Datei absichtlich mit kaputtem Inhalt überschreiben.
    writeFileSync(path, "{kaputt", "utf-8");
    assert.deepEqual(loadConfig(path), DEFAULT_CONFIG);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
