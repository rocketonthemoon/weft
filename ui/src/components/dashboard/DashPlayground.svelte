<script lang="ts">
  // Dashboard → Illustrations Playground tab: clean Weft-native canvas cards, zero text clutter.
  import { onMount } from "svelte";
  import { api } from "../../editor/core.ts";
  import { playgroundSession } from "../../playground/session.ts";
  import { CANVAS_PRESETS } from "../../playground/types.ts";

  type IllMeta = {
    id: string;
    name: string;
    kind: string;
    width: number;
    height: number;
    compositeUrl?: string;
    previewSvg?: string;
  };

  let recent = $state<IllMeta[]>([]);

  async function refresh() {
    const list = (await api("GET", "/api/illustrations")) as IllMeta[] | null;
    if (!list) return;
    recent = list.slice(0, 6);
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
</script>

<div class="dash-grid">
  {#each CANVAS_PRESETS as p (p.id)}
    <article class="pg-card">
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="dash-thumb pg-dash-thumb" data-pg-preset={p.id} onclick={() => playgroundSession.openPreset(p.id)}>
        <div class="pg-dash-frame" style="aspect-ratio:{p.width}/{p.height};background:{p.bg === 'transparent' ? 'repeating-conic-gradient(#eceff4 0% 25%, #fff 0% 50%) 50%/16px 16px' : p.bg}"></div>
      </div>
      <div class="dash-card-foot">
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
        <div class="dash-meta" onclick={() => playgroundSession.openPreset(p.id)}>
          <div class="dash-name-row"><span class="dash-name">{p.label}</span></div>
          <div class="dash-sub">{p.width} × {p.height}</div>
        </div>
        <button type="button" class="icon-btn" title="Open in Playground" aria-label="Open {p.label}" onclick={() => playgroundSession.openPreset(p.id)}>
          <svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M8 3v10M3 8h10" /></svg>
        </button>
      </div>
    </article>
  {/each}

  {#each recent as item (item.id)}
    <article class="pg-card">
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="dash-thumb pg-dash-thumb" onclick={() => void playgroundSession.openStored(item.id)}>
        {#if item.compositeUrl}
          <img src={item.compositeUrl} alt={item.name} />
        {:else if item.previewSvg}
          <!-- eslint-disable-next-line svelte/no-at-html-tags -->
          <div class="pg-dash-svg">{@html item.previewSvg}</div>
        {/if}
      </div>
      <div class="dash-card-foot">
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
        <div class="dash-meta" onclick={() => void playgroundSession.openStored(item.id)}>
          <div class="dash-name-row"><span class="dash-name">{item.name}</span><span class="dash-inline-badge">{item.kind}</span></div>
          <div class="dash-sub">{item.width} × {item.height}</div>
        </div>
      </div>
    </article>
  {/each}
</div>

<style>
  .pg-card {
    background: var(--panel); border: 1px solid var(--line); border-radius: 14px;
    overflow: hidden; display: flex; flex-direction: column; transition: border-color 0.15s ease, box-shadow 0.15s ease;
  }
  .pg-card:hover { border-color: var(--line-3); box-shadow: 0 4px 16px rgba(10, 11, 13, 0.06); }
  .pg-dash-thumb { display: grid; place-items: center; padding: 18px; cursor: pointer; }
  .pg-dash-thumb img { max-width: 100%; max-height: 100%; object-fit: contain; }
  .pg-dash-frame { height: 100%; max-width: 100%; border-radius: 6px; border: 1px solid var(--line-2); box-shadow: 0 2px 8px rgba(15, 23, 42, 0.08); }
  .pg-dash-svg { width: 100%; height: 100%; display: grid; place-items: center; }
  .pg-dash-svg :global(svg) { max-width: 100%; max-height: 100%; }
</style>
