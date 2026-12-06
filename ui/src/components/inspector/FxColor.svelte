<script lang="ts">
  // A shadow's or border's colour: a swatch with the native picker, the CSS colour as text, and its opacity in %.
  // None of these carry data-style: the Shadows / Border editor composes the whole property and commits it.
  // Opacity is only editable for hex and rgb() colours; var(--…) and named colours keep theirs.
  import { weft } from "../../lib/bridge.svelte.ts";
  import { colorParts, withAlpha } from "../../lib/cssfx.ts";
  let { color, label = "Color", onchange }: { color: string, label?: string, onchange: (c: string) => void } = $props();
  const parts = $derived(colorParts(color)); // the colour as written: a var() keeps its variable, so no opacity field
  const alpha = $derived(parts ? String(Math.round(parts.alpha * 100)) : "");
  const swatch = $derived(weft.h.resolveVars(color));
  // With the opacity in its own field the text shows just the hex, as Sketch and Figma do; var() and the rest as written.
  const shown = $derived(parts ? parts.hex : color);

  function setText(el: HTMLInputElement) {
    const v = el.value.trim();
    if (!v) { el.value = shown; return; }
    if (typeof CSS !== "undefined" && CSS.supports && !CSS.supports("color", v)) {
      weft.toast(`“${v}” isn't a valid color`, { ms: 3000 });
      el.value = shown;
      return;
    }
    // A colour typed without its own opacity keeps the one in the % field, unless that is 0 (it would stay invisible).
    const typed = colorParts(v);
    const next = typed && typed.alpha === 1 && parts && parts.alpha < 1 && parts.alpha > 0 ? withAlpha(typed.hex, parts.alpha) : v;
    if (next !== color) onchange(next);
  }
  function setAlpha(el: HTMLInputElement) {
    if (!parts) return;
    const n = Number(el.value.replace("%", "").trim());
    if (!Number.isFinite(n)) { el.value = alpha; return; }
    const next = withAlpha(parts.hex, Math.max(0, Math.min(100, n)) / 100);
    if (next !== color) onchange(next);
  }
</script>

<div class="fx-color">
  <label class="fld fx-color-fld" title={label}>
    <span class="swatch" class:empty={!swatch} style={swatch ? `background:${swatch}` : ""}><input type="color" aria-label={`${label} picker`} value={parts?.hex || weft.h.hex6(swatch)} onchange={(e) => onchange(withAlpha((e.currentTarget as HTMLInputElement).value, parts?.alpha ?? 1))}></span>
    <input aria-label={label} value={shown} title={color} data-mono="" list="root-vars" onchange={(e) => setText(e.currentTarget as HTMLInputElement)}>
  </label>
  <label class="fld fx-alpha" title="Opacity" class:off={!parts}><input aria-label={`${label} opacity`} value={alpha} disabled={!parts} placeholder="—" onchange={(e) => setAlpha(e.currentTarget as HTMLInputElement)}><span>%</span></label>
</div>
