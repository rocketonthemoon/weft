import assert from "node:assert/strict";
import { test } from "node:test";
import vm from "node:vm";
import {
  isOwnSourceFile,
  observeAstroSources,
  readAstroHint,
  readPreactHint,
  readSvelteHint,
} from "../src/framework-hints.mjs";
import { trace } from "../src/pick.mjs";

function makeElement(localName, attrs = {}, extras = {}) {
  const attrMap = new Map(Object.entries(attrs));
  return {
    nodeType: 1,
    localName,
    tagName: localName.toUpperCase(),
    parentElement: null,
    previousSibling: null,
    nextElementSibling: null,
    childNodes: [],
    children: [],
    classList: [],
    attributes: [...attrMap.entries()].map(([name, value]) => ({ name, value })),
    getAttribute(name) {
      return attrMap.has(name) ? attrMap.get(name) : null;
    },
    removeAttribute(name) {
      attrMap.delete(name);
    },
    contains(target) {
      if (target === this) return true;
      for (let cur = target?.parentElement; cur; cur = cur.parentElement) {
        if (cur === this) return true;
      }
      return false;
    },
    ...extras,
  };
}

class FakeMutationObserver {
  constructor(cb) {
    this.cb = cb;
    this.observed = null;
    this.disconnected = false;
  }
  observe(target, options) {
    this.observed = { target, options };
  }
  emit(records) {
    if (!this.disconnected) this.cb(records);
  }
  disconnect() {
    this.disconnected = true;
  }
}

test("Astro 5 MutationObserver captures stripped attributes into WeakMap without clobbering", () => {
  const doc = {};
  const { notes, observer, disconnect } = observeAstroSources(doc, new WeakMap(), FakeMutationObserver);
  assert.deepEqual(observer.observed.options.attributeFilter, ["data-astro-source-file", "data-astro-source-loc"]);
  assert.equal(observer.observed.options.attributeOldValue, true);

  const el = makeElement("button", {
    "data-astro-source-file": "/app/src/components/Hero.astro",
    "data-astro-source-loc": "14:4",
  });

  // Live attributes take precedence before Astro strips them.
  const live = readAstroHint(el, notes);
  assert.equal(live.file, "/app/src/components/Hero.astro");
  assert.equal(live.line, 14);
  assert.equal(live.col, 4);
  assert.equal(live.at, "/app/src/components/Hero.astro:14:4");
  assert.equal(live.taken, false);

  // Astro removes the attributes; observer records oldValue.
  el.removeAttribute("data-astro-source-file");
  el.removeAttribute("data-astro-source-loc");
  observer.emit([
    { target: el, attributeName: "data-astro-source-file", oldValue: "/app/src/components/Hero.astro" },
    { target: el, attributeName: "data-astro-source-loc", oldValue: "14:4" },
  ]);

  // A subsequent mutation with null/empty oldValue must not overwrite the captured hint.
  observer.emit([
    { target: el, attributeName: "data-astro-source-file", oldValue: null },
    { target: el, attributeName: "data-astro-source-loc", oldValue: "" },
  ]);

  const stripped = readAstroHint(el, notes);
  assert.equal(stripped.file, "/app/src/components/Hero.astro");
  assert.equal(stripped.at, "/app/src/components/Hero.astro:14:4");
  assert.equal(stripped.taken, true);

  disconnect();
  assert.equal(observer.disconnected, true);
});

test("Astro 5 reads astro-island component-url and respects astro-slot boundary", () => {
  const island = makeElement("astro-island", { "component-url": "/@fs/app/src/Card.tsx" });
  const inside = makeElement("div");
  inside.parentElement = island;
  const fromIsland = readAstroHint(inside);
  assert.equal(fromIsland.file, "/app/src/Card.tsx");
  assert.equal(fromIsland.island, true);
  assert.equal(fromIsland.at, "");
  assert.deepEqual(fromIsland.files, ["/app/src/Card.tsx"]);

  const slot = makeElement("astro-slot");
  slot.parentElement = island;
  const slottedChild = makeElement("p");
  slottedChild.parentElement = slot;
  assert.equal(readAstroHint(slottedChild), null);
});

test("Preact __k tree walk recovers component __source metadata and guards cycles", () => {
  const container = makeElement("div");
  const section = makeElement("section");
  const button = makeElement("button");
  section.parentElement = container;
  button.parentElement = section;

  function Card() {}
  Card.displayName = "Card";

  const buttonVnode = {
    type: "button",
    __e: button,
    __k: [],
    __source: { fileName: "/app/src/Card.jsx", lineNumber: 12, columnNumber: 6 },
  };
  const cardVnode = {
    type: Card,
    __k: [buttonVnode],
    __source: { fileName: "/app/src/Page.jsx", lineNumber: 5, columnNumber: 2 },
  };
  const sectionVnode = {
    type: "section",
    __e: section,
    __k: [cardVnode],
  };
  container.__k = sectionVnode;

  const hint = readPreactHint(button);
  assert.ok(hint);
  assert.equal(hint.near, false);
  assert.equal(hint.cycleDetected, false);
  assert.deepEqual(hint.owners, ["Card"]);
  assert.deepEqual(hint.made, [
    { file: "/app/src/Card.jsx", line: 12, col: 6, sure: true, code: -1 },
    { file: "/app/src/Page.jsx", line: 5, col: 2, sure: false, code: -1 },
  ]);

  // Introduce a cycle in `__k` and verify traversal terminates safely.
  const target = makeElement("span");
  target.parentElement = container;
  const loopA = { type: "div", __e: null, __k: [] };
  const loopB = { type: "div", __e: null, __k: [loopA] };
  loopA.__k.push(loopB);
  container.__k = loopA;

  const cyclic = readPreactHint(target, { maxNodes: 50, maxDepth: 20 });
  assert.equal(cyclic.cycleDetected, true);
  assert.deepEqual(cyclic.made, []);
});

