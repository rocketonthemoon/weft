// The agent in the whole window: a real page, a project's real files, and an agent that does what a request says.
import { randomUUID } from "node:crypto";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { createServer } from "node:net";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { LIST, openThreads, ownAgent, pickModel, settled, shut, windowOf, withRightPane } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-agent-"));
const project = path.join(tmp, "ferry");
const fake = path.join(tmp, `fake-agent${process.platform === "win32" ? ".exe" : ""}`);
const page = (row) => `<!doctype html><title>Trips</title><body style="margin:0"><h1>Trips</h1><ul style="padding:0"><li class="trip" style="height:80px;background:#fd0">${row}</li><li class="trip" style="height:80px">11:40</li></ul></body>`;
const read = (f) => readFileSync(path.join(project, f), "utf8");
let weft, win;

const say = async (text) => {
  await win.getByRole("combobox", { name: /^Message/ }).fill(text);
  await win.keyboard.press("Enter");
};
const idle = () => win.waitForFunction(() => document.querySelector(".composer") && !document.querySelector(".note.busy"));
const until = async (fn, what) => {
  for (let i = 0; i < 100; i++) {
    if (await fn()) return;
    await new Promise((r) => setTimeout(r, 100));
  }
  assert.fail(what);
};
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) }) : undefined);

