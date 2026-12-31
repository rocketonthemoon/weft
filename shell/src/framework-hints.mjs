/**
 * Framework development source-hint helpers for Astro 5, Preact, and Svelte 5.
 *
 * The `read*Hint` and `observeAstroSources` functions are intentionally self-contained
 * (no module-scope closures) so they can be imported directly in Node tests and serialized
 * into a page script via `.toString()` alongside `trace` in `pick.mjs`.
 */

export const ASTRO_SOURCE_FILE = "data-astro-source-file";
export const ASTRO_SOURCE_LOC = "data-astro-source-loc";

/** True when `file` looks like a plausible project source path (not a framework/dependency internal). */
export function isOwnSourceFile(file) {
  return (
    typeof file === "string" &&
    file.length > 0 &&
    file.length < 1000 &&
    !/(^|[\\/])(node_modules|\.svelte-kit)[\\/]/.test(file)
  );
}

/**
 * Installs a MutationObserver that captures Astro 5's `data-astro-source-file` and
 * `data-astro-source-loc` attributes into a WeakMap before Astro's dev toolbar strips them.
 * Only non-empty `oldValue` strings are recorded so subsequent removals or additions never
 * overwrite an already-captured path.
 */
export function observeAstroSources(doc, notes = new WeakMap(), Observer = globalThis.MutationObserver) {
  const FILE = "data-astro-source-file";
  const LOC = "data-astro-source-loc";
  if (!doc || typeof Observer !== "function") {
    return { notes, observer: null, disconnect() {} };
  }
  const observer = new Observer((records) => {
    if (!Array.isArray(records)) return;
    for (const rec of records) {
      const target = rec?.target;
      const attr = rec?.attributeName;
      const oldValue = rec?.oldValue;
      if (!target || typeof target !== "object") continue;
      if (attr !== FILE && attr !== LOC) continue;
      if (typeof oldValue !== "string" || !oldValue || oldValue.length >= 1000) continue;
      let note = notes.get(target);
      if (!note) notes.set(target, (note = {}));
      note[attr] = oldValue;
    }
  });
  try {
    observer.observe(doc, {
      subtree: true,
      attributes: true,
      attributeOldValue: true,
      attributeFilter: [FILE, LOC],
    });
  } catch {
    return { notes, observer: null, disconnect() {} };
  }
  return {
    notes,
    observer,
    disconnect() {
      try { observer.disconnect(); } catch { /* already detached */ }
    },
  };
}

/**
 * Reads Astro 5 source hints for `el`, checking live attributes first, then captured WeakMap
 * entries (from `observeAstroSources`), and finally `<astro-island component-url="...">`.
 * Standalone (no module-scope closures).
 */