test("Preact __v direct vnode pointer walks __ parent links and guards cycles", () => {
  function Hero() {}
  const rootVnode = {
    type: Hero,
    __: null,
    __source: { fileName: "/app/src/Hero.tsx", lineNumber: 3, columnNumber: 1 },
  };
  const h1Vnode = {
    type: "h1",
    __: rootVnode,
    __source: { fileName: "/app/src/Hero.tsx", lineNumber: 8, columnNumber: 4 },
  };
  const h1 = makeElement("h1", {}, { __v: h1Vnode });
  const hint = readPreactHint(h1);
  assert.equal(hint.near, false);
  assert.deepEqual(hint.owners, ["Hero"]);
  assert.equal(hint.made.length, 2);

  // Circular `__` parent chain terminates cleanly.
  rootVnode.__ = h1Vnode;
  const cyclic = readPreactHint(h1);
  assert.equal(cyclic.cycleDetected, true);
  assert.equal(cyclic.made[0].file, "/app/src/Hero.tsx");
});

test("Svelte 5 detects hydration shifts, tag mismatches, and invalid lines", () => {
  // Valid Svelte 5 metadata (1-based line, 0-based col -> +1).
  const ok = makeElement("h1", {}, {
    __svelte_meta: { loc: { file: "/app/src/App.svelte", line: 7, column: 2 } },
  });
  const okHint = readSvelteHint(ok);
  assert.equal(okHint.mismatch, false);
  assert.equal(okHint.version, 5);
  assert.equal(okHint.at, "/app/src/App.svelte:7:3");

  // Valid Svelte 4 metadata (`char` present -> 0-based line -> +1).
  const s4 = makeElement("p", {}, {
    __svelte_meta: { loc: { file: "/app/src/Old.svelte", line: 4, column: 1, char: 40 } },
  });
  const s4Hint = readSvelteHint(s4);
  assert.equal(s4Hint.mismatch, false);
  assert.equal(s4Hint.version, 4);
  assert.equal(s4Hint.at, "/app/src/Old.svelte:5:2");

  // Svelte 5 hydration shift: comment node before + unannotated non-sveltekit element after.
  const shifted = makeElement("p", {}, {
    __svelte_meta: { loc: { file: "/app/src/Post.svelte", line: 12, column: 0 } },
    previousSibling: { nodeType: 8 },
    nextElementSibling: makeElement("div"),
  });
  const shiftedHint = readSvelteHint(shifted);
  assert.equal(shiftedHint.mismatch, true);
  assert.equal(shiftedHint.reason, "hydration-shift");
  assert.equal(shiftedHint.at, "");

  // SvelteKit's inline script does NOT trigger a false hydration shift.
  const withKitScript = makeElement("p", {}, {
    __svelte_meta: { loc: { file: "/app/src/Post.svelte", line: 12, column: 0 } },
    previousSibling: { nodeType: 8 },
    nextElementSibling: makeElement("script", {}, { text: "window.__sveltekit = {}" }),
  });
  assert.equal(readSvelteHint(withKitScript).mismatch, false);

  // Tag mismatch between metadata and actual DOM element.
  const wrongTag = makeElement("button", {}, {
    __svelte_meta: { tag: "a", loc: { file: "/app/src/Nav.svelte", line: 9, column: 0 } },
  });
  const wrongTagHint = readSvelteHint(wrongTag);
  assert.equal(wrongTagHint.mismatch, true);
  assert.equal(wrongTagHint.reason, "tag-mismatch");
  assert.equal(wrongTagHint.at, "");

  // Implausible line number.
  const badLine = makeElement("div", {}, {
    __svelte_meta: { loc: { file: "/app/src/Bad.svelte", line: 0, column: 0 } },
  });
  const badLineHint = readSvelteHint(badLine);
  assert.equal(badLineHint.mismatch, true);
  assert.equal(badLineHint.reason, "invalid-line");
  assert.equal(badLineHint.at, "");

  // Internal framework paths are ignored.
  assert.equal(isOwnSourceFile("/app/node_modules/pkg/Comp.svelte"), false);
  assert.equal(isOwnSourceFile("/app/.svelte-kit/generated/root.svelte"), false);
  assert.equal(isOwnSourceFile("/app/src/Comp.svelte"), true);
});

test("serialized helpers and trace() run standalone in an isolated VM context", () => {
  const el = makeElement("p", {}, {
    __svelte_meta: { loc: { file: "/app/src/Post.svelte", line: 12, column: 0 } },
    previousSibling: { nodeType: 8 },
    nextElementSibling: makeElement("div"),
  });
  const body = makeElement("body", {}, { children: [el] });
  const html = makeElement("html", {}, { children: [body] });
  el.parentElement = body;
  body.parentElement = html;

  const sandbox = {
    document: { documentElement: html },
    performance: { getEntriesByName: () => [] },
  };
  const script = `(${trace})([[0, 0]], [], [{ file: "/app/src/Post.astro", loc: "20:2", tag: "p", taken: true }], { readAstroHint: ${readAstroHint}, readPreactHint: ${readPreactHint}, readSvelteHint: ${readSvelteHint} })`;
  const result = vm.runInNewContext(script, sandbox);
  const picked = result.nodes[result.ask[0]];
  assert.equal(picked.svelteMismatch, "hydration-shift");
  // Falls back to captured Astro source instead of the shifted Svelte 5 pointer.
  assert.equal(picked.at, "/app/src/Post.astro:20:2");
  assert.deepEqual([...picked.files], ["/app/src/Post.svelte", "/app/src/Post.astro"]);
});