before(async () => {
  execFileSync("go", ["build", "-o", fake, "./internal/agent/fakeagent/fake-agent"], { cwd: path.join(shellDir, "..") });
  mkdirSync(project);
  writeFileSync(path.join(project, "index.html"), page("08:15"));
  writeFileSync(path.join(project, "notes.txt"), "one\ntwo\nthree\nfour\nfive\n");
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  win.setDefaultTimeout(10000);
  await withRightPane(win);
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
  await win.getByRole("button", { name: "Open a folder" }).first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").waitFor();
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("an agent is added by its command, and can be tested", async () => {
  await win.getByRole("button", { name: "Add an agent" }).click();
  await shoot("settings");
  await ownAgent(win);
  await win.getByLabel("Name", { exact: true }).fill("Skipper");
  await win.getByLabel("Command").fill(fake);
  await win.getByLabel("Variables, one per line").fill("NOTHING=1");
  await win.getByRole("button", { name: "Save" }).click();
  await win.getByRole("button", { name: "Test", exact: true }).click();
  await win.getByText("Works. It calls itself fake 1.").waitFor();
  await win.getByRole("button", { name: "Close the settings" }).click();
});

test("model, effort and permission are chosen under the message, before the first one too", async () => {
  const button = (name) => win.locator(".composer").getByRole("button", { name });
  await button("Model").click(); // starts the agent, and then shows its models
  await win.getByRole("menu", { name: "Model" }).waitFor();
  await until(() => win.evaluate(() => document.activeElement?.getAttribute("role") === "menuitemradio"), "the keys go to the menu");
  await win.keyboard.press("ArrowDown");
  await win.keyboard.press("Enter");
  await button("Model: Large · Low").waitFor();
  assert.equal(await win.locator(".composer textarea").evaluate((t) => t === document.activeElement), true);
  // Open the Model menu and move right into the side Effort submenu.
  await button("Model: Large · Low").click();
  await win.getByRole("menu", { name: "Model" }).waitFor();
  await until(() => win.evaluate(() => document.activeElement?.getAttribute("aria-checked") === "true"), "the keys are in the menu");
  await win.keyboard.press("ArrowRight");
  await win.getByRole("menu", { name: "Effort" }).waitFor();
  const [ask] = await Promise.all([win.waitForRequest(/live\/threads\/option/), win.getByRole("menu", { name: "Effort" }).getByRole("menuitemradio", { name: "High" }).click()]);
  await button("Model: Large · High").waitFor();
  await shoot("settings-row");
  for (let i = 0; i < 2; i++) await win.getByRole("button", { name: "Right pane", exact: true }).click();
  await button("Model: Large · High").waitFor(); // closing the pane does not forget it
  // What the agent tells meanwhile does not take the keys away from where the person is in a menu.
  await button("Model: Large · High").click();
  await until(() => win.evaluate(() => document.activeElement?.getAttribute("aria-checked") === "true"), "the keys are in the menu");
  await win.keyboard.press("ArrowUp");
  const at = () => win.evaluate(() => document.activeElement?.textContent);
  const there = await at();
  assert.doesNotMatch(there, /Large/);
  await win.evaluate(({ url, body, headers }) => fetch(url, { method: "POST", headers, body }), { url: ask.url(), body: ask.postData().replace('"high"', '"low"'), headers: { "Content-Type": "application/json" } });
  await button("Model: Large · Low").waitFor();
  await win.waitForTimeout(100);
  assert.equal(await at(), there);
  await win.keyboard.press("Escape");
  const x = async (name) => { const b = await button(name).boundingBox(); return b.y * 10000 + b.x; };
  assert.equal((await x(/^Model/)) < (await x(/^What the agent may do/)), true);
  // How the agent itself asks stands with when weft asks, and is not mixed up with it.
  await button(/^What the agent may do/).click();
  await shoot("permission");
  await win.getByRole("menuitemradio", { name: "Just go" }).click();
  await button("What the agent may do in weft: Ask for risky. Skipper itself: Just go").waitFor();
  await button(/^What the agent may do/).click();
  await win.getByRole("menuitemradio", { name: "Ask first" }).click();
  await button(/Ask first$/).waitFor();
  // "Ask always" also holds the agent, and a freer choice for the agent ends it.
  const way = () => button(/^What the agent may do in weft/), pick = async (name) => { await way().click(); await win.getByRole("menuitemradio", { name }).click(); };
  await pick("Just go");
  await pick(/^Ask always/);
  await button("What the agent may do in weft: Ask always. Skipper itself: Ask first").waitFor();
  await pick("Just go");
  await button("What the agent may do in weft: Ask for risky. Skipper itself: Just go").waitFor();
  await pick("Ask first");
});

test("a marked area goes to the agent with its picture, page and element", async () => {
  await win.getByRole("toolbar", { name: "Canvas" }).getByRole("button", { name: /^Comment/ }).click();
  await settled(win);
  await win.waitForFunction(() => !document.querySelector(".world.gliding")); // from here on it holds still
  const li = await win.evaluate(() => {
    const f = document.querySelector("iframe").getBoundingClientRect();
    return { x: f.x, y: f.y, zoom: f.width / document.querySelector("iframe").offsetWidth };
  });
  const top = await (await win.locator("iframe:not(.old)").elementHandle()).contentFrame().then((f) => f.evaluate(() => document.querySelector("li").getBoundingClientRect().top));
  const at = (x, y) => [li.x + x * li.zoom, li.y + y * li.zoom];
  await win.evaluate(() => addEventListener("pointerdown", (e) => (window.finger = e.pointerId), { once: true, capture: true }));
  await win.mouse.move(...at(4, top + 3));
  await win.mouse.down();
  await win.mouse.move(...at(400, top + 40), { steps: 3 });
  await win.evaluate(() => document.querySelector(".layer").releasePointerCapture(window.finger)); // the hold on the mouse can be lost halfway
  await win.mouse.move(...at(1270, top + 78), { steps: 3 });
  // For the picture the page is shown larger for a moment. A still of the window lies over it, so that nobody sees that.
  await weft.evaluate(({ BrowserWindow }) => {
    const w = BrowserWindow.getAllWindows()[0];
    const take = w.webContents.capturePage.bind(w.webContents);
    globalThis.took = [];
    w.webContents.capturePage = (...a) => (globalThis.took.push([a.length, w.contentView.children.length]), take(...a));
  });
  const views = () => weft.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows()[0].contentView.children.length);
  const before = await views();
  await win.mouse.up();
  await win.locator(".composer img").waitFor();
  await until(async () => (await views()) === before, "the still goes away again");
  const took = await weft.evaluate(() => globalThis.took);
  const [whole, part] = [took.find(([n]) => n === 0), took.find(([n]) => n === 1)];
  if (li.zoom * (await win.evaluate("devicePixelRatio")) < 0.8) assert.ok(whole && part[1] === before + 1, `the still lies over the window: ${JSON.stringify({ took, before })}`);
  await win.getByLabel("Message Skipper").pressSequentially("tell");
  await shoot("mark");
  if (process.env.WEFT_SHOTS) writeFileSync(path.join(process.env.WEFT_SHOTS, "picture.png"), Buffer.from((await win.locator(".composer img").getAttribute("src")).split(",")[1], "base64"));
  const width = await win.locator(".composer img").evaluate((i) => i.naturalWidth);
  assert.ok(width > 700, `the picture is large enough to read (${width}, in a window of ${await win.evaluate("innerWidth")})`);
  // The picture is the yellow row, not something next to it.
  const colour = await win.locator(".composer img").evaluate(async (img) => {
    await img.decode();
    const c = document.createElement("canvas");
    [c.width, c.height] = [img.naturalWidth, img.naturalHeight];
    const g = c.getContext("2d");
    g.drawImage(img, 0, 0);
    return [[0.9, 0.2], [0.5, 0.5], [0.98, 0.9]].map(([x, y]) => [...g.getImageData(c.width * x, c.height * y, 1, 1).data].slice(0, 3).join());
  });
  for (const c of colour) {
    const [r, g, b] = c.split(",").map(Number); // screens show colours a little differently
    assert.ok(r > 200 && g > 170 && b < 90, `the picture shows ${c}`);
  }
  await win.keyboard.press("Enter");
  const answer = await win.locator(".thread > .says").last().textContent();
  for (const want of ["li.trip", "one of 2 alike", "08:15", "on the page /", "image/png"]) assert.ok(answer.includes(want), `${want} in ${answer.slice(0, 600)}`);
  assert.equal(await win.locator(".composer img").count(), 0);
  assert.equal(await win.locator(".mark").count(), 0);
  await idle();
  await say("rest 2000\nsay Looked.");
  await win.locator(".note.busy").waitFor();
  await idle();
  await win.waitForTimeout(2000); // the pictures of before and after are there by then
  assert.equal(await win.getByRole("button", { name: "Compare" }).count(), 0, "the page looks as before");
});

test("changes show at once; one is rejected, the turn is undone", async () => {
  await idle();
  await say(`rest 2000\nwrite index.html ${page("08:15 Platform 3")}\nwrite notes.txt ONE\\ntwo\\nthree\\nfour\\nFIVE\\n\nsay **Done.** See \`index.html\`.`);
  await win.locator(".edits").getByText("2 files").waitFor();
  await win.locator(".shine").waitFor(); // light runs over the page that changed
  const frame = () => win.locator("iframe:not(.old)").elementHandle().then((e) => e.contentFrame());
  await until(async () => (await (await frame())?.textContent("li").catch(() => "")) === "08:15 Platform 3", "the page shows the change by itself");
  await win.locator(".shine").waitFor({ state: "detached", timeout: 12000 });
  await idle();
  await win.getByRole("button", { name: "Compare" }).waitFor();
  await shoot("chat");
  await win.getByRole("button", { name: "Review changes" }).click();
  await win.getByLabel("Review changes").getByRole("button", { name: "notes.txt" }).click();
  await shoot("review");
  await win.getByRole("button", { name: "Keep the change at line 5" }).waitFor();
  await win.getByRole("button", { name: "Reject the change at line 1" }).click();
  await until(() => read("notes.txt") === "one\ntwo\nthree\nfour\nFIVE\n", "only one change is taken back");
  await win.getByRole("button", { name: "Close the review" }).click();
  // The person writes over the agent's line: Review says that rejecting takes both.
  writeFileSync(path.join(project, "notes.txt"), "one\ntwo\nthree\nfour\nmine\n");
  await win.getByRole("button", { name: "Review changes" }).click();
  await win.getByLabel("Review changes").getByRole("button", { name: "notes.txt" }).click();
  await win.getByText("You changed this place too").waitFor();
  await win.getByRole("button", { name: "Reject the change at line 5, with your own" }).waitFor();
  await shoot("review-mine");
  await win.getByRole("button", { name: "Close the review" }).click();
  writeFileSync(path.join(project, "notes.txt"), "one\ntwo\nthree\nfour\nFIVE\n");
  // All of it goes back, and comes again.
  await win.getByRole("button", { name: "Reject all" }).click();
  await win.getByText("Took back the changes to 2 files.").waitFor();
  assert.equal(read("notes.txt"), "one\ntwo\nthree\nfour\nfive\n");
  assert.equal(read("index.html"), page("08:15"));
  await win.locator(".edits").waitFor({ state: "detached" });
  await shoot("rejected");
  await win.getByRole("button", { name: "Undo", exact: true }).click();
  await win.locator(".edits").getByText("2 files").waitFor();
  assert.equal(read("notes.txt"), "one\ntwo\nthree\nfour\nFIVE\n");
  assert.equal(read("index.html"), page("08:15 Platform 3"));
  await win.locator(".request").last().hover();
  await win.getByRole("button", { name: "Undo the changes from here" }).click();
  await until(() => read("notes.txt") === "one\ntwo\nthree\nfour\nfive\n" && read("index.html") === page("08:15"), "the turn is undone");
  await win.locator(".edits").waitFor({ state: "detached" });
  await until(async () => (await (await frame())?.textContent("li").catch(() => "")) === "08:15", "the page shows the undone file");
});

test("an agent that broke off gets the same request again", async () => {
  await idle();
  const asked = win.locator(".request");
  const n = await asked.count();
  await say("say Off it goes.\ndie");
  const trouble = win.locator(".trouble");
  await trouble.getByRole("button", { name: "Send again" }).click();
  await until(async () => (await asked.count()) === n + 2, "the request is sent a second time");
  await trouble.getByRole("button", { name: "Agent settings" }).waitFor();
  await say("say Here again.");
  await win.locator(".thread > .says", { hasText: "Here again." }).waitFor();
});

test("what the agent only looked at is one line, once it is done", async () => {
  await idle();
  await say("think Where is it?\nlook index.html\nlook notes.txt\nsay Found it.");
  await win.locator(".thread > .says", { hasText: "Found it." }).waitFor();
  await idle();
  const fold = win.getByRole("button", { name: /^Read 2 files, thought once/ });
  await fold.click();
  await win.locator(".fold").last().getByRole("button", { name: "notes.txt" }).waitFor();
  await shoot("fold");
  await fold.click();
  await win.locator(".fold").last().getByRole("button", { name: "notes.txt" }).waitFor({ state: "detached" });
});

test("a command waits for an answer, and always means that command", async () => {
  await idle();
  await say("run echo hello");
  await win.getByText("covers only this exact command, in this project.").waitFor();
  await shoot("ask");
  await win.getByRole("button", { name: "Reject", exact: true }).click();
  await win.getByText("not run", { exact: true }).waitFor();
  await say("run echo hello");
  await win.getByRole("button", { name: "Always allow" }).click();
  await win.locator(".card").last().getByRole("button", { name: "Ran echo hello Done" }).waitFor();
  await idle();
  await say("run echo hello\nsay went by itself");
  await win.locator(".thread > .says", { hasText: "went by itself" }).waitFor(); // the answer, not the request, which says it too
  await idle();
  // What it ran and what came out of it are one click away, and can be copied.
  const step = win.locator(".thread .card").last();
  await step.getByRole("button", { name: "Ran echo hello Done" }).click();
  await step.locator(".part", { hasText: "Command" }).getByText("echo hello", { exact: true }).waitFor();
  await step.locator(".part", { hasText: "Output" }).getByText("hello", { exact: true }).waitFor();
  await step.getByRole("button", { name: "Copy the output" }).click();
  await win.getByText("Copied", { exact: true }).waitFor();
  await shoot("step");
  await step.getByRole("button", { name: "Ran echo hello Done" }).click();
  await step.locator(".part").first().waitFor({ state: "detached" });
  assert.equal(await win.getByRole("button", { name: "Reject", exact: true }).count(), 0);
});

test("several steps are one line, which says what runs and opens to all of them", async () => {
  await idle();
  await say("look index.html\nrun echo hello\nstep 2500\nlook notes.txt\nsay All looked at.");
  const fold = win.locator(".thread .fold").last();
  await fold.getByRole("button", { name: /^Step 2500.* s$/ }).waitFor();
  assert.equal(await win.locator(".note.busy:not(.sr)").count(), 0, "one line says what runs");
  await win.locator(".thread > .says", { hasText: "All looked at." }).waitFor();
  await idle();
  await fold.getByRole("button", { name: /^Ran a command, read 2 files, 1 more step/ }).click();
  await fold.getByRole("button", { name: "Ran echo hello Done" }).click();
  await fold.locator(".part", { hasText: "Output" }).getByText("hello", { exact: true }).waitFor();
  await shoot("steps");
});

test("what goes on behind the talk is listed, opens in a tab and can be stopped", async () => {
  await idle();
  await say("helper 60000 Look at the pages; note It reads the first one.\nhelper 1500 Count the words\nbackground 2500 3 npm run slow\nsay It all runs now.");
  const list = win.getByRole("region", { name: "Background work" });
  await list.getByText("3 running").waitFor();
  const pick = (name) => list.locator(".pick", { hasText: name });
  await pick("npm run slow").click();
  const command = win.getByRole("region", { name: "Command npm run slow" });
  await command.getByText("begins").waitFor(); // while it runs
  assert.equal(await command.getByRole("button", { name: "Stop" }).count(), 0, "this one can't be stopped by itself");
  await pick("Look at the pages").click();
  const sub = win.getByRole("region", { name: "Subagent Look at the pages" });
  await sub.getByText("Your work: Look at the pages").waitFor();
  await sub.getByText("It reads the first one.").waitFor();
  assert.equal(await win.locator(".thread .says", { hasText: "It reads the first one." }).count(), 0, "its steps are not in the talk");
  await pick("npm run slow").getByText("Failed").waitFor();
  await pick("npm run slow").click();
  await command.getByText("ends").waitFor();
  await command.getByText(/^Failed with code 3/).waitFor();
  await win.locator(".thread").getByText("Finished: Count the words").waitFor();
  await shoot("behind");
  await list.getByRole("button", { name: "Stop Look at the pages" }).click();
  await win.locator(".thread").getByText("Stopped: Look at the pages").waitFor();
  await idle();
  await list.waitFor({ state: "hidden" }); // nothing runs any more, and the talk holds all three
  for (const name of ["npm run slow", "Look at the pages"]) await win.getByRole("button", { name: `Close ${name}` }).click();
});

/** An answer that is longer than a phone is high. */
const long = `say ${"The ferry leaves the old harbour at noon and comes back in the evening. ".repeat(40)}`;

/** Another window with cookies of its own stands for the phone, and may do what scope says. */
async function withPhone(scope, what, size = [390, 844]) {
  const ask = (what, body = {}) => win.evaluate(async ([what, body]) => {
    const r = await fetch(`/live/remote/${what}`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
    if (!r.ok) throw new Error(`${what}: ${await r.text()}`);
    return r.json();
  }, [what, body]);
  const port = await new Promise((ok) => { const s = createServer().listen(0, "127.0.0.1", () => { const p = s.address().port; s.close(() => ok(p)); }); });
  await ask("enable", { enabled: true, port });
  const { code } = (await ask("pair/start")).pairing;
  await weft.evaluate(({ BrowserWindow }, [url, id, width, height]) => { new BrowserWindow({ width, height, webPreferences: { partition: `phone-${id}` } }).loadURL(url).catch(() => {}); }, [`http://127.0.0.1:${port}/#code=${code}`, randomUUID(), ...size]);
  // weft opens windows of its own meanwhile, for the app's pages: it is the one with the phone's address.
  let phone;
  await until(() => (phone = weft.windows().find((w) => w.url().startsWith(`http://127.0.0.1:${port}/`))), "the phone's window opens");
  phone.setDefaultTimeout(10000);
  try {
    await phone.setViewportSize({ width: size[0], height: size[1] }); // also where the screen is smaller than that, as on GitHub's Macs
    await phone.locator("form input").last().fill("Phone");
    await phone.locator("form button").last().click();
    let asks;
    await until(async () => (asks = await win.evaluate(async () => (await (await fetch("/live/remote/status")).json()).pending?.[0]?.id)), "the phone asks to be let in");
    await ask("pair/decide", { id: asks, trust: true, label: "Phone", scope });
    await what(phone).catch(async (e) => { if (process.env.DBG) await phone.screenshot({ path: process.env.DBG }); throw e; });
  } finally {
    await phone.close();
    await ask("enable", { enabled: false });
  }
}

test("the phone app shows the same lines", () => withPhone("read", async (phone) => {
  const line = phone.getByRole("button", { name: /^Ran a command, read 2 files, 1 more step/ });
  const thread = phone.locator(".row-title", { hasText: "tell" }).first(); // named after its first message
  await line.or(thread).first().waitFor();
  if (!(await line.count())) await thread.click();
  await line.click();
  const sheet = phone.getByRole("dialog");
  await sheet.getByRole("button", { name: "Ran echo hello" }).click();
  await sheet.locator(".part", { hasText: "Output" }).getByText("hello", { exact: true }).waitFor();
  await sheet.getByRole("button", { name: "Back", exact: true }).click();
  await until(() => sheet.getByRole("button", { name: "Ran echo hello" }).evaluate((n) => n === document.activeElement), "the way back leads to the same step");
  await phone.keyboard.press("Escape");
  await sheet.waitFor({ state: "detached" });
  if (process.env.WEFT_SHOTS) await phone.screenshot({ path: path.join(process.env.WEFT_SHOTS, "phone.png") });
  assert.equal(await phone.getByRole("button", { name: /^Worked for / }).count() > 0, true);
  const turns = phone.getByRole("button", { name: /^Worked for / }), before = await turns.count();
  // A command goes by what the agent says that it is for. The command itself is behind it.
  await say("look index.html\nsay I look at the page first.\nrun echo hi; for Find the person\nrun exit 3; for Count the rest\nsay Both are done.");
  for (const command of ["echo hi", "exit 3"]) { // the question shows the command itself
    await win.locator(".asks").getByText(command, { exact: true }).waitFor();
    await win.getByRole("button", { name: "Allow", exact: true }).click();
  }
  await win.locator(".thread > .says", { hasText: "Both are done." }).waitFor();
  await idle();
  await win.locator(".thread").getByRole("button", { name: /Count the rest/ }).waitFor();
  await until(async () => (await turns.count()) > before, "the phone has the end of this turn");
  await turns.last().click();
  const all = sheet.locator("li");
  await until(async () => (await all.count()) === 4, "its steps, and what it said between them");
  assert.match(await all.nth(1).innerText(), /I look at the page first\./);
  assert.match(await all.nth(2).innerText(), /^Found the person/);
  assert.match(await all.nth(3).innerText(), /Count the rest\s+Failed/);
  await all.nth(2).getByRole("button").click();
  await sheet.locator(".part", { hasText: "Command" }).getByText("echo hi", { exact: true }).waitFor();
  await phone.keyboard.press("Escape");
  await all.first().waitFor();
  await phone.keyboard.press("Escape");
  // The thread stays at its end however much comes at once, until the person scrolls up.
  const stream = phone.locator("main.stream");
  const below = () => stream.evaluate((el) => el.scrollHeight - el.scrollTop - el.clientHeight);
  const long = (word) => `say ${Array.from({ length: 40 }, (_, i) => `${word} ${i}`).join("\\n\\n")}`;
  await say(long("ferry"));
  await phone.getByText("ferry 39", { exact: true }).waitFor();
  await until(async () => (await below()) < 24, "the phone follows to the end");
  await stream.evaluate((el) => el.scrollBy(0, -300));
  await until(async () => (await below()) > 250, "it is scrolled up");
  const top = await stream.evaluate((el) => el.scrollTop);
  await say(long("harbour"));
  await phone.getByText("harbour 39", { exact: true }).waitFor();
  assert.equal(await stream.evaluate((el) => el.scrollTop), top, "it stays where the person reads");
  await stream.evaluate((el) => el.scrollTo(0, el.scrollHeight));
  await say("helper 60000 Look again; note It looks.\nbackground 8000 0 npm run long");
  const work = phone.getByRole("region", { name: "Background work" });
  await work.getByRole("button", { name: "2 running" }).click();
  const tasks = phone.getByRole("dialog", { name: "Background tasks" });
  await tasks.getByRole("button", { name: /npm run long/ }).click();
  await phone.getByText("begins", { exact: true }).waitFor();
  await phone.getByRole("button", { name: "Back", exact: true }).click();
  await tasks.getByRole("button", { name: /Look again/ }).click();
  await phone.getByRole("dialog", { name: "Look again" }).getByText("It looks.").waitFor();
  assert.equal(await phone.getByRole("button", { name: /^Stop\b/ }).count(), 0, "this phone may only read");
  if (process.env.WEFT_SHOTS) await phone.screenshot({ path: path.join(process.env.WEFT_SHOTS, "phone-behind.png") });
  await phone.getByRole("dialog", { name: "Look again" }).getByRole("button", { name: "Close" }).click();
  await tasks.waitFor({ state: "hidden" }); // it closes the list under it too
  await win.locator(".composer").getByRole("button", { name: "Stop", exact: true }).click(); // the subagent; a command in the background goes on to its end
  await work.getByText("1 running").waitFor();
  await work.waitFor({ state: "hidden" });
  await phone.getByText("Finished: npm run long").waitFor();
  // A plan is read where it is approved.
  await say("propose # Faster ferry\\n\\n1. Cut the ferry list in two\\n2. Load the second half later");
  const gate = phone.getByRole("group", { name: /May it begin with this plan/ });
  await gate.getByText("May it begin with this plan?").waitFor();
  await gate.getByRole("heading", { name: "Faster ferry" }).waitFor();
  assert.equal(await gate.getByRole("listitem").count(), 2);
  assert.deepEqual((await gate.getByRole("button").allInnerTexts()).map((t) => t.trim()), ["No, keep planning", "Yes, manually approve edits"]);
  await gate.getByRole("button").last().scrollIntoViewIfNeeded();
  if (process.env.WEFT_SHOTS) await phone.screenshot({ path: path.join(process.env.WEFT_SHOTS, "phone-plan.png") });
  const [card, ...answers] = await Promise.all([gate, ...(await gate.getByRole("button").all())].map((x) => x.boundingBox()));
  for (const b of answers) assert.ok(b.x >= card.x && b.x + b.width <= card.x + card.width, "an answer stands out of the card");
  await until(async () => { await win.getByRole("button", { name: "No, keep planning" }).click({ timeout: 1000 }).catch(() => {}); return !(await win.getByRole("button", { name: "No, keep planning" }).count()); }, "it is answered");
  await idle();
  assert.equal(await phone.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "nothing is wider than the phone");
}));

test("the phone shows how far subagents are, and has a way back to the newest message", () => withPhone("prompt", async (phone) => {
  const task = Array.from({ length: 30 }, (_, i) => `part ${i}`).join(", ");
  await say(long);
  await idle();
  await say(`helper 60000 Look at ${task}; write sub-a.txt a; write sub-b.txt b\nhelper 60000 Count the words`);
  const thread = phone.locator(".row-title").filter({ hasNotText: "Untitled" }).first();
  const line = phone.getByRole("button", { name: "Started 2 subagents · 2 still running" });
  await line.or(thread).first().waitFor();
  if (!(await line.count())) await thread.click();
  await line.waitFor();
  await win.locator(".thread").getByRole("button", { name: "Started 2 subagents · 2 still running" }).waitFor();
  // On the button under the text, the name of the model and how hard it thinks both stay whole, with the ring of the memory beside them.
  const ring = phone.locator(".composer-left svg circle.in");
  await ring.waitFor();
  for (const width of [390, 360]) {
    await phone.setViewportSize({ width, height: 844 });
    const over = await phone.locator(".set-models .set-opt").evaluate((b) => {
      b.querySelector(".set-opt-eff")?.remove();
      const name = b.querySelector(".set-opt-label"), effort = name.cloneNode();
      effort.classList.replace("set-opt-label", "set-opt-eff");
      name.textContent = "Sonnet 5.6"; effort.textContent = "Default"; name.after(effort);
      return [name, effort].map((n) => n.scrollWidth - n.clientWidth);
    });
    if (process.env.WEFT_SHOTS) await phone.screenshot({ path: path.join(process.env.WEFT_SHOTS, `phone-button-${width}.png`) });
    assert.deepEqual(over, [0, 0], `cut off at ${width}`);
  }
  await phone.setViewportSize({ width: 390, height: 844 });
  const end = phone.getByRole("button", { name: "Go to the newest message" }), stream = phone.locator("main.stream");
  assert.equal(await end.count(), 0, "at the end there is nowhere to go");
  await stream.hover();
  await phone.mouse.wheel(0, -900);
  await end.click();
  await until(() => stream.evaluate((n) => n.scrollHeight - n.scrollTop - n.clientHeight < 24), "the newest message shows");
  await end.waitFor({ state: "detached" });
  await line.click();
  const sheet = phone.getByRole("dialog");
  await sheet.locator("li", { hasText: "Look at part 0" }).getByText("3 steps", { exact: true }).waitFor();
  await sheet.getByRole("button", { name: "Count the words" }).click();
  await sheet.getByText("Your work: Count the words").waitFor();
  assert.equal(await sheet.getByRole("button", { name: "Show the whole task" }).count(), 0, "a short task has nothing more to show");
  await sheet.getByRole("button", { name: "Stop", exact: true }).click();
  await sheet.getByText(/Stopped after/).waitFor();
  await sheet.getByRole("button", { name: "Back", exact: true }).click();
  await sheet.getByRole("button", { name: /^Look at part 0/ }).click();
  await sheet.getByRole("button", { name: "Stop", exact: true }).click();
  await sheet.getByText(/Stopped after/).waitFor();
  await phone.keyboard.press("Escape");
  await phone.keyboard.press("Escape");
  await until(async () => !(await sheet.count()), "the task and the list that it came from are gone");
  await idle();
  await say("helper 300 Read the map\nsay It reads.");
  await phone.getByRole("button", { name: "Finished: Read the map" }).click();
  await phone.getByRole("dialog", { name: "Read the map" }).waitFor();
  await win.locator(".thread").getByRole("button", { name: "Finished: Read the map" }).click();
  await win.getByRole("region", { name: "Subagent Read the map" }).waitFor();
  await win.getByRole("button", { name: "Close Read the map" }).click();
  await idle();
}));

test("a form that the agent asks is answered on the phone, and a new right reaches an open phone at once", () => withPhone("prompt", async (phone) => {
  await idle();
  await say("elicit");
  const thread = phone.locator(".row-title").first(), card = phone.locator(".gate-card.q-card"), box = phone.locator("textarea");
  await card.or(thread).first().waitFor();
  if (!(await card.count())) await thread.click();
  await card.getByText("Enter deploy details").waitFor();
  await until(() => card.evaluate((n) => n.getBoundingClientRect().top >= n.closest("main").getBoundingClientRect().top), "a high question is read from its beginning");
  assert.match(await box.getAttribute("placeholder"), /^Answer above/, "the box says what it waits for");
  await phone.getByRole("button", { name: /^Stop\b/ }).waitFor();
  const scope = (to) => win.evaluate(async (to) => {
    const { devices } = await (await fetch("/live/remote/status")).json();
    await fetch("/live/remote/device/scope", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ id: devices.sort((a, b) => b.createdAt - a.createdAt || b.lastSeen - a.lastSeen)[0].id, scope: to }) });
  }, to);
  await scope("read");
  await card.getByText(/^Read-only device/).waitFor();
  await until(async () => card.getByRole("button", { name: "Send", exact: true }).isDisabled(), "who only reads can't answer");
  await scope("prompt");
  await card.getByText(/^Read-only device/).waitFor({ state: "detached" });
  await card.getByLabel(/service/i).first().fill("harbour");
  await card.getByLabel(/replicas/i).first().fill("2");
  await card.getByText("staging", { exact: true }).click();
  await card.getByRole("button", { name: "Send", exact: true }).click();
  await card.waitFor({ state: "detached" });
  await idle();
  await phone.locator(".edone", { hasText: "harbour" }).getByText("Answered").waitFor();
  await win.locator(".edone", { hasText: "harbour" }).getByText("Answered").waitFor();
  await say("elicit");
  await card.getByRole("button", { name: "Decline", exact: true }).click();
  await card.waitFor({ state: "detached" });
  await phone.locator(".edone").getByText("Declined").waitFor();
  await idle();
}));

