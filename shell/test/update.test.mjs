import assert from "node:assert/strict";
import { test } from "node:test";
import { after, newer } from "../src/update.mjs";

test("which version comes after which", () => {
  assert.ok(after("v0.10.0", "0.9.9"));
  assert.ok(after("0.5.0", "0.5.0-alpha.0"));
  for (const [a, b] of [["v0.5.0", "0.5.0"], ["0.4.9", "0.5.0"], ["0.5.0-beta", "0.5.0"], ["latest", "0.5.0"], ["1.0.0 <b>", "0.5.0"]]) assert.ok(!after(a, b), `${a} is not after ${b}`);
});

test("no answer is no news", async () => {
  const says = (ok, body) => async () => ({ ok, json: async () => body });
  assert.equal(await newer("0.5.0", says(true, { tag_name: "v0.6.0" })), "0.6.0");
  assert.equal(await newer("0.5.0", says(true, { tag_name: 7 })), "");
  assert.equal(await newer("0.5.0", says(false, { tag_name: "v0.6.0" })), "");
  assert.equal(await newer("0.5.0", async () => { throw new Error("offline"); }), "");
});
