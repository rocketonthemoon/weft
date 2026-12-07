// Dedicated painting & illustration studio engine for Weft Illustrations Playground.
import { api } from "../editor/core.ts";
import { simplifyPencilStroke } from "../editor/vector/simplify.ts";
import { buildVariableWidthSubpath, type StrokeSample } from "../editor/vector/variable-stroke.ts";
import { fitSubpathsToBox, serializePath } from "../editor/vector/path-codec.ts";
import {
  brushConfigForPass,
  buildBrushPlanClient,
  defaultArtStructForPreset,
  expandPassToDabs,
} from "./artstruct.ts";
import { clamp, hexToRgb, interpolateDabs, rgbToHex } from "./brushes.ts";
import { applySmudgeDab, stampDab } from "./canvas-brushes.ts";
import {
  BRUSH_PRESETS,
  type ArtStructBrushPass,
  type ArtStructSpec,
  type BlendMode,
  type BrushConfig,
  type BrushPresetId,
  type CanvasPreset,
  type PaintSample,
  type PlaygroundLayer as PlaygroundLayerBase,
  type PlaygroundTool,
  type PlaygroundViewMode,
  type VectorStrokeItem,
} from "./types.ts";

export type PlaygroundLayer = PlaygroundLayerBase & {
  canvas?: HTMLCanvasElement;
};

type HistoryEntry = {
  layers: Array<{
    id: string;
    name: string;
    type: PlaygroundLayer["type"];
    visible: boolean;
    locked: boolean;
    alphaLock: boolean;
    clipBelow: boolean;
    opacity: number;
    blendMode: BlendMode;
    imageData?: ImageData;
    strokes: VectorStrokeItem[];
  }>;
  activeLayerId: string;
};

export type PlaygroundSnapshot = {
  id: string | null;
  name: string;
  tags: string[];
  width: number;
  height: number;
  tool: PlaygroundTool;
  color: string;
  secondaryColor: string;
  recentColors: string[];
  brush: BrushConfig;
  layers: PlaygroundLayer[];
  activeLayerId: string;
  zoom: number;
  panX: number;
  panY: number;
  rotationDeg: number;
  mirrorFlip: boolean;
  grayscaleCheck: boolean;
  grain: "linen" | "paper" | "none";
  hasLasso: boolean;
  lassoPoints: Array<{ x: number; y: number }>;
  canUndo: boolean;
  canRedo: boolean;
  saving: boolean;
  dirty: boolean;
  refImageUrl: string;
  refOpacity: number;
  refGrayscale: boolean;
  viewMode: PlaygroundViewMode;
  artStruct: ArtStructSpec | null;
  structureSvg: string;
  valueSvg: string;
};

let uidSeq = 1;
const nextId = (prefix = "pl") => `${prefix}-${Date.now().toString(36)}-${uidSeq++}`;

function makeCanvas(w: number, h: number): HTMLCanvasElement {
  const c = document.createElement("canvas");
  c.width = w;
  c.height = h;
  return c;
}

export class PlaygroundEngine {
  id: string | null = null;
  name = "Untitled Artwork";
  tags: string[] = ["Illustration"];
  width = 1200;
  height = 1600;
  tool: PlaygroundTool = "brush";
  color = "#b2875e";
  secondaryColor = "#2c2118";
  recentColors: string[] = ["#ebd0af", "#b2875e", "#782b20", "#473323", "#31423a", "#14100d"];
  brush: BrushConfig = {
    preset: "sfumato",
    size: 48,
    flow: 0.16,
    opacity: 0.85,
    hardness: 0.06,
    spacing: 0.08,
    smudgeStrength: 0.68,
    grain: 0.06,
    pressureSize: true,
    pressureFlow: true,
    taperMouse: true,
  };

  layers: PlaygroundLayer[] = [];
  activeLayerId = "";
  zoom = 0.55;
  panX = 0;
  panY = 0;
  rotationDeg = 0;
  mirrorFlip = false;
  grayscaleCheck = false;
  grain: "linen" | "paper" | "none" = "linen";

  lassoPoints: Array<{ x: number; y: number }> = [];
  refImageUrl = "";
  refOpacity = 0.35;
  refGrayscale = false;
  saving = false;
  dirty = false;
  viewMode: PlaygroundViewMode = "artwork";
  artStruct: ArtStructSpec | null = null;
  structureSvg = "";
  valueSvg = "";

  private undoStack: HistoryEntry[] = [];
  private redoStack: HistoryEntry[] = [];
  private displayCanvas: HTMLCanvasElement | null = null;
  private strokeCanvas: HTMLCanvasElement = makeCanvas(1, 1);
  private clipScratch: HTMLCanvasElement = makeCanvas(1, 1);
  private smudgeScratch: HTMLCanvasElement = makeCanvas(32, 32);
  private strokeActive = false;
  private listeners = new Set<() => void>();

  onChange(fn: () => void): () => void {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  }

  private emit() {
    for (const fn of this.listeners) fn();
  }

  attachDisplayCanvas(canvas: HTMLCanvasElement | null) {
    this.displayCanvas = canvas;
    if (canvas) {
      canvas.width = this.width;
      canvas.height = this.height;
      this.composite();
    }
  }

