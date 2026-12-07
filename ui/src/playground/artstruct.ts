// Client-side art-struct/1.0 vector composition helpers (pure vector presets & endpoint resolver).
import type { ArtStructMassNode, ArtStructPt, ArtStructSpec } from "./types.ts";

/** Returns built-in client vector Spec matching internal/artstruct/schema.go. */
export function defaultArtStructForPreset(presetId: string, width: number, height: number, title: string): ArtStructSpec {
  const id = presetId.toLowerCase();
  if (id === "web-hero" || id === "hero-vector" || id === "hero" || id === "narrative") {
    return {
      version: "art-struct/1.0",
      seed: 42071,
      rev: 1,
      title: title || "Web Hero Vector",
      frame: { width, height, presetId: "hero-vector", projection: "orthographic", horizonY: 0.64, grain: "none", bg: "#f8fafc" },
      layout: {
        planes: [
          { id: "bg-shapes", z: 1, baseValue: 0.94, tempShift: 0, ambientFog: 0, fill: "#e2e8f0" },
          { id: "fg-actors", z: 5, baseValue: 0.25, tempShift: 0, ambientFog: 0, fill: "#111111" },
        ],
        groups: [
          {
            id: "backdrop-hill", name: "Soft Backdrop", kind: "mass", planeId: "bg-shapes", z: 2,
            bounds: { x: 0.06, y: 0.34, w: 0.88, h: 0.44 }, shape: "polygon",
            points: [{ x: 0.06, y: 0.78 }, { x: 0.28, y: 0.42 }, { x: 0.56, y: 0.56 }, { x: 0.82, y: 0.34 }, { x: 0.94, y: 0.78 }],
            fill: "#dbeafe", valueRange: [0.75, 0.96], edge: "hard", contrastBudget: 0.34, occludesAllowed: true,
          },
        ],
        actors: [
          {
            id: "hero-character", name: "Focal Figure", kind: "actor", planeId: "fg-actors", z: 7,
            bounds: { x: 0.54, y: 0.22, w: 0.24, h: 0.62 }, shape: "ellipse",
            fill: "#4f46e5", stroke: "#111111", strokeWidth: 3, strokeLinecap: "round",
            valueRange: [0.10, 0.88], edge: "hard", contrastBudget: 0.94, occludesAllowed: true,
            landmarks: { head: { x: 0.66, y: 0.30 } },
          },
        ],
        vectors: [{ id: "hero-focus", kind: "gaze", from: "hero-character#head", to: "backdrop-hill", weight: 0.8 }],
      },
      light: {
        sources: [{ id: "flat-key", kind: "key", azimuthDeg: -45, elevationDeg: 75, colorTempK: 5600, intensity: 0.9, falloff: "sharp" }],
        ambientValue: 0.92,
      },
      medium: { style: "editorial-color", edgeBlurPx: 0, brushScale: 1.0, palette: ["#f8fafc", "#dbeafe", "#4f46e5", "#111111"] },
      intent: {
        climaxNode: "hero-character",
        constraints: { enforceContrastHierarchy: true, enforceNegativeSpace: false, checkTangents: false, enforceDepthAttenuation: false },
      },
    };
  }
  if (id === "editorial-ink" || id === "mono") {
    return {
      version: "art-struct/1.0",
      seed: 1729,
      rev: 1,
      title: title || "Editorial Ink Vector",
      frame: { width, height, presetId: "editorial-ink", projection: "orthographic", horizonY: 0.7, grain: "none", bg: "#ffffff" },
      layout: {
        planes: [
          { id: "paper", z: 0, baseValue: 0.99, tempShift: 0, ambientFog: 0, fill: "#ffffff" },
          { id: "ink", z: 10, baseValue: 0.06, tempShift: 0, ambientFog: 0, fill: "#111111" },
        ],
        groups: [
          {
            id: "paper-sheet", name: "Paper Background", kind: "mass", planeId: "paper", z: 0,
            bounds: { x: 0, y: 0, w: 1, h: 1 }, shape: "rect", fill: "#ffffff",
            valueRange: [0.98, 1.0], edge: "hard", contrastBudget: 0.10, occludesAllowed: true,
          },
        ],
        actors: [
          {
            id: "ink-figure", name: "Ink Silhouette", kind: "actor", planeId: "ink", z: 10,
            bounds: { x: 0.24, y: 0.16, w: 0.52, h: 0.68 }, shape: "ellipse",
            fill: "#111111", fillRule: "evenodd", valueRange: [0.02, 0.12], edge: "hard", contrastBudget: 0.96, occludesAllowed: true,
          },
        ],
      },
      light: {
        sources: [{ id: "flat-editorial", kind: "key", azimuthDeg: -45, elevationDeg: 80, colorTempK: 5600, intensity: 0.95, falloff: "sharp" }],
        ambientValue: 0.95,
      },
      medium: { style: "editorial-ink", edgeBlurPx: 0, brushScale: 1.0, palette: ["#ffffff", "#111111"] },
      intent: {
        climaxNode: "ink-figure",
        constraints: { enforceContrastHierarchy: true, enforceNegativeSpace: false, checkTangents: false, enforceDepthAttenuation: false },
      },
    };
  }
  return {
    version: "art-struct/1.0",
    seed: 2048,
    rev: 1,
    title: title || "Editorial Vector",
    frame: { width, height, presetId: id || "editorial-color", projection: "orthographic", horizonY: 0.68, grain: "none", bg: "transparent" },
    layout: {
      planes: [
        { id: "color-fills", z: 4, baseValue: 0.62, tempShift: 0, ambientFog: 0, fill: "#6366f1" },
        { id: "ink-linework", z: 10, baseValue: 0.08, tempShift: 0, ambientFog: 0, fill: "#111111" },
      ],
      groups: [
        {
          id: "garment-fill", name: "Garment Block", kind: "mass", planeId: "color-fills", z: 4,
          bounds: { x: 0.22, y: 0.44, w: 0.56, h: 0.42 }, shape: "ellipse",
          fill: "#6366f1", stroke: "#111111", strokeWidth: 3, strokeLinecap: "round",
          valueRange: [0.30, 0.72], edge: "hard", contrastBudget: 0.62, occludesAllowed: true,
        },
      ],
      actors: [
        {
          id: "focal-subject", name: "Editorial Subject", kind: "actor", planeId: "ink-linework", z: 10,
          bounds: { x: 0.30, y: 0.14, w: 0.40, h: 0.34 }, shape: "ellipse",
          fill: "#f3c6a5", stroke: "#111111", strokeWidth: 3, strokeLinecap: "round",
          valueRange: [0.10, 0.90], edge: "hard", contrastBudget: 0.96, occludesAllowed: true,
          landmarks: { head: { x: 0.50, y: 0.28 } },
        },
      ],
      vectors: [{ id: "posture-axis", kind: "gesture", from: "focal-subject#head", to: "garment-fill", weight: 0.8 }],
    },
    light: {
      sources: [{ id: "studio-flat", kind: "key", azimuthDeg: -45, elevationDeg: 75, colorTempK: 5600, intensity: 0.95, falloff: "sharp" }],
      ambientValue: 0.95,
    },
    medium: { style: "editorial-color", edgeBlurPx: 0, brushScale: 1.0, palette: ["#ffffff", "#111111", "#6366f1", "#f3c6a5"] },
    intent: {
      climaxNode: "focal-subject",
      constraints: { enforceContrastHierarchy: true, enforceNegativeSpace: false, checkTangents: false, enforceDepthAttenuation: false },
    },
  };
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
