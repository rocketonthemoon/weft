import assert from "node:assert/strict";
import { test } from "node:test";
import { allowFraming, anywhere, guard, guardWindows, mayOpen, noCache, permission, savesFile } from "../src/guard.mjs";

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

test("permission handler scopes mediaTypes, refuses caching null origins, and enforces quiet/core.origin", async () => {
  let reqHandler, checkHandler;
  const session = {
    webRequest: { onBeforeSendHeaders() {}, onHeadersReceived() {} },
    setPermissionRequestHandler: (fn) => { reqHandler = fn; },
    setPermissionCheckHandler: (fn) => { checkHandler = fn; },
  };
  const noop = () => {};
  const wc = { id: 1, session, mainFrame: {}, on: noop, ipc: { on: noop } };
  const hidden = { id: 2 };
  const asks = [];
  guard({
    win: { webContents: wc, isDestroyed: () => false },
    core: { origin: "http://127.0.0.1:4000", secret: "s" },
    app: () => "http://127.0.0.1:3000",
    quiet: (c) => c === hidden,
    ask: async (origin, what) => { asks.push(`${origin} ${what}`); return true; },
  });
  const request = (c, name, details) => new Promise((ok) => reqHandler(c, name, ok, details));

  assert.equal(await request(wc, "media", { requestingUrl: "http://127.0.0.1:3000/", mediaTypes: ["audio"] }), true);
  assert.equal(checkHandler(wc, "media", "http://127.0.0.1:3000/", { mediaType: "audio" }), true);
  assert.equal(checkHandler(wc, "media", "http://127.0.0.1:3000/", { mediaType: "video" }), false);
  assert.equal(checkHandler(hidden, "media", "http://127.0.0.1:3000/", { mediaType: "audio" }), false);
  assert.equal(checkHandler(wc, "fullscreen", "http://127.0.0.1:4000/"), false);
  assert.equal(checkHandler(wc, "fullscreen", "http://127.0.0.1:3000/"), true);

  assert.equal(await request(wc, "geolocation", { requestingUrl: "about:blank" }), true);
  assert.equal(await request(wc, "geolocation", { requestingUrl: "about:blank" }), true);
  assert.equal(asks.filter((a) => a.startsWith("null ")).length, 2);
  assert.equal(checkHandler(wc, "geolocation", "about:blank"), false);
});

test("localhost preview responses strip cache headers and set no-store", () => {
  assert.deepEqual(noCache({
    "Content-Type": ["text/css"],
    ETag: ['"abc"'],
    "Last-Modified": ["Tue, 29 Dec 2026 06:00:00 GMT"],
    "Cache-Control": ["public, max-age=3600"],
    Expires: ["Wed, 30 Dec 2026 06:00:00 GMT"],
    Pragma: ["cache"],
  }), {
    "Content-Type": ["text/css"],
    "Cache-Control": ["no-store, must-revalidate"],
  });

  let beforeSend, headersReceived;
  const session = {
    webRequest: {
      onBeforeSendHeaders: (fn) => { beforeSend = fn; },
      onHeadersReceived: (fn) => { headersReceived = fn; },
    },
    setPermissionRequestHandler() {},
    setPermissionCheckHandler() {},
  };
  const noop = () => {};
  const wc = { id: 1, session, mainFrame: {}, on: noop, ipc: { on: noop } };
  guard({
    win: { webContents: wc, isDestroyed: () => false },
    core: { origin: "http://127.0.0.1:4000", secret: "s" },
    app: () => "http://localhost:8080",
    ask: async () => false,
  });

  let reqOut;
  beforeSend({ webContentsId: 1, url: "http://localhost:8080/styles.css", requestHeaders: { "If-None-Match": '"v1"', "If-Modified-Since": "now", Accept: "text/css" } }, (r) => { reqOut = r; });
  assert.equal(reqOut.requestHeaders["If-None-Match"], undefined);
  assert.equal(reqOut.requestHeaders["If-Modified-Since"], undefined);
  assert.equal(reqOut.requestHeaders["Cache-Control"], "no-cache");
  assert.equal(reqOut.requestHeaders.Accept, "text/css");

  let otherReqOut;
  beforeSend({ webContentsId: 99, url: "http://localhost:8080/styles.css", requestHeaders: { "If-None-Match": '"v1"' } }, (r) => { otherReqOut = r; });
  assert.deepEqual(otherReqOut, {});

  let resOut;
  headersReceived({ webContentsId: 1, resourceType: "stylesheet", url: "http://localhost:8080/styles.css", responseHeaders: { ETag: ['"v1"'], "Content-Type": ["text/css"] } }, (r) => { resOut = r; });
  assert.equal(resOut.responseHeaders.ETag, undefined);
  assert.deepEqual(resOut.responseHeaders["Cache-Control"], ["no-store, must-revalidate"]);
});

test("guardWindows denies core.origin and sets explicit safe webPreferences", () => {
  let openHandler;
  const contents = { setWindowOpenHandler: (fn) => { openHandler = fn; }, on() {} };
  guardWindows(contents, () => false, () => "http://127.0.0.1:4000");
  assert.deepEqual(openHandler({ url: "http://127.0.0.1:4000/live/state" }), { action: "deny" });
  const ok = openHandler({ url: "https://example.com/" });
  assert.equal(ok.action, "allow");
  assert.equal(ok.overrideBrowserWindowOptions.webPreferences.webSecurity, true);
  assert.equal(ok.overrideBrowserWindowOptions.webPreferences.webviewTag, false);
  assert.equal(ok.overrideBrowserWindowOptions.webPreferences.sandbox, true);
});
