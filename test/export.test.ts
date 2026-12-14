// Exports stay small: identical layer styles share one rule, repeated SVGs become one <symbol>, and in JSX repeated
// subtrees become one component and repeated inline styles one `styles` entry.
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import zlib from "node:zlib";
import { existsSync } from "node:fs";
import { api, mcpCall, startServer } from "./helpers.ts";

// Uncompressed text of each file in a PKZIP buffer.
function unzip(buf) {
  const files = {};
  const end = buf.lastIndexOf(Buffer.from([0x50, 0x4b, 0x05, 0x06]));
  let p = buf.readUInt32LE(end + 16);
  for (let i = 0; i < buf.readUInt16LE(end + 10); i++) {
    const method = buf.readUInt16LE(p + 10), csize = buf.readUInt32LE(p + 20), nl = buf.readUInt16LE(p + 28);
    const el = buf.readUInt16LE(p + 30), cl = buf.readUInt16LE(p + 32), off = buf.readUInt32LE(p + 42);
    const name = buf.toString("utf8", p + 46, p + 46 + nl);
    const lh = off + 30 + buf.readUInt16LE(off + 26) + buf.readUInt16LE(off + 28);
    const data = buf.subarray(lh, lh + csize);
    if (!name.endsWith("/")) files[name] = (method === 8 ? zlib.inflateRawSync(data) : data).toString("utf8");
    p += 46 + nl + el + cl;
  }
  return files;
}

const ICON = (d) => `<svg viewBox="0 0 24 24" width="18" height="18" fill="none"><path d="${d}" stroke="#333" stroke-width="2"/></svg>`;
const SIDEBAR = `<aside data-name="Sidebar" style="width:200px;display:flex;flex-direction:column;gap:4px">${
  [0, 1, 2].map((i) => `<div data-name="Nav item ${i}" style="display:flex;gap:8px;padding:8px">${ICON(`M${i} 0L24 24`)}<span style="font-size:14px">Item ${i}</span></div>`).join("")
}</aside>`;

