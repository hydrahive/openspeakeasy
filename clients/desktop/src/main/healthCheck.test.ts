import assert from "node:assert/strict";
import { test } from "node:test";
import { checkHealthz, healthzUrl } from "./healthCheck";

test("healthzUrl hängt /healthz an den Ursprung", () => {
  assert.equal(healthzUrl("https://example.org"), "https://example.org/healthz");
});

test("checkHealthz: reachable bei Status 200", async () => {
  const r = await checkHealthz("https://example.org", async () => ({ ok: true, status: 200 }));
  assert.equal(r.reachable, true);
});

test("checkHealthz: nicht reachable bei anderem Status", async () => {
  const r = await checkHealthz("https://example.org", async () => ({ ok: false, status: 503 }));
  assert.equal(r.reachable, false);
  assert.match(r.reason ?? "", /503/);
});

test("checkHealthz: nicht reachable bei Netzwerkfehler", async () => {
  const r = await checkHealthz("https://example.org", async () => {
    throw new Error("ECONNREFUSED");
  });
  assert.equal(r.reachable, false);
  assert.match(r.reason ?? "", /ECONNREFUSED/);
});

test("checkHealthz ruft die richtige URL auf", async () => {
  let called = "";
  await checkHealthz("https://example.org", async (url) => {
    called = url;
    return { ok: true, status: 200 };
  });
  assert.equal(called, "https://example.org/healthz");
});
