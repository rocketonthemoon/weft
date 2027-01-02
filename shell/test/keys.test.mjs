// weft with the keyboard alone, and with larger text.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { access, ownAgent, pickModel, shut, windowOf, withRightPane, withTerminal } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-keys-"));
const project = path.join(tmp, "harbor");
const fake = path.join(tmp, `fake-agent${process.platform === "win32" ? ".exe" : ""}`);
let weft, win;
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `keys-${name}.png`) }) : undefined);
const until = async (fn, what) => { let r; for (let i = 0; i < 100; i++) { if ((r = await fn())) return r; await new Promise((ok) => setTimeout(ok, 100)); } throw new Error(`waited too long: ${what}`); };
const button = (name) => win.getByRole("button", { name, exact: true });
const press = async (...keys) => { for (const k of keys) await win.keyboard.press(k); };
/** Made keys do not reach the menu of the window. This does what its keys do. */
const menu = (label) => weft.evaluate(({ Menu }, l) => { for (const m of Menu.getApplicationMenu().items) m.submenu?.items.find((i) => i.label === l)?.click(); }, label);
/** What has the keyboard, by its name. */
const on = () => win.evaluate(() => { const e = document.activeElement; return e.getAttribute("aria-label") || e.textContent.trim() || e.localName; });
const camera = () => win.locator(".world").evaluate((e) => e.style.transform);
const still = async () => { let was = ""; await until(async () => { const now = await camera(); await win.waitForTimeout(150); return now === was || void (was = now); }, "the canvas is still"); return was; };
const message = () => win.getByRole("combobox", { name: /^Message/ });
const ask = async (text) => {
  await message().fill(text);
  await press("Enter");
  await win.waitForTimeout(400);
  await until(async () => !(await win.locator(".composer").getByRole("button", { name: "Stop", exact: true }).count()), "the agent is done");
  return win.locator(".thread > .says").last().innerText();
};

