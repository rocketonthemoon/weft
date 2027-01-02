// Designs: artboards that the person draws freely, saved as a .weft file of the project.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { ownAgent, pickModel, settled, shut, withRightPane, windowOf } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-drawing-"));
const project = path.join(tmp, "harbor");
const file = path.join(project, "design.weft");
const fake = path.join(tmp, `fake-agent${process.platform === "win32" ? ".exe" : ""}`);
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) }) : undefined);
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64");
let weft, win;

const until = async (fn, what) => {
  let last;
  for (let i = 0; i < 80; i++) {
    try { if ((last = await fn())) return last; } catch (e) { last = e.message; }
    await new Promise((r) => setTimeout(r, 100));
  }
  assert.fail(`${what} (last: ${JSON.stringify(last)}; bars: ${await win.locator(".bars").allTextContents()}; file:\n${readFileSync(file, "utf8")})`);
};
const button = (name) => win.getByRole("button", { name, exact: true });
const field = (name) => win.locator(".panel").getByLabel(name, { exact: true });
const text = () => readFileSync(file, "utf8");
const saved = (re, what) => until(() => re.test(text()), what);
const design = () => win.frames().find((f) => f.url() === "about:srcdoc");
/** A place on an artboard, in pixels of the design. */
const spot = async (x, y, board = 0) => {
  const b = await design().locator("[data-board]").nth(board).boundingBox();
  const z = await design().evaluate(() => new DOMMatrix(getComputedStyle(document.body).transform).a);
  return [b.x + x * z, b.y + y * z];
};
const drag = async (from, to, held) => {
  await win.mouse.move(...from);
  await win.mouse.down();
  if (held) await win.keyboard.down(held);
  await win.mouse.move((from[0] + to[0]) / 2, (from[1] + to[1]) / 2, { steps: 4 });
  await win.mouse.move(...to, { steps: 4 });
  await win.mouse.up();
  if (held) await win.keyboard.up(held);
};
const draw = async (key, x, y, w, h, board = 0) => {
  await win.keyboard.press(key);
  await drag(await spot(x, y, board), await spot(x + w, y + h, board));
};
const click = async (x, y, opts) => win.mouse.click(...(await spot(x, y)), opts);

