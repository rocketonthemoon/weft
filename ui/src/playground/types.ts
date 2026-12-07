// Types for the dedicated Illustrations Playground painting & vector studio.

export type PlaygroundViewMode = "artwork" | "value" | "structure";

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
    grain?: "linen" | "paper" | "none";
    bg?: string;
  };
  layout: {
    planes: Array<{ id: string; z: number; baseValue: number; tempShift: number; ambientFog: number; fill?: string }>;
    groups?: ArtStructMassNode[];
    actors?: ArtStructMassNode[];
    vectors?: Array<{ id: string; kind: "gaze" | "gesture" | "perspective"; from: string; to: string; weight?: number }>;
  };
  light: {
    sources: ArtStructLightSource[];
    ambientValue?: number;
  };
  medium: {
    style: "sfumato-oil" | "tenebrist-oil" | "gouache" | "ink-wash" | "painterly-vector" | "editorial-ink";
    edgeBlurPx?: number;
    brushScale?: number;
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

export type ArtStructBrushPass = {
  layerName: string;
  blendMode?: BlendMode;
  layerOpacity?: number;
  preset: BrushPresetId;
  color: string;
  size: number;
  flow: number;
  opacity: number;
  hardness: number;
  grain: number;
  points: Array<{ x: number; y: number; pressure: number }>;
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
  | "brush"
  | "smudge"
  | "eraser"
  | "pen"
  | "pencil"
  | "fill"
  | "lasso"
  | "eyedropper"
  | "move"
  | "hand";

export type BrushPresetId =
  | "sfumato"
  | "oil"
  | "charcoal"
  | "liner"
  | "watercolor"
  | "smudge"
  | "eraser";

export type BlendMode =
  | "source-over"
  | "multiply"
  | "screen"
  | "overlay"
  | "soft-light"
  | "color-dodge"
  | "color-burn"
  | "hue"
  | "color";

export type BrushConfig = {
  preset: BrushPresetId;
  size: number;
  flow: number; // 0.02..1 per-dab accumulation
  opacity: number; // 0.05..1 stroke ceiling
  hardness: number; // 0..1 edge sharpness
  spacing: number; // fraction of diameter (0.04..0.5)
  smudgeStrength: number; // 0.1..0.95
  grain: number; // 0..1 texture grain
  pressureSize: boolean;
  pressureFlow: boolean;
  taperMouse: boolean;
};

export type BrushPresetMeta = {
  id: BrushPresetId;
  label: string;
  desc: string;
  tool: "brush" | "smudge" | "eraser";
  defaults: Partial<BrushConfig>;
};

export type VectorStrokeItem = {
  id: string;
  d: string;
  fill: string;
  stroke: string;
  strokeWidth: number;
  opacity: number;
  feather: number;
  gradient?: {
    kind: "linear" | "radial";
    angle: number;
    stops: Array<{ color: string; offset: number }>;
  };
};

export type PlaygroundLayer = {
  id: string;
  name: string;
  type: "paint" | "vector" | "reference";
  visible: boolean;
  locked: boolean;
  alphaLock: boolean;
  clipBelow: boolean;
  opacity: number;
  blendMode: BlendMode;
  strokes: VectorStrokeItem[];
  assetFile?: string;
};

export type CanvasPreset = {
  id: string;
  label: string;
  width: number;
  height: number;
  bg: string;
  grain: "linen" | "paper" | "none";
};

export type PaintSample = {
  x: number;
  y: number;
  pressure: number;
  t: number;
  pointerType?: string;
};

export type DabPoint = {
  x: number;
  y: number;
  radius: number;
  alpha: number;
  angle: number;
};

export const CANVAS_PRESETS: CanvasPreset[] = [
  { id: "mona-lisa", label: "Oil Portrait (3:4)", width: 1200, height: 1600, bg: "#2b241d", grain: "linen" },
  { id: "square", label: "Square Studio (1:1)", width: 1024, height: 1024, bg: "#ffffff", grain: "paper" },
  { id: "hero", label: "Web Hero Scene (16:9)", width: 1600, height: 900, bg: "transparent", grain: "none" },
  { id: "sticker", label: "Spot Illustration (1:1)", width: 768, height: 768, bg: "transparent", grain: "none" },
];

export const BRUSH_PRESETS: BrushPresetMeta[] = [
  {
    id: "sfumato",
    label: "Sfumato Glaze",
    desc: "Silky zero-edge airbrush for skin tones, soft shadows & da Vinci transitions",
    tool: "brush",
    defaults: { size: 54, flow: 0.14, opacity: 0.85, hardness: 0.04, spacing: 0.08, grain: 0.05 },
  },
  {
    id: "oil",
    label: "Oil Bristle",
    desc: "Directional multi-bristle oil brush for rich impasto strokes & hair",
    tool: "brush",
    defaults: { size: 28, flow: 0.68, opacity: 0.96, hardness: 0.68, spacing: 0.09, grain: 0.45 },
  },
  {
    id: "charcoal",
    label: "Charcoal Sketch",
    desc: "Textured dry chalk & pencil grain for underdrawing and value blocking",
    tool: "brush",
    defaults: { size: 12, flow: 0.42, opacity: 0.9, hardness: 0.55, spacing: 0.12, grain: 0.72 },
  },
  {
    id: "liner",
    label: "Fine Liner",
    desc: "Precision tapered ink & eyelash/fabric detail brush",
    tool: "brush",
    defaults: { size: 4, flow: 0.9, opacity: 1, hardness: 0.94, spacing: 0.06, grain: 0 },
  },
  {
    id: "watercolor",
    label: "Soft Wash",
    desc: "Translucent pigment wash for underpainting & ambient atmosphere",
    tool: "brush",
    defaults: { size: 70, flow: 0.22, opacity: 0.65, hardness: 0.25, spacing: 0.1, grain: 0.28 },
  },
  {
    id: "smudge",
    label: "Wet Smudge",
    desc: "Drags & blends existing paint pixels smoothly along the stroke",
    tool: "smudge",
    defaults: { size: 36, flow: 0.75, opacity: 1, hardness: 0.15, spacing: 0.09, smudgeStrength: 0.68 },
  },
  {
    id: "eraser",
    label: "Soft Eraser",
    desc: "Cleanly lifts pigment with adjustable edge softness",
    tool: "eraser",
    defaults: { size: 32, flow: 0.8, opacity: 1, hardness: 0.35, spacing: 0.09, grain: 0 },
  },
];

export const RENAISSANCE_PALETTE = [
  "#14100d", "#2c2118", "#473323", "#694b32", "#8d6846", "#b2875e", "#d4ac82", "#ebd0af",
  "#1e2824", "#31423a", "#4e6353", "#738873", "#9fb095", "#27303d", "#4b5a69", "#8c9aa6",
  "#4c1e19", "#782b20", "#a6452d", "#ca7845", "#d9a954", "#f2ddb6", "#ffffff", "#000000",
];