export function readAstroHint(el, notes = null, captured = null) {
  if (!el || el.nodeType !== 1) return null;
  const FILE = "data-astro-source-file";
  const LOC = "data-astro-source-loc";
  const ownFile = (file) => (
    typeof file === "string" &&
    file.length > 0 &&
    file.length < 1000 &&
    !/(^|[\\/])(node_modules|\.svelte-kit)[\\/]/.test(file)
  );
  const parseLoc = (loc) => {
    if (typeof loc !== "string") return null;
    const m = /^(\d{1,7}):(\d{1,7})$/.exec(loc.trim());
    if (!m) return null;
    const line = Number(m[1]);
    const col = Number(m[2]);
    if (!Number.isInteger(line) || !Number.isInteger(col) || line < 1 || col < 1) return null;
    return { line, col };
  };
  const cleanIslandUrl = (url) => {
    if (typeof url !== "string" || !url || url.length >= 1000) return "";
    const cleaned = url.replace(/^\/(@fs(?=\/)(\/(?=[A-Za-z]:))?)?/, "");
    return ownFile(cleaned) ? cleaned : "";
  };
  const readOne = (node) => {
    const liveFile = typeof node.getAttribute === "function" ? node.getAttribute(FILE) : null;
    if (ownFile(liveFile)) {
      const liveLoc = typeof node.getAttribute === "function" ? node.getAttribute(LOC) : null;
      return { file: liveFile, loc: typeof liveLoc === "string" ? liveLoc : null, tag: String(node.localName ?? ""), taken: false };
    }
    const note = notes && typeof notes.get === "function" ? notes.get(node) : null;
    if (note && ownFile(note[FILE])) {
      return { file: note[FILE], loc: typeof note[LOC] === "string" ? note[LOC] : null, tag: String(node.localName ?? ""), taken: true };
    }
    return null;
  };

  let hit = readOne(el);
  if (!hit && captured && typeof captured === "object" && ownFile(captured.file)) {
    hit = {
      file: captured.file,
      loc: typeof captured.loc === "string" ? captured.loc : null,
      tag: typeof captured.tag === "string" ? captured.tag : String(el.localName ?? ""),
      taken: captured.taken !== false,
    };
  }

  const files = [];
  const addFile = (f) => { if (ownFile(f) && files.length < 20 && !files.includes(f)) files.push(f); };
  let island = false;
  let slotted = false;
  for (let cur = el, depth = 0; cur && depth < 64; cur = cur.parentElement, depth++) {
    const name = String(cur.localName ?? "").toLowerCase();
    if (name === "astro-slot") {
      slotted = true;
    } else if (name === "astro-island" && !slotted) {
      const url = typeof cur.getAttribute === "function" ? cur.getAttribute("component-url") : "";
      const file = cleanIslandUrl(url);
      if (file) {
        addFile(file);
        if (!hit) {
          hit = { file, loc: null, tag: "", taken: true };
          island = true;
        }
      }
    } else {
      const own = cur === el ? hit : readOne(cur);
      if (own?.file) addFile(own.file);
    }
  }
  if (!hit && !files.length) return null;
  if (hit?.file && !files.includes(hit.file)) files.unshift(hit.file);
  const parsed = hit ? parseLoc(hit.loc) : null;
  return {
    file: hit?.file ?? "",
    line: parsed?.line ?? 0,
    col: parsed?.col ?? 0,
    loc: hit?.loc ?? null,
    at: hit?.file && parsed ? `${hit.file}:${parsed.line}:${parsed.col}` : "",
    tag: hit?.tag ?? "",
    taken: hit ? !!hit.taken : false,
    island,
    files: files.slice(0, 20),
  };
}

/**
 * Walks Preact's `__v` (direct vnode pointer / `__` parent links) and `__k` (container
 * subtree children) pointers to recover component `__source` / file:line metadata.
 * Guarded by WeakSets and depth/node caps so circular vnode graphs cannot hang.
 * Standalone (no module-scope closures).
 */
