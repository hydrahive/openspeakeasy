import assert from "node:assert/strict";
import { test } from "node:test";
import { parseServerAddress } from "./serverAddress";

test("https mit beliebigem Host wird akzeptiert", () => {
  const r = parseServerAddress("https://example.org/pfad?x=1#frag");
  assert.equal(r.ok, true);
  if (r.ok) assert.equal(r.origin, "https://example.org");
});

test("http mit localhost wird akzeptiert (Entwicklung)", () => {
  const r = parseServerAddress("http://localhost:5173");
  assert.equal(r.ok, true);
  if (r.ok) assert.equal(r.origin, "http://localhost:5173");
});

test("http mit 127.0.0.1 wird akzeptiert (Entwicklung)", () => {
  const r = parseServerAddress("http://127.0.0.1:8080");
  assert.equal(r.ok, true);
  if (r.ok) assert.equal(r.origin, "http://127.0.0.1:8080");
});

test("http mit fremdem Host wird abgelehnt", () => {
  const r = parseServerAddress("http://example.org");
  assert.equal(r.ok, false);
});

test("leere Eingabe wird abgelehnt", () => {
  const r = parseServerAddress("   ");
  assert.equal(r.ok, false);
});

test("kaputte URL wird abgelehnt", () => {
  const r = parseServerAddress("nicht-mal-eine-url");
  assert.equal(r.ok, false);
});

test("anderes Schema (ftp) wird abgelehnt", () => {
  const r = parseServerAddress("ftp://example.org");
  assert.equal(r.ok, false);
});

test("javascript-Schema wird abgelehnt", () => {
  const r = parseServerAddress("javascript:alert(1)");
  assert.equal(r.ok, false);
});
