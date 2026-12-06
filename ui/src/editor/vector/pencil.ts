// Freehand Pencil tool (B): coalesced pointer capture -> live preview -> Schneider cubic Bezier simplification.
import { ed } from "../state.ts";
import { stage } from "../core.ts";
import { simplifyPencilStroke } from "./simplify.ts";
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
  vectorOverlaySvg,
} from "./canvas-utils.ts";
import type { Vec2 } from "./types.ts";

function renderLivePencilStroke(samples: Vec2[], parentId: string) {
  const svg = vectorOverlaySvg();
  if (!svg || samples.length < 2) return;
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
}

export function startPencilDraw(e: PointerEvent, renderCanvas: () => void) {
  if (!ed.S) return;
  const parentId = findDrawParent(e.clientX, e.clientY);
  if (!parentId) return;

  const samples: Vec2[] = [clientToParent(e.clientX, e.clientY, parentId)];
  let raf = 0;

  stage.setPointerCapture(e.pointerId);

  const pushSample = (clientX: number, clientY: number) => {
    const pt = clientToParent(clientX, clientY, parentId);
    const prev = samples[samples.length - 1];
    if (!prev || Math.hypot(pt.x - prev.x, pt.y - prev.y) >= 1) {
      samples.push(pt);
    }
  };

  const move = (m: PointerEvent) => {
    const coalesced = typeof m.getCoalescedEvents === "function" ? m.getCoalescedEvents() : [];
    if (coalesced.length) {
      for (const ce of coalesced) pushSample(ce.clientX, ce.clientY);
    } else {
      pushSample(m.clientX, m.clientY);
    }
    if (!raf) {
      raf = requestAnimationFrame(() => {
        raf = 0;
        renderLivePencilStroke(samples, parentId);
      });
    }
  };

  const cleanup = () => {
    cancelAnimationFrame(raf);
    stage.removeEventListener("pointermove", move);
    stage.removeEventListener("pointerup", up);
    stage.removeEventListener("pointercancel", cancel);
    try {
      if (stage.hasPointerCapture(e.pointerId)) stage.releasePointerCapture(e.pointerId);
    } catch {}
    clearVectorOverlay();
  };

  const cancel = () => cleanup();

  const up = async (u: PointerEvent) => {
    pushSample(u.clientX, u.clientY);
    cleanup();
    if (samples.length < 2) return;

    let totalLen = 0;
    for (let i = 1; i < samples.length; i++) {
      totalLen += Math.hypot(samples[i].x - samples[i - 1].x, samples[i].y - samples[i - 1].y);
    }
    if (totalLen < 3) return;

    const subpath = simplifyPencilStroke(samples, {
      tolerance: Math.max(1.2, 2.5 / (ed.view.z || 1)),
      closeThreshold: 12 / (ed.view.z || 1),
    });
    if (subpath.points.length < 2) return;

    const fitted = fitSubpathsToBox([subpath], 0);
    const d = serializePath(fitted.subpaths);
    if (!d) return;

    const stroke = defaultStrokeColor(parentId);
    const created = await createVectorLayer({
      parentId,
      svgName: "Pencil Path",
      left: fitted.offsetX,
      top: fitted.offsetY,
      width: fitted.box.width,
      height: fitted.box.height,
      viewBox: fitted.viewBox,
      childTag: "path",
      childName: "Path",
      childAttrs: {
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

  stage.addEventListener("pointermove", move);
  stage.addEventListener("pointerup", up);
  stage.addEventListener("pointercancel", cancel);
}
