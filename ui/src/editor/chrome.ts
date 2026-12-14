// Editor chrome: the tool rail, export menu, layer filter, Hide UI, zoom menu and the add-artboard button.
import { openSettings } from "./workspace.ts";
import { ed } from "./state.ts";
import { $, SVG_NS, api, closestTo, $input, app, plural, stage, toast, world } from "./core.ts";
import { historyStep } from "./keyboard.ts";
import { applyView, renderLayers, replayCanvasAnimations, scheduleOverlay, setAnimationsPaused } from "./render.ts";
import { copyExport, downloadPdf, downloadPng, downloadVideo, downloadZip, openPreview, type VideoExportOpts } from "./inspector.ts";
import { createNode, setTool } from "./selection.ts";
import { worldBounds, zoomCmd } from "./view.ts";
import { openProjectMenu } from "./projects.ts";
import { openCmdk } from "./cmdk.ts";
import { pagesModel } from "./pages.ts";
import { userInitials, youLabel } from "../lib/profile.ts";

function syncCollapsedUserAvatar() {
  const btn = document.getElementById("collapsed-agent-btn");
  const init = document.getElementById("collapsed-user-initials");
  if (init) init.textContent = userInitials();
  if (btn) btn.title = `${youLabel()} · MCP settings (Settings → MCP)`;
}

