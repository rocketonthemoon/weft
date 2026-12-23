// Runs before the page in every frame of weft's window, in a world of its own that pages can't see.
//
// In weft's page it offers `weftShell`. In the app's pages it is weft's helper: it tells the shell which address
// a frame shows. The shell checks who sent each message; nothing here is trusted.
const { contextBridge, ipcRenderer } = require("electron");

const own = process.argv.find((a) => a.startsWith("--weft-origin="))?.slice("--weft-origin=".length);

if (window === window.top) {
  if (location.origin === own) {
    contextBridge.exposeInMainWorld("weftShell", {
      onPage(fn) {
        ipcRenderer.on("page", (_, m) => fn(m));
      },
      onMark(fn) {
        ipcRenderer.on("mark", () => fn());
      },
      chooseFolder: () => ipcRenderer.invoke("choose-folder"),
      capture: (rect) => ipcRenderer.invoke("capture", rect),
      describe: (name, rect) => ipcRenderer.invoke("describe", name, rect),
      platform: process.platform,
    });
  }
} else if (window.parent === window.top) {
  const say = (kind, m) => ipcRenderer.send("frame", { kind, ...m });
  const ready = () => say("ready", { title: document.title.slice(0, 300) });
  if (document.readyState === "loading") addEventListener("DOMContentLoaded", ready, { once: true });
  else ready();
  // The pages that this one links to, also when the app writes its links later or changes them.
  let told = "";
  const links = () => {
    const found = new Set();
    for (const a of document.querySelectorAll("a[href]")) {
      if (a.origin === location.origin && !a.hasAttribute("download") && found.size < 200) found.add(a.origin + a.pathname + a.search);
    }
    const now = [...found].join("\n");
    if (now && now !== told) say("links", { links: [...found] });
    told = now;
  };
  let soon = 0;
  addEventListener("DOMContentLoaded", () => {
    links();
    new MutationObserver(() => { soon ||= setTimeout(() => { soon = 0; links(); }, 500); }).observe(document, { childList: true, subtree: true });
  }, { once: true });
  // Real clicks and keys only: a script can't pretend to be the person.
  for (const type of ["pointerdown", "keydown"]) addEventListener(type, (e) => { if (e.isTrusted) say("press"); }, { capture: true, passive: true });
  // While Alt is held the person marks an area; weft's page can't see the key when this frame has the focus.
  let alt = false;
  const hold = (on) => { if (on !== alt) say("alt", { on: (alt = on) }); };
  addEventListener("keydown", (e) => { if (e.isTrusted) hold(e.key === "Alt" && !e.ctrlKey && !e.metaKey); }, { capture: true, passive: true });
  addEventListener("keyup", (e) => { if (e.isTrusted && e.key === "Alt") hold(false); }, { capture: true, passive: true });
  // The page scrolls first. What it can't use moves the canvas; with Ctrl or Command it zooms.
  addEventListener("wheel", (e) => {
    if (!e.isTrusted || e.defaultPrevented) return;
    const zoom = e.ctrlKey || e.metaKey;
    if (!zoom && canScroll(e)) return;
    e.preventDefault();
    const unit = e.deltaMode === 1 ? 16 : 1;
    say("wheel", { dx: e.deltaX * unit, dy: e.deltaY * unit, x: e.clientX, y: e.clientY, zoom });
  }, { passive: false });
}

let last = 0; // a scroll that reached the end of the page stays there until it stops
function canScroll(e) {
  const now = e.timeStamp;
  const root = document.scrollingElement;
  for (let el = e.target instanceof Element ? e.target : root; el; el = el.parentElement) {
    const s = getComputedStyle(el);
    const open = (v) => v === "auto" || v === "scroll" || (el === root && v !== "hidden" && v !== "clip");
    const y = e.deltaY && open(s.overflowY) && (e.deltaY < 0 ? el.scrollTop > 0 : el.scrollTop + el.clientHeight < el.scrollHeight - 1);
    const x = e.deltaX && open(s.overflowX) && (e.deltaX < 0 ? el.scrollLeft > 0 : el.scrollLeft + el.clientWidth < el.scrollWidth - 1);
    if (x || y) {
      last = now;
      return true;
    }
  }
  if (now - last < 250) {
    last = now;
    return true;
  }
  return false;
}
