// Which pages are on the canvas, what is kept of it, and a start that fails.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { LIST, openThreads, ownAgent, pickModel, settled, shut, windowOf, withRightPane } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-pages-"));
const project = path.join(tmp, "harbor");
const broken = path.join(tmp, "broken");
const fake = path.join(tmp, `fake-agent${process.platform === "win32" ? ".exe" : ""}`);
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) }) : undefined);
const other = createServer((q, r) => { r.setHeader("Content-Type", "text/html"); r.end("<title>Other</title><h1>Another app</h1>"); });
let weft, win;

const until = async (fn, what) => {
  let last;
  for (let i = 0; i < 80; i++) {
    try { if ((last = await fn())) return last; } catch (e) { last = e; }
    await new Promise((r) => setTimeout(r, 100));
  }
  assert.fail(`${what} (last: ${JSON.stringify(last) ?? last}; weft says: ${await win.locator(".bars").allTextContents()})`);
};
const button = (name) => win.getByRole("button", { name, exact: true });
const bar = (text) => win.locator(".problem", { hasText: text });
const tabs = async () => (await win.locator(".world .tab .name span").allTextContents()).sort();
const pages = async (list) => {
  const want = JSON.stringify([...list].sort());
  let got = [];
  for (let i = 0; i < 80; i++) {
    got = await tabs();
    if (JSON.stringify(got) === want) return;
    await new Promise((r) => setTimeout(r, 100));
  }
  assert.fail(`the pages are ${list} (got ${got.join(",")}; weft says: ${await win.locator(".bars").allTextContents()})`);
};
const type = async (text) => { await win.fill("#address", text); await win.press("#address", "Enter"); };
const frame = async (p) => win.frames().filter((f) => f.url().endsWith(p));
const port = async () => new URL(await win.locator("iframe").first().getAttribute("src")).port;
const goHome = () => weft.evaluate(({ Menu }) => Menu.getApplicationMenu().items.flatMap((m) => m.submenu?.items ?? []).find((i) => i.label === "Close Project").click());

