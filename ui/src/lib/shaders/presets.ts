// Curated WebGL shader presets, typed parameters, JSON attribute codec, and GLSL fragment programs.
// Stored deterministically on Layer.attrs["data-weft-shader"] so undo/redo, checkpoints, MCP, and exports stay atomic.

export type ShaderPresetId =
  | "paper-texture"
  | "fluted-glass"
  | "water"
  | "image-dithering"
  | "halftone-dots"
  | "halftone-cmyk"
  | "lens-distortion"
  | "heatmap"
  | "liquid-metal"
  | "gem-smoke";

export type ShaderParams = {
  intensity: number; // 0 - 100
  scale: number; // 0.25 - 4
  grain: number; // 0 - 100
  refraction: number; // 0 - 100
  speed: number; // 0 - 2
  seed: number; // 1 - 999
  colorA: string; // #rrggbb
  colorB: string; // #rrggbb
};

export type ShaderSpec = {
  preset: ShaderPresetId;
  hidden?: boolean;
  params: ShaderParams;
};

export type ShaderPresetDef = {
  id: ShaderPresetId;
  name: string;
  category: "surface" | "animated";
  description: string;
  animated: boolean;
  defaults: ShaderParams;
  fragmentGlsl: string;
};

const GLSL_PREAMBLE = `
precision mediump float;
varying vec2 v_uv;
uniform sampler2D u_tex;
uniform float u_hasTex;
uniform vec2 u_res;
uniform float u_time;
uniform float u_intensity;
uniform float u_scale;
uniform float u_grain;
uniform float u_refraction;
uniform float u_seed;
uniform vec3 u_colorA;
uniform vec3 u_colorB;

float hash21(vec2 p) {
  p = fract(p * vec2(123.34, 456.21) + u_seed * 0.173);
  p += dot(p, p + 45.32);
  return fract(p.x * p.y);
}

float noise2(vec2 p) {
  vec2 i = floor(p);
  vec2 f = fract(p);
  vec2 u = f * f * (3.0 - 2.0 * f);
  float a = hash21(i);
  float b = hash21(i + vec2(1.0, 0.0));
  float c = hash21(i + vec2(0.0, 1.0));
  float d = hash21(i + vec2(1.0, 1.0));
  return mix(mix(a, b, u.x), mix(c, d, u.x), u.y);
}

float fbm(vec2 p) {
  float v = 0.0;
  float amp = 0.5;
  for (int i = 0; i < 4; i++) {
    v += amp * noise2(p);
    p = p * 2.03 + vec2(17.1, 31.7);
    amp *= 0.5;
  }
  return v;
}

vec4 sampleSrc(vec2 uv) {
  vec2 c = clamp(uv, 0.001, 0.999);
  if (u_hasTex > 0.5) {
    return texture2D(u_tex, c);
  }
  float g = smoothstep(0.0, 1.0, 0.35 + 0.45 * c.x + 0.25 * (1.0 - c.y));
  vec3 col = mix(u_colorA, u_colorB, g);
  return vec4(col, 1.0);
}

float luma(vec3 c) {
  return dot(c, vec3(0.299, 0.587, 0.114));
}
`;

export const SHADER_VERTEX_GLSL = `
attribute vec2 a_pos;
varying vec2 v_uv;
void main() {
  v_uv = a_pos * 0.5 + 0.5;
  gl_Position = vec4(a_pos, 0.0, 1.0);
}
`;