  initPreset(preset: CanvasPreset) {
    this.id = null;
    this.name = preset.id === "mona-lisa" ? "Portrait Study" : "Untitled Artwork";
    this.tags = preset.id === "mona-lisa" ? ["Portrait", "Oil"] : ["Illustration"];
    this.width = preset.width;
    this.height = preset.height;
    this.grain = preset.grain;
    this.rotationDeg = 0;
    this.mirrorFlip = false;
    this.grayscaleCheck = false;
    this.lassoPoints = [];
    this.undoStack = [];
    this.redoStack = [];
    this.dirty = false;
    this.viewMode = "artwork";
    this.artStruct = preset.id === "layer-paint" ? null : defaultArtStructForPreset(preset.id, preset.width, preset.height, this.name);
    this.structureSvg = "";
    this.valueSvg = "";

    const bgLayer = this.makePaintLayer("Canvas Ground");
    if (preset.bg && preset.bg !== "transparent") {
      const ctx = bgLayer.canvas!.getContext("2d");
      if (ctx) {
        if (preset.id === "mona-lisa") {
          const g = ctx.createRadialGradient(this.width * 0.5, this.height * 0.36, this.width * 0.08, this.width * 0.5, this.height * 0.5, this.height * 0.72);
          g.addColorStop(0, "#4c4131");
          g.addColorStop(0.55, "#2f2a22");
          g.addColorStop(1, "#161310");
          ctx.fillStyle = g;
        } else {
          ctx.fillStyle = preset.bg;
        }
        ctx.fillRect(0, 0, this.width, this.height);
      }
    }
    const sketchLayer = this.makePaintLayer("Underdrawing");
    sketchLayer.opacity = 0.85;
    const paintLayer = this.makePaintLayer("Oil Paint");
    this.layers = [bgLayer, sketchLayer, paintLayer];
    this.activeLayerId = paintLayer.id;
    this.syncAuxCanvases();
    this.pushHistory();
    this.fitView();
    this.emit();
  }

  private syncAuxCanvases() {
    this.strokeCanvas.width = this.width;
    this.strokeCanvas.height = this.height;
    this.clipScratch.width = this.width;
    this.clipScratch.height = this.height;
    if (this.displayCanvas) {
      this.displayCanvas.width = this.width;
      this.displayCanvas.height = this.height;
    }
  }

  fitView(viewportW = 900, viewportH = 700) {
    const pad = 90;
    this.zoom = clamp(Math.min((viewportW - pad) / this.width, (viewportH - pad) / this.height), 0.12, 2);
    this.panX = 0;
    this.panY = 0;
    this.rotationDeg = 0;
    this.emit();
  }

  private makePaintLayer(name: string): PlaygroundLayer {
    return {
      id: nextId("paint"),
      name,
      type: "paint",
      visible: true,
      locked: false,
      alphaLock: false,
      clipBelow: false,
      opacity: 1,
      blendMode: "source-over",
      canvas: makeCanvas(this.width, this.height),
      strokes: [],
    };
  }

  private makeVectorLayer(name: string): PlaygroundLayer {
    return {
      id: nextId("vec"),
      name,
      type: "vector",
      visible: true,
      locked: false,
      alphaLock: false,
      clipBelow: false,
      opacity: 1,
      blendMode: "source-over",
      strokes: [],
    };
  }

  activeLayer(): PlaygroundLayer | undefined {
    return this.layers.find((l) => l.id === this.activeLayerId) || this.layers[this.layers.length - 1];
  }

  setTool(tool: PlaygroundTool) {
    this.tool = tool;
    if (tool === "smudge" && this.brush.preset !== "smudge") {
      this.selectPreset("smudge", false);
    } else if (tool === "eraser" && this.brush.preset !== "eraser") {
      this.selectPreset("eraser", false);
    } else if (tool === "brush" && (this.brush.preset === "smudge" || this.brush.preset === "eraser")) {
      this.selectPreset("sfumato", false);
    }
    this.emit();
  }

  selectPreset(id: BrushPresetId, switchTool = true) {
    const found = BRUSH_PRESETS.find((p) => p.id === id);
    if (!found) return;
    this.brush = { ...this.brush, ...found.defaults, preset: id };
    if (switchTool) this.tool = found.tool;
    this.emit();
  }

  setColor(hex: string) {
    const normalized = /^#[0-9a-f]{6}$/i.test(hex.trim()) ? hex.trim().toLowerCase() : this.color;
    this.color = normalized;
    if (!this.recentColors.includes(normalized)) {
      this.recentColors = [normalized, ...this.recentColors].slice(0, 12);
    }
    this.emit();
  }

  swapColors() {
    const tmp = this.color;
    this.color = this.secondaryColor;
    this.secondaryColor = tmp;
    this.emit();
  }

  addLayer(type: "paint" | "vector" = "paint") {
    const count = this.layers.length + 1;
    const layer = type === "vector" ? this.makeVectorLayer(`Vector ${count}`) : this.makePaintLayer(`Paint ${count}`);
    const idx = this.layers.findIndex((l) => l.id === this.activeLayerId);
    const at = idx >= 0 ? idx + 1 : this.layers.length;
    this.layers.splice(at, 0, layer);
    this.activeLayerId = layer.id;
    this.dirty = true;
    this.pushHistory();
    this.composite();
    this.emit();
  }

  deleteLayer(id: string) {
    if (this.layers.length <= 1) return;
    const idx = this.layers.findIndex((l) => l.id === id);
    if (idx < 0) return;
    this.layers.splice(idx, 1);
    if (this.activeLayerId === id) {
      this.activeLayerId = this.layers[Math.min(idx, this.layers.length - 1)].id;
    }
    this.dirty = true;
    this.pushHistory();
    this.composite();
    this.emit();
  }

  duplicateLayer(id: string) {
    const idx = this.layers.findIndex((l) => l.id === id);
    if (idx < 0) return;
    const src = this.layers[idx];
    const copy: PlaygroundLayer = {
      ...src,
      id: nextId(src.type === "vector" ? "vec" : "paint"),
      name: `${src.name} copy`,
      strokes: src.strokes.map((s) => ({ ...s, id: nextId("st") })),
      canvas: src.canvas ? makeCanvas(this.width, this.height) : undefined,
    };
    if (src.canvas && copy.canvas) {
      copy.canvas.getContext("2d")?.drawImage(src.canvas, 0, 0);
    }
    this.layers.splice(idx + 1, 0, copy);
    this.activeLayerId = copy.id;
    this.dirty = true;
    this.pushHistory();
    this.composite();
    this.emit();
  }

