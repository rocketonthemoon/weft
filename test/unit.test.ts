import test from "node:test";
import assert from "node:assert/strict";

test("ui root-css: parse, serialize, definedClasses, and baseStyles round-trip", async () => {
  const { WeftRootCss } = await import("../ui/src/lib/root-css.ts");
  const css = `
    :root { --brand: #0000ff; --pad: 16px; }
    .card {
      padding: var(--pad);
      &:hover { box-shadow: 0 1px 2px #000; }
      @media (max-width: 640px) { padding: 8px; }
    }
  `;
  const parsed = WeftRootCss.parse(css);
  assert.deepEqual(parsed.vars, { "--brand": "#0000ff", "--pad": "16px" });
  assert.deepEqual(parsed.rules.map((r) => [r.selector, r.media || ""]), [
    [".card", ""],
    [".card:hover", ""],
    [".card", "(max-width: 640px)"],
  ]);
  const text = WeftRootCss.toText(parsed);
  assert.deepEqual(WeftRootCss.parse(text), parsed);
  assert.deepEqual(WeftRootCss.definedClasses(parsed), ["card"]);
  const parts = WeftRootCss.canvasCssParts(parsed, "#world");
  assert.match(parts.head, /--brand: #0000ff/);
  assert.match(parts.head, /\[data-node-id\]:not\(\[data-intrinsic-width\]\)/);
  assert.match(parts.tail, /@container weft-artboard \(max-width: 640px\)/);

  const edgeCss = WeftRootCss.parse(`
    @media (max-width: 640px) { :root { --brand: #111111; } }
    .btn, .cta { background-image: url("data:image/svg+xml;utf8,<svg/>"); color: white; }
  `);
  assert.equal(edgeCss.rules.length, 2);
  assert.equal(WeftRootCss.isBase(edgeCss.rules[1]), true, "comma-grouped classes are base rules");
  assert.match(edgeCss.rules[1].styles.backgroundImage, /svg\+xml;utf8/);
  const edgeParts = WeftRootCss.canvasCssParts(edgeCss, "#world");
  assert.match(edgeParts.tail, /@media \(max-width: 640px\)\s*\{\s*#world\s*\{/);
  assert.doesNotMatch(edgeParts.tail, /@container weft-artboard \(max-width: 640px\)\s*\{\s*#world/);

  const animCss = WeftRootCss.parse(`
    @property --angle { syntax: "<angle>"; inherits: false; initial-value: 0deg; }
    @keyframes fadeUp { from { opacity: 0; } to { opacity: 1; } }
    .hero { animation: fadeUp 300ms ease both; @starting-style { opacity: 0; } }
  `);
  assert.equal(animCss.keyframes?.length, 1);
  assert.equal(animCss.properties?.length, 1);
  assert.deepEqual(WeftRootCss.definedKeyframes(animCss), ["fadeUp"]);
  assert.deepEqual(WeftRootCss.parse(WeftRootCss.toText(animCss)), animCss);
  const animParts = WeftRootCss.canvasCssParts(animCss, "#world");
  assert.match(animParts.head, /@property --angle/);
  assert.match(animParts.head, /@keyframes wk-fadeUp/);
  assert.match(animParts.head, /animation: wk-fadeUp 300ms ease both;/);
  assert.match(animParts.tail, /@starting-style/);
  const animLayer = WeftRootCss.layerCss([["n1", { animationName: "fadeUp" }]], "#world", undefined, ["fadeUp"]);
  assert.match(animLayer, /animation-name: wk-fadeUp;/);
});

test("ui time: stamp shows the date for steps that aren't from today", async () => {
  const { clock, stamp, fullStamp } = await import("../ui/src/editor/time.ts");
  const now = new Date(2026, 10, 28, 12, 0, 0);
  const today = new Date(2026, 10, 28, 9, 5, 0).toISOString();
  const yesterday = new Date(2026, 10, 27, 9, 5, 0).toISOString();
  const lastYear = new Date(2025, 2, 1, 9, 5, 0).toISOString();
  assert.equal(stamp(today, now), clock(today), "today: time only");
  assert.notEqual(stamp(yesterday, now), clock(yesterday));
  assert.ok(stamp(yesterday, now).endsWith(clock(yesterday)), "other days: date then time");
  assert.match(stamp(lastYear, now), /2025/, "another year shows the year");
  assert.doesNotMatch(stamp(yesterday, now), /2026/, "this year's dates omit the year");
  assert.match(fullStamp(yesterday), /2026/);
  assert.equal(stamp("not a date", now), "");
  // @ts-expect-error: checks a missing value at runtime
  assert.equal(fullStamp(undefined), "");
});

test("ui time: the shared formatters print exactly what toLocale*String does", async () => {
  const { clock, stamp, fullStamp } = await import("../ui/src/editor/time.ts");
  const now = new Date(2026, 10, 28, 12, 0, 0);
  for (const d of [new Date(2026, 10, 28, 0, 5, 9), new Date(2026, 10, 28, 23, 59, 59), new Date(2026, 0, 2, 13, 7), new Date(2019, 6, 4, 8, 30)]) {
    const t = d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false });
    assert.equal(clock(d), t);
    assert.equal(fullStamp(d), d.toLocaleString([], { dateStyle: "medium", timeStyle: "medium", hour12: false }));
    const sameDay = d.toDateString() === now.toDateString();
    const day = d.toLocaleDateString([], { month: "short", day: "numeric", ...(d.getFullYear() !== now.getFullYear() ? { year: "numeric" } : {}) });
    assert.equal(stamp(d, now), sameDay ? t : `${day} ${t}`);
  }
});

test("auto-alignment math: page-center priority, sibling edges, equal gaps, hysteresis, bypass, resize & align/distribute", async () => {
  const { computeSnapGuides, computeDistanceGuides, computeAlignUpdates } = await import("../ui/src/editor/align.ts");
  const parentRect = { x: 0, y: 0, w: 400, h: 600 };

  // 1. Page center priority over nearby sibling edge
  const centerRes = computeSnapGuides(
    { x: 152, y: 80, w: 100, h: 40 }, // centerX = 202 (2px from parent center 200)
    {
      parentRect,
      siblings: [{ id: "s1", rect: { x: 148, y: 200, w: 80, h: 40 } }], // left = 148 (4px from 152)
    },
    { zoom: 1 },
  );
  assert.equal(centerRes.rect.x, 150, "page-center wins over slightly further/lower-priority sibling edge");
  assert.equal(centerRes.centeredX, true);
  assert.ok(centerRes.lines.some((l) => l.axis === "x" && l.kind === "page-center" && l.coord === 200));

  // 2. Sibling edge alignment + ticks
  const edgeRes = computeSnapGuides(
    { x: 43, y: 120, w: 80, h: 40 },
    { parentRect, siblings: [{ id: "s1", rect: { x: 40, y: 20, w: 100, h: 40 } }] },
    { zoom: 1 },
  );
  assert.equal(edgeRes.rect.x, 40);
  const edgeLine = edgeRes.lines.find((l) => l.axis === "x" && l.coord === 40);
  assert.ok(edgeLine && edgeLine.ticks && edgeLine.ticks.length >= 2);

  // 3. Equal-gap insertion between two siblings
  const gapRes = computeSnapGuides(
    { x: 123, y: 60, w: 60, h: 40 },
    {
      parentRect: null,
      siblings: [
        { id: "a", rect: { x: 0, y: 60, w: 100, h: 40 } },
        { id: "b", rect: { x: 200, y: 60, w: 100, h: 40 } },
      ],
    },
    { zoom: 1 },
  );
  assert.equal(gapRes.rect.x, 120, "snaps cleanly to 20px gap on both left and right");
  assert.equal(gapRes.gaps.length, 2);
  assert.deepEqual(gapRes.gaps.map((g) => g.size), [20, 20]);

  // 4. Parent padding snapping
  const padRes = computeSnapGuides(
    { x: 27, y: 100, w: 80, h: 40 },
    { parentRect, parentPadding: { top: 24, right: 24, bottom: 24, left: 24 }, siblings: [] },
    { zoom: 1 },
  );
  assert.equal(padRes.rect.x, 24);
  assert.ok(padRes.lines.some((l) => l.kind === "padding" && l.coord === 24));

  // 5. Zoom-normalized threshold & sticky hysteresis exit
  const zoomLocked = computeSnapGuides(
    { x: 158, y: 50, w: 100, h: 40 }, // 8px from 150 -> snapped at 50% zoom (threshold = 12px)
    { parentRect, siblings: [] },
    { zoom: 0.5 },
  );
  assert.equal(zoomLocked.rect.x, 150);
  const stayLocked = computeSnapGuides(
    { x: 157, y: 50, w: 100, h: 40 }, // 7px from lock (> 6px enter threshold, <= 8.1px exitThreshold at 100% zoom)
    { parentRect, siblings: [] },
    { zoom: 1, prevLock: { x: { snapped: 150, kind: "page-center" } } },
  );
  assert.equal(stayLocked.rect.x, 150, "hysteresis holds snap within exit threshold");
  const released = computeSnapGuides(
    { x: 162, y: 50, w: 100, h: 40 }, // 12px away > exitThreshold (8.1px)
    { parentRect, siblings: [] },
    { zoom: 1, prevLock: { x: { snapped: 150, kind: "page-center" } } },
  );
  assert.equal(released.rect.x, 162);

  // 6. Ctrl bypass & grid fallback
  const bypassed = computeSnapGuides({ x: 152, y: 83, w: 100, h: 40 }, { parentRect, siblings: [] }, { bypass: true, snapGrid: true, gridSize: 8 });
  assert.deepEqual(bypassed.rect, { x: 152, y: 83, w: 100, h: 40 });
  assert.equal(bypassed.lines.length, 0);

  const gridOnly = computeSnapGuides({ x: 152, y: 83, w: 100, h: 40 }, { parentRect, siblings: [] }, { smartGuides: false, snapGrid: true, gridSize: 8 });
  assert.deepEqual(gridOnly.rect, { x: 152, y: 80, w: 100, h: 40 });
  assert.equal(gridOnly.lines.length, 0);

  // 7. Resize right-edge snapping to sibling edge
  const resizeRes = computeSnapGuides(
    { x: 40, y: 40, w: 98, h: 40 }, // right = 138, 2px from sibling right 140
    { parentRect, siblings: [{ id: "s1", rect: { x: 40, y: 120, w: 100, h: 40 } }] },
    { edges: { right: true }, zoom: 1 },
  );
  assert.equal(resizeRes.rect.w, 100);

  // 8. Alt distance guides
  const dists = computeDistanceGuides(
    { x: 140, y: 100, w: 60, h: 40 },
    { parentRect, siblings: [{ id: "left", rect: { x: 20, y: 100, w: 80, h: 40 } }] },
  );
  assert.equal(dists.find((d) => d.axis === "x" && d.target === "sibling")?.size, 40);
  assert.equal(dists.find((d) => d.axis === "x" && d.target === "parent")?.size, 200);
  assert.equal(dists.find((d) => d.axis === "y" && d.from === 0)?.size, 100);

  // 9. Align / Distribute / Tidy helpers
  const items = [
    { id: "a", rect: { x: 10, y: 20, w: 50, h: 30 }, movable: true },
    { id: "b", rect: { x: 100, y: 28, w: 60, h: 40 }, movable: true },
    { id: "c", rect: { x: 260, y: 14, w: 40, h: 30 }, movable: true },
    { id: "d", rect: { x: 500, y: 500, w: 40, h: 40 }, movable: false },
  ];
  assert.deepEqual(computeAlignUpdates(items, "top", { x: 0, y: 0, w: 400, h: 300 }), [
    { id: "a", top: 0 },
    { id: "b", top: 0 },
    { id: "c", top: 0 },
  ]);
  assert.deepEqual(computeAlignUpdates(items, "distribute-h"), [
    { id: "b", left: 130 },
  ]);
  assert.deepEqual(computeAlignUpdates(items, "tidy"), [
    { id: "a", top: 14 },
    { id: "b", left: 132, top: 14 },
    { id: "c", left: 264 },
  ]);
});

test("ui css-cache: caches rootParts and untouched artboards across subtree edits, reorders, and prunes", async () => {
  const { createCanvasCssCache } = await import("../ui/src/editor/css-cache.ts");
  const { WeftRootCss } = await import("../ui/src/lib/root-css.ts");

  let rootCalls = 0;
  const layerCalls: string[] = [];
  const cache = createCanvasCssCache({
    canvasCssParts(root, scope) {
      rootCalls += 1;
      return WeftRootCss.canvasCssParts(root, scope);
    },
    layerCss(layers, scope, selectorOf) {
      if (layers[0]) layerCalls.push(layers[0][0]);
      return WeftRootCss.layerCss(layers, scope, selectorOf);
    },
  });

  const root = { vars: { "--bg": "#ffffff" }, rules: [] };
  const ab1 = { id: "ab1", name: "A", tag: "div", parentId: "p1", children: ["c1"], styles: { width: "400px" }, attrs: {}, text: "" };
  const c1 = { id: "c1", name: "C1", tag: "p", parentId: "ab1", children: [], styles: { color: "red" }, attrs: {}, text: "hi" };
  const ab2 = { id: "ab2", name: "B", tag: "div", parentId: "p1", children: ["c2"], styles: { width: "400px" }, attrs: {}, text: "" };
  const c2 = { id: "c2", name: "C2", tag: "p", parentId: "ab2", children: [], styles: { color: "blue" }, attrs: {}, text: "yo" };
  const nodes: Record<string, any> = { ab1, c1, ab2, c2 };
  const sel = (id: string) => `.wn-${id}`;

  // Initial pass computes root and both artboards once.
  assert.equal(cache.rootParts(root, "#world").changed, true);
  assert.equal(cache.artboardCss(nodes, "ab1", "#world", sel).changed, true);
  assert.equal(cache.artboardCss(nodes, "ab2", "#world", sel).changed, true);
  assert.equal(rootCalls, 1);
  assert.deepEqual(layerCalls, ["ab1", "ab2"]);

  // Unchanged render hits cache for root and all artboards.
  assert.equal(cache.rootParts(root, "#world").changed, false);
  assert.equal(cache.artboardCss(nodes, "ab1", "#world", sel).changed, false);
  assert.equal(cache.artboardCss(nodes, "ab2", "#world", sel).changed, false);
  assert.equal(rootCalls, 1);
  assert.deepEqual(layerCalls, ["ab1", "ab2"]);

  // Replacing child c1 in ab1 invalidates only ab1, leaving ab2 cached.
  nodes.c1 = { ...c1, styles: { color: "green" } };
  const r1 = cache.artboardCss(nodes, "ab1", "#world", sel);
  const r2 = cache.artboardCss(nodes, "ab2", "#world", sel);
  assert.equal(r1.changed, true);
  assert.match(r1.css, /color: green/);
  assert.equal(r2.changed, false);
  assert.deepEqual(layerCalls, ["ab1", "ab2", "ab1"]);

  // Adding/reordering children under ab1 invalidates ab1 even when ab1.styles is unchanged.
  const c3 = { id: "c3", name: "C3", tag: "span", parentId: "ab1", children: [], styles: { fontSize: "12px" }, attrs: {}, text: "!" };
  nodes.c3 = c3;
  nodes.ab1 = { ...ab1, children: ["c1", "c3"] };
  const r1b = cache.artboardCss(nodes, "ab1", "#world", sel);
  assert.equal(r1b.changed, true);
  assert.match(r1b.css, /font-size: 12px/);
  assert.equal(cache.artboardCss(nodes, "ab2", "#world", sel).changed, false);
  assert.deepEqual(layerCalls, ["ab1", "ab2", "ab1", "ab1"]);

  // Root CSS replacement invalidates rootParts.
  const root2 = { vars: { "--bg": "#000000" }, rules: [] };
  const rp2 = cache.rootParts(root2, "#world");
  assert.equal(rp2.changed, true);
  assert.match(rp2.head, /--bg: #000000/);
  assert.equal(rootCalls, 2);

  // Prune drops inactive artboards so switching back rebuilds cleanly.
  cache.prune(new Set(["ab1"]));
  assert.equal(cache.artboardCss(nodes, "ab2", "#world", sel).changed, true);
  assert.deepEqual(layerCalls, ["ab1", "ab2", "ab1", "ab1", "ab2"]);
});

test("ui indexes: memoizes root CSS lookups, class usage counts, and open comment badges", async () => {
  const { createRootCssIndex, createClassUsageIndex, indexOpenComments } = await import("../ui/src/editor/indexes.ts");

  const rulesRaw: any[] = [
    { selector: ".card", styles: { display: "flex", padding: "12px" } },
    { selector: ".card", styles: { padding: "16px", gap: "8px" } },
    { selector: ".card:hover", styles: { backgroundColor: "#eeeeee" } },
    { selector: ".card", media: "(max-width: 640px)", styles: { flexDirection: "column" } },
    { selector: ".btn.primary", styles: { color: "#ffffff" } },
  ];
  let ruleReads = 0;
  const rulesProxy = new Proxy(rulesRaw, {
    get(target, prop, receiver) {
      if (typeof prop === "string" && /^\d+$/.test(prop)) ruleReads += 1;
      return Reflect.get(target, prop, receiver);
    },
  });
  const root1 = { vars: {}, rules: rulesProxy } as any;
  const rootCssIdx = createRootCssIndex();

  assert.deepEqual(rootCssIdx.baseStylesOf(root1, "card"), { display: "flex", padding: "16px", gap: "8px" });
  const initialReads = ruleReads;
  assert.ok(initialReads > 0);

  // Subsequent queries against same rootCss ref do not rescan root.rules
  assert.deepEqual(rootCssIdx.definedClasses(root1).sort(), ["btn", "card", "primary"]);
  assert.equal(rootCssIdx.rulesUsing(root1, "card").length, 2);
  assert.equal(rootCssIdx.rulesUsing(root1, "btn").length, 1);
  assert.deepEqual(rootCssIdx.effectiveClassStyles(root1, { id: "n1", name: "N", tag: "div", parentId: "ab", children: [], text: "", styles: {}, attrs: {}, classes: ["card", "missing"] }), { display: "flex", padding: "16px", gap: "8px" });
  assert.deepEqual(rootCssIdx.effectiveClassStyles(root1, { id: "n2", name: "N2", tag: "div", parentId: "ab", children: [], text: "", styles: {}, attrs: {} }), {});
  assert.equal(ruleReads, initialReads, "same rootCss reference reuses indexed maps");

  // New rootCss reference invalidates
  const root2 = { vars: {}, rules: [{ selector: ".card", styles: { display: "block" } }] } as any;
  assert.deepEqual(rootCssIdx.baseStylesOf(root2, "card"), { display: "block" });

  // Class usage index scans nodes once per (id, version, nodes)
  let ownKeyCalls = 0;
  const rawNodes = {
    a: { id: "a", name: "A", tag: "div", parentId: "p", children: [], text: "", styles: {}, attrs: {}, classes: ["card", "card"] },
    b: { id: "b", name: "B", tag: "div", parentId: "p", children: [], text: "", styles: {}, attrs: {}, classes: ["card", "btn"] },
  };
  const nodesProxy = new Proxy(rawNodes, {
    ownKeys(target) { ownKeyCalls += 1; return Reflect.ownKeys(target); },
  });
  const doc1 = { id: "proj1", version: 5, nodes: nodesProxy } as any;
  const usageIdx = createClassUsageIndex();
  assert.equal(usageIdx.count(doc1, "card"), 2);
  assert.equal(usageIdx.count(doc1, "btn"), 1);
  assert.equal(usageIdx.count(doc1, "unused"), 0);
  assert.equal(ownKeyCalls, 1, "nodes scanned once across multiple classUsage queries");

  // Version change invalidates class usage cache
  const doc2 = { id: "proj1", version: 6, nodes: { a: rawNodes.a } } as any;
  assert.equal(usageIdx.count(doc2, "card"), 1);
  assert.equal(usageIdx.count(doc2, "btn"), 0);

  // Open comment badge indexing
  const badges = indexOpenComments([
    { id: "c1", nodeId: "n1", status: "open" },
    { id: "c2", nodeId: "n1", status: "replied" },
    { id: "c3", nodeId: "n1", status: "resolved" },
    { id: "c4", nodeId: "n2", status: "resolved" },
    { id: "c5", nodeId: "n3", status: "open" },
  ] as any[]);
  assert.deepEqual(badges.get("n1"), { count: 2, replied: true });
  assert.equal(badges.get("n2"), undefined);
  assert.deepEqual(badges.get("n3"), { count: 1, replied: false });
});

test("ui desktop bridge: detects Wails environment and resolves public origin cleanly", async () => {
  const { isDesktop, publicOrigin, initRuntime, setRuntimePublicUrl } = await import("../ui/src/lib/desktop.ts");

  const webWin = { location: { hostname: "127.0.0.1", origin: "http://127.0.0.1:41234" } };
  const wailsMacHostWin = { location: { hostname: "wails", origin: "wails://wails" } };
  const wailsHostWin = { location: { hostname: "wails.localhost", origin: "wails://wails.localhost" } };
  const wailsRuntimeWin = { runtime: { BrowserOpenURL: () => {} }, location: { hostname: "localhost", origin: "wails://wails.localhost" } };

  assert.equal(isDesktop(undefined), false);
  assert.equal(isDesktop(webWin), false);
  assert.equal(isDesktop(wailsMacHostWin), true);
  assert.equal(isDesktop(wailsHostWin), true);
  assert.equal(isDesktop(wailsRuntimeWin), true);

  assert.equal(publicOrigin(webWin), "http://127.0.0.1:41234");
  assert.equal(publicOrigin(wailsHostWin), "http://127.0.0.1:3000");

  const info = await initRuntime((async () => ({
    ok: true,
    json: async () => ({ publicUrl: "http://127.0.0.1:3456/", mcpUrl: "http://127.0.0.1:3456/mcp", version: "0.3.0" }),
  })) as unknown as typeof fetch, wailsHostWin);
  assert.deepEqual(info, { publicUrl: "http://127.0.0.1:3456", mcpUrl: "http://127.0.0.1:3456/mcp", version: "0.3.0" });
  assert.equal(publicOrigin(wailsHostWin), "http://127.0.0.1:3456");
  // Browser mode still uses its real location.origin rather than overwriting with runtime publicUrl.
  assert.equal(publicOrigin(webWin), "http://127.0.0.1:41234");

  // Reset and verify Wails Go binding fallback if /api/runtime fails.
  setRuntimePublicUrl("");
  const infoFallback = await initRuntime((async () => { throw new Error("offline"); }) as unknown as typeof fetch, {
    location: { hostname: "wails.localhost", origin: "wails://wails.localhost" },
    go: { main: { DesktopApp: { GetServerInfo: async () => ({ publicUrl: "http://127.0.0.1:4001/" }) } } },
  });
  assert.deepEqual(infoFallback, { publicUrl: "http://127.0.0.1:4001", mcpUrl: "http://127.0.0.1:4001/mcp" });
  assert.equal(publicOrigin(wailsHostWin), "http://127.0.0.1:4001");
  setRuntimePublicUrl("");
});

test("ui desktop helpers: parses workspace names, normalizes settings, and handles needsWorkspace runtime", async () => {
  const { folderDisplayName, normalizeDesktopSettings, desktopAppBindings, initRuntime, setRuntimePublicUrl } = await import("../ui/src/lib/desktop.ts");

  assert.equal(folderDisplayName("/Users/alex/Documents/Weft"), "Weft");
  assert.equal(folderDisplayName("C:\\Users\\alex\\DesignWork\\"), "DesignWork");
  assert.equal(folderDisplayName(""), "");

  assert.deepEqual(normalizeDesktopSettings({
    defaultWorkspaceDir: "/tmp/ws",
    recentWorkspaces: ["/tmp/a", "", "/tmp/b"],
    autoOpenDefault: true,
  }), {
    defaultWorkspaceDir: "/tmp/ws",
    recentWorkspaces: ["/tmp/a", "/tmp/b"],
    autoOpenDefault: true,
  });

  const fakeWin = {
    location: { hostname: "wails.localhost", origin: "wails://wails.localhost" },
    go: {
      main: {
        DesktopApp: {
          SelectWorkspace: async () => ({ publicUrl: "http://127.0.0.1:4100", mcpUrl: "http://127.0.0.1:4100/mcp", dataDir: "/tmp/ws", needsWorkspace: false }),
          GetSyncSnapshot: async () => ({ state: { source: "init", state: null }, projects: { projects: [] } }),
        },
      },
    },
  };
  assert.ok(desktopAppBindings(fakeWin)?.SelectWorkspace);
  assert.ok(desktopAppBindings(fakeWin)?.GetSyncSnapshot);

  setRuntimePublicUrl("");
  const info = await initRuntime((async () => ({
    ok: true,
    json: async () => ({
      publicUrl: "http://127.0.0.1:4100",
      mcpUrl: "http://127.0.0.1:4100/mcp",
      version: "0.3.0",
      desktop: true,
      needsWorkspace: true,
      dataDir: "",
      settings: { defaultWorkspaceDir: "/Users/alex/Documents/Weft", recentWorkspaces: ["/Users/alex/Work"], autoOpenDefault: false },
    }),
  })) as unknown as typeof fetch, fakeWin);

  assert.deepEqual(info, {
    publicUrl: "http://127.0.0.1:4100",
    mcpUrl: "http://127.0.0.1:4100/mcp",
    version: "0.3.0",
    desktop: true,
    needsWorkspace: true,
    dataDir: "",
    settings: {
      defaultWorkspaceDir: "/Users/alex/Documents/Weft",
      recentWorkspaces: ["/Users/alex/Work"],
      autoOpenDefault: false,
    },
  });
  setRuntimePublicUrl("");
});

test("ui cssfx: box-shadow and border read as fields and written back as CSS", async () => {
  const fx = await import("../ui/src/lib/cssfx.ts");
  // Several shadows, inner ones, colours with commas inside, and default blur / spread.
  const list = fx.parseShadows("0 4px 12px rgba(15, 23, 42, 0.16), inset 0 1px 0 #fff, 2px 2px var(--shadow, rgba(0,0,0,.2))");
  assert.deepEqual(list, [
    { inset: false, x: "0", y: "4px", blur: "12px", spread: "0", color: "rgba(15, 23, 42, 0.16)" },
    { inset: true, x: "0", y: "1px", blur: "0", spread: "0", color: "#fff" },
    { inset: false, x: "2px", y: "2px", blur: "0", spread: "0", color: "var(--shadow, rgba(0,0,0,.2))" },
  ]);
  assert.equal(fx.formatShadows(list!), "0 4px 12px 0 rgba(15, 23, 42, 0.16), inset 0 1px 0 0 #fff, 2px 2px 0 0 var(--shadow, rgba(0,0,0,.2))");
  assert.deepEqual(fx.parseShadows("none"), []);
  assert.deepEqual(fx.parseShadows(""), []);
  assert.equal(fx.parseShadows("#000 0 2px 4px")?.[0].color, "#000", "colour first is fine");
  assert.equal(fx.parseShadows("0 var(--y) 4px #000"), null, "a var() length is left to the raw field");
  assert.equal(fx.parseShadows("0 2px calc(1px + 2px) #000"), null);
  assert.equal(fx.formatShadows([]), "");
  // Bare numbers typed into the fields mean px.
  assert.equal(fx.formatShadows([{ inset: false, x: "1", y: "-2", blur: "8", spread: "0", color: "" }]), "1px -2px 8px 0 currentcolor");

  assert.deepEqual(fx.parseBorder("1px solid #e5e7eb"), { width: "1px", style: "solid", color: "#e5e7eb" });
  assert.deepEqual(fx.parseBorder("dashed 2px rgba(0, 0, 0, 0.5)"), { width: "2px", style: "dashed", color: "rgba(0, 0, 0, 0.5)" });
  assert.deepEqual(fx.parseBorder("thin solid"), { width: "thin", style: "solid", color: "currentcolor" });
  assert.equal(fx.parseBorder("none"), "none");
  assert.equal(fx.parseBorder("1px none red"), "none");
  assert.equal(fx.parseBorder(""), "none");
  assert.equal(fx.parseBorder("1px solid red blue"), null);
  assert.equal(fx.formatBorder({ width: "2", style: "dotted", color: "var(--line)" }), "2px dotted var(--line)");

  assert.deepEqual(fx.colorParts("#11223380"), { hex: "#112233", alpha: 0.5 });
  assert.deepEqual(fx.colorParts("#abc"), { hex: "#aabbcc", alpha: 1 });
  assert.deepEqual(fx.colorParts("rgba(15, 23, 42, 0.16)"), { hex: "#0f172a", alpha: 0.16 });
  assert.deepEqual(fx.colorParts("rgb(255 0 0 / 50%)"), { hex: "#ff0000", alpha: 0.5 });
  assert.equal(fx.colorParts("var(--x)"), null);
  assert.equal(fx.withAlpha("#0f172a", 0.16), "rgba(15, 23, 42, 0.16)");
  assert.equal(fx.withAlpha("#0F172A", 1), "#0f172a");
  assert.equal(fx.lengthField("4px"), "4");
  assert.equal(fx.lengthCss("0"), "0");
  assert.equal(fx.lengthCss("1.5rem"), "1.5rem");
  assert.equal(fx.lengthCss("big"), null);
});

test("ui selcolors: colours found across layers, grouped, and replaced in place", async () => {
  const sc = await import("../ui/src/lib/selcolors.ts");
  const layers = [
    { id: "a", styles: { backgroundColor: "#FFF", color: "#0000ff", padding: "8px" } },
    { id: "b", styles: { boxShadow: "0 1px 2px rgba(255, 255, 255, 1), inset 0 0 0 1px #00f", border: "1px solid black", backgroundImage: "url(white.png)" } },
    { id: "c", styles: { backgroundImage: "linear-gradient(90deg, #ffffff 0%, rgba(0, 0, 255, 0.5) 100%)", color: "var(--ink)" }, attrs: { fill: "black", d: "M0 0" } },
  ];
  const colors = sc.collectColors(layers);
  assert.deepEqual(colors.map((c) => [c.key, c.count]), [["#ffffff", 3], ["#0000ff", 2], ["black", 2], ["#0000ff/0.5", 1]], "without a browser, names group by name");
  assert.deepEqual(colors[0].uses, [{ id: "a", where: "styles", key: "backgroundColor" }, { id: "b", where: "styles", key: "boxShadow" }, { id: "c", where: "styles", key: "backgroundImage" }]);
  assert.deepEqual(colors[2].uses.map((u) => u.where), ["styles", "attrs"], "SVG fill counts; url() and var() without a resolver don't");
  // Replacing keeps the rest of the value as written.
  assert.equal(sc.replaceColor("0 1px 2px #00f, inset 0 0 0 1px blue", "#0000ff", "#e11d48"), "0 1px 2px #e11d48, inset 0 0 0 1px blue", "\"blue\" isn't a known name without a browser");
  const ops = sc.recolorOps(colors[0], "#111827", new Map(layers.map((l) => [l.id, l])));
  assert.deepEqual(ops, [
    { op: "update", id: "a", patch: { styles: { backgroundColor: "#111827" } } },
    { op: "update", id: "b", patch: { styles: { boxShadow: "0 1px 2px #111827, inset 0 0 0 1px #00f" } } },
    { op: "update", id: "c", patch: { styles: { backgroundImage: "linear-gradient(90deg, #111827 0%, rgba(0, 0, 255, 0.5) 100%)" } } },
  ]);
  // A browser's resolver can count variables that are colours.
  const withVars = sc.collectColors([layers[2]], (t) => t.startsWith("var(") || sc.looksLikeColor(t));
  assert.ok(withVars.some((c) => c.token === "var(--ink)"));
});

test("ui layoutfx: sizing modes, padding sides, rotation and flips", async () => {
  const lx = await import("../ui/src/lib/layoutfx.ts");
  // Sizing reads what the CSS does: lengths are Fixed, fit-content is Hug, 100% / flex-grow / stretch are Fill.
  assert.equal(lx.sizeMode("width", { width: "120px" }, "other"), "fixed");
  assert.equal(lx.sizeMode("width", { width: 120 }, "other"), "fixed");
  assert.equal(lx.sizeMode("width", {}, "other"), "auto");
  assert.equal(lx.sizeMode("height", { height: "fit-content" }, "other"), "hug");
  assert.equal(lx.sizeMode("width", { width: "100%" }, "other"), "fill");
  assert.equal(lx.sizeMode("width", { width: "120px", flex: "1 1 0px" }, "flex-row"), "fill", "growing along a row fills its width");
  assert.equal(lx.sizeMode("height", { height: "120px", flex: "1" }, "flex-row"), "fixed", "but not its height");
  assert.equal(lx.sizeMode("width", { alignSelf: "stretch" }, "flex-column"), "fill", "stretched across a column");
  assert.equal(lx.sizeMode("width", { width: "calc(100% - 8px)" }, "other"), "custom");
  // Writing a mode: Fill depends on the parent; leaving Fill takes off only what Fill set.
  assert.deepEqual(lx.sizeStyles("width", "fill", {}, "other", 80), { width: "100%" });
  assert.deepEqual(lx.sizeStyles("width", "fill", { width: "80px" }, "flex-row", 80), { width: null, flex: "1 1 0px" });
  assert.deepEqual(lx.sizeStyles("width", "fill", {}, "flex-column", 80), { width: null, alignSelf: "stretch" });
  assert.deepEqual(lx.sizeStyles("width", "fixed", { flex: "1 1 0px" }, "flex-row", 212.4), { width: "212px", flex: null, flexGrow: null, flexBasis: null });
  assert.deepEqual(lx.sizeStyles("height", "hug", { height: "40px", flexShrink: 0 }, "flex-row", 40), { height: "fit-content" }, "flex settings Fill didn't set stay");
  assert.deepEqual(lx.sizeStyles("width", "auto", { alignSelf: "stretch" }, "flex-column", 80), { width: null, alignSelf: null });
  assert.deepEqual(lx.sizeStyles("width", "auto", {}, "flex-row", 80, { flex: "1 1 0px" }), { width: null, flex: "0 1 auto", flexGrow: null, flexBasis: null });
  assert.deepEqual(lx.sizeStyles("width", "hug", {}, "flex-column", 80, { alignSelf: "stretch", width: "120px" }), { width: "fit-content", alignSelf: "auto" });
  // Padding: 1–4 lengths to four sides and back to the shortest shorthand; var() and calc() stay raw.
  assert.deepEqual(lx.parsePadding("8px 16px"), { top: "8px", right: "16px", bottom: "8px", left: "16px" });
  assert.deepEqual(lx.parsePadding(12), { top: "12px", right: "12px", bottom: "12px", left: "12px" });
  assert.deepEqual(lx.parsePadding("1px 2px 3px"), { top: "1px", right: "2px", bottom: "3px", left: "2px" });
  assert.equal(lx.parsePadding("var(--pad)"), null);
  assert.equal(lx.parsePadding("1px 2px 3px 4px 5px"), null);
  assert.equal(lx.formatPadding({ top: "8px", right: "16", bottom: "8px", left: "16px" }), "8px 16px");
  assert.equal(lx.formatPadding({ top: "4px", right: "4px", bottom: "4px", left: "4px" }), "4px");
  assert.equal(lx.formatPadding({ top: "1px", right: "2px", bottom: "3px", left: "2px" }), "1px 2px 3px");
  assert.equal(lx.formatPadding({ top: "1px", right: "2px", bottom: "3px", left: "4px" }), "1px 2px 3px 4px");
  assert.equal(lx.formatPadding({ top: "0", right: "0px", bottom: "0", left: "0" }), "");
  // Rotation: deg, turn and rad read as degrees; whole turns fold into -180…180 and 0 removes it.
  assert.equal(lx.parseRotate("45deg"), 45);
  assert.equal(lx.parseRotate("0.25turn"), 90);
  assert.equal(lx.parseRotate(""), 0);
  assert.equal(lx.parseRotate("x 45deg"), null);
  assert.equal(lx.rotateCss(30), "30deg");
  assert.equal(lx.rotateCss(270), "-90deg");
  assert.equal(lx.rotateCss(360), null);
  // Flips mirror one axis of `scale`, keeping any scaling.
  assert.deepEqual(lx.parseScale(""), { x: 1, y: 1 });
  assert.deepEqual(lx.parseScale("-1 1"), { x: -1, y: 1 });
  assert.deepEqual(lx.parseScale("150%"), { x: 1.5, y: 1.5 });
  assert.equal(lx.parseScale("var(--s)"), null);
  assert.equal(lx.flipScale({ x: 1, y: 1 }, "x"), "-1 1");
  assert.equal(lx.flipScale({ x: -1, y: 1 }, "x"), null);
  assert.equal(lx.flipScale({ x: -1, y: 1 }, "y"), "-1");
  assert.equal(lx.flipScale({ x: 2, y: 2 }, "y"), "2 -2");
  // Blur: the blur() in a filter list, the other functions kept as written.
  assert.deepEqual(lx.parseBlur(""), { blur: "", rest: [] });
  assert.deepEqual(lx.parseBlur("blur(8px)"), { blur: "8px", rest: [] });
  assert.deepEqual(lx.parseBlur("brightness(1.2) blur(4px) drop-shadow(0 1px 2px rgba(0, 0, 0, 0.2))"), { blur: "4px", rest: ["brightness(1.2)", "drop-shadow(0 1px 2px rgba(0, 0, 0, 0.2))"] });
  assert.equal(lx.parseBlur("url(#f)"), null);
  assert.equal(lx.parseBlur("blur(var(--b))"), null);
  assert.equal(lx.blurCss({ blur: "", rest: [] }, "12"), "blur(12px)");
  assert.equal(lx.blurCss({ blur: "4px", rest: ["saturate(2)"] }, "0"), "saturate(2)");
  assert.equal(lx.blurCss({ blur: "4px", rest: [] }, ""), null);
});

test("ui cssfx: fills read from background layers and written back", async () => {
  const fx = await import("../ui/src/lib/cssfx.ts");
  // A single solid fill is background-color, as it always was.
  assert.deepEqual(fx.parseFills({ backgroundColor: "#fff" }), [{ kind: "solid", color: "#fff" }]);
  assert.deepEqual(fx.fillStyles([{ kind: "solid", color: "#fff" }]), { background: null, backgroundImage: null, backgroundColor: "#fff" });
  // The `background` shorthand an agent writes counts too.
  assert.deepEqual(fx.parseFills({ background: "#fff" }), [{ kind: "solid", color: "#fff" }]);
  assert.deepEqual(fx.parseFills({ background: "linear-gradient(to right, #f00, rgba(0, 0, 255, 0.5) 80%), #eee" }), [
    { kind: "linear", angle: 90, stops: [{ color: "#f00", pos: 0 }, { color: "rgba(0, 0, 255, 0.5)", pos: 80 }] },
    { kind: "solid", color: "#eee" },
  ]);
  // Missing stop positions spread evenly; a one-colour gradient is a solid fill above another.
  assert.deepEqual(fx.parseFills({ backgroundImage: "linear-gradient(#a00, #0a0, #00a), linear-gradient(#123, #123)" }), [
    { kind: "linear", angle: 180, stops: [{ color: "#a00", pos: 0 }, { color: "#0a0", pos: 50 }, { color: "#00a", pos: 100 }] },
    { kind: "solid", color: "#123" },
  ]);
  assert.deepEqual(fx.parseFills({ backgroundImage: "radial-gradient(circle, #fff 10%, #000 90%)" }), [
    { kind: "radial", shape: "circle", stops: [{ color: "#fff", pos: 10 }, { color: "#000", pos: 90 }] },
  ]);
  assert.deepEqual(fx.parseFills({ backgroundImage: "url(/assets/a.png)", backgroundColor: "#fff" }), [{ kind: "image", css: "url(/assets/a.png)" }, { kind: "solid", color: "#fff" }]);
  assert.deepEqual(fx.parseFills({}), []);
  assert.deepEqual(fx.parseFills({ backgroundColor: "transparent" }), []);
  // What the fields can't show is left to the raw CSS field.
  assert.equal(fx.parseFills({ background: "url(a.png) center / cover no-repeat" }), null);
  assert.equal(fx.parseFills({ backgroundImage: "linear-gradient(to top right, #000, #fff)" }), null);
  assert.equal(fx.parseFills({ backgroundImage: "linear-gradient(#000 10px, #fff)" }), null);
  assert.equal(fx.parseFills({ backgroundImage: "radial-gradient(circle at top, #000, #fff)" }), null);
  assert.equal(fx.parseFills({ backgroundImage: "conic-gradient(#000, #fff)" }), null);

  // Writing: the bottom solid stays background-color, the rest are background-image layers, the shorthand is cleared.
  const fills = [
    { kind: "linear" as const, angle: 45, stops: [{ color: "#f00", pos: 0 }, { color: "#00f", pos: 100 }] },
    { kind: "solid" as const, color: "rgba(0, 0, 0, 0.5)" },
    { kind: "solid" as const, color: "#fff" },
  ];
  assert.deepEqual(fx.fillStyles(fills), {
    background: null,
    backgroundImage: "linear-gradient(45deg, #f00 0%, #00f 100%), linear-gradient(rgba(0, 0, 0, 0.5), rgba(0, 0, 0, 0.5))",
    backgroundColor: "#fff",
  });
  assert.deepEqual(fx.parseFills(fx.fillStyles(fills) as never), fills, "round trip");
  // No fills on a layer whose class has some: hide them explicitly.
  assert.deepEqual(fx.fillStyles([], true), { background: null, backgroundImage: "none", backgroundColor: "transparent" });
  assert.deepEqual(fx.fillStyles([]), { background: null, backgroundImage: null, backgroundColor: null });

  // Changing a fill's type keeps its colours.
  assert.deepEqual(fx.convertFill({ kind: "solid", color: "#336699" }, "linear"), { kind: "linear", angle: 180, stops: [{ color: "#336699", pos: 0 }, { color: "rgba(51, 102, 153, 0)", pos: 100 }] });
  assert.deepEqual(fx.convertFill({ kind: "linear", angle: 30, stops: [{ color: "#111", pos: 0 }, { color: "#eee", pos: 100 }] }, "radial"), { kind: "radial", shape: "ellipse", stops: [{ color: "#111", pos: 0 }, { color: "#eee", pos: 100 }] });
  assert.deepEqual(fx.convertFill({ kind: "radial", shape: "circle", stops: [{ color: "#111", pos: 0 }, { color: "#eee", pos: 100 }] }, "solid"), { kind: "solid", color: "#111" });

  // Paper-style fill helpers: reverse, distribute, var refs, interpolation, image URL formatting, color detection.
  assert.deepEqual(fx.reverseStops([{ color: "#000", pos: 0 }, { color: "#444", pos: 30 }, { color: "#fff", pos: 100 }]), [
    { color: "#fff", pos: 0 },
    { color: "#444", pos: 70 },
    { color: "#000", pos: 100 },
  ]);
  assert.deepEqual(fx.distributeStops([{ color: "#a", pos: 90 }, { color: "#b", pos: 10 }, { color: "#c", pos: 25 }]), [
    { color: "#b", pos: 0 },
    { color: "#c", pos: 50 },
    { color: "#a", pos: 100 },
  ]);
  assert.deepEqual(fx.cssVarRef("var(--void)"), { name: "--void", fallback: "" });
  assert.deepEqual(fx.cssVarRef("var(--brand, #2f5fe0)"), { name: "--brand", fallback: "#2f5fe0" });
  assert.equal(fx.cssVarRef("#111111"), null);
  assert.equal(fx.interpolateStopColor([{ color: "#000000", pos: 0 }, { color: "#ffffff", pos: 100 }], 50, (v) => v), "#808080");
  assert.equal(fx.extractImageUrl('url("/assets/pic.png")'), "/assets/pic.png");
  assert.equal(fx.formatImageCss("/assets/pic.png"), 'url("/assets/pic.png")');
  assert.equal(fx.formatImageCss("url(/x.png)"), "url(/x.png)");
  assert.equal(fx.isColorValue("#ff0000", (v) => v), true);
  assert.equal(fx.isColorValue("16px", (v) => v), false);
});


test("ui desktop: detects Wails desktop, macOS, and Windows unified-titlebar modes", async () => {
  const { isDesktop, isMacDesktop, isWindowsDesktop } = await import("../ui/src/lib/desktop.ts");
  assert.equal(isDesktop({ location: { hostname: "localhost" } }), false);
  assert.equal(isDesktop({ location: { hostname: "wails" } }), true);
  assert.equal(isDesktop({ runtime: {} }), true);
  assert.equal(
    isMacDesktop({ location: { hostname: "localhost" } }, { platform: "MacIntel", userAgent: "Mozilla/5.0 (Macintosh)" }),
    false,
    "standard macOS browsers should not reserve desktop traffic-light inset",
  );
  assert.equal(
    isMacDesktop({ location: { hostname: "wails" } }, { platform: "MacIntel", userAgent: "Mozilla/5.0 (Macintosh)" }),
    true,
  );
  assert.equal(
    isMacDesktop({ location: { hostname: "wails.localhost" } }, { platform: "Win32", userAgent: "Mozilla/5.0 (Windows NT 10.0)" }),
    false,
  );
  assert.equal(
    isWindowsDesktop({ location: { hostname: "localhost" } }, { platform: "Win32", userAgent: "Mozilla/5.0 (Windows NT 10.0)" }),
    false,
    "standard Windows browsers should not render desktop window controls",
  );
  assert.equal(
    isWindowsDesktop({ location: { hostname: "wails.localhost" } }, { platform: "Win32", userAgent: "Mozilla/5.0 (Windows NT 10.0)" }),
    true,
  );
  assert.equal(
    isWindowsDesktop({ location: { hostname: "wails" } }, { platform: "MacIntel", userAgent: "Mozilla/5.0 (Macintosh)" }),
    false,
  );
});

test("ui selnav: LCA deep-selection navigation & flow drag drop calculation", async () => {
  const sn = await import("../ui/src/lib/selnav.ts");
  // Tree: root -> ab -> grid -> [row1 -> [card1 -> title1, card2 -> title2], row2 -> [card3 -> title3]]
  const nodes = {
    root: { id: "root", parentId: null },
    ab: { id: "ab", parentId: "root" },
    grid: { id: "grid", parentId: "ab" },
    row1: { id: "row1", parentId: "grid" },
    card1: { id: "card1", parentId: "row1" },
    title1: { id: "title1", parentId: "card1" },
    card2: { id: "card2", parentId: "row1" },
    title2: { id: "title2", parentId: "card2" },
    row2: { id: "row2", parentId: "grid" },
    card3: { id: "card3", parentId: "row2" },
    title3: { id: "title3", parentId: "card3" },
  };
  assert.equal(sn.pickTargetNode("title1", null, nodes, "root"), "grid", "no selection picks artboard direct child");
  assert.equal(sn.pickTargetNode("title1", "ab", nodes, "root"), "grid", "clicking inside selected artboard enters top child");
  assert.equal(sn.pickTargetNode("title1", "card1", nodes, "root"), "card1", "clicking inside selected layer keeps selection");
  assert.equal(sn.pickTargetNode("title2", "card1", nodes, "root"), "card2", "cousin click in same row selects sibling card directly");
  assert.equal(sn.pickTargetNode("title2", "title1", nodes, "root"), "card2", "deep leaf in card1 clicking card2 selects card2 (LCA=row1)");
  assert.equal(sn.pickTargetNode("title3", "title1", nodes, "root"), "row2", "clicking row2 while in row1 stays at row depth (LCA=grid)");
  assert.equal(sn.pickTargetNode("grid", "title1", nodes, "root"), "grid", "clicking exposed padding of ancestor selects that ancestor");

  // Flow drop calculation in horizontal row with an absolute badge among children
  const rowDrop = sn.computeFlowDropTarget({
    dragId: "c2",
    parentChildren: ["abs1", "c1", "c2", "c3"],
    flowSiblings: [
      { id: "c1", rect: { x: 10, y: 10, w: 80, h: 40 } },
      { id: "c3", rect: { x: 190, y: 10, w: 80, h: 40 } },
    ],
    pointer: { x: 20, y: 30 },
    direction: "row",
    parentRect: { x: 0, y: 0, w: 300, h: 60 },
  });
  assert.equal(rowDrop.index, 1, "inserting before c1 preserves preceding absolute child abs1");
  assert.ok(rowDrop.line.w === 3 && rowDrop.line.h >= 40, "row indicator is a vertical bar");

  // Wrapped 2x2 grid drop onto second band
  const wrapDrop = sn.computeFlowDropTarget({
    dragId: "c1",
    parentChildren: ["c1", "c2", "c3", "c4"],
    flowSiblings: [
      { id: "c2", rect: { x: 110, y: 10, w: 80, h: 40 } },
      { id: "c3", rect: { x: 10, y: 60, w: 80, h: 40 } },
      { id: "c4", rect: { x: 110, y: 60, w: 80, h: 40 } },
    ],
    pointer: { x: 165, y: 80 },
    direction: "row",
    wrap: true,
    parentRect: { x: 0, y: 0, w: 220, h: 120 },
  });
  assert.equal(wrapDrop.index, 3, "drops after c4 on second visual row");
});

test("ui layoutfx: resizeFlexOverrides clears flex growth/shrink and class styles per axis", async () => {
  const lx = await import("../ui/src/lib/layoutfx.ts");
  assert.deepEqual(
    lx.resizeFlexOverrides("width", { flex: "1 1 0px" }, {}, "flex-row"),
    { flex: null, flexShrink: 0 },
    "main-axis resize clears own flex fill and prevents flex-shrink",
  );
  assert.deepEqual(
    lx.resizeFlexOverrides("width", {}, { flex: "1 1 0%" }, "flex-row"),
    { flex: "0 0 auto" },
    "main-axis resize overrides shared class flex fill",
  );
  assert.deepEqual(
    lx.resizeFlexOverrides("height", { flex: "1 1 0px", alignSelf: "stretch" }, {}, "flex-row"),
    { alignSelf: null },
    "cross-axis resize leaves main-axis flex untouched while clearing stretch",
  );
  assert.deepEqual(
    lx.resizeFlexOverrides("height", {}, { alignSelf: "stretch" }, "flex-row"),
    { alignSelf: "flex-start" },
    "cross-axis resize overrides inherited class stretch",
  );
  assert.deepEqual(
    lx.resizeFlexOverrides("width", { width: "100px" }, {}, "other"),
    {},
    "non-flex parent needs no flex overrides",
  );
});

test("ui typography: classifies font-family and font-weight CSS tokens cleanly", async () => {
  const ty = await import("../ui/src/lib/typography.ts");
  const id = (v: string) => v;
  assert.equal(ty.isFontFamilyToken("--font-display", "'Fraunces', serif", id), true);
  assert.equal(ty.isFontFamilyToken("--heading", "'Inter', system-ui, sans-serif", id), true);
  assert.equal(ty.isFontFamilyToken("--void", "#090a0f", id), false);
  assert.equal(ty.isFontFamilyToken("--space-4", "16px", id), false);
  assert.equal(ty.isFontFamilyToken("--weight-bold", "700", id), false);
  assert.equal(ty.isFontFamilyToken("--border-style", "solid", id), false);

  assert.equal(ty.isFontWeightToken("--weight-bold", "700", id), true);
  assert.equal(ty.isFontWeightToken("--font-weight-medium", "500", id), true);
  assert.equal(ty.isFontWeightToken("--heavy", "800", id), true);
  assert.equal(ty.isFontWeightToken("--space-200", "200", id), false);
  assert.equal(ty.isFontWeightToken("--font-display", "'Fraunces', serif", id), false);
  assert.equal(ty.isFontWeightToken("--void", "#090a0f", id), false);

  assert.equal(ty.parseWeightNumber("600"), 600);
  assert.equal(ty.parseWeightNumber("bold"), 700);
  assert.equal(ty.parseWeightNumber("normal"), 400);
});

test("ui cssfx: hidden layer merge/split, filters, text shadows, and text fills", async () => {
  const fx = await import("../ui/src/lib/cssfx.ts");
  const merged = fx.mergeVisibleAndHidden(["a", "c"], [{ index: 1, item: "b" }]);
  assert.deepEqual(merged.map((m) => [m.item, m.hidden]), [["a", false], ["b", true], ["c", false]]);
  const split = fx.splitVisibleAndHidden(merged);
  assert.deepEqual(split.visible, ["a", "c"]);
  assert.deepEqual(split.hidden, [{ index: 1, item: "b" }]);

  const pf = fx.parseFilterProp("blur(6px) saturate(2) sepia(50%) drop-shadow(0 2px 4px #000)", "filter");
  assert.deepEqual(pf, { entries: [{ kind: "blur", value: 6 }, { kind: "saturate", value: 200 }, { kind: "sepia", value: 50 }], extras: ["drop-shadow(0 2px 4px #000)"] });
  assert.equal(fx.formatFilterProp(pf!.entries, pf!.extras, "filter"), "blur(6px) saturate(200%) sepia(50%) drop-shadow(0 2px 4px #000)");
  const pfRem = fx.parseFilterProp("blur(0.5rem)", "filter");
  assert.deepEqual(pfRem, { entries: [{ kind: "blur", value: 0.5, unit: "rem" }], extras: [] });
  assert.equal(fx.formatFilterProp(pfRem!.entries, pfRem!.extras, "filter"), "blur(0.5rem)");
  assert.equal(fx.parseFilterProp("url(#x)", "filter"), null);

  const ts = fx.parseTextShadows("0 2px 4px rgba(0, 0, 0, 0.25)");
  assert.deepEqual(ts, [{ x: "0", y: "2px", blur: "4px", color: "rgba(0, 0, 0, 0.25)" }]);
  assert.equal(fx.formatTextShadows(ts!), "0 2px 4px rgba(0, 0, 0, 0.25)");

  assert.deepEqual(fx.parseTextFills({ color: "#111111" }), [{ kind: "solid", color: "#111111" }]);
  const grad: import("../ui/src/lib/cssfx.ts").Fill = {
    kind: "linear",
    angle: 90,
    stops: [{ color: "#ff0000", pos: 0 }, { color: "#0000ff", pos: 100 }],
  };
  assert.deepEqual(fx.textFillStyles([grad], {}), {
    backgroundImage: "linear-gradient(90deg, #ff0000 0%, #0000ff 100%)",
    backgroundClip: "text",
    WebkitBackgroundClip: "text",
    color: "transparent",
  });
  assert.deepEqual(fx.textFillStyles([{ kind: "solid", color: "#222222" }], {}, true), {
    color: "#222222",
    backgroundImage: null,
    backgroundClip: null,
    WebkitBackgroundClip: null,
  });
});

test("ui cssfx & shaders: HSV/HSL color math, page palette, and WebGL shader codec", async () => {
  const fx = await import("../ui/src/lib/cssfx.ts");
  const sh = await import("../ui/src/lib/shaders/presets.ts");

  assert.deepEqual(fx.parseColorRgba("#3b82f6"), { r: 59, g: 130, b: 246, a: 1 });
  assert.deepEqual(fx.parseColorRgba("hsla(217, 91%, 60%, 0.5)"), { r: 60, g: 131, b: 246, a: 0.5 });
  const hsv = fx.rgbToHsv(59, 130, 246);
  const backRgb = fx.hsvToRgb(hsv.h, hsv.s, hsv.v);
  assert.ok(Math.abs(backRgb.r - 59) <= 2 && Math.abs(backRgb.g - 130) <= 2 && Math.abs(backRgb.b - 246) <= 2);
  const hsl = fx.rgbToHsl(59, 130, 246);
  const hslBack = fx.hslToRgb(hsl.h, hsl.s, hsl.l);
  assert.ok(Math.abs(hslBack.r - 59) <= 3 && Math.abs(hslBack.g - 130) <= 3 && Math.abs(hslBack.b - 246) <= 3);
  assert.equal(fx.formatRgbCss(59, 130, 246, 0.5), "rgba(59, 130, 246, 0.5)");
  assert.equal(fx.formatHslCss(217, 91, 60, 1), "hsl(217, 91%, 60%)");

  const pal = fx.collectPageColors([
    { styles: { backgroundColor: "#112233" } },
    { styles: { color: "#112233", borderColor: "var(--accent)" } },
    { attrs: { fill: "#445566" } },
  ], (v) => (v === "var(--accent)" ? "#ff0055" : v));
  assert.deepEqual(pal, ["#112233", "#ff0055", "#445566"]);

  assert.equal(sh.SHADER_PRESETS.length, 10);
  const spec = sh.defaultShaderSpec("fluted-glass");
  spec.params.intensity = 90;
  const serialized = sh.formatShaderAttr(spec);
  assert.ok(serialized);
  assert.deepEqual(sh.parseShaderAttr(serialized), spec);
  assert.equal(sh.parseShaderAttr('{"preset":"unknown"}'), null);
});
