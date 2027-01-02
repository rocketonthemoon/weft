// Runs before weft's own top-level page, in an isolated world.
// App preview iframes NEVER load this file; they receive the minimal isolated helper in preview-preload.cjs.
const { contextBridge, ipcRenderer } = require("electron");

(() => {
  if (window !== window.top) return;

  const own = process.argv.find((a) => a.startsWith("--weft-origin="))?.slice("--weft-origin=".length);
  const isOwnOrigin = () => (own ? location.origin === own : location.protocol === "http:" && (location.hostname === "127.0.0.1" || location.hostname === "localhost") && ipcRenderer.sendSync("is-weft-origin") === true);

  if (isOwnOrigin()) {
    contextBridge.exposeInMainWorld("weftShell", {
      onPage(fn) {
        ipcRenderer.on("page", (_, m) => fn(m));
      },
      onSearch(fn) {
        ipcRenderer.on("search", () => fn());
      },
      onMenu(fn) {
        ipcRenderer.on("menu", (_, what) => fn(what));
      },
      onComment(fn) {
        ipcRenderer.on("comment", () => fn());
      },
      onCalled(fn) {
        ipcRenderer.on("called", (_, thread) => fn(thread));
      },
      notify: (m) => ipcRenderer.invoke("notify", m),
      onExport(fn) {
        ipcRenderer.on("export", () => fn());
      },
      endPages: () => ipcRenderer.invoke("end-pages"),
      keepDraft: (folder, text) => ipcRenderer.invoke("keep-draft", folder, text),
      keepDraftNow: (folder, text) => ipcRenderer.sendSync("keep-draft-now", folder, text),
      readDraft: (folder) => ipcRenderer.invoke("read-draft", folder),
      chooseFolder: () => ipcRenderer.invoke("choose-folder"),
      takeLaunchFolder: () => ipcRenderer.invoke("take-launch-folder"),
      onOpenFolder(fn) {
        ipcRenderer.on("open-folder", (_, folder) => fn(folder));
      },
      cliStatus: () => ipcRenderer.invoke("cli-status"),
      installCli: () => ipcRenderer.invoke("install-cli"),
      uninstallCli: () => ipcRenderer.invoke("uninstall-cli"),
      newer: () => ipcRenderer.invoke("newer"),
      getNewer: () => ipcRenderer.invoke("get-newer"),
      openPage: (address) => ipcRenderer.invoke("open-page", address),
      clearCache: () => ipcRenderer.invoke("clear-cache"),
      front: () => ipcRenderer.invoke("front"),
      openWeb: (address) => ipcRenderer.invoke("open-web", address),
      textSize: (percent) => ipcRenderer.invoke("text-size", percent),
      menus: () => ipcRenderer.invoke("menus"),
      openMenu: (at, x, y) => ipcRenderer.invoke("open-menu", at, x, y),
      web: (what, id, m) => ipcRenderer.invoke("web", what, id, m),
      still: (on) => ipcRenderer.invoke("still", on),
      capture: (rect) => ipcRenderer.invoke("capture", rect),
      captureWindow: () => ipcRenderer.invoke("capture-window"),
      capturePage: (opts) => ipcRenderer.invoke("capture-page", opts),
      export: (job) => ipcRenderer.invoke("export", job),
      draw: (html, name, scale) => ipcRenderer.invoke("draw", html, name, scale),
      stopExport: () => ipcRenderer.invoke("stop-export"),
      showExport: () => ipcRenderer.invoke("show-export"),
      revealPath: (root, rel) => ipcRenderer.invoke("reveal-path", root, rel),
      describe: (name, rect) => ipcRenderer.invoke("describe", name, rect),
      ask: (name, what, ...args) => ipcRenderer.invoke("ask-page", name, what, args),
      hands: (what, name, m) => ipcRenderer.invoke("hands", what, name, m),
      trace: (name, places, words) => ipcRenderer.invoke("trace", name, places, words),
      platform: process.platform,
      version: process.argv.find((a) => a.startsWith("--weft-version="))?.slice("--weft-version=".length) ?? "",
    });
  }
  document.addEventListener("fullscreenchange", () => ipcRenderer.send("full", document.fullscreenElement !== null));
  // Where the person writes. If a page takes the focus from there, the shell brings it back.
  const writes = (el) => ipcRenderer.send("writing", Boolean(el?.editContext || el?.isContentEditable || el?.matches?.("textarea, input:not([type=checkbox], [type=radio], [type=button], [type=range])")));
  addEventListener("focusin", (e) => { if (e.target?.tagName !== "IFRAME") writes(e.target); }, { capture: true, passive: true });
  addEventListener("pointerdown", () => setTimeout(() => { if (document.activeElement === document.body) writes(null); }), { capture: true, passive: true });
})();
