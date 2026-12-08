// Website Canvas illustration helpers: serialize selected <svg> vectors to the Illustration Store,
// trace raster images into editable vector SVG layers, and insert presets straight onto the canvas.
import { ed } from "./state.ts";
import type { Layer } from "../lib/types.ts";
import { SVG_TAGS, api, elOf, toast } from "./core.ts";
import { buildNodeEl, render } from "./render.ts";
import { zoomCmd } from "./view.ts";
import { defaultArtStructForPreset } from "../playground/artstruct.ts";

/** Find the enclosing (or single direct child) <svg> layer id for a selection. */
export function findTargetVectorSvgId(nodeId: string | null | undefined = ed.sel): string | null {
  const S = ed.S;
  if (!S || !nodeId) return null;
  let cur: Layer | undefined = S.nodes[nodeId];
  while (cur) {
    if (cur.tag === "svg") return cur.id;
    if (!SVG_TAGS.has(cur.tag)) break;
    cur = cur.parentId ? S.nodes[cur.parentId] : undefined;
  }
  const node = S.nodes[nodeId];
  if (node?.children?.length) {
    const directSvgs = node.children.filter((cid) => S.nodes[cid]?.tag === "svg");
    if (directSvgs.length === 1) return directSvgs[0];
  }
  return null;
}

export function canSaveIllustrationSelection(): boolean {
  return Boolean(findTargetVectorSvgId(ed.sel));
}

function kebabStyleProp(k: string): string {
  return k.startsWith("--") ? k : k.replace(/[A-Z]/g, (m) => `-${m.toLowerCase()}`);
}

const SVG_STYLE_TO_ATTR = new Set([
  "fill",
  "fillOpacity",
  "fillRule",
  "stroke",
  "strokeWidth",
  "strokeLinecap",
  "strokeLinejoin",
  "strokeDasharray",
  "strokeDashoffset",
  "strokeOpacity",
  "opacity",
  "color",
]);

function cloneStandaloneSvgElement(nodeId: string): Element | null {
  const S = ed.S;
  const n = S?.nodes[nodeId];
  if (!S || !n) return null;
  const el = buildNodeEl(S.nodes, nodeId);
  el.removeAttribute("data-node-id");
  el.removeAttribute("class");
  const extraStyles: string[] = [];
  for (const [k, rawVal] of Object.entries(n.styles || {})) {
    const val = String(rawVal ?? "").trim();
    if (!val) continue;
    if (SVG_STYLE_TO_ATTR.has(k)) {
      const attr = kebabStyleProp(k);
      if (!el.hasAttribute(attr)) el.setAttribute(attr, val);
    } else if (n.tag !== "svg" || (k !== "position" && k !== "left" && k !== "top")) {
      extraStyles.push(`${kebabStyleProp(k)}:${val}`);
    }
  }
  if (extraStyles.length) {
    const prev = el.getAttribute("style");
    el.setAttribute("style", prev ? `${prev};${extraStyles.join(";")}` : extraStyles.join(";"));
  }
  const childEls = [...el.children];
  el.innerHTML = "";
  for (let i = 0; i < (n.children || []).length; i++) {
    const childClone = cloneStandaloneSvgElement(n.children[i]);
    if (childClone) el.appendChild(childClone);
    else if (childEls[i]) el.appendChild(childEls[i]);
  }
  return el;
}

function parseSizePx(raw: unknown, fallback: number): number {
  const num = parseFloat(String(raw ?? ""));
  return Number.isFinite(num) && num > 0 ? Math.round(num) : fallback;
}