  moveLayer(id: string, delta: -1 | 1) {
    const idx = this.layers.findIndex((l) => l.id === id);
    const next = idx + delta;
    if (idx < 0 || next < 0 || next >= this.layers.length) return;
    const [item] = this.layers.splice(idx, 1);
    this.layers.splice(next, 0, item);
    this.dirty = true;
    this.pushHistory();
    this.composite();
    this.emit();
  }

  mergeDown(id: string) {
    const idx = this.layers.findIndex((l) => l.id === id);
    if (idx <= 0) return;
    const top = this.layers[idx];
    const below = this.layers[idx - 1];
    if (!below.canvas) {
      below.canvas = makeCanvas(this.width, this.height);
      below.type = "paint";
    }
    const ctx = below.canvas.getContext("2d");
    if (ctx) {
      ctx.save();
      ctx.globalAlpha = clamp(top.opacity, 0, 1);
      ctx.globalCompositeOperation = top.blendMode;
      if (top.type === "vector") {
        this.drawVectorStrokes(ctx, top.strokes);
      } else if (top.canvas) {
        ctx.drawImage(top.canvas, 0, 0);
      }
      ctx.restore();
    }
    this.layers.splice(idx, 1);
    this.activeLayerId = below.id;
    this.dirty = true;
    this.pushHistory();
    this.composite();
    this.emit();
  }

  updateLayer(id: string, patch: Partial<Pick<PlaygroundLayer, "name" | "visible" | "locked" | "alphaLock" | "clipBelow" | "opacity" | "blendMode">>) {
    const l = this.layers.find((x) => x.id === id);
    if (!l) return;
    Object.assign(l, patch);
    this.dirty = true;
    this.composite();
    this.emit();
  }

  clearActiveLayer() {
    const l = this.activeLayer();
    if (!l || l.locked) return;
    if (l.canvas) {
      const ctx = l.canvas.getContext("2d");
      if (ctx) {
        ctx.save();
        if (this.lassoPoints.length >= 3) {
          this.applyLassoClip(ctx);
        }
        ctx.clearRect(0, 0, this.width, this.height);
        ctx.restore();
      }
    }
    l.strokes = [];
    this.dirty = true;
    this.pushHistory();
    this.composite();
    this.emit();
  }

  /** Applies Gaussian blur (sfumato soften) or brightness/contrast/warmth to the active paint layer. */
  applyLayerFilter(opts: { blurPx?: number; brightness?: number; contrast?: number; saturate?: number }) {
    const l = this.activeLayer();
    if (!l || l.locked) return;
    if (l.type === "vector") {
      // Rasterize vector strokes first if user runs a pixel filter.
      l.canvas = makeCanvas(this.width, this.height);
      const vctx = l.canvas.getContext("2d");
      if (vctx) this.drawVectorStrokes(vctx, l.strokes);
      l.strokes = [];
      l.type = "paint";
    }
    if (!l.canvas) return;
    const tmp = makeCanvas(this.width, this.height);
    const tctx = tmp.getContext("2d");
    const lctx = l.canvas.getContext("2d");
    if (!tctx || !lctx) return;
    tctx.drawImage(l.canvas, 0, 0);

    const filters: string[] = [];
    if (opts.blurPx && opts.blurPx > 0) filters.push(`blur(${opts.blurPx}px)`);
    if (opts.brightness != null && opts.brightness !== 100) filters.push(`brightness(${opts.brightness}%)`);
    if (opts.contrast != null && opts.contrast !== 100) filters.push(`contrast(${opts.contrast}%)`);
    if (opts.saturate != null && opts.saturate !== 100) filters.push(`saturate(${opts.saturate}%)`);

    lctx.save();
    if (this.lassoPoints.length >= 3) this.applyLassoClip(lctx);
    lctx.clearRect(0, 0, this.width, this.height);
    lctx.filter = filters.join(" ") || "none";
    lctx.drawImage(tmp, 0, 0);
    lctx.restore();
    this.dirty = true;
    this.pushHistory();
    this.composite();
    this.emit();
  }

  clearLasso() {
    this.lassoPoints = [];
    this.emit();
  }

  private applyLassoClip(ctx: CanvasRenderingContext2D) {
    if (this.lassoPoints.length < 3) return;
    ctx.beginPath();
    this.lassoPoints.forEach((p, idx) => {
      if (idx === 0) ctx.moveTo(p.x, p.y);
      else ctx.lineTo(p.x, p.y);
    });
    ctx.closePath();
    ctx.clip();
  }

  /** Converts pointer event screen coords to canvas pixel coordinates accounting for pan, zoom, rotate & mirror. */
  screenToCanvas(clientX: number, clientY: number, hostRect: DOMRect): { x: number; y: number } {
    const cx = hostRect.left + hostRect.width * 0.5 + this.panX;
    const cy = hostRect.top + hostRect.height * 0.5 + this.panY;
    let dx = (clientX - cx) / this.zoom;
    let dy = (clientY - cy) / this.zoom;
    if (this.rotationDeg !== 0) {
      const rad = (-this.rotationDeg * Math.PI) / 180;
      const cos = Math.cos(rad);
      const sin = Math.sin(rad);
      const rx = dx * cos - dy * sin;
      const ry = dx * sin + dy * cos;
      dx = rx;
      dy = ry;
    }
    if (this.mirrorFlip) dx = -dx;
    return { x: dx + this.width * 0.5, y: dy + this.height * 0.5 };
  }

  /** Picks composited color under canvas pixel (x, y) for Eyedropper (I / Alt+click). */
  sampleColorAt(x: number, y: number): string | null {
    if (!this.displayCanvas) this.composite();
    const c = this.displayCanvas;
    if (!c) return null;
    const px = Math.max(0, Math.min(this.width - 1, Math.round(x)));
    const py = Math.max(0, Math.min(this.height - 1, Math.round(y)));
    const ctx = c.getContext("2d", { willReadFrequently: true });
    if (!ctx) return null;
    const data = ctx.getImageData(px, py, 1, 1).data;
    if (data[3] === 0) return null;
    return rgbToHex(data[0], data[1], data[2]);
  }