before(async () => {
  execFileSync("go", ["build", "-o", fake, "./internal/agent/fakeagent/fake-agent"], { cwd: path.join(shellDir, "..") });
  mkdirSync(project, { recursive: true });
  mkdirSync(path.join(tmp, "quay"));
  writeFileSync(path.join(tmp, "quay", "index.html"), "<title>Quay</title><h1>Quay</h1>");
  writeFileSync(path.join(project, "package.json"), JSON.stringify({ type: "module", scripts: { dev: "node server.js" } }));
  // A free port each time, so that a restart moves the app.
  writeFileSync(path.join(project, "server.js"), `import { createServer } from "node:http";
import { existsSync } from "node:fs";
if (existsSync(${JSON.stringify(broken)})) { console.error("Error: the harbor has no water"); process.exit(3); }
createServer((q, r) => {
  r.setHeader("Content-Type", "text/html");
  r.end("<title>Harbor</title><h1>" + q.url + "</h1><a href='/boats'>Boats</a> <a href='/crew'>Crew</a>");
}).listen(0, "127.0.0.1", function () { console.log("http://localhost:" + this.address().port); });
`);
  await new Promise((ok) => other.listen(0, "127.0.0.1", ok));
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  win.setDefaultTimeout(8000);
  await withRightPane(win);
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
  await button("Open a folder").first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await pages(["/", "/boats", "/crew"]);
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  other.closeAllConnections();
  other.close();
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("a page is added by its path, above the canvas and beside the list", async () => {
  await type("/trips/42");
  await pages(["/", "/boats", "/crew", "/trips/[id]"]);
  await until(async () => (await frame("/trips/42")).length === 1, "the trip is shown");
  await type("/trips/43"); // the same page, for another trip
  await until(async () => (await frame("/trips/43")).length === 1 && !(await frame("/trips/42")).length, "the other trip is shown");
  await type("book.html");
  await until(async () => (await tabs()).some((t) => t.startsWith("/book")), "a page without a slash");
  await button("Add a page").click();
  assert.equal(await win.evaluate(() => document.activeElement.getAttribute("aria-label")), "Path of the page");
  await shoot("add");
  await win.keyboard.press("Escape");
  assert.equal(await win.getByLabel("Path of the page").count(), 0);
  await button("Add a page").click();
  await win.keyboard.type("/map");
  await win.keyboard.press("Enter");
  await until(async () => (await tabs()).includes("/map"), "the page of the list");
  assert.equal(await win.getByLabel("Path of the page").count(), 0);
});

test("a page that was chosen stays whole when the window changes, until the person moves the canvas", async () => {
  const size = (w, h) => weft.evaluate(({ BrowserWindow }, [w, h]) => { const b = BrowserWindow.fromId(1); b.unmaximize(); b.setSize(w, h); }, [w, h]);
  const was = await weft.evaluate(({ BrowserWindow }) => BrowserWindow.fromId(1).getSize());
  const lies = () => win.evaluate(() => {
    const [v, p] = [document.querySelector(".view"), [...document.querySelectorAll("iframe")].find((f) => f.src.endsWith("/boats"))].map((e) => e.getBoundingClientRect());
    return { whole: p.left >= v.left && p.right <= v.right && p.top >= v.top && p.bottom <= v.bottom, spot: [p.left - v.left, p.top - v.top, p.width].map(Math.round) };
  });
  const still = async () => { await win.waitForTimeout(400); await win.waitForFunction(() => !document.querySelector(".world.gliding")); return lies(); };
  await size(1400, 860);
  await still();
  await win.locator("aside button.row", { has: win.getByText("/boats", { exact: true }) }).click();
  await until(async () => (await still()).whole === true, "it is shown whole");
  await size(1100, 700);
  await until(async () => (await lies()).whole, "it is still whole in the small window");
  const v = await win.locator(".view").boundingBox();
  await win.mouse.move(v.x + 6, v.y + v.height - 6);
  await win.mouse.wheel(60, 0);
  const moved = (await still()).spot;
  await size(1240, 780);
  assert.deepEqual((await still()).spot, moved, "what the person moved stays");
  await size(...was);
});

test("the address of nothing leaves the canvas alone, and another app is shown only after a question", async () => {
  const before = await tabs();
  const dead = await new Promise((ok) => { const s = createServer().listen(0, "127.0.0.1", () => { const { port } = s.address(); s.close(() => ok(port)); }); });
  await type(`localhost:${dead}`);
  await bar(`Nothing answers at localhost:${dead}.`).waitFor();
  assert.deepEqual(await tabs(), before);
  const at = `localhost:${other.address().port}`;
  await type(at);
  await bar(`${at} is another app. Show it instead of harbor?`).waitFor();
  assert.deepEqual(await tabs(), before);
  await shoot("other-app");
  await button("Show it").click();
  await bar(`This is ${at}, not harbor.`).waitFor();
  await pages(["/"]);
  await button("Back to harbor").click();
  await pages(before);
  assert.equal(await bar("not harbor").count(), 0);
});

test("a restart on another port keeps the pages as the person left them, and so does closing the project", async () => {
  await win.locator("aside button.row", { has: win.getByText("/crew", { exact: true }) }).click();
  await win.waitForFunction(() => !document.querySelector(".world.gliding"));
  await win.getByRole("button", { name: "Take /crew off the canvas" }).click();
  const left = await until(async () => { const t = await tabs(); return !t.includes("/crew") && t; }, "the page is gone");
  await until(async () => win.locator("aside button.row.on", { hasText: /^\// }).count(), "another page is in sight");
  const spot = () => win.locator(".world .tab", { has: win.getByText("/trips/[id]", { exact: true }) }).evaluate((t) => [t.style.left, t.style.top]);
  const [place, was] = [await spot(), await port()];
  await win.locator("nav").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("article").getByRole("button", { name: /^Restart / }).click();
  await until(async () => (await port()) !== was, "the app has another port");
  await pages(left);
  await win.waitForTimeout(1000); // the links of the pages are found again, and bring back nothing else
  assert.deepEqual(await tabs(), left);
  assert.deepEqual(await spot(), place);
  await win.locator("nav").getByRole("button", { name: "Settings", exact: true }).click();
  await win.getByRole("tab", { name: "Settings", exact: true }).waitFor();
  await goHome();
  await win.waitForSelector(".home");
  assert.equal(await win.getByRole("tab", { name: "Welcome", exact: true }).getAttribute("aria-selected"), "true", "home is in front of the settings");
  await win.getByRole("button", { name: "Close the settings" }).click();
  await win.locator(".recent .one", { hasText: "harbor" }).click();
  await pages(left);
  await win.waitForTimeout(1000);
  assert.deepEqual(await tabs(), left);
  assert.deepEqual(await spot(), place);
});

test("the zoom has a menu that also says how to move", async () => {
  await win.getByRole("button", { name: /^Zoom, / }).click();
  await win.getByText("Hold Space and drag to move.").waitFor();
  await shoot("zoom");
  await win.keyboard.press("Enter");
  await win.getByRole("button", { name: "Zoom, 100%" }).waitFor();
  await win.getByRole("button", { name: "Zoom, 100%" }).click();
  await win.keyboard.press("Escape");
  assert.equal(await win.getByRole("menu").count(), 0); // on Windows the title always has the names of its menus
  await win.getByRole("button", { name: "Zoom, 100%" }).click();
  await win.getByRole("menuitem", { name: /All pages/ }).click();
  await until(async () => (await win.getByRole("button", { name: "Zoom, 100%" }).count()) === 0, "all pages are shown");
});

const restart = async () => {
  await win.locator("nav").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("article").getByRole("button", { name: /^(Restart|Start) / }).click();
};
const addAgent = async (name, variables) => {
  await ownAgent(win);
  await win.getByLabel("Name", { exact: true }).fill(name);
  await win.getByLabel("Command").fill(fake);
  if (variables) await win.getByLabel("Variables, one per line").fill(variables);
  await button("Save").click();
  await win.locator(".mine", { hasText: name }).waitFor();
  await button("Close the settings").click();
  await pickModel(win);
};

test("a start that fails: without an agent the question waits, then it is asked once", async () => {
  await win.locator("nav").getByRole("button", { name: "Run", exact: true }).click();
  writeFileSync(broken, "");
  await goHome();
  await win.locator(".recent .one", { hasText: "harbor" }).click();
  await win.getByRole("heading", { name: "harbor did not start" }).waitFor();
  // The commands can be looked at and left as they are.
  await button("Change the commands").first().click();
  await button("Cancel").click();
  await win.getByRole("heading", { name: "harbor did not start" }).waitFor();
  await win.locator(".empty").getByRole("button", { name: "Let the agent fix it" }).click();
  await bar("Add an agent. The question about the error waits for it.").waitFor();
  await addAgent("Skipper");
  await shoot("waits");
  assert.equal(await bar("Add an agent.").count(), 0);
  assert.equal(await win.getByLabel("Message Skipper").inputValue(), "Find out why Server does not start, and fix it");
  assert.match(await win.locator(".chip", { hasText: "Details for the agent" }).getAttribute("title"), /the harbor has no water/);
  await win.getByLabel("Message Skipper").focus();
  await win.keyboard.press("Enter");
  const asked = win.locator(".request", { hasText: "does not start, and fix it" });
  await asked.waitFor();
  assert.doesNotMatch(await asked.textContent(), /no water/);
  await asked.getByRole("button", { name: "Details" }).click();
  assert.match(await asked.textContent(), /no water/);
  await win.getByRole("heading", { name: "Skipper is done" }).waitFor();
  assert.equal(await win.locator(".empty").getByRole("button", { name: "Let the agent fix it" }).count(), 0);
  await shoot("done");
  rmSync(broken);
  await win.locator(".empty").getByRole("button", { name: "Start again" }).click();
  await until(async () => (await tabs()).includes("/trips/[id]"), "the pages are back");
});

test("with two agents the question waits until one is chosen, and goes there", async () => {
  await button("More").click();
  await win.getByRole("group", { name: "More" }).getByRole("button", { name: "Agent settings" }).click(); // a notice can have one too
  await addAgent("Bosun", "FAKE_DELAY=1500"); // takes its time to start
  await openThreads(win);
  await win.locator(`${LIST} .item.two`).first().hover();
  await win.locator(`${LIST} .item .icon`).first().click(); // no thread is open, so weft can't tell which agent is meant
  await win.getByRole("group", { name: "Delete this thread?" }).getByRole("button", { name: "Delete" }).click();
  await until(async () => (await win.locator(`${LIST} .pick`).count()) === 0, "the thread is deleted");
  await win.keyboard.press("Escape");
  writeFileSync(broken, "");
  await restart();
  await button("Let the agent fix it").first().click();
  await bar("Choose an agent. The question about the error waits for it.").waitFor();
  const box = win.locator(".composer textarea");
  await box.focus();
  await win.keyboard.press("Enter"); // goes to the choice
  assert.equal(await win.evaluate(() => document.activeElement.textContent), "Skipper");
  await win.locator(".which-agent").getByRole("button", { name: "Bosun" }).click();
  await win.getByText("Loading models. It is sent as soon as they are there.").waitFor();
  assert.match(await box.inputValue(), /does not start, and fix it/, "it waits until the agent has started");
  await win.getByRole("menu", { name: "Model" }).waitFor(); // it can't be sent without one, so weft asks for it at once
  await settled(win);
  assert.equal(await win.getByRole("menu", { name: "Model" }).isVisible(), true, "the models stay open");
  await pickModel(win);
  await box.press("Enter");
  await win.locator(".request", { hasText: "does not start, and fix it" }).waitFor();
  assert.equal(await box.inputValue(), "");
  await bar("Bosun is done.").waitFor();
  rmSync(broken);
  await bar("Bosun is done.").getByRole("button", { name: "Start again" }).click();
  await until(async () => (await bar("Bosun is done.").count()) === 0, "it runs");
});

test("weft offers to load the pages again only if none of them took up what the agent changed", async () => {
  const send = async (text) => { await win.locator(".composer textarea").fill(text); await win.keyboard.press("Enter"); await win.locator(".note.busy").waitFor(); };
  const idle = () => win.waitForFunction(() => !document.querySelector(".note.busy"));
  const offer = bar("Files changed on disk.");
  // The app's own tool shows the change while the agent still works.
  await send("write title.js export default 1;\nrest 2500\nsay Done.");
  await until(() => existsSync(path.join(project, "title.js")), "the file is there");
  // The app has just started again, so the page can still be replaced by the one of the new address.
  await until(async () => (await frame("/boats"))[0].evaluate(() => { document.querySelector("h1").textContent = "Boats of today"; return true; }), "the page changes");
  await idle();
  await win.waitForTimeout(600);
  assert.equal(await offer.count(), 0, "the pages are as the code is");
  // No page shows anything of it, as with a server of its own.
  await send("write title.js export default 2;\nrest 500\nsay Done.");
  await idle();
  await offer.getByRole("button", { name: "Hard reload" }).click();
  await offer.waitFor({ state: "detached" });
});

test("closing the project asks while an agent works", async () => {
  await win.locator(".composer textarea").fill("wait");
  await win.keyboard.press("Enter");
  await win.getByText("Working", { exact: true }).first().waitFor();
  await goHome();
  const ask = win.getByRole("dialog", { name: "Close harbor?" });
  await ask.waitFor();
  await shoot("close");
  await settled(win);
  await ask.getByRole("button", { name: "Stay" }).click();
  await win.getByText("Working", { exact: true }).first().waitFor();
  await goHome();
  await ask.waitFor();
  await settled(win);
  await ask.getByRole("button", { name: "Close", exact: true }).last().click();
  await win.waitForSelector(".home");
});
