// Unit tests for SSRF subnet coverage and fail-closed DNS lookup behavior in web.mjs.
import assert from "node:assert/strict";
import { test } from "node:test";
import { isNear, isPublic, web } from "../src/web.mjs";

test("special-use IPv4 and IPv6 transition subnets are blocked", () => {
  for (const ip of ["192.0.0.1", "198.18.0.1", "198.19.255.254", "::127.0.0.1", "::10.0.0.1", "64:ff9b::127.0.0.1", "64:ff9b:1::1", "2001::1", "2002:7f00:1::1"]) {
    assert.equal(isNear(ip), true, ip);
  }
  for (const a of ["http://[::127.0.0.1]/", "http://[64:ff9b::127.0.0.1]/", "http://[2001::1]/", "http://[2002:7f00:1::1]/", "http://192.0.0.1/", "http://198.18.0.1/"]) {
    assert.equal(isPublic(a), false, a);
  }
  assert.equal(isNear("1.1.1.1"), false);
  assert.equal(isPublic("https://1.1.1.1/"), true);
});

test("leadsNear fails closed without caching lookup errors and normalizes trailing dots", async () => {
  let before;
  let calls = 0;
  let fail = true;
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
      return { endpoints: [{ address: "93.184.216.34" }] };
    },
  };
  web({ win: { isDestroyed: () => false, contentView: { addChildView() {}, removeChildView() {} }, webContents: { focus() {} } }, session, View: class {}, tell() {}, call() {}, leave() {} });
  const check = (url) => new Promise((ok) => before({ url, webContentsId: 1, resourceType: "mainFrame", id: 1 }, ok));

  assert.deepEqual(await check("https://Example.COM./a"), { cancel: true });
  fail = false;
  assert.deepEqual(await check("https://example.com./b"), { cancel: false });
  assert.deepEqual(await check("https://example.com/c"), { cancel: false });
  assert.equal(calls, 2);
  assert.deepEqual(seenHosts, ["example.com", "example.com"]);
});