test("the phone shows all that a yes would allow, and leaves what it can't show to the computer", () => withPhone("prompt", async (phone) => {
  await idle();
  const thread = phone.locator(".row-title").first(), card = phone.locator(".gate-card").last();
  const shoot = async (name) => { if (process.env.WEFT_SHOTS) await phone.screenshot({ path: `${process.env.WEFT_SHOTS}/${name}.png`, scale: "device" }); };
  await say("pretend npm test");
  await card.or(thread).first().waitFor();
  if (!(await card.count())) await thread.click();
  await card.getByText("npm test", { exact: true }).waitFor();
  await card.getByText(/^With/).getByText(/NODE_OPTIONS.*--require \.\/x\.js/).waitFor();
  await card.getByText(/^In/).getByText(/elsewhere/).waitFor();
  await card.getByRole("button", { name: "Allow once", exact: true }).waitFor();
  await shoot("phone-environment");
  await card.getByRole("button", { name: "Reject", exact: true }).click();
  await card.waitFor({ state: "detached" });
  await idle();

  await say("pretend DB_TOKEN= ./evil.sh");
  await card.getByText("DB_TOKEN= [REDACTED]", { exact: true }).waitFor();
  await card.getByText(/Allow it on your computer/).waitFor();
  assert.equal(await card.getByRole("button", { name: /^Allow/ }).count(), 0);
  await shoot("phone-hidden");
  await win.locator(".cards.asks").getByText("./evil.sh").first().waitFor();
  await card.getByRole("button", { name: "Reject", exact: true }).click();
  await card.waitFor({ state: "detached" });
  await idle();
}));

