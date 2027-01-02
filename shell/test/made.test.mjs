// React tells where each element was written. weft uses it when nothing speaks against it, in the whole window.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { ownAgent, pickModel, settled, shut, withRightPane, windowOf } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-made-"));
const project = path.join(tmp, "notes");
const fake = path.join(tmp, `fake-agent${process.platform === "win32" ? ".exe" : ""}`);
// Nothing on the page tells these two apart.
const view = `export const First = ({ text }) => <p className="note">{text}</p>;
export const Second = ({ text }) => <p className="note">{text}</p>;
`;
const files = {
  "package.json": `{"name":"notes","scripts":{"dev":"node server.mjs"}}`,
  "src/view.jsx": view,
  "site.css": "body { margin: 40px; } .note { font-size: 20px; }\n",
  // What a bundler and React do in development, without either of them.
  "server.mjs": `import { createServer } from "node:http"; import { readFileSync } from "node:fs";
const code = readFileSync("src/view.jsx", "utf8");
const vlq = (n) => { let v = n < 0 ? (-n << 1) | 1 : n << 1, s = ""; do { s += "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"[(v & 31) | (v > 31 ? 32 : 0)]; v >>= 5; } while (v); return s; };
const lines = ["const react = () => 0;",
  "const jsx = (type, props) => ({ type, props, _debugStack: Error('made') });",
  "const First = (props) => jsx('p', { className: 'note', children: props.text });",
  "const Second = (props) => jsx('p', { className: 'note', children: props.text });",
  "for (const x of [First({ text: 'One' }), Second({ text: 'Two' })]) { const e = document.createElement('p'); e.className = x.props.className; e.textContent = x.props.children;",
  "e['__reactProps$a'] = x.props; e['__reactFiber$a'] = { type: 'p', memoizedProps: x.props, return: { type: 'main', memoizedProps: { children: [x] } } }; document.body.append(e); }"];
const at = code.split("\\n").map((l) => l.indexOf("<p"));
const map = { version: 3, sources: ["file:///somewhere/notes/src/view.jsx"], sourcesContent: [code], names: [], mappings: ";;" + "AA" + vlq(0) + vlq(at[0]) + ";" + "AA" + vlq(1) + vlq(at[1] - at[0]) };
let asked = 0;
const s = createServer((q, r) => {
  const send = (type, text) => (r.setHeader("content-type", type), r.setHeader("cache-control", "no-store"), r.end(text));
  if (q.url === "/site.css") return send("text/css", readFileSync("site.css"));
  if (q.url === "/map.json") return send("application/json", JSON.stringify(map));
  // The script of the other page is another one each time, as after a change.
  if (q.url === "/app.js" || q.url === "/other.js") return send("text/javascript", (q.url === "/other.js" ? "/*" + "x".repeat(asked++) + "*/" : "") + lines.join("\\n") + "\\n//# sourceMappingURL=/map.json\\n");
  if (q.url !== "/" && q.url !== "/other") return r.writeHead(404).end();
  send("text/html; charset=utf-8", '<!doctype html><title>Notes</title><link rel="stylesheet" href="/site.css"><body><a href="/other">Other</a><script src="' + (q.url === "/" ? "/app.js" : "/other.js") + '"></script>' + (q.url === "/other" ? '<time></time><script>setInterval(() => { document.querySelector("time").textContent = Date.now(); }, 250)</script>' : ""));
});
s.listen(0, () => console.log("http://localhost:" + s.address().port));
`,
};
let weft, win;

