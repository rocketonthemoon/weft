// Search and Images, in the whole window.
import assert from "node:assert/strict";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { deflateSync, crc32 } from "node:zlib";
import { _electron } from "playwright-core";
import { shut, windowOf } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-find-"));
const project = path.join(tmp, "harbor");
const full = (f) => path.join(project, f);
const read = (f) => readFileSync(full(f), "utf8");
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) }) : undefined);
let weft, win;

const until = async (fn, what) => {
  let last;
  for (let i = 0; i < 80; i++) {
    try { if ((last = await fn())) return last; } catch (e) { last = e; }
    await new Promise((r) => setTimeout(r, 100));
  }
  assert.fail(`${what} (last: ${last}; weft says: ${await win.locator(".problem").allTextContents()})`);
};
const button = (name, exact = true) => win.getByRole("button", { name, exact });
const page = async () => (await win.locator("iframe:not(.old)").first().elementHandle()).contentFrame();

/** A picture of one colour. */
function png(width, height, colour) {
  const part = (type, data) => {
    const b = Buffer.concat([Buffer.alloc(4), Buffer.from(type), data, Buffer.alloc(4)]);
    b.writeUInt32BE(data.length);
    b.writeUInt32BE(crc32(b.subarray(4, -4)), b.length - 4);
    return b;
  };
  const size = Buffer.alloc(13);
  size.writeUInt32BE(width);
  size.writeUInt32BE(height, 4);
  size.set([8, 2], 8);
  const row = Buffer.concat([Buffer.alloc(1), Buffer.concat(Array(width).fill(Buffer.from(colour)))]);
  return Buffer.concat([Buffer.from("\x89PNG\r\n\x1a\n", "latin1"), part("IHDR", size), part("IDAT", deflateSync(Buffer.concat(Array(height).fill(row)))), part("IEND", Buffer.alloc(0))]);
}

before(async () => {
  mkdirSync(full("img"), { recursive: true });
  writeFileSync(full("index.html"), `<!doctype html>\n<title>Harbor</title>\n<style>.logo { width: 90px; height: 24px; background: url(img/logo.svg) }</style>\n<div class="logo"></div>\n<h1>Split to Hvar</h1>\n<p>Ferry or fast ferry</p>\n<p hidden>Hidden ferry</p>\n<img src="img/hvar.png" alt="The harbor of Hvar">\n`);
  writeFileSync(full("app.js"), "const ferry = 'Ferry';\nconst ferryPrice = 12;\n");
  writeFileSync(full("img/hvar.png"), png(320, 180, [20, 110, 130]));
  writeFileSync(full("img/logo.svg"), `<svg xmlns="http://www.w3.org/2000/svg" width="96" height="24"><rect width="96" height="24" rx="6" fill="#0b655e"/><script>document.title = "ran"</script></svg>`);
  writeFileSync(full("img/old.png"), png(64, 64, [200, 120, 40]));
  writeFileSync(full("img/turned.jpg"), Buffer.from("/9j/4AAQSkZJRgABAQAAAQABAAD/4QAiRXhpZgAATU0AKgAAAAgAAQESAAMAAAABAAYAAAAAAAD/2wBDABsSFBcUERsXFhceHBsgKEIrKCUlKFE6PTBCYFVlZF9VXVtqeJmBanGQc1tdhbWGkJ6jq62rZ4C8ybqmx5moq6T/2wBDARweHigjKE4rK06kbl1upKSkpKSkpKSkpKSkpKSkpKSkpKSkpKSkpKSkpKSkpKSkpKSkpKSkpKSkpKSkpKSkpKT/wAARCABkAMgDASIAAhEBAxEB/8QAGAABAQEBAQAAAAAAAAAAAAAAAAIDBAX/xAAXEAEAAwAAAAAAAAAAAAAAAAAAAQMy/8QAGAEBAQEBAQAAAAAAAAAAAAAAAAUDAgb/xAAaEQEAAgMBAAAAAAAAAAAAAAAAAQMCMnEz/9oADAMBAAIRAxEAPwDyAFhmAAAA3qxCk1YhSHb6ZdlZq0jgAzdgAAAAAAAAAAAAAAAOYB6BDAAAAb1YhSasQpDt9Muys1aRwAZuwAAAAAAAAAAAAAAAHMA9AhgAAAN6sQpNWIUh2+mXZWatI4AM3YAAAAAAAAAAAAAAADmAegQwAAAG9WIUmrEKQ7fTLsrNWkcAGbsAAAAAAAAAAAAAAABzAPQIYAAADerEKTViFIdvpl2VmrSOADN2AAAAAAAAAAAAAAAA5gHoEMAAABvViFJqxCkO30y7KzVpHABm7AAAAAAAAAAAAAAAAcwD0CGAAAA3qxCgQ7fTLsrNWkcAGbsAAAAAAAAAAAAAAAB//9k=", "base64")); // 200 × 100, and says that it lies on its side
  writeFileSync(full("img/broken.png"), "not a picture");
  writeFileSync(path.join(tmp, "new.png"), png(200, 100, [180, 40, 60]));
  writeFileSync(path.join(tmp, "wrong.png"), "not a picture");
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  win.setDefaultTimeout(6000);
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
  await button("Open a folder").first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").waitFor();
  await until(async () => (await page()).evaluate(() => !!document.querySelector("img")?.naturalWidth), "the page is there");
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});
const field = () => win.getByLabel("Search in files and pages");
const says = (text) => win.getByRole("status").filter({ hasText: text }).waitFor();