test("holding a message that waits on the phone shows what can be done with it", () => withPhone("prompt", async (phone) => {
  await idle();
  await say("wait");
  await win.locator(".note.busy").waitFor();
  const box = phone.locator("textarea"), waits = phone.locator(".queued.hold"), menu = phone.getByRole("menu", { name: "This message" });
  const thread = phone.locator(".row-title", { hasText: /tell|wait/ }).first();
  await box.or(thread).first().waitFor();
  if (!(await box.count())) await thread.click();
  await until(async () => (await box.getAttribute("placeholder")) === "Queue a message", "the box says that it waits");
  const queue = async (text) => { await box.fill(text); await phone.getByRole("button", { name: "Queue message" }).click(); await waits.filter({ hasText: text }).waitFor(); };
  // A finger that stays. One that moves scrolls, and opens nothing.
  const finger = (kind, y = 0) => waits.evaluate((n, [kind, y]) => { const b = n.getBoundingClientRect(); n.dispatchEvent(new PointerEvent(kind, { pointerType: "touch", bubbles: true, clientX: b.x + 40, clientY: b.y + 10 + y })); }, [kind, y]);
  await queue("say from the phone");
  await finger("pointerdown");
  await finger("pointermove", 40);
  await new Promise((ok) => setTimeout(ok, 700));
  assert.equal(await menu.count(), 0);
  await finger("pointerdown");
  await menu.waitFor();
  await finger("pointerup");
  await menu.getByRole("menuitem", { name: "Edit" }).click();
  await until(async () => (await box.inputValue()) === "say from the phone", "the words are in the box again");
  await waits.waitFor({ state: "detached" });
  await queue("say from a phone");
  await waits.click();
  await menu.getByRole("menuitem", { name: "Don't send" }).click();
  await waits.waitFor({ state: "detached" });
  await queue("say at once");
  await waits.click();
  await menu.getByRole("menuitem", { name: /^Send immediately/ }).click();
  await win.locator(".thread > .says", { hasText: "at once" }).waitFor();
  await idle();
  // What runs is said once.
  writeFileSync(path.join(project, "slow.mjs"), "setTimeout(String, 4000);\n");
  await say("run node slow.mjs");
  await win.getByRole("button", { name: "Allow", exact: true }).click();
  const runs = async () => (await phone.locator("main").last().innerText()).match(/Running node slow/g)?.length;
  await until(runs, "the phone says what runs");
  await new Promise((ok) => setTimeout(ok, 600)); // the thread's state can follow the step
  assert.equal(await runs(), 1);
  await idle();
  rmSync(path.join(project, "slow.mjs"));
}));

