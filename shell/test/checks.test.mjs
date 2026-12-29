// The project's own checks run after an agent changed something, and the agent repairs what it broke.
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
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-checks-"));
const project = path.join(tmp, "ferry");
const fake = path.join(tmp, `fake-agent${process.platform === "win32" ? ".exe" : ""}`);
const repairs = path.join(tmp, "repairs"), finds = path.join(tmp, "finds");
const scripts = (lint) => writeFileSync(path.join(project, "tools", "package.json"), JSON.stringify({ scripts: { lint, test: "node slow.cjs" } }));
let weft, win;

const say = async (text) => {
  await win.getByRole("combobox", { name: /^Message/ }).fill(text);
  await win.keyboard.press("Enter");
};
const line = (text) => win.locator(".thread .checks").filter({ hasText: text }).last();
const run = () => win.getByRole("region", { name: "Checks" });
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) }) : undefined);

before(async () => {
  execFileSync("go", ["build", "-o", fake, "./internal/agent/fakeagent/fake-agent"], { cwd: path.join(shellDir, "..") });
  mkdirSync(path.join(project, "tools"), { recursive: true });
  writeFileSync(path.join(project, "index.html"), "<!doctype html><title>Trips</title><h1>Trips</h1><script src=trips.js></script>");
  writeFileSync(path.join(project, "trips.js"), "const trips = 3;\n");
  writeFileSync(path.join(project, "tools", "check.cjs"), `const text = require("fs").readFileSync("../trips.js", "utf8"); if (/var /.test(text)) { console.log("trips.js:1  Unexpected var, use let or const instead"); process.exit(1); }`);
  scripts("node check.cjs");
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state"), FAKE_REPAIR: repairs, FAKE_CHECKS: finds } });
  win = await windowOf(weft);
  win.setDefaultTimeout(15000);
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

test("weft offers the project's checks, and runs none before the person chose", async () => {
  await say("write trips.js const trips = 4;");
  await win.getByRole("button", { name: "Keep all" }).click(); // one decision at a time
  await win.getByText(/Run npm run lint after each change/).waitFor();
  assert.equal(await win.locator(".thread .checks").count(), 0);
  await shoot("checks-offer");
  await win.getByRole("button", { name: "Choose checks" }).click();
  assert.equal(await run().getByRole("checkbox", { name: /^Lint/ }).isChecked(), true);
  assert.equal(await run().getByRole("checkbox", { name: /^Tests/ }).isChecked(), false, "what can take long is only proposed");
  await run().getByText("node check.cjs").waitFor();
  await shoot("checks-choose");
  await run().getByRole("button", { name: "Use these checks" }).click();
  await run().getByText("Passed").waitFor();
  assert.equal(await win.getByText(/after each change/).count(), 0);
  await shoot("checks-passed");
});

test("the agent repairs what it broke", async () => {
  writeFileSync(repairs, "write trips.js const trips = 5;");
  await say("write trips.js var trips = 5;");
  await line("Checks passed").waitFor();
  const lintBtn = line("Lint failed").getByRole("button", { name: /Lint failed/ });
  if (await lintBtn.getAttribute("aria-expanded") !== "true") await lintBtn.click();
  await line("Lint failed").getByText("Unexpected var, use let or const instead").waitFor();
  await win.getByRole("button", { name: "weft asked Skipper to repair: Lint" }).first().waitFor();
  assert.equal(readFileSync(path.join(project, "trips.js"), "utf8"), "const trips = 5;");
  await shoot("checks-repaired");
});

test("an error that only the page shows is found too", async () => {
  writeFileSync(repairs, "write trips.js const trips = 6;");
  await say('write trips.js const trips = 6; throw new Error("no ferry today");');
  await line("Pages failed").waitFor();
  await line("Checks passed").waitFor();
  await win.waitForFunction(() => /Checks passed/.test([...document.querySelectorAll(".thread .checks")].at(-1).textContent));
  const pagesBtn = line("Pages failed").getByRole("button", { name: /Pages failed/ });
  if (await pagesBtn.getAttribute("aria-expanded") !== "true") await pagesBtn.click();
  await line("Pages failed").getByText(/no ferry today/).waitFor();
  await shoot("checks-page");
});

test("an error of half a change is none", async () => {
  // As a dev server does it: the page loads in the middle of the change, and again after it.
  writeFileSync(repairs, "say nothing to repair");
  const load = () => win.evaluate(() => { const f = document.querySelector("iframe"); f.src = f.src; });
  const n = await win.locator(".thread .checks").count();
  await say('write trips.js const trips = 6; throw new Error("half a change");\nrest 1200\nwrite trips.js const trips = 6; if (!sessionStorage.once) { sessionStorage.once = 1; throw new Error("once"); }');
  await win.waitForTimeout(500);
  await load();
  await win.waitForTimeout(1500);
  await load();
  await win.waitForFunction((n) => { const l = document.querySelectorAll(".thread .checks"); return l.length > n && /passed|failed/.test([...l].at(-1).textContent); }, n);
  await win.waitForTimeout(500);
  assert.match(await win.locator(".thread .checks").last().textContent(), /Checks passed/);
  assert.equal(await win.getByText("nothing to repair").count(), 0, "it was not asked to repair it");
});

test("after it could not repair it, it is the person's turn", async () => {
  writeFileSync(repairs, "say I can't");
  await say("write trips.js var trips = 7;");
  await win.getByText("I can't").waitFor();
  await line("Lint failed").waitFor();
  writeFileSync(repairs, "write trips.js var trips = 7; // tried");
  await say("write trips.js var trips = 8;");
  const now = win.locator(".thread .checks").last();
  await now.getByText(/since an earlier change in this thread/).waitFor();
  await shoot("checks-yours");
});

test("a script that changed is shown before it runs", async () => {
  scripts("node check.cjs --other");
  await say("write trips.js const trips = 9;");
  await line("Not checked").getByText(/another one now/).waitFor();
  await line("Not checked").getByRole("button", { name: "Open the Run view" }).click();
  await run().getByText("node check.cjs --other").waitFor();
  await run().getByText(/Read them again/).waitFor();
  await shoot("checks-changed");
  await run().getByRole("button", { name: "Use these checks" }).click();
  await run().getByText("Passed").waitFor();
});

test("Stop ends a check, and a switch works at once", async () => {
  writeFileSync(path.join(project, "tools", "slow.cjs"), "setTimeout(() => {}, 60000)");
  await run().getByRole("checkbox", { name: /^Tests/ }).check();
  await run().getByRole("button", { name: "Stop the checks" }).click();
  await run().getByText("Stopped").first().waitFor();
  await say("write trips.js const trips = 10;");
  await line(/Checking/).waitFor();
  await shoot("checks-running");
  await win.locator(".composer").getByRole("button", { name: "Stop", exact: true }).click();
  await line("The checks were stopped").waitFor();
});

test("the agent finds checks in any language, and the person decides", async () => {
  await win.getByRole("button", { name: "New thread", exact: true }).first().click();
  await pickModel(win);
  await win.getByRole("button", { name: "Run", exact: true }).first().click();
  if (!(await run().count())) await win.getByRole("button", { name: "Run", exact: true }).first().click();
  writeFileSync(path.join(project, "Makefile"), "verify: words\n\t@node -e 0\nwords:\n\techo words\n");
  const list = [{ name: "Verify", command: "make verify" }, { name: "Slow tests", command: "node -e 1", slow: true }, { name: "Lint", command: "npm run lint", dir: "tools" }];
  writeFileSync(finds, `rest 1200; say I read the Makefile.\\n\\n\`\`\`weft-checks\\n${JSON.stringify(list)}\\n\`\`\``);
  await run().getByRole("button", { name: "Find checks with your agent" }).click();
  await run().getByText("Skipper looks for checks").waitFor();
  await shoot("checks-find");
  await run().getByText("Your agent proposes the checks marked below.").waitFor();
  assert.equal(await run().getByText("Your agent proposes this", { exact: true }).count(), 2, "what weft had already is not there twice");
  assert.equal(await run().getByRole("checkbox", { name: /^Verify/ }).isChecked(), true);
  assert.equal(await run().getByRole("checkbox", { name: /^Slow tests/ }).isChecked(), false);
  await run().getByText("echo words && node -e 0").waitFor(); // what the command stands for
  await shoot("checks-proposed");
  await run().getByRole("button", { name: "Remove Slow tests" }).click();
  await run().getByRole("checkbox", { name: /^Verify/ }).uncheck(); // the container of a test may have no make
  await run().getByRole("button", { name: "Use these checks" }).click();
  await run().getByRole("button", { name: "Use these checks" }).waitFor({ state: "detached" });
  await run().getByText("make verify").waitFor();
  assert.equal(await run().getByText("node -e 1").count(), 0);
  // The thread keeps what it proposed.
  await win.getByRole("button", { name: "Look at these checks" }).click();
  await run().getByRole("button", { name: "Don't use what the agent proposes" }).click();
  await run().getByText("node -e 1").waitFor({ state: "detached" });
});

/** Asks the agent for checks; it answers with these words. */
const seek = async (answer) => {
  writeFileSync(finds, answer.startsWith("rest ") ? answer : `rest 700; ${answer}`); // or it is over before anyone sees it
  await run().getByRole("button", { name: "Find checks with your agent" }).click();
  await win.getByText("Skipper looks for checks").waitFor();
};
const block = (v) => `say Look.\\n\\n\`\`\`weft-checks\\n${typeof v === "string" ? v : JSON.stringify(v)}\\n\`\`\``;

test("what the person chose stays when an agent proposes more, and when they look elsewhere", async () => {
  await seek(`rest 700; ${block([{ name: "One", command: "node -e 11" }, { name: "Two", command: "node -e 22" }])}`);
  await run().getByRole("checkbox", { name: /^Two/ }).uncheck();
  await run().getByRole("button", { name: "Add a check" }).click();
  await run().getByLabel("Command of the check").fill("node -e \"33\"");
  await win.keyboard.press("Enter");
  await run().getByRole("checkbox", { name: /^node/ }).waitFor();
  await win.getByRole("button", { name: "Files", exact: true }).first().click(); // another view, and back
  await run().waitFor({ state: "detached" });
  await win.getByRole("button", { name: "Run", exact: true }).first().click();
  assert.equal(await run().getByRole("checkbox", { name: /^Two/ }).isChecked(), false);
  assert.equal(await run().getByRole("checkbox", { name: /^node/ }).isChecked(), true);
  await win.getByRole("button", { name: "Look at these checks" }).last().click();
  assert.equal(await run().getByRole("checkbox", { name: /^Two/ }).isChecked(), false, "the choice is lost");
  await run().getByRole("button", { name: "Remove One" }).click();
  await run().getByRole("button", { name: "Use these checks" }).click();
  await run().getByRole("button", { name: "Use these checks" }).waitFor({ state: "detached" });
  assert.equal(await run().getByText("node -e 11").count(), 0);
  assert.equal(await run().getByText("node -e 22").count(), 1);
  for (const name of ["Two", "node"]) await run().getByRole("button", { name: `Remove ${name}` }).click();
  await run().getByText("node -e 22").waitFor({ state: "detached" });
  assert.notEqual(await win.evaluate(() => document.activeElement?.tagName), "BODY", "keys have no place to go on");
});

test("weft says what became of a search, and nothing after Stop", async () => {
  await seek(block("not a list"));
  await win.getByText("weft could not read what Skipper proposes. Its thread shows it.").waitFor();
  await seek("wait");
  assert.equal(await win.getByText(/could not read what/).count(), 0, "what was said before is over");
  await win.locator(".composer").getByRole("button", { name: "Stop", exact: true }).click();
  await win.getByText("Skipper looks for checks").waitFor({ state: "detached" });
  await win.waitForTimeout(300);
  assert.equal(await win.getByText(/proposes no checks/).count(), 0);
  await seek("say There is nothing.");
  await win.getByText("Skipper proposes no checks. Its thread says why.").waitFor();
  await seek(block({ command: "node -e 44" }));
  await run().getByText("node -e 44").waitFor();
  assert.equal(await win.getByText(/proposes no checks/).count(), 0);
  const lint = run().getByRole("checkbox", { name: /^Lint/ });
  await lint.uncheck();
  await run().getByRole("button", { name: "Don't use what the agent proposes" }).click();
  await run().getByText("node -e 44").waitFor({ state: "detached" });
  await win.waitForTimeout(500);
  assert.equal(await run().getByText("node -e 44").count(), 0, "it was taken, not dropped");
  assert.equal(await lint.isChecked(), false, "what the person chose besides is lost");
  await lint.check();
});

test("the list of all commands has the checks", async () => {
  await win.keyboard.press("ControlOrMeta+k");
  await win.keyboard.type("checks");
  const stop = win.getByRole("option", { name: /Stop the checks/ });
  if (await stop.count()) { // the slow one still runs
    await stop.click();
    await win.keyboard.press("ControlOrMeta+k");
    await win.keyboard.type("checks");
  }
  await win.getByRole("option", { name: /Run the checks/ }).waitFor();
  await win.getByRole("option", { name: /Find checks with your agent/ }).waitFor();
  await win.keyboard.press("Escape");
});

test("each check can be removed, and what weft found can be brought back", async () => {
  await run().getByRole("button", { name: "Remove Verify" }).click();
  await run().getByText("make verify").waitFor({ state: "detached" });
  assert.equal(await run().getByText(/removed\./).count(), 0, "weft does not find it again");
  await run().getByRole("button", { name: "Remove Lint" }).click();
  await run().getByText("1 removed.").waitFor();
  await win.waitForFunction(() => [...document.querySelectorAll("button")].some((b) => b.textContent === "Bring it back" && !b.disabled)); // it is saved
  await shoot("checks-removed");
  await win.reload(); // it is not found again
  await win.waitForSelector("footer");
  if (!(await run().count())) await win.getByRole("button", { name: "Run", exact: true }).first().click();
  await run().getByText("1 removed.").waitFor();
  assert.equal(await run().getByRole("checkbox", { name: /^Lint/ }).count(), 0);
  await run().getByRole("button", { name: "Bring it back" }).click();
  await run().getByRole("checkbox", { name: /^Lint/ }).waitFor();
  assert.equal(await run().getByRole("checkbox", { name: /^Lint/ }).isChecked(), false, "it does not run before the person says so");
});
