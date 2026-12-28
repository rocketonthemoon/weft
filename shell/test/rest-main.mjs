// The program of rest.test.mjs: the tab for the web in a plain window. Prints how often its page draws and its clock ticks in a second.
import { app, BrowserWindow, WebContentsView, session } from "electron";
import { web } from "../src/web.mjs";

app.whenReady().then(async () => {
  const own = session.fromPartition("rest");
  own.protocol.handle("https", () => new Response(`<!doctype html><title>Moves</title><p>It moves.</p><script>window.drawn = window.ticks = 0; (function f() { drawn++; requestAnimationFrame(f); })(); setInterval(() => ticks++, 20)</script>`, { headers: { "content-type": "text/html" } }));
  const realResolve = own.resolveHost.bind(own);
  own.resolveHost = (host, ...rest) => host === "moves.example.com" ? Promise.resolve({ endpoints: [{ address: "93.184.216.34" }] }) : realResolve(host, ...rest);
  const win = new BrowserWindow({ width: 900, height: 600 });
  const tabs = web({ win, session: own, View: WebContentsView, tell() {}, call() {}, leave() {} });
  await tabs.open("one", "https://moves.example.com/");
  const page = win.contentView.children.at(-1).webContents;
  while (page.isLoading() || !page.getURL()) await new Promise((ok) => setTimeout(ok, 50));
  const out = {};
  const wait = (ms) => new Promise((ok) => setTimeout(ok, ms));
  const count = async (name) => {
    await wait(1800);
    const now = () => page.executeJavaScript("[drawn, ticks]");
    const a = await now();
    await wait(1000);
    const b = await now();
    out[name] = { drawn: b[0] - a[0], ticks: b[1] - a[1] };
  };
  const rect = { x: 0, y: 0, width: 800, height: 500 };
  tabs.rest("one");
  await count("read and never shown");
  for (const n of ["first", "second"]) {
    tabs.show("one", rect);
    await count(`${n} time shown`);
    tabs.show("one", null);
    await count(`${n} time hidden`);
  }
  console.log(`RESULT ${JSON.stringify(out)}`);
  app.exit();
}).catch((e) => { console.log(`FAILED ${e.stack}`); app.exit(1); });