export function readPreactHint(el, opts = {}) {
  if (!el || el.nodeType !== 1) return null;
  const maxNodes = Number.isInteger(opts?.maxNodes) && opts.maxNodes > 0 ? opts.maxNodes : 20000;
  const maxDepth = Number.isInteger(opts?.maxDepth) && opts.maxDepth > 0 ? opts.maxDepth : 500;
  const ownFile = (file) => (
    typeof file === "string" &&
    file.length > 0 &&
    file.length < 1000 &&
    !/(^|[\\/])(node_modules|\.svelte-kit)[\\/]/.test(file)
  );
  const isPos = (n) => Number.isInteger(n) && n >= 1 && n < 1e7;
  const vnodeName = (v) => {
    const t = v?.type;
    if (typeof t === "function") return typeof t.displayName === "string" && t.displayName ? t.displayName : typeof t.name === "string" ? t.name : "";
    return "";
  };
  const vnodeSource = (v) => {
    const src = v?.__source;
    if (!src || !ownFile(src.fileName) || !isPos(src.lineNumber)) return null;
    const col = Number.isInteger(src.columnNumber) && src.columnNumber >= 0 ? src.columnNumber : 0;
    return { file: src.fileName, line: src.lineNumber, col };
  };
  const containsEl = (root, target) => {
    if (root === target) return true;
    try { return typeof root.contains === "function" && root.contains(target); } catch { return false; }
  };

  let path = null;
  let cycleDetected = false;
  let truncated = false;

  // Prefer direct `__v` pointer and walk parent `__` links when available.
  if (el.__v && typeof el.__v === "object") {
    const direct = [];
    const seenUp = new WeakSet();
    let cur = el.__v;
    while (cur && typeof cur === "object") {
      if (seenUp.has(cur)) { cycleDetected = true; break; }
      if (direct.length >= maxDepth) { truncated = true; break; }
      seenUp.add(cur);
      direct.push(cur);
      cur = cur.__;
    }
    if (direct.length) path = direct.reverse();
  }

  // Otherwise locate the nearest ancestor holding `__k` and DFS down to `el`.
  if (!path) {
    let container = el.__k ? el : el.parentElement;
    for (let up = 0; container && !container.__k && up < maxDepth; up++) {
      container = container.parentElement;
    }
    if (!container?.__k) return null;

    const visited = new WeakSet();
    const walkPath = [];
    let seen = 0;
    const roots = Array.isArray(container.__k) ? container.__k : [container.__k];

    const find = (vnode) => {
      if (!vnode || typeof vnode !== "object") return false;
      if (visited.has(vnode)) { cycleDetected = true; return false; }
      if (++seen > maxNodes || walkPath.length >= maxDepth) { truncated = true; return false; }
      visited.add(vnode);
      const drew = typeof vnode.type === "string" ? vnode.__e : null;
      if (drew && !containsEl(drew, el)) return false;
      walkPath.push(vnode);
      if (drew === el || vnode.__e === el && typeof vnode.type === "string") return true;
      const kids = vnode.__k;
      if (Array.isArray(kids)) {
        for (const child of kids) {
          if (find(child)) return true;
        }
      } else if (kids && typeof kids === "object") {
        if (find(kids)) return true;
      }
      walkPath.pop();
      return false;
    };

    for (const root of roots) {
      if (find(root)) {
        path = walkPath;
        break;
      }
    }
    if (!path) {
      return cycleDetected || truncated ? { made: [], owners: [], files: [], near: false, cycleDetected, truncated } : null;
    }
  }

  const made = [];
  const owners = [];
  const files = [];
  let near = false;
  let foundAny = false;
  const lastIdx = path.length - 1;

  for (let i = lastIdx; i >= 0; i--) {
    const v = path[i];
    const name = vnodeName(v);
    if (name && owners.length < 20 && !owners.includes(name)) owners.push(name);
    const src = vnodeSource(v);
    if (!src) continue;
    if (!foundAny) {
      foundAny = true;
      near = i !== lastIdx;
    }
    if (files.length < 20 && !files.includes(src.file)) files.push(src.file);
    if (made.length < 8) {
      made.push({ file: src.file, line: src.line, col: src.col, sure: i === lastIdx, code: -1 });
    }
  }
  if (!made.length && !owners.length && !cycleDetected && !truncated) return null;
  return { made, owners, files, near, cycleDetected, truncated };
}

/**
 * Reads and validates Svelte 4/5 `__svelte_meta` hints on `el`.
 * Detects:
 *   - Svelte 5 hydration order shifts (comment node before + unannotated non-sveltekit sibling after)
 *   - Implausible tag mismatches (when metadata supplies a tag name differing from `el.localName`)
 *   - Invalid/non-positive line or column numbers
 * When a mismatch is detected, `at` is cleared and `mismatch: true` with `reason` is returned
 * so callers fall back safely instead of jumping to a stale/wrong line.
 * Standalone (no module-scope closures).
 */