export const SHADER_PRESETS: readonly ShaderPresetDef[] = [
  {
    id: "paper-texture",
    name: "Paper Texture",
    category: "surface",
    description: "Organic cold-press fibers and deckle cellulose grain",
    animated: false,
    defaults: { intensity: 72, scale: 1.4, grain: 55, refraction: 18, speed: 0, seed: 12, colorA: "#f5efe6", colorB: "#d6cab8" },
    fragmentGlsl: `${GLSL_PREAMBLE}
void main() {
  vec2 p = v_uv * (u_res / 180.0) * max(0.3, u_scale);
  float fiber = fbm(p * 3.5);
  float weave = fbm(vec2(p.x * 16.0, p.y * 2.4)) * 0.5 + fbm(vec2(p.x * 2.4, p.y * 16.0)) * 0.5;
  float fine = hash21(v_uv * u_res + fract(u_seed) * 19.0);
  float h = fiber * 0.55 + weave * 0.3 + fine * (0.15 + u_grain * 0.35);
  vec2 grad = vec2(noise2(p * 6.0 + vec2(0.02, 0.0)) - noise2(p * 6.0 - vec2(0.02, 0.0)),
                   noise2(p * 6.0 + vec2(0.0, 0.02)) - noise2(p * 6.0 - vec2(0.0, 0.02)));
  vec4 base = sampleSrc(v_uv + grad * 0.02 * u_refraction);
  vec3 paperTint = mix(u_colorB, u_colorA, clamp(h, 0.0, 1.0));
  vec3 lit = base.rgb * mix(vec3(1.0), paperTint * 1.12, 0.55 * u_intensity) + (h - 0.5) * 0.24 * u_intensity;
  float a = u_hasTex > 0.5 ? base.a : 1.0;
  gl_FragColor = vec4(clamp(lit, 0.0, 1.0), a);
}`,
  },
  {
    id: "fluted-glass",
    name: "Fluted Glass",
    category: "surface",
    description: "Architectural vertical glass ribs with refractive dispersion",
    animated: false,
    defaults: { intensity: 80, scale: 1.2, grain: 12, refraction: 68, speed: 0, seed: 4, colorA: "#ffffff", colorB: "#60a5fa" },
    fragmentGlsl: `${GLSL_PREAMBLE}
void main() {
  float ribs = max(4.0, 22.0 * u_scale);
  float phase = v_uv.x * ribs + u_time * 0.35;
  float cell = fract(phase) - 0.5;
  float flute = sin(phase * 6.28318);
  float disp = (cell * 0.7 + flute * 0.3) * 0.055 * u_refraction * u_intensity;
  float chroma = 0.008 * u_refraction * u_intensity;
  float r = sampleSrc(vec2(v_uv.x + disp + chroma, v_uv.y)).r;
  float g = sampleSrc(vec2(v_uv.x + disp, v_uv.y)).g;
  float b = sampleSrc(vec2(v_uv.x + disp - chroma, v_uv.y)).b;
  vec4 center = sampleSrc(vec2(v_uv.x + disp, v_uv.y));
  float ridge = pow(max(0.0, 1.0 - abs(cell) * 2.0), 4.0) * 0.22 * u_intensity;
  float spec = pow(max(0.0, flute), 6.0) * 0.14 * u_intensity;
  float n = (hash21(v_uv * u_res) - 0.5) * 0.08 * u_grain;
  vec3 col = mix(center.rgb, vec3(r, g, b), 0.85) + u_colorA * (ridge + spec) + n;
  gl_FragColor = vec4(clamp(col, 0.0, 1.0), u_hasTex > 0.5 ? center.a : 1.0);
}`,
  },
  {
    id: "water",
    name: "Water",
    category: "animated",
    description: "Smooth wave caustics and organic liquid surface ripples",
    animated: true,
    defaults: { intensity: 76, scale: 1.1, grain: 8, refraction: 58, speed: 0.75, seed: 9, colorA: "#38bdf8", colorB: "#0f172a" },
    fragmentGlsl: `${GLSL_PREAMBLE}
void main() {
  vec2 p = v_uv * (4.5 * max(0.3, u_scale));
  float t = u_time * 0.9;
  float w1 = fbm(p + vec2(t * 0.35, -t * 0.25));
  float w2 = fbm(p * 1.7 - vec2(t * 0.28, t * 0.42) + w1 * 1.1);
  vec2 offs = vec2(w1 - 0.5, w2 - 0.5) * 0.075 * u_refraction * u_intensity;
  vec4 src = sampleSrc(v_uv + offs);
  float caustic = pow(clamp(1.0 - abs(sin((w1 + w2) * 7.5)), 0.0, 1.0), 5.0);
  vec3 tint = mix(src.rgb, mix(u_colorB, u_colorA, clamp(w2 * 1.2, 0.0, 1.0)), u_hasTex > 0.5 ? 0.22 * u_intensity : 0.9);
  tint += u_colorA * (caustic * 0.38 * u_intensity);
  gl_FragColor = vec4(clamp(tint, 0.0, 1.0), u_hasTex > 0.5 ? src.a : 1.0);
}`,
  },
  {
    id: "image-dithering",
    name: "Image Dithering",
    category: "surface",
    description: "Bayer ordered dithering quantized to two crisp editorial inks",
    animated: false,
    defaults: { intensity: 88, scale: 1.5, grain: 25, refraction: 10, speed: 0, seed: 3, colorA: "#f4f4f5", colorB: "#18181b" },
    fragmentGlsl: `${GLSL_PREAMBLE}
float bayer4(vec2 px) {
  float x = floor(mod(px.x, 4.0));
  float y = floor(mod(px.y, 4.0));
  float idx = y * 4.0 + x;
  if (idx < 0.5) return 0.0/16.0; if (idx < 1.5) return 8.0/16.0; if (idx < 2.5) return 2.0/16.0; if (idx < 3.5) return 10.0/16.0;
  if (idx < 4.5) return 12.0/16.0; if (idx < 5.5) return 4.0/16.0; if (idx < 6.5) return 14.0/16.0; if (idx < 7.5) return 6.0/16.0;
  if (idx < 8.5) return 3.0/16.0; if (idx < 9.5) return 11.0/16.0; if (idx < 10.5) return 1.0/16.0; if (idx < 11.5) return 9.0/16.0;
  if (idx < 12.5) return 15.0/16.0; if (idx < 13.5) return 7.0/16.0; if (idx < 14.5) return 13.0/16.0; return 5.0/16.0;
}
void main() {
  float cell = max(1.0, floor(2.0 * u_scale));
  vec2 gridUv = (floor(v_uv * u_res / cell) * cell + 0.5 * cell) / u_res;
  vec4 src = sampleSrc(gridUv);
  float y = luma(src.rgb) + (hash21(gridUv * 120.0) - 0.5) * 0.18 * u_grain;
  float thresh = bayer4(floor(v_uv * u_res / cell));
  vec3 duo = mix(u_colorB, u_colorA, step(thresh, y));
  vec3 col = mix(src.rgb, duo, u_intensity);
  gl_FragColor = vec4(col, u_hasTex > 0.5 ? src.a : 1.0);
}`,
  },
  {
    id: "halftone-dots",
    name: "Halftone Dots",
    category: "surface",
    description: "Rotated raster screen dots scaled by underlying tonal luminance",
    animated: false,
    defaults: { intensity: 85, scale: 1.3, grain: 10, refraction: 15, speed: 0, seed: 7, colorA: "#fafaf9", colorB: "#18181b" },
    fragmentGlsl: `${GLSL_PREAMBLE}
void main() {
  vec4 src = sampleSrc(v_uv);
  float angle = 0.52 + u_refraction * 0.6;
  mat2 rot = mat2(cos(angle), -sin(angle), sin(angle), cos(angle));
  float pitch = max(4.0, 12.0 / max(0.35, u_scale));
  vec2 st = (rot * (v_uv * u_res)) / pitch;
  vec2 cell = fract(st) - 0.5;
  float d = length(cell);
  float lum = luma(src.rgb);
  float rad = sqrt(clamp(1.0 - lum, 0.0, 1.0)) * 0.62;
  float ink = 1.0 - smoothstep(rad - 0.07, rad + 0.07, d);
  vec3 screenCol = mix(u_colorA, u_colorB, ink);
  vec3 outCol = mix(src.rgb, screenCol, u_intensity);
  gl_FragColor = vec4(outCol, u_hasTex > 0.5 ? src.a : 1.0);
}`,
  },
  {
    id: "halftone-cmyk",
    name: "Halftone CMYK",
    category: "surface",
    description: "Four-screen offset CMYK print dots at classic lithographic angles",
    animated: false,
    defaults: { intensity: 86, scale: 1.25, grain: 14, refraction: 18, speed: 0, seed: 11, colorA: "#ffffff", colorB: "#0f172a" },
    fragmentGlsl: `${GLSL_PREAMBLE}
float dotScreen(vec2 px, float ang, float val, float pitch) {
  mat2 r = mat2(cos(ang), -sin(ang), sin(ang), cos(ang));
  vec2 g = fract((r * px) / pitch) - 0.5;
  float rad = sqrt(clamp(val, 0.0, 1.0)) * 0.56;
  return 1.0 - smoothstep(rad - 0.07, rad + 0.07, length(g));
}
void main() {
  vec4 src = sampleSrc(v_uv);
  float pitch = max(4.0, 10.5 / max(0.35, u_scale));
  vec2 px = v_uv * u_res;
  float k = 1.0 - max(max(src.r, src.g), src.b);
  float denom = max(0.001, 1.0 - k);
  float c = (1.0 - src.r - k) / denom;
  float m = (1.0 - src.g - k) / denom;
  float y = (1.0 - src.b - k) / denom;
  float dc = dotScreen(px, 0.2618, c, pitch);
  float dm = dotScreen(px, 1.3090, m, pitch);
  float dy = dotScreen(px, 0.0, y, pitch);
  float dk = dotScreen(px, 0.7854, k * 0.85, pitch);
  vec3 cmykCol = (vec3(1.0) - vec3(dc, dm, dy)) * (1.0 - dk * 0.85);
  cmykCol = mix(cmykCol, u_colorA, 0.08 * (1.0 - dk));
  vec3 outCol = mix(src.rgb, clamp(cmykCol, 0.0, 1.0), u_intensity);
  gl_FragColor = vec4(outCol, u_hasTex > 0.5 ? src.a : 1.0);
}`,
  },
  {
    id: "lens-distortion",
    name: "Lens Distortion",
    category: "surface",
    description: "Barrel optical warp with subtle RGB edge chromatic aberration",
    animated: false,
    defaults: { intensity: 80, scale: 1.0, grain: 6, refraction: 65, speed: 0, seed: 5, colorA: "#e0f2fe", colorB: "#020617" },
    fragmentGlsl: `${GLSL_PREAMBLE}
void main() {
  vec2 d = v_uv - 0.5;
  float r2 = dot(d, d);
  float k = (u_refraction - 0.25) * 1.45 * max(0.2, u_scale) * u_intensity;
  vec2 uvG = 0.5 + d * (1.0 + k * r2);
  vec2 uvR = 0.5 + d * (1.0 + (k + 0.06 * u_intensity) * r2);
  vec2 uvB = 0.5 + d * (1.0 + (k - 0.06 * u_intensity) * r2);
  float vignette = smoothstep(0.85, 0.22, length(d));
  vec4 cr = sampleSrc(uvR);
  vec4 cg = sampleSrc(uvG);
  vec4 cb = sampleSrc(uvB);
  vec3 col = vec3(cr.r, cg.g, cb.b) * mix(0.75, 1.04, vignette);
  float outMask = step(0.0, uvG.x) * step(uvG.x, 1.0) * step(0.0, uvG.y) * step(uvG.y, 1.0);
  col = mix(u_colorB * 0.4, col, outMask);
  gl_FragColor = vec4(col, u_hasTex > 0.5 ? cg.a : 1.0);
}`,
  },
  {
    id: "heatmap",
    name: "Heatmap",
    category: "animated",
    description: "Animated thermal infrared energy map driven by layer luminance",
    animated: true,
    defaults: { intensity: 88, scale: 1.2, grain: 18, refraction: 35, speed: 0.9, seed: 21, colorA: "#f97316", colorB: "#312e81" },
    fragmentGlsl: `${GLSL_PREAMBLE}
vec3 thermal(float t) {
  vec3 c0 = vec3(0.05, 0.05, 0.18);
  vec3 c1 = u_colorB;
  vec3 c2 = vec3(0.76, 0.14, 0.58);
  vec3 c3 = u_colorA;
  vec3 c4 = vec3(1.0, 0.96, 0.72);
  if (t < 0.25) return mix(c0, c1, t / 0.25);
  if (t < 0.55) return mix(c1, c2, (t - 0.25) / 0.30);
  if (t < 0.82) return mix(c2, c3, (t - 0.55) / 0.27);
  return mix(c3, c4, (t - 0.82) / 0.18);
}
void main() {
  vec4 src = sampleSrc(v_uv);
  vec2 p = v_uv * (3.2 * max(0.3, u_scale));
  float t = u_time * 0.7;
  float plume = fbm(p + vec2(sin(t * 0.4), cos(t * 0.3)) * 0.7);
  float baseLum = u_hasTex > 0.5 ? luma(src.rgb) : 0.45;
  float heat = clamp(mix(plume, baseLum * 0.75 + plume * 0.45, u_hasTex > 0.5 ? 0.68 : 0.25), 0.0, 1.0);
  heat = clamp(heat + (hash21(v_uv * u_res) - 0.5) * 0.1 * u_grain, 0.0, 1.0);
  vec3 col = mix(src.rgb, thermal(heat), u_intensity);
  gl_FragColor = vec4(col, u_hasTex > 0.5 ? src.a : 1.0);
}`,
  },
  {
    id: "liquid-metal",
    name: "Liquid Metal",
    category: "animated",
    description: "Fluid chrome mercury reflections with specular curl ridges",
    animated: true,
    defaults: { intensity: 85, scale: 1.35, grain: 6, refraction: 70, speed: 0.85, seed: 17, colorA: "#f8fafc", colorB: "#334155" },
    fragmentGlsl: `${GLSL_PREAMBLE}
void main() {
  vec2 p = v_uv * (3.6 * max(0.3, u_scale));
  float t = u_time * 0.65;
  float n1 = fbm(p + vec2(t * 0.3, -t * 0.2));
  float n2 = fbm(p * 1.4 + vec2(n1 * 2.2 - t * 0.25, n1 * 1.8 + t * 0.2));
  float e = 0.02;
  float nx = fbm((p + vec2(e, 0.0)) * 1.4 + vec2(n1 * 2.2 - t * 0.25, n1 * 1.8 + t * 0.2)) - n2;
  float ny = fbm((p + vec2(0.0, e)) * 1.4 + vec2(n1 * 2.2 - t * 0.25, n1 * 1.8 + t * 0.2)) - n2;
  vec3 norm = normalize(vec3(-nx * 14.0 * (0.4 + u_refraction), -ny * 14.0 * (0.4 + u_refraction), 1.0));
  vec3 lightDir = normalize(vec3(0.45, 0.65, 0.62));
  float diff = max(0.0, dot(norm, lightDir));
  float spec = pow(max(0.0, dot(reflect(-lightDir, norm), vec3(0.0, 0.0, 1.0))), 18.0);
  float band = 0.5 + 0.5 * sin((norm.x * 3.5 + norm.y * 2.2 + n2 * 4.0) * 3.14159);
  vec3 chrome = mix(u_colorB, u_colorA, clamp(band * 0.7 + diff * 0.35, 0.0, 1.0)) + vec3(1.0) * spec * 0.65;
  vec4 src = sampleSrc(v_uv + norm.xy * 0.04 * u_refraction);
  vec3 col = mix(src.rgb, mix(chrome, chrome * (0.55 + luma(src.rgb) * 0.8), u_hasTex * 0.45), u_intensity);
  gl_FragColor = vec4(clamp(col, 0.0, 1.0), u_hasTex > 0.5 ? src.a : 1.0);
}`,
  },
  {
    id: "gem-smoke",
    name: "Gem Smoke",
    category: "animated",
    description: "Iridescent prism haze and faceted drifting volumetric smoke",
    animated: true,
    defaults: { intensity: 82, scale: 1.15, grain: 16, refraction: 52, speed: 0.7, seed: 29, colorA: "#a855f7", colorB: "#06b6d4" },
    fragmentGlsl: `${GLSL_PREAMBLE}
void main() {
  vec2 p = v_uv * (3.0 * max(0.3, u_scale));
  float t = u_time * 0.55;
  float q = fbm(p + vec2(t * 0.22, t * 0.16));
  float r = fbm(p * 1.3 + vec2(q * 2.1 - t * 0.3, q * 1.4));
  float facet = floor((q + r) * 5.0) / 5.0;
  float swirl = mix(r, facet, 0.35 * u_refraction);
  vec3 prism = mix(u_colorB, u_colorA, clamp(swirl * 1.25, 0.0, 1.0));
  prism += vec3(0.18, 0.06, 0.25) * sin((q * 8.0 + v_uv.x * 3.0) * 3.14159) * u_intensity;
  prism += (hash21(v_uv * u_res + t) - 0.5) * 0.12 * u_grain;
  vec4 src = sampleSrc(v_uv + (vec2(q, r) - 0.5) * 0.03 * u_refraction);
  vec3 col = u_hasTex > 0.5 ? mix(src.rgb, src.rgb * 0.6 + prism * 0.72, u_intensity) : mix(src.rgb, prism, u_intensity);
  gl_FragColor = vec4(clamp(col, 0.0, 1.0), u_hasTex > 0.5 ? src.a : 1.0);
}`,
  },
];

