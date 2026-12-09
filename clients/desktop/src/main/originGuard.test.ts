import assert from "node:assert/strict";
import { test } from "node:test";
import { decideNavigation, sameOrigin } from "./originGuard";

const SERVER = "https://example.org";

test("Navigation innerhalb des Server-Ursprungs ist erlaubt", () => {
  assert.equal(decideNavigation("https://example.org/raum/1", SERVER), "allow");
});

test("Einladungslink (Fragment) auf eigenem Server ist erlaubt", () => {
  assert.equal(decideNavigation("https://example.org/#/einladung/abc", SERVER), "allow");
});

test("http/https zu fremdem Ursprung geht nach draußen", () => {
  assert.equal(decideNavigation("https://andere-seite.invalid/", SERVER), "open-external");
  assert.equal(decideNavigation("http://andere-seite.invalid/", SERVER), "open-external");
});

test("fremdes Schema (javascript:) wird abgelehnt, nicht extern geöffnet", () => {
  assert.equal(decideNavigation("javascript:alert(1)", SERVER), "deny");
});

test("file:-Ziel wird abgelehnt", () => {
  assert.equal(decideNavigation("file:///etc/passwd", SERVER), "deny");
});

test("kaputte Ziel-URL wird abgelehnt", () => {
  assert.equal(decideNavigation("::::nicht-geparst", SERVER), "deny");
});

test("unterschiedlicher Port gilt als anderer Ursprung", () => {
  assert.equal(decideNavigation("https://example.org:8443/", SERVER), "open-external");
});

test("sameOrigin vergleicht Schema+Host+Port", () => {
  assert.equal(sameOrigin("https://example.org/a", "https://example.org/b"), true);
  assert.equal(sameOrigin("https://example.org", "http://example.org"), false);
  assert.equal(sameOrigin("kaputt", SERVER), false);
});
