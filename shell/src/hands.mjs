// The hands of an agent on the pages of the canvas: real clicks and keys for one page, and what a page logged.
//
// Clicks go to a page by Chromium's own control, wherever the person's pointer is. Keys only reach a page that has the
// focus, so the agent borrows it: the next key of the person goes back to where they were writing, and is typed there.
import { originOf } from "./guard.mjs";

const sleep = (ms) => new Promise((ok) => setTimeout(ok, ms));
const SETTLES = 3000; // ms, until a page has loaded what changed
const MOST = 200;
const MAX_SLOTS = 200;
const MAX_MOTION_MS = 5000;
const MAX_MOTION_FILMING_MS = 10_000;
const MAX_MOTION_FRAMES = 12;
const DEFAULT_MOTION_FRAMES = 6;
const DEFAULT_MOTION_MS = 1000;
const MAX_SLOW_MOTION = 10;
const MAX_SHEET_BYTES = 4 * 1024 * 1024;
const MOTION_SHEET_MAX = { width: 1600, height: 1960 };
const MOTION_LABEL_HEIGHT = 22;
const MOTION_GAP = 8;
const MOTION_CROP_MARGIN = 24;
const MOTION_MEDIA_SETTLE_MS = 100;
const MAX_REPLAY_ELEMENTS = 5000;

/** Validates and normalizes page_motion options. */
export function planMotion(opts = {}) {
  const frames = opts.frames === undefined || opts.frames === null || opts.frames === 0 ? DEFAULT_MOTION_FRAMES : Number(opts.frames);
  if (!Number.isInteger(frames) || frames < 2 || frames > MAX_MOTION_FRAMES) {
    throw new Error(`frames has to be between 2 and ${MAX_MOTION_FRAMES}.`);
  }
  const durationMs = opts.durationMs === undefined || opts.durationMs === null || opts.durationMs === 0 ? DEFAULT_MOTION_MS : Number(opts.durationMs);
  if (!Number.isInteger(durationMs) || durationMs < 1 || durationMs > MAX_MOTION_MS) {
    throw new Error(`durationMs has to be between 1 and ${MAX_MOTION_MS}.`);
  }
  const rawSlow = opts.slowMotion;
  const slowMotion = rawSlow === undefined || rawSlow === null || rawSlow === 0 ? 1 : Number(rawSlow);
  if (!Number.isFinite(slowMotion) || slowMotion < 1 || slowMotion > MAX_SLOW_MOTION) {
    throw new Error(`slowMotion has to be between 1 and ${MAX_SLOW_MOTION}.`);
  }
  const selector = typeof opts.selector === "string" ? opts.selector.trim() : "";
  if (selector.length > 500) {
    throw new Error("selector must be at most 500 characters.");
  }
  const filmingMs = Math.round(durationMs * slowMotion);
  if (filmingMs > MAX_MOTION_FILMING_MS) {
    throw new Error(`durationMs (${durationMs}) × slowMotion (${slowMotion}) takes ${(filmingMs / 1000).toFixed(1)}s, over the ${MAX_MOTION_FILMING_MS / 1000}s cap.`);
  }
  return {
    selector,
    frames,
    durationMs,
    slowMotion,
    reducedMotion: opts.reducedMotion === true,
    filmingMs,
  };
}

/** Computes a contact-sheet grid layout keeping frames as large as possible inside max. */
export function sheetLayout(count, frame, max = MOTION_SHEET_MAX) {
  const fw = Math.max(1, frame.width || 1);
  const fh = Math.max(1, frame.height || 1);
  let best = { columns: 1, rows: count, scale: 0, area: Infinity };
  for (let columns = 1; columns <= count; columns++) {
    const rows = Math.ceil(count / columns);
    const availW = (max.width - MOTION_GAP * (columns + 1)) / columns;
    const availH = (max.height - MOTION_GAP * (rows + 1) - MOTION_LABEL_HEIGHT * rows) / rows;
    const scale = Math.min(availW / fw, availH / fh, 1);
    const area = (columns * fw * scale + MOTION_GAP * columns) * (rows * (fh * scale + MOTION_LABEL_HEIGHT + MOTION_GAP));
    if (scale > best.scale + 1e-9 || (scale > best.scale - 1e-9 && area < best.area)) {
      best = { columns, rows, scale, area };
    }
  }
  const { columns, rows, scale } = best;
  const cellWidth = Math.max(1, Math.floor(fw * scale));
  const cellHeight = Math.max(1, Math.floor(fh * scale));
  const cells = Array.from({ length: count }, (_, index) => ({
    x: MOTION_GAP + (index % columns) * (cellWidth + MOTION_GAP),
    y: MOTION_GAP + Math.floor(index / columns) * (cellHeight + MOTION_LABEL_HEIGHT + MOTION_GAP) + MOTION_LABEL_HEIGHT,
  }));
  return {
    columns,
    rows,
    cellWidth,
    cellHeight,
    width: columns * cellWidth + MOTION_GAP * (columns + 1),
    height: rows * (cellHeight + MOTION_LABEL_HEIGHT) + MOTION_GAP * (rows + 1),
    cells,
  };
}

/** Computes jank / large-gap hints from captured frame timestamps. */
export function buildMotionHints(plan, frames) {
  const hints = [];
  if (frames.length >= 2 && plan.durationMs > 0) {
    const planned = plan.durationMs / (frames.length - 1);
    let widest = 0;
    for (let i = 1; i < frames.length; i++) {
      const gap = frames[i].atMs - frames[i - 1].atMs;
      if (gap > widest) widest = gap;
    }
    if (widest > planned * 1.5 + 10) {
      hints.push(`Capturing couldn't keep up: frames are up to ${Math.round(widest)} ms apart (${Math.round(planned)} ms planned). Pass slowMotion to sample fast motion more finely.`);
    }
  }
  const missed = frames.filter((f) => !f.captured).length;
  if (missed > 0) {
    hints.push(`${missed} frame${missed === 1 ? "" : "s"} could not be captured (blank).`);
  }
  return hints;
}

/** Normalizes console/network levels to log|warn|error|info|debug|network. */
export function normalizeLevel(raw) {
  const l = String(raw ?? "").toLowerCase();
  if (l === "warning") return "warn";
  if (l === "verbose") return "debug";
  if (l === "log" || l === "warn" || l === "error" || l === "info" || l === "debug" || l === "network") return l;
  return l || "info";
}

/** Parses an ISO timestamp or millisecond epoch value. */
export function parseSince(value) {
  if (value === undefined || value === null || value === "") return undefined;
  if (typeof value === "number") return Number.isFinite(value) ? value : undefined;
  const s = String(value).trim();
  if (!s) return undefined;
  if (/^\d+(\.\d+)?$/.test(s)) {
    const n = Number(s);
    return Number.isFinite(n) ? n : undefined;
  }
  const parsed = Date.parse(s);
  return Number.isFinite(parsed) ? parsed : undefined;
}

/** Exact origin boundary comparison via URL.parse (so :8080 never matches :80801). */
export function matchesOrigin(url, targetOrigin) {
  if (!url || !targetOrigin) return false;
  const u = URL.parse(url);
  return Boolean(u && u.origin === targetOrigin);
}

const slotOf = (url) => {
  const u = url ? URL.parse(url) : null;
  return u && /^https?:$/.test(u.protocol) ? u.origin + u.pathname + u.search : "";
};

