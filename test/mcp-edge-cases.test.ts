// Regressions found by driving the MCP tools with odd and edge-case input.
import test from "node:test";
import assert from "node:assert/strict";
import fsSync from "node:fs";
import fs from "node:fs/promises";
import http from "node:http";
import os from "node:os";
import path from "node:path";
import { mcpCall, startServer } from "./helpers.ts";

function hasChromeBinary(): boolean {
  const candidates = [
    process.env.CHROME_PATH,
    "/usr/local/bin/chrome-headless-shell",
    "/usr/bin/chromium-headless-shell",
    "/usr/bin/google-chrome",
    "/usr/bin/google-chrome-stable",
    "/usr/bin/chromium",
    "/usr/bin/chromium-browser",
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  ].filter(Boolean) as string[];
  return candidates.some((p) => fsSync.existsSync(p));
}

async function connectMcpSession(baseUrl: string, clientInfo: { name: string; version: string }) {
  const parseRpc = async (res: Response) => {
    const raw = await res.text();
    const line = raw.split(/\r?\n/).find((l) => l.startsWith("data: "));
    return JSON.parse(line ? line.slice(6) : raw);
  };
  const initRes = await fetch(`${baseUrl}/mcp`, {
    method: "POST",
    headers: { "content-type": "application/json", accept: "application/json, text/event-stream" },
    body: JSON.stringify({ jsonrpc: "2.0", id: 1, method: "initialize", params: { protocolVersion: "2024-11-05", capabilities: {}, clientInfo } }),
  });
  if (!initRes.ok) throw new Error(`initialize failed: ${initRes.status}`);
  const sessionId = initRes.headers.get("mcp-session-id") || "";
  await parseRpc(initRes);
  await fetch(`${baseUrl}/mcp`, {
    method: "POST",
    headers: { "content-type": "application/json", accept: "application/json, text/event-stream", ...(sessionId ? { "mcp-session-id": sessionId } : {}) },
    body: JSON.stringify({ jsonrpc: "2.0", method: "notifications/initialized" }),
  });
  let nextId = 2;
  const callTool = async ({ name, arguments: args = {} }: { name: string; arguments?: Record<string, unknown> }) => {
    const res = await fetch(`${baseUrl}/mcp`, {
      method: "POST",
      headers: { "content-type": "application/json", accept: "application/json, text/event-stream", ...(sessionId ? { "mcp-session-id": sessionId } : {}) },
      body: JSON.stringify({ jsonrpc: "2.0", id: nextId++, method: "tools/call", params: { name, arguments: args } }),
    });
    const body = await parseRpc(res);
    if (body.error) throw new Error(body.error.message);
    return body.result;
  };
  const terminateSession = async () => {
    if (!sessionId) return;
    await fetch(`${baseUrl}/mcp`, { method: "DELETE", headers: { "mcp-session-id": sessionId } });
  };
  const close = async () => {};
  return { client: { callTool, close }, transport: { sessionId, terminateSession } };
}

