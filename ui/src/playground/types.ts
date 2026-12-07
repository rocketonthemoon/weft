// Types and clean defaults for the Pure Vector (=svg) Illustrations Playground.
import { DEVICES } from "../lib/devices.ts";

export type ArtStructBounds = { x: number; y: number; w: number; h: number };
export type ArtStructPt = { x: number; y: number };

export type ArtStructMassNode = {
  id: string;
  name?: string;
  kind?: "actor" | "mass";
  planeId: string;
  z: number;
  bounds: ArtStructBounds;
  shape?: "ellipse" | "rect" | "polygon" | "path";
  points?: ArtStructPt[];
  pathD?: string;
  fill?: string;
  fillRule?: string;
  stroke?: string;
  strokeWidth?: number;
  strokeLinecap?: string;
  shadowFill?: string;
  rimFill?: string;
  valueRange: [number, number];
  edge?: "hard" | "soft" | "lost-and-found" | "sfumato";
  contrastBudget: number;
  negativeSpaceBuffer?: number;
  occludesAllowed?: boolean;
  landmarks?: Record<string, ArtStructPt>;
};

export type ArtStructLightSource = {
  id: string;
  kind: "key" | "fill" | "rim";
  azimuthDeg: number;
  elevationDeg: number;
  colorTempK?: number;
  intensity: number;
  falloff?: "soft" | "medium" | "sharp";
};

export type ArtStructSpec = {
  version: string;
  seed: number;
  rev: number;
  title: string;
  frame: {
    width: number;
    height: number;
    presetId?: string;
    projection?: string;
    horizonY: number;
    grain?: string;
    bg?: string;
  };
  layout: {
    planes: Array<{ id: string; z: number; baseValue: number; tempShift: number; ambientFog: number; fill?: string }>;
    groups?: ArtStructMassNode[];
    actors?: ArtStructMassNode[];
    vectors?: Array<{ id: string; kind: string; from: string; to: string; weight?: number }>;
  };
  light: {
    sources: ArtStructLightSource[];
    ambientValue?: number;
  };
  medium: {
    style:
      | "editorial-ink"
      | "editorial-color"
      | "flat-vector"
      | "duotone-vector"
      | "painterly-vector"
      | "sfumato-oil"
      | "tenebrist-oil"
      | "gouache"
      | "ink-wash";
    edgeBlurPx?: number;
    brushScale?: number;
    palette?: string[];
  };
  intent: {
    climaxNode: string;
    focalPriority?: string[];
    narrativeBeat?: string;
    constraints: {
      enforceContrastHierarchy: boolean;
      enforceNegativeSpace: boolean;
      checkTangents: boolean;
      enforceDepthAttenuation?: boolean;
    };
  };
};

export type ArtStructReport = {
  valid: boolean;
  errors: Array<{ code: string; level: string; path: string; message: string; hint?: string }>;
  warnings: Array<{ code: string; level: string; path: string; message: string; hint?: string }>;
  metrics: {
    planeCount: number;
    massCount: number;
    actorCount: number;
    vectorCount: number;
    focalContrastMargin: number;
    negativeSpaceViolations: number;
    tangentWarnings: number;
  };
};

export type PlaygroundTool =
  | "select"
  | "hand"
  | "pen"
  | "pencil"
  | "rect"
  | "ellipse"
  | "eyedropper"
  | "eraser";

export type VectorStrokeItem = {
  id: string;
  name?: string;
  d: string;
  fill: string;
  fillRule?: "nonzero" | "evenodd";
  stroke: string;
  strokeWidth: number;
  strokeLinecap?: "round" | "butt" | "square";
  opacity: number;
  tx?: number;
  ty?: number;
  origFill?: string;
  origStroke?: string;
};

export type PlaygroundLayer = {
  id: string;
  name: string;
  type: "vector";
  visible: boolean;
  locked: boolean;
  opacity: number;
  strokes: VectorStrokeItem[];
};

export type CanvasKit = {
  id: string;
  group: string;
  label: string;
  width: number;
  height: number;
  bg?: string;
};

export const VECTOR_CANVAS_KITS: CanvasKit[] = [
  { id: "editorial-portrait", group: "Vector Kits", label: "Editorial Character (3:4)", width: 600, height: 800, bg: "#ffffff" },
  { id: "spot", group: "Vector Kits", label: "Spot Illustration (1:1)", width: 512, height: 512, bg: "transparent" },
  { id: "square", group: "Vector Kits", label: "Square Vector (1:1)", width: 1024, height: 1024, bg: "#ffffff" },
  { id: "web-hero", group: "Vector Kits", label: "Web Hero Graphic (16:9)", width: 1440, height: 800, bg: "transparent" },
  { id: "og-card", group: "Vector Kits", label: "Open Graph Banner", width: 1200, height: 630, bg: "#fbfaf6" },
  ...DEVICES.flatMap((grp) =>
    grp.devices.map((d) => ({
      id: `dev-${grp.group.toLowerCase()}-${d.name.toLowerCase().replace(/[^a-z0-9]+/g, "-")}`,
      group: grp.group,
      label: `${d.name} (${d.w}×${d.h})`,
      width: d.w,
      height: d.h,
    })),
  ),
];

export const VECTOR_MONO_SWATCHES = ["#111111", "#27272a", "#52525b", "#a1a1aa", "#e4e4e7", "#ffffff"];

export const VECTOR_COLOR_SWATCHES = [
  "#111111", "#ffffff", "#e0533c", "#f59e0b", "#10b981", "#0ea5e9", "#4f46e5", "#ec4899",
  "#f3c6a5", "#c96d42", "#fde68a", "#dbeafe", "#dcfce7", "#fce7f3", "#334155", "#fbfaf6",
];
