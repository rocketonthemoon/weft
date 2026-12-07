// Components (left panel → Components tab, ComponentsPanel.svelte): make one from a layer, place instances of it,
// detach one instance, delete one. An instance is a copy of the component's layers that follows edits to the
// component; its root layer carries componentId, the layers inside it also carry componentRootId.
import { ed } from "./state.ts";
import { api, nodeOf, selectedIds, toast } from "./core.ts";
import { select, selectMany } from "./selection.ts";
import { confirmAction, promptText } from "./modals.ts";
import type { ComponentTree, Layer } from "../lib/types.ts";

/** instances: every instance root in the project; here: those on the page shown. */
export type ComponentRow = { id: string, name: string, layers: number, instances: string[], here: string[], current: boolean };

/** The root of the instance a layer belongs to (itself when it is the root), or null when it is in none. */
export function instanceRootOf(id: string | null | undefined): string | null {
  const n = nodeOf(id);
  if (!n || !n.componentId) return null;
  return n.componentRootId && nodeOf(n.componentRootId) ? n.componentRootId : n.id;
}

const isInstanceRoot = (n: Layer) => Boolean(n.componentId && !n.componentRootId);

/** The artboard a layer sits in (itself when it is one). */
function artboardOf(id: string | null): string | null {
  const S = ed.S;
  if (!S) return null;
  for (let cur = nodeOf(id); cur; cur = nodeOf(cur.parentId)) if (cur.parentId === S.rootId) return cur.id;
  return null;
}

/** Where Insert puts an instance: the selected artboard (or the one the selection is in), else the page's first artboard. */
export function insertTarget(): string | null {
  const S = ed.S;
  if (!S) return null;
  return artboardOf(ed.sel) || S.nodes[S.rootId]?.children[0] || null;
}

export function componentsModel() {
  const S = ed.S;
  if (!S) return { rows: [] as ComponentRow[], canCreate: false, canInsert: false, selectedName: "" };
  const roots = new Map<string, string[]>();
  for (const n of Object.values(S.nodes)) {
    if (!isInstanceRoot(n)) continue;
    const list = roots.get(n.componentId as string) ?? [];
    list.push(n.id);
    roots.set(n.componentId as string, list);
  }
  const current = nodeOf(instanceRootOf(ed.sel))?.componentId;
  const count = (t: ComponentTree): number => 1 + (t.children || []).reduce((s, c) => s + count(c), 0);
  const onPage = (id: string) => { let n = nodeOf(id); while (n?.parentId) n = nodeOf(n.parentId); return n?.id === S.rootId; };
  const rows: ComponentRow[] = Object.values(S.components || {})
    .map((c) => {
      const instances = roots.get(c.id) ?? [];
      return { id: c.id, name: c.name || c.id, layers: c.tree ? count(c.tree) : 0, instances, here: instances.filter(onPage), current: c.id === current };
    })
    .sort((a, b) => a.name.localeCompare(b.name));
  const one = selectedIds().length === 1 ? nodeOf(ed.sel) : undefined;
  return {
    rows,
    canCreate: Boolean(one && one.parentId !== S.rootId && !one.componentId),
    canInsert: Boolean(insertTarget()),
    selectedName: one?.name ?? "",
  };
}

/** A component name the server accepts (starts with a letter; letters, digits, - and _), from a layer's name. */
export function componentNameFrom(name: string): string {
  const words = name.replace(/[^A-Za-z0-9]+/g, " ").trim().split(/\s+/).filter(Boolean);
  const pascal = words.map((w) => w[0].toUpperCase() + w.slice(1)).join("");
  const cleaned = pascal.replace(/^[^A-Za-z]+/, "");
  return cleaned || "Component";
}

/** Makes a component from the selected layer: the layer becomes its first instance. */
export async function createComponentFromSelection(): Promise<string | null> {
  const n = selectedIds().length === 1 ? nodeOf(ed.sel) : undefined;
  if (!n || !ed.S) { toast("Select one layer to make a component"); return null; }
  if (n.parentId === ed.S.rootId) { toast("An artboard can't be a component. Select a layer inside it"); return null; }
  if (n.componentId) { toast("This layer is already part of a component"); return null; }
  const taken = new Set(Object.keys(ed.S.components || {}));
  let suggestion = componentNameFrom(n.name);
  for (let i = 2; taken.has(suggestion); i++) suggestion = `${componentNameFrom(n.name)}${i}`;
  const raw = await promptText("Component name", suggestion, { message: "Letters, digits, - or _, starting with a letter.", okText: "Create" });
  const name = raw?.trim();
  if (!name) return null;
  const res = await api("POST", "/api/components", { name, nodeId: n.id });
  if (!res) return null;
  toast(`Created component ${res.name || name}`);
  window.weft.events.dispatchEvent(new CustomEvent("left-tab", { detail: "components" }));
  return res.id as string;
}

/** A positioned component would land on top of its other instances: step the new one down and right until it's clear. */
function placement(id: string, parentId: string) {
  const tree = ed.S?.components?.[id]?.tree;
  if (!tree || tree.styles?.position !== "absolute") return undefined;
  const at = (v: unknown) => parseFloat(String(v ?? "0")) || 0;
  const taken = new Set((nodeOf(parentId)?.children || []).map(nodeOf).filter((n) => n?.componentId === id && !n.componentRootId)
    .map((n) => `${at(n!.styles.left)},${at(n!.styles.top)}`));
  let left = at(tree.styles.left), top = at(tree.styles.top);
  while (taken.has(`${left},${top}`)) { left += 24; top += 24; }
  return { [tree.key]: { styles: { left: `${left}px`, top: `${top}px` } } };
}

/** Places an instance in the selected artboard (or the page's first artboard) and selects it. */
export async function insertComponent(id: string): Promise<string | null> {
  const parentId = insertTarget();
  if (!parentId) { toast("Add an artboard first"); return null; }
  const res = await api("POST", `/api/components/${encodeURIComponent(id)}/instances`, { parentId, overrides: placement(id, parentId) });
  if (!res?.id) return null;
  select(res.id);
  return res.id as string;
}

/** Turns the instance around a layer back into plain layers; the component and its other instances stay. */
export async function detachInstance(id: string | null = ed.sel): Promise<boolean> {
  const root = instanceRootOf(id);
  if (!root) { toast("This layer isn't a component instance"); return false; }
  const res = await api("POST", `/api/nodes/${encodeURIComponent(root)}/detach`);
  if (!res) return false;
  toast(`Detached from ${res.component}`);
  return true;
}

/** Deletes a component. Its instances stay on the canvas as plain layers. */
export async function deleteComponent(id: string): Promise<boolean> {
  const name = ed.S?.components?.[id]?.name || id;
  const n = componentsModel().rows.find((r) => r.id === id)?.instances.length ?? 0;
  const ok = await confirmAction(
    n ? `Delete ${name}? Its ${n === 1 ? "instance stays" : `${n} instances stay`} on the canvas as plain layers.` : `Delete ${name}?`,
    { title: "Delete component", okText: "Delete", danger: true },
  );
  if (!ok) return false;
  return Boolean(await api("DELETE", `/api/components/${encodeURIComponent(id)}`));
}

/** Selects the component's instances on the page shown. */
export function selectInstances(id: string) {
  const rows = componentsModel().rows.find((r) => r.id === id)?.here ?? [];
  if (!rows.length) { toast("No instances on this page"); return; }
  if (rows.length === 1) select(rows[0]);
  else selectMany(rows, rows[0]);
}
