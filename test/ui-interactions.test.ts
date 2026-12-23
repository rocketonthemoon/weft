// Drives the canvas UI with real mouse and keyboard input (CDP Input events) and checks the server state after each action.
import test from "node:test";
import assert from "node:assert/strict";
import { spawn, execFileSync } from "node:child_process";
import { existsSync } from "node:fs";
import fs from "node:fs/promises";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { resolveServerBin } from "./helpers.ts";

const WEFT_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));

function findBrowser() {
  const env = process.env.CHROME_PATH;
  if (env && existsSync(env)) return env;
  const candidates = process.platform === "win32"
    ? [
        "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe",
        "C:\\Program Files (x86)\\Google\\Chrome\\Application\\chrome.exe",
        "C:\\Program Files (x86)\\Microsoft\\Edge\\Application\\msedge.exe",
        "C:\\Program Files\\Microsoft\\Edge\\Application\\msedge.exe",
      ]
    : [
        "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
        "/Applications/Chromium.app/Contents/MacOS/Chromium",
        "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
        "/usr/local/bin/chrome-headless-shell",
        "/usr/bin/google-chrome",
        "/usr/bin/chromium",
        "/usr/bin/chromium-browser",
      ];
  for (const c of candidates) if (existsSync(c)) return c;
  if (process.platform !== "win32") {
    for (const cmd of ["chrome-headless-shell", "google-chrome", "chromium"]) {
      try {
        const out = execFileSync("which", [cmd], { encoding: "utf8" }).trim();
        if (out) return out;
      } catch {}
    }
  }
  return null;
}

async function freePort() {
  return new Promise<number>((resolve, reject) => {
    const srv = net.createServer();
    srv.unref();
    srv.on("error", reject);
    srv.listen(0, "127.0.0.1", () => {
      const { port } = srv.address() as import("node:net").AddressInfo;
      srv.close(() => resolve(port));
    });
  });
}

async function startServer() {
  const dataDir = await fs.mkdtemp(path.join(os.tmpdir(), "pl-ui-int-"));
  const port = await freePort();
  const baseUrl = `http://127.0.0.1:${port}`;
  const child = spawn(resolveServerBin(), [], {
    cwd: WEFT_ROOT,
    env: { ...process.env, HOST: "127.0.0.1", PORT: String(port), PUBLIC_URL: baseUrl, DATA_DIR: dataDir, CHROME_PATH: "" },
    stdio: ["ignore", "pipe", "pipe"],
  });
  let logs = "";
  child.stdout.on("data", (d) => { logs += d; });
  child.stderr.on("data", (d) => { logs += d; });
  for (let i = 0; i < 200; i++) {
    if (child.exitCode !== null) throw new Error(`Server exited early:\n${logs}`);
    try { if ((await fetch(`${baseUrl}/api/projects`)).ok) break; } catch {}
    await sleep(50);
  }
  return {
    baseUrl, dataDir, logs: () => logs,
    stop: async () => {
      if (child.exitCode === null) {
        child.kill("SIGTERM");
        await new Promise<void>((r) => { const t = setTimeout(r, 1500); child.once("exit", () => { clearTimeout(t); r(); }); });
      }
      for (let i = 0; i < 6; i++) {
        try { await fs.rm(dataDir, { recursive: true, force: true }); break; } catch { await sleep(150); }
      }
    },
  };
}

async function startBrowser(bin, url) {
  const profileDir = await fs.mkdtemp(path.join(os.tmpdir(), "pl-ui-int-prof-"));
  const cdpPort = await freePort();
  const proc = spawn(bin, [
    ...(path.basename(bin).includes("headless") ? [] : ["--headless=new"]),
    "--no-sandbox", "--no-first-run", "--no-default-browser-check", "--disable-gpu", "--disable-dev-shm-usage", "--force-device-scale-factor=1",
    `--remote-debugging-port=${cdpPort}`, `--user-data-dir=${profileDir}`, "--window-size=1440,900", "about:blank",
  ], { stdio: "ignore" });
  const kill = async () => {
    if (proc.exitCode === null && proc.signalCode === null) {
      proc.kill("SIGTERM");
      await new Promise<void>((r) => {
        const t = setTimeout(() => { try { proc.kill("SIGKILL"); } catch {} r(); }, 1500);
        proc.once("exit", () => { clearTimeout(t); r(); });
      });
    }
    for (let i = 0; i < 6; i++) {
      try { await fs.rm(profileDir, { recursive: true, force: true }); break; } catch { await sleep(200); }
    }
  };
  // A cold Chrome on a busy CI runner can take well over 15s to open its DevTools port. If it never does, kill it:
  // a leaked browser keeps this test file's process alive and the whole `node --test` run hangs until CI gives up.
  let ws;
  try {
    let wsUrl;
    const deadline = Date.now() + 45_000;
    while (!wsUrl && Date.now() < deadline) {
      if (proc.exitCode !== null) throw new Error(`Chrome exited (${proc.exitCode})`);
      try { wsUrl = (await (await fetch(`http://127.0.0.1:${cdpPort}/json/list`)).json()).find((p) => p.type === "page")?.webSocketDebuggerUrl; } catch {}
      if (!wsUrl) await sleep(80);
    }
    assert.ok(wsUrl, "Chrome DevTools target");
    ws = new WebSocket(wsUrl);
    await new Promise((r, j) => { ws.addEventListener("open", r, { once: true }); ws.addEventListener("error", j, { once: true }); });
  } catch (err) {
    try { ws?.close(); } catch {}
    await kill();
    throw err;
  }
  let seq = 0;
  const pending = new Map();
  const errors: string[] = [];
  const downloads: string[] = [];
  ws.addEventListener("message", (ev) => {
    const m = JSON.parse(ev.data);
    if (m.id && pending.has(m.id)) { pending.get(m.id)(m); pending.delete(m.id); return; }
    if (m.method === "Runtime.exceptionThrown") errors.push(m.params.exceptionDetails?.exception?.description || m.params.exceptionDetails?.text);
    if (m.method === "Runtime.consoleAPICalled" && m.params.type === "error") {
      const txt = (m.params.args || []).map((a) => a.value ?? a.description ?? "").join(" ");
      if (!/fonts\.(googleapis|gstatic)/.test(txt)) errors.push(txt);
    }
    if (m.method === "Browser.downloadWillBegin") downloads.push(m.params.suggestedFilename);
  });
  // A dead browser must fail the test, not hang it: reject in-flight calls when the socket closes or a call stalls.
  ws.addEventListener("close", () => { for (const fail of pending.values()) fail({ error: { message: "Chrome connection closed" } }); pending.clear(); });
  const send = (method: string, params: Record<string, unknown> = {}) => new Promise<any>((resolve, reject) => {
    if (ws.readyState !== WebSocket.OPEN) { reject(new Error(`${method}: Chrome connection closed`)); return; }
    const id = ++seq;
    const timer = setTimeout(() => { pending.delete(id); reject(new Error(`${method}: no answer from Chrome in 30s`)); }, 30_000);
    pending.set(id, (m) => { clearTimeout(timer); return m.error ? reject(new Error(`${method}: ${m.error.message}`)) : resolve(m.result); });
    ws.send(JSON.stringify({ id, method, params }));
  });
  await send("Runtime.enable");
  await send("Page.enable");
  await send("Emulation.setDeviceMetricsOverride", { width: 1440, height: 900, deviceScaleFactor: 1, mobile: false });
  // PL_UI_CPU_THROTTLE=4 slows the page down like a busy CI runner, to shake out timing assumptions locally.
  if (Number(process.env.PL_UI_CPU_THROTTLE) > 1) await send("Emulation.setCPUThrottlingRate", { rate: Number(process.env.PL_UI_CPU_THROTTLE) });
  // PL_UI_SSE_DELAY=300 holds every live update for that many ms, imitating a UI that lags behind the server.
  if (Number(process.env.PL_UI_SSE_DELAY) > 0) {
    await send("Page.addScriptToEvaluateOnNewDocument", { source: `(() => {
      const add = EventSource.prototype.addEventListener;
      EventSource.prototype.addEventListener = function (type, fn, opts) {
        return add.call(this, type, (ev) => setTimeout(() => fn(ev), ${Number(process.env.PL_UI_SSE_DELAY)}), opts);
      };
    })();` });
  }
  await send("Browser.setDownloadBehavior", { behavior: "allowAndName", downloadPath: profileDir, eventsEnabled: true }).catch(() => {});
  await send("Browser.grantPermissions", { permissions: ["clipboardReadWrite", "clipboardSanitizedWrite"], origin: new URL(url).origin }).catch(() => {});
  await send("Page.navigate", { url });

  const evalJs = async (expression) => {
    const r = await send("Runtime.evaluate", { expression, awaitPromise: true, returnByValue: true, userGesture: true });
    if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description || r.exceptionDetails.text);
    return r.result?.value;
  };
  const mouse = async (type, x, y, extra = {}) => send("Input.dispatchMouseEvent", { type, x, y, button: "left", buttons: type === "mouseReleased" ? 0 : 1, clickCount: 1, ...extra });
  const move = (x, y, buttons = 0) => send("Input.dispatchMouseEvent", { type: "mouseMoved", x, y, button: buttons ? "left" : "none", buttons });
  const click = async (x, y, clickCount = 1) => {
    await move(x, y);
    await mouse("mousePressed", x, y, { clickCount });
    await mouse("mouseReleased", x, y, { clickCount });
  };
  const drag = async (x0, y0, x1, y1, steps = 8) => {
    await move(x0, y0);
    await mouse("mousePressed", x0, y0);
    for (let i = 1; i <= steps; i++) {
      await move(x0 + ((x1 - x0) * i) / steps, y0 + ((y1 - y0) * i) / steps, 1);
      await sleep(16);
    }
    await mouse("mouseReleased", x1, y1);
  };
  const KEYS = {
    Enter: { code: "Enter", keyCode: 13, text: "\r" }, Escape: { code: "Escape", keyCode: 27 }, Delete: { code: "Delete", keyCode: 46 },
    Backspace: { code: "Backspace", keyCode: 8 }, Tab: { code: "Tab", keyCode: 9 }, ArrowLeft: { code: "ArrowLeft", keyCode: 37 }, ArrowUp: { code: "ArrowUp", keyCode: 38 },
    ArrowRight: { code: "ArrowRight", keyCode: 39 }, ArrowDown: { code: "ArrowDown", keyCode: 40 }, " ": { code: "Space", keyCode: 32 },
    "\\": { code: "Backslash", keyCode: 220 },
  };
  // modifiers: 1 Alt, 2 Ctrl, 4 Meta, 8 Shift
  const key = async (k, modifiers = 0) => {
    const info = KEYS[k] || { code: /^[0-9]$/.test(k) ? `Digit${k}` : `Key${k.toUpperCase()}`, keyCode: k.toUpperCase().charCodeAt(0) };
    const shifted = modifiers & 8;
    const keyValue = k.length === 1 && shifted ? ({ 1: "!", 2: "@", 0: ")" }[k] ?? k.toUpperCase()) : k;
    const text = modifiers & 6 ? undefined : info.text ?? (k.length === 1 ? keyValue : undefined);
    await send("Input.dispatchKeyEvent", { type: text ? "keyDown" : "rawKeyDown", key: keyValue, code: info.code, windowsVirtualKeyCode: info.keyCode, modifiers, text });
    await send("Input.dispatchKeyEvent", { type: "keyUp", key: keyValue, code: info.code, windowsVirtualKeyCode: info.keyCode, modifiers });
  };
  const type = async (text) => send("Input.insertText", { text });
  const close = async () => {
    // Chrome often drops the socket before answering Browser.close, so never wait on the reply for long.
    await Promise.race([send("Browser.close").catch(() => {}), sleep(2000)]);
    try { ws.close(); } catch {}
    await kill();
  };
  return { send, evalJs, mouse, move, click, drag, key, type, errors, downloads, close };
}

async function mcp(baseUrl, name, args = {}, headers = {}) {
  const res = await fetch(`${baseUrl}/mcp`, {
    method: "POST",
    headers: { "content-type": "application/json", accept: "application/json, text/event-stream", ...headers },
    body: JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/call", params: { name, arguments: args } }),
  });
  const raw = await res.text();
  const line = raw.split(/\r?\n/).find((l) => l.startsWith("data: "));
  const body = JSON.parse(line ? line.slice(6) : raw);
  const text = body.result?.content?.find((c) => c.type === "text")?.text;
  if (body.error || body.result?.isError) throw new Error(text || body.error.message);
  try { return JSON.parse(text); } catch { return text; }
}

test("UI interactions: drawing, editing, shortcuts, panels, projects and live sync", { skip: !findBrowser() && "no Chrome/Chromium available", timeout: 300_000 }, async (t) => {
  // Register each cleanup as soon as its resource exists, so a failed browser start still stops the server.
  const srv = await startServer();
  t.after(() => srv.stop());
  const B = srv.baseUrl;
  const ui = await startBrowser(findBrowser(), `${B}/`);
  t.after(() => ui.close());

  const state = async () => (await fetch(`${B}/api/state`)).json();
  const nodes = async () => Object.values<any>((await state()).nodes);
  const nodeBy = async (pred) => (await nodes()).find(pred);
  const rect = (selector) => ui.evalJs(`(() => { const el = document.querySelector(${JSON.stringify(selector)}); if (!el) return null; const r = el.getBoundingClientRect(); return { x: r.left, y: r.top, w: r.width, h: r.height, cx: r.left + r.width / 2, cy: r.top + r.height / 2 }; })()`);
  const nodeRect = (id) => rect(`#world [data-node-id="${id}"]`);
  const uiSel = () => ui.evalJs("sel");
  // The server applies a change before the browser hears about it over SSE. Keyboard shortcuts and panels act on the
  // UI's copy of the state, so after every wait we also let the UI catch up to the server's project + version.
  // (On a busy CI runner that gap is long enough for e.g. a second Shift+A to see stale styles.)
  const ms = Number(process.env.PL_UI_WAIT_MS) || 8000;
  const synced = async () => {
    const end = Date.now() + ms;
    let ui0, srv0;
    while (Date.now() < end) {
      srv0 = await state();
      ui0 = await ui.evalJs("S ? { id: S.id, version: S.version } : null");
      // Patches update S at once and paint on the next animation frame: let that frame run too.
      if (ui0 && ui0.id === srv0.id && ui0.version === srv0.version) return ui.evalJs("new Promise((r) => requestAnimationFrame(() => setTimeout(() => r(true))))");
      await sleep(40);
    }
    assert.fail(`UI never caught up with the server (ui ${JSON.stringify(ui0)} vs server ${JSON.stringify({ id: srv0?.id, version: srv0?.version })})`);
  };
  const waitFor = async (fn, label, timeout = ms) => {
    const end = Date.now() + timeout;
    let last;
    while (Date.now() < end) {
      last = await fn();
      if (last) { await synced(); return last; }
      await sleep(80);
    }
    const ctx = await ui.evalJs(`JSON.stringify({ busy, editingId, pendingRender, sel, tool, toast: document.getElementById("toast").textContent })`).catch(() => "?");
    assert.fail(`Timed out waiting for: ${label} (last: ${JSON.stringify(last)}; ui: ${ctx})`);
  };
  const settle = () => sleep(250);
  // Select from script, then wait for any in-flight UI requests so the selection sticks.
  const pick = async (id) => { await settle(); await ui.evalJs(`select(${JSON.stringify(id)})`); await waitFor(async () => (await uiSel()) === id, `select ${id}`); };

  await waitFor(() => ui.evalJs(`Boolean(document.getElementById("live-text")?.textContent.includes("Live"))`), "live sync");
  await waitFor(() => ui.evalJs("Boolean(window.interact)"), "editor started (interact.js set up)");

  // ---------------------------------------------------------------- drawing tools
  let board, rectId, textId;
  await t.test("a fresh install opens on the dashboard; Escape goes to the blank canvas", async () => {
    await waitFor(() => ui.evalJs(`!document.getElementById("dashboard").hidden && location.hash === "#dashboard"`), "dashboard on first run");
    await ui.key("Escape");
    await waitFor(() => ui.evalJs(`document.getElementById("dashboard").hidden`), "back on the canvas");
  });

  await t.test("F + drag on empty canvas draws an artboard", async () => {
    await ui.key("f");
    assert.equal(await ui.evalJs("tool"), "frame");
    await ui.drag(500, 200, 900, 560);
    const ab = await waitFor(() => nodeBy((n) => n.name.startsWith("Frame")), "artboard created");
    board = ab.id;
    assert.equal(ab.styles.width, "400px");
    assert.equal(ab.styles.height, "360px");
    assert.equal(ab.styles.position, "absolute");
    await waitFor(async () => (await ui.evalJs("tool")) === "select", "tool returns to Select");
    await waitFor(async () => (await uiSel()) === board, "new artboard is selected");
  });

  await t.test("R + drag inside an artboard draws a child rectangle", async () => {
    await ui.key("r");
    const b = await nodeRect(board);
    await ui.drag(b.x + 40, b.y + 40, b.x + 140, b.y + 120);
    const r = await waitFor(() => nodeBy((n) => n.name === "Rectangle"), "rectangle created");
    rectId = r.id;
    assert.equal(r.parentId, board);
    assert.equal(r.styles.left, "40px");
    assert.equal(r.styles.top, "40px");
    assert.equal(r.styles.width, "100px");
    assert.equal(r.styles.height, "80px");
  });

  await t.test("a live re-render mid-draw still places the layer where it was drawn", async () => {
    await ui.key("r");
    const b = await nodeRect(board);
    await ui.move(b.x + 200, b.y + 160);
    await ui.mouse("mousePressed", b.x + 200, b.y + 160);
    await ui.evalJs("render(), true"); // what an SSE update (e.g. an agent's edit) does between pointerdown and pointerup
    await ui.move(b.x + 260, b.y + 220, 1);
    await ui.mouse("mouseReleased", b.x + 260, b.y + 220);
    const r = await waitFor(() => nodeBy((n) => n.name === "Rectangle" && n.id !== rectId), "second rectangle created");
    assert.equal(r.parentId, board);
    assert.equal(r.styles.left, "200px", "measured against the artboard's live element, not a detached one");
    assert.equal(r.styles.top, "160px");
    await mcp(B, "manage_nodes", { action: "delete", nodeIds: [r.id] });
    await waitFor(async () => !(await nodeBy((n) => n.id === r.id)), "cleanup");
  });

  await t.test("a tool change mid-draw or a late server reply doesn't change what gets drawn", async () => {
    const b = await nodeRect(board);
    const at = (left, top) => nodeBy((n) => n.parentId === board && n.styles.left === left && n.styles.top === top);
    // The tool is fixed when the gesture starts.
    await ui.key("r");
    await ui.move(b.x + 200, b.y + 240);
    await ui.mouse("mousePressed", b.x + 200, b.y + 240);
    await ui.evalJs(`setTool("select"), true`);
    await ui.move(b.x + 240, b.y + 280, 1);
    await ui.mouse("mouseReleased", b.x + 240, b.y + 280);
    const first = await waitFor(() => at("200px", "240px"), "shape drawn");
    assert.equal(first.name, "Rectangle");
    assert.equal(first.styles.backgroundColor, "#dde3e9");

    // A slow create reply must not knock the user out of a tool they picked while it was in flight.
    await ui.evalJs(`(() => { const f = window.fetch; window.__restoreFetch = () => { window.fetch = f; };
      window.fetch = (u, o) => o?.method === "POST" && String(u).endsWith("/api/nodes") ? new Promise((r) => setTimeout(r, 700)).then(() => f(u, o)) : f(u, o);
      return true; })()`);
    try {
      await ui.key("r");
      await ui.drag(b.x + 296, b.y + 40, b.x + 336, b.y + 80);
      await ui.key("f"); // pick another tool before the reply lands
      const second = await waitFor(() => at("296px", "40px"), "slow shape created");
      await sleep(150);
      assert.equal(await ui.evalJs("tool"), "frame", "the late reply left the user's new tool alone");
      await ui.evalJs(`setTool("select"), true`);
      await mcp(B, "manage_nodes", { action: "delete", nodeIds: [first.id, second.id] });
    } finally {
      await ui.evalJs("window.__restoreFetch(), true");
    }
    // Without interference the tool still returns to Select after drawing.
    await ui.key("r");
    await ui.drag(b.x + 296, b.y + 120, b.x + 336, b.y + 160);
    const third = await waitFor(() => at("296px", "120px"), "normal shape created");
    await waitFor(async () => (await ui.evalJs("tool")) === "select", "tool returns to Select");
    await mcp(B, "manage_nodes", { action: "delete", nodeIds: [third.id] });
    await waitFor(async () => !(await nodeBy((n) => n.id === third.id)), "cleanup");
  });

  await t.test("T + click creates a text layer in edit mode; Enter commits typed text", async () => {
    await ui.key("t");
    const b = await nodeRect(board);
    await ui.click(b.x + 40, b.y + 220);
    textId = (await waitFor(() => nodeBy((n) => n.tag === "p" && n.parentId === board), "text created")).id;
    await waitFor(() => ui.evalJs("editingId"), "edit mode");
    await ui.type("Hello canvas");
    await ui.key("Enter");
    await waitFor(async () => (await nodeBy((n) => n.id === textId))?.text === "Hello canvas", "text saved");
    assert.equal(await ui.evalJs("editingId"), null);
  });

  await t.test("double-click a text layer edits it; Escape keeps the typing (as in Figma); Ctrl+Z undoes it", async () => {
    const r = await nodeRect(textId);
    await ui.click(r.cx, r.cy);
    await ui.click(r.cx, r.cy, 2);
    await waitFor(() => ui.evalJs("editingId"), "edit mode via dblclick");
    await ui.type("Kept on Escape");
    await ui.key("Escape");
    await waitFor(async () => (await nodeBy((n) => n.id === textId))?.text === "Kept on Escape", "Escape saves the text");
    assert.equal(await ui.evalJs("editingId"), null);
    await ui.key("z", 2);
    await waitFor(async () => (await nodeBy((n) => n.id === textId))?.text === "Hello canvas", "Ctrl+Z restores the old text");
  });

  // ---------------------------------------------------------------- select / move / resize
  await t.test("click selects; drag moves; corner drag resizes", async () => {
    let r = await nodeRect(rectId);
    await ui.click(r.cx, r.cy);
    await waitFor(async () => (await uiSel()) === rectId, "rectangle selected");
    await ui.drag(r.cx, r.cy, r.cx + 30, r.cy + 20);
    await waitFor(async () => (await nodeBy((n) => n.id === rectId)).styles.left === "70px", "moved");
    assert.equal((await nodeBy((n) => n.id === rectId)).styles.top, "60px");

    // Resizing from the bottom-right corner grows the box by the pointer movement.
    r = await nodeRect(rectId);
    await ui.drag(r.x + r.w - 2, r.y + r.h - 2, r.x + r.w + 48, r.y + r.h + 18);
    await waitFor(async () => (await nodeBy((n) => n.id === rectId)).styles.width === "150px", "resized width");
    assert.equal((await nodeBy((n) => n.id === rectId)).styles.height, "100px");
  });

  await t.test("the selection's corner handles resize, pressed outside the layer too", async () => {
    // The squares sit half outside the layer: pressing their outer half used to hit whatever was behind.
    let r = await nodeRect(rectId);
    const start = await nodeBy((n) => n.id === rectId);
    const w0 = parseFloat(start.styles.width), h0 = parseFloat(start.styles.height);
    await ui.drag(r.x + r.w + 4, r.y + r.h + 4, r.x + r.w + 24, r.y + r.h + 14);
    await waitFor(async () => (await nodeBy((n) => n.id === rectId)).styles.width === `${w0 + 20}px`, "bottom-right handle widened");
    assert.equal((await nodeBy((n) => n.id === rectId)).styles.height, `${h0 + 10}px`);
    // Top-left: the box grows up and left, so its position moves with it.
    r = await nodeRect(rectId);
    const before = await nodeBy((n) => n.id === rectId);
    await ui.drag(r.x - 4, r.y - 4, r.x - 14, r.y - 24);
    await waitFor(async () => (await nodeBy((n) => n.id === rectId)).styles.width === `${w0 + 30}px`, "top-left handle widened");
    const after = await nodeBy((n) => n.id === rectId);
    assert.equal(after.styles.height, `${h0 + 30}px`);
    assert.equal(after.styles.left, `${parseFloat(before.styles.left) - 10}px`);
    assert.equal(after.styles.top, `${parseFloat(before.styles.top) - 20}px`);
    assert.equal(await uiSel(), rectId, "still the same layer selected (the press didn't select what was behind)");
    // Put it back for the tests that follow.
    const { left, top, width, height } = start.styles;
    await fetch(`${B}/api/nodes/${rectId}`, { method: "PATCH", headers: { "content-type": "application/json" }, body: JSON.stringify({ styles: { left, top, width, height } }) });
    await waitFor(async () => (await nodeBy((n) => n.id === rectId)).styles.left === left, "restored");
  });

  await t.test("arrow keys nudge (Shift = 10px); snap rounds moves to 8px", async () => {
    await ui.key("ArrowRight");
    await waitFor(async () => (await nodeBy((n) => n.id === rectId)).styles.left === "71px", "nudge 1px");
    await ui.key("ArrowDown", 8);
    await waitFor(async () => (await nodeBy((n) => n.id === rectId)).styles.top === "70px", "nudge 10px");
    await ui.key("g", 8);
    assert.equal(await ui.evalJs(`document.getElementById("snap").checked`), true);
    // Snap shows the 8px grid on the canvas and inside each artboard, layered beneath the artboard's layers.
    assert.equal(await ui.evalJs(`getComputedStyle(document.getElementById("grid")).display`), "block");
    const abGrid = await ui.evalJs(`(() => { const el = document.querySelector('#world > [data-node-id="${board}"]'), b = getComputedStyle(el, "::before");
      return { content: b.content, zIndex: b.zIndex, isolation: getComputedStyle(el).isolation, image: b.backgroundImage.includes("data:image/svg+xml") }; })()`);
    assert.deepEqual(abGrid, { content: '""', zIndex: "-1", isolation: "isolate", image: true }, "artboard grid sits under the layers");
    const r = await nodeRect(rectId);
    await ui.drag(r.cx, r.cy, r.cx + 13, r.cy + 5);
    await waitFor(async () => { const s = (await nodeBy((n) => n.id === rectId)).styles; return parseFloat(s.left) % 8 === 0 && parseFloat(s.top) % 8 === 0 && s.left !== "71px"; }, "snapped to 8px");
    await ui.key("g", 8);
    assert.equal(await ui.evalJs(`document.getElementById("snap").checked`), false);
    assert.equal(await ui.evalJs(`getComputedStyle(document.getElementById("grid")).display`), "none", "grid hides with Snap off");
  });

  await t.test("Ctrl+D duplicates, Delete removes, Ctrl+Z / Ctrl+Shift+Z undo and redo", async () => {
    const count = async () => (await nodes()).length;
    const before = await count();
    await ui.key("d", 2);
    await waitFor(async () => (await count()) === before + 1, "duplicated");
    await waitFor(async () => (await uiSel()) !== rectId, "duplicate becomes the selection");
    await ui.key("Delete");
    await waitFor(async () => (await count()) === before, "deleted");
    await ui.key("z", 2);
    await waitFor(async () => (await count()) === before + 1, "undo restores");
    await ui.key("z", 10);
    await waitFor(async () => (await count()) === before, "redo deletes again");
  });

  await t.test("Escape selects the parent, Enter the first child, Shift+A toggles flex fully", async () => {
    await pick(rectId);
    await ui.key("Escape");
    assert.equal(await uiSel(), board);
    await ui.key("Enter");
    assert.equal(await uiSel(), (await nodeBy((n) => n.id === board)).children[0]);
    await ui.evalJs(`select(${JSON.stringify(rectId)})`);
    await ui.key("a", 8);
    await waitFor(async () => (await nodeBy((n) => n.id === rectId)).styles.display === "flex", "flex on");
    await ui.key("a", 8);
    await waitFor(async () => !(await nodeBy((n) => n.id === rectId)).styles.display, "flex off");
    const st = (await nodeBy((n) => n.id === rectId)).styles;
    assert.equal(st.flexDirection, undefined, "removing flex also clears flexDirection");
    assert.equal(st.gap, undefined, "removing flex also clears gap");
  });

  // ---------------------------------------------------------------- inspector
  await t.test("inspector fields edit name, size, fill, opacity, tag, flex and raw CSS", async () => {
    await ui.evalJs(`select(${JSON.stringify(rectId)})`);
    const setField = (selector, value) => ui.evalJs(`(() => { const el = document.querySelector('#inspector ${selector}'); el.focus(); el.value = ${JSON.stringify(value)}; el.dispatchEvent(new Event("change", { bubbles: true })); el.blur(); return true; })()`);
    const styles = async () => (await nodeBy((n) => n.id === rectId)).styles;

    await setField('[data-field="name"]', "Card");
    await waitFor(async () => (await nodeBy((n) => n.id === rectId)).name === "Card", "renamed");
    await setField('input[data-style="width"]', "222");
    await waitFor(async () => (await styles()).width === "222px", "width");
    await setField('[data-section="node-fill"] .fx-color-fld input[data-mono]', "#0000ff");
    await waitFor(async () => (await styles()).backgroundColor === "#0000ff", "fill");
    await setField('input[data-style="opacity"]', "50");
    await waitFor(async () => (await styles()).opacity === "0.5", "opacity");
    await setField('input[data-style="borderRadius"]', "12");
    await waitFor(async () => (await styles()).borderRadius === "12px", "radius");

    // Values CSS would reject are refused (the field shows the real value again); simple sums are worked out.
    for (const [sel, bad] of [['input[data-style="width"]', "abc"], ['input[data-style="width"]', "-40"], ['[data-section="node-fill"] .fx-color-fld input[data-mono]', "notacolor"]]) {
      const before = await styles();
      await setField(sel, bad);
      await waitFor(() => ui.evalJs(`/isn't a valid/.test(document.querySelector("#toast .toast-msg")?.textContent || "")`), `"${bad}" refused`);
      await settle();
      assert.deepEqual(await styles(), before, `"${bad}" changed nothing`);
      assert.notEqual(await ui.evalJs(`document.querySelector('#inspector ${sel}').value`), bad, "the field shows the real value again");
    }
    assert.match(await ui.evalJs(`document.querySelector("#toast .toast-msg").textContent`), /“notacolor” isn't a valid color/);
    await setField('input[data-style="width"]', "(100 + 11) * 2");
    await waitFor(async () => (await styles()).width === "222px", "a sum in a number field");

    // ArrowUp steps a numeric field
    const h0 = parseFloat((await styles()).height);
    await ui.evalJs(`document.querySelector('#inspector input[data-style="height"]').focus()`);
    await ui.key("ArrowUp", 8);
    await waitFor(async () => (await styles()).height === `${h0 + 10}px`, "Shift+ArrowUp adds 10");
    await ui.evalJs("document.activeElement.blur()");

    await ui.evalJs(`document.querySelector('#inspector [data-action="flex"]').click()`);
    await waitFor(async () => (await styles()).display === "flex", "flex via inspector");
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#inspector [data-action="dir"][data-dir="row"]'))`), "flex controls");
    await ui.evalJs(`document.querySelector('#inspector [data-action="dir"][data-dir="row"]').click()`);
    await waitFor(async () => (await styles()).flexDirection === "row", "direction row");
    await ui.evalJs(`document.querySelector('#inspector [data-action="align"][data-j="center"][data-a="center"]').click()`);
    await waitFor(async () => (await styles()).justifyContent === "center" && (await styles()).alignItems === "center", "align center");
    await ui.evalJs(`document.querySelector('#inspector [data-action="unflex"]').click()`);
    await waitFor(async () => !(await styles()).display && !(await styles()).justifyContent, "unflex clears flex props");

    await ui.evalJs(`document.querySelector('#inspector [data-action="toggle-css-json"]').click()`);
    await ui.evalJs(`(() => { const ta = document.getElementById("css-json"); const v = JSON.parse(ta.value); v.boxShadow = "0 1px 2px #000"; delete v.opacity; ta.value = JSON.stringify(v); document.querySelector('[data-action="apply-css"]').click(); })()`);
    await waitFor(async () => (await styles()).boxShadow === "0 1px 2px #000" && !(await styles()).opacity, "raw CSS applied");
    await ui.evalJs(`document.querySelector('#inspector [data-action="toggle-css-json"]').click()`);

    await setField('select[data-field="tag"]', "section");
    await waitFor(async () => (await nodeBy((n) => n.id === rectId)).tag === "section", "tag changed");
    assert.equal(await ui.evalJs(`document.querySelector('#world [data-node-id="${rectId}"]').tagName`), "SECTION");
  });

  await t.test("inspector: Border, Shadows and Inner shadows edit the CSS as fields", async () => {
    await pick(rectId);
    const styles = async () => (await nodeBy((n) => n.id === rectId)).styles;
    const q = (sel) => `#inspector ${sel}`;
    const setField = (sel, value) => ui.evalJs(`(() => { const el = document.querySelector(${JSON.stringify(q(sel))}); el.focus(); el.value = ${JSON.stringify(value)}; el.dispatchEvent(new Event("change", { bubbles: true })); el.blur(); return true; })()`);
    const click = (sel) => ui.evalJs(`(document.querySelector(${JSON.stringify(q(sel))}).click(), true)`);
    const shadows = '[data-section="node-shadows"]', inner = '[data-section="node-inner-shadows"]', border = '[data-section="node-border"]';

    // The raw-CSS test left "0 1px 2px #000": it shows as one shadow with its fields.
    await waitFor(() => ui.evalJs(`document.querySelectorAll(${JSON.stringify(q(`${shadows} .fx-item`))}).length === 1`), "one shadow row");
    assert.equal(await ui.evalJs(`document.querySelector(${JSON.stringify(q(`${shadows} input[data-fx="y"]`))}).value`), "1");
    await setField(`${shadows} input[data-fx="y"]`, "6");
    await waitFor(async () => (await styles()).boxShadow === "0 6px 2px 0 #000", "Y edited");
    await ui.evalJs(`(() => { const el = document.querySelector(${JSON.stringify(q(`${shadows} input[data-fx="blur"]`))}); el.focus(); el.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowUp", shiftKey: true, bubbles: true })); el.blur(); return true; })()`);
    await waitFor(async () => (await styles()).boxShadow === "0 6px 12px 0 #000", "Shift+ArrowUp steps blur by 10");
    await setField(`${shadows} .fx-alpha input`, "50");
    await waitFor(async () => (await styles()).boxShadow === "0 6px 12px 0 rgba(0, 0, 0, 0.5)", "opacity of the shadow colour");
    assert.equal(await ui.evalJs(`document.querySelector(${JSON.stringify(q(`${shadows} .fx-color-fld input[data-mono]`))}).value`), "#000000", "the colour field shows the hex; opacity has its own field");
    await setField(`${shadows} .fx-color-fld input[data-mono]`, "#ff0000");
    await waitFor(async () => (await styles()).boxShadow === "0 6px 12px 0 rgba(255, 0, 0, 0.5)", "a typed hex keeps the opacity");
    await setField(`${shadows} input[data-fx="blur"]`, "-3");
    assert.equal((await styles()).boxShadow, "0 6px 12px 0 rgba(255, 0, 0, 0.5)", "a negative blur is refused");

    // An inner shadow joins the same box-shadow; each section shows only its own.
    await click(`${inner} [data-fx-add]`);
    await waitFor(async () => (await styles()).boxShadow === "0 6px 12px 0 rgba(255, 0, 0, 0.5), inset 0 2px 4px 0 rgba(15, 23, 42, 0.12)", "inner shadow added");
    await waitFor(() => ui.evalJs(`document.querySelectorAll(${JSON.stringify(q(`${inner} .fx-item`))}).length === 1 && document.querySelectorAll(${JSON.stringify(q(`${shadows} .fx-item`))}).length === 1`), "one row in each section");
    await click(`${shadows} [data-fx-remove]`);
    await waitFor(async () => (await styles()).boxShadow === "inset 0 2px 4px 0 rgba(15, 23, 42, 0.12)", "outer shadow removed, inner kept");
    await click(`${inner} [data-fx-remove]`);
    await waitFor(async () => !(await styles()).boxShadow, "last shadow removed clears box-shadow");
    assert.equal(await ui.evalJs(`getComputedStyle(document.querySelector('#world [data-node-id="${rectId}"]')).boxShadow`), "none");

    // Border: add, width, style, colour, eye toggle (non-destructive), per-side, remove, and undo brings it back.
    await click(`${border} [data-fx-add]`);
    await waitFor(async () => (await styles()).border === "1px solid #d4d8e0", "border added");
    await setField(`${border} input[data-fx="width"]`, "3");
    await waitFor(async () => (await styles()).border === "3px solid #d4d8e0", "border width");
    await setField(`${border} select[data-fx="style"]`, "dashed");
    await waitFor(async () => (await styles()).border === "3px dashed #d4d8e0", "border style");
    await setField(`${border} .fx-color-fld input[data-mono]`, "var(--brand, #2f5fe0)");
    await waitFor(async () => (await styles()).border === "3px dashed var(--brand, #2f5fe0)", "border colour as a variable");
    assert.equal(await ui.evalJs(`document.querySelector(${JSON.stringify(q(`${border} .fx-alpha input`))}).disabled`), true, "no opacity field for a var() colour");
    await setField(`${border} .fx-color-fld input[data-mono]`, "notacolor");
    assert.equal((await styles()).border, "3px dashed var(--brand, #2f5fe0)", "an invalid colour is refused");

    // Eye toggle hides border non-destructively and restores it on click.
    await click(`${border} [data-fx-toggle]`);
    await waitFor(async () => !(await styles()).border && Boolean((await nodeBy((n) => n.id === rectId)).attrs?.["data-weft-hidden-border"]), "border hidden non-destructively");
    await click(`${border} [data-fx-toggle]`);
    await waitFor(async () => (await styles()).border === "3px dashed var(--brand, #2f5fe0)", "border restored on eye toggle");

    // Per-side border selector promotes to borderTop and back.
    await click(`${border} [data-border-side="top"]`);
    await waitFor(async () => !(await styles()).border && (await styles()).borderTop === "3px dashed var(--brand, #2f5fe0)", "per-side top border");
    await click(`${border} [data-border-side="all"]`);
    await waitFor(async () => (await styles()).border === "3px dashed var(--brand, #2f5fe0)" && !(await styles()).borderTop, "back to all-side border");

    await click(`${border} [data-fx-remove]`);
    await waitFor(async () => !(await styles()).border, "border removed");
    await ui.key("z", 2);
    await waitFor(async () => (await styles()).border === "3px dashed var(--brand, #2f5fe0)", "undo restores the border");

    // CSS the fields can't show stays editable as text.
    await fetch(`${B}/api/nodes/${rectId}`, { method: "PATCH", headers: { "content-type": "application/json" }, body: JSON.stringify({ styles: { boxShadow: "0 var(--lift, 2px) 4px #000", border: null } }) });
    await waitFor(() => ui.evalJs(`(() => { const f = document.querySelector(${JSON.stringify(q(`${shadows} input[data-style="boxShadow"]:not([type=hidden])`))}); return Boolean(f && f.value === "0 var(--lift, 2px) 4px #000") && !document.querySelector(${JSON.stringify(q(inner))}); })()`), "raw field for a var() length");
    await fetch(`${B}/api/nodes/${rectId}`, { method: "PATCH", headers: { "content-type": "application/json" }, body: JSON.stringify({ styles: { boxShadow: null } }) });
    await waitFor(async () => !(await styles()).boxShadow, "cleaned up");
  });

  await t.test("inspector: Fills edit solid, linear and radial fills, their stops and order", async () => {
    await pick(rectId);
    const styles = async () => (await nodeBy((n) => n.id === rectId)).styles;
    const q = (sel) => `#inspector [data-section="node-fill"] ${sel}`;
    const setField = (sel, value) => ui.evalJs(`(() => { const el = document.querySelector(${JSON.stringify(q(sel))}); el.focus(); el.value = ${JSON.stringify(value)}; el.dispatchEvent(new Event("change", { bubbles: true })); el.blur(); return true; })()`);
    const click = (sel) => ui.evalJs(`(document.querySelector(${JSON.stringify(q(sel))}).click(), true)`);
    const patchNode = (st) => fetch(`${B}/api/nodes/${rectId}`, { method: "PATCH", headers: { "content-type": "application/json" }, body: JSON.stringify({ styles: st }) });
    const bg = async () => { const st = await styles(); return [st.background ?? null, st.backgroundImage ?? null, st.backgroundColor ?? null]; };

    // The fill from the earlier test is one solid fill.
    await waitFor(() => ui.evalJs(`document.querySelectorAll(${JSON.stringify(q(".fx-item"))}).length === 1 && document.querySelector(${JSON.stringify(q('.fx-item[data-kind="solid"] .fx-color-fld input[data-mono]'))})?.value === "#0000ff"`), "one solid fill");

    // Solid → Linear keeps the colour and fades it out; then angle, a stop, a stop colour.
    await setField('select[data-fx="kind"]', "linear");
    await waitFor(async () => JSON.stringify(await bg()) === JSON.stringify([null, "linear-gradient(180deg, #0000ff 0%, rgba(0, 0, 255, 0) 100%)", null]), "linear fill");
    await setField('input[data-fx="angle"]', "90");
    await waitFor(async () => (await styles()).backgroundImage === "linear-gradient(90deg, #0000ff 0%, rgba(0, 0, 255, 0) 100%)", "angle");
    await click('[data-fx-add="stop"]');
    await waitFor(async () => (await styles()).backgroundImage === "linear-gradient(90deg, #0000ff 0%, #0000ff 50%, rgba(0, 0, 255, 0) 100%)", "stop added in the widest gap");
    await setField('[data-fx-stop="2"] .fx-color-fld input[data-mono]', "#ff0000");
    await waitFor(async () => (await styles()).backgroundImage === "linear-gradient(90deg, #0000ff 0%, #0000ff 50%, #ff0000 100%)", "a hex typed on a fully transparent stop is opaque");
    await setField('[data-fx-stop="1"] input[data-fx="pos"]', "30");
    await waitFor(async () => (await styles()).backgroundImage === "linear-gradient(90deg, #0000ff 0%, #0000ff 30%, #ff0000 100%)", "stop position");
    assert.equal(await ui.evalJs(`document.querySelectorAll(${JSON.stringify(q(".fx-grad-bar i"))}).length`), 3, "a marker per stop on the preview bar");

    // + puts a solid fill on top; moving it down makes it background-color again.
    await click('[data-fx-add="fill"]');
    await waitFor(async () => JSON.stringify(await bg()) === JSON.stringify([null, "linear-gradient(#d9d9d9, #d9d9d9), linear-gradient(90deg, #0000ff 0%, #0000ff 30%, #ff0000 100%)", null]), "new fill on top");
    await click('[data-fx-fill="0"] [aria-label="Move fill down"]');
    await waitFor(async () => JSON.stringify(await bg()) === JSON.stringify([null, "linear-gradient(90deg, #0000ff 0%, #0000ff 30%, #ff0000 100%)", "#d9d9d9"]), "solid at the bottom is background-color");
    await setField('[data-fx-fill="0"] select[data-fx="kind"]', "radial");
    await waitFor(async () => (await styles()).backgroundImage === "radial-gradient(ellipse, #0000ff 0%, #0000ff 30%, #ff0000 100%)", "radial keeps the stops");
    await setField('select[data-fx="shape"]', "circle");
    await waitFor(async () => (await styles()).backgroundImage === "radial-gradient(circle, #0000ff 0%, #0000ff 30%, #ff0000 100%)", "circle");
    assert.equal(await ui.evalJs(`getComputedStyle(document.querySelector('#world [data-node-id="${rectId}"]')).backgroundImage.startsWith("radial-gradient(circle")`), true, "drawn on the canvas");

    // Removing is one change: one undo brings both properties back.
    await click('[data-fx-fill="0"] [data-fx-remove]');
    await waitFor(async () => JSON.stringify(await bg()) === JSON.stringify([null, null, "#d9d9d9"]), "gradient removed");
    await ui.key("z", 2);
    await waitFor(async () => JSON.stringify(await bg()) === JSON.stringify([null, "radial-gradient(circle, #0000ff 0%, #0000ff 30%, #ff0000 100%)", "#d9d9d9"]), "one undo restores it");

    // The `background` shorthand an agent writes shows as fills, and editing it moves to the longhands.
    await patchNode({ background: "#fff", backgroundImage: null, backgroundColor: null });
    await waitFor(() => ui.evalJs(`document.querySelector(${JSON.stringify(q('.fx-item[data-kind="solid"] .fx-color-fld input[data-mono]'))})?.value === "#ffffff"`), "agent's background shows as a fill");
    await setField('.fx-alpha input', "50");
    await waitFor(async () => JSON.stringify(await bg()) === JSON.stringify([null, null, "rgba(255, 255, 255, 0.5)"]), "edited into background-color");

    // A background the fields can't show is edited as text.
    await patchNode({ background: "url(/x.png) center / cover no-repeat", backgroundColor: null });
    await waitFor(() => ui.evalJs(`document.querySelector(${JSON.stringify(q('input[data-style="background"]'))})?.value === "url(/x.png) center / cover no-repeat"`), "raw field");
    await patchNode({ background: null, backgroundImage: null, backgroundColor: "#0000ff" });
    await waitFor(async () => JSON.stringify(await bg()) === JSON.stringify([null, null, "#0000ff"]), "restored");
  });

  await t.test("inspector: Fill segmented modes, reverse/midpoint/presets, token bind/unlink and image URL", async () => {
    await pick(rectId);
    const styles = async () => (await nodeBy((n) => n.id === rectId)).styles;
    const q = (sel) => `#inspector [data-section="node-fill"] ${sel}`;
    const click = (sel) => ui.evalJs(`(document.querySelector(${JSON.stringify(q(sel))}).click(), true)`);
    const setVal = (sel, value) => ui.evalJs(`(() => { const el = document.querySelector(${JSON.stringify(q(sel))}); el.focus(); el.value = ${JSON.stringify(value)}; el.dispatchEvent(new Event("change", { bubbles: true })); el.blur(); return true; })()`);
    const patchNode = (st) => fetch(`${B}/api/nodes/${rectId}`, { method: "PATCH", headers: { "content-type": "application/json" }, body: JSON.stringify({ styles: st }) });

    // Define a CSS color variable and a non-color variable in root CSS.
    await fetch(`${B}/api/root-css`, {
      method: "PATCH",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ vars: { "--void": "#090a0f", "--space-4": "16px" } }),
    });

    // Switch to Gradient mode via the segmented button.
    await click('[data-fx-mode="gradient"]');
    await waitFor(async () => String((await styles()).backgroundImage || "").startsWith("linear-gradient("), "segmented button converts to linear gradient");

    // Midpoint diamond inserts a stop between 0% and 100%.
    await click('.fx-grad-mid');
    await waitFor(() => ui.evalJs(`document.querySelectorAll(${JSON.stringify(q(".fx-grad-bar i"))}).length === 3`), "midpoint inserts stop");

    // Reverse gradient flips the stops order & positions.
    await click('[data-fx-reverse]');
    await waitFor(async () => String((await styles()).backgroundImage || "").includes("0%,") && String((await styles()).backgroundImage || "").endsWith("#0000ff 100%)"), "reverse stops flips gradient");

    // Settings popover applies an angle preset.
    await click('.fx-grad-gear');
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector(${JSON.stringify(q(".fx-grad-pop"))}))`), "gradient settings popover opens");
    await ui.evalJs(`([...document.querySelectorAll(${JSON.stringify(q(".fx-ang-grid button"))})].find((b) => b.textContent.includes("45°")).click(), true)`);
    await waitFor(async () => String((await styles()).backgroundImage || "").startsWith("linear-gradient(45deg,"), "angle preset applied");

    // Bind stop 0 to --void via the token picker (and ignore non-color --space-4), then unlink it back to #090a0f.
    await click('[data-fx-stop="0"] [data-fx-tokens]');
    await waitFor(() => ui.evalJs(`document.querySelectorAll(${JSON.stringify(q(".fx-tok-row"))}).length === 1`), "only color tokens listed");
    await click('.fx-tok-row');
    await waitFor(async () => String((await styles()).backgroundImage || "").includes("var(--void) 0%"), "stop bound to var(--void)");
    await waitFor(() => ui.evalJs(`document.querySelector(${JSON.stringify(q('[data-fx-stop="0"] .fx-token-pill'))})?.textContent?.trim() === "void"`), "token pill displayed");
    await click('[data-fx-stop="0"] [data-fx-unlink]');
    await waitFor(async () => String((await styles()).backgroundImage || "").includes("#090a0f 0%"), "unlink resolves token to concrete hex");

    // Switch to Image mode and apply an image URL.
    await click('[data-fx-mode="image"]');
    await setVal('.fx-img-row input[data-mono]', "/assets/hero.png");
    await waitFor(async () => (await styles()).backgroundImage === 'url("/assets/hero.png")', "image URL applied");

    // Switch back to Solid and restore #0000ff for subsequent tests.
    await click('[data-fx-mode="solid"]');
    await waitFor(async () => (await styles()).backgroundColor === "#d9d9d9", "image converts to solid");
    await patchNode({ background: null, backgroundImage: null, backgroundColor: "#0000ff" });
    await fetch(`${B}/api/root-css`, { method: "PATCH", headers: { "content-type": "application/json" }, body: JSON.stringify({ vars: { "--void": null, "--space-4": null } }) });
    await waitFor(async () => (await styles()).backgroundColor === "#0000ff", "restored blue solid fill");
  });

  await t.test("inspector: Layout sizing modes, rotation, flips and horizontal / vertical padding", async () => {
    await pick(rectId);
    const styles = async () => (await nodeBy((n) => n.id === rectId)).styles;
    const q = (sel) => `#inspector ${sel}`;
    const setField = (sel, value) => ui.evalJs(`(() => { const el = document.querySelector(${JSON.stringify(q(sel))}); el.focus(); el.value = ${JSON.stringify(value)}; el.dispatchEvent(new Event("change", { bubbles: true })); el.blur(); return true; })()`);
    const click = (sel) => ui.evalJs(`(document.querySelector(${JSON.stringify(q(sel))}).click(), true)`);
    const val = (sel) => ui.evalJs(`document.querySelector(${JSON.stringify(q(sel))})?.value ?? null`);
    const patchNode = (st) => fetch(`${B}/api/nodes/${rectId}`, { method: "PATCH", headers: { "content-type": "application/json" }, body: JSON.stringify({ styles: st }) });

    // Sizing: the drawn rectangle is Fixed; Fill takes the artboard's width; Fixed again keeps that size in px; Hug fits.
    await waitFor(async () => (await val('select[data-size="width"]')) === "fixed" && (await val('select[data-size="height"]')) === "fixed", "fixed size");
    await setField('select[data-size="width"]', "fill");
    await waitFor(async () => (await styles()).width === "100%", "fill is 100% outside auto layout");
    await waitFor(async () => (await val('select[data-size="width"]')) === "fill", "shown as Fill");
    await setField('select[data-size="width"]', "fixed");
    await waitFor(async () => (await styles()).width === "400px", "fixed keeps the filled width");
    await setField('select[data-size="height"]', "hug");
    await waitFor(async () => (await styles()).height === "fit-content", "hug");
    await patchNode({ width: "100px", height: "80px" });
    await waitFor(async () => (await val('select[data-size="height"]')) === "fixed", "restored");

    // Rotation in degrees: typed, stepped with the arrows, 0 removes it.
    await setField('input[data-style="rotate"]', "30");
    await waitFor(async () => (await styles()).rotate === "30deg", "rotated");
    await ui.evalJs(`document.querySelector('#inspector input[data-style="rotate"]').focus()`);
    await ui.key("ArrowUp");
    await waitFor(async () => (await styles()).rotate === "31deg", "arrow steps a degree");
    await setField('input[data-style="rotate"]', "0");
    await waitFor(async () => (await styles()).rotate === undefined, "0 removes the rotation");

    // Flips set `scale`; the button and Shift+H do the same thing.
    await click('[data-flip="x"]');
    await waitFor(async () => (await styles()).scale === "-1 1", "flipped horizontally");
    await waitFor(() => ui.evalJs(`document.querySelector('#inspector [data-flip="x"]').classList.contains("on")`), "flip button on");
    await click('[data-flip="y"]');
    await waitFor(async () => (await styles()).scale === "-1", "and vertically");
    await ui.evalJs(`document.activeElement?.blur(), true`);
    await ui.key("h", 8);
    await waitFor(async () => (await styles()).scale === "1 -1", "Shift+H flips back horizontally");
    await ui.key("v", 8);
    await waitFor(async () => (await styles()).scale === undefined, "Shift+V too: nothing left to scale");

    // Padding (in auto layout): horizontal and vertical, then individual sides, each one change.
    await click('[data-action="flex"]');
    await waitFor(async () => (await styles()).display === "flex", "flex");
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#inspector [data-side="padding:left right"]'))`), "H / V padding fields");
    await setField('[data-side="padding:left right"]', "16");
    await waitFor(async () => (await styles()).padding === "0 16px", "horizontal padding");
    await setField('[data-side="padding:top bottom"]', "8");
    await waitFor(async () => (await styles()).padding === "8px 16px", "vertical padding");
    await click('[data-sides-toggle="padding"]');
    await waitFor(() => ui.evalJs(`document.querySelectorAll('#inspector [data-side^="padding:"]').length === 4`), "individual sides");
    await setField('[data-side="padding:top"]', "4");
    await waitFor(async () => (await styles()).padding === "4px 16px 8px", "top only");
    await ui.key("z", 2);
    await waitFor(async () => (await styles()).padding === "8px 16px", "one undo");
    // Longhands an agent writes are read on top of the shorthand and folded into it on the next edit.
    await patchNode({ paddingLeft: "2px" });
    await waitFor(async () => (await val('[data-side="padding:left"]')) === "2", "uneven sides are shown each");
    await setField('[data-side="padding:right"]', "2");
    await waitFor(async () => { const st = await styles(); return st.padding === "8px 2px" && st.paddingLeft === undefined; }, "folded into the shorthand");
    await patchNode({ padding: "var(--pad, 4px)" });
    await waitFor(async () => (await val('input[data-style="padding"]')) === "var(--pad, 4px)", "raw field for CSS the fields can't show");
    await patchNode({ padding: null });
    await click('[data-action="unflex"]');
    await waitFor(async () => !(await styles()).display, "flex off");
  });

  await t.test("inspector: corner radius per corner, blend mode, layer and background blur", async () => {
    await pick(rectId);
    const styles = async () => (await nodeBy((n) => n.id === rectId)).styles;
    const q = (sel) => `#inspector ${sel}`;
    const setField = (sel, value) => ui.evalJs(`(() => { const el = document.querySelector(${JSON.stringify(q(sel))}); el.focus(); el.value = ${JSON.stringify(value)}; el.dispatchEvent(new Event("change", { bubbles: true })); el.blur(); return true; })()`);
    const click = (sel) => ui.evalJs(`(document.querySelector(${JSON.stringify(q(sel))}).click(), true)`);
    const val = (sel) => ui.evalJs(`document.querySelector(${JSON.stringify(q(sel))})?.value ?? null`);
    const patchNode = (st) => fetch(`${B}/api/nodes/${rectId}`, { method: "PATCH", headers: { "content-type": "application/json" }, body: JSON.stringify({ styles: st }) });
    const cs = (prop) => ui.evalJs(`getComputedStyle(document.querySelector('#world [data-node-id="${rectId}"]')).${prop}`);

    // One radius is the plain field; the toggle splits it into corners, each written back as one shorthand.
    await setField('input[data-style="borderRadius"]', "8");
    await waitFor(async () => (await styles()).borderRadius === "8px", "radius");
    await click('[data-sides-toggle="borderRadius"]');
    await waitFor(async () => (await val('[data-side="borderRadius:top"]')) === "8", "corner fields");
    await setField('[data-side="borderRadius:right"]', "20");
    await waitFor(async () => (await styles()).borderRadius === "8px 20px 8px 8px", "top-right corner");
    await setField('[data-side="borderRadius:left"]', "20");
    await waitFor(async () => (await styles()).borderRadius === "8px 20px", "bottom-left too: the shortest shorthand");
    assert.equal(await cs("borderTopRightRadius"), "20px", "drawn on the canvas");
    // A longhand an agent writes shows on its corner and is folded in on the next edit.
    await patchNode({ borderBottomRightRadius: "2px" });
    await waitFor(async () => (await val('[data-side="borderRadius:bottom"]')) === "2", "longhand read");
    await setField('[data-side="borderRadius:top"]', "4");
    await waitFor(async () => { const st = await styles(); return st.borderRadius === "4px 20px 2px" && st.borderBottomRightRadius === undefined; }, "folded");
    await patchNode({ borderRadius: null });
    await waitFor(async () => !(await styles()).borderRadius, "radius reset");
    await click('[data-sides-toggle="borderRadius"]');
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#inspector [data-radius-slider]'))`), "corner radius slider visible after collapsing corners");

    // Corner radius slider updates borderRadius cleanly.
    await ui.evalJs(`(() => { const sl = document.querySelector('#inspector [data-radius-slider]'); sl.value = "16"; sl.dispatchEvent(new Event("change", { bubbles: true })); })()`);
    await waitFor(async () => (await styles()).borderRadius === "16px", "corner radius slider sets 16px");
    await patchNode({ borderRadius: null });

    // Blend mode is a plain select; normal removes it.
    await setField('select[data-style="mixBlendMode"]', "multiply");
    await waitFor(async () => (await styles()).mixBlendMode === "multiply", "blend");
    await setField('select[data-style="mixBlendMode"]', "");
    await waitFor(async () => (await styles()).mixBlendMode === undefined, "normal clears it");

    // Filters +: additive Blur, Backdrop blur, Saturate, eye toggle, negative refusal, and raw fallback for url(#x).
    const filtersSec = '[data-section="node-filters"]';
    assert.equal(await ui.evalJs(`document.querySelector(${JSON.stringify(q(filtersSec))}).classList.contains("empty")`), true, "Filters collapses to empty header when unset");
    await click(`${filtersSec} [data-fx-add="filter"]`);
    await waitFor(async () => (await styles()).filter === "blur(4px)", "added default Blur filter");
    await setField(`${filtersSec} [data-fx-filter="0"] input[data-fx="filter-value"]`, "6");
    await waitFor(async () => (await styles()).filter === "blur(6px)", "blur edited to 6px");
    await click(`${filtersSec} [data-fx-add="filter"]`);
    await waitFor(async () => (await styles()).backdropFilter === "blur(8px)", "added Backdrop blur filter");
    assert.equal(await cs("backdropFilter"), "blur(8px)", "backdrop filter drawn on canvas");
    await setField(`${filtersSec} [data-fx-filter="0"] input[data-fx="filter-value"]`, "-3");
    await waitFor(() => ui.evalJs(`/Blur can't be negative/.test(document.querySelector("#toast .toast-msg")?.textContent || "")`), "negative filter refused");

    // Eye toggle hides filter non-destructively and preserves other filter functions.
    await click(`${filtersSec} [data-fx-filter="0"] [data-fx-toggle]`);
    await waitFor(async () => !(await styles()).filter && Boolean((await nodeBy((n) => n.id === rectId)).attrs?.["data-weft-hidden-filters"]), "blur hidden via eye toggle");
    await click(`${filtersSec} [data-fx-filter="0"] [data-fx-toggle]`);
    await waitFor(async () => (await styles()).filter === "blur(6px)", "blur restored via eye toggle");

    await patchNode({ filter: "blur(6px) drop-shadow(0 2px 4px #000)" });
    await waitFor(() => ui.evalJs(`document.querySelectorAll(${JSON.stringify(q(`${filtersSec} [data-fx-filter]`))}).length === 2`), "unrecognized drop-shadow() preserved alongside structured filters");
    await click(`${filtersSec} [data-fx-filter="0"] [data-fx-remove]`);
    await waitFor(async () => (await styles()).filter === "drop-shadow(0 2px 4px #000)", "removing blur preserves unrecognized drop-shadow()");

    await patchNode({ filter: "url(#x)", backdropFilter: null });
    await waitFor(async () => (await val('input[data-style="filter"]')) === "url(#x)", "raw field for a filter the fields can't show");
    await patchNode({ filter: null });
  });

  await t.test("inspector: Selection colors group a colour across the layers inside and change it in one step", async () => {
    const post = async (body) => (await fetch(`${B}/api/nodes`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body) })).json();
    const card = await post({ parentId: board, name: "Palette", tag: "div", styles: { width: 120, height: 80, backgroundColor: "#ffffff" } });
    const label = await post({ parentId: card.id, name: "Label", tag: "span", text: "Hi", styles: { color: "white", border: "1px solid red" } });
    const chip = await post({ parentId: card.id, name: "Chip", tag: "div", styles: { boxShadow: "0 1px 2px #FF0000", backgroundImage: "linear-gradient(red, #00f)" } });
    const st = async (id) => (await nodeBy((n) => n.id === id)).styles;
    const q = (sel) => `#inspector [data-section="node-selection-colors"] ${sel}`;
    await pick(card.id);
    // #ffffff and white are one colour; #FF0000 and red (in a border, a shadow and a gradient) another.
    await waitFor(() => ui.evalJs(`[...document.querySelectorAll(${JSON.stringify(q("[data-sel-color]"))})].map((e) => e.dataset.selColor).join(" ") === "#ff0000 #ffffff #0000ff"`), "grouped colours, most used first");
    assert.equal(await ui.evalJs(`document.querySelector(${JSON.stringify(q('[data-sel-color="#ff0000"] .sel-color-count'))})?.textContent?.trim()`), "3", "use count shown next to color");
    const rowRect = await waitFor(() => rect(q('[data-sel-color="#ff0000"]')), "selection color row rect");
    await ui.move(rowRect.cx, rowRect.cy);
    await waitFor(() => ui.evalJs(`[...document.querySelectorAll("#highlight-boxes .multi-box")].filter((e) => e.style.display !== "none").length === 2 && document.getElementById("sel-box").classList.contains("dimmed") && getComputedStyle(document.getElementById("sel-box")).outlineStyle === "none"`), "hovering Selection colors highlights matching layers cleanly without outer box");
    await ui.move(10, 10);
    await waitFor(() => ui.evalJs(`document.querySelectorAll("#highlight-boxes .multi-box").length === 0 && !document.getElementById("sel-box").classList.contains("dimmed")`), "moving off Selection colors row clears highlights");
    await ui.evalJs(`(() => { const el = document.querySelector(${JSON.stringify(q('[data-sel-color="#ff0000"] .fx-color-fld input[data-mono]'))}); el.focus(); el.value = "#16a34a"; el.dispatchEvent(new Event("change", { bubbles: true })); el.blur(); return true; })()`);
    await waitFor(async () => (await st(label.id)).border === "1px solid #16a34a" && (await st(chip.id)).boxShadow === "0 1px 2px #16a34a" && (await st(chip.id)).backgroundImage === "linear-gradient(#16a34a, #00f)", "changed everywhere, the rest kept");
    assert.equal((await st(label.id)).color, "white", "other colours untouched");
    await ui.key("z", 2);
    await waitFor(async () => (await st(label.id)).border === "1px solid red" && (await st(chip.id)).boxShadow === "0 1px 2px #FF0000", "one undo restores every layer");
    // The target button selects the layers using that colour.
    await settle();
    await ui.evalJs(`(document.querySelector(${JSON.stringify(q('[data-sel-color="#ffffff"] .sel-color-pick'))}).click(), true)`);
    await waitFor(() => ui.evalJs(`document.querySelector("#inspector")?.textContent.includes("2 layers selected")`), "both layers using white selected");
    await fetch(`${B}/api/nodes/${card.id}`, { method: "DELETE" });
  });

  await t.test("inspector: Layout preset menu resizes an artboard to a device, rotates it, and fits height", async () => {
    const post = async (body) => (await fetch(`${B}/api/nodes`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body) })).json();
    const ab = await post({ parentId: (await state()).rootId, name: "Screen test", tag: "section", styles: { left: 9000, top: 0, width: 390, height: 844 } });
    const st = async () => (await nodeBy((n) => n.id === ab.id)).styles;
    const openMenu = () => ui.evalJs(`(document.querySelector('#inspector [data-layout-presets]').click(), true)`);
    const click = (sel) => ui.evalJs(`(document.querySelector(${JSON.stringify(sel)}).click(), true)`);
    await pick(ab.id);
    assert.equal(await ui.evalJs(`document.querySelector('#inspector [data-section="node-screen"]')`), null, "redundant Screen section removed");
    await openMenu();
    await waitFor(() => ui.evalJs(`document.querySelector('[data-layout-device].on')?.dataset.layoutDevice === "iPhone 16e / 14 / 12 Pro"`), "the matching device is marked");
    await click('[data-layout-group="Watch"]');
    await click('[data-layout-device="Apple Watch Ultra 2"]');
    await waitFor(async () => { const s = await st(); return s.width === "205px" && s.height === "251px"; }, "watch size");
    await openMenu();
    await click('[data-layout-group="Tablet"]');
    await click('[data-layout-device^="iPad Air"]');
    await waitFor(async () => { const s = await st(); return s.width === "820px" && s.height === "1180px"; }, "tablet size");
    await openMenu();
    await click('[data-layout-rotate]');
    await waitFor(async () => { const s = await st(); return s.width === "1180px" && s.height === "820px"; }, "landscape");
    await ui.key("z", 2);
    await waitFor(async () => (await st()).width === "820px", "one undo");
    await openMenu();
    await click('[data-layout-fit]');
    await waitFor(async () => (await st()).height === "fit-content", "fit height");
    await fetch(`${B}/api/nodes/${ab.id}`, { method: "DELETE" });
  });

  await t.test("top bar: the tools follow the selection, reorder and flip a layer, and Insert picks a tool", async () => {
    const post = async (body) => (await fetch(`${B}/api/nodes`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body) })).json();
    const a = await post({ parentId: board, name: "Back", tag: "div", styles: { width: 40, height: 40, backgroundColor: "#f00" } });
    const b = await post({ parentId: board, name: "Front", tag: "div", styles: { width: 40, height: 40, backgroundColor: "#00f" } });
    const tool = (name) => `#top-tools [data-top-tool="${name}"]`;
    const enabled = (name) => ui.evalJs(`!document.querySelector(${JSON.stringify(tool(name))}).disabled`);
    const click = (sel) => ui.evalJs(`(document.querySelector(${JSON.stringify(sel)}).click(), true)`);
    const order = async () => (await state()).nodes[board].children.filter((id) => id === a.id || id === b.id);
    await pick(a.id);
    await waitFor(async () => (await enabled("forward")) && (await enabled("flip-h")), "forward and flip on for a layer under another");
    assert.equal(await ui.evalJs(`document.getElementById("ctx-bar")`), null, "no floating context bar over the canvas");
    assert.equal(await ui.evalJs(`Boolean(document.querySelector('#top-tools [data-top-tool="bool-union"], #top-tools [data-top-tool="menu-boolean"]'))`), true, "booleans live in the top bar");
    assert.equal(await enabled("bool-union"), false, "booleans disabled on a single layer");
    assert.equal(await enabled("vec-flatten"), false, "nothing to flatten");
    await click(tool("forward"));
    await waitFor(async () => JSON.stringify(await order()) === JSON.stringify([b.id, a.id]), "brought forward");
    await waitFor(async () => (await enabled("backward")) && !(await enabled("forward")), "now on top");
    await click(tool("flip-h"));
    await waitFor(async () => (await nodeBy((n) => n.id === a.id)).styles.scale === "-1 1", "flipped horizontally");
    assert.equal(await ui.evalJs(`Boolean(document.querySelector('#top-tools [data-top-tool="insert"]'))`), false, "Insert tool removed from selection pill (single home in #rail)");
    await click('#rail [data-tool="rect"]');
    await waitFor(() => ui.evalJs(`window.weft.tool === "rect"`), "rectangle tool picked from left rail");
    await ui.evalJs(`(window.weft.setTool("select"), true)`);
    await fetch(`${B}/api/nodes/${a.id}`, { method: "DELETE" });
    await fetch(`${B}/api/nodes/${b.id}`, { method: "DELETE" });
  });

  await t.test("right-click menus: a layer on the canvas or in Layers, empty canvas and a page", async () => {
    const post = async (body) => (await fetch(`${B}/api/nodes`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body) })).json();
    const a = await post({ parentId: board, name: "Menu back", tag: "div", styles: { width: 40, height: 40, backgroundColor: "#f00" } });
    const b = await post({ parentId: board, name: "Menu front", tag: "div", styles: { width: 40, height: 40, backgroundColor: "#00f" } });
    await settle();
    const rightClick = (sel) => ui.evalJs(`(() => { const el = document.querySelector(${JSON.stringify(sel)}); const r = el.getBoundingClientRect(); el.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: r.left + 3, clientY: r.top + 3, button: 2 })); return true; })()`);
    const items = () => ui.evalJs(`JSON.stringify([...document.querySelectorAll(".ctx-menu [data-menu]")].map((e) => e.dataset.menu))`).then(JSON.parse);
    const choose = (act) => ui.evalJs(`(document.querySelector('.ctx-menu [data-menu="${act}"]').click(), true)`);
    const order = async () => (await state()).nodes[board].children.filter((id) => id === a.id || id === b.id);
    // On the canvas: the layer under the pointer is selected, and its menu has the layer actions.
    await rightClick(`#world [data-node-id="${a.id}"]`);
    await waitFor(async () => (await uiSel()) === a.id && (await items()).includes("front"), "layer menu on the canvas");
    for (const act of ["copy", "duplicate", "rename", "delete", "front", "flip-h", "zoom-selection", "comment"]) assert.ok((await items()).includes(act), `layer menu has ${act}`);
    await choose("front");
    await waitFor(async () => JSON.stringify(await order()) === JSON.stringify([b.id, a.id]), "brought to front");
    await waitFor(() => ui.evalJs(`!document.querySelector(".ctx-menu")`), "menu closes after a pick");
    // In the Layers panel: Delete, then undo.
    await rightClick(`#layers .row[data-id="${b.id}"]`);
    await waitFor(async () => (await uiSel()) === b.id && (await items()).includes("delete"), "layer menu in Layers");
    await choose("delete");
    await waitFor(async () => !(await state()).nodes[b.id], "deleted from the menu");
    await ui.key("z", 2);
    await waitFor(async () => Boolean((await state()).nodes[b.id]), "undo brings it back");
    // Escape closes without running anything.
    await rightClick(`#layers .row[data-id="${a.id}"]`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector(".ctx-menu"))`), "menu open");
    await ui.evalJs(`(document.querySelector(".ctx-menu").dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })), true)`);
    await waitFor(() => ui.evalJs(`!document.querySelector(".ctx-menu")`), "Escape closes it");
    // Empty canvas: nothing selected, and the canvas items.
    await ui.evalJs(`(document.getElementById("stage").dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 300, clientY: 300, button: 2 })), true)`);
    await waitFor(async () => (await uiSel()) == null && (await items()).includes("zoom-fit") && (await items()).includes("select-all"), "canvas menu");
    await ui.evalJs(`(document.querySelector(".ctx-menu").dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })), true)`);
    // A page: its own items.
    await rightClick("#pages .page-row");
    await waitFor(async () => JSON.stringify(await items()) === JSON.stringify(["open", "rename", "delete"]), "page menu");
    await choose("rename");
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector("#pages .page-row input"))`), "page rename field");
    await ui.evalJs(`(document.querySelector("#pages .page-row input").dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })), true)`);
    await fetch(`${B}/api/nodes/${a.id}`, { method: "DELETE" });
    await fetch(`${B}/api/nodes/${b.id}`, { method: "DELETE" });
  });

  await t.test("components: create one from a layer, insert an instance, detach it, delete the component", async () => {
    const post = async (body) => (await fetch(`${B}/api/nodes`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body) })).json();
    const badge = await post({ parentId: board, name: "Promo badge", tag: "div", styles: { width: 80, height: 24, backgroundColor: "#7c3aed" } });
    await post({ parentId: badge.id, name: "Badge label", tag: "span", text: "New" });
    await settle();
    await pick(badge.id);
    await ui.evalJs(`(window.prompt = () => "Badge", window.confirm = () => true, document.querySelector('[data-left-tab="components"]').click(), true)`);
    await waitFor(() => ui.evalJs(`!document.getElementById("components").hidden && document.getElementById("layers-pane").hidden`), "Components tab shown");
    assert.ok(await ui.evalJs(`Boolean(document.querySelector("#components .layers-empty-card"))`), "empty state before any component");
    await waitFor(() => ui.evalJs(`!document.querySelector("[data-comp-create]").disabled`), "Create is enabled for the selected layer");
    await ui.evalJs(`(document.querySelector("[data-comp-create]").click(), true)`);
    await waitFor(async () => (await state()).components?.Badge && (await state()).nodes[badge.id].componentId === "Badge", "component created from the layer");
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#components [data-component="Badge"]'))`), "listed in the Components tab");
    assert.ok(await ui.evalJs(`Boolean(document.querySelector('#layers .row.instance[data-id="${badge.id}"]'))`), "marked as an instance in Layers");
    // Insert: a new instance in the selected layer's artboard, selected.
    await ui.evalJs(`(document.querySelector('[data-comp-insert="Badge"]').click(), true)`);
    let copy = "";
    await waitFor(async () => {
      copy = (await uiSel()) || "";
      const n = (await state()).nodes[copy];
      return copy !== badge.id && n?.componentId === "Badge" && n.parentId === board;
    }, "instance inserted into the artboard and selected");
    await waitFor(() => ui.evalJs(`/2 instances/.test(document.querySelector('#components [data-component="Badge"] .sub').textContent)`), "instance count");
    // Detach from the inspector: the copy becomes plain layers, the component stays.
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector("[data-comp-detach]"))`), "inspector shows the instance");
    await ui.evalJs(`(document.querySelector("[data-comp-detach]").click(), true)`);
    await waitFor(async () => !(await state()).nodes[copy].componentId && (await state()).components?.Badge, "detached; component kept");
    // The canvas menu offers Detach on an instance, not Create component.
    await ui.evalJs(`(() => { const el = document.querySelector('#world [data-node-id="${badge.id}"]'); const r = el.getBoundingClientRect(); el.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: r.left + 3, clientY: r.top + 3, button: 2 })); return true; })()`);
    const items = () => ui.evalJs(`JSON.stringify([...document.querySelectorAll(".ctx-menu [data-menu]")].map((e) => e.dataset.menu))`).then(JSON.parse);
    await waitFor(async () => (await items()).includes("detach") && !(await items()).includes("make-component"), "instance menu");
    await ui.evalJs(`(document.querySelector(".ctx-menu").dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })), true)`);
    // Delete the component from its menu: the remaining instance stays as plain layers.
    await ui.evalJs(`(document.querySelector('[data-comp-more="Badge"]').click(), true)`);
    await waitFor(async () => (await items()).includes("delete"), "component menu");
    await ui.evalJs(`(document.querySelector('.ctx-menu [data-menu="delete"]').click(), true)`);
    await waitFor(async () => !(await state()).components?.Badge && !(await state()).nodes[badge.id].componentId, "component deleted, instance detached");
    await ui.evalJs(`(document.querySelector('[data-left-tab="layers"]').click(), true)`);
    await waitFor(() => ui.evalJs(`!document.getElementById("layers-pane").hidden`), "back to Layers");
    await fetch(`${B}/api/nodes/${badge.id}`, { method: "DELETE" });
    await fetch(`${B}/api/nodes/${copy}`, { method: "DELETE" });
  });

  await t.test("design system: icons, design tokens in and out, styles from a project, history search", async () => {
    await ui.evalJs(`(window.weft.select(null), true)`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#inspector [data-section="page-icons"]'))`), "page panel");
    // Icons: add an .svg file, then click its tile to place it in the page's first artboard.
    const svgPath = path.join(srv.dataDir, "Arrow Right.svg");
    await fs.writeFile(svgPath, `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M5 12h14M13 6l6 6-6 6"/></svg>`);
    const setFile = async (sel, file) => {
      const { root } = await ui.send("DOM.getDocument", { depth: -1, pierce: true });
      const { nodeId } = await ui.send("DOM.querySelector", { nodeId: root.nodeId, selector: sel });
      await ui.send("DOM.setFileInputFiles", { nodeId, files: [file] });
      await ui.evalJs(`document.querySelector(${JSON.stringify(sel)}).dispatchEvent(new Event("change", { bubbles: true }))`);
    };
    await setFile("#icon-file", svgPath);
    await waitFor(async () => Boolean((await state()).icons?.["arrow-right"]), "icon registered from the file");
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('[data-icon="arrow-right"] svg path'))`), "icon tile with its preview");
    await ui.evalJs(`(document.querySelector('[data-icon="arrow-right"]').click(), true)`);
    let placed = "";
    await waitFor(async () => {
      placed = (await uiSel()) || "";
      const n = (await state()).nodes[placed];
      return n?.tag === "svg" && n.parentId === board && n.children.length === 1;
    }, "icon placed in the artboard and selected");
    await ui.evalJs(`(window.weft.select(null), true)`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#inspector [data-section="page-icons"]'))`), "page panel again");
    assert.equal(await ui.evalJs(`document.querySelector('#inspector [data-section="page-styles"]')`), null, "duplicate Styles section removed from right page panel");
    // Design tokens & import from project live in left Theme tab.
    await ui.evalJs(`document.querySelector('[data-left-mode="theme"]').click()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#left-theme-pane .theme-io-toggle'))`), "Theme panel Import/Export toggle");
    await ui.evalJs(`document.querySelector('#left-theme-pane .theme-io-toggle').click()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#left-theme-pane [data-ds="export-tokens"]'))`), "export tokens button visible");
    await ui.evalJs(`(document.querySelector('#left-theme-pane [data-ds="export-tokens"]').click(), true)`);
    await waitFor(() => ui.downloads.some((f) => f.endsWith(".tokens.json")), "tokens file downloaded");
    const tokPath = path.join(srv.dataDir, "brand.tokens.json");
    await fs.writeFile(tokPath, JSON.stringify({ color: { brand: { $value: "#123456", $type: "color" } } }));
    await setFile("#tokens-file", tokPath);
    await waitFor(async () => Object.values((await state()).rootCss.vars).includes("#123456"), "token imported as a variable");
    // From project…: a menu of the other projects (importing itself is covered by the server's tests).
    await ui.evalJs(`(document.querySelector('#left-theme-pane [data-ds="import-project"]').click(), true)`);
    await waitFor(() => ui.evalJs(`document.querySelectorAll(".ctx-menu [data-menu]").length > 0`), "project menu");
    await ui.evalJs(`(document.querySelector(".ctx-menu").dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })), true)`);
    await ui.evalJs(`document.querySelector('[data-left-mode="design"]').click()`);
    // History search: words narrow the steps; no match says so.
    await ui.evalJs(`(document.querySelector('[data-tab="history"]').click(), true)`);
    await waitFor(() => ui.evalJs(`Boolean(document.getElementById("hist-search"))`), "history search box");
    const search = (q) => ui.evalJs(`(() => { const i = document.getElementById("hist-search"); i.value = ${JSON.stringify(q)}; i.dispatchEvent(new Event("input", { bubbles: true })); return true; })()`);
    const steps = () => ui.evalJs(`JSON.stringify([...document.querySelectorAll(".hist-step .hist-lbl")].map((e) => (e.querySelector(".hist-target") || e).textContent.trim()))`).then(JSON.parse);
    const all = await steps();
    const want = all.find((l) => l && all.filter((x) => x === l).length < all.length) || all[0];
    await search(want.toLowerCase());
    await waitFor(async () => { const got = await steps(); return got.length > 0 && got.length <= all.length && got.every((l) => l.toLowerCase().includes(want.toLowerCase())); }, `only steps matching "${want}"`);
    await search("zzzz-nothing");
    await waitFor(() => ui.evalJs(`/No steps match your search/.test(document.querySelector(".hist-empty")?.textContent || "")`), "no matches");
    await search("");
    await waitFor(() => ui.evalJs(`document.querySelectorAll(".hist-step").length > 2`), "all steps again");
    await ui.evalJs(`(document.querySelector('[data-tab="design"]').click(), true)`);
    await fetch(`${B}/api/nodes/${placed}`, { method: "DELETE" });
    await fetch(`${B}/api/icons/arrow-right`, { method: "DELETE" });
  });

  await t.test("root CSS: the page editor defines variables, classes, states, breakpoints and nesting for the canvas", async () => {
    const post = async (body) => (await fetch(`${B}/api/nodes`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body) })).json();
    const tile = await post({ parentId: board, name: "Tile", tag: "div", styles: { width: 120, height: 60, borderRadius: 6 } });
    const tileText = await post({ parentId: tile.id, name: "Tile label", tag: "span", text: "Tile" });
    const node = async () => (await state()).nodes[tile.id];
    const root = async () => (await state()).rootCss;
    const rule = async (selector: string, media?: string) => (await root()).rules.find((r) => r.selector === selector && (r.media || "") === (media || ""));
    const cs = (id, prop) => ui.evalJs(`(() => { const el = document.querySelector('#world [data-node-id="${id}"]'); return el ? getComputedStyle(el).${prop} : null; })()`);
    const ensureThemeRawOpen = async () => {
      await ui.evalJs(`document.querySelector('[data-left-mode="theme"]').click()`);
      await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#left-theme-pane .theme-io-toggle'))`), "Theme tab open");
      await ui.evalJs(`if (!document.querySelector('#left-theme-pane .link-toggle')) document.querySelector('#left-theme-pane .theme-io-toggle').click()`);
      await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#left-theme-pane .link-toggle'))`), "Theme Import/Export expanded");
      await ui.evalJs(`if (!document.getElementById("theme-root-css")) document.querySelector('#left-theme-pane .link-toggle').click()`);
      await waitFor(() => ui.evalJs(`Boolean(document.getElementById("theme-root-css"))`), "Theme raw CSS editor open");
    };
    const applyRoot = (css) => ui.evalJs(`(() => { const ta = document.getElementById("theme-root-css"); ta.value = ${JSON.stringify(css)}; document.querySelector('#left-theme-pane [data-action="apply-theme-css"]').click(); return true; })()`);
    const css1 = `:root {
  --brand: #0000ff;
  --pad: 10px;
}

.tile {
  background-color: var(--brand);
  padding: var(--pad);
  &:hover {
    background-color: #000000;
  }
  & .tile-label {
    color: #ff0000;
  }
  @media (max-width: 395px) {
    padding: 2px;
  }
}

.tile-label {
  font-size: 13px;
}`;

    await ensureThemeRawOpen();
    await applyRoot(css1);
    await waitFor(async () => (await root()).vars["--brand"] === "#0000ff" && (await rule(".tile:hover"))?.styles.backgroundColor === "#000000", "root CSS saved");
    await waitFor(() => ui.evalJs(`document.querySelector("#left-theme-pane .theme-total")?.textContent.includes("4 tokens")`), "ThemePanel counts shown");
    assert.equal(await ui.evalJs(`document.getElementById("theme-root-css").value`), css1, "the editor shows the nested text exactly as written");
    assert.equal(await ui.evalJs(`document.querySelector('#left-theme-pane .theme-row[data-theme-var="--brand"] .theme-sw').style.background`), "rgb(0, 0, 255)", "colour variables get a swatch");

    // Add the shared classes to layers from their inspector.
    const addClass = async (id, name) => {
      await pick(id);
      await waitFor(() => ui.evalJs(`Boolean(document.querySelector("#inspector [data-class-add] option[value='${name}']"))`), `class picker offers .${name}`);
      await ui.evalJs(`(() => { const s = document.querySelector("#inspector [data-class-add]"); s.value = ${JSON.stringify(name)}; s.dispatchEvent(new Event("change", { bubbles: true })); })()`);
    };
    await addClass(tile.id, "tile");
    await waitFor(async () => JSON.stringify((await node()).classes) === '["tile"]', "class added");
    await addClass(tileText.id, "tile-label");
    await waitFor(async () => JSON.stringify((await state()).nodes[tileText.id].classes) === '["tile-label"]', "nested-rule class added");
    await waitFor(async () => (await cs(tile.id, "paddingTop")) === "10px", "class styles render on the canvas");
    assert.equal(await cs(tile.id, "backgroundColor"), "rgb(0, 0, 255)", "variables resolve on the canvas");
    assert.equal(await cs(tile.id, "borderTopLeftRadius"), "6px", "the layer's own styles still apply");
    assert.equal(await cs(tileText.id, "color"), "rgb(255, 0, 0)", "nested rule applies");
    assert.equal(await cs(tileText.id, "fontSize"), "13px");
    assert.match(await ui.evalJs(`document.querySelector("#inspector .class-chip").title`), /font-size: 13px/);
    assert.equal(await ui.evalJs(`document.querySelector('#world [data-node-id="${tile.id}"]').classList.contains("wc-tile")`), true, "canvas classes are prefixed");

    // :hover is real on the canvas.
    await ui.evalJs("select(null)");
    await settle();
    const r = await nodeRect(tile.id);
    await ui.move(r.x + 4, r.y + 4);
    await waitFor(async () => (await cs(tile.id, "backgroundColor")) === "rgb(0, 0, 0)", ":hover applies on the canvas");
    await ui.move(5, 5);
    await waitFor(async () => (await cs(tile.id, "backgroundColor")) === "rgb(0, 0, 255)", "hover ends");

    // Width @media follows the artboard, not the editor window: the 390px artboard gets the mobile padding, the 400px one doesn't.
    const phone = await post({ parentId: (await state()).rootId, name: "Phone", tag: "div", styles: { left: 4000, top: 0, width: 390, height: 200 } });
    const phoneTile = await post({ parentId: phone.id, name: "Phone tile", tag: "div", classes: ["tile"] });
    await waitFor(async () => (await cs(phoneTile.id, "paddingTop")) === "2px", "breakpoint applies inside the 390px artboard");
    assert.equal(await cs(tile.id, "paddingTop"), "10px", "but not inside the wider artboard");

    // Canvas viewport preset toggle previews the 400px artboard at 390px without mutating saved styles.
    const savedBoardWidth = (await state()).nodes[board].styles.width;
    await pick(board);
    await ui.evalJs(`(() => { const el = document.querySelector('#inspector select[data-preview-width]'); el.value = "390"; el.dispatchEvent(new Event("change", { bubbles: true })); return true; })()`);
    await waitFor(async () => (await cs(tile.id, "paddingTop")) === "2px", "previewing at 390px triggers the @media breakpoint");
    await waitFor(() => ui.evalJs(`document.querySelector('#labels .ab-label[data-id="${board}"] .ab-vp-on')?.textContent.includes("@390")`), "the label says it is previewed");
    assert.equal((await state()).nodes[board].styles.width, savedBoardWidth, "viewport preview does not mutate saved width");
    await ui.evalJs(`document.querySelector('#labels .ab-label[data-id="${board}"] .ab-vp-on').click()`);
    await waitFor(async () => (await cs(tile.id, "paddingTop")) === "10px", "the label's pill ends the preview");
    await waitFor(() => ui.evalJs(`document.querySelector('#inspector select[data-preview-width]').value === ""`), "back to Actual");
    await ui.evalJs("select(null)");

    // Editing one variable restyles the layers.
    await ensureThemeRawOpen();
    await applyRoot(css1.replace("--pad: 10px", "--pad: 14px").replace("#0000ff", "#00aa00"));
    await waitFor(async () => (await cs(tile.id, "paddingTop")) === "14px" && (await cs(tile.id, "backgroundColor")) === "rgb(0, 170, 0)", "variable change restyles the layer");

    // A parse error is reported and nothing changes.
    const v = (await state()).version;
    await applyRoot(".tile { #bad { color: red; } }");
    await waitFor(() => ui.evalJs(`document.getElementById("toast").textContent.includes("ids and attribute selectors")`), "error toast");
    assert.equal((await state()).version, v);

    // Make a class from a layer's own styles: the styles move into the root CSS, placement stays on the layer.
    await pick(tile.id);
    await ui.evalJs(`window.prompt = () => "tile-base"`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#inspector [data-action="make-class"]:not([disabled])'))`), "make class enabled");
    await ui.evalJs(`document.querySelector('#inspector [data-action="make-class"]').click()`);
    await waitFor(async () => JSON.stringify((await node()).classes) === '["tile","tile-base"]', "new class applied");
    assert.deepEqual((await rule(".tile-base")).styles, { width: "120px", height: "60px", borderRadius: "6px" });
    assert.deepEqual(Object.keys((await node()).styles), [], "the layer no longer repeats those styles");
    await waitFor(async () => (await cs(tile.id, "width")) === "120px" && (await cs(tile.id, "borderTopLeftRadius")) === "6px", "looks the same after moving styles to the class");

    // Remove a class from the layer with its chip.
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#inspector [data-action="remove-class"][data-class="tile"]'))`), "chip");
    await ui.evalJs(`document.querySelector('#inspector [data-action="remove-class"][data-class="tile"]').click()`);
    await waitFor(async () => JSON.stringify((await node()).classes) === '["tile-base"]', "class removed from layer");

    // Deleting a class that layers use asks first, then takes it off them.
    await ensureThemeRawOpen();
    await ui.evalJs(`window.__asked = ""; window.confirm = (m) => { window.__asked = m; return false; }`);
    await applyRoot(":root { --brand: #00aa00; } .tile { color: red; }");
    await waitFor(() => ui.evalJs("window.__asked"), "confirm shown");
    assert.match(await ui.evalJs("window.__asked"), /\.tile-base \(1 layer\)/);
    assert.ok(await rule(".tile-base"), "cancelling keeps the class");
    await ui.evalJs(`window.confirm = () => true`);
    await applyRoot("");
    await waitFor(async () => !Object.keys((await root()).vars).length && !(await root()).rules.length && !(await node()).classes, "root CSS cleared and classes taken off the layers");
    await ui.evalJs(`document.querySelector('[data-left-mode="design"]').click()`);
    for (const id of [tile.id, phone.id]) await fetch(`${B}/api/nodes/${id}`, { method: "DELETE" });
    await synced();
  });

  await t.test("preview: selecting a screen offers Preview in the top bar and header, opening a live page in a new tab", async () => {
    await ui.evalJs(`window.__opened = []; window.open = (url, target) => { window.__opened.push([url, target]); return {}; }`);
    await pick(board);
    await waitFor(() => ui.evalJs(`!document.getElementById("top-preview-btn").disabled && Boolean(document.querySelector('#right-head [data-action="preview"]'))`), "Preview in the top bar and header for a screen");
    await ui.evalJs(`document.getElementById("top-preview-btn").click()`);
    assert.deepEqual(await ui.evalJs("window.__opened"), [[`/preview/${board}?project=${await ui.evalJs("S.id")}`, "_blank"]]);
    await waitFor(() => ui.evalJs(`document.getElementById("toast").textContent.startsWith("Previewing")`), "toast");

    // Inside a screen: Shift+P and the inspector header preview the screen.
    await pick(rectId);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#right-head [data-action="preview"]'))`), "header Preview on a layer");
    await ui.evalJs(`document.querySelector('#right-head [data-action="preview"]').click()`);
    await ui.evalJs("document.activeElement.blur()");
    await ui.key("p", 8);
    const previewUrl = `/preview/${board}?project=${await ui.evalJs("S.id")}`;
    assert.deepEqual((await ui.evalJs("window.__opened")).slice(1), [[previewUrl, "_blank"], [previewUrl, "_blank"]]);

    // A blocked pop-up is explained.
    await ui.evalJs(`window.open = () => null`);
    await ui.key("p", 8);
    await waitFor(() => ui.evalJs(`document.getElementById("toast").textContent.includes("blocked the preview tab")`), "pop-up blocked message");

    // The preview page itself: the screen at its width, live-reloading when the screen changes.
    await ui.evalJs(`(() => { const f = document.createElement("iframe"); f.id = "__pv"; f.style.cssText = "position:fixed;left:0;top:0;width:900px;height:700px;opacity:0;pointer-events:none"; f.src = "/preview/${board}"; document.body.append(f); })()`);
    const inner = (expr) => ui.evalJs(`(() => { try { const d = document.getElementById("__pv").contentDocument.getElementById("frame").contentDocument; return ${expr}; } catch { return null; } })()`);
    await waitFor(() => inner(`Boolean(d.querySelector('[data-layer="${rectId}"]'))`), "preview frame shows the screen");
    await waitFor(() => ui.evalJs(`document.getElementById("__pv").contentDocument.getElementById("live").textContent.includes("Live")`), "preview is live");
    const boardWidth = (await nodeBy((n) => n.id === board)).styles.width;
    assert.equal(await ui.evalJs(`document.getElementById("__pv").contentDocument.getElementById("frame").offsetWidth + "px"`), boardWidth);
    const label = await nodeBy((n) => n.parentId === board && n.tag === "p");
    await fetch(`${B}/api/nodes/${label.id}`, { method: "PATCH", headers: { "content-type": "application/json" }, body: JSON.stringify({ text: "Live preview text" }) });
    await waitFor(() => inner(`d.body.textContent.includes("Live preview text")`), "preview reloads after an edit");
    await ui.evalJs(`document.getElementById("__pv").contentDocument.getElementById("w-fill").click()`);
    // Fills the preview window's content area (a vertical scrollbar may take a few pixels).
    await waitFor(() => ui.evalJs(`(() => { const d = document.getElementById("__pv").contentDocument; return d.getElementById("frame").offsetWidth === d.getElementById("main").clientWidth && d.getElementById("frame").offsetWidth > 850; })()`), "Fill window stretches the frame");
    await waitFor(() => inner(`d.querySelector('[data-layer="${board}"]').offsetWidth === d.documentElement.clientWidth`), "the screen fills the frame");
    await fetch(`${B}/api/nodes/${label.id}`, { method: "PATCH", headers: { "content-type": "application/json" }, body: JSON.stringify({ text: label.text }) });
    await ui.evalJs(`document.getElementById("__pv").remove(); delete window.open; window.__opened = null`);
    await synced();
  });

  await t.test("text inspector: font size, weight, alignment and text area", async () => {
    await ui.evalJs(`select(${JSON.stringify(textId)})`);
    const st = async () => (await nodeBy((n) => n.id === textId));
    assert.equal(await ui.evalJs(`Boolean(document.querySelector('#inspector [data-section="node-text"]'))`), false, "duplicate node-text section removed");
    await ui.evalJs(`(() => { const el = document.querySelector('#inspector input[data-style="fontSize"]'); el.value = "28"; el.dispatchEvent(new Event("change", { bubbles: true })); })()`);
    await waitFor(async () => (await st()).styles.fontSize === "28px", "font size");
    await ui.evalJs(`(() => { const el = document.querySelector('#inspector select[data-style="fontWeight"]'); el.value = "700"; el.dispatchEvent(new Event("change", { bubbles: true })); })()`);
    await waitFor(async () => (await st()).styles.fontWeight === "700", "weight");
    await ui.evalJs(`document.querySelector('#inspector [data-action="textAlign"][data-v="center"]').click()`);
    await waitFor(async () => (await st()).styles.textAlign === "center", "align");
    await ui.evalJs(`document.querySelector('#inspector [data-typo-content-toggle]').click()`);
    await waitFor(() => ui.evalJs(`document.querySelector('#inspector .typo-content-wrap')?.classList.contains('is-open')`), "Content editor expands");
    await ui.evalJs(`(() => { const el = document.querySelector('#inspector textarea[data-field="text"]'); el.value = "Edited in inspector"; el.dispatchEvent(new Event("change", { bubbles: true })); })()`);
    await waitFor(async () => (await st()).text === "Edited in inspector", "text area");
    await ui.evalJs(`(() => { const el = document.querySelector('#inspector input[data-style="fontFamily"]'); el.value = "Geist Mono"; el.dispatchEvent(new Event("change", { bubbles: true })); })()`);
    await waitFor(async () => (await st()).styles.fontFamily === "'Geist Mono', ui-monospace, monospace", "font family stack");

    // Text Fill (Solid -> color; Gradient -> backgroundClip: text) & collapsible + Underline / Stroke / Text Shadow.
    await ui.evalJs(`(() => {
      const add = document.querySelector('#inspector [data-fx-text-fill] [data-fx-add="text-fill"]');
      if (add) add.click();
      const inp = document.querySelector('#inspector [data-fx-text-fill] .fx-color-fld input[data-mono]');
      if (inp) { inp.value = "#111111"; inp.dispatchEvent(new Event("change", { bubbles: true })); }
    })()`);
    await waitFor(async () => (await st()).styles.color === "#111111", "text solid fill writes color");
    await ui.evalJs(`document.querySelector('#inspector [data-fx-text-fill] [data-fx-mode="gradient"]').click()`);
    await waitFor(async () => (await st()).styles.backgroundClip === "text" && (await st()).styles.color === "transparent", "text gradient fill sets backgroundClip: text");
    await ui.evalJs(`document.querySelector('#inspector [data-fx-text-fill] [data-fx-mode="solid"]').click()`);
    await waitFor(async () => (await st()).styles.color === "#111111" && !(await st()).styles.backgroundClip, "converting back to solid restores color and clears backgroundClip");

    // Underline + Stroke + Text shadow subsections + eye toggles + remove.
    await ui.evalJs(`document.querySelector('#inspector [data-typo-add="underline"]').click()`);
    await waitFor(async () => (await st()).styles.textDecorationLine === "underline", "underline added");
    await ui.evalJs(`document.querySelector('#inspector [data-typo-sub="underline"] [data-fx-toggle]').click()`);
    await waitFor(async () => !(await st()).styles.textDecorationLine && Boolean((await st()).attrs?.["data-weft-hidden-textfx"]), "underline hidden via eye toggle");
    await ui.evalJs(`document.querySelector('#inspector [data-typo-sub="underline"] [data-fx-toggle]').click()`);
    await waitFor(async () => (await st()).styles.textDecorationLine === "underline", "underline restored");
    await ui.evalJs(`document.querySelector('#inspector [data-typo-remove="underline"]').click()`);
    await waitFor(async () => !(await st()).styles.textDecorationLine, "underline removed");

    await ui.evalJs(`document.querySelector('#inspector [data-typo-add="stroke"]').click()`);
    await waitFor(async () => (await st()).styles.WebkitTextStrokeWidth === "1px" && (await st()).styles.paintOrder === "stroke fill", "stroke added with paintOrder: stroke fill");
    await ui.evalJs(`document.querySelector('#inspector [data-typo-remove="stroke"]').click()`);
    await waitFor(async () => !(await st()).styles.WebkitTextStrokeWidth, "stroke removed");

    await ui.evalJs(`document.querySelector('#inspector [data-typo-add="text-shadow"]').click()`);
    await waitFor(async () => String((await st()).styles.textShadow || "").includes("2px 4px"), "text shadow added");
    await ui.evalJs(`document.querySelector('#inspector [data-typo-remove="text-shadow"]').click()`);
    await waitFor(async () => !(await st()).styles.textShadow, "text shadow removed");
  });

  await t.test("rich typography popovers: Fonts, Styles|Variable, Formatting, and OpenType Features", async () => {
    await ui.evalJs(`select(${JSON.stringify(textId)})`);
    const st = async () => (await nodeBy((n) => n.id === textId));

    // Letter spacing percentage converts cleanly to em CSS.
    await ui.evalJs(`(() => { const el = document.querySelector('#inspector input[data-style="letterSpacing"]'); el.value = "5%"; el.dispatchEvent(new Event("change", { bubbles: true })); })()`);
    await waitFor(async () => (await st()).styles.letterSpacing === "0.05em", "letterSpacing 5% -> 0.05em");

    // 1. Fonts popover: catalog loads without noisy source badges, search filters, favorite toggles, clicking Google font selects & adds it.
    await ui.evalJs(`document.querySelector('#inspector [data-typo-pop="fonts"]').click()`);
    await waitFor(() => ui.evalJs(`document.querySelectorAll('.typo-pop .typo-font-row').length > 0`), "Fonts popover rows");
    assert.equal(await ui.evalJs(`document.querySelectorAll('.typo-pop .typo-font-src').length`), 0, "Fonts rows omit noisy source badges");
    await ui.evalJs(`(() => { const inp = document.querySelector('.typo-pop .typo-search-fld input'); inp.value = "Inter"; inp.dispatchEvent(new Event("input", { bubbles: true })); })()`);
    await waitFor(() => ui.evalJs(`[...document.querySelectorAll('.typo-pop .typo-font-sample')].some((e) => e.textContent === "Inter")`), "search Inter");
    await ui.evalJs(`[...document.querySelectorAll('.typo-pop .typo-font-row')].find((r) => r.querySelector('.typo-font-sample')?.textContent === "Inter").querySelector('.typo-star').click()`);
    await waitFor(() => ui.evalJs(`document.querySelector('.typo-pop .typo-tab-n')?.textContent === "1"`), "favorite count = 1");
    await ui.evalJs(`[...document.querySelectorAll('.typo-pop .typo-font-row')].find((r) => r.querySelector('.typo-font-sample')?.textContent === "Inter").querySelector('.typo-font-pick').click()`);
    await waitFor(async () => (await st()).styles.fontFamily?.startsWith("'Inter'"), "picked Inter font family");

    // 1b. Fonts -> Tokens tab: create token from Inter, resolve axes/styles through var(--font-display), then unlink and re-bind.
    await ui.evalJs(`[...document.querySelectorAll('.typo-pop .typo-tabs button')].find((b) => b.textContent.includes("Tokens")).click()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('.typo-pop [data-typo-new-font-token]'))`), "Fonts Tokens tab opened");
    await ui.evalJs(`(() => { const inp = document.querySelector('.typo-pop input[aria-label="New font token name"]'); inp.value = "font-display"; inp.dispatchEvent(new Event("input", { bubbles: true })); document.querySelector('.typo-pop [data-typo-new-font-token]').click(); })()`);
    await waitFor(async () => (await st()).styles.fontFamily === "var(--font-display)", "font token created and bound");
    await waitFor(() => ui.evalJs(`document.querySelector('#inspector [data-typo-pop="fonts"] .typo-tok-pill')?.textContent?.trim() === "font-display"`), "font token pill displayed");
    await ui.evalJs(`document.querySelector('#inspector [data-typo-unlink="fontFamily"]').click()`);
    await waitFor(async () => String((await st()).styles.fontFamily || "").startsWith("'Inter'"), "font token unlinked to Inter stack");
    await ui.key("Escape");
    await waitFor(() => ui.evalJs(`!document.querySelector('.typo-pop')`), "Escape closes Fonts popover");
    await ui.evalJs(`document.querySelector('#inspector [data-typo-pop="fonts"]').click()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('.typo-pop'))`), "Fonts popover reopens");
    await ui.evalJs(`[...document.querySelectorAll('.typo-pop .typo-tabs button')].find((b) => b.textContent.includes("Tokens")).click()`);
    await waitFor(() => ui.evalJs(`[...document.querySelectorAll('.typo-pop .typo-tok-name')].some((e) => e.textContent === "font-display")`), "font-display token listed");
    await ui.evalJs(`[...document.querySelectorAll('.typo-pop .typo-tok-row')].find((r) => r.querySelector('.typo-tok-name')?.textContent === "font-display").click()`);
    await waitFor(async () => (await st()).styles.fontFamily === "var(--font-display)", "re-bound font-display token");

    // 2. Styles | Variable | Tokens popover: Variable resolves Inter axes through var(--font-display), plus Styles & Weight tokens.
    await ui.evalJs(`document.querySelector('#inspector [data-typo-pop="styles"]').click()`);
    await waitFor(() => ui.evalJs(`document.querySelectorAll('.typo-pop .typo-style-row').length > 2`), "Styles list");
    await ui.evalJs(`[...document.querySelectorAll('.typo-pop .typo-tabs button')].find((b) => b.textContent.includes("Variable")).click()`);
    await waitFor(() => ui.evalJs(`document.querySelectorAll('.typo-pop .typo-var-samples span').length >= 2 && Boolean(document.querySelector('#typo-ax-wght'))`), "Variable R R R preview & axes resolved through var(--font-display)");
    await ui.evalJs(`(() => { const r = document.querySelector('.typo-pop .typo-axis-ctrl input[type="range"]'); r.value = "550"; r.dispatchEvent(new Event("input", { bubbles: true })); })()`);
    await waitFor(async () => (await st()).styles.fontWeight === "550" && String((await st()).styles.fontVariationSettings || "").includes("'wght' 550"), "variable weight slider updated");
    await ui.evalJs(`(() => { const cb = document.querySelector('.typo-pop .typo-opsz-check input'); cb.checked = false; cb.dispatchEvent(new Event("change", { bubbles: true })); })()`);
    await waitFor(async () => (await st()).styles.fontOpticalSizing === "none" && String((await st()).styles.fontVariationSettings || "").includes("'opsz'"), "manual optical size");

    // 2b. Styles -> Tokens tab: create weight token, verify pill + unlink.
    await ui.evalJs(`[...document.querySelectorAll('.typo-pop .typo-tabs button')].find((b) => b.textContent.includes("Tokens")).click()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('.typo-pop [data-typo-new-weight-token]'))`), "Styles Tokens tab opened");
    await ui.evalJs(`(() => { const inp = document.querySelector('.typo-pop input[aria-label="New weight token name"]'); inp.value = "weight-heavy"; inp.dispatchEvent(new Event("input", { bubbles: true })); document.querySelector('.typo-pop [data-typo-new-weight-token]').click(); })()`);
    await waitFor(async () => (await st()).styles.fontWeight === "var(--weight-heavy)", "weight token created and bound");
    await waitFor(() => ui.evalJs(`document.querySelector('#inspector [data-typo-pop="styles"] .typo-tok-pill')?.textContent?.trim() === "weight-heavy"`), "weight token pill displayed");
    await ui.evalJs(`document.querySelector('#inspector [data-typo-unlink="fontWeight"]').click()`);
    await waitFor(async () => (await st()).styles.fontWeight === "550", "weight token unlinked to 550");

    // 3. Formatting popover: justify, case, wrap, keep-all, truncation max lines.
    await ui.evalJs(`document.querySelector('#inspector [data-typo-pop="formatting"]').click()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('.typo-pop .typo-fmt-rows'))`), "Formatting popover");
    await ui.evalJs(`document.querySelector('.typo-pop button[title="Align justify"]').click()`);
    await waitFor(async () => (await st()).styles.textAlign === "justify", "justify align");
    await ui.evalJs(`document.querySelector('.typo-pop button[title="Uppercase"]').click()`);
    await waitFor(async () => (await st()).styles.textTransform === "uppercase", "uppercase");
    await ui.evalJs(`(() => { const s = document.querySelector('.typo-pop .typo-fmt-sel'); s.value = "balance"; s.dispatchEvent(new Event("change", { bubbles: true })); })()`);
    await waitFor(async () => (await st()).styles.textWrap === "balance", "wrap balance");
    await ui.evalJs(`[...document.querySelectorAll('.typo-pop [aria-label="Keep words"] button')].find((b) => b.textContent === "On").click()`);
    await waitFor(async () => (await st()).styles.wordBreak === "keep-all", "keep words");
    await ui.evalJs(`[...document.querySelectorAll('.typo-pop [aria-label="Truncation"] button')].find((b) => b.textContent === "On").click()`);
    await waitFor(() => ui.evalJs(`Boolean(document.getElementById("typo-max-lines"))`), "Max lines input shown");
    await ui.evalJs(`(() => { const el = document.getElementById("typo-max-lines"); el.value = "3"; el.dispatchEvent(new Event("change", { bubbles: true })); })()`);
    await waitFor(async () => (await st()).styles.WebkitLineClamp === "3" && (await st()).styles.textOverflow === "ellipsis", "truncation clamp 3 lines");

    // 4. OpenType Features popover: upload a TTF with GSUB tnum/ss01 ("Open digits"), select it, toggle features.
    const makeRichTTF = () => {
      const enc = (s) => { const b = Buffer.alloc(s.length * 2); for (let i = 0; i < s.length; i++) b.writeUInt16BE(s.charCodeAt(i), i * 2); return b; };
      const fB = enc("FeatureTest"), sB = enc("Regular"), uB = enc("Open digits");
      const str = Buffer.concat([fB, sB, uB]);
      const name = Buffer.alloc(6 + 3 * 12 + str.length);
      name.writeUInt16BE(3, 2); name.writeUInt16BE(6 + 36, 4);
      const rec = (i, id, off, ln) => { const o = 6 + i * 12; name.writeUInt16BE(3, o); name.writeUInt16BE(1, o + 2); name.writeUInt16BE(0x0409, o + 4); name.writeUInt16BE(id, o + 6); name.writeUInt16BE(ln, o + 8); name.writeUInt16BE(off, o + 10); };
      rec(0, 1, 0, fB.length); rec(1, 2, fB.length, sB.length); rec(2, 256, fB.length + sB.length, uB.length);
      str.copy(name, 6 + 36);
      const os2 = Buffer.alloc(64); os2.writeUInt16BE(400, 4);
      const gsub = Buffer.alloc(36);
      gsub.writeUInt16BE(1, 0); gsub.writeUInt16BE(10, 6);
      gsub.writeUInt16BE(2, 10);
      gsub.write("ss01", 12); gsub.writeUInt16BE(14, 16);
      gsub.write("tnum", 18); gsub.writeUInt16BE(22, 22);
      gsub.writeUInt16BE(4, 24); gsub.writeUInt16BE(0, 28); gsub.writeUInt16BE(256, 30);
      const tbls: [string, Buffer][] = [["GSUB", gsub], ["OS/2", os2], ["name", name]];
      const hdr = 12 + tbls.length * 16;
      const out = Buffer.alloc(hdr + tbls.reduce((a, [, d]) => a + d.length, 0));
      out.writeUInt32BE(0x00010000, 0); out.writeUInt16BE(tbls.length, 4);
      let off = hdr;
      tbls.forEach(([tag, d], i) => {
        const dir = 12 + i * 16; out.write(tag, dir); out.writeUInt32BE(off, dir + 8); out.writeUInt32BE(d.length, dir + 12); d.copy(out, off); off += d.length;
      });
      return out;
    };
    const upRes = await fetch(`${B}/api/fonts`, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ fileName: "FeatureTest.ttf", data: makeRichTTF().toString("base64") }),
    });
    assert.equal(upRes.status, 200);
    await waitFor(async () => (await (await fetch(`${B}/api/fonts`)).json()).some((f) => f.family === "FeatureTest"), "FeatureTest uploaded");
    await ui.evalJs(`(() => { const el = document.querySelector('#inspector input[data-style="fontFamily"]'); el.value = "FeatureTest"; el.dispatchEvent(new Event("change", { bubbles: true })); })()`);
    await waitFor(async () => (await st()).styles.fontFamily?.includes("FeatureTest"), "FeatureTest selected");
    await ui.evalJs(`document.querySelector('#inspector [data-typo-pop="features"]').click()`);
    await waitFor(() => ui.evalJs(`[...document.querySelectorAll('.typo-pop .typo-feat-nm')].some((e) => e.textContent === "Open digits")`), "Features shows Open digits from FeatureParams");
    await ui.evalJs(`[...document.querySelectorAll('.typo-pop .typo-feat-row')].find((r) => r.querySelector('.typo-feat-nm')?.textContent === "Open digits").querySelectorAll('.typo-seg-2 button')[1].click()`);
    await waitFor(async () => String((await st()).styles.fontFeatureSettings || "").includes("'ss01' 1"), "ss01 toggled on");
    await ui.key("Escape");
    await waitFor(() => ui.evalJs(`!document.querySelector('.typo-pop')`), "Escape closes typography popover");

    // Clean up test fonts, CSS vars, and reset text styles so downstream tests start clean.
    await fetch(`${B}/api/root-css`, {
      method: "PATCH",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ vars: { "--font-display": null, "--weight-heavy": null } }),
    });
    const lib = await (await fetch(`${B}/api/fonts`)).json();
    for (const f of lib) {
      if (f.family === "Inter" || f.family === "FeatureTest") {
        await fetch(`${B}/api/fonts/${encodeURIComponent(f.id)}`, { method: "DELETE" });
      }
    }
    await mcp(B, "update_styles", {
      updates: [{
        nodeIds: [textId],
        styles: {
          fontFamily: "'Geist Mono', ui-monospace, monospace",
          fontWeight: "700",
          letterSpacing: null,
          fontVariationSettings: null,
          fontOpticalSizing: null,
          fontFeatureSettings: null,
          textAlign: "center",
          textTransform: null,
          textWrap: null,
          wordBreak: null,
          display: null,
          WebkitBoxOrient: null,
          WebkitLineClamp: null,
          overflow: null,
          textOverflow: null,
        },
      }],
    });
  });

  await t.test("toolbar & context menu: Auto layout, Duplicate and Copy HTML", async () => {
    await ui.evalJs(`select(${JSON.stringify(rectId)})`);
    await waitFor(() => ui.evalJs(`!document.querySelector('#top-tools [data-top-tool="auto-layout"]').disabled`), "Auto layout tool enabled");
    const flexBtn = await rect('#top-tools [data-top-tool="auto-layout"]');
    await ui.click(flexBtn.cx, flexBtn.cy);
    await waitFor(async () => (await nodeBy((n) => n.id === rectId)).styles.display === "flex", "top bar flex");
    const count = (await nodes()).length;
    const dupBtn = await rect('#right-head [data-action="duplicate"]');
    await ui.click(dupBtn.cx, dupBtn.cy);
    await waitFor(async () => (await nodes()).length > count, "header duplicate");
    await waitFor(async () => (await uiSel()) !== rectId, "duplicate selected");
    await pick(rectId);
    const r = await nodeRect(rectId);
    await ui.evalJs(`document.querySelector('#world [data-node-id=${JSON.stringify(rectId)}]').dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: ${r.cx}, clientY: ${r.cy}, button: 2 }))`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('.ctx-menu [data-menu="copy"]'))`), "context menu Copy HTML");
    await ui.evalJs(`(document.querySelector('.ctx-menu [data-menu="copy"]').click(), true)`);
    const clip = await waitFor(() => ui.evalJs("navigator.clipboard.readText().catch(() => '')"), "clipboard");
    assert.match(clip, new RegExp(`class="layer-${rectId}"`));
  });

  // ---------------------------------------------------------------- layers panel
  await t.test("layers: click selects, twist collapses, double-click renames, filter finds", async () => {
    const row = await rect(`#layers .row[data-id="${textId}"]`);
    await ui.click(row.cx, row.cy);
    assert.equal(await uiSel(), textId);
    await ui.click(row.x + 40, row.cy, 2);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#layers .row input'))`), "rename input");
    await ui.evalJs(`document.querySelector('#layers .row input').select()`);
    await ui.type("Headline");
    await ui.key("Enter");
    await waitFor(async () => (await nodeBy((n) => n.id === textId)).name === "Headline", "renamed in layers");

    await ui.evalJs(`select(null)`);
    const twist = await rect(`#layers .row[data-id="${board}"] [data-twist]`);
    await ui.click(twist.cx, twist.cy);
    assert.equal(await ui.evalJs(`Boolean(document.querySelector('#layers .row[data-id="${textId}"]'))`), false, "collapsed");
    await ui.click(twist.cx, twist.cy);
    assert.equal(await ui.evalJs(`Boolean(document.querySelector('#layers .row[data-id="${textId}"]'))`), true, "expanded");

    await ui.key("f", 2);
    assert.equal(await ui.evalJs("document.activeElement.id"), "layer-filter");
    await ui.type("headl");
    assert.deepEqual(await ui.evalJs(`[...document.querySelectorAll('#layers .row')].map((r) => r.dataset.id)`), [textId]);
    await ui.key("Escape");
    assert.ok((await ui.evalJs(`document.querySelectorAll('#layers .row').length`)) > 1, "Escape clears the filter");
  });

  await t.test("layers: drag to reorder; artboards cannot be nested", async () => {
    const dnd = (fromId, toId, frac) => ui.evalJs(`(() => {
      const from = document.querySelector('#layers .row[data-id="${fromId}"]'), to = document.querySelector('#layers .row[data-id="${toId}"]');
      const r = to.getBoundingClientRect(), dt = new DataTransfer(), y = r.top + r.height * ${frac};
      from.dispatchEvent(new DragEvent("dragstart", { bubbles: true, dataTransfer: dt }));
      to.dispatchEvent(new DragEvent("dragover", { bubbles: true, cancelable: true, dataTransfer: dt, clientY: y }));
      to.dispatchEvent(new DragEvent("drop", { bubbles: true, cancelable: true, dataTransfer: dt, clientY: y }));
      from.dispatchEvent(new DragEvent("dragend", { bubbles: true, dataTransfer: dt }));
    })()`);
    const kids0 = (await nodeBy((n) => n.id === board)).children;
    const last = kids0[kids0.length - 1];
    await dnd(last, kids0[0], 0.1);
    await waitFor(async () => (await nodeBy((n) => n.id === board)).children[0] === last, "moved to the top");

    const second = await mcp(B, "create_artboard", { name: "Second board" });
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#layers .row[data-id="${second.id}"]'))`), "second board row");
    await dnd(second.id, board, 0.5);
    await settle();
    assert.equal((await nodeBy((n) => n.id === second.id)).parentId, (await state()).rootId, "an artboard dropped on another artboard stays top-level");
    await mcp(B, "manage_nodes", { action: "delete", nodeIds: [second.id] });
  });

  // ---------------------------------------------------------------- view
  await t.test("zoom: Ctrl+wheel, zoom menu, Shift+0/1/2, HUD fit; pan with Hand and Space", async () => {
    const z = () => ui.evalJs("view.z");
    await ui.send("Input.dispatchMouseEvent", { type: "mouseWheel", x: 700, y: 400, deltaX: 0, deltaY: -200, modifiers: 2 });
    await waitFor(async () => (await z()) > 1.2, "ctrl+wheel zooms in");
    await ui.key("0", 8);
    assert.equal(await z(), 1, "Shift+0 → 100%");
    const zb = await rect("#zoom-btn");
    await ui.click(zb.cx, zb.cy);
    const zin = await rect('#zoom-menu [data-zoom="in"]');
    await ui.click(zin.cx, zin.cy);
    assert.equal(await z(), 1.25);
    // Escape closes the zoom menu, like the Export and project menus.
    await ui.click(zb.cx, zb.cy);
    await waitFor(() => ui.evalJs(`!document.getElementById("zoom-menu").hidden`), "zoom menu open");
    await ui.key("Escape");
    await waitFor(() => ui.evalJs(`document.getElementById("zoom-menu").hidden`), "Escape closes the zoom menu");
    await ui.key("1", 8);
    const fitZ = await z();
    assert.ok(fitZ > 0 && fitZ <= 1, `Shift+1 fits (z=${fitZ})`);
    await ui.evalJs(`select(${JSON.stringify(rectId)})`);
    await ui.key("2", 8);
    assert.ok((await z()) > fitZ, "Shift+2 zooms to the selection");
    await ui.click(zb.cx, zb.cy);
    await waitFor(() => ui.evalJs(`!document.getElementById("zoom-menu").hidden`), "zoom menu opens for Fit");
    const hud = await rect("#hud-fit");
    await ui.click(hud.cx, hud.cy);
    const zAfterFit = await z();
    assert.ok(Math.abs(zAfterFit - fitZ) < 1e-6, `Zoom to fit returns to fit zoom (${zAfterFit} vs ${fitZ})`);

    const v0 = await ui.evalJs("({ x: view.x, y: view.y })");
    await ui.key("h");
    await ui.drag(300, 700, 360, 740);
    const v1 = await ui.evalJs("({ x: view.x, y: view.y })");
    assert.deepEqual([Math.round(v1.x - v0.x), Math.round(v1.y - v0.y)], [60, 40], "hand tool pans");
    await ui.key("v");
    await ui.send("Input.dispatchKeyEvent", { type: "keyDown", key: " ", code: "Space", windowsVirtualKeyCode: 32, text: " " });
    await ui.drag(300, 700, 280, 690);
    await ui.send("Input.dispatchKeyEvent", { type: "keyUp", key: " ", code: "Space", windowsVirtualKeyCode: 32 });
    const v2 = await ui.evalJs("({ x: view.x, y: view.y })");
    assert.deepEqual([Math.round(v2.x - v1.x), Math.round(v2.y - v1.y)], [-20, -10], "space+drag pans");
    assert.equal(await ui.evalJs("tool"), "select");
  });

  await t.test("Ctrl+\\ hides and shows the studio UI, with top-left pill and selection-driven inspector", async () => {
    await ui.evalJs("select(null)");
    const snap = () => ui.evalJs(`(() => {
      const ab = document.querySelector("#world > [data-node-id]");
      const ar = ab.getBoundingClientRect();
      const sr = stage.getBoundingClientRect();
      return {
        x: ar.left, y: ar.top, w: ar.width, h: ar.height,
        stageLeft: sr.left, stageTop: sr.top,
        dotPos: getComputedStyle(stage).backgroundPosition,
        viewX: view.x, viewY: view.y,
      };
    })()`);
    const beforeCanvas = await snap();
    assert.equal(await ui.evalJs(`getComputedStyle(document.getElementById("collapsed-agent-btn")).display`), "flex");
    await ui.key("\\", 2);
    assert.equal(await ui.evalJs(`app.classList.contains("ui-hidden")`), true);
    const collapsedCanvas = await snap();
    assert.ok(collapsedCanvas.stageLeft < beforeCanvas.stageLeft && collapsedCanvas.stageTop < beforeCanvas.stageTop, "stage expands into collapsed chrome space");
    assert.ok(Math.abs(collapsedCanvas.x - beforeCanvas.x) < 0.5 && Math.abs(collapsedCanvas.y - beforeCanvas.y) < 0.5, "canvas X/Y does not shift when collapsing UI");
    assert.notEqual(collapsedCanvas.dotPos, beforeCanvas.dotPos, "stage dot grid compensates for stage origin shift");
    assert.equal(await ui.evalJs(`document.getElementById("hud-hide-ui")`), null);
    assert.equal(await ui.evalJs(`getComputedStyle(document.getElementById("collapsed-ui")).display`), "flex");
    assert.equal(await ui.evalJs(`document.getElementById("collapsed-project-name").textContent`), await ui.evalJs(`document.getElementById("project-name").textContent`));
    assert.equal(await ui.evalJs(`document.getElementById("collapsed-page-name").textContent`), "Page 1");
    assert.equal(await ui.evalJs(`getComputedStyle(document.getElementById("right")).visibility`), "hidden");
    assert.equal((await rect("#right")).w, 0);
    await waitFor(async () => {
      const p = await rect("#collapsed-ui");
      const r = await rect("#rail");
      const a = await rect("#top-actions");
      return p && r && a && Math.round(r.x) === Math.round(p.x) && Math.abs(a.y - p.y) <= 2;
    }, "collapsed UI flow transitions settle");
    const pillBox = await rect("#collapsed-ui");
    const railBox = await rect("#rail");
    assert.equal(Math.round(railBox.x), Math.round(pillBox.x));
    assert.ok(railBox.y > pillBox.y + pillBox.h);

    // Floating top-right actions pill (user avatar, zoom options, preview, export)
    assert.equal(await ui.evalJs(`getComputedStyle(document.getElementById("top-actions")).visibility`), "visible");
    assert.equal(await ui.evalJs(`document.getElementById("hud-cmdk")`), null);
    assert.equal(await ui.evalJs(`getComputedStyle(document.getElementById("collapsed-agent-btn")).display`), "flex");
    const actionsBox = await rect("#top-actions");
    const zoomBtnBox = await rect("#zoom-btn");
    const previewBtnBox = await rect("#top-preview-btn");
    const exportBtnBox = await rect("#export-btn");
    assert.ok(actionsBox.x > pillBox.x + pillBox.w, "floating right pill sits to the right of top-left pill");
    assert.ok(Math.abs(actionsBox.y - pillBox.y) <= 2, "floating right pill aligns vertically with top-left pill");
    assert.ok(zoomBtnBox.w > 0 && previewBtnBox.w > 0 && exportBtnBox.w > 0, "zoom, preview, and export buttons are visible");

    await ui.click(zoomBtnBox.cx, zoomBtnBox.cy);
    assert.equal(await ui.evalJs(`document.getElementById("zoom-menu").hidden`), false);
    const zoomMenuBox = await rect("#zoom-menu");
    assert.ok(zoomMenuBox.w > 100 && zoomMenuBox.x + zoomMenuBox.w <= actionsBox.x + actionsBox.w + 4);
    await ui.click(exportBtnBox.cx, exportBtnBox.cy);
    assert.equal(await ui.evalJs(`document.getElementById("export-menu").hidden`), false);
    const exportMenuBox = await rect("#export-menu");
    assert.ok(exportMenuBox.y > actionsBox.y + actionsBox.h);
    await ui.key("Escape");
    assert.equal(await ui.evalJs(`document.getElementById("export-menu").hidden`), true);

    // Selecting a layer while UI is collapsed brings back the right inspector and docks #top-actions into its top strip
    await ui.evalJs(`select(${JSON.stringify(textId)})`);
    assert.equal(await ui.evalJs(`app.classList.contains("has-sel")`), true);
    assert.equal(await ui.evalJs(`getComputedStyle(document.getElementById("right")).visibility`), "visible");
    const rightBox = await rect("#right");
    assert.ok(rightBox.w > 200);
    await waitFor(async () => {
      const a = await rect("#top-actions");
      return a && Math.abs(a.x - rightBox.x) <= 2 && Math.abs(a.w - rightBox.w) <= 2;
    }, "top-actions docks smoothly into #right header");
    const actionsSelBox = await rect("#top-actions");
    const tabsBox = await rect("#right-tabs");
    assert.ok(Math.abs(actionsSelBox.x - rightBox.x) <= 2 && Math.abs(actionsSelBox.w - rightBox.w) <= 2, "top-actions docks flush across top of #right when selected");
    assert.ok(tabsBox.y >= actionsSelBox.y + actionsSelBox.h - 1, "inspector tabs sit below docked header bar");
    const collapsedSelCanvas = await snap();
    assert.ok(Math.abs(collapsedSelCanvas.x - beforeCanvas.x) < 0.5 && Math.abs(collapsedSelCanvas.y - beforeCanvas.y) < 0.5, "canvas X/Y stays fixed when inspector appears while UI collapsed");

    await ui.evalJs("select(null)");
    assert.equal(await ui.evalJs(`app.classList.contains("has-sel")`), false);
    assert.equal(await ui.evalJs(`getComputedStyle(document.getElementById("right")).visibility`), "hidden");
    assert.equal((await rect("#right")).w, 0);

    const pageBtn = await rect("#collapsed-page-btn");
    await ui.click(pageBtn.cx, pageBtn.cy);
    assert.equal(await ui.evalJs(`document.getElementById("collapsed-page-menu").hidden`), false);
    await ui.key("Escape");
    assert.equal(await ui.evalJs(`document.getElementById("collapsed-page-menu").hidden`), true);

    const show = await rect("#show-ui");
    await ui.click(show.cx, show.cy);
    assert.equal(await ui.evalJs(`app.classList.contains("ui-hidden")`), false);
    const restoredCanvas = await snap();
    assert.ok(Math.abs(restoredCanvas.x - beforeCanvas.x) < 0.5 && Math.abs(restoredCanvas.y - beforeCanvas.y) < 0.5, "canvas X/Y does not shift when uncollapsing UI");
    assert.ok(Math.abs(restoredCanvas.viewX - beforeCanvas.viewX) < 0.5 && Math.abs(restoredCanvas.viewY - beforeCanvas.viewY) < 0.5, "view coordinates round-trip when uncollapsing UI");
  });

  // ---------------------------------------------------------------- command palette
  await t.test("command palette: Ctrl+K, search, arrow + Enter runs, Escape closes", async () => {
    await ui.evalJs("select(null)");
    await ui.key("k", 2);
    assert.equal(await ui.evalJs(`document.getElementById("cmdk").hidden`), false);
    await ui.type("headline");
    await ui.key("Enter");
    assert.equal(await ui.evalJs(`document.getElementById("cmdk").hidden`), true);
    assert.equal(await uiSel(), textId, "running a layer entry selects it");
    await ui.key("k", 2);
    await ui.type("tool rect");
    await ui.key("Enter");
    assert.equal(await ui.evalJs("tool"), "rect");
    await ui.key("v");
    await ui.key("k", 2);
    await ui.key("Escape");
    assert.equal(await ui.evalJs(`document.getElementById("cmdk").hidden`), true);
  });

  // ---------------------------------------------------------------- pages
  await t.test("pages: add, switch, rename, delete (with confirm)", async () => {
    const first = (await state()).rootId;
    await ui.evalJs(`document.getElementById("add-page").click()`);
    const page2 = await waitFor(async () => { const s = await state(); return s.pages.length === 2 && s.rootId !== first ? s.rootId : null; }, "page added + current");
    await waitFor(() => ui.evalJs(`document.querySelectorAll("#pages .page-row").length === 2`), "page rows");
    const row1 = await rect(`#pages .page-row[data-page="${first}"]`);
    await ui.click(row1.cx - 40, row1.cy);
    await waitFor(async () => (await state()).rootId === first, "switched back");
    const row2 = await rect(`#pages .page-row[data-page="${page2}"] .nm`);
    await ui.click(row2.cx, row2.cy, 2);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector("#pages input"))`), "page rename input");
    await ui.evalJs(`document.querySelector("#pages input").select()`);
    await ui.type("Mobile");
    await ui.key("Enter");
    await waitFor(async () => (await state()).nodes[page2]?.name === "Mobile", "page renamed");
    await ui.evalJs("window.confirm = () => true");
    await ui.evalJs(`document.querySelector('[data-del-page="${page2}"]').click()`);
    await waitFor(async () => (await state()).pages.length === 1, "page deleted");
  });

  await t.test("page panel: background chips, Google font add/remove, font upload, MCP copy", async () => {
    await ui.evalJs("select(null)");
    await settle();
    await ui.evalJs(`document.querySelector('[data-action="page-bg"][data-bg="#282828"]').click()`);
    await waitFor(async () => { const s = await state(); return s.nodes[s.rootId].styles.backgroundColor === "#282828"; }, "dark page");
    await ui.evalJs(`document.querySelector('[data-action="page-bg"][data-bg="#eef2f6"]').click()`);

    await ui.evalJs(`(() => { document.getElementById("google-family").value = "Inter"; document.querySelector('[data-action="add-google"]').click(); })()`);
    const inter = await waitFor(async () => (await (await fetch(`${B}/api/fonts`)).json()).find((f) => f.family === "Inter"), "Google font added");
    await waitFor(() => ui.evalJs(`[...document.querySelectorAll("#inspector .font-row .fam")].some((e) => e.textContent === "Inter")`), "font listed");

    const ttf = Buffer.alloc(64);
    ttf.writeUInt32BE(0x00010000, 0);
    const fontPath = path.join(srv.dataDir, "Brand-Bold.ttf");
    await fs.writeFile(fontPath, ttf);
    const { root } = await ui.send("DOM.getDocument", { depth: -1, pierce: true });
    const { nodeId } = await ui.send("DOM.querySelector", { nodeId: root.nodeId, selector: "#font-file" });
    await ui.send("DOM.setFileInputFiles", { nodeId, files: [fontPath] });
    await ui.evalJs(`document.getElementById("font-file").dispatchEvent(new Event("change", { bubbles: true }))`);
    await waitFor(async () => (await (await fetch(`${B}/api/fonts`)).json()).some((f) => f.family === "Brand" && f.weight === 700), "font uploaded");

    await ui.evalJs("window.confirm = () => true");
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('[data-action="remove-font"][data-id="${inter.id}"]'))`), "remove button");
    await ui.evalJs(`document.querySelector('[data-action="remove-font"][data-id="${inter.id}"]').click()`);
    await waitFor(async () => !(await (await fetch(`${B}/api/fonts`)).json()).some((f) => f.id === inter.id), "font removed");

    // The MCP chip at the bottom left opens Settings → MCP, which has the setup to copy.
    await ui.evalJs(`document.getElementById("agent-status").click()`);
    await waitFor(() => ui.evalJs(`!document.getElementById("settings-modal").hidden && Boolean(document.getElementById("settings-copy-mcp"))`), "Settings → MCP open");
    await ui.evalJs(`document.getElementById("settings-copy-mcp").click()`);
    await waitFor(async () => (await ui.evalJs("navigator.clipboard.readText().catch(() => '')")) === `claude mcp add --transport http weft ${B}/mcp`, "MCP command copied");
    await ui.key("Escape");
    await waitFor(() => ui.evalJs(`document.getElementById("settings-modal").hidden`), "Settings closed");
  });

  await t.test("export menu: page Copy JSX and project ZIP download", async () => {
    // Unstyled text on the canvas uses the same sans stack as the export, not the browser's Times.
    assert.match(await ui.evalJs(`getComputedStyle(document.getElementById("world")).fontFamily`), /^system-ui/);
    const openExport = async () => {
      await ui.evalJs(`document.getElementById("export-btn").click()`);
      await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#export-menu [data-exp="download-zip"]'))`), "Export menu open");
    };
    await openExport();
    await ui.evalJs(`document.querySelector('#export-menu [data-exp="copy-page-jsx"]').click()`);
    await waitFor(async () => /export function/.test(await ui.evalJs("navigator.clipboard.readText().catch(() => '')")), "JSX copied");
    await openExport();
    await ui.evalJs(`document.querySelector('#export-menu [data-exp-fmt="both"]').click()`);
    await ui.evalJs(`document.querySelector('#export-menu [data-exp="download-zip"]').click()`);
    await waitFor(() => ui.evalJs(`document.getElementById("toast").textContent.startsWith("Exported")`), "zip exported toast");
    await waitFor(() => ui.downloads.some((f) => f.endsWith(".zip")), "zip download started");
  });

  // ---------------------------------------------------------------- projects
  await t.test("project menu: new, rename, duplicate, switch, delete", async () => {
    const projects = async () => (await fetch(`${B}/api/projects`)).json();
    const startId = (await state()).id;
    const openMenu = async () => { const b = await rect("#project-btn"); await ui.click(b.cx, b.cy); };

    await openMenu();
    await ui.evalJs(`document.querySelector('#project-menu [data-act="rename"]').click()`);
    await ui.evalJs(`document.getElementById("menu-input").select()`);
    await ui.type("Studio");
    await ui.key("Enter");
    await waitFor(async () => (await state()).name === "Studio", "renamed project");

    await openMenu();
    await ui.evalJs(`document.querySelector('#project-menu [data-act="duplicate"]').click()`);
    await waitFor(async () => (await projects()).some((p) => p.name === "Studio copy"), "duplicated project");

    await openMenu();
    await ui.evalJs(`document.querySelector('#project-menu [data-act="new"]').click()`);
    await ui.evalJs(`document.getElementById("menu-input").select()`);
    await ui.type("Fresh");
    await ui.key("Enter");
    await waitFor(async () => (await state()).name === "Fresh", "new project opened");
    await waitFor(() => ui.evalJs(`document.getElementById("project-name").textContent === "Fresh"`), "UI shows new project");

    await openMenu();
    await ui.evalJs(`document.querySelector('#project-menu [data-open="${startId}"]').click()`);
    await waitFor(async () => (await state()).id === startId, "switched project");
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${board}"]'))`), "canvas shows the reopened project");

    const fresh = (await projects()).find((p) => p.name === "Fresh");
    await ui.evalJs(`document.querySelector('#project-menu [data-open="${fresh.id}"]')?.click() ?? (document.getElementById("project-btn").click(), document.querySelector('#project-menu [data-open="${fresh.id}"]').click())`);
    await waitFor(async () => (await state()).id === fresh.id, "opened Fresh");
    await openMenu();
    await ui.evalJs(`document.querySelector('#project-menu [data-act="delete"]').click()`);
    await ui.evalJs(`document.querySelector('#project-menu [data-ok]').click()`);
    await waitFor(async () => !(await projects()).some((p) => p.id === fresh.id), "deleted project");
    await waitFor(async () => (await state()).id !== fresh.id, "another project opens after deleting the active one");
    await waitFor(() => ui.evalJs(`document.getElementById("project-name").textContent !== "Fresh"`), "UI follows to the remaining project");
  });

  await t.test("dashboard: open, search, sort, list/grid, card menu, open project, back", async () => {
    await ui.key("p", 10);
    await waitFor(() => ui.evalJs(`!document.getElementById("dashboard").hidden`), "dashboard via Ctrl+Shift+P");
    await waitFor(() => ui.evalJs(`document.querySelectorAll("#dash-content .dash-card").length >= 2`), "cards");
    await ui.evalJs(`(() => { const s = document.getElementById("dash-search"); s.value = "copy"; s.dispatchEvent(new Event("input", { bubbles: true })); })()`);
    assert.equal(await ui.evalJs(`document.querySelectorAll("#dash-content .dash-card").length`), 1);
    await ui.evalJs(`document.getElementById("dash-search-clear").click()`);
    await ui.evalJs(`(() => { const s = document.getElementById("dash-sort"); s.value = "name"; s.dispatchEvent(new Event("change", { bubbles: true })); })()`);
    const names = await ui.evalJs(`[...document.querySelectorAll("#dash-content .dash-name")].map((e) => e.textContent)`);
    assert.deepEqual(names, [...names].sort((a, b) => a.localeCompare(b)), "sorted by name");
    await ui.evalJs(`document.querySelector('[data-dash-view="list"]').click()`);
    assert.ok(await ui.evalJs(`document.querySelectorAll("#dash-content .dash-row").length >= 2`));
    await ui.evalJs(`document.querySelector('[data-dash-view="grid"]').click()`);

    const copyCard = await ui.evalJs(`[...document.querySelectorAll("#dash-content .dash-card")].find((c) => c.textContent.includes("Studio copy")).dataset.pid`);
    await ui.evalJs(`document.querySelector('[data-dash-menu="${copyCard}"]').click()`);
    await ui.evalJs(`document.querySelector('#dash-menu [data-dact="rename"]').click()`);
    await ui.evalJs(`document.getElementById("dash-modal-input").select()`);
    await ui.type("Archive");
    await ui.key("Enter");
    await waitFor(async () => (await (await fetch(`${B}/api/projects`)).json()).some((p) => p.name === "Archive"), "renamed from dashboard");
    await waitFor(() => ui.evalJs(`[...document.querySelectorAll("#dash-content .dash-name")].some((e) => e.textContent === "Archive")`), "dashboard refreshed");

    await ui.evalJs(`document.querySelector('[data-dash-menu="${copyCard}"]').click()`);
    await ui.evalJs(`document.querySelector('#dash-menu [data-dact="delete"]').click()`);
    await ui.evalJs(`document.getElementById("dash-modal-ok").click()`);
    await waitFor(async () => !(await (await fetch(`${B}/api/projects`)).json()).some((p) => p.id === copyCard), "deleted from dashboard");
    await waitFor(() => ui.evalJs(`document.getElementById("dash-modal").hidden`), "delete modal closed");

    await ui.evalJs(`document.getElementById("dash-new").click()`);
    await ui.evalJs(`document.getElementById("dash-modal-input").select()`);
    await ui.type("From dashboard");
    await ui.key("Enter");
    await waitFor(async () => (await state()).name === "From dashboard", "created + opened from dashboard");
    await waitFor(() => ui.evalJs(`document.getElementById("dashboard").hidden`), "dashboard closes after creating");

    await ui.evalJs(`document.getElementById("tab-home").click()`);
    const studio = (await (await fetch(`${B}/api/projects`)).json()).find((p) => p.name === "Studio");
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#dash-content [data-open-project="${studio.id}"]'))`), "studio card");
    await ui.evalJs(`document.querySelector('#dash-content .dash-meta[data-open-project="${studio.id}"]').click()`);
    await waitFor(async () => (await state()).id === studio.id, "opened from card");
    await waitFor(() => ui.evalJs(`document.getElementById("dashboard").hidden`), "dashboard closed");
  });

  // ---------------------------------------------------------------- live sync with an agent
  await t.test("agent edits over MCP appear live, with selection focus and presence badges", async () => {
    const res = await mcp(B, "write_html", { parentId: board, html: `<div data-name="Agent card" style="position:absolute; left:10px; top:300px; width:120px; height:40px; background:#a7e66b">hi</div>` });
    const id = res.created[0].id;
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${id}"]'))`), "agent node rendered");
    // set_selection focuses the layer in the UI, which also expands its parent in the layers tree.
    await mcp(B, "agent_session", { action: "select", nodeIds: [id] });
    await waitFor(async () => (await uiSel()) === id, "agent selection focused in UI");
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#layers .row[data-id="${id}"] .mcp-badge'))`), "MCP badge in layers");
    await mcp(B, "agent_session", { action: "finish" });
    await waitFor(() => ui.evalJs(`!document.querySelector('#layers .mcp-badge')`), "badges cleared");
    // set_selection zooms to the layer on the next animation frame. Measure only once the view has stopped moving,
    // or the click can land where the layer used to be and deselect it instead.
    await waitFor(() => ui.evalJs(`new Promise((r) => { const w = document.getElementById("world"), t0 = w.style.transform;
      requestAnimationFrame(() => requestAnimationFrame(() => r(w.style.transform === t0))); })`), "view settled after agent zoom");
    const rr = await nodeRect(id);
    await ui.click(rr.cx, rr.cy);
    await waitFor(async () => (await (await fetch(`${B}/mcp`, {
      method: "POST", headers: { "content-type": "application/json", accept: "application/json, text/event-stream" },
      body: JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: "inspect_nodes", arguments: {} } }),
    })).text()).includes(id), "UI selection visible to agents");
  });

  // ---------------------------------------------------------------- export menu, cmdk hl/tab, activity, cursors, comments
  await t.test("export menu: syntax preview, Ctrl C hint, layer count and ZIP slug", async () => {
    const res = await mcp(B, "write_html", { parentId: board, html: `<div data-name="Hero Card" style="position:absolute;left:16px;top:16px;width:180px;height:60px;background:#ffffff;border-radius:12px">Export me</div>` });
    const heroId = res.created[0].id;
    await pick(heroId);
    await ui.evalJs(`document.getElementById("export-btn").click()`);
    await waitFor(() => ui.evalJs(`!document.getElementById("export-menu").hidden`), "export menu open");
    const info = await ui.evalJs(`(() => {
      const m = document.getElementById("export-menu");
      return {
        hasTags: Boolean(m.querySelector(".exp-code .t")),
        hasNums: Boolean(m.querySelector(".exp-code .n")),
        hasStrs: Boolean(m.querySelector(".exp-code .s")),
        ctrlC: m.querySelector('[data-exp="copy-sel-html"] .exp-kbd')?.textContent,
        meta: m.querySelector(".exp-scope.subtle .exp-meta")?.textContent,
        dl: m.querySelector('[data-exp="download-zip"]')?.textContent?.trim(),
      };
    })()`);
    assert.ok(info.hasTags && info.hasNums && info.hasStrs, "syntax spans rendered");
    assert.equal(info.ctrlC, "Ctrl C");
    assert.match(info.meta, /layer/, "project layer count shown");
    assert.match(info.dl, /^Download [a-z0-9-]+\.zip$/, "slug filename trimmed");
    await ui.evalJs(`document.querySelector('#export-menu [data-exp-fmt="jsx"]').click()`);
    assert.equal(await ui.evalJs(`document.querySelector('#export-menu [data-exp-fmt="jsx"]').classList.contains("on")`), true);
    await ui.key("Escape");
    await waitFor(() => ui.evalJs(`document.getElementById("export-menu").hidden`), "export menu closed on Escape");
  });

  await t.test("command palette: hl() entity escaping and Tab / Shift+Tab group cycling", async () => {
    const ampersand = await mcp(B, "write_html", { parentId: board, html: `<p data-name="Terms & Conditions">Legal &amp; copy</p>` });
    const ampId = ampersand.created[0].id;
    await waitFor(() => ui.evalJs(`Boolean(S?.nodes[${JSON.stringify(ampId)}])`), "ampersand node synced");
    await pick(null);
    await ui.key("k", 2);
    await waitFor(() => ui.evalJs(`!document.getElementById("cmdk").hidden`), "cmdk open");
    const beforeGroup = await ui.evalJs(`(() => {
      const on = document.querySelector(".cmdk-item.on");
      let p = on?.previousElementSibling;
      while (p && !p.classList.contains("cmdk-group")) p = p.previousElementSibling;
      return p?.textContent || "";
    })()`);
    await ui.key("Tab");
    const afterGroup = await ui.evalJs(`(() => {
      const on = document.querySelector(".cmdk-item.on");
      let p = on?.previousElementSibling;
      while (p && !p.classList.contains("cmdk-group")) p = p.previousElementSibling;
      return p?.textContent || "";
    })()`);
    assert.notEqual(afterGroup, beforeGroup, "Tab jumps to next group");
    await ui.key("Tab", 8);
    const backGroup = await ui.evalJs(`(() => {
      const on = document.querySelector(".cmdk-item.on");
      let p = on?.previousElementSibling;
      while (p && !p.classList.contains("cmdk-group")) p = p.previousElementSibling;
      return p?.textContent || "";
    })()`);
    assert.equal(backGroup, beforeGroup, "Shift+Tab jumps back to previous group");

    await ui.evalJs(`(() => { const i = document.getElementById("cmdk-input"); i.value = "& conditions"; i.dispatchEvent(new Event("input", { bubbles: true })); })()`);
    const labelHtml = await ui.evalJs(`document.querySelector(".cmdk-item .cmdk-label")?.innerHTML || ""`);
    assert.ok(labelHtml.includes("<mark>&amp;</mark>"), `expected clean highlighted entity in ${labelHtml}`);
    assert.ok(!labelHtml.includes("&<mark>amp</mark>"), "entity must not be corrupted by hl()");
    await ui.key("Escape");
  });

  await t.test("dashboard activity: live/ended agent sessions and revert to checkpoint", async () => {
    await mcp(B, "agent_session", { action: "set_title", text: "Polish Pricing Card" });
    await mcp(B, "write_html", { parentId: board, html: `<div data-name="Session Target" style="width:80px;height:30px">V1</div>` });
    await ui.key("p", 10);
    await waitFor(() => ui.evalJs(`!document.getElementById("dashboard").hidden`), "dashboard open");
    assert.equal(await ui.evalJs(`document.getElementById("dash-activity").hidden`), true, "activity hidden on All projects");
    await ui.evalJs(`document.getElementById("dash-nav-activity").click()`);
    await waitFor(() => ui.evalJs(`!document.getElementById("dash-activity").hidden && document.querySelectorAll("#dash-activity .dash-act-row").length >= 1`), "activity rows shown");
    const rowTitle = await ui.evalJs(`document.querySelector("#dash-activity .dash-act-info strong")?.textContent || ""`);
    assert.equal(rowTitle, "Polish Pricing Card");
    assert.equal(await ui.evalJs(`document.querySelector("#dash-activity .dash-act-pill.live")?.textContent`), "Live");
    await ui.evalJs(`document.querySelector('[data-act-filter="agent"]').click()`);
    assert.ok(await ui.evalJs(`document.querySelectorAll("#dash-activity .dash-act-row").length >= 1`), "agent filter matches active session");
    await ui.evalJs(`document.querySelector('[data-act-filter="all"]').click()`);
    await mcp(B, "agent_session", { action: "finish" });
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#dash-activity [data-act-revert]:not([disabled])'))`), "revert button enabled after agent finishes");
    await ui.evalJs(`document.querySelector('#dash-activity [data-act-revert]:not([disabled])').click()`);
    await waitFor(() => ui.evalJs(`document.getElementById("toast").textContent.includes("Reverted")`), "revert toast shown");
    await ui.key("Escape");
    await waitFor(() => ui.evalJs(`document.getElementById("dashboard").hidden`), "returned to editor");
  });

  await t.test("multi-agent presence: agent cursors, scaled dot strip, follow button & top chip", async () => {
    const targetRes = await mcp(B, "write_html", { parentId: board, html: `<div data-name="Cursor Target" style="position:absolute;left:24px;top:360px;width:120px;height:40px">cursor</div>` });
    const tid = targetRes.created[0].id;
    const callAsAgent = async (agentKey, name, tool, args) => {
      const headers = { "content-type": "application/json", accept: "application/json, text/event-stream", "x-weft-client": agentKey };
      await fetch(`${B}/mcp`, { method: "POST", headers, body: JSON.stringify({ jsonrpc: "2.0", id: 1, method: "initialize", params: { protocolVersion: "2025-03-26", capabilities: {}, clientInfo: { name, version: "1" } } }) });
      const res = await fetch(`${B}/mcp`, { method: "POST", headers, body: JSON.stringify({ jsonrpc: "2.0", id: 2, method: "tools/call", params: { name: tool, arguments: args } }) });
      const raw = await res.text();
      const line = raw.split(/\r?\n/).find((l) => l.startsWith("data: "));
      const body = JSON.parse(line ? line.slice(6) : raw);
      if (body.error || body.result?.isError) throw new Error(body.error?.message || "MCP call failed");
    };
    await callAsAgent("agent-primary", "Claude", "update_styles", { updates: [{ nodeIds: [tid], styles: { opacity: 0.95 } }] });
    await callAsAgent("agent-reader", "Reviewer", "inspect_nodes", { nodeIds: [tid] });
    await waitFor(() => ui.evalJs(`!document.getElementById("top-agent-chip").hidden && document.querySelectorAll("#top-agent-chip .agent-avatar").length >= 2 && document.querySelectorAll("#agents .agent-cursor").length >= 2`), "multi-agent chip avatars & a cursor per agent");

    const uiState = await ui.evalJs(`(() => ({
      hasBox: Boolean(document.querySelector("#agents .agent-box")),
      hasRing: Boolean(document.querySelector("#agents .agent-ab-ring")),
      lookCursor: Boolean(document.querySelector("#agents .agent-cursor.look")),
      dots: document.querySelectorAll("#agents .agent-dots i").length,
      followPressed: document.getElementById("follow-agent-btn")?.getAttribute("aria-pressed"),
    }))()`);
    assert.equal(uiState.hasBox, false, "no obstructive .agent-box overlay over layers");
    assert.equal(uiState.hasRing, false, "no box covering the artboard");
    assert.equal(uiState.lookCursor, true, "a reading agent gets a hollow cursor");
    assert.equal(uiState.dots, 32, "2x16 dot-matrix strip rendered above active artboard");

    await ui.evalJs(`document.getElementById("follow-agent-btn").click()`);
    assert.equal(await ui.evalJs(`document.getElementById("follow-agent-btn").classList.contains("follow-on")`), true);
    await ui.evalJs(`document.getElementById("follow-agent-btn").click()`);

    // Following one agent: clicking its avatar rings it, and when it works off-screen the view goes to it.
    await ui.evalJs(`(stage.dispatchEvent(new WheelEvent("wheel", { deltaX: 6000, bubbles: true, cancelable: true })), true)`);
    await ui.evalJs(`document.querySelector('#top-agent-chip .agent-avatar[aria-label^="Claude"]').click()`);
    await waitFor(() => ui.evalJs(`document.querySelectorAll("#top-agent-chip .agent-avatar.following").length === 1 && document.getElementById("stage").classList.contains("following")`), "the clicked agent is followed");
    await callAsAgent("agent-primary", "Claude", "update_styles", { updates: [{ nodeIds: [tid], styles: { opacity: 0.9 } }] });
    await waitFor(() => ui.evalJs(`(() => {
      const s = document.getElementById("stage").getBoundingClientRect(), r = document.querySelector('#world [data-node-id=' + JSON.stringify(${JSON.stringify(tid)}) + ']').getBoundingClientRect();
      return r.right > s.left && r.left < s.right && r.bottom > s.top && r.top < s.bottom;
    })()`), "the view went to the followed agent's layer");
    assert.match(await ui.evalJs(`document.querySelector("#top-agent-chip .agent-avatar.following").getAttribute("aria-label")`), /^Claude/);
    await ui.evalJs(`document.querySelector("#top-agent-chip .agent-avatar.following").click()`);
    await waitFor(() => ui.evalJs(`!document.querySelector("#top-agent-chip .agent-avatar.following") && !document.getElementById("stage").classList.contains("following")`), "clicking the avatar again stops following");
    await callAsAgent("agent-primary", "Claude", "agent_session", { action: "finish" });
    await callAsAgent("agent-reader", "Reviewer", "agent_session", { action: "finish" });
  });

  await t.test("presence updates measure the overlay once per frame, not once per event", async () => {
    await ui.evalJs(`window.__presenceTap = (e) => { try { window.__lastPresence = JSON.parse(e.data); } catch {} }, eventSource.addEventListener("presence", window.__presenceTap), true`);
    const res = await mcp(B, "write_html", { parentId: board, html: `<div data-name="Presence Target" style="position:absolute;left:24px;top:480px;width:80px;height:30px">p</div>` });
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector("#agents .agent-cursor")) && Boolean(window.__lastPresence?.agents?.length)`), "the agent's cursor");
    const live = await ui.evalJs(`(eventSource.removeEventListener("presence", window.__presenceTap), window.__lastPresence)`);
    assert.ok(live.agents.length, "the agent has a cursor");
    // A burst of presence events (an agent edit sends two or three) must not force a layout per event: count
    // getBoundingClientRect calls while they are handled, then check the overlay caught up in the next frame.
    const run = (payload) => ui.evalJs(`(async () => {
      let calls = 0;
      const orig = Element.prototype.getBoundingClientRect;
      Element.prototype.getBoundingClientRect = function () { calls++; return orig.call(this); };
      try { for (let i = 0; i < 20; i++) eventSource.dispatchEvent(new MessageEvent("presence", { data: JSON.stringify(${JSON.stringify(payload)}) })); }
      finally { Element.prototype.getBoundingClientRect = orig; }
      await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
      return { calls, ring: window.weft.overlay.agents.cursors.length > 0 };
    })()`);
    const cleared = await run({ nodes: [], agents: [], active: [], pending: [] });
    assert.equal(cleared.calls, 0, "no layout reads while the events are handled");
    assert.equal(cleared.ring, false, "the overlay dropped the cursor in the next frame");
    const back = await run(live);
    assert.equal(back.calls, 0);
    assert.equal(back.ring, true, "and showed it again for the live presence");
    await mcp(B, "manage_nodes", { action: "delete", nodeIds: [res.created[0].id] });
    await mcp(B, "agent_session", { action: "finish" });
    await synced();
  });

  await t.test("comments: create, MCP readAt/reply with linked step, draft preservation, resolve toggle and orphan restore", async () => {
    const boxRes = await mcp(B, "write_html", { parentId: board, html: `<div data-name="Comment Target" style="position:absolute;left:30px;top:420px;width:140px;height:48px">commentable</div>` });
    const cidNode = boxRes.created[0].id;
    await pick(cidNode);
    await ui.evalJs(`openNewComment(${JSON.stringify(cidNode)})`);
    await waitFor(() => ui.evalJs(`!document.getElementById("comment-thread").hidden`), "draft comment composer open");

    await ui.type("Make this card pop");
    await ui.evalJs(`document.querySelector('#comment-thread [data-ct="send"]').click()`);
    await waitFor(() => ui.evalJs(`document.querySelectorAll("#comment-pins .cmt-pin").length >= 1 && document.getElementById("comments-tab-count").textContent === "1"`), "comment pin and tab badge rendered");
    const cmtId = await ui.evalJs(`activeThreadId`);

    // markRead is opt-in (default false) so read-only agent loops don't silently bump readAt. Pass it here because
    // the rest of this test relies on the comment having moved to "read" after the agent sees it.
    const listed = await mcp(B, "comments", { markRead: true });
    const found = listed.comments.find((x) => x.id === cmtId);
    assert.equal(found.status, "read");
    assert.ok(found.readAt, "readAt timestamp recorded");

    await ui.evalJs(`(() => { const ta = document.getElementById("ct-input"); ta.focus(); ta.value = "Draft reply in progress"; })()`);
    await mcp(B, "comments", { action: "reply", id: cmtId, text: "Updated padding and contrast", linkStep: true });

    await waitFor(() => ui.evalJs(`document.querySelectorAll("#comment-thread .ct-msg").length === 2`), "agent reply appeared via SSE");
    const draftAfter = await ui.evalJs(`document.getElementById("ct-input")?.value`);
    assert.equal(draftAfter, "Draft reply in progress", "SSE comments update must not wipe user draft in #ct-input");
    assert.ok(await ui.evalJs(`document.getElementById("toast").textContent.includes("replied to your comment")`), "reply toast shown");
    assert.match(await ui.evalJs(`document.querySelector("#comment-thread .ct-link code")?.textContent || ""`), /· step \d+/, "linkedStep shows step number");

    await ui.evalJs(`document.querySelector('#right-tabs [data-tab="comments"]').click()`);
    await waitFor(() => ui.evalJs(`!document.getElementById("comments-panel").hidden && document.querySelectorAll("#comments-panel .cmt-row").length >= 1`), "comments panel populated");
    await ui.evalJs(`document.querySelector('#comment-thread [data-ct="resolve"]').click()`);
    await waitFor(() => ui.evalJs(`document.getElementById("comment-thread").hidden && document.querySelectorAll("#comment-pins .cmt-pin").length === 0`), "resolved pin hidden by default");
    await ui.evalJs(`document.getElementById("show-resolved-pins").click()`);
    await waitFor(() => ui.evalJs(`document.querySelectorAll("#comment-pins .cmt-pin.resolved").length === 1`), "resolved pin shown when checkbox checked");

    const orphanNodeRes = await mcp(B, "write_html", { parentId: board, html: `<div data-name="Orphan Banner" style="position:absolute;left:30px;top:490px;width:140px;height:36px">bye</div>` });
    const orphanNodeId = orphanNodeRes.created[0].id;
    await fetch(`${B}/api/comments`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ nodeId: orphanNodeId, text: "Check alignment" }) });
    // The user deletes the layer (an agent's delete would move the thread to the parent instead).
    await fetch(`${B}/api/nodes/${orphanNodeId}`, { method: "DELETE" });
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector("#comments-panel .cmt-row.orphaned .cmt-del"))`), "orphaned comment badge shown");
    assert.equal(await ui.evalJs(`document.querySelector("#comments-panel .cmt-row.orphaned strong.del")?.textContent`), "Orphan Banner");
    assert.match(await ui.evalJs(`document.querySelector("#comments-panel .cmt-row.orphaned .cmt-del")?.title || ""`), /Removed in step \d+/);
    await ui.evalJs(`document.querySelector('#comments-panel [data-restore-orphan]').click()`);
    await waitFor(() => ui.evalJs(`!document.querySelector("#comments-panel .cmt-row.orphaned")`), "Restore recovers deleted layer & clears orphan state");
  });

  await t.test("comment tool: dot only after placing, dotted target outline, anchored avatar pin", async () => {
    const rowRes = await mcp(B, "write_html", { parentId: board, html: `<div data-name="Night Drive Synth" style="position:absolute;left:30px;top:200px;width:240px;height:52px;background:#18181b;color:#fff;padding:8px">Night Drive Synth</div>` });
    const rowId = rowRes.created[0].id;
    let postedId = "";
    try {
      await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${rowId}"]'))`), "row mounted");
      await pick(board);
      await ui.key("2", 8);
      await settle();
      await ui.evalJs(`select(null); localStorage.setItem("weft:user-name", "Abdul"); true`);
      const box = await ui.evalJs(`(() => {
        const r = document.querySelector('#world [data-node-id="${rowId}"]').getBoundingClientRect();
        return { left: r.left, top: r.top, width: r.width, height: r.height };
      })()`);
      const clickX = Math.round(box.left + box.width * 0.75);
      const clickY = Math.round(box.top + box.height * 0.5);

      await ui.key("c");
      await waitFor(() => ui.evalJs(`document.getElementById("stage").classList.contains("tool-comment")`), "comment tool active");
      await ui.move(clickX, clickY);
      await waitFor(() => ui.evalJs(`getComputedStyle(document.getElementById("comment-placing")).display !== "none" && document.getElementById("hover-box").classList.contains("cmt-target")`), "dotted outline shown on hover");
      assert.equal(await ui.evalJs(`Boolean(document.querySelector("#comment-placing .placing-dot") || document.querySelector("#comment-pins .cmt-dot"))`), false, "no dot shown while hovering before click");

      const beforePinCount = await ui.evalJs(`document.querySelectorAll("#comment-pins .cmt-pin").length`);
      await ui.click(clickX, clickY);
      await waitFor(() => ui.evalJs(`!document.getElementById("comment-thread").hidden && Boolean(document.querySelector("#comment-pins .cmt-dot")) && document.getElementById("hover-box").classList.contains("cmt-target")`), "draft dot, dotted outline, and composer shown");
      assert.equal(await ui.evalJs(`document.querySelector("#comment-thread .ct-comp .ct-av.me")?.textContent`), "A");
      assert.equal(await ui.evalJs(`document.querySelectorAll("#comment-pins .cmt-pin").length`), beforePinCount, "draft dot does not create a .cmt-pin before submit");

      const dotPos = await ui.evalJs(`(() => {
        const r = document.querySelector("#comment-pins .cmt-dot").getBoundingClientRect();
        return { x: r.left + r.width / 2, y: r.top + r.height / 2 };
      })()`);
      assert.ok(Math.abs(dotPos.x - clickX) <= 3 && Math.abs(dotPos.y - clickY) <= 3, "draft dot aligns with clicked position");

      await ui.type("Check track padding");
      await ui.evalJs(`document.querySelector('#comment-thread [data-ct="send"]').click()`);
      await waitFor(() => ui.evalJs(`document.querySelectorAll("#comment-pins .cmt-pin").length === ${beforePinCount + 1} && !document.querySelector("#comment-pins .cmt-dot")`), "posted avatar pin replaces draft dot");
      assert.equal(await ui.evalJs(`document.getElementById("hover-box").classList.contains("cmt-target")`), false, "dotted target cleared after submit");

      postedId = await ui.evalJs(`activeThreadId`);
      const pinInfo = await ui.evalJs(`(() => {
        const el = document.querySelector('#comment-pins [data-pin-id="${postedId}"]');
        const r = el.getBoundingClientRect();
        return { text: el.textContent, radius: getComputedStyle(el).borderRadius, x: r.left + r.width / 2, y: r.top + r.height / 2 };
      })()`);
      assert.equal(pinInfo.text, "A", "placed pin displays placer avatar initial");
      assert.equal(pinInfo.radius, "999px", "placed pin is circular");
      assert.ok(Math.abs(pinInfo.x - clickX) <= 3 && Math.abs(pinInfo.y - clickY) <= 3, "placed avatar pin sits at clicked point");

      const saved = (await (await fetch(`${B}/api/comments`)).json()).find((c) => c.id === postedId);
      assert.ok(saved.anchorX > 0.65 && saved.anchorX < 0.85, "anchorX persisted on server");
      assert.ok(saved.anchorY > 0.35 && saved.anchorY < 0.65, "anchorY persisted on server");
    } finally {
      await ui.evalJs(`setTool?.("select"); window.weft?.closeCommentThread?.(); localStorage.removeItem("weft:user-name"); true`).catch(() => {});
      if (postedId) await fetch(`${B}/api/comments/${encodeURIComponent(postedId)}`, { method: "DELETE" }).catch(() => {});
      await fetch(`${B}/api/nodes/${encodeURIComponent(rowId)}`, { method: "DELETE" }).catch(() => {});
    }
  });
  await t.test("multi-select: marquee, Shift+click, move together, nudge, duplicate, delete, Ctrl+A", async () => {
    const ab = await mcp(B, "create_artboard", { name: "Multi", width: 600, height: 400 });
    const made = await mcp(B, "write_html", { parentId: ab.id, html: [
      `<div data-name="Box A" style="position:absolute;left:200px;top:60px;width:80px;height:60px;background:#36f"></div>`,
      `<div data-name="Box B" style="position:absolute;left:320px;top:60px;width:80px;height:60px;background:#f60"></div>`,
      `<div data-name="Box C" style="position:absolute;left:200px;top:260px;width:80px;height:60px;background:#0a0"></div>`,
    ].join("") });
    const [A, Bx, C] = made.created.map((c) => c.id);
    const multi = () => ui.evalJs(`JSON.stringify(window.weft ? (${"window.__multi = document.querySelectorAll('#world .is-selected').length"}, [...document.querySelectorAll('#world .is-selected')].map((e) => e.dataset.nodeId).sort()) : [])`).then(JSON.parse);
    const styles = async (id) => (await nodeBy((n) => n.id === id)).styles;
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${C}"]'))`), "boxes on the canvas");
    await pick(ab.id);
    await ui.key("2", 8); // Shift+2: zoom to the artboard
    await settle();
    await ui.key("Escape");
    await waitFor(async () => (await uiSel()) === null, "nothing selected");

    // Marquee from the artboard's background over A and B (not C) selects those two.
    let a = await nodeRect(A), b = await nodeRect(Bx);
    const board = await nodeRect(ab.id);
    await ui.drag(board.x + 8, board.y + 8, b.x + b.w + 10, b.y + b.h + 10);
    await waitFor(async () => JSON.stringify(await multi()) === JSON.stringify([A, Bx].sort()), "A and B selected by the marquee");
    assert.equal(await ui.evalJs(`document.getElementById("sel-box").classList.contains("multi")`), true, "multi mode active without outer union outline");
    assert.equal(await ui.evalJs(`getComputedStyle(document.getElementById("sel-box")).outlineStyle`), "none", "no giant outer union rectangle in multi-select");
    assert.equal(await ui.evalJs(`getComputedStyle(document.getElementById("sel-size")).display`), "none", "no giant union size badge in multi-select");
    assert.equal(await ui.evalJs(`[...document.querySelectorAll("#multi-boxes .multi-box")].filter((e) => e.style.display !== "none").length`), 2);
    assert.equal(await ui.evalJs(`[...document.querySelectorAll("#multi-boxes .multi-box .mb-size")].filter((e) => getComputedStyle(e).display !== "none").map((e) => e.textContent).join("|")`), "80 × 60|80 × 60", "each selected layer shows its own clean dimension pill");
    assert.match(await ui.evalJs(`document.querySelector("#inspector .sec-h")?.textContent || ""`), /2 layers selected/);
    assert.equal(await ui.evalJs(`document.querySelector("#right-head .right-title").textContent`), "2 layers");
    assert.equal(await ui.evalJs(`document.querySelector('#right-head [data-action="preview"]')`), null, "no Preview for several layers");
    assert.equal(await ui.evalJs(`document.getElementById("ctx-bar")`), null, "no floating context bar in multi-select");
    assert.equal(await ui.evalJs(`Boolean(document.querySelector('#inspector [data-action="align-op"][data-op="left"]'))`), true, "multi-select inspector shows align tools");

    // Dragging one of them moves both, as one undo step.
    // Counted by id: the history is capped, so its length can stay the same when a step is added.
    const before = new Set((await (await fetch(`${B}/api/history`)).json()).entries.map((e) => e.id));
    a = await nodeRect(A);
    const z = await ui.evalJs("view.z");
    await ui.drag(a.cx, a.cy, a.cx + 40 * z, a.cy + 20 * z);
    await waitFor(async () => (await styles(A)).left === "240px" && (await styles(Bx)).left === "360px", "both moved");
    assert.equal((await styles(A)).top, "80px");
    assert.equal((await styles(Bx)).top, "80px");
    assert.equal((await styles(C)).left, "200px", "C stayed");
    const hist = (await (await fetch(`${B}/api/history`)).json()).entries;
    assert.equal(hist.filter((e) => !before.has(e.id)).length, 1, "one history entry for the move");
    assert.match(JSON.stringify(hist.at(-1)), /2 layers/);

    // Shift+click adds C, then takes B out.
    const shiftClick = async (r) => { await ui.move(r.cx, r.cy); await ui.mouse("mousePressed", r.cx, r.cy, { modifiers: 8 }); await ui.mouse("mouseReleased", r.cx, r.cy, { modifiers: 8 }); };
    await shiftClick(await nodeRect(C));
    await waitFor(async () => (await multi()).length === 3, "C added");
    await shiftClick(await nodeRect(Bx));
    await waitFor(async () => JSON.stringify(await multi()) === JSON.stringify([A, C].sort()), "B taken out");

    // Arrow keys nudge everything selected.
    await ui.key("ArrowRight");
    await waitFor(async () => (await styles(A)).left === "241px" && (await styles(C)).left === "201px", "nudged together");
    assert.equal((await styles(Bx)).left, "360px");

    // Ctrl+D duplicates both and selects the copies; Delete removes them; one undo brings both back.
    await ui.key("d", 2);
    await waitFor(async () => { const m = await multi(); return m.length === 2 && !m.includes(A) && !m.includes(C); }, "copies selected");
    const copies = await multi();
    await ui.key("Delete");
    await waitFor(async () => !(await nodeBy((n) => copies.includes(n.id))), "copies deleted");
    assert.equal(await uiSel(), null);
    await ui.key("z", 2);
    await waitFor(async () => (await nodes()).filter((n) => copies.includes(n.id)).length === 2, "one undo restores both copies");

    // Ctrl+A selects the layers at the same level; Escape clears.
    await pick(A);
    await ui.key("a", 2);
    await waitFor(async () => (await multi()).length === (await nodes()).filter((n) => n.parentId === ab.id).length, "all siblings selected");
    await ui.key("Escape");
    await waitFor(async () => (await multi()).length === 0, "cleared");

    // Shift+click in the Layers panel toggles a layer into the selection.
    await pick(A);
    await ui.evalJs(`document.querySelector('#layers .row[data-id="${C}"]').dispatchEvent(new MouseEvent("click", { bubbles: true, shiftKey: true }))`);
    await waitFor(async () => JSON.stringify(await multi()) === JSON.stringify([A, C].sort()), "row Shift+click adds C");
    assert.equal(await ui.evalJs(`document.querySelectorAll("#layers .row.sel").length`), 2);

    // From empty canvas the marquee selects artboards.
    await ui.key("Escape");
    const ab2 = await nodeRect(ab.id);
    await ui.drag(ab2.x - 30, ab2.y + ab2.h + 30, ab2.x + 40, ab2.y + ab2.h - 40);
    await waitFor(async () => (await multi()).includes(ab.id) || (await uiSel()) === ab.id, "artboard selected by a marquee from empty canvas");
    await ui.key("Escape");
    await mcp(B, "manage_nodes", { action: "delete", nodeIds: [ab.id] });
  });

  await t.test("smart guides & auto-alignment: HUD toggle, center snap, Ctrl bypass, align/distribute & undo", async () => {
    const ab = await mcp(B, "create_artboard", { name: "Align Test", x: 1800, y: 0, width: 400, height: 300 });
    const made = await mcp(B, "write_html", {
      parentId: ab.id,
      html: [
        `<div style="position:absolute;left:20px;top:40px;width:80px;height:40px;background:#e2e8f0">C1</div>`,
        `<div style="position:absolute;left:147px;top:120px;width:100px;height:40px;background:#cbd5e1">C2</div>`,
        `<div style="position:absolute;left:300px;top:64px;width:80px;height:40px;background:#94a3b8">C3</div>`,
      ].join(""),
    });
    const [c1, c2, c3] = made.created.map((x) => x.id);
    const styles = async (id) => (await nodeBy((n) => n.id === id)).styles;
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${c3}"]'))`), "align test layers on canvas");
    await pick(ab.id);
    await ui.key("2", 8); // Shift+2 zoom to artboard
    await settle();

    // HUD Guides toggle + Alt+Shift+G
    assert.equal(await ui.evalJs(`document.getElementById("guides-btn").classList.contains("snap-on")`), true);
    await ui.evalJs(`document.getElementById("guides-btn").click()`);
    await waitFor(() => ui.evalJs(`!document.getElementById("guides-btn").classList.contains("snap-on")`), "guides toggled off");
    await ui.key("g", 9); // Alt (1) + Shift (8) + G
    await waitFor(() => ui.evalJs(`document.getElementById("guides-btn").classList.contains("snap-on")`), "guides toggled back on with Alt+Shift+G");

    // Drag C2 near parent center (left 147 -> +3 -> 150) and inspect SVG guide overlay mid-drag
    await pick(c2);
    const z = await ui.evalJs("view.z");
    let r2 = await nodeRect(c2);
    await ui.move(r2.cx, r2.cy);
    await ui.mouse("mousePressed", r2.cx, r2.cy);
    await ui.move(r2.cx + 3 * z, r2.cy, 1);
    await sleep(60);
    const overlayState = await ui.evalJs(`(() => ({
      display: getComputedStyle(document.getElementById("guides-overlay")).display,
      lines: document.querySelectorAll("#guides-svg line").length,
      centerText: document.querySelector("#guides-badges .guide-pill.center")?.textContent || "",
    }))()`);
    assert.equal(overlayState.display, "block", "smart guide overlay shown while dragging");
    assert.ok(overlayState.lines >= 1, "SVG snap line rendered");
    assert.equal(overlayState.centerText, "Page center");
    await ui.mouse("mouseReleased", r2.cx + 3 * z, r2.cy);
    await waitFor(async () => (await styles(c2)).left === "150px", "C2 snapped to parent horizontal center");

    // Ctrl+drag bypasses snapping (press first, then hold Ctrl during drag)
    r2 = await nodeRect(c2);
    await ui.move(r2.cx, r2.cy);
    await ui.mouse("mousePressed", r2.cx, r2.cy);
    for (let i = 1; i <= 4; i++) {
      await ui.send("Input.dispatchMouseEvent", { type: "mouseMoved", x: r2.cx + (3 * z * i) / 4, y: r2.cy, button: "left", buttons: 1, modifiers: 2 });
      await sleep(16);
    }
    await ui.mouse("mouseReleased", r2.cx + 3 * z, r2.cy, { modifiers: 2 });
    await waitFor(async () => (await styles(c2)).left === "153px", "Ctrl+drag bypassed center snap");

    // Multi-select C1, C2, C3 -> Inspector Align Top & Distribute H + Undo
    await pick(c1);
    await ui.key("a", 2);
    await waitFor(() => ui.evalJs(`document.querySelectorAll("#world .is-selected").length === 3`), "3 layers selected");
    await ui.evalJs(`document.querySelector('#inspector [data-action="align-op"][data-op="top"]').click()`);
    await waitFor(async () => (await styles(c2)).top === "40px" && (await styles(c3)).top === "40px", "all aligned to top");
    await ui.evalJs(`document.querySelector('#inspector [data-action="align-op"][data-op="distribute-h"]').click()`);
    await waitFor(async () => (await styles(c2)).left === "150px", "evenly distributed horizontally");
    await ui.key("z", 2); // Ctrl+Z undoes distribute in 1 step
    await waitFor(async () => (await styles(c2)).left === "153px", "one undo restores pre-distribute position");

    // Inspector Artboard scope -> Align Middle
    await ui.evalJs(`document.querySelector('#inspector [data-action="align-scope"][data-scope="parent"]').click()`);
    await waitFor(() => ui.evalJs(`document.querySelector('#inspector [data-action="align-scope"][data-scope="parent"]').classList.contains("on")`), "scope switched to Artboard");
    await ui.evalJs(`document.querySelector('#inspector [data-action="align-op"][data-op="middle"]').click()`);
    await waitFor(async () => (await styles(c1)).top === "130px" && (await styles(c2)).top === "130px" && (await styles(c3)).top === "130px", "aligned middle to artboard");

    await ui.key("Escape");
    await mcp(B, "manage_nodes", { action: "delete", nodeIds: [ab.id] });
  });

  await t.test("progressive MCP agent loading: clean blank canvas, dot strip scaling on zoom-out, cursor & cleanup", async () => {
    const startPage = await ui.evalJs("S.rootId");
    const emptyPg = await mcp(B, "pages", { action: "create", name: "Loading Empty Page" });
    await waitFor(() => ui.evalJs(`S?.rootId === ${JSON.stringify(emptyPg.id)}`), "switched to empty page");
    await mcp(B, "agent_session", { action: "finish" });
    await waitFor(() => ui.evalJs("S?.nodes?.[S.rootId]?.children.length === 0 && Boolean(document.querySelector(\"#layers .layers-empty-card\"))"), "blank page settled");

    const callNamed = async (tool, args = {}) => {
      const headers = { "content-type": "application/json", accept: "application/json, text/event-stream", "x-weft-client": "loading-agent" };
      await fetch(`${B}/mcp`, { method: "POST", headers, body: JSON.stringify({ jsonrpc: "2.0", id: 1, method: "initialize", params: { protocolVersion: "2025-03-26", capabilities: {}, clientInfo: { name: "Claude", version: "1" } } }) });
      const res = await fetch(`${B}/mcp`, { method: "POST", headers, body: JSON.stringify({ jsonrpc: "2.0", id: 2, method: "tools/call", params: { name: tool, arguments: args } }) });
      const raw = await res.text();
      const line = raw.split(/\r?\n/).find((l) => l.startsWith("data: "));
      const body = JSON.parse(line ? line.slice(6) : raw);
      if (body.error || body.result?.isError) throw new Error(body.error?.message || "MCP call failed");
      return JSON.parse(body.result.content[0].text);
    };

    // 1. Pre-layer MCP call activates topbar pill while keeping blank canvas free of any ghost card
    await callNamed("root_css", { action: "update", css: ":root { --brand: #d96b43; }" });
    await waitFor(() => ui.evalJs(`(() => {
      const chip = document.getElementById("top-agent-chip");
      const ghost = document.querySelector("#agents .agent-ghost");
      return Boolean(chip && !chip.hidden && !ghost);
    })()`), "top chip shown without canvas ghost card on node-less MCP call");
    const preState = await ui.evalJs(`({
      status: document.getElementById("agent-status")?.textContent,
      pill: Boolean(document.querySelector("#top-agent-chip .agent-live-pill")),
      avatar: document.querySelector("#top-agent-chip .agent-avatar")?.title,
    })`);
    assert.match(preState.status || "", / is editing$/, "the footer names the working agent");
    assert.equal(preState.pill, false, "just the avatar in the top bar: the cursor says what the agent does");
    assert.match(preState.avatar || "", /Setting tokens/, "the avatar tooltip says it");

    // 2. Artboard scaffold renders dot strip above artboard (no ring, shimmer or pill covering the artboard)
    const ab = await callNamed("create_artboard", { name: "Hero Shell", width: 800, height: 500, styles: { backgroundColor: "#ffffff" } });
    await waitFor(() => ui.evalJs(`!document.querySelector("#agents .agent-ab-ring") && document.querySelectorAll("#agents .agent-dots i").length === 32`), "dot strip rendered on empty artboard, no ring");
    const scaffoldInfo = await ui.evalJs(`({
      hasShimmer: Boolean(document.querySelector("#agents .agent-shimmer")),
      hasBox: Boolean(document.querySelector("#agents .agent-box")),
    })`);
    assert.equal(scaffoldInfo.hasShimmer, false, "no shimmer card covering artboard");
    assert.equal(scaffoldInfo.hasBox, false, "no box overlay covering artboard");

    // 2b. start_section draws a plain outlined box for just the next section in the layout itself, at the top of the empty artboard
    await callNamed("agent_session", { action: "start_section", parentId: ab.id, name: "Hero", height: 200 });
    const abSel = `'#world [data-node-id=' + JSON.stringify(${JSON.stringify(ab.id)}) + ']'`;
    await waitFor(() => ui.evalJs(`document.querySelectorAll("#world .weft-pending").length === 1`), "wireframe for the next section");
    const ph = await ui.evalJs(`(() => {
      const ab = document.querySelector(${abSel});
      const el = ab.querySelector(":scope > .weft-pending");
      const p = el.getBoundingClientRect(), a = ab.getBoundingClientRect();
      return { inLayout: Boolean(el), name: el.dataset.pendingFor,
        pill: document.querySelector("#top-agent-chip .agent-avatar")?.title, overlay: Boolean(document.querySelector("#agents .agent-shimmer, #agents .agent-box")),
        top: p.top - a.top, w: p.width - a.width, h: p.height / view.z, layers: S.nodes[${JSON.stringify(ab.id)}].children.length };
    })()`);
    assert.equal(ph.name, "Hero");
    assert.equal(ph.overlay, false, "no overlay card");
    assert.equal(ph.layers, 0, "the wireframe is not a layer");
    assert.match(ph.pill || "", /Starting Hero/);
    assert.ok(Math.abs(ph.top) < 2 && Math.abs(ph.w) < 2 && Math.abs(ph.h - 200) < 2, `wireframe fills the artboard top: ${JSON.stringify(ph)}`);
    // The agent's Figma-style cursor points into the box it is forming, named with what it writes.
    // (The box may be off-screen here: the cursor then waits at the canvas edge nearest to it.)
    await waitFor(() => ui.evalJs(`window.weft.overlay.agents.cursors.some((c) => c.nodeId === ${JSON.stringify(ab.id)} && /Hero/.test(c.sub)) && document.querySelectorAll("#agents .agent-cursor").length === 1`), "agent cursor at the forming section");

    // 3. write_html streams children cleanly without canvas overlays or toast spam, and dot strip scales down on zoom-out so it never overflows artboard width
    const wrote = await callNamed("write_html", { parentId: ab.id, html: `<div data-name="Hero" style="padding:32px;font-size:24px;color:#111318">Ready</div>` });
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id=' + JSON.stringify(${JSON.stringify(wrote.created[0].id)}) + ']'))`), "streamed child rendered");
    await waitFor(() => ui.evalJs(`!document.querySelector("#world .weft-pending")`), "write_html replaces the wireframe");
    // The new layers build in: outline of their box first, then their content, then plain layers again.
    const heroSel = `'#world [data-node-id=' + JSON.stringify(${JSON.stringify(wrote.created[0].id)}) + ']'`;
    await waitFor(() => ui.evalJs(`document.querySelector(${heroSel})?.classList.contains("wn-mcp-wire") || document.querySelector(${heroSel})?.classList.contains("wn-mcp-reveal")`), "new layer starts as an outline");
    await waitFor(() => ui.evalJs(`(() => { const el = document.querySelector(${heroSel}); return Boolean(el) && !el.classList.contains("wn-mcp-wire") && !el.classList.contains("wn-mcp-reveal") && getComputedStyle(el).color !== "rgba(0, 0, 0, 0)"; })()`), "content filled in");
    // The next wireframe goes below what is already there.
    await callNamed("agent_session", { action: "start_section", parentId: ab.id, name: "Features", height: 120 });
    await waitFor(() => ui.evalJs(`(() => {
      const p = document.querySelector("#world .weft-pending")?.getBoundingClientRect();
      const hero = document.querySelector('#world [data-node-id=' + JSON.stringify(${JSON.stringify(wrote.created[0].id)}) + ']').getBoundingClientRect();
      return Boolean(p && Math.abs(p.top - hero.bottom) < 2);
    })()`), "next wireframe sits below the written section");
    const toastMsg = await ui.evalJs(`document.getElementById("toast")?.textContent || ""`);
    assert.equal(toastMsg.includes("Updated by agent"), false, "no noisy Updated by agent toast spam during MCP writes");

    // Zoom out with Ctrl+wheel and confirm dot strip shrinks so it never overlaps adjacent artboards
    const dotW100 = await ui.evalJs(`document.querySelector("#agents .agent-dots")?.getBoundingClientRect().width || 0`);
    for (let i = 0; i < 4; i++) {
      await ui.send("Input.dispatchMouseEvent", { type: "mouseWheel", x: 700, y: 400, deltaX: 0, deltaY: 160, modifiers: 2 });
    }
    await waitFor(() => ui.evalJs(`view.z < 0.45 && view.z > 0.12`), "zoomed out cleanly");
    const zoomFit = await ui.evalJs(`(() => {
      const dots = document.querySelector("#agents .agent-dots");
      const ring = document.querySelector(${abSel});
      if (!dots || !ring) return null;
      const dr = dots.getBoundingClientRect();
      const rr = ring.getBoundingClientRect();
      return { z: view.z, dotW: dr.width, abW: rr.width };
    })()`);
    assert.ok(zoomFit && zoomFit.dotW < dotW100 && zoomFit.dotW <= zoomFit.abW, `dot strip (${zoomFit?.dotW} vs ${dotW100} at 100%) shrinks below zoomed artboard width (${zoomFit?.abW}) at z=${zoomFit?.z}`);
    await ui.key("0", 8); // Shift+0 restores 100%

    // 4. finish_working_on_nodes resets status & clears all overlays
    await callNamed("agent_session", { action: "finish" });
    await waitFor(() => ui.evalJs(`(() => {
      const chip = document.getElementById("top-agent-chip");
      const st = document.getElementById("agent-status")?.textContent;
      return Boolean(chip?.hidden && st === "Ready for agents" && !document.querySelector("#agents .agent-dots") && !document.querySelector("#agents .agent-cursor") && !document.querySelector("#world .weft-pending"));
    })()`), "all loading overlays and top chip cleared on finish");

    await mcp(B, "pages", { action: "switch", pageId: startPage });
    await waitFor(() => ui.evalJs(`S?.rootId === ${JSON.stringify(startPage)}`), "restored starting page");
    await mcp(B, "pages", { action: "delete", pageId: emptyPg.id });
    await mcp(B, "agent_session", { action: "finish" });
  });

  await t.test("held and mistimed keys: Delete / Ctrl+D / arrows repeat safely; gestures and comment threads block edits", async () => {
    // Auto-repeat: one keyDown, then repeats flagged autoRepeat (as a held key sends them), then keyUp.
    const hold = async (k, code, keyCode, repeats, modifiers = 0) => {
      const base = { key: k, code, windowsVirtualKeyCode: keyCode, modifiers };
      await ui.send("Input.dispatchKeyEvent", { type: "rawKeyDown", ...base });
      for (let i = 0; i < repeats; i++) await ui.send("Input.dispatchKeyEvent", { type: "rawKeyDown", autoRepeat: true, ...base });
      await ui.send("Input.dispatchKeyEvent", { type: "keyUp", ...base });
    };
    const ab = await mcp(B, "create_artboard", { name: "Held keys", width: 600, height: 400 });
    await mcp(B, "write_html", { parentId: ab.id, html: `<div data-name="Held outer" style="position:absolute;left:40px;top:40px;width:300px;height:300px;background:#eee"><div data-name="Held inner" style="position:absolute;left:100px;top:100px;width:50px;height:50px;background:#f00"></div></div>` });
    const outer = (await nodeBy((n) => n.name === "Held outer")).id;
    const inner = (await nodeBy((n) => n.name === "Held inner")).id;
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${inner}"]'))`), "layers on the canvas");

    // Holding Delete deletes the selected layer only, not its parent and grandparent in turn.
    await pick(inner);
    await hold("Delete", "Delete", 46, 15);
    await waitFor(async () => !(await nodeBy((n) => n.id === inner)), "inner deleted");
    await sleep(600);
    assert.ok(await nodeBy((n) => n.id === outer), "the parent survives a held Delete");
    assert.ok(await nodeBy((n) => n.id === ab.id), "the artboard survives a held Delete");

    // Holding Ctrl+D makes one copy.
    await pick(outer);
    await hold("d", "KeyD", 68, 10, 2);
    await waitFor(async () => (await nodes()).filter((n) => n.name?.startsWith("Held outer")).length >= 2, "one duplicate");
    await sleep(600);
    assert.equal((await nodes()).filter((n) => n.name?.startsWith("Held outer")).length, 2, "a held Ctrl+D duplicates once");

    // Ten quick arrow presses move the layer 10px even though the server's patches lag behind the keys.
    await pick(outer);
    const left0 = parseFloat((await nodeBy((n) => n.id === outer)).styles.left);
    for (let i = 0; i < 10; i++) await ui.key("ArrowRight");
    await waitFor(async () => parseFloat((await nodeBy((n) => n.id === outer)).styles.left) === left0 + 10, "nudged 10px");
    await sleep(400);
    assert.equal(parseFloat((await nodeBy((n) => n.id === outer)).styles.left), left0 + 10);

    // Ctrl+Z right after arrows (before the nudge was sent) undoes the nudge instead of the step before it, with
    // the nudge landing afterwards; and the next arrow starts from where the undo left the layer.
    await ui.key("ArrowRight");
    await ui.key("ArrowRight");
    await ui.key("z", 2);
    await sleep(600);
    await synced();
    const afterUndo = parseFloat((await nodeBy((n) => n.id === outer)).styles.left);
    assert.notEqual(afterUndo, left0 + 12, "the nudge didn't land after the undo");
    await ui.key("ArrowRight");
    await waitFor(async () => parseFloat((await nodeBy((n) => n.id === outer)).styles.left) === afterUndo + 1, "the next nudge starts from the undone position");
    await sleep(400);
    assert.equal(parseFloat((await nodeBy((n) => n.id === outer)).styles.left), afterUndo + 1);

    // Ctrl+Z and Delete while the mouse is down on a layer (a drag about to start) do nothing.
    await ui.key("2", 8); // Shift+2: zoom to the selection so the press lands on it
    await settle();
    const v0 = (await state()).version;
    const r = await nodeRect(outer);
    await ui.move(r.x + 20, r.y + 20);
    await ui.mouse("mousePressed", r.x + 20, r.y + 20);
    assert.equal(await ui.evalJs("pointerHeld"), true, "the press is on the canvas");
    await ui.key("z", 2);
    await ui.key("Delete");
    await ui.mouse("mouseReleased", r.x + 20, r.y + 20);
    await sleep(500);
    assert.equal((await state()).version, v0, "no undo or delete happened mid-gesture");
    assert.ok(await nodeBy((n) => n.id === outer));

    // With a comment thread open (focus outside its text box), Delete doesn't delete the layer behind it.
    await pick(outer);
    await ui.evalJs(`openNewComment(${JSON.stringify(outer)}); document.activeElement?.blur(); true`);
    await waitFor(() => ui.evalJs(`!document.getElementById("comment-thread").hidden`), "comment thread open");
    await ui.key("Delete");
    await sleep(400);
    assert.ok(await nodeBy((n) => n.id === outer), "Delete with a thread open keeps the layer");
    await ui.key("Escape");
    await waitFor(() => ui.evalJs(`document.getElementById("comment-thread").hidden`), "thread closed");

    // A selection whose layer vanished locally (before the render that clears it) doesn't throw on Enter / arrows / Escape.
    await pick(outer);
    // (As an agent's delete patch leaves it: gone from S and from its parent, while `sel` still names it.)
    await ui.evalJs(`(() => { const id = ${JSON.stringify(outer)}, p = S.nodes[S.nodes[id].parentId]; p.children = p.children.filter((c) => c !== id); delete S.nodes[id]; return true; })()`);
    await ui.key("Enter");
    await ui.key("ArrowLeft");
    await ui.key("Escape");
    await mcp(B, "manage_nodes", { action: "delete", nodeIds: [outer] }); // and the server agrees, so the tab stays in sync
    await waitFor(async () => (await uiSel()) === null, "selection cleared");
  });

  await t.test("inspector: a half-typed field commits to its own layer; absolute keeps the spot; no negative sizes", async () => {
    const ab = await mcp(B, "create_artboard", { name: "Inspector target", width: 600, height: 400 });
    await mcp(B, "write_html", { parentId: ab.id, html: `<div data-name="Insp A" style="position:absolute;left:40px;top:40px;width:100px;height:80px;background:#36f"></div><div data-name="Insp B" style="position:absolute;left:300px;top:40px;width:100px;height:80px;background:#f60"></div><div data-name="Insp static parent" style="position:absolute;left:40px;top:200px;width:400px;height:150px;padding:0"><div data-name="Insp static wrap" style="padding:20px 0 0 30px"><div data-name="Insp static kid" style="width:50px;height:30px;background:#0a0"></div></div></div>` });
    const A = (await nodeBy((n) => n.name === "Insp A")).id, Bn = (await nodeBy((n) => n.name === "Insp B")).id;
    const kid = (await nodeBy((n) => n.name === "Insp static kid")).id;
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${kid}"]'))`), "layers on the canvas");
    await pick(ab.id);
    await ui.key("2", 8); // zoom to the artboard so A and B are both on screen
    await settle();
    await pick(A);
    await ui.evalJs(`document.querySelector('#right-tabs [data-tab="design"]').click(); true`); // an earlier test left another tab open
    await waitFor(() => ui.evalJs(`!document.getElementById("inspector").hidden`), "design tab");

    // Type a width for A, then click B on the canvas without pressing Enter: the width lands on A, not B.
    await ui.evalJs(`(() => { const el = document.querySelector('#inspector input[data-style="width"]'); el.focus(); el.select(); return true; })()`);
    await ui.type("240");
    assert.equal(await ui.evalJs(`document.activeElement?.value`), "240", "typed into the width field");
    const b = await nodeRect(Bn);
    await ui.click(b.x + b.w / 2, b.y + b.h / 2);
    await waitFor(async () => (await uiSel()) === Bn, "the click selected B");
    await waitFor(async () => (await nodeBy((n) => n.id === A)).styles.width === "240px", "A gets the typed width");
    await sleep(300);
    assert.equal((await nodeBy((n) => n.id === Bn)).styles.width, "100px", "B (selected by the click) keeps its width");

    // Switching a static layer to absolute keeps it where it was inside its (static) parent.
    await pick(kid);
    const before = await nodeRect(kid);
    await ui.evalJs(`(() => { const s = document.querySelector('#inspector select[data-style="position"]'); s.focus(); s.value = "absolute"; s.dispatchEvent(new Event("change", { bubbles: true })); s.blur(); return true; })()`);
    await waitFor(async () => (await nodeBy((n) => n.id === kid)).styles.position === "absolute", "absolute");
    await settle();
    const after = await nodeRect(kid);
    assert.ok(Math.abs(after.x - before.x) < 2 && Math.abs(after.y - before.y) < 2, `layer stayed put (${JSON.stringify(before)} → ${JSON.stringify(after)})`);

    // Negative sizes: typed values are refused, arrow-stepping stops at 0.
    await pick(A);
    await ui.evalJs(`(() => { const el = document.querySelector('#inspector input[data-style="borderRadius"]'); el.focus(); el.value = "-8"; el.dispatchEvent(new Event("change", { bubbles: true })); el.blur(); return true; })()`);
    await sleep(300);
    assert.notEqual((await nodeBy((n) => n.id === A)).styles.borderRadius, "-8px", "negative radius refused");
    await ui.evalJs(`(() => { const el = document.querySelector('#inspector input[data-style="borderRadius"]'); el.focus(); el.value = "0"; el.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true })); return el.value; })()`).then((v) => assert.equal(v, "0", "ArrowDown at 0 stays 0"));
    await ui.evalJs(`document.activeElement?.blur(); true`);
  });

  await t.test("stale-project writes are refused; text edits don't silently overwrite; agent undo is named", async () => {
    const ab = await mcp(B, "create_artboard", { name: "Two windows", width: 600, height: 300 });
    await mcp(B, "write_html", { parentId: ab.id, html: `<p data-name="Shared text" style="position:absolute;left:40px;top:40px;font-size:24px">Original</p>` });
    const p = (await nodeBy((n) => n.name === "Shared text")).id;
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${p}"]'))`), "text on the canvas");

    // A change sent for a project that is no longer open is refused, with a toast.
    const v0 = (await state()).version;
    const realId = await ui.evalJs("shownProject");
    await ui.evalJs(`shownProject = "someone-elses-project"; true`);
    await ui.evalJs(`api("PATCH", "/api/nodes/${p}", { name: "Should not land" }).then(() => true)`);
    await ui.evalJs(`shownProject = ${JSON.stringify(realId)}; true`);
    assert.match(await ui.evalJs(`document.getElementById("toast").textContent`), /no longer open/);
    assert.equal((await state()).version, v0, "nothing changed on the server");

    // Typing into a text layer while an agent rewrites it asks before replacing the agent's text.
    await pick(ab.id);
    await ui.key("2", 8);
    await settle();
    const r = await nodeRect(p);
    await ui.click(r.cx, r.cy);
    await ui.click(r.cx, r.cy, 2);
    await waitFor(() => ui.evalJs("editingId"), "editing");
    await ui.type("Mine");
    await mcp(B, "update_node", { updates: [{ nodeId: p, text: "Theirs" }] });
    await waitFor(async () => (await nodeBy((n) => n.id === p)).text === "Theirs", "agent's text on the server");
    await waitFor(() => ui.evalJs(`S.nodes[${JSON.stringify(p)}].text === "Theirs"`), "agent's text reached the tab");
    await ui.evalJs(`window.__confirms = []; window.confirm = (m) => { window.__confirms.push(m); return false; }; true`);
    await ui.key("Enter");
    await waitFor(() => ui.evalJs("window.__confirms.length === 1"), "asked before overwriting");
    assert.match(await ui.evalJs("window.__confirms[0]"), /Someone else changed this text/);
    await sleep(300);
    assert.equal((await nodeBy((n) => n.id === p)).text, "Theirs", "declining keeps the other edit");
    await ui.evalJs("delete window.confirm; true");

    // Ctrl+Z right after an agent's edit says whose edit it undid.
    await mcp(B, "update_node", { updates: [{ nodeId: p, name: "Agent renamed" }] });
    await waitFor(() => ui.evalJs(`window.weft.history.entries[window.weft.history.cursor]?.source === "mcp"`), "agent step is the latest");
    await ui.evalJs("select(null)");
    await ui.key("z", 2);
    await waitFor(() => ui.evalJs(`/^Undid .*'s “/.test(document.getElementById("toast").textContent)`), "undo names the agent's step");
    await waitFor(async () => (await nodeBy((n) => n.id === p)).name === "Shared text", "agent rename undone");
  });

  await t.test("double submits, failed dialogs, IME Enter and leaving mid-edit don't lose or repeat input", async () => {
    const ab = await mcp(B, "create_artboard", { name: "Input safety", width: 600, height: 300 });
    await mcp(B, "write_html", { parentId: ab.id, html: `<p data-name="Leave text" style="position:absolute;left:40px;top:40px;font-size:24px">Before</p>` });
    const p = (await nodeBy((n) => n.name === "Leave text")).id;
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${p}"]'))`), "text on the canvas");

    // Ctrl+Enter twice (or a double-click on Comment) posts one comment.
    const commentList = async () => (await (await fetch(`${B}/api/comments`)).json()) as any[];
    const before = (await commentList()).length;
    await ui.evalJs(`openNewComment(${JSON.stringify(p)}); true`);
    await waitFor(() => ui.evalJs(`Boolean(document.getElementById("ct-input"))`), "comment box");
    await ui.evalJs(`(() => { const ta = document.getElementById("ct-input"); ta.value = "Only once"; ta.dispatchEvent(new Event("input", { bubbles: true })); const b = document.querySelector('[data-ct="send"]'); b.click(); b.click(); return true; })()`);
    await waitFor(async () => (await commentList()).length > before, "comment posted");
    await sleep(500);
    const after = (await commentList()).filter((c) => c.messages?.[0]?.text === "Only once");
    assert.equal(after.length, 1, "a double-click posts one comment");
    await ui.key("Escape");

    // A New project dialog whose request fails stays open with the typed name.
    await ui.key("p", 10);
    await waitFor(() => ui.evalJs(`!document.getElementById("dashboard").hidden`), "dashboard");
    await ui.evalJs(`document.getElementById("dash-new").click(); true`);
    await waitFor(() => ui.evalJs(`Boolean(document.getElementById("dash-modal-input"))`), "new project dialog");
    await ui.evalJs(`(() => { window.__realFetch = window.fetch; window.fetch = (u, o) => (String(u) === "/api/projects" && o?.method === "POST" ? Promise.resolve(new Response(JSON.stringify({ error: "disk full" }), { status: 500, headers: { "content-type": "application/json" } })) : window.__realFetch(u, o)); const i = document.getElementById("dash-modal-input"); i.value = "Keep this name"; document.getElementById("dash-modal-ok").click(); return true; })()`);
    await sleep(400);
    assert.equal(await ui.evalJs(`document.getElementById("dash-modal").hidden`), false, "the dialog stays open after a failure");
    assert.equal(await ui.evalJs(`document.getElementById("dash-modal-input")?.value`), "Keep this name", "with the typed name");
    await ui.evalJs(`window.fetch = window.__realFetch; document.getElementById("dash-modal-cancel").click(); true`);
    await ui.key("Escape");
    await waitFor(() => ui.evalJs(`document.getElementById("dashboard").hidden`), "back on the canvas");

    // Enter while an IME is composing doesn't end a text edit.
    await pick(ab.id);
    await ui.key("2", 8);
    await settle();
    const r = await nodeRect(p);
    await ui.click(r.cx, r.cy);
    await ui.click(r.cx, r.cy, 2);
    await waitFor(() => ui.evalJs("editingId"), "editing");
    await ui.evalJs(`document.querySelector('#world [data-node-id="${p}"]').dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", keyCode: 229, isComposing: true, bubbles: true })); true`);
    assert.ok(await ui.evalJs("editingId"), "still editing after a composing Enter");

    // Leaving the page mid-edit commits what was typed.
    await ui.type("After");
    await ui.evalJs(`window.dispatchEvent(new PageTransitionEvent("pagehide")); window.dispatchEvent(new PageTransitionEvent("pageshow")); true`);
    await waitFor(async () => (await nodeBy((n) => n.id === p)).text === "After", "the edit reached the server");
  });

  await t.test("dropping and pasting files: raw uploads, cascades, non-images, stray drops, covered canvas, failed layers", async () => {
    const ab = await mcp(B, "create_artboard", { name: "Drops", width: 800, height: 600 });
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${ab.id}"]'))`), "artboard on the canvas");
    await pick(ab.id);
    await ui.key("2", 8);
    await settle();
    const assets = async () => (await (await fetch(`${B}/api/assets`)).json()) as any[];
    const images = async () => (await nodes()).filter((n) => n.tag === "img" && n.parentId === ab.id);
    // Helpers in the page: a small PNG file, and a synthetic file drop at a point on a target.
    await ui.evalJs(`(() => {
      window.__png = (name) => new Promise((res) => { const c = document.createElement("canvas"); c.width = 40; c.height = 30; c.getContext("2d").fillRect(0, 0, 40, 30); c.toBlob((b) => res(new File([b], name, { type: "image/png" })), "image/png"); });
      window.__drop = (target, files, x, y) => { const dt = new DataTransfer(); for (const f of files) dt.items.add(f); const ev = new DragEvent("drop", { dataTransfer: dt, clientX: x, clientY: y, bubbles: true, cancelable: true }); target.dispatchEvent(ev); return ev.defaultPrevented; };
      window.__uploads = []; window.__realFetch2 = window.fetch;
      window.fetch = (u, o) => { if (String(u).startsWith("/api/assets") && o?.method === "POST") window.__uploads.push(new Headers(o.headers).get("content-type")); return window.__realFetch2(u, o); };
      return true; })()`);
    const r = await nodeRect(ab.id);

    // Three images dropped at once: uploaded as raw image bodies (not base64 JSON), placed in a cascade.
    const before = (await images()).length;
    await ui.evalJs(`(async () => { const fs = [await __png("a.png"), await __png("b.png"), await __png("c.png")]; return __drop(document.getElementById("stage"), fs, ${r.x + 100}, ${r.y + 100}); })()`);
    await waitFor(async () => (await images()).length === before + 3, "three image layers");
    assert.deepEqual(await ui.evalJs("__uploads"), ["image/png", "image/png", "image/png"], "raw uploads with the image type");
    const lefts = new Set((await images()).slice(-3).map((n) => n.styles?.left));
    assert.equal(lefts.size, 3, "dropped images don't stack on one spot");

    // A text file dropped on the canvas adds nothing and says why.
    await ui.evalJs(`__drop(document.getElementById("stage"), [new File(["hi"], "notes.txt", { type: "text/plain" })], ${r.cx}, ${r.cy})`);
    await waitFor(() => ui.evalJs(`/Only images/.test(document.getElementById("toast").textContent)`), "non-image toast");

    // A file dropped outside the canvas (the layers panel) is caught instead of making the browser open it.
    const prevented = await ui.evalJs(`(async () => { const el = document.getElementById("layers") || document.body; const dt = new DataTransfer(); dt.items.add(await __png("stray.png")); const ov = new DragEvent("dragover", { dataTransfer: dt, bubbles: true, cancelable: true }); el.dispatchEvent(ov); return ov.defaultPrevented && __drop(el, [await __png("stray.png")], 10, 10); })()`);
    assert.equal(prevented, true, "stray file drops are prevented");

    // Pasting an image while the dashboard covers the canvas adds nothing to the hidden page.
    const n0 = (await images()).length;
    await ui.key("p", 10);
    await waitFor(() => ui.evalJs(`!document.getElementById("dashboard").hidden`), "dashboard");
    await ui.evalJs(`(async () => { const dt = new DataTransfer(); dt.items.add(await __png("pasted.png")); window.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true })); return true; })()`);
    await sleep(600);
    assert.equal((await images()).length, n0, "no layer added behind the dashboard");
    await ui.key("Escape");
    await waitFor(() => ui.evalJs(`document.getElementById("dashboard").hidden`), "back on the canvas");

    // If the layer can't be created, the uploaded asset is removed rather than left orphaned.
    const a0 = (await assets()).length;
    await ui.evalJs(`(() => { const f = window.fetch; window.__realFetch3 = f; window.fetch = (u, o) => (String(u) === "/api/nodes" && o?.method === "POST" ? Promise.resolve(new Response(JSON.stringify({ error: "nope" }), { status: 500, headers: { "content-type": "application/json" } })) : f(u, o)); return true; })()`);
    await ui.evalJs(`(async () => __drop(document.getElementById("stage"), [await __png("orphan.png")], ${r.cx}, ${r.cy}))()`);
    await waitFor(() => ui.evalJs(`/nope/.test(document.getElementById("toast").textContent)`), "failure toast");
    await waitFor(async () => (await assets()).length === a0, "asset removed again");
    await ui.evalJs(`window.fetch = window.__realFetch2; true`);
  });

  await t.test("connection trouble: unsaved moves snap back, hung requests time out, one offline notice, SSE reconnects, blur ends a drag, storage errors", async () => {
    const ab = await mcp(B, "create_artboard", { name: "Flaky", width: 600, height: 400 });
    await mcp(B, "write_html", { parentId: ab.id, html: `<div data-name="Mover" style="position:absolute;left:40px;top:40px;width:120px;height:80px;background:#4c7dff"></div>` });
    const id = (await nodeBy((n) => n.name === "Mover")).id;
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${id}"]'))`), "layer on the canvas");
    await pick(ab.id);
    await ui.key("2", 8);
    await settle();
    const toastText = () => ui.evalJs(`document.getElementById("toast").textContent`);
    const home = await nodeRect(id);
    const atHome = async () => { const now = await nodeRect(id); return Math.abs(now.x - home.x) < 1 && Math.abs(now.y - home.y) < 1; };

    // A move the server refuses doesn't stay on screen looking saved.
    let r = await nodeRect(id);
    await ui.click(r.cx, r.cy);
    await waitFor(async () => (await uiSel()) === id, "layer selected");
    await ui.evalJs(`(() => { window.__f = window.fetch; window.fetch = (u, o) => (o?.method === "PATCH" && String(u).startsWith("/api/nodes/") ? Promise.resolve(new Response(JSON.stringify({ error: "disk full" }), { status: 500, headers: { "content-type": "application/json" } })) : window.__f(u, o)); return true; })()`);
    await ui.drag(r.cx, r.cy, r.cx + 60, r.cy + 40);
    await waitFor(async () => /not saved/.test(await toastText()), "not-saved toast");
    await waitFor(atHome, "the layer went back");
    assert.equal((await nodeBy((n) => n.id === id)).styles.left, "40px");
    await ui.evalJs(`window.fetch = window.__f; true`);

    // A request the server never answers gives up with a message instead of hanging forever.
    await ui.evalJs(`(() => { window.__f = window.fetch; window.fetch = (u, o) => (String(u) === "/api/hang" ? new Promise((_, rej) => o.signal.addEventListener("abort", () => rej(new DOMException("aborted", "AbortError")))) : window.__f(u, o)); return true; })()`);
    const hung = await ui.evalJs(`api("POST", "/api/hang", {}, { timeoutMs: 300 }).then((v) => v === null)`);
    assert.equal(hung, true, "the hung request settles");
    assert.match(await toastText(), /didn't answer in time/);
    await ui.evalJs(`window.fetch = window.__f; true`);

    // Offline: one notice, not one error per edit; and a notice when it's back.
    await ui.evalJs(`(() => { window.__f = window.fetch; window.fetch = (u, o) => (String(u).startsWith("/api/nodes") ? Promise.reject(new TypeError("Failed to fetch")) : window.__f(u, o)); window.dispatchEvent(new Event("offline")); return true; })()`);
    await waitFor(async () => /Can't reach weft/.test(await toastText()), "offline notice");
    await ui.evalJs(`Promise.all([api("PATCH", "/api/nodes/x", {}), api("PATCH", "/api/nodes/y", {})]).then(() => true)`);
    assert.match(await toastText(), /Can't reach weft/, "edits made while offline don't each toast an error");
    await ui.evalJs(`window.fetch = window.__f; window.dispatchEvent(new Event("online")); true`);
    await waitFor(async () => /Connection is back/.test(await toastText()), "back online notice");

    // One malformed event doesn't throw; a connection the browser gave up on is started again.
    await ui.evalJs(`eventSource.dispatchEvent(new MessageEvent("presence", { data: "{not json" })); true`);
    const before = await ui.evalJs(`(() => { window.__es = eventSource; eventSource.close(); eventSource.dispatchEvent(new Event("error")); return document.getElementById("live-text").textContent; })()`);
    assert.match(before, /Disconnected/);
    await waitFor(() => ui.evalJs(`eventSource !== window.__es && eventSource.readyState === EventSource.OPEN`), "a new connection", 8000);
    await waitFor(async () => /Live/.test(await ui.evalJs(`document.getElementById("live-text").textContent`)), "live again");

    // weft itself stopped while the browser is online: the live connection drops, and edits made meanwhile get one
    // notice between them, not an error each.
    await ui.evalJs(`(() => { window.__toasts = []; window.__onToast = () => window.__toasts.push(document.getElementById("toast").textContent); weft.events.addEventListener("toast", window.__onToast); window.__f = window.fetch; window.fetch = (u, o) => (String(u).startsWith("/api/nodes") ? Promise.reject(new TypeError("Failed to fetch")) : window.__f(u, o)); eventSource.dispatchEvent(new Event("error")); return true; })()`);
    await ui.evalJs(`(async () => { for (let i = 0; i < 4; i++) await api("PATCH", "/api/nodes/x" + i, {}); return true; })()`);
    const downToasts = await ui.evalJs(`window.__toasts`);
    assert.equal(downToasts.length, 1, `one notice while weft is unreachable, got ${JSON.stringify(downToasts)}`);
    assert.match(downToasts[0], /Can't reach weft/);
    await ui.evalJs(`window.fetch = window.__f; eventSource.dispatchEvent(new Event("open")); weft.events.removeEventListener("toast", window.__onToast); true`);
    await waitFor(async () => /Connection is back/.test(await toastText()), "back once the live connection reopens");

    // Switching away mid-drag (alt-tab, a system dialog) ends the drag instead of leaving the editor busy.
    r = await nodeRect(id);
    await ui.move(r.cx, r.cy);
    await ui.mouse("mousePressed", r.cx, r.cy);
    for (let i = 1; i <= 4; i++) { await ui.move(r.cx + i * 10, r.cy + i * 5, 1); await sleep(16); }
    await waitFor(() => ui.evalJs("busy"), "dragging");
    await ui.evalJs(`window.dispatchEvent(new Event("blur")); true`);
    assert.equal(await ui.evalJs("busy"), false, "blur ends the drag");
    await waitFor(atHome, "the layer went back after the cancelled drag");
    await ui.mouse("mouseReleased", r.cx + 40, r.cy + 20);
    await sleep(200);
    assert.equal((await nodeBy((n) => n.id === id)).styles.left, "40px", "nothing saved by the release after the cancel");

    // Storage that refuses writes (full, or blocked) doesn't break the toggles that save preferences.
    const snapWas = await ui.evalJs(`document.getElementById("snap").checked`);
    await ui.evalJs(`(() => { window.__set = Storage.prototype.setItem; Storage.prototype.setItem = () => { throw new DOMException("full", "QuotaExceededError"); }; document.getElementById("snap-btn").click(); return true; })()`);
    assert.equal(await ui.evalJs(`document.getElementById("snap").checked`), !snapWas, "the toggle still toggles");
    await ui.evalJs(`Storage.prototype.setItem = window.__set; document.getElementById("snap-btn").click(); true`);
  });

  await t.test("the page header counts layers live, and agent edits don't move the inspector's scroll", async () => {
    await synced();
    await ui.evalJs("select(null)");
    const pageLayers = async () => {
      const st = await state();
      let n = 0;
      const walk = (id) => { n += 1; for (const c of st.nodes[id]?.children || []) walk(c); };
      for (const c of st.nodes[st.rootId].children) walk(c);
      return n;
    };
    const headerCount = () => ui.evalJs(`Number(document.querySelector("#right-head .right-meta")?.textContent.match(/([\\d,]+) layers?$/)?.[1].replace(/,/g, ""))`);
    await waitFor(async () => (await headerCount()) === (await pageLayers()), "header shows the page's layer count");

    const ab = await mcp(B, "create_artboard", { name: "Count", width: 400, height: 300, x: 4000, y: 0 });
    await mcp(B, "write_html", { parentId: ab.id, html: `<div><p>One</p><p>Two</p><button>Three</button></div>` });
    await waitFor(async () => (await headerCount()) === (await pageLayers()), "header counts the agent's new layers");
    const withNew = await headerCount();
    await ui.key("z", 2);
    await waitFor(async () => { const c = await headerCount(); return c < withNew && c === (await pageLayers()); }, "header follows undo");
    await ui.key("z", 10);
    await waitFor(async () => (await headerCount()) === withNew, "and redo");

    // Scroll the inspector down on a layer, then let an agent edit that layer: the fields update in place and
    // stay where the user scrolled.
    const p = (await nodes()).find((n) => n.tag === "p" && n.text === "Two");
    await pick(p.id);
    const scrolled = await ui.evalJs(`(() => { const h = document.getElementById("inspector"); h.scrollTop = 1e6; return h.scrollTop; })()`);
    assert.ok(scrolled > 0, "the inspector scrolls");
    for (const color of ["#112233", "#445566", "#778899"]) {
      await mcp(B, "update_styles", { updates: [{ nodeIds: [p.id], styles: { color } }] });
      await synced();
      assert.equal(await ui.evalJs(`document.getElementById("inspector").scrollTop`), scrolled, `scroll kept after the agent set ${color}`);
    }
  });

  await t.test("rail undo, comments popover/restore, history guards, inspector CSS/text & dot-strip polish", async () => {
    // Wait until a fresh page state is ready
    await waitFor(() => ui.evalJs(`Boolean(S && S.rootId)`), "editor ready");
    await ui.evalJs(`document.querySelector('#right-tabs [data-tab="design"]').click(); true`);

    // PR 1: Rail Undo flushes pending arrow-key nudges before calling /api/undo
    const box = await mcp(B, "write_html", { parentId: board, html: `<div data-name="Rail Undo Target" style="position:absolute;left:100px;top:100px;width:60px;height:40px;background:#36f"></div>` });
    const bid = box.created[0].id;
    await pick(bid);
    await ui.key("ArrowRight", 8); // Shift+Right -> 110px (debounced 100ms)
    await ui.evalJs(`document.querySelector('#rail [data-cmd="undo"]').click(); true`);
    await waitFor(async () => (await nodeBy((n) => n.id === bid))?.styles.left === "100px", "rail undo flushed nudge and reverted cleanly");
    await sleep(160);
    assert.equal((await nodeBy((n) => n.id === bid))?.styles.left, "100px", "queued nudge did not land after rail undo");

    // PR 4: Theme raw CSS apply keeps editor open; Escape in text layer textarea doesn't show CSS discard modal
    await ui.evalJs(`document.querySelector('[data-left-mode="theme"]').click()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#left-theme-pane .theme-io-toggle'))`), "Theme panel ready");
    await ui.evalJs(`if (!document.querySelector('#left-theme-pane .link-toggle')) document.querySelector('#left-theme-pane .theme-io-toggle').click()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#left-theme-pane .link-toggle'))`), "Theme Import/Export expanded");
    await ui.evalJs(`if (!document.getElementById("theme-root-css")) document.querySelector('#left-theme-pane .link-toggle').click()`);
    await waitFor(() => ui.evalJs(`Boolean(document.getElementById("theme-root-css"))`), "Theme raw CSS expanded");
    await ui.evalJs(`(() => { const ta = document.getElementById("theme-root-css"); ta.value = ":root { --keep-open: 1px; }"; document.querySelector('#left-theme-pane [data-action="apply-theme-css"]').click(); return true; })()`);
    await waitFor(async () => (await state()).rootCss?.vars?.["--keep-open"] === "1px", "root CSS applied");
    assert.equal(await ui.evalJs(`Boolean(document.getElementById("theme-root-css"))`), true, "Theme raw CSS editor stays open after Apply");
    await ui.evalJs(`document.querySelector('[data-left-mode="design"]').click(); true`);

    const txt = await mcp(B, "write_html", { parentId: board, html: `<p data-name="Copy Note">Original text</p>` });
    const tid = txt.created[0].id;
    await pick(tid);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#inspector textarea[data-field="text"]'))`), "text textarea present");
    await ui.evalJs(`(() => { const ta = document.querySelector('#inspector textarea[data-field="text"]'); ta.focus(); ta.value = "Edited draft"; return true; })()`);
    assert.equal(await ui.evalJs(`document.activeElement === document.querySelector('#inspector textarea[data-field="text"]')`), true, "text textarea receives focus even when collapsed");
    await ui.key("Escape");
    await sleep(80);
    assert.equal(await ui.evalJs(`document.getElementById("dash-modal").hidden`), true, "Escape in text layer textarea does not ask CSS discard question");

    // PR 3: Failed checkpoint preserves typed name; double-click undo-agent runs once
    await ui.evalJs(`document.querySelector('#right-tabs [data-tab="history"]').click(); true`);
    await waitFor(() => ui.evalJs(`!document.getElementById("history-panel").hidden && Boolean(document.querySelector('#history-panel [data-hist="cp-new"]'))`), "history panel ready");
    await ui.evalJs(`document.querySelector('#history-panel [data-hist="cp-new"]').click(); true`);
    await waitFor(() => ui.evalJs(`Boolean(document.getElementById("cp-name"))`), "checkpoint input shown");
    await ui.evalJs(`(() => { window.__f = window.fetch; window.fetch = (u, o) => (String(u).endsWith("/api/checkpoints") ? Promise.resolve(new Response(JSON.stringify({ error: "fail" }), { status: 500, headers: { "content-type": "application/json" } })) : window.__f(u, o)); const inp = document.getElementById("cp-name"); inp.value = "Keep My Name"; inp.dispatchEvent(new Event("input", { bubbles: true })); document.querySelector('#history-panel [data-hist="cp-save"]').click(); return true; })()`);
    await sleep(150);
    assert.equal(await ui.evalJs(`document.getElementById("cp-name")?.value`), "Keep My Name", "failed checkpoint save preserves input");
    await ui.evalJs(`window.fetch = window.__f; document.querySelector('#history-panel [data-hist="cp-name"]')?.blur(); true`);
    await ui.evalJs(`document.getElementById("cp-name")?.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })); true`);

    let undoAgentCalls = 0;
    await mcp(B, "write_html", { parentId: board, html: `<div data-name="Agent Run Box">agent</div>` });
    await synced();
    undoAgentCalls = await ui.evalJs(`(async () => {
      let count = 0;
      const f = window.fetch;
      window.fetch = (u, o) => {
        if (String(u).endsWith("/api/history/undo-agent-run")) {
          count += 1;
          return new Promise((r) => setTimeout(() => r(f(u, o)), 150));
        }
        return f(u, o);
      };
      const btn = document.querySelector('#history-panel [data-hist="undo-agent"]');
      btn.click();
      btn.click();
      await new Promise((r) => setTimeout(r, 280));
      window.fetch = f;
      return count;
    })()`);
    assert.equal(undoAgentCalls, 1, "double-clicking undo-agent fires only one request");

    // PR 2 & PR 6: Comments popover failed resolve stays open, bottom-clamped, orphan Restore gated, CSS fallback/resolved muting, keyboard Row
    await ui.evalJs(`document.querySelector('#right-tabs [data-tab="comments"]').click(); true`);
    const targetRes = await mcp(B, "write_html", { parentId: board, html: `<div data-name="Del Target" style="position:absolute;left:20px;top:20px;width:80px;height:30px">t</div>` });
    const delId = targetRes.created[0].id;
    const cmt = await (await fetch(`${B}/api/comments`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ nodeId: delId, text: "Test comment" }) })).json();
    await mcp(B, "comments", { action: "reply", id: cmt.id, text: "Agent note" });
    await synced();
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#comments-panel [data-open-cmt="' + ${JSON.stringify(cmt.id)} + '"] .cmt-reply-who'))`), "agent reply row rendered");
    const whoColor = await ui.evalJs(`(() => {
      const row = document.querySelector('#comments-panel [data-open-cmt="' + ${JSON.stringify(cmt.id)} + '"]');
      row.style.removeProperty("--who");
      const who = row.querySelector(".cmt-reply-who");
      return getComputedStyle(who).color;
    })()`);
    assert.notEqual(whoColor, "rgb(63, 68, 78)", "agent author name keeps accent fallback even when --who is unset");
    await ui.evalJs(`document.querySelector('#comments-panel [data-open-cmt="' + ${JSON.stringify(cmt.id)} + '"]').dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true })); true`);
    await waitFor(() => ui.evalJs(`!document.getElementById("comment-thread").hidden && activeThreadId === ${JSON.stringify(cmt.id)}`), "Enter opens comment thread from keyboard-focused row");
    assert.equal(await ui.evalJs("editingId"), null, "Enter on a comment row does not also start editing its layer");
    await ui.evalJs(`weft.closeCommentThread(); true`);

    await fetch(`${B}/api/nodes/${delId}`, { method: "DELETE" });
    await synced();
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#comments-panel [data-restore-orphan]'))`), "Restore shown when delete is current step");
    // A subsequent edit hides one-step Restore instead of undoing an unrelated edit (even at HistoryLimit)
    await mcp(B, "write_html", { parentId: board, html: `<div data-name="Later Edit">later</div>` });
    await waitFor(() => ui.evalJs(`!document.querySelector('#comments-panel [data-restore-orphan]')`), "Restore hidden when later step sits above deletion");

    // Thread popover stays open if resolve fails, and clamps inside stage when pinned near bottom
    const bottomBox = await mcp(B, "write_html", { parentId: board, html: `<div data-name="Bottom Pin" style="position:absolute;left:20px;top:920px;width:90px;height:30px">bot</div>` });
    const botId = bottomBox.created[0].id;
    const botCmt = await (await fetch(`${B}/api/comments`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ nodeId: botId, text: "Bottom note\nline2\nline3" }) })).json();
    // Comments reach the page in their own SSE message, after the state that synced() checks.
    await waitFor(() => ui.evalJs(`comments.some((c) => c.id === ${JSON.stringify(botCmt.id)})`), "bottom comment reaches the UI");
    await ui.evalJs(`weft.openCommentThread(${JSON.stringify(botCmt.id)}); true`);
    await waitFor(() => ui.evalJs(`!document.getElementById("comment-thread").hidden`), "bottom comment thread open");
    const clipped = await ui.evalJs(`(() => {
      const sr = document.getElementById("stage").getBoundingClientRect();
      const tr = document.getElementById("comment-thread").getBoundingClientRect();
      return { leftOk: tr.left >= sr.left, rightOk: tr.right <= sr.right + 1, bottomOk: tr.bottom <= sr.bottom + 1, topOk: tr.top >= sr.top };
    })()`);
    assert.deepEqual(clipped, { leftOk: true, rightOk: true, bottomOk: true, topOk: true }, "comment thread stays within stage bounds");

    const stayedOpen = await ui.evalJs(`(async () => {
      const f = window.fetch;
      window.fetch = (u, o) => (String(u).includes("/api/comments/") && o?.method === "PATCH" ? Promise.resolve(new Response(JSON.stringify({ error: "boom" }), { status: 500, headers: { "content-type": "application/json" } })) : f(u, o));
      document.querySelector('#comment-thread [data-ct="resolve"]').click();
      await new Promise((r) => setTimeout(r, 120));
      window.fetch = f;
      return !document.getElementById("comment-thread").hidden;
    })()`);
    assert.equal(stayedOpen, true, "failed resolve does not close comment thread");
    await ui.evalJs(`weft.closeCommentThread(); true`);

    // PR 6: .agent-dots stays inside visible top edge when artboard is near top of stage
    await mcp(B, "write_html", { parentId: board, html: `<div data-name="Dot Strip Active">dot</div>` });
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector("#agents .agent-dots"))`), "agent dots visible");
    const br = await nodeRect(board);
    const stageTop = await ui.evalJs(`document.getElementById("stage").getBoundingClientRect().top`);
    await ui.send("Input.dispatchMouseEvent", { type: "mouseWheel", x: 600, y: 400, deltaX: 0, deltaY: Math.round(br.y - stageTop - 6), modifiers: 0 });
    await waitFor(() => ui.evalJs(`(() => {
      const sr = document.getElementById("stage").getBoundingClientRect();
      const dr = document.querySelector("#agents .agent-dots")?.getBoundingClientRect();
      return Boolean(dr && dr.top >= sr.top);
    })()`), "agent dot strip clamps inside visible stage top edge");
    await mcp(B, "agent_session", { action: "finish" });
    await ui.key("0", 8);
  });

  await t.test("tabs: one per project, switching, agent tabs in the background, closing, deleted projects, at most 10", async () => {
    const home = await ui.evalJs("S.id");
    const tabIds = () => ui.evalJs(`[...document.querySelectorAll("#tabbar .tb-tab[data-tab-id]")].map((el) => el.dataset.tabId)`);
    const onTab = () => ui.evalJs(`document.querySelector("#tabbar .tb-tab.on")?.dataset.tabId || ""`);
    const make = async (name) => (await (await fetch(`${B}/api/projects`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ name, open: false }) })).json()).id;
    const show = async (id) => {
      await ui.evalJs(`window.weft.activateTab(${JSON.stringify(id)}).then(() => true)`);
      await waitFor(async () => (await ui.evalJs("S.id")) === id && (await onTab()) === id, `showing ${id}`);
    };
    await waitFor(async () => (await tabIds()).includes(home) && (await onTab()) === home, "a tab for the open project");

    // Opening a project gives it a tab and shows it; a real click on the first tab goes back.
    const a = await make("Tab A");
    await show(a);
    assert.deepEqual((await tabIds()).filter((x) => x === a), [a], "one tab per project");
    assert.match(await ui.evalJs(`document.getElementById("project-name").textContent`), /Tab A/);
    const r = await rect(`#tabbar .tb-tab[data-tab-id="${home}"]`);
    await ui.click(r.cx, r.cy);
    await waitFor(async () => (await ui.evalJs("S.id")) === home, "click a tab to switch back");
    await show(a);
    await show(home);
    assert.equal((await tabIds()).filter((x) => x === a).length, 1, "opening a project again reuses its tab");

    // An agent creating a project gets a tab in the background; this window stays put.
    const before = (await tabIds()).length;
    const bot = await mcp(B, "projects", { action: "create", name: "Agent project" }, { "X-Weft-Client": "tab-test-bot", "X-Weft-Client-Name": "Tab Bot" });
    await waitFor(async () => (await tabIds()).includes(bot.id), "a background tab for the agent's project");
    assert.equal((await tabIds()).length, before + 1);
    assert.equal(await ui.evalJs("S.id"), home, "the agent didn't move this window");
    assert.match(await ui.evalJs(`document.getElementById("toast").textContent`), /Tab Bot opened “Agent project” in a new tab/);

    // Middle-click closes a background tab without moving the window.
    const rb = await rect(`#tabbar .tb-tab[data-tab-id="${bot.id}"]`);
    await ui.send("Input.dispatchMouseEvent", { type: "mousePressed", x: rb.cx, y: rb.cy, button: "middle", buttons: 4, clickCount: 1 });
    await ui.send("Input.dispatchMouseEvent", { type: "mouseReleased", x: rb.cx, y: rb.cy, button: "middle", buttons: 0, clickCount: 1 });
    await waitFor(async () => !(await tabIds()).includes(bot.id), "middle-click closes the tab");
    assert.equal(await ui.evalJs("S.id"), home);

    // A project deleted elsewhere while this window shows it: its tab goes and the window moves to another one.
    await show(a);
    await fetch(`${B}/api/projects/${a}`, { method: "DELETE" });
    await waitFor(async () => !(await tabIds()).includes(a) && (await ui.evalJs("S.id")) !== a, "the deleted project's tab closes");

    // At most 10 tabs: opening more closes the one used longest ago, never the shown one.
    const many: string[] = [];
    for (let i = 0; i < 11; i++) many.push(await make(`Many ${i}`));
    for (const id of many) await show(id);
    const ids = await tabIds();
    assert.ok(ids.length <= 10, `${ids.length} tabs open`);
    assert.ok(ids.includes(many.at(-1)), "the shown tab stays");

    // Back to where the other tests expect to be, then clean up.
    await show(home);
    for (const id of [...many, bot.id]) await fetch(`${B}/api/projects/${id}`, { method: "DELETE" });
    await waitFor(async () => (await tabIds()).every((x) => x === home || ![...many, bot.id].includes(x)), "deleted projects lose their tabs");

    // Closing the last non-deleted project tab closes the tab bar to 0 project tabs and opens Home.
    await ui.evalJs(`document.querySelector('#tabbar .tb-tab[data-tab-id="${home}"] .tb-x').click()`);
    await waitFor(async () => (await tabIds()).length === 0 && await ui.evalJs(`!document.getElementById("dashboard").hidden`), "closing last non-deleted project tab clears tabbar and goes Home");
    await ui.evalJs(`window.weft && window.weft.events.dispatchEvent(new Event("projects"))`);
    await settle();
    assert.deepEqual(await tabIds(), [], "closed last tab stays closed without resurrecting");
    await show(home);
  });

  await t.test("vector drawing tools: Ellipse (O), Line (L), Pen (P), Pencil (B) create atomic SVG layers", async () => {
    await ui.evalJs(`document.querySelector('#right-tabs [data-tab="design"]').click(); true`);
    await pick(board);
    const b = await nodeRect(board);
    const createdIds: string[] = [];

    // 1. Ellipse (O) with Shift -> circle
    await ui.key("o");
    assert.equal(await ui.evalJs("tool"), "ellipse");
    await ui.move(b.x + 20, b.y + 180);
    await ui.mouse("mousePressed", b.x + 20, b.y + 180, { modifiers: 8 });
    for (let i = 1; i <= 5; i++) {
      await ui.mouse("mouseMoved", b.x + 20 + i * 12, b.y + 180 + i * 8, { buttons: 1, modifiers: 8 });
      await sleep(16);
    }
    await ui.mouse("mouseReleased", b.x + 80, b.y + 220, { modifiers: 8 });
    const ellSvg = await waitFor(() => nodeBy((n) => n.parentId === board && n.tag === "svg" && n.name === "Ellipse"), "ellipse svg created");
    createdIds.push(ellSvg.id);
    const ellChild = await nodeBy((n) => n.id === ellSvg.children[0]);
    assert.equal(ellChild.tag, "ellipse");
    assert.equal(ellChild.attrs.rx, ellChild.attrs.ry, "Shift+drag ellipse constrains rx === ry");
    await waitFor(async () => (await ui.evalJs("tool")) === "select", "ellipse returns to select");

    // 2. Line (L)
    await ui.key("l");
    assert.equal(await ui.evalJs("tool"), "line");
    await ui.drag(b.x + 20, b.y + 260, b.x + 120, b.y + 260);
    const lineSvg = await waitFor(() => nodeBy((n) => n.parentId === board && n.tag === "svg" && n.name === "Line"), "line svg created");
    createdIds.push(lineSvg.id);
    const lineChild = await nodeBy((n) => n.id === lineSvg.children[0]);
    assert.equal(lineChild.tag, "line");
    assert.equal(lineChild.attrs.y1, lineChild.attrs.y2);

    // 3. Pen (P) closed curve -> click P0, drag P1 (Bezier handles), click P2, click P0 to close
    await ui.key("p");
    assert.equal(await ui.evalJs("tool"), "pen");
    await ui.click(b.x + 150, b.y + 190);
    await ui.drag(b.x + 210, b.y + 190, b.x + 230, b.y + 220, 4);
    await ui.click(b.x + 180, b.y + 250);
    await ui.click(b.x + 150, b.y + 190); // close loop at first anchor
    const penSvg = await waitFor(() => nodeBy((n) => n.parentId === board && n.tag === "svg" && n.name === "Vector"), "pen svg created");
    const penChild = await nodeBy((n) => n.id === penSvg.children[0]);
    assert.equal(penChild.tag, "path");
    assert.match(penChild.attrs.d, /C/, "pen drag emits cubic Bezier segment");
    assert.ok(penChild.attrs.d.trim().endsWith("Z"), "clicking first anchor closes path with Z");

    // Ctrl+Z undoes atomic <svg>+<path> creation in one step
    await ui.key("z", 2);
    await waitFor(async () => !(await nodeBy((n) => n.id === penSvg.id)), "single undo removes pen svg + path");

    // 4. Pencil (B) freehand curve + Escape exits tool
    await ui.key("b");
    assert.equal(await ui.evalJs("tool"), "pencil");
    await ui.move(b.x + 150, b.y + 280);
    await ui.mouse("mousePressed", b.x + 150, b.y + 280);
    for (let i = 1; i <= 10; i++) {
      const px = b.x + 150 + i * 10;
      const py = b.y + 280 + Math.round(Math.sin(i * 0.6) * 20);
      await ui.move(px, py, 1);
      await sleep(14);
    }
    await ui.mouse("mouseReleased", b.x + 250, b.y + 275);
    const pencilSvg = await waitFor(() => nodeBy((n) => n.parentId === board && n.tag === "svg" && n.name === "Pencil Path"), "pencil svg created");
    createdIds.push(pencilSvg.id);
    const pencilChild = await nodeBy((n) => n.id === pencilSvg.children[0]);
    assert.equal(pencilChild.tag, "path");
    assert.match(pencilChild.attrs.d, /C/, "pencil stroke simplifies into cubic segments");
    await ui.key("Escape");
    await waitFor(async () => (await ui.evalJs("tool")) === "select", "Escape exits pencil tool");

    // Clean up created vector nodes
    await mcp(B, "manage_nodes", { action: "delete", nodeIds: createdIds });
    await waitFor(async () => !(await nodeBy((n) => createdIds.includes(n.id))), "vector cleanup");
  });

  await t.test("vector path edit mode: dblclick primitive, drag anchor & normalize bounds, insert point, point modes (1-4), handle drag, Cmd-bend, delete point", async () => {
    await pick(board);
    const b = await nodeRect(board);

    // Draw a 64x64 Ellipse inside the board
    await ui.key("o");
    await ui.move(b.x + 40, b.y + 180);
    await ui.mouse("mousePressed", b.x + 40, b.y + 180, { modifiers: 8 });
    await ui.mouse("mouseMoved", b.x + 104, b.y + 244, { buttons: 1, modifiers: 8 });
    await ui.mouse("mouseReleased", b.x + 104, b.y + 244, { modifiers: 8 });
    const vecSvg = await waitFor(() => nodeBy((n) => n.parentId === board && n.tag === "svg" && n.name === "Ellipse"), "ellipse svg created for edit");
    const initTop = parseFloat(vecSvg.styles.top);
    const initH = parseFloat(vecSvg.styles.height);

    // Double-click SVG to enter vector edit mode (renders 4 anchors on #vector-overlay)
    const r = await nodeRect(vecSvg.id);
    await ui.click(r.cx, r.cy, 2);
    await waitFor(() => ui.evalJs(`document.querySelectorAll('#vector-overlay [data-vec-role="anchor"]').length === 4`), "4 anchors rendered on overlay");

    // 1. Drag top anchor (point 0) up by 24px -> converts ellipse to <path> and expands bounds upward
    const p0 = await ui.evalJs(`(() => {
      const el = document.querySelector('#vector-overlay [data-vec-role="anchor"][data-point="0"]');
      const br = el.getBoundingClientRect();
      return { x: br.left + br.width / 2, y: br.top + br.height / 2 };
    })()`);
    await ui.drag(p0.x, p0.y, p0.x, p0.y - 24, 5);
    const converted = await waitFor(async () => {
      const child = await nodeBy((n) => n.id === vecSvg.children[0]);
      return child && child.tag === "path" ? child : null;
    }, "ellipse converted to path");
    assert.match(converted.attrs.d, /C/);
    const updatedSvg = await nodeBy((n) => n.id === vecSvg.id);
    assert.ok(parseFloat(updatedSvg.styles.top) < initTop - 10, "normalized SVG top shifted upward");
    assert.ok(parseFloat(updatedSvg.styles.height) > initH + 10, "normalized SVG height grew");

    // 2. Hover + click along segment to insert a 5th anchor point (point 0->1 midpoint area)
    const anchors = await ui.evalJs(`[...document.querySelectorAll('#vector-overlay [data-vec-role="anchor"]')].map(el => {
      const br = el.getBoundingClientRect();
      return { x: br.left + br.width / 2, y: br.top + br.height / 2 };
    })`);
    const segHoverX = Math.round((anchors[0].x + anchors[1].x) / 2 + 8);
    const segHoverY = Math.round((anchors[0].y + anchors[1].y) / 2 - 8);
    await ui.move(segHoverX, segHoverY);
    const insertDot = await waitFor(() => ui.evalJs(`(() => {
      const el = document.querySelector('#vector-overlay [data-vec-role="insert-dot"]');
      if (!el) return null;
      const br = el.getBoundingClientRect();
      return { x: br.left + br.width / 2, y: br.top + br.height / 2 };
    })()`), "segment hover insert dot appears");
    await ui.click(insertDot.x, insertDot.y);
    await waitFor(() => ui.evalJs(`document.querySelectorAll('#vector-overlay [data-vec-role="anchor"]').length === 5`), "inserted 5th anchor");

    // 3. Switch point mode with 1 (straight) then 2 (mirrored) and drag handle-out
    await ui.key("1");
    await waitFor(() => ui.evalJs(`document.querySelector('#vector-overlay [data-vec-role="anchor"][data-selected="1"]')?.tagName.toLowerCase() === "rect"`), "key 1 switches point to straight");
    await ui.key("2");
    const hOut = await waitFor(() => ui.evalJs(`(() => {
      const el = document.querySelector('#vector-overlay [data-vec-role="handle-out"][data-point="1"]');
      if (!el) return null;
      const br = el.getBoundingClientRect();
      return { x: br.left + br.width / 2, y: br.top + br.height / 2 };
    })()`), "key 2 restores mirrored handles");
    const dBeforeHandle = (await nodeBy((n) => n.id === converted.id)).attrs.d;
    await ui.drag(hOut.x, hOut.y, hOut.x + 15, hOut.y - 10, 4);
    await waitFor(async () => (await nodeBy((n) => n.id === converted.id)).attrs.d !== dBeforeHandle, "dragging handle updates curve d");

    // 4. Delete selected point (back to 4 points)
    await ui.key("Delete");
    await waitFor(() => ui.evalJs(`document.querySelectorAll('#vector-overlay [data-vec-role="anchor"]').length === 4`), "Delete removes point");

    // 5. Exit vector edit with Enter -> clears overlay and restores selection box
    await ui.key("Enter");
    await waitFor(() => ui.evalJs(`document.querySelectorAll('#vector-overlay [data-vec-role="anchor"]').length === 0 && document.getElementById("sel-box").style.display === "block"`), "Enter exits vector edit");

    // 6. Line (L) -> dblclick -> Ctrl-drag segment bends line into cubic curve (C)
    await ui.key("l");
    await ui.drag(b.x + 160, b.y + 220, b.x + 260, b.y + 220);
    const lineSvg = await waitFor(() => nodeBy((n) => n.parentId === board && n.tag === "svg" && n.name === "Line"), "line svg for bend");
    const lr = await nodeRect(lineSvg.id);
    await ui.click(lr.cx, lr.cy, 2);
    await waitFor(() => ui.evalJs(`document.querySelectorAll('#vector-overlay [data-vec-role="anchor"]').length === 2`), "line enters edit with 2 anchors");
    await ui.mouse("mousePressed", lr.cx, lr.cy, { modifiers: 2 });
    await ui.mouse("mouseMoved", lr.cx, lr.cy - 20, { buttons: 1, modifiers: 2 });
    await ui.mouse("mouseReleased", lr.cx, lr.cy - 20, { modifiers: 2 });
    await waitFor(async () => {
      const ch = await nodeBy((n) => n.id === lineSvg.children[0]);
      return ch && ch.tag === "path" && /C/.test(ch.attrs.d);
    }, "Ctrl-drag segment bends straight line into cubic Bezier");
    await ui.key("Escape");
    await waitFor(() => ui.evalJs(`document.querySelectorAll('#vector-overlay [data-vec-role="anchor"]').length === 0`), "Escape exits vector edit");

    await mcp(B, "manage_nodes", { action: "delete", nodeIds: [vecSvg.id, lineSvg.id] });
    await waitFor(async () => !(await nodeBy((n) => n.id === vecSvg.id || n.id === lineSvg.id)), "phase 4 cleanup");
  });

  await t.test("boolean operations: Union, live source edit recalculation, export stripping, Flatten, Difference & Split", async () => {
    await pick(board);
    const multi = () => ui.evalJs(`JSON.stringify([...document.querySelectorAll('#world .is-selected')].map((e) => e.dataset.nodeId).sort())`).then(JSON.parse);
    const b = await nodeRect(board);

    // 1. Draw two overlapping ellipses inside the board
    await ui.key("o");
    await ui.move(b.x + 40, b.y + 180);
    await ui.mouse("mousePressed", b.x + 40, b.y + 180, { modifiers: 8 });
    await ui.mouse("mouseMoved", b.x + 100, b.y + 240, { buttons: 1, modifiers: 8 });
    await ui.mouse("mouseReleased", b.x + 100, b.y + 240, { modifiers: 8 });
    const e1 = await waitFor(() => nodeBy((n) => n.parentId === board && n.tag === "svg" && n.name === "Ellipse"), "ellipse 1 created");
    await waitFor(async () => (await ui.evalJs("tool")) === "select", "ellipse 1 returns to select");

    await ui.key("o");
    await ui.move(b.x + 70, b.y + 195);
    await ui.mouse("mousePressed", b.x + 70, b.y + 195, { modifiers: 8 });
    await ui.mouse("mouseMoved", b.x + 130, b.y + 255, { buttons: 1, modifiers: 8 });
    await ui.mouse("mouseReleased", b.x + 130, b.y + 255, { modifiers: 8 });
    const e2 = await waitFor(() => nodeBy((n) => n.parentId === board && n.tag === "svg" && n.id !== e1.id && n.name === "Ellipse"), "ellipse 2 created");
    await waitFor(async () => (await ui.evalJs("tool")) === "select", "ellipse 2 returns to select");

    // 2. Select both ellipses and run Boolean: Union via Ctrl+K
    const r1 = await nodeRect(e1.id);
    const r2 = await nodeRect(e2.id);
    await ui.click(r1.cx, r1.cy);
    await waitFor(async () => (await uiSel()) === e1.id, "ellipse 1 selected");
    await ui.move(r2.cx, r2.cy);
    await ui.mouse("mousePressed", r2.cx, r2.cy, { modifiers: 8 });
    await ui.mouse("mouseReleased", r2.cx, r2.cy, { modifiers: 8 });
    await waitFor(async () => (await multi()).length === 2, "two ellipses multi-selected");

    await ui.key("k", 2);
    await waitFor(() => ui.evalJs(`!document.getElementById("cmdk").hidden`), "cmdk open for union");
    await ui.type("boolean: union");
    await ui.key("Enter");

    const unionSvg = await waitFor(() => nodeBy((n) => n.parentId === board && n.tag === "svg" && n.name === "Union"), "Union svg created");
    assert.ok(!(await nodeBy((n) => n.id === e1.id || n.id === e2.id)), "original ellipses removed in atomic batch");
    const grp = await nodeBy((n) => n.id === unionSvg.children[0]);
    assert.equal(grp.tag, "g");
    assert.equal(grp.attrs["data-bool"], "union");
    const children = await Promise.all(grp.children.map((cid) => nodeBy((n) => n.id === cid)));
    const sources = children.filter((c) => c.attrs["data-bool-role"] === "source");
    const results = children.filter((c) => c.attrs["data-bool-role"] === "result");
    assert.equal(sources.length, 2, "2 hidden source paths preserved");
    assert.equal(results.length, 1, "1 result path generated");
    assert.equal(sources[0].styles.display, "none");

    // Export HTML/JSX strips internal data-bool metadata and hidden source paths
    const exportedHtml = await (await fetch(`${B}/api/export?format=html&nodeId=${unionSvg.id}`)).text();
    assert.doesNotMatch(exportedHtml, /data-bool/, "export strips data-bool attributes");

    // 3. Edit source[0] in vector edit mode and verify result live-recalculates & grows upward
    const initUnionTop = parseFloat(unionSvg.styles.top);
    const resD0 = results[0].attrs.d;
    await pick(sources[0].id);
    await ui.key("Enter");
    await waitFor(() => ui.evalJs(`document.querySelectorAll('#vector-overlay [data-vec-role="anchor"]').length >= 4`), "source enters vector edit mode");
    const srcAnchor = await ui.evalJs(`(() => {
      const el = document.querySelector('#vector-overlay [data-vec-role="anchor"][data-point="0"]');
      const br = el.getBoundingClientRect();
      return { x: br.left + br.width / 2, y: br.top + br.height / 2 };
    })()`);
    await ui.drag(srcAnchor.x, srcAnchor.y, srcAnchor.x, srcAnchor.y - 24, 5);
    await waitFor(async () => (await nodeBy((n) => n.id === results[0].id)).attrs.d !== resD0, "boolean result path recalculated after editing source");
    const grownUnion = await nodeBy((n) => n.id === unionSvg.id);
    assert.ok(parseFloat(grownUnion.styles.top) < initUnionTop - 10, "Union bounds normalized upward around edited source");
    await ui.key("Enter");
    await waitFor(() => ui.evalJs(`document.querySelectorAll('#vector-overlay [data-vec-role="anchor"]').length === 0`), "exited vector edit mode");

    // 4. Flatten Path converts <g data-bool> into clean single <path>
    await pick(unionSvg.id);
    await ui.key("k", 2);
    await waitFor(() => ui.evalJs(`!document.getElementById("cmdk").hidden`), "cmdk open for flatten");
    await ui.type("flatten path");
    await ui.key("Enter");
    await waitFor(async () => {
      const sv = await nodeBy((n) => n.id === unionSvg.id);
      const ch = sv && sv.children.length === 1 ? await nodeBy((n) => n.id === sv.children[0]) : null;
      return ch && ch.tag === "path" && !ch.attrs["data-bool-role"];
    }, "Flatten replaces boolean group with single path");

    // 5. Difference + Split Subpaths creates 2 independent SVG layers
    await ui.key("o");
    await ui.move(b.x + 160, b.y + 180);
    await ui.mouse("mousePressed", b.x + 160, b.y + 180, { modifiers: 8 });
    await ui.mouse("mouseMoved", b.x + 216, b.y + 236, { buttons: 1, modifiers: 8 });
    await ui.mouse("mouseReleased", b.x + 216, b.y + 236, { modifiers: 8 });
    const d1 = await waitFor(() => nodeBy((n) => n.parentId === board && n.tag === "svg" && n.name === "Ellipse"), "diff ellipse 1");
    await waitFor(async () => (await ui.evalJs("tool")) === "select", "diff ellipse 1 returns to select");

    await ui.key("o");
    await ui.move(b.x + 200, b.y + 200);
    await ui.mouse("mousePressed", b.x + 200, b.y + 200, { modifiers: 8 });
    await ui.mouse("mouseMoved", b.x + 256, b.y + 256, { buttons: 1, modifiers: 8 });
    await ui.mouse("mouseReleased", b.x + 256, b.y + 256, { modifiers: 8 });
    const d2 = await waitFor(() => nodeBy((n) => n.parentId === board && n.tag === "svg" && n.id !== d1.id && n.name === "Ellipse"), "diff ellipse 2");
    await waitFor(async () => (await ui.evalJs("tool")) === "select", "diff ellipse 2 returns to select");

    const dr1 = await nodeRect(d1.id);
    const dr2 = await nodeRect(d2.id);
    await ui.click(dr1.cx, dr1.cy);
    await waitFor(async () => (await uiSel()) === d1.id, "diff ellipse 1 selected");
    await ui.move(dr2.cx, dr2.cy);
    await ui.mouse("mousePressed", dr2.cx, dr2.cy, { modifiers: 8 });
    await ui.mouse("mouseReleased", dr2.cx, dr2.cy, { modifiers: 8 });
    await waitFor(async () => (await multi()).length === 2, "two ellipses selected for difference");

    await ui.key("k", 2);
    await waitFor(() => ui.evalJs(`!document.getElementById("cmdk").hidden`), "cmdk open for difference");
    await ui.type("boolean: difference");
    await ui.key("Enter");
    const diffSvg = await waitFor(() => nodeBy((n) => n.parentId === board && n.tag === "svg" && n.name === "Difference"), "Difference svg created");

    // Run Split Subpaths via cmdk
    await pick(diffSvg.id);
    await ui.key("k", 2);
    await waitFor(() => ui.evalJs(`!document.getElementById("cmdk").hidden`), "cmdk open for split");
    await ui.type("split subpaths");
    await ui.key("Enter");
    await waitFor(async () => !(await nodeBy((n) => n.id === diffSvg.id)) && (await multi()).length === 2, "Split Subpaths turns compound shape into 2 separate layers");
    const splitIds = await multi();

    const cleanupIds = [unionSvg.id, ...splitIds];
    await mcp(B, "manage_nodes", { action: "delete", nodeIds: cleanupIds });
    await waitFor(async () => !(await nodeBy((n) => cleanupIds.includes(n.id))), "phase 5 cleanup");
  });

  await t.test("vector inspector: hide HTML sections, edit fill/stroke/dash/cap/join/fill-rule, validation, Shift+X swap, point modes & context bar", async () => {
    await pick(board);
    const b = await nodeRect(board);

    // Draw an asymmetric 120x60 Ellipse inside the board
    await ui.key("o");
    await ui.drag(b.x + 40, b.y + 180, b.x + 160, b.y + 240);
    const vecSvg = await waitFor(() => nodeBy((n) => n.parentId === board && n.tag === "svg" && n.name === "Ellipse"), "ellipse created for vector inspector");
    await waitFor(async () => (await ui.evalJs("tool")) === "select", "ellipse tool returns to select");
    await pick(vecSvg.id);

    // Vector inspector replaces HTML-only sections, and top toolbar exposes vector actions
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#inspector [data-section="node-vector"]'))`), "node-vector section rendered");
    for (const htmlSec of ["node-flex", "node-fill", "node-appearance", "node-border", "node-blur"]) {
      assert.equal(await ui.evalJs(`document.querySelector('#inspector [data-section="${htmlSec}"]')`), null, `HTML section ${htmlSec} hidden for SVG`);
    }
    assert.equal(await ui.evalJs(`!document.querySelector('#top-tools [data-top-tool="vec-edit"]')?.disabled`), true, "Top bar enables Edit path");
    assert.equal(await ui.evalJs(`!document.querySelector('#top-tools [data-top-tool="vec-flatten"]')?.disabled`), true, "Top bar enables Flatten");

    const shapeNode = () => nodeBy((n) => n.id === vecSvg.children[0]);
    const setVecField = (sel, value) => ui.evalJs(`(() => { const el = document.querySelector('#inspector [data-section="node-vector"] ' + ${JSON.stringify(sel)}); el.focus(); el.value = ${JSON.stringify(value)}; el.dispatchEvent(new Event("change", { bubbles: true })); el.blur(); return true; })()`);
    const clickVec = (sel) => ui.evalJs(`(document.querySelector('#inspector [data-section="node-vector"] ' + ${JSON.stringify(sel)}).click(), true)`);

    // Edit fill, stroke, width (+ Shift+ArrowUp step), dasharray
    await setVecField('input[data-attr="fill"]:not([type="color"])', "#2563eb");
    await waitFor(async () => (await shapeNode()).attrs.fill === "#2563eb", "vector fill updated");
    await setVecField('input[data-attr="stroke"]:not([type="color"])', "#111827");
    await waitFor(async () => (await shapeNode()).attrs.stroke === "#111827", "vector stroke updated");
    await setVecField('input[data-attr="stroke-width"]', "4");
    await waitFor(async () => (await shapeNode()).attrs["stroke-width"] === "4", "vector stroke-width updated");
    await ui.evalJs(`document.querySelector('#inspector [data-section="node-vector"] input[data-attr="stroke-width"]').focus()`);
    await ui.key("ArrowUp", 8);
    await waitFor(async () => (await shapeNode()).attrs["stroke-width"] === "14", "Shift+ArrowUp steps stroke-width by 10");
    await ui.evalJs("document.activeElement?.blur?.()");
    await setVecField('input[data-attr="stroke-dasharray"]', "6 3");
    await waitFor(async () => (await shapeNode()).attrs["stroke-dasharray"] === "6 3", "vector stroke-dasharray updated");

    // Validation rejects invalid fill, negative stroke width, and invalid dash pattern
    for (const [sel, bad, re] of [
      ['input[data-attr="fill"]:not([type="color"])', "notacolor", /isn't a valid fill value/],
      ['input[data-attr="stroke-width"]', "-5", /isn't a valid stroke width value/],
      ['input[data-attr="stroke-dasharray"]', "abc", /isn't a valid dash pattern/],
    ]) {
      const beforeAttrs = { ...(await shapeNode()).attrs };
      await setVecField(sel, bad);
      await waitFor(() => ui.evalJs(`${re}.test(document.querySelector("#toast .toast-msg")?.textContent || "")`), `validation toast for ${bad}`);
      await settle();
      assert.deepEqual((await shapeNode()).attrs, beforeAttrs, `invalid ${bad} leaves attrs unchanged`);
    }

    // Stroke cap & join controls, then Top bar Flatten -> fill-rule on resulting <path>
    await clickVec('[data-action="vec-linecap"][data-v="round"]');
    await waitFor(async () => (await shapeNode()).attrs["stroke-linecap"] === "round", "stroke-linecap round");
    await clickVec('[data-action="vec-linejoin"][data-v="round"]');
    await waitFor(async () => (await shapeNode()).attrs["stroke-linejoin"] === "round", "stroke-linejoin round");
    await ui.evalJs(`(document.querySelector('#top-tools [data-top-tool="vec-flatten"]').click(), true)`);
    await waitFor(async () => (await shapeNode()).tag === "path", "Top bar Flatten converts ellipse to path");
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#inspector [data-section="node-vector"] [data-action="vec-fillrule"][data-v="evenodd"]'))`), "fill-rule visible on path");
    await clickVec('[data-action="vec-fillrule"][data-v="evenodd"]');
    await waitFor(async () => (await shapeNode()).attrs["fill-rule"] === "evenodd", "fill-rule evenodd");

    // Shift+X swaps fill & stroke, Ctrl+Z undoes, inspector vec-swap & vec-clear-stroke
    await ui.evalJs("document.activeElement?.blur?.()");
    await ui.key("x", 8);
    await waitFor(async () => { const a = (await shapeNode()).attrs; return a.fill === "#111827" && a.stroke === "#2563eb"; }, "Shift+X swaps fill and stroke");
    await ui.key("z", 2);
    await waitFor(async () => { const a = (await shapeNode()).attrs; return a.fill === "#2563eb" && a.stroke === "#111827"; }, "Ctrl+Z restores fill and stroke");
    await clickVec('[data-action="vec-swap"]');
    await waitFor(async () => { const a = (await shapeNode()).attrs; return a.fill === "#111827" && a.stroke === "#2563eb"; }, "inspector swap button swaps fill and stroke");
    await clickVec('[data-action="vec-clear-stroke"]');
    await waitFor(async () => !(await shapeNode()).attrs.stroke, "clear-stroke removes stroke");

    // Vector edit mode via Top bar: point mode segmented buttons track selected anchor
    await ui.evalJs(`(document.querySelector('#top-tools [data-top-tool="vec-edit"]').click(), true)`);
    await waitFor(() => ui.evalJs(`document.querySelectorAll('#vector-overlay [data-vec-role="anchor"]').length === 4`), "vector edit entered from Top bar");
    assert.equal(await ui.evalJs(`document.querySelector('#inspector [data-section="node-vector"] [data-action="vec-mode"][data-mode="straight"]').disabled`), true, "point mode disabled when no anchor selected");
    const p0 = await ui.evalJs(`(() => {
      const el = document.querySelector('#vector-overlay [data-vec-role="anchor"][data-point="0"]');
      const br = el.getBoundingClientRect();
      return { x: br.left + br.width / 2, y: br.top + br.height / 2 };
    })()`);
    await ui.click(p0.x, p0.y);
    await waitFor(() => ui.evalJs(`!document.querySelector('#inspector [data-section="node-vector"] [data-action="vec-mode"][data-mode="straight"]').disabled`), "point mode enabled after selecting anchor");
    await clickVec('[data-action="vec-mode"][data-mode="straight"]');
    await waitFor(() => ui.evalJs(`document.querySelector('#vector-overlay [data-vec-role="anchor"][data-point="0"]')?.tagName.toLowerCase() === "rect"`), "vec-mode straight updates anchor");
    await clickVec('[data-action="vec-mode"][data-mode="asymmetric"]');
    await waitFor(() => ui.evalJs(`document.querySelector('#vector-overlay [data-vec-role="anchor"][data-point="0"]')?.tagName.toLowerCase() === "circle" && document.querySelector('#inspector [data-section="node-vector"] [data-action="vec-mode"][data-mode="asymmetric"]')?.classList.contains("on")`), "vec-mode asymmetric updates anchor and active button");
    await ui.key("Escape");
    await waitFor(() => ui.evalJs(`document.querySelectorAll('#vector-overlay [data-vec-role="anchor"]').length === 0`), "Escape exits vector edit");

    await mcp(B, "manage_nodes", { action: "delete", nodeIds: [vecSvg.id] });
    await waitFor(async () => !(await nodeBy((n) => n.id === vecSvg.id)), "phase 6 vector inspector cleanup");
  });

  await t.test("vector booleans in top bar, and Shift corner resize preserves aspect ratio", async () => {
    await pick(board);
    const multi = () => ui.evalJs(`JSON.stringify([...document.querySelectorAll('#world .is-selected')].map((e) => e.dataset.nodeId).sort())`).then(JSON.parse);
    const b = await nodeRect(board);

    // Draw an asymmetric 120x60 Ellipse and Shift-drag SE handle to preserve aspect ratio
    await ui.key("o");
    await ui.drag(b.x + 40, b.y + 180, b.x + 160, b.y + 240);
    const e1 = await waitFor(() => nodeBy((n) => n.parentId === board && n.tag === "svg" && n.name === "Ellipse"), "asymmetric ellipse 1 created");
    await waitFor(async () => (await ui.evalJs("tool")) === "select", "ellipse 1 returns to select");
    await pick(e1.id);
    const w0 = parseFloat(e1.styles.width);
    const h0 = parseFloat(e1.styles.height);
    const ratio0 = w0 / h0;
    const se = await waitFor(() => rect("#sel-box i.se"), "se resize handle visible");
    await ui.move(se.cx, se.cy);
    await ui.mouse("mousePressed", se.cx, se.cy, { modifiers: 8 });
    await ui.mouse("mouseMoved", se.cx + 80, se.cy + 10, { buttons: 1, modifiers: 8 });
    await ui.mouse("mouseReleased", se.cx + 80, se.cy + 10, { modifiers: 8 });
    const resized = await waitFor(async () => {
      const n = await nodeBy((x) => x.id === e1.id);
      return n && parseFloat(n.styles.width) > w0 + 20 ? n : null;
    }, "Shift corner resize updates width");
    const w1 = parseFloat(resized.styles.width);
    const h1 = parseFloat(resized.styles.height);
    assert.ok(Math.abs(w1 / h1 - ratio0) < 0.08, `aspect ratio preserved (${w1}/${h1} vs ${ratio0})`);

    // Draw second overlapping Ellipse and multi-select both
    await ui.key("o");
    await ui.drag(b.x + 120, b.y + 195, b.x + 240, b.y + 265);
    const e2 = await waitFor(() => nodeBy((n) => n.parentId === board && n.tag === "svg" && n.id !== e1.id && n.name === "Ellipse"), "overlapping ellipse 2 created");
    await waitFor(async () => (await ui.evalJs("tool")) === "select", "ellipse 2 returns to select");

    const r1 = await nodeRect(e1.id);
    const r2 = await nodeRect(e2.id);
    await ui.click(r1.x + 25, r1.cy);
    await waitFor(async () => (await uiSel()) === e1.id, "ellipse 1 selected");
    await ui.move(r2.x + r2.w - 25, r2.cy);
    await ui.mouse("mousePressed", r2.x + r2.w - 25, r2.cy, { modifiers: 8 });
    await ui.mouse("mouseReleased", r2.x + r2.w - 25, r2.cy, { modifiers: 8 });
    await waitFor(async () => (await multi()).length === 2, "two ellipses multi-selected");

    // Booleans are in the top bar (not a floating canvas bar or inspector section)
    await waitFor(() => ui.evalJs(`!document.querySelector('#top-tools [data-top-tool="bool-union"]')?.disabled`), "Top bar boolean buttons enabled");
    for (const op of ["union", "subtract", "intersect", "difference"]) {
      assert.equal(await ui.evalJs(`!document.querySelector('#top-tools [data-top-tool="bool-${op}"]')?.disabled`), true, `Top bar bool-${op} enabled`);
    }
    assert.equal(await ui.evalJs(`Boolean(document.querySelector('#inspector [data-section="multi-boolean"]'))`), false, "no Boolean section in the inspector");

    // Subtract via top bar, then Flatten via top bar
    await ui.evalJs(`(document.querySelector('#top-tools [data-top-tool="bool-subtract"]').click(), true)`);
    const subSvg = await waitFor(() => nodeBy((n) => n.parentId === board && n.tag === "svg" && n.name === "Subtract"), "Subtract boolean svg created");
    const grp = await nodeBy((n) => n.id === subSvg.children[0]);
    assert.equal(grp.attrs["data-bool"], "subtract");
    await waitFor(() => ui.evalJs(`!document.querySelector('#top-tools [data-top-tool="vec-flatten"]')?.disabled`), "Top bar enables Flatten for boolean result");
    await ui.evalJs(`(document.querySelector('#top-tools [data-top-tool="vec-flatten"]').click(), true)`);
    await waitFor(async () => {
      const sv = await nodeBy((n) => n.id === subSvg.id);
      const ch = sv && sv.children.length === 1 ? await nodeBy((n) => n.id === sv.children[0]) : null;
      return ch && ch.tag === "path" && !ch.attrs["data-bool-role"];
    }, "Top bar Flatten converts Subtract group into single path");

    await mcp(B, "manage_nodes", { action: "delete", nodeIds: [subSvg.id] });
    await waitFor(async () => !(await nodeBy((n) => n.id === subSvg.id)), "phase 6 boolean cleanup");
  });
  await t.test("deep selection (Ctrl+click / LCA / parent-box), flex reorder drag, individual edge resize & Alt+P", async () => {
    const ab = await mcp(B, "create_artboard", { name: "Paper Ergonomics", x: 2400, y: 0, width: 800, height: 400 });
    const made = await mcp(B, "write_html", {
      parentId: ab.id,
      html: [
        `<div data-name="Grid" style="display:flex;flex-direction:column;gap:16px;padding:24px;width:720px">`,
        `<div data-name="Row 1" style="display:flex;flex-direction:row;gap:12px">`,
        `<div data-name="Card A" style="flex:1 1 0px;padding:18px;background:#334155"><span data-name="Title A">Alpha</span></div>`,
        `<div data-name="Card B" style="flex:1 1 0px;padding:18px;background:#475569"><span data-name="Title B">Beta</span></div>`,
        `<div data-name="Card C" style="flex:1 1 0px;padding:18px;background:#64748b"><span data-name="Title C">Gamma</span></div>`,
        `</div></div>`,
      ].join(""),
    });
    const grid = made.created[0];
    const row1 = await waitFor(() => nodeBy((n) => n.parentId === grid.id && n.name === "Row 1"), "Row 1 created");
    const cardA = await waitFor(() => nodeBy((n) => n.parentId === row1.id && n.name === "Card A"), "Card A created");
    const titleA = await waitFor(() => nodeBy((n) => n.parentId === cardA.id && n.name === "Title A"), "Title A created");
    const cardB = await waitFor(() => nodeBy((n) => n.parentId === row1.id && n.name === "Card B"), "Card B created");
    const titleB = await waitFor(() => nodeBy((n) => n.parentId === cardB.id && n.name === "Title B"), "Title B created");
    const cardC = await waitFor(() => nodeBy((n) => n.parentId === row1.id && n.name === "Card C"), "Card C created");
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${titleB.id}"]'))`), "nested layout mounted");
    await pick(ab.id);
    await ui.key("2", 8);
    await settle();
    await ui.key("Escape");

    // 1. Ctrl+click directly selects the deepest node and shows the dashed #parent-box outline.
    const tb = await nodeRect(titleB.id);
    await ui.move(tb.cx, tb.cy);
    await ui.mouse("mousePressed", tb.cx, tb.cy, { modifiers: 2 });
    await ui.mouse("mouseReleased", tb.cx, tb.cy, { modifiers: 2 });
    await waitFor(async () => (await uiSel()) === titleB.id, "Ctrl+click selects deepest Title B");
    assert.equal(await ui.evalJs(`getComputedStyle(document.getElementById("parent-box")).display`), "block", "#parent-box outlines Card B");

    // 2. Normal click on cousin Title A stays at Card depth (selects Card A via LCA, not Grid).
    const ta = await nodeRect(titleA.id);
    await ui.click(ta.cx, ta.cy);
    await waitFor(async () => (await uiSel()) === cardA.id, "LCA cousin click selects Card A");

    // 3. Individual edge resize on flex-fill Card B breaks out of flex:1 without locking height.
    await pick(cardB.id);
    const east = await waitFor(() => rect("#sel-box i.e"), "east edge pill handle visible");
    const z = await ui.evalJs("view.z");
    await ui.drag(east.cx, east.cy, east.cx - 40 * z, east.cy);
    await waitFor(async () => {
      const n = await nodeBy((x) => x.id === cardB.id);
      return n?.styles?.width && n.styles.flex === undefined ? n : null;
    }, "Card B resized individually out of flex fill");
    const bAfter = await nodeBy((x) => x.id === cardB.id);
    assert.equal(bAfter.styles.height, undefined, "single-axis horizontal resize preserves auto height");
    assert.equal(bAfter.styles.flexShrink, "0", "flexShrink: 0 prevents flex parent from squashing explicit width");

    // 4. Dragging non-absolute Card A reorders it after Card C inside Row 1, and Ctrl+Z restores order.
    const ra = await nodeRect(cardA.id);
    const rc = await nodeRect(cardC.id);
    await ui.click(ra.cx, ra.cy);
    await waitFor(async () => (await uiSel()) === cardA.id, "Card A selected for reorder");
    await ui.drag(ra.cx, ra.cy, rc.cx + rc.w * 0.3, rc.cy);
    await waitFor(async () => {
      const r = await nodeBy((x) => x.id === row1.id);
      return r && r.children[0] === cardB.id && r.children[2] === cardA.id ? r : null;
    }, "Row 1 reordered to [Card B, Card C, Card A]");
    await ui.key("z", 2);
    await waitFor(async () => {
      const r = await nodeBy((x) => x.id === row1.id);
      return r && r.children[0] === cardA.id ? r : null;
    }, "Ctrl+Z restores original flex order");

    // 5. Alt+P switches flex child Card C to position: absolute without jumping or collapsing width.
    await pick(cardC.id);
    const cBefore = await nodeRect(cardC.id);
    await ui.key("p", 1);
    await waitFor(async () => (await nodeBy((x) => x.id === cardC.id))?.styles?.position === "absolute", "Alt+P sets position: absolute");
    const cNode = await nodeBy((x) => x.id === cardC.id);
    assert.ok(cNode.styles.left && cNode.styles.top && cNode.styles.width, "Alt+P captures left/top/width");
    const cAfter = await nodeRect(cardC.id);
    assert.ok(Math.abs(cAfter.x - cBefore.x) < 4 && Math.abs(cAfter.w - cBefore.w) < 4, "Card C stays visually in place");

    await mcp(B, "manage_nodes", { action: "delete", nodeIds: [ab.id] });
    await waitFor(async () => !(await nodeBy((n) => n.id === grid.id)), "ergonomics artboard cleaned up");
  });

  await t.test("PR C: Custom SV color picker, Image edit popover, and WebGL Shaders gallery", async () => {
    await pick(rectId);
    const styles = async () => (await nodeBy((n) => n.id === rectId)).styles;
    const attrs = async () => (await nodeBy((n) => n.id === rectId)).attrs;
    const patchNode = (st: Record<string, unknown>) => fetch(`${B}/api/nodes/${rectId}`, { method: "PATCH", headers: { "content-type": "application/json" }, body: JSON.stringify({ styles: st }) });

    // 1. Custom SV Color Popover opens on swatch click and edits Hex / RGB formats.
    await ui.evalJs(`document.querySelector('#inspector [data-section="node-fill"] .swatch input[type="color"]').click(); true`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('.cp-pop .cp-sv'))`), "custom SV color popover opens");
    await ui.evalJs(`(() => {
      const sel = document.querySelector('.cp-pop select[data-cp-format]');
      sel.value = 'rgb';
      sel.dispatchEvent(new Event('change', { bubbles: true }));
      return true;
    })()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('.cp-pop input[data-cp-rgb="r"]'))`), "RGB inputs appear");
    await ui.evalJs(`(() => {
      const r = document.querySelector('.cp-pop input[data-cp-rgb="r"]');
      r.value = '255';
      r.dispatchEvent(new Event('change', { bubbles: true }));
      return true;
    })()`);
    await waitFor(async () => /^#(ff|fe)/i.test(String((await styles()).backgroundColor || "")), "RGB edit updates layer fill");
    await ui.key("Escape");
    await waitFor(() => ui.evalJs(`!document.querySelector('.cp-pop')`), "Escape closes color popover");

    // 2. Visual Image card & ImageEditPopover Fit / Focal grid / Aspect preset.
    await ui.evalJs(`document.querySelector('#inspector [data-section="node-fill"] [data-fx-mode="image"]').click(); true`);
    await ui.evalJs(`(() => {
      const inp = document.querySelector('#inspector .fx-img-row input[data-mono]');
      inp.value = '/favicon.svg';
      inp.dispatchEvent(new Event('change', { bubbles: true }));
      return true;
    })()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#inspector [data-img-card]'))`), "visual image card visible");
    await ui.evalJs(`document.querySelector('#inspector [data-img-card]').click(); true`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('.img-edit-pop'))`), "ImageEditPopover opens");
    await ui.evalJs(`document.querySelector('.img-edit-pop [data-img-fit="contain"]').click(); true`);
    await waitFor(async () => (await styles()).backgroundSize === "contain", "Image fit set to contain");
    await ui.evalJs(`document.querySelector('.img-edit-pop [data-img-pos="right bottom"]').click(); true`);
    await waitFor(async () => (await styles()).backgroundPosition === "right bottom", "Focal grid updates backgroundPosition");
    await ui.evalJs(`document.querySelector('.img-edit-pop [data-img-aspect="16 / 9"]').click(); true`);
    await waitFor(async () => (await styles()).aspectRatio === "16 / 9", "Aspect preset sets aspectRatio");
    await ui.key("Escape");

    // Reset fill back to blue solid & clear extra image props cleanly.
    await patchNode({ background: null, backgroundImage: null, backgroundSize: null, backgroundPosition: null, backgroundRepeat: null, aspectRatio: null, backgroundColor: "#0000ff" });
    await waitFor(async () => (await styles()).backgroundColor === "#0000ff", "restored blue solid fill");

    // 3. WebGL Shaders gallery from #rail -> apply preset -> canvas overlay -> params -> eye toggle -> export -> remove.
    await ui.evalJs(`document.querySelector('#rail-shaders-btn').click(); true`);
    await waitFor(() => ui.evalJs(`document.querySelectorAll('.shader-pop [data-shader-preset]').length === 10`), "all 10 shader presets rendered");
    await ui.evalJs(`document.querySelector('.shader-pop [data-shader-preset="fluted-glass"]').click(); true`);
    await waitFor(async () => String((await attrs())?.["data-weft-shader"] || "").includes("fluted-glass"), "shader persisted to attrs");
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#shader-stage canvas.weft-shader-canvas'))`), "WebGL shader canvas overlay rendered on stage");

    // Eye toggle hides overlay without deleting shader metadata.
    await ui.evalJs(`document.querySelector('#inspector [data-fx-shader="fluted-glass"] [data-fx-toggle]').click(); true`);
    await waitFor(() => ui.evalJs(`!document.querySelector('#shader-stage canvas.weft-shader-canvas')`), "eye toggle hides shader overlay");
    await ui.evalJs(`document.querySelector('#inspector [data-fx-shader="fluted-glass"] [data-fx-toggle]').click(); true`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#shader-stage canvas.weft-shader-canvas'))`), "eye toggle restores shader overlay");

    // Export parity: default HTML strips data-weft-shader; shaders=1 includes runtime script.
    const cleanHtml = await (await fetch(`${B}/api/export?format=html&nodeId=${encodeURIComponent(rectId)}`)).text();
    assert.ok(!cleanHtml.includes("data-weft-shader"), "default export strips internal shader attr");
    const shaderHtml = await (await fetch(`${B}/api/export?format=html&shaders=1&nodeId=${encodeURIComponent(rectId)}`)).text();
    assert.ok(shaderHtml.includes("__weftShadersReady"), "opt-in shader HTML export includes standalone WebGL runner");

    // Remove shader from Filters section.
    await ui.evalJs(`document.querySelector('#inspector [data-fx-shader-remove]').click(); true`);
    await waitFor(async () => !(await attrs())?.["data-weft-shader"], "shader removed from layer");
    await waitFor(() => ui.evalJs(`!document.querySelector('#shader-stage canvas.weft-shader-canvas')`), "shader canvas overlay cleaned up");
  });

  await t.test("PR D: Consolidated topbar/zoom menu, Design|Theme token manager, and contextual Comments drawer", async () => {
    // 1. #stage-hud retired; #top-tools has no repeating Insert tool and lives inside #stage as floating .selection-pill.
    assert.equal(await ui.evalJs(`Boolean(document.getElementById("stage-hud"))`), false, "#stage-hud permanently retired");
    assert.equal(await ui.evalJs(`Boolean(document.querySelector('#stage #top-tools.selection-pill'))`), true, "#top-tools floats inside #stage");
    assert.equal(await ui.evalJs(`Boolean(document.querySelector('#top-tools [data-top-tool="insert"]'))`), false, "no redundant Insert tool menu in selection pill");

    // 2. Unified Zoom & View menu in #topbar includes pixel grid, zoom-center, wheel-zoom, snap, and guides.
    await ui.evalJs(`document.getElementById("zoom-btn").click(); true`);
    await waitFor(() => ui.evalJs(`!document.getElementById("zoom-menu").hidden`), "Zoom & View popover opens");
    await ui.evalJs(`document.getElementById("pixel-grid-btn").click(); true`);
    assert.equal(await ui.evalJs(`document.getElementById("app").classList.contains("pixel-grid-on")`), true, "Pixel grid toggled on");
    await ui.evalJs(`document.getElementById("pixel-grid-btn").click(); true`);
    await ui.evalJs(`document.getElementById("zoom-center-btn").click(); true`);
    assert.equal(await ui.evalJs(`document.getElementById("zoom-center-btn").classList.contains("snap-on")`), true, "Zoom centers selection toggled on");
    await ui.evalJs(`document.getElementById("zoom-center-btn").click(); true`);
    await ui.key("Escape");

    // 3. Left Sidebar Design | Theme switcher manages tokens by category cleanly.
    await ui.evalJs(`document.querySelector('#left-mode-tabs [data-left-mode="theme"]').click(); true`);
    await waitFor(() => ui.evalJs(`!document.getElementById("left-theme-pane").hidden`), "Theme panel visible");
    await ui.evalJs(`document.querySelector('#left-theme-pane [data-theme-add="colors"]').click(); true`);
    await ui.evalJs(`(() => {
      const n = document.querySelector('#left-theme-pane [data-theme-new-name]');
      const v = document.querySelector('#left-theme-pane [data-theme-new-val]');
      n.value = '--brand-gold';
      n.dispatchEvent(new Event('input', { bubbles: true }));
      v.value = '#f59e0b';
      v.dispatchEvent(new Event('input', { bubbles: true }));
      document.querySelector('#left-theme-pane [data-theme-save]').click();
      return true;
    })()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#left-theme-pane [data-theme-var="--brand-gold"]'))`), "new color token added in Theme panel");
    await ui.evalJs(`document.querySelector('#left-theme-pane [data-theme-var="--brand-gold"] .theme-sw').click(); true`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('.cp-pop'))`), "Theme color swatch opens ColorPopover");
    await ui.key("Escape");
    await fetch(`${B}/api/root-css`, { method: "PATCH", headers: { "content-type": "application/json" }, body: JSON.stringify({ vars: { "--brand-gold": null } }) });
    await ui.evalJs(`document.querySelector('#left-mode-tabs [data-left-mode="design"]').click(); true`);
    await waitFor(() => ui.evalJs(`!document.getElementById("left-design-pane").hidden`), "switched back to Design panel");

    // 4. Contextual Comments tab reveals on Comment tool ('c') and hides on a clean page with 0 comments.
    const curPage = await ui.evalJs(`S.rootId`);
    const tmpPage = await (await fetch(`${B}/api/pages`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ name: "Empty Comments Check" }) })).json();
    await fetch(`${B}/api/pages/${encodeURIComponent(tmpPage.id)}/open`, { method: "POST" });
    await waitFor(async () => (await ui.evalJs(`S.rootId`)) === tmpPage.id, "switched to empty comments page");
    await waitFor(() => ui.evalJs(`document.querySelector('#right-tabs [data-tab="comments"]').hidden`), "Comments tab starts hidden with 0 page comments");
    await ui.key("c");
    await waitFor(() => ui.evalJs(`!document.querySelector('#right-tabs [data-tab="comments"]').hidden`), "Comments tab reveals on Comment tool");
    await ui.key("v");
    await waitFor(() => ui.evalJs(`document.querySelector('#right-tabs [data-tab="comments"]').hidden`), "Comments tab hides again when no threads exist");
    await fetch(`${B}/api/pages/${encodeURIComponent(curPage)}/open`, { method: "POST" });
    await fetch(`${B}/api/pages/${encodeURIComponent(tmpPage.id)}`, { method: "DELETE" });
  });

  await t.test("canvas detach: drag flow section or absolute layer out of artboard onto canvas, cross-artboard drop & Layers top-level detach", async () => {
    const ab = await mcp(B, "create_artboard", {
      name: "Source Frame",
      x: 3200,
      y: 260,
      width: 320,
      height: 240,
      styles: { backgroundColor: "#121212", color: "#ffffff", display: "flex", flexDirection: "column", padding: "16px", gap: "12px", overflow: "hidden" },
    });
    const made = await mcp(B, "write_html", {
      parentId: ab.id,
      html: [
        `<section data-name="Detached Section" style="display:flex;flex-direction:column;gap:8px">`,
        `<span style="font-size:16px;font-weight:700">Made For You</span>`,
        `<div style="display:flex;gap:8px"><div style="flex:1;height:40px;background:#1f1f1f;border-radius:6px">Card A</div><div style="flex:1;height:40px;background:#1f1f1f;border-radius:6px">Card B</div></div>`,
        `</section>`,
        `<div data-name="Floating Badge" style="position:absolute;left:20px;top:160px;width:96px;height:36px;background:#1ed760;color:#000000;border-radius:999px">LIVE</div>`,
      ].join(""),
    });
    const sec = made.created[0];
    const badge = made.created[1];
    const targetAb = await mcp(B, "create_artboard", {
      name: "Target Frame",
      x: 3560,
      y: 260,
      width: 220,
      height: 240,
      styles: { backgroundColor: "#181818" },
    });
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${targetAb.id}"]'))`), "detach test artboards rendered");
    await pick(ab.id);
    await ui.key("2", 8);
    await settle();
    await ui.key("0", 8);
    await settle();
    await ui.key("Escape");

    // 1. Drag flow section OUT above the top edge of Source Frame onto empty canvas -> unclipped ghost mid-drag & detaches to rootId cleanly.
    await pick(sec.id);
    const abRect = await nodeRect(ab.id);
    const secRect = await nodeRect(sec.id);
    const rootId = await ui.evalJs(`S.rootId`);
    await ui.move(secRect.cx, secRect.cy);
    await ui.mouse("mousePressed", secRect.cx, secRect.cy);
    await ui.move(secRect.cx, abRect.y - 90, 6);
    await settle();
    assert.equal(await ui.evalJs(`Boolean(document.querySelector('#world .weft-detach-ghost'))`), true, "unclipped detach ghost renders on #world");
    await ui.mouse("mouseReleased", secRect.cx, abRect.y - 90);
    await waitFor(async () => (await nodeBy((n) => n.id === sec.id))?.parentId === rootId, "Detached Section moved to rootId");

    const secAfter = await nodeBy((n) => n.id === sec.id);
    assert.equal(secAfter.styles.position, "absolute", "detached section becomes top-level absolute frame");
    assert.ok(parseFloat(secAfter.styles.width) >= 280, `preserves flex-stretched width (${secAfter.styles.width})`);
    assert.equal(secAfter.styles.backgroundColor, undefined, "does not inject #ffffff background over dark transparent section");
    assert.ok(secAfter.styles.color, "preserves inherited text color");
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#labels .ab-label[data-id="${sec.id}"]'))`), "detached section gets top-level # artboard label");

    // Drag Detached Section BACK into Source Frame via its # artboard label -> reparents inside Source Frame, clears absolute positioning, removes # label.
    await pick(sec.id);
    const secLabelRect = await waitFor(() => rect(`#labels .ab-label[data-id="${sec.id}"]`), "detached section # label rect");
    await ui.drag(secLabelRect.cx, secLabelRect.cy, abRect.cx, abRect.cy);
    await waitFor(async () => (await nodeBy((n) => n.id === sec.id))?.parentId === ab.id, "Detached Section re-nested back into Source Frame");
    const secBack = await nodeBy((n) => n.id === sec.id);
    assert.equal(secBack.styles.position, undefined, "re-nested section clears position: absolute");
    assert.equal(secBack.styles.left, undefined, "re-nested section clears left");
    assert.equal(secBack.styles.top, undefined, "re-nested section clears top");
    assert.equal(secBack.styles.width, undefined, "re-nested column section restores stretch width");
    await waitFor(() => ui.evalJs(`!document.querySelector('#labels .ab-label[data-id="${sec.id}"]')`), "re-nested section no longer has # artboard label");

    // Ctrl+Z undoes back out -> Ctrl+Shift+Z or Ctrl+Z: drag out again & Ctrl+Z restores.
    await ui.key("z", 2);
    await waitFor(async () => (await nodeBy((n) => n.id === sec.id))?.parentId === rootId, "Ctrl+Z undoes re-nest back to detached canvas frame");
    await ui.key("z", 2);
    await waitFor(async () => (await nodeBy((n) => n.id === sec.id))?.parentId === ab.id, "second Ctrl+Z restores section into Source Frame");

    // 2. Drag absolute Floating Badge out onto empty canvas (above Source Frame), then into Target Frame (cross-artboard).
    await pick(badge.id);
    const badgeRect0 = await nodeRect(badge.id);
    const abRectNow = await nodeRect(ab.id);
    await ui.drag(badgeRect0.cx, badgeRect0.cy, abRectNow.x + abRectNow.w * 0.25, abRectNow.y - 45);
    await waitFor(async () => (await nodeBy((n) => n.id === badge.id))?.parentId === rootId, "absolute Floating Badge detached to canvas");
    await ui.key("z", 2);
    await waitFor(async () => (await nodeBy((n) => n.id === badge.id))?.parentId === ab.id, "Ctrl+Z restores Floating Badge into Source Frame");
    await pick(badge.id);
    const badgeRect1 = await nodeRect(badge.id);
    const targetRect = await nodeRect(targetAb.id);
    await ui.drag(badgeRect1.cx, badgeRect1.cy, targetRect.cx, targetRect.cy);
    await waitFor(async () => (await nodeBy((n) => n.id === badge.id))?.parentId === targetAb.id, "Floating Badge moved from Source Frame into Target Frame");

    // 3. Layers panel: drag Detached Section above Target Frame row ("before" edge) pulls it to top-level.
    await pick(ab.id);
    await ui.evalJs(`(() => {
      const tw = document.querySelector('#layers .row[data-id="${ab.id}"] [data-twist]');
      if (tw && !tw.classList.contains("open")) tw.click();
    })()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#layers .row[data-id="${sec.id}"]'))`), "sec row visible in Layers");
    await ui.evalJs(`(() => {
      const from = document.querySelector('#layers .row[data-id="${sec.id}"]');
      const to = document.querySelector('#layers .row[data-id="${targetAb.id}"]');
      const r = to.getBoundingClientRect(), dt = new DataTransfer(), y = r.top + r.height * 0.1;
      from.dispatchEvent(new DragEvent("dragstart", { bubbles: true, dataTransfer: dt }));
      to.dispatchEvent(new DragEvent("dragover", { bubbles: true, cancelable: true, dataTransfer: dt, clientY: y }));
      to.dispatchEvent(new DragEvent("drop", { bubbles: true, cancelable: true, dataTransfer: dt, clientY: y }));
      from.dispatchEvent(new DragEvent("dragend", { bubbles: true, dataTransfer: dt }));
    })()`);
    await waitFor(async () => (await nodeBy((n) => n.id === sec.id))?.parentId === rootId, "Layers panel before-artboard drop pulls section to root");

    await mcp(B, "manage_nodes", { action: "delete", nodeIds: [ab.id, sec.id, badge.id, targetAb.id] });
  });

  await t.test("PR 1: TopTools menus/tooltips unclipped, setTool preserves stage-dark, Export closes on navigation & toast inert", async () => {
    const ab = await mcp(B, "create_artboard", { name: "Very Long Screen Title For Tooltip Verification", x: 3200, y: 260, width: 320, height: 240 });
    const inner = await mcp(B, "write_html", { parentId: ab.id, html: `<svg width="80" height="80" viewBox="0 0 80 80"><rect x="10" y="10" width="60" height="60" fill="#3b82f6"/></svg>` });
    const shapeId = inner.created[0].id;
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${shapeId}"]'))`), "PR 1 test artboard rendered");

    // 1. setTool preserves stage-dark and header title tooltips track project/page/artboard names.
    await pick(shapeId);
    assert.equal(await ui.evalJs(`document.getElementById("stage").classList.contains("stage-dark")`), true, "stage-dark present before setTool");
    await ui.key("r");
    await ui.key("v");
    assert.equal(await ui.evalJs(`document.getElementById("stage").classList.contains("stage-dark")`), true, "stage-dark survives setTool switches");
    assert.equal(await ui.evalJs(`document.getElementById("crumb-ab").title`), "Very Long Screen Title For Tooltip Verification", "artboard crumb sets full title");
    assert.match(await ui.evalJs(`document.querySelector('#right-head [data-action="preview"]').title`), /Shift\+P/, "Preview tooltip shows Shift+P");

    // 2. TopTools tooltip & compact dropdown menu render unclipped inside viewport (not trapped in #top-tools transform/overflow).
    await ui.evalJs(`(() => {
      document.getElementById("stage").style.maxWidth = "180px";
      window.dispatchEvent(new Event("resize"));
    })()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#top-tools [data-top-tool="menu-vector"]'))`), "compact mode folds Vector menu");
    await ui.evalJs(`document.querySelector('#top-tools [data-top-tool="menu-vector"]').click()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#top-tools .tt-menu'))`), "TopTools compact menu opens");
    const menuRect = await rect("#top-tools .tt-menu");
    assert.ok(menuRect.w >= 180 && menuRect.h >= 60 && menuRect.y >= 40, `TopTools dropdown menu unclipped (${menuRect.w}x${menuRect.h} at y=${menuRect.y})`);
    await ui.key("Escape");
    await ui.evalJs(`(() => { document.getElementById("stage").style.maxWidth = ""; window.dispatchEvent(new Event("resize")); })()`);

    // 3. Comment pins sit above selection/hover/vector overlays, Export closes on Design System switch, and toast is inert after hiding.
    assert.ok(Number(await ui.evalJs(`getComputedStyle(document.getElementById("comment-pins")).zIndex`)) > Number(await ui.evalJs(`getComputedStyle(document.getElementById("sel-box")).zIndex`)), "#comment-pins stacks above #sel-box");
    await ui.evalJs(`document.getElementById("export-btn").click()`);
    await waitFor(() => ui.evalJs(`!document.getElementById("export-menu").hidden`), "export menu opens");
    await ui.evalJs(`weft.openDesignSystemTab()`);
    await waitFor(() => ui.evalJs(`document.getElementById("export-menu").hidden`), "export menu closes when switching to Design System tab");
    await ui.evalJs(`weft.closeDesignSystemTab()`);
    await waitFor(() => ui.evalJs(`document.getElementById("design-system-view").hidden`), "Design System closed");

    await ui.evalJs(`toast("Undoable action", { action: "Undo", ms: 80 })`);
    assert.equal(await ui.evalJs(`document.getElementById("toast").hasAttribute("inert")`), false, "visible toast is interactive");
    await ui.evalJs(`document.querySelector("#toast .toast-act").click()`);
    assert.equal(await ui.evalJs(`document.getElementById("toast").hasAttribute("inert")`), true, "dismissed toast becomes inert");

    await mcp(B, "manage_nodes", { action: "delete", nodeIds: [ab.id] });
  });

  await t.test("PR 2: page-switch clears multi/vector/text-edit, tab-back loading recovery, modal keys & DesignSystemView save race", async () => {
    const ab = await mcp(B, "create_artboard", { name: "PR2 Page1 Board", x: 3600, y: 260, width: 320, height: 240 });
    const created = await mcp(B, "write_html", {
      parentId: ab.id,
      html: `<div data-name="BoxA" style="width:100px;height:60px;background:#3b82f6"></div><p data-name="Copy" style="color:#fff">Hello Page 1</p><svg width="60" height="60" viewBox="0 0 60 60"><rect x="6" y="6" width="48" height="48" fill="#22c55e"/></svg>`,
    });
    const [boxId, copyId, svgId] = [created.created[0].id, created.created[1].id, created.created[2].id];
    const p2 = await mcp(B, "pages", { action: "create", name: "PR2 Page 2" });
    const pagesBefore = (await state()).pages as string[];
    const p1Id = pagesBefore[0];
    await mcp(B, "pages", { action: "switch", pageId: p1Id });
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${svgId}"]'))`), "PR 2 Page 1 rendered");

    // 1. Page switch cleans up multi-select and vector edit cleanly without cross-page leak.
    await ui.evalJs(`(() => { weft.select(${JSON.stringify(svgId)}); })()`);
    await waitFor(() => ui.evalJs(`sel === ${JSON.stringify(svgId)}`), "svg selected");
    await ui.key("Enter");
    await waitFor(() => ui.evalJs(`document.getElementById("vector-overlay").children.length > 0`), "entered vector edit on Page 1");
    await mcp(B, "pages", { action: "switch", pageId: p2.id });
    await waitFor(() => ui.evalJs(`S?.rootId === ${JSON.stringify(p2.id)}`), "switched to Page 2");
    assert.equal(await ui.evalJs(`sel`), null, "page switch clears sel");
    assert.equal(await ui.evalJs(`weft.selectedIds().length`), 0, "page switch clears multi selection");
    assert.equal(await ui.evalJs(`document.getElementById("vector-overlay").children.length`), 0, "page switch clears vector overlay");

    // Switch back to Page 1, test active text-edit + multi cleanup on page switch.
    await mcp(B, "pages", { action: "switch", pageId: p1Id });
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${copyId}"]'))`), "back on Page 1");
    const copyRect = await nodeRect(copyId);
    await ui.click(copyRect.cx, copyRect.cy, 2);
    await waitFor(() => ui.evalJs(`editingId === ${JSON.stringify(copyId)}`), "text edit active on Page 1");
    await ui.evalJs(`document.querySelector('#world [data-node-id="${copyId}"]').innerText = "Edited On Page 1"`);
    await mcp(B, "pages", { action: "switch", pageId: p2.id });
    await waitFor(() => ui.evalJs(`S?.rootId === ${JSON.stringify(p2.id)}`), "switched to Page 2 during edit");
    assert.equal(await ui.evalJs(`editingId`), null, "page switch ends active text edit cleanly");
    assert.equal(await ui.evalJs(`Boolean(pendingRender)`), false, "render() is not stuck on pendingRender");

    // Clean up Page 2
    await mcp(B, "pages", { action: "switch", pageId: p1Id });
    await waitFor(() => ui.evalJs(`S?.rootId === ${JSON.stringify(p1Id)}`), "back to Page 1");
    await mcp(B, "pages", { action: "delete", pageId: p2.id });
    await mcp(B, "manage_nodes", { action: "delete", nodeIds: [ab.id] });

    // 2. Ctrl+K toggles CommandPalette closed, and !dashModal.hidden gates global shortcuts.
    await ui.key("k", 2);
    await waitFor(() => ui.evalJs(`!document.getElementById("cmdk").hidden`), "Ctrl+K opens cmdk");
    await ui.key("k", 2);
    await waitFor(() => ui.evalJs(`document.getElementById("cmdk").hidden`), "second Ctrl+K closes cmdk");
    await ui.evalJs(`weft.newProjectTab()`);
    await waitFor(() => ui.evalJs(`!document.getElementById("dash-modal").hidden`), "dashModal visible");
    await ui.key("k", 2);
    assert.equal(await ui.evalJs(`document.getElementById("cmdk").hidden`), true, "Ctrl+K blocked while dashModal is open");
    await ui.key("Escape");
    await waitFor(() => ui.evalJs(`document.getElementById("dash-modal").hidden`), "Escape closes dashModal");

    // 3. Closing Design System tab behind Settings returns to Home (when opened from Home), and Ctrl+, closes Settings.
    await ui.evalJs(`weft.goHome()`);
    await waitFor(() => ui.evalJs(`!document.getElementById("dashboard").hidden`), "on Home");
    await ui.evalJs(`weft.openDesignSystemTab()`);
    await waitFor(() => ui.evalJs(`!document.getElementById("design-system-view").hidden`), "Design System opened from Home");
    await ui.key(",", 2);
    await waitFor(() => ui.evalJs(`!document.getElementById("settings-modal").hidden`), "Ctrl+, opens Settings");
    await ui.evalJs(`weft.closeDesignSystemTab()`);
    await ui.key(",", 2);
    await waitFor(() => ui.evalJs(`document.getElementById("settings-modal").hidden`), "second Ctrl+, closes Settings");
    assert.equal(await ui.evalJs(`document.getElementById("dashboard").hidden`), false, "closing Settings after closing background Design System tab returns to Home");

    // 4. Switching back to already-loaded tab clears #loading-screen cleanly instead of hanging.
    const curId = await ui.evalJs(`S.id`);
    await ui.evalJs(`(() => { weft.activateTab("nonexistent-slow-tab-id"); weft.activateTab(${JSON.stringify(curId)}); })()`);
    assert.equal(await ui.evalJs(`document.getElementById("loading-screen").dataset.loading`), "0", "switching back to current tab cancels loading overlay immediately");

    // 5. DesignSystemView concurrent save + rapid doc switch does not overwrite Doc B with Doc A's PUT result.
    await ui.evalJs(`weft.openDesignSystemTab()`);
    await waitFor(() => ui.evalJs(`!document.getElementById("design-system-view").hidden`), "Design System view visible");
    const docA = await mcp(B, "design_docs", { action: "create", name: "Race Doc A", content: "# Doc A v1" });
    const docB = await mcp(B, "design_docs", { action: "create", name: "Race Doc B", content: "# Doc B Fixed" });
    await ui.evalJs(`weft.openDesignSystemTab("Race Doc A")`);
    await waitFor(() => ui.evalJs(`document.getElementById("dd-name-input")?.value === "Race Doc A"`), "Doc A loaded");
    await ui.evalJs(`(() => {
      const ta = document.querySelector('#design-system-view textarea');
      ta.value = "# Doc A Updated";
      ta.dispatchEvent(new Event("input", { bubbles: true }));
      const bItem = [...document.querySelectorAll('#design-system-view .dd-item')].find(el => el.textContent.includes("Race Doc B"));
      bItem?.click();
    })()`);
    await waitFor(() => ui.evalJs(`document.getElementById("dd-name-input")?.value === "Race Doc B"`), "Doc B stays loaded cleanly");
    assert.equal(await ui.evalJs(`document.querySelector('#design-system-view textarea')?.value`), "# Doc B Fixed", "Doc B content was not overwritten by Doc A's in-flight save");
    await ui.evalJs(`weft.closeDesignSystemTab()`);
    await ui.evalJs(`weft.activateTab(${JSON.stringify(curId)})`);
    await mcp(B, "design_docs", { action: "delete", id: docA.id });
    await mcp(B, "design_docs", { action: "delete", id: docB.id });
    void boxId;
  });

  await t.test("PR 3: NW clamp past 1px, Shift+marquee in unselected artboard, wheel isolation, Snap 8px min clamp, moveEpoch nudge & vectorExit", async () => {
    const ab = await mcp(B, "create_artboard", { name: "PR3 Frame", x: 3800, y: 260, width: 420, height: 320 });
    const created = await mcp(B, "write_html", {
      parentId: ab.id,
      html: `<div data-name="Box1" style="position:absolute;left:100px;top:100px;width:60px;height:60px;background:#3b82f6"></div><div data-name="Box2" style="position:absolute;left:220px;top:100px;width:60px;height:60px;background:#22c55e"></div><svg width="64" height="64" viewBox="0 0 64 64"><rect x="8" y="8" width="48" height="48" fill="#f97316"/></svg>`,
    });
    const [box1Id, box2Id, svgId] = [created.created[0].id, created.created[1].id, created.created[2].id];
    const shapeId = (await nodes()).find((n) => n.parentId === svgId)?.id;
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${svgId}"]'))`), "PR 3 layers rendered");
    await pick(ab.id);
    await ui.key("2", 8);
    await settle();

    // 1. Left/top (NW) resize clamped past 1px keeps right (160) & bottom (160) opposite edges anchored.
    await pick(box1Id);
    const b1r = await nodeRect(box1Id);
    await ui.drag(b1r.x - 4, b1r.y - 4, b1r.x + b1r.w + 40, b1r.y + b1r.h + 40);
    await waitFor(async () => (await nodeBy((n) => n.id === box1Id)).styles.width === "1px", "NW resize clamped to 1px");
    const b1After = await nodeBy((n) => n.id === box1Id);
    assert.equal(parseFloat(b1After.styles.left) + parseFloat(b1After.styles.width), 160, "right edge anchored at 160");
    assert.equal(parseFloat(b1After.styles.top) + parseFloat(b1After.styles.height), 160, "bottom edge anchored at 160");
    await mcp(B, "update_styles", { updates: [{ nodeIds: [box1Id], styles: { left: 100, top: 100, width: 60, height: 60 } }] });
    await waitFor(async () => (await nodeBy((n) => n.id === box1Id)).styles.width === "60px", "Box1 restored");

    // 2. Nudge -> Inspector X change -> immediate ArrowRight uses updated X (moveEpoch bump).
    await pick(box1Id);
    await ui.key("ArrowRight");
    await waitFor(async () => (await nodeBy((n) => n.id === box1Id)).styles.left === "101px", "nudged to 101");
    await ui.evalJs(`(() => {
      const inp = document.querySelector('#inspector [data-style="left"]');
      inp.value = "140";
      inp.dispatchEvent(new Event("change", { bubbles: true }));
    })()`);
    await waitFor(async () => (await nodeBy((n) => n.id === box1Id)).styles.left === "140px", "inspector moved to 140");
    await ui.key("ArrowRight");
    await waitFor(async () => (await nodeBy((n) => n.id === box1Id)).styles.left === "141px", "nudge after inspector uses new moveEpoch (141px)");

    // 3. Shift+marquee inside unselected artboard background keeps Box1 and adds Box2.
    await pick(box1Id);
    const abR = await nodeRect(ab.id);
    const b2R = await nodeRect(box2Id);
    await ui.move(abR.x + abR.w - 10, abR.y + abR.h - 10);
    await ui.send("Input.dispatchMouseEvent", { type: "mousePressed", x: abR.x + abR.w - 10, y: abR.y + abR.h - 10, button: "left", clickCount: 1, modifiers: 8 });
    await ui.send("Input.dispatchMouseEvent", { type: "mouseMoved", x: b2R.cx, y: b2R.cy, buttons: 1, modifiers: 8 });
    await ui.send("Input.dispatchMouseEvent", { type: "mouseReleased", x: b2R.cx, y: b2R.cy, button: "left", clickCount: 1, modifiers: 8 });
    await waitFor(() => ui.evalJs(`(() => { const ids = weft.selectedIds(); return ids.includes(${JSON.stringify(box1Id)}) && ids.includes(${JSON.stringify(box2Id)}); })()`), "Shift+marquee added Box2 to selection");

    // 4. Snap 8px narrow draw clamps to >= 8px instead of 0px.
    await ui.key("g", 8);
    await ui.key("r");
    const abR2 = await nodeRect(ab.id);
    await ui.drag(abR2.x + 20, abR2.y + 20, abR2.x + 26, abR2.y + 26);
    const drawn = await waitFor(() => nodeBy((n) => n.parentId === ab.id && n.name === "Rectangle"), "narrow snapped rect created");
    assert.ok(parseFloat(drawn.styles.width) >= 8 && parseFloat(drawn.styles.height) >= 8, `clamped snapped rect >= 8px (got ${drawn.styles.width}x${drawn.styles.height})`);
    await ui.key("g", 8);
    await mcp(B, "manage_nodes", { action: "delete", nodeIds: [drawn.id] });

    // 5. Wheel inside #comment-thread does not zoom #world.
    const cmt = await mcp(B, "comments", { action: "create", nodeId: ab.id, text: "Wheel guard test" });
    await waitFor(() => ui.evalJs(`(() => { if (document.getElementById("comment-thread").hidden) weft.openCommentThread(${JSON.stringify(cmt.id)}); return !document.getElementById("comment-thread").hidden; })()`), "comment thread opened");
    const txBefore = await ui.evalJs(`document.getElementById("world").style.transform`);
    await ui.evalJs(`document.getElementById("comment-thread").dispatchEvent(new WheelEvent("wheel", { deltaY: -200, ctrlKey: true, bubbles: true, cancelable: true }))`);
    assert.equal(await ui.evalJs(`document.getElementById("world").style.transform`), txBefore, "wheel inside comment thread did not zoom canvas");
    await ui.evalJs(`weft.closeCommentThread()`);
    await fetch(`${B}/api/comments/${cmt.id}`, { method: "DELETE" });

    // 6. Selecting shapeId in Layers while vectorEdit active exits vectorEdit cleanly and restores <svg> overflow.
    await pick(svgId);
    await ui.key("Enter");
    await waitFor(() => ui.evalJs(`document.getElementById("vector-overlay").children.length > 0`), "vector edit entered");
    await ui.evalJs(`weft.select(${JSON.stringify(shapeId)})`);
    assert.equal(await ui.evalJs(`document.getElementById("vector-overlay").children.length`), 0, "selecting shapeId exited vectorEdit cleanly");
    assert.equal(await ui.evalJs(`document.querySelector('#world [data-node-id="${svgId}"]')?.style.overflow`), "", "<svg> overflow restored on exit");

    await mcp(B, "manage_nodes", { action: "delete", nodeIds: [ab.id] });
  });

  await t.test("PR 4: Inspector Escape cancel, class overrides, Fills popover/order, ThemePanel raw CSS replace, CommentsPanel filter reset", async () => {
    const ab = await mcp(B, "create_artboard", { name: "PR4 Frame", x: 4300, y: 260, width: 420, height: 320 });
    await mcp(B, "root_css", {
      action: "update",
      css: `:root { --pr4accent: #3b82f6; }\n.pr4card { overflow: hidden; flex-wrap: wrap; width: 200px; }\n.pr4stale { color: #123456; }`,
    });
    const created = await mcp(B, "write_html", {
      parentId: ab.id,
      html: `<div data-name="ClsBox" class="pr4card" style="height:80px;display:flex;background-image:linear-gradient(90deg, #ff0000 80%, #0000ff 20%)"><p data-name="ClsTxt" style="color:#111111">Hello</p></div>`,
    });
    const boxId = created.created[0].id;
    const txtId = (await nodes()).find((n) => n.parentId === boxId)?.id;
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${txtId}"]'))`), "PR 4 nodes rendered");

    // 1. Escape in composite Border, Shadow & Text inputs + invalid resets do not commit bogus values.
    await pick(boxId);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#inspector [data-fx-add="border"]'))`), "Border section rendered");
    await ui.evalJs(`document.querySelector('#inspector [data-fx-add="border"]').click()`);
    const borderW = `#inspector [data-fx-border] [data-fx="width"]`;
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('${borderW}'))`), "Border width input rendered");
    await ui.evalJs(`(() => {
      const inp = document.querySelector('${borderW}');
      inp.focus();
      inp.value = "9px";
      inp.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
    })()`);
    await settle();
    assert.equal((await nodeBy((n) => n.id === boxId)).styles.border, "1px solid #d4d8e0", "Escape cancelled Border width edit without committing 9px");

    await ui.evalJs(`document.querySelector('#inspector [data-fx-add="shadow"]').click()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#inspector [data-fx-shadow="0"] [data-fx="y"]'))`), "Shadow Y input rendered");
    await waitFor(async () => Boolean((await nodeBy((n) => n.id === boxId)).styles.boxShadow), "default boxShadow saved");
    const initShadow = (await nodeBy((n) => n.id === boxId)).styles.boxShadow;
    await ui.evalJs(`(() => {
      const inp = document.querySelector('#inspector [data-fx-shadow="0"] [data-fx="y"]');
      inp.focus();
      inp.value = "99";
      inp.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
    })()`);
    await settle();
    assert.equal((await nodeBy((n) => n.id === boxId)).styles.boxShadow, initShadow, "Escape cancelled Shadow Y edit without committing 99px");

    await ui.evalJs(`(() => {
      const op = document.querySelector('#inspector [data-style="opacity"][data-kind="percent"]');
      op.focus();
      op.value = "abc";
      op.dispatchEvent(new Event("change", { bubbles: true }));
    })()`);
    await settle();
    assert.equal((await nodeBy((n) => n.id === boxId)).styles.opacity ?? "", "", "invalid percent input does not save 100%");

    // 2. Shared-class overrides: unchecking Clip content writes "visible"; selecting Wrap nowrap writes "nowrap"; Width Auto writes "auto".
    await ui.evalJs(`document.querySelector('#inspector input[type="checkbox"][data-style="overflow"]').click()`);
    await waitFor(async () => (await nodeBy((n) => n.id === boxId)).styles.overflow === "visible", "Clip unchecked wrote explicit visible over class hidden");

    await ui.evalJs(`(() => {
      const wrap = Array.from(document.querySelectorAll('#inspector [data-style="flexWrap"]')).find(Boolean);
      if (wrap) {
        const opt = Array.from(wrap.options).find((o) => o.textContent === "nowrap");
        wrap.value = opt.value;
        wrap.dispatchEvent(new Event("change", { bubbles: true }));
      }
    })()`);
    await waitFor(async () => (await nodeBy((n) => n.id === boxId)).styles.flexWrap === "nowrap", "Flex wrap wrote explicit nowrap over class wrap");

    await ui.evalJs(`(() => {
      const sel = document.querySelector('#inspector [data-size="width"]');
      sel.value = "auto";
      sel.dispatchEvent(new Event("change", { bubbles: true }));
    })()`);
    await waitFor(async () => (await nodeBy((n) => n.id === boxId)).styles.width === "auto", "Width Auto wrote explicit auto over class width");

    // 3. FillsSection: keeps gradient settings popover open across angle/stop edits and sorts stops ascending.
    await ui.evalJs(`document.querySelector('#inspector [data-fx-fill="0"] button[aria-label="Gradient options"]').click()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#inspector .fx-grad-pop'))`), "gradient popover opened");
    await ui.evalJs(`(() => {
      const angle = document.querySelector('#inspector [data-fx-fill="0"] [data-fx="angle"]');
      angle.value = "45";
      angle.dispatchEvent(new Event("change", { bubbles: true }));
    })()`);
    await waitFor(async () => String((await nodeBy((n) => n.id === boxId)).styles.backgroundImage || "").includes("45deg"), "gradient angle updated");
    assert.equal(await ui.evalJs(`Boolean(document.querySelector('#inspector .fx-grad-pop'))`), true, "gradient popover stayed open after angle edit");
    await ui.evalJs(`(() => {
      const pos0 = document.querySelector('#inspector [data-fx-fill="0"] [data-fx-stop="0"] [data-fx="pos"]');
      pos0.value = "85";
      pos0.dispatchEvent(new Event("change", { bubbles: true }));
    })()`);
    await waitFor(async () => String((await nodeBy((n) => n.id === boxId)).styles.backgroundImage || "").includes("#0000ff 20%, #ff0000 85%"), "stops normalized in ascending order");
    assert.equal(await ui.evalJs(`Boolean(document.querySelector('#inspector .fx-grad-pop'))`), true, "gradient popover stayed open after stop edit");

    // FillsSection: switching to Image draft stays open across unrelated style patches, and TextSection Escape/invalid resets work cleanly.
    await ui.evalJs(`document.querySelector('#inspector [data-fx-fill="0"] [data-fx-mode="image"]').click()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#inspector [data-fx-fill="0"] .fx-img-row'))`), "Image fill draft row opened");
    await ui.evalJs(`(() => {
      const op = document.querySelector('#inspector [data-style="opacity"][data-kind="percent"]');
      op.value = "90";
      op.dispatchEvent(new Event("change", { bubbles: true }));
    })()`);
    await waitFor(async () => Number((await nodeBy((n) => n.id === boxId)).styles.opacity) === 0.9, "opacity updated to 0.9");
    assert.equal(await ui.evalJs(`Boolean(document.querySelector('#inspector [data-fx-fill="0"] .fx-img-row'))`), true, "Image fill draft row stayed open across style patch");

    await pick(txtId);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#inspector [data-typo-add="text-shadow"]'))`), "Text shadow button rendered");
    await ui.evalJs(`document.querySelector('#inspector [data-typo-add="text-shadow"]').click()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#inspector [data-typo-shadow="0"] [data-typo-ts="blur"]'))`), "Text shadow blur input rendered");
    await waitFor(async () => Boolean((await nodeBy((n) => n.id === txtId)).styles.textShadow), "default textShadow saved");
    const initTs = (await nodeBy((n) => n.id === txtId)).styles.textShadow;
    await ui.evalJs(`(() => {
      const inp = document.querySelector('#inspector [data-typo-shadow="0"] [data-typo-ts="blur"]');
      inp.focus();
      inp.value = "55";
      inp.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
    })()`);
    await settle();
    assert.equal((await nodeBy((n) => n.id === txtId)).styles.textShadow, initTs, "Escape cancelled Text shadow blur edit");
    await ui.evalJs(`(() => {
      const inp = document.querySelector('#inspector [data-typo-shadow="0"] [data-typo-ts="blur"]');
      inp.focus();
      inp.value = "bad";
      inp.dispatchEvent(new Event("change", { bubbles: true }));
    })()`);
    await settle();
    assert.equal(await ui.evalJs(`document.querySelector('#inspector [data-typo-shadow="0"] [data-typo-ts="blur"]')?.value`), "4", "invalid Text shadow blur resets DOM value");
    await pick(boxId);

    // 4. ThemePanel: keeps tokens & classes under multi-selection, deletes omitted rules with replace:true, and closes activeColor when token vanishes.
    await ui.evalJs(`weft.select(${JSON.stringify(boxId)}, true); weft.select(${JSON.stringify(txtId)}, true);`);
    await ui.evalJs(`document.querySelector('[data-left-mode="theme"]').click()`);
    await waitFor(() => ui.evalJs(`document.querySelectorAll('#left-theme-pane .theme-row[data-theme-var]').length >= 1`), "ThemePanel shows tokens during multi-selection");
    await ui.evalJs(`if (!document.querySelector('#left-theme-pane .link-toggle')) document.querySelector('#left-theme-pane .theme-io-toggle').click()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#left-theme-pane .link-toggle'))`), "Import/Export & CSS expanded");
    await ui.evalJs(`if (!document.getElementById("theme-root-css")) document.querySelector('#left-theme-pane .link-toggle').click()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#theme-root-css'))`), "ThemePanel raw CSS opened");
    await ui.evalJs(`(() => {
      const ta = document.querySelector('#theme-root-css');
      ta.value = ".pr4card { overflow: hidden; }";
      Array.from(document.querySelectorAll('#left-theme-pane button')).find((b) => /Apply theme CSS/i.test(b.textContent || ""))?.click();
    })()`);
    await waitFor(async () => {
      const css = await mcp(B, "root_css", { action: "get", format: "full" });
      return !css.vars?.["--pr4accent"] && !css.definedClasses?.includes("pr4stale");
    }, "ThemePanel Apply CSS replace:true deleted omitted var and class");
    await mcp(B, "root_css", { action: "update", css: ":root { --pr4temp: #ff0055; }" });
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#left-theme-pane .theme-row[data-theme-var="--pr4temp"] .theme-sw'))`), "temp swatch rendered");
    await ui.evalJs(`document.querySelector('#left-theme-pane .theme-row[data-theme-var="--pr4temp"] .theme-sw').click()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('.cp-pop'))`), "ThemePanel color popover opened");
    await mcp(B, "root_css", { action: "update", replace: true, css: ".pr4card { overflow: hidden; }" });
    await waitFor(() => ui.evalJs(`!document.querySelector('.cp-pop')`), "ThemePanel closed activeColor popover when token was deleted");

    // Switch left rail back to Design
    await ui.evalJs(`document.querySelector('[data-left-mode="design"]').click()`);

    // 5. CommentsPanel: authorFilter resets to "all" when filtered author disappears or only 1 author remains.
    // Isolate on a clean page so prior test comments don't inflate author count.
    const pr4Page = await mcp(B, "pages", { action: "create", name: "PR4 Comments Page" });
    await mcp(B, "pages", { action: "switch", pageId: pr4Page.id });
    const abC = await mcp(B, "create_artboard", { name: "PR4 Cmt Board", x: 100, y: 100, width: 320, height: 240 });
    const c1Res = await fetch(`${B}/api/comments`, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ nodeId: abC.id, text: "User comment" }),
    });
    const c1 = await c1Res.json();
    const c2 = await mcp(B, "comments", { action: "create", nodeId: abC.id, text: "Agent comment" });
    await waitFor(() => ui.evalJs(`!document.querySelector('#right-tabs [data-tab="comments"]').hidden`), "Comments tab revealed");
    await ui.evalJs(`document.querySelector('#right-tabs [data-tab="comments"]').click()`);
    await waitFor(() => ui.evalJs(`document.querySelectorAll('#comments-panel .cmts-authors button').length >= 3`), "authorFilter shows All + 2 authors");
    await ui.evalJs(`Array.from(document.querySelectorAll('#comments-panel .cmts-authors button')).find((b) => b.textContent?.trim() !== "All" && b.textContent?.trim() !== "you")?.click()`);
    await waitFor(() => ui.evalJs(`document.querySelectorAll('#comments-panel .cmt-row').length === 1`), "authorFilter shows only agent thread");
    await fetch(`${B}/api/comments/${c2.id}`, { method: "DELETE" });
    await waitFor(() => ui.evalJs(`document.querySelector('#comments-panel .cmts-authors') === null && document.querySelectorAll('#comments-panel .cmt-row').length === 1`), "authorFilter reset & revealed remaining user thread");
    await fetch(`${B}/api/comments/${c1.id}`, { method: "DELETE" });
    await ui.evalJs(`document.querySelector('#right-tabs [data-tab="design"]').click()`);

    const allPages = await mcp(B, "pages", { action: "list" });
    const firstPageId = allPages.pages.find((p) => p.id !== pr4Page.id)?.id;
    if (firstPageId) await mcp(B, "pages", { action: "switch", pageId: firstPageId });
    await mcp(B, "pages", { action: "delete", pageId: pr4Page.id });
    await mcp(B, "manage_nodes", { action: "delete", nodeIds: [ab.id] });
    await mcp(B, "root_css", { action: "update", replace: true, css: "" });
  });

  await t.test("CSS animations: ThemePanel keyframes/motion tokens, Inspector MotionSection, canvas wk- scoping, and pause/replay", async () => {
    await mcp(B, "root_css", {
      action: "update",
      css: `
        :root { --dur-base: 350ms; }
        @keyframes fadeSlideIn { from { opacity: 0; } to { opacity: 1; } }
        .anim-box { animation: fadeSlideIn var(--dur-base) ease both; }
      `,
    });
    const ab = await mcp(B, "create_artboard", { name: "Anim UI Board", width: 400, height: 300 });
    await mcp(B, "write_html", { parentId: ab.id, html: `<div data-name="Animated Box" style="width:120px;height:80px;background:#3b82f6"></div>` });
    const boxId = (await nodeBy((n) => n.name === "Animated Box")).id;
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${boxId}"]'))`), "box rendered");

    // ThemePanel shows Motion token group & Keyframes section
    await ui.evalJs(`document.querySelector('[data-left-mode="theme"]').click()`);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#left-theme-pane [data-theme-group="motion"] [data-theme-var="--dur-base"]'))`), "Motion token --dur-base rendered");
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#left-theme-pane [data-theme-group="keyframes"] .class-chip'))`), "Keyframes chip rendered");
    assert.match(await ui.evalJs(`document.querySelector('#left-theme-pane [data-theme-group="keyframes"] .class-chip')?.textContent || ""`), /@fadeSlideIn/);
    await ui.evalJs(`document.querySelector('[data-left-mode="design"]').click()`);

    // Inspector MotionSection selects @keyframes & duration, scoping to wk-fadeSlideIn on #world
    await pick(boxId);
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#inspector [data-section="node-motion"]'))`), "Motion section rendered");
    await ui.evalJs(`(() => {
      const sec = document.querySelector('#inspector [data-section="node-motion"]');
      if (sec.classList.contains("closed")) sec.querySelector(".sec-toggle").click();
    })()`);
    await ui.evalJs(`(() => {
      const sel = document.querySelector('#inspector [data-section="node-motion"] select[data-style="animationName"]');
      sel.value = "fadeSlideIn";
      sel.dispatchEvent(new Event("change", { bubbles: true }));
      const dur = document.querySelector('#inspector [data-section="node-motion"] input[data-style="animationDuration"]');
      dur.value = "400";
      dur.dispatchEvent(new Event("change", { bubbles: true }));
    })()`);
    await waitFor(async () => {
      const st = (await nodeBy((n) => n.id === boxId)).styles;
      return st.animationName === "fadeSlideIn" && st.animationDuration === "400ms";
    }, "MotionSection committed animationName and ms duration");
    await waitFor(async () => (await ui.evalJs(`getComputedStyle(document.querySelector('#world [data-node-id="${boxId}"]')).animationName`)) === "wk-fadeSlideIn", "canvas computed animationName uses wk-fadeSlideIn");

    // Pause & Replay canvas animations toggle
    await ui.evalJs(`document.getElementById("pause-anims-btn").click()`);
    assert.equal(await ui.evalJs(`document.getElementById("world").classList.contains("animations-paused")`), true);
    await ui.evalJs(`document.getElementById("replay-anims-btn").click()`);
    assert.equal(await ui.evalJs(`document.getElementById("world").classList.contains("animations-paused")`), false);

    // Export Menu Video controls: duration, fps, scale, loop, and multi-artboard separate/combined mode
    const ab2 = await mcp(B, "create_artboard", { name: "Second Board", width: 320, height: 200, x: 500 });
    await ui.key("Escape");
    await ui.key("Escape");
    await waitFor(async () => (await uiSel()) == null && (await ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${ab2.id}"]'))`)), "selection cleared for multi-artboard export");
    await ui.evalJs(`document.getElementById("export-btn").click()`);
    await waitFor(async () => await ui.evalJs(`!!document.querySelector('#export-menu [data-exp="download-video"]')`), "ExportMenu Video section rendered");
    assert.equal(await ui.evalJs(`!!document.querySelector('#export-menu [data-exp-video-mode="combined"]')`), true);
    await ui.evalJs(`(() => {
      document.querySelector('#export-menu [data-exp-video-mode="combined"]').click();
      document.querySelector('#export-menu [data-exp-video-dur="5"]').click();
      document.querySelector('#export-menu [data-exp-video-fps="60"]').click();
      document.querySelector('#export-menu [data-exp-video-scale="2"]').click();
      const loop = document.querySelector('#export-menu [data-exp-video-loop]');
      loop.click();
      const origFetch = window.fetch.bind(window);
      window.__vidReq = null;
      window.__vidAborted = false;
      window.__cancelCalls = [];
      window.fetch = (url, opts) => {
        const u = String(url);
        if (u.includes('/api/export/video')) {
          window.__vidReq = u;
          opts?.signal?.addEventListener('abort', () => { window.__vidAborted = true; });
          return new Promise((resolve, reject) => {
            window.__resolveVidFetch = resolve;
            opts?.signal?.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')));
          });
        }
        if (u.includes('/api/export/cancel')) {
          window.__cancelCalls.push(u);
          return Promise.resolve(new Response('{"canceled":1}', { status: 200, headers: { 'Content-Type': 'application/json' } }));
        }
        if (u.includes('/api/export/png')) {
          window.__pngReq = u;
          window.fetch = origFetch;
          return Promise.resolve(new Response(new Uint8Array([137, 80, 78, 71]), {
            status: 200,
            headers: { 'Content-Type': 'image/png', 'Content-Disposition': 'attachment; filename="artboard.png"' },
          }));
        }
        return origFetch(url, opts);
      };
      document.querySelector('#export-menu [data-exp="download-video"]').click();
    })()`);
    await waitFor(async () => await ui.evalJs(`Boolean(window.__vidReq)`), "ExportMenu video export triggered /api/export/video");
    const vidUrl = await ui.evalJs(`window.__vidReq`);
    assert.match(vidUrl, /scale=2/);
    assert.match(vidUrl, /fps=60/);
    assert.match(vidUrl, /duration=5/);
    assert.match(vidUrl, /loop=0/);
    assert.match(vidUrl, /mode=combined/);
    // Top browser-style export progress bar is visible and active while exporting, and toast exposes Cancel
    assert.equal(await ui.evalJs(`!document.getElementById("export-progress").hidden && document.getElementById("export-progress").classList.contains("active")`), true);
    assert.match(await ui.evalJs(`document.querySelector('#toast button')?.textContent || ""`), /Cancel/);

    // Triggering PNG while Video is in-flight cancels & supersedes Video instead of getting stuck behind it
    await ui.evalJs(`document.getElementById("export-btn").click()`);
    await waitFor(async () => await ui.evalJs(`!!document.querySelector('#export-menu [data-exp="download-png"]')`), "ExportMenu PNG button visible for supersede test");
    await ui.evalJs(`document.querySelector('#export-menu [data-exp="download-png"]').click()`);
    await waitFor(async () => await ui.evalJs(`Boolean(window.__pngReq) && window.__vidAborted === true`), "PNG superseded Video and aborted its fetch");
    assert.ok((await ui.evalJs(`window.__cancelCalls.length`)) >= 1, "cancel endpoint called for superseded video export");
    await waitFor(async () => await ui.evalJs(`document.getElementById("export-progress").hidden`), "export progress bar completes and hides after superseded PNG finishes");

    // Clicking Cancel in the progress toast aborts an in-flight export cleanly
    await ui.evalJs(`(() => {
      const origFetch = window.fetch.bind(window);
      window.__png2Started = false;
      window.__png2Aborted = false;
      window.fetch = (url, opts) => {
        const u = String(url);
        if (u.includes('/api/export/png')) {
          window.__png2Started = true;
          return new Promise((_resolve, reject) => {
            opts?.signal?.addEventListener('abort', () => {
              window.__png2Aborted = true;
              reject(new DOMException('Aborted', 'AbortError'));
            });
          });
        }
        if (u.includes('/api/export/cancel')) {
          window.fetch = origFetch;
          return Promise.resolve(new Response('{"canceled":1}', { status: 200, headers: { 'Content-Type': 'application/json' } }));
        }
        return origFetch(url, opts);
      };
      document.getElementById("export-btn").click();
    })()`);
    await waitFor(async () => await ui.evalJs(`!!document.querySelector('#export-menu [data-exp="download-png"]')`), "ExportMenu reopened for Cancel toast test");
    await ui.evalJs(`document.querySelector('#export-menu [data-exp="download-png"]').click()`);
    await waitFor(async () => await ui.evalJs(`window.__png2Started === true && Boolean(document.querySelector('#toast button'))`), "second PNG started with Cancel action");
    await ui.evalJs(`document.querySelector('#toast button').click()`);
    await waitFor(async () => await ui.evalJs(`window.__png2Aborted === true && document.getElementById("export-progress").hidden`), "toast Cancel aborted export and hid progress bar");

    // Cleanup
    await mcp(B, "manage_nodes", { action: "delete", nodeIds: [ab.id, ab2.id] });
    await mcp(B, "root_css", { action: "update", replace: true, css: "" });
  });

  await t.test("MCP reveal preserves custom SVG looping animations and synchronizes late-added loops", async () => {
    await mcp(B, "root_css", {
      action: "update",
      replace: true,
      css: `
        @keyframes orbitMove { 0% { transform: translateX(0px); opacity: 0.4; } 100% { transform: translateX(120px); opacity: 1; } }
        @keyframes labelPulse { 0%, 100% { opacity: 0.35; } 50% { opacity: 1; } }
        .tile-loop { position: absolute; left: 20px; top: 20px; width: 40px; height: 40px; animation: orbitMove 10s linear infinite; }
        .label-loop { position: absolute; left: 20px; top: 80px; color: #111318; animation: labelPulse 10s linear infinite; }
      `,
    });
    const ab = await mcp(B, "create_artboard", { name: "Sync Loops Board", width: 400, height: 300 });
    const spacers = Array.from({ length: 16 }, (_, i) => `<div data-name="Spacer ${i}" style="width:8px;height:8px"></div>`).join("");
    await mcp(B, "write_html", {
      parentId: ab.id,
      html: `
        <svg data-name="Tile 1" class="tile-loop" viewBox="0 0 24 24"><rect width="24" height="24" fill="#38b28b"/></svg>
        <div data-name="Sync Label" class="label-loop">Active</div>
        ${spacers}
        <svg data-name="Tile 2" class="tile-loop" style="animation-delay:-3s" viewBox="0 0 24 24"><circle cx="12" cy="12" r="10" fill="#3b82f6"/></svg>
      `,
    });
    const tile1Id = (await nodeBy((n) => n.name === "Tile 1")).id;
    const labelId = (await nodeBy((n) => n.name === "Sync Label")).id;
    const tile2Id = (await nodeBy((n) => n.name === "Tile 2")).id;
    await waitFor(() => ui.evalJs(`Boolean(document.querySelector('#world [data-node-id="${tile2Id}"]'))`), "all initial orbital layers rendered");

    // Animated SVG nodes must never have their CSS animation replaced by weftWireFadeIn during wn-mcp-reveal.
    await waitFor(() => ui.evalJs(`(() => {
      const el = document.querySelector('#world [data-node-id="${tile2Id}"]');
      return Boolean(el) && el.classList.contains("wn-mcp-reveal") && el.classList.contains("wn-mcp-keep-anim") && getComputedStyle(el).animationName === "wk-orbitMove";
    })()`), "Tile 2 enters reveal preserving wk-orbitMove via wn-mcp-keep-anim");

    await waitFor(() => ui.evalJs(`(() => {
      return [${JSON.stringify(tile1Id)}, ${JSON.stringify(labelId)}, ${JSON.stringify(tile2Id)}].every((id) => {
        const el = document.querySelector('#world [data-node-id="' + id + '"]');
        return Boolean(el) && !el.classList.contains("wn-mcp-wire") && !el.classList.contains("wn-mcp-reveal") && !el.classList.contains("wn-mcp-keep-anim");
      });
    })()`), "all initial reveal classes cleared");

    const phase1 = await ui.evalJs(`(() => {
      const ids = [${JSON.stringify(tile1Id)}, ${JSON.stringify(labelId)}, ${JSON.stringify(tile2Id)}];
      return ids.map((id) => {
        const el = document.querySelector('#world [data-node-id="' + id + '"]');
        const a = el?.getAnimations()[0];
        return { id, name: a?.animationName ?? null, startTime: a?.startTime ?? null, currentTime: a?.currentTime ?? null };
      });
    })()`);
    assert.ok(phase1.every((p) => p.startTime !== null), `expected non-null startTimes: ${JSON.stringify(phase1)}`);
    assert.ok(Math.abs(phase1[0].startTime - phase1[1].startTime) < 2, `Tile 1 vs Sync Label drift: ${JSON.stringify(phase1)}`);
    assert.ok(Math.abs(phase1[0].startTime - phase1[2].startTime) < 2, `Tile 1 vs Tile 2 drift: ${JSON.stringify(phase1)}`);

    // Follow-up write_html well after initial mount must lock the newly mounted SVG loop to the existing artboard epoch.
    await sleep(650);
    await mcp(B, "write_html", {
      parentId: ab.id,
      html: `<svg data-name="Tile 3" class="tile-loop" style="animation-delay:-5s" viewBox="0 0 24 24"><rect width="24" height="24" fill="#7c3aed"/></svg>`,
    });
    const tile3Id = (await nodeBy((n) => n.name === "Tile 3")).id;
    await waitFor(() => ui.evalJs(`(() => {
      const el = document.querySelector('#world [data-node-id="${tile3Id}"]');
      return Boolean(el) && !el.classList.contains("wn-mcp-wire") && !el.classList.contains("wn-mcp-reveal") && (el.getAnimations()[0]?.startTime ?? null) !== null;
    })()`), "Tile 3 revealed with resolved startTime");

    const phase2 = await ui.evalJs(`(() => {
      const ids = [${JSON.stringify(tile1Id)}, ${JSON.stringify(tile3Id)}];
      return ids.map((id) => {
        const el = document.querySelector('#world [data-node-id="' + id + '"]');
        const a = el?.getAnimations()[0];
        return { id, name: a?.animationName ?? null, startTime: a?.startTime ?? null, currentTime: a?.currentTime ?? null };
      });
    })()`);
    assert.equal(phase2[1].name, "wk-orbitMove");
    assert.ok(Math.abs(phase2[0].startTime - phase2[1].startTime) < 2, `Late-added Tile 3 desynced from Tile 1: ${JSON.stringify(phase2)}`);

    await mcp(B, "manage_nodes", { action: "delete", nodeIds: [ab.id] });
    await mcp(B, "root_css", { action: "update", replace: true, css: "" });
  });

  await t.test("no runtime errors in the UI and none logged by the server", () => {
    assert.deepEqual(ui.errors, []);
    assert.doesNotMatch(srv.logs(), /TypeError|ReferenceError|\[weft\] (?!MCP)/);
  });
});
