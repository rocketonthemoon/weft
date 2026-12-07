// Editor chrome: the tool rail, export menu, layer filter, Hide UI, zoom menu and the add-artboard button.
import { openSettings } from "./workspace.ts";
import { ed } from "./state.ts";
import { $, closestTo, $input, app, plural, stage, world } from "./core.ts";
import { historyStep } from "./keyboard.ts";
import { renderLayers, scheduleOverlay } from "./render.ts";
import { copyExport, downloadPdf, downloadPng, downloadZip, openPreview } from "./inspector.ts";
import { createNode, setTool } from "./selection.ts";
import { worldBounds, zoomCmd } from "./view.ts";
import { openProjectMenu } from "./projects.ts";
import { openCmdk } from "./cmdk.ts";

export const exportMenu = $("#export-menu");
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
export function exportAction(act: string, zipFmt?: string, scale?: number, scope = "page") {
  if (act === "download-png") return downloadPng(frameTargets(scope).ids, scale || 1, scope);
  if (act === "download-pdf") return downloadPdf(frameTargets(scope).ids, scope);
  if (act === "copy-sel-html") return copyExport("html", ed.sel);
  if (act === "copy-sel-jsx") return copyExport("jsx", ed.sel);
  if (act === "copy-page-html") return copyExport("html", null);
  if (act === "copy-page-jsx") return copyExport("jsx", null);
  if (act === "download-zip") return downloadZip(ed.S?.id, zipFmt);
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
  }
}
// Hide UI keeps the canvas controls: the HUD button flips to "Show UI".
export function setUiHidden(on = !app.classList.contains("ui-hidden")) {
  app.classList.toggle("ui-hidden", on);
  const b = $("#hud-hide-ui");
  b.textContent = on ? "Show UI" : "Hide";
  b.classList.toggle("show-ui-btn", on);
  b.title = on ? "Show UI (Ctrl+\\)" : "Hide UI (Ctrl+\\)";
  setTimeout(scheduleOverlay);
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
    if (b.dataset.cmd === "fit") return zoomCmd("fit");
    if (b.dataset.cmd === "cmdk") return openCmdk(true);
    if (b.dataset.tool) setTool(b.dataset.tool);
  });
  $("#top-preview-btn").addEventListener("click", () => openPreview(ed.sel || ed.S?.nodes[ed.S.rootId]?.children[0] || ""));
  $("#export-btn").addEventListener("click", () => openExportMenu());
  document.addEventListener("pointerdown", (e) => { if (!exportMenu.hidden && !closestTo(e, "#export-menu, #export-btn")) openExportMenu(false); });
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
  $("#zoom-btn").addEventListener("click", () => setZoomMenuOpen($("#zoom-menu").hidden));
  $("#zoom-menu").addEventListener("click", (e) => { const b = closestTo(e, "[data-zoom]"); if (!b || !b.dataset.zoom) return; setZoomMenuOpen(false); zoomCmd(b.dataset.zoom); });
  document.addEventListener("pointerdown", (e) => { if (!$("#zoom-menu").hidden && !closestTo(e, "#zoom-menu, #zoom-btn")) setZoomMenuOpen(false); });
  $("#hud-fit").addEventListener("click", () => zoomCmd("fit"));
  $("#hud-hide-ui").addEventListener("click", () => setUiHidden());
  $("#hide-ui").addEventListener("click", () => setUiHidden(true));
  $("#agent-status").addEventListener("click", () => openSettings(true, "mcp"));
  $("#add-artboard").addEventListener("click", () => {
    const S = ed.S;
    if (!S) return;
    const b = worldBounds([...world.children]);
    createNode({ parentId: S.rootId, tag: "section", name: `Frame ${S.nodes[S.rootId].children.length + 1}`,
      styles: { left: b ? Math.round(b.x + b.w + 80) : 0, top: b ? Math.round(b.y) : 0 } });
  });
  window.addEventListener("resize", scheduleOverlay);
  if (typeof ResizeObserver !== "undefined") new ResizeObserver(scheduleOverlay).observe(stage);
}
