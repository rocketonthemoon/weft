// Client-side art-struct/1.0 helpers: seeded deterministic BrushPlan execution,
// client-side Structure & Value SVG synthesis for interactive 2-way handle dragging, and preset factories.
import { clamp, createSeededRng, interpolateDabs } from "./brushes.ts";
import {
  BRUSH_PRESETS,
  type ArtStructBrushPass,
  type ArtStructMassNode,
  type ArtStructPt,
  type ArtStructSpec,
  type BrushConfig,
  type PaintSample,
} from "./types.ts";

/** Returns built-in client archetype Spec matching internal/artstruct/schema.go. */
export function defaultArtStructForPreset(presetId: string, width: number, height: number, title: string): ArtStructSpec {
  if (presetId === "hero" || presetId === "narrative") {
    return {
      version: "art-struct/1.0",
      seed: 42071,
      rev: 1,
      title: title || "Narrative Horizon",
      frame: { width, height, presetId, projection: "aerial-perspective", horizonY: 0.56, grain: "paper", bg: "#e8eef2" },
      layout: {
        planes: [
          { id: "sky-distant", z: 1, baseValue: 0.78, tempShift: -0.25, ambientFog: 0.62, fill: "#cad8e3" },
          { id: "mid-ridge", z: 2, baseValue: 0.50, tempShift: -0.10, ambientFog: 0.30, fill: "#677c85" },
          { id: "foreground", z: 3, baseValue: 0.24, tempShift: 0.35, ambientFog: 0.04, fill: "#2e241d" },
        ],
        groups: [
          {
            id: "mid-arch", name: "Bridge Arch", kind: "mass", planeId: "mid-ridge", z: 4,
            bounds: { x: 0.06, y: 0.48, w: 0.38, h: 0.34 }, shape: "ellipse",
            fill: "#5c4a3c", shadowFill: "#32271f", valueRange: [0.26, 0.62], edge: "soft", contrastBudget: 0.48,
          },
        ],
        actors: [
          {
            id: "protagonist", name: "Traveler", kind: "actor", planeId: "foreground", z: 7,
            bounds: { x: 0.56, y: 0.34, w: 0.18, h: 0.48 }, shape: "ellipse",
            fill: "#c96d42", shadowFill: "#4c1f16", rimFill: "#f5dfb8",
            valueRange: [0.12, 0.92], edge: "hard", contrastBudget: 0.92, negativeSpaceBuffer: 0.07,
            landmarks: { head: { x: 0.65, y: 0.40 }, eyes: { x: 0.635, y: 0.395 }, shoulders: { x: 0.65, y: 0.52 } },
          },
        ],
        vectors: [{ id: "traveler-gaze", kind: "gaze", from: "protagonist#eyes", to: "mid-arch", weight: 0.85 }],
      },
      light: {
        sources: [{ id: "key-sun", kind: "key", azimuthDeg: 215, elevationDeg: 32, colorTempK: 4200, intensity: 0.92, falloff: "soft" }],
        ambientValue: 0.18,
      },
      medium: { style: "gouache", edgeBlurPx: 2.5, brushScale: 1.0 },
      intent: {
        climaxNode: "protagonist",
        constraints: { enforceContrastHierarchy: true, enforceNegativeSpace: true, checkTangents: true, enforceDepthAttenuation: true },
      },
    };
  }
  return {
    version: "art-struct/1.0",
    seed: 1503,
    rev: 1,
    title: title || "Chiaroscuro Portrait",
    frame: { width, height, presetId: presetId || "mona-lisa", projection: "aerial-perspective", horizonY: 0.44, grain: "linen", bg: "#2b241d" },
    layout: {
      planes: [
        { id: "distant-valley", z: 1, baseValue: 0.54, tempShift: -0.22, ambientFog: 0.55, fill: "#5d6f6a" },
        { id: "mid-parapet", z: 2, baseValue: 0.28, tempShift: 0.12, ambientFog: 0.18, fill: "#3b3024" },
        { id: "portrait-fg", z: 3, baseValue: 0.18, tempShift: 0.45, ambientFog: 0.0, fill: "#1e1610" },
      ],
      groups: [
        {
          id: "sfumato-hills", name: "Atmospheric Valley", kind: "mass", planeId: "distant-valley", z: 2,
          bounds: { x: 0.04, y: 0.10, w: 0.92, h: 0.36 }, shape: "polygon",
          points: [{ x: 0.04, y: 0.44 }, { x: 0.22, y: 0.18 }, { x: 0.50, y: 0.34 }, { x: 0.78, y: 0.16 }, { x: 0.96, y: 0.42 }],
          fill: "#5a6e66", shadowFill: "#323d3b", valueRange: [0.24, 0.62], edge: "sfumato", contrastBudget: 0.34,
        },
        {
          id: "velvet-robe", name: "Drapery Mass", kind: "mass", planeId: "portrait-fg", z: 4,
          bounds: { x: 0.19, y: 0.44, w: 0.62, h: 0.52 }, shape: "ellipse",
          fill: "#3d2a1d", shadowFill: "#140e0a", rimFill: "#8d6846",
          valueRange: [0.08, 0.58], edge: "sfumato", contrastBudget: 0.62, occludesAllowed: true,
        },
      ],
      actors: [
        {
          id: "sitter", name: "Portrait Subject", kind: "actor", planeId: "portrait-fg", z: 6,
          bounds: { x: 0.35, y: 0.15, w: 0.30, h: 0.34 }, shape: "ellipse",
          fill: "#d6ad82", shadowFill: "#473121", rimFill: "#f2ddb6",
          valueRange: [0.14, 0.90], edge: "sfumato", contrastBudget: 0.94, negativeSpaceBuffer: 0.08,
          landmarks: {
            head: { x: 0.50, y: 0.28 },
            eyes: { x: 0.485, y: 0.27 },
            mouth: { x: 0.495, y: 0.355 },
            shoulders: { x: 0.50, y: 0.50 },
            hands: { x: 0.52, y: 0.76 },
          },
        },
      ],
      vectors: [
        { id: "sitter-gaze", kind: "gaze", from: "sitter#eyes", to: "0.42,0.58", weight: 0.90 },
        { id: "drapery-sweep", kind: "gesture", from: "sitter#shoulders", to: "sitter#hands", weight: 0.72 },
      ],
    },
    light: {
      sources: [
        { id: "key-northern", kind: "key", azimuthDeg: 225, elevationDeg: 40, colorTempK: 4300, intensity: 0.90, falloff: "soft" },
        { id: "ambient-sky", kind: "fill", azimuthDeg: 45, elevationDeg: 65, colorTempK: 7200, intensity: 0.28, falloff: "soft" },
      ],
      ambientValue: 0.14,
    },
    medium: { style: "sfumato-oil", edgeBlurPx: 4.5, brushScale: 1.0 },
    intent: {
      climaxNode: "sitter",
      focalPriority: ["sitter", "velvet-robe"],
      narrativeBeat: "Warm chiaroscuro focal visage over cool aerial valley",
      constraints: { enforceContrastHierarchy: true, enforceNegativeSpace: true, checkTangents: true, enforceDepthAttenuation: true },
    },
  };
}