  beginStroke(sample: PaintSample): {
    move: (s: PaintSample) => void;
    end: () => void;
    preview?: { kind: "line" | "lasso" | "vector"; pts: Array<{ x: number; y: number }> };
  } | null {
    if (this.tool === "eyedropper") {
      const picked = this.sampleColorAt(sample.x, sample.y);
      if (picked) this.setColor(picked);
      return null;
    }
    if (this.tool === "lasso") {
      this.lassoPoints = [{ x: sample.x, y: sample.y }];
      this.emit();
      return {
        move: (s) => {
          const prev = this.lassoPoints[this.lassoPoints.length - 1];
          if (!prev || Math.hypot(s.x - prev.x, s.y - prev.y) >= 3) {
            this.lassoPoints.push({ x: s.x, y: s.y });
            this.emit();
          }
        },
        end: () => {
          if (this.lassoPoints.length < 3) this.lassoPoints = [];
          this.emit();
        },
      };
    }

    const layer = this.activeLayer();
    if (!layer || layer.locked) return null;

    // Gradient shading drag on paint layer.
    if (this.tool === "fill") {
      if (layer.type !== "paint" || !layer.canvas) return null;
      const start = { x: sample.x, y: sample.y };
      let endPt = { ...start };
      return {
        move: (s) => {
          endPt = { x: s.x, y: s.y };
        },
        end: () => {
          const ctx = layer.canvas!.getContext("2d");
          if (!ctx) return;
          const distGrad = Math.max(12, Math.hypot(endPt.x - start.x, endPt.y - start.y));
          ctx.save();
          if (this.lassoPoints.length >= 3) this.applyLassoClip(ctx);
          if (layer.alphaLock) ctx.globalCompositeOperation = "source-atop";
          const [r1, g1, b1] = hexToRgb(this.color);
          const [r2, g2, b2] = hexToRgb(this.secondaryColor);
          const grad = distGrad > 20
            ? ctx.createLinearGradient(start.x, start.y, endPt.x, endPt.y)
            : ctx.createRadialGradient(start.x, start.y, 0, start.x, start.y, Math.max(this.width, this.height) * 0.45);
          grad.addColorStop(0, `rgba(${r1},${g1},${b1},${this.brush.opacity})`);
          grad.addColorStop(1, `rgba(${r2},${g2},${b2},${this.brush.opacity * 0.85})`);
          ctx.fillStyle = grad;
          ctx.fillRect(0, 0, this.width, this.height);
          ctx.restore();
          this.dirty = true;
          this.pushHistory();
          this.composite();
          this.emit();
        },
      };
    }

    // Vector Pen/Pencil inside Playground creates crisp cubic curves (tapered when Pencil+taperMouse or Pen).
    if (this.tool === "pen" || this.tool === "pencil") {
      if (layer.type !== "vector") {
        // Ensure a vector layer or draw rasterized vector directly onto active layer cleanly!
      }
      const vecSamples: StrokeSample[] = [sample];
      return {
        move: (s) => {
          const prev = vecSamples[vecSamples.length - 1];
          if (!prev || Math.hypot(s.x - prev.x, s.y - prev.y) >= 1.5) vecSamples.push(s);
        },
        end: () => {
          if (vecSamples.length < 2) return;
          const isBrushRibbon = this.tool === "pencil" && this.brush.taperMouse;
          const sub = isBrushRibbon
            ? buildVariableWidthSubpath(vecSamples, { baseWidth: Math.max(2, this.brush.size * 0.4), fitError: 1.4 })
            : simplifyPencilStroke(vecSamples, { tolerance: 1.6, closeThreshold: 10 });
          if (!sub || sub.points.length < 2) return;
          const fitted = fitSubpathsToBox([sub], 0);
          const d = serializePath([sub]);
          if (!d || !fitted) return;
          const item: VectorStrokeItem = {
            id: nextId("vs"),
            d,
            fill: isBrushRibbon || sub.closed ? this.color : "none",
            stroke: isBrushRibbon ? "none" : this.color,
            strokeWidth: isBrushRibbon ? 0 : Math.max(1.5, Math.round(this.brush.size * 0.25)),
            opacity: this.brush.opacity,
            feather: Math.round((1 - this.brush.hardness) * 6 * 10) / 10,
          };
          if (layer.type === "vector") {
            layer.strokes.push(item);
          } else if (layer.canvas) {
            const ctx = layer.canvas.getContext("2d");
            if (ctx) {
              ctx.save();
              if (this.lassoPoints.length >= 3) this.applyLassoClip(ctx);
              if (layer.alphaLock) ctx.globalCompositeOperation = "source-atop";
              this.drawVectorStrokes(ctx, [item]);
              ctx.restore();
            }
          }
          this.dirty = true;
          this.pushHistory();
          this.composite();
          this.emit();
        },
      };
    }

    // Move tool shifts pixels/strokes on active layer.
    if (this.tool === "move" && layer.canvas) {
      const startX = sample.x;
      const startY = sample.y;
      const snap = makeCanvas(this.width, this.height);
      snap.getContext("2d")?.drawImage(layer.canvas, 0, 0);
      return {
        move: (s) => {
          const ctx = layer.canvas!.getContext("2d");
          if (!ctx) return;
          ctx.clearRect(0, 0, this.width, this.height);
          ctx.drawImage(snap, Math.round(s.x - startX), Math.round(s.y - startY));
          this.composite();
        },
        end: () => {
          this.dirty = true;
          this.pushHistory();
          this.composite();
          this.emit();
        },
      };
    }

    // Raster Brush / Smudge / Eraser on Paint Layer.
    if (layer.type !== "paint" || !layer.canvas) return null;
    const layerCtx = layer.canvas.getContext("2d");
    const strokeCtx = this.strokeCanvas.getContext("2d");
    if (!layerCtx || !strokeCtx) return null;

    const isSmudge = this.tool === "smudge";
    const isEraser = this.tool === "eraser";
    if (!isSmudge) {
      strokeCtx.clearRect(0, 0, this.width, this.height);
      this.strokeActive = true;
    }

    let prevSample = sample;
    let carry = 0;
    let lastRadius: number | undefined;

    const stampSegment = (nextSample: PaintSample, initial = false) => {
      const step = interpolateDabs(prevSample, nextSample, this.brush, initial ? 0 : carry, lastRadius);
      carry = step.nextCarry;
      lastRadius = step.lastRadius;
      for (const dab of step.dabs) {
        if (isSmudge) {
          layerCtx.save();
          if (this.lassoPoints.length >= 3) this.applyLassoClip(layerCtx);
          if (layer.alphaLock) layerCtx.globalCompositeOperation = "source-atop";
          applySmudgeDab(layerCtx, prevSample, dab, this.brush.smudgeStrength, this.smudgeScratch);
          layerCtx.restore();
        } else {
          stampDab(strokeCtx, dab, this.brush, this.color);
        }
      }
      prevSample = nextSample;
      this.composite();
    };

    stampSegment(sample, true);

    return {
      move: (s) => stampSegment(s, false),
      end: () => {
        if (!isSmudge) {
          layerCtx.save();
          if (this.lassoPoints.length >= 3) this.applyLassoClip(layerCtx);
          layerCtx.globalAlpha = clamp(this.brush.opacity, 0.02, 1);
          if (isEraser) {
            layerCtx.globalCompositeOperation = "destination-out";
          } else if (layer.alphaLock) {
            layerCtx.globalCompositeOperation = "source-atop";
          }
          layerCtx.drawImage(this.strokeCanvas, 0, 0);
          layerCtx.restore();
          strokeCtx.clearRect(0, 0, this.width, this.height);
          this.strokeActive = false;
        }
        this.dirty = true;
        this.pushHistory();
        this.composite();
        this.emit();
      },
    };
  }

