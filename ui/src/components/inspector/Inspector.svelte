<script lang="ts">
  // The inspector body (#inspector): the selected layer's properties, a summary when several are selected, or the
  // page's settings when nothing is selected.
  // The editor engine (src/editor) decides when to render (it holds updates back while a field is being edited) and fires
  // "inspector"; detail.force asks for fresh fields, e.g. after Escape discards what was typed.
  import { flushSync } from "svelte";
  import { weft } from "../../lib/bridge.svelte.ts";
  import NodePanel from "./NodePanel.svelte";
  import PagePanel from "./PagePanel.svelte";
  import MultiPanel from "./MultiPanel.svelte";

  let m = $state.raw(((null) as ReturnType<typeof import("../../lib/bridge.svelte.ts").weft["inspectorModel"]> | null));
  let forced = $state(0);
  const host = (document.getElementById("inspector") as HTMLElement);

  // A fresh set of fields for each selected layer and for each forced render; otherwise fields update in place.
  const keyOf = (model: typeof m, f: number) => `${f}:${model?.multi ? "multi" : model?.node?.id ?? "page"}`;
  const key = $derived(keyOf(m, forced));
  weft.events.addEventListener("inspector", (e) => {
    const next = weft.inspectorModel();
    const nextForced = forced + (((e as CustomEvent)).detail?.force ? 1 : 0);
    // Only a fresh set of fields can lose the scroll position. Reading scrollTop forces a layout of the whole
    // window (the canvas included), so the in-place update after every edit skips it.
    const fresh = keyOf(next, nextForced) !== key;
    const scroll = fresh ? host.scrollTop : 0;
    m = next;
    forced = nextForced;
    flushSync();
    if (fresh) host.scrollTop = scroll;
  });
  function click(e: MouseEvent) {
    const b = (e.target as HTMLElement).closest("[data-action]");
    if (b instanceof HTMLElement) weft.inspectorAction(b);
  }
</script>

<!-- Field events and data-action buttons from both panels go to the editor engine (weft.inspector*), which saves them
     to the selected layer or the page. display:contents keeps the panels' sections direct children for layout. -->
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div style="display:contents" oninput={weft.inspectorInput} onchange={weft.inspectorChange} onkeydown={weft.inspectorKeydown} onfocusin={weft.inspectorFocusin} onfocusout={weft.inspectorFocusout} onclick={click}>
  {#key key}
    {#if m?.multi}
      <MultiPanel {m} />
    {:else if m?.node}
      <NodePanel {m} />
    {:else if m}
      <PagePanel {m} />
    {/if}
  {/key}
</div>