const formatEntryLine = (e) => {
  const prefix = e.kind === "network" ? "failed request" : e.level;
  const where = e.source ? ` (${e.source}${e.line ? `:${e.line}` : ""})` : "";
  const inFrame = e.frame ? ` [frame: ${e.frame}]` : "";
  return `${prefix}: ${e.text}${where}${inFrame}`;
};

const touchLru = (map, key, value, max = MAX_SLOTS) => {
  if (map.has(key)) map.delete(key);
  map.set(key, value);
  while (map.size > max) map.delete(map.keys().next().value);
  return value;
};

const named = {
  Enter: [13, "\r"], Tab: [9], Escape: [27], Backspace: [8], Delete: [46], Insert: [45],
  Space: [32, " "], ArrowLeft: [37], ArrowUp: [38], ArrowRight: [39], ArrowDown: [40],
  Home: [36], End: [35], PageUp: [33], PageDown: [34],
  F1: [112], F2: [113], F3: [114], F4: [115], F5: [116], F6: [117],
  F7: [118], F8: [119], F9: [120], F10: [121], F11: [122], F12: [123],
};
const modifiers = { alt: 1, control: 2, meta: 4, shift: 8 };
const shiftedKeys = {
  "1": "!", "2": "@", "3": "#", "4": "$", "5": "%", "6": "^", "7": "&", "8": "*", "9": "(", "0": ")",
  "-": "_", "=": "+", "[": "{", "]": "}", "\\": "|", ";": ":", "'": "\"", ",": "<", ".": ">", "/": "?", "`": "~",
};

