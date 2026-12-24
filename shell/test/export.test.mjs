// Exports of a running app: what comes out must look like what is on the canvas.
import assert from "node:assert/strict";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, afterEach, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { inflateRawSync } from "node:zlib";
import { _electron } from "playwright-core";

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
  "index.html": `<!doctype html><title>Harbor</title><link rel="stylesheet" href="/site.css"><main><h1>Split to Hvar</h1>
<div class="trip"><img src="/boat.svg" alt=""><b>08:15 to 09:20</b><span>Fast &amp; {quiet}</span></div><p><a href="/trips">Trips</a> <a href="/">Home</a></p></main><i id="run"></i>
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
  win = await weft.firstWindow({ timeout: 15000 });
  win.setDefaultTimeout(8000);
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
  await win.getByRole("button", { name: "Open a folder" }).first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await until(async () => (await win.locator("iframe").count()) === 2, "both pages are on the canvas");
});
// One that fails must not stand in the way of the next.
afterEach(async () => { if (await dialog().count()) await close(); });
after(async () => {
  await weft?.close();
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("a long page comes out whole and sharp, also behind the sign-in", async () => {
  await use("/trips");
  await openExport();
  await shoot("export");
  const file = await save("trips.png");
  // 800 for the first part, 9000 for the long one, and the last line: at 2x.
  const p = await pixels(file, [[2000, 1700], [2000, 2 * 9790], [10, 100]]);
  assert.equal(p.width, 2400);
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
  await choose("All 2 pages", "1x");
  writeFileSync(path.join(out, "all", "home.png"), "mine");
  await save("all");
  assert.deepEqual(readdirSync(path.join(out, "all")).sort(), ["home 2.png", "home.png", "trips.png"]);
  assert.equal(readFileSync(path.join(out, "all", "home.png"), "utf8"), "mine");
  // A finished animation is at its end, which is where the page puts it.
  assert.deepEqual((await pixels(path.join(out, "all", "home 2.png"), [[50, 350], [600, 700]])), { width: 1200, height: 800, at: ["0,0,255", "255,255,255"] });
  await close();
});

test("a PDF has one sheet for each page, as large as the page, with real text", async () => {
  await openExport();
  await choose("All 2 pages", "PDF");
  const pdf = readFileSync(await save("harbor.pdf")).toString("latin1");
  assert.equal(pdf.match(/\/Type\s*\/Page\b/g).length >= 2, true);
  const boxes = [...pdf.matchAll(/\/MediaBox\s*\[\s*([\d.]+) ([\d.]+) ([\d.]+) ([\d.]+)\s*\]/g)].slice(-2).map((m) => [m[3] - m[1], m[4] - m[2]].map(Math.round)); // the last ones count
  assert.ok(boxes.some(([w, h]) => w === 900 && h === 600), JSON.stringify(boxes));
  assert.ok(boxes.some(([w, h]) => w === 900 && h > 7350 && h < 7425), JSON.stringify(boxes));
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
      const at = [];
      for (const t of [0.5, 1, 1.5, 2.5]) {
        await new Promise((ok) => { v.onseeked = ok; v.currentTime = t + 0.01; });
        c.drawImage(v, 0, 0);
        const line = c.getImageData(0, 350, v.videoWidth, 1).data;
        let x = 0; while (x < v.videoWidth && !(line[x * 4 + 2] > 200 && line[x * 4] < 80)) x++;
        at.push(x);
      }
      return { width: v.videoWidth, height: v.videoHeight, long: v.duration, at };
    })()`);
    w.destroy();
    return r;
  }, readFileSync(film).toString("base64"));
  assert.deepEqual([seen.width, seen.height, Math.round(seen.long)], [1200, 800, 3]);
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

