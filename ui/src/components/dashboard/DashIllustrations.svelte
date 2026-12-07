<script lang="ts">
  // Dashboard → Illustration Store tab: Weft-native grid of saved reusable illustrations.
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
    layerCount: number;
  };

  let items = $state<IllMeta[]>([]);
  let kindFilter = $state<"all" | "paint" | "vector" | "hybrid">("all");
  let followAgent = $state(playgroundSession.followAgent);
  let agentActivity = $state(playgroundSession.agentActivity);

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
    const unsubSess = playgroundSession.onChange(() => {
      followAgent = playgroundSession.followAgent;
      agentActivity = playgroundSession.agentActivity;
    });
    window.weft?.events?.addEventListener("illustrations", h);
    window.weft?.events?.addEventListener("dashboard", h);
    return () => {
      unsubSess();
      window.weft?.events?.removeEventListener("illustrations", h);
      window.weft?.events?.removeEventListener("dashboard", h);
    };
  });

  const filtered = $derived(items.filter((it) => kindFilter === "all" || it.kind === kindFilter));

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

<div class="is-head">
  <div class="seg" role="group" aria-label="Filter type">
    {#each [["all", "All"], ["paint", "Paint"], ["vector", "Vector"], ["hybrid", "Hybrid"]] as const as [k, l] (k)}
      <button type="button" class:on={kindFilter === k} onclick={() => { kindFilter = k; }}>{l}</button>
    {/each}
  </div>
  <div style="display:flex;align-items:center;gap:8px">
    <button
      type="button"
      class="btn subtle"
      class:follow-on={followAgent}
      aria-pressed={followAgent}
      title={agentActivity ? `Follow ${agentActivity.agentName} (${agentActivity.tool})` : "Auto-open & follow agent illustrations live"}
      onclick={() => playgroundSession.setFollowAgent(!followAgent, true)}
    >
      <span>{followAgent ? "Following agent" : "Follow agent"}</span>
    </button>
    <button type="button" class="btn primary" id="pg-launch-portrait" onclick={() => playgroundSession.openPreset("mona-lisa")}>
      <svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M8 3v10M3 8h10" /></svg>
      <span>New painting</span>
    </button>
  </div>
</div>

{#if !filtered.length}
  <div class="dash-empty">
    <div style="display:flex;flex-direction:column;gap:4px">
      <strong>No saved illustrations</strong>
      <p>Paint in Illustrations Playground and save here to reuse in websites.</p>
    </div>
    <button type="button" class="btn primary" onclick={() => playgroundSession.openPreset("mona-lisa")}>Open Playground</button>
  </div>
{:else}
  <div class="dash-grid">
    {#each filtered as item (item.id)}
      <article class="is-card" data-illustration-id={item.id}>
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
        <div class="dash-thumb is-thumb" onclick={() => void playgroundSession.openStored(item.id)}>
          {#if item.compositeUrl}
            <img src={item.compositeUrl} alt={item.name} />
          {:else if item.previewSvg}
            <!-- eslint-disable-next-line svelte/no-at-html-tags -->
            <div class="is-svg">{@html item.previewSvg}</div>
          {/if}
        </div>
        <div class="dash-card-foot">
          <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
          <div class="dash-meta" onclick={() => void playgroundSession.openStored(item.id)}>
            <div class="dash-name-row"><span class="dash-name">{item.name}</span><span class="dash-inline-badge">{item.kind}</span></div>
            <div class="dash-sub">{item.width} × {item.height}</div>
          </div>
          <button type="button" class="icon-btn" data-ill-insert={item.id} title="Insert into website" aria-label="Insert {item.name}" onclick={() => void insertIntoWebsite(item)}>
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
  .is-card:hover { border-color: var(--line-3); box-shadow: 0 4px 16px rgba(10, 11, 13, 0.06); }
  .is-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-bottom: 14px; }
  .is-thumb { display: grid; place-items: center; padding: 14px; cursor: pointer; background: repeating-conic-gradient(#f3f5f8 0% 25%, #fff 0% 50%) 50%/16px 16px; }
  .is-thumb img { max-width: 100%; max-height: 100%; object-fit: contain; }
  .is-svg { width: 100%; height: 100%; display: grid; place-items: center; }
  .is-svg :global(svg) { max-width: 100%; max-height: 100%; }
</style>