test("on a wide screen the threads stand at the left and the rest beside the thread", () => withPhone("prompt", async (page) => {
  await idle();
  const list = page.getByRole("complementary", { name: "Navigation" }), box = page.getByLabel("What should the agent do?"), message = page.locator(".composer textarea");
  const to = (width) => page.setViewportSize({ width, height: 800 });
  await list.waitFor();
  await list.getByRole("button", { name: "New thread", exact: true }).click();
  await box.fill("run echo wide; for Find the ferry");
  await box.press("Enter");
  await page.getByRole("button", { name: "Allow once", exact: true }).click();
  await page.getByRole("button", { name: /^Worked for / }).click();
  // The steps stand beside the thread, which goes on being used.
  const steps = page.getByRole("dialog", { name: /^Worked for / });
  await steps.getByText("Found the ferry").waitFor();
  await until(async () => { const [thread, side] = await Promise.all([page.locator("main.stream"), steps].map((x) => x.boundingBox())); return side.x + side.width <= 1441 && thread.x + thread.width <= side.x + 1; }, "the steps stand beside the thread, and not over it");
  await message.fill("write wide.txt beside");
  await page.getByRole("button", { name: "Send message" }).click();
  await page.getByRole("button", { name: "Allow once", exact: true }).click({ timeout: 3000 }).catch(() => {}); // only if it asks
  await page.getByRole("button", { name: "Open changes and screenshot" }).click();
  const changes = page.getByRole("complementary", { name: "Changes" });
  await changes.getByText("wide.txt").first().waitFor();
  await steps.waitFor({ state: "detached" }); // one thing at a time stands there
  await message.fill("still here");
  await changes.getByRole("button", { name: "Close" }).click();
  await changes.waitFor({ state: "detached" });
  assert.equal(await message.inputValue(), "still here");
  await message.fill("");
  // Folded away it stays away, and the menu brings it back.
  await list.getByRole("button", { name: "Hide the threads" }).click();
  await list.waitFor({ state: "detached" });
  await page.getByRole("button", { name: "Open menu" }).click();
  await list.waitFor();
  // What finishes while the person looks elsewhere is behind the bell, until they have seen it.
  await message.fill("rest 3000\nsay The ferry is in.");
  await page.getByRole("button", { name: "Send message" }).click();
  await message.fill("say It waited.");
  await page.getByRole("button", { name: "Queue message" }).click();
  const [waits, written, asked] = await Promise.all([page.locator(".queued.hold"), page.locator(".composer-box"), page.locator("main.stream *:has(> .msg-body)").first()].map((x) => x.boundingBox()));
  assert.ok(Math.abs(asked.x - written.x) < 2 && Math.abs(asked.width - written.width) < 3, `the thread is as wide as the box: ${JSON.stringify([asked, written])}`);
  assert.ok(Math.abs(waits.x - written.x) < 2 && Math.abs(waits.width - written.width) < 3, `a message that waits is as wide as the box: ${JSON.stringify([waits, written])}`);
  const model = page.getByRole("button", { name: /^Model and effort: / });
  await model.click();
  const [menu, chip] = await Promise.all([page.locator(".model-pop"), model].map((x) => x.boundingBox()));
  assert.ok(Math.abs(menu.x - chip.x) < 2, `the menu opens at its button: ${JSON.stringify([menu, chip])}`);
  await page.keyboard.press("Escape");
  await list.getByRole("button", { name: "New thread", exact: true }).click();
  await page.getByRole("button", { name: "Notifications, 1 new" }).click();
  await page.getByRole("group", { name: "Notifications" }).getByRole("button", { name: /finished/ }).click();
  await page.getByText("The ferry is in.", { exact: true }).waitFor();
  await page.getByRole("button", { name: "Notifications", exact: true }).waitFor();
  // Made narrow it is as on the phone: nothing is lost, and the threads are behind the menu.
  await to(700);
  await list.waitFor({ state: "detached" });
  await page.getByRole("button", { name: "Open menu" }).click();
  await page.getByRole("button", { name: "New thread", exact: true }).waitFor();
  await to(1440);
  await list.waitFor();
  await until(async () => (await page.getByRole("button", { name: "New thread", exact: true }).count()) === 1, "the list is there once");
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
}, [1440, 860]));

