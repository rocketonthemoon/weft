// Exports of a running app: what comes out must look like what is on the canvas.
import assert from "node:assert/strict";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, afterEach, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { shut, withRightPane, windowOf } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-export-test-"));
const project = path.join(tmp, "harbor");
const out = path.join(tmp, "out");
const files = {
  "package.json": `{"name":"harbor","scripts":{"dev":"node server.mjs"}}`,
  // The second page needs a sign-in, which the first gives. Nothing may be read from another site.
  "server.mjs": `import { createServer } from "node:http"; import { readFileSync } from "node:fs";
const types = { css: "text/css", svg: "image/svg+xml", html: "text/html; charset=utf-8" };
createServer((q, r) => { const u = new URL(q.url, "http://x"); if (u.pathname === "/") r.setHeader("set-cookie", "who=ana; path=/; HttpOnly");
  if (u.pathname === "/trips" && !/who=ana/.test(q.headers.cookie ?? "")) return r.writeHead(401).end("no");
  r.setHeader("content-security-policy", "default-src 'self'; script-src 'self' 'unsafe-inline'");
  const f = u.pathname === "/" ? "index.html" : u.pathname === "/trips" ? "trips.html" : "." + u.pathname;
  try { const b = readFileSync(f); r.setHeader("content-type", types[f.split(".").at(-1)] ?? "text/plain"); r.end(b); } catch { r.writeHead(404).end(); } }).listen(0, function () { console.log("http://localhost:" + this.address().port); });
`,
  "site.css": `@import "colours.css";
* { box-sizing: border-box; }
body { margin: 0; font: 16px/1.5 sans-serif; color: var(--ink); background: #fff; }
main { padding: 32px 40px; }
h1 { margin: 20px 0; line-height: 40px; }
.trip { display: flex; gap: 14px; align-items: center; height: 68px; padding: 0 20px; margin-bottom: 12px; border: 1px solid #d5dfe2; border-radius: 12px; }
main > .trip b { font-size: 20px; color: var(--brand); }
.trip:hover { background: #eee; }
.trip img { width: 24px; height: 24px; }
@media (max-width: 600px) { .trip { height: auto; } }
.unused { color: red; }
.tall { height: 100vh; }
.long { height: 9000px; background: linear-gradient(#ffffff, #0b655e); }
.bar { position: fixed; bottom: 0; left: 0; right: 0; height: 40px; background: #ff0000; }
#run { position: absolute; top: 300px; left: 0; width: 100px; height: 100px; background: #0000ff; animation: go 2s linear; }
@keyframes go { to { left: 1000px; } }
`,
  "colours.css": ":root { --ink: #122628; --brand: #0b655e; }",
  "boat.svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="#0b655e" d="M2 14h20l-4 6H6zM11 2h2v10h-2z"/></svg>`,
  // Eight colours, each for a fifth of a second, over and over.
  "colours.gif": Buffer.from("R0lGODlhCAAIAIEAAP8AAAAAAAAAAAAAACH/C05FVFNDQVBFMi4wAwEAAAAh+QQAFAAAACwAAAAACAAIAAAIDwABCBxIsKDBgwgTKkwYEAAh+QQBFAABACwAAAAACAAIAIEA/wAAAAAAAAAAAAAIDwABCBxIsKDBgwgTKkwYEAAh+QQBFAABACwAAAAACAAIAIH//wAAAAAAAAAAAAAIDwABCBxIsKDBgwgTKkwYEAAh+QQBFAABACwAAAAACAAIAIH/AP8AAAAAAAAAAAAIDwABCBxIsKDBgwgTKkwYEAAh+QQBFAABACwAAAAACAAIAIEA//8AAAAAAAAAAAAIDwABCBxIsKDBgwgTKkwYEAAh+QQBFAABACwAAAAACAAIAIH/gAAAAAAAAAAAAAAIDwABCBxIsKDBgwgTKkwYEAAh+QQBFAABACwAAAAACAAIAIGAAIAAAAAAAAAAAAAIDwABCBxIsKDBgwgTKkwYEAAh+QQBFAABACwAAAAACAAIAIEAgAAAAAAAAAAAAAAIDwABCBxIsKDBgwgTKkwYEAA7", "base64"),
  "index.html": `<!doctype html><title>Harbor</title><link rel="stylesheet" href="/site.css"><main><h1>Split to Hvar</h1>
<div class="trip"><img src="/boat.svg" alt=""><b>08:15 to 09:20</b><span>Fast &amp; {quiet}</span></div><p><a href="/trips">Trips</a> <a href="/">Home</a></p></main><i id="run"></i><img src="/colours.gif" alt="" style="position:absolute;left:0;top:500px;width:40px;height:40px">
<script>document.querySelector("h1").textContent = "Split to Brac"; const s = document.createElement("style"); document.head.append(s); s.sheet.insertRule("h1 { letter-spacing: 2px }");</script>`,
  "trips.html": `<!doctype html><title>Trips</title><link rel="stylesheet" href="/site.css"><main class="tall"><h1>Every trip</h1></main><div class="long"></div><p id="end">The end</p><div class="bar"></div>`,
};
let weft, win;

