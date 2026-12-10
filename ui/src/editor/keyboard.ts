// Keyboard shortcuts for the canvas (tools, nudging, undo / redo, zoom, copy / paste, …).
import { ed } from "./state.ts";
import { $, $input, api, commentThreadEl, elOf, isArtboard, isTextNode, num, patchStyles, setSmartGuides, setSnap, snapInput, stage, toast, topmostSelected, nodeOf } from "./core.ts";
import { renderGuidesOverlay } from "./guides.ts";
import { arrange, copyExport, flipSelected, openPreview, swapVectorFillStroke, toggleAbsolutePosition, toggleFlex } from "./inspector.ts";
import { batchEdit, duplicateSelected, removeSelected, select, selectMany, setTool, startEdit } from "./selection.ts";
import { zoomCmd } from "./view.ts";
import { render } from "./render.ts";
import { refreshHover } from "./pointer.ts";
import { cancelPenSession, finishPenSession, isPenActive, undoPenLastPoint } from "./vector/pen.ts";
import { enterVectorEdit, findEditableVectorTarget, handleVectorEditKeyDown } from "./vector/edit.ts";
import { openProjectMenu, projectMenu } from "./projects.ts";
import { cmdkEl, openCmdk } from "./cmdk.ts";
import { dashEl, openDashboard } from "./dashboard.ts";
import { closeDashModal, dashModal } from "./modals.ts";
import { collapsedPageMenu, exportMenu, openExportMenu, setCollapsedPageMenuOpen, setUiHidden, setZoomMenuOpen } from "./chrome.ts";
import { closeCommentThread, setFollowAgent } from "./comments.ts";
import { settingsEl, openSettings, openWorkspacePicker, workspacePickerEl } from "./workspace.ts";
import { activeTab, closeTab, cycleTab, newProjectTab, tabByNumber } from "./tabs.ts";
import { isDesktop } from "../lib/desktop.ts";

const typing = (e: KeyboardEvent) => {
  const t = (e.target as HTMLElement | null);
  return Boolean(t?.matches?.("input, textarea, select") || t?.isContentEditable);
};

// Undo / redo run one at a time with at most one more queued: holding Ctrl+Z steps back steadily and stops
// soon after the keys are released, instead of firing dozens of racing requests that overshoot.
let historyBusy = false;
let historyQueued: "undo" | "redo" | null = null;
export async function historyStep(kind: "undo" | "redo") {
  if (historyBusy) { historyQueued = kind; return; }
  historyBusy = true;
  try {
    // A nudge still waiting to be sent goes first: otherwise the undo would undo the step before it, and the
    // nudge would then land on top. The undo also ends the nudge session, so the next arrow press starts from
    // where the undo put the layer, not from the nudge's old target.
    await sendNudges();
    endNudgeSession();
    // Undo is shared with agents: say so when the step being undone (or redone) is an agent's, not yours.
    const h = window.weft?.history;
    const entry = h ? h.entries[kind === "undo" ? h.cursor : h.cursor + 1] : undefined;
    const res = await api("POST", `/api/${kind}`);
    if (res?.ok && entry && entry.source === "mcp") {
      toast(`${kind === "undo" ? "Undid" : "Redid"} ${entry.agentName || "an agent"}'s “${entry.label}”`, { agent: true });
    }
  } finally {
    historyBusy = false;
    const next = historyQueued;
    historyQueued = null;
    if (next) void historyStep(next);
  }
}

// Arrow-key nudges. ed.S only moves when the server's patch comes back, so computing each press from it loses
// presses while a key repeats. Each nudge session (presses less than NUDGE_SESSION_MS apart) keeps the target
// position per layer locally and sends it at most every NUDGE_SEND_MS.
const NUDGE_SEND_MS = 100, NUDGE_SESSION_MS = 1000;
const nudgeTarget = new Map<string, { left: number, top: number }>();
const nudgeDirty = new Set<string>();
let nudgeTimer: ReturnType<typeof setTimeout> | undefined;
let lastNudge = 0;
let nudgeMoveEpoch = 0;
function endNudgeSession() {
  nudgeTarget.clear();
  lastNudge = 0;
}
function nudge(ids: string[], dx: number, dy: number) {
  const now = performance.now();
  if (nudgeMoveEpoch !== ed.moveEpoch) { nudgeMoveEpoch = ed.moveEpoch; endNudgeSession(); } // dragged or resized since
  if (now - lastNudge > NUDGE_SESSION_MS && !nudgeDirty.size) nudgeTarget.clear();
  lastNudge = now;
  for (const id of ids) {
    const n = nodeOf(id);
    if (!n || n.styles.position !== "absolute") continue;
    const cur = nudgeTarget.get(id) ?? { left: num(n.styles.left), top: num(n.styles.top) };
    nudgeTarget.set(id, { left: cur.left + dx, top: cur.top + dy });
    nudgeDirty.add(id);
  }
  if (nudgeDirty.size && !nudgeTimer) nudgeTimer = setTimeout(() => void sendNudges(), NUDGE_SEND_MS);
}
// Sends the pending nudges now (the timer calls it, and undo / redo before they run); resolves when sent.
async function sendNudges() {
  clearTimeout(nudgeTimer);
  nudgeTimer = undefined;
  const ids = [...nudgeDirty].filter((id) => nodeOf(id));
  nudgeDirty.clear();
  if (ids.length === 1) {
    const t = nudgeTarget.get(ids[0])!;
    await patchStyles(ids[0], { left: t.left, top: t.top });
  } else if (ids.length) {
    await batchEdit(ids.map((id) => { const t = nudgeTarget.get(id)!; return { op: "update", id, patch: { styles: { left: t.left, top: t.top } } }; }));
  }
}

