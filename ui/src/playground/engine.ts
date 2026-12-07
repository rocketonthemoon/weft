// Pure Vector (=svg) Illustration Studio Engine for Weft Illustrations Playground.
import { api } from "../editor/core.ts";
import { fitCurves, rdpSimplify } from "../editor/vector/simplify.ts";
import { hexToRgb, clamp } from "./brushes.ts";
import { defaultArtStructForPreset } from "./artstruct.ts";
import {
  VECTOR_CANVAS_KITS,
  type ArtStructSpec,
  type PlaygroundLayer,
  type PlaygroundTool,
  type VectorStrokeItem,
} from "./types.ts";

export type PlaygroundViewMode = "artwork" | "value" | "structure";

export type PlaygroundSnapshot = {
  id: string | null;
  name: string;
  tags: string[];
  kitId: string;
  width: number;
  height: number;
  bg: string;
  monochrome: boolean;
  tool: PlaygroundTool;
  fillColor: string;
  strokeColor: string;
  strokeWidth: number;
  strokeLinecap: "round" | "butt" | "square";
  fillRule: "nonzero" | "evenodd";
  opacity: number;
  recentColors: string[];
  layers: PlaygroundLayer[];
  activeLayerId: string;
  selectedShapeId: string | null;
  zoom: number;
  panX: number;
  panY: number;
  canUndo: boolean;
  canRedo: boolean;
  saving: boolean;
  dirty: boolean;
  viewMode: PlaygroundViewMode;
  artStruct: ArtStructSpec | null;
  structureSvg: string;
  valueSvg: string;
  rawDefs: string;
  legacyCompositeUrl: string;
};

type HistoryEntry = {
  width: number;
  height: number;
  kitId: string;
  bg: string;
  monochrome: boolean;
  layers: PlaygroundLayer[];
  activeLayerId: string;
  selectedShapeId: string | null;
};

let uidSeq = 1;
const nextId = (prefix = "vec") => `${prefix}-${Date.now().toString(36)}-${uidSeq++}`;

function cloneLayers(layers: PlaygroundLayer[]): PlaygroundLayer[] {
  return layers.map((l) => ({
    ...l,
    strokes: l.strokes.map((s) => ({ ...s })),
  }));
}

function toMonoColor(c: string): string {
  const s = (c || "").trim().toLowerCase();
  if (!s || s === "none" || s === "transparent" || s.startsWith("url(")) return c;
  if (s === "#ffffff" || s === "#fff" || s === "white") return "#ffffff";
  if (s === "#111111" || s === "#000000" || s === "#000" || s === "black") return "#111111";
  const [r, g, b] = hexToRgb(s);
  const lum = (0.299 * r + 0.587 * g + 0.114 * b) / 255;
  if (lum >= 0.92) return "#ffffff";
  if (lum >= 0.72) return "#d4d4d8";
  if (lum >= 0.46) return "#52525b";
  return "#111111";
}

function escAttr(v: string): string {
  return v.replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}

function numFmt(n: number): string {
  const r = Math.round(n * 100) / 100;
  return Number.isInteger(r) ? String(r) : String(r);
}

export class PlaygroundEngine {
  id: string | null = null;
  name = "Untitled Vector";
  tags: string[] = ["Vector", "SVG"];
  kitId = "editorial-portrait";
  width = 600;
  height = 800;
  bg = "#ffffff";
  monochrome = false;
  tool: PlaygroundTool = "pencil";
  fillColor = "#4f46e5";
  strokeColor = "#111111";
  strokeWidth = 3;
  strokeLinecap: "round" | "butt" | "square" = "round";
  fillRule: "nonzero" | "evenodd" = "evenodd";
  opacity = 1;
  recentColors: string[] = ["#111111", "#ffffff", "#4f46e5", "#e0533c", "#f3c6a5", "#10b981"];

  layers: PlaygroundLayer[] = [];
  activeLayerId = "";
  selectedShapeId: string | null = null;
  zoom = 0.85;
  panX = 0;
  panY = 0;
  viewMode: PlaygroundViewMode = "artwork";
  artStruct: ArtStructSpec | null = null;
  structureSvg = "";
  valueSvg = "";
  rawDefs = "";
  legacyCompositeUrl = "";

  saving = false;
  dirty = false;

  private undoStack: HistoryEntry[] = [];
  private redoStack: HistoryEntry[] = [];
  private listeners = new Set<() => void>();

  onChange(fn: () => void): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  private emit() {
    for (const fn of this.listeners) fn();
  }

