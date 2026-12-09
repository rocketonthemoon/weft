<script lang="ts">
  // Visual WebGL Shaders & Effects Gallery launcher opened from #rail or Filters +.
  // Renders live WebGL thumbnails for all 10 curated presets and applies selected shaders atomically.
  import { weft } from "../lib/bridge.svelte.ts";
  import { SHADER_PRESETS, parseShaderAttr, defaultShaderSpec, type ShaderPresetDef, type ShaderPresetId } from "../lib/shaders/presets.ts";
  import { shaderEngine } from "../lib/shaders/runtime.ts";

  let open = $state(false);
  let category = $state<"all" | "surface" | "animated">("all");
  let query = $state("");
  let activePreset = $state<ShaderPresetId | null>(null);
  let dialogEl = $state<HTMLDivElement | null>(null);

  function syncActiveFromSelection() {
    const m = weft.inspectorModel();
    const n = m && "node" in m ? m.node : null;
    const spec = n ? parseShaderAttr(n.attrs?.["data-weft-shader"]) : null;
    activePreset = spec && !spec.hidden ? spec.preset : null;
  }

  weft.events.addEventListener("open-shaders", () => {
    syncActiveFromSelection();
    open = !open;
  });

  weft.events.addEventListener("inspector", () => {
    if (open) syncActiveFromSelection();
  });

  const filtered = $derived.by(() => {
    const q = query.trim().toLowerCase();
    return SHADER_PRESETS.filter((p) => {
      if (category !== "all" && p.category !== category) return false;
      if (!q) return true;
      return p.name.toLowerCase().includes(q) || p.description.toLowerCase().includes(q) || p.id.includes(q);
    });
  });

  $effect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") { e.stopPropagation(); open = false; }
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  });

  function renderPreviewThumb(canvas: HTMLCanvasElement, preset: ShaderPresetDef) {
    let raf = 0;
    const spec = defaultShaderSpec(preset.id);
    const draw = (tSec: number) => {
      shaderEngine.renderToCanvas(canvas, 240, 152, spec, `gallery:${preset.id}`, `gallery:${preset.id}`, null, tSec);
    };
    draw(0.4);
    if (preset.animated) {
      const tick = (now: number) => {
        if (!open) return;
        draw(now / 1000);
        raf = requestAnimationFrame(tick);
      };
      raf = requestAnimationFrame(tick);
    }
    return {
      destroy() {
        if (raf) cancelAnimationFrame(raf);
      },
    };
  }

  async function choosePreset(id: ShaderPresetId) {
    await weft.applyShaderPreset(id);
    open = false;
  }
</script>

{#if open}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="shader-backdrop" onclick={(e) => { if (e.target === e.currentTarget) open = false; }}>
    <div bind:this={dialogEl} class="shader-pop" role="dialog" aria-label="Shaders & Filters Gallery">
      <div class="shader-head">
        <div class="shader-title-wrap">
          <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
            <path d="M8 1.5l1.6 3.7 3.9 1.3-3.9 1.3L8 11.5l-1.6-3.7-3.9-1.3 3.9-1.3L8 1.5z" stroke="currentColor" stroke-width="1.35" stroke-linejoin="round" />
            <path d="M12.5 11l.7 1.6 1.6.7-1.6.7-.7 1.6-.7-1.6-1.6-.7 1.6-.7.7-1.6z" fill="currentColor" />
          </svg>
          <div>
            <strong>Shaders & Effects</strong>
            <span>Real-time WebGL surfaces for images, cards & hero shapes</span>
          </div>
        </div>
        <button type="button" class="icon-btn" aria-label="Close shaders gallery" onclick={() => { open = false; }}>×</button>
      </div>

      <div class="shader-bar">
        <div class="typo-filter-pills shader-tabs" role="tablist">
          {#each [["all", "All (10)"], ["surface", "Image & Surface"], ["animated", "Animated"]] as [id, label] (id)}
            <button
              type="button"
              role="tab"
              aria-selected={category === id}
              class:on={category === id}
              onclick={() => { category = id as "all" | "surface" | "animated"; }}
            >{label}</button>
          {/each}
        </div>
        <label class="typo-search-fld shader-search">
          <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><circle cx="7" cy="7" r="4.5" stroke="currentColor" stroke-width="1.4" /><path d="M10.5 10.5L14 14" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" /></svg>
          <input aria-label="Filter shaders" placeholder="Search presets…" bind:value={query}>
        </label>
      </div>

      <div class="shader-grid">
        {#each filtered as p (p.id)}
          <button
            type="button"
            class="shader-card"
            class:on={activePreset === p.id}
            data-shader-preset={p.id}
            onclick={() => void choosePreset(p.id)}
          >
            <div class="shader-thumb-wrap">
              <canvas class="shader-thumb" width="240" height="152" use:renderPreviewThumb={p}></canvas>
              {#if p.animated}<span class="shader-badge">Live</span>{/if}
            </div>
            <div class="shader-card-meta">
              <span class="shader-card-name">{p.name}</span>
              <span class="shader-card-desc">{p.description}</span>
            </div>
          </button>
        {/each}
      </div>
    </div>
  </div>
{/if}
