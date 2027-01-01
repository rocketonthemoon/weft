import assert from "node:assert/strict";
import { test } from "node:test";
import {
  createPopupLimiter,
  forcedPopupWindowOptions,
  guardPopups,
  POPUP_GESTURE_MS,
  POPUP_MAX_OPEN,
  POPUP_MAX_PER_WINDOW,
  POPUP_WINDOW_MS,
} from "../src/popups.mjs";

function fakeContents() {
  let openHandler;
  const listeners = new Map();
  const contents = {
    setWindowOpenHandler: (fn) => { openHandler = fn; },
    on: (ev, fn) => {
      if (!listeners.has(ev)) listeners.set(ev, []);
      listeners.get(ev).push(fn);
    },
    emit(ev, ...args) {
      for (const fn of listeners.get(ev) ?? []) fn(...args);
    },
    open(url) {
      return openHandler({ url });
    },
  };
  return contents;
}

function fakeChild() {
  let onClosed;
  return {
    once(ev, fn) { if (ev === "closed") onClosed = fn; },
    close() { onClosed?.(); },
  };
}

test("forcedPopupWindowOptions enforces zero preload, sandbox, and native chrome", () => {
  const opts = forcedPopupWindowOptions();
  assert.equal(opts.frame, true);
  assert.equal(opts.titleBarStyle, "default");
  assert.equal(opts.transparent, false);
  assert.equal(opts.alwaysOnTop, false);
  assert.equal(opts.kiosk, false);
  assert.equal(opts.fullscreen, false);
  assert.equal(opts.skipTaskbar, false);
  assert.equal(opts.opacity, 1);
  assert.deepEqual(opts.webPreferences, {
    preload: undefined,
    nodeIntegrationInSubFrames: false,
    nodeIntegration: false,
    contextIsolation: true,
    sandbox: true,
    webSecurity: true,
    webviewTag: false,
  });
});

test("createPopupLimiter enforces 5s gesture, 3 per 10s rate limit, and 3 open windows", () => {
  let now = 1_000;
  const limiter = createPopupLimiter({ now: () => now });

  // No gesture yet.
  assert.equal(limiter.allow({ openCount: 0 }), false);

  // Gesture expires after 5s.
  limiter.recordGesture();
  now += POPUP_GESTURE_MS;
  assert.equal(limiter.allow({ openCount: 0 }), true);
  now += 1;
  assert.equal(limiter.allow({ openCount: 0 }), false);

  // Max 3 pop-ups per 10s window.
  now = 20_000;
  limiter.recordGesture();
  assert.equal(limiter.allow({ openCount: 0 }), true);
  assert.equal(limiter.allow({ openCount: 0 }), true);
  assert.equal(limiter.allow({ openCount: 0 }), true);
  assert.equal(limiter.allow({ openCount: 0 }), false);

  // After 10s, the sliding window allows pop-ups again (with a fresh gesture).
  now += POPUP_WINDOW_MS;
  limiter.recordGesture();
  assert.equal(limiter.allow({ openCount: POPUP_MAX_OPEN }), false);
  assert.equal(limiter.allow({ openCount: POPUP_MAX_OPEN - 1 }), true);
  assert.equal(POPUP_MAX_PER_WINDOW, 3);
  assert.equal(POPUP_MAX_OPEN, 3);
});

test("guardPopups tracks open windows, denies core.origin/stops/unsafe schemes, and blocks risky events", () => {
  let now = 10_000;
  const limiter = createPopupLimiter({ now: () => now });
  const contents = fakeContents();
  guardPopups(contents, {
    limiter,
    stops: (url) => url.startsWith("https://blocked.example"),
    coreOrigin: () => "http://127.0.0.1:4321",
  });

  // The browser says that the person pressed.
  contents.emit("before-mouse-event", {}, { type: "mouseDown" });

  assert.deepEqual(contents.open("http://127.0.0.1:4321/live/state"), { action: "deny" });
  assert.deepEqual(contents.open("https://blocked.example/"), { action: "deny" });
  assert.deepEqual(contents.open("file:///etc/passwd"), { action: "deny" });
  assert.deepEqual(contents.open("javascript:alert(1)"), { action: "deny" });

  const children = [];
  for (let i = 0; i < 3; i++) {
    assert.equal(contents.open(`https://example.com/${i}`).action, "allow");
    const c = fakeChild();
    children.push(c);
    contents.emit("did-create-window", c);
  }
  // 3 open windows -> denied even after waiting >10s with a fresh gesture.
  now += POPUP_WINDOW_MS + 1;
  contents.emit("before-input-event", {}, { type: "keyDown" });
  assert.deepEqual(contents.open("https://example.com/overflow"), { action: "deny" });

  // Closing one window frees a slot.
  children[0].close();
  assert.equal(contents.open("https://example.com/reopened").action, "allow");

  // Risky events are cancelled.
  let webviewPrevented = false;
  contents.emit("will-attach-webview", { preventDefault: () => { webviewPrevented = true; } });
  assert.equal(webviewPrevented, true);

  let certPrevented = false;
  let certAnswer = "unset";
  contents.emit("select-client-certificate", { preventDefault: () => { certPrevented = true; } }, "https://a.b", [], (v) => { certAnswer = v; });
  assert.equal(certPrevented, true);
  assert.equal(certAnswer, undefined);

  let btPrevented = false;
  let btAnswer = "unset";
  contents.emit("select-bluetooth-device", { preventDefault: () => { btPrevented = true; } }, [], (v) => { btAnswer = v; });
  assert.equal(btPrevented, true);
  assert.equal(btAnswer, "");
});
