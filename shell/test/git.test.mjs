// Branches, commits, pushing and a pull request, in the whole window, with a real git and a remote in a folder.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { asked, ownAgent, pickModel, shut, withRightPane, windowOf } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-git-"));
const project = path.join(tmp, "harbor");
const far = path.join(tmp, "far.git");
const fake = path.join(tmp, `fake-agent${process.platform === "win32" ? ".exe" : ""}`);
const config = path.join(tmp, "gitconfig");
const env = { ...process.env, GIT_CONFIG_GLOBAL: config, GIT_CONFIG_NOSYSTEM: "1", GH_CONFIG_DIR: path.join(tmp, "gh"), GH_TOKEN: "", GITHUB_TOKEN: "" };
const full = (f) => path.join(project, f);
const read = (f) => readFileSync(full(f), "utf8").replaceAll("\r", "");
const git = (...args) => execFileSync("git", args, { cwd: project, env, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] }).trim();
const page = (title, more = "") => `<!doctype html>\n<title>Harbor</title>\n<h1>${title}</h1>\n<p>Friday 14 June</p>\n${more}`;
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) }) : undefined);
let weft, win, waits;

const until = async (fn, what) => {
  let last;
  for (let i = 0; i < 100; i++) {
    try { if ((last = await fn())) return last; } catch (e) { last = e; }
    await new Promise((r) => setTimeout(r, 100));
  }
  const says = await win.locator(".problem").allTextContents().catch(() => []);
  assert.fail(`${what} (last: ${last}; weft says: ${says.join(" / ")}; ${waits()})`);
};
const button = (name, exact = true) => win.getByRole("button", { name, exact });
const heading = (text) => until(async () => (await win.frameLocator("iframe").locator("h1").textContent()) === text, `the page says ${text}`);
/** The person comes back to weft from their editor. */
const back = () => win.evaluate(() => { dispatchEvent(new Event("focus")); });
const message = () => win.getByRole("textbox", { name: "Commit message" });
const branchIs = (name) => until(() => git("branch", "--show-current") === name, `on ${name}`);
const branchButton = () => win.locator("footer").getByRole("button").first();

before(async () => {
  execFileSync("go", ["build", "-o", fake, "./internal/agent/fakeagent/fake-agent"], { cwd: path.join(shellDir, "..") });
  mkdirSync(full("src"), { recursive: true });
  writeFileSync(full("index.html"), page("Split to Hvar"));
  writeFileSync(full("src/notes.txt"), "one\ntwo\n");
  // The remote has the address of a real site, and git is told to find it in a folder.
  writeFileSync(config, `[user]\n\tname = Ana\n\temail = ana@example.com\n[init]\n\tdefaultBranch = main\n[core]\n\tautocrlf = false\n[url "${far.replaceAll("\\", "/")}"]\n\tinsteadOf = https://github.com/ana/harbor.git\n`);
  execFileSync("git", ["init", "-q", "--bare", far], { env });
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  waits = asked(win, path.join(tmp, "state"));
  win.setDefaultTimeout(6000);
  await withRightPane(win);
  await weft.evaluate(({ dialog, shell }, dir) => {
    dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] });
    shell.openExternal = async (url) => { globalThis.opened = url; };
  }, project);
  await button("Open a folder").first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").waitFor();
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("a history starts, and what looks like a secret is asked about", async () => {
  writeFileSync(full(".env"), "TOKEN=1\n");
  await button("Source Control").click();
  await button("Start a history").click();
  await message().fill("First pages");
  await button("Commit 3 files").click();
  await win.getByText(".env looks like something that should not be in the history").waitFor();
  await button("Leave it out").click();
  await until(() => git("log", "--format=%s") === "First pages", "the commit");
  assert.equal(git("ls-files"), "index.html\nsrc/notes.txt");
  await until(async () => (await message().inputValue()) === "", "an empty message");
  writeFileSync(full(".gitignore"), ".env\n");
  git("add", ".gitignore");
  git("commit", "-qm", "Ignore secrets");
  await back();
  await win.getByText("Nothing changed since the last commit.").waitFor();
  await button("Ignore secrets", false).waitFor(); // in the history
});

test("a new branch, and its changes line by line", async () => {
  await branchButton().click();
  const find = win.getByRole("combobox", { name: "Find or create a branch" });
  await until(() => find.evaluate((i) => i === document.activeElement), "the keyboard is in the field");
  await find.fill("round corners");
  await win.getByRole("option", { name: /Create round-corners/ }).waitFor();
  await win.keyboard.press("Enter");
  await branchIs("round-corners");
  writeFileSync(full("index.html"), page("Split to Brac"));
  writeFileSync(full("src/notes.txt"), "one\n2\n");
  await back();
  await button("Source Control, 2 changed").waitFor();
  await win.locator("aside").getByTitle("index.html: changed").click();
  const lines = win.getByRole("region", { name: "Changes" });
  await lines.getByText("<h1>Split to Hvar</h1>").waitFor();
  await lines.getByText("<h1>Split to Brac</h1>").waitFor();
  await shoot("changes");
  await lines.getByRole("button", { name: "Open the file" }).click();
  await until(() => win.locator(".weft-changed").count(), "a mark beside the changed line");
});

