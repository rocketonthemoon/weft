// Pages: the page list model (../components/PagesList.svelte) and the stage's page title.
import { ed } from "./state.ts";
import { $ } from "./core.ts";

// The page list is ui/src/components/PagesList.svelte (collapse, filter, switch, rename, delete);
// this keeps the title in sync and hands it the pages.
export function renderPages() {
  const S = ed.S;
  if (!S) return;
  const pn = $("#project-name"); pn.textContent = S.name; pn.title = S.name;
  const cpn = $("#collapsed-project-name"); cpn.textContent = S.name; cpn.title = S.name;
  document.title = `${S.name} · weft`;
  window.weft.events.dispatchEvent(new Event("pages"));
}
export function pagesModel() {
  const S = ed.S;
  if (!S) return [];
  return S.pages.map((id) => ({ id, name: S.nodes[id].name, artboards: S.nodes[id].children?.length || 0, current: id === S.rootId }));
}

// Listeners and initial state; ./index.ts runs each module's setup() once, in startup order.
export function setup() {}
