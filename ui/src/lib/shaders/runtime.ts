// Standalone shared WebGL fragment-shader runtime & bounded LRU texture/compositor manager.
// Uses ONE shared WebGL context (with graceful 2D fallback if GL is disabled) and blits crisp
// rendered frames to lightweight 2D canvas overlays pinned synchronously to transformed canvas nodes.
import { SHADER_BY_ID, SHADER_VERTEX_GLSL, parseShaderAttr, type ShaderPresetId, type ShaderSpec } from "./presets.ts";
import { parseColorRgba } from "../cssfx.ts";
import type { Layer } from "../types.ts";

type CompiledProgram = {
  program: WebGLProgram;
  uTex: WebGLUniformLocation | null;
  uHasTex: WebGLUniformLocation | null;
  uRes: WebGLUniformLocation | null;
  uTime: WebGLUniformLocation | null;
  uIntensity: WebGLUniformLocation | null;
  uScale: WebGLUniformLocation | null;
  uGrain: WebGLUniformLocation | null;
  uRefraction: WebGLUniformLocation | null;
  uSeed: WebGLUniformLocation | null;
  uColorA: WebGLUniformLocation | null;
  uColorB: WebGLUniformLocation | null;
};

type CachedTexture = {
  tex: WebGLTexture;
  sig: string;
  lastUsed: number;
};

const MAX_TEXTURE_CACHE = 48;

function colorToVec3(c: string): [number, number, number] {
  const rgba = parseColorRgba(c);
  if (!rgba) return [1, 1, 1];
  return [rgba.r / 255, rgba.g / 255, rgba.b / 255];
}

class SharedShaderEngine {
  private glCanvas: HTMLCanvasElement | null = null;
  private gl: WebGLRenderingContext | null = null;
  private glUnavailable = false;
  private quadBuf: WebGLBuffer | null = null;
  private programs = new Map<ShaderPresetId, CompiledProgram>();
  private textures = new Map<string, CachedTexture>();
  private imgCache = new Map<string, HTMLImageElement | "loading" | "error">();
  private tick = 0;