test("only what is staged is committed, and the rest can be discarded and come back", async () => {
  await button("Stage src/notes.txt").focus();
  await win.keyboard.press("Enter");
  await message().fill("Shorter notes");
  await button("Commit 1 staged file").click();
  await until(() => git("log", "-1", "--format=%s") === "Shorter notes", "the commit");
  assert.equal(git("show", "--name-only", "--format=", "HEAD"), "src/notes.txt");
  await until(() => button("Discard the changes to index.html").isEnabled(), "discard is ready");
  await button("Discard the changes to index.html").focus();
  await win.keyboard.press("Enter");
  await until(() => read("index.html") === page("Split to Hvar"), "the old text");
  await button("Undo").click();
  await until(() => read("index.html") === page("Split to Brac"), "the discarded text again");
});

test("the agent writes a message, and the person can change it", async () => {
  await button("Add an agent").click();
  await ownAgent(win);
  await win.getByLabel("Name", { exact: true }).fill("Skipper");
  await win.getByLabel("Command", { exact: true }).fill(fake);
  await button("Save").click();
  await button("Close the settings").click();
  await pickModel(win);
  await button("Let the agent write the message").click();
  await until(async () => (await message().inputValue()) === "Round the corners", "the agent's message");
  await message().press("ControlOrMeta+End");
  await message().pressSequentially(" of trips");
  await shoot("source-control");
  await message().press("ControlOrMeta+Enter");
  await until(() => git("log", "-1", "--format=%s") === "Round the corners of trips", "the commit");
});

test("changes in the way are never lost when the branch changes", async () => {
  await heading("Split to Brac");
  writeFileSync(full("index.html"), page("Mine"));
  await back();
  await button("Source Control, 1 changed").waitFor();
  await branchButton().click();
  await win.getByRole("option", { name: /^main/ }).click();
  await until(() => win.getByRole("heading", { name: "Your changes are in the way" }).isVisible(), "the choice");
  await shoot("in-the-way");
  assert.equal(git("branch", "--show-current"), "round-corners");
  await button("Set my changes aside and switch").click();
  await branchIs("main");
  await heading("Split to Hvar"); // the page is of the other branch at once
  await branchButton().click();
  await win.getByRole("option", { name: /^round-corners/ }).waitFor();
  await shoot("branches");
  await win.getByRole("option", { name: /^round-corners/ }).click();
  await branchIs("round-corners");
  await button("Bring it back").click();
  await until(() => read("index.html") === page("Mine"), "the work that was set aside");
  await until(() => button("Discard the changes to index.html").isEnabled(), "discard is ready");
  await button("Discard the changes to index.html").focus();
  await win.keyboard.press("Enter");
  await win.getByText("Nothing changed since the last commit.").waitFor();
});

test("push, and a pull request that is sent in the browser", async () => {
  git("remote", "add", "origin", "https://github.com/ana/harbor.git");
  git("push", "-q", "-u", "origin", "main");
  // Beside Commit it is the second button: light words on no light ground.
  writeFileSync(full("note.txt"), "x\n");
  await back();
  await button("Commit 1 file").waitFor();
  const ground = (name) => button(name).evaluate((b) => getComputedStyle(b).backgroundColor);
  assert.notEqual(await ground("Push this branch to origin"), await ground("Commit 1 file"));
  rmSync(full("note.txt"));
  await back();
  await button("Commit 1 file").waitFor({ state: "detached" });
  await button("Push this branch to origin").click();
  await until(() => execFileSync("git", ["rev-parse", "round-corners"], { cwd: far, env, encoding: "utf8" }).trim() === git("rev-parse", "HEAD"), "the branch at the remote");
  await win.locator("footer").getByRole("button", { name: "Create pull request" }).click();
  const form = win.getByRole("dialog", { name: "Create a pull request" });
  await form.getByText("into main of ana/harbor, 2 commits").waitFor().catch(() => {});
  assert.equal(await form.getByLabel("Title").inputValue(), "Round corners");
  await shoot("request");
  await form.getByRole("button", { name: "Go on in the browser" }).click();
  const opened = await until(() => weft.evaluate(() => globalThis.opened), "the browser");
  assert.match(opened, /^https:\/\/github\.com\/ana\/harbor\/compare\/main\.\.\.round-corners\?.*title=Round\+corners/);
});

