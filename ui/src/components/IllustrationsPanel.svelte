<script lang="ts">
  // Left panel → Illustrations tab inside website projects: insert saved Illustration Store artwork straight onto the active page.
  import { onMount } from "svelte";
  import { ed } from "../editor/state.ts";
  import { api, toast } from "../editor/core.ts";
  import { render } from "../editor/render.ts";
  import { playgroundSession } from "../playground/session.ts";

  type IllMeta = {
    id: string;
    name: string;
    kind: string;
    width: number;
    height: number;
    compositeUrl?: string;
    previewSvg?: string;
  };

  let items = $state<IllMeta[]>([]);
  let query = $state("");

  async function refresh() {
    const list = (await api("GET", "/api/illustrations")) as IllMeta[] | null;
    if (list) items = list;
  }

  onMount(() => {
    void refresh();
    const h = () => void refresh();
    window.weft?.events?.addEventListener("illustrations", h);
    return () => window.weft?.events?.removeEventListener("illustrations", h);
  });

  const filtered = $derived(
    items.filter((i) => !query.trim() || i.name.toLowerCase().includes(query.trim().toLowerCase())),
  );

  async function insert(item: IllMeta) {
    const S = ed.S;
    if (!S) return;
    let parentId = "";
    if (ed.sel && S.nodes[ed.sel]) {
      const n = S.nodes[ed.sel];
      parentId = n.tag === "img" || n.tag === "svg" ? (n.parentId || S.rootId) : n.id;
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

<div class="comp-head">
  <button type="button" class="comp-create" onclick={() => playgroundSession.openBlank("editorial-portrait")}>
    <svg width="12" height="12" viewBox="0 0 16 16" fill="none"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" /></svg>
    <span>New Vector (=svg)</span>
  </button>
</div>

<div class="ilp-search-wrap">
  <input class="ilp-search" placeholder="Search Illustration Store…" bind:value={query} />
</div>

<div class="ilp-list" role="list">
  {#each filtered as item (item.id)}
    <div class="ilp-row" role="listitem">
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="ilp-thumb" style="cursor:pointer" title="Open in Playground" onclick={() => void playgroundSession.openStored(item.id)}>
        {#if item.compositeUrl}
          <img src={item.compositeUrl} alt={item.name} />
        {:else if item.previewSvg}
          <!-- eslint-disable-next-line svelte/no-at-html-tags -->
          <div class="ilp-svg">{@html item.previewSvg}</div>
        {/if}
      </div>
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="ilp-info" style="cursor:pointer" title="Open in Playground" onclick={() => void playgroundSession.openStored(item.id)}>
        <strong>{item.name}</strong>
        <span>{item.width}×{item.height} · {item.kind}</span>
      </div>
      <button type="button" class="icon-btn" title="Insert into selected container" aria-label="Insert {item.name}" onclick={() => void insert(item)}>
        <svg width="12" height="12" viewBox="0 0 16 16" fill="none"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" /></svg>
      </button>
    </div>
  {:else}
    <div class="layers-empty-card">
      <strong>Illustration Store is empty</strong>
      <span>Paint in the Illustrations Playground and save artworks to drop them straight onto your website here.</span>
    </div>
  {/each}
</div>

<style>
  .ilp-search-wrap { padding: 6px 10px; }
  .ilp-search { width: 100%; height: 28px; border-radius: 6px; border: 1px solid var(--line); background: var(--fill); padding: 0 8px; font-size: 12px; color: var(--ink); }
  .ilp-list { display: flex; flex-direction: column; gap: 4px; padding: 4px 8px 12px; overflow-y: auto; }
  .ilp-row { display: flex; align-items: center; gap: 8px; padding: 5px 6px; border-radius: 7px; border: 1px solid transparent; }
  .ilp-row:hover { background: var(--fill); border-color: var(--line); }
  .ilp-thumb { width: 34px; height: 34px; border-radius: 6px; background: var(--panel); border: 1px solid var(--line); display: grid; place-items: center; overflow: hidden; flex-shrink: 0; }
  .ilp-thumb img { max-width: 100%; max-height: 100%; object-fit: contain; }
  .ilp-svg { width: 100%; height: 100%; display: grid; place-items: center; }
  .ilp-svg :global(svg) { max-width: 100%; max-height: 100%; }
  .ilp-info { flex: 1; min-width: 0; display: flex; flex-direction: column; }
  .ilp-info strong { font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .ilp-info span { font-size: 10.5px; color: var(--muted); }
</style>
