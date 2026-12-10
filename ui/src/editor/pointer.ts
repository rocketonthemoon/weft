// Pointer handling on the canvas: click to select, Shift+click to multi-select, Ctrl/Cmd+click to deep-select,
// drag a marquee to select several, double-click to edit text or vector paths, hover, comment placement, and the artboard labels.
import { ed } from "./state.ts";
import { $, closestTo, tgt, commentThreadEl, elOf, isArtboard, isTextNode, selectedIds, stage } from "./core.ts";
import { placeBox, rectOnStage, render, scheduleHoverBox } from "./render.ts";
import { finishEdit, pathTo, pickTarget, previewSelection, select, selectMany, setTool, startEdit, toggleSelected } from "./selection.ts";
import { startPan } from "./view.ts";
import { startCreate } from "./draw.ts";
import { handlePenDblClick, handlePenPointerDown, updatePenHover } from "./vector/pen.ts";
import { startPencilDraw } from "./vector/pencil.ts";
import {
  enterVectorEdit,
  findEditableVectorTarget,
  handleVectorEditDblClick,
  handleVectorEditPointerDown,
  updateVectorEditHover,
} from "./vector/edit.ts";
import { closeCommentThread, openNewComment } from "./comments.ts";
import { tryCapturePointer } from "./vector/canvas-utils.ts";

let lastPtr: { x: number, y: number } | null = null;

function releasePointer() {
  if (!ed.pointerHeld) return;
  ed.pointerHeld = false;
  if (ed.pendingRender && !ed.busy && !ed.editingId) render();
}
function pickHover(deepest: string) {
  if (ed.modDown) return deepest;
  const p = pathTo(deepest);
  const i = p.indexOf(ed.sel ?? "");
  return i >= 0 ? p[Math.min(i + 1, p.length - 1)] : pickTarget(deepest);
}

/** Re-evaluates what is hovered under the last pointer coordinates (e.g. when Cmd/Ctrl is pressed or released). */
export function refreshHover() {
  if (!lastPtr || ed.busy || ed.tool !== "select" || ed.vectorEdit) return;
  const el = document.elementFromPoint(lastPtr.x, lastPtr.y);
  const hit = el && stage.contains(el) ? (el.closest("#world [data-node-id]") as HTMLElement | null) : null;
  const id = hit?.dataset.nodeId ? pickHover(hit.dataset.nodeId) : null;
  if (id !== ed.hoverId) { ed.hoverId = id; scheduleHoverBox(); }
}

// Drag a rectangle to select the layers it touches. From empty canvas it selects artboards; from an artboard's own
// background (an artboard that isn't selected; a selected one is dragged instead) it selects that artboard's layers.
// With Shift the covered layers are added to the selection. A press without a drag is a click on `clickTarget`.
function startMarquee(e: PointerEvent, scopeId: string | null, clickTarget: string | null) {
  const s = stage.getBoundingClientRect();
  const a = { x: e.clientX - s.left, y: e.clientY - s.top };
  const additive = e.shiftKey;
  const base = additive ? selectedIds() : [];
  const box = $("#marquee");
  let rect: { x: number, y: number, w: number, h: number } | null = null;
  let frame = 0;
  const ac = new AbortController();
  tryCapturePointer(stage, e.pointerId);
  const covered = () => {
    const S = ed.S;
    if (!rect || !S) return [];
    const r = rect;
    const ids = (scopeId ? S.nodes[scopeId]?.children : S.nodes[S.rootId].children) || [];
    const sr = stage.getBoundingClientRect();
    return ids.filter((id) => {
      const el = elOf(id);
      if (!el) return false;
      const b = rectOnStage(el, sr);
      return b.x < r.x + r.w && b.x + b.w > r.x && b.y < r.y + r.h && b.y + b.h > r.y;
    });
  };
  const cancel = () => {
    ac.abort();
    cancelAnimationFrame(frame);
    placeBox(box, null);
    if (rect) render();
  };
  const move = (m: PointerEvent) => {
    if (m.buttons === 0) return up();
    const bx = m.clientX - s.left, by = m.clientY - s.top;
    if (!rect && Math.abs(bx - a.x) < 4 && Math.abs(by - a.y) < 4) return; // still a click
    rect = { x: Math.min(a.x, bx), y: Math.min(a.y, by), w: Math.abs(bx - a.x), h: Math.abs(by - a.y) };
    if (frame) return;
    frame = requestAnimationFrame(() => { frame = 0; placeBox(box, rect); previewSelection([...base, ...covered()]); });
  };
  const up = () => {
    ac.abort();
    cancelAnimationFrame(frame);
    placeBox(box, null);
    if (!rect) {
      if (additive && clickTarget) toggleSelected(clickTarget);
      else if (!additive) select(clickTarget);
      return;
    }
    selectMany([...base, ...covered()]);
  };
  stage.addEventListener("pointermove", move, { signal: ac.signal });
  stage.addEventListener("pointerup", up, { signal: ac.signal });
  stage.addEventListener("pointercancel", cancel, { signal: ac.signal });
  window.addEventListener("blur", cancel, { signal: ac.signal });
}