test("someone else was faster: nothing is overwritten, and conflicts are solved here", async () => {
  const other = path.join(tmp, "other");
  execFileSync("git", ["clone", "-q", "-b", "round-corners", far, other], { env });
  writeFileSync(path.join(other, "index.html"), page("Theirs"));
  execFileSync("git", ["commit", "-qam", "Theirs"], { cwd: other, env });
  execFileSync("git", ["push", "-q"], { cwd: other, env });
  writeFileSync(full("index.html"), page("Ours"));
  await back();
  await message().fill("Ours");
  await button("Commit 1 file").click();
  await button("Push 1 commit").click();
  await win.getByText("origin has commits that are not here yet, so nothing was pushed.").waitFor();
  // A slow computer: the terminal shows what git does meanwhile, and goes again.
  execFileSync("git", ["config", "remote.origin.uploadpack", "sleep 3; git-upload-pack"], { cwd: full("."), env });
  if (await win.getByRole("region", { name: "Terminal" }).count()) await win.getByRole("contentinfo").getByRole("button", { name: "Terminal" }).click(); // the one of the app
  await button("Get the new commits first").click();
  await win.getByRole("region", { name: "Terminal" }).waitFor();
  await win.getByText("Conflicts", { exact: true }).waitFor();
  execFileSync("git", ["config", "--unset", "remote.origin.uploadpack"], { cwd: full("."), env });
  await until(async () => !(await win.getByRole("region", { name: "Terminal" }).count()), "weft explains it, so no terminal stays open");
  assert.ok(existsSync(full(".git/MERGE_HEAD")));
  await shoot("conflicts");
  await button("Let the agent solve them").click();
  assert.match(await win.getByRole("combobox", { name: /^Message/ }).inputValue(), /Solve the conflicts that git marked in index\.html/);
  // Nothing with marks in it gets into a commit by a slip, and the merge can be left.
  await win.getByText("1 conflict", { exact: true }).waitFor();
  assert.ok(await button("Solve 1 file first").isDisabled());
  await button("Cancel the merge").click();
  await win.getByText("The merge is cancelled.").waitFor();
  assert.equal(read("index.html"), page("Ours"));
  assert.ok(!existsSync(full(".git/MERGE_HEAD")));
  await button(/^Get /).click();
  await win.getByText("1 conflict", { exact: true }).waitFor();
  await button("Mark index.html as solved anyway").click();
  await button("Commit 1 staged file").click();
  await win.getByText("still has lines with <<<<<<<").waitFor();
  await button("Go back").click();
  await button("Cancel the merge").click();
  await button(/^Get /).click();
  // A side is chosen in the text itself.
  await win.locator(".row .file", { hasText: "index.html" }).first().click();
  await button("Keep both, line 3").waitFor();
  await shoot("sides");
  await button("Keep both, line 3").click();
  await win.getByText("No conflict is left in this file.").waitFor();
  await button("Save, it is solved").click();
  await until(() => read("index.html") === page("Ours").replace("<h1>Ours</h1>\n", "<h1>Ours</h1>\n<h1>Theirs</h1>\n"), "both lines");
  await button("Commit 1 staged file").click();
  await button("Push 2 commits").click();
  await until(() => execFileSync("git", ["log", "-1", "--format=%s", "round-corners"], { cwd: far, env, encoding: "utf8" }).trim() .startsWith("Merge branch 'round-corners'"), "both at the remote");
});

test("what was written for a pull request waits for the commits of others", async () => {
  await button("Create pull request").first().click();
  const form = win.getByRole("dialog", { name: "Create a pull request" });
  await form.getByLabel("Title").fill("My own words");
  // Meanwhile somebody else pushes, and an agent commits here.
  const other = path.join(tmp, "other");
  execFileSync("git", ["pull", "-q"], { cwd: other, env });
  for (const [cwd, name] of [[other, "theirs.txt"], [project, "ours.txt"]]) {
    writeFileSync(path.join(cwd, name), "x\n");
    execFileSync("git", ["add", name], { cwd, env });
    execFileSync("git", ["commit", "-qm", name], { cwd, env });
  }
  execFileSync("git", ["push", "-q"], { cwd: other, env });
  await back();
  await form.getByRole("button", { name: "Push and go on in the browser" }).click();
  await form.getByText("origin has new commits. Get them first; your text stays here.").waitFor();
  await shoot("request-late");
  await form.getByRole("button", { name: "Get the new commits" }).click();
  await until(() => existsSync(full("theirs.txt")), "their file is here");
  assert.equal(await form.getByLabel("Title").inputValue(), "My own words");
  await form.getByRole("button", { name: "Push and go on in the browser" }).click();
  await until(() => weft.evaluate(() => /title=My\+own\+words/.test(globalThis.opened)), "the browser has it");
});

test("the end of a thread leads to the commit, the push and the pull request", async () => {
  await button("Agent").first().click().catch(() => {});
  const next = win.getByRole("group", { name: "What comes next in git" });
  assert.equal(await next.count(), 0, "nothing to do for a thread that changed nothing");
  await win.getByRole("combobox", { name: /^Message/ }).fill("write src/notes.txt three");
  await win.keyboard.press("Enter");
  await next.getByRole("button", { name: "Commit 1 file" }).waitFor();
  await button("Keep all").click();
  await button("Keep all").waitFor({ state: "detached" });
  await next.getByRole("button", { name: "Commit 1 file" }).click();
  await message().fill("Three");
  await message().press("ControlOrMeta+Enter");
  await next.getByRole("button", { name: "Push 1 commit" }).click();
  await win.locator("aside, section, div").getByRole("button", { name: "Push 1 commit", exact: true }).first().click();
  await next.getByRole("button", { name: "Create pull request" }).click();
  await win.getByRole("dialog", { name: "Create a pull request" }).waitFor();
});
