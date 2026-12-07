<script lang="ts">
  // Left panel → Components tab: the project's components. Create one from the selected layer, insert an instance
  // into the selected artboard, select the instances on this page, delete one (its instances stay as plain layers).
  // The data and actions are ../editor/components.ts, reached through window.weft. This file also switches the
  // left panel between Layers and Components (the tab buttons are in ui/index.html, above both panes).
  import { flushSync } from "svelte";
  import { weft } from "../lib/bridge.svelte.ts";

  type Model = ReturnType<typeof weft.components>;
  let model: Model = $state.raw(weft.components());
  let shown = $state(false);

  const pane = (id: string) => document.getElementById(id) as HTMLElement;
  const tabs = [...document.querySelectorAll<HTMLButtonElement>("[data-left-tab]")];
  function show(tab: string, focus = false) {
    for (const b of tabs) {
      const on = b.dataset.leftTab === tab;
      b.classList.toggle("on", on);
      b.setAttribute("aria-selected", String(on));
      b.tabIndex = on ? 0 : -1;
      if (on && focus) b.focus();
    }
    pane("layers-pane").hidden = tab !== "layers";
    pane("components").hidden = tab !== "components";
    const illusPane = document.getElementById("illustrations-pane");
    if (illusPane) illusPane.hidden = tab !== "illustrations";
    pane("add-artboard").hidden = tab !== "layers";
    shown = tab === "components";
    if (shown) refresh();
  }
  for (const b of tabs) {
    b.addEventListener("click", () => show(b.dataset.leftTab || "layers"));
    b.addEventListener("keydown", (e) => {
      if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
      e.preventDefault();
      const i = tabs.indexOf(b);
      show(tabs[(i + (e.key === "ArrowRight" ? 1 : tabs.length - 1)) % tabs.length].dataset.leftTab || "layers", true);
    });
  }
  weft.events.addEventListener("left-tab", (e) => show((e as CustomEvent<string>).detail));

  function refresh() {
    if (!shown) return;
    model = weft.components();
    flushSync();
  }
  weft.events.addEventListener("layers", refresh);

  const instancesLabel = (n: number, here: number) =>
    !n ? "No instances" : here === n ? weft.plural(n, "instance") : `${weft.plural(n, "instance")} · ${here} here`;

  function menu(e: MouseEvent, id: string) {
    e.preventDefault();
    const row = model.rows.find((r) => r.id === id);
    weft.showMenu({
      x: e.clientX, y: e.clientY,
      items: [
        { act: "insert", label: "Insert instance", disabled: !model.canInsert },
        { act: "select", label: "Select instances", disabled: !row?.here.length },
        "sep",
        { act: "delete", label: "Delete component", danger: true },
      ],
      run: (act) => {
        if (act === "insert") weft.insertComponent(id);
        else if (act === "select") weft.selectInstances(id);
        else if (act === "delete") weft.deleteComponent(id);
      },
    });
  }
</script>

<div class="comp-head">
  <button type="button" class="comp-create" data-comp-create disabled={!model.canCreate} onclick={() => weft.createComponent()}
    title={model.canCreate ? `Make “${model.selectedName}” a component` : "Select one layer inside an artboard"}>
    <svg width="12" height="12" viewBox="0 0 16 16" fill="none"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" /></svg>
    <span>{model.canCreate ? `Create from “${model.selectedName}”` : "Create component"}</span>
  </button>
</div>

<div class="comp-list" role="list">
  {#each model.rows as r (r.id)}
    <div class="comp-row" class:cur={r.current} role="listitem" data-component={r.id} oncontextmenu={(e) => menu(e, r.id)}>
      <button type="button" class="comp-main" onclick={() => weft.selectInstances(r.id)} title={r.here.length ? "Select its instances on this page" : "No instances on this page"}>
        <span class="ic"><svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"><path d="M8 1.5 10.5 4 8 6.5 5.5 4zM8 9.5l2.5 2.5L8 14.5 5.5 12zM4 5.5 6.5 8 4 10.5 1.5 8zM12 5.5 14.5 8 12 10.5 9.5 8z" /></svg></span>
        <span class="txt"><span class="nm">{r.name}</span><span class="sub">{instancesLabel(r.instances.length, r.here.length)} · {weft.plural(r.layers, "layer")}</span></span>
      </button>
      <button type="button" class="icon-btn" data-comp-insert={r.id} disabled={!model.canInsert} onclick={() => weft.insertComponent(r.id)}
        title={model.canInsert ? "Insert an instance into the selected artboard" : "Add an artboard first"} aria-label="Insert {r.name}">
        <svg width="12" height="12" viewBox="0 0 16 16" fill="none"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" /></svg>
      </button>
      <button type="button" class="icon-btn" data-comp-more={r.id} onclick={(e) => menu(e, r.id)} title="More" aria-label="More actions for {r.name}">
        <svg width="12" height="12" viewBox="0 0 16 16" fill="currentColor"><circle cx="3.5" cy="8" r="1.3" /><circle cx="8" cy="8" r="1.3" /><circle cx="12.5" cy="8" r="1.3" /></svg>
      </button>
    </div>
  {:else}
    <div class="layers-empty-card"><svg width="18" height="18" viewBox="0 0 16 16" fill="none" stroke="#848a96" stroke-width="1.4" stroke-linejoin="round"><path d="M8 1.5 10.5 4 8 6.5 5.5 4zM8 9.5l2.5 2.5L8 14.5 5.5 12zM4 5.5 6.5 8 4 10.5 1.5 8zM12 5.5 14.5 8 12 10.5 9.5 8z" /></svg><strong>No components yet</strong><span>Select a layer and click Create component, or right-click it on the canvas. Each instance follows edits to the component.</span></div>
  {/each}
</div>