test("one search finds the text on the pages and in the files", async () => {
  await weft.evaluate(({ Menu }) => {
    const find = (m) => m.items.flatMap((i) => (i.submenu ? find(i.submenu) ?? [] : [i])).find((i) => i.label === "Search in Files and Pages");
    find(Menu.getApplicationMenu()).click();
  });
  await until(() => field().evaluate((el) => el === document.activeElement), "the field has the focus");
  await win.keyboard.type("ferry");
  await says("8 results in 2 files and 1 page"); // 3 in app.js, 3 in index.html, 2 on the page: one is hidden there
  await shoot("search");
  await button("Match upper and lower case").click();
  await button("Whole words only").click();
  await says("4 results in 2 files and 1 page");
  await win.getByTitle("app.js, line 1").first().click();
  await win.locator(".view-line", { hasText: "ferryPrice" }).waitFor();
  await win.getByTitle("Show it on the page").click();
  await win.getByRole("complementary", { name: /design/i }).or(win.locator(".tag")).first().waitFor();
  await button("Whole words only").click();
  await button("Match upper and lower case").click();
  await field().fill("nowhere at all");
  await says("Nothing found.");
  await button("Regular expression").click();
  await field().fill("(a");
  await says("not a complete regular expression");
  await button("Regular expression").click();
});

