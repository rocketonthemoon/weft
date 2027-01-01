// Pop-up window rules shared by weft's window, app preview iframes, and child windows.
// Untrusted pages may open normal browser windows only after a recent user gesture,
// at a bounded rate, with forced native chrome, zero preload, and never to core.origin.

export const POPUP_GESTURE_MS = 5_000;
export const POPUP_WINDOW_MS = 10_000;
export const POPUP_MAX_PER_WINDOW = 3;
export const POPUP_MAX_OPEN = 3;

export const mayOpenPopup = (url) => url === "" || url === "about:blank" || /^(https?|blob):/i.test(url);

const originOf = (url) => {
  try {
    return new URL(url).origin;
  } catch {
    return "null";
  }
};

/** Forced native chrome and locked-down webPreferences for every pop-up window. */
export function forcedPopupWindowOptions() {
  return {
    autoHideMenuBar: true,
    // The page can ask for frameless/overlay flags and mimic a weft or OS dialog.
    frame: true,
    titleBarStyle: "default",
    transparent: false,
    alwaysOnTop: false,
    kiosk: false,
    fullscreen: false,
    skipTaskbar: false,
    opacity: 1,
    webPreferences: {
      preload: undefined,
      nodeIntegrationInSubFrames: false,
      nodeIntegration: false,
      contextIsolation: true,
      sandbox: true,
      webSecurity: true,
      webviewTag: false,
    },
  };
}

/**
 * Tracks trusted user gestures and enforces pop-up rate + concurrent window caps.
 * Pure JS (no Electron dependency) so every edge case is unit-testable.
 */
export function createPopupLimiter({
  gestureMs = POPUP_GESTURE_MS,
  windowMs = POPUP_WINDOW_MS,
  maxPerWindow = POPUP_MAX_PER_WINDOW,
  maxOpen = POPUP_MAX_OPEN,
  now = () => Date.now(),
} = {}) {
  let lastGesture = -Infinity;
  const openedAt = [];

  const prune = (t) => {
    while (openedAt.length && t - openedAt[0] >= windowMs) openedAt.shift();
  };

  return {
    recordGesture() {
      lastGesture = now();
    },
    hasRecentGesture() {
      const t = now();
      return t - lastGesture >= 0 && t - lastGesture <= gestureMs;
    },
    allow({ openCount = 0 } = {}) {
      const t = now();
      if (openCount >= maxOpen) return false;
      if (!(t - lastGesture >= 0 && t - lastGesture <= gestureMs)) return false;
      prune(t);
      if (openedAt.length >= maxPerWindow) return false;
      openedAt.push(t);
      return true;
    },
    recentCount() {
      prune(now());
      return openedAt.length;
    },
  };
}

/**
 * Applies pop-up, webview, certificate, and Bluetooth restrictions to a WebContents.
 * Returns `{ limiter, openWindows }` so callers can record OOPIF gestures or share limits.
 */
export function guardPopups(contents, {
  stops = () => false,
  coreOrigin = () => "",
  limiter = createPopupLimiter(),
  openWindows = new Set(),
} = {}) {
  const isCore = (url) => {
    const c = coreOrigin();
    return Boolean(c && originOf(url) === c);
  };

  // From the browser, before the page gets it. What a frame itself reports can come after the window that it opens.
  for (const what of ["before-mouse-event", "before-input-event"]) {
    contents.on(what, (_e, input) => {
      if (input?.type === "mouseDown" || input?.type === "rawKeyDown" || input?.type === "keyDown") limiter.recordGesture();
    });
  }
  contents.on("did-create-window", (child) => {
    openWindows.add(child);
    child.once?.("closed", () => openWindows.delete(child));
  });

  contents.setWindowOpenHandler(({ url }) => {
    if (!mayOpenPopup(url) || isCore(url) || stops(url)) return { action: "deny" };
    if (!limiter.allow({ openCount: openWindows.size })) return { action: "deny" };
    return {
      action: "allow",
      overrideBrowserWindowOptions: forcedPopupWindowOptions(),
    };
  });

  contents.on("will-attach-webview", (e) => e.preventDefault());
  // Without an answer Electron would take the first client certificate by itself.
  contents.on("select-client-certificate", (e, _url, _list, answer) => { e.preventDefault(); answer(); });
  contents.on("select-bluetooth-device", (e, _list, answer) => { e.preventDefault(); answer(""); });

  return { limiter, openWindows };
}