  initBlank(kitId = "editorial-portrait") {
    const kit = VECTOR_CANVAS_KITS.find((k) => k.id === kitId) || VECTOR_CANVAS_KITS[0];
    this.id = null;
    this.name = "Untitled Vector";
    this.tags = ["Vector", "SVG"];
    this.kitId = kit.id;
    this.width = kit.width;
    this.height = kit.height;
    this.bg = kit.bg ?? "#ffffff";
    this.monochrome = false;
    this.viewMode = "artwork";
    this.artStruct = null;
    this.structureSvg = "";
    this.valueSvg = "";
    this.rawDefs = "";
    this.legacyCompositeUrl = "";
    this.selectedShapeId = null;
    this.undoStack = [];
    this.redoStack = [];
    this.dirty = false;

    const layer = this.makeVectorLayer("Vector Artwork");
    this.layers = [layer];
    this.activeLayerId = layer.id;
    this.pushHistory();
    this.fitView();
    this.emit();
  }

  private makeVectorLayer(name: string): PlaygroundLayer {
    return {
      id: nextId("vlayer"),
      name,
      type: "vector",
      visible: true,
      locked: false,
      opacity: 1,
      strokes: [],
    };
  }

  fitView(viewportW = 900, viewportH = 700) {
    const pad = 96;
    this.zoom = clamp(Math.min((viewportW - pad) / Math.max(1, this.width), (viewportH - pad) / Math.max(1, this.height)), 0.12, 4);
    this.panX = 0;
    this.panY = 0;
    this.emit();
  }

  focusNormalizedBounds(bounds: { x: number; y: number; w: number; h: number }, viewportW: number, viewportH: number) {
    if (!viewportW || !viewportH) return;
    const cx = (bounds.x + bounds.w * 0.5) * this.width;
    const cy = (bounds.y + bounds.h * 0.5) * this.height;
    const screenX = viewportW * 0.5 + this.panX + (cx - this.width * 0.5) * this.zoom;
    const screenY = viewportH * 0.5 + this.panY + (cy - this.height * 0.5) * this.zoom;
    const pad = 72;
    if (screenX >= pad && screenX <= viewportW - pad && screenY >= pad && screenY <= viewportH - pad) return;
    this.panX = -(cx - this.width * 0.5) * this.zoom;
    this.panY = -(cy - this.height * 0.5) * this.zoom;
    this.emit();
  }

  activeLayer(): PlaygroundLayer | undefined {
    return this.layers.find((l) => l.id === this.activeLayerId) || this.layers[this.layers.length - 1];
  }

  selectedShape(): { layer: PlaygroundLayer; shape: VectorStrokeItem } | null {
    if (!this.selectedShapeId) return null;
    for (const l of this.layers) {
      const s = l.strokes.find((item) => item.id === this.selectedShapeId);
      if (s) return { layer: l, shape: s };
    }
    return null;
  }

  setTool(tool: PlaygroundTool) {
    this.tool = tool;
    this.emit();
  }

  applyCanvasKit(kitId: string) {
    if (kitId === "custom") {
      this.kitId = "custom";
      this.emit();
      return;
    }
    const kit = VECTOR_CANVAS_KITS.find((k) => k.id === kitId);
    if (!kit) return;
    this.kitId = kit.id;
    this.width = kit.width;
    this.height = kit.height;
    if (kit.bg) this.bg = kit.bg;
    if (this.artStruct) {
      this.artStruct.frame.width = kit.width;
      this.artStruct.frame.height = kit.height;
      this.artStruct.frame.bg = this.bg;
      this.artStruct.frame.presetId = kit.id;
    }
    this.dirty = true;
    this.pushHistory();
    this.emit();
  }

  setDimensions(w: number, h: number) {
    const nw = clamp(Math.round(w), 64, 8192);
    const nh = clamp(Math.round(h), 64, 8192);
    if (nw === this.width && nh === this.height) return;
    this.width = nw;
    this.height = nh;
    const match = VECTOR_CANVAS_KITS.find((k) => k.width === nw && k.height === nh);
    this.kitId = match ? match.id : "custom";
    if (this.artStruct) {
      this.artStruct.frame.width = nw;
      this.artStruct.frame.height = nh;
    }
    this.dirty = true;
    this.pushHistory();
    this.emit();
  }

  swapDimensions() {
    this.setDimensions(this.height, this.width);
  }

  setBg(bg: string) {
    this.bg = bg;
    if (this.artStruct) {
      this.artStruct.frame.bg = bg;
    }
    this.dirty = true;
    this.pushHistory();
    this.emit();
  }

