// Choosing an element on a live page and changing its style in the project's code, in the whole window.
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { withRightPane } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-design-"));
const project = path.join(tmp, "harbor");
const css = `:root { --brand: #0b655e; --mist: #dfe7e9; }
body { margin: 0; font: 16px/1.5 system-ui, sans-serif; color: #122628; background: #fff; }
header { display: flex; justify-content: space-between; padding: 20px 40px; border-bottom: 1px solid #d5dfe2; }
main { padding: 32px 40px; }
.trip { display: flex; gap: 14px; align-items: center; height: 68px; padding: 0 20px; margin-bottom: 12px; border: 1px solid #d5dfe2; border-radius: 12px; transition: all 0.2s; }
.trip b { font-size: 20px; }
.soft { color: #5b6b6f; }
`;
const files = {
  "package.json": `{"name":"harbor","scripts":{"dev":"node server.mjs"}}`,
  // As many servers do it: one line of the template makes every row, and nothing reloads the page.
  "server.mjs": `import { createServer } from "node:http"; import { appendFileSync, readFileSync } from "node:fs";
const rows = [["08:15 to 09:20", "Fast ferry"], ["11:40 to 13:35", "Car ferry"], ["17:05 to 18:10", "Fast ferry"]];
const s = createServer((q, r) => { appendFileSync("asked.txt", q.url + " " + readFileSync("site.css", "utf8").match(/border-radius: [^;]*/)[0] + "\\n");
  if (q.url === "/site.css") return r.setHeader("content-type", "text/css"), r.end(readFileSync("site.css"));
  if (q.url !== "/") return r.writeHead(404).end();
  r.setHeader("content-type", "text/html; charset=utf-8");
  r.end(readFileSync("views/index.html", "utf8").replace(/{% for t in trips %}(.*?){% endfor %}/s, (_, row) => rows.map(([a, b]) => row.replace("{{ t.time }}", a).replace("{{ t.vessel }}", b)).join(""))); });
s.listen(0, () => console.log("http://localhost:" + s.address().port));
`,
  "site.css": css,
  "views/index.html": `<!doctype html>
<title>Harbor</title>
<link rel="stylesheet" href="/site.css">
<header><strong>Harbor</strong><nav class="soft">Tickets</nav></header>
<main>
  <h1 id="title">Split to Hvar</h1>
  <p class="soft">Friday 14 June, 3 departures</p>
  {% for t in trips %}
  <div class="trip"><b>{{ t.time }}</b><span>{{ t.vessel }}</span></div>
  {% endfor %}
</main>
`,
};
const read = (f) => readFileSync(path.join(project, f), "utf8");
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) }) : undefined);
let weft, win;

const until = async (fn, what) => {
  let last;
  for (let i = 0; i < 100; i++) {
    try { if ((last = await fn())) return last; } catch (e) { last = e; }
    await new Promise((r) => setTimeout(r, 100));
  }
  assert.fail(`${what} (last: ${last})`);
};
const live = async () => (await win.locator("iframe").first().elementHandle()).contentFrame();
const styled = async (selector, property) => (await live()).evaluate(([q, p]) => getComputedStyle(document.querySelector(q))[p], [selector, property]);
/** Where a place of an element is in the window. */
async function spot(selector, x = 10, y = 10) {
  const r = await (await live()).evaluate((q) => { const b = document.querySelector(q).getBoundingClientRect(); return [b.x, b.y]; }, selector);
  const f = await win.evaluate(() => { const e = document.querySelector("iframe"); const b = e.getBoundingClientRect(); return [b.x, b.y, b.width / e.offsetWidth]; });
  return [f[0] + (r[0] + x) * f[2], f[1] + (r[1] + y) * f[2]];
}
async function choose(selector, line) {
  await win.getByRole("tab", { name: "Design" }).click(); // shown small, a click on a name is only for who is designing
  await win.waitForFunction(() => !document.querySelector(".world.gliding"));
  await win.mouse.move(...await spot(selector, 14, 14));
  await win.mouse.move(...await spot(selector, 10, 10));
  await win.locator("button.tag").click();
  await win.locator(".head").getByText(`index.html:${line}`).waitFor();
}
const set = async (name, value) => {
  const box = win.getByLabel(name, { exact: true });
  await box.fill(value);
  await box.press("Enter");
};
const saved = () => win.getByText("Saved in code").waitFor();