  private ensureGl(): WebGLRenderingContext | null {
    if (this.glUnavailable || typeof document === "undefined") return null;
    if (this.gl && !this.gl.isContextLost()) return this.gl;
    try {
      const c = this.glCanvas || document.createElement("canvas");
      c.width = 256;
      c.height = 256;
      const ctx = (c.getContext("webgl", { alpha: true, premultipliedAlpha: false, preserveDrawingBuffer: true }) ||
        c.getContext("experimental-webgl", { alpha: true, premultipliedAlpha: false, preserveDrawingBuffer: true })) as WebGLRenderingContext | null;
      if (!ctx) {
        this.glUnavailable = true;
        return null;
      }
      this.glCanvas = c;
      this.gl = ctx;
      this.programs.clear();
      this.textures.clear();
      const buf = ctx.createBuffer();
      ctx.bindBuffer(ctx.ARRAY_BUFFER, buf);
      ctx.bufferData(ctx.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), ctx.STATIC_DRAW);
      this.quadBuf = buf;
      return ctx;
    } catch {
      this.glUnavailable = true;
      return null;
    }
  }

  private getProgram(id: ShaderPresetId): CompiledProgram | null {
    const gl = this.ensureGl();
    if (!gl) return null;
    const hit = this.programs.get(id);
    if (hit) return hit;
    const def = SHADER_BY_ID[id];
    if (!def) return null;

    const compile = (type: number, src: string) => {
      const sh = gl.createShader(type);
      if (!sh) return null;
      gl.shaderSource(sh, src);
      gl.compileShader(sh);
      if (!gl.getShaderParameter(sh, gl.COMPILE_STATUS)) {
        gl.deleteShader(sh);
        return null;
      }
      return sh;
    };

    const vs = compile(gl.VERTEX_SHADER, SHADER_VERTEX_GLSL);
    const fs = compile(gl.FRAGMENT_SHADER, def.fragmentGlsl);
    if (!vs || !fs) {
      if (vs) gl.deleteShader(vs);
      if (fs) gl.deleteShader(fs);
      return null;
    }

    const prog = gl.createProgram();
    if (!prog) return null;
    gl.attachShader(prog, vs);
    gl.attachShader(prog, fs);
    gl.linkProgram(prog);
    gl.deleteShader(vs);
    gl.deleteShader(fs);
    if (!gl.getProgramParameter(prog, gl.LINK_STATUS)) {
      gl.deleteProgram(prog);
      return null;
    }

    const out: CompiledProgram = {
      program: prog,
      uTex: gl.getUniformLocation(prog, "u_tex"),
      uHasTex: gl.getUniformLocation(prog, "u_hasTex"),
      uRes: gl.getUniformLocation(prog, "u_res"),
      uTime: gl.getUniformLocation(prog, "u_time"),
      uIntensity: gl.getUniformLocation(prog, "u_intensity"),
      uScale: gl.getUniformLocation(prog, "u_scale"),
      uGrain: gl.getUniformLocation(prog, "u_grain"),
      uRefraction: gl.getUniformLocation(prog, "u_refraction"),
      uSeed: gl.getUniformLocation(prog, "u_seed"),
      uColorA: gl.getUniformLocation(prog, "u_colorA"),
      uColorB: gl.getUniformLocation(prog, "u_colorB"),
    };
    this.programs.set(id, out);
    return out;
  }

  requestImage(url: string, onReady?: () => void): HTMLImageElement | null {
    const clean = url.trim();
    if (!clean) return null;
    const hit = this.imgCache.get(clean);
    if (hit instanceof HTMLImageElement) return hit.complete && hit.naturalWidth > 0 ? hit : null;
    if (hit === "loading" || hit === "error") return null;
    this.imgCache.set(clean, "loading");
    const im = new Image();
    if (/^https?:/i.test(clean)) im.crossOrigin = "anonymous";
    im.onload = () => {
      this.imgCache.set(clean, im);
      onReady?.();
    };
    im.onerror = () => {
      this.imgCache.set(clean, "error");
    };
    im.src = clean;
    return im.complete && im.naturalWidth > 0 ? im : null;
  }

  private bindSourceTexture(gl: WebGLRenderingContext, key: string, sig: string, source: TexImageSource | null): boolean {
    if (!source) return false;
    this.tick += 1;
    let entry = this.textures.get(key);
    if (!entry) {
      if (this.textures.size >= MAX_TEXTURE_CACHE) {
        let oldestKey = "";
        let oldestTick = Infinity;
        for (const [k, v] of this.textures) {
          if (v.lastUsed < oldestTick) { oldestTick = v.lastUsed; oldestKey = k; }
        }
        if (oldestKey) {
          const dead = this.textures.get(oldestKey);
          if (dead) gl.deleteTexture(dead.tex);
          this.textures.delete(oldestKey);
        }
      }
      const tex = gl.createTexture();
      if (!tex) return false;
      entry = { tex, sig: "", lastUsed: this.tick };
      this.textures.set(key, entry);
    }
    entry.lastUsed = this.tick;
    gl.activeTexture(gl.TEXTURE0);
    gl.bindTexture(gl.TEXTURE_2D, entry.tex);
    if (entry.sig !== sig) {
      try {
        gl.pixelStorei(gl.UNPACK_FLIP_Y_WEBGL, 1);
        gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
        gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
        gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
        gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
        gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, source);
        entry.sig = sig;
      } catch {
        // Cross-origin tainted bitmap — render procedural fallback cleanly.
        return false;
      }
    }
    return true;
  }

  renderToCanvas(
    target: HTMLCanvasElement,
    width: number,
    height: number,
    spec: ShaderSpec,
    sourceKey: string,
    sourceSig: string,
    source: TexImageSource | null,
    timeSec: number,
  ) {
    const w = Math.max(2, Math.min(2048, Math.round(width)));
    const h = Math.max(2, Math.min(2048, Math.round(height)));
    if (target.width !== w) target.width = w;
    if (target.height !== h) target.height = h;
    const ctx2d = target.getContext("2d");
    if (!ctx2d) return;

    const gl = this.ensureGl();
    const prog = gl ? this.getProgram(spec.preset) : null;
    if (!gl || !prog || !this.glCanvas || !this.quadBuf) {
      // Graceful 2D fallback when WebGL is disabled in restricted environments.
      const g = ctx2d.createLinearGradient(0, 0, w, h);
      g.addColorStop(0, spec.params.colorA);
      g.addColorStop(1, spec.params.colorB);
      ctx2d.clearRect(0, 0, w, h);
      ctx2d.globalAlpha = Math.max(0.15, spec.params.intensity / 100);
      ctx2d.fillStyle = g;
      ctx2d.fillRect(0, 0, w, h);
      ctx2d.globalAlpha = 1;
      return;
    }

    if (this.glCanvas.width !== w) this.glCanvas.width = w;
    if (this.glCanvas.height !== h) this.glCanvas.height = h;
    gl.viewport(0, 0, w, h);
    gl.clearColor(0, 0, 0, 0);
    gl.clear(gl.COLOR_BUFFER_BIT);

    gl.useProgram(prog.program);
    gl.bindBuffer(gl.ARRAY_BUFFER, this.quadBuf);
    const loc = gl.getAttribLocation(prog.program, "a_pos");
    gl.enableVertexAttribArray(loc);
    gl.vertexAttribPointer(loc, 2, gl.FLOAT, false, 0, 0);

    const hasTex = this.bindSourceTexture(gl, sourceKey, sourceSig, source);
    if (prog.uTex) gl.uniform1i(prog.uTex, 0);
    if (prog.uHasTex) gl.uniform1f(prog.uHasTex, hasTex ? 1.0 : 0.0);
    if (prog.uRes) gl.uniform2f(prog.uRes, w, h);
    if (prog.uTime) gl.uniform1f(prog.uTime, timeSec * spec.params.speed);
    if (prog.uIntensity) gl.uniform1f(prog.uIntensity, spec.params.intensity / 100);
    if (prog.uScale) gl.uniform1f(prog.uScale, spec.params.scale);
    if (prog.uGrain) gl.uniform1f(prog.uGrain, spec.params.grain / 100);
    if (prog.uRefraction) gl.uniform1f(prog.uRefraction, spec.params.refraction / 100);
    if (prog.uSeed) gl.uniform1f(prog.uSeed, spec.params.seed);
    const [rA, gA, bA] = colorToVec3(spec.params.colorA);
    const [rB, gB, bB] = colorToVec3(spec.params.colorB);
    if (prog.uColorA) gl.uniform3f(prog.uColorA, rA, gA, bA);
    if (prog.uColorB) gl.uniform3f(prog.uColorB, rB, gB, bB);

    gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
    ctx2d.clearRect(0, 0, w, h);
    ctx2d.drawImage(this.glCanvas, 0, 0, w, h);
  }
}