test("replacing: one, all, and back", async () => {
  const [html, js] = [read("index.html"), read("app.js")];
  await field().fill("ferry");
  await button("Replace").click();
  await win.getByLabel("Replace with").fill("boat");
  await says("8 results");
  await shoot("replace");
  await win.getByTitle("app.js, line 2").hover();
  await button("Replace in line 2 of app.js").click();
  await until(() => read("app.js") === js.replace("ferryPrice", "boatPrice"), "one is replaced");
  await says("Replaced 1 in 1 file.");
  await says("7 results");
  await button("Undo").click();
  await until(() => read("app.js") === js, "it is as before");
  await says("8 results");
  // A page that was not there yet when weft looked is counted once it is.
  await (await page()).evaluate(() => { document.body.hidden = true; });
  await field().fill("ferr");
  await says("6 results");
  await (await page()).evaluate(() => location.reload());
  await says("8 results");
  await field().fill("ferry");
  await says("8 results");
  // Not over text that is only in the editor.
  await win.getByTitle("app.js, line 1").first().click();
  await win.locator(".view-lines").click();
  await win.keyboard.type("x");
  await button("Replace 6 in 2 files").click();
  await win.getByText("Save app.js first.").waitFor();
  assert.equal(read("index.html"), html);
  await win.locator(".view-lines").click();
  await win.keyboard.press("ControlOrMeta+z");
  await until(async () => !(await win.getByText("Not saved", { exact: true }).count()), "nothing is typed");
  await button("Replace 6 in 2 files").click();
  await says("Replaced 6 in 2 files.");
  assert.equal(read("index.html"), html.replace(/ferry/gi, "boat"));
  await until(async () => (await page()).evaluate(() => document.querySelector("p").textContent === "boat or fast boat"), "the page shows it");
  await win.locator(".view-line", { hasText: "boatPrice" }).waitFor(); // and the open file
  await button("Undo").click();
  await until(() => read("index.html") === html && read("app.js") === js, "all is as before");
  // Nothing to put in their place: it is said that they go away.
  await win.getByLabel("Replace with").fill("");
  await button("Delete 6 in 2 files").waitFor();
  assert.ok((await win.locator(".results del").count()) >= 6);
});

test("the pictures of the project, where they are used, and another one in their place", async () => {
  await button("Images").click();
  await button("hvar.png 320 × 180").click();
  await button("index.html line 8").waitFor();
  await win.getByRole("region", { name: "hvar.png" }).getByRole("button", { name: "/", exact: true }).waitFor();
  await shoot("images");
  const before = readFileSync(full("img/hvar.png"));
  await win.getByLabel("Another picture").setInputFiles(path.join(tmp, "wrong.png"));
  await win.getByText("has to be PNG too").waitFor();
  assert.deepEqual(readFileSync(full("img/hvar.png")), before);
  await win.getByLabel("Another picture").setInputFiles(path.join(tmp, "new.png"));
  await says("It has another picture now.");
  const shown = (w) => until(async () => (await page()).evaluate(() => document.querySelector("img")?.naturalWidth).then((x) => x === w), `the page shows the one that is ${w} wide`);
  await shown(200);
  // The page loads again, and the list stays where it is meanwhile: else a click hits another row.
  await win.evaluate(() => { window.short = 0; const look = () => { if (!document.querySelector("aside .use .codicon-browser")) window.short++; if (window.short >= 0) requestAnimationFrame(look); }; look(); });
  await button("Undo").click();
  await shown(320);
  await win.getByText("It has another picture now.").waitFor({ state: "detached" });
  await win.waitForTimeout(500);
  assert.equal(await win.evaluate(() => { const n = window.short; window.short = NaN; return n; }), 0);
  assert.deepEqual(readFileSync(full("img/hvar.png")), before);

  await button("old.png 64 × 64").click();
  await win.getByText("No file matches this exact name, and no page on the canvas shows it.").waitFor();
  await button("logo.svg 96 × 24").click();
  await win.getByRole("region", { name: "logo.svg" }).getByRole("button", { name: "/", exact: true }).click(); // a background
  assert.notEqual(await win.title(), "ran");
  await button("Ask agent").click();
  await win.getByText("logo.svg").last().waitFor();
});

