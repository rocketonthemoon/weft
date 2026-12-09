<script lang="ts">
  // Floating Shaders popover anchored beside #rail (or Filters +).
  // Renders live WebGL thumbnails for the 10 curated presets cleanly without modal chrome or filler copy.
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
      shaderEngine.renderToCanvas(canvas, 200, 125, spec, `gallery:${preset.id}`, `gallery:${preset.id}`, null, tSec);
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
    <div bind:this={dialogEl} class="shader-pop" role="dialog" aria-label="Shaders">
      <div class="shader-head">
        <strong>Shaders</strong>
        <label class="fld shader-search">
          <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><circle cx="7" cy="7" r="4.5" stroke="currentColor" stroke-width="1.4" /><path d="M10.5 10.5L14 14" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" /></svg>
          <input aria-label="Filter shaders" placeholder="Filter…" bind:value={query}>
        </label>
        <button type="button" class="icon-btn" aria-label="Close shaders gallery" onclick={() => { open = false; }}>×</button>
      </div>

      <div class="shader-bar">
        <div class="seg shader-tabs" role="tablist">
          {#each [["all", "All"], ["surface", "Surface"], ["animated", "Animated"]] as [id, label] (id)}
            <button
              type="button"
              role="tab"
              aria-selected={category === id}
              class:on={category === id}
              onclick={() => { category = id as "all" | "surface" | "animated"; }}
            >{label}</button>
          {/each}
        </div>
      </div>

      <div class="shader-grid">
        {#each filtered as p (p.id)}
          <button
            type="button"
            class="shader-card"
            class:on={activePreset === p.id}
            data-shader-preset={p.id}
            title={p.description}
            onclick={() => void choosePreset(p.id)}
          >
            <div class="shader-thumb-wrap">
              <canvas class="shader-thumb" width="200" height="125" use:renderPreviewThumb={p}></canvas>
            </div>
            <span class="shader-card-name">{p.name}</span>
          </button>
        {/each}
      </div>
    </div>
  </div>
{/if}