test("MCP edge cases: instances in duplicated containers, artboard sizes and placement, override and patch typos, var loops", { timeout: 60_000 }, async (t) => {
  const dataDir = await fs.mkdtemp(path.join(os.tmpdir(), "pl-edge-"));
  const srv = await startServer(dataDir);
  t.after(() => srv.stop());
  const call = (name: string, args?: Record<string, any>) => mcpCall(srv.baseUrl, name, args);
  const state = async () => (await fetch(`${srv.baseUrl}/api/state`)).json();

  await t.test("artboard sizes must be positive and sane; keywords still pass", async () => {
    for (const width of [-5, 0, "0px", 1e9]) await assert.rejects(call("create_artboard", { width }), /between 1 and/);
    const ok = await call("create_artboard", { name: "Fluid", width: "100%", height: "fit-content" });
    await call("manage_nodes", { action: "delete",  nodeIds: [ok.id] });
  });

  const a = await call("create_artboard", { name: "A", width: 400, height: 400, x: 0, y: 0 });
  const b = await call("create_artboard", { name: "B", width: 400, height: 400, x: 480, y: 0 });
  await call("components", { action: "create",  name: "chip", html: `<div data-name="Chip"><span data-slot="label">Default</span></div>` });

  await t.test("an override key that matches no slot is reported", async () => {
    const res = await call("components", { action: "instantiate",  component: "chip", parentId: a.id, overrides: { label: "Mine", nope: "x" } });
    assert.ok(res.warnings?.some((w) => /"nope" matches no slot/.test(w)), JSON.stringify(res));
  });

  await t.test("a duplicated artboard's instances keep their overrides through update_component", async () => {
    const { nodes: [copy] } = await call("manage_nodes", { action: "duplicate", nodeIds: [a.id] });
    await call("components", { action: "update",  component: "chip", slot: "root", patch: { styles: { padding: "4px" } } });
    const s = await state();
    const inst = s.nodes[s.nodes[copy.id].children[0]];
    assert.equal(s.nodes[inst.children[0]].text, "Mine");
    assert.equal(inst.styles.padding, "4px");
    // The copy went to a free spot instead of on top of B, which sits right of A.
    const left = parseFloat(s.nodes[copy.id].styles.left);
    assert.ok(left >= 480 + 400, `copy at ${left} overlaps B`);
    assert.ok(s.nodes[b.id]);
  });

  await t.test("update_component refuses no-ops and misshapen patch / appendHtml", async () => {
    await assert.rejects(call("components", { action: "update",  component: "chip" }), /Nothing to update/);
    await assert.rejects(call("components", { action: "update",  component: "chip", patch: { label: { styles: { color: "red" } } } }), /Unknown argument "label"/);
    await assert.rejects(call("components", { action: "update",  component: "chip", appendHtml: { slot: "label", html: "<b>x</b>" } }), /Unknown argument "slot"/);
  });

  await t.test("unknown or misspelled arguments are refused with a suggestion, top level and nested", async () => {
    await assert.rejects(call("update_node", { nodeId: a.id, style: { color: "red" } }), /Unknown argument "style" \(did you mean "styles"\?\)/);
    await assert.rejects(call("update_styles", { updates: [{ nodeIds: [a.id], styles: {}, lint: false }] }), /Unknown argument "lint"/);
    await assert.rejects(call("update_node", { nodeId: a.id }), /Nothing to update/);
  });

  await t.test("void tags hold no text; delete_nodes checks every id", async () => {
    await assert.rejects(call("manage_nodes", { action: "create",  parentId: a.id, tag: "img", text: "x" }), /can't hold text/);
    const n = await call("manage_nodes", { action: "create",  parentId: a.id, name: "T", text: "words" });
    await call("update_node", { nodeId: n.id, tag: "img" });
    assert.equal((await state()).nodes[n.id].text, "");
    await assert.rejects(call("manage_nodes", { action: "delete",  nodeIds: [n.id, "nope"] }), /"nope" not found; nothing was deleted/);
    assert.ok((await state()).nodes[n.id]);
    await call("manage_nodes", { action: "delete",  nodeIds: [n.id] });
  });

  await t.test("control characters are stripped from text; names also lose bidi overrides", async () => {
    const n = await call("manage_nodes", { action: "create",  parentId: a.id, tag: "p", name: "Na\u202eme\u0000", text: "a\u0000b\u001bc \u202ertl" });
    const node = (await state()).nodes[n.id];
    assert.equal(node.name, "Name");
    assert.equal(node.text, "abc \u202ertl");
    await call("manage_nodes", { action: "delete",  nodeIds: [n.id] });
  });

  await t.test("data-slot from write_html names the slot of a component made from those layers", async () => {
    const w = await call("write_html", { parentId: a.id, html: `<div data-name="Card"><h3 data-slot="title">T</h3></div>` });
    const comp = await call("components", { action: "create",  name: "card-from-node", nodeId: w.created[0].id });
    assert.ok(comp.slots.some((sl) => sl.slot === "title" && sl.key === "title"), JSON.stringify(comp.slots));
  });

  await t.test("lint hints only cover the styles a call set; @import gets a plain error", async () => {
    await call("root_css", { action: "update",  vars: { "--color-primary": "#0000ff", "--space-4": "16px" } });
    const res = await call("manage_nodes", { action: "update_matching",  artboardIds: [a.id], styles: { padding: "16px" } });
    assert.ok(res.hints?.length && res.hints.every((h) => /padding/.test(h)), JSON.stringify(res.hints));
    await assert.rejects(call("root_css", { action: "update",  css: "@import url(https://example.com/x.css);" }), /@import isn't supported/);
  });

  await t.test("a layer moved onto the page goes to a free spot", async () => {
    const kid = await call("manage_nodes", { action: "create",  parentId: a.id, name: "Kid", styles: { width: "50px", height: "50px" } });
    await call("manage_nodes", { action: "move",  nodeIds: [kid.id], parentId: (await state()).rootId });
    const s = await state();
    const right = Math.max(...s.nodes[s.rootId].children.filter((id) => id !== kid.id).map((id) => parseFloat(s.nodes[id].styles.left) + parseFloat(s.nodes[id].styles.width)));
    assert.ok(parseFloat(s.nodes[kid.id].styles.left) >= right, `Kid at ${s.nodes[kid.id].styles.left}`);
  });

  await t.test("agent ergonomics: names for ids, unitless lengths, unknown CSS properties, layer-named hints", async () => {
    await assert.rejects(call("inspect_nodes", { nodeIds: ["a"] }), /did you mean layer "A" \(/);
    const page = (await state()).rootId;
    await assert.rejects(call("pages", { action: "switch",  pageId: a.id }), new RegExp(`that's a layer, not a page; its page is ${page}`));
    await assert.rejects(call("components", { action: "instantiate",  component: "CHIP", parentId: a.id }), /Ids are case-sensitive: did you mean component "chip"/);
    const n = await call("manage_nodes", { action: "create",  parentId: a.id, name: "Typo", styles: { width: "120", colour: "red" } });
    assert.equal((await state()).nodes[n.id].styles.width, "120px", "a bare number string for a length becomes px");
    assert.ok(n.hints.some((h) => h.startsWith(`Typo (${n.id}): colour isn't a CSS property`) && h.includes("did you mean color?")), JSON.stringify(n.hints));
    await call("update_styles", { updates: [{ nodeIds: [n.id], styles: { lineHeight: "1.5", flex: "1" } }] });
    const st = (await state()).nodes[n.id].styles;
    assert.equal(st.lineHeight, "1.5");
    assert.equal(st.flex, "1");
    await call("manage_nodes", { action: "delete",  nodeIds: [n.id] });
  });

  await t.test("big results are capped and say so", async () => {
    const box = await call("manage_nodes", { action: "create",  parentId: a.id, name: "Box" });
    const w = await call("write_html", { parentId: box.id, html: Array.from({ length: 120 }, (_, i) => `<span>r${i}</span>`).join("") });
    assert.equal(w.created.length, 50);
    assert.equal(w.createdTotal, 120);
    const kids = await call("inspect_nodes", { nodeId: box.id, include: ["children"], limit: 100 });
    assert.equal(kids.total, 120);
    assert.equal(kids.nextOffset, 100);
    const rest = await call("inspect_nodes", { nodeId: box.id, include: ["children"], offset: 100 });
    assert.equal(rest.children.length, 20);
    assert.equal(rest.nextOffset, undefined);
    const info = await call("inspect_nodes", { nodeIds: [box.id] });
    assert.equal(info.children.length, 50);
    assert.equal(info.childrenTotal, 120);
    const tree = await call("get_tree_summary", { nodeId: box.id });
    assert.match(tree, /… 80 more children of Box/);
    const found = await call("find_nodes", { query: "r1", limit: 5 });
    assert.equal(found.more, true);
    assert.deepEqual(found.nodes.map((x) => x.text), ["r1", "r10", "r11", "r12", "r13"], "document order");
    await call("manage_nodes", { action: "delete",  nodeIds: [box.id] });
  });

  await t.test("agent undo takes back only its own step and keeps the user's later edit", async () => {
    const n = await call("manage_nodes", { action: "create",  parentId: a.id, name: "Mine", styles: { width: "40px" } });
    await call("update_styles", { updates: [{ nodeIds: [n.id], styles: { width: "80px", color: "red" } }] });
    const res = await fetch(`${srv.baseUrl}/api/nodes/${n.id}`, { method: "PATCH", headers: { "content-type": "application/json" }, body: JSON.stringify({ styles: { color: "green" } }) });
    assert.equal(res.status, 200);
    const undone = await call("history", { action: "undo" });
    assert.equal(undone.mode, "selective");
    assert.equal(undone.step.by, "agent");
    assert.deepEqual(undone.kept.map((k) => [k.layer, k.fields, k.editedBy]), [["Mine", ["styles.color"], ["you"]]]);
    let st = (await state()).nodes[n.id].styles;
    assert.equal(st.width, "40px", "the agent's own change is taken back");
    assert.equal(st.color, "green", "the user's later edit is kept");
    const redone = await call("history", { action: "redo" });
    assert.equal(redone.redone, true);
    st = (await state()).nodes[n.id].styles;
    assert.equal(st.width, "80px");
    assert.equal(st.color, "green");
    // Only when asked, and only when the user's step is the latest, does the agent move the user's step.
    const forced = await call("history", { action: "undo",  includeUserEdits: true });
    assert.equal(forced.step.by, "agent", "the latest step is the agent's redo, so this is still its own");
    await call("manage_nodes", { action: "delete",  nodeIds: [n.id] });
  });


  await t.test("small result accuracy: move counts, copy names, import gaps, long replies", async () => {
    const n = await call("manage_nodes", { action: "create",  parentId: a.id, name: "Twice" });
    assert.equal((await call("manage_nodes", { action: "move",  nodeIds: [n.id, n.id], parentId: a.id })).moved, 1);
    await call("manage_nodes", { action: "delete",  nodeIds: [n.id] });

    const open = (await call("projects", { action: "list" })).projects.find((p) => p.active);
    const c1 = await call("projects", { action: "duplicate",  projectId: open.id });
    const c2 = await call("projects", { action: "duplicate",  projectId: open.id });
    assert.equal(c2.name, `${c1.name} 2`, "a second copy gets a distinct name");
    await call("root_css", { action: "update",  classes: { tile: { padding: "2px" } } });
    const other = await call("projects", { action: "create",  name: "Importer" });
    const imp = await call("root_css", { action: "import",  sourceProjectId: open.id, classes: ["tile", "ghost"] });
    assert.deepEqual(imp.notInSource, ["ghost"]);
    await assert.rejects(call("root_css", { action: "import",  sourceProjectId: other.id }), /is the open project/);
    await call("projects", { action: "open",  projectId: open.id });
    for (const id of [c1.id, c2.id, other.id]) await call("projects", { action: "delete",  projectId: id });

    const res = await fetch(`${srv.baseUrl}/api/comments`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ nodeId: a.id, text: "Long?" }) });
    const thread = await res.json();
    const reply = await call("comments", { action: "reply",  id: thread.id, text: "y".repeat(5000) });
    assert.match(reply.truncated, /cut to 4000 of 5000/);
  });

  await t.test("bulk write_html into linked artboard syncs siblings cleanly and multi-artboard write_html lays out without overlap", async () => {
    const desk = await call("create_artboard", { name: "DeskLink", width: 1280, height: 800, x: 0, y: 1200 });
    const mob = await call("create_artboard", { name: "MobLink", width: 390, height: 800, x: 1360, y: 1200, linkedTo: desk.id });
    const batchHtml = Array.from({ length: 12 }, (_, i) => `<section data-name="S${i}"><h2>T${i}</h2><p>B${i}</p></section>`).join("");
    const res = await call("write_html", { parentId: mob.id, html: batchHtml });
    assert.equal(res.created.length, 12);
    let st = await state();
    const expectedIds = res.created.map((c: any) => c.id);
    assert.deepEqual(st.nodes[desk.id].children, expectedIds);
    assert.deepEqual(st.nodes[mob.id].children, expectedIds);
    const groupId = st.nodes[desk.id].linkedGroupId;
    assert.ok(groupId);
    for (const id of expectedIds) {
      assert.equal(st.nodes[id].linkedGroupId, groupId);
      assert.equal(st.nodes[id].parentId, st.nodes[desk.id].id < st.nodes[mob.id].id ? desk.id : mob.id);
    }

    // replace mode inside a linked artboard syncs sibling children atomically
    await call("write_html", { mode: "replace", targetNodeId: expectedIds[1], html: `<div data-name="ReplacedSec"><span>X</span></div>` });
    st = await state();
    assert.deepEqual(st.nodes[desk.id].children, st.nodes[mob.id].children);
    assert.equal(st.nodes[desk.id].children.length, 12);
    assert.equal(st.nodes[st.nodes[desk.id].children[1]].name, "ReplacedSec");

    // Deleting one linked artboard preserves shared children on the survivor and clears linkedGroupId
    await call("manage_nodes", { action: "delete",  nodeIds: [mob.id] });
    st = await state();
    assert.equal(st.nodes[mob.id], undefined);
    assert.equal(st.nodes[desk.id].children.length, 12);
    assert.equal(st.nodes[desk.id].linkedGroupId, undefined);
    assert.equal(st.nodes[st.nodes[desk.id].children[0]].linkedGroupId, undefined);
    await call("manage_nodes", { action: "delete",  nodeIds: [desk.id] });

    // Multi-artboard write_html on a page places artboards side-by-side without overlapping
    const multi = await call("write_html", {
      html: [
        `<div data-name="MultiA" style="width:320px;height:200px">A</div>`,
        `<div data-name="MultiB" style="width:400px;height:200px">B</div>`,
        `<div data-name="MultiC" style="width:280px;height:200px">C</div>`,
      ].join(""),
    });
    assert.equal(multi.created.length, 3);
    st = await state();
    const xs = multi.created.map((c: any) => parseFloat(st.nodes[c.id].styles.left));
    const ws = multi.created.map((c: any) => parseFloat(st.nodes[c.id].styles.width));
    assert.ok(xs[1] >= xs[0] + ws[0] + 80, `MultiB (${xs[1]}) should sit right of MultiA (${xs[0]} + ${ws[0]})`);
    assert.ok(xs[2] >= xs[1] + ws[1] + 80, `MultiC (${xs[2]}) should sit right of MultiB (${xs[1]} + ${ws[1]})`);
    await call("manage_nodes", { action: "delete",  nodeIds: multi.created.map((c: any) => c.id) });
  });

  await t.test("a copy of a layer inside an instance is a plain layer, so update_component keeps both", async () => {
    await call("components", { action: "create",  name: "pair", html: `<div data-name="Pair"><h3 data-slot="title">T</h3><p data-slot="body">B</p></div>` });
    const inst = await call("components", { action: "instantiate",  component: "pair", parentId: a.id, overrides: { title: "Mine" } });
    const title = (await state()).nodes[inst.id].children[0];
    const { nodes: [copy] } = await call("manage_nodes", { action: "duplicate", nodeIds: [title] });
    let st = await state();
    assert.equal(st.nodes[copy.id].componentKey, undefined, "the copy doesn't claim the slot");
    await call("update_styles", { updates: [{ nodeIds: [copy.id], styles: { color: "red" } }] });
    await call("components", { action: "update",  component: "pair", slot: "title", patch: { styles: { fontSize: "30px" } } });
    st = await state();
    assert.ok(st.nodes[title], "the original title layer survives");
    assert.equal(st.nodes[title].text, "Mine");
    assert.equal(st.nodes[title].styles.fontSize, "30px");
    assert.ok(st.nodes[copy.id] && st.nodes[inst.id].children.includes(copy.id), "the copy stays in the instance");
    assert.equal(st.nodes[copy.id].styles.color, "red");
    await call("manage_nodes", { action: "delete",  nodeIds: [inst.id] });
  });

  await t.test("update_nodes_matching lists ids in document order", async () => {
    const box = await call("manage_nodes", { action: "create",  parentId: a.id, name: "Ordered" });
    const w = await call("write_html", { parentId: box.id, html: Array.from({ length: 8 }, (_, i) => `<em data-name="o${i}">o</em>`).join("") });
    const res = await call("manage_nodes", { action: "update_matching",  artboardIds: [a.id], tag: "em", styles: { color: "blue" } });
    assert.deepEqual(res.nodeIds, w.created.map((c) => c.id));
    await call("manage_nodes", { action: "delete",  nodeIds: [box.id] });
  });

  await t.test("a layer moved onto the page gets artboard fill and clipping unless it has its own", async () => {
    const plain = await call("manage_nodes", { action: "create",  parentId: a.id, name: "Plain", styles: { width: "40px", height: "40px" } });
    const own = await call("manage_nodes", { action: "create",  parentId: a.id, name: "Own", styles: { width: "40px", height: "40px", backgroundColor: "#ff0000", overflow: "visible" } });
    await call("manage_nodes", { action: "move",  nodeIds: [plain.id, own.id], parentId: (await state()).rootId });
    const s = await state();
    assert.equal(s.nodes[plain.id].styles.backgroundColor, "#ffffff");
    assert.equal(s.nodes[plain.id].styles.overflow, "hidden");
    assert.equal(s.nodes[own.id].styles.backgroundColor, "#ff0000");
    assert.equal(s.nodes[own.id].styles.overflow, "visible");
    await call("manage_nodes", { action: "delete",  nodeIds: [plain.id, own.id] });
  });

  await t.test("an agent's reply keeps a resolved thread resolved unless it reopens it", async () => {
    const thread = await (await fetch(`${srv.baseUrl}/api/comments`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ nodeId: a.id, text: "Fix spacing" }) })).json();
    await fetch(`${srv.baseUrl}/api/comments/${thread.id}`, { method: "PATCH", headers: { "content-type": "application/json" }, body: JSON.stringify({ status: "resolved" }) });
    const kept = await call("comments", { action: "reply",  id: thread.id, text: "FYI: also aligned the icon" });
    assert.equal(kept.status, "resolved");
    assert.match(kept.note, /stays resolved/);
    const reopened = await call("comments", { action: "reply",  id: thread.id, text: "Actually one more thing", reopen: true });
    assert.equal(reopened.status, "replied");
  });

  await t.test("two agents at once: each undoes only its own step and never clears the other's outlines", async () => {
    const as = (client: string) => (name: string, args?: Record<string, unknown>) => mcpCall(srv.baseUrl, name, args, { "x-weft-client": client });
    const A = as("agent-a"), B = as("agent-b");
    const mineA = await A("manage_nodes", { action: "create",  parentId: a.id, name: "From A" });
    const mineB = await B("manage_nodes", { action: "create",  parentId: a.id, name: "From B" });
    const undoneA = await A("history", { action: "undo" });
    assert.equal(undoneA.mode, "selective");
    let s = await state();
    assert.ok(!s.nodes[mineA.id], "A's own layer is taken back");
    assert.ok(s.nodes[mineB.id], "B's layer stays");
    assert.equal((await A("history", { action: "redo" })).redone, true);
    s = await state();
    assert.ok(s.nodes[mineA.id] && s.nodes[mineB.id]);
    assert.deepEqual(s.nodes[a.id].children.filter((c) => [mineA.id, mineB.id].includes(c)), [mineA.id, mineB.id], "redo puts A's layer back in its place");

    await A("update_styles", { updates: [{ nodeIds: [mineA.id], styles: { color: "red" } }] });
    await B("update_styles", { updates: [{ nodeIds: [mineB.id], styles: { color: "blue" } }] });
    await B("agent_session", { action: "finish" });
    const working = (await A("get_basic_info")).agentWorkingOn;
    assert.ok(working.includes(mineA.id), "A's outline survives B finishing");
    assert.ok(!working.includes(mineB.id), "B's outline is gone");
    await A("agent_session", { action: "finish" });
    await A("manage_nodes", { action: "delete",  nodeIds: [mineA.id, mineB.id] });
  });


  await t.test("each MCP connection is its own agent: session id, color, name and outline color", async () => {
    // Same client name and User-Agent, like two Claude Code windows: before, these were one agent.
    const connect = () => connectMcpSession(srv.baseUrl, { name: "claude-code", version: "1" });
    const [one, two] = [await connect(), await connect()];
    try {
      assert.match(one.transport.sessionId!, /^weft-/);
      assert.notEqual(one.transport.sessionId, two.transport.sessionId);
      const tool = async (c, name, args) => JSON.parse((await c.client.callTool({ name, arguments: args })).content[0].text);
      const x = await tool(one, "manage_nodes", { action: "create",  parentId: a.id, name: "One" });
      const y = await tool(two, "manage_nodes", { action: "create",  parentId: a.id, name: "Two" });

      const ctl = new AbortController();
      const res = await fetch(`${srv.baseUrl}/events`, { signal: ctl.signal });
      const reader = res.body!.getReader();
      let buf = "";
      while (!/event: presence\ndata: .*\n/.test(buf)) buf += new TextDecoder().decode((await reader.read()).value);
      ctl.abort();
      const presence = JSON.parse(/event: presence\ndata: (.*)\n/.exec(buf)![1]);
      const cursorOne = presence.agents.find((c) => c.nodeIds.includes(x.id));
      const cursorTwo = presence.agents.find((c) => c.nodeIds.includes(y.id));
      assert.notEqual(cursorOne.color, cursorTwo.color, "different colors");
      assert.notEqual(cursorOne.name, cursorTwo.name, "different labels (Claude, Claude 2)");
      assert.equal(presence.nodes.find((n) => n.id === x.id).color, cursorOne.color, "outline in the agent's color");
      const undo = JSON.parse(((await one.client.callTool({ name: "history", arguments: { action: "undo" } })) as any).content[0].text);
      assert.equal(undo.mode, "selective", "the other connection edited later, so only this one's own step goes");
      const after = await state();
      assert.ok(!after.nodes[x.id] && after.nodes[y.id], "separate agents never undo each other");
      await tool(one, "history", { action: "redo" });
      await tool(one, "manage_nodes", { action: "delete",  nodeIds: [x.id, y.id] });
    } finally {
      for (const c of [one, two]) { await c.transport.terminateSession().catch(() => {}); await c.client.close(); }
    }
  });

  await t.test("non-Claude and anonymous MCP clients get their own name or fall back to Agent, never Claude", async () => {
    const { client, transport } = await connectMcpSession(srv.baseUrl, { name: "antigravity", version: "1" });
    try {
      const tool = async (name: string, args: Record<string, unknown>) => JSON.parse(((await client.callTool({ name, arguments: args })) as any).content[0].text);
      const n = await tool("manage_nodes", { action: "create", parentId: a.id, name: "Antigravity Node" });
      const ctl = new AbortController();
      const res = await fetch(`${srv.baseUrl}/events`, { signal: ctl.signal });
      const reader = res.body!.getReader();
      let buf = "";
      while (!/event: presence\ndata: .*\n/.test(buf)) buf += new TextDecoder().decode((await reader.read()).value);
      ctl.abort();
      const presence = JSON.parse(/event: presence\ndata: (.*)\n/.exec(buf)![1]);
      const cursor = presence.agents.find((c: any) => c.nodeIds.includes(n.id));
      assert.equal(cursor?.name, "Antigravity");

      // Stateless/uninitialized call without clientInfo falls back to "Agent", not "Claude".
      const anon = await mcpCall(srv.baseUrl, "manage_nodes", { action: "create",  parentId: a.id, name: "Anon Node" }, { "x-weft-client": "anon-agent" });
      const ctl2 = new AbortController();
      const res2 = await fetch(`${srv.baseUrl}/events`, { signal: ctl2.signal });
      const reader2 = res2.body!.getReader();
      let buf2 = "";
      while (!/event: presence\ndata: .*\n/.test(buf2)) buf2 += new TextDecoder().decode((await reader2.read()).value);
      ctl2.abort();
      const presence2 = JSON.parse(/event: presence\ndata: (.*)\n/.exec(buf2)![1]);
      const anonCursor = presence2.agents.find((c: any) => c.nodeIds.includes(anon.id));
      assert.ok(anonCursor?.name?.startsWith("Agent"), `expected Agent*, got ${anonCursor?.name}`);

      // User-Agent inference works even without initialize (e.g. after a server restart).
      const uaNode = await mcpCall(srv.baseUrl, "manage_nodes", { action: "create",  parentId: a.id, name: "UA Node" }, { "x-weft-client": "ua-agent", "user-agent": "antigravity-mcp/1.0" });
      const ctl3 = new AbortController();
      const res3 = await fetch(`${srv.baseUrl}/events`, { signal: ctl3.signal });
      const reader3 = res3.body!.getReader();
      let buf3 = "";
      while (!/event: presence\ndata: .*\n/.test(buf3)) buf3 += new TextDecoder().decode((await reader3.read()).value);
      ctl3.abort();
      const presence3 = JSON.parse(/event: presence\ndata: (.*)\n/.exec(buf3)![1]);
      const uaCursor = presence3.agents.find((c: any) => c.nodeIds.includes(uaNode.id));
      assert.ok(uaCursor?.name?.startsWith("Antigravity"), `expected Antigravity*, got ${uaCursor?.name}`);

      await tool("agent_session", { action: "finish" });
      await mcpCall(srv.baseUrl, "agent_session", { action: "finish" }, { "x-weft-client": "anon-agent" });
      await mcpCall(srv.baseUrl, "agent_session", { action: "finish" }, { "x-weft-client": "ua-agent" });
      await tool("manage_nodes", { action: "delete", nodeIds: [n.id, anon.id, uaNode.id] });
    } finally {
      await transport.terminateSession().catch(() => {});
      await client.close();
    }
  });

  await t.test("pre-layer MCP calls emit active presence and clear on finish or DELETE /mcp", async () => {
    const readPresence = async () => {
      const ctl = new AbortController();
      const res = await fetch(`${srv.baseUrl}/events`, { signal: ctl.signal });
      const reader = res.body!.getReader();
      let buf = "";
      while (!/event: presence\ndata: .*\n/.test(buf)) buf += new TextDecoder().decode((await reader.read()).value);
      ctl.abort();
      return JSON.parse(/event: presence\ndata: (.*)\n/.exec(buf)![1]);
    };
    const { client, transport } = await connectMcpSession(srv.baseUrl, { name: "claude-code", version: "1" });
    try {
      const callTool = async (name: string, args: Record<string, unknown> = {}) => {
        const res: any = await client.callTool({ name, arguments: args });
        return JSON.parse(res.content[0].text);
      };
      await callTool("root_css", { action: "update", css: ":root { --ink: #111318; }" });
      let p = await readPresence();
      const act = p.active?.find((x: any) => x.tool === "root_css");
      assert.ok(act, `expected active entry for root_css, got ${JSON.stringify(p.active)}`);
      assert.equal(act.mode, "plan");
      assert.equal(act.phase, "Setting tokens");
      assert.equal(p.agents.length, 0, "node-less call keeps presence.agents empty");

      await callTool("agent_session", { action: "finish" });
      p = await readPresence();
      assert.ok(!p.active.some((x: any) => x.id === act.id), "finish_working_on_nodes clears this client active presence");

      // Re-activate via another node-less call and verify DELETE /mcp clears it
      await client.callTool({ name: "get_guide", arguments: {} });
      p = await readPresence();
      assert.ok(p.active.some((x: any) => x.tool === "get_guide" && x.phase === "Reading guide"));
      await transport.terminateSession();
      p = await readPresence();
      assert.ok(!p.active.some((x: any) => x.id === act.id), "DELETE /mcp clears this client active presence");
    } finally {
      await transport.terminateSession().catch(() => {});
      await client.close();
    }
  });

  await t.test("activity: one session per agent; reverting a session takes back only its own changes", async () => {
    const as = (client: string) => (name: string, args?: Record<string, unknown>) => mcpCall(srv.baseUrl, name, args, { "x-weft-client": client });
    const A = as("act-a"), B = as("act-b");
    await A("agent_session", { action: "set_title",  text: "A: header pass" });
    const na = await A("manage_nodes", { action: "create",  parentId: a.id, name: "Header (A)" });
    await B("agent_session", { action: "set_title",  text: "B: footer pass" });
    const nb = await B("manage_nodes", { action: "create",  parentId: a.id, name: "Footer (B)" });
    await A("update_styles", { updates: [{ nodeIds: [na.id, nb.id], styles: { color: "red" } }] });
    await B("update_styles", { updates: [{ nodeIds: [nb.id], styles: { color: "blue" } }] });
    const { sessions } = await (await fetch(`${srv.baseUrl}/api/activity`)).json();
    const sa = sessions.find((x) => x.title === "A: header pass");
    const sb = sessions.find((x) => x.title === "B: footer pass");
    assert.ok(sa && sb && sa.id !== sb.id, "two sessions, each keeping its own title");
    assert.equal(sa.editCount, 2);
    assert.ok(sa.checkpointId && sb.checkpointId, "each agent's run has a checkpoint to restore");

    const post = (body) => fetch(`${srv.baseUrl}/api/activity/${sa.id}/revert`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body) });
    const res = await post({});
    assert.equal(res.status, 200);
    const out = await res.json();
    assert.equal(out.mode, "own");
    const keptB = out.kept.find((k) => k.id === nb.id);
    assert.deepEqual(keptB?.fields, ["styles.color"], "B's later color on its own layer is kept and reported");
    assert.equal(keptB.editedBy.length, 1);
    let s = await state();
    assert.ok(!s.nodes[na.id], "A's layer is gone");
    assert.ok(s.nodes[nb.id], "B's layer stays");
    assert.equal(s.nodes[nb.id].styles.color, "blue");
    // Restoring the whole project instead still asks first when others worked since.
    const refused = await fetch(`${srv.baseUrl}/api/activity/${sb.id}/revert`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ mode: "restore" }) });
    assert.equal(refused.status, 409);
    assert.ok((await refused.json()).othersEdits >= 1);
    s = await state();
    assert.ok(s.nodes[nb.id], "a refused restore changes nothing");
    await call("manage_nodes", { action: "delete",  nodeIds: [nb.id] });
  });

  await t.test("restore_checkpoint over MCP refuses to discard others' later work unless forced", async () => {
    const cp = await call("checkpoints", { action: "save",  name: "guard" });
    const n = await call("manage_nodes", { action: "create",  parentId: a.id, name: "Guarded" });
    await fetch(`${srv.baseUrl}/api/nodes/${n.id}`, { method: "PATCH", headers: { "content-type": "application/json" }, body: JSON.stringify({ name: "User touched" }) });
    await assert.rejects(call("checkpoints", { action: "restore",  id: cp.id }), /discard 1 later edit by you/);
    assert.ok((await state()).nodes[n.id]);
    await call("checkpoints", { action: "restore",  id: cp.id, force: true });
    assert.ok(!(await state()).nodes[n.id]);
  });


  await t.test("components: a layer moved out of an instance detaches; layers inside removed parts move up, not orphaned", async () => {
    const consistent = (st) => Object.entries<any>(st.nodes).every(([id, n]) => (st.pages.includes(id) || (st.nodes[n.parentId]?.children.includes(id))) && n.children.every((c) => st.nodes[c]?.parentId === id));
    await call("components", { action: "create",  name: "moveout", html: `<div data-name="M"><p data-slot="label">L</p><span data-slot="tag">T</span></div>` });
    const one = await call("components", { action: "instantiate",  component: "moveout", parentId: a.id });
    const two = await call("components", { action: "instantiate",  component: "moveout", parentId: a.id });
    let st = await state();
    const label = st.nodes[one.id].children[0];
    await call("manage_nodes", { action: "move",  nodeIds: [label], parentId: two.id });
    st = await state();
    assert.equal(st.nodes[label].componentRootId, undefined, "moved out of its instance, it is a plain layer");
    await call("components", { action: "update",  component: "moveout", slot: "root", patch: { styles: { gap: "4px" } } });
    st = await state();
    assert.ok(st.nodes[label] && st.nodes[two.id].children.includes(label), "an update keeps it where it was moved");
    assert.ok(consistent(st));

    // A layer someone put inside a part the component no longer has moves up into the instance.
    const tagId = st.nodes[two.id].children.find((c) => st.nodes[c].componentKey === "tag");
    const note = await call("manage_nodes", { action: "create",  parentId: tagId, name: "Note" });
    await call("components", { action: "update",  component: "moveout", html: `<div data-name="M"><p data-slot="label">L</p></div>` });
    st = await state();
    assert.ok(!st.nodes[tagId], "the removed part is gone");
    assert.equal(st.nodes[note.id]?.parentId, two.id, "the layer inside it moved up into the instance");
    assert.ok(consistent(st));
    await call("manage_nodes", { action: "delete",  nodeIds: [one.id, two.id, label].filter((id) => st.nodes[id]) });
  });

  await t.test("update_component puts a part someone moved inside the instance back, listed by one parent only", async () => {
    await call("components", { action: "create",  name: "regroup", html: `<div data-name="R"><p data-slot="label">L</p></div>` });
    const inst = await call("components", { action: "instantiate",  component: "regroup", parentId: a.id });
    let st = await state();
    const label = st.nodes[inst.id].children[0];
    const wrap = await call("manage_nodes", { action: "create",  parentId: inst.id, name: "Wrapper" }); // a layer added inside the instance
    await call("manage_nodes", { action: "move",  nodeIds: [label], parentId: wrap.id });
    await call("components", { action: "update",  component: "regroup", slot: "root", patch: { styles: { gap: "2px" } } });
    st = await state();
    const claimants = Object.values<any>(st.nodes).filter((n) => n.children.includes(label)).map((n) => n.id);
    assert.deepEqual(claimants, [st.nodes[label].parentId], "exactly one parent lists the part");
    await call("manage_nodes", { action: "delete",  nodeIds: [inst.id] });
  });

  await t.test("after an agent's undo its cursor shows undo, or disappears when its layers are gone", async () => {
    const as = (name: string, args?: Record<string, unknown>) => mcpCall(srv.baseUrl, name, args, { "x-weft-client": "cursor-agent" });
    const cursorOf = async (pred) => {
      const ctl = new AbortController();
      const reader = (await fetch(`${srv.baseUrl}/events`, { signal: ctl.signal })).body!.getReader();
      let buf = "";
      while (!/event: presence\ndata: .*\n/.test(buf)) buf += new TextDecoder().decode((await reader.read()).value);
      ctl.abort();
      return JSON.parse(/event: presence\ndata: (.*)\n/.exec(buf)![1]).agents.find(pred);
    };
    const n = await as("manage_nodes", { action: "create",  parentId: a.id, name: "Cursor target" });
    await as("update_styles", { updates: [{ nodeIds: [n.id], styles: { color: "red" } }] });
    await as("history", { action: "undo" });
    const c = await cursorOf((x) => x.nodeIds.includes(n.id));
    assert.equal(c?.tool, "undo");
    await as("history", { action: "undo" }); // undoes the creation: the layer is gone
    assert.equal(await cursorOf((x) => x.nodeIds.includes(n.id)), undefined);
    assert.equal(await cursorOf((x) => x.tool === "undo" && x.nodeIds.length === 0), undefined);
  });

  await t.test("a checkpoint of ~1,500 layers saves fully and restores exactly", async () => {
    const big = await call("create_artboard", { name: "Big checkpoint", width: 1200, height: 3000 });
    await call("write_html", { parentId: big.id, html: Array.from({ length: 500 }, (_, i) => `<div data-name="row ${i}" style="padding:${i % 9}px"><p>text ${i}</p><span>${"x".repeat(i % 40)}</span></div>`).join("") });
    const snapshot = (await state()).nodes;
    const cp = await call("checkpoints", { action: "save",  name: "big one" });
    await call("manage_nodes", { action: "delete",  nodeIds: [big.id] });
    await call("checkpoints", { action: "restore",  id: cp.id, force: true });
    assert.deepStrictEqual((await state()).nodes, snapshot, "every layer comes back exactly");
    const listed = (await call("checkpoints", { action: "list" })).checkpoints.find((c) => c.id === cp.id);
    assert.ok(listed.commit, "the checkpoint is a saved commit");
    await call("manage_nodes", { action: "delete",  nodeIds: [big.id] });
  });

  await t.test("switching to another project and back keeps undo history (a rename meanwhile is fine)", async () => {
    const home = (await state()).id;
    const made = await call("create_artboard", { name: "Undo me later", width: 200, height: 200 });
    const other = await call("projects", { action: "create",  name: "Elsewhere", open: true });
    await call("projects", { action: "rename",  projectId: home, name: "Home renamed" });
    await call("projects", { action: "open",  projectId: home });
    const res = await call("history", { action: "undo" });
    assert.equal(res.undone, true, JSON.stringify(res));
    assert.ok(!(await state()).nodes[made.id], "the artboard made before the switch is undone");
    await call("history", { action: "redo" });
    assert.ok((await state()).nodes[made.id]);
    await call("projects", { action: "delete",  projectId: other.id });
    await call("manage_nodes", { action: "delete",  nodeIds: [made.id] });
  });

  await t.test("update_root_css warns about var() loops", async () => {
    const res = await call("root_css", { action: "update",  vars: { "--x": "var(--y)", "--y": "var(--x)", "--fine": "var(--x)" } });
    assert.ok(res.warnings.some((w) => w.includes("--x → --y → --x")), JSON.stringify(res.warnings));
    assert.ok(!res.warnings.some((w) => w.includes("--fine →")));
  });

  await t.test("set_session_title accepts title alias and comment tools accept commentId alias", async () => {
    const titled = await call("agent_session", { action: "set_title",  title: "Title via alias" });
    assert.equal(titled.title, "Title via alias");
    await assert.rejects(call("agent_session", { action: "set_title" }), /Provide text/);
    await assert.rejects(call("agent_session", { action: "set_title",  text: "A", title: "B" }), /different values/);

    const thread = await (await fetch(`${srv.baseUrl}/api/comments`, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ nodeId: a.id, text: "Check alias" }),
    })).json();
    const replied = await call("comments", { action: "reply",  commentId: thread.id, text: "Done via commentId" });
    assert.equal(replied.status, "replied");
    await assert.rejects(call("comments", { action: "reply",  text: "Missing id" }), /Provide id/);
    await assert.rejects(call("comments", { action: "reply",  id: thread.id, commentId: "other", text: "x" }), /different values/);
  });

  await t.test("upload_asset({ url }) blocks localhost SSRF by default", async () => {
    await assert.rejects(
      call("assets", { action: "upload",  url: "http://127.0.0.1:9/secret.png" }),
      /Refusing to fetch private or local asset URL host/,
    );
  });


  await t.test("upload_asset refuses >4 KB dataBase64 and POST /api/assets supports multipart & raw binary", async () => {
    const bigB64 = Buffer.alloc(4097, 0x41).toString("base64");
    await assert.rejects(
      call("assets", { action: "upload",  fileName: "huge.png", dataBase64: bigB64 }),
      /Refusing dataBase64.*curl -sS -F/,
    );

    // Multipart upload (equivalent to `curl -F "file=@..." /api/assets`)
    const jpgBytes = Buffer.from([0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 0x4a, 0x46, 0x49, 0x46, 0xff, 0xd9]);
    const fd = new FormData();
    fd.append("file", new Blob([jpgBytes], { type: "image/jpeg" }), "generated-hero.jpg");
    fd.append("kind", "asset");
    const mpRes = await fetch(`${srv.baseUrl}/api/assets`, { method: "POST", body: fd });
    assert.equal(mpRes.status, 200);
    const mpJson: any = await mpRes.json();
    assert.equal(mpJson.name, "generated-hero.jpg");
    assert.equal(mpJson.format, "jpg");
    assert.equal(mpJson.kind, "asset");
    const mpGot = Buffer.from(await (await fetch(mpJson.url)).arrayBuffer());
    assert.equal(Buffer.compare(mpGot, jpgBytes), 0);

    // Raw binary upload (equivalent to `curl --data-binary @... -H "Content-Type: image/png" /api/assets?fileName=...`)
    const pngBytes = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x01, 0x02]);
    const rawRes = await fetch(`${srv.baseUrl}/api/assets?fileName=raw-art&kind=reference`, {
      method: "POST",
      headers: { "content-type": "image/png" },
      body: pngBytes,
    });
    assert.equal(rawRes.status, 200);
    const rawJson: any = await rawRes.json();
    assert.equal(rawJson.name, "raw-art.png");
    assert.equal(rawJson.format, "png");
    assert.equal(rawJson.kind, "reference");
    const rawGot = Buffer.from(await (await fetch(rawJson.url)).arrayBuffer());
    assert.equal(Buffer.compare(rawGot, pngBytes), 0);
    const listed = await (await fetch(`${srv.baseUrl}/api/assets`)).json();
    const refEntry = listed.find((x: any) => x.id === rawJson.id);
    assert.equal(refEntry?.kind, "reference");
  });

  await t.test("linked artboards: deleting one sibling keeps shared layers for the other, and deleting the remaining one never crashes", async () => {
    const desk = await call("create_artboard", { name: "Desk", width: 1280, height: "fit-content" });
    const mob = await call("create_artboard", { name: "Mob", width: 390, height: "fit-content", linkedTo: desk.id });
    const wrote = await call("write_html", {
      parentId: desk.id,
      html: `<div data-name="Hero"><p data-name="Copy">Hello</p></div>`,
    });
    const heroId = wrote.created[0].id;
    // Nested child added inside `Hero` stays inside `Hero` even when `linkedTo` is active.
    const sub = await call("manage_nodes", { action: "create",  parentId: heroId, name: "Badge", tag: "span", text: "New" });

    let st = await state();
    assert.deepEqual(st.nodes[desk.id].children, [heroId]);
    assert.deepEqual(st.nodes[mob.id].children, [heroId]);
    assert.ok(st.nodes[heroId].children.includes(sub.id));
    const basic = await call("get_basic_info");
    const deskInfo = basic.artboards.find((x: any) => x.id === desk.id);
    assert.deepEqual(deskInfo.linkedSiblings, [mob.id], "linkedSiblings lists only sibling artboards, not child layers");

    // Delete a child layer inside a linked artboard -> synced to both siblings, and undo restores both.
    const extra = await call("manage_nodes", { action: "create",  parentId: mob.id, name: "Extra", tag: "div" });
    assert.ok((await state()).nodes[desk.id].children.includes(extra.id));
    await call("manage_nodes", { action: "delete",  nodeIds: [extra.id] });
    st = await state();
    assert.ok(!st.nodes[desk.id].children.includes(extra.id) && !st.nodes[mob.id].children.includes(extra.id));
    await call("history", { action: "undo" });
    st = await state();
    assert.ok(st.nodes[desk.id].children.includes(extra.id) && st.nodes[mob.id].children.includes(extra.id));
    await call("manage_nodes", { action: "delete",  nodeIds: [extra.id] });

    // Delete desktop via UI endpoint (DELETE /api/nodes/:id) -> mobile survives with shared children intact.
    const delDesk = await fetch(`${srv.baseUrl}/api/nodes/${desk.id}`, { method: "DELETE" });
    assert.equal(delDesk.status, 200, await delDesk.text());
    st = await state();
    assert.equal(st.nodes[desk.id], undefined);
    assert.ok(st.nodes[mob.id] && st.nodes[heroId] && st.nodes[sub.id], "mobile and shared layers survive");
    assert.equal(st.nodes[heroId].parentId, mob.id, "shared child re-parented to surviving mobile artboard");
    assert.equal(st.nodes[mob.id].linkedGroupId, undefined, "single surviving artboard leaves linked group");

    // Delete the remaining mobile artboard via UI endpoint -> clean 200, no undefined .children crash!
    const delMob = await fetch(`${srv.baseUrl}/api/nodes/${mob.id}`, { method: "DELETE" });
    assert.equal(delMob.status, 200, await delMob.text());
    st = await state();
    assert.equal(st.nodes[mob.id], undefined);
    assert.equal(st.nodes[heroId], undefined);
    assert.equal(st.nodes[sub.id], undefined);

    // Undo twice brings mobile then desktop back; deleting a page with a cross-page linked artboard also keeps sibling intact.
    await fetch(`${srv.baseUrl}/api/undo`, { method: "POST" });
    await fetch(`${srv.baseUrl}/api/undo`, { method: "POST" });
    st = await state();
    assert.ok(st.nodes[desk.id] && st.nodes[mob.id] && st.nodes[heroId]);
    const homePageId = st.rootId;
    const p2 = await call("pages", { action: "create",  name: "MobilePage" });
    const mob2 = await call("create_artboard", { name: "Mob2", width: 390, height: 600, pageId: p2.id, linkedTo: desk.id });
    await call("pages", { action: "delete",  pageId: p2.id });
    st = await state();
    assert.ok(st.nodes[desk.id] && st.nodes[mob.id] && st.nodes[heroId], "deleting second page keeps linked layers on first page");
    assert.equal(st.nodes[mob2.id], undefined);
    // Creating a linked artboard is atomic under undo/redo.
    const tmpMob = await call("create_artboard", { name: "TmpMob", width: 390, height: 600, pageId: homePageId, linkedTo: desk.id });
    assert.deepEqual((await state()).nodes[tmpMob.id].children, [heroId]);
    await call("history", { action: "undo" });
    assert.equal((await state()).nodes[tmpMob.id], undefined);
    await call("history", { action: "redo" });
    assert.deepEqual((await state()).nodes[tmpMob.id].children, [heroId]);
    await call("history", { action: "undo" });
    await call("pages", { action: "switch",  pageId: homePageId });

    // Duplicating a linked artboard yields an independent copy whose subtree is never clobbered by linked writes.
    const dupRes = await call("manage_nodes", { action: "duplicate", nodeIds: [desk.id] });
    const deskCopyId = dupRes.nodes[0].id;
    st = await state();
    assert.equal(st.nodes[deskCopyId].linkedGroupId, undefined, "duplicated artboard drops linkedGroupId");
    const dupHeroId = st.nodes[deskCopyId].children[0];
    assert.ok(dupHeroId && dupHeroId !== heroId, "duplicated artboard owns a fresh cloned subtree");
    assert.equal(st.nodes[dupHeroId].linkedGroupId, undefined, "cloned subtree drops linkedGroupId");
    const extra2 = await call("write_html", { parentId: mob.id, html: `<p data-name="Synced">Hi</p>` });
    st = await state();
    assert.ok(st.nodes[desk.id].children.includes(extra2.created[0].id));
    assert.ok(st.nodes[mob.id].children.includes(extra2.created[0].id));
    assert.deepEqual(st.nodes[deskCopyId].children, [dupHeroId], "duplicated artboard keeps its own children");
    assert.ok(st.nodes[dupHeroId], "duplicated artboard subtree is not orphaned");
    await call("manage_nodes", { action: "delete",  nodeIds: [deskCopyId, extra2.created[0].id] });

    // Deleting a page with 2+ linked artboards preserves shared children on the remaining single survivor.
    const soloDesk = await call("create_artboard", { name: "SoloDesk", width: 1280, height: "fit-content" });
    const soloWrite = await call("write_html", {
      parentId: soloDesk.id,
      html: `<div data-name="SoloHero"><p data-name="SoloCopy">Keep me</p></div>`,
    });
    const soloHeroId = soloWrite.created[0].id;
    const p3 = await call("pages", { action: "create",  name: "MultiLinkedPage" });
    const p3Mob = await call("create_artboard", { name: "P3Mob", width: 390, height: 600, pageId: p3.id, linkedTo: soloDesk.id });
    const p3Tab = await call("create_artboard", { name: "P3Tab", width: 768, height: 600, pageId: p3.id, linkedTo: soloDesk.id });
    await call("pages", { action: "delete",  pageId: p3.id });
    st = await state();
    assert.equal(st.nodes[p3Mob.id], undefined);
    assert.equal(st.nodes[p3Tab.id], undefined);
    assert.ok(st.nodes[soloDesk.id] && st.nodes[soloHeroId], "shared child survives when page with 2 linked siblings is deleted");
    assert.deepEqual(st.nodes[soloDesk.id].children, [soloHeroId]);
    assert.equal(st.nodes[soloHeroId].parentId, soloDesk.id);
    assert.equal(st.nodes[soloDesk.id].linkedGroupId, undefined, "single remaining artboard leaves linked group");
    assert.equal(st.nodes[soloHeroId].linkedGroupId, undefined, "shared child leaves linked group");

    await call("pages", { action: "switch",  pageId: homePageId });
    await call("manage_nodes", { action: "delete",  nodeIds: [desk.id, mob.id, soloDesk.id] });
  });

  await t.test("aborted SSE /events?role=editor connections do not leak dead editor clients or delay get_computed_styles", async () => {
    for (let i = 0; i < 3; i++) {
      const ctl = new AbortController();
      ctl.abort();
      await fetch(`${srv.baseUrl}/events?role=editor`, { signal: ctl.signal }).catch(() => {});
    }
    const res = await call("inspect_nodes", { nodeIds: [a.id], include: ["computedStyles"], properties: ["width", "height"] });
    assert.ok(res[a.id]?.styles);
  });
});