// Listeners and initial state; ./index.ts runs each module's setup() once, in startup order.
export function setup() {
  document.addEventListener("keydown", (e) => {
    const mod = e.ctrlKey || e.metaKey;
    const modChanged = ed.modDown !== mod;
    const altChanged = ed.altDown !== e.altKey;
    ed.shiftDown = e.shiftKey;
    ed.modDown = mod;
    ed.altDown = e.altKey;
    if (altChanged && !typing(e)) renderGuidesOverlay();
    if (modChanged && !typing(e)) refreshHover();

    const k = e.key.toLowerCase();
    // Tabs, as in a browser. The browser keeps Ctrl+Tab, Ctrl+1–9, Ctrl+T and Ctrl+W for its own tabs, so in
    // a browser only Ctrl+PageUp / PageDown reach here (where it lets them).
    if (mod && !e.altKey && !ed.desktopInfo.needsWorkspace && workspacePickerEl.hidden) {
      const desktop = isDesktop();
      if (e.key === "PageDown" || e.key === "PageUp") { e.preventDefault(); return cycleTab(e.key === "PageDown" ? 1 : -1); }
      if (desktop && e.key === "Tab") { e.preventDefault(); return cycleTab(e.shiftKey ? -1 : 1); }
      if (desktop && !e.shiftKey && /^[1-9]$/.test(e.key)) { e.preventDefault(); return tabByNumber(Number(e.key)); }
      if (desktop && !e.shiftKey && k === "t") { e.preventDefault(); return newProjectTab(); }
      if (desktop && !e.shiftKey && k === "w") {
        e.preventDefault();
        if (!settingsEl.hidden) return openSettings(false);
        const cur = activeTab();
        if (cur !== "home") void closeTab(cur);
        return;
      }
    }
    if (!settingsEl.hidden) {
      if (e.key === "Escape" || (mod && k === ",")) { e.preventDefault(); openSettings(false); }
      return;
    }
    if (!workspacePickerEl.hidden) {
      if (e.key === "Escape" && !ed.desktopInfo.needsWorkspace) { e.preventDefault(); openWorkspacePicker(false); }
      return;
    }
    if (!dashModal.hidden) { if (e.key === "Escape") closeDashModal(); return; }
    if (mod && k === ",") {
      e.preventDefault();
      return openSettings(true);
    }
    if (mod && k === "k") {
      e.preventDefault();
      if (!dashEl.hidden) { $input("#dash-search").focus(); $input("#dash-search").select(); return; }
      return openCmdk();
    }
    if (mod && e.shiftKey && k === "p") { e.preventDefault(); return openDashboard(); }
    if (!cmdkEl.hidden) { if (e.key === "Escape") openCmdk(false); return; }
    if (!exportMenu.hidden && e.key === "Escape") { e.preventDefault(); return openExportMenu(false); }
    if (!projectMenu.hidden && e.key === "Escape") { e.preventDefault(); return openProjectMenu(false); }
    if (!collapsedPageMenu.hidden && e.key === "Escape") { e.preventDefault(); return setCollapsedPageMenuOpen(false); }
    if (!$("#zoom-menu").hidden && e.key === "Escape") { e.preventDefault(); return setZoomMenuOpen(false); }
    if (mod && k === "f" && dashEl.hidden) { e.preventDefault(); window.weft.events.dispatchEvent(new CustomEvent("left-tab", { detail: "layers" })); $input("#layer-filter").focus(); $input("#layer-filter").select(); return; }
    if (typing(e)) return;
    // Ctrl/Cmd+A: every layer at the selection's level (its siblings), or every artboard on the page.
    if (mod && k === "a" && dashEl.hidden && ed.S) {
      e.preventDefault();
      const parent = ed.sel ? ed.S.nodes[ed.sel]?.parentId : ed.S.rootId;
      return selectMany(nodeOf(parent)?.children || [], ed.sel);
    }
    if (!dashEl.hidden) { if (e.key === "Escape") openDashboard(false); return; }
    if (e.code === "Space" || e.key === " ") { e.preventDefault(); if (!ed.spaceDown) { ed.spaceDown = true; stage.classList.add("pan-ready"); } return; }
    // Mid-gesture (dragging, resizing, drawing) the gesture's release writes its own result, so an undo, delete,
    // duplicate or nudge now would be overwritten or act on a layer that is about to move.
    const gesture = ed.busy || ed.pointerHeld;
    const editKey = (mod && (k === "z" || k === "y" || k === "d")) || (!mod && ["delete", "backspace", "enter", "arrowleft", "arrowright", "arrowup", "arrowdown"].includes(k));
    if (gesture && editKey) { e.preventDefault(); return; }
    if (mod && k === "z") { e.preventDefault(); return historyStep(e.shiftKey ? "redo" : "undo"); }
    if (mod && k === "y") { e.preventDefault(); return historyStep("redo"); }
    // Holding these must not repeat: one duplicate per press, and one delete (a held Delete used to walk up
    // and delete each parent in turn as the selection moved to it).
    if (e.repeat && ((mod && k === "d") || k === "delete" || k === "backspace" || k === "enter")) { e.preventDefault(); return; }
    if (mod && k === "d") { e.preventDefault(); return duplicateSelected(); }
    // Arrange, as in Figma and Sketch: Ctrl+] / Ctrl+[ one step, with Alt (Sketch) or Shift to the front / back.
    if (mod && (e.code === "BracketRight" || e.code === "BracketLeft") && ed.sel) {
      e.preventDefault();
      const fwd = e.code === "BracketRight";
      return arrange(e.altKey || e.shiftKey ? (fwd ? "front" : "back") : fwd ? 1 : -1);
    }
    if (mod && k === "c") { if (getSelection()?.toString()) return; e.preventDefault(); return copyExport("html", ed.sel); }
    if (mod && (k === "=" || k === "+")) { e.preventDefault(); return zoomCmd("in"); }
    if (mod && k === "-") { e.preventDefault(); return zoomCmd("out"); }
    if (mod && k === "0") { e.preventDefault(); return zoomCmd("100"); }
    if (mod && e.key === "\\") { e.preventDefault(); return setUiHidden(); }
    if (!mod && e.altKey && e.shiftKey && k === "g") {
      e.preventDefault();
      setSmartGuides(!ed.smartGuides);
      toast(ed.smartGuides ? "Smart guides on" : "Smart guides off");
      return;
    }
    if (!mod && e.altKey && !e.shiftKey && k === "p" && ed.sel && !ed.multi.length && !isArtboard(ed.sel)) {
      e.preventDefault();
      return toggleAbsolutePosition(ed.sel);
    }
    if (mod || e.altKey) return;
    if (e.shiftKey && (e.code === "Digit1" || e.key === "!")) return zoomCmd("fit");
    if (e.shiftKey && (e.code === "Digit2" || e.key === "@" || e.key === '"')) return zoomCmd("selection");
    if (e.shiftKey && (e.code === "Digit0" || e.key === ")" || e.key === "=")) return zoomCmd("100");
    if (e.shiftKey && k === "g") { setSnap(!snapInput.checked); toast(snapInput.checked ? "Snap 8px on" : "Snap 8px off"); return; }
    if (e.shiftKey && k === "a" && ed.sel) return toggleFlex(ed.sel);
    if (e.shiftKey && k === "b") { e.preventDefault(); return setTool("calligraphy"); }
    if (e.shiftKey && k === "x" && ed.sel && !ed.multi.length) {
      if (swapVectorFillStroke(ed.sel)) { e.preventDefault(); return; }
    }
    if (e.shiftKey && (k === "h" || k === "v") && ed.sel && !ed.multi.length && ed.S && nodeOf(ed.sel)?.parentId !== ed.S.rootId) {
      e.preventDefault();
      return flipSelected(k === "h" ? "x" : "y");
    }
    if (!commentThreadEl.hidden && k === "escape") { e.preventDefault(); return closeCommentThread(); }
    if (ed.followAgent && k === "escape") { e.preventDefault(); setFollowAgent(false, true); return; }
    // An open comment thread is in front of the layer: Delete / Backspace there must not delete the layer.
    if (!commentThreadEl.hidden && (k === "delete" || k === "backspace")) { e.preventDefault(); return; }
    if (ed.tool === "pen" && isPenActive()) {
      if (k === "enter") { e.preventDefault(); void finishPenSession(render); return; }
      if (k === "escape") { e.preventDefault(); void finishPenSession(render).then(() => setTool("select")); return; }
      if (k === "backspace" || k === "delete") { e.preventDefault(); undoPenLastPoint(); return; }
    } else if ((ed.tool === "pen" || ed.tool === "pencil" || ed.tool === "calligraphy" || ed.tool === "ellipse" || ed.tool === "line") && k === "escape") {
      e.preventDefault();
      cancelPenSession();
      return setTool("select");
    }
    if (ed.tool === "calligraphy" && !e.ctrlKey && !e.metaKey && (e.key === "[" || e.key === "]")) {
      e.preventDefault();
      ed.brushStrokeWidth = Math.max(2, Math.min(64, ed.brushStrokeWidth + (e.key === "]" ? 2 : -2)));
      toast(`Brush stroke width: ${ed.brushStrokeWidth}px`);
      return;
    }
    if (ed.vectorEdit && handleVectorEditKeyDown(e)) return;
    const tools: Record<string, string> = { v: "select", h: "hand", f: "frame", r: "rect", o: "ellipse", l: "line", p: "pen", b: "pencil", t: "text", c: "comment" };
    if (!e.shiftKey && tools[k]) return setTool(tools[k]);
    const S = ed.S;
    if (!ed.sel || !S) return;
    const arrows: Record<string, [number, number]> = { arrowleft: [-1, 0], arrowright: [1, 0], arrowup: [0, -1], arrowdown: [0, 1] };
    const step = e.shiftKey ? 10 : 1;
    if (ed.multi.length) {
      if (k === "delete" || k === "backspace") { e.preventDefault(); return removeSelected(); }
      if (k === "escape") return select(null);
      if (arrows[k]) {
        e.preventDefault();
        nudge(topmostSelected(), arrows[k][0] * step, arrows[k][1] * step);
      }
      return;
    }
    if (e.shiftKey && k === "p") { e.preventDefault(); return openPreview(ed.sel); }
    // The selected layer can be gone (an agent deleted it) before the deferred render clears the selection.
    const n = nodeOf(ed.sel);
    if (!n) { if (k === "escape") select(null); return; }
    if (k === "delete" || k === "backspace") { e.preventDefault(); return removeSelected(); }
    if (k === "escape" || (k === "enter" && e.shiftKey)) return select(n.parentId === S.rootId || !nodeOf(n.parentId) ? null : n.parentId);
    if (k === "enter") {
      e.preventDefault();
      if (isTextNode(ed.sel)) return startEdit(ed.sel);
      const vt = findEditableVectorTarget(ed.sel);
      if (vt && (n.tag !== "svg" || n.children.length === 1)) { enterVectorEdit(vt.shapeId); return; }
      if (n.children[0]) select(n.children[0]);
      return;
    }
    if (arrows[k]) {
      if (n.styles.position === "absolute") {
        e.preventDefault();
        nudge([ed.sel], arrows[k][0] * step, arrows[k][1] * step);
      } else if (!e.shiftKey && !isArtboard(ed.sel)) {
        e.preventDefault();
        if (!e.repeat) {
          const pEl = n.parentId ? elOf(n.parentId) : null;
          const pcs = pEl ? getComputedStyle(pEl) : null;
          const rev = Boolean(pcs && /reverse/.test(pcs.flexDirection));
          const stepDir = (k === "arrowleft" || k === "arrowup") ? -1 : 1;
          void arrange((rev ? -stepDir : stepDir) as 1 | -1);
        }
      }
    }
  });
  document.addEventListener("keyup", (e) => {
    const mod = e.ctrlKey || e.metaKey;
    const modChanged = ed.modDown !== mod;
    const altChanged = ed.altDown !== e.altKey;
    ed.shiftDown = e.shiftKey;
    ed.modDown = mod;
    ed.altDown = e.altKey;
    if (altChanged) renderGuidesOverlay();
    if (modChanged) refreshHover();
    if (e.code === "Space" || e.key === " ") { ed.spaceDown = false; stage.classList.remove("pan-ready"); }
  });
  window.addEventListener("blur", () => {
    const hadAlt = ed.altDown;
    const hadMod = ed.modDown;
    ed.spaceDown = false;
    ed.shiftDown = false;
    ed.modDown = false;
    ed.altDown = false;
    stage.classList.remove("pan-ready");
    if (hadAlt) renderGuidesOverlay();
    if (hadMod) refreshHover();
  });
}