test("the list shows small pictures: upright, new ones when a file changes, and what can't be shown", async () => {
  const small = (name) => win.locator(".folder .row", { hasText: name }).locator("img").evaluate(async (i) => {
    if (!i.naturalWidth) return null;
    const c = new OffscreenCanvas(i.naturalWidth, i.naturalHeight).getContext("2d");
    c.drawImage(i, 0, 0);
    return { size: [i.naturalWidth, i.naturalHeight], small: i.src.startsWith("blob:"), top: [...c.getImageData(i.naturalWidth / 2, 3, 1, 1).data], middle: [...c.getImageData(i.naturalWidth / 2, i.naturalHeight / 2, 1, 1).data] };
  });
  const near = (a, b) => b.every((x, i) => Math.abs(a[i] - x) < 25);
  await button("turned.jpg 100 × 200").waitFor();
  const turned = await small("turned.jpg");
  assert.deepEqual([turned.size, turned.small], [[42, 84], true]);
  assert.ok(near(turned.top, [30, 30, 200]) && near(turned.middle, [200, 30, 30]), JSON.stringify(turned));
  assert.equal((await small("old.png")).small, false, "one that is small already is shown itself");
  assert.equal(await small("broken.png"), null);
  assert.ok(near((await small("hvar.png")).middle, [20, 110, 130]));
  const before = readFileSync(full("img/hvar.png"));
  writeFileSync(full("img/hvar.png"), png(300, 150, [180, 40, 60]));
  await button("Run").first().waitFor();
  await button("Search").click();
  await button("Images").click();
  await button("hvar.png 300 × 150").waitFor();
  assert.ok(near((await small("hvar.png")).middle, [180, 40, 60]), "the new one");
  writeFileSync(full("img/hvar.png"), before);
});

test("new pictures never replace one that is there", async () => {
  const chooser = win.waitForEvent("filechooser");
  await button("Add images").click();
  await (await chooser).setFiles({ name: "hvar.png", mimeType: "image/png", buffer: png(10, 10, [1, 2, 3]) });
  await button("hvar-2.png 10 × 10").waitFor();
  assert.ok(readFileSync(full("img/hvar.png")).length !== readFileSync(full("img/hvar-2.png")).length);
});

test("a folder with thousands of files: the keys, a new name and deleting work at every place", async () => {
  const name = (i) => `part-${String(i).padStart(4, "0")}.txt`;
  mkdirSync(full("lots"));
  for (let i = 0; i < 1200; i++) writeFileSync(full(`lots/${name(i)}`), `buoy ${i}\n${i < 400 ? "a red buoy\n" : ""}`);
  await button("Files").click();
  const row = (n) => win.getByRole("treeitem", { name: n, exact: true });
  await row("lots").click();
  await row(name(3)).waitFor();
  const there = await win.getByRole("treeitem").count();
  assert.ok(there < 200, `${there} rows are there`);
  const pane = win.locator("aside").first();
  const height = () => pane.evaluate((a) => a.scrollHeight);
  assert.ok((await height()) > 1200 * 26);
  assert.equal(await row(name(3)).getAttribute("aria-posinset"), "4");
  assert.equal(await row(name(3)).getAttribute("aria-setsize"), "1200");

  // Down, further than what was there at first. Each row that has the focus can be seen.
  const now = () => win.evaluate(() => document.activeElement?.getAttribute("data-file"));
  const seen = () => win.evaluate(() => { const [r, a] = [document.activeElement.getBoundingClientRect(), document.querySelector("aside").getBoundingClientRect()]; return r.top >= a.top - 1 && r.bottom <= a.bottom + 1; });
  await row(name(0)).focus();
  for (let i = 1; i <= 90; i++) await win.keyboard.press("ArrowDown");
  assert.equal(await now(), `lots/${name(90)}`);
  assert.ok(await seen());
  // The wheel goes far away; the row keeps the focus, and the keys go on from there.
  await pane.evaluate((a) => (a.scrollTop = 905 * 26));
  await row(name(905)).waitFor();
  assert.equal(await now(), `lots/${name(90)}`);
  await win.keyboard.press("ArrowDown");
  assert.equal(await now(), `lots/${name(91)}`);
  assert.ok(await seen());
  // To the folder and back, and the last one.
  await win.keyboard.press("ArrowLeft");
  assert.equal(await now(), "lots");
  assert.ok(await seen());
  await pane.evaluate((a) => (a.scrollTop = a.scrollHeight));
  await row(name(1199)).waitFor();
  const last = await win.getByRole("treeitem").last().boundingBox();
  const end = await pane.evaluate((a) => a.scrollHeight - a.scrollTop - a.clientHeight);
  assert.ok(end < 2 && last.height === 26);

  // Another name takes it far away: it has the focus there.
  await row(name(1199)).focus();
  await win.keyboard.press("F2");
  const field = win.getByRole("textbox", { name: "New name of" });
  await field.fill("a-first.txt");
  await win.keyboard.press("Enter");
  await until(async () => (await now()) === "lots/a-first.txt", "it has the focus under its new name");
  assert.ok(await seen());
  await win.keyboard.press("Delete");
  await win.getByRole("dialog").getByRole("button", { name: "Delete", exact: true }).click();
  await until(async () => (await now()) === `lots/${name(0)}`, "the next one has the focus");
  assert.ok(!existsSync(full("lots/a-first.txt")));
  await row("lots").click();
  await row(name(3)).waitFor({ state: "detached" });
  assert.ok((await height()) < 3000);
});

