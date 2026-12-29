// The hands of an agent on the pages of the canvas: real clicks and keys for one page, and what a page logged.
//
// Clicks go to a page by Chromium's own control, wherever the person's pointer is. Keys only reach a page that has the
// focus, so the agent borrows it: the next key of the person goes back to where they were writing, and is typed there.
import { originOf } from "./guard.mjs";

const sleep = (ms) => new Promise((ok) => setTimeout(ok, ms));
const SETTLES = 3000; // ms, until a page has loaded what changed
const MOST = 200;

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
  const logs = new Map(); // name of a frame -> lines
  const log = (frame, line) => {
    let name;
    try {
      if (frame?.parent !== wc.mainFrame) return;
      name = frame.name;
    } catch {
      return; // the frame is gone
    }
    if (!/^weft-\d+$/.test(name)) return;
    if (!logs.has(name)) logs.set(name, []);
    const list = logs.get(name);
    const now = Date.now();
    const prevIdx = list.findIndex((l) => l.line === line);
    if (prevIdx >= 0) {
      const [item] = list.splice(prevIdx, 1);
      item.times++;
      item.last = now;
      list.push(item);
    } else {
      list.push({ line, times: 1, first: now, last: now });
    }
    if (list.length > MOST) list.shift();
    if (logs.size > 200) logs.delete(logs.keys().next().value);
  };
  const came = new Map(); // name of a frame -> when what it shows began to load
  wc.on("did-start-navigation", (e) => {
    try {
      if (!e.isMainFrame && !e.isSameDocument && e.frame?.parent === wc.mainFrame && /^weft-\d+$/.test(e.frame.name)) came.set(e.frame.name, Date.now());
    } catch { /* the frame is gone */ }
    if (came.size > 200) came.delete(came.keys().next().value);
  });
  wc.on("console-message", (e) => log(e.frame, `${e.level}: ${String(e.message).slice(0, 1000)}${e.level === "error" && e.sourceId ? ` (${plainAddress(e.sourceId)}:${e.lineNumber})` : ""}`));
  const { webRequest } = wc.session;
  const isCanvasReq = (d) => d.webContentsId === wc.id && d.resourceType !== "mainFrame" && d.frame !== wc.mainFrame;
  webRequest.onCompleted((d) => { if (d.statusCode >= 400 && isCanvasReq(d)) log(d.frame, `failed request: ${d.method} ${plainAddress(d.url)} answered ${d.statusCode}`); });
  // The browser itself stops loading a song or a film, when it is paused for example, and calls that a failure too.
  webRequest.onErrorOccurred((d) => { if (d.error !== "net::ERR_ABORTED" && d.resourceType !== "media" && isCanvasReq(d)) log(d.frame, `failed request: ${d.method} ${plainAddress(d.url)} ${d.error}`); });

  // The control of the frames. Each has a session of its own.
  const { debugger: control } = wc;
  const sessions = new Set();
  control.on("message", (_, method, p) => {
    if (method === "Target.attachedToTarget") sessions.add(p.sessionId);
    else if (method === "Target.detachedFromTarget") sessions.delete(p.sessionId);
  });
  control.on("detach", () => sessions.clear());
  const within = (ms, p) => {
    let late;
    return Promise.race([p, new Promise((_, no) => { late = setTimeout(no, ms, new Error("That page does not answer.")); })]).finally(() => clearTimeout(late));
  };
  const send = (session, method, params) => within(5000, control.sendCommand(method, params, session));
  async function sessionOf(name) {
    if (!control.isAttached()) {
      control.attach("1.3");
      await control.sendCommand("Emulation.setFocusEmulationEnabled", { enabled: true }).catch(() => {});
      await control.sendCommand("Target.setAutoAttach", { autoAttach: true, waitForDebuggerOnStart: false, flatten: true });
    }
    for (let i = 0; i < 20; i++) {
      for (const s of sessions) {
        // A page inside the app's page can take the same name, so its place counts too.
        const r = await send(s, "Runtime.evaluate", { expression: "window.parent === window.top && window !== window.top ? [window.name, location.origin].join('\\n') : ''", returnByValue: true }).catch(() => null);
        if (r?.result?.value === `${name}\n${app()}`) return s;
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
  let replaying = false;
  let typed = 0;
  let wanted = "";
  const focused = () => { try { return wc.focusedFrame?.name ?? ""; } catch { return ""; } };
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
  const modifier = /^(Shift|Control|Alt|Meta|AltGraph)$/;
  // AltGr is no shortcut: it writes, such as @ on many keyboards. Windows calls it Control and Alt.
  const keyOf = (input) => { const altgr = input.modifiers?.includes("altgr"); return { key: input.key, control: input.control && !altgr, meta: input.meta, alt: input.alt && !altgr, shift: input.shift }; };
  async function inLine(k) {
    line.push(k);
    if (lining) return;
    lining = true;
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
    if (!borrowed) return;
    if (!acting && !returning && !queue.length && place() !== borrowed) {
      borrowed = ""; // they clicked somewhere else
      return;
    }
    // While the agent acts, the focus can be on its way to the page. A key would go with it, so it waits from the start.
    e.preventDefault();
    if (input.type !== "keyDown" || modifier.test(input.key)) return;
    queue.push(keyOf(input));
    if (!acting) giveBack();
  });
  /** Presses a key of the person that was held back. */
  async function strike(k) {
    const types = [...k.key].length === 1 && !k.control && !k.meta && !k.alt;
    if (types && (focused() || !/^[ -~]$/.test(k.key))) return void (await wc.insertText(k.key).catch(() => {})); // into another page, or a letter that a made key can't carry
    const event = { keyCode: k.key === " " ? "Space" : k.key.replace(/^Arrow/, ""), modifiers: ["control", "meta", "alt", "shift"].filter((x) => k[x]) };
    // Just after the focus has moved, a letter that comes next can get between the parts of this one. So that one waits until
    // this is there. Weft's page is silent if it took the key for something else.
    const there = types && new Promise((ok) => {
      const wait = { key: k.key, ok: () => {} };
      const done = () => {
        const idx = coming.indexOf(wait);
        if (idx >= 0) coming.splice(idx, 1);
        clearTimeout(timer);
        ok();
      };
      wait.ok = done;
      const timer = setTimeout(done, 300);
      coming.push(wait);
    });
    replaying = true;
    wc.sendInputEvent({ type: "keyDown", ...event });
    if (types) wc.sendInputEvent({ type: "char", ...event, keyCode: k.key });
    wc.sendInputEvent({ type: "keyUp", ...event });
    replaying = false;
    await there;
  }
  function giveBack() {
    if (returning || !borrowed) return;
    returning = true;
    tell({ kind: "back", name: borrowed });
  }

  return {
    mine,
    pressed,
    writes(on) { writing = on; },
    /** A key that a page had taken is where the person writes now. */
    took() { arrived?.(); },
    /** A letter has arrived in weft's own page. */
    came(key) {
      const idx = coming.findIndex((c) => c.key === key);
      if (idx >= 0) coming[idx].ok();
    },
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
      // The browser hears of the focus a little later. Before that, a letter would take another way than the keys around it, and could overtake them.
      for (let i = 0; i < 50 && focused() !== to; i++) await sleep(10);
      // New keys wait in the queue until those before them are through.
      while (queue.length) await strike(queue.shift());
      if (!acting) borrowed = ""; // else the next step has it already
      returning = false;
    },
    /** @param {{ kind: "click" | "text" | "keys", x?: number, y?: number, count?: number, element?: string, add?: boolean, text?: string, borrow?: boolean }} m  text: what is typed, or the keys */
    async act(name, m) {
      if (acting) return { no: "weft is still busy on another page." };
      // Somebody who is writing is not disturbed in the middle of a word.
      for (let i = 0; i < 30 && Date.now() - typed < 400; i++) await sleep(50);
      const keys = m.kind === "keys" ? readKeys(m.text) : undefined;
      if (m.kind === "keys" && !keys) return { no: "weft does not know these keys. Write them like Enter, ArrowDown or Control+a." };
      acting = name;
      wanted = "";
      try {
        const s = await sessionOf(name);
        // The focus may still be on its way back to the person from the step before.
        for (let i = 0; i < 100 && returning; i++) await sleep(10);
        if (m.borrow === true || focused() !== name) {
          // A key that was pressed just now is still on its way to where the person writes. It must arrive before the focus goes.
          for (let i = 0; i < 40 && Date.now() - typed < 50; i++) await sleep(5);
          borrowed = name;
        }
        if (m.kind === "text") {
          // The helper in the page does it at one moment, so that no key of the person can come between.
          const r = await ask(name, "write", [m.element, m.add === true, String(m.text ?? "")]);
          await sleep(60);
          return r ?? { no: "That page does not answer." };
        }
        if (m.kind === "keys") {
          // Whoever writes elsewhere may have the focus back by now. From here on their keys wait, so it stays in the page.
          for (let i = 0; i < 25; i++) {
            const there = focused() === name;
            const r = await ask(name, "aim", []);
            if (!r) return { no: "That page does not answer." };
            if (there) break; // the page had the focus already, so the field has it now
            await sleep(20);
          }
          if (focused() !== name) return { no: "The page did not get the focus, so no key was pressed. weft's window may be hidden." };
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
        } else {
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
        }
        await sleep(150); // what the click opens comes a little later
        return wanted ? { wanted, inside: originOf(wanted) === app() } : {};
      } catch (e) {
        return { no: e?.message === "That page does not answer." ? e.message : "The page went away in the middle." };
      } finally {
        acting = "";
        if (queue.length) giveBack();
      }
    },
    log: (name) => (logs.get(name) ?? []).map((l) => l.line + (l.times > 1 ? ` (${l.times} times)` : "")),
    /**
     * The errors that a page has had only since `began`, and still has after `since`, the last change. A page that loads while
     * files change can fail with half of them: what comes right after a change counts only if it comes again.
     */
    async errors(name, { began, since }) {
      const has = (from) => (logs.get(name) ?? []).filter((l) => l.first >= began && l.last >= from && (l.line.startsWith("error:") || (l.line.startsWith("failed request:") && l.line.includes(` ${app()}`))));
      let found = has(Math.max(since, came.get(name) ?? 0));
      const frame = found.some((l) => l.last < since + SETTLES) && !acting && wc.mainFrame.frames.find((f) => f.name === name);
      if (frame) {
        const at = Date.now();
        const later = found.filter((l) => l.last >= since + SETTLES);
        if (frame.reload()) {
          for (let i = 0; i < 80 && !(came.get(name) >= at); i++) await sleep(50);
          await sleep(SETTLES / 2);
          found = [...later, ...has(at)];
        }
      }
      return [...new Set(found.map((l) => l.line))].slice(0, 10);
    },
    /** No agent uses a page any more. */
    rest() {
      if (!acting && control.isAttached()) control.detach();
    },
  };
}
