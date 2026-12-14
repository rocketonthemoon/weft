// Command palette (Ctrl/Cmd+K): opening and closing it, and the entries it lists (layers, pages, projects,
// comments, commands). Its UI is ../components/CommandPalette.svelte.
import { isDesktop } from "../lib/desktop.ts";
import { ed } from "./state.ts";
import { $, api, app, isArtboard, setSmartGuides, setSnap, snapInput, toast } from "./core.ts";
import { alignContextModel, runAlignAction, wrapSelectionInFlex } from "./guides.ts";
import { ICONS, commentPinMap, iconFor, pageCommentsList, replayCanvasAnimations, setAnimationsPaused } from "./render.ts";
import { copyExport, downloadPdf, downloadPng, downloadZip, openPreview, screenOf, toggleAbsolutePosition } from "./inspector.ts";
import { select, setTool } from "./selection.ts";
import {
  canBooleanSelection,
  canFlattenSelection,
  canSplitSelection,
  flattenSelectedVector,
  runBooleanOp,
  splitSelectedVector,
} from "./vector/boolean-ops.ts";
import { zoomCmd } from "./view.ts";
import { openProjectMenu } from "./projects.ts";
import { openDashboard } from "./dashboard.ts";
import { activateTab, openDesignSystemTab } from "./tabs.ts";
import { openExportMenu, setUiHidden } from "./chrome.ts";
import { openCommentThread, openNewComment } from "./comments.ts";
import { pickAndAddImages, promptAndAddImageFromUrl } from "./imageAdd.ts";
import { openSettings, openFolderInOS, openWorkspacePicker } from "./workspace.ts";

export type CmdkEntry = {
  group: string, icon?: string, pinNum?: string | number, label: string, dim?: string, kbd: string,
  isKbd?: boolean, isAgentReply?: boolean, mcp?: boolean, search?: string, run: () => unknown,
};

// The palette's UI (search, highlighting, keyboard, list) is ui/src/components/CommandPalette.svelte. This script
// builds the entries (buildCmdkEntries, called through window.weft) because they depend on the editor's state.
export const cmdkEl = $("#cmdk");