export const shaderEngine = new SharedShaderEngine();

/** Extracts a layer's surface appearance onto a reusable canvas/image texture without cross-origin taint. */
function resolveLayerSource(
  node: Layer,
  w: number,
  h: number,
  onReady: () => void,
): { source: TexImageSource | null; sig: string } {
  if (node.tag === "img" && node.attrs?.src) {
    const im = shaderEngine.requestImage(node.attrs.src, onReady);
    if (im) return { source: im, sig: `img:${node.attrs.src}` };
  }
  const bgImg = String(node.styles?.backgroundImage || "");
  const m = /url\(\s*["']?([^"')]+)["']?\s*\)/i.exec(bgImg);
  if (m?.[1]) {
    const im = shaderEngine.requestImage(m[1], onReady);
    if (im) return { source: im, sig: `bg:${m[1]}` };
  }
  const bgColor = String(node.styles?.backgroundColor || "").trim();
  const hasGradient = /gradient\(/i.test(bgImg);
  const text = (node.text || "").trim();
  if (!bgColor && !hasGradient && !text) {
    return { source: null, sig: "none" };
  }
  const sig = `surf:${w}x${h}:${bgColor}:${bgImg}:${text}:${node.styles?.color || ""}`;
  const off = document.createElement("canvas");
  off.width = Math.max(32, Math.min(512, Math.round(w)));
  off.height = Math.max(32, Math.min(512, Math.round(h)));
  const ctx = off.getContext("2d");
  if (!ctx) return { source: null, sig };
  if (bgColor && bgColor !== "transparent") {
    ctx.fillStyle = bgColor;
    ctx.fillRect(0, 0, off.width, off.height);
  }
  if (hasGradient) {
    const grad = ctx.createLinearGradient(0, 0, off.width, off.height);
    const colors = bgImg.match(/#[0-9a-f]{3,8}|rgba?\([^)]+\)/gi);
    if (colors && colors.length >= 2) {
      colors.forEach((c, idx) => grad.addColorStop(idx / (colors.length - 1), c));
    } else {
      grad.addColorStop(0, "#4f46e5");
      grad.addColorStop(1, "#06b6d4");
    }
    ctx.fillStyle = grad;
    ctx.fillRect(0, 0, off.width, off.height);
  }
  if (text) {
    ctx.fillStyle = String(node.styles?.color || "#ffffff");
    const fs = Math.max(14, Math.min(64, Math.round(off.height * 0.28)));
    ctx.font = `600 ${fs}px Inter, system-ui, sans-serif`;
    ctx.textAlign = "center";
    ctx.textBaseline = "middle";
    ctx.fillText(text.slice(0, 28), off.width / 2, off.height / 2, off.width * 0.86);
  }
  return { source: off, sig };
}

type LayerOverlay = {
  id: string;
  canvas: HTMLCanvasElement;
  spec: ShaderSpec;
  rect: { x: number; y: number; w: number; h: number };
  borderRadius: string;
  opacity: string;
  node: Layer;
};

export class ShaderCompositor {
  private host: HTMLElement | null = null;
  private overlays = new Map<string, LayerOverlay>();
  private sourceCache = new Map<string, { sig: string; source: TexImageSource | null }>();
  private raf = 0;
  private staticTime: number | null = null;

  setHost(el: HTMLElement | null) {
    this.host = el;
  }

  setStaticTime(sec: number | null) {
    this.staticTime = sec;
  }

  sync(
    nodes: Record<string, Layer>,
    measure: (id: string) => { x: number; y: number; w: number; h: number; el: Element } | null,
  ) {
    const host = this.host;
    if (!host) return;
    const activeIds = new Set<string>();
    let anyAnimated = false;

    for (const [id, node] of Object.entries(nodes)) {
      const spec = parseShaderAttr(node.attrs?.["data-weft-shader"]);
      if (!spec || spec.hidden) continue;
      const box = measure(id);
      if (!box || box.w < 2 || box.h < 2) continue;
      activeIds.add(id);

      let item = this.overlays.get(id);
      if (!item) {
        const canvas = document.createElement("canvas");
        canvas.className = "weft-shader-canvas";
        canvas.dataset.shaderFor = id;
        host.appendChild(canvas);
        item = { id, canvas, spec, rect: { x: box.x, y: box.y, w: box.w, h: box.h }, borderRadius: "", opacity: "1", node };
        this.overlays.set(id, item);
      }

      const cs = getComputedStyle(box.el);
      item.spec = spec;
      item.node = node;
      item.rect = { x: box.x, y: box.y, w: box.w, h: box.h };
      item.borderRadius = cs.borderRadius || "0px";
      item.opacity = cs.opacity || "1";

      item.canvas.style.left = `${box.x}px`;
      item.canvas.style.top = `${box.y}px`;
      item.canvas.style.width = `${box.w}px`;
      item.canvas.style.height = `${box.h}px`;
      item.canvas.style.borderRadius = item.borderRadius;
      item.canvas.style.opacity = item.opacity;

      const def = SHADER_BY_ID[spec.preset];
      if ((def.animated || spec.params.speed > 0) && this.staticTime === null) {
        anyAnimated = true;
      }
    }

    for (const [id, item] of this.overlays) {
      if (!activeIds.has(id)) {
        item.canvas.remove();
        this.overlays.delete(id);
        this.sourceCache.delete(id);
      }
    }

    this.drawAll();
    if (anyAnimated && !this.raf) {
      const loop = () => {
        this.raf = 0;
        let keepRunning = false;
        for (const item of this.overlays.values()) {
          const def = SHADER_BY_ID[item.spec.preset];
          if ((def.animated || item.spec.params.speed > 0) && this.staticTime === null) {
            keepRunning = true;
            break;
          }
        }
        if (!keepRunning || !this.overlays.size) return;
        this.drawAll();
        this.raf = requestAnimationFrame(loop);
      };
      this.raf = requestAnimationFrame(loop);
    }
  }

  private drawAll() {
    const t = this.staticTime ?? (typeof performance !== "undefined" ? performance.now() / 1000 : 0);
    const dpr = Math.min(2, typeof window !== "undefined" ? window.devicePixelRatio || 1 : 1);
    for (const item of this.overlays.values()) {
      const pw = Math.round(item.rect.w * dpr);
      const ph = Math.round(item.rect.h * dpr);
      const srcSigCheck = `${item.node.tag}:${item.node.attrs?.src || ""}:${item.node.styles?.color || ""}:${item.node.styles?.backgroundColor || ""}:${item.node.styles?.backgroundImage || ""}:${item.node.text || ""}:${pw}x${ph}`;
      let cached = this.sourceCache.get(item.id);
      if (!cached || cached.sig !== srcSigCheck) {
        const res = resolveLayerSource(item.node, item.rect.w, item.rect.h, () => this.drawAll());
        cached = { sig: res.source ? srcSigCheck : `pending:${srcSigCheck}`, source: res.source };
        this.sourceCache.set(item.id, cached);
      }
      shaderEngine.renderToCanvas(item.canvas, pw, ph, item.spec, item.id, cached.sig, cached.source, t);
    }
  }
}

export const shaderCompositor = new ShaderCompositor();
