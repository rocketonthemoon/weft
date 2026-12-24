// Apps that are harder to show: https with a certificate made at home, and a page that refuses to be inside another.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { createServer } from "node:https";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { shut } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-local-"));
const servers = [];
let weft, win, origin, other;

const until = async (fn, what) => {
  let last;
  for (let i = 0; i < 80; i++) {
    try { if ((last = await fn())) return last; } catch (e) { last = e; }
    await new Promise((r) => setTimeout(r, 100));
  }
  assert.fail(`${what} (last: ${String(last)})`);
};
const frame = async () => (await win.locator("iframe").first().elementHandle()).contentFrame();

before(async () => {
  const goroot = execFileSync("go", ["env", "GOROOT"], { encoding: "utf8" }).trim();
  execFileSync("go", ["run", path.join(goroot, "src/crypto/tls/generate_cert.go"), "--host", "localhost"], { cwd: tmp, stdio: "ignore" });
  const keys = { key: readFileSync(path.join(tmp, "key.pem")), cert: readFileSync(path.join(tmp, "cert.pem")) };
  const serve = () => new Promise((ok) => {
    const s = createServer(keys, (q, r) => {
      const signed = /signed=in/.test(q.headers.cookie ?? "");
      if (q.method === "POST") return r.writeHead(303, { "Set-Cookie": "signed=in; HttpOnly; Secure; SameSite=Lax; Path=/", Location: "/" }).end();
      r.setHeader("Content-Type", "text/html");
      if (q.url === "/alone") return r.end("<title>Alone</title><h1></h1><script>document.querySelector('h1').textContent = top === self ? 'shown' : 'not in a frame'</script>");
      r.end(`<title>Local</title><h1>${signed ? "signed in" : "signed out"}</h1><form method="post"><button>Sign in</button></form><a href="/alone">Alone</a>`);
    }).listen(0, "127.0.0.1", () => ok(`https://localhost:${s.address().port}`));
    servers.push(s);
  });
  [origin, other] = [await serve(), await serve()];
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await weft.firstWindow({ timeout: 15000 });
  win.setDefaultTimeout(8000);
  await win.fill("form input", origin);
  await win.keyboard.press("Enter");
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  for (const s of servers) { s.closeAllConnections(); s.close(); }
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("https with a certificate made at home works, with its sign-in", async () => {
  await until(async () => (await (await frame()).textContent("h1", { timeout: 500 })) === "signed out", "the page is shown");
  await (await frame()).evaluate(() => document.querySelector("form").requestSubmit());
  await until(async () => (await (await frame()).textContent("h1", { timeout: 500 })) === "signed in", "the sign-in holds");
});

test("only the app on the canvas may have such a certificate", async () => {
  const got = await weft.evaluate(({ BrowserWindow }, url) => {
    const w = new BrowserWindow({ show: false });
    return w.loadURL(url).then(() => "opened", (e) => e.code).finally(() => w.destroy());
  }, other);
  assert.match(got, /^ERR_CERT/);
});

test("a page that refuses to be inside another opens in its own window, signed in", async () => {
  await win.fill("form input", `${origin}/alone`);
  await win.keyboard.press("Enter");
  const popup = weft.waitForEvent("window");
  await win.getByRole("button", { name: "Open /alone in its own window" }).click();
  const w = await popup;
  await until(async () => (await w.textContent("h1")) === "shown", "it works there");
  await w.goto(origin);
  assert.equal(await w.textContent("h1"), "signed in");
  assert.equal(await w.evaluate("typeof weftShell"), "undefined");
  // A sign-in in that window counts on the canvas too.
  await weft.evaluate(({ session }) => session.defaultSession.clearStorageData({ storages: ["cookies"] }));
  await w.evaluate(() => document.querySelector("form").requestSubmit());
  await until(async () => (await w.textContent("h1")) === "signed in", "signed in there");
  await w.close();
  await win.locator("aside button.row", { has: win.getByText("/", { exact: true }) }).click();
  await win.getByRole("button", { name: "Load / again" }).click();
  await until(async () => { const f = win.frames().find((x) => x.url() === `${origin}/`); return (await f.textContent("h1", { timeout: 500 })) === "signed in"; }, "signed in here");
});