export function readSvelteHint(el) {
  if (!el || el.nodeType !== 1) return null;
  const meta = el.__svelte_meta;
  if (!meta || typeof meta !== "object") return null;
  const ownFile = (file) => (
    typeof file === "string" &&
    file.length > 0 &&
    file.length < 1000 &&
    !/(^|[\\/])(node_modules|\.svelte-kit)[\\/]/.test(file)
  );
  const files = [];
  const addFile = (file) => { if (ownFile(file) && files.length < 20 && !files.includes(file)) files.push(file); };

  const loc = meta.loc;
  const hasLoc = loc && typeof loc === "object" && ownFile(loc.file);
  const isSvelte4 = Boolean(hasLoc && "char" in loc);
  const rawLine = hasLoc ? loc.line : NaN;
  const rawCol = hasLoc ? loc.column : NaN;
  const line = isSvelte4 ? rawLine + 1 : rawLine;
  const col = Number.isInteger(rawCol) ? rawCol + 1 : 0;

  if (hasLoc) addFile(loc.file);
  const seenParents = new WeakSet();
  for (let by = meta.parent, n = 0; by && typeof by === "object" && n < 200; by = by.parent, n++) {
    if (seenParents.has(by)) break;
    seenParents.add(by);
    if (ownFile(by.file)) addFile(by.file);
  }
  if (!hasLoc && !files.length) return null;

  const fail = (reason) => ({
    at: "",
    file: hasLoc ? loc.file : "",
    line: 0,
    col: 0,
    version: hasLoc ? (isSvelte4 ? 4 : 5) : 0,
    files,
    mismatch: true,
    reason,
  });

  if (!hasLoc) return fail("missing-loc");
  if (!Number.isInteger(line) || line < 1 || line >= 1e7) return fail("invalid-line");
  if (!Number.isInteger(col) || col < 1 || col >= 1e7) return fail("invalid-column");

  const metaTag = typeof meta.tag === "string" && meta.tag ? meta.tag : typeof loc.tag === "string" && loc.tag ? loc.tag : "";
  const actualTag = String(el.localName ?? "").toLowerCase();
  if (metaTag) {
    const expectedTag = metaTag.toLowerCase();
    if (expectedTag !== "svelte:element" && actualTag && expectedTag !== actualTag) {
      return fail("tag-mismatch");
    }
  }

  // Hydration order shift (Svelte 5): a comment marker before an element plus a trailing
  // unannotated non-sveltekit sibling element indicates `{@html}` or dynamic component
  // output shifted subsequent `__svelte_meta` pointers.
  const hasSameFile = (node) => {
    const nodeLoc = node?.__svelte_meta?.loc;
    return Boolean(nodeLoc && nodeLoc.file === loc.file);
  };
  const findBeside = (node, prop, pred) => {
    for (let cur = node?.[prop], n = 0; cur && n < 200; cur = cur[prop], n++) {
      if (pred(cur)) return true;
    }
    return false;
  };
  const isSvelteKitScript = (node) => {
    if (String(node?.localName ?? "").toLowerCase() !== "script") return false;
    const text = String(node.text ?? node.textContent ?? "");
    return text.includes("__sveltekit");
  };
  const seenAnc = new WeakSet();
  for (let node = el, depth = 0; node && depth < 30 && hasSameFile(node); node = node.parentElement, depth++) {
    if (seenAnc.has(node)) break;
    seenAnc.add(node);
    const prevComment = findBeside(node, "previousSibling", (n) => n?.nodeType === 8);
    const nextUnannotated = findBeside(node, "nextElementSibling", (n) => !n?.__svelte_meta && !isSvelteKitScript(n));
    if (prevComment && nextUnannotated) {
      return fail("hydration-shift");
    }
  }

  return {
    at: `${loc.file}:${line}:${col}`,
    file: loc.file,
    line,
    col,
    version: isSvelte4 ? 4 : 5,
    files,
    mismatch: false,
    reason: "",
  };
}
