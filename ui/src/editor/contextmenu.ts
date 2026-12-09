// Right-click menus, as in Sketch and Figma: on a layer (canvas or Layers panel), on several layers, on empty canvas,
// and on a page (PagesList.svelte builds its own items). ContextMenu.svelte draws whichever menu is open; the items
// run the same actions as the top toolbar, inspector and shortcuts.
import { ed } from "./state.ts";
import { app, nodeOf, setSmartGuides, setSnap, snapInput, stage, toast } from "./core.ts";
import { arrange, copyExport, ctxAction, openPreview, toolbarModel } from "./inspector.ts";
import { alignContextModel } from "./guides.ts";
import { pickTarget, removeSelected, select, selectMany } from "./selection.ts";
import { zoomCmd } from "./view.ts";
import { setUiHidden } from "./chrome.ts";
import { renameRow } from "./layers.ts";
import { openNewComment } from "./comments.ts";
import { canSaveIllustrationSelection } from "./illustrations.ts";
import { createComponentFromSelection, detachInstance, instanceRootOf } from "./components.ts";

export type MenuItem = { act: string, label: string, key?: string, disabled?: boolean, danger?: boolean } | "sep";
export type Menu = { x: number, y: number, items: MenuItem[], run: (act: string) => void };

/** Opens a menu at a point in the window (ContextMenu.svelte shows it). */
export function showMenu(menu: Menu) {
  window.weft.events.dispatchEvent(new CustomEvent("context-menu", { detail: menu }));
}

const tidy = (items: (MenuItem | false | null | undefined)[]): MenuItem[] => {
  const out: MenuItem[] = [];
  for (const it of items) {
    if (!it) continue;
    if (it === "sep" && (!out.length || out[out.length - 1] === "sep")) continue;
    out.push(it);
  }
  while (out[out.length - 1] === "sep") out.pop();
  return out;
};

/** The items for what is selected: one layer, several, or nothing (empty canvas). */
export function selectionMenu(): MenuItem[] {
  const S = ed.S;
  if (!S) return [];
  const tm = toolbarModel();
  if (ed.multi.length > 1) {
    const am = alignContextModel();
    return tidy([
      { act: "copy", label: "Copy HTML + CSS", key: "Ctrl C" },
      { act: "duplicate", label: "Duplicate", key: "Ctrl D" },
      { act: "delete", label: "Delete", key: "Del", danger: true },
      "sep",
      am.canWrapFlex && { act: "wrap-flex", label: "Wrap in auto layout", key: "Shift A" },
      "sep",
      { act: "align-left", label: "Align left", disabled: !am.canAlign },
      { act: "align-center", label: "Align center", disabled: !am.canAlign },
      { act: "align-right", label: "Align right", disabled: !am.canAlign },
      { act: "align-top", label: "Align top", disabled: !am.canAlign },
      { act: "align-middle", label: "Align middle", disabled: !am.canAlign },
      { act: "align-bottom", label: "Align bottom", disabled: !am.canAlign },
      { act: "distribute-h", label: "Distribute horizontally", disabled: !am.canDistribute },
      { act: "distribute-v", label: "Distribute vertically", disabled: !am.canDistribute },
      "sep",
      { act: "zoom-selection", label: "Zoom to selection", key: "Shift 2" },
    ]);
  }
  const n = ed.sel ? S.nodes[ed.sel] : null;
  if (!n) {
    return tidy([
      { act: "select-all", label: "Select all", key: "Ctrl A" },
      "sep",
      { act: "zoom-fit", label: "Zoom to fit", key: "Shift 1" },
      { act: "zoom-100", label: "Zoom to 100%", key: "Shift 0" },
      "sep",
      { act: "snap", label: snapInput.checked ? "Turn off 8px snap" : "Turn on 8px snap", key: "Shift G" },
      { act: "guides", label: ed.smartGuides ? "Turn off smart guides" : "Turn on smart guides", key: "Alt Shift G" },
      { act: "hide-ui", label: app.classList.contains("ui-hidden") ? "Show UI" : "Hide UI", key: "Ctrl \\" },
    ]);
  }
  const artboard = n.parentId === S.rootId;
  const flex = (n.styles.display || "") === "flex";
  return tidy([
    { act: "copy", label: "Copy HTML + CSS", key: "Ctrl C" },
    { act: "copy-jsx", label: "Copy JSX" },
    "sep",
    { act: "duplicate", label: "Duplicate", key: "Ctrl D" },
    { act: "rename", label: "Rename" },
    { act: "delete", label: "Delete", key: "Del", danger: true },
    "sep",
    !artboard && !n.componentId && { act: "make-component", label: "Create component" },
    Boolean(instanceRootOf(n.id)) && { act: "detach", label: "Detach instance" },
    "sep",
    !artboard && { act: "front", label: "Bring to front", key: "Ctrl Alt ]", disabled: !tm.canForward },
    !artboard && { act: "forward", label: "Bring forward", key: "Ctrl ]", disabled: !tm.canForward },
    !artboard && { act: "backward", label: "Send backward", key: "Ctrl [", disabled: !tm.canBackward },
    !artboard && { act: "back", label: "Send to back", key: "Ctrl Alt [", disabled: !tm.canBackward },
    "sep",
    !tm.isVector && { act: "flex", label: flex ? "Remove auto layout" : "Add auto layout", key: "Shift A" },
    tm.canFlip && { act: "flip-h", label: "Flip horizontal", key: "Shift H" },
    tm.canFlip && { act: "flip-v", label: "Flip vertical", key: "Shift V" },
    tm.isVector && { act: "vec-edit", label: "Edit points", key: "Enter" },
    tm.canFlatten && { act: "vec-flatten", label: "Flatten" },
    tm.canSplit && { act: "vec-split", label: "Split into shapes" },
    tm.isVector && { act: "vec-swap", label: "Swap fill and stroke", key: "Shift X" },
    canSaveIllustrationSelection() && { act: "save-illustration", label: "Save to Illustration Store" },
    "sep",
    { act: "zoom-selection", label: "Zoom to selection", key: "Shift 2" },
    { act: "comment", label: "Add comment", key: "C" },
    { act: "preview", label: artboard ? "Preview screen" : "Preview its screen", key: "Shift P" },
  ]);
}