before(async () => {
  mkdirSync(path.join(project, "views"), { recursive: true });
  for (const [f, text] of Object.entries(files)) writeFileSync(path.join(project, f), text);
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await weft.firstWindow({ timeout: 15000 });
  win.setDefaultTimeout(6000);
  await withRightPane(win);
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
  await win.getByRole("button", { name: "Open a folder" }).first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").waitFor();
  await win.getByRole("tree", { name: "Layers" }).waitFor();
});
after(async () => {
  await weft?.close();
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("the name on an element opens its design, and Layers shows it once for all it makes", async () => {
  await choose(".trip", 9);
  await win.getByText("1 of 3 on /").waitFor();
  await win.locator(".row.on", { hasText: "used 3 times" }).waitFor();
  await until(async () => (await win.locator(".same").count()) === 3, "all three are outlined");
  assert.equal(await win.getByLabel("Corners in pixels").inputValue(), "12");
  assert.equal(await (await live()).evaluate(() => document.querySelector(".trip").getAttribute("style")), null);
  await shoot("chosen");
});

test("a change is saved where the style is written, for all three", async () => {
  await set("Corners in pixels", "24");
  await saved();
  assert.equal(read("site.css"), css.replace("border-radius: 12px", "border-radius: 24px"));
  const seen = () => live().then((f) => f.evaluate(() => { const e = document.querySelector(".trip"); return `${getComputedStyle(e).borderTopLeftRadius} ${e.getAttribute("style")}`; }));
  let last;
  await until(async () => (last = await seen()) === "24px null", "the page shows it from the code").catch((e) => assert.fail(`${e.message}: ${last}\nThe page asked for:\n${read("asked.txt")}`));
  // The page loaded again; the same row is still chosen.
  await until(async () => (await win.locator(".same.one").count()) === 1, "the row is chosen again");
  await win.getByText("1 of 3 on /").waitFor();
  assert.equal(await win.getByText("still shows it as before").count(), 0);
  await shoot("saved");
});

test("a colour of the project is written by its name, inside a longer value too", async () => {
  await win.getByTitle("--brand").last().click();
  await until(() => read("site.css").includes("border: 1px solid var(--brand);"), "the outline's colour is saved");
  await until(async () => (await styled(".trip", "borderTopColor")) === "rgb(11, 101, 94)", "the page shows it");
});

test("Reset takes back all of it", async () => {
  await win.getByRole("button", { name: "Reset" }).click();
  await until(() => read("site.css") === css, "the file is as before");
  await until(async () => (await styled(".trip", "borderRadius")) === "12px", "the page is as before");
});

test("a rule that styles other things too asks first", async () => {
  await choose("p.soft", 7);
  await win.getByLabel("Colour, as #RRGGBB", { exact: true }).first().fill("#112233");
  await win.keyboard.press("Enter");
  await win.getByText(/also styles 1 other element/).waitFor();
  assert.equal(read("site.css"), css);
  await until(async () => (await styled("p.soft", "color")) === "rgb(17, 34, 51)", "it is shown, not saved");
  await shoot("asks");
  await win.getByRole("button", { name: "Change those too" }).click();
  await saved();
  assert.equal(read("site.css"), css.replace("#5b6b6f", "#112233"));
  await win.getByRole("button", { name: "Reset" }).click();
  await until(() => read("site.css") === css, "the file is as before");
});

test("only one of several goes to the agent as a message that the person sees", async () => {
  await choose(".trip", 9);
  await win.getByRole("radio", { name: /Only this/ }).check();
  await set("Height in pixels", "90");
  await win.getByText(/exception for this one needs the agent/).waitFor();
  await until(async () => (await styled(".trip", "height")) === "90px", "it is shown");
  assert.equal(await styled(".trip:last-child", "height"), "68px");
  await win.getByRole("button", { name: "Ask the agent" }).click();
  assert.equal(read("site.css"), css);
  assert.equal(await win.getByRole("tab", { name: "Agent" }).getAttribute("aria-selected"), "true");
  await until(async () => (await styled(".trip", "height")) === "68px", "the page is as before");
});

test("a click on the page still uses the app, and Escape lets go", async () => {
  await win.locator("header h1").click();
  await win.keyboard.press("Escape");
  await until(async () => (await win.locator(".same.one").count()) === 0, "nothing is chosen");
  await win.mouse.click(...await spot("h1", 10, 14));
  assert.equal(await win.locator(".same.one").count(), 0);
});
