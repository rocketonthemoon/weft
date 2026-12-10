<script lang="ts">
  // Left panel -> Illustrations tab inside Website Canvas: generate/trace vector SVGs onto canvas,
  // save selected canvas vectors to the Illustration Store, or insert stored artworks.
  import { onMount } from "svelte";
  import { ed } from "../editor/state.ts";
  import { api, SVG_TAGS, toast, VOID_TAGS } from "../editor/core.ts";
  import {
    canSaveIllustrationSelection,
    fetchIllustrationsCatalog,
    invalidateIllustrationsCatalog,
    insertPresetVectorOntoCanvas,
    promptTraceImageToCanvas,
    saveSelectionToIllustrationStore,
    type IllustrationMeta,
  } from "../editor/illustrations.ts";
  import { render } from "../editor/render.ts";

  type IllMeta = IllustrationMeta;

  let items = $state<IllMeta[]>([]);
  let query = $state("");
  let canSaveSel = $state(false);

  async function refresh(force = false) {
    items = await fetchIllustrationsCatalog(force);
  }

  onMount(() => {
    void refresh(false);
    canSaveSel = canSaveIllustrationSelection();
    const h = () => {
      invalidateIllustrationsCatalog();
      void refresh(true);
    };
    const syncSel = () => { canSaveSel = canSaveIllustrationSelection(); };
    window.weft?.events?.addEventListener("illustrations", h);
    window.weft?.events?.addEventListener("overlay", syncSel);
    window.weft?.events?.addEventListener("inspector", syncSel);
    return () => {
      window.weft?.events?.removeEventListener("illustrations", h);
      window.weft?.events?.removeEventListener("overlay", syncSel);
      window.weft?.events?.removeEventListener("inspector", syncSel);
    };
  });

  const filtered = $derived(
    items.filter((i) => !query.trim() || i.name.toLowerCase().includes(query.trim().toLowerCase())),
  );

  async function insert(item: IllMeta) {
    const S = ed.S;
    if (!S) return;
    let parentId = "";
    if (ed.sel && S.nodes[ed.sel]) {
      let cur = S.nodes[ed.sel];
      while (cur && (SVG_TAGS.has(cur.tag) || VOID_TAGS.has(cur.tag)) && cur.parentId) {
        const parent = S.nodes[cur.parentId];
        if (!parent) break;
        cur = parent;
      }
      parentId = cur ? (SVG_TAGS.has(cur.tag) || VOID_TAGS.has(cur.tag) ? S.rootId : cur.id) : S.rootId;
    } else {
      parentId = S.nodes[S.rootId]?.children?.[0] || S.rootId;
    }
    const data = (await api("POST", `/api/illustrations/${encodeURIComponent(item.id)}/insert`, {
      projectId: S.id,
      parentId,
      maxWidth: 520,
    })) as { nodeId?: string } | null;
    if (!data) return;
    if (data.nodeId) ed.pendingSel = data.nodeId;
    render();
    toast(`Inserted "${item.name}"`);
  }
</script>

<div class="comp-head ilp-tools">
  <button type="button" class="comp-create" disabled={!canSaveSel} title={canSaveSel ? "Save selected <svg> to Illustration Store" : "Select an <svg> layer on canvas first"} onclick={() => void saveSelectionToIllustrationStore()}>
    <svg width="12" height="12" viewBox="0 0 16 16" fill="none"><path d="M3 2.5h8l2.5 2.5V13a.5.5 0 01-.5.5H3a.5.5 0 01-.5-.5V3a.5.5 0 01.5-.5z" stroke="currentColor" stroke-width="1.35" /><path d="M5.5 13.5V9h5v4.5" stroke="currentColor" stroke-width="1.35" /></svg>
    <span>Save selected SVG</span>
  </button>
  <div class="ilp-quick-row">
    <button type="button" class="ilp-mini" onclick={() => promptTraceImageToCanvas("color")}>Trace Color SVG</button>
    <button type="button" class="ilp-mini" onclick={() => promptTraceImageToCanvas("mono")}>Trace Ink SVG</button>
  </div>
  <div class="ilp-quick-row">
    <button type="button" class="ilp-mini" onclick={() => void insertPresetVectorOntoCanvas("editorial-color")}>+ Color Vector</button>
    <button type="button" class="ilp-mini" onclick={() => void insertPresetVectorOntoCanvas("editorial-ink")}>+ Ink Vector</button>
  </div>