  setFillColor(val: string) {
    const clean = val === "none" ? "none" : (/^#[0-9a-f]{3,6}$/i.test(val.trim()) ? val.trim().toLowerCase() : this.fillColor);
    this.fillColor = clean;
    if (clean !== "none" && !this.recentColors.includes(clean)) {
      this.recentColors = [clean, ...this.recentColors].slice(0, 12);
    }
    const sel = this.selectedShape();
    if (sel) {
      sel.shape.fill = clean;
      sel.shape.origFill = clean;
      this.dirty = true;
      this.pushHistory();
    }
    this.emit();
  }

  setStrokeColor(val: string) {
    const clean = val === "none" ? "none" : (/^#[0-9a-f]{3,6}$/i.test(val.trim()) ? val.trim().toLowerCase() : this.strokeColor);
    this.strokeColor = clean;
    if (clean !== "none" && !this.recentColors.includes(clean)) {
      this.recentColors = [clean, ...this.recentColors].slice(0, 12);
    }
    const sel = this.selectedShape();
    if (sel) {
      sel.shape.stroke = clean;
      sel.shape.origStroke = clean;
      this.dirty = true;
      this.pushHistory();
    }
    this.emit();
  }

  setStrokeWidth(px: number) {
    this.strokeWidth = clamp(Math.round(px * 10) / 10, 0, 64);
    const sel = this.selectedShape();
    if (sel) {
      sel.shape.strokeWidth = this.strokeWidth;
      this.dirty = true;
      this.pushHistory();
    }
    this.emit();
  }

  setStrokeLinecap(cap: "round" | "butt" | "square") {
    this.strokeLinecap = cap;
    const sel = this.selectedShape();
    if (sel) {
      sel.shape.strokeLinecap = cap;
      this.dirty = true;
      this.pushHistory();
    }
    this.emit();
  }

  setFillRule(rule: "nonzero" | "evenodd") {
    this.fillRule = rule;
    const sel = this.selectedShape();
    if (sel) {
      sel.shape.fillRule = rule;
      this.dirty = true;
      this.pushHistory();
    }
    this.emit();
  }

  setOpacity(op: number) {
    this.opacity = clamp(op, 0.05, 1);
    const sel = this.selectedShape();
    if (sel) {
      sel.shape.opacity = this.opacity;
      this.dirty = true;
      this.pushHistory();
    }
    this.emit();
  }

  setMonochrome(mono: boolean) {
    this.monochrome = mono;
    for (const l of this.layers) {
      for (const s of l.strokes) {
        if (mono) {
          if (s.origFill === undefined) s.origFill = s.fill;
          if (s.origStroke === undefined) s.origStroke = s.stroke;
          s.fill = toMonoColor(s.origFill);
          s.stroke = toMonoColor(s.origStroke);
        } else {
          if (s.origFill !== undefined) s.fill = s.origFill;
          if (s.origStroke !== undefined) s.stroke = s.origStroke;
        }
      }
    }
    if (mono) {
      this.fillColor = this.fillColor === "none" ? "none" : toMonoColor(this.fillColor);
      this.strokeColor = this.strokeColor === "none" ? "none" : "#111111";
    }
    if (this.artStruct) {
      this.artStruct.medium.style = mono ? "editorial-ink" : "editorial-color";
    }
    this.dirty = true;
    this.pushHistory();
    this.emit();
  }

  addLayer(name?: string) {
    const layer = this.makeVectorLayer(name || `Layer ${this.layers.length + 1}`);
    const idx = this.layers.findIndex((l) => l.id === this.activeLayerId);
    this.layers.splice(idx >= 0 ? idx + 1 : this.layers.length, 0, layer);
    this.activeLayerId = layer.id;
    this.dirty = true;
    this.pushHistory();
    this.emit();
  }

  updateLayer(id: string, patch: Partial<Pick<PlaygroundLayer, "name" | "visible" | "locked" | "opacity">>) {
    const l = this.layers.find((x) => x.id === id);
    if (!l) return;
    Object.assign(l, patch);
    this.dirty = true;
    this.pushHistory();
    this.emit();
  }

  duplicateLayer(id: string) {
    const idx = this.layers.findIndex((l) => l.id === id);
    if (idx < 0) return;
    const src = this.layers[idx];
    const copy: PlaygroundLayer = {
      id: nextId("vlayer"),
      name: `${src.name} copy`,
      type: "vector",
      visible: src.visible,
      locked: false,
      opacity: src.opacity,
      strokes: src.strokes.map((s) => ({ ...s, id: nextId("path") })),
    };
    this.layers.splice(idx + 1, 0, copy);
    this.activeLayerId = copy.id;
    this.dirty = true;
    this.pushHistory();
    this.emit();
  }

  deleteLayer(id: string) {
    if (this.layers.length <= 1) return;
    const idx = this.layers.findIndex((l) => l.id === id);
    if (idx < 0) return;
    this.layers.splice(idx, 1);
    if (this.activeLayerId === id) {
      this.activeLayerId = this.layers[Math.max(0, idx - 1)].id;
    }
    if (this.selectedShapeId && !this.selectedShape()) {
      this.selectedShapeId = null;
    }
    this.dirty = true;
    this.pushHistory();
    this.emit();
  }

  addFreehandPath(pts: Array<{ x: number; y: number }>, closed = false) {
    if (pts.length < 2) return;
    const simplified = pts.length > 3 ? rdpSimplify(pts, 0.9) : pts;
    const segs = fitCurves(simplified, 2.2);
    let d = "";
    if (segs.length > 0) {
      const parts = [`M${numFmt(segs[0][0].x)} ${numFmt(segs[0][0].y)}`];
      for (const s of segs) {
        parts.push(`C${numFmt(s[1].x)} ${numFmt(s[1].y)} ${numFmt(s[2].x)} ${numFmt(s[2].y)} ${numFmt(s[3].x)} ${numFmt(s[3].y)}`);
      }
      if (closed) parts.push("Z");
      d = parts.join(" ");
    } else {
      d = simplified.map((p, i) => `${i === 0 ? "M" : "L"}${numFmt(p.x)} ${numFmt(p.y)}`).join(" ") + (closed ? " Z" : "");
    }
    this.addPathD(d, closed ? this.fillColor : "none", closed);
  }

  addPathD(d: string, fillOverride?: string, isClosed = true) {
    let layer = this.activeLayer();
    if (!layer || layer.locked) {
      layer = this.makeVectorLayer("Vector Artwork");
      this.layers.push(layer);
      this.activeLayerId = layer.id;
    }
    const rawFill = fillOverride !== undefined ? fillOverride : this.fillColor;
    const fill = this.monochrome ? toMonoColor(rawFill) : rawFill;
    const stroke = this.monochrome ? (this.strokeColor === "none" ? "none" : "#111111") : this.strokeColor;
    const shape: VectorStrokeItem = {
      id: nextId("path"),
      name: isClosed ? "Vector Shape" : "Ink Stroke",
      d,
      fill,
      fillRule: this.fillRule,
      stroke,
      strokeWidth: this.strokeWidth,
      strokeLinecap: this.strokeLinecap,
      opacity: this.opacity,
      origFill: rawFill,
      origStroke: this.strokeColor,
    };
    layer.strokes.push(shape);
    this.selectedShapeId = shape.id;
    this.dirty = true;
    this.pushHistory();
    this.emit();
  }

  translateShape(id: string, dx: number, dy: number, commit = false) {
    for (const l of this.layers) {
      const s = l.strokes.find((st) => st.id === id);
      if (s) {
        s.tx = Math.round(((s.tx ?? 0) + dx) * 100) / 100;
        s.ty = Math.round(((s.ty ?? 0) + dy) * 100) / 100;
        this.dirty = true;
        if (commit) this.pushHistory();
        this.emit();
        return;
      }
    }
  }

  deleteShape(id: string) {
    for (const l of this.layers) {
      const idx = l.strokes.findIndex((s) => s.id === id);
      if (idx >= 0) {
        l.strokes.splice(idx, 1);
        if (this.selectedShapeId === id) this.selectedShapeId = null;
        this.dirty = true;
        this.pushHistory();
        this.emit();
        return;
      }
    }
  }

  duplicateShape(id: string) {
    for (const l of this.layers) {
      const idx = l.strokes.findIndex((s) => s.id === id);
      if (idx >= 0) {
        const src = l.strokes[idx];
        const copy: VectorStrokeItem = {
          ...src,
          id: nextId("path"),
          name: `${src.name || "Shape"} copy`,
          tx: (src.tx ?? 0) + 16,
          ty: (src.ty ?? 0) + 16,
        };
        l.strokes.splice(idx + 1, 0, copy);
        this.selectedShapeId = copy.id;
        this.dirty = true;
        this.pushHistory();
        this.emit();
        return;
      }
    }
  }

  moveShapeOrder(id: string, dir: "front" | "back") {
    for (const l of this.layers) {
      const idx = l.strokes.findIndex((s) => s.id === id);
      if (idx >= 0) {
        const [item] = l.strokes.splice(idx, 1);
        if (dir === "front") l.strokes.push(item);
        else l.strokes.unshift(item);
        this.dirty = true;
        this.pushHistory();
        this.emit();
        return;
      }
    }
  }

  selectShape(id: string | null) {
    this.selectedShapeId = id;
    const found = this.selectedShape();
    if (found) {
      this.activeLayerId = found.layer.id;
      if (found.shape.fill) this.fillColor = found.shape.fill;
      if (found.shape.stroke) this.strokeColor = found.shape.stroke;
      this.strokeWidth = found.shape.strokeWidth ?? 0;
      if (found.shape.fillRule) this.fillRule = found.shape.fillRule;
      if (found.shape.strokeLinecap) this.strokeLinecap = found.shape.strokeLinecap;
      this.opacity = found.shape.opacity ?? 1;
    }
    this.emit();
  }

  pickStyleFromShape(id: string) {
    const found = this.layers.flatMap((l) => l.strokes).find((s) => s.id === id);
    if (!found) return;
    if (found.fill) this.fillColor = found.fill;
    if (found.stroke) this.strokeColor = found.stroke;
    this.strokeWidth = found.strokeWidth ?? 0;
    this.emit();
  }

  screenToCanvas(clientX: number, clientY: number, hostRect: DOMRect) {
    const cx = hostRect.left + hostRect.width * 0.5 + this.panX;
    const cy = hostRect.top + hostRect.height * 0.5 + this.panY;
    return {
      x: (clientX - cx) / this.zoom + this.width * 0.5,
      y: (clientY - cy) / this.zoom + this.height * 0.5,
    };
  }

  exportSvgMarkup(): string {
    const parts: string[] = [
      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${this.width} ${this.height}" width="${this.width}" height="${this.height}">`,
    ];
    if (this.rawDefs) {
      parts.push(this.rawDefs);
    }
    if (this.bg && this.bg !== "transparent") {
      parts.push(`<rect width="${this.width}" height="${this.height}" fill="${escAttr(this.bg)}"/>`);
    }
    for (const l of this.layers) {
      if (!l.visible) continue;
      const gOpen = l.opacity < 0.999 ? `<g opacity="${numFmt(l.opacity)}">` : "";
      const gClose = l.opacity < 0.999 ? `</g>` : "";
      if (gOpen) parts.push(gOpen);
      for (const s of l.strokes) {
        if (!s.d) continue;
        const attrs = [`d="${escAttr(s.d)}"`, `fill="${escAttr(s.fill || "none")}"`];
        if (s.fillRule === "evenodd") attrs.push(`fill-rule="evenodd"`);
        if (s.stroke && s.stroke !== "none" && s.strokeWidth > 0) {
          attrs.push(`stroke="${escAttr(s.stroke)}"`, `stroke-width="${numFmt(s.strokeWidth)}"`);
          attrs.push(`stroke-linecap="${s.strokeLinecap || "round"}"`, `stroke-linejoin="round"`);
        }
        if ((s.opacity ?? 1) < 0.999) attrs.push(`opacity="${numFmt(s.opacity)}"`);
        if (s.tx || s.ty) attrs.push(`transform="translate(${numFmt(s.tx ?? 0)} ${numFmt(s.ty ?? 0)})"`);
        parts.push(`<path ${attrs.join(" ")}/>`);
      }
      if (gClose) parts.push(gClose);
    }
    parts.push(`</svg>`);
    return parts.join("");
  }

  pushHistory() {
    this.undoStack.push({
      width: this.width,
      height: this.height,
      kitId: this.kitId,
      bg: this.bg,
      monochrome: this.monochrome,
      layers: cloneLayers(this.layers),
      activeLayerId: this.activeLayerId,
      selectedShapeId: this.selectedShapeId,
    });
    if (this.undoStack.length > 40) this.undoStack.shift();
    this.redoStack = [];
    this.emit();
  }

  undo() {
    if (this.undoStack.length <= 1) return;
    const cur = this.undoStack.pop()!;
    this.redoStack.push(cur);
    this.restoreHistory(this.undoStack[this.undoStack.length - 1]);
  }

  redo() {
    if (!this.redoStack.length) return;
    const next = this.redoStack.pop()!;
    this.undoStack.push(next);
    this.restoreHistory(next);
  }

  private restoreHistory(h: HistoryEntry) {
    this.width = h.width;
    this.height = h.height;
    this.kitId = h.kitId;
    this.bg = h.bg;
    this.monochrome = h.monochrome;
    this.layers = cloneLayers(h.layers);
    this.activeLayerId = h.activeLayerId;
    this.selectedShapeId = h.selectedShapeId;
    this.dirty = true;
    this.emit();
  }

  async saveToStore(): Promise<{ id: string; name: string } | null> {
    if (this.saving) return null;
    this.saving = true;
    this.emit();
    try {
      const svgMarkup = this.exportSvgMarkup();
      const layerPayload = this.layers.map((l) => {
        const inner = l.strokes
          .map((s) => {
            const tr = s.tx || s.ty ? ` transform="translate(${numFmt(s.tx ?? 0)} ${numFmt(s.ty ?? 0)})"` : "";
            const fr = s.fillRule === "evenodd" ? ` fill-rule="evenodd"` : "";
            const st = s.stroke && s.stroke !== "none" && s.strokeWidth > 0 ? ` stroke="${escAttr(s.stroke)}" stroke-width="${numFmt(s.strokeWidth)}" stroke-linecap="${s.strokeLinecap || "round"}" stroke-linejoin="round"` : "";
            return `<path d="${escAttr(s.d)}" fill="${escAttr(s.fill || "none")}"${fr}${st} opacity="${numFmt(s.opacity ?? 1)}"${tr}/>`;
          })
          .join("");
        return {
          id: l.id,
          name: l.name,
          type: "vector",
          visible: l.visible,
          locked: l.locked,
          alphaLock: false,
          clipBelow: false,
          opacity: l.opacity,
          blendMode: "source-over",
          svgMarkup: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${this.width} ${this.height}">${inner}</svg>`,
        };
      });

      const data = await api("POST", "/api/illustrations", {
        id: this.id || undefined,
        name: this.name || "Untitled Vector",
        tags: this.tags,
        kind: "vector",
        width: this.width,
        height: this.height,
        svgMarkup,
        layers: layerPayload,
        artStruct: this.artStruct ?? undefined,
      }) as { id: string; name: string } | null;

      if (data) {
        this.id = data.id;
        this.name = data.name;
        this.dirty = false;
      }
      return data;
    } finally {
      this.saving = false;
      this.emit();
    }
  }

  async loadFromStore(id: string, opts?: { preserveViewMode?: boolean; preserveViewport?: boolean }): Promise<boolean> {
    const item = await api("GET", `/api/illustrations/${encodeURIComponent(id)}`) as {
      id: string;
      name: string;
      kind?: string;
      tags?: string[];
      width: number;
      height: number;
      svgMarkup?: string;
      compositeUrl?: string;
      artStruct?: ArtStructSpec;
      layers?: Array<{
        id: string;
        name: string;
        type: "paint" | "vector" | "reference";
        visible: boolean;
        locked: boolean;
        opacity: number;
        svgMarkup?: string;
      }>;
    } | null;
    if (!item) return false;

    const prevMode = this.viewMode;
    this.id = item.id;
    this.name = item.name;
    this.tags = item.tags || ["Vector", "SVG"];
    this.width = item.width || 600;
    this.height = item.height || 800;
    const kitMatch = VECTOR_CANVAS_KITS.find((k) => k.width === this.width && k.height === this.height);
    this.kitId = kitMatch ? kitMatch.id : "custom";
    this.artStruct = item.artStruct || null;
    this.bg = item.artStruct?.frame.bg || "transparent";
    this.monochrome = item.artStruct?.medium.style === "editorial-ink";
    this.structureSvg = "";
    this.valueSvg = "";
    this.rawDefs = "";
    this.legacyCompositeUrl = "";
    this.selectedShapeId = null;
    this.viewMode = opts?.preserveViewMode && this.artStruct ? prevMode : "artwork";
    this.undoStack = [];
    this.redoStack = [];
    this.dirty = false;

    const loadedLayers: PlaygroundLayer[] = [];
    for (const l of item.layers || []) {
      if (l.type === "vector" && l.svgMarkup) {
        const parsed = parseSvgElements(l.svgMarkup, this.width, this.height);
        if (parsed.bg) this.bg = parsed.bg;
        if (parsed.defs) this.rawDefs += parsed.defs;
        loadedLayers.push({
          id: l.id,
          name: l.name || "Vector Layer",
          type: "vector",
          visible: l.visible,
          locked: l.locked,
          opacity: l.opacity ?? 1,
          strokes: parsed.shapes,
        });
      }
    }

    if (loadedLayers.length === 0 && item.svgMarkup?.trim()) {
      const parsed = parseSvgElements(item.svgMarkup, this.width, this.height);
      if (parsed.bg) this.bg = parsed.bg;
      if (parsed.defs) this.rawDefs = parsed.defs;
      const layer = this.makeVectorLayer(this.monochrome ? "Ink Linework" : "Vector Artwork");
      layer.strokes = parsed.shapes;
      loadedLayers.push(layer);
    } else if (loadedLayers.length === 0 && this.artStruct) {
      // Fallback: compile vector SVG directly from backend artStruct spec
      const prev = await api("GET", `/api/illustrations/${encodeURIComponent(this.id)}/art-struct/preview?mode=artwork`) as { svg?: string } | null;
      const layer = this.makeVectorLayer("Vector Artwork");
      if (prev?.svg) {
        const parsed = parseSvgElements(prev.svg, this.width, this.height);
        if (parsed.bg) this.bg = parsed.bg;
        if (parsed.defs) this.rawDefs = parsed.defs;
        layer.strokes = parsed.shapes;
      }
      loadedLayers.push(layer);
    } else if (loadedLayers.length === 0) {
      loadedLayers.push(this.makeVectorLayer("Vector Artwork"));
      if (item.compositeUrl) {
        this.legacyCompositeUrl = item.compositeUrl;
      }
    }

    this.layers = loadedLayers;
    this.activeLayerId = loadedLayers[loadedLayers.length - 1].id;
    if (this.artStruct && this.id) {
      void this.refreshArtStructPreviews();
    }
    this.pushHistory();
    if (!opts?.preserveViewport) {
      this.fitView();
    }
    this.emit();
    return true;
  }

  async refreshArtStructPreviews() {
    if (!this.id || !this.artStruct) return;
    const [structRes, valRes] = await Promise.all([
      api("GET", `/api/illustrations/${encodeURIComponent(this.id)}/art-struct/preview?mode=structure`) as Promise<{ svg?: string } | null>,
      api("GET", `/api/illustrations/${encodeURIComponent(this.id)}/art-struct/preview?mode=value`) as Promise<{ svg?: string } | null>,
    ]);
    if (structRes?.svg) this.structureSvg = structRes.svg;
    if (valRes?.svg) this.valueSvg = valRes.svg;
    this.emit();
  }

  setViewMode(mode: PlaygroundViewMode) {
    this.viewMode = mode;
    if (mode !== "artwork" && this.id && this.artStruct && (!this.structureSvg || !this.valueSvg)) {
      void this.refreshArtStructPreviews();
    }
    this.emit();
  }

  async compileArtStruct(recordHistory = true) {
    if (!this.artStruct || !this.id) return;
    const prev = await api("GET", `/api/illustrations/${encodeURIComponent(this.id)}/art-struct/preview?mode=artwork`) as { svg?: string } | null;
    void this.refreshArtStructPreviews();
    if (prev?.svg) {
      const parsed = parseSvgElements(prev.svg, this.width, this.height);
      if (parsed.bg) this.bg = parsed.bg;
      this.rawDefs = parsed.defs;
      const layer = this.makeVectorLayer("Compiled Vector");
      layer.strokes = parsed.shapes;
      this.layers = [layer];
      this.activeLayerId = layer.id;
      this.dirty = true;
      if (recordHistory) this.pushHistory();
      this.emit();
    }
  }

  moveArtStructNode(nodeId: string, xNorm: number, yNorm: number, commit = false) {
    if (!this.artStruct) return;
    const all = [...(this.artStruct.layout.groups || []), ...(this.artStruct.layout.actors || [])];
    const target = all.find((n) => n.id === nodeId);
    if (!target) return;
    const nextX = clamp(xNorm, 0, Math.max(0, 1 - target.bounds.w));
    const nextY = clamp(yNorm, 0, Math.max(0, 1 - target.bounds.h));
    const dx = nextX - target.bounds.x;
    const dy = nextY - target.bounds.y;
    target.bounds = { ...target.bounds, x: nextX, y: nextY };
    if (target.landmarks) {
      for (const k of Object.keys(target.landmarks)) {
        target.landmarks[k] = {
          x: clamp(target.landmarks[k].x + dx, 0, 1),
          y: clamp(target.landmarks[k].y + dy, 0, 1),
        };
      }
    }
    this.dirty = true;
    this.emit();
    if (commit && this.id) {
      void api("POST", `/api/illustrations/${encodeURIComponent(this.id)}/art-struct`, {
        spec: this.artStruct,
        strict: false,
        compile: true,
      }).then(() => this.refreshArtStructPreviews());
    }
  }

  moveArtStructLight(azimuthDeg: number, commit = false) {
    if (!this.artStruct?.light.sources.length) return;
    const key = this.artStruct.light.sources.find((s) => s.kind === "key") || this.artStruct.light.sources[0];
    key.azimuthDeg = Math.round(azimuthDeg);
    this.dirty = true;
    this.emit();
    if (commit && this.id) {
      void api("POST", `/api/illustrations/${encodeURIComponent(this.id)}/art-struct/patch`, {
        ops: [{ op: "replace", path: `/light/sources[@id='${key.id}']/azimuthDeg`, value: key.azimuthDeg }],
        strict: false,
      }).then(() => this.refreshArtStructPreviews());
    }
  }

  generateDefaultArtStruct(presetId?: string) {
    this.artStruct = defaultArtStructForPreset(presetId || this.kitId || "editorial-color", this.width, this.height, this.name);
    this.dirty = true;
    this.emit();
  }

  snapshot(): PlaygroundSnapshot {
    return {
      id: this.id,
      name: this.name,
      tags: [...this.tags],
      kitId: this.kitId,
      width: this.width,
      height: this.height,
      bg: this.bg,
      monochrome: this.monochrome,
      tool: this.tool,
      fillColor: this.fillColor,
      strokeColor: this.strokeColor,
      strokeWidth: this.strokeWidth,
      strokeLinecap: this.strokeLinecap,
      fillRule: this.fillRule,
      opacity: this.opacity,
      recentColors: [...this.recentColors],
      layers: cloneLayers(this.layers),
      activeLayerId: this.activeLayerId,
      selectedShapeId: this.selectedShapeId,
      zoom: this.zoom,
      panX: this.panX,
      panY: this.panY,
      canUndo: this.undoStack.length > 1,
      canRedo: this.redoStack.length > 0,
      saving: this.saving,
      dirty: this.dirty,
      viewMode: this.viewMode,
      artStruct: this.artStruct,
      structureSvg: this.structureSvg,
      valueSvg: this.valueSvg,
      rawDefs: this.rawDefs,
      legacyCompositeUrl: this.legacyCompositeUrl,
    };
  }
}

export const playground = new PlaygroundEngine();

function parseSvgElements(svgMarkup: string, canvasW: number, canvasH: number): { bg: string; defs: string; shapes: VectorStrokeItem[] } {
  const doc = new DOMParser().parseFromString(svgMarkup, "image/svg+xml");
  const svgEl = doc.documentElement;
  let defs = "";
  const defsEl = svgEl.querySelector("defs");
  if (defsEl && defsEl.children.length > 0) {
    defs = defsEl.outerHTML;
  }
  let bg = "";
  const shapes: VectorStrokeItem[] = [];

  const inheritAttr = (el: Element, name: string, fallback: string): string => {
    let cur: Element | null = el;
    while (cur && cur !== svgEl.parentElement) {
      const val = cur.getAttribute(name);
      if (val !== null && val !== "") return val;
      cur = cur.parentElement;
    }
    return fallback;
  };

  let idx = 0;
  const elements = svgEl.querySelectorAll("path, rect, circle, ellipse, polygon, polyline, line");
  elements.forEach((el) => {
    const tag = el.tagName.toLowerCase();
    const fill = inheritAttr(el, "fill", "#111111");
    const stroke = inheritAttr(el, "stroke", "none");
    const strokeWidth = Number(inheritAttr(el, "stroke-width", stroke !== "none" ? "2" : "0")) || 0;
    const fillRule = inheritAttr(el, "fill-rule", "nonzero") === "evenodd" ? "evenodd" : "nonzero";
    const capRaw = inheritAttr(el, "stroke-linecap", "round");
    const strokeLinecap = capRaw === "butt" || capRaw === "square" ? capRaw : "round";
    const opacity = Number(inheritAttr(el, "opacity", "1"));
    const op = Number.isFinite(opacity) ? clamp(opacity, 0, 1) : 1;

    let d = "";
    if (tag === "path") {
      d = el.getAttribute("d") || "";
    } else if (tag === "rect") {
      const x = Number(el.getAttribute("x") || "0");
      const y = Number(el.getAttribute("y") || "0");
      const w = Number(el.getAttribute("width") || "0");
      const h = Number(el.getAttribute("height") || "0");
      // Detect full-bleed background sheet rect and lift it cleanly to editable canvas bg.
      if (
        shapes.length === 0 &&
        !bg &&
        Math.abs(x) < 1 &&
        Math.abs(y) < 1 &&
        Math.abs(w - canvasW) < 2 &&
        Math.abs(h - canvasH) < 2 &&
        stroke === "none" &&
        fill &&
        fill !== "none" &&
        !fill.startsWith("url(")
      ) {
        bg = fill;
        return;
      }
      if (w > 0 && h > 0) {
        d = `M${numFmt(x)} ${numFmt(y)} H${numFmt(x + w)} V${numFmt(y + h)} H${numFmt(x)} Z`;
      }
    } else if (tag === "circle") {
      const cx = Number(el.getAttribute("cx") || "0");
      const cy = Number(el.getAttribute("cy") || "0");
      const r = Number(el.getAttribute("r") || "0");
      if (r > 0) d = ellipsePathD(cx, cy, r, r);
    } else if (tag === "ellipse") {
      const cx = Number(el.getAttribute("cx") || "0");
      const cy = Number(el.getAttribute("cy") || "0");
      const rx = Number(el.getAttribute("rx") || "0");
      const ry = Number(el.getAttribute("ry") || "0");
      if (rx > 0 && ry > 0) d = ellipsePathD(cx, cy, rx, ry);
    } else if (tag === "polygon" || tag === "polyline") {
      const rawPts = (el.getAttribute("points") || "").trim().split(/[\s,]+/).map(Number).filter(Number.isFinite);
      const segs: string[] = [];
      for (let i = 0; i + 1 < rawPts.length; i += 2) {
        segs.push(`${i === 0 ? "M" : "L"}${numFmt(rawPts[i])} ${numFmt(rawPts[i + 1])}`);
      }
      if (segs.length >= 2) d = segs.join(" ") + (tag === "polygon" ? " Z" : "");
    } else if (tag === "line") {
      const x1 = Number(el.getAttribute("x1") || "0");
      const y1 = Number(el.getAttribute("y1") || "0");
      const x2 = Number(el.getAttribute("x2") || "0");
      const y2 = Number(el.getAttribute("y2") || "0");
      d = `M${numFmt(x1)} ${numFmt(y1)} L${numFmt(x2)} ${numFmt(y2)}`;
    }
    if (!d) return;
    idx++;
    shapes.push({
      id: nextId(`p${idx}`),
      name: el.getAttribute("data-name") || el.getAttribute("id") || `Path ${idx}`,
      d,
      fill,
      fillRule,
      stroke,
      strokeWidth,
      strokeLinecap,
      opacity: op,
      origFill: fill,
      origStroke: stroke,
    });
  });

  return { bg, defs, shapes };
}

export function ellipsePathD(cx: number, cy: number, rx: number, ry: number): string {
  return `M${numFmt(cx - rx)} ${numFmt(cy)} A${numFmt(rx)} ${numFmt(ry)} 0 1 0 ${numFmt(cx + rx)} ${numFmt(cy)} A${numFmt(rx)} ${numFmt(ry)} 0 1 0 ${numFmt(cx - rx)} ${numFmt(cy)} Z`;
}
