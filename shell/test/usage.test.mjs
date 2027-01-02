// What the agent did, step by step with its time, and what the provider says is left of the plan.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { ownAgent, pickModel, shut, withRightPane, windowOf } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-usage-"));
const project = path.join(tmp, "ferry");
const fake = path.join(tmp, `fake-agent${process.platform === "win32" ? ".exe" : ""}`);
let weft, win;

const box = () => win.getByRole("combobox", { name: /^Message/ });
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) }) : undefined);
const ask = async (text) => { await box().fill(text); await win.keyboard.press("Enter"); };
const details = () => weft.evaluate(({ Menu }) => Menu.getApplicationMenu().items.find((i) => i.label === "View").submenu.items.find((i) => i.label.startsWith("Details")).click());
async function start(quota = "42") {
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state"), FAKE_QUOTA: quota } });
  win = await windowOf(weft);
  win.setDefaultTimeout(15000);
}

before(async () => {
  execFileSync("go", ["build", "-o", fake, "./internal/agent/fakeagent/fake-agent"], { cwd: path.join(shellDir, "..") });
  mkdirSync(project, { recursive: true });
  writeFileSync(path.join(project, "index.html"), "<!doctype html><title>Trips</title><h1>Trips</h1><script src=trips.js></script>");
  writeFileSync(path.join(project, "trips.js"), "const trips = 3;\n");
  await start();
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
  await win.getByRole("button", { name: "Open a folder" }).first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").first().waitFor();
  await withRightPane(win);
  await win.getByRole("button", { name: "Add an agent" }).click();
  await ownAgent(win);
  await win.getByLabel("Name", { exact: true }).fill("Skipper");
  await win.getByLabel("Command").fill(fake);
  await win.getByRole("button", { name: "Save" }).click();
  await win.getByRole("button", { name: "Close the settings" }).click();
  await pickModel(win);
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("each step shows with its time, and the turn with what it used", async () => {
  await ask("think What do they need?\nrun node -p 40+2\nwrite trips.js const trips = 4;\nused 1000 200 5000\nsay Done, it has four now.");
  const card = win.getByRole("button", { name: "Allow", exact: true });
  const ended = win.locator(".says", { hasText: "Done, it has four now." });
  await card.or(ended).first().waitFor();
  // weft takes no click on a card that has just moved under the pointer. Then one clicks again, as a person does.
  for (const until = Date.now() + 15000; await card.count() && Date.now() < until;) { await card.click(); await card.waitFor({ state: "detached", timeout: 2000 }).catch(() => {}); }
  await ended.waitFor();
  assert.equal(await win.locator(".time").count(), 0, "short until asked");
  await details();
 
  await win.getByText(/^Worked for .* s.*6\.2K tokens: 1K in, 200 out, 5K from the cache\.$/).waitFor();
  assert.ok(await win.locator(".time time").count() >= 4);
  await win.locator(".thinking", { hasText: "What do they need?" }).waitFor(); // the thought is open
  await shoot("details");
  await win.getByRole("searchbox", { name: "Find a step" }).fill("trips.js");
  await ended.waitFor({ state: "detached" });
  await win.getByRole("button", { name: "Failed", exact: true }).click();
  await win.getByText("No step has that in it.").waitFor();
  await win.getByRole("button", { name: "Hide the details" }).click();
  await ended.waitFor();
  assert.equal(await win.locator(".time").count(), 0);
});

test("the thread opens as Markdown in a tab", async () => {
  const open = win.getByRole("button", { name: "Open the thread as Markdown" });
  await open.click();
  const page = win.getByRole("region", { name: "Thread as Markdown" });
  const lines = async () => (await page.locator(".view-line").allTextContents()).join("\n").replaceAll("\u00a0", " ");
  const shows = async (s) => {
    for (let i = 0; !(await lines()).includes(s); i++) { assert.ok(i < 50, `${s} in ${await lines()}`); await win.waitForTimeout(100); }
  };
  for (const s of ["## You", "## Skipper", "### Thought", "> What do they need?"]) await shows(s);
  await shoot("thread-markdown");
  await page.locator(".view-lines").click();
  await win.keyboard.press(process.platform === "darwin" ? "Meta+ArrowDown" : "Control+End");
  for (const s of ["-const trips = 3;", "+const trips = 4;", "Done, it has four now."]) await shows(s);
  await win.keyboard.type("nothing");
  assert.ok(!(await lines()).includes("nothing"), "it is only for reading");
  await ask("say One more."); // it goes on with the thread
  await shows("say One more.");
  await win.getByRole("button", { name: "Close the thread's text" }).click();
  await page.waitFor({ state: "detached" });
});

const strip = () => win.getByRole("region", { name: "Usage", exact: true });

test("/usage shows what the provider says is left, and counts nothing itself", async () => {
  await box().fill("/us");
  await win.getByRole("option", { name: /usage/ }).click();
  await strip().getByRole("meter", { name: "5-hour limit" }).waitFor();
  const text = await strip().innerText();
  for (const s of ["Skipper", "Plan usage", "42% used", "Weekly limit", "64% used", "Extra usage", "$12.40 of $50.00", "3% full", "6.2K of the 200K tokens"]) assert.ok(text.includes(s), `${s} in ${text}`);
  assert.match(text, /Resets (at \d?\d:\d\d|\w+day, \d?\d:\d\d)/);
  assert.equal(await box().inputValue(), "");
  assert.equal(await win.getByText("/usage", { exact: true }).count(), 0, "no message was sent");
  await shoot("usage");
  await strip().getByRole("button", { name: "Close" }).click();
  await strip().waitFor({ state: "detached" });
  // The ring by the message fills with what the agent keeps in mind.
  const ring = (n) => win.getByRole("button", { name: `Context ${n}% full` });
  await ring(3).waitFor();
  await ask("used 120000 4000 0");
  await ring(62).waitFor();
  assert.equal(await ring(62).getAttribute("title"), "Context: 62% full. 124K of 200K tokens");
  await win.waitForTimeout(400); // the ring fills
  await shoot("usage-context");
  await ring(62).click();
  await strip().getByText("62% full").waitFor();
  await strip().getByRole("button", { name: "Close" }).click();
});

test("a limit that is near says so, and leaves when it is put away", async () => {
  await ask("quota 95");
  const near = win.getByRole("button", { name: /^5-hour limit: 95% used\. Resets/ });
  await near.waitFor();
  await shoot("usage-near");
  await near.click();
  await strip().waitFor();
  await strip().getByRole("button", { name: "Close" }).click();
  await win.getByRole("button", { name: "Hide", exact: true }).click();
  await near.waitFor({ state: "detached" });
  await ask("quota 100");
  await win.getByRole("button", { name: /^5-hour limit: reached\. Resets/ }).waitFor();
});

test("what can't be told is said plainly", async () => {
  // The answer shows that the agent has done it. That a message can be sent is also true before it starts.
  const now = async (quota) => { await ask(`quota ${quota}\nsay It is ${quota} now.`); await win.locator(".says", { hasText: `It is ${quota} now.` }).waitFor(); };
  await now("none");
  await ask("/usage");
  await strip().getByText("Skipper has no limits to show for this account.").waitFor();
  await shoot("usage-none");
  await strip().getByRole("button", { name: "Close" }).click();
  await now("broken");
  await ask("/usage");
  await strip().getByText("The agent could not say what is left: The provider did not answer").waitFor();
  await shut(weft, path.join(tmp, "state"));
  await start("");
  await win.getByRole("button", { name: /ferry/ }).first().click();
  await withRightPane(win);
  await box().waitFor();
  await ask("/usage");
  await strip().getByText("Skipper doesn't tell weft what is left of your plan.").waitFor();
  await shoot("usage-untold");
});