test("MCP upload_asset({ url }), audit_artboard overlap ok-gate/backdrop filter, and missingGlyphs end-to-end", { timeout: 120_000 }, async (t) => {
  const pngBytes = Buffer.from(
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
    "base64",
  );
  const assetSrv = http.createServer((_req, res) => {
    res.writeHead(200, { "content-type": "image/png" });
    res.end(pngBytes);
  });
  await new Promise<void>((r) => assetSrv.listen(0, "127.0.0.1", r));
  const assetPort = (assetSrv.address() as import("node:net").AddressInfo).port;
  t.after(() => assetSrv.close());

  const dataDir = await fs.mkdtemp(path.join(os.tmpdir(), "pl-edge-url-"));
  const srv = await startServer(dataDir, { WEFT_ALLOW_PRIVATE_ASSET_URLS: "1" });
  t.after(async () => {
    await srv.stop();
    await fs.rm(dataDir, { recursive: true, force: true }).catch(() => {});
  });
  const call = (name: string, args?: Record<string, any>) => mcpCall(srv.baseUrl, name, args);

  // 1. Ingest remote asset from extensionless URL via upload_asset({ url })
  const uploaded = await call("assets", { action: "upload",  url: `http://127.0.0.1:${assetPort}/hero?w=1200` });
  assert.equal(uploaded.format, "png");
  assert.equal(uploaded.name, "hero.png");
  assert.ok(uploaded.file.endsWith(".png"));
  const served = await fetch(uploaded.url);
  assert.equal(served.status, 200);
  assert.equal(Buffer.compare(Buffer.from(await served.arrayBuffer()), pngBytes), 0);

  if (!hasChromeBinary()) return;

  // 2. Non-backdrop overlapping cards keep audit.ok === true even with summary.overlaps === 1
  const abOverlap = await call("create_artboard", { name: "OverlapOk", width: 400, height: 300, styles: { backgroundColor: "#ffffff" } });
  await call("write_html", {
    parentId: abOverlap.id,
    html: `<div data-name="Wrap" style="position:relative;width:400px;height:300px;background:#ffffff">
      <div data-name="overlap-a" style="position:absolute;left:20px;top:20px;width:140px;height:90px;background:#eeeeee">First</div>
      <div data-name="overlap-b" style="position:absolute;left:20px;top:20px;width:140px;height:90px;background:#dddddd;z-index:5">Second</div>
    </div>`,
  });
  const overlapAudit = await call("audit_artboard", { nodeIds: [abOverlap.id] });
  assert.equal(overlapAudit.ok, true, `overlap should not flip ok:false: ${JSON.stringify(overlapAudit)}`);
  assert.equal(overlapAudit.summary.overlaps, 1);
  assert.equal(overlapAudit.summary.stacking, 1);

  // 3. Intentional hero backdrop (uploaded image behind centered card) triggers 0 overlaps & 0 stacking
  const abHero = await call("create_artboard", { name: "HeroClean", width: 600, height: 400, styles: { backgroundColor: "#ffffff" } });
  await call("write_html", {
    parentId: abHero.id,
    html: `<div data-name="Hero" style="position:relative;width:600px;height:400px;overflow:hidden;background:#ffffff">
      <img data-name="Backdrop" src="${uploaded.url}" alt="hero" style="position:absolute;inset:0;width:100%;height:100%;object-fit:cover;display:block">
      <div data-name="Card" style="position:relative;width:320px;margin:80px auto;padding:24px;background:#ffffff;color:#0a0b0d">Centered card</div>
    </div>`,
  });
  const heroAudit = await call("audit_artboard", { nodeIds: [abHero.id] });
  assert.equal(heroAudit.ok, true, JSON.stringify(heroAudit));
  assert.equal(heroAudit.summary.brokenImages, 0);
  assert.equal(heroAudit.summary.overlaps, 0);
  assert.equal(heroAudit.summary.stacking, 0);

  // 4. Unmapped glyph triggers missingGlyphs in audit_artboard and get_screenshot diagnostics summary
  const abGlyph = await call("create_artboard", { name: "TofuBoard", width: 400, height: 200, styles: { backgroundColor: "#ffffff" } });
  await call("write_html", {
    parentId: abGlyph.id,
    html: `<p data-name="GlyphText" style="margin:16px;font-family:Arial,sans-serif;color:#111111">Bad \uE999 glyph</p>`,
  });
  const glyphAudit = await call("audit_artboard", { nodeIds: [abGlyph.id] });
  assert.equal(glyphAudit.ok, false);
  assert.equal(glyphAudit.summary.missingGlyphs, 1);
  assert.equal(glyphAudit.audits[0].missingGlyphs[0].name, "GlyphText");
  assert.equal(glyphAudit.audits[0].missingGlyphs[0].codepoint, "U+E999");

  const shotRes = await fetch(`${srv.baseUrl}/mcp`, {
    method: "POST",
    headers: { "content-type": "application/json", accept: "application/json, text/event-stream" },
    body: JSON.stringify({ jsonrpc: "2.0", id: 2, method: "tools/call", params: { name: "get_screenshot", arguments: { nodeIds: [abGlyph.id] } } }),
  });
  const rawShot = await shotRes.text();
  const shotLine = rawShot.split(/\r?\n/).find((l) => l.startsWith("data: "));
  const shotBody = JSON.parse(shotLine ? shotLine.slice(6) : rawShot);
  const shotText = shotBody.result.content.filter((c: any) => c.type === "text").map((c: any) => c.text).join("\n");
  assert.match(shotText, /1 missing glyph/);
});
