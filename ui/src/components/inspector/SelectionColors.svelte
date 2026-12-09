<script lang="ts">
  // Selection colors, as in Figma: the colours used by the selected layers and everything inside them, the same
  // colour grouped however it is written (#fff, white, rgb(255 255 255)). Changing one changes every use of it in the
  // selection, inside shadows and gradients too, as one undo step; the target button selects the layers using it.
  // Colours from shared classes are the Styles' to change, so they aren't listed.
  import { weft } from "../../lib/bridge.svelte.ts";
  import Section from "./Section.svelte";
  import FxColor from "./FxColor.svelte";
  import { collectColors, defaultColorKey, recolorOps, type ColorLayer, type SelColor } from "../../lib/selcolors.ts";

  let { layers }: { layers: ColorLayer[] } = $props();
  const LIMIT = 8;
  let all = $state(false);
  let hoveredKey = $state<string | null>(null);

  // In the browser every CSS colour form counts, a var() when it resolves to a colour, and the canvas says which are
  // the same colour.
  const ctx = typeof document !== "undefined" ? document.createElement("canvas").getContext("2d") : null;
  const supports = (t: string) => typeof CSS !== "undefined" && CSS.supports ? CSS.supports("color", t) : false;
  const isColor = (t: string) => (/^var\(/i.test(t) ? supports(weft.h.resolveVars(t)) && !/^(transparent|currentcolor)$/i.test(weft.h.resolveVars(t).trim()) : supports(t));
  const keyOf = (t: string) => {
    if (/^var\(/i.test(t)) return t.replace(/\s+/g, "");
    if (!ctx) return defaultColorKey(t);
    ctx.fillStyle = "#000";
    ctx.fillStyle = t;
    return defaultColorKey(String(ctx.fillStyle));
  };
  const colors = $derived(collectColors(layers, isColor, keyOf));
  const shown = $derived(all ? colors : colors.slice(0, LIMIT));
  const byId = $derived(new Map(layers.map((l) => [l.id, l])));

  async function recolor(c: SelColor, next: string) {
    const ops = recolorOps(c, next, byId, isColor, keyOf);
    if (!ops.length) return;
    for (let i = 0; i < ops.length; i += 500) await weft.batchEdit(ops.slice(i, i + 500));
  }
  const users = (c: SelColor) => [...new Set(c.uses.map((u) => u.id))];

  $effect(() => {
    const match = hoveredKey ? colors.find((c) => c.key === hoveredKey) : null;
    weft.setHighlights(match ? users(match) : []);
  });
  $effect(() => () => weft.setHighlights([]));
</script>

{#if colors.length && layers.length > 1}
  <Section key="node-selection-colors" title="Selection colors" collapsible={false} meta={String(colors.length)} info="Every colour used by the selected layers and the layers inside them. Changing one changes it everywhere in the selection.">
    {#each shown as c (c.key)}
      <div
        class="fx-line sel-color"
        role="group"
        aria-label={`Color ${c.token}`}
        data-sel-color={c.key}
        onmouseenter={() => (hoveredKey = c.key)}
        onmouseleave={() => { if (hoveredKey === c.key) hoveredKey = null; }}
        onfocusin={() => (hoveredKey = c.key)}
        onfocusout={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node | null) && hoveredKey === c.key) hoveredKey = null; }}
      >
        <FxColor color={c.token} label="Selection color" onchange={(next) => recolor(c, next)} />
        <button type="button" class="icon-btn sel-color-pick" title={`Select the ${users(c).length === 1 ? "layer" : `${users(c).length} layers`} using it`} aria-label="Select layers using this color" onclick={() => { hoveredKey = null; weft.selectMany(users(c)); }}>
          <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><circle cx="8" cy="8" r="4.5" stroke="currentColor" stroke-width="1.4" /><path d="M8 1.5v2.5M8 12v2.5M1.5 8H4M12 8h2.5" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" /></svg>
        </button>
        <span class="sel-color-count" title={`${c.count} ${c.count === 1 ? "use" : "uses"}`}>{c.count}</span>
      </div>
    {/each}
    {#if colors.length > LIMIT}
      <button type="button" class="link-toggle" data-sel-colors-all onclick={() => (all = !all)}>{all ? "Show fewer" : `Show all ${colors.length}`}</button>
    {/if}
  </Section>
{/if}
