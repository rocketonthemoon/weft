// Freehand Pencil tool (B): coalesced pointer capture -> live preview -> Schneider cubic Bezier simplification.
import { ed } from "../state.ts";
import { stage } from "../core.ts";
import { simplifyPencilStroke } from "./simplify.ts";
import { buildVariableWidthSubpath, computeStrokePointsWithRadii, type StrokeSample } from "./variable-stroke.ts";
import { fitSubpathsToBox, serializePath } from "./path-codec.ts";
import {
  clearVectorOverlay,
  clientToParent,
  createVectorLayer,
  defaultShapeFill,
  defaultStrokeColor,
  findDrawParent,
  parentToStage,
  svgEl,
  tryCapturePointer,
  vectorOverlaySvg,
} from "./canvas-utils.ts";
import type { Vec2 } from "./types.ts";

function renderLivePencilStroke(samples: StrokeSample[], parentId: string, variableWidth: boolean, baseWidth: number) {
  const svg = vectorOverlaySvg();
  if (!svg || samples.length < 2) return;
  if (!variableWidth) {
    const pts = samples.map((p) => parentToStage(p, parentId));
    const d = pts.map((p, idx) => `${idx === 0 ? "M" : "L"} ${p.x} ${p.y}`).join(" ");
    svg.replaceChildren(svgEl("path", {
      d,
      fill: "none",
      stroke: "#3b66f5",
      "stroke-width": 2,
      "stroke-linecap": "round",
      "stroke-linejoin": "round",
    }));
    return;
  }
  const radii = computeStrokePointsWithRadii(samples, { baseWidth });
  const stagePts = radii.map((p) => ({ ...parentToStage(p, parentId), r: p.r * (ed.view.z || 1) }));
  const left: Vec2[] = [];
  const right: Vec2[] = [];
  for (let i = 0; i < stagePts.length; i++) {
    const prev = stagePts[Math.max(0, i - 1)];
    const next = stagePts[Math.min(stagePts.length - 1, i + 1)];
    const dx = next.x - prev.x;
    const dy = next.y - prev.y;
    const len = Math.hypot(dx, dy) || 1;
    const nx = -dy / len;
    const ny = dx / len;
    left.push({ x: stagePts[i].x + nx * stagePts[i].r, y: stagePts[i].y + ny * stagePts[i].r });
    right.push({ x: stagePts[i].x - nx * stagePts[i].r, y: stagePts[i].y - ny * stagePts[i].r });
  }
  const poly = [...left, ...right.reverse()];
  const d = `${poly.map((p, i) => `${i === 0 ? "M" : "L"} ${p.x.toFixed(1)} ${p.y.toFixed(1)}`).join(" ")} Z`;
  svg.replaceChildren(svgEl("path", {
    d,
    fill: "rgba(59, 102, 245, 0.35)",
    stroke: "#3b66f5",
    "stroke-width": 1.2,
  }));
}

export function startPencilDraw(
  e: PointerEvent,
  renderCanvas: () => void,
  opts: { variableWidth?: boolean } = {},
) {
  if (!ed.S) return;
  const parentId = findDrawParent(e.clientX, e.clientY);
  if (!parentId) return;

  const variableWidth = Boolean(opts.variableWidth);
  const baseWidth = Math.max(2, ed.brushStrokeWidth || 10);
  const toSample = (ev: { clientX: number; clientY: number; pressure?: number; timeStamp?: number; pointerType?: string }): StrokeSample => {
    const pt = clientToParent(ev.clientX, ev.clientY, parentId);
    return {
      x: pt.x,
      y: pt.y,
      pressure: typeof ev.pressure === "number" ? ev.pressure : 0.5,
      t: ev.timeStamp || performance.now(),
      pointerType: ev.pointerType,
    };
  };

  const samples: StrokeSample[] = [toSample(e)];
  let raf = 0;
  const ac = new AbortController();

  tryCapturePointer(stage, e.pointerId);

  const pushSample = (ev: { clientX: number; clientY: number; pressure?: number; timeStamp?: number; pointerType?: string }) => {
    const pt = toSample(ev);
    const prev = samples[samples.length - 1];
    if (!prev || Math.hypot(pt.x - prev.x, pt.y - prev.y) >= 1) {
      samples.push(pt);
    }
  };

  const move = (m: PointerEvent) => {
    if (m.buttons === 0) return cancel();
    const coalesced = typeof m.getCoalescedEvents === "function" ? m.getCoalescedEvents() : [];
    if (coalesced.length) {
      for (const ce of coalesced) pushSample(ce);
    } else {
      pushSample(m);
    }
    if (!raf) {
      raf = requestAnimationFrame(() => {
        raf = 0;
        renderLivePencilStroke(samples, parentId, variableWidth, baseWidth);
      });
    }
  };

  const cleanup = () => {
    cancelAnimationFrame(raf);
    ac.abort();
    try {
      if (stage.hasPointerCapture(e.pointerId)) stage.releasePointerCapture(e.pointerId);
    } catch {}
    clearVectorOverlay();
  };

  const cancel = () => cleanup();

  const up = async (u: PointerEvent) => {
    pushSample(u);
    cleanup();
    if (samples.length < 2) return;

    let totalLen = 0;
    for (let i = 1; i < samples.length; i++) {
      totalLen += Math.hypot(samples[i].x - samples[i - 1].x, samples[i].y - samples[i - 1].y);
    }
    if (totalLen < 3) return;

    const subpath = variableWidth
      ? buildVariableWidthSubpath(samples, { baseWidth, fitError: Math.max(0.8, 1.5 / (ed.view.z || 1)) })
      : simplifyPencilStroke(samples, {
          tolerance: Math.max(1.2, 2.5 / (ed.view.z || 1)),
          closeThreshold: 12 / (ed.view.z || 1),
        });
    if (!subpath || subpath.points.length < 2) return;

    const fitted = fitSubpathsToBox([subpath], 0);
    const d = serializePath(fitted.subpaths);
    if (!d) return;

    const stroke = defaultStrokeColor(parentId);
    const created = await createVectorLayer({
      parentId,
      svgName: variableWidth ? "Brush Path" : "Pencil Path",
      left: fitted.offsetX,
      top: fitted.offsetY,
      width: fitted.box.width,
      height: fitted.box.height,
      viewBox: fitted.viewBox,
      childTag: "path",
      childName: "Path",
      childAttrs: variableWidth
        ? {
            d,
            fill: stroke,
            stroke: "none",
          }
        : {
            d,
            fill: subpath.closed ? defaultShapeFill(parentId) : "none",
            stroke,
            "stroke-width": "2",
            "stroke-linecap": "round",
            "stroke-linejoin": "round",
          },
    });
    if (created && ed.selEpoch === created.epoch) {
      ed.pendingSel = created.svgId;
      renderCanvas();
    }
  };

  stage.addEventListener("pointermove", move, { signal: ac.signal });
  stage.addEventListener("pointerup", up, { signal: ac.signal });
  stage.addEventListener("pointercancel", cancel, { signal: ac.signal });
  window.addEventListener("blur", cancel, { signal: ac.signal });
}
