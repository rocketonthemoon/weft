// The person gives a goal, and the agent works on by itself until it is reached.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { ownAgent, pickModel, shut, withRightPane, windowOf } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-goals-"));
const project = path.join(tmp, "ferry");
const fake = path.join(tmp, `fake-agent${process.platform === "win32" ? ".exe" : ""}`);
const rounds = path.join(tmp, "rounds");
let weft, win;

const box = () => win.getByRole("combobox", { name: /^Message/ });
const strip = () => win.getByRole("region", { name: "Goal" });
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) }) : undefined);
const aim = async (text, next) => {
  writeFileSync(rounds, next.join("\n"));
  await box().fill(`/goal ${text}`);
};
async function start() {
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state"), FAKE_GOAL: rounds } });
  win = await windowOf(weft);
  win.setDefaultTimeout(15000);
}

before(async () => {
  execFileSync("go", ["build", "-o", fake, "./internal/agent/fakeagent/fake-agent"], { cwd: path.join(shellDir, "..") });
  mkdirSync(path.join(project, "tools"), { recursive: true });
  writeFileSync(path.join(project, "index.html"), "<!doctype html><title>Trips</title><h1>Trips</h1><script src=trips.js></script>");
  writeFileSync(path.join(project, "trips.js"), "const trips = 3;\n");
  writeFileSync(path.join(project, "tools", "check.cjs"), `const text = require("fs").readFileSync("../trips.js", "utf8"); if (/var /.test(text)) { console.log("trips.js:1  Unexpected var, use let or const instead"); process.exit(1); }`);
  writeFileSync(path.join(project, "tools", "package.json"), JSON.stringify({ scripts: { lint: "node check.cjs" } }));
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
  await box().fill("write trips.js const trips = 4;");
  await win.keyboard.press("Enter");
  await win.getByRole("button", { name: "Keep all" }).click(); // one decision at a time
  await win.getByRole("button", { name: "Choose checks" }).click();
  await win.getByRole("button", { name: "Use these checks" }).click();
  await win.getByRole("region", { name: "Checks" }).getByText("Passed").waitFor();
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("reached is only believed when the checks pass", async () => {
  await aim("write trips.js var trips = 5;\ntool goal {\"is\":\"reached\",\"why\":\"All trips are there.\"}", ["rest 1500; write trips.js const trips = 5; tool goal {\"is\":\"reached\",\"why\":\"All trips are there, and the lint passes.\"}"]);
  await shoot("goal-write");
  await win.keyboard.press("Enter");
  const yet = win.getByRole("button", { name: "Goal not reached yet: Lint failed. Skipper goes on" });
  await yet.waitFor();
  assert.ok(await yet.evaluate((b) => b.getBoundingClientRect().right <= b.closest("aside").getBoundingClientRect().right && b.scrollWidth <= b.clientWidth), "the line is cut off");
  await shoot("goal-works");
  await win.getByText("Goal reached. All trips are there, and the lint passes.").waitFor();
  assert.equal(await strip().count(), 0);
  assert.equal(readFileSync(path.join(project, "trips.js"), "utf8"), "const trips = 5");
  await shoot("goal-reached");
});

test("when the agent can't go on, only the person lets it", async () => {
  await box().fill("/go");
  await win.getByRole("option", { name: /goal/ }).first().waitFor();
  await shoot("goal-slash");
  await win.keyboard.press("Enter");
  assert.equal(await box().inputValue(), "/goal ");
  await aim("write trips.js const trips = 6;", ["tool goal {\"is\":\"blocked\",\"why\":\"I need the timetable.\"}"]);
  await win.keyboard.press("Enter");
  await strip().getByText("The agent needs you: I need the timetable.").waitFor();
  await shoot("goal-blocked");
  await box().fill("/goal clear");
  await win.keyboard.press("Enter");
  await strip().waitFor({ state: "detached" });
});

test("Pause and Clear work at once", async () => {
  await aim("rest 60000", ["say on"]);
  await win.keyboard.press("Enter");
  await strip().getByRole("button", { name: "Pause" }).click();
  await strip().getByText("You paused it. Skipper finishes its current turn first.").waitFor();
  await strip().getByRole("button", { name: "Go on" }).click();
  await strip().getByRole("button", { name: "Pause" }).waitFor();
  await strip().getByRole("button", { name: "Clear" }).click();
  await strip().waitFor({ state: "detached" });
  await win.getByText("Stopped. Changes that were already made are still there.").last().waitFor();
});

test("what is typed after /goal is never taken for something else", async () => {
  await box().fill("/goal clear"); // there is none
  await win.keyboard.press("Enter");
  await win.getByText("There is no goal in this thread.").waitFor();
  await box().fill("/goal");
  await win.keyboard.press("Escape"); // the list
  await win.keyboard.press("Enter");
  await win.getByText("Write what should be true when it is done, such as: /goal all tests pass").waitFor();
  await shoot("goal-hint");
  const before = await win.getByText("Not reached yet.").count();
  // While the agent asks, a message is a no to that. This one is not.
  await aim("run node -p 1+1", ["say on"]);
  await win.keyboard.press("Enter");
  await win.getByRole("button", { name: "Allow", exact: true }).waitFor();
  await box().fill("/usage ");
  await win.keyboard.press("Enter");
  await win.getByRole("region", { name: "Usage" }).waitFor();
  await win.getByRole("region", { name: "Usage" }).getByRole("button", { name: "Close" }).click();
  await win.getByRole("button", { name: "Allow", exact: true }).waitFor(); // the question is still there
  await box().fill("/goal clear");
  await win.keyboard.press("Escape");
  await win.keyboard.press("Enter");
  await strip().waitFor({ state: "detached" });
  await win.getByRole("button", { name: "Send", exact: true }).waitFor();
  assert.equal(await win.getByText("Not reached yet.").count(), before);
});

test("in a small window the question and the message keep their room", async () => {
  await weft.evaluate(({ BrowserWindow }) => { const w = BrowserWindow.getAllWindows()[0]; w.setMinimumSize(900, 500); w.setContentSize(960, 540); }); // the bars around it differ by system
  await withRightPane(win); // a window that becomes narrow shuts it
  await aim("write other.js const a = 1;\nrest 1500\nrun node -p 1+1", ["say on"]);
  await win.keyboard.press("Enter");
  await strip().waitFor();
  for (const s of ["say one", "say two", "say three"]) { await box().fill(s); await win.keyboard.press("Enter"); }
  await win.getByRole("button", { name: "3 messages wait" }).waitFor();
  const high = await win.evaluate(() => document.querySelector(".thread").clientHeight);
  await shoot("goal-small");
  assert.ok(high > 80, `${high}`);
  await win.getByRole("button", { name: "Allow", exact: true }).waitFor();
  const r = await win.evaluate(() => { const at = (s) => document.querySelector(s).getBoundingClientRect(); return { pane: at("aside.agent").bottom, box: at(".composer").bottom, ask: at(".asks .ask").bottom, title: at(".asks .may").top, from: at(".thread").top, to: at(".thread").bottom }; });
  await shoot("goal-small-asks");
  assert.ok(r.box <= r.pane + 1 && r.title >= r.from && r.ask <= r.to + 1, JSON.stringify(r));
  await box().fill("/goal clear");
  await win.keyboard.press("Escape");
  await win.keyboard.press("Enter");
  await strip().waitFor({ state: "detached" });
  await weft.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows()[0].setSize(1440, 900));
  await win.getByRole("button", { name: "Send", exact: true }).waitFor();
});

test("after weft was closed a goal waits for the person", async () => {
  await aim("rest 60000", ["tool goal {\"is\":\"reached\",\"why\":\"Done.\"}"]);
  await win.keyboard.press("Enter");
  await strip().getByRole("button", { name: "Pause" }).waitFor();
  await shut(weft, path.join(tmp, "state"));
  await start();
  await win.getByRole("button", { name: /ferry/ }).first().click();
  await withRightPane(win);
  await win.getByRole("button", { name: "Threads", exact: true }).click();
  await win.getByText("Goal paused").waitFor();
  await shoot("goal-list");
  await win.getByText("Goal paused").click();
  await strip().getByText(/weft was closed meanwhile/).waitFor();
  await shoot("goal-restart");
  await strip().getByRole("button", { name: "Go on" }).click();
  await win.getByText("Goal reached. Done.").waitFor();
});