// Pressing an artboard label (../components/canvas/ArtboardLabels.svelte) selects the artboard, or pans with the
// Hand tool, Space or the middle button. Dragging it is interact.js (./drag.ts); double-click renames (renameRow).
export function labelPointerDown(e: PointerEvent, id: string) {
  if (ed.spaceDown || ed.tool === "hand" || e.button === 1) return startPan(e);
  if (e.shiftKey || e.ctrlKey || e.metaKey) return toggleSelected(id);
  if (ed.multi.includes(id)) return; // keep the selection: dragging the label moves all of it
  select(id);
}

// Listeners and initial state; ./index.ts runs each module's setup() once, in startup order.
export function setup() {
  stage.addEventListener("pointerdown", (e) => { if (e.button === 0) ed.pointerHeld = true; }, true);
  window.addEventListener("pointerup", releasePointer, true);
  window.addEventListener("pointercancel", releasePointer, true);
  window.addEventListener("blur", releasePointer);
  // Safety net if the release happened outside the window: any move with no button down ends the hold.
  window.addEventListener("pointermove", (e) => { if (ed.pointerHeld && e.buttons === 0) releasePointer(); }, true);

  stage.addEventListener("pointerdown", (e) => {
    // The zoom menu lives inside the stage: let clicks on it land (the document handler closes it on outside clicks).
    if (closestTo(e, "#stage-hud, #stage-pill, #collapsed-ui, #collapsed-page-menu, #show-ui, .ab-label, #comment-thread, #comment-pins")) return;
    if (e.button === 1 || ed.spaceDown || ed.tool === "hand") { e.preventDefault(); return startPan(e); }
    if (e.button !== 0) return;
    if (ed.editingId && closestTo(e, ".editing")) return;
    if (ed.editingId) finishEdit(true);
    if (ed.tool === "comment") {
      e.preventDefault();
      const hitC = closestTo(e, "#world [data-node-id]");
      const tid = hitC?.dataset.nodeId && ed.S?.nodes[hitC.dataset.nodeId] ? hitC.dataset.nodeId : null;
      if (tid && hitC) {
        const rect = hitC.getBoundingClientRect();
        const anchor = rect.width > 0 && rect.height > 0
          ? {
              x: Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width)),
              y: Math.max(0, Math.min(1, (e.clientY - rect.top) / rect.height)),
            }
          : null;
        const placingEl = $("#comment-placing");
        if (placingEl) placingEl.style.display = "none";
        ed.hoverId = null;
        setTool("select");
        openNewComment(tid, anchor);
      }
      return;
    }
    if ((ed.activeThreadId || ed.draftCommentNodeId) && !commentThreadEl.contains(tgt(e))) closeCommentThread();
    if (ed.tool === "pen") { e.preventDefault(); return handlePenPointerDown(e, render); }
    if (ed.tool === "pencil") { e.preventDefault(); return startPencilDraw(e, render); }
    if (ed.tool === "calligraphy") { e.preventDefault(); return startPencilDraw(e, render, { variableWidth: true }); }
    if (ed.vectorEdit) {
      e.preventDefault();
      if (handleVectorEditPointerDown(e)) return;
    }
    if (ed.tool !== "select") { e.preventDefault(); return startCreate(e); }
    const hit = closestTo(e, "#world [data-node-id]");
    const deepest = hit?.dataset.nodeId ?? null;
    const mod = e.ctrlKey || e.metaKey;
    const target = deepest ? (mod ? deepest : pickTarget(deepest)) : null;
    const artboardBackground = hit && e.target === hit && isArtboard(hit.dataset.nodeId) && !hit.classList.contains("is-selected");
    if (!hit || artboardBackground) { e.preventDefault(); return startMarquee(e, hit ? hit.dataset.nodeId ?? null : null, target); }
    if (target && e.shiftKey) { e.preventDefault(); return toggleSelected(target); }
    if (target && mod) { select(target); return; }
    // Pressing a layer that's part of a multi-selection keeps it, so dragging moves all of them.
    if (target && ed.multi.includes(target)) return;
    select(target);
  });

  stage.addEventListener("dblclick", (e) => {
    if (closestTo(e, "#stage-hud, #stage-pill, #collapsed-ui, #collapsed-page-menu, #show-ui, .ab-label, #comment-thread, #comment-pins")) return;
    if (ed.tool === "pen") { e.preventDefault(); void handlePenDblClick(render); return; }
    if (ed.vectorEdit) {
      if (handleVectorEditDblClick(e)) { e.preventDefault(); }
      return;
    }
    if (ed.tool !== "select" || ed.editingId) return;
    const hit = closestTo(e, "#world [data-node-id]");
    if (!hit?.dataset.nodeId) return;
    const path = pathTo(hit.dataset.nodeId);
    const deepest = path[path.length - 1];
    const i = path.indexOf(ed.sel ?? "");
    if (isTextNode(deepest) && (ed.sel === deepest || i === path.length - 2)) return startEdit(deepest);
    const vecTarget = findEditableVectorTarget(deepest);
    if (vecTarget && enterVectorEdit(vecTarget.shapeId)) { e.preventDefault(); return; }
    if (i >= 0 && i < path.length - 1) select(path[i + 1]);
    else if (ed.sel === deepest && isTextNode(deepest)) startEdit(deepest);
  });

  stage.addEventListener("click", (e) => { if (closestTo(e, "#world a, #world button")) e.preventDefault(); }, true);

  stage.addEventListener("pointermove", (e) => {
    lastPtr = { x: e.clientX, y: e.clientY };
    const placingEl = $("#comment-placing");
    if (ed.tool === "comment" && !ed.busy) {
      const hit = closestTo(e, "#world [data-node-id]");
      const id = hit?.dataset.nodeId && ed.S?.nodes[hit.dataset.nodeId] ? hit.dataset.nodeId : null;
      const sr = id ? stage.getBoundingClientRect() : null;
      if (id !== ed.hoverId) { ed.hoverId = id; scheduleHoverBox(); }
      if (sr && id && ed.S?.nodes[id]) {
        placingEl.style.display = "block";
        placingEl.style.left = `${Math.round(e.clientX - sr.left)}px`;
        placingEl.style.top = `${Math.round(e.clientY - sr.top)}px`;
        $("#placing-hint").textContent = `Comment on ${ed.S.nodes[id].name}`;
      } else { placingEl.style.display = "none"; }
      return;
    }
    if (placingEl) placingEl.style.display = "none";
    if (ed.tool === "pen") { updatePenHover(e); return; }
    if (ed.vectorEdit) { updateVectorEditHover(e); return; }
    if (ed.busy || ed.tool !== "select") return;
    const hit = closestTo(e, "#world [data-node-id]");
    const id = hit?.dataset.nodeId ? pickHover(hit.dataset.nodeId) : null;
    if (id !== ed.hoverId) { ed.hoverId = id; scheduleHoverBox(); }
  });
  stage.addEventListener("pointerleave", () => { lastPtr = null; ed.hoverId = null; const p = $("#comment-placing"); if (p) p.style.display = "none"; scheduleHoverBox(); });
}
