<script lang="ts">
  // Colour field: a swatch with an anchored custom SV picker plus a text input, both carrying {attr}={key} (data-style for layer
  // styles, data-page for the page surface). `fallback` is shown when the value is unset instead of the "no fill" slash.
  import { weft } from "../../lib/bridge.svelte.ts";
  import ColorPopover from "./ColorPopover.svelte";

  let { key, value, placeholder = "none", attr = "data-style", fallback = "", target = "" }: { key: string, value: string, placeholder?: string, attr?: string, fallback?: string, target?: string } = $props();
  const h = weft.h;
  const shown = $derived(h.resolveVars(!value || value === "transparent" || value === "none" ? fallback : value));

  let popOpen = $state(false);
  let swatchEl = $state<HTMLSpanElement | null>(null);
  let textEl = $state<HTMLInputElement | null>(null);

  function applyColor(next: string) {
    if (!textEl) return;
    textEl.value = next;
    textEl.dispatchEvent(new Event("change", { bubbles: true }));
  }
</script>

<label class="fld">
  <span class="swatch" class:empty={!shown} style={shown ? `background:${shown}` : ""} bind:this={swatchEl}>
    <input
      type="color"
      {...{ [attr]: key }}
      data-attr-target={target || undefined}
      value={h.hex6(shown || value)}
      onclick={(e) => { e.preventDefault(); e.stopPropagation(); popOpen = !popOpen; }}
    >
  </span>
  <input
    bind:this={textEl}
    {...{ [attr]: key }}
    data-attr-target={target || undefined}
    value={value || ""}
    {placeholder}
    list="root-vars"
  >
</label>

{#if popOpen}
  <ColorPopover
    anchorEl={swatchEl}
    color={value || shown || "#000000"}
    label={key}
    onchange={applyColor}
    onclose={() => { popOpen = false; }}
  />
{/if}
