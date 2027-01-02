// Unit tests for SSRF subnet coverage and fail-closed DNS lookup behavior in web.mjs.
import assert from "node:assert/strict";
import { test } from "node:test";
import { isNear, isPublic, web, WEB_PARTITION, wipeSession } from "../src/web.mjs";

test("special-use IPv4 and IPv6 transition subnets are blocked", () => {
  for (const ip of ["192.0.0.1", "198.18.0.1", "198.19.255.254", "::127.0.0.1", "::10.0.0.1", "64:ff9b::127.0.0.1", "64:ff9b:1::1", "2001::1", "2002:7f00:1::1", "fec0::1"]) {
    assert.equal(isNear(ip), true, ip);
  }
  for (const a of ["http://[::127.0.0.1]/", "http://[64:ff9b::127.0.0.1]/", "http://[2001::1]/", "http://[2002:7f00:1::1]/", "http://192.0.0.1/", "http://198.18.0.1/"]) {
    assert.equal(isPublic(a), false, a);
  }
  assert.equal(isNear("1.1.1.1"), false);
  assert.equal(isPublic("https://1.1.1.1/"), true);
});

test("a name is looked up each time, fails closed, and is normalized", async () => {
  let before;
  let calls = 0;
  let fail = true;
  let address = "93.184.216.34";
  const seenHosts = [];
  const session = {
    webRequest: {
      onBeforeRequest: (_, fn) => { before = fn; },
      onCompleted() {},
      onErrorOccurred() {},
      onHeadersReceived() {},
    },
    setPermissionRequestHandler() {},
    setPermissionCheckHandler() {},
    on() {},
    resolveProxy: async () => "DIRECT",
    resolveHost: async (host) => {
      calls++;
      seenHosts.push(host);
      if (fail) throw new Error("ERR_NAME_NOT_RESOLVED");
      return { endpoints: [{ address }] };
    },
  };
  web({ win: { isDestroyed: () => false, contentView: { addChildView() {}, removeChildView() {} }, webContents: { focus() {} } }, session, View: class {}, tell() {}, call() {}, leave() {} });
  const check = (url) => new Promise((ok) => before({ url, webContentsId: 1, resourceType: "mainFrame", id: 1 }, ok));

  assert.deepEqual(await check("https://Example.COM./a"), { cancel: true });
  fail = false;
  assert.deepEqual(await check("https://example.com./b"), { cancel: false });
  assert.deepEqual(await check("https://example.com/c"), { cancel: false });
  address = "127.0.0.1"; // the site moves its name to this computer
  assert.deepEqual(await check("https://example.com/d"), { cancel: true });
  assert.equal(calls, 4);
  assert.deepEqual([...new Set(seenHosts)], ["example.com"]);
});

test("external web uses in-memory partition, wipes cleanly, and blocks risky device APIs/WebRTC/downloads", async () => {
  assert.equal(WEB_PARTITION.startsWith("persist:"), false);

  const sessionEvents = new Map();
  let devicePermHandler;
  let btPairingHandler;
  let permReqHandler;
  let permCheckHandler;
  const wiped = [];
  const session = {
    webRequest: {
      onBeforeRequest() {},
      onCompleted() {},
      onErrorOccurred() {},
      onHeadersReceived() {},
    },
    setPermissionRequestHandler: (fn) => { permReqHandler = fn; },
    setPermissionCheckHandler: (fn) => { permCheckHandler = fn; },
    setDevicePermissionHandler: (fn) => { devicePermHandler = fn; },
    setBluetoothPairingHandler: (fn) => { btPairingHandler = fn; },
    on: (ev, fn) => { sessionEvents.set(ev, fn); },
    clearStorageData: async () => { wiped.push("storage"); },
    clearCache: async () => { wiped.push("cache"); },
    clearAuthCache: async () => { wiped.push("auth"); },
  };
  await wipeSession(session);
  assert.deepEqual(wiped, ["storage", "cache", "auth"]);

  const wcEvents = new Map();
  let webrtcPolicy;
  const wc = {
    id: 42,
    isDestroyed: () => false,
    setAudioMuted() {},
    setWebRTCIPHandlingPolicy: (p) => { webrtcPolicy = p; },
    setWindowOpenHandler() {},
    on: (ev, fn) => { wcEvents.set(ev, fn); },
    off() { return this; },
    loadURL: async () => {},
    navigationHistory: { canGoBack: () => false, canGoForward: () => false },
    getURL: () => "https://example.com/",
    getTitle: () => "Example",
    isLoadingMainFrame: () => false,
    setBackgroundThrottling() {},
    isAudioMuted: () => true,
    executeJavaScriptInIsolatedWorld: async () => null,
  };
  class FakeView {
    constructor() { this.webContents = wc; }
    setBackgroundColor() {}
    setBounds() {}
    setVisible() {}
  }

  const tabs = web({
    win: { isDestroyed: () => false, contentView: { addChildView() {}, removeChildView() {} }, webContents: { focus() {} } },
    session,
    View: FakeView,
    tell() {},
    call() {},
    leave() {},
  });

  // Generic and hardware device permissions are all denied.
  assert.equal(await new Promise((ok) => permReqHandler(wc, "media", ok, {})), false);
  assert.equal(permCheckHandler(wc, "media", "https://example.com/"), false);
  assert.equal(devicePermHandler(), false);
  let pairingResp;
  btPairingHandler({}, (r) => { pairingResp = r; });
  assert.deepEqual(pairingResp, { confirmed: false });

  for (const ev of ["select-hid-device", "select-usb-device"]) {
    let prevented = false, picked = "unset";
    sessionEvents.get(ev)({ preventDefault: () => { prevented = true; } }, {}, (id) => { picked = id; });
    assert.equal(prevented, true, ev);
    assert.equal(picked, "", ev);
  }
  {
    let prevented = false, picked = "unset";
    sessionEvents.get("select-serial-port")({ preventDefault: () => { prevented = true; } }, [], wc, (id) => { picked = id; });
    assert.equal(prevented, true, "select-serial-port");
    assert.equal(picked, "", "select-serial-port");
  }
  {
    let prevented = false;
    sessionEvents.get("will-download")({ preventDefault: () => { prevented = true; } }, {}, wc);
    assert.equal(prevented, true, "will-download");
  }

  // Creating a tab enforces WebRTC policy and blocks Bluetooth, client certs, and webview tags.
  await tabs.open("t1", "https://example.com/");
  assert.equal(webrtcPolicy, "disable_non_proxied_udp");
  {
    let prevented = false, picked = "unset";
    wcEvents.get("select-bluetooth-device")({ preventDefault: () => { prevented = true; } }, [], (id) => { picked = id; });
    assert.equal(prevented, true);
    assert.equal(picked, "");
  }
  {
    let prevented = false, picked = "unset";
    wcEvents.get("select-client-certificate")({ preventDefault: () => { prevented = true; } }, "https://example.com/", [], (c) => { picked = c; });
    assert.equal(prevented, true);
    assert.equal(picked, undefined);
  }
  {
    let prevented = false;
    wcEvents.get("will-attach-webview")({ preventDefault: () => { prevented = true; } });
    assert.equal(prevented, true);
  }
});