</div>

<div class="ilp-search-wrap">
  <input class="ilp-search" placeholder="Search Illustration Store…" bind:value={query} />
</div>

<div class="ilp-list" role="list">
  {#each filtered as item (item.id)}
    <div class="ilp-row" role="listitem">
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="ilp-thumb" style="cursor:pointer" title="Insert onto active canvas" onclick={() => void insert(item)}>
        {#if item.compositeUrl || item.previewUrl}
          <img src={item.compositeUrl || item.previewUrl} alt={item.name} loading="lazy" decoding="async" />
        {:else if item.previewSvg}
          <!-- eslint-disable-next-line svelte/no-at-html-tags -->
          <div class="ilp-svg">{@html item.previewSvg}</div>
        {/if}
      </div>
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="ilp-info" style="cursor:pointer" title="Insert onto active canvas" onclick={() => void insert(item)}>
        <strong>{item.name}</strong>
        <span>{item.width}×{item.height} · {item.kind}</span>
      </div>
      <button type="button" class="icon-btn" title="Insert onto canvas" aria-label="Insert {item.name}" onclick={() => void insert(item)}>
        <svg width="12" height="12" viewBox="0 0 16 16" fill="none"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" /></svg>
      </button>
    </div>
  {:else}
    <div class="layers-empty-card">
      <strong>Illustration Store is empty</strong>
      <span>Draw or trace a vector on the canvas, then click <b>Save selected SVG</b> to reuse it here.</span>
    </div>
  {/each}
</div>

<style>
  .ilp-tools { display: flex; flex-direction: column; gap: 6px; padding-bottom: 6px; }
  .ilp-tools .comp-create:disabled { opacity: 0.48; cursor: not-allowed; }
  .ilp-quick-row { display: grid; grid-template-columns: 1fr 1fr; gap: 5px; }
  .ilp-mini {
    height: 26px; border-radius: 6px; border: 1px solid var(--line); background: var(--fill);
    color: var(--ink); font-size: 11px; font-weight: 500; cursor: pointer; padding: 0 6px;
  }
  .ilp-mini:hover { background: var(--fill-2); border-color: var(--line-3); }
  .ilp-search-wrap { padding: 4px 10px 6px; }
  .ilp-search { width: 100%; height: 28px; border-radius: 6px; border: 1px solid var(--line); background: var(--fill); padding: 0 8px; font-size: 12px; color: var(--ink); }
  .ilp-list { display: flex; flex-direction: column; gap: 4px; padding: 4px 8px 12px; overflow-y: auto; }
  .ilp-row { display: flex; align-items: center; gap: 8px; padding: 5px 6px; border-radius: 7px; border: 1px solid transparent; }
  .ilp-row:hover { background: var(--fill); border-color: var(--line); }
  .ilp-thumb { width: 34px; height: 34px; border-radius: 6px; background: var(--panel); border: 1px solid var(--line); display: flex; align-items: center; justify-content: center; overflow: hidden; flex-shrink: 0; padding: 2px; }
  .ilp-thumb img { max-width: 100%; max-height: 100%; object-fit: contain; }
  .ilp-svg { width: 100%; height: 100%; min-width: 0; min-height: 0; display: flex; align-items: center; justify-content: center; overflow: hidden; }
  .ilp-svg :global(svg) { width: 100%; height: 100%; max-width: 100%; max-height: 100%; display: block; }
  .ilp-info { flex: 1; min-width: 0; display: flex; flex-direction: column; }
  .ilp-info strong { font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .ilp-info span { font-size: 10.5px; color: var(--muted); }
</style>
