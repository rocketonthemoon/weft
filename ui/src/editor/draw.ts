// Drawing new layers with the Frame, Rectangle, Ellipse, Line and Text tools.
import { ed } from "./state.ts";
import { $, GRID, elOf, isArtboard, isDarkStageBg, snapInput, stage, world } from "./core.ts";
import { placeBox, render } from "./render.ts";
import { createNode, setTool } from "./selection.ts";
import { snapAngle45 } from "./vector/bezier.ts";
import {
  clearVectorOverlay,
  clientToParent,
  createVectorLayer,
  defaultShapeFill,
  defaultStrokeColor,
  findDrawParent,
  fmtSvgNum,
  parentToStage,
  snapCanvasCoord,
  svgEl,
  tryCapturePointer,
  vectorOverlaySvg,
} from "./vector/canvas-utils.ts";

function ellipseBox(
  p0: { x: number; y: number },
  p1: { x: number; y: number },
  shiftKey: boolean,
  altKey: boolean,
  modKey: boolean,
) {
  let dx = p1.x - p0.x;
  let dy = p1.y - p0.y;
  if (shiftKey) {
    const side = Math.max(Math.abs(dx), Math.abs(dy));
    dx = (dx < 0 ? -1 : 1) * side;
    dy = (dy < 0 ? -1 : 1) * side;
  }
  const rawX0 = altKey ? p0.x - dx : p0.x;
  const rawY0 = altKey ? p0.y - dy : p0.y;
  const rawX1 = p0.x + dx;
  const rawY1 = p0.y + dy;
  const x0 = snapCanvasCoord(Math.min(rawX0, rawX1), modKey);
  const y0 = snapCanvasCoord(Math.min(rawY0, rawY1), modKey);
  const x1 = snapCanvasCoord(Math.max(rawX0, rawX1), modKey);
  const y1 = snapCanvasCoord(Math.max(rawY0, rawY1), modKey);
  return { x: x0, y: y0, w: Math.max(1, x1 - x0), h: Math.max(1, y1 - y0) };
}

function lineEndpoints(
  p0: { x: number; y: number },
  p1: { x: number; y: number },
  shiftKey: boolean,
  modKey: boolean,
) {
  const target = shiftKey ? snapAngle45(p0, p1) : p1;
  return {
    a: { x: snapCanvasCoord(p0.x, modKey), y: snapCanvasCoord(p0.y, modKey) },
    b: { x: snapCanvasCoord(target.x, modKey || shiftKey), y: snapCanvasCoord(target.y, modKey || shiftKey) },
  };
}