const until = async (fn, what) => {
  let last;
  for (let i = 0; i < 150; i++) {
    try { if ((last = await fn())) return last; } catch (e) { last = e; }
    await new Promise((r) => setTimeout(r, 100));
  }
  assert.fail(`${what} (last: ${last}; weft says: ${(await win.locator(".bad, .problem").allTextContents().catch(() => [])).join(" / ")})`);
};
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) }) : undefined);
const dialog = () => win.getByRole("dialog", { name: "Export" });
const choose = (...names) => names.reduce((p, n) => p.then(() => dialog().getByText(n, { exact: true }).click()), Promise.resolve());
/** Exports with the choices that are made, and returns the file. */
async function save(name) {
  const file = path.join(out, name);
  await weft.evaluate(({ dialog }, to) => {
    dialog.showSaveDialog = async () => ({ canceled: false, filePath: to });
    dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [to] });
  }, file);
  await dialog().getByRole("button", { name: "Export", exact: true }).click();
  await until(() => dialog().getByRole("status").isVisible(), `${name} is saved`);
  return file;
}
/** The colours of a picture, read by the desktop shell itself. */
const pixels = (file, points) => weft.evaluate(({ nativeImage }, [file, points]) => {
  const i = nativeImage.createFromPath(file);
  const { width, height } = i.getSize();
  const b = i.toBitmap();
  return { width, height, at: points.map(([x, y]) => { const n = (y * width + x) * 4; return [b[n + 2], b[n + 1], b[n]].join(); }) };
}, [file, points]);
const openExport = async () => { await win.getByRole("button", { name: "Export", exact: true }).first().click(); await dialog().waitFor(); };
const close = () => dialog().getByRole("button", { name: "Close" }).click();
const use = async (p) => { await win.locator("aside button.row", { has: win.getByText(p, { exact: true }) }).click(); await win.waitForFunction(() => !document.querySelector(".world.gliding")); };

