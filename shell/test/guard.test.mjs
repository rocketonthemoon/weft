import assert from "node:assert/strict";
import { test } from "node:test";
import { allowFraming, anywhere, guard, isLoopbackOrigin, mayOpen, noCache, permission, savesFile, shouldNoCache } from "../src/guard.mjs";
import { guardPopups } from "../src/popups.mjs";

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
  beforeSend({ webContentsId: 1, method: "GET", resourceType: "stylesheet", url: "http://localhost:8080/styles.css", requestHeaders: { "If-None-Match": '"v1"', "If-Modified-Since": "now", Accept: "text/css" } }, (r) => { reqOut = r; });
  assert.equal(reqOut.requestHeaders["If-None-Match"], undefined);
  assert.equal(reqOut.requestHeaders["If-Modified-Since"], undefined);
  assert.equal(reqOut.requestHeaders["Cache-Control"], "no-cache");
  assert.equal(reqOut.requestHeaders.Accept, "text/css");

  let otherReqOut;
  beforeSend({ webContentsId: 99, method: "GET", resourceType: "stylesheet", url: "http://localhost:8080/styles.css", requestHeaders: { "If-None-Match": '"v1"' } }, (r) => { otherReqOut = r; });
  assert.deepEqual(otherReqOut, {});

  let resOut;
  headersReceived({ webContentsId: 1, method: "GET", resourceType: "stylesheet", url: "http://localhost:8080/styles.css", responseHeaders: { ETag: ['"v1"'], "Content-Type": ["text/css"] } }, (r) => { resOut = r; });
  assert.equal(resOut.responseHeaders.ETag, undefined);
  assert.deepEqual(resOut.responseHeaders["Cache-Control"], ["no-store, must-revalidate"]);

  // PR-4: shouldNoCache scopes to GET/HEAD document/script/style/font/image, not POST API or media.
  for (const resourceType of ["mainFrame", "subFrame", "document", "stylesheet", "style", "script", "font", "image"]) {
    assert.equal(shouldNoCache({ method: "GET", resourceType }), true, `expected GET ${resourceType} to be no-cache`);
    assert.equal(shouldNoCache({ method: "HEAD", resourceType }), true, `expected HEAD ${resourceType} to be no-cache`);
    let r;
    beforeSend({ webContentsId: 1, method: "GET", resourceType, url: "http://localhost:8080/a", requestHeaders: { "If-None-Match": '"1"' } }, (x) => { r = x; });
    assert.equal(r.requestHeaders["Cache-Control"], "no-cache", `beforeSend GET ${resourceType}`);
    let h;
    headersReceived({ webContentsId: 1, method: "GET", resourceType, url: "http://localhost:8080/a", responseHeaders: { ETag: ['"1"'] } }, (x) => { h = x; });
    assert.deepEqual(h.responseHeaders["Cache-Control"], ["no-store, must-revalidate"], `headersReceived GET ${resourceType}`);
  }
  for (const [method, resourceType] of [
    ["POST", "xhr"],
    ["POST", "script"],
    ["PUT", "xhr"],
    ["DELETE", "xhr"],
    ["GET", "xhr"],
    ["GET", "media"],
    ["HEAD", "media"],
    ["GET", "webSocket"],
  ]) {
    assert.equal(shouldNoCache({ method, resourceType }), false, `expected ${method} ${resourceType} to bypass no-cache`);
    let r;
    beforeSend({ webContentsId: 1, method, resourceType, url: "http://localhost:8080/api", requestHeaders: { "If-None-Match": '"1"', "Cache-Control": "max-age=60" } }, (x) => { r = x; });
    assert.deepEqual(r, {}, `beforeSend ${method} ${resourceType} must be untouched`);
    let h;
    headersReceived({ webContentsId: 1, method, resourceType, url: "http://localhost:8080/api", responseHeaders: { ETag: ['"1"'], "Cache-Control": ["private, max-age=60"] } }, (x) => { h = x; });
    assert.deepEqual(h, {}, `headersReceived ${method} ${resourceType} must be untouched`);
  }
  // subFrame POST still strips framing headers without applying no-store.
  let subPost;
  headersReceived({ webContentsId: 1, method: "POST", resourceType: "subFrame", url: "http://localhost:8080/submit", responseHeaders: { "X-Frame-Options": ["DENY"], "Cache-Control": ["private, max-age=30"] } }, (x) => { subPost = x; });
  assert.equal(subPost.responseHeaders["X-Frame-Options"], undefined);
  assert.deepEqual(subPost.responseHeaders["Cache-Control"], ["private, max-age=30"]);
});

