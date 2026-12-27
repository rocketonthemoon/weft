// With many pages, those shown small rest behind a picture. They have to be there again as soon as someone needs them.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { shut, windowOf } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-stills-"));
const project = path.join(tmp, "fleet");
const MANY = 16;
let weft, win;

const until = async (fn, what) => {
  let last;
  for (let i = 0; i < 120; i++) {
    try { if ((last = await fn())) return last; } catch (e) { last = e; }
    await new Promise((r) => setTimeout(r, 100));
  }
  assert.fail(`${what} (last: ${JSON.stringify(last) ?? last})`);
};
const button = (name) => win.getByRole("button", { name, exact: true });
const page = (i, colour) => `<!doctype html><title>Boat ${i}</title><style>body{margin:0;background:${colour};height:3000px}button{position:fixed;inset:0;width:100%;height:800px;background:none;border:0;font-size:300px}</style>
<nav>${Array.from({ length: MANY }, (_, k) => `<a href="/b${k}.html">${k}</a>`).join(" ")}</nav><button onclick="this.textContent=++window.n">0</button><script>window.n=0</script>`;
const frame = (i) => win.frames().find((f) => f.url().endsWith(`/b${i}.html`));
/** What the canvas shows of a page: whether it rests, and the colour of its picture. */
const at = async (i) => (await frame(i).frameElement()).evaluate(async (f) => {
  const img = [...document.querySelectorAll(".still")].find((s) => s.style.left === f.style.left && s.style.top === f.style.top);
  let colour = null;
  if (img?.naturalWidth) {
    const c = new OffscreenCanvas(img.naturalWidth, img.naturalHeight).getContext("2d");
    c.drawImage(img, 0, 0);
    colour = [...c.getImageData(Math.round(img.naturalWidth * 0.9), Math.round(img.naturalHeight * 0.9), 1, 1).data].slice(0, 3);
  }
  return { rests: f.getBoundingClientRect().bottom < 0, colour };
});
const resting = () => win.locator(".still:not(.gone)").count();
const spot = async (i) => { // of a page in the window, also while it rests
  const [left, top] = await (await frame(i).frameElement()).evaluate((f) => [f.style.left, f.style.top]);
  const r = await win.evaluate(([left, top]) => { const w = document.querySelector(".world").getBoundingClientRect(), z = document.querySelector(".world iframe").getBoundingClientRect().width / 1280; return [w.x + parseFloat(left) * z, w.y + parseFloat(top) * z, z]; }, [left, top]);
  return [r[0] + 640 * r[2], r[1] + 400 * r[2]];
};

before(async () => {
  mkdirSync(project);
  writeFileSync(path.join(project, "index.html"), page("all", "rgb(240, 240, 240)"));
  for (let i = 0; i < MANY; i++) writeFileSync(path.join(project, `b${i}.html`), page(i, "rgb(20, 120, 200)"));
  for (const args of [["init", "-q"], ["add", "-A"], ["-c", "user.name=a", "-c", "user.email=a@example.com", "commit", "-qm", "x"]]) execFileSync("git", args, { cwd: project });
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  win.setDefaultTimeout(8000);
  await win.waitForSelector("footer");
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
  await button("Open a folder").first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe[src]").first().waitFor();
  for (let i = 0; i < MANY; i++) {
    await win.fill("#address", `/b${i}.html`);
    await win.press("#address", "Enter");
  }
  await until(async () => (await win.locator("iframe[src]").count()) === MANY + 1, "all pages are there");
  await button("Show all pages").click();
  await until(async () => (await resting()) >= MANY - 1, "the small pages rest");
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("a page that rests looks the same, stays loaded, and is there again when the pointer comes", async () => {
  const [i, other] = [3, 7];
  await until(async () => (await at(i)).rests && (await at(other)).rests, "both rest");
  const { colour } = await at(i);
  assert.ok([20, 120, 200].every((c, k) => Math.abs(colour[k] - c) < 12), `${colour}`);
  await frame(i).evaluate(() => { window.n = 41; scrollTo(0, 500); });
  await win.mouse.move(...await spot(i));
  await win.mouse.move(...(await spot(i)).map((v) => v + 3));
  await until(async () => !(await at(i)).rests, "it is there itself");
  assert.equal((await at(other)).rests, true, "only that one");
  await win.mouse.down();
  await win.mouse.up();
  await until(() => frame(i).evaluate(() => window.n === 42 && scrollY === 500), "it had kept everything, and takes the click");
});

test("a file that changes is seen in the picture", async () => {
  await until(async () => (await at(9)).rests, "it rests");
  writeFileSync(path.join(project, "b9.html"), page(9, "rgb(200, 60, 30)"));
  await until(async () => { const { rests, colour } = await at(9); return rests && [200, 60, 30].every((c, k) => Math.abs(colour[k] - c) < 12); }, "the new picture");
});

test("whoever wants to choose something on a page has all of them, and shown larger they are themselves", async () => {
  await until(async () => (await resting()) >= MANY - 2, "they rest");
  await win.getByRole("button", { name: /^Choose an element/ }).first().click();
  await until(async () => (await resting()) === 0, "all pages are there");
  await win.keyboard.press("Escape");
  await until(async () => (await resting()) >= MANY - 2, "they rest again");
  await win.getByRole("button", { name: /^Zoom, / }).click();
  await win.getByRole("menuitem", { name: /^Zoom to 100%/ }).click();
  await until(async () => (await resting()) === 0, "and are there when they are large");
});