/** Serialize the selected vector <svg> node as standalone portable SVG markup. */
export function serializeNodeAsSVG(
  nodeId: string | null | undefined = ed.sel,
): { name: string; width: number; height: number; svgMarkup: string } | null {
  const svgId = findTargetVectorSvgId(nodeId);
  const S = ed.S;
  if (!svgId || !S?.nodes[svgId]) return null;
  const n = S.nodes[svgId];
  const el = cloneStandaloneSvgElement(svgId);
  if (!el) return null;

  let width = parseSizePx(n.styles?.width ?? n.attrs?.width, 0);
  let height = parseSizePx(n.styles?.height ?? n.attrs?.height, 0);
  const vbRaw = String(el.getAttribute("viewBox") || "").trim();
  if (vbRaw) {
    const parts = vbRaw.split(/[\s,]+/).map(Number);
    if (parts.length === 4 && parts.every(Number.isFinite) && parts[2] > 0 && parts[3] > 0) {
      if (!width) width = Math.round(parts[2]);
      if (!height) height = Math.round(parts[3]);
    }
  }
  if (!width || !height) {
    const rect = elOf(svgId)?.getBoundingClientRect();
    if (rect && rect.width > 0 && rect.height > 0 && ed.view.z > 0) {
      width ||= Math.round(rect.width / ed.view.z);
      height ||= Math.round(rect.height / ed.view.z);
    }
  }
  width = Math.max(16, Math.min(4096, width || 512));
  height = Math.max(16, Math.min(4096, height || 512));

  el.setAttribute("xmlns", "http://www.w3.org/2000/svg");
  if (!el.getAttribute("viewBox")) el.setAttribute("viewBox", `0 0 ${width} ${height}`);
  el.setAttribute("width", String(width));
  el.setAttribute("height", String(height));

  const svgMarkup = new XMLSerializer().serializeToString(el);
  return { name: n.name || "Vector Illustration", width, height, svgMarkup };
}

/** Save the currently selected Website Canvas vector <svg> directly to the Illustration Store. */
export async function saveSelectionToIllustrationStore(): Promise<boolean> {
  const art = serializeNodeAsSVG(ed.sel);
  if (!art) {
    toast("Select a vector SVG layer to save to Illustration Store");
    return false;
  }
  const saved = (await api("POST", "/api/illustrations", {
    name: art.name,
    kind: "vector",
    width: art.width,
    height: art.height,
    svgMarkup: art.svgMarkup,
  })) as { id?: string; name?: string } | null;
  if (!saved?.id) return false;
  window.weft?.events.dispatchEvent(new CustomEvent("illustrations", { detail: { action: "save", id: saved.id, name: saved.name } }));
  invalidateIllustrationsCatalog();
  toast(`Saved "${saved.name || art.name}" to Illustration Store`);
  return true;
}

async function resolveCanvasInsertParent(width = 640, height = 640, title = "Illustrations"): Promise<string | null> {
  const S = ed.S;
  if (!S) return null;
  const selNode = ed.sel ? S.nodes[ed.sel] : null;
  if (selNode) {
    let cur: typeof selNode | undefined = selNode;
    if (cur.tag === "img" || SVG_TAGS.has(cur.tag)) {
      while (cur && (cur.tag === "img" || SVG_TAGS.has(cur.tag))) {
        cur = cur.parentId ? S.nodes[cur.parentId] : undefined;
      }
      if (cur && cur.id !== S.rootId) return cur.id;
    } else if (cur.id !== S.rootId) {
      return cur.id;
    }
  }
  const existingAb = S.nodes[S.rootId]?.children?.[0];
  if (existingAb) return existingAb;

  const ab = (await api("POST", "/api/nodes", {
    parentId: S.rootId,
    tag: "div",
    name: title,
    styles: {
      position: "absolute",
      left: 0,
      top: 0,
      width: Math.max(400, width),
      height: Math.max(400, height),
      backgroundColor: "#ffffff",
      display: "flex",
      alignItems: "center",
      justifyContent: "center",
    },
  })) as { id?: string } | null;
  return ab?.id || S.rootId;
}

