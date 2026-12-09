// Fonts: CSS font stacks for family names, Google/system catalog loading, favorites, preview batching, and uploads.
import { ed } from "./state.ts";
import { GENERIC_FONTS, api, toast } from "./core.ts";
import { store } from "../lib/storage.ts";
import type { FontCatalog } from "../lib/types.ts";

export function fontStack(value: unknown) {
  const t = String(value || "").trim();
  if (!t || t.includes(",") || /^var\(/i.test(t)) return t;
  const name = t.replace(/^['"]|['"]$/g, "");
  if (GENERIC_FONTS.includes(name.toLowerCase())) return name.toLowerCase();
  const lib = ed.fontLib.find((f) => f.family.toLowerCase() === name.toLowerCase());
  const fam = lib ? lib.family : name;
  return `'${fam}', ${/mono|code/i.test(fam) ? "ui-monospace, monospace" : "system-ui, sans-serif"}`;
}

// The <datalist> and typography popovers listen to this event.
export function renderFontList() {
  window.weft.events.dispatchEvent(new Event("fonts"));
}

let catalogPromise: Promise<FontCatalog | null> | null = null;
export async function ensureFontCatalog(force = false): Promise<FontCatalog | null> {
  if (!force && ed.fontCatalog) return ed.fontCatalog;
  if (!force && catalogPromise) return catalogPromise;
  ed.fontCatalogLoading = true;
  renderFontList();
  catalogPromise = (api(force ? "POST" : "GET", force ? "/api/fonts/catalog/refresh" : "/api/fonts/catalog") as Promise<FontCatalog | null>)
    .then((cat) => {
      if (cat && typeof cat === "object") {
        ed.fontCatalog = cat;
      }
      return ed.fontCatalog;
    })
    .catch(() => ed.fontCatalog)
    .finally(() => {
      ed.fontCatalogLoading = false;
      catalogPromise = null;
      renderFontList();
    });
  return catalogPromise;
}

export function refreshFontCatalog(): Promise<FontCatalog | null> {
  return ensureFontCatalog(true);
}

export function toggleFavoriteFont(family: string): boolean {
  const clean = family.trim();
  if (!clean) return false;
  const idx = ed.favFonts.findIndex((f) => f.toLowerCase() === clean.toLowerCase());
  let added = false;
  if (idx >= 0) {
    ed.favFonts = [...ed.favFonts.slice(0, idx), ...ed.favFonts.slice(idx + 1)];
  } else {
    ed.favFonts = [...ed.favFonts, clean];
    added = true;
  }
  store.set("weft:fav-fonts", JSON.stringify(ed.favFonts));
  renderFontList();
  return added;
}

const previewLoaded = new Set<string>();
const previewPending = new Set<string>();
let previewTimer: ReturnType<typeof setTimeout> | 0 = 0;

function flushFontPreviews() {
  previewTimer = 0;
  if (typeof document === "undefined" || previewPending.size === 0) return;
  const batch = [...previewPending].slice(0, 14);
  for (const fam of batch) {
    previewPending.delete(fam);
    previewLoaded.add(fam.toLowerCase());
  }
  if (previewPending.size > 0) {
    previewTimer = setTimeout(flushFontPreviews, 90);
  }
  const chars = [...new Set(batch.join("") + " ")].join("");
  const famQuery = batch.map((f) => `family=${encodeURIComponent(f).replace(/%20/g, "+")}`).join("&");
  const href = `https://fonts.googleapis.com/css2?${famQuery}&text=${encodeURIComponent(chars)}&display=swap`;
  const link = document.createElement("link");
  link.rel = "stylesheet";
  link.href = href;
  link.dataset.weftFontPreview = "1";
  document.head.append(link);
}

export function queueFontPreview(family: string) {
  const clean = family.trim();
  if (!clean) return;
  const lower = clean.toLowerCase();
  if (previewLoaded.has(lower) || ed.fontLib.some((f) => f.family.toLowerCase() === lower)) return;
  previewPending.add(clean);
  if (!previewTimer) {
    previewTimer = setTimeout(flushFontPreviews, 60);
  }
}

const googleAddPending = new Map<string, Promise<unknown>>();
export async function selectGoogleFont(family: string): Promise<void> {
  const clean = family.trim();
  if (!clean) return;
  const lower = clean.toLowerCase();
  if (ed.fontLib.some((f) => f.family.toLowerCase() === lower)) return;
  if (ed.fontCatalog?.system?.some((s) => s.family.toLowerCase() === lower)) return;
  if (!ed.fontCatalog?.google?.some((g) => g.family.toLowerCase() === lower)) return;
  let pending = googleAddPending.get(lower);
  if (!pending) {
    pending = api("POST", "/api/fonts/google", { family: clean }).finally(() => {
      googleAddPending.delete(lower);
    });
    googleAddPending.set(lower, pending);
  }
  await pending;
}

const readAsBase64 = (file: File): Promise<string> => new Promise((resolve, reject) => {
  const r = new FileReader();
  r.onload = () => resolve(String(r.result).split(",")[1] || "");
  r.onerror = () => reject(r.error);
  r.readAsDataURL(file);
});

export async function uploadFonts(files: File[]) {
  let ok = 0;
  for (const file of files) {
    const res = await api("POST", "/api/fonts", { fileName: file.name, data: await readAsBase64(file) });
    if (res) ok += 1;
  }
  if (ok) toast(`Added ${ok} font file${ok > 1 ? "s" : ""}`);
}