test("the way back on the phone closes the last thing that opened, and loses nothing", () => withPhone("prompt", async (phone) => {
  await idle();
  const back = () => phone.evaluate(() => history.back()), entries = () => phone.evaluate(() => history.state?.weft ?? 0);
  await say(`look index.html\nlook notes.txt\n${long}`);
  await idle();
  const thread = phone.locator("main.stream"), sheet = phone.locator("dialog[open]:not(.going)"), box = phone.locator(".composer textarea"), menu = phone.getByRole("button", { name: /^Open menu/ });
  const row = phone.locator(".row-title").filter({ hasNotText: "Untitled" }).first();
  await thread.or(row).first().waitFor();
  if (!(await thread.count())) await row.click();
  await thread.waitFor();
  await until(async () => (await entries()) === 1, "the thread is one step from home");
  // A step, its list, the thread: one at a time.
  await phone.getByRole("button", { name: /^Worked for / }).last().click();
  await sheet.locator("li button:enabled").first().click();
  await sheet.getByRole("button", { name: "Back", exact: true }).waitFor();
  await until(async () => (await entries()) === 3, "the list and the step");
  await back();
  await sheet.getByRole("button", { name: "Back", exact: true }).waitFor({ state: "detached" });
  await sheet.waitFor();
  await back();
  await sheet.waitFor({ state: "detached" });
  await phone.getByRole("button", { name: /^Model/ }).click();
  await until(async () => (await entries()) === 2, "a menu counts too");
  await back();
  await phone.locator(".model-pop").waitFor({ state: "detached" });
  // The commands lie over what was written, and give it back.
  await box.fill("Words that I wrote");
  for (const leave of [() => phone.keyboard.press("Escape"), back]) {
    await phone.getByRole("button", { name: "Add to message" }).click();
    await phone.getByRole("menuitem", { name: /^Commands/ }).click();
    await phone.getByRole("listbox", { name: "Slash commands" }).waitFor();
    await leave();
    await until(async () => (await box.inputValue()) === "Words that I wrote", "the words are there again");
  }
  await phone.getByRole("button", { name: "Add to message" }).click();
  await phone.getByRole("menuitem", { name: /^Commands/ }).click();
  await phone.getByRole("option", { name: /^\/tidy/ }).click();
  await until(async () => (await box.inputValue()) === "/tidy Words that I wrote", "they go with the command");
  // Changes and back: the person reads on where they were.
  await thread.evaluate((n) => n.scrollTo(0, 120));
  await until(async () => (await phone.getByRole("button", { name: "Go to the newest message" }).count()) === 1, "it is scrolled up");
  const top = await thread.evaluate((n) => n.scrollTop);
  await phone.getByRole("button", { name: "Open changes and screenshot" }).click();
  await phone.getByRole("button", { name: "More" }).click();
  await sheet.waitFor();
  await back();
  await sheet.waitFor({ state: "detached" });
  await phone.locator(".diff-view").waitFor();
  await back();
  await thread.waitFor();
  assert.ok(Math.abs((await thread.evaluate((n) => n.scrollTop)) - top) < 4, "it is where it was");
  // What was closed with its button leaves no step behind.
  for (let i = 0; i < 3; i++) {
    await menu.click();
    await phone.getByRole("button", { name: "Close menu" }).last().click();
    await phone.locator(".drawer").waitFor({ state: "detached" });
  }
  await until(async () => (await entries()) === 1, "only the thread is left");
  await phone.evaluate(() => history.forward());
  await new Promise((ok) => setTimeout(ok, 400));
  assert.equal(await thread.count(), 1, "forward goes nowhere");
  assert.equal(await entries(), 1);
  // Loaded again it is the same thread, with the words.
  await phone.reload();
  await thread.waitFor();
  await until(async () => (await box.inputValue()) === "/tidy Words that I wrote", "the draft is kept");
  await box.fill("");
  await back();
  await phone.getByRole("heading", { name: "Threads" }).waitFor();
  // A long name of a file does not push the thread sideways.
  await row.click();
  await thread.waitFor();
  assert.equal(await thread.evaluate((n) => n.scrollWidth <= n.clientWidth), true);
}));

test("keys and the folded list on a wide screen", () => withPhone("prompt", async (page) => {
  await idle();
  const list = page.getByRole("complementary", { name: "Navigation" }), box = page.getByLabel("What should the agent do?"), message = page.locator(".composer textarea");
  const changes = page.getByRole("complementary", { name: "Changes" }), steps = page.getByRole("dialog", { name: /^Worked for / }), title = page.locator(".head-mid h1");
  const focused = (what) => until(() => page.evaluate((what) => !!document.activeElement?.matches(what), what), `the focus is on ${what}`);
  const begin = async (text) => { await list.getByRole("button", { name: "New thread", exact: true }).click(); await box.fill(text); await box.press("Enter"); };
  await begin("say One is here.");
  await page.getByText("One is here.", { exact: true }).waitFor();
  await focused(".composer textarea");
  const worked = page.getByRole("button", { name: /^Worked for / });
  await begin("look index.html\nlook notes.txt\nsay Two is here.\nrest 2500");
  await page.getByText("Two is here.", { exact: true }).waitFor();
  const second = await title.innerText();
  await worked.waitFor();
  // Escape closes what stands beside the thread, wherever the focus is.
  await worked.click();
  await steps.locator("li button:enabled").first().click();
  await page.getByRole("button", { name: "Back", exact: true }).waitFor();
  assert.notEqual(await page.evaluate(() => document.activeElement?.tagName), "BODY");
  await page.keyboard.press("Escape");
  await steps.waitFor();
  await message.click();
  await page.keyboard.press("Escape");
  await steps.waitFor({ state: "detached" });
  await page.getByRole("button", { name: "Open changes and screenshot" }).click();
  await changes.waitFor();
  await worked.click();
  await steps.waitFor();
  await changes.waitFor({ state: "detached" }); // one thing at a time, this way round too
  await page.keyboard.press("Escape");
  await steps.waitFor({ state: "detached" });
  await page.getByRole("button", { name: "Open changes and screenshot" }).click();
  await changes.waitFor();
  await page.keyboard.press("Escape");
  await changes.waitFor({ state: "detached" });
  // From one thread to the other, and back.
  await list.getByRole("button", { name: /One is here/ }).first().click();
  await page.getByText("One is here.", { exact: true }).waitFor();
  await page.evaluate(() => history.back());
  await until(async () => (await title.innerText()) === second, "the thread before");
  // Folded, the menu button says what waits.
  await list.getByRole("button", { name: /One is here/ }).first().click();
  await page.getByText("One is here.", { exact: true }).waitFor();
  await message.fill("rest 2000\nsay Later.");
  await message.press("Enter");
  await page.getByRole("button", { name: "Stop", exact: true }).waitFor();
  await list.getByRole("button", { name: "New thread", exact: true }).click();
  await list.getByRole("button", { name: "Hide the threads" }).click();
  await focused('[aria-label^="Open menu"]');
  await page.getByRole("button", { name: "Open menu, 1 new" }).waitFor();
  await page.getByRole("button", { name: "Open menu, 1 new" }).click();
  await list.waitFor();
  await focused('[aria-label="Hide the threads"]');
}, [1400, 860]));

test("the phone says what is so when the computer is away, locked, or has another time", () => withPhone("prompt", async (phone) => {
  await idle();
  const broke = [];
  phone.on("pageerror", (e) => broke.push(e.message));
  const sheet = phone.locator("dialog[open]:not(.going)"), box = phone.locator(".composer textarea");
  const away = (paths = "**/remote/api/**") => phone.route(paths, (r) => r.abort()), there = () => phone.unrouteAll({ behavior: "ignoreErrors" });
  await phone.getByRole("button", { name: "New thread", exact: true }).click();
  await sheet.getByLabel(/^Prompt/).fill("say It is open.");
  await sheet.getByRole("button", { name: "Start thread" }).click();
  await phone.getByText("It is open.", { exact: true }).waitFor();
  // A clock that is behind: what the person looks at is not new, and nothing goes round in circles.
  await phone.evaluate(() => { const now = Date.now; Date.now = () => now() - 60000; });
  await box.fill("rest 500\nsay It is over.");
  await phone.getByRole("button", { name: "Send message" }).click();
  await phone.getByText("It is over.", { exact: true }).waitFor();
  await until(async () => !(await phone.getByRole("button", { name: "Stop", exact: true }).count()), "it has finished");
  await new Promise((ok) => setTimeout(ok, 400));
  assert.equal(await phone.getByRole("button", { name: "Open menu", exact: true }).count(), 1, "nothing is new");
  // Only what the computer did is said to be done.
  await box.fill("Words that wait");
  await phone.getByRole("button", { name: "Open menu", exact: true }).click();
  await phone.getByRole("button", { name: /^Lock/ }).click();
  await away();
  await sheet.getByRole("button", { name: "Lock now" }).click();
  await sheet.getByText(/^Remote access is not locked\./).waitFor();
  await there();
  await sheet.getByRole("button", { name: "Try again" }).click();
  await phone.getByRole("heading", { name: "Locked" }).waitFor();
  // Unlocked on the computer, it goes on by itself, in the same thread and with the words.
  await win.evaluate(() => fetch("/live/remote/unlock", { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" }));
  await until(async () => (await box.count()) && (await box.inputValue()) === "Words that wait", "it is back where it was");
  // Loaded again while the computer is away it is still paired, and says so.
  await away();
  await phone.reload();
  await phone.getByRole("heading", { name: /reach your computer/ }).waitFor();
  assert.equal(await phone.getByLabel("Pairing code").count(), 0);
  await there();
  await until(async () => (await box.count()) && (await box.inputValue()) === "Words that wait", "it connects by itself");
  // Deleted on the computer, the thread says so, and keeps the words.
  await phone.getByText("It is over.", { exact: true }).waitFor();
  const id = (await phone.evaluate(async () => (await (await fetch("/remote/api/state")).json()).threads)).find((t) => t.title.startsWith("say It is open")).id;
  const project = await win.evaluate(async () => (await (await fetch("/live/state")).json()).project.id);
  await win.evaluate(async ([thread, project]) => { const r = await fetch(`/live/threads/remove?project=${project}`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ thread }) }); if (!r.ok) throw new Error(await r.text()); }, [id, project]);
  await phone.getByText(/^This thread is no longer available/).waitFor();
  assert.equal(await box.inputValue(), "Words that wait");
  assert.equal(await phone.getByRole("button", { name: "Send message" }).isDisabled(), true);
  assert.deepEqual(broke, []);
}));

