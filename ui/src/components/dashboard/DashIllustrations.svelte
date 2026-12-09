<script lang="ts">
  // Dashboard -> Illustration Store tab: reusable vector SVG illustrations ready to insert onto any Website Canvas.
  import { onMount } from "svelte";
  import { api, toast } from "../../editor/core.ts";
  import { openDashboard } from "../../editor/dashboard.ts";
  import { fetchIllustrationsCatalog, invalidateIllustrationsCatalog, type IllustrationMeta } from "../../editor/illustrations.ts";
  import { copyText } from "../../editor/inspector.ts";
  import { render } from "../../editor/render.ts";

  type IllMeta = IllustrationMeta;

  let items = $state<IllMeta[]>([]);
  let kindFilter = $state<"all" | "vector">("all");

  async function refresh(force = false) {
    const list = await fetchIllustrationsCatalog(force);
    items = list;
    const badge = document.getElementById("dash-illus-count");
    if (badge) badge.textContent = String(list.length);
  }

  onMount(() => {
    void refresh(false);
    const onIll = () => {
      invalidateIllustrationsCatalog();
      void refresh(true);
    };
    const onDash = () => void refresh(false);
    window.weft?.events?.addEventListener("illustrations", onIll);
    window.weft?.events?.addEventListener("dashboard", onDash);
    return () => {
      window.weft?.events?.removeEventListener("illustrations", onIll);
      window.weft?.events?.removeEventListener("dashboard", onDash);
    };
  });

  const filtered = $derived(items.filter((it) => kindFilter === "all" || it.kind === kindFilter));

  async function openInTempProject(item: IllMeta) {
    const res = (await api("POST", `/api/illustrations/${encodeURIComponent(item.id)}/open`)) as { projectId?: string } | null;
    if (!res?.projectId) return;
    await window.weft.openTempProject(res.projectId);
    toast(`Opened "${item.name}" in temporary project (edit to save)`);
  }

  async function insertIntoWebsite(item: IllMeta) {
    const res = await api("POST", `/api/illustrations/${encodeURIComponent(item.id)}/insert`, { maxWidth: 560 });
    if (!res) return;
    toast(`Inserted "${item.name}" onto Website Canvas`);
    openDashboard(false);
    render();
  }

  async function copySvg(item: IllMeta) {
    const detail = (await api("GET", `/api/illustrations/${encodeURIComponent(item.id)}`)) as { svgMarkup?: string; compiledSvg?: string; previewSvg?: string } | null;
    const svg = detail?.svgMarkup || detail?.compiledSvg || detail?.previewSvg || item.previewSvg || "";
    if (!svg) {
      toast("No SVG markup found on this illustration");
      return;
    }
    await copyText(svg, `Copied "${item.name}" SVG`);
  }

  async function removeItem(item: IllMeta) {
    const ok = await window.weft.confirm(`Delete "${item.name}"?`, { title: "Delete illustration?", okText: "Delete", danger: true });
    if (!ok) return;
    const res = await api("DELETE", `/api/illustrations/${encodeURIComponent(item.id)}`);
    if (res) {
      invalidateIllustrationsCatalog();
      await refresh(true);
    }
  }
</script>

<div class="is-head">
  <div class="seg" role="group" aria-label="Filter type">
    {#each [["all", "All"], ["vector", "Vector"]] as const as [k, l] (k)}
      <button type="button" class:on={kindFilter === k} onclick={() => { kindFilter = k; }}>{l}</button>
    {/each}
  </div>
</div>

{#if filtered.length === 0}
  <div class="is-empty">
    <strong>No illustrations saved yet</strong>
    <span>Create or trace an SVG on your Website Canvas and click <b>Save to Store</b>, or ask an agent with <code>illustration_create</code>.</span>
  </div>
{:else}
  <div class="dash-grid">
    {#each filtered as item (item.id)}
      <article class="is-card" data-illustration-id={item.id}>
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
        <div class="dash-thumb is-thumb" title="Open in temporary project" onclick={() => void openInTempProject(item)}>
          {#if item.compositeUrl || item.previewUrl}
            <img src={item.compositeUrl || item.previewUrl} alt={item.name} loading="lazy" decoding="async" />
          {:else if item.previewSvg}
            <!-- eslint-disable-next-line svelte/no-at-html-tags -->
            <div class="is-svg">{@html item.previewSvg}</div>
          {/if}
        </div>
        <div class="dash-card-foot">
          <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
          <div class="dash-meta" title="Open in temporary project" onclick={() => void openInTempProject(item)}>
            <div class="dash-name-row"><span class="dash-name">{item.name}</span><span class="dash-inline-badge">{item.kind}</span></div>
            <div class="dash-sub">{item.width} × {item.height}</div>
          </div>
          <button type="button" class="icon-btn" data-ill-copy={item.id} title="Copy SVG markup" aria-label="Copy {item.name} SVG" onclick={() => void copySvg(item)}>
            <svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4"><rect x="5" y="5" width="8.5" height="8.5" rx="1.5" /><path d="M3 11V3.5A1.5 1.5 0 014.5 2H11" stroke-linecap="round" /></svg>
          </button>
          <button type="button" class="icon-btn" data-ill-insert={item.id} title="Insert onto Website Canvas" aria-label="Insert {item.name}" onclick={() => void insertIntoWebsite(item)}>
            <svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M8 3v10M3 8h10" /></svg>
          </button>
          <button type="button" class="icon-btn" title="Delete" aria-label="Delete {item.name}" onclick={() => void removeItem(item)}>
            <svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7" /></svg>
          </button>
        </div>
      </article>
    {/each}
  </div>
{/if}

<style>
  .is-card {
    background: var(--panel); border: 1px solid var(--line); border-radius: 14px;
    overflow: hidden; display: flex; flex-direction: column; transition: border-color 0.15s ease, box-shadow 0.15s ease;
  }
  .is-card:hover { border-color: var(--line-3); box-shadow: 0 4px 16px rgba(0, 0, 0, 0.35); }
  .is-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-bottom: 14px; }
  .is-thumb { display: flex; align-items: center; justify-content: center; padding: 14px; cursor: pointer; background: repeating-conic-gradient(#232329 0% 25%, #1b1b1f 0% 50%) 50%/16px 16px; }
  .is-thumb img { max-width: 100%; max-height: 100%; object-fit: contain; position: relative; z-index: 1; }
  .is-svg { position: relative; z-index: 1; width: 100%; height: 100%; min-width: 0; min-height: 0; display: flex; align-items: center; justify-content: center; overflow: hidden; }
  .is-svg :global(svg) { width: 100%; height: 100%; max-width: 100%; max-height: 100%; display: block; }
  .is-empty {
    background: var(--panel); border: 1px solid var(--line); border-radius: 14px;
    padding: 36px 24px; text-align: center; display: flex; flex-direction: column; gap: 6px;
  }
  .is-empty strong { font-size: 14px; color: var(--ink); }
  .is-empty span { font-size: 12.5px; color: var(--muted); }
</style>
