// Canvas coordinate mapping, SVG overlay helpers, and atomic vector node creation.
import { ed } from "../state.ts";
import { $, api, elOf, GRID, isArtboard, isDarkColor, isDarkStageBg, snapInput, stage, SVG_NS, world } from "../core.ts";
import type { Vec2 } from "./types.ts";

/** Returns the #vector-overlay SVG element (mounted inside #overlay). */
export function vectorOverlaySvg(): SVGSVGElement | null {
  return document.getElementById("vector-overlay") as SVGSVGElement | null;
}

/** Clears transient vector preview graphics from #vector-overlay. */
export function clearVectorOverlay() {
  const svg = vectorOverlaySvg();
  if (svg) svg.replaceChildren();
}

/** Captures a pointer without crashing on synthetic or already-released pointer events. */
export function tryCapturePointer(el: Element | null | undefined, pointerId: number) {
  try {
    el?.setPointerCapture?.(pointerId);
  } catch {
    // Ignore InvalidStateError from synthetic pointer events.
  }
}

/** Restores DOM state and marks elements stale after leaving interactive vector edit mode. */
export function restoreVectorEditDom(
  ve: { svgId: string; shapeId: string },
  mark: (el: Element | null | undefined) => void,
) {
  const shapeEl = elOf(ve.shapeId);
  if (shapeEl) {
    shapeEl.style.visibility = "";
    mark(shapeEl);
  }
  const svgElDom = elOf(ve.svgId) as SVGSVGElement | null;
  if (svgElDom) {
    svgElDom.style.overflow = "";
    mark(svgElDom);
  }
}

/** Finds the artboard ID under screen point `(clientX, clientY)`, else the current page rootId. */
export function findDrawParent(clientX: number, clientY: number): string {
  const S = ed.S;
  if (!S) return "";
  const hit = (document.elementsFromPoint(clientX, clientY) as HTMLElement[])
    .find((el) => el.parentElement === world && el.dataset.nodeId && isArtboard(el.dataset.nodeId));
  return hit?.dataset.nodeId ?? S.rootId;
}

/** Converts viewport client coordinates into local px inside `parentId` (artboard or page root). */
export function clientToParent(clientX: number, clientY: number, parentId: string): Vec2 {
  const S = ed.S;
  const z = ed.view.z || 1;
  const board = S && parentId !== S.rootId ? elOf(parentId) : null;
  if (board) {
    const r = board.getBoundingClientRect();
    return { x: (clientX - r.left) / z, y: (clientY - r.top) / z };
  }
  const sr = stage.getBoundingClientRect();
  return { x: (clientX - sr.left - ed.view.x) / z, y: (clientY - sr.top - ed.view.y) / z };
}

/** Converts local px inside `parentId` to stage overlay CSS px. */
export function parentToStage(pt: Vec2, parentId: string): Vec2 {
  const S = ed.S;
  const z = ed.view.z || 1;
  const board = S && parentId !== S.rootId ? elOf(parentId) : null;
  if (board) {
    const br = board.getBoundingClientRect();
    const sr = stage.getBoundingClientRect();
    return { x: br.left - sr.left + pt.x * z, y: br.top - sr.top + pt.y * z };
  }
  return { x: ed.view.x + pt.x * z, y: ed.view.y + pt.y * z };
}

/** Snaps a coordinate to the 8px grid if Snap is enabled (unless bypassed), else rounds cleanly. */
export function snapCanvasCoord(v: number, bypassSnap = false): number {
  if (!bypassSnap && snapInput.checked) return Math.round(v / GRID) * GRID;
  return Math.round(v * 2) / 2;
}

/** Picks high-contrast default stroke color for the target container surface. */
export function defaultStrokeColor(parentId: string): string {
  const S = ed.S;
  if (!S) return "#ffffff";
  const ownBg = S.nodes[parentId]?.styles.backgroundColor;
  if (ownBg && parentId !== S.rootId) return isDarkColor(ownBg) ? "#ffffff" : "#111318";
  return isDarkStageBg(S.nodes[S.rootId]?.styles.backgroundColor) ? "#ffffff" : "#111318";
}

/** Picks Sketch-like default fill color for closed shapes and ellipses. */
export function defaultShapeFill(parentId: string): string {
  const S = ed.S;
  if (!S) return "#2c313d";
  const ownBg = S.nodes[parentId]?.styles.backgroundColor;
  if (ownBg && parentId !== S.rootId) return isDarkColor(ownBg) ? "#2c313d" : "#dde3e9";
  return isDarkStageBg(S.nodes[S.rootId]?.styles.backgroundColor) ? "#2c313d" : "#dde3e9";
}

/** Helper to create an SVG overlay element with attributes in one call. */
export function svgEl<K extends keyof SVGElementTagNameMap>(
  tag: K,
  attrs: Record<string, string | number>,
): SVGElementTagNameMap[K] {
  const el = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, String(v));
  return el;
}

export function fmtSvgNum(n: number): string {
  if (Math.abs(n) < 1e-4) return "0";
  return String(Math.round(n * 100) / 100);
}

/** Creates an <svg> container + single child shape in one atomic undoable batch. */
export async function createVectorLayer(opts: {
  parentId: string;
  svgName: string;
  left: number;
  top: number;
  width: number;
  height: number;
  viewBox: string;
  childTag: "path" | "ellipse" | "line";
  childName: string;
  childAttrs: Record<string, string>;
  childStyles?: Record<string, unknown>;
}): Promise<{ svgId: string; shapeId: string; epoch: number; toolEpoch: number } | null> {
  const epoch = ed.selEpoch;
  const toolEpoch = ed.toolEpoch;
  const w = Math.max(1, Math.round(opts.width * 100) / 100);
  const h = Math.max(1, Math.round(opts.height * 100) / 100);
  const res = await api("POST", "/api/nodes/batch", {
    ops: [
      {
        op: "create",
        ref: "svg",
        parentId: opts.parentId,
        tag: "svg",
        name: opts.svgName,
        attrs: {
          viewBox: opts.viewBox,
          fill: "none",
        },
        styles: {
          position: "absolute",
          left: Math.round(opts.left * 100) / 100,
          top: Math.round(opts.top * 100) / 100,
          width: w,
          height: h,
          overflow: "visible",
        },
      },
      {
        op: "create",
        parentId: "$svg",
        tag: opts.childTag,
        name: opts.childName,
        attrs: opts.childAttrs,
        styles: opts.childStyles || {},
      },
    ],
  }) as { results?: Array<{ id?: string }> } | null;
  const svgId = res?.results?.[0]?.id;
  const shapeId = res?.results?.[1]?.id;
  if (!svgId || !shapeId) return null;
  return { svgId, shapeId, epoch, toolEpoch };
}

export function stageRect() {
  return $("#stage").getBoundingClientRect();
}