before(async () => {
  execFileSync("go", ["build", "-o", fake, "./internal/agent/fakeagent/fake-agent"], { cwd: path.join(shellDir, "..") });
  mkdirSync(path.join(project, "src"), { recursive: true });
  for (const [f, text] of Object.entries(files)) writeFileSync(path.join(project, f), text);
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  win.setDefaultTimeout(8000);
  await withRightPane(win);
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
  await win.getByRole("button", { name: "Open a folder" }).first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").nth(1).waitFor();
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

async function choose(page, nth) {
  await win.locator("aside button.row", { has: win.getByText(page, { exact: true }) }).first().click();
  await win.getByRole("tree", { name: "Layers" }).waitFor();
  await win.waitForFunction(() => !document.querySelector(".world.gliding"));
  const tool = win.locator(".tools").getByRole("button", { name: "Choose an element" });
  if ((await tool.getAttribute("aria-pressed")) !== "true") await tool.click();
  await settled(win);
  const frames = await win.locator("iframe:not(.old)").elementHandles();
  for (const f of frames) {
    const frame = await f.contentFrame();
    if (new URL(frame.url()).pathname !== page) continue;
    const r = await frame.evaluate((n) => { const b = document.querySelectorAll("p")[n].getBoundingClientRect(); return [b.x + 10, b.y + b.height / 2]; }, nth);
    const b = await f.boundingBox();
    const z = b.width / (await f.evaluate((e) => e.offsetWidth));
    await win.mouse.move(b.x + r[0] * z + 3, b.y + r[1] * z);
    await win.mouse.move(b.x + r[0] * z, b.y + r[1] * z);
    await win.mouse.click(b.x + r[0] * z, b.y + r[1] * z);
  }
}
const head = () => win.locator(".head");

test("two that look the same are told apart by what React says", async () => {
  await choose("/", 1);
  await head().getByText("view.jsx:2").waitFor();
  assert.equal(await win.getByText("Probably here").count(), 0);
  await choose("/", 0);
  await head().getByText("view.jsx:1").waitFor();
  const size = win.getByLabel("Size in pixels", { exact: true });
  await size.fill("26");
  await size.press("Enter");
  await win.getByRole("button", { name: "Change all" }).click(); // the rule is of both
  await win.getByText("Saved in code").waitFor();
  assert.match(readFileSync(path.join(project, "site.css"), "utf8"), /\.note \{ font-size: 26px; \}/);
});

test("a script that is not the one of the page tells nothing", async () => {
  await choose("/other", 1);
  await win.getByText("can't tell where").or(win.getByText("Probably here")).first().waitFor();
  assert.equal(await head().getByText(/view\.jsx:2/).count(), 0);
});

test("the page that an agent was asked about stays in front, whatever other pages do by themselves", async () => {
  await win.getByRole("tab", { name: "Agent" }).click();
  await win.getByRole("button", { name: "Add an agent" }).click();
  await ownAgent(win);
  await win.getByLabel("Name", { exact: true }).fill("Skipper");
  await win.getByLabel("Command").fill(fake);
  await win.getByRole("button", { name: "Save", exact: true }).click();
  await win.getByRole("button", { name: "Close the settings" }).click();
  await pickModel(win);
  await win.locator("aside button.row", { has: win.getByText("/", { exact: true }) }).first().click();
  await win.waitForFunction(() => !document.querySelector(".world.gliding"));
  await win.locator(".tools").getByRole("button", { name: "Comment" }).click();
  await settled(win);
  const b = await win.locator("iframe.on").boundingBox();
  await win.mouse.move(b.x + 20, b.y + 20);
  await win.mouse.down();
  await win.mouse.move(b.x + 80, b.y + 50);
  await win.mouse.move(b.x + 160, b.y + 90);
  await win.mouse.up();
  await win.locator(".composer .marks li").first().waitFor();
  await win.waitForTimeout(4500); // the person is not busy any more: only then weft shows another page
  await win.locator(".composer textarea").fill("write site.css body { margin: 41px; }");
  await win.keyboard.press("Enter");
  await win.locator(".edits").waitFor();
  await win.locator(".shine").first().waitFor();
  const front = () => win.locator("iframe.on").evaluate((f) => new URL(f.src).pathname);
  for (let i = 0; i < 12; i++) {
    assert.equal(await front(), "/");
    assert.equal(await win.locator(".shine").count() <= 1, true); // not over the clock
    await win.waitForTimeout(500);
  }
});

test("a marked area says where it is in the code, not what the bundler calls it", async () => {
  await win.locator("aside button.row", { has: win.getByText("/", { exact: true }) }).first().click();
  await win.waitForFunction(() => !document.querySelector(".world.gliding"));
  await win.locator(".tools").getByRole("button", { name: "Comment" }).click();
  await settled(win);
  const on = win.locator("iframe.on");
  const b = await on.boundingBox();
  const n = await (await (await on.elementHandle()).contentFrame()).evaluate(() => { const r = document.querySelectorAll(".note")[1].getBoundingClientRect(); return { x: r.x, y: r.y, right: r.right, bottom: r.bottom, zoom: innerWidth }; });
  const zoom = b.width / n.zoom;
  await win.mouse.move(b.x + (n.x + 2) * zoom, b.y + n.y * zoom);
  await win.mouse.down();
  await win.mouse.move(b.x + (n.x + 90) * zoom, b.y + (n.y + 9) * zoom, { steps: 3 });
  await win.mouse.move(b.x + (n.right - 2) * zoom, b.y + n.bottom * zoom, { steps: 3 });
  await win.mouse.up();
  await win.keyboard.type("Make it calm"); // at once: no letter goes to the tools or is lost
  assert.equal(await win.getByRole("combobox", { name: /^Message/ }).inputValue(), "Make it calm");
  await win.locator(".composer .marks li", { hasText: "view.jsx:2" }).waitFor();
  assert.match(await win.locator(".composer .marks li").last().getAttribute("title"), /\nsrc\/view.jsx:2$/);
});