  private drawVectorStrokes(ctx: CanvasRenderingContext2D, strokes: VectorStrokeItem[]) {
    for (const s of strokes) {
      const p2d = new Path2D(s.d);
      ctx.save();
      ctx.globalAlpha = clamp(s.opacity, 0, 1);
      if (s.feather > 0) ctx.filter = `blur(${s.feather}px)`;
      if (s.fill && s.fill !== "none") {
        ctx.fillStyle = s.fill;
        ctx.fill(p2d);
      }
      if (s.stroke && s.stroke !== "none" && s.strokeWidth > 0) {
        ctx.strokeStyle = s.stroke;
        ctx.lineWidth = s.strokeWidth;
        ctx.lineCap = "round";
        ctx.lineJoin = "round";
        ctx.stroke(p2d);
      }
      ctx.restore();
    }
  }

  composite(targetCanvas = this.displayCanvas) {
    if (!targetCanvas) return;
    const ctx = targetCanvas.getContext("2d");
    if (!ctx) return;
    ctx.clearRect(0, 0, this.width, this.height);
    ctx.save();
    if (this.grayscaleCheck && targetCanvas === this.displayCanvas) {
      ctx.filter = "grayscale(100%)";
    }

    for (let i = 0; i < this.layers.length; i++) {
      const l = this.layers[i];
      if (!l.visible) continue;
      if (l.clipBelow) continue; // rendered along with its base layer below

      // Collect any clipping mask layers stacked directly on top of l.
      const clippedTop: PlaygroundLayer[] = [];
      let j = i + 1;
      while (j < this.layers.length && this.layers[j].clipBelow) {
        if (this.layers[j].visible) clippedTop.push(this.layers[j]);
        j++;
      }

      const drawOne = (targetCtx: CanvasRenderingContext2D, layer: PlaygroundLayer, asClip = false) => {
        targetCtx.save();
        targetCtx.globalAlpha = clamp(layer.opacity, 0, 1);
        targetCtx.globalCompositeOperation = asClip ? "source-atop" : layer.blendMode;
        if (layer.type === "vector") {
          this.drawVectorStrokes(targetCtx, layer.strokes);
        } else if (layer.canvas) {
          targetCtx.drawImage(layer.canvas, 0, 0);
        }
        // Composite live in-progress stroke preview on top of the active paint layer.
        if (this.strokeActive && layer.id === this.activeLayerId && layer.type === "paint") {
          targetCtx.save();
          if (this.lassoPoints.length >= 3) this.applyLassoClip(targetCtx);
          targetCtx.globalAlpha = clamp(this.brush.opacity, 0.02, 1);
          if (this.tool === "eraser") {
            targetCtx.globalCompositeOperation = "destination-out";
          } else if (layer.alphaLock) {
            targetCtx.globalCompositeOperation = "source-atop";
          }
          targetCtx.drawImage(this.strokeCanvas, 0, 0);
          targetCtx.restore();
        }
        targetCtx.restore();
      };

      if (clippedTop.length > 0) {
        const sctx = this.clipScratch.getContext("2d");
        if (sctx) {
          sctx.clearRect(0, 0, this.width, this.height);
          drawOne(sctx, l, false);
          for (const cl of clippedTop) {
            drawOne(sctx, cl, true);
          }
          ctx.save();
          ctx.globalCompositeOperation = l.blendMode;
          ctx.drawImage(this.clipScratch, 0, 0);
          ctx.restore();
          continue;
        }
      }

      drawOne(ctx, l, false);
    }
    ctx.restore();
  }