export const exportMenu = $("#export-menu");
export const collapsedPageMenu = $("#collapsed-page-menu");
let stageDotShift = { x: 0, y: 0 };
function countProjectLayers() {
  const S = ed.S;
  if (!S) return 0;
  const seen = new Set();
  for (const pid of S.pages || []) {
    const stack: string[] = [...(S.nodes[pid]?.children || [])];
    while (stack.length) {
      const nid = stack.pop();
      if (!nid || seen.has(nid) || !S.nodes[nid]) continue;
      seen.add(nid);
      for (const c of S.nodes[nid].children || []) stack.push(c);
    }
  }
  return seen.size;
}
// The menu's contents are ui/src/components/ExportMenu.svelte; it reads this when the menu opens.
// What the image export covers: the selected layers, else every artboard on the page (scope "project": on every page).
function frameTargets(scope = "page") {
  const S = ed.S;
  if (!S) return { ids: [] as string[], label: "", count: 0 };
  const ids = (ed.multi.length ? ed.multi : ed.sel ? [ed.sel] : []).filter((id) => S.nodes[id]);
  if (ids.length === 1) return { ids, label: S.nodes[ids[0]].name, count: 1 };
  if (ids.length) return { ids, label: plural(ids.length, "layer"), count: ids.length };
  if (scope === "project") {
    const pages = S.pages.filter((pid) => S.nodes[pid]?.children.length);
    const count = pages.reduce((n, pid) => n + S.nodes[pid].children.length, 0);
    return { ids, label: `${plural(count, "artboard")} · ${plural(pages.length, "page")}`, count };
  }
  const count = S.nodes[S.rootId]?.children.length || 0;
  return { ids, label: plural(count, "artboard"), count };
}
export function exportMenuModel() {
  if (!ed.S) return null;
  const selNode = ed.sel && ed.S.nodes[ed.sel];
  const root = ed.S.nodes[ed.S.rootId];
  const frames = frameTargets(), all = frameTargets("project");
  return {
    // scopes: with nothing selected and more than one page, the export can cover this page or every page.
    frames: { label: frames.label, count: frames.count, projectLabel: all.label, projectCount: all.count, scopes: !frames.ids.length && ed.S.pages.length > 1 },
    sel: selNode ? { name: selNode.name, node: { tag: selNode.tag, styles: selNode.styles } } : null,
    page: `${root.name} · ${plural(root.children.length, "artboard")}`,
    project: `.zip · ${plural(ed.S.pages.length, "page")} · ${plural(countProjectLayers(), "layer")}`,
    slug: ed.S.name.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "") || "project",
  };
}
export function exportAction(
  act: string,
  zipFmt?: string,
  scale?: number,
  scope = "page",
  includeShaders = false,
  videoOpts?: VideoExportOpts,
) {
  if (act === "download-png") return downloadPng(frameTargets(scope).ids, scale || 1, scope);
  if (act === "download-pdf") return downloadPdf(frameTargets(scope).ids, scope);
  if (act === "download-video") return downloadVideo(frameTargets(scope).ids, scope, videoOpts);
  if (act === "copy-sel-html") return copyExport("html", ed.sel, includeShaders);
  if (act === "copy-sel-jsx") return copyExport("jsx", ed.sel, includeShaders);
  if (act === "copy-page-html") return copyExport("html", null, includeShaders);
  if (act === "copy-page-jsx") return copyExport("jsx", null, includeShaders);
  if (act === "download-zip") return downloadZip(ed.S?.id, zipFmt, includeShaders);
}
export function openExportMenu(open = exportMenu.hidden) {
  if (open) openProjectMenu(false);
  exportMenu.hidden = !open;
  const btn = $("#export-btn");
  btn.setAttribute("aria-expanded", String(open));
  if (open) {
    const r = btn.getBoundingClientRect();
    exportMenu.style.top = `${Math.round(r.bottom + 8)}px`;
    exportMenu.style.right = `${Math.max(12, Math.round(window.innerWidth - r.right))}px`;
    window.weft.events.dispatchEvent(new Event("export-menu"));
    void fetch("/api/export/warm", { method: "POST" }).catch(() => undefined);
  }
}
function renderCollapsedPageMenu() {
  const frag = document.createDocumentFragment();
  for (const p of pagesModel()) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.dataset.pageId = p.id;
    if (p.current) btn.className = "cur";
    const check = document.createElement("span");
    check.className = "check-slot";
    if (p.current) {
      const svg = document.createElementNS(SVG_NS, "svg");
      svg.setAttribute("width", "12");
      svg.setAttribute("height", "12");
      svg.setAttribute("viewBox", "0 0 12 12");
      svg.setAttribute("fill", "none");
      svg.setAttribute("aria-hidden", "true");
      const path = document.createElementNS(SVG_NS, "path");
      path.setAttribute("d", "M2.5 6.2l2.3 2.3 4.7-5");
      path.setAttribute("stroke", "currentColor");
      path.setAttribute("stroke-width", "1.6");
      path.setAttribute("stroke-linecap", "round");
      path.setAttribute("stroke-linejoin", "round");
      svg.appendChild(path);
      check.appendChild(svg);
    }
    const name = document.createElement("span");
    name.className = "pn";
    name.textContent = p.name;
    btn.append(check, name);
    frag.appendChild(btn);
  }
  collapsedPageMenu.replaceChildren(frag);
}
export function setCollapsedPageMenuOpen(open: boolean) {
  if (open) {
    openProjectMenu(false);
    renderCollapsedPageMenu();
  }
  collapsedPageMenu.hidden = !open;
  $("#collapsed-page-btn").setAttribute("aria-expanded", String(open));
}
// Hide UI collapses the top bar and sidebars (showing only the top-left pill, tool rail, and inspector when a layer is selected).
// Compensate ed.view by the stage's viewport shift so the canvas and dot grid stay stationary on screen.
export function setUiHidden(on = !app.classList.contains("ui-hidden")) {
  syncCollapsedUserAvatar();
  const wasHidden = app.classList.contains("ui-hidden");
  const before = wasHidden !== on ? stage.getBoundingClientRect() : null;
  app.classList.toggle("ui-hidden", on);
  setCollapsedPageMenuOpen(false);
  openProjectMenu(false);
  openExportMenu(false);
  setZoomMenuOpen(false);
  if (before && before.width > 0 && before.height > 0) {
    const after = stage.getBoundingClientRect();
    const dx = before.left - after.left;
    const dy = before.top - after.top;
    ed.uiHiddenShift = on ? { x: dx, y: dy } : { x: 0, y: 0 };
    stageDotShift = { x: stageDotShift.x + dx, y: stageDotShift.y + dy };
    app.style.setProperty("--stage-dot-x", `${stageDotShift.x}px`);
    app.style.setProperty("--stage-dot-y", `${stageDotShift.y}px`);
    if (dx || dy) {
      ed.view.x += dx;
      ed.view.y += dy;
      applyView();
      return;
    }
  } else if (!on) {
    ed.uiHiddenShift = { x: 0, y: 0 };
  }
  setTimeout(scheduleOverlay);
}
export function setLeftMode(mode: "design" | "theme") {
  const designPane = $("#left-design-pane");
  const themePane = $("#left-theme-pane");
  designPane.hidden = mode !== "design";
  themePane.hidden = mode !== "theme";
  for (const b of document.querySelectorAll<HTMLElement>("#left-mode-tabs [data-left-mode]")) {
    const on = b.dataset.leftMode === mode;
    b.classList.toggle("on", on);
    b.setAttribute("aria-selected", String(on));
  }
}

export function setZoomMenuOpen(open: boolean) {
  $("#zoom-menu").hidden = !open;
  $("#zoom-btn").setAttribute("aria-expanded", String(open));
}

