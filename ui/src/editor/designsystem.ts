// The project's design system outside its root CSS (page panel → Icons, and the Styles section's import / export):
// SVG icons agents and people place by name, W3C design tokens in and out, and copying another project's styles.
import { ed } from "./state.ts";
import { api, errMsg, nodeOf, toast } from "./core.ts";
import { select } from "./selection.ts";
import { confirmAction } from "./modals.ts";
import { insertTarget } from "./components.ts";
import type { Icon, IconNode } from "../lib/types.ts";

const esc = (s: string) => s.replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c] as string);
const kebab = (k: string) => k.replace(/[A-Z]/g, (c) => `-${c.toLowerCase()}`);
const attrsOf = (attrs: Record<string, string> | undefined, styles: Record<string, string> | undefined) => {
  let out = Object.entries(attrs || {}).map(([k, v]) => ` ${esc(k)}="${esc(String(v))}"`).join("");
  const css = Object.entries(styles || {}).map(([k, v]) => `${kebab(k)}:${v}`).join(";");
  if (css) out += ` style="${esc(css)}"`;
  return out;
};
const nodeSvg = (n: IconNode): string => `<${n.tag}${attrsOf(n.attrs, n.styles)}>${(n.children || []).map(nodeSvg).join("")}</${n.tag}>`;

/** The icon as SVG markup for a preview tile (the server sanitised its shapes when it was registered). */
export function iconSvg(icon: Icon): string {
  const attrs = { ...icon.attrs };
  delete attrs.width; // the tile sizes it
  delete attrs.height;
  return `<svg xmlns="http://www.w3.org/2000/svg"${icon.viewBox ? ` viewBox="${esc(icon.viewBox)}"` : ""}${attrsOf(attrs, undefined)} width="100%" height="100%">${(icon.children || []).map(nodeSvg).join("")}</svg>`;
}

export function iconsModel() {
  const list = Object.values(ed.S?.icons || {}).sort((a, b) => a.name.localeCompare(b.name));
  return { icons: list.map((i) => ({ name: i.name, svg: iconSvg(i) })), canInsert: Boolean(insertTarget()) };
}

/** An icon name the server accepts, from a file name ("Arrow Right.svg" → "arrow-right"). */
export function iconNameFrom(fileName: string) {
  const base = fileName.replace(/\.svg$/i, "").toLowerCase().replace(/[^a-z0-9_-]+/g, "-").replace(/^[-_]+|[-_]+$/g, "").slice(0, 64);
  return base || "icon";
}

/** Registers .svg files as icons, named after the files (an existing name is replaced). */
export async function addIconFiles(files: FileList | File[]) {
  const list = [...files].filter((f) => /\.svg$/i.test(f.name) || f.type === "image/svg+xml");
  if (!list.length) { toast("Choose .svg files"); return false; }
  const icons = await Promise.all(list.map(async (f) => ({ name: iconNameFrom(f.name), svg: await f.text() })));
  const res = await api("POST", "/api/icons", { icons });
  if (!res) return false;
  toast(icons.length === 1 ? `Added icon ${icons[0].name}` : `Added ${icons.length} icons`);
  return true;
}

/** Places an icon (24×24) in the selected artboard, or the page's first one, and selects it. */
export async function insertIcon(name: string) {
  const parentId = insertTarget();
  if (!parentId) { toast("Add an artboard first"); return null; }
  // Step down and right past icons already at the spot, so a second click doesn't hide under the first.
  const taken = new Set((nodeOf(parentId)?.children || []).map(nodeOf).filter((n) => n?.tag === "svg").map((n) => `${n!.styles.left},${n!.styles.top}`));
  let at = 24;
  while (taken.has(`${at}px,${at}px`)) at += 32;
  const res = await api("POST", `/api/icons/${encodeURIComponent(name)}/instances`, { parentId, left: at, top: at });
  const id = res?.created?.[0]?.id;
  if (id) select(id);
  return id ?? null;
}

export async function deleteIcon(name: string) {
  if (!(await confirmAction(`Delete the icon ${name}? Copies already on the canvas stay.`, { title: "Delete icon", okText: "Delete", danger: true }))) return false;
  return Boolean(await api("DELETE", `/api/icons/${encodeURIComponent(name)}`));
}

// ---- design tokens (W3C format: { "color": { "primary": { "$value": "#…", "$type": "color" } } })

/** Downloads the root variables as a W3C design tokens file. */
export async function exportTokens() {
  const tokens = await api("GET", "/api/tokens");
  if (!tokens) return;
  const slug = (ed.S?.name || "project").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "") || "project";
  const href = URL.createObjectURL(new Blob([JSON.stringify(tokens, null, 2) + "\n"], { type: "application/json" }));
  const a = Object.assign(document.createElement("a"), { href, download: `${slug}.tokens.json` });
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(href), 1000);
  toast(`Exported ${slug}.tokens.json`);
}

/** Reads a design tokens file into the root variables (merged with the ones there). */
export async function importTokensFile(file: File) {
  let tokens: unknown;
  try {
    tokens = JSON.parse(await file.text());
  } catch (err) {
    toast(`${file.name} isn't valid JSON: ${errMsg(err)}`);
    return false;
  }
  const res = await api("POST", "/api/tokens", { tokens, mode: "merge" });
  if (!res) return false;
  const n = typeof res.imported === "number" ? res.imported : Object.keys(res.vars || {}).length;
  toast(n ? `Imported ${n} token${n === 1 ? "" : "s"} as variables` : "Imported design tokens");
  return true;
}

// ---- styles from another project

/** The other projects whose root CSS can be imported. */
export function otherProjects() {
  return (ed.projects || []).filter((p) => p.id !== ed.S?.id).map((p) => ({ id: p.id, name: p.name }));
}

/** Copies another project's variables and classes into this one (existing names are overwritten, others kept). */
export async function importStylesFrom(projectId: string, varsOnly = false) {
  const res = await api("POST", "/api/root-css/import", { sourceProjectId: projectId, mode: "merge", varsOnly });
  if (!res) return false;
  const from = (ed.projects || []).find((p) => p.id === projectId)?.name || "the project";
  toast(`Imported ${varsOnly ? "variables" : "styles"} from ${from}`);
  return true;
}