test("exports share rules, icons and components instead of repeating them", { timeout: 60_000 }, async (t) => {
  const dataDir = await fs.mkdtemp(path.join(os.tmpdir(), "weft-export-"));
  const srv = await startServer(dataDir);
  t.after(async () => { await srv.stop(); await fs.rm(dataDir, { recursive: true, force: true }); });
  const call = api(srv.baseUrl);
  const text = async (url) => (await fetch(srv.baseUrl + url)).text();

  for (const name of ["Home", "Billing"]) {
    const ab = await mcpCall(srv.baseUrl, "create_artboard", { name, width: 800, height: 600 });
    await mcpCall(srv.baseUrl, "write_html", { parentId: ab.id, html: `${SIDEBAR}<main data-name="Main" style="padding:24px"><h1 style="font-size:24px">${name}</h1>${ICON("M0 0L24 24")}</main>` });
  }
  const s = await call("GET", "/api/state");

  await t.test("HTML: one rule per distinct style, one <symbol> per repeated icon", async () => {
    const html = await text(`/api/export?format=html&nodeId=${s.rootId}`);
    const navRules = html.match(/\{\n {2}display: flex;\n {2}gap: 8px;\n {2}padding: 8px;\n\}/g) || [];
    assert.equal(navRules.length, 1, "six nav items share one rule");
    const navItem = Object.values<any>(s.nodes).find((n) => n.name === "Nav item 0");
    const cls = html.match(new RegExp(`(layer-\\w+) \\{\\n {2}display: flex;\\n {2}gap: 8px;`))![1];
    assert.equal((html.match(new RegExp(`class="${cls}"`, "g")) || []).length, 6);
    assert.ok(navItem);
    // "M0 0L24 24" appears in both sidebars and both mains: 4 times, one symbol. The other two icons: 2 each.
    assert.equal((html.match(/<symbol /g) || []).length, 3);
    assert.equal((html.match(/<use href="#icon-\d+"\/>/g) || []).length, 8);
    assert.equal((html.match(/M0 0L24 24/g) || []).length, 1, "path data written once");
  });

  await t.test("the canvas renderer page never uses <use> (it needs every layer as a real element)", async () => {
    const page = await text(`/render/${s.nodes[s.rootId].children[0]}`);
    assert.doesNotMatch(page, /<use |<symbol /);
    assert.match(page, /data-layer="/);
  });

  await t.test("JSX: repeated subtrees become components, repeated styles one styles entry", async () => {
    const jsx = await text(`/api/export?format=jsx&nodeId=${s.rootId}`);
    assert.match(jsx, /^const styles = \{\n/);
    assert.match(jsx, /^ {2}navItem: \{ display: "flex", gap: "8px", padding: "8px" \},$/m);
    assert.equal((jsx.match(/style=\{styles\.navItem\}/g) || []).length, 3, "inside the one Sidebar component");
    assert.equal((jsx.match(/^function Sidebar\(\)/gm) || []).length, 1);
    assert.equal((jsx.match(/<Sidebar \/>/g) || []).length, 2);
    assert.match(jsx, /^function Icon\(\)/m, "the icon used in sidebars and mains is a component");
    assert.match(jsx, /^export function Home\(\)/m);
    assert.match(jsx, /^export function Billing\(\)/m);
    assert.match(jsx, /<aside style=\{\{ width: "200px", display: "flex", flexDirection: "column", gap: "4px" \}\}>/, "a style used once stays inline");
    // Icons only used inside the (now single) sidebar are not split out.
    assert.equal((jsx.match(/^function \w+\(\)/gm) || []).length, 2, "Sidebar + Icon only");
  });

  await t.test("ZIP: shared components live in components/ and screens import them", async () => {
    const files = unzip(Buffer.from(await (await fetch(`${srv.baseUrl}/api/export/zip?format=both`)).arrayBuffer()));
    assert.ok(files["components/Sidebar.jsx"].startsWith('import { Icon } from "./Icon.jsx";'));
    assert.match(files["components/Sidebar.jsx"], /^export function Sidebar\(\)/m);
    assert.match(files["components/Icon.jsx"], /^export function Icon\(\)/m);
    const home = files["page-1/home.jsx"];
    assert.match(home, /^import "\.\.\/tokens\.css";\nimport "\.\.\/components\.css";\nimport \{ Sidebar \} from "\.\.\/components\/Sidebar\.jsx";\nimport \{ Icon \} from "\.\.\/components\/Icon\.jsx";/);
    assert.doesNotMatch(home, /style=/, "with the shared stylesheet, JSX uses class names only");
    assert.match(files["page-1/home.html"], /<symbol id="icon-1"/, "screens keep their icons inline (they open from disk)");
    // icons.svg: each distinct icon in the project once, self-contained (attributes and inline styles, no classes).
    const sprite = files["icons.svg"];
    assert.match(sprite, /^<svg xmlns="http:\/\/www\.w3\.org\/2000\/svg">/);
    assert.equal((sprite.match(/<symbol id="icon-[a-z0-9-]+" viewBox="0 0 24 24"[^>]*>/g) || []).length, 3, "three distinct icons");
    for (const d of ["M0 0L24 24", "M1 0L24 24", "M2 0L24 24"]) assert.equal(sprite.split(`d="${d}"`).length - 1, 1, `${d} once`);
    assert.match(sprite, /stroke="#333"/);
    assert.match(sprite, /<symbol id="[^"]+" viewBox="0 0 24 24" fill="none">/, "the outer svg's paint carries over (not its size)");
    assert.doesNotMatch(sprite, /<symbol[^>]* width=/);
    assert.doesNotMatch(sprite, /class=/);
    const ids = [...sprite.matchAll(/<symbol id="([^"]+)"/g)].map((m) => m[1]);
    assert.equal(new Set(ids).size, ids.length, "unique symbol ids");
  });

  await t.test("icons.svg: registered icons under their own names, and their placed copies aren't added again", async () => {
    await mcpCall(srv.baseUrl, "icons", { action: "register", icons: [{ name: "bell", svg: '<svg viewBox="0 0 16 16" fill="none"><path d="M8 2a4 4 0 00-4 4v3l-1 2h10l-1-2V6a4 4 0 00-4-4z" stroke="#444"/></svg>' }] });
    const ab = await mcpCall(srv.baseUrl, "create_artboard", { name: "Alerts", width: 400, height: 300 });
    await mcpCall(srv.baseUrl, "write_html", { parentId: ab.id, html: `<div data-name="Row"><icon name="bell"></icon><span>One</span></div><div data-name="Row 2"><icon name="bell" style="width:24px;height:24px"></icon></div>` });
    const files = unzip(Buffer.from(await (await fetch(`${srv.baseUrl}/api/export/zip?format=html`)).arrayBuffer()));
    const sprite = files["icons.svg"];
    const ids = [...sprite.matchAll(/<symbol id="([^"]+)"/g)].map((m) => m[1]);
    assert.equal(ids[0], "icon-bell", "registered icons come first, by name");
    assert.equal(sprite.split('d="M8 2a4 4').length - 1, 1, "two placed copies of the registered icon: still one symbol");
    assert.match(sprite, /<symbol id="icon-bell" viewBox="0 0 16 16" fill="none">/);
    assert.ok(files["tokens.json"], "the W3C tokens file is still exported");
  });

  await t.test("JSX: declared components become <Card title=… />; instances changed beyond slot text are written out", async () => {
    await mcpCall(srv.baseUrl, "components", { action: "create",  name: "promo-card", html: `<div style="padding:12px;border:1px solid #ddd"><h3 data-slot="title" style="margin:0">Title</h3><p data-slot="body-copy">Body text</p></div>` });
    const ab = await mcpCall(srv.baseUrl, "create_artboard", { name: "Promos", width: 400, height: 600 });
    const inst = (overrides?: Record<string, unknown>) => mcpCall(srv.baseUrl, "components", { action: "instantiate",  component: "promo-card", parentId: ab.id, ...(overrides ? { overrides } : {}) });
    await inst({ title: "First" });
    await inst();
    await inst({ "body-copy": 'Say "hi" & bye' });
    await inst({ root: { styles: { padding: "20px" } } });
    const jsx = await text(`/api/export?format=jsx&nodeId=${ab.id}`);
    assert.equal((jsx.match(/^function PromoCard\(\{ title = "Title", bodyCopy = "Body text" \}\) \{$/gm) || []).length, 1, "one component, a prop per text slot with its default");
    assert.match(jsx, /<h3 style=\{styles\.title\}>\{title\}<\/h3>\n\s*<p>\{bodyCopy\}<\/p>/);
    assert.match(jsx, /^ {6}<PromoCard title="First" \/>$/m, "only changed slots are passed");
    assert.match(jsx, /^ {6}<PromoCard \/>$/m);
    assert.match(jsx, /^ {6}<PromoCard bodyCopy=\{"Say \\"hi\\" & bye"\} \/>$/m, "quotes and & go in braces");
    assert.match(jsx, /<div style=\{\{ padding: "20px", border: "1px solid #ddd" \}\}>\n\s*<h3 style=\{styles\.title\}>\{"Title"\}<\/h3>/, "a restyled instance is written out in full");
    assert.equal((jsx.match(/<PromoCard/g) || []).length, 3);

    const files = unzip(Buffer.from(await (await fetch(`${srv.baseUrl}/api/export/zip?format=jsx`)).arrayBuffer()));
    assert.match(files["components/PromoCard.jsx"], /^export function PromoCard\(\{ title = "Title", bodyCopy = "Body text" \}\)/m);
    const screen = Object.entries<any>(files).find(([n]) => n.endsWith("/promos.jsx"))![1];
    assert.match(screen, /import \{ PromoCard \} from "\.\.\/components\/PromoCard\.jsx";/);
  });

  await t.test("icons aren't shared when the root CSS styles SVG content (selectors wouldn't reach into <use>)", async () => {
    await call("PATCH", "/api/root-css", { css: ".nav:hover path { stroke: red; }" });
    const html = await text(`/api/export?format=html&nodeId=${s.rootId}`);
    assert.doesNotMatch(html, /<use |<symbol /);
    assert.equal((html.match(/M0 0L24 24/g) || []).length, 4);
  });

  await t.test("ZIP: uploaded asset URLs rewrite to assets/<file>, relative to each file (../assets/ in a page folder)", async () => {
    const pngB64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";
    const asset = await mcpCall(srv.baseUrl, "assets", { action: "upload",  fileName: "bg.png", dataBase64: pngB64 });
    const unusedAsset = await mcpCall(srv.baseUrl, "assets", { action: "upload",  fileName: "unused.png", dataBase64: pngB64 });
    const ab = await mcpCall(srv.baseUrl, "create_artboard", { name: "Assets", width: 400, height: 300 });
    await mcpCall(srv.baseUrl, "write_html", {
      parentId: ab.id,
      html: `<div style="background-image:url(/api/assets/${asset.file})"></div><img src="${asset.url}" alt="full"><img src="https://cdn.example.com/api/assets/keep.png" alt="ext">`,
    });
    await mcpCall(srv.baseUrl, "root_css", { action: "update",  vars: { "--hero-bg": `url(${asset.url})` } });
    const files = unzip(Buffer.from(await (await fetch(`${srv.baseUrl}/api/export/zip?format=html`)).arrayBuffer()));
    const pageHtml = Object.entries<any>(files).find(([n]) => n.endsWith("/assets.html"))![1];
    assert.match(pageHtml, new RegExp(`src="\\.\\./assets/${asset.file}"`));
    assert.doesNotMatch(pageHtml, /localhost:\d+\.\.\/assets/);
    assert.match(pageHtml, /src="https:\/\/cdn\.example\.com\/api\/assets\/keep\.png"/);
    assert.match(files["components.css"], new RegExp(`url\\(assets/${asset.file}\\)`));
    assert.doesNotMatch(files["components.css"], new RegExp(`\\.\\./assets/${asset.file}`));
    assert.match(files["tokens.css"], new RegExp(`url\\(assets/${asset.file}\\)`));
    assert.doesNotMatch(files["tokens.css"], new RegExp(`\\.\\./assets/${asset.file}`));
    assert.ok(files[`assets/${asset.file}`]);
    assert.equal(files[`assets/${unusedAsset.file}`], undefined, "unreferenced workspace assets are excluded from ZIP");
    // tokens.css sits at the top of the ZIP, next to assets/: its links have no "../".
    const tokens = String(files["tokens.css"]);
    assert.match(tokens, new RegExp(`--hero-bg: url\\(assets/${asset.file}\\)`), tokens);
    // Another project that does not reference any asset should not receive the workspace's assets/ folder.
    const otherProj = await mcpCall(srv.baseUrl, "projects", { action: "create",  name: "Clean Project", open: false });
    const otherFiles = unzip(Buffer.from(await (await fetch(`${srv.baseUrl}/api/export/zip?projectId=${encodeURIComponent(otherProj.id)}&format=html`)).arrayBuffer()));
    assert.deepEqual(Object.keys(otherFiles).filter((k) => k.startsWith("assets/")), []);

    await mcpCall(srv.baseUrl, "root_css", { action: "update",  vars: { "--hero-bg": null } });
  });
});

// PNG size from the IHDR chunk.
const pngSize = (buf: Buffer) => [buf.readUInt32BE(16), buf.readUInt32BE(20)];
const chromePath = process.env.CHROME_PATH && existsSync(process.env.CHROME_PATH) ? process.env.CHROME_PATH : "";

test("PNG export: one layer is a .png at the chosen scale, several are a .zip", { timeout: 60_000 }, async (t) => {
  const dataDir = await fs.mkdtemp(path.join(os.tmpdir(), "weft-png-"));
  const srv = await startServer(dataDir, { CHROME_PATH: chromePath });
  t.after(async () => { await srv.stop(); await fs.rm(dataDir, { recursive: true, force: true }); });
  const a = await mcpCall(srv.baseUrl, "create_artboard", { name: "Hero Card", width: 400, height: 300, styles: { background: "#4c7dff" } });
  await mcpCall(srv.baseUrl, "create_artboard", { name: "Hero Card", width: 200, height: 120, x: 500 });
  await mcpCall(srv.baseUrl, "write_html", { parentId: a.id, html: `<div data-name="Title" style="width:160px;height:50px;background:#fff"></div>` });

  await t.test("a scale outside 0.25–4 is refused", async () => {
    const res = await fetch(`${srv.baseUrl}/api/export/png?scale=9`);
    assert.equal(res.status, 400);
    assert.match((await res.json()).error, /scale must be between 0.25 and 4/);
  });

  await t.test("without a browser it says what it needs", async () => {
    const dir = await fs.mkdtemp(path.join(os.tmpdir(), "weft-png-off-"));
    const off = await startServer(dir, { WEFT_RENDERER: "off" });
    t.after(async () => { await off.stop(); await fs.rm(dir, { recursive: true, force: true }); });
    await mcpCall(off.baseUrl, "create_artboard", { name: "A", width: 100, height: 100 });
    const res = await fetch(`${off.baseUrl}/api/export/png`);
    assert.equal(res.status, 503);
    assert.match((await res.json()).error, /needs Chrome or Chromium/);
  });

  await t.test("renders", { skip: !chromePath && "no CHROME_PATH" }, async () => {
    let res = await fetch(`${srv.baseUrl}/api/export/png?ids=${a.id}&scale=2`);
    assert.equal(res.status, 200);
    assert.equal(res.headers.get("content-type"), "image/png");
    assert.equal(res.headers.get("content-disposition"), `attachment; filename="hero-card@2x.png"`);
    assert.deepEqual(pngSize(Buffer.from(await res.arrayBuffer())), [800, 600]);

    const s = await api(srv.baseUrl)("GET", "/api/state");
    const title = Object.values<any>(s.nodes).find((n) => n.name === "Title");
    res = await fetch(`${srv.baseUrl}/api/export/png?ids=${title.id}`);
    assert.equal(res.headers.get("content-disposition"), `attachment; filename="title.png"`, "any layer, not only artboards");
    assert.deepEqual(pngSize(Buffer.from(await res.arrayBuffer())), [160, 50]);

    // No ids: every artboard on the page, in a zip, with same-named layers kept apart.
    res = await fetch(`${srv.baseUrl}/api/export/png?scale=1`);
    assert.equal(res.headers.get("content-type"), "application/zip");
    const buf = Buffer.from(await res.arrayBuffer());
    const files = unzip(buf);
    assert.deepEqual(Object.keys(files).sort(), ["hero-card-2.png", "hero-card.png"]);
    const second = buf.subarray(buf.indexOf(Buffer.from("hero-card-2.png")) + "hero-card-2.png".length);
    assert.deepEqual(pngSize(second), [200, 120]);
  });
});

test("PDF export: one page per artboard at its size, vector text", { timeout: 60_000 }, async (t) => {
  const dataDir = await fs.mkdtemp(path.join(os.tmpdir(), "weft-pdf-"));
  const srv = await startServer(dataDir, { CHROME_PATH: chromePath });
  t.after(async () => { await srv.stop(); await fs.rm(dataDir, { recursive: true, force: true }); });
  const a = await mcpCall(srv.baseUrl, "create_artboard", { name: "Cover", width: 800, height: 600, styles: { background: "#4c7dff" } });
  const b = await mcpCall(srv.baseUrl, "create_artboard", { name: "Phone", width: 391, height: 845, x: 900 });
  await mcpCall(srv.baseUrl, "write_html", { parentId: a.id, html: `<h1 data-name="Title" style="margin:60px;font:700 64px Inter;color:#fff">Hello PDF</h1>` });

  await t.test("an artboard past the PDF page limit is refused", async () => {
    const long = await mcpCall(srv.baseUrl, "create_artboard", { name: "Long", width: 390, height: 20000, x: 2000 });
    const res = await fetch(`${srv.baseUrl}/api/export/pdf?ids=${long.id}`);
    assert.equal(res.status, 400);
    assert.match((await res.json()).error, /Long is 390×20000 px: a PDF page can be at most 19200 px/);
    await mcpCall(srv.baseUrl, "manage_nodes", { action: "delete",  nodeIds: [long.id] });
  });

  await t.test("prints", { skip: !chromePath && "no CHROME_PATH" }, async () => {
    const s = await api(srv.baseUrl)("GET", "/api/state");
    const title = Object.values<any>(s.nodes).find((n) => n.name === "Title");
    // A layer stands for its artboard; the order asked for is the page order.
    const res = await fetch(`${srv.baseUrl}/api/export/pdf?ids=${b.id},${title.id}`);
    assert.equal(res.status, 200);
    assert.equal(res.headers.get("content-type"), "application/pdf");
    assert.equal(res.headers.get("content-disposition"), `attachment; filename="untitled.pdf"`);
    assert.equal(res.headers.get("x-weft-export-note"), null, "Chrome prints vector pages");
    const pdf = Buffer.from(await res.arrayBuffer()).toString("latin1");
    assert.ok(pdf.startsWith("%PDF-"));
    const boxes = [...pdf.matchAll(/\/MediaBox \[([\d. ]+)\]/g)].map((m) => m[1].trim().split(/ +/).map(Number));
    // Chrome rounds sheets to a grid of its own; the export crops each page back to the artboard (px × 0.75 pt) in an
    // incremental update, so the newest box of each page is exact.
    const size = ([x0, y0, x1, y1]: number[]) => [x1 - x0, y1 - y0].map((v) => Math.round(v * 1000) / 1000);
    assert.equal(boxes.length, 4, "two pages as printed, two as cropped");
    assert.deepEqual(size(boxes[2]), [293.25, 633.75]);
    assert.deepEqual(size(boxes[3]), [600, 450]);
    assert.match(pdf, /\/FontFile|\/Type \/Font/, "text stays text");

    const one = await fetch(`${srv.baseUrl}/api/export/pdf?ids=${a.id}`);
    assert.equal(one.headers.get("content-disposition"), `attachment; filename="cover.pdf"`);
  });
});

test("PDF export without a browser says what it needs", { timeout: 30_000 }, async (t) => {
  const dir = await fs.mkdtemp(path.join(os.tmpdir(), "weft-pdf-off-"));
  const srv = await startServer(dir, { WEFT_RENDERER: "off" });
  t.after(async () => { await srv.stop(); await fs.rm(dir, { recursive: true, force: true }); });
  await mcpCall(srv.baseUrl, "create_artboard", { name: "A", width: 100, height: 100 });
  const res = await fetch(`${srv.baseUrl}/api/export/pdf`);
  assert.equal(res.status, 503);
  assert.match((await res.json()).error, /PDF export needs Chrome or Chromium/);
});

test("whole-project export: every page's artboards, PNGs in a folder per page, progress events", { timeout: 90_000 }, async (t) => {
  const dataDir = await fs.mkdtemp(path.join(os.tmpdir(), "weft-project-"));
  const srv = await startServer(dataDir, { CHROME_PATH: chromePath });
  t.after(async () => { await srv.stop(); await fs.rm(dataDir, { recursive: true, force: true }); });
  await mcpCall(srv.baseUrl, "create_artboard", { name: "Desktop", width: 640, height: 400, styles: { background: "#4c7dff" } });
  await mcpCall(srv.baseUrl, "pages", { action: "create",  name: "Mobile" });
  await mcpCall(srv.baseUrl, "create_artboard", { name: "Home", width: 390, height: 844, styles: { background: "#f5f5f7" } });
  await mcpCall(srv.baseUrl, "create_artboard", { name: "Settings", width: 390, height: 844, x: 500 });

  await t.test("ids and scope project don't mix", async () => {
    const res = await fetch(`${srv.baseUrl}/api/export/png?scope=project&ids=abc`);
    assert.equal(res.status, 400);
    assert.match((await res.json()).error, /leave out the layer ids/);
  });

  await t.test("renders", { skip: !chromePath && "no CHROME_PATH" }, async () => {
    // Progress arrives on the editor event stream, tagged with the token the request chose.
    const events: any[] = [];
    const ctrl = new AbortController();
    const stream = fetch(`${srv.baseUrl}/events?role=editor`, { signal: ctrl.signal }).then(async (r) => {
      const rd = r.body!.getReader(); let buf = "";
      for (;;) {
        const { value, done } = await rd.read(); if (done) break;
        buf += new TextDecoder().decode(value);
        let i;
        while ((i = buf.indexOf("\n\n")) >= 0) {
          const frame = buf.slice(0, i); buf = buf.slice(i + 2);
          const m = /^event: export\ndata: (.*)$/m.exec(frame);
          if (m) events.push(JSON.parse(m[1]));
        }
      }
    }).catch(() => {});
    t.after(() => ctrl.abort());
    await new Promise((r) => setTimeout(r, 200));

    const res = await fetch(`${srv.baseUrl}/api/export/png?scope=project&scale=1&progress=tok-1`);
    assert.equal(res.status, 200);
    const buf = Buffer.from(await res.arrayBuffer());
    const files = unzip(buf);
    assert.deepEqual(Object.keys(files), ["page-1/desktop.png", "mobile/home.png", "mobile/settings.png"]);
    const home = buf.subarray(buf.indexOf(Buffer.from("mobile/home.png")) + "mobile/home.png".length);
    assert.deepEqual(pngSize(home), [390, 844]);

    await new Promise((r) => setTimeout(r, 200));
    assert.deepEqual(events.filter((e) => e.token === "tok-1").map((e) => `${e.done}/${e.total}`), ["0/3", "1/3", "2/3", "3/3"]);
    ctrl.abort(); await stream;

    const pdf = Buffer.from(await (await fetch(`${srv.baseUrl}/api/export/pdf?scope=project`)).arrayBuffer()).toString("latin1");
    const sizes = [...pdf.matchAll(/\/MediaBox \[([\d. ]+)\]/g)].map((m) => m[1].trim().split(/ +/).map(Number)).slice(-3)
      .map(([x0, y0, x1, y1]) => [x1 - x0, y1 - y0].map((v) => Math.round(v * 100) / 100));
    assert.deepEqual(sizes, [[480, 300], [292.5, 633], [292.5, 633]], "three pages in page order, cropped to each artboard");
  });
});

test("video export: validation, offline browser guard, and WebM / ZIP / reel rendering", { timeout: 90_000 }, async (t) => {
  await t.test("refuses out-of-range parameters and missing renderer cleanly", async () => {
    const dir = await fs.mkdtemp(path.join(os.tmpdir(), "weft-vid-off-"));
    const srv = await startServer(dir, { WEFT_RENDERER: "off" });
    t.after(async () => { await srv.stop(); await fs.rm(dir, { recursive: true, force: true }); });
    await mcpCall(srv.baseUrl, "create_artboard", { name: "Anim", width: 240, height: 160 });

    for (const [q, msg] of [
      ["fps=5", /fps must be between 15 and 60/],
      ["duration=99", /duration must be 0/],
      ["mode=avi", /mode must be/],
      ["scale=9", /scale must be/],
    ] as const) {
      const r = await fetch(`${srv.baseUrl}/api/export/video?${q}`);
      assert.equal(r.status, 400);
      assert.match((await r.json()).error, msg);
    }
    const noBrowser = await fetch(`${srv.baseUrl}/api/export/video`);
    assert.equal(noBrowser.status, 503);
    assert.match((await noBrowser.json()).error, /Video export needs Chrome or Chromium/);
  });

  await t.test("renders single .webm, separate .zip, and combined reel", { skip: !chromePath && "no CHROME_PATH" }, async () => {
    const dir = await fs.mkdtemp(path.join(os.tmpdir(), "weft-vid-"));
    const srv = await startServer(dir, { CHROME_PATH: chromePath });
    t.after(async () => { await srv.stop(); await fs.rm(dir, { recursive: true, force: true }); });
    await mcpCall(srv.baseUrl, "root_css", {
      css: "@keyframes pulse { 0%,100%{ opacity: 0.4; } 50%{ opacity: 1; } } .box { animation: pulse 1s linear infinite; }",
    });
    const a = await mcpCall(srv.baseUrl, "create_artboard", {
      name: "Card A",
      width: 240,
      height: 160,
      html: `<div class="box" style="width:80px;height:80px;background:#6366f1"></div>`,
    });
    await mcpCall(srv.baseUrl, "create_artboard", { name: "Card B", width: 240, height: 160, x: 320 });

    const one = await fetch(`${srv.baseUrl}/api/export/video?ids=${a.id}&fps=15&duration=0.5`);
    assert.equal(one.status, 200);
    assert.equal(one.headers.get("content-type"), "video/webm");
    const oneBuf = Buffer.from(await one.arrayBuffer());
    assert.ok(oneBuf.subarray(0, 48).includes(Buffer.from("webm")));

    const sep = await fetch(`${srv.baseUrl}/api/export/video?mode=separate&fps=15&duration=0.5`);
    assert.equal(sep.status, 200);
    assert.equal(sep.headers.get("content-type"), "application/zip");
    const files = unzip(Buffer.from(await sep.arrayBuffer()));
    assert.deepEqual(Object.keys(files), ["card-a.webm", "card-b.webm"]);

    const warmRes = await fetch(`${srv.baseUrl}/api/export/warm`, { method: "POST" });
    assert.equal(warmRes.status, 200);
    assert.equal((await warmRes.json()).warming, true);

    const comb = await fetch(`${srv.baseUrl}/api/export/video?mode=combined&fps=15&duration=0.5`);
    assert.equal(comb.status, 200);
    assert.equal(comb.headers.get("content-type"), "video/webm");
    assert.equal(comb.headers.get("content-disposition"), `attachment; filename="untitled-reel.webm"`);

    // Slow 60fps Video export canceled via /api/export/cancel frees the renderer for immediate PNG export
    const vidCtrl = new AbortController();
    const slowVid = fetch(`${srv.baseUrl}/api/export/video?fps=60&duration=10&progress=slow-tok`, { signal: vidCtrl.signal })
      .catch(() => null);
    await new Promise((r) => setTimeout(r, 250));
    const cancelRes = await fetch(`${srv.baseUrl}/api/export/cancel?token=slow-tok`, { method: "POST" });
    assert.equal(cancelRes.status, 200);
    vidCtrl.abort();
    await slowVid;
    const pngAfter = await fetch(`${srv.baseUrl}/api/export/png?ids=${a.id}`);
    assert.equal(pngAfter.status, 200);
    assert.equal(pngAfter.headers.get("content-type"), "image/png");
  });
});