// Listeners and initial state; ./index.ts runs each module's setup() once, in startup order.
export function setup() {
  $("#rail").addEventListener("click", (e) => {
    const b = closestTo(e, ".tool");
    if (!b) return;
    if (b.dataset.cmd === "undo") return historyStep("undo");
    if (b.dataset.cmd === "redo") return historyStep("redo");
    if (b.dataset.cmd === "shaders") return window.weft.openShaders();
    if (b.dataset.cmd === "fit") return zoomCmd("fit");
    if (b.dataset.cmd === "cmdk") return openCmdk(true);
    if (b.dataset.tool) setTool(b.dataset.tool);
  });
  $("#top-preview-btn").addEventListener("click", () => openPreview(ed.sel || ed.S?.nodes[ed.S.rootId]?.children[0] || ""));
  $("#export-btn").addEventListener("click", () => openExportMenu());
  document.addEventListener("pointerdown", (e) => {
    if (!exportMenu.hidden && !closestTo(e, "#export-menu, #export-btn")) openExportMenu(false);
    if (!collapsedPageMenu.hidden && !closestTo(e, "#collapsed-page-menu, #collapsed-page-btn")) setCollapsedPageMenuOpen(false);
  });
  $("#layer-filter").addEventListener("keydown", (e) => {
    if (e.key === "Escape") {
      e.stopPropagation(); e.preventDefault();
      if (ed.layerFilter) {
        ed.layerFilter = ""; $input("#layer-filter").value = "";
        $("#layer-filter-clear").hidden = true; $("#layer-filter-kbd").hidden = false;
        renderLayers();
      }
      $("#layer-filter").blur();
    }
  });
  $("#layer-filter").addEventListener("input", (e) => {
    ed.layerFilter = (e.target as HTMLInputElement).value;
    $("#layer-filter-clear").hidden = !ed.layerFilter;
    $("#layer-filter-kbd").hidden = Boolean(ed.layerFilter);
    renderLayers();
  });
  $("#layer-filter-clear").addEventListener("click", () => {
    ed.layerFilter = ""; $input("#layer-filter").value = "";
    $("#layer-filter-clear").hidden = true; $("#layer-filter-kbd").hidden = false;
    renderLayers(); $("#layer-filter").focus();
  });
  $("#show-ui").addEventListener("click", () => setUiHidden(false));
  $("#collapsed-page-btn").addEventListener("click", () => setCollapsedPageMenuOpen(collapsedPageMenu.hidden));
  collapsedPageMenu.addEventListener("wheel", (e) => e.stopPropagation());
  collapsedPageMenu.addEventListener("click", (e) => {
    const b = closestTo(e, "[data-page-id]");
    const id = b?.dataset.pageId;
    if (!id) return;
    setCollapsedPageMenuOpen(false);
    if (id !== ed.S?.rootId) void api("POST", `/api/pages/${encodeURIComponent(id)}/open`);
  });
  $("#zoom-btn").addEventListener("click", () => setZoomMenuOpen($("#zoom-menu").hidden));
  $("#zoom-menu").addEventListener("click", (e) => { const b = closestTo(e, "[data-zoom]"); if (!b || !b.dataset.zoom) return; setZoomMenuOpen(false); zoomCmd(b.dataset.zoom); });
  setAnimationsPaused(ed.animationsPaused);
  $("#pause-anims-btn").addEventListener("click", () => {
    setAnimationsPaused(!ed.animationsPaused);
    toast(ed.animationsPaused ? "Canvas animations paused" : "Canvas animations playing");
  });
  $("#replay-anims-btn").addEventListener("click", () => {
    setZoomMenuOpen(false);
    replayCanvasAnimations();
    toast("Replayed animations");
  });
  document.addEventListener("pointerdown", (e) => { if (!$("#zoom-menu").hidden && !closestTo(e, "#zoom-menu, #zoom-btn")) setZoomMenuOpen(false); });
  $("#hide-ui").addEventListener("click", () => setUiHidden(true));
  $("#agent-status").addEventListener("click", () => openSettings(true, "mcp"));
  $("#collapsed-agent-btn").addEventListener("click", () => openSettings(true, "mcp"));
  syncCollapsedUserAvatar();
  queueMicrotask(() => window.weft?.events.addEventListener("profile", syncCollapsedUserAvatar));
  $("#add-artboard").addEventListener("click", () => {
    const S = ed.S;
    if (!S) return;
    const b = worldBounds([...world.children]);
    createNode({ parentId: S.rootId, tag: "section", name: `Frame ${S.nodes[S.rootId].children.length + 1}`,
      styles: { left: b ? Math.round(b.x + b.w + 80) : 0, top: b ? Math.round(b.y) : 0 } });
  });
  $("#left-mode-tabs").addEventListener("click", (e) => {
    const b = closestTo(e, "[data-left-mode]");
    if (b?.dataset.leftMode === "theme" || b?.dataset.leftMode === "design") {
      setLeftMode(b.dataset.leftMode);
    }
  });
  window.addEventListener("resize", scheduleOverlay);
  if (typeof ResizeObserver !== "undefined") new ResizeObserver(scheduleOverlay).observe(stage);
}