/** Synthesizes deterministic local BrushPass trajectories purely from an ArtStructSpec (matching Go's CompileBrushPlan). */
export function buildBrushPlanClient(spec: ArtStructSpec): ArtStructBrushPass[] {
  const w = spec.frame.width || 1200;
  const h = spec.frame.height || 1600;
  const minDim = Math.min(w, h);
  const scale = spec.medium?.brushScale || 1.0;
  const key = spec.light?.sources?.find((s) => s.kind === "key") || spec.light?.sources?.[0];
  const az = ((key?.azimuthDeg ?? 225) * Math.PI) / 180;
  const lx = Math.cos(az);
  const ly = Math.sin(az);

  const passes: ArtStructBrushPass[] = [];
  const planes = [...(spec.layout.planes || [])].sort((a, b) => a.z - b.z);
  planes.forEach((p, idx) => {
    const y = ((idx / Math.max(1, planes.length)) * 0.5 + 0.12) * h;
    passes.push({
      layerName: "Underpainting",
      blendMode: "source-over",
      layerOpacity: 0.92,
      preset: "watercolor",
      color: p.fill || "#4b5a69",
      size: Math.round(minDim * 0.26 * scale * 10) / 10,
      flow: 0.34,
      opacity: 0.72,
      hardness: 0.15,
      grain: 0.25,
      points: [
        { x: w * 0.08, y, pressure: 0.75 },
        { x: w * 0.5, y: y - h * 0.02, pressure: 0.95 },
        { x: w * 0.92, y: y + h * 0.02, pressure: 0.72 },
      ],
    });
  });

  const nodes = [...(spec.layout.groups || []), ...(spec.layout.actors || [])].sort((a, b) => a.z - b.z || a.id.localeCompare(b.id));
  for (const n of nodes) {
    const cx = (n.bounds.x + n.bounds.w * 0.5) * w;
    const cy = (n.bounds.y + n.bounds.h * 0.5) * h;
    const rw = n.bounds.w * w * 0.45;
    const rh = n.bounds.h * h * 0.45;
    const major = Math.max(18, Math.min(rw, rh) * 1.15) * scale;
    const isSfumato = n.edge === "sfumato" || n.edge === "lost-and-found";
    const layerName = isSfumato ? "Sfumato" : "Oil Paint";

    passes.push({
      layerName: "Underpainting",
      blendMode: "multiply",
      layerOpacity: 0.88,
      preset: "sfumato",
      color: n.shadowFill || "#2c2118",
      size: Math.round(major * 0.85 * 10) / 10,
      flow: 0.42,
      opacity: 0.85,
      hardness: 0.08,
      grain: 0.15,
      points: [
        { x: cx - lx * rw * 0.25 - rw * 0.35, y: cy - ly * rh * 0.25 - rh * 0.2, pressure: 0.6 },
        { x: cx - lx * rw * 0.32, y: cy - ly * rh * 0.32, pressure: 1.0 },
        { x: cx - lx * rw * 0.25 + rw * 0.35, y: cy - ly * rh * 0.25 + rh * 0.25, pressure: 0.55 },
      ],
    });

    const fillPts: Array<{ x: number; y: number; pressure: number }> = [];
    const steps = 9;
    for (let si = 0; si <= steps; si++) {
      const t = si / steps;
      const ang = -Math.PI * 0.75 + t * Math.PI * 1.75;
      const rFrac = 0.55 - t * 0.38;
      fillPts.push({
        x: cx + Math.cos(ang) * rw * rFrac,
        y: cy + Math.sin(ang) * rh * rFrac,
        pressure: 0.7 + Math.sin(t * Math.PI) * 0.3,
      });
    }
    passes.push({
      layerName,
      blendMode: "source-over",
      layerOpacity: 0.96,
      preset: isSfumato ? "sfumato" : n.edge === "soft" ? "watercolor" : "oil",
      color: n.fill || "#b2875e",
      size: Math.round(major * 0.78 * 10) / 10,
      flow: isSfumato ? 0.24 : 0.65,
      opacity: 0.92,
      hardness: isSfumato ? 0.04 : 0.55,
      grain: isSfumato ? 0.08 : 0.35,
      points: fillPts,
    });

    passes.push({
      layerName,
      blendMode: "soft-light",
      layerOpacity: 0.92,
      preset: "sfumato",
      color: n.rimFill || "#f2ddb6",
      size: Math.round(major * 0.58 * 10) / 10,
      flow: 0.28,
      opacity: clamp(0.55 + n.contrastBudget * 0.38, 0, 1),
      hardness: 0.05,
      grain: 0.04,
      points: [
        { x: cx + lx * rw * 0.22 - rw * 0.18, y: cy + ly * rh * 0.22 - rh * 0.18, pressure: 0.65 },
        { x: cx + lx * rw * 0.30, y: cy + ly * rh * 0.30, pressure: 0.95 },
        { x: cx + lx * rw * 0.22 + rw * 0.18, y: cy + ly * rh * 0.22 + rh * 0.12, pressure: 0.55 },
      ],
    });

    if (n.landmarks?.eyes) {
      const ex = n.landmarks.eyes.x * w;
      const ey = n.landmarks.eyes.y * h;
      const dx = n.bounds.w * w * 0.13;
      const lsz = Math.max(4, Math.round(minDim * 0.008 * scale * 10) / 10);
      passes.push(
        {
          layerName: "Detail Liner", blendMode: "source-over", layerOpacity: 1,
          preset: "liner", color: "#1e140e", size: lsz, flow: 0.9, opacity: 0.92, hardness: 0.92, grain: 0,
          points: [{ x: ex - dx * 1.3, y: ey, pressure: 0.55 }, { x: ex - dx * 0.7, y: ey - lsz * 0.4, pressure: 0.95 }],
        },
        {
          layerName: "Detail Liner", blendMode: "source-over", layerOpacity: 1,
          preset: "liner", color: "#1e140e", size: lsz, flow: 0.9, opacity: 0.92, hardness: 0.92, grain: 0,
          points: [{ x: ex + dx * 0.7, y: ey - lsz * 0.4, pressure: 0.95 }, { x: ex + dx * 1.3, y: ey, pressure: 0.55 }],
        },
      );
    }
    if (n.landmarks?.mouth) {
      const mx = n.landmarks.mouth.x * w;
      const my = n.landmarks.mouth.y * h;
      const mw = n.bounds.w * w * 0.13;
      const lsz = Math.max(4, Math.round(minDim * 0.007 * scale * 10) / 10);
      passes.push({
        layerName: "Detail Liner", blendMode: "source-over", layerOpacity: 1,
        preset: "liner", color: "#4c2218", size: lsz, flow: 0.88, opacity: 0.9, hardness: 0.88, grain: 0,
        points: [{ x: mx - mw, y: my, pressure: 0.48 }, { x: mx, y: my + mw * 0.16, pressure: 0.92 }, { x: mx + mw, y: my - mw * 0.03, pressure: 0.52 }],
      });
    }
  }
  return passes;
}

