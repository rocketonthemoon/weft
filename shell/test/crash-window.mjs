// For failures.test.mjs: types into a file, breaks the window, and tells what the new window shows.
// In a program of its own, because Playwright itself trips over a page that crashes while it watches.
import { _electron } from "playwright-core";

const [shellDir, name, text] = process.argv.slice(2);
process.on("unhandledRejection", (e) => {
  if (!/Target crashed|Assertion error/.test(String(e))) throw e;
});
const weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), shellDir] });
const win = await weft.firstWindow({ timeout: 15000 });
win.setDefaultTimeout(8000);
await win.getByRole("button", { name: /harbor/ }).first().click();
await win.getByText("Layers", { exact: true }).waitFor(); // the project is open: that shows its pages first
await win.getByRole("button", { name: "Files", exact: true }).click();
await win.getByRole("treeitem", { name, exact: true }).click();
await win.locator(".view-lines").click();
await win.keyboard.press("ControlOrMeta+End");
await win.keyboard.type(text);
await new Promise((r) => setTimeout(r, 900)); // it is kept a moment after the typing

const js = (code) => weft.evaluate(({ BrowserWindow }, c) => BrowserWindow.getAllWindows()[0].webContents.executeJavaScript(c), code);
await js("window.before = true");
await weft.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows()[0].webContents.forcefullyCrashRenderer());
let shows = null;
for (let i = 0; i < 100 && !shows?.text; i++) {
  await new Promise((r) => setTimeout(r, 100));
  shows = await js("window.before ? null : ({ text: document.querySelector('.view-lines')?.innerText, notSaved: document.body.innerText.includes('Not saved') })").catch(() => null);
}
console.log(JSON.stringify(shows));
await weft.evaluate(({ app }) => app.quit()).catch(() => {});
await new Promise((ok) => (weft.process().exitCode === null ? weft.process().once("exit", ok) : ok()));
process.exit(0);