before(async () => {
  mkdirSync(project, { recursive: true });
  mkdirSync(path.join(out, "all"), { recursive: true });
  for (const [f, text] of Object.entries(files)) writeFileSync(path.join(project, f), text);
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  win.setDefaultTimeout(8000);
  await withRightPane(win);
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
  await win.getByRole("button", { name: "Open a folder" }).first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await until(async () => (await win.locator("iframe").count()) === 2, "both pages are on the canvas");
});
// One that fails must not stand in the way of the next.
afterEach(async () => { if (await dialog().count()) await close(); });
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("a long page comes out whole and sharp, also behind the sign-in", async () => {
  await use("/trips");
  await openExport();
  await shoot("export");
  const file = await save("trips.png");
  // 800 for the first part, 9000 for the long one, and the last line: at 2x.
  const p = await pixels(file, [[2000, 1700], [2000, 2 * 9790], [10, 100]]);
  assert.equal(p.width, 2560);
  assert.ok(p.height > 2 * 9800 && p.height < 2 * 9900, `${p.height}`);
  assert.match(p.at[0], /^25\d,25\d,25\d$/, "the top of the long part is white");
  assert.match(p.at[1], /^1\d,10\d,9\d$/, "its end is green, so nothing is repeated or left out");
  const end = await pixels(file, [[2000, p.height - 20], [2000, 1590]]);
  assert.deepEqual(end.at, ["255,0,0", "255,255,255"], "the bar is at the end, not in the middle");
  await shoot("export-saved");
  await close();
});

test("all pages: a picture of each, and no file is replaced", async () => {
  await openExport();
  await choose("All 2 pages on the canvas", "1x");
  writeFileSync(path.join(out, "all", "home.png"), "mine");
  await save("all");
  assert.deepEqual(readdirSync(path.join(out, "all")).sort(), ["home 2.png", "home.png", "trips.png"]);
  assert.equal(readFileSync(path.join(out, "all", "home.png"), "utf8"), "mine");
  // A finished animation is at its end, which is where the page puts it.
  assert.deepEqual((await pixels(path.join(out, "all", "home 2.png"), [[50, 350], [600, 700]])), { width: 1280, height: 800, at: ["0,0,255", "255,255,255"] });
  await close();
});

test("a PDF has one sheet for each page, as large as the page, with real text", async () => {
  await openExport();
  await choose("All 2 pages on the canvas", "PDF");
  const pdf = readFileSync(await save("harbor.pdf")).toString("latin1");
  assert.equal(pdf.match(/\/Type\s*\/Page\b/g).length >= 2, true);
  const boxes = [...pdf.matchAll(/\/MediaBox\s*\[\s*([\d.]+) ([\d.]+) ([\d.]+) ([\d.]+)\s*\]/g)].slice(-2).map((m) => [m[3] - m[1], m[4] - m[2]].map(Math.round)); // the last ones count
  assert.ok(boxes.some(([w, h]) => w === 960 && h === 600), JSON.stringify(boxes));
  assert.ok(boxes.some(([w, h]) => w === 960 && h > 7350 && h < 7425), JSON.stringify(boxes));
  assert.match(pdf, /\/ToUnicode/);
  await close();
});

test("a film is smooth: every picture is at its own moment", async () => {
  await use("/");
  await openExport();
  await choose("Film", "3 s", "1x");
  const film = await save("home.webm");
  // Read back by a browser. The square runs 500 pixels in a second, for two seconds, and then is back where it began.
  const seen = await weft.evaluate(async ({ BrowserWindow }, data) => {
    const w = new BrowserWindow({ show: false });
    await w.loadURL("about:blank");
    const r = await w.webContents.executeJavaScript(`(async () => {
      const v = document.createElement("video"); v.muted = true;
      v.src = URL.createObjectURL(await (await fetch("data:video/webm;base64,${data}")).blob());
      await new Promise((ok, no) => { v.onloadeddata = ok; v.onerror = () => no(new Error("not a film")); });
      const c = new OffscreenCanvas(v.videoWidth, v.videoHeight).getContext("2d", { willReadFrequently: true });
      const at = [], colours = [];
      for (const t of [0.5, 1, 1.5, 2.5]) {
        // "seeked" can come before the new picture is there to be drawn.
        const shown = new Promise((ok) => { const look = (_, m) => (Math.abs(m.mediaTime - t) < 0.05 ? ok() : v.requestVideoFrameCallback(look)); v.requestVideoFrameCallback(look); });
        await new Promise((ok) => { v.onseeked = ok; v.currentTime = t + 0.01; });
        await Promise.race([shown, new Promise((ok) => setTimeout(ok, 3000))]);
        c.drawImage(v, 0, 0);
        const line = c.getImageData(0, 350, v.videoWidth, 1).data;
        let x = 0; while (x < v.videoWidth && !(line[x * 4 + 2] > 200 && line[x * 4] < 80)) x++;
        at.push(x);
        colours.push([...c.getImageData(20, 520, 1, 1).data].slice(0, 3).map((n) => Math.round(n / 127.5)).join(""));
      }
      return { width: v.videoWidth, height: v.videoHeight, long: v.duration, at, colours };
    })()`);
    w.destroy();
    return r;
  }, readFileSync(film).toString("base64"));
  assert.deepEqual([seen.width, seen.height, Math.round(seen.long)], [1280, 800, 3]);
  assert.deepEqual(seen.colours, ["220", "210", "010", "022"], "a picture that moves keeps the time of the film too: yellow, orange, green, cyan");
  for (const [i, x] of [250, 500, 750, 0].entries()) assert.ok(Math.abs(seen.at[i] - x) <= 12, `${seen.at}`);
  await close();
});

