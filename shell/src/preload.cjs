// Runs before the page in every frame of weft's window, in a world of its own that pages can't see.
//
// In weft's page it offers `weftShell`. In the app's pages it is weft's helper: it tells the shell which address
// a frame shows. The shell checks who sent each message; nothing here is trusted.
const { contextBridge, ipcRenderer } = require("electron");

(() => {
// Nested frames (e.g. third-party embeds) only report clicks so the agent knows the person used them.
if (window.parent !== window.top) {
  addEventListener("pointerdown", (e) => { if (e.isTrusted) ipcRenderer.send("frame", { kind: "inner" }); }, { capture: true, passive: true });
  return;
}

const own = process.argv.find((a) => a.startsWith("--weft-origin="))?.slice("--weft-origin=".length);
const isOwnOrigin = () => (own ? location.origin === own : location.protocol === "http:" && (location.hostname === "127.0.0.1" || location.hostname === "localhost") && ipcRenderer.sendSync("is-weft-origin") === true);

// Looks at places in every frame while something moves. When nothing moved for a while it looks seldom, until something wakes it.
const looks = [];
let restAt = 0;
let nap = 0;
const wake = () => {
  if (document.hidden) return;
  restAt = performance.now() + 500;
  if (!nap) return;
  clearTimeout(nap);
  nap = 0;
  requestAnimationFrame(each);
};
const each = () => {
  nap = 0;
  if (document.hidden) {
    going = false;
    return;
  }
  let moved = false;
  for (const look of [...looks]) {
    const r = look();
    if (r === undefined) looks.splice(looks.indexOf(look), 1);
    moved ||= r === true;
  }
  if (moved) restAt = performance.now() + 500;
  if (!looks.length) return void (going = false);
  if (performance.now() < restAt) requestAnimationFrame(each);
  else nap = setTimeout(() => { nap = 0; requestAnimationFrame(each); }, 250);
};
let going = false;
const keepLooking = (look) => {
  if (!looks.includes(look)) looks.push(look);
  if (document.hidden) return;
  restAt = performance.now() + 500;
  if (going) return wake();
  going = true;
  requestAnimationFrame(each);
};
if (window !== window.top) {
  for (const what of ["scroll", "wheel", "pointerdown", "pointermove", "keydown", "input", "transitionrun", "animationstart", "load"]) addEventListener(what, wake, { capture: true, passive: true });
  addEventListener("resize", wake, { passive: true });
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden && looks.length && !going) {
      going = true;
      restAt = performance.now() + 500;
      requestAnimationFrame(each);
    }
  });
}

// The browser forgets the sizes of scripts after the first 250. weft compares them before it trusts a script's map (made.mjs).
if (window !== window.top) performance.setResourceTimingBufferSize(5000);

// All pages on the canvas share a process, and there the browser runs the animation functions of every page once for each page
// in sight: with ten pages, ten times in one picture. So each function runs once for each picture, as in a browser.
if (window !== window.top) contextBridge.executeInMainWorld({ func: () => {
  const raf = window.requestAnimationFrame.bind(window);
  let last = -1, id = 0, asked = false, next = new Map(), now = new Map();
  const ask = () => { if (!asked) { asked = true; raf(run); } };
  const run = (t) => {
    asked = false;
    if (t === last) return void (next.size && ask());
    last = t;
    now = next;
    next = new Map();
    for (const [i, f] of now) if (now.delete(i)) try { f(t); } catch (e) { reportError(e); }
  };
  window.requestAnimationFrame = function requestAnimationFrame(f) {
    if (typeof f !== "function") return raf(f); // the browser says what is wrong
    next.set(++id, f);
    ask();
    return id;
  };
  window.cancelAnimationFrame = function cancelAnimationFrame(i) { if (!next.delete(i)) now.delete(i); };
} });

if (window === window.top) {
  if (isOwnOrigin()) {
    contextBridge.exposeInMainWorld("weftShell", {
      onPage(fn) {
        ipcRenderer.on("page", (_, m) => fn(m));
      },
      onSearch(fn) {
        ipcRenderer.on("search", () => fn());
      },
      onMenu(fn) {
        ipcRenderer.on("menu", (_, what) => fn(what));
      },
      onComment(fn) {
        ipcRenderer.on("comment", () => fn());
      },
      onCalled(fn) {
        ipcRenderer.on("called", (_, thread) => fn(thread));
      },
      notify: (m) => ipcRenderer.invoke("notify", m),
      onExport(fn) {
        ipcRenderer.on("export", () => fn());
      },
      endPages: () => ipcRenderer.invoke("end-pages"),
      keepDraft: (folder, text) => ipcRenderer.invoke("keep-draft", folder, text),
      keepDraftNow: (folder, text) => ipcRenderer.sendSync("keep-draft-now", folder, text),
      readDraft: (folder) => ipcRenderer.invoke("read-draft", folder),
      chooseFolder: () => ipcRenderer.invoke("choose-folder"),
      newer: () => ipcRenderer.invoke("newer"),
      getNewer: () => ipcRenderer.invoke("get-newer"),
      openPage: (address) => ipcRenderer.invoke("open-page", address),
      clearCache: () => ipcRenderer.invoke("clear-cache"),
      front: () => ipcRenderer.invoke("front"),
      openWeb: (address) => ipcRenderer.invoke("open-web", address),
      textSize: (percent) => ipcRenderer.invoke("text-size", percent),
      web: (what, id, m) => ipcRenderer.invoke("web", what, id, m),
      still: (on) => ipcRenderer.invoke("still", on),
      capture: (rect) => ipcRenderer.invoke("capture", rect),
      captureWindow: () => ipcRenderer.invoke("capture-window"),
      capturePage: (opts) => ipcRenderer.invoke("capture-page", opts),
      export: (job) => ipcRenderer.invoke("export", job),
      draw: (html, name, scale) => ipcRenderer.invoke("draw", html, name, scale),
      stopExport: () => ipcRenderer.invoke("stop-export"),
      showExport: () => ipcRenderer.invoke("show-export"),
      revealPath: (root, rel) => ipcRenderer.invoke("reveal-path", root, rel),
      describe: (name, rect) => ipcRenderer.invoke("describe", name, rect),
      ask: (name, what, ...args) => ipcRenderer.invoke("ask-page", name, what, args),
      hands: (what, name, m) => ipcRenderer.invoke("hands", what, name, m),
      trace: (name, places, words) => ipcRenderer.invoke("trace", name, places, words),
      platform: process.platform,
      version: process.argv.find((a) => a.startsWith("--weft-version="))?.slice("--weft-version=".length) ?? "",
    });
  }
  document.addEventListener("fullscreenchange", () => ipcRenderer.send("full", document.fullscreenElement !== null));
  // Where the person writes. If a page takes the focus from there, the shell brings it back.
  const writes = (el) => ipcRenderer.send("writing", Boolean(el?.editContext || el?.isContentEditable || el?.matches?.("textarea, input:not([type=checkbox], [type=radio], [type=button], [type=range])")));
  addEventListener("focusin", (e) => { if (e.target?.tagName !== "IFRAME") writes(e.target); }, { capture: true, passive: true });
  addEventListener("pointerdown", () => setTimeout(() => { if (document.activeElement === document.body) writes(null); }), { capture: true, passive: true });
} else {
  const say = (kind, m) => ipcRenderer.send("frame", { kind, ...m });
  const ready = () => say("ready", { title: document.title.slice(0, 300) });
  if (document.readyState === "loading") addEventListener("DOMContentLoaded", ready, { once: true });
  else ready();
  const astroNotes = observeAstro();
  const tools = { ...editor(say), ...reader(), astroSources: (places) => readAstroSources(places, astroNotes) };
  ipcRenderer.on("ask", (_, { n, what, args }) => {
    let value = null;
    try {
      if (Object.hasOwn(tools, what)) value = tools[what](...(Array.isArray(args) ? args : []));
    } catch (e) {
      value = { no: String(e?.message ?? e) };
    }
    say("answer", { n, value });
  });
  // The pages that this one links to, also when the app writes its links later or changes them.
  let told = "";
  const links = () => {
    const found = new Set();
    const read = new Set(); // to take an address apart costs much, and long lists have the same links over and over
    for (const a of document.querySelectorAll("a[href]")) {
      const href = a.getAttribute("href");
      if (read.has(href) || a.hasAttribute("download")) continue;
      read.add(href);
      if (a.origin === location.origin) found.add(a.origin + a.pathname + a.search);
      if (found.size >= 200) break;
    }
    const now = [...found].join("\n");
    if (now && now !== told) say("links", { links: [...found] });
    told = now;
  };
  // The browser writes down every single change for whoever watches, and the page pays for that. So after a change weft
  // looks away until it has told it: what changes meanwhile is in what it finds then.
  const changes = new MutationObserver(() => {
    changes.disconnect();
    setTimeout(() => { links(); say("changed"); look(); }, 500);
  });
  const look = () => changes.observe(document, { childList: true, subtree: true });
  addEventListener("DOMContentLoaded", () => { links(); look(); }, { once: true });
  // Real clicks and keys only: a script can't pretend to be the person.
  for (const type of ["pointerdown", "keydown"]) addEventListener(type, (e) => { if (e.isTrusted) say("press", type === "keydown" ? { key: true } : { x: e.clientX, y: e.clientY }); }, { capture: true, passive: true });
  // While Alt is held the person marks an area; weft's page can't see the key when this frame has the focus.
  let alt = false;
  const hold = (on) => { if (on !== alt) say("alt", { on: (alt = on) }); };
  const chords = new Set(["v", "s", "h", "c"]);
  const typing = (t) => t instanceof Element && !!t.closest('input, textarea, select, [contenteditable]:not([contenteditable="false"])');
  addEventListener("keydown", (e) => {
    if (!e.isTrusted) return;
    hold(e.key === "Alt" && !e.ctrlKey && !e.metaKey);
    if (!e.repeat && !e.ctrlKey && !e.metaKey && !e.altKey && !e.shiftKey && !typing(e.target)) {
      const k = String(e.key ?? "").toLowerCase();
      if (chords.has(k)) say("chord", { key: k });
    }
  }, { capture: true, passive: true });
  addEventListener("keyup", (e) => { if (e.isTrusted && e.key === "Alt") hold(false); }, { capture: true, passive: true });
  // The page scrolls first. What it can't use moves the canvas; with Ctrl or Command it zooms.
  const wheel = (e) => {
    if (!e.isTrusted || e.defaultPrevented) return;
    const zoom = e.ctrlKey || e.metaKey;
    if (!zoom && canScroll(e)) return;
    e.preventDefault();
    const unit = e.deltaMode === 1 ? 16 : 1;
    say("wheel", { dx: e.deltaX * unit, dy: e.deltaY * unit, x: e.clientX, y: e.clientY, zoom });
  };
  // The browser only hands on the wheel where it knows that somebody listens, and now and then it misses a listener that
  // was there before the page: then nothing arrives until the listeners change. So this one is added again.
  let wheelRaf = 0;
  const listen = () => {
    removeEventListener("wheel", wheel);
    addEventListener("wheel", wheel, { passive: false });
  };
  const relisten = () => {
    if (wheelRaf) return;
    wheelRaf = requestAnimationFrame(() => { wheelRaf = 0; listen(); });
  };
  listen();
  addEventListener("load", listen);
  addEventListener("mouseover", (e) => { if (e.isTrusted && !e.relatedTarget) relisten(); }, { capture: true, passive: true });
}

// Captures Astro 5 `data-astro-source-file`/`data-astro-source-loc` before Astro's dev toolbar strips them.
function observeAstro() {
  const notes = new WeakMap();
  const FILE = "data-astro-source-file";
  const LOC = "data-astro-source-loc";
  try {
    new MutationObserver((records) => {
      for (const { target, attributeName, oldValue } of records) {
        if (!target || typeof target !== "object") continue;
        if (attributeName !== FILE && attributeName !== LOC) continue;
        if (typeof oldValue !== "string" || !oldValue || oldValue.length >= 1000) continue;
        let note = notes.get(target);
        if (!note) notes.set(target, (note = {}));
        note[attributeName] = oldValue;
      }
    }).observe(document, { subtree: true, attributes: true, attributeOldValue: true, attributeFilter: [FILE, LOC] });
  } catch {
    // observer unavailable
  }
  return notes;
}

function readAstroSources(places, notes) {
  if (!Array.isArray(places)) return [];
  const FILE = "data-astro-source-file";
  const LOC = "data-astro-source-loc";
  return places.slice(0, 600).map((place) => {
    if (!Array.isArray(place)) return null;
    let el = document.documentElement;
    for (const i of place) el = el?.children[i];
    if (!el || el.nodeType !== 1) return null;
    const liveFile = el.getAttribute(FILE);
    if (typeof liveFile === "string" && liveFile && liveFile.length < 1000) {
      const liveLoc = el.getAttribute(LOC);
      return { file: liveFile, loc: typeof liveLoc === "string" ? liveLoc.slice(0, 20) : null, tag: el.localName, taken: false };
    }
    const note = notes.get(el);
    if (note && typeof note[FILE] === "string" && note[FILE]) {
      return { file: note[FILE], loc: typeof note[LOC] === "string" ? note[LOC].slice(0, 20) : null, tag: el.localName, taken: true };
    }
    return null;
  });
}