test("guardPopups denies core.origin, enforces gesture, and sets explicit safe webPreferences", () => {
  let openHandler;
  const listeners = new Map();
  const contents = {
    setWindowOpenHandler: (fn) => { openHandler = fn; },
    on: (ev, fn) => { listeners.set(ev, fn); },
  };
  guardPopups(contents, { coreOrigin: () => "http://127.0.0.1:4000" });
  assert.deepEqual(openHandler({ url: "http://127.0.0.1:4000/live/state" }), { action: "deny" });
  // Without a recent user gesture, pop-ups are denied.
  assert.deepEqual(openHandler({ url: "https://example.com/" }), { action: "deny" });
  listeners.get("before-mouse-event")({}, { type: "mouseDown" });
  const ok = openHandler({ url: "https://example.com/" });
  assert.equal(ok.action, "allow");
  assert.equal(ok.overrideBrowserWindowOptions.frame, true);
  assert.equal(ok.overrideBrowserWindowOptions.alwaysOnTop, false);
  assert.equal(ok.overrideBrowserWindowOptions.webPreferences.preload, undefined);
  assert.equal(ok.overrideBrowserWindowOptions.webPreferences.nodeIntegrationInSubFrames, false);
  assert.equal(ok.overrideBrowserWindowOptions.webPreferences.nodeIntegration, false);
  assert.equal(ok.overrideBrowserWindowOptions.webPreferences.contextIsolation, true);
  assert.equal(ok.overrideBrowserWindowOptions.webPreferences.webSecurity, true);
  assert.equal(ok.overrideBrowserWindowOptions.webPreferences.webviewTag, false);
  assert.equal(ok.overrideBrowserWindowOptions.webPreferences.sandbox, true);
});

test("SameSite=None; Secure rewrite is strictly scoped to https loopback origins", () => {
  assert.equal(isLoopbackOrigin("https://localhost:5173"), true);
  assert.equal(isLoopbackOrigin("https://app.localhost:5173"), true);
  assert.equal(isLoopbackOrigin("https://127.0.0.1:5173"), true);
  assert.equal(isLoopbackOrigin("https://[::1]:5173"), true);
  assert.equal(isLoopbackOrigin("https://example.com"), false);
  assert.equal(isLoopbackOrigin("https://localhost.evil.com"), false);
  assert.equal(isLoopbackOrigin("file:///tmp/x"), false);

  let headersReceived;
  let currentApp = "https://example.com";
  const session = {
    webRequest: {
      onBeforeSendHeaders() {},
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
    app: () => currentApp,
    ask: async () => false,
  });

  const cookieHeader = ["sid=1; HttpOnly; SameSite=Lax; Path=/"];
  let nonLoopback;
  headersReceived({ webContentsId: 1, method: "POST", resourceType: "subFrame", url: "https://example.com/login", responseHeaders: { "Set-Cookie": cookieHeader } }, (r) => { nonLoopback = r; });
  assert.deepEqual(nonLoopback.responseHeaders["Set-Cookie"], cookieHeader);

  currentApp = "https://localhost:8443";
  let loopback;
  headersReceived({ webContentsId: 1, method: "POST", resourceType: "subFrame", url: "https://localhost:8443/login", responseHeaders: { "Set-Cookie": cookieHeader } }, (r) => { loopback = r; });
  assert.equal(loopback.responseHeaders["Set-Cookie"][0], "sid=1; HttpOnly; Path=/; SameSite=None; Secure");
});