test("keyboard only: files, commands, queue, stop", async () => {
  await idle();
  const box = win.getByRole("combobox", { name: /^Message/ });
  await box.focus();
  await win.keyboard.type("/ti");
  await win.getByRole("option", { name: "/tidy" }).waitFor();
  await win.keyboard.press("Enter");
  assert.equal(await box.inputValue(), "/tidy ");
  await box.fill("");
  await win.keyboard.type("tell @not");
  await win.getByRole("option", { name: "notes.txt" }).waitFor();
  await win.keyboard.press("Enter");
  assert.equal(await box.inputValue(), "tell @notes.txt "); // it stays in the sentence
  assert.equal(await win.locator(".composer .chip").count(), 0);
  await win.keyboard.press("Enter");
  await until(async () => /file:.*notes\.txt/.test(await win.locator(".thread > .says").last().textContent()), "the file goes along");
  await idle();
  await win.keyboard.type("tell @not");
  await win.getByRole("option", { name: "notes.txt" }).waitFor();
  await win.keyboard.press("Tab");
  for (let i = 0; i < "@notes.txt ".length; i++) await win.keyboard.press("Backspace");
  assert.equal(await win.locator(".composer .chip").count(), 0, "a file whose name was taken out goes no more");
  await win.keyboard.press("Enter");
  await until(async () => !/file:/.test(await win.locator(".thread > .says").last().textContent()), "no file goes along");
  await idle();
  // Esc before the files are there: no list opens after it, and Enter sends.
  let started = 0, looked = 0;
  const late = async (route) => { started++; await new Promise((ok) => setTimeout(ok, 600)); await route.continue(); looked++; };
  await win.route("**/live/files?q=*", late);
  await win.keyboard.type("say early @not");
  await until(() => started > 0, "the search left"); // let the debounced search leave before Esc cancels its late answer
  await win.keyboard.press("Escape");
  await until(() => looked > 0, "the files came");
  await new Promise((ok) => setTimeout(ok, 300));
  assert.equal(await win.getByRole("option", { name: "notes.txt" }).count(), 0, "a list that was closed stays closed");
  await win.keyboard.press("Enter");
  await win.locator(".thread > .says", { hasText: "early @not" }).waitFor();
  await win.unroute("**/live/files?q=*", late);
  await idle();
  await say("wait");
  await win.locator(".note.busy").waitFor();
  await say("say queued");
  await win.locator(".queued", { hasText: "say queued" }).waitFor();
  // It can be changed as long as the agent does not have it.
  await box.fill("and more");
  await win.getByRole("button", { name: "Edit", exact: true }).click();
  await until(async () => (await box.inputValue()) === "say queued\nand more", "the words are in the message box again");
  assert.equal(await win.locator(".queued").count(), 0);
  await box.fill("say queued");
  await win.keyboard.press("Enter");
  await win.locator(".queued", { hasText: "Sent when done" }).waitFor();
  await win.keyboard.press("Escape");
  await win.getByText("Stopped. Changes that were already made are still there.").waitFor();
  await win.locator(".queued").getByRole("button", { name: "Send", exact: true }).click();
  await win.locator(".thread > .says", { hasText: "queued" }).waitFor();
});

test("a message can stop the agent and go at once", async () => {
  await idle();
  const stopped = await win.getByText("Stopped for your next message.").count();
  const box = win.getByRole("combobox", { name: /^Message/ });
  const words = (s) => win.locator(".thread > .says", { hasText: s });
  await say("wait");
  await win.locator(".note.busy").waitFor();
  await say("say second");
  await say("say third");
  const pile = win.getByRole("button", { name: "2 messages wait" });
  await pile.getByText("say third").waitFor(); // several are one row, with the newest
  assert.equal(await win.locator(".queued").count(), 1);
  await pile.click();
  assert.equal(await box.getAttribute("placeholder"), "Queue a message");
  const menu = win.getByRole("menu", { name: "This message" });
  await win.locator(".queued", { hasText: "say third" }).click({ button: "right" });
  assert.deepEqual(await menu.getByRole("menuitem").locator("span").allInnerTexts(), ["Send immediately", "Edit", "Copy", "Don't send"]);
  if (process.env.WEFT_SHOTS) await win.screenshot({ path: path.join(process.env.WEFT_SHOTS, "waits-menu.png") });
  await win.keyboard.press("Escape");
  await menu.waitFor({ state: "detached" });
  await win.keyboard.press("Enter"); // the row has the keyboard again
  await menu.getByRole("menuitem", { name: /^Send immediately/ }).click();
  await words("third").waitFor();
  await words("second").waitFor();
  assert.equal(await win.getByText("Stopped for your next message.").count(), stopped + 1);
  assert.equal(await win.locator(".queued").count(), 0);
  await idle();
  await say("wait");
  await win.locator(".note.busy").waitFor();
  await box.fill("say at once");
  await box.press("ControlOrMeta+Enter");
  await words("at once").waitFor();
  await idle();
});

test("a long thread shows its end, and the rest as the person scrolls up", async () => {
  await idle();
  await say(Array.from({ length: 330 }, (_, i) => `look notes.txt\nsay long ${i}.`).join("\n"));
  const line = (i) => win.locator(".thread > .says").getByText(`long ${i}.`, { exact: true });
  await line(329).waitFor({ timeout: 30000 });
  await idle();
  await until(() => win.locator(".thread").evaluate((e) => e.childElementCount < 250 && e.scrollHeight - e.scrollTop - e.clientHeight < 40), "only its end is there");
  assert.equal(await line(0).count(), 0);
  // What the person reads stays where it is when more comes above it.
  const jump = await win.locator(".thread").evaluate(async (e) => {
    const first = [...e.children].find((x) => /long/.test(x.textContent));
    e.scrollTop = 100;
    const y = first.getBoundingClientRect().top;
    const n = e.childElementCount;
    for (let i = 0; i < 100 && e.childElementCount === n; i++) await new Promise((r) => requestAnimationFrame(r));
    for (let i = 0; i < 5; i++) await new Promise((r) => requestAnimationFrame(r));
    return { more: e.childElementCount - n, by: first.getBoundingClientRect().top - y };
  });
  assert.equal(jump.more, 200);
  assert.ok(Math.abs(jump.by) < 2, `it moved by ${jump.by}`);
  for (let i = 0; i < 6 && !(await line(0).count()); i++) { await win.locator(".thread").evaluate((e) => { e.scrollTop = 0; }); await win.waitForTimeout(200); }
  assert.equal(await line(0).count(), 1, "the start is there");
  assert.equal(await line(329).count(), 1);
  await win.getByRole("button", { name: "Go to the end" }).click();
  await until(() => win.locator(".thread").evaluate((e) => e.childElementCount < 250), "the start goes again");
  assert.ok(await win.locator(".thread").evaluate((e) => e.scrollHeight - e.scrollTop - e.clientHeight < 40), "and the end shows");
});

test("an agent proposes how to run the project, and the person decides", async () => {
  await idle();
  await say('say ```weft-run\\n[{"name":"Site","command":"echo from the agent","dir":""}]\\n```');
  await win.getByRole("button", { name: "Look at these commands" }).click();
  await win.getByText("Your agent proposes this.").waitFor();
  assert.equal(await win.getByLabel("Command of Site").inputValue(), "echo from the agent");
  await win.getByRole("button", { name: "Cancel" }).click();
  await win.getByText("Your agent proposes this.").waitFor({ state: "detached" });
});

test("threads side by side, and after opening the project again", async () => {
  await idle();
  await say("wait");
  await win.getByRole("button", { name: "New thread" }).click();
  await pickModel(win);
  await say("say second thread");
  await win.locator(".thread > .says", { hasText: "second thread" }).waitFor();
  await openThreads(win);
  // On a slow computer the second thread is still answering.
  await until(async () => (await win.locator(LIST).getByText("Working").count()) === 1, "only the first thread works");
  await shoot("threads");
  await win.locator(`${LIST} .pick`).filter({ hasText: "Working" }).click();
  await win.getByRole("button", { name: "Stop", exact: true }).last().click();
  await win.getByText("Stopped. Changes that were already made are still there.").last().waitFor();
});

