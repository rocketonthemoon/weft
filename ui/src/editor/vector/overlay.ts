// Renders path-editing overlay (#vector-overlay): curve outline, segment hover dot, Bezier handles, and anchors.
import { ed } from "../state.ts";
import { elOf, stage } from "../core.ts";
import { clearVectorOverlay, svgEl } from "./canvas-utils.ts";
import { serializePath } from "./path-codec.ts";
import type { Vec2, VectorSubpath } from "./types.ts";

export function parseSvgViewBox(svgId: string): { x: number; y: number; w: number; h: number } {
  const n = ed.S?.nodes[svgId];
  const raw = n?.attrs?.viewBox;
  if (raw) {
    const parts = raw.trim().split(/[\s,]+/).map(Number);
    if (parts.length === 4 && parts.every(Number.isFinite) && parts[2] > 0 && parts[3] > 0) {
      return { x: parts[0], y: parts[1], w: parts[2], h: parts[3] };
    }
  }
  const el = elOf(svgId) as SVGSVGElement | null;
  const w = n ? Math.max(1, Number.parseFloat(n.styles?.width || "0") || el?.clientWidth || 100) : 100;
  const h = n ? Math.max(1, Number.parseFloat(n.styles?.height || "0") || el?.clientHeight || 100) : 100;
  return { x: 0, y: 0, w, h };
}

function getSvgCtm(svgId: string, shapeId: string): DOMMatrix | null {
  const shapeEl = elOf(shapeId) as SVGGraphicsElement | null;
  if (shapeEl && typeof shapeEl.getScreenCTM === "function") {
    const ctm = shapeEl.getScreenCTM();
    if (ctm) return ctm;
  }
  const svgDom = elOf(svgId) as SVGSVGElement | null;
  if (svgDom && typeof svgDom.getScreenCTM === "function") {
    const ctm = svgDom.getScreenCTM();
    if (ctm) return ctm;
  }
  return null;
}

export function clientToSvgPoint(clientX: number, clientY: number, svgId: string, shapeId: string): Vec2 {
  const ctm = getSvgCtm(svgId, shapeId);
  if (ctm) {
    try {
      const pt = new DOMPoint(clientX, clientY).matrixTransform(ctm.inverse());
      return { x: pt.x, y: pt.y };
    } catch { /* fall through */ }
  }
  const svgDom = elOf(svgId);
  const vb = parseSvgViewBox(svgId);
  if (svgDom) {
    const r = svgDom.getBoundingClientRect();
    const rw = Math.max(1e-4, r.width);
    const rh = Math.max(1e-4, r.height);
    return {
      x: vb.x + ((clientX - r.left) / rw) * vb.w,
      y: vb.y + ((clientY - r.top) / rh) * vb.h,
    };
  }
  return { x: 0, y: 0 };
}

export function svgPointToStage(pt: Vec2, svgId: string, shapeId: string, ctm?: DOMMatrix | null, sr?: DOMRect): Vec2 {
  const mat = ctm ?? getSvgCtm(svgId, shapeId);
  const stageR = sr ?? stage.getBoundingClientRect();
  if (mat) {
    const out = new DOMPoint(pt.x, pt.y).matrixTransform(mat);
    return { x: out.x - stageR.left, y: out.y - stageR.top };
  }
  const svgDom = elOf(svgId);
  const vb = parseSvgViewBox(svgId);
  if (svgDom) {
    const r = svgDom.getBoundingClientRect();
    const rw = Math.max(1e-4, r.width);
    const rh = Math.max(1e-4, r.height);
    return {
      x: (r.left - stageR.left) + ((pt.x - vb.x) / vb.w) * rw,
      y: (r.top - stageR.top) + ((pt.y - vb.y) / vb.h) * rh,
    };
  }
  return { x: pt.x, y: pt.y };
}

function subpathsInStage(subpaths: VectorSubpath[], svgId: string, shapeId: string): VectorSubpath[] {
  const ctm = getSvgCtm(svgId, shapeId);
  const sr = stage.getBoundingClientRect();
  const mapVec = (x: number, y: number) => svgPointToStage({ x, y }, svgId, shapeId, ctm, sr);
  return subpaths.map((sp) => ({
    closed: sp.closed,
    points: sp.points.map((p) => {
      const a = mapVec(p.x, p.y);
      const hi = mapVec(p.x + p.inDx, p.y + p.inDy);
      const ho = mapVec(p.x + p.outDx, p.y + p.outDy);
      return {
        x: a.x,
        y: a.y,
        inDx: hi.x - a.x,
        inDy: hi.y - a.y,
        outDx: ho.x - a.x,
        outDy: ho.y - a.y,
        mode: p.mode,
      };
    }),
  }));
}