export function startCreate(e: PointerEvent) {
  const s = stage.getBoundingClientRect();
  const a = { x: e.clientX - s.left, y: e.clientY - s.top, cx: e.clientX, cy: e.clientY };
  const gestureTool = ed.tool; // fixed for the whole gesture, even if the tool changes before pointerup
  const marquee = $("#marquee");
  tryCapturePointer(stage, e.pointerId);

  if (gestureTool === "ellipse" || gestureTool === "line") {
    const vecParentId = findDrawParent(e.clientX, e.clientY);
    const p0 = clientToParent(e.clientX, e.clientY, vecParentId);
    const ac = new AbortController();
    const moveVec = (m: PointerEvent) => {
      if (m.buttons === 0) return cancelVec();
      const overlay = vectorOverlaySvg();
      if (!overlay) return;
      const p1 = clientToParent(m.clientX, m.clientY, vecParentId);
      const bypassSnap = m.ctrlKey || m.metaKey;
      if (gestureTool === "ellipse") {
        const b = ellipseBox(p0, p1, m.shiftKey, m.altKey, bypassSnap);
        const tl = parentToStage({ x: b.x, y: b.y }, vecParentId);
        const br = parentToStage({ x: b.x + b.w, y: b.y + b.h }, vecParentId);
        overlay.replaceChildren(svgEl("ellipse", {
          cx: (tl.x + br.x) / 2,
          cy: (tl.y + br.y) / 2,
          rx: Math.max(0.5, (br.x - tl.x) / 2),
          ry: Math.max(0.5, (br.y - tl.y) / 2),
          fill: "rgba(59, 102, 245, 0.1)",
          stroke: "#3b66f5",
          "stroke-width": 1.5,
        }));
      } else {
        const { a: la, b: lb } = lineEndpoints(p0, p1, m.shiftKey, bypassSnap);
        const sa = parentToStage(la, vecParentId);
        const sb = parentToStage(lb, vecParentId);
        overlay.replaceChildren(svgEl("line", {
          x1: sa.x, y1: sa.y, x2: sb.x, y2: sb.y,
          stroke: "#3b66f5",
          "stroke-width": 1.75,
          "stroke-linecap": "round",
        }));
      }
    };
    const cleanupVec = () => {
      ac.abort();
      clearVectorOverlay();
    };
    const cancelVec = () => cleanupVec();
    const upVec = async (u: PointerEvent) => {
      cleanupVec();
      const S = ed.S;
      if (!S || !vecParentId) return;
      const dragged = Math.hypot(u.clientX - a.cx, u.clientY - a.cy) > 4;
      const p1 = clientToParent(u.clientX, u.clientY, vecParentId);
      const bypassSnap = u.ctrlKey || u.metaKey;

      if (gestureTool === "ellipse") {
        const b = dragged
          ? ellipseBox(p0, p1, u.shiftKey, u.altKey, bypassSnap)
          : { x: snapCanvasCoord(p0.x, bypassSnap), y: snapCanvasCoord(p0.y, bypassSnap), w: 100, h: 100 };
        const rx = b.w / 2;
        const ry = b.h / 2;
        const created = await createVectorLayer({
          parentId: vecParentId,
          svgName: "Ellipse",
          left: b.x,
          top: b.y,
          width: b.w,
          height: b.h,
          viewBox: `0 0 ${fmtSvgNum(b.w)} ${fmtSvgNum(b.h)}`,
          childTag: "ellipse",
          childName: "Ellipse",
          childAttrs: {
            cx: fmtSvgNum(rx),
            cy: fmtSvgNum(ry),
            rx: fmtSvgNum(rx),
            ry: fmtSvgNum(ry),
            fill: defaultShapeFill(vecParentId),
          },
        });
        if (created && ed.selEpoch === created.epoch) {
          ed.pendingSel = created.svgId;
          render();
          if (ed.toolEpoch === created.toolEpoch) setTool("select");
        }
        return;
      }

      // Line tool
      const { a: la, b: lb } = dragged
        ? lineEndpoints(p0, p1, u.shiftKey, bypassSnap)
        : {
            a: { x: snapCanvasCoord(p0.x, bypassSnap), y: snapCanvasCoord(p0.y, bypassSnap) },
            b: { x: snapCanvasCoord(p0.x + 100, bypassSnap), y: snapCanvasCoord(p0.y, bypassSnap) },
          };
      const minX = Math.min(la.x, lb.x);
      const minY = Math.min(la.y, lb.y);
      const dx = Math.abs(lb.x - la.x);
      const dy = Math.abs(lb.y - la.y);
      // Ensure clickable bounds >= 2px on horizontal/vertical lines while centering the stroke
      const w = Math.max(2, dx);
      const h = Math.max(2, dy);
      const x1 = dx < 2 ? 1 : la.x - minX;
      const x2 = dx < 2 ? 1 : lb.x - minX;
      const y1 = dy < 2 ? 1 : la.y - minY;
      const y2 = dy < 2 ? 1 : lb.y - minY;
      const stroke = defaultStrokeColor(vecParentId);
      const created = await createVectorLayer({
        parentId: vecParentId,
        svgName: "Line",
        left: dx < 2 ? minX - 1 : minX,
        top: dy < 2 ? minY - 1 : minY,
        width: w,
        height: h,
        viewBox: `0 0 ${fmtSvgNum(w)} ${fmtSvgNum(h)}`,
        childTag: "line",
        childName: "Line",
        childAttrs: {
          x1: fmtSvgNum(x1),
          y1: fmtSvgNum(y1),
          x2: fmtSvgNum(x2),
          y2: fmtSvgNum(y2),
          stroke,
          "stroke-width": "2",
          "stroke-linecap": "round",
        },
      });
      if (created && ed.selEpoch === created.epoch) {
        ed.pendingSel = created.svgId;
        render();
        if (ed.toolEpoch === created.toolEpoch) setTool("select");
      }
    };
    stage.addEventListener("pointermove", moveVec, { signal: ac.signal });
    stage.addEventListener("pointerup", upVec, { signal: ac.signal });
    stage.addEventListener("pointercancel", cancelVec, { signal: ac.signal });
    window.addEventListener("blur", cancelVec, { signal: ac.signal });
    return;
  }

  // Remember the artboard by id: a live update (e.g. an agent editing over MCP) can re-render the canvas before
  // pointerup, and a detached element measures as 0,0, which would drop the new layer at raw screen coordinates.
  const boardId = (document.elementsFromPoint(e.clientX, e.clientY) as HTMLElement[]).find((el) => el.parentElement === world && el.dataset.nodeId)?.dataset.nodeId;
  const ac = new AbortController();
  const move = (m: PointerEvent) => {
    if (m.buttons === 0) return cancel();
    if (gestureTool === "text") return;
    const bx = m.clientX - s.left, by = m.clientY - s.top;
    placeBox(marquee, { x: Math.min(a.x, bx), y: Math.min(a.y, by), w: Math.abs(bx - a.x), h: Math.abs(by - a.y) });
  };
  const cleanup = () => {
    ac.abort();
    placeBox(marquee, null);
  };
  const cancel = () => cleanup();
  const up = (u: PointerEvent) => {
    cleanup();
    const S = ed.S;
    if (!S) return;
    const bx = u.clientX - s.left, by = u.clientY - s.top;
    const dragged = Math.abs(bx - a.x) > 4 || Math.abs(by - a.y) > 4;
    let x = (Math.min(a.x, bx) - ed.view.x) / ed.view.z, y = (Math.min(a.y, by) - ed.view.y) / ed.view.z;
    let w = Math.abs(bx - a.x) / ed.view.z, h = Math.abs(by - a.y) / ed.view.z;
    let parentId = S.rootId;
    const board = boardId && isArtboard(boardId) ? elOf(boardId) : null; // the artboard's current element, if it still exists
    if (board && boardId) {
      const br = board.getBoundingClientRect();
      parentId = boardId;
      x = (Math.min(a.cx, u.clientX) - br.left) / ed.view.z;
      y = (Math.min(a.cy, u.clientY) - br.top) / ed.view.z;
    }
    const snap = (v: number) => (snapInput.checked ? Math.round(v / GRID) * GRID : Math.round(v));
    const pos = { position: "absolute", left: snap(x), top: snap(y) };
    const top = parentId === S.rootId;
    const count = S.nodes[S.rootId].children.length + 1;
    if (gestureTool === "text") {
      const darkPage = isDarkStageBg(S.nodes[S.rootId].styles.backgroundColor);
      const styles = { ...pos, margin: 0, fontFamily: "'Geist', system-ui, sans-serif", fontSize: 16, color: top && darkPage ? "#e6e6e6" : "#0a0b0d", whiteSpace: "pre-wrap" };
      if (top) Object.assign(styles, { width: null, height: null, backgroundColor: null, overflow: null });
      return createNode({ parentId, tag: "p", name: "Text", text: "Text", styles }, { edit: true });
    }
    const minSize = snapInput.checked ? GRID : 1;
    const size = dragged ? { width: Math.max(minSize, snap(w)), height: Math.max(minSize, snap(h)) } : top && gestureTool === "frame" ? { width: 390, height: 844 } : { width: 100, height: 100 };
    const fill = gestureTool === "rect" ? "#dde3e9" : "#ffffff";
    const name = gestureTool === "rect" ? "Rectangle" : top ? `Frame ${count}` : "Frame";
    createNode({ parentId, tag: "div", name, styles: { ...pos, ...size, backgroundColor: fill } });
  };
  stage.addEventListener("pointermove", move, { signal: ac.signal });
  stage.addEventListener("pointerup", up, { signal: ac.signal });
  stage.addEventListener("pointercancel", cancel, { signal: ac.signal });
  window.addEventListener("blur", cancel, { signal: ac.signal });
}