test("the code of an element looks the same on an empty page", async () => {
  await use("/");
  await win.getByRole("tab", { name: "Design" }).click();
  const f = await (await win.locator("iframe.on").elementHandle()).contentFrame();
  const spot = await f.evaluate(() => { const b = document.querySelector(".trip").getBoundingClientRect(); return [b.x + b.width - 8, b.y + 8]; });
  const [x, y, z] = await win.evaluate(() => { const e = document.querySelector("iframe.on"); const b = e.getBoundingClientRect(); return [b.x, b.y, b.width / e.offsetWidth]; });
  await win.mouse.move(x + spot[0] * z - 5, y + spot[1] * z);
  await win.mouse.move(x + spot[0] * z, y + spot[1] * z);
  await win.locator("button.tag").click();
  await win.getByRole("tab", { name: "Design" }).or(win.getByRole("button", { name: "Design", exact: true })).first().waitFor();
  await until(async () => { await openExport(); return (await dialog().getByText("the chosen element").count()) || (await close(), false); }, "the element is offered");
  const picture = await save("trip.png");
  await choose("Code");
  await dialog().getByRole("button", { name: "Get the code" }).click();
  const code = async (name) => { await dialog().getByRole("button", { name, exact: true }).click(); return dialog().getByLabel("The code").textContent(); };
  const [html, jsx, css] = [await code("HTML"), await code("JSX"), await code("CSS")];
  await shoot("export-code");
  assert.match(html, /<b>08:15 to 09:20<\/b>/);
  assert.match(jsx, /export function Trip\(\) \{[\s\S]*className="trip"[\s\S]*<img src="\/boat\.svg" alt="" \/>[\s\S]*Fast &amp; \{"\{"\}quiet\{"\}"\}/);
  assert.match(css, /\.trip:hover/);
  assert.match(css, /^\.trip b \{/m, "a rule that needs the page around it is written so that it works alone");
  assert.match(css, /--brand: #0b655e/);
  assert.match(css, /@media \(max-width: 600px\)/);
  assert.doesNotMatch(css, /unused|\.long|@keyframes/);
  // The same pixels, but for the picture, which is not there.
  const alone = await weft.evaluate(async ({ BrowserWindow }, page) => {
    const w = new BrowserWindow({ show: false, width: 1200, height: 400, useContentSize: true });
    await w.loadURL("about:blank");
    const d = w.webContents.debugger;
    d.attach("1.3");
    await d.sendCommand("Emulation.setDeviceMetricsOverride", { width: 1200, height: 400, deviceScaleFactor: 2, mobile: false });
    // Only now, because letters are placed for the size that the screen has when the page opens.
    await w.loadURL("data:text/html;charset=utf-8," + encodeURIComponent(page));
    const { data } = await d.sendCommand("Page.captureScreenshot", { format: "png", clip: { x: 0, y: 0, width: 1120, height: 68, scale: 1 } });
    w.destroy();
    return data;
  }, `<!doctype html><style>${css}</style><body style="margin:0;background:#fff"><div style="width:1120px">${html}</div>`);
  writeFileSync(path.join(out, "alone.png"), Buffer.from(alone, "base64"));
  if (process.env.WEFT_SHOTS) for (const f of [picture, path.join(out, "alone.png")]) writeFileSync(path.join(process.env.WEFT_SHOTS, path.basename(f)), readFileSync(f));
  const points = Array.from({ length: 4000 }, (_, i) => [100 + (i * 37) % 2100, (i * 13) % 136]);
  const [a, b] = [await pixels(picture, points), await pixels(path.join(out, "alone.png"), points)];
  assert.deepEqual([a.width, a.height], [2240, 136]);
  assert.ok(new Set(a.at).size > 3, "there is something to compare");
  assert.deepEqual(b, a);
  await close();
});

test("the pages as plain files, that work without the app", async () => {
  await openExport();
  await choose("All 2 pages", "Code");
  await shoot("export-zip");
  const b = readFileSync(await save("harbor.zip"));
  const got = {};
  for (let i = 0; b.readUInt32LE(i) === 0x04034b50;) {
    const [how, size, n] = [b.readUInt16LE(i + 8), b.readUInt32LE(i + 18), b.readUInt16LE(i + 26)];
    const data = b.subarray(i + 30 + n, i + 30 + n + size);
    got[b.toString("utf8", i + 30, i + 30 + n)] = (how ? inflateRawSync(data) : data).toString("utf8");
    i += 30 + n + size;
  }
  assert.deepEqual(Object.keys(got).sort(), ["assets/boat.svg", "assets/colours.css", "assets/site.css", "index.html", "trips.html"]);
  assert.match(got["assets/site.css"], /@import "colours\.css"/);
  assert.match(got["index.html"], /Split to Brac/, "what scripts made is in it");
  assert.match(got["index.html"], /letter-spacing: 2px/);
  assert.match(got["index.html"], /href="trips\.html"/);
  assert.doesNotMatch(got["index.html"], /<script|localhost/);
  await close();
});

test("the canvas as it is now, with what was typed", async () => {
  const f = await (await win.locator("iframe.on").elementHandle()).contentFrame();
  await f.evaluate(() => { document.body.style.background = "#00ff00"; });
  await openExport();
  await choose("/", "Picture", "As it is on the canvas now, with open menus and typed text");
  const p = await pixels(await save("now.png"), [[600, 500]]);
  assert.equal(p.at[0], "0,255,0");
  assert.ok(p.width >= 900, `${p.width}`);
  await close();
});