const CMDK_ICONS = {
  code: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M5.5 4.5L2 8l3.5 3.5M10.5 4.5L14 8l-3.5 3.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/></svg>`,
  comment: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M2.5 3.5A1 1 0 013.5 2.5H8a5.5 5.5 0 11-5.5 5.5V3.5z" stroke="currentColor" stroke-width="1.35" stroke-linejoin="round"/><path d="M8 5.8v4.4M5.8 8h4.4" stroke="currentColor" stroke-width="1.35" stroke-linecap="round"/></svg>`,
  grid: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M5.5 2v12M10.5 2v12M2 5.5h12M2 10.5h12" stroke="currentColor" stroke-width="1.3"/></svg>`,
  zoom: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><circle cx="7" cy="7" r="4.5" stroke="currentColor" stroke-width="1.4"/><path d="M10.5 10.5L14 14" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"/></svg>`,
  panel: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><rect x="2" y="2.5" width="12" height="11" rx="2" stroke="currentColor" stroke-width="1.4"/><path d="M6 2.5v11" stroke="currentColor" stroke-width="1.4"/></svg>`,
  settings: `<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/></svg>`,
  dash: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><rect x="2.5" y="2.5" width="4.5" height="4.5" rx="1.2" stroke="currentColor" stroke-width="1.4"/><rect x="9" y="2.5" width="4.5" height="4.5" rx="1.2" stroke="currentColor" stroke-width="1.4"/><rect x="2.5" y="9" width="4.5" height="4.5" rx="1.2" stroke="currentColor" stroke-width="1.4"/><rect x="9" y="9" width="4.5" height="4.5" rx="1.2" stroke="currentColor" stroke-width="1.4"/></svg>`,
  plus: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/></svg>`,
  export: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 2.5v8M4.5 7.5L8 11l3.5-3.5M3 13.5h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/></svg>`,
  undo: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M4.5 6.5H10a3.5 3.5 0 010 7H7M6.5 4l-2.5 2.5L6.5 9" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"/></svg>`,
  redo: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M11.5 6.5H6a3.5 3.5 0 000 7h3M9.5 4l2.5 2.5L9.5 9" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"/></svg>`,
  page: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M4 2.5h5.5L12.5 5.5v8a1 1 0 01-1 1H4a1 1 0 01-1-1v-10a1 1 0 011-1z" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round"/></svg>`,
  select: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M4.2 2.2L12.8 8.6L8 9.6L4.8 13.4Z" stroke="currentColor" stroke-width="1.35" stroke-linejoin="round"/></svg>`,
  hand: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M4.8 9.2V4.5a.9.9 0 011.8 0V8M6.6 8V3.2a.9.9 0 011.8 0V8M8.4 8V3.8a.9.9 0 011.8 0V8.5M10.2 8.5V5.3a.9.9 0 011.8 0V10c0 2.5-1.7 4-4.1 4H7.2c-1.8 0-3-1-3.7-2.4L2.3 9.2a.9.9 0 011.6-.9l.9 1.3" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"/></svg>`,
  rect: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><rect x="2.5" y="2.5" width="11" height="11" rx="0.8" stroke="currentColor" stroke-width="1.35"/></svg>`,
  ellipse: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><circle cx="8" cy="8" r="5.5" stroke="currentColor" stroke-width="1.35"/></svg>`,
  line: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3 13L13 3" stroke="currentColor" stroke-width="1.35" stroke-linecap="round"/></svg>`,
  pen: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3 3C6.8 3.5 9.8 5.2 11.5 8.8L8.8 11.5C5.2 9.8 3.5 6.8 3 3Z" stroke="currentColor" stroke-width="1.35" stroke-linejoin="round"/><path d="M3 3L6.8 6.8M9.2 11.9l2.7-2.7 1.2 1.2-2.7 2.7z" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"/><circle cx="7.6" cy="7.6" r="1.1" stroke="currentColor" stroke-width="1.15"/></svg>`,
  pencil: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M10.8 2.8a1.5 1.5 0 012.1 2.1L5.6 12.2l-3.1.8.8-3.1z" stroke="currentColor" stroke-width="1.35" stroke-linejoin="round"/></svg>`,
  boolUnion: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3 3h6v3h4v7H7v-3H3V3z" stroke="currentColor" stroke-width="1.35" stroke-linejoin="round"/></svg>`,
  boolSub: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><rect x="2.5" y="2.5" width="7.5" height="7.5" rx="1" stroke="currentColor" stroke-width="1.3"/><rect x="6" y="6" width="7.5" height="7.5" rx="1" stroke="currentColor" stroke-width="1.3" stroke-dasharray="2 1.5"/></svg>`,
  folder: `<svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M2.5 4.5A1.5 1.5 0 014 3h2.5l1.5 1.5H12A1.5 1.5 0 0113.5 6v6A1.5 1.5 0 0112 13.5H4A1.5 1.5 0 012.5 12V4.5z" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round"/></svg>`,
};

export function openCmdk(open = cmdkEl.hidden) {
  // Release focus on close so canvas shortcuts (V, F, Delete…) work right away.
  if (!open && cmdkEl.contains(document.activeElement)) (document.activeElement as HTMLElement).blur();
  cmdkEl.hidden = !open;
  if (open) {
    openExportMenu(false);
    openProjectMenu(false);
    window.weft.events.dispatchEvent(new Event("cmdk-open"));
  }
}

export function buildCmdkEntries() {
  const S = ed.S;
  if (!S) return [];
  const entries: CmdkEntry[] = [];
  if (ed.sel && S.nodes[ed.sel]) {
    const selId = ed.sel;
    const selName = S.nodes[selId].name;
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.code, label: "Copy HTML + CSS", dim: `· ${selName}`, kbd: "Ctrl C", isKbd: true, search: `copy html css ${selName}`.toLowerCase(), run: () => copyExport("html", selId) });
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.code, label: "Copy JSX", dim: `· ${selName}`, kbd: "", search: `copy jsx ${selName}`.toLowerCase(), run: () => copyExport("jsx", selId) });
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.comment, label: "Comment on", dim: selName, kbd: "C", isKbd: true, search: `comment on ${selName}`.toLowerCase(), run: () => openNewComment(selId) });
    if (!isArtboard(selId)) entries.push({ group: "Quick actions", icon: CMDK_ICONS.rect, label: S.nodes[selId].styles.position === "absolute" ? "Switch to flow position" : "Switch to absolute position", dim: `· ${selName}`, kbd: "Alt P", isKbd: true, search: `absolute position flow free drag ${selName}`.toLowerCase(), run: () => toggleAbsolutePosition(selId) });
  }
  entries.push({ group: "Quick actions", icon: CMDK_ICONS.grid, label: `${snapInput.checked ? "Disable" : "Enable"} 8px snap grid`, kbd: "Shift G", isKbd: true, run: () => { setSnap(!snapInput.checked); toast(snapInput.checked ? "Snap 8px on" : "Snap 8px off"); } });
  entries.push({ group: "Quick actions", icon: CMDK_ICONS.grid, label: `${ed.smartGuides ? "Disable" : "Enable"} smart guides`, kbd: "Alt Shift G", isKbd: true, search: "smart guides align snap magnetic toggle".toLowerCase(), run: () => { setSmartGuides(!ed.smartGuides); toast(ed.smartGuides ? "Smart guides on" : "Smart guides off"); } });
  entries.push({ group: "Quick actions", icon: CMDK_ICONS.code, label: ed.animationsPaused ? "Play canvas animations" : "Pause canvas animations", kbd: "", search: "pause play animations motion keyframes".toLowerCase(), run: () => { setAnimationsPaused(!ed.animationsPaused); toast(ed.animationsPaused ? "Canvas animations paused" : "Canvas animations playing"); } });
  entries.push({ group: "Quick actions", icon: CMDK_ICONS.code, label: "Replay canvas animations", kbd: "", search: "replay restart animations keyframes motion".toLowerCase(), run: () => { replayCanvasAnimations(); toast("Replayed animations"); } });
  const am = alignContextModel();
  if (am.canAlign) {
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.rect, label: "Align left", kbd: "", search: "align left edge".toLowerCase(), run: () => runAlignAction("left") });
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.rect, label: "Align center horizontally", kbd: "", search: "align center horizontal".toLowerCase(), run: () => runAlignAction("center") });
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.rect, label: "Align right", kbd: "", search: "align right edge".toLowerCase(), run: () => runAlignAction("right") });
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.rect, label: "Align top", kbd: "", search: "align top edge".toLowerCase(), run: () => runAlignAction("top") });
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.rect, label: "Align middle vertically", kbd: "", search: "align middle vertical center".toLowerCase(), run: () => runAlignAction("middle") });
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.rect, label: "Align bottom", kbd: "", search: "align bottom edge".toLowerCase(), run: () => runAlignAction("bottom") });
  }
  if (am.canDistribute) {
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.rect, label: "Distribute horizontally", kbd: "", search: "distribute spacing horizontal".toLowerCase(), run: () => runAlignAction("distribute-h") });
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.rect, label: "Distribute vertically", kbd: "", search: "distribute spacing vertical".toLowerCase(), run: () => runAlignAction("distribute-v") });
  }
  if (am.canTidy) {
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.rect, label: "Tidy up spacing", kbd: "", search: "tidy up even gaps align spacing".toLowerCase(), run: () => runAlignAction("tidy") });
  }
  if (am.canWrapFlex) {
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.plus, label: "Convert selection to Flex", kbd: "", search: "flex auto layout group wrap".toLowerCase(), run: () => wrapSelectionInFlex() });
  }
  if (canBooleanSelection()) {
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.boolUnion, label: "Boolean: Union", kbd: "", search: "boolean: union combine add merge shapes".toLowerCase(), run: () => runBooleanOp("union") });
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.boolSub, label: "Boolean: Subtract", kbd: "", search: "boolean: subtract minus punch cutout".toLowerCase(), run: () => runBooleanOp("subtract") });
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.boolUnion, label: "Boolean: Intersect", kbd: "", search: "boolean: intersect overlap mask".toLowerCase(), run: () => runBooleanOp("intersect") });
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.boolSub, label: "Boolean: Difference", kbd: "", search: "boolean: difference exclude xor".toLowerCase(), run: () => runBooleanOp("difference") });
  }
  if (canFlattenSelection()) {
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.pen, label: "Vector: Flatten Path", kbd: "", search: "vector: flatten path boolean outline convert".toLowerCase(), run: () => flattenSelectedVector() });
  }
  if (canSplitSelection()) {
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.pen, label: "Vector: Split Subpaths", kbd: "", search: "vector: split subpaths compound path separate layers".toLowerCase(), run: () => splitSelectedVector() });
  }
  entries.push({ group: "Quick actions", icon: CMDK_ICONS.zoom, label: "Zoom to fit all artboards", kbd: "Shift 1", isKbd: true, run: () => zoomCmd("fit") });
  entries.push({ group: "Quick actions", icon: CMDK_ICONS.zoom, label: "Zoom to 100%", kbd: "Shift 0", isKbd: true, run: () => zoomCmd("100") });
  if (ed.sel && S.nodes[ed.sel]) entries.push({ group: "Quick actions", icon: CMDK_ICONS.zoom, label: "Zoom to selection", kbd: "Shift 2", isKbd: true, run: () => zoomCmd("selection") });
  entries.push({ group: "Quick actions", icon: CMDK_ICONS.panel, label: app.classList.contains("ui-hidden") ? "Show studio UI" : "Hide studio UI", kbd: "Ctrl \\", isKbd: true, run: () => setUiHidden() });
  entries.push({ group: "Quick actions", icon: CMDK_ICONS.dash, label: "All projects dashboard", kbd: "Ctrl Shift P", isKbd: true, run: () => openDashboard(true) });
  if (isDesktop()) {
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.folder, label: "Choose workspace folder…", kbd: "", search: "workspace folder switch open directory".toLowerCase(), run: () => openWorkspacePicker(true) });
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.folder, label: "Open current workspace folder", kbd: "", search: "workspace reveal finder explorer folder".toLowerCase(), run: () => openFolderInOS() });
  }
  entries.push({ group: "Quick actions", icon: CMDK_ICONS.settings, label: "Settings…", kbd: "Ctrl ,", isKbd: true, search: "settings preferences profile name mcp agents integrations default workspace folder", run: () => openSettings(true) });
  entries.push({ group: "Quick actions", icon: CMDK_ICONS.plus, label: "New artboard", kbd: "", run: () => $("#add-artboard").click() });
  entries.push({ group: "Quick actions", icon: CMDK_ICONS.plus, label: "New page", kbd: "", run: () => api("POST", "/api/pages", {}) });
  entries.push({ group: "Quick actions", icon: CMDK_ICONS.code, label: "Image: Add from URL", kbd: "", search: "image add url upload picture photo".toLowerCase(), run: () => promptAndAddImageFromUrl() });
  entries.push({ group: "Quick actions", icon: CMDK_ICONS.code, label: "Image: Add from file", kbd: "", search: "image add file upload picture photo".toLowerCase(), run: () => pickAndAddImages() });
  const previewId = ed.sel && S.nodes[ed.sel] && !S.pages.includes(ed.sel) ? screenOf(ed.sel) : S.nodes[S.rootId].children[0];
  if (previewId) entries.push({ group: "Quick actions", icon: CMDK_ICONS.export, label: `Preview “${S.nodes[previewId].name}” in a new tab`, kbd: ed.sel ? "Shift P" : "", isKbd: Boolean(ed.sel), run: () => openPreview(previewId) });
  entries.push({ group: "Quick actions", icon: CMDK_ICONS.export, label: "Export project (.zip)", kbd: "", run: () => downloadZip(S.id, "html") });
  const pngIds = (ed.multi.length ? ed.multi : ed.sel ? [ed.sel] : []).filter((id) => S.nodes[id]);
  const pngDim = pngIds.length === 1 ? S.nodes[pngIds[0]].name : pngIds.length ? `${pngIds.length} layers` : "all artboards";
  entries.push({ group: "Quick actions", icon: CMDK_ICONS.export, label: "Export PNG @2x", dim: `· ${pngDim}`, kbd: "", search: `export png image picture 2x ${pngDim}`.toLowerCase(), run: () => downloadPng(pngIds, 2) });
  entries.push({ group: "Quick actions", icon: CMDK_ICONS.export, label: "Export PDF", dim: `· ${pngDim}`, kbd: "", search: `export pdf document print ${pngDim}`.toLowerCase(), run: () => downloadPdf(pngIds) });
  if (!pngIds.length && S.pages.length > 1) {
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.export, label: "Export all pages as PDF", dim: `· ${S.pages.length} pages`, kbd: "", search: "export pdf whole project all pages document print", run: () => downloadPdf([], "project") });
    entries.push({ group: "Quick actions", icon: CMDK_ICONS.export, label: "Export all pages as PNG @2x", dim: `· ${S.pages.length} pages`, kbd: "", search: "export png whole project all pages image 2x", run: () => downloadPng([], 2, "project") });
  }
  entries.push({ group: "Quick actions", icon: CMDK_ICONS.undo, label: "Undo", kbd: "Ctrl Z", isKbd: true, run: () => api("POST", "/api/undo") });
  entries.push({ group: "Quick actions", icon: CMDK_ICONS.redo, label: "Redo", kbd: "Ctrl Shift Z", isKbd: true, run: () => api("POST", "/api/redo") });

  const pinMap = commentPinMap();
  const openComments = pageCommentsList().filter((x) => x.status !== "resolved" && !x.deletedInStep && S.nodes[x.nodeId]);
  openComments.forEach((c) => {
    const nm = S.nodes[c.nodeId]?.name || c.layerName || "Deleted layer";
    const txt = c.messages?.[0]?.text || "";
    const replyAuthor = c.messages?.[c.messages.length - 1]?.author || "Agent";
    const statusLabel = c.status === "replied" ? `${replyAuthor} replied` : c.status === "read" ? "Read" : "Open";
    entries.push({
      group: "Comments",
      pinNum: pinMap.get(c.id) || "",
      label: nm,
      dim: txt ? `· “${txt.slice(0, 42)}${txt.length > 42 ? "…" : ""}”` : "",
      kbd: statusLabel,
      isAgentReply: c.status === "replied",
      search: `comment ${nm} ${txt} ${statusLabel}`.toLowerCase(),
      run: () => openCommentThread(c.id),
    });
  });

  const toolIcons: Record<string, string> = { select: CMDK_ICONS.select, hand: CMDK_ICONS.hand, frame: ICONS.frame, rect: CMDK_ICONS.rect, ellipse: CMDK_ICONS.ellipse, line: CMDK_ICONS.line, pen: CMDK_ICONS.pen, pencil: CMDK_ICONS.pencil, calligraphy: CMDK_ICONS.pencil, text: ICONS.text, comment: CMDK_ICONS.comment };
  for (const [label, t, kbd] of [["Tool: Select", "select", "V"], ["Tool: Hand", "hand", "H"], ["Tool: Frame", "frame", "F"], ["Tool: Rectangle", "rect", "R"], ["Tool: Ellipse", "ellipse", "O"], ["Tool: Line", "line", "L"], ["Tool: Pen", "pen", "P"], ["Tool: Pencil", "pencil", "B"], ["Tool: Brush Stroke", "calligraphy", "Shift B"], ["Tool: Text", "text", "T"], ["Tool: Comment", "comment", "C"]]) {
    entries.push({ group: "Tools", icon: toolIcons[t], label, kbd: ed.tool === t ? `Active · ${kbd}` : kbd, isKbd: ed.tool !== t, run: () => setTool(t) });
  }

  for (const pid of S.pages) {
    const p = S.nodes[pid];
    if (!p) continue;
    entries.push({
      group: "Pages", icon: CMDK_ICONS.page, label: p.name, kbd: pid === S.rootId ? "Current page" : "Switch page",
      run: () => { if (ed.S && pid !== ed.S.rootId) api("POST", `/api/pages/${encodeURIComponent(pid)}/open`); },
    });
  }

  // Collect all layers & artboards on current page, then filter & slice for results
  const agentIds = new Set(ed.agentNodes.map((a) => a.id));
  const curPageNum = String(Math.max(0, S.pages.indexOf(S.rootId)) + 1).padStart(2, "0");
  const visit = (id: string, abName: string) => {
    const n = S.nodes[id];
    if (!n) return;
    const isAb = n.parentId === S.rootId;
    const trail = isAb ? `${curPageNum} · Artboard` : `${curPageNum} · ${abName} · ${n.tag}`;
    entries.push({
      group: "Layers & artboards",
      icon: iconFor(n),
      label: n.name,
      kbd: trail,
      mcp: agentIds.has(id),
      search: `${n.name} ${n.tag} ${abName} ${n.text || ""}`.toLowerCase(),
      run: () => { if (ed.S?.nodes[id]) { select(id); requestAnimationFrame(() => zoomCmd("selection")); } },
    });
    for (const c of n.children || []) visit(c, isAb ? n.name : abName);
  };
  for (const ab of S.nodes[S.rootId].children) visit(ab, S.nodes[ab]?.name || "");

  for (const pr of ed.projects) {
    entries.push({
      group: "Projects", icon: CMDK_ICONS.dash, label: pr.name, kbd: pr.id === S.id ? "Open" : "Open project",
      run: () => { if (ed.S && pr.id !== ed.S.id) void activateTab(pr.id); },
    });
  }
  entries.push({
    group: "Workspace", icon: CMDK_ICONS.page, label: "Open Design System (Design.md)", kbd: "Tab", search: "design system design.md guidelines brand tokens",
    run: () => openDesignSystemTab(),
  });
  return entries;
}

// Listeners and initial state; ./index.ts runs each module's setup() once, in startup order.
export function setup() {
  cmdkEl.addEventListener("pointerdown", (e) => { if (e.target === cmdkEl) openCmdk(false); });
  $("#stage-pill").addEventListener("click", () => openCmdk(true));
}
