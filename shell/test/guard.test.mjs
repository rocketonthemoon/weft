import assert from "node:assert/strict";
import { test } from "node:test";
import { allowFraming, anywhere, mayOpen, permission, savesFile } from "../src/guard.mjs";

test("only the rules against framing are taken out", () => {
  assert.deepEqual(allowFraming({
    "X-Frame-Options": ["DENY"], "Set-Cookie": ["a=1", "b=2"],
    "content-security-policy": ["default-src 'self'; frame-ancestors 'none'; script-src 'self'", "frame-ancestors 'self'", "img-src *, frame-ancestors a.b"],
  }), { "Set-Cookie": ["a=1", "b=2"], "content-security-policy": ["default-src 'self'; script-src 'self'", "img-src *"] });
});

test("files to save are told from pages", () => {
  assert.ok(savesFile({ "Content-Disposition": ["attachment; filename=a.csv"] }) && savesFile({ "content-type": ["application/zip"] }));
  assert.ok(!savesFile({ "content-type": ["text/html"] }) && !savesFile({ "content-disposition": ["inline"] }) && !savesFile({}));
});

test("windows and permissions", () => {
  assert.ok(mayOpen("https://a.b") && mayOpen("about:blank"));
  assert.ok(!mayOpen("file:///etc/passwd") && !mayOpen("javascript:1") && !mayOpen("vscode://x"));
  assert.ok(permission("fullscreen").free && permission("media").ask);
  assert.deepEqual(permission("openExternal"), {});
  assert.deepEqual(permission("constructor"), {});
});

test("the cookies of an https app hold in a frame, and keep their other rules", () => {
  assert.deepEqual(anywhere({ "Set-Cookie": ["a=1; Path=/; HttpOnly; SameSite=Strict", "secure=x; Secure; Max-Age=5"], Vary: ["Cookie"] }), {
    "Set-Cookie": ["a=1; Path=/; HttpOnly; SameSite=None; Secure", "secure=x; Max-Age=5; SameSite=None; Secure"], Vary: ["Cookie"],
  });
});