  private captureHistory(): HistoryEntry {
    return {
      activeLayerId: this.activeLayerId,
      layers: this.layers.map((l) => {
        let imageData: ImageData | undefined;
        if (l.canvas) {
          const ctx = l.canvas.getContext("2d", { willReadFrequently: true });
          if (ctx) imageData = ctx.getImageData(0, 0, this.width, this.height);
        }
        return {
          id: l.id,
          name: l.name,
          type: l.type,
          visible: l.visible,
          locked: l.locked,
          alphaLock: l.alphaLock,
          clipBelow: l.clipBelow,
          opacity: l.opacity,
          blendMode: l.blendMode,
          imageData,
          strokes: l.strokes.map((s) => ({ ...s })),
        };
      }),
    };
  }

  private restoreHistory(entry: HistoryEntry) {
    this.activeLayerId = entry.activeLayerId;
    this.layers = entry.layers.map((sl) => {
      const canvas = sl.imageData ? makeCanvas(this.width, this.height) : undefined;
      if (canvas && sl.imageData) {
        canvas.getContext("2d")?.putImageData(sl.imageData, 0, 0);
      }
      return {
        id: sl.id,
        name: sl.name,
        type: sl.type,
        visible: sl.visible,
        locked: sl.locked,
        alphaLock: sl.alphaLock,
        clipBelow: sl.clipBelow,
        opacity: sl.opacity,
        blendMode: sl.blendMode,
        canvas,
        strokes: sl.strokes.map((s) => ({ ...s })),
      };
    });
    this.composite();
    this.emit();
  }

  private pushHistory() {
    this.undoStack.push(this.captureHistory());
    if (this.undoStack.length > 24) this.undoStack.shift();
    this.redoStack = [];
  }

  undo() {
    if (this.undoStack.length <= 1) return;
    const cur = this.undoStack.pop()!;
    this.redoStack.push(cur);
    const prev = this.undoStack[this.undoStack.length - 1];
    this.restoreHistory(prev);
  }

  redo() {
    if (this.redoStack.length === 0) return;
    const next = this.redoStack.pop()!;
    this.undoStack.push(next);
    this.restoreHistory(next);
  }

  /** Renders clean flattened PNG data URL (without grayscale/mirror preview). */
  exportCompositeDataUrl(): string {
    const out = makeCanvas(this.width, this.height);
    const prevGray = this.grayscaleCheck;
    this.grayscaleCheck = false;
    this.composite(out);
    this.grayscaleCheck = prevGray;
    return out.toDataURL("image/png");
  }

  /** Builds a standalone SVG string when vector layers exist (or hybrid vector preview). */
  exportVectorSvg(): string {
    const vecStrokes = this.layers.filter((l) => l.visible && l.type === "vector").flatMap((l) => l.strokes);
    if (vecStrokes.length === 0) return "";
    const parts = vecStrokes.map((s) => {
      const attrs = [
        `d="${s.d}"`,
        `fill="${s.fill}"`,
        s.stroke && s.stroke !== "none" ? `stroke="${s.stroke}" stroke-width="${s.strokeWidth}" stroke-linecap="round" stroke-linejoin="round"` : `stroke="none"`,
        s.opacity < 1 ? `opacity="${s.opacity}"` : "",
      ].filter(Boolean).join(" ");
      return `<path ${attrs} />`;
    });
    return `<svg viewBox="0 0 ${this.width} ${this.height}" fill="none">${parts.join("")}</svg>`;
  }

  async saveToStore(): Promise<{ id: string; name: string } | null> {
    if (this.saving) return null;
    this.saving = true;
    this.emit();
    try {
      const hasPaint = this.layers.some((l) => l.type === "paint" && l.canvas);
      const hasVec = this.layers.some((l) => l.type === "vector" && l.strokes.length > 0);
      const kind = hasPaint && hasVec ? "hybrid" : hasVec ? "vector" : "paint";
      const svgMarkup = this.exportVectorSvg();
      const compositeData = this.exportCompositeDataUrl();
      const layersPayload = this.layers.map((l) => ({
        id: l.id,
        name: l.name,
        type: l.type,
        visible: l.visible,
        locked: l.locked,
        alphaLock: l.alphaLock,
        clipBelow: l.clipBelow,
        opacity: l.opacity,
        blendMode: l.blendMode,
        imageData: l.canvas ? l.canvas.toDataURL("image/png") : "",
        svgMarkup: l.type === "vector" ? `<svg viewBox="0 0 ${this.width} ${this.height}">${l.strokes.map((s) => `<path d="${s.d}" fill="${s.fill}" stroke="${s.stroke}" stroke-width="${s.strokeWidth}" />`).join("")}</svg>` : "",
      }));

      const data = await api("POST", "/api/illustrations", {
        id: this.id || "",
        name: this.name,
        tags: this.tags,
        kind,
        width: this.width,
        height: this.height,
        compositeData,
        svgMarkup,
        layers: layersPayload,
        artStruct: this.artStruct ?? undefined,
      }, { timeoutMs: 30_000 }) as { id?: string; name?: string } | null;
      if (!data?.id) return null;
      this.id = data.id;
      this.dirty = false;
      return { id: data.id, name: data.name || this.name };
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
        alphaLock?: boolean;
        clipBelow?: boolean;
        opacity: number;
        blendMode?: BlendMode;
        assetUrl?: string;
        svgMarkup?: string;
      }>;
    } | null;
    if (!item) return false;
    const prevMode = this.viewMode;
    this.id = item.id;
    this.name = item.name;
    this.tags = item.tags || [];
    this.width = item.width || 1024;
    this.height = item.height || 1024;
    this.artStruct = item.artStruct || null;
    this.structureSvg = "";
    this.valueSvg = "";
    this.viewMode = opts?.preserveViewMode && this.artStruct ? prevMode : "artwork";
    this.undoStack = [];
    this.redoStack = [];
    this.lassoPoints = [];
    this.dirty = false;
    this.syncAuxCanvases();