/** Reads keys such as "Control+a Enter". Gives undefined for what is no key. */
export function readKeys(text) {
  const trimmed = String(text ?? "").trim();
  if (!trimmed) return undefined;
  const parts = trimmed.split(/\s+/);
  if (parts.length > 50) return undefined;
  const out = [];
  for (const part of parts) {
    const names = part === "+" ? ["+"] : part.split(/\+(?=.)/);
    const key = names.pop();
    let mods = 0;
    for (const m of names) {
      const lower = m.toLowerCase();
      if (!Object.hasOwn(modifiers, lower)) return undefined;
      mods |= modifiers[lower];
    }
    if (Object.hasOwn(named, key)) {
      const [code, types] = named[key];
      out.push({ key: key === "Space" ? " " : key, code: key, windowsVirtualKeyCode: code, text: mods & 7 ? undefined : types, modifiers: mods });
    } else if ([...key].length === 1) {
      const up = key.toUpperCase();
      const known = /^[A-Z0-9]$/.test(up);
      let outKey = key;
      let typed = mods & 7 ? undefined : key;
      if (!(mods & 7) && (mods & 8)) {
        if (/^[a-zA-Z]$/.test(key)) {
          outKey = up;
          typed = up;
        } else if (Object.hasOwn(shiftedKeys, key)) {
          outKey = shiftedKeys[key];
          typed = shiftedKeys[key];
        } else if (/^[!@#$%^&*()_+{}|:"<>?~]$/.test(key)) {
          typed = key;
        } else {
          typed = undefined;
        }
      }
      out.push({ key: outKey, code: /^[A-Z]$/.test(up) ? `Key${up}` : known ? `Digit${up}` : "", windowsVirtualKeyCode: known ? up.charCodeAt(0) : 0, text: typed, modifiers: mods, commands: mods & 6 && up === "A" ? ["selectAll"] : undefined });
    } else return undefined;
  }
  return out.length ? out : undefined;
}

/** Without what a query carries: it can hold a key. */
export const plainAddress = (address) => {
  const u = URL.parse(address);
  if (!u || !/^https?:$/.test(u.protocol)) return String(address).slice(0, 60);
  const names = [...new Set(u.searchParams.keys())].slice(0, 10);
  return (u.origin + u.pathname + (names.length ? `?${names.map((n) => `${n}=…`).join("&")}` : "")).slice(0, 300);
};

/**
 * @param {{ win: Electron.BrowserWindow, app: () => string, tell: (m: object) => void, ask: (name: string, what: string, args: unknown[]) => Promise<object | null> }} options
 *   tell: gives weft's page a message; ask: asks the helper in a page
 */
export function hands({ win, app, tell, ask }) {
  const wc = win.webContents;
  const logs = new Map(); // persistent slot key (origin+path+search or frame name) -> structured entries[]
  const frameSlots = new Map(); // frame name -> last slot key
  const came = new Map(); // slot key -> when what it shows began to load
  const touched = new Set(); // names of the pages that the person clicked or typed in since they loaded
  const used = new Set(); // and of those that an agent did: what stands there is not the person's
  const resolveFrame = (frame) => {
    try {
      let cur = frame;
      let nested = false;
      while (cur?.parent && cur.parent !== wc.mainFrame) {
        nested = true;
        cur = cur.parent;
      }
      if (!cur || cur.parent !== wc.mainFrame) return null;
      const name = cur.name;
      if (!/^weft-\d+$/.test(name)) return null;
      const topOrigin = cur.origin || originOf(cur.url ?? "") || app();
      let nestedFrame = "";
      if (nested) {
        const innerOrigin = frame.origin || (frame.url ? originOf(frame.url) : "");
        if (!topOrigin || topOrigin === "null" || !innerOrigin || innerOrigin !== topOrigin) return null;
        nestedFrame = frame.name || (frame.url ? plainAddress(frame.url) : "iframe");
      }
      const key = slotOf(cur.url) || frameSlots.get(name) || name;
      touchLru(frameSlots, name, key);
      return { name, slot: key, frame: nestedFrame };
    } catch {
      return null; // the frame is gone
    }
  };
  const slotForQuery = (name, hintSlot) => {
    const live = wc.mainFrame?.frames?.find?.((f) => {
      try { return f.name === name; } catch { return false; }
    });
    const liveUrl = (() => { try { return live?.url ?? ""; } catch { return ""; } })();
    return slotOf(liveUrl) || slotOf(hintSlot) || frameSlots.get(name) || name;
  };
  const record = (frame, entry) => {
    const resolved = resolveFrame(frame);
    if (!resolved) return;
    const { slot } = resolved;
    const list = logs.get(slot) ?? [];
    touchLru(logs, slot, list);
    const now = Date.now();
    const item = {
      at: now,
      first: now,
      last: now,
      times: 1,
      level: normalizeLevel(entry.level),
      kind: entry.kind === "network" ? "network" : "console",
      text: String(entry.text ?? "").slice(0, 1000),
      source: entry.source ? plainAddress(entry.source) : "",
      line: Number.isFinite(entry.line) && entry.line > 0 ? Math.floor(entry.line) : 0,
      frame: resolved.frame,
      url: entry.url ? plainAddress(entry.url) : "",
      origin: entry.origin || "",
    };
    const prevIdx = list.findIndex((l) =>
      l.kind === item.kind &&
      l.level === item.level &&
      l.frame === item.frame &&
      l.source === item.source &&
      l.line === item.line &&
      l.text === item.text &&
      l.origin === item.origin
    );
    if (prevIdx >= 0) {
      const [prev] = list.splice(prevIdx, 1);
      prev.times++;
      prev.last = now;
      prev.at = now;
      list.push(prev);
    } else {
      list.push(item);
    }
    if (list.length > MOST) list.shift();
  };
  const filterEntries = (entries, opts = {}) => {
    const wantLevel = opts.level ? normalizeLevel(opts.level) : "";
    const wantKind = opts.kind ? String(opts.kind).toLowerCase() : "";
    const sinceMs = parseSince(opts.since);
    const needle = typeof opts.search === "string" ? opts.search.trim().toLowerCase() : "";
    const matched = entries.filter((e) => {
      if (sinceMs !== undefined && e.last < sinceMs) return false;
      if (wantKind && e.kind !== wantKind) return false;
      if (wantLevel) {
        if (wantLevel === "network") {
          if (e.kind !== "network" && e.level !== "network") return false;
        } else if (wantLevel === "log") {
          if (e.level !== "log" && e.level !== "info") return false;
        } else if (e.level !== wantLevel) {
          return false;
        }
      }
      if (needle) {
        const hay = `${e.level} ${e.kind} ${e.text} ${e.source} ${e.line || ""} ${e.frame}`.toLowerCase();
        if (!hay.includes(needle)) return false;
      }
      return true;
    });
    const total = matched.length;
    const limitNum = opts.limit !== undefined && opts.limit !== null && opts.limit !== "" ? Number(opts.limit) : undefined;
    const sliced = Number.isFinite(limitNum) && limitNum > 0 ? matched.slice(-Math.floor(limitNum)) : matched;
    return { entries: sliced, total };
  };
  const clearSlot = (slot) => {
    const existing = logs.get(slot);
    if (!existing) return 0;
    const count = existing.length;
    logs.delete(slot);
    return count;
  };
  const isAppNetworkError = (entry) => {
    const targetOrigin = app();
    if (entry.kind !== "network" || !targetOrigin) return false;
    return entry.origin ? entry.origin === targetOrigin : matchesOrigin(entry.url, targetOrigin);
  };
  wc.on("did-start-navigation", (e) => {
    try {
      if (!e.isMainFrame && !e.isSameDocument && e.frame?.parent === wc.mainFrame && /^weft-\d+$/.test(e.frame.name)) {
        const key = slotOf(e.url) || slotOf(e.frame.url) || frameSlots.get(e.frame.name) || e.frame.name;
        touchLru(frameSlots, e.frame.name, key);
        touchLru(came, key, Date.now());
      }
    } catch { /* the frame is gone */ }
  });
  // The browser's own mark for this, userActivation, stays when a page loads again, and can be on a page that nobody touched.
  wc.on("did-frame-navigate", (_, _url, _code, _text, isMain, processId, routingId) => {
    if (isMain) { touched.clear(); used.clear(); return; }
    const frame = wc.mainFrame?.frames?.find?.((f) => f.processId === processId && f.routingId === routingId);
    if (frame) { touched.delete(frame.name); used.delete(frame.name); }
  });
  wc.on("console-message", (e) => record(e.frame, {
    kind: "console",
    level: e.level,
    text: String(e.message ?? "").slice(0, 1000),
    source: e.sourceId || "",
    line: e.lineNumber,
  }));
  const { webRequest } = wc.session;
  const isCanvasReq = (d) => d.webContentsId === wc.id && d.resourceType !== "mainFrame" && d.frame !== wc.mainFrame;
  webRequest.onCompleted((d) => {
    if (d.statusCode >= 400 && isCanvasReq(d)) {
      const origin = URL.parse(d.url)?.origin ?? "";
      record(d.frame, {
        kind: "network",
        level: "error",
        text: `${d.method} ${plainAddress(d.url)} answered ${d.statusCode}`,
        url: d.url,
        origin,
      });
    }
  });
  // The browser itself stops loading a song or a film, when it is paused for example, and calls that a failure too.
  webRequest.onErrorOccurred((d) => {
    if (d.error !== "net::ERR_ABORTED" && d.resourceType !== "media" && isCanvasReq(d)) {
      const origin = URL.parse(d.url)?.origin ?? "";
      record(d.frame, {
        kind: "network",
        level: "error",
        text: `${d.method} ${plainAddress(d.url)} ${d.error}`,
        url: d.url,
        origin,
      });
    }
  });

  // The control of the frames. Each has a session of its own.
  const { debugger: control } = wc;
  const sessions = new Set();
  let uses = 0; // how often a page was taken under control
  const focusEmulatedSessions = new Set();
  let mainFocusEmulated = false;
  control.on("message", (_, method, p) => {
    if (method === "Target.attachedToTarget") sessions.add(p.sessionId);
    else if (method === "Target.detachedFromTarget") {
      sessions.delete(p.sessionId);
      focusEmulatedSessions.delete(p.sessionId);
    }
  });
  control.on("detach", () => {
    sessions.clear();
    focusEmulatedSessions.clear();
    mainFocusEmulated = false;
  });
  const within = (ms, p) => {
    let late;
    return Promise.race([p, new Promise((_, no) => { late = setTimeout(no, ms, new Error("That page does not answer.")); })]).finally(() => clearTimeout(late));
  };
  const send = (session, method, params, timeoutMs = 5000) => within(timeoutMs, control.sendCommand(method, params, session));
  const disableFocusEmulation = async (sessionId) => {
    if (sessionId) {
      if (!focusEmulatedSessions.has(sessionId)) return;
      focusEmulatedSessions.delete(sessionId);
      if (control.isAttached()) await send(sessionId, "Emulation.setFocusEmulationEnabled", { enabled: false }, 1000).catch(() => {});
      return;
    }
    if (!mainFocusEmulated) return;
    mainFocusEmulated = false;
    if (control.isAttached()) await send(undefined, "Emulation.setFocusEmulationEnabled", { enabled: false }, 1000).catch(() => {});
  };
  async function sessionOf(name) {
    uses++;
    // Now and then the browser never answers the first command after an attach. Another attach helps. Without a limit here
    // the agent would be stuck on every page, until weft starts again.
    for (let tries = 1; !control.isAttached(); tries++) {
      control.attach("1.3");
      try {
        await send(undefined, "Target.setAutoAttach", { autoAttach: true, waitForDebuggerOnStart: false, flatten: true }, 1500);
      } catch (e) {
        if (control.isAttached()) control.detach();
        if (tries === 3) throw e;
      }
    }
    const want = `${name}\n${app()}`;
    const deadline = Date.now() + 4000;
    while (Date.now() < deadline) {
      const list = [...sessions];
      if (list.length) {
        const probeMs = Math.min(500, Math.max(100, deadline - Date.now()));
        const match = await new Promise((resolve) => {
          let left = list.length;
          let done = false;
          for (const s of list) {
            // A page inside the app's page can take the same name, so its place counts too.
            send(s, "Runtime.evaluate", { expression: "window.parent === window.top && window !== window.top ? [window.name, location.origin].join('\\n') : ''", returnByValue: true }, probeMs)
              .then((r) => {
                if (!done && r?.result?.value === want) {
                  done = true;
                  resolve(s);
                }
              })
              .catch(() => null)
              .finally(() => {
                if (--left === 0 && !done) resolve(null);
              });
          }
        });
        if (match) return match;
      }
      await sleep(100);
    }
    throw new Error("That page does not answer.");
  }

  // What the agent is about to press. All other clicks and keys are the person's.
  let expected = [];
  const mine = (name, m) => {
    const now = Date.now();
    expected = expected.filter((x) => x.until > now);
    const i = expected.findIndex((x) => x.name === name && x.key === (m.key === true) && (x.key || (Math.abs(x.x - m.x) < 2 && Math.abs(x.y - m.y) < 2)));
    if (i < 0) {
      if (m.key !== true) pressed();
      if (name === borrowed && !returning && !queue.length) borrowed = ""; // they clicked there, so the focus is theirs
      return false;
    }
    expected.splice(i, 1);
    return true;
  };

  let acting = ""; // the page that the agent uses at this moment
  let borrowed = ""; // the page that has the focus because of the agent
  let own = 0; // keys of the agent that are on their way
  let queue = [];
  let returning = false;
  let returnTimer;
  let replaying = false;
  let typed = 0;
  let wanted = "";
  /** The page on the canvas that has the focus, also if it is in a page inside of that one. "" for weft's own. */
  const place = () => {
    try {
      let f = wc.focusedFrame;
      while (f?.parent && f.parent !== wc.mainFrame) f = f.parent;
      return f?.parent ? f.name || "?" : "";
    } catch { return ""; }
  };
  // For a few seconds after a click in a page the browser lets that page take the focus. If the person writes in weft by
  // then, the page gets no key. weft puts the letter where the person was, as the page could take the focus back at once.
  // Keys after such a one wait in line until it is there, or they would overtake it.
  let writing = false;
  const line = [];
  let arrived; // weft's page has put the last one in its place
  let lining = false;
  const coming = []; // letters on their way to weft's own page, matched in FIFO order
  /** A letter is on its way to weft's own page. Resolves when it is there, or when nothing was heard of it in time. */
  const onItsWay = (key, ms) => {
    const wait = { key };
    wait.there = new Promise((ok) => {
      const timer = setTimeout(() => wait.ok(), ms);
      wait.ok = () => {
        const i = coming.indexOf(wait);
        if (i < 0) return;
        coming.splice(i, 1);
        clearTimeout(timer);
        ok();
      };
    });
    coming.push(wait);
    return wait.there;
  };
  /** Lets go of a key of the person. The next one may have to take another way, and must not overtake it. */
  const passes = (input) => {
    const k = keyOf(input);
    if (input.type !== "keyDown" || !isLetter(k) || place()) return;
    onItsWay(k.key, 600);
  };
  const allThere = async () => { while (coming.length) await coming[0].there; };
  const modifier = /^(Shift|Control|Alt|Meta|AltGraph)$/;
  // AltGr is no shortcut: it writes, such as @ on many keyboards. Windows calls it Control and Alt.
  const keyOf = (input) => { const altgr = input.modifiers?.includes("altgr"); return { key: input.key, control: input.control && !altgr, meta: input.meta, alt: input.alt && !altgr, shift: input.shift }; };
  const isLetter = (k) => [...k.key].length === 1 && !k.control && !k.meta && !k.alt;
  async function inLine(k) {
    line.push(k);
    if (lining) return;
    lining = true;
    await allThere();
    while (line.length) {
      const next = line.shift();
      const at = place();
      if (at) {
        await new Promise((ok) => {
          arrived = ok;
          setTimeout(ok, 2000); // a page that hangs must not hold the keys for ever
          tell({ kind: "took", name: at, key: next.control || next.meta || next.alt ? "" : next.key });
        });
      } else await strike(next);
    }
    lining = false;
  }
  const pressed = () => { if (!acting) writing = false; };
  wc.on("before-input-event", (e, input) => {
    if (replaying || (own > 0 && acting)) return;
    if (input.type === "keyDown") typed = Date.now();
    if (lining || (!borrowed && !acting && writing && place())) {
      e.preventDefault();
      if (input.type === "keyDown" && !modifier.test(input.key)) inLine(keyOf(input));
      return;
    }
    if (returning && borrowed) {
      e.preventDefault();
      if (input.type === "keyDown" && !modifier.test(input.key)) queue.push(keyOf(input));
      return;
    }
    if (!borrowed && !acting && writing) {
      if (input.type === "keyDown" && input.key === "Tab") writing = false; // it may lead into a page. If not, weft says so at once
    }
    if (!borrowed) return passes(input);
    if (!acting && !returning && !queue.length && place() !== borrowed) {
      borrowed = ""; // they clicked somewhere else
      return passes(input);
    }
    // While the agent acts, the focus can be on its way to the page. A key would go with it, so it waits from the start.
    e.preventDefault();
    if (input.type !== "keyDown" || modifier.test(input.key)) return;
    queue.push(keyOf(input));
    if (!acting) giveBack();
  });
  /** Presses a key of the person that was held back. */
  async function strike(k) {
    const types = isLetter(k);
    if (types && (place() || !/^[ -~]$/.test(k.key))) return void (await wc.insertText(k.key).catch(() => {})); // into another page, or a letter that a made key can't carry
    const event = { keyCode: k.key === " " ? "Space" : k.key.replace(/^Arrow/, ""), modifiers: ["control", "meta", "alt", "shift"].filter((x) => k[x]) };
    // Just after the focus has moved, a letter that comes next can get between the parts of this one. So that one waits until
    // this is there. Weft's page is silent if it took the key for something else.
    const there = types && onItsWay(k.key, 300);
    replaying = true;
    wc.sendInputEvent({ type: "keyDown", ...event });
    if (types) wc.sendInputEvent({ type: "char", ...event, keyCode: k.key });
    wc.sendInputEvent({ type: "keyUp", ...event });
    replaying = false;
    await there;
  }
  let handing = false;
  /** Hands the person the keys that waited. New ones wait in the queue until those before them are through. */
  async function hand() {
    if (!returning || handing) return;
    handing = true;
    await allThere();
    while (queue.length) await strike(queue.shift());
    handing = false;
    if (!acting) borrowed = ""; // else the next step has it already
    returning = false;
  }
  function giveBack() {
    if (returning || !borrowed) return;
    returning = true;
    clearTimeout(returnTimer);
    returnTimer = setTimeout(hand, 2000); // weft's page does not answer
    returnTimer.unref?.();
    tell({ kind: "back", name: borrowed });
  }

  const isFrameDirty = async (frame) => {
    if (touched.has(frame?.name)) return true;
    if (used.has(frame?.name)) return false;
    if (typeof frame?.executeJavaScript !== "function") return true;
    try {
      const dirty = await within(500, frame.executeJavaScript(`(() => {
        const DIRTY_KEY = Symbol.for("weft.dirtyEditables");
        const LISTEN_KEY = Symbol.for("weft.dirtyListening");
        const dirtySet = (globalThis[DIRTY_KEY] ||= new WeakSet());
        const listenSet = (globalThis[LISTEN_KEY] ||= new WeakSet());
        const attach = (root) => {
          if (!root || listenSet.has(root)) return;
          listenSet.add(root);
          root.addEventListener("input", (e) => {
            const path = typeof e.composedPath === "function" ? e.composedPath() : [e.target];
            for (const node of path) {
              if (node && node.nodeType === 1 && node.isContentEditable) dirtySet.add(node);
            }
          }, { capture: true, passive: true });
        };
        const seenRoots = new Set();
        const checkRoot = (root, doc) => {
          if (!root || seenRoots.has(root)) return false;
          seenRoots.add(root);
          attach(root);
          const active = root.activeElement ?? doc?.activeElement;
          if (active?.isContentEditable || (active && /^(INPUT|TEXTAREA|SELECT)$/.test(active.tagName))) return true;
          for (const el of root.querySelectorAll("input, textarea")) {
            if (el.type === "checkbox" || el.type === "radio") {
              if (el.checked !== el.defaultChecked) return true;
            } else if (el.value !== el.defaultValue) {
              return true;
            }
          }
          for (const el of root.querySelectorAll("select")) {
            for (const o of el.options) {
              if (o.selected !== o.defaultSelected) return true;
            }
          }
          for (const el of root.querySelectorAll("[contenteditable]")) {
            if (el.isContentEditable && dirtySet.has(el)) return true;
          }
          for (const el of root.querySelectorAll("*")) {
            if (el.shadowRoot && checkRoot(el.shadowRoot, doc)) return true;
            if (el.localName === "iframe") {
              try {
                const sub = el.contentDocument;
                if (sub && checkRoot(sub, sub)) return true;
              } catch { /* cross-origin iframe */ }
            }
          }
          return false;
        };
        return checkRoot(document, document);
      })()`));
      return Boolean(dirty);
    } catch {
      return true;
    }
  };

  return {
    mine,
    pressed,
    writes(on) { writing = on; },
    /** Somebody clicked or typed in this page, or in a page inside of it. */
    touch(name) { touched.add(name); },
    /** A key that a page had taken is where the person writes now. */
    took() { arrived?.(); },
    /** A letter has arrived in weft's own page. */
    came(key) { coming.find((c) => c.key === key)?.ok(); },
    /** The page is being used by the agent right now, so what happens there is not the person's. */
    acts: (name) => acting === name,
    /** A link that would open a window or leave the app. For an agent it opens nothing; it hears where it goes. */
    stops(url) {
      if (!acting) return false;
      wanted = plainAddress(url);
      return true;
    },
    /** weft's page has put the focus back: what the person typed meanwhile goes there. to: the page it is in, or "" for weft's own. */
    async returned(to = "") {
      if (!returning) return;
      clearTimeout(returnTimer);
      // The browser hears of the focus a little later. Before that, a letter would take another way than the keys around it, and could overtake them.
      for (let i = 0; i < 50 && place() !== to; i++) await sleep(10);
      await hand();
    },
    /** @param {{ kind: "click" | "rightClick" | "hover" | "drag" | "wheel" | "text" | "keys", x?: number, y?: number, toX?: number, toY?: number, from?: { x: number, y: number }, to?: { x: number, y: number }, dx?: number, dy?: number, deltaX?: number, deltaY?: number, count?: number, element?: string | object, add?: boolean, text?: string, borrow?: boolean }} m  text: what is typed, or the keys */
    async act(name, m) {
      if (acting) return { no: "weft is still busy on another page." };
      // Somebody who is writing is not disturbed in the middle of a word.
      for (let i = 0; i < 30 && Date.now() - typed < 400; i++) await sleep(50);
      const keys = m.kind === "keys" ? readKeys(m.text) : undefined;
      if (m.kind === "keys" && !keys) return { no: "weft does not know these keys. Write them like Enter, ArrowDown or Control+a." };
      acting = name;
      if (!touched.has(name)) used.add(name);
      wanted = "";
      let usedFocusSession = null;
      let failed = false;
      try {
        const s = await sessionOf(name);
        // The focus may still be on its way back to the person from the step before.
        for (let i = 0; i < 100 && returning; i++) await sleep(10);
        if (m.borrow === true || place() !== name) {
          // A key that was pressed just now is still on its way to where the person writes. It must arrive before the focus goes.
          for (let i = 0; i < 40 && Date.now() - typed < 50 || i < 120 && coming.length; i++) await sleep(5);
          borrowed = name;
        }
        if (m.kind === "text") {
          // The helper in the page does it at one moment, so that no key of the person can come between.
          const r = await ask(name, "write", [m.element, m.add === true, String(m.text ?? "")]);
          await sleep(60);
          if (!r || r.no) failed = true;
          return r ?? { no: "That page does not answer." };
        }
        if (m.kind === "keys") {
          // BlockingFocusWithoutUserActivation blocks script window.focus() without activation,
          // so focus the iframe element from the top frame with userGesture=true and enable focus emulation on the main target and frame session.
          if (!mainFocusEmulated && control.isAttached()) {
            mainFocusEmulated = true;
            await send(undefined, "Emulation.setFocusEmulationEnabled", { enabled: true }).catch(() => { mainFocusEmulated = false; });
          }
          const focusFrame = async () => {
            const elFrame = wc.mainFrame;
            if (elFrame && !elFrame.detached && typeof elFrame.executeJavaScript === "function") {
              await within(1000, elFrame.executeJavaScript(
                `(() => { const f = document.querySelector('iframe[name=${JSON.stringify(name)}]'); if (f) { f.focus({ preventScroll: true }); return true; } return false; })()`,
                true,
              )).catch(() => false);
            }
            usedFocusSession = s;
            focusEmulatedSessions.add(s);
            await send(s, "Emulation.setFocusEmulationEnabled", { enabled: true }).catch(() => { focusEmulatedSessions.delete(s); });
            await send(s, "Runtime.evaluate", {
              expression: "window.focus()",
              userGesture: true,
              returnByValue: true,
            }).catch(() => null);
          };
          const hasFocus = () => place() === name;
          for (let i = 0; i < 25; i++) {
            const there = hasFocus();
            const r = await ask(name, "aim", []);
            if (!r) { failed = true; return { no: "That page does not answer." }; }
            if (there) break; // the page had the focus already, so the field has it now
            if (i === 0 || i === 4 || i === 10) await focusFrame();
            await sleep(20);
          }
          if (!hasFocus()) {
            await focusFrame();
            await sleep(40);
            await ask(name, "aim", []).catch(() => null);
          }
          if (!hasFocus()) { failed = true; return { no: "The page did not get the focus, so no key was pressed. weft's window may be hidden." }; }
        }
        const until = Date.now() + 3000;
        if (m.kind === "click") {
          const at = { x: Math.round(Number(m.x)), y: Math.round(Number(m.y)) };
          if (![at.x, at.y].every(Number.isFinite)) return { no: "There is no such place." };
          await send(s, "Input.dispatchMouseEvent", { type: "mouseMoved", ...at });
          for (let n = 1; n <= (m.count === 2 ? 2 : 1); n++) {
            expected.push({ name, key: false, ...at, until });
            await send(s, "Input.dispatchMouseEvent", { type: "mousePressed", ...at, button: "left", clickCount: n });
            await send(s, "Input.dispatchMouseEvent", { type: "mouseReleased", ...at, button: "left", clickCount: n });
          }
        } else if (m.kind === "rightClick") {
          const at = { x: Math.round(Number(m.x)), y: Math.round(Number(m.y)) };
          if (![at.x, at.y].every(Number.isFinite)) return { no: "There is no such place." };
          await send(s, "Input.dispatchMouseEvent", { type: "mouseMoved", ...at });
          expected.push({ name, key: false, ...at, until });
          await send(s, "Input.dispatchMouseEvent", { type: "mousePressed", ...at, button: "right", clickCount: 1 });
          await send(s, "Input.dispatchMouseEvent", { type: "mouseReleased", ...at, button: "right", clickCount: 1 });
        } else if (m.kind === "hover") {
          const at = { x: Math.round(Number(m.x)), y: Math.round(Number(m.y)) };
          if (![at.x, at.y].every(Number.isFinite)) return { no: "There is no such place." };
          await send(s, "Input.dispatchMouseEvent", { type: "mouseMoved", ...at });
        } else if (m.kind === "drag") {
          const from = { x: Math.round(Number(m.from?.x ?? m.x)), y: Math.round(Number(m.from?.y ?? m.y)) };
          const to = { x: Math.round(Number(m.to?.x ?? m.toX)), y: Math.round(Number(m.to?.y ?? m.toY)) };
          if (![from.x, from.y, to.x, to.y].every(Number.isFinite)) return { no: "There is no such place." };
          await send(s, "Input.dispatchMouseEvent", { type: "mouseMoved", ...from });
          expected.push({ name, key: false, ...from, until });
          await send(s, "Input.dispatchMouseEvent", { type: "mousePressed", ...from, button: "left", clickCount: 1, buttons: 1 });
          const steps = 5;
          for (let i = 1; i <= steps; i++) {
            const x = Math.round(from.x + ((to.x - from.x) * i) / steps);
            const y = Math.round(from.y + ((to.y - from.y) * i) / steps);
            await send(s, "Input.dispatchMouseEvent", { type: "mouseMoved", x, y, button: "left", buttons: 1 });
          }
          await send(s, "Input.dispatchMouseEvent", { type: "mouseReleased", ...to, button: "left", clickCount: 1, buttons: 0 });
        } else if (m.kind === "wheel") {
          const at = { x: Math.round(Number(m.x ?? 0)), y: Math.round(Number(m.y ?? 0)) };
          const deltaX = Math.round(Number(m.deltaX ?? m.dx ?? 0));
          const deltaY = Math.round(Number(m.deltaY ?? m.dy ?? 0));
          if (![at.x, at.y, deltaX, deltaY].every(Number.isFinite)) return { no: "There is no such wheel delta." };
          await send(s, "Input.dispatchMouseEvent", { type: "mouseWheel", ...at, deltaX, deltaY });
        } else if (m.kind === "keys") {
          for (const k of keys) {
            expected.push({ name, key: true, until });
            own++;
            try {
              await send(s, "Input.dispatchKeyEvent", { type: k.text ? "keyDown" : "rawKeyDown", ...k });
              await send(s, "Input.dispatchKeyEvent", { type: "keyUp", ...k, text: undefined, commands: undefined });
            } finally {
              own--;
            }
          }
        } else {
          return { no: `Unknown action kind: ${String(m.kind)}` };
        }
        await sleep(150); // what the click opens comes a little later
        return wanted ? { wanted, inside: originOf(wanted) === app() } : {};
      } catch (e) {
        failed = true;
        return { no: e?.message === "That page does not answer." ? e.message : "The page went away in the middle." };
      } finally {
        if (usedFocusSession) await disableFocusEmulation(usedFocusSession);
        if (mainFocusEmulated) await disableFocusEmulation(undefined);
        acting = "";
        if (queue.length) giveBack();
        else if (borrowed && (failed || place() !== name)) borrowed = "";
      }
    },
    log(name, opts = {}) {
      const slot = slotForQuery(name, opts?.slot);
      const raw = logs.get(slot);
      if (raw) touchLru(logs, slot, raw);
      const { entries, total } = filterEntries(raw ?? [], opts ?? {});
      const cleared = opts?.clear === true ? clearSlot(slot) : undefined;
      return {
        entries: entries.map((e) => ({ ...e })),
        total,
        ...(cleared !== undefined ? { cleared } : {}),
      };
    },
    /**
     * The errors that a page has had only since `began`, and still has after `since`, the last change. A page that loads while
     * files change can fail with half of them: what comes right after a change counts only if it comes again.
     * Avoids destructive auto-reload if the frame has dirty state or user interaction.
     */
    async errors(name, opts = {}) {
      const began = parseSince(opts?.began) ?? 0;
      const since = parseSince(opts?.since) ?? 0;
      const slot = slotForQuery(name, opts?.slot);
      const raw = logs.get(slot);
      if (raw) touchLru(logs, slot, raw);
      for (let i = 0; i < 60 && acting; i++) await sleep(50); // the last click of an agent comes to its end
      const has = (from) => (logs.get(slot) ?? []).filter((l) =>
        l.first >= began &&
        l.last >= from &&
        ((l.kind === "console" && l.level === "error") || isAppNetworkError(l))
      );
      let found = has(Math.max(since, came.get(slot) ?? 0));
      const frame = opts?.reload !== false && !acting && found.some((l) => l.last < since + SETTLES)
        ? wc.mainFrame?.frames?.find?.((f) => f.name === name)
        : null;
      if (frame && !(await isFrameDirty(frame))) {
        const at = Date.now();
        const later = found.filter((l) => l.last >= since + SETTLES);
        const before = new Map((logs.get(slot) ?? []).map((l) => [l, l.times])); // the clock can't tell apart what comes in the same millisecond
        if (frame.reload?.()) {
          for (let i = 0; i < 80 && !(came.get(slot) >= at); i++) await sleep(50);
          await sleep(SETTLES / 2);
          found = [...new Set([...later, ...has(at).filter((l) => l.times > (before.get(l) ?? 0))])];
        }
      }
      const { entries } = filterEntries(found, {
        level: opts?.level,
        kind: opts?.kind,
        search: opts?.search,
        limit: opts?.limit,
      });
      if (opts?.clear === true) clearSlot(slot);
      const lines = [...new Set(entries.map(formatEntryLine))];
      return opts?.limit !== undefined && opts?.limit !== null && opts?.limit !== "" ? lines : lines.slice(0, 10);
    },
    /** Switches a real-code variation in the page's main world and scrolls its root into view. */
    async variation(name, opts = {}) {
      const idRe = /^[a-z0-9][a-z0-9-]{0,39}$/;
      const set = String(opts?.set ?? "");
      if (!idRe.test(set)) return { no: "Invalid variation set id." };
      const variant = opts?.variant === null || opts?.variant === "" || opts?.variant === undefined ? null : String(opts.variant);
      if (variant !== null && !idRe.test(variant)) return { no: "Invalid variant id." };
      try {
        const s = await sessionOf(name);
        const key = `weft:variation:${set}`;
        const args = JSON.stringify({ key, set, variant, selector: `[data-weft-variation="${set}"]` });
        const expr = `(async ({ key, set, variant, selector }) => {
          try { variant === null ? localStorage.removeItem(key) : localStorage.setItem(key, variant); } catch {}
          dispatchEvent(new CustomEvent('weft:variation', { detail: { set, variant } }));
          if (variant === null) return { showing: null };
          const target = selector + '[data-weft-variant="' + variant + '"]';
          const until = performance.now() + 1000;
          let el = document.querySelector(target);
          while (!el && performance.now() < until) {
            await new Promise((next) => { requestAnimationFrame(next); setTimeout(next, 50); });
            el = document.querySelector(target);
          }
          if (el) {
            const { top, bottom, height } = el.getBoundingClientRect();
            const tall = height > innerHeight;
            const visible = tall ? top <= 0 && bottom >= innerHeight : top >= 0 && bottom <= innerHeight;
            if (!visible) {
              const smooth = !matchMedia('(prefers-reduced-motion: reduce)').matches;
              el.scrollIntoView({ block: tall ? 'start' : 'center', inline: 'nearest', behavior: smooth ? 'smooth' : 'instant' });
            }
          }
          const root = document.querySelector(selector);
          return { showing: root?.getAttribute('data-weft-variant') ?? null };
        })(${args})`;
        const r = await send(s, "Runtime.evaluate", { expression: expr, awaitPromise: true, returnByValue: true }, 4000);
        return { is: r?.result?.value ?? { showing: null } };
      } catch (e) {
        return { no: e?.message === "That page does not answer." ? e.message : "Could not switch variation." };
      }
    },
    /** Restarts CSS/WAAPI animations, captures bounded frames, stitches a JPEG contact sheet, and returns metadata. */
    async motion(name, opts = {}) {
      let plan;
      try {
        plan = planMotion(opts);
      } catch (e) {
        return { no: e?.message ?? "Invalid motion options." };
      }
      if (acting) return { no: "weft is still busy on another page." };
      const deadline = Date.now() + Math.min(plan.filmingMs + 8000, 20_000);
      const remaining = () => Math.max(0, deadline - Date.now());
      const checkDeadline = () => {
        if (Date.now() >= deadline) throw new Error("Motion capture timed out.");
      };
      acting = name;
      let s = null;
      let slowed = false;
      let origPlaybackRate = 1;
      let reduced = false;
      try {
        s = await sessionOf(name);
        checkDeadline();
        if (plan.reducedMotion) {
          reduced = true;
          await send(s, "Emulation.setEmulatedMedia", {
            features: [{ name: "prefers-reduced-motion", value: "reduce" }],
          }, Math.min(2000, remaining() || 500));
          await sleep(MOTION_MEDIA_SETTLE_MS);
        }
        if (plan.slowMotion > 1) {
          slowed = true;
          await send(s, "Animation.enable", {}, Math.min(2000, remaining() || 500));
          const cur = await send(s, "Animation.getPlaybackRate", {}, Math.min(1500, remaining() || 500)).catch(() => null);
          if (cur && Number.isFinite(cur.playbackRate) && cur.playbackRate > 0) origPlaybackRate = cur.playbackRate;
          await send(s, "Animation.setPlaybackRate", { playbackRate: 1 / plan.slowMotion }, Math.min(2000, remaining() || 500));
        }
        checkDeadline();
        const inspectExpr = `((selector, maxReplay) => {
          const describe = (el) => {
            try {
              if (!el || el.nodeType !== 1) return "";
              const tag = (el.localName || el.tagName || "").toLowerCase();
              const id = el.id ? "#" + el.id : "";
              const cls = typeof el.className === "string"
                ? el.className.trim().split(/\\s+/).filter(Boolean).slice(0, 3).map((c) => "." + c).join("")
                : "";
              return (tag + id + cls).slice(0, 120);
            } catch {
              return "";
            }
          };
          const roots = selector ? [...document.querySelectorAll(selector)] : null;
          if (roots && roots.length === 0) return { error: 'Selector "' + selector + '" matched no elements.' };
          const inScope = (el) => {
            if (!roots) return true;
            if (!el || el.nodeType !== 1) return false;
            return roots.some((r) => r === el || r.contains(el));
          };
          let restarted = 0;
          const restyled = [];
          const candidates = roots ? roots.flatMap((r) => [r, ...r.querySelectorAll("*")]) : [...document.querySelectorAll("*")];
          let seen = 0;
          for (const el of candidates) {
            if (++seen > maxReplay) break;
            const animName = getComputedStyle(el).animationName;
            if (!animName || animName === "none") continue;
            restyled.push([el, el.style.getPropertyValue("animation-name"), el.style.getPropertyPriority("animation-name")]);
            el.style.setProperty("animation-name", "none", "important");
          }
          if (restyled.length) {
            void document.documentElement.offsetWidth;
            for (const [el, value, priority] of restyled) {
              if (value) el.style.setProperty("animation-name", value, priority);
              else el.style.removeProperty("animation-name");
              if (!el.getAttribute("style")) el.removeAttribute("style");
            }
            restarted += restyled.length;
          }
          const getAll = () => {
            try { return document.getAnimations({ subtree: true }); }
            catch { return typeof document.getAnimations === "function" ? document.getAnimations() : []; }
          };
          for (const anim of getAll()) {
            const target = anim.effect && anim.effect.target;
            if (!inScope(target)) continue;
            if (typeof CSSAnimation !== "undefined" && anim instanceof CSSAnimation) continue;
            try {
              anim.currentTime = 0;
              if (anim.playState !== "running") anim.play();
              restarted++;
            } catch { /* finished or detached */ }
          }
          const animations = [];
          for (const anim of getAll()) {
            const target = anim.effect && anim.effect.target;
            if (!inScope(target)) continue;
            const timing = anim.effect && typeof anim.effect.getTiming === "function" ? anim.effect.getTiming() : {};
            const isCSS = typeof CSSAnimation !== "undefined" && anim instanceof CSSAnimation;
            const isTrans = typeof CSSTransition !== "undefined" && anim instanceof CSSTransition;
            const type = isCSS ? "css-animation" : isTrans ? "css-transition" : "waapi";
            const name = isCSS ? (anim.animationName || "") : isTrans ? (anim.transitionProperty || "") : (anim.id || "");
            const rawDur = timing.duration;
            const durationMs = rawDur === "auto" || !Number.isFinite(Number(rawDur)) ? 0 : Number(rawDur);
            const delayMs = Number.isFinite(Number(timing.delay)) ? Number(timing.delay) : 0;
            const iterations = timing.iterations === Infinity ? "infinite" : String(timing.iterations ?? 1);
            animations.push({
              name: String(name || "").slice(0, 120),
              type,
              target: describe(target),
              durationMs,
              delayMs,
              easing: String(timing.easing || "linear").slice(0, 80),
              fill: String(timing.fill || "none").slice(0, 32),
              iterations: iterations.slice(0, 32),
              playState: String(anim.playState || "").slice(0, 32),
            });
            if (animations.length >= 100) break;
          }
          let cropRect = null;
          if (roots && roots[0]) {
            try {
              roots[0].scrollIntoView({ block: "nearest", inline: "nearest" });
              const r = roots[0].getBoundingClientRect();
              cropRect = { x: r.x, y: r.y, width: r.width, height: r.height };
            } catch { /* ignore */ }
          }
          return { restarted, animations, cropRect };
        })(${JSON.stringify(plan.selector)}, ${MAX_REPLAY_ELEMENTS})`;
        const inspected = await send(s, "Runtime.evaluate", {
          expression: inspectExpr,
          returnByValue: true,
        }, Math.min(3000, remaining() || 500));
        const info = inspected?.result?.value;
        if (!info || info.error) return { no: info?.error ?? "Could not inspect animations on that page." };
        const animations = Array.isArray(info.animations) ? info.animations : [];
        const restarted = Number(info.restarted) || 0;
        if (animations.length === 0 && restarted === 0) {
          const scope = plan.selector ? ` on ${plan.selector}` : "";
          const rm = plan.reducedMotion ? " (prefers-reduced-motion: reduce was emulated)" : "";
          return { no: `No active CSS or Web Animations found${scope}${rm}.` };
        }
        checkDeadline();
        if (win.isDestroyed() || win.isMinimized() || !win.isVisible()) {
          return { no: "No frames could be captured; weft's window is hidden or minimized." };
        }
        const zoom = typeof wc.getZoomFactor === "function" ? wc.getZoomFactor() : 1;
        const iframeRect = await within(Math.min(1500, remaining() || 500), wc.mainFrame.executeJavaScript(
          `(() => {
            const f = document.querySelector('iframe[name=${JSON.stringify(name)}]');
            if (!f) return null;
            const r = f.getBoundingClientRect();
            return { x: r.x, y: r.y, width: r.width, height: r.height, vw: window.innerWidth, vh: window.innerHeight };
          })()`,
        )).catch(() => null);
        if (!iframeRect || iframeRect.width < 4 || iframeRect.height < 4) {
          return { no: "That page is not visible on the canvas." };
        }
        let bx = iframeRect.x;
        let by = iframeRect.y;
        let bw = iframeRect.width;
        let bh = iframeRect.height;
        if (info.cropRect && info.cropRect.width > 0 && info.cropRect.height > 0) {
          const cx = iframeRect.x + info.cropRect.x - MOTION_CROP_MARGIN;
          const cy = iframeRect.y + info.cropRect.y - MOTION_CROP_MARGIN;
          const cw = info.cropRect.width + MOTION_CROP_MARGIN * 2;
          const ch = info.cropRect.height + MOTION_CROP_MARGIN * 2;
          const left = Math.max(bx, cx);
          const top = Math.max(by, cy);
          const right = Math.min(bx + bw, cx + cw);
          const bottom = Math.min(by + bh, cy + ch);
          if (right - left >= 4 && bottom - top >= 4) {
            bx = left; by = top; bw = right - left; bh = bottom - top;
          }
        }
        const clipLeft = Math.max(0, bx);
        const clipTop = Math.max(0, by);
        const clipRight = Math.min(iframeRect.vw, bx + bw);
        const clipBottom = Math.min(iframeRect.vh, by + bh);
        if (clipRight - clipLeft < 4 || clipBottom - clipTop < 4) {
          return { no: "That page or selector is scrolled out of view." };
        }
        const captureRect = {
          x: Math.round(clipLeft * zoom),
          y: Math.round(clipTop * zoom),
          width: Math.max(4, Math.round((clipRight - clipLeft) * zoom)),
          height: Math.max(4, Math.round((clipBottom - clipTop) * zoom)),
        };

        const start = Date.now();
        const frames = [];
        const rawImages = [];
        for (let i = 0; i < plan.frames; i++) {
          checkDeadline();
          const due = start + (plan.filmingMs * i) / (plan.frames - 1);
          const wait = due - Date.now();
          if (wait > 0) await sleep(Math.min(wait, remaining()));
          const sent = Date.now();
          try {
            const img = await within(Math.min(3000, remaining() || 500), wc.capturePage(captureRect));
            const wallMs = (sent + Date.now()) / 2 - start;
            if (img && !img.isEmpty()) {
              const size = img.getSize();
              frames.push({ index: i, atMs: Math.round(wallMs / plan.slowMotion), wallMs: Math.round(wallMs), captured: true });
              rawImages.push({ png: img.toPNG().toString("base64"), width: size.width, height: size.height });
            } else {
              frames.push({ index: i, atMs: Math.round(wallMs / plan.slowMotion), wallMs: Math.round(wallMs), captured: false });
              rawImages.push({ png: null, width: 0, height: 0 });
            }
          } catch {
            const wallMs = Date.now() - start;
            frames.push({ index: i, atMs: Math.round(wallMs / plan.slowMotion), wallMs: Math.round(wallMs), captured: false });
            rawImages.push({ png: null, width: 0, height: 0 });
          }
        }
        const firstValid = rawImages.find((r) => r.png);
        if (!firstValid) {
          return { no: "No frames could be captured; check that the page is visible and try again." };
        }
        const layout = sheetLayout(plan.frames, { width: firstValid.width, height: firstValid.height });
        const payload = {
          layout,
          labelHeight: MOTION_LABEL_HEIGHT,
          maxBytes: MAX_SHEET_BYTES,
          frames: frames.map((f, idx) => ({
            png: rawImages[idx].png,
            label: `#${f.index + 1} ${f.atMs} ms`,
          })),
        };
        const stitched = await within(Math.min(5000, Math.max(2000, remaining())), wc.mainFrame.executeJavaScript(
          `(async (p) => {
            const { layout, labelHeight, maxBytes, frames } = p;
            const canvas = document.createElement("canvas");
            canvas.width = layout.width;
            canvas.height = layout.height;
            const ctx = canvas.getContext("2d");
            if (!ctx) throw new Error("Canvas 2D context is unavailable.");
            ctx.fillStyle = "#181818";
            ctx.fillRect(0, 0, layout.width, layout.height);
            ctx.font = "12px ui-monospace, SFMono-Regular, Menlo, monospace";
            ctx.textBaseline = "middle";
            for (let i = 0; i < layout.cells.length; i++) {
              const cell = layout.cells[i];
              ctx.fillStyle = "#505050";
              ctx.fillRect(cell.x - 1, cell.y - 1, layout.cellWidth + 2, layout.cellHeight + 2);
              const f = frames[i];
              if (f && f.png) {
                const bin = atob(f.png);
                const bytes = new Uint8Array(bin.length);
                for (let k = 0; k < bin.length; k++) bytes[k] = bin.charCodeAt(k);
                const blob = new Blob([bytes], { type: "image/png" });
                const bmp = await createImageBitmap(blob);
                try {
                  ctx.drawImage(bmp, cell.x, cell.y, layout.cellWidth, layout.cellHeight);
                } finally {
                  bmp.close?.();
                }
              } else {
                ctx.fillStyle = "#303030";
                ctx.fillRect(cell.x, cell.y, layout.cellWidth, layout.cellHeight);
              }
              ctx.fillStyle = "#f0f0f0";
              ctx.fillText(f ? f.label : "", cell.x, cell.y - labelHeight / 2);
            }
            const encode = (q) => {
              const url = canvas.toDataURL("image/jpeg", q);
              const b64 = url.slice(url.indexOf(",") + 1);
              return { jpeg: b64, approxBytes: Math.floor((b64.length * 3) / 4) };
            };
            let out = encode(0.85);
            if (out.approxBytes > maxBytes) out = encode(0.6);
            if (out.approxBytes > maxBytes) throw new Error("The contact sheet came out too large; pass fewer frames or a selector.");
            return { jpeg: out.jpeg, width: layout.width, height: layout.height };
          })(${JSON.stringify(payload)})`,
        ));
        const jank = buildMotionHints(plan, frames);
        return {
          is: {
            jpeg: stitched.jpeg,
            width: stitched.width,
            height: stitched.height,
            frames,
            animations,
            restarted,
            durationMs: plan.durationMs,
            filmingMs: plan.filmingMs,
            slowMotion: plan.slowMotion,
            reducedMotion: plan.reducedMotion,
            ...(jank.length ? { jank } : {}),
          },
        };
      } catch (e) {
        return { no: e?.message || "Motion capture failed." };
      } finally {
        if (s && slowed && control.isAttached()) {
          await send(s, "Animation.setPlaybackRate", { playbackRate: origPlaybackRate }, 1000).catch(() => {});
          await send(s, "Animation.disable", {}, 1000).catch(() => {});
        }
        if (s && reduced && control.isAttached()) {
          await send(s, "Emulation.setEmulatedMedia", { features: [] }, 1000).catch(() => {});
        }
        acting = "";
      }
    },
    /** No agent uses a page any more. */
    rest() {
      if (!acting && control.isAttached()) {
        const then = uses;
        const clean = [...focusEmulatedSessions].map((sid) => disableFocusEmulation(sid));
        clean.push(disableFocusEmulation(undefined));
        Promise.allSettled(clean).finally(() => {
          if (!acting && uses === then && control.isAttached()) control.detach(); // not if the agent has begun again meanwhile
        });
      }
    },
  };
}