/** Insert raw clean <svg> markup directly onto the active Website Canvas as editable vector layers. */
export async function insertSvgOntoCanvas(svgMarkup: string, title = "Vector Illustration"): Promise<string | null> {
  if (!ed.S) {
    toast("Open a website project first");
    return null;
  }
  const mW = /\bwidth=["'](\d+)/i.exec(svgMarkup);
  const mH = /\bheight=["'](\d+)/i.exec(svgMarkup);
  const parentId = await resolveCanvasInsertParent(mW ? Number(mW[1]) : 640, mH ? Number(mH[1]) : 640, title);
  if (!parentId) return null;

  const res = (await api("POST", "/api/nodes/html", {
    parentId,
    html: svgMarkup,
  })) as { created?: Array<{ id: string; tag: string; name: string }> } | null;
  const createdId = res?.created?.[0]?.id || null;
  if (!createdId) return null;

  ed.pendingSel = createdId;
  render();
  requestAnimationFrame(() => zoomCmd("selection"));
  return createdId;
}

/** Generate a clean deterministic art-struct vector preset straight onto the Website Canvas. */
export async function insertPresetVectorOntoCanvas(presetId: string): Promise<boolean> {
  if (!ed.S) {
    toast("Open a website project first");
    return false;
  }
  const w = presetId === "hero-vector" ? 1200 : presetId === "spot-vector" ? 420 : 600;
  const h = presetId === "hero-vector" ? 680 : presetId === "spot-vector" ? 420 : 800;
  const labels: Record<string, string> = {
    "editorial-color": "Editorial Color Vector",
    "editorial-ink": "Editorial Ink Vector",
    "spot-vector": "Spot Illustration",
    "hero-vector": "Hero Vector Scene",
  };
  const title = labels[presetId] || "Vector Illustration";
  const spec = defaultArtStructForPreset(presetId, w, h, title);
  const res = (await api("POST", "/api/illustrations/art-struct/compile", { spec })) as {
    compiled?: { painterlySvg?: string };
  } | null;
  const svg = res?.compiled?.painterlySvg;
  if (!svg) return false;
  const nodeId = await insertSvgOntoCanvas(svg, title);
  if (nodeId) toast(`Generated "${title}" on canvas · edit paths or Save to Store`);
  return Boolean(nodeId);
}

/** Pick a raster PNG/JPEG/GIF/WebP file, trace it into crisp SVG paths, and insert onto the Website Canvas. */
export function promptTraceImageToCanvas(mode: "color" | "mono" = "color") {
  if (!ed.S) {
    toast("Open a website project first");
    return;
  }
  const input = document.createElement("input");
  input.type = "file";
  input.accept = "image/png,image/jpeg,image/webp,image/gif";
  input.onchange = () => {
    const file = input.files?.[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = async () => {
      const dataUrl = String(reader.result || "");
      if (!dataUrl) return;
      const baseName = file.name.replace(/\.[^.]+$/, "") || "Traced Vector";
      toast(`Tracing "${baseName}" to ${mode === "mono" ? "monochrome" : "color"} SVG…`);
      const res = (await api("POST", "/api/illustrations/art-struct/trace", {
        imageData: dataUrl,
        name: baseName,
        mode,
        colors: 6,
        transparent: true,
        save: false,
      })) as { compiled?: { painterlySvg?: string } } | null;
      const svg = res?.compiled?.painterlySvg;
      if (!svg) return;
      const nodeId = await insertSvgOntoCanvas(svg, baseName);
      if (nodeId) toast(`Inserted "${baseName}" SVG · click Save to Store when ready`);
    };
    reader.readAsDataURL(file);
  };
  input.click();
}

export type IllustrationMeta = {
  id: string;
  name: string;
  kind: string;
  tags?: string[];
  width: number;
  height: number;
  updatedAt?: string;
  compositeUrl?: string;
  previewUrl?: string;
  previewSvg?: string;
  layerCount: number;
};

let catalogCache: IllustrationMeta[] | null = null;
let catalogInflight: Promise<IllustrationMeta[]> | null = null;

/** Invalidate the shared Illustration Store catalog cache after mutations or server events. */
export function invalidateIllustrationsCatalog() {
  catalogCache = null;
}

/** Load Illustration Store metadata, coalescing concurrent mounts and reusing cached responses. */
export async function fetchIllustrationsCatalog(force = false): Promise<IllustrationMeta[]> {
  if (!force && catalogCache) return catalogCache;
  if (!force && catalogInflight) return catalogInflight;
  const req = (api("GET", "/api/illustrations") as Promise<IllustrationMeta[] | null>)
    .then((list) => {
      const next = Array.isArray(list) ? list : [];
      catalogCache = next;
      return next;
    })
    .catch(() => catalogCache ?? [])
    .finally(() => {
      if (catalogInflight === req) catalogInflight = null;
    });
  catalogInflight = req;
  return req;
}