    const loadedLayers: PlaygroundLayer[] = [];
    let hasPaintedPixels = false;
    let hasVectorStrokes = false;
    for (const l of item.layers || []) {
      const pl: PlaygroundLayer = {
        id: l.id,
        name: l.name,
        type: l.type,
        visible: l.visible,
        locked: l.locked,
        alphaLock: Boolean(l.alphaLock),
        clipBelow: Boolean(l.clipBelow),
        opacity: l.opacity ?? 1,
        blendMode: l.blendMode || "source-over",
        strokes: [],
      };
      if (l.type === "paint" || l.type === "reference") {
        pl.canvas = makeCanvas(this.width, this.height);
        if (l.assetUrl) {
          const ok = await drawImageUrlToCanvas(pl.canvas, l.assetUrl, this.width, this.height);
          if (ok) hasPaintedPixels = true;
        }
      } else if (l.type === "vector" && l.svgMarkup) {
        const doc = new DOMParser().parseFromString(l.svgMarkup, "image/svg+xml");
        doc.querySelectorAll("path").forEach((p, idx) => {
          hasVectorStrokes = true;
          pl.strokes.push({
            id: `${l.id}-s${idx}`,
            d: p.getAttribute("d") || "",
            fill: p.getAttribute("fill") || "none",
            stroke: p.getAttribute("stroke") || "none",
            strokeWidth: Number(p.getAttribute("stroke-width") || "2"),
            opacity: Number(p.getAttribute("opacity") || "1"),
            feather: 0,
          });
        });
      }
      loadedLayers.push(pl);
    }

    if (loadedLayers.length === 0) {
      const ground = this.makePaintLayer("Canvas Ground");
      const bg = this.artStruct?.frame.bg;
      const gctx = ground.canvas?.getContext("2d");
      if (gctx && bg && bg !== "transparent") {
        gctx.fillStyle = bg;
        gctx.fillRect(0, 0, this.width, this.height);
      }
      loadedLayers.push(ground);
    }

    if (!hasPaintedPixels && !hasVectorStrokes) {
      if (item.svgMarkup?.trim()) {
        const artName = this.artStruct?.medium.style === "editorial-ink" ? "Editorial Ink" : "Vector Artwork";
        const artLayer = this.makePaintLayer(artName);
        if (artLayer.canvas && await drawSvgMarkupToCanvas(artLayer.canvas, item.svgMarkup, this.width, this.height)) {
          loadedLayers.push(artLayer);
          hasPaintedPixels = true;
        }
      } else if (item.compositeUrl) {
        const artLayer = this.makePaintLayer("Composite Artwork");
        if (artLayer.canvas && await drawImageUrlToCanvas(artLayer.canvas, item.compositeUrl, this.width, this.height)) {
          loadedLayers.push(artLayer);
          hasPaintedPixels = true;
        }
      }
    }