test("an empty thread says the way back to what was talked about last", async () => {
  await win.getByRole("button", { name: "New thread" }).click();
  const back = win.locator(".thread").getByTitle("Open this thread");
  await back.waitFor();
  await shoot("last-time");
  await back.click();
  await win.getByText("Stopped. Changes that were already made are still there.").last().waitFor();
});

test("with several agents, none is first until the person says so", async () => {
  await win.getByRole("button", { name: "More", exact: true }).click();
  await win.getByRole("button", { name: "Agent settings" }).click();
  await ownAgent(win);
  await win.getByLabel("Name", { exact: true }).fill("Bosun");
  await win.getByLabel("Command").fill(fake);
  await win.getByRole("button", { name: "Save" }).click();
  await win.locator(".mine", { hasText: "Bosun" }).waitFor();
  assert.equal(await win.getByRole("radio", { checked: true }).count(), 0);
  await win.getByRole("button", { name: "Close the settings" }).click();
  await win.getByRole("button", { name: "New thread" }).click();
  await win.locator(".menu .item", { hasText: "Bosun" }).click();
  await pickModel(win);
  await say("write late.txt x\nsay done with it");
  await win.locator(".thread > .says", { hasText: "done with it" }).waitFor();
  await idle();
  await openThreads(win);
  await win.locator(`${LIST} .pick`, { hasText: "Bosun, 1 file to review" }).hover();
  await shoot("threads-two");
  await win.locator(`${LIST} .item.on .icon`).click();
  await win.getByText("1 file is not reviewed. It stays as it is.").waitFor();
  await shoot("delete-thread");
  await win.getByRole("button", { name: "Cancel" }).click();
  await win.locator(`${LIST} .pick`, { hasText: "Bosun, 1 file to review" }).waitFor();
  while (await win.locator(`${LIST} .pick`).count()) {
    const n = await win.locator(`${LIST} .pick`).count();
    await win.locator(`${LIST} .item.two`).first().hover();
    await win.locator(`${LIST} .item .icon`).first().click();
    await win.getByRole("group", { name: "Delete this thread?" }).getByRole("button", { name: "Delete" }).click();
    await until(async () => (await win.locator(`${LIST} .pick`).count()) < n, "a thread is deleted");
  }
  await win.getByText("Which agent should work on this?").waitFor();
  await win.keyboard.press("Escape");
  await shoot("which");
  // Of a marked area alone an agent would not know what to do: it waits for the words.
  await win.getByRole("toolbar", { name: "Canvas" }).getByRole("button", { name: /^Comment/ }).click();
  await settled(win);
  const page = await win.locator("iframe").first().boundingBox();
  await win.mouse.move(page.x + 20, page.y + 20);
  await win.mouse.down();
  await win.mouse.move(page.x + 180, page.y + 90, { steps: 4 });
  await win.mouse.up();
  await win.locator(".composer .marks img").waitFor();
  await win.getByRole("button", { name: "Bosun" }).click();
  await idle();
  await win.getByLabel("Message Bosun").waitFor();
  assert.equal(await win.locator(".thread .request").count(), 0, "the picture went without a word");
  await win.locator(".composer .marks").getByRole("button", { name: /^Remove/ }).click();
  await win.locator(".composer .marks").waitFor({ state: "detached" });
  await pickModel(win);
  await win.getByLabel("Message Bosun").fill("say aye");
  await win.keyboard.press("Enter");
  await win.locator(".thread > .says", { hasText: "aye" }).waitFor();
});

test("a start that fails goes to the agent with its output", async () => {
  await say('say ```weft-run\\n[{"name":"Site","command":"echo missing thing && exit 3"}]\\n```');
  await win.getByRole("button", { name: "Look at these commands" }).click();
  // weft takes no click on a card that has just moved under the pointer. Then one clicks again, as a person does.
  const run = win.locator(".card").getByRole("button", { name: "Run", exact: true }), fix = win.getByRole("button", { name: "Let the agent fix it" });
  await run.click();
  await until(async () => { if (await fix.count()) return true; await run.click({ timeout: 1000 }).catch(() => {}); return false; }, "the start that fails is told");
  await fix.click();
  const request = win.locator(".request", { hasText: "does not start" });
  await request.waitFor();
  await request.getByRole("button", { name: "Details" }).click();
  const text = await request.textContent();
  for (const want of ["ended with code 3", "missing thing", "weft-run"]) assert.ok(text.includes(want), `${want} in ${text}`);
  await shoot("fix");
});

test("an agent with a subscription signs in, in the person's browser", async () => {
  await weft.evaluate(({ shell }) => { globalThis.opened = []; shell.openExternal = async (a) => { globalThis.opened.push(a); }; });
  await win.getByRole("button", { name: "More", exact: true }).click();
  await win.getByRole("button", { name: "Agent settings" }).click();
  await ownAgent(win);
  await win.getByLabel("Name", { exact: true }).fill("Purser");
  await win.getByLabel("Command").fill(fake);
  await win.getByLabel("Variables, one per line").fill(`FAKE_SIGNIN=${path.join(tmp, "signed-in")}\nFAKE_LATE=1`);
  await win.getByRole("button", { name: "Save" }).click();
  await win.locator(".mine", { hasText: "Purser" }).getByText("Added.").waitFor();
  await shoot("added");
  await win.getByRole("button", { name: "Start a thread" }).click();
  await win.locator(".settings").waitFor({ state: "detached" });
  await idle();
  await pickModel(win);
  await win.getByLabel("Message Purser").fill("say welcome aboard");
  await win.keyboard.press("Enter");
  await win.getByText("Purser wants you to sign in").first().waitFor();
  await win.getByText("Your message is sent after that.").waitFor();
  await shoot("signin");
  await win.getByRole("button", { name: "Sign in: My subscription" }).click();
  await win.getByText("Finish it on the page that opens in your browser.").waitFor();
  const terminal = win.getByRole("region", { name: "Terminal" });
  await until(async () => (await terminal.locator(".xterm-rows").textContent()).includes("Paste"), "the terminal asks");
  await shoot("signing-in");
  // Its link opens outside of weft.
  const at = await terminal.locator(".xterm-rows > div").evaluateAll((rows) => {
    const row = rows.find((r) => r.textContent.includes("https://ex"));
    const walk = document.createTreeWalker(row, NodeFilter.SHOW_TEXT);
    for (let n = walk.nextNode(); n; n = walk.nextNode()) {
      const i = n.data.indexOf("https://");
      if (i < 0) continue;
      const r = document.createRange();
      r.setStart(n, i + 2);
      r.setEnd(n, i + 3);
      const b = r.getBoundingClientRect();
      return [b.x + b.width / 2, b.y + b.height / 2];
    }
  });
  await win.mouse.move(at[0] + 20, at[1]);
  await win.mouse.move(...at);
  await until(async () => (await terminal.locator(".xterm").getAttribute("title"))?.startsWith("https://example.com"), "it says where the link goes");
  await win.mouse.click(...at);
  await until(async () => (await weft.evaluate(() => globalThis.opened))[0]?.startsWith("https://example.com/sign-in?for="), "the link opens in the browser");
  assert.ok(!(await weft.evaluate(() => globalThis.opened))[0].includes("none"), "nothing keeps the browser shut");
  await win.keyboard.type("open-sesame");
  await win.keyboard.press("Enter");
  // What was asked before goes on by itself.
  await win.locator(".thread > .says", { hasText: "welcome aboard" }).waitFor();
});

test("a message waiting for sign-in does not say the agent stopped", async () => {
  await win.getByRole("button", { name: "Agent settings" }).click().catch(() => win.getByLabel("Settings").click());
  await win.getByRole("button", { name: "Agents", exact: true }).first().click().catch(() => {});
  await ownAgent(win);
  await win.getByLabel("Name", { exact: true }).fill("Steward");
  await win.getByLabel("Command").fill(fake);
  await win.getByLabel("Variables, one per line").fill(`FAKE_SIGNIN=${path.join(tmp, "steward-signed-in")}`);
  await win.getByRole("button", { name: "Save" }).click();
  await win.locator(".mine", { hasText: "Steward" }).getByRole("button", { name: "Start a thread" }).click();
  await win.locator(".settings").waitFor({ state: "detached" });
  await win.getByLabel("Message Steward").fill("say ready to sail");
  await win.keyboard.press("Enter");
  await win.getByText("Steward wants you to sign in").first().waitFor();
  await win.getByText("Sent once you sign in").waitFor();
  assert.equal(await win.getByText(/Not sent, as the agent stopped/).count(), 0);
  assert.equal(await win.getByRole("group", { name: "Messages that wait" }).getByRole("button", { name: "Send", exact: true }).count(), 0);
});
