<script lang="ts">
  // Dashboard → Illustrations Playground tab: stored SVG cards + dashed "New canvas" card matching All projects.
  import { onMount } from "svelte";
  import { api, toast } from "../../editor/core.ts";
  import { openDashboard } from "../../editor/dashboard.ts";
  import { render } from "../../editor/render.ts";
  import { playgroundSession } from "../../playground/session.ts";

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

  async function refresh() {
    const list = (await api("GET", "/api/illustrations")) as IllMeta[] | null;
    if (!list) return;
    items = list;
    const badge = document.getElementById("dash-illus-count");
    if (badge) badge.textContent = String(list.length);
  }

  onMount(() => {
    void refresh();
    const h = () => void refresh();
    window.weft?.events?.addEventListener("illustrations", h);
    window.weft?.events?.addEventListener("dashboard", h);
    return () => {
      window.weft?.events?.removeEventListener("illustrations", h);
      window.weft?.events?.removeEventListener("dashboard", h);
    };
  });

  async function insertIntoWebsite(item: IllMeta) {
    const res = await api("POST", `/api/illustrations/${encodeURIComponent(item.id)}/insert`, { maxWidth: 560 });
    if (!res) return;
    toast(`Inserted "${item.name}"`);
    openDashboard(false);
    render();
  }

  async function removeItem(item: IllMeta) {
    const ok = await window.weft.confirm(`Delete "${item.name}"?`, { title: "Delete illustration?", okText: "Delete", danger: true });
    if (!ok) return;
    const res = await api("DELETE", `/api/illustrations/${encodeURIComponent(item.id)}`);
    if (res) await refresh();
  }
</script>

<div class="dash-grid">
  {#each items as item (item.id)}
    <article class="pg-card" data-illustration-id={item.id}>
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="dash-thumb pg-dash-thumb" onclick={() => void playgroundSession.openStored(item.id)}>
        {#if item.previewSvg}
          <!-- eslint-disable-next-line svelte/no-at-html-tags -->
          <div class="pg-dash-svg">{@html item.previewSvg}</div>
        {:else if item.compositeUrl}
          <img src={item.compositeUrl} alt={item.name} />
        {/if}
      </div>
      <div class="dash-card-foot">
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
        <div class="dash-meta" onclick={() => void playgroundSession.openStored(item.id)}>
          <div class="dash-name-row"><span class="dash-name">{item.name}</span><span class="dash-inline-badge">{item.kind}</span></div>
          <div class="dash-sub">{item.width} × {item.height}</div>
        </div>
        <button type="button" class="icon-btn" data-ill-insert={item.id} title="Insert SVG into website" aria-label="Insert {item.name}" onclick={() => void insertIntoWebsite(item)}>
          <svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M8 3v10M3 8h10" /></svg>
        </button>
        <button type="button" class="icon-btn" title="Delete" aria-label="Delete {item.name}" onclick={() => void removeItem(item)}>
          <svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7" /></svg>
        </button>
      </div>
    </article>
  {/each}

  <button type="button" class="dash-card-new" id="pg-grid-new" onclick={() => playgroundSession.openBlank("editorial-portrait")}>
    <span class="dash-card-new-ic">
      <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="#1d1d1f" stroke-width="1.6" stroke-linecap="round" /></svg>
    </span>
    <strong>New canvas</strong>
    <span>Starts a vector SVG canvas. Agents can also call <code>art_struct_create</code>.</span>
  </button>
</div>

<style>
  .pg-card {
    background: var(--panel); border: 1px solid var(--line); border-radius: 14px;
    overflow: hidden; display: flex; flex-direction: column; transition: border-color 0.15s ease, box-shadow 0.15s ease;
  }
  .pg-card:hover { border-color: var(--line-3); box-shadow: 0 4px 16px rgba(10, 11, 13, 0.06); }
  .pg-dash-thumb { display: grid; place-items: center; padding: 14px; cursor: pointer; background-image: linear-gradient(45deg, #f5f6f8 25%, transparent 25%), linear-gradient(-45deg, #f5f6f8 25%, transparent 25%), linear-gradient(45deg, transparent 75%, #f5f6f8 75%), linear-gradient(-45deg, transparent 75%, #f5f6f8 75%); background-size: 16px 16px; background-position: 0 0, 0 8px, 8px -8px, -8px 0; background-color: #ffffff; }
  .pg-dash-thumb img { max-width: 100%; max-height: 100%; object-fit: contain; }
  .pg-dash-svg { width: 100%; height: 100%; display: grid; place-items: center; }
  .pg-dash-svg :global(svg) { max-width: 100%; max-height: 100%; }
</style>