    this.layers = loadedLayers;
    this.activeLayerId = loadedLayers[loadedLayers.length - 1].id;
    if (this.artStruct && !hasPaintedPixels && !hasVectorStrokes) {
      await this.compileArtStruct(false);
    } else if (this.artStruct && this.id) {
      void this.refreshArtStructPreviews();
    }
    this.pushHistory();
    if (!opts?.preserveViewport) {
      this.fitView();
    }
    this.composite();
    this.emit();
    return true;
  }

  async refreshArtStructPreviews() {
    if (!this.id || !this.artStruct) return;
    const [st, val] = await Promise.all([
      api("GET", `/api/illustrations/${encodeURIComponent(this.id)}/art-struct/preview?mode=structure`) as Promise<{ svg?: string } | null>,
      api("GET", `/api/illustrations/${encodeURIComponent(this.id)}/art-struct/preview?mode=value`) as Promise<{ svg?: string } | null>,
    ]);
    if (st?.svg) this.structureSvg = st.svg;
    if (val?.svg) this.valueSvg = val.svg;
    this.emit();
  }

  setViewMode(mode: PlaygroundViewMode) {
    this.viewMode = mode;
    this.grayscaleCheck = mode === "value";
    this.composite();
    if (mode !== "artwork" && this.id && this.artStruct && (!this.structureSvg || !this.valueSvg)) {
      void this.refreshArtStructPreviews();
    }
    this.emit();
  }

  executeBrushPlan(plan: ArtStructBrushPass[], seed = 1503, recordHistory = true) {
    if (!plan.length) return;
    const baseLayers: PlaygroundLayer[] = [];
    const existingGround = this.layers.find((l) => l.name === "Canvas Ground");
    if (existingGround) {
      baseLayers.push(existingGround);
    } else {
      const ground = this.makePaintLayer("Canvas Ground");
      const gctx = ground.canvas?.getContext("2d");
      if (gctx && this.artStruct?.frame.bg && this.artStruct.frame.bg !== "transparent") {
        gctx.fillStyle = this.artStruct.frame.bg;
        gctx.fillRect(0, 0, this.width, this.height);
      }
      baseLayers.push(ground);
    }

    const byName = new Map<string, PlaygroundLayer>();
    for (const pass of plan) {
      let target = byName.get(pass.layerName);
      if (!target) {
        target = this.makePaintLayer(pass.layerName);
        target.blendMode = pass.blendMode || "source-over";
        target.opacity = pass.layerOpacity ?? 1;
        byName.set(pass.layerName, target);
        baseLayers.push(target);
      }
      const ctx = target.canvas?.getContext("2d");
      if (ctx) {
        const cfg = brushConfigForPass(pass);
        const dabs = expandPassToDabs(pass, seed + plan.indexOf(pass) * 31);
        ctx.save();
        ctx.globalAlpha = clamp(pass.opacity, 0.05, 1);
        for (const d of dabs) stampDab(ctx, d, cfg, pass.color);
        ctx.restore();
      }
    }

    this.layers = baseLayers;
    this.activeLayerId = baseLayers[baseLayers.length - 1].id;
    this.dirty = true;
    if (recordHistory) this.pushHistory();
    this.composite();
    this.emit();
  }

  async compileArtStruct(recordHistory = true) {
    if (!this.artStruct) return;
    let plan: ArtStructBrushPass[] = [];
    let compiledSvg = "";
    if (this.id) {
      const prev = await api("GET", `/api/illustrations/${encodeURIComponent(this.id)}/art-struct/preview?mode=artwork`) as {
        svg?: string;
        brushPlan?: ArtStructBrushPass[];
      } | null;
      if (prev?.brushPlan?.length) plan = prev.brushPlan;
      if (prev?.svg) compiledSvg = prev.svg;
      void this.refreshArtStructPreviews();
    }
    const vectorStyle = this.artStruct.medium.style === "editorial-ink" || this.artStruct.medium.style === "painterly-vector";
    if ((vectorStyle || plan.length === 0) && compiledSvg) {
      const ground = this.layers.find((l) => l.name === "Canvas Ground") || this.makePaintLayer("Canvas Ground");
      const artName = this.artStruct.medium.style === "editorial-ink" ? "Editorial Ink" : "Vector Artwork";
      const artLayer = this.makePaintLayer(artName);
      if (artLayer.canvas && await drawSvgMarkupToCanvas(artLayer.canvas, compiledSvg, this.width, this.height)) {
        this.layers = [ground, artLayer];
        this.activeLayerId = artLayer.id;
        this.dirty = true;
        if (recordHistory) this.pushHistory();
        this.composite();
        this.emit();
        return;
      }
    }
    if (plan.length === 0) {
      plan = buildBrushPlanClient(this.artStruct);
    }
    this.executeBrushPlan(plan, this.artStruct.seed || 1503, recordHistory);
  }

  /** Gently pans canvas so a normalized 0..1 focal/patched rect stays inside viewport without jarring zoom. */
  focusNormalizedBounds(bounds: { x: number; y: number; w: number; h: number }, viewportW: number, viewportH: number) {
    if (!viewportW || !viewportH) return;
    const cx = (bounds.x + bounds.w * 0.5) * this.width;
    const cy = (bounds.y + bounds.h * 0.5) * this.height;
    const screenX = viewportW * 0.5 + this.panX + (cx - this.width * 0.5) * this.zoom;
    const screenY = viewportH * 0.5 + this.panY + (cy - this.height * 0.5) * this.zoom;
    const pad = 72;
    if (screenX >= pad && screenX <= viewportW - pad && screenY >= pad && screenY <= viewportH - pad) {
      return;
    }
    this.panX = -(cx - this.width * 0.5) * this.zoom;
    this.panY = -(cy - this.height * 0.5) * this.zoom;
    this.emit();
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
      }).then(() => this.refreshArtStructPreviews());
    }
  }

  moveArtStructLight(azimuthDeg: number, commit = false) {
    if (!this.artStruct?.light.sources.length) return;
    const key = this.artStruct.light.sources.find((s) => s.kind === "key") || this.artStruct.light.sources[0];
    key.azimuthDeg = Math.round(((azimuthDeg % 360) + 360) % 360);
    this.dirty = true;
    this.emit();
    if (commit && this.id) {
      void api("POST", `/api/illustrations/${encodeURIComponent(this.id)}/art-struct/patch`, {
        ops: [{ op: "replace", path: `/light/sources[@id='${key.id}']/azimuthDeg`, value: key.azimuthDeg }],
        strict: false,
      }).then(() => this.refreshArtStructPreviews());
    }
  }

  snapshot(): PlaygroundSnapshot {
    return {
      id: this.id,
      name: this.name,
      tags: [...this.tags],
      width: this.width,
      height: this.height,
      tool: this.tool,
      color: this.color,
      secondaryColor: this.secondaryColor,
      recentColors: [...this.recentColors],
      brush: { ...this.brush },
      layers: [...this.layers],
      activeLayerId: this.activeLayerId,
      zoom: this.zoom,
      panX: this.panX,
      panY: this.panY,
      rotationDeg: this.rotationDeg,
      mirrorFlip: this.mirrorFlip,
      grayscaleCheck: this.grayscaleCheck,
      grain: this.grain,
      hasLasso: this.lassoPoints.length >= 3,
      lassoPoints: [...this.lassoPoints],
      canUndo: this.undoStack.length > 1,
      canRedo: this.redoStack.length > 0,
      saving: this.saving,
      dirty: this.dirty,
      refImageUrl: this.refImageUrl,
      refOpacity: this.refOpacity,
      refGrayscale: this.refGrayscale,
      viewMode: this.viewMode,
      artStruct: this.artStruct,
      structureSvg: this.structureSvg,
      valueSvg: this.valueSvg,
    };
  }
}

export const playground = new PlaygroundEngine();

async function drawImageUrlToCanvas(canvas: HTMLCanvasElement, url: string, w: number, h: number): Promise<boolean> {
  return await new Promise<boolean>((resolve) => {
    const img = new Image();
    img.crossOrigin = "anonymous";
    img.onload = () => {
      canvas.getContext("2d")?.drawImage(img, 0, 0, w, h);
      resolve(true);
    };
    img.onerror = () => resolve(false);
    img.src = url;
  });
}

async function drawSvgMarkupToCanvas(canvas: HTMLCanvasElement, svgMarkup: string, w: number, h: number): Promise<boolean> {
  let markup = svgMarkup.trim();
  if (!markup) return false;
  if (!/xmlns\s*=/.test(markup)) {
    markup = markup.replace("<svg", '<svg xmlns="http://www.w3.org/2000/svg"');
  }
  const blob = new Blob([markup], { type: "image/svg+xml;charset=utf-8" });
  const blobUrl = URL.createObjectURL(blob);
  try {
    return await new Promise<boolean>((resolve) => {
      const img = new Image();
      img.onload = () => {
        canvas.getContext("2d")?.drawImage(img, 0, 0, w, h);
        URL.revokeObjectURL(blobUrl);
        resolve(true);
      };
      img.onerror = () => {
        URL.revokeObjectURL(blobUrl);
        resolve(false);
      };
      img.src = blobUrl;
    });
  } catch {
    URL.revokeObjectURL(blobUrl);
    return false;
  }
}