test("a film can be stopped, and leaves no file", async () => {
  await openExport();
  await choose("Film", "20 s");
  const file = path.join(out, "stopped.webm");
  await weft.evaluate(({ dialog }, to) => { dialog.showSaveDialog = async () => ({ canceled: false, filePath: to }); }, file);
  const windows = () => weft.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows().length);
  const had = await windows();
  await dialog().getByRole("button", { name: "Export", exact: true }).click();
  await until(async () => Number(await dialog().getByRole("progressbar").getAttribute("aria-valuenow")) > 0, "it is on its way");
  await shoot("export-film");
  await dialog().getByRole("button", { name: "Cancel" }).click();
  await dialog().getByRole("button", { name: "Export", exact: true }).waitFor();
  assert.equal(existsSync(file), false);
  await until(async () => (await windows()) === had, "its windows are gone");
  await close();
});

test("only the chosen element", async () => {
  await use("/");
  await win.getByRole("tab", { name: "Design" }).click();
  const f = await (await win.locator("iframe.on:not(.old)").elementHandle()).contentFrame();
  const spot = await f.evaluate(() => { const b = document.querySelector(".trip").getBoundingClientRect(); return [b.x + b.width - 8, b.y + 8]; });
  const [x, y, z] = await win.evaluate(() => { const e = document.querySelector("iframe.on"); const b = e.getBoundingClientRect(); return [b.x, b.y, b.width / e.offsetWidth]; });
  await win.mouse.move(x + spot[0] * z - 5, y + spot[1] * z);
  await win.mouse.move(x + spot[0] * z, y + spot[1] * z);
  await win.locator("button.tag").click();
  await win.getByRole("tab", { name: "Design" }).or(win.getByRole("button", { name: "Design", exact: true })).first().waitFor();
  await until(async () => { await openExport(); return (await dialog().getByText("the chosen element").count()) || (await close(), false); }, "the element is offered");
  const picture = await save("trip.png");
  const got = await pixels(picture, [[10, 68], [2390, 68], [66, 80]]);
  assert.deepEqual([got.width, got.height], [2400, 136], "the element and nothing around it, at 2x");
  assert.deepEqual(got.at, ["255,255,255", "255,255,255", "11,101,94"], "with its picture");
  await close();
});

test("the canvas as it is now, with what was typed", async () => {
  const f = await (await win.locator("iframe.on:not(.old)").elementHandle()).contentFrame();
  await f.evaluate(() => { document.body.style.background = "#00ff00"; });
  await openExport();
  await choose("This page, /", "Picture", "As it is on the canvas now, with open menus and typed text");
  const p = await pixels(await save("now.png"), [[600, 500]]);
  assert.equal(p.at[0], "0,255,0");
  assert.ok(p.width >= 900, `${p.width}`);
  await close();
});
