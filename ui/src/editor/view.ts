// View: pan and zoom (wheel, zoom menu, fit to selection or page), and the Hand tool / Space panning.
import { ed } from "./state.ts";
import { closestTo, elOf, selectedIds, stage, toast, world } from "./core.ts";
import { applyView } from "./render.ts";
import { setFollowAgent } from "./comments.ts";
import { tryCapturePointer } from "./vector/canvas-utils.ts";

export type Bounds = { x: number, y: number, w: number, h: number };

const clampZ = (z: number) => Math.min(8, Math.max(0.03, z));
function zoomAt(factor: number, sx: number, sy: number, coalesce: boolean = false) {
  const nz = clampZ(ed.view.z * factor);
  ed.view.x = sx - (sx - ed.view.x) * (nz / ed.view.z);
  ed.view.y = sy - (sy - ed.view.y) * (nz / ed.view.z);
  ed.view.z = nz;
  applyView(coalesce);
}
function stageCenter() { const r = stage.getBoundingClientRect(); return [r.width / 2, r.height / 2]; }

export function worldBounds(els: Element[]): Bounds | null {
  if (!els.length) return null;
  const s = stage.getBoundingClientRect();
  let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
  for (const el of els) {
    const r = el.getBoundingClientRect();
    x0 = Math.min(x0, (r.left - s.left - ed.view.x) / ed.view.z);
    y0 = Math.min(y0, (r.top - s.top - ed.view.y) / ed.view.z);
    x1 = Math.max(x1, (r.right - s.left - ed.view.x) / ed.view.z);
    y1 = Math.max(y1, (r.bottom - s.top - ed.view.y) / ed.view.z);
  }
  return { x: x0, y: y0, w: x1 - x0, h: y1 - y0 };
}

export function fitTo(b: Bounds | null, maxZ: number = 2) {
  if (!b) return;
  const r = stage.getBoundingClientRect();
  const pad = 72;
  ed.view.z = clampZ(Math.min((r.width - pad * 2) / Math.max(1, b.w), (r.height - pad * 2) / Math.max(1, b.h), maxZ));
  // Center the bounds' *center* on the stage. The previous formula positioned the
  // bounds' left edge at (stage - scaledBounds) / 2, which only matches the stage
  // center when the natural fit-zoom isn't capped by maxZ. When maxZ kicks in
  // (tiny selection or selection bigger than the stage), the selection landed in
  // the top-left quadrant instead of being centered.
  ed.view.x = r.width / 2 - (b.x + b.w / 2) * ed.view.z;
  ed.view.y = r.height / 2 - (b.y + b.h / 2) * ed.view.z;
  applyView();
}

export function zoomCmd(mode: string) {
  let [cx, cy] = stageCenter();
  if (ed.zoomCentersSelection && (mode === "in" || mode === "out")) {
    const els = selectedIds().flatMap((id) => { const el = elOf(id); return el ? [el] : []; });
    const b = worldBounds(els);
    if (b) {
      cx = b.x * ed.view.z + ed.view.x + (b.w * ed.view.z) / 2;
      cy = b.y * ed.view.z + ed.view.y + (b.h * ed.view.z) / 2;
    }
  }
  if (mode === "in") zoomAt(1.25, cx, cy);
  else if (mode === "out") zoomAt(0.8, cx, cy);
  else if (mode === "100") zoomAt(1 / ed.view.z, cx, cy);
  else if (mode === "fit") fitTo(worldBounds([...world.children]), 1);
  else if (mode === "selection") {
    const els = selectedIds().flatMap((id) => { const el = elOf(id); return el ? [el] : []; });
    fitTo(worldBounds(els.length ? els : [...world.children]), 4);
  }
  const labels: Record<string, string> = { in: "Zoom in", out: "Zoom out", 100: "Zoom to 100%", fit: "Zoom to fit", selection: "Zoom to selection" };
  toast(labels[mode]);
}

export function startPan(e: PointerEvent) {
  if (ed.followAgent) setFollowAgent(false, true);
  const ac = new AbortController();
  tryCapturePointer(stage, e.pointerId);
  stage.classList.add("panning");
  let lx = e.clientX, ly = e.clientY;
  const up = () => {
    ac.abort();
    stage.classList.remove("panning");
  };
  const move = (m: PointerEvent) => {
    if (m.buttons === 0) return up();
    ed.view.x += m.clientX - lx;
    ed.view.y += m.clientY - ly;
    lx = m.clientX;
    ly = m.clientY;
    applyView(true);
  };
  stage.addEventListener("pointermove", move, { signal: ac.signal });
  stage.addEventListener("pointerup", up, { signal: ac.signal });
  stage.addEventListener("pointercancel", up, { signal: ac.signal });
  window.addEventListener("blur", up, { signal: ac.signal });
}

// Listeners and initial state; ./index.ts runs each module's setup() once, in startup order.
export function setup() {
  stage.addEventListener("wheel", (e) => {
    if (closestTo(e, "#comment-thread, #collapsed-page-menu")) return;
    e.preventDefault();
    const r = stage.getBoundingClientRect();
    if (ed.followAgent) setFollowAgent(false, true);
    if (e.ctrlKey || e.metaKey || ed.wheelZooms) zoomAt(Math.exp(-e.deltaY * 0.0025), e.clientX - r.left, e.clientY - r.top, true);
    else { ed.view.x -= e.shiftKey && !e.deltaX ? e.deltaY : e.deltaX; ed.view.y -= e.shiftKey && !e.deltaX ? 0 : e.deltaY; applyView(true); }
  }, { passive: false });
}
