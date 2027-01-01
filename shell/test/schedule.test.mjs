// What an agent does at set times: the person plans it, sees what came of it, and one that was missed runs once.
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
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-schedule-"));
const state = path.join(tmp, "state");
const project = path.join(tmp, "ferry");
const fake = path.join(tmp, `fake-agent${process.platform === "win32" ? ".exe" : ""}`);
let weft, win;

const box = () => win.getByRole("combobox", { name: /^Message/ });
const page = () => win.getByRole("region", { name: "Scheduled tasks" });
const task = (name) => page().getByRole("article", { name });
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) }) : undefined);
const says = (text) => win.locator(".thread .says", { hasText: text }).waitFor();
async function start() {
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: state } });
  win = await windowOf(weft);
  win.setDefaultTimeout(15000);
}

before(async () => {
  execFileSync("go", ["build", "-o", fake, "./internal/agent/fakeagent/fake-agent"], { cwd: path.join(shellDir, "..") });
  mkdirSync(project, { recursive: true });
  writeFileSync(path.join(project, "index.html"), "<!doctype html><title>Trips</title><h1>Trips</h1>");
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
  await shut(weft, state);
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("a task is planned from the message, and runs in a thread of its own", async () => {
  await box().fill("/sch");
  await win.getByRole("option", { name: /schedule/ }).click();
  await box().fill("/schedule say The timetable is fine.");
  await win.keyboard.press("Enter");
  assert.equal(await box().inputValue(), "");
  assert.equal(await page().getByLabel("What should it do?").inputValue(), "say The timetable is fine.");
  await shoot("schedule-new");
  // What was written stays while something else is in front.
  await win.getByRole("tab", { name: "Canvas" }).click();
  await win.getByRole("tab", { name: "Scheduled tasks" }).click();
  await page().getByLabel("How often").selectOption("Every week");
  await page().getByLabel("Day", { exact: true }).selectOption("Friday");
  await page().getByLabel("Time").fill("17:30");
  await page().getByRole("button", { name: "Schedule", exact: true }).click();
  const x = task("say The timetable is fine.");
  await x.getByText(/^Every Friday at \d?\d:30( PM)?\. Next (on Friday|on \d?\d \w+|today|tomorrow) at \d?\d:30( PM)?\.$/).waitFor(); // a date on a Friday evening
  await x.getByRole("button", { name: "Run now" }).click();
  await says("The timetable is fine.");
  await win.getByRole("button", { name: /^Scheduled\. Every Friday at/ }).waitFor();
  await x.getByRole("button", { name: "Done" }).waitFor();
  await shoot("schedule-ran");
});

test("a wrong time is said in the form", async () => {
  await page().getByRole("button", { name: "New task" }).click();
  await page().getByLabel("What should it do?").fill("say once");
  await page().getByLabel("How often").selectOption("Once");
  await page().getByLabel("Date").fill("2020-01-01");
  await page().getByRole("form").evaluate((f) => { f.noValidate = true; });
  await page().getByRole("button", { name: "Schedule", exact: true }).click();
  await page().getByText("That time is over. Choose a later one.").waitFor();
  await page().getByRole("button", { name: "Cancel" }).click();
});

test("one is paused, changed and deleted", async () => {
  const x = task("say The timetable is fine.");
  await x.getByRole("button", { name: "Pause" }).click();
  await x.getByText(/^Every Friday at .*30( PM)?\. Paused\.$/).waitFor();
  await x.getByRole("button", { name: "Edit" }).click();
  await page().getByLabel("How often").selectOption("Every day");
  await page().getByRole("button", { name: "Save" }).click();
  await x.getByText(/^Every day at .*30( PM)?\. Paused\.$/).waitFor();
  await x.getByRole("button", { name: "Resume" }).click();
  await x.getByRole("button", { name: "Pause" }).waitFor();
});

test("what was missed runs once when weft is back, and says so", async () => {
  await shut(weft, state);
  // Three days pass.
  const { DatabaseSync } = await import("node:sqlite");
  const db = new DatabaseSync(path.join(state, "weft.db"));
  const row = db.prepare("SELECT id, body FROM schedules").get();
  const body = JSON.parse(row.body);
  body.last -= 3 * 86_400_000;
  db.prepare("UPDATE schedules SET body = ? WHERE id = ?").run(JSON.stringify(body), row.id);
  db.close();
  await start();
  await win.getByRole("button", { name: /ferry/ }).first().click();
  await withRightPane(win);
  await win.getByText(/“say The timetable is fine\.” was due (today|yesterday) at \d?\d:30( PM)?, when weft was not open with this project\. It runs now\./).waitFor();
  await shoot("schedule-late");
  await win.getByRole("button", { name: "Open its thread" }).click();
  await says("The timetable is fine.");
  await win.getByRole("button", { name: /^Scheduled\. Every day at/ }).click();
  const x = task("say The timetable is fine.");
  await x.getByRole("button", { name: "Done, started late" }).waitFor();
  await x.getByRole("button", { name: "Show the runs before" }).click();
  await x.getByText(/Skipped 2 times: weft was not open with this project\./).waitFor();
  await shoot("schedule-list");
  await x.getByRole("button", { name: "Delete" }).click();
  await x.getByRole("group", { name: "Delete this task?" }).getByRole("button", { name: "Delete" }).click();
  await x.waitFor({ state: "detached" });
});