/** Builds a BrushConfig from an ArtStructBrushPass for dab evaluation & stamping. */
export function brushConfigForPass(pass: ArtStructBrushPass): BrushConfig {
  const presetMeta = BRUSH_PRESETS.find((b) => b.id === pass.preset);
  return {
    preset: pass.preset,
    size: pass.size,
    flow: pass.flow,
    opacity: pass.opacity,
    hardness: pass.hardness,
    spacing: presetMeta?.defaults.spacing ?? 0.09,
    smudgeStrength: 0.6,
    grain: pass.grain,
    pressureSize: true,
    pressureFlow: true,
    taperMouse: false,
  };
}

/** Deterministic dab generator for seeded BrushPass execution (testable without DOM). */
export function expandPassToDabs(pass: ArtStructBrushPass, seed: number): Array<{ x: number; y: number; radius: number; alpha: number; angle: number }> {
  const rng = createSeededRng(seed);
  const cfg = brushConfigForPass(pass);
  const dabs: Array<{ x: number; y: number; radius: number; alpha: number; angle: number }> = [];
  if (pass.points.length === 0) return dabs;

  let prev: PaintSample = { x: pass.points[0].x, y: pass.points[0].y, pressure: pass.points[0].pressure, t: 0, pointerType: "pen" };
  let carry = 0;
  let lastRadius: number | undefined;
  const start = interpolateDabs(prev, prev, cfg, 0, undefined);
  for (const d of start.dabs) {
    dabs.push({ ...d, x: d.x + (rng() - 0.5) * 0.6, y: d.y + (rng() - 0.5) * 0.6 });
  }
  carry = start.nextCarry;
  lastRadius = start.lastRadius;

  for (let i = 1; i < pass.points.length; i++) {
    const pt = pass.points[i];
    const cur: PaintSample = { x: pt.x, y: pt.y, pressure: pt.pressure, t: i * 16, pointerType: "pen" };
    const seg = interpolateDabs(prev, cur, cfg, carry, lastRadius);
    for (const d of seg.dabs) {
      dabs.push({ ...d, x: d.x + (rng() - 0.5) * 0.6, y: d.y + (rng() - 0.5) * 0.6 });
    }
    carry = seg.nextCarry;
    lastRadius = seg.lastRadius;
    prev = cur;
  }
  return dabs;
}

export function resolveSpecEndpoint(ref: string, nodes: Map<string, ArtStructMassNode>): ArtStructPt | null {
  const s = ref.trim();
  if (!s) return null;
  if (s.includes(",")) {
    const parts = s.split(",");
    if (parts.length !== 2) return null;
    const x = Number(parts[0]);
    const y = Number(parts[1]);
    return Number.isFinite(x) && Number.isFinite(y) ? { x, y } : null;
  }
  const [id, lm] = s.split("#");
  const node = nodes.get(id);
  if (!node) return null;
  if (lm && node.landmarks?.[lm]) return node.landmarks[lm];
  return { x: node.bounds.x + node.bounds.w * 0.5, y: node.bounds.y + node.bounds.h * 0.5 };
}