export const SHADER_BY_ID: Record<ShaderPresetId, ShaderPresetDef> = Object.fromEntries(
  SHADER_PRESETS.map((p) => [p.id, p]),
) as Record<ShaderPresetId, ShaderPresetDef>;

export function defaultShaderSpec(id: ShaderPresetId): ShaderSpec {
  const def = SHADER_BY_ID[id] ?? SHADER_PRESETS[0];
  return { preset: def.id, hidden: false, params: { ...def.defaults } };
}

export function parseShaderAttr(raw: unknown): ShaderSpec | null {
  if (typeof raw !== "string" || !raw.trim()) return null;
  try {
    const obj = JSON.parse(raw) as Partial<ShaderSpec>;
    if (!obj || typeof obj.preset !== "string") return null;
    const def = SHADER_BY_ID[obj.preset as ShaderPresetId];
    if (!def) return null;
    const p = (obj.params ?? {}) as Partial<ShaderParams>;
    const numClamp = (v: unknown, min: number, max: number, fallback: number) => {
      const n = Number(v);
      return Number.isFinite(n) ? Math.max(min, Math.min(max, n)) : fallback;
    };
    const hexOr = (v: unknown, fallback: string) =>
      typeof v === "string" && /^#[0-9a-f]{3,8}$/i.test(v.trim()) ? v.trim() : fallback;
    return {
      preset: def.id,
      hidden: Boolean(obj.hidden),
      params: {
        intensity: numClamp(p.intensity, 0, 100, def.defaults.intensity),
        scale: numClamp(p.scale, 0.2, 4, def.defaults.scale),
        grain: numClamp(p.grain, 0, 100, def.defaults.grain),
        refraction: numClamp(p.refraction, 0, 100, def.defaults.refraction),
        speed: numClamp(p.speed, 0, 2, def.defaults.speed),
        seed: numClamp(p.seed, 1, 999, def.defaults.seed),
        colorA: hexOr(p.colorA, def.defaults.colorA),
        colorB: hexOr(p.colorB, def.defaults.colorB),
      },
    };
  } catch {
    return null;
  }
}

export function formatShaderAttr(spec: ShaderSpec | null): string | null {
  if (!spec) return null;
  return JSON.stringify({
    preset: spec.preset,
    ...(spec.hidden ? { hidden: true } : {}),
    params: spec.params,
  });
}