test("the files don't wait for a page that is busy, and one that is new is found at once", async () => {
  await button("Search").first().click();
  await field().fill("ferry");
  await says("and 1 page");
  await (await page()).evaluate(() => { setTimeout(() => { for (const from = Date.now(); Date.now() - from < 5000;); }, 0); });
  writeFileSync(full("new.txt"), "a grey seal\n");
  const from = Date.now();
  await field().fill("grey seal");
  await says("1 result in 1 file");
  assert.ok(Date.now() - from < 2500, `it took ${Date.now() - from} ms`);
  rmSync(full("new.txt"));
  await until(() => page().then((p) => p.evaluate(() => true)), "the page answers again");
  await field().fill("ferry");
  await says("and 1 page");
  await button("Files").click();
});

test("hundreds of results: all can be reached, and each one replaced", async (t) => {
  await button("Search").first().click();
  if (!await win.getByLabel("Replace with").count()) await button("Replace").click();
  await win.getByLabel("Search in files and pages").fill("red buoy");
  await win.getByText("400 results in 400 files").waitFor();
  const rows = win.locator(".results .row");
  assert.ok((await rows.count()) < 200);
  const pane = win.locator("aside").first();
  const hit = (i) => win.locator(`.results .hit[title="lots/part-${String(i).padStart(4, "0")}.txt, line 2"]`);
  await hit(1).waitFor();
  await pane.evaluate((a) => (a.scrollTop = 300 * 52 + 100));
  await hit(301).waitFor();
  assert.equal(await hit(1).count(), 0);
  await hit(301).hover();
  await win.getByLabel("Replace with").fill("green buoy");
  await pane.evaluate((a) => (a.scrollTop = 300 * 52 + 100));
  await hit(301).hover();
  await button("Replace in line 2 of lots/part-0301.txt").click();
  await until(() => read("lots/part-0301.txt") === "buoy 301\na green buoy\n", "it is replaced");
  assert.equal(read("lots/part-0300.txt"), "buoy 300\na red buoy\n");
  await win.getByText("399 results in 399 files").waitFor();
  await button("Undo").click();
  await until(() => read("lots/part-0301.txt") === "buoy 301\na red buoy\n", "it is back");
  await button("Replace 400 in 400 files").click();
  // How long this takes depends on the disk. It has to go on, and to reach all of them.
  const began = Date.now();
  const done = () => Array.from({ length: 400 }, (_, i) => read(`lots/part-${String(i).padStart(4, "0")}.txt`) === `buoy ${i}\na green buoy\n`).filter(Boolean).length;
  for (let last = 0, n = 0, since = Date.now(); (n = done()) < 400; last = n) {
    if (n > last) since = Date.now();
    const says = Date.now() - since > 15_000 && [...await win.locator(".problem, .toast").allInnerTexts(), await win.locator("aside .pad").innerText(), `can be pressed: ${await win.locator("aside .all").isEnabled()}`].join(" | ");
    assert.ok(!says, `it stopped at ${n} of 400: ${says}`);
    await new Promise((r) => setTimeout(r, 200));
  }
  t.diagnostic(`400 files replaced in ${Date.now() - began} ms`);
  await win.getByText("Nothing found.").waitFor();
});