before(async () => {
  execFileSync("go", ["build", "-o", fake, "./internal/agent/fakeagent/fake-agent"], { cwd: path.join(shellDir, "..") });
  mkdirSync(project, { recursive: true });
  writeFileSync(path.join(project, "notes.txt"), "a harbor");
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  win.setDefaultTimeout(8000);
  await win.addInitScript(() => { window.WebSocket = class extends WebSocket { constructor(...a) { super(...a); window.link = this; } }; });
  await withRightPane(win);
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("a new design starts from the home screen, and is a file of the project", async () => {
  await shoot("home");
  await button("New design").click();
  await win.getByRole("region", { name: "Design design.weft" }).waitFor();
  await saved(/data-board="Artboard 1"/, "the file has an artboard");
  await until(() => design()?.locator("[data-board]").count(), "the artboard is on the canvas");
  await settled(win);
  await win.keyboard.press("Enter"); // the button that made it does not have the keyboard any more
  await win.waitForTimeout(400);
  assert.equal(existsSync(path.join(project, "design-2.weft")), false);
});

test("shapes and text are drawn, and saved by themselves", async () => {
  await draw("r", 100, 100, 300, 200);
  await saved(/<div style="position: absolute; left: \d+px; top: \d+px; width: \d+px; height: \d+px; background: #d4d4d8;">/, "the rectangle is in the file");
  for (const [name, n] of [["X", 100], ["Y", 100], ["W", 300], ["H", 200]]) {
    await field(name).fill(String(n));
    await field(name).press("Enter");
  }
  await saved(/left: 100px; top: 100px; width: 300px; height: 200px/, "the numbers are in the file");
  await win.keyboard.press("t");
  await click(500, 120);
  await win.getByRole("textbox", { name: "Text", exact: true }).fill("Boats for\nthe island");
  await shoot("typing");
  await win.keyboard.press("Escape");
  await saved(/pre-wrap;">Boats for\nthe island<\/div>/, "the words are in the file");
  await field("Size").fill("48");
  await field("Size").press("Enter");
  await saved(/font-size: 48px/, "the size is in the file");
  await field("Colour, as #RRGGBB").fill("#0b655e");
  await field("Colour, as #RRGGBB").press("Enter");
  await saved(/[ "]color: (#0b655e|rgb\(11, 101, 94\))/, "the colour is in the file");
  await shoot("drawn");
  await win.getByRole("status").getByText("Saved", { exact: true }).waitFor();
});

test("things are moved, resized, copied and deleted, and each step can be undone", async () => {
  await click(700, 700);
  await click(200, 180);
  assert.equal(await field("X").inputValue(), "100");
  await drag(await spot(200, 180), await spot(200, 480));
  await until(async () => +(await field("Y").inputValue()) > 380, "it moved down");
  await win.keyboard.press("Control+z");
  await until(async () => (await field("Y").inputValue()) === "100", "it is back");
  await win.keyboard.press("Control+Shift+z");
  await until(async () => +(await field("Y").inputValue()) > 380, "it moved again");
  await win.keyboard.press("Control+z");
  await until(async () => (await field("Y").inputValue()) === "100", "it is back");
  await drag(await spot(400, 300), await spot(470, 380));
  await until(async () => +(await field("W").inputValue()) > 350 && +(await field("H").inputValue()) > 250, "it is larger");
  await win.keyboard.press("Control+z");
  await until(async () => (await field("W").inputValue()) === "300", "it has its old size");
  await win.keyboard.press("Shift+ArrowRight");
  await until(async () => (await field("X").inputValue()) === "110", "the keys move it");
  await win.keyboard.press("Control+z");
  await win.keyboard.press("Control+d");
  await until(async () => (await design().locator("[data-board] > div").count()) === 3, "there is a copy");
  await win.keyboard.press("Delete");
  await until(async () => (await design().locator("[data-board] > div").count()) === 2, "the copy is gone");
  await saved(/left: 100px; top: 100px; width: 300px; height: 200px/, "the first one is as it was");
});

test("a frame can keep its parts in a row", async () => {
  await draw("f", 100, 500, 700, 200);
  for (const x of [130, 330, 580]) await draw("r", x, 540, 120, 100);
  await click(780, 520);
  await win.locator(".several").getByRole("button", { name: "Row", exact: true }).click();
  await saved(/data-frame="" style="[^"]*display: flex; flex-direction: row;/, "the frame is a row");
  assert.equal(await design().locator("[data-frame] > div").count(), 3);
  const place = () => design().locator("[data-frame] > div").evaluateAll((l) => l.map((e) => [e.getBoundingClientRect().x, getComputedStyle(e).position]));
  const row = await place();
  assert.ok(row[0][0] < row[1][0] && row[1][0] < row[2][0], "their order stays");
  assert.ok(row.every(([, p]) => p !== "absolute"), "they stand in the row");
  await field("Gap").fill("40");
  await field("Gap").press("Enter");
  await saved(/gap: 40px/, "the gap is in the file");
  await shoot("row");
  await win.locator(".several").getByRole("button", { name: "Free", exact: true }).click();
  await until(async () => (await place()).every(([, p]) => p === "absolute"), "they are free again");
});

test("the tools draw over what is chosen, and all shows in every size until the person moves the canvas", async () => {
  // The frame is chosen, and the new one starts at its corner: that is no grip now.
  await click(780, 520);
  const width = await field("W").inputValue();
  await win.keyboard.press("r");
  await drag(await spot(101, 501), await spot(161, 531), "Control"); // Ctrl: it does not snap
  assert.equal(await field("W").inputValue(), "60");
  assert.equal(await design().locator("[data-frame] > div").count(), 4, "it stands in the frame");
  await win.keyboard.press("Control+z");
  await click(780, 520);
  assert.equal(await field("W").inputValue(), width);
  // From an empty place of a chosen artboard: a box that chooses, and the artboard stays.
  await click(1300, 850);
  await drag(await spot(1300, 850), await spot(1000, 750));
  await click(1300, 850);
  assert.equal(await field("X").inputValue(), "0");
  await button("Show all artboards").click();
  const wide = async () => Math.round((await design().locator("[data-board]").first().boundingBox()).width);
  const before = await wide();
  const inView = async () => { const [b, v] = [await design().locator("[data-board]").first().boundingBox(), await win.locator(".drawing").boundingBox()]; return b.y >= v.y && b.y + b.height <= v.y + v.height - 56; };
  await button("Terminal").click();
  await until(inView, "all of it shows above the terminal and the tools");
  await button("Terminal").click();
  await until(async () => (await wide()) === before, "it is as large as before");
  await win.locator(".bar .percent").click();
  await win.getByRole("menuitem", { name: "Zoom to 100%" }).click();
  const mine = await win.locator(".bar .percent").textContent();
  await button("Show the code of the design").click();
  await win.locator(".monaco-editor").first().waitFor();
  await win.getByRole("tab", { name: "Canvas" }).click();
  assert.equal(await win.locator(".bar .percent").textContent(), mine, "the person zoomed, so it stays");
  await button("Show all artboards").click();
});

test("layers have names, and the one that is chosen there is chosen on the canvas", async () => {
  const tree = win.getByRole("tree", { name: "Layers" });
  await tree.getByRole("treeitem", { name: "Boats for the island" }).click();
  await until(async () => (await field("Size").inputValue()) === "48", "the text is chosen");
  await tree.getByRole("treeitem", { name: "Boats for the island" }).dblclick();
  await win.getByLabel("Name of the layer").fill("Headline");
  await win.keyboard.press("Enter");
  await saved(/data-name="Headline"/, "the name is in the file");
  await tree.getByRole("treeitem", { name: "Headline" }).waitFor();
});

test("a picture that is dropped goes into the project, and its name into the design", async () => {
  const at = await spot(900, 200);
  await win.evaluate(([x, y, data]) => {
    const t = new DataTransfer();
    t.items.add(new File([Uint8Array.from(atob(data), (c) => c.charCodeAt(0))], "a boat.png", { type: "image/png" }));
    document.querySelector(".drawing").dispatchEvent(new DragEvent("drop", { dataTransfer: t, clientX: x, clientY: y, bubbles: true, cancelable: true }));
  }, [...at, PNG.toString("base64")]);
  await saved(/<img alt="" src="images\/a-boat.png"/, "the design names the file");
  assert.deepEqual(readFileSync(path.join(project, "images", "a-boat.png")), PNG);
  assert.ok(!text().includes("blob:"));
});

test("what an agent or another editor writes shows at once, and nothing in it runs", async () => {
  await win.getByRole("status").getByText("Saved", { exact: true }).waitFor();
  const now = text().replace("</body>", `  <section data-board="Phone" style="left: 1600px; top: 0px; width: 390px; height: 844px;">
    <h1 onclick="parent.hit = 1" style="color: var(--sea);">Ferry</h1><img src="images/a-boat.png" width="50" height="50" onload="parent.hit = 1"><script>parent.hit = 1; document.title = "ran"</script><iframe src="https://example.com/"></iframe>
  </section>\n</body>`).replace("<style>", "<style>\n  :root { --sea: #0a5c7a; }");
  writeFileSync(file, now);
  await until(async () => (await design().locator("[data-board]").count()) === 2, "the second artboard is there");
  await win.getByText("weft does not show <script>, <iframe> in a design.").waitFor();
  await until(() => design().locator("[data-board=Phone] img").evaluate((i) => i.naturalWidth === 1), "its picture is there");
  assert.equal(await win.evaluate(() => window.hit), undefined);
  assert.equal(text(), now, "looking at it changes nothing");
  await win.getByRole("button", { name: "Show all artboards" }).click();
  await shoot("two");
  const tree = win.getByRole("tree", { name: "Layers" });
  await tree.getByRole("treeitem", { name: "Ferry" }).click();
  await win.locator(".panel .own button", { hasText: "sea" }).click();
  await saved(/color: var\(--sea\)/, "a colour of the design keeps its name");
});

test("a film plays and a font of the project is used, and the file keeps their names", async () => {
  mkdirSync(path.join(project, "media"), { recursive: true });
  writeFileSync(path.join(project, "media", "film.webm"), Buffer.from("GkXfo59ChoEBQveBAULygQRC84EIQoKEd2VibUKHgQJChYECGFOAZwEAAAAAAALKEU2bdLpNu4tTq4QVSalmU6yBoU27i1OrhBZUrmtTrIHYTbuMU6uEElTDZ1OsggEeTbuMU6uEHFO7a1OsggK07AEAAAAAAABZAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAVSalmsirXsYMPQkBNgI1MYXZmNjAuMTYuMTAwV0GNTGF2ZjYwLjE2LjEwMESJiECfQAAAAAAAFlSua8GuAQAAAAAAADjXgQFzxYiD0q44XmhKapyBACK1nIN1bmSIgQCGhVZfVlA4g4EBI+ODhAvrwgDgibCBELqBEJqBAhJUw2f8c3OgY8CAZ8iaRaOHRU5DT0RFUkSHjUxhdmY2MC4xNi4xMDBzc9ZjwItjxYiD0q44XmhKamfIoUWjh0VOQ09ERVJEh5RMYXZjNjAuMzEuMTAyIGxpYnZweGfIoUWjiERVUkFUSU9ORIeTMDA6MDA6MDIuMDAwMDAwMDAwAB9DtnVBD+eBAKO7gQAAgLACAJ0BKhAAEAAARwiFhYiFhIgCAgJ1qgP4Agz9+wD++2iX/z0zXmD/Jz/9uR/tyP9uR/+2wgCjlYEAyACxAQABEBAAGAAYWC/0AAgAAKOVgQGQALEBAAEQEAAYABhYL/QACAAAo5WBAlgAsQEAARAQABgAGFgv9AAIAACjlYEDIACxAQABEBAAGAAYWC/0AAgAAKOVgQPoALEBAAEQEAAYABhYL/QACAAAo5WBBLAAsQEAARAQABgAGFgv9AAIAACjlYEFeACxAQABEBAUYABhYL/QACAAAKOVgQZAALEBAAEQEAAYABhYL/QACAAAo5WBBwgAsQEAARAQABgAGFgv9AAIAAAcU7trkbuPs4EAt4r3gQHxggGf8IED", "base64"));
  copyFileSync(path.join(shellDir, "../node_modules/monaco-editor/esm/vs/base/browser/ui/codicons/codicon/codicon.ttf"), path.join(project, "media", "mine.ttf"));
  const before = text();
  const now = before.replace("<style>", `<style>\n  @font-face { font-family: Mine; src: url("media/mine.ttf"); }`).replace("</section>\n</body>", `<p style="font-family: Mine">One<br>two</p><video autoplay muted loop poster="images/a-boat.png"><source src="media/film.webm" type="video/webm"></video></section>\n</body>`);
  assert.notEqual(now, before);
  writeFileSync(file, now);
  await until(() => design().locator("video").evaluate((v) => v.currentTime > 0.2 && !v.paused && v.poster.startsWith("blob:")), "the film plays");
  await until(() => design().locator("body").evaluate((b) => [...b.ownerDocument.fonts].some((f) => f.family === "Mine" && f.status === "loaded")), "the font is there");
  await win.getByRole("tree", { name: "Layers" }).getByRole("treeitem", { name: "One two", exact: true }).waitFor();
  assert.equal(text(), now, "looking at it changes nothing");
  writeFileSync(file, before);
  await until(async () => !(await design().locator("video").count()), "it is as before");
});

test("the code of it is the same text, and the app comes back", async () => {
  await button("Show the code of the design").click();
  await win.locator(".monaco-editor").getByText("data-board").first().waitFor();
  await win.getByRole("tab", { name: "Canvas" }).click();
  await field("Size").fill("30");
  await field("Size").press("Enter");
  await button("Close").click(); // before it was saved by itself
  await saved(/font-size: 30px/, "it is saved on the way out");
  await win.getByRole("region", { name: "Design design.weft" }).waitFor({ state: "detached" });
  await win.locator("aside").getByRole("button", { name: "design", exact: true }).click();
  await until(async () => (await design()?.locator("[data-board]").count()) === 2, "the design is there again");
});

test("words that are being typed are safe when the file changes elsewhere", async () => {
  const before = text();
  const tree = win.getByRole("tree", { name: "Layers" });
  await win.keyboard.press("t");
  await click(700, 760);
  const words = win.getByRole("textbox", { name: "Text", exact: true });
  await words.waitFor();
  // Nothing is typed yet, so the other change comes in, and the field stays.
  writeFileSync(file, before.replace("Ferry", "Evening ferry"));
  await tree.getByRole("treeitem", { name: "Evening ferry" }).waitFor();
  await win.keyboard.type("Fares and");
  writeFileSync(file, before.replace("Ferry", "Late ferry"));
  const bar = win.locator(".drawing [role=alert]");
  await bar.getByText("changed outside").waitFor();
  await win.keyboard.type(" times");
  assert.equal(await words.inputValue(), "Fares and times");
  assert.match(text(), /Late ferry/);
  await bar.getByRole("button", { name: "Keep mine" }).click();
  await saved(/>Fares and times<\/div>/, "the words are in the file");
  await win.keyboard.press("Control+z");
  await saved(/^(?![^]*Fares)[^]*Evening ferry/, "all the words are one step");
});

test("a drag is safe when the file changes elsewhere", async () => {
  const now = text();
  const [a, b] = [await spot(200, 180), await spot(200, 480)];
  await win.mouse.move(...a);
  await win.mouse.down();
  await win.mouse.move(a[0], a[1] + 40, { steps: 4 });
  writeFileSync(file, now.replace("Evening ferry", "Ferry"));
  const bar = win.locator(".drawing [role=alert]");
  await bar.getByText("changed outside").waitFor();
  await win.mouse.move(...b, { steps: 4 });
  await win.mouse.up();
  assert.ok(+(await field("Y").inputValue()) > 380);
  await bar.getByRole("button", { name: "Take the other one" }).click();
  await until(async () => (await field("Y").inputValue()) === "100", "the other one shows");
  assert.equal(text(), now.replace("Evening ferry", "Ferry"));
  await win.keyboard.press("Escape");
  // Esc breaks a drag off.
  await win.mouse.move(...a);
  await win.mouse.down();
  await win.mouse.move(...b, { steps: 4 });
  await win.keyboard.press("Escape");
  await win.mouse.up();
  await until(async () => (await field("Y").inputValue()) === "100", "it is back");
});

test("a design that git could not merge, or whose code is not finished, can't be changed on the canvas", async () => {
  const good = text();
  const bar = win.locator(".drawing [role=alert]");
  for (const [bad, says] of [
    [good.replace(/^( *<h1.*)$/m, "<<<<<<< HEAD\n$1\n=======\n<h1>Theirs</h1>\n>>>>>>> other"), /Solve the conflict in the code first/],
    [good.replace("</section>", "<script>a()</section>"), /<script> is not closed, line \d+/],
    [good.replace("</style>", ""), /<style> is not closed/],
    [good.replace("</section>", "<!-- later</section>"), /A comment is not closed/],
  ]) {
    assert.notEqual(bad, good);
    writeFileSync(file, bad);
    await bar.getByText(says).waitFor();
    const headline = win.getByRole("tree", { name: "Layers" }).getByRole("treeitem", { name: "Headline" });
    if (await headline.count()) {
      await headline.click();
      await drag(await spot(200, 180), await spot(300, 400));
      for (const k of ["ArrowRight", "Delete", "Control+d", "r"]) await win.keyboard.press(k);
    }
    await win.waitForTimeout(1300);
    assert.equal(text(), bad, "nothing is written");
  }
  await shoot("locked");
  await bar.getByRole("button", { name: "Show the code" }).click();
  await win.locator(".monaco-editor").first().waitFor();
  await win.getByRole("tab", { name: "Canvas" }).click();
  writeFileSync(file, good);
  await bar.waitFor({ state: "detached" });
});

test("what nobody touched stays in the file as it was", async () => {
  const good = text();
  const rough = `<!DOCTYPE html>\n<!-- one -->\n<html lang=en>\n<head><meta charset=utf-8><style>[data-board] { position: absolute; background: #fff }</style></head>\n<!-- two -->\n<body class='page'>
  <!-- three -->
  <section data-board='Rough' style='left: 0; top: 0; width: 800px; height: 600px'>
    <div style="position:absolute; left:20px; top:20px; width:90px; height:90px; background:url('images/a-boat.png')"></div>
    <ul><li>one<li>two</ul><script>if (a < b) go("&")</script><input disabled><svg viewBox="0 0 9 9"><path d='M0 0h9'/></svg>
    <P data-name=Words style="position:absolute; left:200px; top:20px">Fish &amp; chips&nbsp;&copy;</P>
    <div data-name="Box" style="position: absolute; left: 400px; top: 20px; width: 80px; height: 80px; border: 1px solid teal; background: #E0F2F1; font: 600 14px/1.5 Georgia; color: var(--none, RED)"></div>
  </section>
</body>\n<!-- four -->\n</html>\n`;
  writeFileSync(file, rough);
  const tree = win.getByRole("tree", { name: "Layers" });
  await tree.getByRole("treeitem", { name: "Box" }).click();
  await field("X").fill("410");
  await field("X").press("Enter");
  await saved(/left: 410px/, "it moved");
  assert.equal(text().replace("left: 410px; top: 20px; width: 80px; height: 80px; border: 1px solid teal; background: #E0F2F1; font: 600 14px/1.5 Georgia; color: var(--none, RED)", "left: 400px; top: 20px; width: 80px; height: 80px; border: 1px solid teal; background: #E0F2F1; font: 600 14px/1.5 Georgia; color: var(--none, RED)"), rough);
  // The picture still has its name, with the element itself changed.
  await until(() => design().evaluate(() => /blob:/.test(document.querySelector("[data-board] > div").style.backgroundImage)), "the picture shows");
  await tree.getByRole("treeitem", { name: "Rectangle" }).click();
  await field("X").fill("30");
  await field("X").press("Enter");
  await saved(/"position:absolute; left:30px; top:20px; width:90px; height:90px; background:url\('images\/a-boat.png'\)"/, "it keeps its picture");
  await tree.getByRole("treeitem", { name: "Box" }).click();
  await field("Fill, as #RRGGBB").fill("#abcdef");
  await field("Fill, as #RRGGBB").press("Enter");
  await field("Thickness").fill("3");
  await field("Thickness").press("Enter");
  await saved(/height: 80px; border: 3px solid teal; background: #abcdef; font: 600 14px\/1.5 Georgia; color: var\(--none, RED\)"/, "only what changed is new");
  await win.getByRole("status").getByText("Saved", { exact: true }).waitFor();
  writeFileSync(file, good);
  await tree.getByRole("treeitem", { name: "Headline" }).waitFor();
});

test("many layers at once are moved, copied and given a size, each as it should", async () => {
  const good = text();
  const N = 600;
  const many = Array.from({ length: N }, (_, i) => `    <div data-name="L${i}" style="position: absolute; left: ${(i % 30) * 20}px; top: ${Math.floor(i / 30) * 20}px; width: 10px; height: 10px; background: #cccccc;">${i ? "" : "<b style=\"position: absolute;\"></b>"}</div>`).join("\n");
  writeFileSync(file, good.replace(/<body>[^]*<\/body>/, `<body>\n  <section data-board="Many" style="position: absolute; left: 0px; top: 0px; width: 800px; height: 600px; background: #ffffff;">\n${many}\n  </section>\n</body>`));
  await win.getByRole("tree", { name: "Layers" }).getByRole("treeitem", { name: `L${N - 1}`, exact: true }).waitFor();
  assert.ok((await win.getByRole("treeitem").count()) < 100, "only the layers in sight are in the list");
  await click(25, 5);
  const all = () => design().evaluate(() => [...document.querySelectorAll("[data-board] > div")].map((e) => [parseFloat(e.style.left), parseFloat(e.style.top), parseFloat(e.style.width)].join(" ")));
  const want = (dx, dy, w = 10) => Array.from({ length: N }, (_, i) => `${(i % 30) * 20 + dx} ${Math.floor(i / 30) * 20 + dy} ${w}`);
  const is = (list, what) => until(async () => JSON.stringify(await all()) === JSON.stringify(list), what);
  await is(want(0, 0), "they are there");
  await win.keyboard.press("Control+a");
  await win.getByRole("heading", { name: `${N} layers` }).waitFor();
  await win.keyboard.press("ArrowRight");
  await is(want(1, 0), "the arrow moves each of them");
  await win.keyboard.press("Control+z");
  await is(want(0, 0), "one step takes it back");
  await win.getByRole("heading", { name: `${N} layers` }).waitFor(); // they are still chosen
  await field("W").fill("12");
  await field("W").press("Enter");
  await is(want(0, 0, 12), "each has the size");
  await until(async () => (await field("W").inputValue()) === "12", "the panel says so");
  await win.keyboard.press("Control+z");
  await is(want(0, 0), "and its old one again");
  await win.keyboard.press("Control+d");
  await until(async () => (await all()).length === 2 * N, "each has a copy");
  assert.deepEqual((await all()).filter((_, i) => i % 2), want(16, 16), "beside it");
  await win.keyboard.press("Delete");
  await is(want(0, 0), "only the copies go");
  await win.getByRole("status").getByText("Saved", { exact: true }).waitFor();
  writeFileSync(file, good);
  await win.getByRole("tree", { name: "Layers" }).getByRole("treeitem", { name: "Headline" }).waitFor();
});

test("a change that the file can't say is not made, and all else stays", async () => {
  const good = text();
  // A form can't stand in a form: a browser that reads that leaves the inner one out.
  const form = (name, at, more = "") => `    <form ${more}data-name="${name}" style="position: absolute; ${at}"></form>\n`;
  const forms = `<body>\n  <section data-board="One" style="position: absolute; left: 0px; top: 0px; width: 400px; height: 300px; background: #ffffff;">\n${form("Big", "left: 150px; top: 20px; width: 200px; height: 150px; background: #eeeeee;", "data-frame ")}${form("Small", "left: 20px; top: 40px; width: 40px; height: 40px; background: #cc3333;")}  </section>\n  <section data-board="Two" style="position: absolute; left: 500px; top: 0px; width: 400px; height: 300px;"><b>As  it &amp; was</b></section>\n</body>`;
  const full = good.replace(/<body>[^]*<\/body>/, forms);
  writeFileSync(file, full);
  await win.getByRole("treeitem", { name: "Small" }).waitFor();
  await click(40, 60);
  await win.keyboard.press("ControlOrMeta+c");
  await click(250, 90);
  await win.keyboard.press("ControlOrMeta+v");
  await win.getByText("would have changed other parts of the file too").waitFor();
  assert.equal(await design().locator("[data-name=Big] > form").count(), 0, "it is not on the canvas either");
  assert.equal(text(), full);
  await draw("r", 300, 220, 40, 30);
  await until(() => text() !== full, "what the file can say is made");
  assert.equal(text().replace(/ *<div [^>]*><\/div>\n?/, "").replace(/\s+/g, " "), full.replace(/\s+/g, " "), "and nothing else is");
  await win.keyboard.press("Control+z");
  await until(() => text() === full, "one step takes it back");
  writeFileSync(file, good);
  await win.getByRole("treeitem", { name: "Headline" }).waitFor();
});

test("a drag of many layers is written once, when it ends, and just as one by one", async () => {
  const was = text();
  const at = (i) => [30 + (i % 12) * 24, 50 + Math.floor(i / 12) * 20];
  const many = Array.from({ length: 120 }, (_, i) => `      <div data-name="Dot ${i}" style="position: absolute; ${i % 7 ? "left" : "width: 12px; left"}: ${at(i)[0]}px; top: ${at(i)[1]}px; min-width: 12px; height: 12px; background: #c33;"></div>\n`).join("");
  const full = was.replace("  </section>", `    <div data-frame data-name="Tray" style="position: absolute; left: 10px; top: 500px; width: 360px; height: 320px; background: #fff;">\n${many}    </div>\n  </section>`);
  assert.notEqual(full, was);
  writeFileSync(file, full);
  const dots = design().locator("[data-name^=Dot]");
  const places = async () => dots.evaluateAll((l) => l.map((e) => { const b = e.getBoundingClientRect(); return `${Math.round(b.x)} ${Math.round(b.y)}`; }));
  await until(async () => (await dots.count()) === 120, "the dots are there");
  const grip = () => spot(10 + at(0)[0] + 6, 500 + at(0)[1] + 6);
  const choose = async () => {
    await win.keyboard.down("Control");
    await win.mouse.click(...(await grip()));
    await win.keyboard.up("Control");
    await win.keyboard.press("Control+a");
    await win.locator(".panel").getByText("120").first().waitFor();
  };
  await win.keyboard.press("Escape");
  await choose();
  const [z, start] = [await design().evaluate(() => new DOMMatrix(getComputedStyle(document.body).transform).a), await places()];
  const from = await grip();
  const go = async (x, y) => { await win.mouse.move(...from); await win.mouse.down(); await win.keyboard.down("Control"); for (const k of [0.3, 0.6, 1]) await win.mouse.move(from[0] + x * z * k, from[1] + y * z * k); };
  const drop = async () => { await win.mouse.up(); await win.keyboard.up("Control"); };
  const held = () => design().locator("[data-weft-held]").count();
  const moved = (x, y) => full.replace(/(data-name="Dot[^>]*? left: )(\d+)(px; top: )(\d+)/g, (_, a, l, b, t) => a + (+l + x) + b + (+t + y));

  // They follow the mouse before anything is written about it.
  await go(10, -40);
  assert.equal(await held(), 120);
  const now = await places();
  start.forEach((s, i) => { const [a, b] = [s.split(" "), now[i].split(" ")]; assert.ok(Math.abs(b[0] - a[0] - 10 * z) < 2 && Math.abs(b[1] - a[1] + 40 * z) < 2, `${s} -> ${now[i]}`); });
  await drop();
  assert.equal(await held(), 0);
  await until(() => text() === moved(10, -40), "all are written, and nothing else is");
  await win.keyboard.press("Control+z");
  await until(() => text() === full, "it is one step");

  // Esc puts all back.
  await go(-8, 30);
  await win.keyboard.press("Escape");
  await drop();
  assert.equal(await held(), 0);
  await until(async () => (await places()).join() === start.join(), "all is back");
  assert.equal(text(), full);

  // The file changes elsewhere meanwhile: the drag ends, and what the file says shows.
  await choose();
  await go(12, 12);
  writeFileSync(file, was);
  await until(async () => (await dots.count()) === 0 || (await win.locator(".drawing [role=alert]").count()) > 0, "the change is noticed");
  await drop();
  const take = button("Take the other one");
  if (await take.count()) await take.click();
  await until(async () => (await dots.count()) === 0, "what the file says shows");
  assert.equal(await held(), 0);
  await until(() => text() === was, "the file is as it was written");
  await win.keyboard.press("Escape");
});

test("a drag goes on when the hold on the mouse is lost halfway", async () => {
  const was = text();
  const b = await design().locator("[data-name=Headline]").boundingBox();
  const z = await design().evaluate(() => new DOMMatrix(getComputedStyle(document.body).transform).a);
  const [x, y] = [b.x + b.width / 2, b.y + b.height / 2];
  const at = () => /left: (\d+)px; top: (\d+)px[^>]*data-name="Headline"/.exec(text()).slice(1).map(Number);
  const [left, top] = at();
  await win.evaluate(() => addEventListener("pointerdown", (e) => (window.finger = e.pointerId), { once: true, capture: true }));
  await win.mouse.move(x, y);
  await win.mouse.down();
  await win.keyboard.down("Control"); // it does not snap
  await win.mouse.move(x + 20 * z, y + 40 * z);
  await win.evaluate(() => document.querySelector(".drawing").releasePointerCapture(window.finger));
  await win.mouse.move(x + 30 * z, y + 60 * z);
  await win.mouse.move(x + 40 * z, y + 80 * z);
  await win.mouse.up();
  await win.keyboard.up("Control");
  await until(() => Math.abs(at()[0] - left - 40) < 2 && Math.abs(at()[1] - top - 80) < 2, "it is where the mouse let go");
  await win.mouse.move(x, y); // and it stays there
  await win.keyboard.press("Control+z");
  await until(() => text() === was, "it is one step");
  await win.keyboard.press("Escape");
});

test("two changes at the same time: the person decides", async () => {
  await win.getByRole("tree", { name: "Layers" }).getByRole("treeitem", { name: "Headline" }).click();
  const theirs = text().replace("Ferry", "Night ferry");
  await field("Size").fill("36");
  // weft looks for other changes every 1.5 seconds. One that it sees before Enter is taken over, and then there is nothing to decide.
  let entered;
  const typed = new Promise((ok) => (entered = ok));
  await win.route("**/live/file/revs**", async (r) => { await typed; await r.continue(); }); // after Enter it lets all through
  await win.waitForTimeout(200); // a look that was under way is over
  writeFileSync(file, theirs);
  await field("Size").press("Enter");
  entered();
  const bar = win.locator(".drawing [role=alert]");
  await bar.waitFor();
  await shoot("conflict");
  assert.equal(text(), theirs, "nothing is written over");
  await bar.getByRole("button").first().click();
  await bar.waitFor({ state: "detached" });
});

test("the question to the agent has the design, the part and its picture", async () => {
  await win.getByRole("tab", { name: "Agent" }).click();
  await win.locator(".right").getByRole("button", { name: "Add an agent" }).click();
  await ownAgent(win);
  await win.getByLabel("Name", { exact: true }).fill("Skipper");
  await win.getByLabel("Command", { exact: true }).fill(fake);
  await win.getByRole("button", { name: "Save", exact: true }).click();
  await win.getByRole("button", { name: "Close the settings" }).click();
  await pickModel(win);
  await win.getByRole("tab", { name: "Design", exact: true }).click();
  await win.getByRole("tree", { name: "Layers" }).getByRole("treeitem", { name: "Headline" }).click();
  await button("Ask agent").click();
  await until(async () => /In “Headline” \(<div>\) on the artboard “Artboard 1” of the design design\.weft/.test(await win.locator(".right textarea").inputValue()), "the message names it");
  await win.locator(".composer .pictures img").waitFor();
  await shoot("ask");
  // Another part takes the place of the first one, as nothing was said about that yet.
  await win.getByRole("tree", { name: "Layers" }).getByRole("treeitem", { name: "Phone" }).click();
  await win.getByRole("tab", { name: "Design", exact: true }).click();
  await button("Ask agent").click();
  await until(async () => /^In the artboard “Phone” of the design design\.weft: $/.test(await win.locator(".right textarea").inputValue()), "only the new part is named");
  assert.equal(await win.locator(".composer .pictures img").count(), 1);
  await win.getByRole("tree", { name: "Layers" }).getByRole("treeitem", { name: "Headline" }).click();
});

test("Build it in the app gives the agent the whole artboard and says what to do with it", async () => {
  await win.getByLabel("Remove the picture").click();
  await win.locator(".right textarea").fill("");
  await win.getByRole("tab", { name: "Design", exact: true }).click();
  await button("Build it in the app").click();
  await until(async () => /^Build the artboard “Artboard 1” of the design design\.weft as a page of this app/.test(await win.locator(".right textarea").inputValue()), "the message says what to build");
  await win.locator(".composer .pictures img").waitFor();
  const { w, h } = await win.locator(".composer .pictures img").evaluate((i) => ({ w: i.naturalWidth, h: i.naturalHeight }));
  assert.ok(Math.abs(w / h - 1440 / 900) < 0.1, `the picture is of the artboard: ${w} x ${h}`);
});

test("an agent gets a picture of an artboard, and hears how designs are made", async () => {
  const box = win.locator(".right textarea");
  const ask = async (prompt) => {
    await win.evaluate(() => document.querySelectorAll(".thread > .says").forEach((e) => { e.dataset.old = "1"; }));
    await box.fill(prompt);
    await box.press("Enter");
    await win.locator(".thread > .says:not([data-old])").first().waitFor({ timeout: 25000 });
    await win.locator(".composer").getByRole("button", { name: "Stop", exact: true }).waitFor({ state: "detached" });
    return (await win.locator(".thread > .says:not([data-old])").allTextContents()).join(" ");
  };
  const pngsFrom = (t) => [...t.matchAll(/picture (iVBOR[A-Za-z0-9+/=]+?)(?=picture |\s|$)/g)].map((m) => {
    const b = Buffer.from(m[1], "base64");
    return { width: b.readUInt32BE(16), height: b.readUInt32BE(20), bytes: b.length };
  });

  await win.getByLabel("Remove the picture").click();
  const single = await ask('tool design_picture {"file":"design.weft","artboard":"Phone"}');
  assert.match(single, /The artboard Phone of design\.weft as it is saved\. All artboards: Artboard 1, Phone\./);
  assert.deepEqual(pngsFrom(single).map((p) => [p.width, p.height]), [[390, 844]]);

  // PR-7: design_list returns <1 KB JSON with zero PNG (for a file and project-wide).
  const listed = await ask('tool design_list {"file":"design.weft"}');
  assert.ok(!/picture iVBOR/.test(listed), `design_list must not return PNG: ${listed}`);
  assert.ok(Buffer.byteLength(listed, "utf8") < 1024, `design_list response too large: ${Buffer.byteLength(listed, "utf8")} bytes`);
  const parsed = JSON.parse(listed);
  assert.equal(parsed.file, "design.weft");
  assert.equal(parsed.count, 2);
  assert.deepEqual(parsed.artboards.map((a) => [a.name, a.width, a.height]), [["Artboard 1", 1440, 900], ["Phone", 390, 844]]);

  const listedAll = await ask("tool design_list");
  assert.ok(!/picture iVBOR/.test(listedAll), `design_list all must not return PNG: ${listedAll}`);
  assert.ok(Buffer.byteLength(listedAll, "utf8") < 1024, `design_list all response too large: ${Buffer.byteLength(listedAll, "utf8")} bytes`);
  const parsedAll = JSON.parse(listedAll);
  assert.equal(parsedAll.count, 1);
  assert.equal(parsedAll.files[0].file, "design.weft");

  // PR-7: design_picture missing file and missing artboard echo clear messages.
  const missingFile = await ask('tool design_picture {"file":"missing.weft"}');
  assert.match(missingFile, /File not found: missing\.weft/);
  const missingBoard = await ask('tool design_picture {"file":"design.weft","artboard":"Nope"}');
  assert.match(missingBoard, /Nope/);
  assert.match(missingBoard, /Artboard 1, Phone/);

  // PR-7: design_picture scale: 2 and artboards[] batching return actual PNG dimensions.
  const scaled = await ask('tool design_picture {"file":"design.weft","artboard":"Phone","scale":2}');
  assert.deepEqual(pngsFrom(scaled).map((p) => [p.width, p.height]), [[780, 1688]]);
  const batched = await ask('tool design_picture {"file":"design.weft","artboards":["Artboard 1","Phone"]}');
  assert.deepEqual(pngsFrom(batched).map((p) => [p.width, p.height]), [[1440, 900], [390, 844]]);
});

test("the light also comes if the file changes before weft hears that the agent wrote it", async () => {
  // What is told of agents comes late, as on a busy computer.
  await win.evaluate(() => {
    const take = window.link.onmessage;
    window.link.onmessage = (e) => (typeof e.data === "string" && /^\{"type":"(threads?|entries)"/.test(e.data) ? setTimeout(() => take(e), 700) : take(e));
    window.inTime = () => { window.link.onmessage = take; };
  });
  const box = win.locator(".right textarea");
  await box.fill(`write design.weft ${text().replace("Ferry", "Ferry tomorrow").replaceAll("\n", "\\n")}`);
  await box.press("Enter");
  await win.getByRole("tree", { name: "Layers" }).getByRole("treeitem", { name: "Ferry tomorrow" }).waitFor();
  await until(async () => (await win.locator(".drawing .light").count()) === 1, "the light is there");
  await until(async () => (await win.locator(".drawing .light").count()) === 0, "it goes again");
  await win.evaluate(() => window.inTime());
});

test("light runs over the artboard that an agent changed, and over no other", async () => {
  const box = win.locator(".right textarea");
  await win.getByRole("status").getByText("Saved", { exact: true }).waitFor();
  await box.fill(`write design.weft ${text().replace("Ferry tomorrow", "Ferry today").replaceAll("\n", "\\n")}`);
  await box.press("Enter");
  await win.getByRole("tree", { name: "Layers" }).getByRole("treeitem", { name: "Ferry today" }).waitFor();
  await until(async () => (await win.locator(".drawing .light").count()) === 1, "the light is there");
  const [light, phone] = [await win.locator(".drawing .light .shine").boundingBox(), await design().locator("[data-board=Phone]").boundingBox()];
  assert.ok(Math.abs(light.x - phone.x) < 2 && Math.abs(light.width - phone.width) < 2);
  await shoot("light");
  await until(async () => (await win.locator(".drawing .light").count()) === 0, "it goes again");
});

test("the ideas that an agent draws stand side by side, are an artifact, and one click has one built", async () => {
  const box = win.locator(".right textarea");
  const say = async (t) => { await box.fill(t); await box.press("Enter"); };
  const idle = () => win.locator(".composer").getByRole("button", { name: "Stop", exact: true }).waitFor({ state: "detached" });
  const idea = (name, color) => `<section data-board="${name}" class="idea" style="background: ${color}"><h1>${name}</h1></section>`;
  const ideas = `<style>.idea { width: 800px; height: 500px; display: grid }</style>\n${idea("List", "#dde")}\n${idea("Cards", "#ded")}\n${idea("Map", "#edd")}\n`;
  await win.getByRole("tab", { name: "Agent" }).click();
  await say(`write ideas.weft ${ideas.replaceAll("\n", "\\n")}`);
  await idle();
  await say('tool show {"file":"ideas.weft"}');
  const card = win.locator(".thread").getByRole("group", { name: "Design ideas.weft" });
  await card.waitFor();
  await until(async () => (await card.locator("img").count()) === 3, "each idea has its picture");
  assert.match(await win.locator(".thread > .says").last().textContent(), /List, Cards, Map/);
  const corner = await card.locator("img").first().evaluate((i) => { const c = new OffscreenCanvas(1, 1).getContext("2d"); c.drawImage(i, 0, 0); return [...c.getImageData(0, 0, 1, 1).data].slice(0, 3); });
  assert.deepEqual(corner, [0xdd, 0xdd, 0xee], "no edge of the page is in the picture");
  await win.getByText("ideas.weft", { exact: true }).first().waitFor();
  assert.equal(await win.getByRole("tab", { name: "Agent" }).getAttribute("aria-selected"), "true", "what the agent says stays in sight");
  const places = () => design().locator("[data-board]").evaluateAll((l) => l.map((e) => [e.offsetLeft, e.offsetTop]));
  await until(async () => JSON.stringify(await places()) === "[[0,0],[880,0],[1760,0]]", "they stand side by side");
  const file = path.join(project, "ideas.weft");
  assert.equal(readFileSync(file, "utf8"), ideas, "nothing of that is written");
  await shoot("ideas");
  // In the Artifact tab too.
  await win.getByRole("tab", { name: /^Artifact/ }).click();
  const large = win.getByRole("region", { name: "Artifact", exact: true });
  await until(async () => (await large.locator("figure img").count()) === 3, "the artifact has them");
  await shoot("ideas-artifact");
  await large.getByRole("button", { name: "Show Cards on the canvas" }).click();
  await large.waitFor({ state: "detached" });
  // Who moves one keeps the others where they stood.
  await win.getByRole("tree", { name: "Layers" }).getByRole("treeitem", { name: "Cards" }).first().click();
  await win.getByRole("tab", { name: "Design", exact: true }).click();
  await field("X").fill("900");
  await field("X").press("Enter");
  await until(async () => JSON.stringify(await places()) === "[[0,0],[900,0],[1760,0]]", "only that one moved");
  await until(() => /Map[^>]*left: 1760px/.test(readFileSync(file, "utf8")), "the file says it");
  await win.getByRole("status").getByText("Saved", { exact: true }).waitFor();
  await win.getByRole("tree", { name: "Layers" }).getByRole("treeitem", { name: "Cards" }).first().focus();
  await win.keyboard.press("ControlOrMeta+z");
  await until(() => readFileSync(file, "utf8") === ideas, "undo takes all of it back");
  await until(async () => JSON.stringify(await places()) === "[[0,0],[880,0],[1760,0]]", "and they still stand side by side");
  await win.getByRole("tab", { name: "Agent" }).click();
  await card.getByRole("button", { name: "Build Cards" }).click();
  await win.locator(".thread .request").getByText("Build the artboard “Cards” of ideas.weft into this app").waitFor();
  await idle();
  assert.equal(await win.getByText("Files changed on disk.").count(), 0, "the app has nothing of a design");
  await win.getByRole("button", { name: /^design$/ }).first().click();
  await design().locator("[data-board=Phone]").waitFor();
});

test("artboards become pictures and a PDF", async () => {
  const [png, pdf] = [path.join(tmp, "out.png"), path.join(tmp, "out.pdf")];
  const to = (p) => weft.evaluate(({ dialog }, p) => { dialog.showSaveDialog = async () => ({ canceled: false, filePath: p }); }, p);
  await win.getByRole("tab", { name: "Design", exact: true }).click();
  await win.getByRole("tree", { name: "Layers" }).getByRole("treeitem", { name: "Ferry today" }).click();
  await button("Export").click();
  const form = win.getByRole("dialog", { name: "Export" });
  await form.getByText("Phone, the artboard of what you chose").waitFor();
  await shoot("export");
  await to(png);
  await form.getByRole("button", { name: "Export", exact: true }).click();
  await form.getByText("out.png is saved").waitFor();
  const b = readFileSync(png);
  assert.deepEqual([b.readUInt32BE(16), b.readUInt32BE(20)], [780, 1688]);
  await form.getByText("All 2 artboards").click();
  await form.getByText("PDF", { exact: true }).click();
  await to(pdf);
  await form.getByRole("button", { name: "Export", exact: true }).click();
  await form.getByText("out.pdf is saved").waitFor();
  const boxes = [...readFileSync(pdf, "latin1").matchAll(/\/MediaBox\s*\[\s*([\d.]+) ([\d.]+) ([\d.]+) ([\d.]+)\s*\]/g)].slice(-2).map((m) => `${Math.round(m[3])} ${Math.round(m[4])}`); // the last ones count
  assert.deepEqual(boxes.sort(), ["1080 676", "293 634"]);
  if (process.env.WEFT_SHOTS) writeFileSync(path.join(process.env.WEFT_SHOTS, "out.png"), b);
});