export function renderVectorEditOverlay() {
  const ve = ed.vectorEdit;
  if (!ve) {
    clearVectorOverlay();
    return;
  }
  const overlay = document.getElementById("vector-overlay") as SVGSVGElement | null;
  if (!overlay) return;

  const shapeNode = ed.S?.nodes[ve.shapeId];
  const stageSp = subpathsInStage(ve.subpaths, ve.svgId, ve.shapeId);
  const frag = document.createDocumentFragment();

  // If the original layer wasn't a <path>, or if its shape is hidden during conversion preview, render fill/stroke preview
  const dStage = serializePath(stageSp, 2);
  if (dStage) {
    if (ve.originalTag !== "path" && shapeNode) {
      const z = ed.view.z || 1;
      const sw = Number.parseFloat(shapeNode.attrs?.["stroke-width"] || "0") || 1.5;
      frag.append(svgEl("path", {
        d: dStage,
        fill: shapeNode.attrs?.fill || "none",
        stroke: shapeNode.attrs?.stroke || "none",
        "stroke-width": sw * z,
        "stroke-linecap": shapeNode.attrs?.["stroke-linecap"] || "round",
        "stroke-linejoin": shapeNode.attrs?.["stroke-linejoin"] || "round",
        opacity: "0.9",
      }));
    }

    frag.append(svgEl("path", {
      d: dStage,
      fill: "none",
      stroke: "#2563eb",
      "stroke-width": 1.5,
      "data-vec-role": "outline",
    }));
  }

  // Hovered curve point (ghost insertion marker)
  if (ve.hoveredSegment && !ve.dragKind) {
    const ctm = getSvgCtm(ve.svgId, ve.shapeId);
    const sr = stage.getBoundingClientRect();
    const gp = svgPointToStage({ x: ve.hoveredSegment.x, y: ve.hoveredSegment.y }, ve.svgId, ve.shapeId, ctm, sr);
    frag.append(svgEl("circle", {
      cx: gp.x,
      cy: gp.y,
      r: 4.5,
      fill: "#ffffff",
      stroke: "#2563eb",
      "stroke-width": 1.75,
      "data-vec-role": "insert-dot",
    }));
  }

  const selSet = new Set(ve.selectedPoints.map((p) => `${p.subpathIdx}:${p.pointIdx}`));
  const showAllHandles = selSet.size === 0;

  // Determine which anchors should display Bezier handle stems/knobs
  const handleVisible = (si: number, pi: number): boolean => {
    if (showAllHandles || selSet.has(`${si}:${pi}`)) return true;
    const sp = stageSp[si];
    if (!sp) return false;
    const n = sp.points.length;
    for (const ref of ve.selectedPoints) {
      if (ref.subpathIdx !== si) continue;
      if (Math.abs(ref.pointIdx - pi) === 1) return true;
      if (sp.closed && ((ref.pointIdx === 0 && pi === n - 1) || (ref.pointIdx === n - 1 && pi === 0))) return true;
    }
    return false;
  };

  // Draw stems & handles first so anchor markers sit cleanly on top
  stageSp.forEach((sp, si) => {
    sp.points.forEach((pt, pi) => {
      if (!handleVisible(si, pi)) return;
      const isSel = selSet.has(`${si}:${pi}`);
      const hasIn = Math.hypot(pt.inDx, pt.inDy) > 0.5;
      const hasOut = Math.hypot(pt.outDx, pt.outDy) > 0.5;
      const alpha = isSel || showAllHandles ? "1" : "0.55";
      if (hasIn) {
        frag.append(svgEl("line", {
          x1: pt.x, y1: pt.y, x2: pt.x + pt.inDx, y2: pt.y + pt.inDy,
          stroke: "#2563eb", "stroke-width": 1.1, opacity: alpha,
        }));
        frag.append(svgEl("circle", {
          cx: pt.x + pt.inDx, cy: pt.y + pt.inDy, r: 3.75,
          fill: "#ffffff", stroke: "#2563eb", "stroke-width": 1.5, opacity: alpha,
          "data-vec-role": "handle-in", "data-subpath": si, "data-point": pi,
        }));
      }
      if (hasOut) {
        frag.append(svgEl("line", {
          x1: pt.x, y1: pt.y, x2: pt.x + pt.outDx, y2: pt.y + pt.outDy,
          stroke: "#2563eb", "stroke-width": 1.1, opacity: alpha,
        }));
        frag.append(svgEl("circle", {
          cx: pt.x + pt.outDx, cy: pt.y + pt.outDy, r: 3.75,
          fill: "#ffffff", stroke: "#2563eb", "stroke-width": 1.5, opacity: alpha,
          "data-vec-role": "handle-out", "data-subpath": si, "data-point": pi,
        }));
      }
    });
  });

  // Draw anchor points
  stageSp.forEach((sp, si) => {
    sp.points.forEach((pt, pi) => {
      const isSel = selSet.has(`${si}:${pi}`);
      const hasHandles = Math.hypot(pt.inDx, pt.inDy) > 0.5 || Math.hypot(pt.outDx, pt.outDy) > 0.5;
      const isStraight = pt.mode === "straight" && !hasHandles;
      const fill = isSel ? "#2563eb" : "#ffffff";
      const stroke = isSel ? "#ffffff" : "#2563eb";
      const sw = isSel ? 1.75 : 1.5;
      if (isStraight) {
        const size = isSel ? 8 : 7;
        frag.append(svgEl("rect", {
          x: pt.x - size / 2,
          y: pt.y - size / 2,
          width: size,
          height: size,
          rx: 1,
          fill,
          stroke,
          "stroke-width": sw,
          "data-vec-role": "anchor",
          "data-subpath": si,
          "data-point": pi,
          "data-mode": pt.mode,
          "data-selected": isSel ? "1" : "0",
        }));
      } else {
        frag.append(svgEl("circle", {
          cx: pt.x,
          cy: pt.y,
          r: isSel ? 4.5 : 3.8,
          fill,
          stroke,
          "stroke-width": sw,
          "data-vec-role": "anchor",
          "data-subpath": si,
          "data-point": pi,
          "data-mode": pt.mode,
          "data-selected": isSel ? "1" : "0",
        }));
      }
    });
  });

  overlay.replaceChildren(frag);
}