before(async () => {
  execFileSync("go", ["build", "-o", fake, "./internal/agent/fakeagent/fake-agent"], { cwd: path.join(shellDir, "..") });
  mkdirSync(project);
  const rows = Array.from({ length: 60 }, (_, i) => `<p>Line ${i}</p>`).join("");
  writeFileSync(path.join(project, "style.css"), "h1 { font-size: clamp(20px, 4vw, 48px); }\n");
  const page = (title, more = "") => `<!doctype html><title>${title}</title><link rel="stylesheet" href="/style.css"><h1>${title}</h1>${more}`;
  writeFileSync(path.join(project, "index.html"), page("Trips", `<a href="/prices.html">Prices</a> <a href="/map.html">Map</a> <button onclick="this.textContent = 'Pressed'">Press me</button><section>${rows}</section>`));
  writeFileSync(path.join(project, "prices.html"), page("Prices"));
  writeFileSync(path.join(project, "map.html"), page("Map"));
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  win.setDefaultTimeout(10000);
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
  await button("Open a folder").first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").nth(2).waitFor();
  await withRightPane(win);
  await win.getByRole("button", { name: "Add an agent" }).click();
  await ownAgent(win);
  await win.getByLabel("Name", { exact: true }).fill("Skipper");
  await win.getByLabel("Command").fill(fake);
  await button("Save").click();
  await button("Close the settings").click();
  await pickModel(win);
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("a place is marked without the mouse: the canvas holds still, and the person can write", async () => {
  await win.locator(".row.page").first().click();
  await button("Pages and layers").focus();
  await press("Shift+Digit2");
  const was = await still();
  await press("c", "Escape");
  await win.waitForTimeout(700);
  assert.equal(await still(), was, "Esc moves nothing");
  await press("c", "Enter");
  await win.locator(".composer .marks img").waitFor();
  await until(() => win.evaluate(() => document.activeElement.matches(".composer textarea")), "the message has the keyboard");
  await win.waitForTimeout(1300);
  assert.equal(await still(), was, "the canvas moved");
  await win.locator(".composer .marks").getByRole("button", { name: /^Remove/ }).click();
});

test("the canvas stays where it was when a file was open, and can't be reached behind it", async () => {
  await win.locator(".row.page").nth(1).click();
  await press("Shift+Digit2");
  const was = await still();
  await press("ControlOrMeta+p");
  await win.keyboard.type("index");
  await win.getByRole("dialog", { name: "Go to a file" }).getByRole("option", { name: "index.html" }).waitFor();
  await press("Enter");
  await until(() => win.evaluate(() => !!document.activeElement.closest(".monaco-editor")), "the file can be written in at once");
  const open = await win.evaluate(() => [...document.querySelectorAll(".world button, .tools button, .world iframe")].filter((e) => !e.closest("[inert]") && e.tabIndex >= 0 && !e.closest(".over")).length);
  assert.equal(open, 0, "nothing behind the file takes the keyboard");
  await press("ControlOrMeta+w");
  await until(async () => (await on()) === "Canvas", "the tab in front has the keyboard");
  assert.equal(await still(), was);
});

test("F6 goes through the parts of the window, and a page has one stop", async () => {
  await withTerminal(win);
  await message().focus();
  const seen = [];
  const part = () => win.evaluate(() => { const e = document.activeElement; return e.closest('section[aria-label="Terminal"]') ? "terminal" : e.closest("nav, aside:not(.agent)") ? "left" : e.closest(".right") ? "right" : e.closest("main") ? "canvas" : "nothing"; });
  for (let i = 0; i < 3; i++) { await press("F6"); seen.push(await part()); }
  assert.deepEqual(seen, ["left", "canvas", "terminal"]);
  await menu("Write to the Agent"); // out of the terminal, too
  await until(async () => (await part()) === "right", "the message has the keyboard");
  await press("Shift+F6", "Shift+F6");
  await press("ControlOrMeta+Shift+j");
  await until(async () => (await part()) === "right", "with its keys");
  await press("Shift+F6", "Shift+F6");
  assert.equal(await part(), "canvas", "back, and past the terminal");
  await win.locator(".world .tab .name").first().focus();
  await press("ArrowRight");
  assert.match(await on(), /^Load .* again$/);
  await press("ArrowLeft", "Tab");
  assert.doesNotMatch(await on(), /^(Load|Open|Take) /);
});

test("Ctrl+J opens the terminal ready to type, and shuts it", async () => {
  const pane = button("Bottom pane");
  if ((await pane.getAttribute("aria-pressed")) === "true") await pane.click();
  await menu("Bottom Pane");
  await until(() => win.evaluate(() => !!document.activeElement.closest(".term")), "the terminal has the keyboard");
  await pane.click();
});

test("the menus of the agent work like all others", async () => {
  await button("Threads").focus();
  await press("Enter");
  await until(() => win.evaluate(() => !!document.activeElement.closest(".right .column, .agent .menu")), "the threads have the keyboard");
  const beside = await win.locator(".right .column").count();
  await press("Escape");
  if (beside) {
    // The threads stand beside the agent and stay there. Escape goes back to the message, and their button puts them away.
    await until(() => win.evaluate(() => !!document.activeElement.closest(".composer")), "the message has it");
    await button("Threads").focus();
    await press("Enter");
  } // In a narrow window, such as on a small test machine, they are a menu like all others.
  await until(async () => (await on()) === "Threads" && !(await win.locator(".right .column, .agent .menu").count()), "the button has it back");
  await button("More").focus();
  await press("Enter");
  await until(() => win.evaluate(() => !!document.activeElement.closest(".menu")), "More has the keyboard");
  await press("Escape");
  assert.equal(await win.locator(".menu").count(), 0);
  await until(async () => (await on()) === "More", "More has it back");
});

test("a change in the Design tab says what else it changed", async () => {
  await win.getByRole("tab", { name: "Design" }).click();
  await win.locator(".row.page").first().click();
  await press("Shift+Digit2");
  await win.getByRole("tree", { name: "Layers" }).getByRole("treeitem", { name: /^Heading/ }).click();
  const size = win.getByRole("spinbutton", { name: "Size in pixels" });
  await size.fill("30");
  await press("Enter");
  await win.getByText("It also changed 2 other pages on the canvas.").waitFor();
  await win.getByText("Before, it was clamp(20px, 4vw, 48px).").waitFor();
  await shoot("shared");
});

test("what is chosen on the page is in sight in Layers", async () => {
  await win.setViewportSize({ width: 1280, height: 720 }).catch(() => {});
  await until(async () => !(await win.locator("iframe.old").count()), "no page is being loaded again");
  const frame = win.locator('iframe[aria-label="Trips"]');
  await button("Choose an element").click();
  const inner = await (await frame.elementHandle()).contentFrame();
  const at = await inner.evaluate(() => { const r = [...document.querySelectorAll("p")][22].getBoundingClientRect(); return [r.x + 10, r.y + 5, innerWidth, r.y]; });
  const box = await frame.boundingBox();
  await win.mouse.click(box.x + (at[0] * box.width) / 1280, box.y + (at[1] * box.width) / 1280);
  const row = win.getByRole("treeitem", { selected: true });
  await row.waitFor();
  await until(() => row.evaluate((e) => { const aside = e.closest("aside"); if (!aside) return false; const [a, b] = [e.getBoundingClientRect(), aside.getBoundingClientRect()]; return a.top >= b.top && a.bottom <= b.bottom; }), "its row is in sight");
});

test("larger text: weft remembers it, and clicks and pictures still land where they should", async () => {
  await win.getByRole("tab", { name: "Agent", exact: true }).click();
  const factor = () => weft.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows()[0].webContents.getZoomFactor());
  await message().focus();
  await press("ControlOrMeta+=", "ControlOrMeta+=", "ControlOrMeta+=");
  await win.getByText("Text size: 150%").waitFor(); // each press counts, also while the one before is being saved
  assert.ok(Math.abs((await factor()) - 1.5) < 0.01);
  assert.equal(await win.evaluate(async () => /"look\.textSize":\s*150/.test(JSON.stringify(await (await fetch("/live/settings")).json()).replaceAll("\\", ""))), true, "it is remembered");
  await shoot("large");
  assert.equal(await message().count(), 1, "the agent stays where it was");
  await ask("tool weft_state");
  await access(win, "Full access");
  const looked = await ask('tool page_read {"page":"/"}');
  const id = looked.split("\n").find((l) => l.includes("Press me"))?.match(/\be\d+\b|\[(\w+)\]/)?.[0].replace(/[[\]]/g, "");
  assert.ok(id, looked.slice(0, 600));
  await ask(`tool page_do ${JSON.stringify({ page: "/", steps: [{ do: "click", element: id }] })}`);
  await win.frameLocator('iframe[aria-label="Trips"]').getByRole("button", { name: "Pressed" }).waitFor();
  await message().focus();
  await press("ControlOrMeta+0");
  await until(async () => (await factor()) === 1, "the usual size");
});