export function selectionAction(act: string) {
  const S = ed.S;
  if (!S) return;
  switch (act) {
    case "select-all": return selectMany(S.nodes[S.rootId]?.children || [], null);
    case "zoom-fit": return zoomCmd("fit");
    case "zoom-100": return zoomCmd("100");
    case "zoom-selection": return zoomCmd("selection");
    case "snap": setSnap(!snapInput.checked); toast(snapInput.checked ? "Snap 8px on" : "Snap 8px off"); return;
    case "guides": setSmartGuides(!ed.smartGuides); toast(ed.smartGuides ? "Smart guides on" : "Smart guides off"); return;
    case "hide-ui": return setUiHidden();
    case "delete": return removeSelected();
    case "copy": return copyExport("html", ed.sel);
    case "copy-jsx": return copyExport("jsx", ed.sel);
    case "rename": if (ed.sel) renameRow(ed.sel); return;
    case "front": return arrange("front");
    case "back": return arrange("back");
    case "make-component": void createComponentFromSelection(); return;
    case "detach": void detachInstance(ed.sel); return;
    case "comment": if (ed.sel) openNewComment(ed.sel); return;
    case "preview": if (ed.sel) openPreview(ed.sel); return;
  }
  return ctxAction(act);
}

/** Right-click on the canvas: the layer under the pointer is selected first (unless it's already in the selection). */
export function setup() {
  stage.addEventListener("contextmenu", (e) => {
    const t = e.target as Element;
    if (t.closest("#stage-hud, #collapsed-ui, #collapsed-page-menu, #comment-thread, input, textarea, [contenteditable]")) return;
    e.preventDefault();
    if (ed.tool !== "select" || ed.vectorEdit || ed.editingId) return;
    const label = t.closest<HTMLElement>(".ab-label[data-id]");
    const hit = t.closest<HTMLElement>("#world [data-node-id]");
    const deepest = hit?.dataset.nodeId ?? null;
    const target = label?.dataset.id || (deepest ? (e.ctrlKey || e.metaKey ? deepest : pickTarget(deepest)) : null);
    // Clicking an artboard's empty background counts as empty canvas, as a left click does.
    if (target && !(ed.sel === target || ed.multi.includes(target))) select(target);
    if (!target) select(null);
    showMenu({ x: e.clientX, y: e.clientY, items: selectionMenu(), run: selectionAction });
  });
}

/** Right-click on a row of the Layers panel. */
export function layerContextMenu(id: string, x: number, y: number) {
  if (!nodeOf(id)) return;
  if (!(ed.sel === id || ed.multi.includes(id))) select(id);
  showMenu({ x, y, items: selectionMenu(), run: selectionAction });
}
