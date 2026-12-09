import assert from "node:assert/strict";
import { test } from "node:test";
import { decidePermission } from "./permissions";

const SERVER = "https://example.org";

test("media vom eigenen Server-Ursprung wird gewährt", () => {
  assert.equal(decidePermission("media", SERVER, SERVER, ["audio"]), true);
});

test("notifications vom eigenen Server-Ursprung wird gewährt", () => {
  assert.equal(decidePermission("notifications", SERVER, SERVER), true);
});

test("media von fremdem Ursprung wird abgelehnt", () => {
  assert.equal(decidePermission("media", "https://andere-seite.invalid", SERVER, ["audio"]), false);
});

test("Kamera wird immer abgelehnt, auch vom eigenen Server", () => {
  assert.equal(decidePermission("camera", SERVER, SERVER), false);
});

test("Geolocation wird immer abgelehnt", () => {
  assert.equal(decidePermission("geolocation", SERVER, SERVER), false);
});

test("unbekannte/kaputte Ursprungs-URL wird abgelehnt", () => {
  assert.equal(decidePermission("media", "kaputt", SERVER, ["audio"]), false);
});

test("media mit Kamera (video) wird abgelehnt, auch zusammen mit Audio", () => {
  assert.equal(decidePermission("media", SERVER, SERVER, ["video"]), false);
  assert.equal(decidePermission("media", SERVER, SERVER, ["audio", "video"]), false);
});

test("media ohne Angabe der Art wird abgelehnt", () => {
  assert.equal(decidePermission("media", SERVER, SERVER, []), false);
});