let last = 0; // a scroll that reached the end of the page stays there until it stops
function canScroll(e) {
  const now = e.timeStamp;
  const root = document.scrollingElement;
  for (let el = e.target instanceof Element ? e.target : root; el; el = el.parentElement) {
    const s = getComputedStyle(el);
    const open = (v) => v === "auto" || v === "scroll" || (el === root && v !== "hidden" && v !== "clip");
    const y = e.deltaY && open(s.overflowY) && (e.deltaY < 0 ? el.scrollTop > 0 : el.scrollTop + el.clientHeight < el.scrollHeight - 1);
    const x = e.deltaX && open(s.overflowX) && (e.deltaX < 0 ? el.scrollLeft > 0 : el.scrollLeft + el.clientWidth < el.scrollWidth - 1);
    if (x || y) {
      last = now;
      return true;
    }
  }
  if (now - last < 250) {
    last = now;
    return true;
  }
  return false;
}

/** Reading a page and finding its elements for an agent. Each load of a page gives its elements new names. */
function reader() {
  const MAX_SHADOW_DEPTH = 6;
  const MAX_DEEP_NODES = 10000;
  const MAX_IFRAME_DEPTH = 2;
  const MAX_IFRAME_LINES = 200;
  const MAX_OUTLINE_LINES = 20000;

  const letters = Array.from({ length: 3 }, () => String.fromCharCode(97 + Math.floor(Math.random() * 26))).join("");
  const byName = new Map();
  const names = new WeakMap();
  const frameByPrefix = new Map();
  const prefixByFrame = new WeakMap();
  let next = 1;
  let nextFrame = 1;
  const framePrefixOf = (fe) => {
    if (!prefixByFrame.has(fe)) {
      const p = `f${nextFrame++}`;
      prefixByFrame.set(fe, p);
      frameByPrefix.set(p, new WeakRef(fe));
    }
    return prefixByFrame.get(fe);
  };
  const nameOf = (el, prefix = "") => {
    if (!names.has(el)) {
      const id = `${prefix ? `${prefix}:` : ""}${letters}${next++}`;
      names.set(el, id);
      byName.set(id, new WeakRef(el));
    }
    return names.get(el);
  };
  const docOf = (el) => el?.ownerDocument || document;
  const winOf = (el) => docOf(el).defaultView || window;
  const sameOriginDoc = (frameEl) => {
    try {
      if (!frameEl || frameEl.localName !== "iframe") return null;
      const doc = frameEl.contentDocument;
      const win = frameEl.contentWindow;
      if (!doc?.body || !win) return null;
      if (win.location?.origin !== location.origin) return null;
      return doc;
    } catch {
      return null;
    }
  };
  const frameChainOf = (el) => {
    const frames = [];
    let cur = el;
    for (let i = 0; i < MAX_IFRAME_DEPTH; i++) {
      const win = cur?.ownerDocument?.defaultView;
      const fe = win?.frameElement;
      if (!fe || win === window) break;
      frames.unshift(fe);
      cur = fe;
    }
    return frames;
  };
  const iframeOffset = (fe) => {
    const r = fe.getBoundingClientRect();
    const cs = winOf(fe).getComputedStyle(fe);
    return {
      x: r.left + (parseFloat(cs.borderLeftWidth) || 0) + (parseFloat(cs.paddingLeft) || 0),
      y: r.top + (parseFloat(cs.borderTopWidth) || 0) + (parseFloat(cs.paddingTop) || 0),
    };
  };
  const totalIframeOffset = (el) => {
    let x = 0, y = 0;
    for (const fe of frameChainOf(el)) {
      const o = iframeOffset(fe);
      x += o.x;
      y += o.y;
    }
    return { x, y };
  };
  const prefixForEl = (el) => {
    const chain = frameChainOf(el);
    return chain.length ? chain.map(framePrefixOf).join(":") : "";
  };
  // Collects main document + visible same-origin nested iframe documents (bounded by MAX_IFRAME_DEPTH).
  const collectDocs = (rootDoc = document, depth = 0, out = []) => {
    if (!rootDoc?.body || out.length >= 32) return out;
    out.push({ doc: rootDoc, depth, prefix: "" });
    if (depth >= MAX_IFRAME_DEPTH) return out;
    const queue = [{ doc: rootDoc, depth, prefix: "" }];
    while (queue.length && out.length < 32) {
      const cur = queue.shift();
      if (cur.depth >= MAX_IFRAME_DEPTH) continue;
      for (const fe of cur.doc.querySelectorAll("iframe")) {
        if (!seen(fe)) continue;
        const subDoc = sameOriginDoc(fe);
        if (!subDoc) continue;
        const subPrefix = cur.prefix ? `${cur.prefix}:${framePrefixOf(fe)}` : framePrefixOf(fe);
        const entry = { doc: subDoc, depth: cur.depth + 1, prefix: subPrefix };
        out.push(entry);
        queue.push(entry);
        if (out.length >= 32) break;
      }
    }
    return out;
  };
  // Walks elements in a scope, piercing open shadow roots up to MAX_SHADOW_DEPTH and MAX_DEEP_NODES.
  const walkElementsDeep = (root, visit, maxNodes = MAX_DEEP_NODES) => {
    if (!root) return;
    let visited = 0;
    const visitScope = (scope, shadowDepth) => {
      if (!scope || visited >= maxNodes || shadowDepth > MAX_SHADOW_DEPTH) return true;
      if (scope.nodeType === 1) {
        visited++;
        if (visit(scope) === false) return false;
        if (scope.shadowRoot && shadowDepth < MAX_SHADOW_DEPTH) {
          if (visitScope(scope.shadowRoot, shadowDepth + 1) === false) return false;
        }
      }
      for (let c = scope.firstChild; c; c = c.nextSibling) {
        if (c.nodeType === 1 && visitScope(c, shadowDepth) === false) return false;
      }
      return true;
    };
    visitScope(root, 0);
  };
  const queryAllDeep = (selector, maxResults = 500, maxNodes = MAX_DEEP_NODES) => {
    const sel = String(selector ?? "").trim();
    if (!sel) return { error: "Selector is empty." };
    try {
      document.createDocumentFragment().querySelector(sel);
    } catch (e) {
      return { error: `Invalid CSS selector “${line(sel, 80)}”: ${e?.message ?? e}` };
    }
    const found = [];
    const seenEls = new Set();
    let scanned = 0;
    const scanScope = (scope, shadowDepth) => {
      if (!scope || found.length >= maxResults || scanned >= maxNodes || shadowDepth > MAX_SHADOW_DEPTH) return;
      let direct = [];
      try {
        direct = scope.querySelectorAll(sel);
      } catch {
        return;
      }
      for (const el of direct) {
        if (!seenEls.has(el)) {
          seenEls.add(el);
          found.push(el);
          if (found.length >= maxResults) return;
        }
      }
      const all = scope.querySelectorAll("*");
      for (const el of all) {
        if (++scanned >= maxNodes || found.length >= maxResults) return;
        if (el.shadowRoot && shadowDepth < MAX_SHADOW_DEPTH) scanScope(el.shadowRoot, shadowDepth + 1);
      }
    };
    for (const { doc } of collectDocs()) {
      scanScope(doc, 0);
      if (found.length >= maxResults || scanned >= maxNodes) break;
    }
    return { els: found };
  };
  const sample = () => {
    const out = [];
    const sel = "a[href], button, input, select, textarea, summary, [role='button'], [role='link']";
    const pickFrom = (scope, prefix, shadowDepth) => {
      if (out.length >= 5 || shadowDepth > MAX_SHADOW_DEPTH) return;
      for (const el of scope.querySelectorAll(sel)) {
        if (out.length >= 5) return;
        if (!seen(el)) continue;
        const t = title(el);
        out.push(`[${nameOf(el, prefix)}] ${role(el) || el.localName}${t ? ` “${line(t, 40)}”` : ""}`);
      }
      if (out.length < 5 && shadowDepth < MAX_SHADOW_DEPTH) {
        let count = 0;
        for (const el of scope.querySelectorAll("*")) {
          if (++count > 2000 || out.length >= 5) return;
          if (el.shadowRoot) pickFrom(el.shadowRoot, prefix, shadowDepth + 1);
        }
      }
    };
    for (const { doc, prefix } of collectDocs()) {
      pickFrom(doc, prefix, 0);
      if (out.length >= 5) break;
    }
    return out;
  };
  const lost = (n) => {
    const items = sample();
    const where = `${location.pathname}${location.search}${document.title ? ` (${line(document.title, 60)})` : ""}`;
    const hint = items.length ? ` Interactive elements now: ${items.join(", ")}.` : "";
    const s = String(n ?? "");
    const why = s.startsWith(letters) || s.includes(`:${letters}`) ? "That element is not on the page any more." : "There is no such element (the page may have loaded again).";
    return { no: `${why} Page is ${where}.${hint} Call page_read on ${location.pathname}${location.search} for fresh IDs.` };
  };
  const getById = (n) => {
    const s = String(n ?? "").trim();
    if (!s) return null;
    const el = byName.get(s)?.deref();
    return el?.isConnected ? el : null;
  };
  const describeTarget = (target) => {
    if (typeof target === "string") return target;
    if (target && typeof target === "object") {
      if (target.element) return String(target.element);
      if (target.selector) return `selector “${line(target.selector, 60)}”`;
      if (target.role) return `role “${line(target.role, 30)}”${target.text ? ` with text “${line(target.text, 40)}”` : ""}`;
    }
    return String(target ?? "");
  };
  const normRole = (r) => String(r ?? "").trim().toLowerCase();
  const roleMatches = (el, wantRole, cs) => {
    const actual = normRole(role(el, cs));
    if (!actual) return false;
    if (actual === wantRole) return true;
    if (wantRole === "textbox" && (actual === "field" || actual.endsWith(" field"))) return true;
    if (wantRole === "field" && (actual === "textbox" || actual === "searchbox" || actual.endsWith(" field"))) return true;
    if (wantRole === "combobox" && actual === "choice") return true;
    if (wantRole === "choice" && actual === "combobox") return true;
    if (wantRole === "heading" && actual.startsWith("heading ")) return true;
    if (wantRole === "clickable" && (actual === "button" || actual === "link" || actual === "clickable")) return true;
    return false;
  };
  const hasTargetSpec = (target) => {
    if (typeof target === "string") return target.trim() !== "";
    if (!target || typeof target !== "object") return false;
    return Boolean(
      (typeof target.element === "string" && target.element.trim()) ||
      (typeof target.selector === "string" && target.selector.trim()) ||
      (typeof target.role === "string" && target.role.trim())
    );
  };
  const isSelectorTarget = (t) => typeof t === "string"
    ? t.trim().startsWith("css:")
    : Boolean(t && typeof t === "object" && !t.element && typeof t.selector === "string" && t.selector.trim());
  const resolveAll = (target, opts = {}) => {
    if (typeof target === "string") {
      const s = target.trim();
      if (!s) return { els: [], no: "No element was given." };
      if (s.startsWith("css:")) {
        const res = queryAllDeep(s.slice(4), opts.maxResults ?? 500);
        return res.error ? { els: [], no: res.error } : { els: res.els };
      }
      const el = getById(s);
      if (el) return { els: [el] };
      if (opts.allowRawSelector && !/^f\d+:/i.test(s) && /[.#\[: >+~=]/.test(s)) {
        const res = queryAllDeep(s, opts.maxResults ?? 500);
        if (res.error) return { els: [], no: res.error };
        if (res.els.length) return { els: res.els };
      }
      return { els: [], no: lost(s).no };
    }
    if (!target || typeof target !== "object") return { els: [], no: "No element was given." };
    if (typeof target.element === "string" && target.element.trim()) {
      return resolveAll(target.element.trim(), opts);
    }
    if (typeof target.selector === "string" && target.selector.trim()) {
      const res = queryAllDeep(target.selector, opts.maxResults ?? 500);
      return res.error ? { els: [], no: res.error } : { els: res.els };
    }
    if (typeof target.role === "string" && target.role.trim()) {
      const wantRole = normRole(target.role);
      const wantText = line(target.text ?? "", 200).toLowerCase();
      const exact = [];
      const partial = [];
      const limit = opts.maxResults ?? 500;
      for (const { doc } of collectDocs()) {
        walkElementsDeep(doc.body, (el) => {
          if (exact.length + partial.length >= limit) return false;
          if (!seen(el)) return;
          const cs = winOf(el).getComputedStyle(el);
          if (!roleMatches(el, wantRole, cs)) return;
          if (!wantText) {
            exact.push(el);
            return;
          }
          const t = title(el).toLowerCase();
          if (t === wantText) exact.push(el);
          else if (t.includes(wantText)) partial.push(el);
        }, MAX_DEEP_NODES);
        if (exact.length + partial.length >= limit) break;
      }
      return { els: [...exact, ...partial] };
    }
    return { els: [], no: "No element, selector, or role was given." };
  };
  const resolveOne = (target, opts = {}) => {
    const res = resolveAll(target, opts);
    if (res.no && !res.els.length) return { no: res.no };
    const vis = res.els.filter((el) => el.isConnected && seen(el));
    const el = vis[0] ?? (opts.requireVisible ? null : res.els.find((x) => x.isConnected));
    if (el) return { el };
    const desc = describeTarget(target);
    const items = sample();
    const hint = items.length ? ` Interactive elements now: ${items.join(", ")}.` : "";
    return { no: `No element matched ${desc}.${hint}` };
  };
  let changed = performance.now();
  let focus = null;
  addEventListener("focusin", (e) => { focus = e.composedPath()[0]; }, { capture: true, passive: true });
  // A clock or a song changes its page all the time. Then a change says nothing about what an agent did.
  const seconds = new Set();
  const now = () => {
    changed = performance.now();
    wake(); // a change can move what is looked at
    seconds.add(Math.floor(changed / 1000));
    if (seconds.size > 20) seconds.delete(seconds.values().next().value);
  };
  const restless = () => { const s = Math.floor(performance.now() / 1000); return [2, 3, 4, 5].filter((n) => seconds.has(s - n)).length >= 3; };
  // Some tools put a new style sheet beside the page, where no element tells of it.
  let sheets = [];
  const styles = () => {
    if (document.hidden) return;
    const a = document.styleSheets;
    const b = document.adoptedStyleSheets;
    let n = 0;
    let same = true;
    for (let i = 0; i < a.length; i++) {
      const s = a[i];
      if (s.disabled) continue;
      if (same && sheets[n] !== s) same = false;
      n++;
    }
    for (let i = 0; i < b.length; i++) {
      const s = b[i];
      if (s.disabled) continue;
      if (same && sheets[n] !== s) same = false;
      n++;
    }
    if (same && n === sheets.length) return;
    const next = [];
    for (let i = 0; i < a.length; i++) if (!a[i].disabled) next.push(a[i]);
    for (let i = 0; i < b.length; i++) if (!b[i].disabled) next.push(b[i]);
    sheets = next;
    now();
  };
  setInterval(styles, 500);
  // To be told of every change is work for the page. So nobody looks while it loads, and for a moment after a change. All that
  // time counts as a change, so an agent never goes on too early.
  let away = true;
  const watch = new MutationObserver(() => {
    now();
    away = true;
    watch.disconnect();
    setTimeout(look, 50);
  });
  const look = () => {
    now();
    away = false;
    watch.observe(document, { childList: true, subtree: true, characterData: true, attributes: true });
  };
  if (document.readyState === "loading") addEventListener("DOMContentLoaded", look, { once: true });
  else look();

  const line = (t, n = 300) => {
    const s = String(t ?? "").replace(/\s+/g, " ").trim();
    return s.length > n ? `${s.slice(0, n)}…` : s;
  };
  const secret = (el) => {
    const isInput = /^(input|textarea)$/.test(el.localName);
    if (!isInput && !el.isContentEditable) return false;
    if (isInput && (el.type === "password" || /password|one-time-code|cc-/.test(el.autocomplete ?? ""))) return true;
    const labelText = isInput && el.labels ? [...el.labels].map((l) => l.textContent ?? "").join(" ") : "";
    const who = `${el.name ?? ""} ${el.id ?? ""} ${el.getAttribute?.("aria-label") ?? ""} ${el.getAttribute?.("placeholder") ?? ""} ${labelText}`;
    return /api[_-]?key|ssn|passw|passcode|secret|token|cvc|cvv|\btotp\b|\botp\b|\bmfa\b|\biban\b|private[_-]?key|client[_-]?secret|credit[_-]?card/i.test(who)
      || /(?:^|[^a-zA-Z])pin(?:[^a-zA-Z]|$)/i.test(who)
      || /[a-z0-9]Pin(?:$|[^a-z])/.test(who);
  };
  const roles = { a: "link", button: "button", select: "choice", textarea: "field", img: "image", summary: "button", option: "option", dialog: "dialog", nav: "navigation", table: "table", form: "form", iframe: "page inside" };
  const inputs = { checkbox: "checkbox", radio: "radio", submit: "button", button: "button", reset: "button", image: "button", range: "slider", file: "file field" };
  const nonClickableTags = /^(html|body|head|main|header|footer|nav|aside|section|form|table|thead|tbody|tfoot|tr|ul|ol|dl|label|script|style|template|noscript|link|meta|br|wbr|input|select|textarea|button|a|summary|option|iframe|svg|path|g|circle|rect|line|polygon|polyline)$/;
  const isClickable = (el, computedStyle, inClickable) => {
    if (inClickable || !el || el.nodeType !== 1 || nonClickableTags.test(el.localName)) return false;
    if (!seen(el)) return false;
    const win = winOf(el);
    const cs = computedStyle ?? win.getComputedStyle(el);
    if (cs.cursor !== "pointer" || cs.pointerEvents === "none") return false;
    if (inClickable === undefined) {
      const parent = el.parentElement ?? el.getRootNode?.()?.host;
      if (parent && parent.nodeType === 1 && parent.localName !== "body" && parent.localName !== "html") {
        if (win.getComputedStyle(parent).cursor === "pointer") return false;
      }
    }
    const r = el.getBoundingClientRect();
    if (r.width < 12 || r.height < 12) return false;
    const vw = win.innerWidth || innerWidth || 1200;
    const vh = win.innerHeight || innerHeight || 800;
    if (r.width * r.height > vw * vh * 0.75) return false;
    const nestedControls = el.querySelectorAll?.('a[href], button, input, select, textarea, summary, [role="button"], [role="link"]').length ?? 0;
    if (nestedControls > 2) return false;
    return Boolean(
      line(el.innerText || el.textContent, 40) ||
      el.getAttribute("aria-label") ||
      el.getAttribute("title") ||
      el.querySelector?.("img, svg") ||
      (el.shadowRoot && line(deepText(el, 40), 40))
    );
  };
  const role = (el, computedStyle, inClickable) => {
    const r = el.getAttribute("role");
    if (r && !/^(presentation|none|group|generic|region)$/.test(r)) return r;
    if (el.localName === "input") return inputs[el.type] ?? `${el.type === "text" ? "" : `${el.type} `}field`;
    if (el.localName === "a" && !el.href) return "";
    if (/^h[1-6]$/.test(el.localName)) return `heading ${el.localName[1]}`;
    if (el.isContentEditable && !el.parentElement?.isContentEditable) return "field";
    const mapped = roles[el.localName] ?? (el.localName !== "body" && (el.tabIndex >= 0 || el.hasAttribute("onclick")) ? "element" : "");
    if (mapped) return mapped;
    return isClickable(el, computedStyle, inClickable) ? "clickable" : "";
  };
  const deepText = (el, maxLen = 400, budget = { left: 2000 }) => {
    if (!el || budget.left <= 0) return "";
    const parts = [];
    let len = 0;
    const visit = (node, depth) => {
      if (len >= maxLen || depth > MAX_SHADOW_DEPTH || budget.left <= 0) return;
      budget.left--;
      if (node.nodeType === 3) {
        if (node.data) { parts.push(node.data); len += node.data.length; }
        return;
      }
      if (node.nodeType !== 1 || /^(script|style|template|noscript|svg)$/.test(node.localName)) return;
      if (node.shadowRoot) {
        for (const c of node.shadowRoot.childNodes) visit(c, depth + 1);
        return;
      }
      if (node.localName === "slot" && node.assignedNodes?.().length) {
        for (const c of node.assignedNodes()) visit(c, depth);
        return;
      }
      for (const c of node.childNodes) visit(c, depth);
    };
    visit(el, 0);
    return parts.join(" ");
  };
  // The words of a label, without those of the field in it.
  const labelText = (l) => [...l.childNodes].map((n) => (n.nodeType === 3 ? n.data : n.nodeType === 1 && !/^(input|select|textarea|button)$/.test(n.localName) ? labelText(n) : "")).join("");
  const title = (el) => {
    const by = el.getAttribute("aria-labelledby")?.split(/\s+/).map((id) => el.getRootNode().getElementById?.(id)?.textContent).filter(Boolean).join(" ");
    const labels = [...(el.labels ?? [])].map(labelText).join(" ").trim();
    const button = el.localName === "input" && /^(submit|button|reset)$/.test(el.type) ? el.value || el.type : "";
    const rawText = /^(input|select|textarea|iframe|img)$/.test(el.localName) ? "" : (el.innerText || el.textContent || "");
    const shadowText = !rawText && el.shadowRoot && !/^(input|select|textarea|iframe|img)$/.test(el.localName) ? deepText(el, 200) : "";
    const text = line(rawText || shadowText);
    return line(by || el.getAttribute("aria-label") || labels || button || el.alt || text || el.placeholder || el.title || el.querySelector?.("img[alt]:not([alt=''])")?.alt || el.querySelector?.("svg title")?.textContent || el.shadowRoot?.querySelector?.("img[alt]:not([alt=''])")?.alt || el.shadowRoot?.querySelector?.("svg title")?.textContent || el.name || "", 160);
  };
  const say = (el) => `${role(el) || el.localName} “${line(title(el), 60)}”`;
  const off = (el) => el.matches(":disabled") || el.getAttribute("aria-disabled") === "true";
  const state = (el) => {
    const out = [];
    if (/^(input|textarea|select)$/.test(el.localName) && !/^(submit|button|reset|image|checkbox|radio|file)$/.test(el.type)) {
      const v = el.localName === "select" ? [...el.selectedOptions].map((o) => line(o.label, 80)).join(", ") : el.value;
      out.push(secret(el) ? (v ? "filled, not shown" : "empty") : v ? `= “${line(v, 200)}”` : "empty");
    } else if (el.isContentEditable && role(el) === "field") out.push(`= “${line(el.innerText, 200)}”`);
    if (el.checked || el.getAttribute("aria-checked") === "true") out.push("on");
    const cur = el.getAttribute("aria-current");
    if (el.getAttribute("aria-selected") === "true" || (cur && cur !== "false") || el.getAttribute("aria-pressed") === "true") out.push("current");
    const open = el.getAttribute("aria-expanded");
    if (open) out.push(open === "true" ? "open" : "closed");
    if (off(el)) out.push("can't be used now");
    if (el.required) out.push("needed");
    if (el.willValidate && el.value && !el.validity.valid) out.push(`not valid: ${line(el.validationMessage, 100)}`);
    if (el.localName === "a" && el.href) out.push(`to ${el.origin === location.origin ? el.pathname + el.search.slice(0, 100) : line(el.href.split(/[?#]/)[0], 100)}`);
    if (el.localName === "select") out.push(`options: ${[...el.options].slice(0, 30).map((o) => line(o.label, 40)).join(" | ")}${el.options.length > 30 ? ` and ${el.options.length - 30} more` : ""}`);
    return out.length ? ` ${out.join(", ")}` : "";
  };
  const seen = (el) => el.checkVisibility({ visibilityProperty: true, opacityProperty: true });
  const inside = (el) => (el.localName === "slot" && el.assignedNodes().length ? el.assignedNodes() : (el.shadowRoot ?? el).childNodes);
  const whole = /^(a|button|summary|h[1-6]|option|img)$/;

  // The element at a point, also inside of components that hide their parts.
  const at = (x, y, doc = document) => {
    let el = doc.elementFromPoint(x, y);
    while (el?.shadowRoot) {
      const deep = el.shadowRoot.elementFromPoint(x, y);
      if (!deep || deep === el) break;
      el = deep;
    }
    return el;
  };
  const holds = (outer, el) => {
    for (let e = el; e; e = e.parentNode ?? e.host) if (e === outer) return true;
    return false;
  };
  const canScrollY = (el) => el && el.scrollHeight > el.clientHeight + 1 && /auto|scroll|overlay/.test(winOf(el).getComputedStyle(el).overflowY);
  const tagOf = (el) => {
    const doc = docOf(el);
    if (!el || el === doc.scrollingElement || el === doc.documentElement) return "page";
    const id = el.id ? `#${el.id}` : "";
    const cls = typeof el.className === "string" ? el.className.trim().split(/\s+/).filter(Boolean).slice(0, 2).map((c) => `.${c}`).join("") : "";
    return `${el.localName}${id}${cls}`;
  };
  const scroller = (start) => {
    const doc = docOf(start);
    const win = doc.defaultView || window;
    if (start) {
      for (let el = start; el; el = el.parentElement ?? el.getRootNode?.()?.host) {
        if (el === doc.scrollingElement || el === doc.documentElement || el === doc.body) {
          const root = doc.scrollingElement ?? doc.documentElement;
          if (root.scrollHeight > root.clientHeight + 1) return root;
          continue;
        }
        if (canScrollY(el)) return el;
      }
    }
    const root = doc.scrollingElement ?? doc.documentElement;
    if (root.scrollHeight > win.innerHeight + 1) return root;
    let best = root, size = 0;
    walkElementsDeep(doc.body, (el) => {
      if (!canScrollY(el)) return;
      const area = el.clientWidth * el.clientHeight;
      if (area > size) [best, size] = [el, area];
    }, 3000);
    return best;
  };
  const set = (el, value) => {
    const protos = { input: HTMLInputElement.prototype, textarea: HTMLTextAreaElement.prototype, select: HTMLSelectElement.prototype };
    const proto = protos[el.localName];
    const setter = proto && Object.getOwnPropertyDescriptor(proto, "value")?.set;
    if (setter) setter.call(el, value);
    else el.value = value;
    for (const type of ["input", "change"]) el.dispatchEvent(new Event(type, { bubbles: true, composed: true }));
  };

  const landmarkTags = /^(nav|main|header|footer|aside|form|dialog|table)$/;
  const interactiveRole = /^(link|button|clickable|checkbox|radio|switch|slider|textbox|searchbox|combobox|listbox|menuitem|menuitemcheckbox|menuitemradio|tab|option|spinbutton|element|field|choice|file field)$/;
  const landmarkRole = /^(navigation|main|banner|contentinfo|complementary|form|dialog|alertdialog|search|table|page inside)$/;
  const keepInteractive = (el, r) => {
    if (/^h[1-6]$/.test(el.localName) || /^heading /.test(r)) return "heading";
    if (landmarkTags.test(el.localName) || landmarkRole.test(r)) return "landmark";
    if (interactiveRole.test(r) || r.endsWith(" field")) return "control";
    return "";
  };

  const errorOrLiveRole = /^(alert|status|log|progressbar|timer)$/;
  const isErrorOrLive = (el, r) => errorOrLiveRole.test(r) || Boolean(el.getAttribute?.("aria-live")) || el.getAttribute?.("aria-invalid") === "true";

  // The page, or what is inside of an element, as lines of text.
  const outlineInfo = (root, mode = "full", prefix = "", iframeDepth = 0, maxLines = MAX_OUTLINE_LINES) => {
    const lines = [];
    let truncated = false;
    let text = "";
    let lastStatic = "";
    const indent = (deep) => (mode === "compact" ? "  ".repeat(Math.min(deep, 2)) : "  ".repeat(deep));
    const flush = (deep) => {
      if (mode === "interactive") {
        text = "";
        return;
      }
      const maxLen = mode === "compact" ? 120 : 2000;
      const t = line(text, maxLen);
      text = "";
      if (!t) return;
      if (mode === "compact" && (!/[\p{L}\p{N}]/u.test(t) || t === lastStatic)) return;
      lastStatic = t;
      lines.push(indent(deep) + t);
    };
    const appendIframe = (iframeEl, deep) => {
      if (iframeDepth >= MAX_IFRAME_DEPTH || lines.length >= maxLines) return;
      const subDoc = sameOriginDoc(iframeEl);
      if (!subDoc) return;
      const budget = Math.min(MAX_IFRAME_LINES, maxLines - lines.length);
      if (budget <= 0) {
        truncated = true;
        return;
      }
      const subPrefix = prefix ? `${prefix}:${framePrefixOf(iframeEl)}` : framePrefixOf(iframeEl);
      const subMode = mode === "full" ? "compact" : mode;
      const sub = outlineInfo(subDoc.body, subMode, subPrefix, iframeDepth + 1, budget);
      const pad = indent(deep + 1);
      for (const l of sub.lines) {
        if (lines.length >= maxLines) { truncated = true; break; }
        lines.push(pad + l);
      }
      if (sub.truncated && lines.length < maxLines) lines.push(`${pad}… (iframe truncated)`);
    };
    const walk = (node, deep, inClickable, shadowDepth) => {
      if (lines.length >= maxLines) {
        truncated = true;
        return;
      }
      if (shadowDepth > MAX_SHADOW_DEPTH) return;
      if (node.nodeType === 3) {
        if (mode !== "interactive") text += node.data;
        return;
      }
      if (node.nodeType !== 1 || /^(script|style|template|noscript|link|meta|br|wbr|nextjs-portal|vite-error-overlay)$/.test(node.localName)) return;
      const cs = winOf(node).getComputedStyle(node);
      if (cs.display !== "contents" && !seen(node)) return;
      const r = role(node, cs, inClickable);
      const nextShadow = node.shadowRoot ? shadowDepth + 1 : shadowDepth;
      if (!r && node.localName === "label" && node.control) { // the field says these words itself
        for (const c of node.querySelectorAll("a, button, input, select, textarea")) walk(c, deep, inClickable, shadowDepth);
        return;
      }
      if (!r) {
        const flows = cs.display.startsWith("inline");
        if (!flows) flush(deep);
        if (node.localName !== "svg") for (const c of inside(node)) walk(c, deep, inClickable, nextShadow);
        if (!flows) flush(deep);
        return;
      }
      const marksClickable = r === "clickable" || r === "button" || r === "link";
      const childInClickable = inClickable || marksClickable;
      if (mode === "interactive") {
        const kind = keepInteractive(node, r);
        if (!kind) {
          for (const c of inside(node)) walk(c, deep, inClickable, nextShadow);
          return;
        }
        const parts = whole.test(node.localName) && !(node.querySelector?.("a, button, input, select, textarea"));
        const t = parts || /^(input|select|textarea|iframe)$/.test(node.localName) || r === "field" || r === "element" || r === "clickable" || kind === "control" ? title(node) : line(node.getAttribute("aria-label"), 160);
        lines.push(`${indent(deep)}[${nameOf(node, prefix)}] ${r}${t ? ` “${t}”` : ""}${state(node)}`);
        if (node.localName === "iframe") {
          appendIframe(node, deep);
          return;
        }
        if (kind === "landmark" || node.shadowRoot || node.querySelector?.("a, button, input, select, textarea, [tabindex], [role], h1, h2, h3, h4, h5, h6, iframe")) {
          if (!/^(input|select|textarea|iframe)$/.test(node.localName) && r !== "field" && !parts) {
            for (const c of inside(node)) walk(c, deep + 1, childInClickable, nextShadow);
          }
        }
        return;
      }
      if (mode === "compact") {
        const keep = keepInteractive(node, r) || isErrorOrLive(node, r);
        if (!keep) {
          const flows = cs.display.startsWith("inline");
          if (!flows) flush(deep);
          if (node.localName !== "svg" && node.localName !== "img") {
            for (const c of inside(node)) walk(c, deep, inClickable, nextShadow);
          }
          if (!flows) flush(deep);
          return;
        }
      }
      flush(deep);
      const parts = whole.test(node.localName) && !(node.querySelector?.("a, button, input, select, textarea"));
      const t = parts || /^(input|select|textarea|iframe)$/.test(node.localName) || r === "field" || r === "element" || r === "clickable" ? title(node) : line(node.getAttribute("aria-label"), 160);
      lastStatic = "";
      lines.push(`${indent(deep)}[${nameOf(node, prefix)}] ${r}${t ? ` “${t}”` : ""}${state(node)}`);
      if (node.localName === "iframe") {
        appendIframe(node, deep);
        return;
      }
      if (!parts && !/^(input|select|textarea|iframe)$/.test(node.localName) && r !== "field") {
        // What it says is there already, unless there is more in it than its name can hold.
        if ((r === "element" || r === "clickable") && !node.shadowRoot && !node.querySelector?.("a, button, input, select, textarea, [tabindex], [role], h1, h2, h3, img, iframe") && line(node.innerText).length <= 160) return;
        for (const c of inside(node)) walk(c, deep + 1, childInClickable, nextShadow);
        flush(deep + 1);
      }
    };
    walk(root, 0, false, 0);
    flush(0);
    return { lines, truncated };
  };
  const outline = (root) => outlineInfo(root, "full").lines;
  const scrollState = (el) => {
    const doc = docOf(el);
    const win = doc.defaultView || window;
    const view = el === doc.scrollingElement ? win.innerHeight : el.clientHeight;
    const max = Math.max(0, Math.round(el.scrollHeight - view));
    const top = Math.round(el.scrollTop);
    const pct = max > 0 ? Math.round((top / max) * 100) : 100;
    return { container: tagOf(el), top, max, pct };
  };
  const hasTextDeep = (text) => {
    const want = line(text, 1000).toLowerCase();
    const bodyText = document.body?.innerText ?? "";
    if (!want) return { is: false, empty: !document.body || !bodyText.trim() };
    if (bodyText.replace(/\s+/g, " ").toLowerCase().includes(want)) return { is: true, empty: false };
    let empty = !document.body || !bodyText.trim();
    for (const { doc } of collectDocs()) {
      const docText = doc.body?.innerText ?? "";
      if (docText.trim()) empty = false;
      if (docText.replace(/\s+/g, " ").toLowerCase().includes(want)) return { is: true, empty: false };
      let found = false;
      walkElementsDeep(doc.body, (el) => {
        if (!el.shadowRoot) return;
        const st = deepText(el, 2000).replace(/\s+/g, " ").toLowerCase();
        if (st.trim()) empty = false;
        if (st.includes(want)) {
          found = true;
          return false;
        }
      }, 3000);
      if (found) return { is: true, empty: false };
    }
    return { is: false, empty };
  };
  let before = null;
  let swapStyleTs = 0;
  const pendingSwap = new WeakMap();

  return {
    // A part of the page at a time. most: how many letters. mode: "full" | "compact" | "interactive".
    read(within, from, most, mode) {
      let root = document.body;
      let prefix = "";
      if (within) {
        const res = resolveOne(within);
        if (!res.el) return { no: res.no };
        root = res.el;
        prefix = prefixForEl(root);
      }
      if (!root) return { no: "The page is empty." };
      const cleanMode = mode === "interactive" || mode === "compact" ? mode : "full";
      const { lines, truncated } = outlineInfo(root, cleanMode, prefix);
      const all = lines.length;
      const reqFrom = Number(from) > 0 ? Math.floor(Number(from)) : 1;
      const scroll = scrollState(scroller());
      const scrolled = scroll.top > 0 || scrollY > 0;
      if (reqFrom > all) {
        return { says: "", next: 0, all, start: reqFrom, end: all, eof: true, title: line(document.title), scrolled, truncated, scroll };
      }
      const startIdx = reqFrom - 1;
      let size = 0;
      let to = startIdx;
      const limit = most || 16000;
      while (to < all && (to === startIdx || size + lines[to].length < limit)) size += lines[to++].length + 1;
      return { says: lines.slice(startIdx, to).join("\n"), next: to < all ? to + 1 : 0, all, start: startIdx + 1, end: to, eof: to >= all, title: line(document.title), scrolled, truncated, scroll };
    },
    // Remembers how the page is, so that what an action changed can be told without reading all of it again.
    before() {
      before = document.body ? outline(document.body) : [];
      return { is: true };
    },
    // Gives null if this is another page than before.
    after() {
      if (!before || !document.body) return null;
      const now = outline(document.body);
      const stripId = (l) => l.replace(/^\[[\w:]+\]\s*/, "");
      const countBy = (list, key) => {
        const m = new Map();
        for (const l of list) {
          const k = key(l);
          m.set(k, (m.get(k) ?? 0) + 1);
        }
        return m;
      };
      const beforeT = before.map((l) => l.trim());
      const nowT = now.map((l) => l.trim());
      const beforeNorm = countBy(beforeT, stripId);
      const nowNorm = countBy(nowT, stripId);
      const fresh = nowT.filter((l) => {
        const k = stripId(l);
        const n = beforeNorm.get(k) ?? 0;
        if (n) {
          beforeNorm.set(k, n - 1);
          return false;
        }
        return true;
      });
      const gone = beforeT.filter((l) => {
        const k = stripId(l);
        const n = nowNorm.get(k) ?? 0;
        if (n) {
          nowNorm.set(k, n - 1);
          return false;
        }
        return true;
      });
      // An element that stayed on the page and changed state/label belongs only in "fresh", not "gone".
      const idOf = (l) => l.match(/^\[([\w:]+)\]\s*/)?.[1] ?? "";
      const freshIds = new Set(fresh.map(idOf).filter(Boolean));
      const goneFiltered = gone.filter((l) => {
        const id = idOf(l);
        return !id || !freshIds.has(id);
      });
      const beforeRaw = countBy(beforeT, (l) => l);
      const matchedBefore = countBy(beforeT, stripId);
      const unmatchedNow = [];
      for (const l of nowT) {
        const n = beforeRaw.get(l) ?? 0;
        if (n) {
          beforeRaw.set(l, n - 1);
          const k = stripId(l);
          matchedBefore.set(k, (matchedBefore.get(k) ?? 0) - 1);
        } else {
          unmatchedNow.push(l);
        }
      }
      let reid = 0;
      for (const l of unmatchedNow) {
        const k = stripId(l);
        const n = matchedBefore.get(k) ?? 0;
        if (n > 0) {
          matchedBefore.set(k, n - 1);
          reid++;
        }
      }
      before = null;
      return { fresh, gone: goneFiltered, reid };
    },
    name(n) {
      const res = resolveOne(n);
      return res.el ? { is: say(res.el) } : { no: res.no };
    },
    // Document-space bounding rect for an ephemeral ID, iframe ID (f1:...), selector, or role+text target.
    rect(n, opts = {}) {
      const res = resolveOne(n, opts);
      if (!res.el) return { no: res.no };
      const el = res.el;
      const b = el.getBoundingClientRect();
      const offXY = totalIframeOffset(el);
      const x = Math.max(0, Math.round(b.left + offXY.x + scrollX));
      const y = Math.max(0, Math.round(b.top + offXY.y + scrollY));
      const width = Math.round(b.right + offXY.x + scrollX) - x;
      const height = Math.round(b.bottom + offXY.y + scrollY) - y;
      if (width < 1 || height < 1) return { no: `${say(el)} has no visible size.` };
      return { x, y, width, height };
    },
    // Where to click for an element, once it can be seen (adjusting for same-origin nested iframe offsets).
    point(n, kind, opts = {}) {
      const res = resolveOne(n, opts);
      if (!res.el) return { no: res.no };
      const el = res.el;
      const what = say(el);
      if (el.localName === "input" && el.type === "file" || el.control?.type === "file") return { no: `${what} opens a window to choose a file. Only the person can do that.` };
      if (kind === "click" && el.localName === "select") return { no: `${what} is a list. Use "choose" with the text of an option.` };
      if (!el.checkVisibility({ visibilityProperty: true })) return { no: `${what} is hidden now.` };
      if (off(el)) return { no: `${what} can't be used now.` };
      const doc = docOf(el);
      const win = winOf(el);
      let r = el.getBoundingClientRect();
      if (r.top < 0 || r.left < 0 || r.bottom > win.innerHeight || r.right > win.innerWidth) {
        el.scrollIntoView({ block: "center", inline: "nearest", behavior: "instant" });
      }
      for (const fe of frameChainOf(el)) {
        const fw = winOf(fe);
        const fr = fe.getBoundingClientRect();
        if (fr.top < 0 || fr.left < 0 || fr.bottom > fw.innerHeight || fr.right > fw.innerWidth) {
          fe.scrollIntoView({ block: "center", inline: "nearest", behavior: "instant" });
        }
      }
      const offXY = totalIframeOffset(el);
      let over = null;
      for (const b of [...el.getClientRects()].slice(0, 5)) {
        const [l, t, rr, bb] = [Math.max(b.left, 0), Math.max(b.top, 0), Math.min(b.right, win.innerWidth), Math.min(b.bottom, win.innerHeight)];
        if (rr - l < 1 || bb - t < 1) continue;
        for (const [fx, fy] of [[0.5, 0.5], [0.25, 0.5], [0.75, 0.5], [0.5, 0.2], [0.5, 0.8]]) {
          const [lx, ly] = [l + (rr - l) * fx, t + (bb - t) * fy];
          const hit = at(lx, ly, doc);
          if (hit && (holds(el, hit) || [...(el.labels ?? [])].some((label) => holds(label, hit)))) return { x: lx + offXY.x, y: ly + offXY.y, what };
          over ??= hit;
        }
      }
      return { no: over ? `${what} is covered by ${say(over)}, so a click would not reach it.` : `${what} has no place on the page that can be seen.` };
    },
    // Best-effort unique CSS selector in the top document for re-measuring an ephemeral ID at another viewport.
    selectorOf(n) {
      const res = resolveOne(n);
      if (!res.el) return { no: res.no };
      const el = res.el;
      if (docOf(el) !== document || el.getRootNode?.() !== document) {
        return { no: "That element is inside a nested frame or shadow root; pass a CSS selector when using a custom viewport." };
      }
      const esc = (v) => (typeof CSS !== "undefined" && CSS.escape ? CSS.escape(v) : String(v).replace(/[^a-zA-Z0-9_-]/g, "\\$&"));
      const unique = (sel) => {
        try { return document.querySelectorAll(sel).length === 1; } catch { return false; }
      };
      if (el.id) {
        const s = `#${esc(el.id)}`;
        if (unique(s)) return { selector: s };
      }
      const testId = el.getAttribute?.("data-testid");
      if (testId) {
        const s = `[data-testid=${JSON.stringify(testId)}]`;
        if (unique(s)) return { selector: s };
      }
      const parts = [];
      for (let cur = el; cur && cur.nodeType === 1 && cur !== document.documentElement; cur = cur.parentElement) {
        if (cur.id) {
          const s = `#${esc(cur.id)}`;
          if (unique(s)) { parts.unshift(s); break; }
        }
        const tag = cur.localName;
        const parent = cur.parentElement;
        if (!parent) { parts.unshift(tag); break; }
        const sameTag = [...parent.children].filter((c) => c.localName === tag);
        parts.unshift(sameTag.length > 1 ? `${tag}:nth-of-type(${sameTag.indexOf(cur) + 1})` : tag);
        if (unique(parts.join(" > "))) break;
      }
      const sel = parts.join(" > ");
      return unique(sel) ? { selector: sel } : { no: "Could not build a unique CSS selector for that element; pass a selector when using a custom viewport." };
    },
    dragPoints(fromTarget, toTarget) {
      const fromRes = resolveOne(fromTarget);
      if (!fromRes.el) return { no: fromRes.no };
      const from = this.point(fromTarget, "drag");
      if (from.no) return from;
      const before = fromRes.el.getBoundingClientRect();
      const beforeOff = totalIframeOffset(fromRes.el);
      const to = this.point(toTarget, "drag", { allowRawSelector: true });
      if (to.no) return to;
      const after = fromRes.el.getBoundingClientRect();
      const afterOff = totalIframeOffset(fromRes.el);
      const dx = (after.left + afterOff.x) - (before.left + beforeOff.x);
      const dy = (after.top + afterOff.y) - (before.top + beforeOff.y);
      if (Math.abs(dx) > 0.5 || Math.abs(dy) > 0.5) {
        const fx = from.x + dx;
        const fy = from.y + dy;
        if (fx >= 0 && fy >= 0 && fx <= innerWidth && fy <= innerHeight) {
          return { from: { ...from, x: fx, y: fy }, to };
        }
        const toRes = resolveOne(toTarget, { allowRawSelector: true });
        const toBefore = toRes.el ? toRes.el.getBoundingClientRect() : null;
        const toBeforeOff = toRes.el ? totalIframeOffset(toRes.el) : { x: 0, y: 0 };
        const from2 = this.point(fromTarget, "drag");
        if (from2.no) return from2;
        let tx = to.x;
        let ty = to.y;
        if (toRes.el && toBefore) {
          const toAfter = toRes.el.getBoundingClientRect();
          const toAfterOff = totalIframeOffset(toRes.el);
          tx = to.x + ((toAfter.left + toAfterOff.x) - (toBefore.left + toBeforeOff.x));
          ty = to.y + ((toAfter.top + toAfterOff.y) - (toBefore.top + toBeforeOff.y));
        }
        tx = Math.max(0, Math.min(innerWidth - 1, tx));
        ty = Math.max(0, Math.min(innerHeight - 1, ty));
        return { from: from2, to: { ...to, x: tx, y: ty } };
      }
      return { from, to };
    },
    // Types into a field: as a paste would, so the app hears of it. Some fields only take a value as a whole.
    write(n, add, text) {
      const res = resolveOne(n);
      if (!res.el) return { no: res.no };
      const el = res.el;
      if (off(el)) return { no: `${say(el)} can't be used now.` };
      const wrong = { no: `${say(el)} does not take “${line(text, 60)}”.` };
      if (!/^(input|textarea)$/.test(el.localName) && !el.isContentEditable || el.readOnly || /^(checkbox|radio|submit|button|reset|image|file)$/.test(el.type)) return { no: `Nothing can be typed into ${say(el)}.` };
      const doc = docOf(el);
      if (el.localName === "input" && /^(date|time|datetime-local|month|week|color|range)$/.test(el.type)) {
        set(el, text);
        return el.value === text ? {} : wrong;
      }
      el.focus({ preventScroll: true });
      if (el.isContentEditable) {
        const range = doc.createRange();
        range.selectNodeContents(el);
        if (add) range.collapse(false);
        const sel = doc.getSelection?.() ?? getSelection();
        sel.removeAllRanges();
        sel.addRange(range);
      } else if (add) {
        try {
          el.setSelectionRange(el.value.length, el.value.length);
        } catch {
          if (text) set(el, el.value + text);
          return {};
        }
      } else {
        el.select();
      }
      const was = el.value;
      if (text ? doc.execCommand("insertText", false, text) : add || !(el.value ?? el.textContent) || doc.execCommand("delete")) return {};
      if (el.isContentEditable || el.value !== was) return wrong;
      set(el, add ? was + text : text);
      return {};
    },
    // Before keys: the page goes on where its focus was.
    aim() {
      const now = document.activeElement;
      if ((!now || now === document.body) && focus?.isConnected) focus.focus({ preventScroll: true });
      else window.focus();
      return {};
    },
    pick(n, option) {
      const res = resolveOne(n);
      if (!res.el) return { no: res.no };
      const el = res.el;
      if (el.localName !== "select") return { no: `${say(el)} is no list field. Click it, read the page and click the option.` };
      if (off(el)) return { no: `${say(el)} can't be used now.` };
      const want = line(option).toLowerCase();
      const all = [...el.options];
      const o = all.find((x) => line(x.label).toLowerCase() === want) ?? all.find((x) => x.value === option);
      if (!o || o.matches(":disabled")) return { no: `${say(el)} has no option “${line(option, 60)}” that can be chosen. It has: ${all.slice(0, 40).map((x) => line(x.label, 40)).join(" | ")}` };
      if (el.multiple) {
        o.selected = true;
        for (const type of ["input", "change"]) el.dispatchEvent(new Event(type, { bubbles: true, composed: true }));
      } else {
        el.selectedIndex = o.index;
        set(el, o.value);
      }
      return { is: say(el) + state(el) };
    },
    scroll(n, to) {
      let target = null;
      if (hasTargetSpec(n)) {
        const res = resolveOne(n);
        if (!res.el) return { no: res.no };
        target = res.el;
        if (!to) {
          target.scrollIntoView({ block: "center", behavior: "instant" });
          const s = scroller(target);
          const pos = scrollState(s);
          return { note: `Scrolled ${tagOf(target)} into view (${pos.container} at ${pos.top}/${pos.max} (${pos.pct}%)).`, ...pos };
        }
      }
      const s = scroller(target);
      const doc = docOf(s);
      const win = doc.defaultView || window;
      const view = s === doc.scrollingElement ? win.innerHeight : s.clientHeight;
      const page = view * 0.85;
      const top = { up: s.scrollTop - page, down: s.scrollTop + page, top: 0, bottom: s.scrollHeight }[to] ?? 0;
      const was = s.scrollTop;
      s.scrollTo({ top, behavior: "instant" });
      const pos = scrollState(s);
      const note = Math.abs(s.scrollTop - was) < 1
        ? `It could not scroll any further (${pos.container} at ${pos.top}/${pos.max}).`
        : `Scrolled ${pos.container} to ${pos.top}/${pos.max} (${pos.pct}%).`;
      return { note, ...pos };
    },
    assertStep(spec) {
      if (!spec || typeof spec !== "object") return { ok: false, no: "No assertion was given." };
      const kind = String(spec.expect ?? "").trim();
      const target = hasTargetSpec(spec.target)
        ? spec.target
        : (spec.selector ? { selector: spec.selector } : spec.role ? { role: spec.role, text: spec.text ?? "" } : null);
      const desc = target ? describeTarget(target) : "";
      if (kind === "visible") {
        if (target) {
          const res = resolveAll(target);
          if (res.no && !res.els.length && isSelectorTarget(target)) return { ok: false, no: res.no };
          const vis = res.els.find((el) => el.isConnected && seen(el));
          if (vis) return { ok: true, message: `Visible: ${say(vis)}.` };
          return { ok: false, no: `Expected visible (${desc}), but it is not visible.` };
        }
        if (spec.text) {
          const found = hasTextDeep(spec.text).is;
          return found ? { ok: true, message: `Text is visible: “${line(spec.text, 60)}”.` } : { ok: false, no: `Expected text “${line(spec.text, 60)}” to be visible, but it was not found.` };
        }
        return { ok: false, no: 'expect "visible" needs a target or text.' };
      }
      if (kind === "gone") {
        if (target) {
          const res = resolveAll(target);
          if (res.no && !res.els.length && isSelectorTarget(target)) return { ok: false, no: res.no };
          const visCount = res.els.filter((el) => el.isConnected && seen(el)).length;
          return visCount === 0 ? { ok: true, message: `Gone: ${desc}.` } : { ok: false, no: `Expected gone (${desc}), but ${visCount} visible element${visCount === 1 ? "" : "s"} still matched.` };
        }
        if (spec.text) {
          const found = hasTextDeep(spec.text).is;
          return !found ? { ok: true, message: `Text is gone: “${line(spec.text, 60)}”.` } : { ok: false, no: `Expected text “${line(spec.text, 60)}” to be gone, but it is still on the page.` };
        }
        return { ok: false, no: 'expect "gone" needs a target or text.' };
      }
      if (kind === "url") {
        const want = String(spec.text ?? "").trim();
        if (!want) return { ok: false, no: 'expect "url" needs text.' };
        const cur = location.pathname + location.search;
        const ok = cur === want || location.href === want || cur.includes(want) || location.href.includes(want);
        return ok ? { ok: true, message: `URL matched “${line(want, 80)}” (current: ${cur}).` } : { ok: false, no: `Expected URL to match “${line(want, 80)}”, but it is ${cur}.` };
      }
      if (kind === "count") {
        const want = Number(spec.count);
        if (!Number.isInteger(want) || want < 0) return { ok: false, no: 'expect "count" needs a non-negative integer count.' };
        if (!target) return { ok: false, no: 'expect "count" needs an element, selector, or role target.' };
        const res = resolveAll(target);
        if (res.no && !res.els.length && isSelectorTarget(target)) return { ok: false, no: res.no };
        const actual = res.els.filter((el) => el.isConnected && seen(el)).length;
        return actual === want ? { ok: true, message: `Count matched: ${actual} (${desc}).` } : { ok: false, no: `Expected count ${want} for ${desc}, got ${actual}.` };
      }
      if (kind === "noErrors") {
        if (Array.isArray(spec.errors)) {
          return spec.errors.length === 0 ? { ok: true, message: "No errors." } : { ok: false, no: `Expected no errors, found ${spec.errors.length}: ${spec.errors.slice(0, 3).join("; ")}` };
        }
        return { ok: true, message: "No errors." };
      }
      return { ok: false, no: `Unknown expect kind “${line(kind, 40)}”.` };
    },
    calm: () => ({ loaded: document.readyState !== "loading", whole: document.readyState === "complete", since: away ? 0 : performance.now() - changed, restless: restless(), title: line(document.title) }),
    has: (text) => hasTextDeep(text),
    layoutAudit() {
      const root = document.body;
      if (!root) return { ok: true, total: 0 };
      const vw = document.documentElement.clientWidth || innerWidth || 1280;
      const vh = document.documentElement.clientHeight || innerHeight || 800;
      const skipTag = /^(script|style|template|noscript|link|meta|br|wbr|option|optgroup|nextjs-portal|vite-error-overlay|astro-dev-toolbar|nuxt-devtools-frame)$/;
      const interactiveTag = /^(a|button|input|select|textarea|summary|option|details|label)$/;
      const interactiveRoles = /^(button|link|tab|menuitem|menuitemcheckbox|menuitemradio|option|checkbox|radio|switch|combobox|listbox|slider|textbox|searchbox|treeitem)$/;
      const overlayRoles = /^(dialog|alertdialog|tooltip|menu|popover)$/;
      const selOf = (el) => {
        const tag = el.localName || "el";
        const id = el.id ? `#${el.id}` : "";
        const cls = typeof el.className === "string"
          ? el.className.trim().split(/\s+/).filter(Boolean).slice(0, 2).map((c) => `.${c}`).join("")
          : "";
        return `${tag}${id}${cls}`.slice(0, 48);
      };
      const parseRgba = (s) => {
        const m = /^rgba?\(\s*([\d.]+)[,\s]+([\d.]+)[,\s]+([\d.]+)(?:[,\s/]+([\d.]+))?\s*\)$/i.exec(String(s ?? "").trim());
        if (!m) return null;
        return [Number(m[1]), Number(m[2]), Number(m[3]), m[4] === undefined ? 1 : Number(m[4])];
      };
      const blend = (fg, bg) => {
        const a = fg[3];
        return [
          fg[0] * a + bg[0] * (1 - a),
          fg[1] * a + bg[1] * (1 - a),
          fg[2] * a + bg[2] * (1 - a),
        ];
      };
      const lum = ([r, g, b]) => {
        const ch = (v) => {
          const x = Math.max(0, Math.min(255, v)) / 255;
          return x <= 0.03928 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4;
        };
        return 0.2126 * ch(r) + 0.7152 * ch(g) + 0.0722 * ch(b);
      };
      const bgOf = (el) => {
        for (let cur = el; cur && cur.nodeType === 1; cur = cur.parentElement) {
          const cs = getComputedStyle(cur);
          if (cs.backgroundImage && /gradient|url\(/i.test(cs.backgroundImage)) return null;
          const c = parseRgba(cs.backgroundColor);
          if (c && c[3] >= 0.85) return c;
        }
        return [255, 255, 255, 1];
      };
      const isOverlay = (el, cs, r) => {
        if (el.localName === "dialog" || overlayRoles.test(el.getAttribute("role") ?? "")) return true;
        if (el.hasAttribute("data-overlay")) return true;
        if (cs.position === "fixed" || cs.position === "sticky") return true;
        if (cs.pointerEvents === "none") return true;
        if (r.width >= vw * 0.8 && r.height >= vh * 0.8 && (cs.position === "absolute" || cs.position === "fixed")) return true;
        return false;
      };
      const hasButtonLabel = (el) => {
        if ((el.getAttribute("aria-label") ?? "").trim()) return true;
        if ((el.getAttribute("title") ?? "").trim()) return true;
        const by = el.getAttribute("aria-labelledby");
        if (by && by.split(/\s+/).some((id) => (document.getElementById(id)?.textContent ?? "").trim())) return true;
        if ((el.innerText || el.textContent || "").trim()) return true;
        if (el.querySelector("img[alt]:not([alt=''])")) return true;
        if (el.querySelector("svg title") && (el.querySelector("svg title")?.textContent ?? "").trim()) return true;
        return false;
      };
      const hasOwnText = (el) => {
        let out = "";
        for (const n of el.childNodes) {
          if (n.nodeType === 3 && n.data.trim()) out += n.data + " ";
        }
        return out.trim();
      };
      const counts = { overlap: 0, overflow: 0, img: 0, unlabeled: 0, clickable: 0, contrast: 0 };
      const overlap = [];
      const overflow = [];
      const img = [];
      const unlabeled = [];
      const clickable = [];
      const contrast = [];
      const CAP = 6;

      // 1. Document horizontal overflow.
      const de = document.documentElement;
      if (de.scrollWidth > de.clientWidth + 1) {
        counts.overflow++;
        overflow.push({ sel: "html", by: Math.round(de.scrollWidth - de.clientWidth) });
      }

      // 2. Broken / distorted images (checked even if broken <img> collapses to 0x0).
      for (const el of root.querySelectorAll("img")) {
        const cs = getComputedStyle(el);
        if (cs.display === "none" || cs.visibility === "hidden" || el.hidden) continue;
        const src = (el.getAttribute("src") || el.currentSrc || "").trim();
        if ((!src && !el.getAttribute("srcset")) || (el.complete && el.naturalWidth === 0)) {
          counts.img++;
          if (img.length < CAP) img.push({ sel: selOf(el), issue: "broken", src: src.slice(0, 60) });
          continue;
        }
        if (el.naturalWidth > 0 && el.naturalHeight > 0 && !/^(cover|contain|none|scale-down)$/.test(cs.objectFit)) {
          const r = el.getBoundingClientRect();
          if (r.width > 1 && r.height > 1) {
            const nat = el.naturalWidth / el.naturalHeight;
            const ren = r.width / r.height;
            const ratio = Math.max(nat / ren, ren / nat);
            if (ratio > 1.5) {
              counts.img++;
              if (img.length < CAP) img.push({ sel: selOf(el), issue: "distorted", ratio: Number(ratio.toFixed(2)) });
            }
          }
        }
      }

      // 3. Single bounded walk for sibling overlap, element clipping, unlabeled buttons, clickables, and contrast.
      const all = [root];
      const nodes = root.querySelectorAll("*");
      const limit = Math.min(nodes.length, 600);
      const truncatedNodes = nodes.length > limit;
      for (let i = 0; i < limit; i++) all.push(nodes[i]);

      for (const el of all) {
        if (skipTag.test(el.localName) || el.closest("svg")) continue;
        if (!seen(el)) continue;
        const cs = getComputedStyle(el);
        if (cs.display === "contents") continue;
        const r = el.getBoundingClientRect();
        if (r.width < 1 || r.height < 1) continue;

        // Horizontal clipping/overflow on containers.
        if (el !== root && el.scrollWidth > el.clientWidth + 1 && (cs.overflowX === "hidden" || cs.overflowX === "clip")) {
          counts.overflow++;
          if (overflow.length < CAP) overflow.push({ sel: selOf(el), by: Math.round(el.scrollWidth - el.clientWidth), clip: true });
        }

        // Unlabeled icon buttons.
        if ((el.localName === "button" || el.getAttribute("role") === "button") && !hasButtonLabel(el)) {
          counts.unlabeled++;
          if (unlabeled.length < CAP) unlabeled.push({ sel: selOf(el) });
        }

        // Non-semantic clickables (cursor: pointer on non-interactive element whose parent isn't already pointer).
        if (
          el !== root &&
          !interactiveTag.test(el.localName) &&
          !interactiveRoles.test(el.getAttribute("role") ?? "") &&
          el.tabIndex < 0 &&
          cs.cursor === "pointer" &&
          cs.pointerEvents !== "none" &&
          r.width >= 12 && r.height >= 12
        ) {
          const pcs = el.parentElement ? getComputedStyle(el.parentElement) : null;
          if (!pcs || el.parentElement === root || pcs.cursor !== "pointer") {
            counts.clickable++;
            if (clickable.length < CAP) clickable.push({ sel: selOf(el), text: line(el.innerText || el.textContent, 24) });
          }
        }

        // Rough WCAG contrast check on solid backgrounds.
        const own = hasOwnText(el);
        if (own && !el.matches?.(":disabled")) {
          const fg = parseRgba(cs.color);
          const bg = fg && fg[3] >= 0.1 ? bgOf(el) : null;
          if (fg && bg) {
            const l1 = lum(blend(fg, bg));
            const l2 = lum(bg);
            const ratio = (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
            const fs = parseFloat(cs.fontSize) || 16;
            const fw = parseInt(cs.fontWeight, 10) || 400;
            const need = fs >= 24 || (fs >= 18.66 && fw >= 700) ? 3.0 : 4.5;
            if (ratio < need) {
              counts.contrast++;
              if (contrast.length < CAP) contrast.push({ sel: selOf(el), ratio: Number(ratio.toFixed(2)), need, text: line(own, 20) });
            }
          }
        }

        // Sibling/icon overlap (>2px intersection) ignoring descendants and intentional overlays.
        const kids = el.children;
        if (kids.length >= 2) {
          const vis = [];
          const kLimit = Math.min(kids.length, 40);
          for (let i = 0; i < kLimit; i++) {
            const k = kids[i];
            if (skipTag.test(k.localName) || !seen(k)) continue;
            const kcs = getComputedStyle(k);
            if (kcs.display === "contents") continue;
            const kr = k.getBoundingClientRect();
            if (kr.width < 4 || kr.height < 4) continue;
            if (isOverlay(k, kcs, kr)) continue;
            vis.push({ el: k, cs: kcs, r: kr });
          }
          for (let i = 0; i < vis.length; i++) {
            for (let j = i + 1; j < vis.length; j++) {
              const a = vis[i], b = vis[j];
              if (a.cs.display === "inline" && b.cs.display === "inline" && !a.el.querySelector("img,svg") && !b.el.querySelector("img,svg")) continue;
              const ix = Math.min(a.r.right, b.r.right) - Math.max(a.r.left, b.r.left);
              const iy = Math.min(a.r.bottom, b.r.bottom) - Math.max(a.r.top, b.r.top);
              if (ix > 2 && iy > 2) {
                counts.overlap++;
                if (overlap.length < CAP) overlap.push({ a: selOf(a.el), b: selOf(b.el), px: `${Math.round(ix)}x${Math.round(iy)}` });
              }
            }
          }
        }
      }

      const total = Object.values(counts).reduce((s, n) => s + n, 0);
      const out = { ok: total === 0, total };
      if (overlap.length) out.overlap = overlap;
      if (overflow.length) out.overflow = overflow;
      if (img.length) out.img = img;
      if (unlabeled.length) out.unlabeled = unlabeled;
      if (clickable.length) out.clickable = clickable;
      if (contrast.length) out.contrast = contrast;
      if (truncatedNodes || Object.keys(counts).some((k) => counts[k] > CAP)) out.more = true;
      const keys = ["overlap", "overflow", "img", "unlabeled", "clickable", "contrast"];
      while (JSON.stringify(out).length > 1600) {
        let longest = "";
        for (const k of keys) if (out[k]?.length && (!longest || out[k].length > out[longest].length)) longest = k;
        if (!longest) break;
        out[longest].pop();
        if (!out[longest].length) delete out[longest];
        out.more = true;
      }
      return out;
    },
    swapStyle(href) {
      const ts = Math.max(Date.now(), (swapStyleTs || 0) + 1);
      swapStyleTs = ts;
      const stripStatic = (p) => {
        const clean = p.replace(/\\/g, "/").replace(/^\.\//, "").replace(/^\/+/, "");
        const stripped = clean.replace(/^(?:src\/main\/resources\/static|resources\/static|static|public|dist|build)\//i, "");
        return [clean, stripped].filter(Boolean);
      };
      const list = (Array.isArray(href) ? href : href ? [href] : [])
        .map((s) => String(s ?? "").replace(/\\/g, "/").split(/[?#]/)[0].trim())
        .filter(Boolean)
        .flatMap(stripStatic);
      const matchTarget = (u) => {
        if (!list.length) return true;
        const p = u.pathname;
        return list.some((clean) => p === `/${clean}` || p.endsWith(`/${clean}`));
      };
      let swapped = 0;
      const swapInRoot = (root, origin, baseHref) => {
        if (!root) return;
        for (const link of root.querySelectorAll('link[rel~="stylesheet"][href]')) {
          if (link.disabled || link.dataset.weftSwap === "1") continue;
          const u = URL.parse(link.href);
          if (!u || u.origin !== origin || !matchTarget(u)) continue;
          const prev = pendingSwap.get(link);
          if (prev) prev.cancel();
          u.searchParams.set("weft", String(ts));
          const clone = link.cloneNode(false);
          clone.href = u.toString();
          clone.dataset.weftSwap = "1";
          let done = false;
          const cleanup = () => {
            if (pendingSwap.get(link) === entry) pendingSwap.delete(link);
            clearTimeout(timer);
            clone.removeEventListener("load", finish);
            clone.removeEventListener("error", finish);
          };
          const finish = () => {
            if (done) return;
            done = true;
            cleanup();
            link.remove();
            delete clone.dataset.weftSwap;
          };
          const cancel = () => {
            if (done) return;
            done = true;
            cleanup();
            clone.remove();
          };
          const timer = setTimeout(finish, 3000);
          const entry = { cancel };
          pendingSwap.set(link, entry);
          clone.addEventListener("load", finish, { once: true });
          clone.addEventListener("error", finish, { once: true });
          link.after(clone);
          swapped++;
        }
        for (const styleEl of root.querySelectorAll("style")) {
          const text = styleEl.textContent;
          if (!text || !text.includes("@import")) continue;
          const next = text.replace(/@import\s+(?:url\(\s*)?(["']?)([^"')]+)\1\s*\)?/gi, (whole, q, rawUrl) => {
            const u = URL.parse(rawUrl, baseHref);
            if (!u || u.origin !== origin || !matchTarget(u)) return whole;
            u.searchParams.set("weft", String(ts));
            swapped++;
            return whole.replace(rawUrl, () => u.toString());
          });
          if (next !== text) styleEl.textContent = next;
        }
        let scanned = 0;
        for (const el of root.querySelectorAll("*")) {
          if (++scanned > MAX_DEEP_NODES) break;
          if (el.shadowRoot) swapInRoot(el.shadowRoot, origin, baseHref);
        }
      };
      for (const { doc } of collectDocs()) {
        swapInRoot(doc, doc.defaultView?.location?.origin ?? location.origin, doc.defaultView?.location?.href ?? location.href);
      }
      return { swapped };
    },
  };
}

/** Selecting and styling elements of the page. Elements have numbers; the page itself is not changed, except while a style is tried. */
function editor(say) {
  const byNumber = new Map();
  const numbers = new WeakMap();
  let next = 1 + Math.floor(Math.random() * 2 ** 40); // a number of an earlier load must not mean something now
  const number = (el) => {
    if (!numbers.has(el)) {
      numbers.set(el, next);
      byNumber.set(next++, new WeakRef(el));
    }
    return numbers.get(el);
  };
  const element = (n) => byNumber.get(n)?.deref();
  const box = (el) => {
    const r = el.getBoundingClientRect();
    return { x: r.x, y: r.y, width: r.width, height: r.height };
  };
  const place = (el) => {
    const way = [];
    for (let e = el; e.parentElement; e = e.parentElement) {
      let i = 0;
      for (let s = e.previousElementSibling; s; s = s.previousElementSibling) i++;
      way.unshift(i);
    }
    return way;
  };
  // Words that are tried: text node -> what the page itself says there. Everything that looks for an element goes by that.
  const said = new WeakMap();
  const texts = (el) => [...el.childNodes].filter((n) => n.nodeType === 3 && n.data.trim());
  const own = (el) => texts(el).map((n) => said.get(n) ?? n.data).join(" ").replace(/\s+/g, " ").trim();
  // Text of its own, or in parts that flow with it, as in <h1><span>.
  const words = (el) => !!own(el) || (!!el.textContent.trim() && [...el.children].every((c) => getComputedStyle(c).display.startsWith("inline") || getComputedStyle(c).display === "contents"));
  const kinds = { a: "Link", button: "Button", img: "Image", picture: "Image", svg: "Icon", video: "Video", input: "Field", textarea: "Field", select: "Choice", label: "Label", form: "Form", ul: "List", ol: "List", li: "Item", table: "Table", tr: "Row", td: "Cell", th: "Cell", nav: "Navigation", header: "Header", footer: "Footer", main: "Main", section: "Section", article: "Article", aside: "Side", p: "Text", dialog: "Dialog", canvas: "Drawing", body: "Page" };
  const label = (el) => kinds[el.localName] ?? (/^h[1-6]$/.test(el.localName) ? "Heading" : own(el) ? "Text" : "Box");

  // What is under the pointer.
  let over = 0;
  const hover = (el) => {
    const n = el && el !== document.documentElement && el !== document.body ? number(el) : 0;
    if (n === over) return;
    over = n;
    say("hover", n ? { id: n, label: label(el), box: box(el), place: place(el) } : { id: 0 });
  };
  const outer = (el) => el?.closest?.("svg") ?? el;
  let hoverRaf = 0;
  let hoverTarget = null;
  const flushHover = () => {
    hoverRaf = 0;
    hover(hoverTarget);
  };
  addEventListener("pointermove", (e) => {
    if (!e.isTrusted) return;
    hoverTarget = e.buttons ? null : outer(e.target);
    if (!hoverRaf) hoverRaf = requestAnimationFrame(flushHover);
  }, { capture: true, passive: true });
  const clearHover = () => {
    if (hoverRaf) { cancelAnimationFrame(hoverRaf); hoverRaf = 0; }
    hoverTarget = null;
    hover(null);
  };
  document.addEventListener("pointerleave", clearHover, { passive: true });
  addEventListener("scroll", clearHover, { capture: true, passive: true });

  // Where the chosen elements are, for as long as some are chosen.
  let chosen = [];
  let toldBoxes = null;
  const sameBoxes = (a, b) => {
    if (!a || a.length !== b.length) return false;
    for (let i = 0; i < a.length; i++) {
      const x = a[i], y = b[i];
      if (x.id !== y.id || x.x !== y.x || x.y !== y.y || x.width !== y.width || x.height !== y.height || x.round !== y.round) return false;
    }
    return true;
  };
  const follow = () => {
    if (!chosen.length) return undefined;
    const boxes = [];
    for (let i = 0; i < chosen.length; i++) {
      const n = chosen[i];
      const el = element(n);
      if (!el?.isConnected) continue;
      const r = el.getBoundingClientRect();
      boxes.push({ id: n, x: r.x, y: r.y, width: r.width, height: r.height, round: getComputedStyle(el).borderRadius });
    }
    if (sameBoxes(toldBoxes, boxes)) return false;
    say("boxes", { boxes });
    toldBoxes = boxes;
    return true;
  };

  let pinned = [];
  let toldPins = null;
  const samePins = (a, b) => {
    if (!a || a.length !== b.length) return false;
    for (let i = 0; i < a.length; i++) {
      const x = a[i], y = b[i];
      if (x.id !== y.id || x.x !== y.x || x.y !== y.y) return false;
    }
    return true;
  };
  const pinAt = new Map(); // id -> element, and when it was looked for
  const find = ({ place: way, tag, text }) => {
    let el = document.documentElement;
    for (const i of way) el = el?.children[i];
    if (el?.localName !== tag) el = null;
    if (el && own(el).slice(0, 60) === text) return el;
    return (text && [...document.getElementsByTagName(tag)].find((x) => own(x).slice(0, 60) === text)) || el;
  };
  const pin = () => {
    if (!pinned.length) return undefined;
    const now = performance.now();
    const pins = pinned.map((p) => {
      let was = pinAt.get(p.id);
      if (!was || now - was.when > 1000 || (was.el && !was.el.isConnected)) pinAt.set(p.id, was = { el: find(p), when: now });
      const r = was.el?.getBoundingClientRect();
      // What is not shown now, such as a menu that is closed, has no place. Its pin stays where it was on the page.
      const x = r?.width ? r.x + p.fx * r.width : p.x - scrollX;
      const y = r?.width ? r.y + p.fy * r.height : p.y - scrollY;
      return { id: p.id, x: Math.round(x), y: Math.round(y) };
    });
    if (samePins(toldPins, pins)) return false;
    say("pins", { pins });
    toldPins = pins;
    return true;
  };

  // Styles that are tried. The page's own inline style comes back afterwards.
  const tried = new Map(); // number -> property -> what was there
  const restore = (n, property) => {
    const was = tried.get(n);
    const el = element(n);
    for (const [p, [value, priority]] of [...(was ?? [])]) {
      if (property && p !== property) continue;
      el?.style.setProperty(p, value, priority);
      was.delete(p);
    }
    if (el && !el.getAttribute("style")) el.removeAttribute("style");
  };

  return {
    choose(list) {
      chosen = list.slice(0, 500);
      toldBoxes = null;
      keepLooking(follow);
      return true;
    },
    show(n) {
      const el = element(n);
      const r = el?.getBoundingClientRect();
      if (r && (r.bottom < 0 || r.top > innerHeight)) el.scrollIntoView({ block: "center" });
      return true;
    },
    // Everything that can be seen on the page, in order: the first ones, and in any case the chosen one with what it is in.
    layers(want) {
      const out = [];
      const keep = new Set();
      for (let e = want && element(want); e; e = e.parentElement) keep.add(e);
      const walk = (el, up, way) => {
        let i = -1;
        for (const c of el.children) {
          i++;
          if (out.length >= 500 && !keep.has(c) || /^(script|style|template|noscript|link|meta|br|wbr|nextjs-portal|vite-error-overlay)$/.test(c.localName)) continue;
          const s = getComputedStyle(c);
          if (s.display === "none") continue;
          const n = number(c);
          out.push({ id: n, up, label: label(c), text: own(c).slice(0, 60), place: [...way, i] });
          if (c.localName !== "svg") walk(c, n, [...way, i]);
        }
      };
      if (document.body) walk(document.body, 0, place(document.body));
      return out;
    },
    // The element that is now at a place where another was before the page loaded again.
    at(way) {
      let el = document.documentElement;
      for (const i of way) el = el?.children[i];
      return el ? number(el) : 0;
    },
    style(n, properties, alike) {
      const el = element(n);
      const s = getComputedStyle(el);
      const out = { values: {}, rules: {}, rem: parseFloat(getComputedStyle(document.documentElement).fontSize) || 16, layout: { display: s.display, text: words(el) }, tried: [...(tried.get(n)?.keys() ?? [])], picture: /^(img|video)$/.test(el.localName) ? el.currentSrc || el.src || "" : "" };
      const parts = texts(el);
      out.words = { parts: parts.length, now: parts.map((t) => t.data.trim()).join(" "), was: own(el) };
      const same = new Set(alike.map(element));
      const all = ruling(el);
      const others = new Map();
      const count = (s) => { if (!others.has(s)) others.set(s, [...document.querySelectorAll(s)].filter((x) => !same.has(x)).length); return others.get(s); };
      for (const p of properties) {
        out.values[p] = /colou?r$/.test(p) ? hex(value(s, p)) : value(s, p);
        const rule = tried.get(n)?.has(p) ? null : decides(el, p, all);
        out.rules[p] = rule && { inline: rule.inline, selector: rule.selector, media: rule.media, declared: rule.declared, others: rule.inline ? 0 : count(rule.selector) };
      }
      return out;
    },
    // On another page: how many elements a rule styles that are not of the same kind as the chosen one.
    count(selector, tag, className) {
      return [...document.querySelectorAll(selector)].filter((x) => x.localName !== tag || x.className !== className).length;
    },
    // Whether a rule styles anything on this page.
    styles: (selector) => !!document.querySelector(selector),
    kind(n) {
      const el = element(n);
      return { tag: el.localName, className: String(el.className), label: label(el), text: own(el).slice(0, 60), place: place(el) };
    },
    try(list, property, v) {
      for (const n of list) {
        const el = element(n);
        if (!el?.style) continue;
        if (v === null) {
          restore(n, property);
          continue;
        }
        if (!tried.has(n)) tried.set(n, new Map());
        if (!tried.get(n).has(property)) tried.get(n).set(property, [el.style.getPropertyValue(property), el.style.getPropertyPriority(property)]);
        el.style.setProperty(property, v, "important");
      }
      return true;
    },
    // Shows other words, or with null the page's own again. Only the text itself changes, so frameworks go on with it.
    say(list, text) {
      for (const n of list) {
        const el = element(n);
        const parts = el ? texts(el) : [];
        if (parts.length !== 1) continue;
        const was = said.get(parts[0]);
        if (text === null) {
          if (was !== undefined) parts[0].data = was;
          said.delete(parts[0]);
          continue;
        }
        if (!text.trim()) continue;
        if (was === undefined) said.set(parts[0], parts[0].data);
        const [, before, after] = parts[0].data.match(/^(\s*)[^]*?(\s*)$/);
        parts[0].data = before + text + after;
      }
      return true;
    },
    // The words that were shown are in the code now.
    said(list) {
      for (const n of list) for (const t of element(n) ? texts(element(n)) : []) said.delete(t);
      return true;
    },
    // What else a rule styles.
    touched(selector, alike) {
      const same = new Set(alike.map(element));
      return [...document.querySelectorAll(selector)].filter((x) => !same.has(x)).slice(0, 200).map(number);
    },
    // Takes a tried style away, if the page now looks the same without it. "gone": the element is.
    settle(list, property) {
      const el = element(list[0]);
      if (!el?.isConnected) return "gone";
      const v = el.style.getPropertyValue(property);
      // With a transition the old value is there for a moment, and in a window that is covered for as long as it is.
      const still = [el.style.getPropertyValue("transition"), el.style.getPropertyPriority("transition")];
      el.style.setProperty("transition", "none", "important");
      const want = value(getComputedStyle(el), property);
      this.try(list, property, null);
      const same = value(getComputedStyle(el), property) === want;
      if (!same) this.try(list, property, v);
      getComputedStyle(el).opacity;
      el.style.setProperty("transition", ...still);
      if (!el.getAttribute("style")) el.removeAttribute("style");
      return same;
    },
    /** weft shows no name any more. The page may not have felt that the pointer left it, so it says the next one in any case. */
    forget() { over = 0; },
    under(x, y) {
      const el = outer(document.elementFromPoint(x, y));
      return el && el !== document.documentElement && el !== document.body ? { id: number(el), label: label(el), text: own(el).slice(0, 60), box: box(el), place: place(el) } : null;
    },
    // What is at a point, said so that it can be found again after the page changed. px, py: the point to keep, seen from there.
    spot(x, y, px = x, py = y) {
      const el = outer(document.elementFromPoint(x, y)) ?? document.body;
      const r = el.getBoundingClientRect();
      return { place: place(el), tag: el.localName, label: label(el), text: own(el).slice(0, 60), fx: r.width ? (px - r.x) / r.width : 0, fy: r.height ? (py - r.y) / r.height : 0, x: px + scrollX, y: py + scrollY };
    },
    describeElement(n) {
      const el = element(n);
      if (!el?.isConnected) return null;
      const r = el.getBoundingClientRect();
      const selName = (e) => {
        const tag = e.localName;
        const id = e.id ? `#${e.id}` : "";
        const cls = [...e.classList].slice(0, 6).map((c) => `.${c}`).join("");
        const attr = !id && e.getAttribute("data-testid") ? `[data-testid="${e.getAttribute("data-testid")}"]`
          : !id && !cls && e.getAttribute("aria-label") ? `[aria-label="${e.getAttribute("aria-label").slice(0, 40)}"]` : "";
        return tag + id + cls + attr;
      };
      const path = [];
      for (let cur = el; cur && cur !== document.body && path.length < 5; cur = cur.parentElement) path.unshift(selName(cur));
      const cs = getComputedStyle(el);
      const bits = [];
      if (r.width && r.height) bits.push(`${Math.round(r.width)}x${Math.round(r.height)}px`);
      if (cs.backgroundColor && cs.backgroundColor !== "rgba(0, 0, 0, 0)" && cs.backgroundColor !== "transparent") bits.push(`bg ${cs.backgroundColor}`);
      if (cs.borderRadius && cs.borderRadius !== "0px") bits.push(`radius ${cs.borderRadius}`);
      if (cs.color) bits.push(`color ${cs.color}`);
      if (cs.fontSize) bits.push(`font ${cs.fontSize}`);
      const text = (el.innerText || el.getAttribute?.("aria-label") || "").replace(/\s+/g, " ").trim().slice(0, 200);
      let view = "";
      for (const s of ["main h1", "h1", '[role="heading"][aria-level="1"]', "main h2"]) {
        const h = document.querySelector(s);
        if (h && h.checkVisibility?.({ visibilityProperty: true, opacityProperty: true })) {
          const t = (h.innerText ?? "").replace(/\s+/g, " ").trim().slice(0, 80);
          if (t) { view = t; break; }
        }
      }
      if (!view) view = (document.title || "").trim().slice(0, 80);
      let desc = path.join(" > ") || el.localName;
      if (bits.length) desc += ` [${bits.join(", ")}]`;
      const extra = context(el, cs);
      if (extra.length) desc += ` {${extra.join("; ").slice(0, 400)}}`;
      if (text) desc += `, with the text "${text}"`;
      if (view && view !== text) desc += `, in view "${view}"`;
      return {
        element: desc,
        box: { x: r.x, y: r.y, width: r.width, height: r.height },
        spot: { place: place(el), tag: el.localName, label: label(el), text: own(el).slice(0, 60), fx: 0, fy: 0, x: r.x + scrollX, y: r.y + scrollY },
      };
    },
    box: (n) => box(element(n)),
    // Says where these spots are, for as long as there are some.
    pins(list) {
      pinned = list.slice(0, 200);
      toldPins = null;
      if (pinned.length) keepLooking(pin);
      return true;
    },
    // Text that can be seen on the page.
    find(text, { case: exact, word }) {
      const re = new RegExp(`${word ? "(?<![\\p{L}\\p{N}_])" : ""}${text.slice(0, 500).replace(/[.*+?^${}()|[\]\\/]/g, "\\$&")}${word ? "(?![\\p{L}\\p{N}_])" : ""}`, exact ? "gu" : "giu");
      const out = { count: 0, hits: [] };
      const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
      for (let n = walk.nextNode(); n && out.count < 1000; n = walk.nextNode()) {
        const el = n.parentElement;
        const all = n.data.replace(/\s+/g, " ");
        const found = [...all.matchAll(re)];
        if (!found.length || /^(script|style|template|noscript|title)$/.test(el.localName) || !el.checkVisibility({ visibilityProperty: true })) continue;
        out.count += found.length;
        for (const m of found) if (out.hits.length < 50) out.hits.push({ id: number(el), before: all.slice(Math.max(0, m.index - 30), m.index).trimStart(), text: m[0], after: all.slice(m.index + m[0].length, m.index + m[0].length + 100) });
      }
      return out;
    },
    // Where the page shows a picture of this name. Tools add letters to the name: hvar-Bq2x9TkL.jpg.
    pictures(name) {
      const dot = name.lastIndexOf(".");
      const plain = (t) => t.replace(/[.*+?^${}()|[\]\\/]/g, "\\$&");
      const re = new RegExp(`(^|[/"(])${plain(name.slice(0, dot))}([.-][\\w-]{6,})?${plain(name.slice(dot))}($|[?#&")])`);
      const is = (u) => { try { return re.test(decodeURIComponent(u)); } catch { return re.test(u); } };
      const out = [];
      for (const el of document.querySelectorAll("*")) {
        if (out.length >= 20) break;
        if (is(el.currentSrc || el.getAttribute("src") || el.getAttribute("href") || "") && /^(img|image|video|source)$/.test(el.localName) || is(getComputedStyle(el).backgroundImage)) out.push(number(el));
      }
      return out;
    },
    // The colours that the project gives a name.
    colours() {
      const root = getComputedStyle(document.documentElement);
      const found = new Map();
      const read = (list) => {
        for (const r of list) {
          if (r.style && /^(:root|html|body|:host|\s|,)+$/.test(r.selectorText ?? "-")) {
            for (const p of r.style) if (p.startsWith("--") && !p.startsWith("--tw-")) {
              const v = root.getPropertyValue(p).trim();
              if (v && CSS.supports("color", v)) found.set(p, hex(v));
            }
          }
          if (r.cssRules && !(r instanceof CSSMediaRule)) read(r.cssRules);
        }
      };
      for (const s of sheets()) read(s);
      return [...found].slice(0, 80).map(([name, v]) => ({ name, value: v }));
    },
  };

  /** More of what an element is, kept short: its place among siblings, route and tab, what an svg is painted with, the rules that win. */
  function context(el, cs) {
    const extra = [];
    const kin = el.parentElement ? [...el.parentElement.children].filter((c) => c.localName === el.localName) : [];
    if (kin.length > 1) extra.push(`nth-of-type ${kin.indexOf(el) + 1} of ${kin.length}`);
    const route = `${location.hash}${location.search}`.slice(0, 80);
    if (route) extra.push(`route ${route}`);
    const current = el.closest("[aria-current]")?.getAttribute("aria-current");
    if (current && current !== "false") extra.push(`aria-current=${current}`);
    if (el.getAttribute("aria-selected") === "true") extra.push("selected tab");
    const svg = el.localName === "svg" ? el : el.closest("svg") ?? el.querySelector("svg");
    if (svg) {
      const ps = getComputedStyle(svg.contains(el) ? el : svg.querySelector("path, circle, rect, line, polyline, polygon, ellipse") ?? svg);
      const box = svg.getAttribute("viewBox");
      extra.push(`svg ${[box && `viewBox="${box.slice(0, 30)}"`, ps.fill && `fill ${ps.fill.slice(0, 30)}`, ps.stroke && ps.stroke !== "none" && `stroke ${ps.stroke.slice(0, 30)}`].filter(Boolean).join(" ")}`);
    }
    try {
      const all = ruling(el);
      const winners = new Set();
      const tokens = new Map();
      for (const p of ["color", "background-color", "font-size", "border-radius", "padding", "width"]) {
        const rule = decides(el, p, all);
        if (!rule || rule.inline) continue;
        winners.add(rule.selector.slice(0, 60));
        for (const [, name] of rule.declared.matchAll(/var\((--[\w-]+)/g)) tokens.set(name, cs.getPropertyValue(name).trim().slice(0, 24));
      }
      if (winners.size) extra.push(`rule ${[...winners].slice(0, 3).join(" | ")}`);
      if (tokens.size) extra.push(`vars ${[...tokens].slice(0, 6).map(([k, v]) => (v ? `${k}=${v}` : k)).join(" ")}`);
    } catch {
      // a page that does not let its rules be read
    }
    return extra;
  }

  function value(s, p) {
    const sides = (a, b = "") => ["top", "right", "bottom", "left"].map((x) => `${a}-${x}${b}`);
    const parts = {
      "border-radius": ["top-left", "top-right", "bottom-right", "bottom-left"].map((c) => `border-${c}-radius`),
      "border-width": sides("border", "-width"), "border-color": sides("border", "-color"), "border-style": sides("border", "-style"), padding: sides("padding"), "padding-inline": ["padding-left", "padding-right"], "padding-block": ["padding-top", "padding-bottom"], gap: ["row-gap", "column-gap"],
    }[p] ?? [p];
    const all = parts.map((x) => s.getPropertyValue(x));
    return all.every((v) => v === all[0]) ? all[0] : "mixed";
  }

  function sheets() {
    const out = [];
    for (const s of [...document.styleSheets, ...document.adoptedStyleSheets]) {
      try {
        if (!s.disabled && (!s.media.mediaText || matchMedia(s.media.mediaText).matches)) out.push(s.cssRules);
      } catch {
        // a sheet of another site
      }
    }
    return out;
  }

  /** All rules that style an element now, with what they count. They are looked for once, and not for each property. */
  function ruling(el) {
    const found = [];
    const layers = [];
    let order = 0;
    const layer = (name) => { if (!layers.includes(name)) layers.push(name); return layers.indexOf(name); };
    const read = (list, up, media, inLayer) => {
      for (const r of list) {
        if (r instanceof CSSStyleRule || (up && r.constructor.name === "CSSNestedDeclarations")) {
          const selector = r instanceof CSSStyleRule ? nest(up, r.selectorText) : up;
          let mine = -1;
          for (const s of selector.includes(",") ? split(selector) : [selector]) {
            try {
              if (el.matches(s)) mine = Math.max(mine, weight(s));
            } catch {
              // ::before and the like
            }
          }
          // Layers count from the first to the last, and everything outside of them wins. With !important it is the other way round.
          if (mine >= 0) found.push({ style: r.style, l: inLayer === null ? 1e6 : layer(inLayer), mine, order: order++, selector, media });
          if (r.cssRules?.length) read(r.cssRules, selector, media, inLayer);
        } else if (r instanceof CSSLayerStatementRule) r.nameList.forEach((n) => layer(inLayer ? `${inLayer}.${n}` : n));
        else if (r instanceof CSSLayerBlockRule) {
          const n = inLayer ? `${inLayer}.${r.name}` : r.name || `(${order++})`;
          layer(n);
          read(r.cssRules, up, media, n);
        } else if (r instanceof CSSMediaRule) {
          if (matchMedia(r.conditionText).matches) read(r.cssRules, up, [...media, r.conditionText], inLayer);
        } else if (r instanceof CSSSupportsRule) read(r.cssRules, up, [...media, r.conditionText], inLayer);
        else if (r instanceof CSSContainerRule) read(r.cssRules, up, [...media, r.conditionText], inLayer);
        else if (r instanceof CSSImportRule && r.styleSheet) {
          try {
            read(r.styleSheet.cssRules, up, media, r.layerName || inLayer);
          } catch {
            // a sheet of another site
          }
        }
      }
    };
    for (const s of sheets()) read(s, "", [], null);
    return found;
  }

  /** The rule that decides a property of an element now. */
  function decides(el, property, all) {
    const spelled = { "border-radius": ["border-top-left-radius"], "border-width": ["border-top-width", "border"], "border-color": ["border-top-color", "border"], "border-style": ["border-top-style", "border"], padding: ["padding-top", "padding-left"], "padding-inline": ["padding-left", "padding-right", "padding-inline-start", "padding"], "padding-block": ["padding-top", "padding-bottom", "padding-block-start", "padding"], gap: ["row-gap", "column-gap", "grid-gap"], "background-color": ["background"], "font-size": ["font"], "font-weight": ["font"] }[property] ?? [];
    const of = (style) => {
      for (const p of [property, ...spelled]) {
        const v = style.getPropertyValue(p);
        if (v) return [v, style.getPropertyPriority(p) === "important" ? 1 : 0];
      }
      return null;
    };
    let best = null;
    const better = (a, b) => { for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return a[i] > b[i]; return true; };
    for (const r of all) {
      const got = of(r.style);
      if (!got) continue;
      const rank = [got[1], got[1] ? -r.l : r.l, r.mine, r.order];
      if (!best || better(rank, best.rank)) best = { rank, inline: false, selector: r.selector, media: r.media, declared: got[0] };
    }
    const inline = el.style && of(el.style);
    if (inline && (inline[1] || !best?.rank[0])) return { inline: true, selector: "", media: [], declared: inline[0] };
    return best;
  }

  function split(selector) {
    const out = [""];
    let deep = 0;
    for (const c of selector) {
      if (c === "(" || c === "[") deep++;
      else if (c === ")" || c === "]") deep--;
      if (c === "," && !deep) out.push("");
      else out[out.length - 1] += c;
    }
    return out.map((s) => s.trim());
  }

  function nest(up, own) {
    if (!up) return own;
    const ups = split(up);
    const owns = split(own);
    const out = [];
    let len = 0;
    for (const u of ups) {
      for (const o of owns) {
        const s = o.includes("&") ? o.replaceAll("&", u) : `${u} ${o}`;
        if (s.length > 2048 || len + s.length > 2048 || out.length >= 64) return out.join(", ") || own.slice(0, 2048);
        out.push(s);
        len += s.length + 2;
      }
    }
    return out.join(", ");
  }

  function weight(selector) {
    let ids = 0, classes = 0, tags = 0;
    const s = selector.replace(/:where\((?:[^()]|\([^()]*\))*\)/g, "").replace(/\\./g, "x").replace(/:(?:is|not|has)\(/g, "(").replace(/\[[^\]]*\]/g, () => { classes++; return ""; });
    ids += (s.match(/#[\w-]+/g) ?? []).length;
    classes += (s.match(/\.[\w-]+|(?<!:):(?!:)[\w-]+/g) ?? []).length;
    tags += (s.match(/(?:^|[\s>+~(,])[a-zA-Z][\w-]*|::[\w-]+/g) ?? []).length;
    return ids * 1e6 + classes * 1e3 + tags;
  }

  function hex(colour) {
    hex.pen ??= new OffscreenCanvas(1, 1).getContext("2d", { willReadFrequently: true });
    hex.pen.clearRect(0, 0, 1, 1);
    hex.pen.fillStyle = "#000";
    hex.pen.fillStyle = colour;
    hex.pen.fillRect(0, 0, 1, 1);
    const [r, g, b, a] = hex.pen.getImageData(0, 0, 1, 1).data;
    if (!a) return "transparent";
    return `#${[r, g, b, ...(a < 255 ? [a] : [])].map((v) => v.toString(16).padStart(2, "0")).join("")}`;
  }
}
})();
