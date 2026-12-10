<script lang="ts">
  // A colour row: swatch + anchored custom SV picker, CSS colour text (or a linked var() token pill),
  // opacity in %, and (when rootVars are passed) a token picker / unlink control.
  import { tick } from "svelte";
  import { weft } from "../../lib/bridge.svelte.ts";
  import { colorParts, cssVarRef, withAlpha } from "../../lib/cssfx.ts";
  import ColorPopover from "./ColorPopover.svelte";

  let {
    color,
    label = "Color",
    onchange,
    rootVars,
    fillMode,
    onSwitchFillMode,
  }: {
    color: string,
    label?: string,
    onchange: (c: string) => void,
    rootVars?: Record<string, string>,
    fillMode?: "solid" | "gradient" | "image",
    onSwitchFillMode?: (mode: "solid" | "linear" | "image") => void,
  } = $props();

  const parts = $derived(colorParts(color)); // hex + alpha for hex/rgb()/hsl(); null for var() and named colours
  const alpha = $derived(parts ? String(Math.round(parts.alpha * 100)) : "");
  const swatch = $derived(weft.h.resolveVars(color));
  const shown = $derived(parts ? parts.hex : color);
  const varRef = $derived(rootVars !== undefined ? cssVarRef(color) : null);
  const tokenLabel = $derived(varRef ? varRef.name.replace(/^--/, "") : "");

  let editingRaw = $state(false);
  let popTab = $state<"solid" | "tokens" | null>(null);
  let textEl = $state<HTMLInputElement | null>(null);
  let swatchEl = $state<HTMLSpanElement | null>(null);
  let tokensBtnEl = $state<HTMLButtonElement | null>(null);

  function togglePop(tab: "solid" | "tokens") {
    popTab = popTab === tab ? null : tab;
  }

  function setText(el: HTMLInputElement) {
    if (weft.h.isCancelling(el)) return;
    const v = el.value.trim();
    if (!v) { el.value = shown; return; }
    if (typeof CSS !== "undefined" && CSS.supports && !CSS.supports("color", v)) {
      weft.toast(`“${v}” isn't a valid color`, { ms: 3000 });
      el.value = shown;
      return;
    }
    // Keep current alpha when a bare hex is typed onto a semi-transparent colour (unless alpha is 0).
    const typed = colorParts(v);
    const next = typed && typed.alpha === 1 && parts && parts.alpha < 1 && parts.alpha > 0 ? withAlpha(typed.hex, parts.alpha) : v;
    if (next !== color) onchange(next);
  }

  function setAlpha(el: HTMLInputElement) {
    if (weft.h.isCancelling(el) || !parts) return;
    const n = Number(el.value.replace("%", "").trim());
    if (!Number.isFinite(n)) { el.value = alpha; return; }
    const next = withAlpha(parts.hex, Math.max(0, Math.min(100, n)) / 100);
    if (next !== color) onchange(next);
  }

  async function startRawEdit() {
    editingRaw = true;
    await tick();
    textEl?.focus();
    textEl?.select();
  }

  function unlinkToken() {
    if (!varRef) return;
    const resolved = swatch && swatch !== color ? swatch : (varRef.fallback || "#ffffff");
    const p = colorParts(resolved);
    onchange(p ? withAlpha(p.hex, p.alpha) : resolved);
  }
</script>

<div class="fx-color">
  <label class="fld fx-color-fld" class:has-token={Boolean(varRef && !editingRaw)} title={label}>
    <span class="swatch" class:empty={!swatch} style={swatch ? `background:${swatch}` : ""} bind:this={swatchEl}>
      <input
        type="color"
        aria-label={`${label} picker`}
        value={parts?.hex || weft.h.hex6(swatch)}
        onclick={(e) => { e.preventDefault(); e.stopPropagation(); togglePop("solid"); }}
        onchange={(e) => onchange(withAlpha((e.currentTarget as HTMLInputElement).value, parts?.alpha ?? 1))}
      >
    </span>
    {#if varRef && !editingRaw}
      <button type="button" class="fx-token-pill" title={`${varRef.name} (${swatch || color}) · Click to edit`} onclick={startRawEdit}>{tokenLabel}</button>
    {/if}
    <input
      bind:this={textEl}
      class:fx-sr-input={Boolean(varRef && !editingRaw)}
      aria-label={label}
      value={shown}
      title={color}
      data-mono=""
      list="root-vars"
      onchange={(e) => { editingRaw = false; setText(e.currentTarget as HTMLInputElement); }}
      onblur={() => { editingRaw = false; }}
    >
  </label>
  <label class="fld fx-alpha" title="Opacity" class:off={!parts}>
    <input
      aria-label={`${label} opacity`}
      value={alpha}
      disabled={!parts}
      placeholder="—"
      onchange={(e) => setAlpha(e.currentTarget as HTMLInputElement)}
    ><span>%</span>
  </label>
  {#if rootVars !== undefined}
    {#if varRef}
      <button
        type="button"
        class="icon-btn fx-token-btn is-linked"
        data-fx-unlink
        title={`Unlink ${varRef.name}`}
        aria-label="Unlink color token"
        onclick={unlinkToken}
      >
        <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true">
          <path d="M6.6 9.4 5.2 10.8a2.3 2.3 0 1 1-3.25-3.25l1.8-1.8a2.3 2.3 0 0 1 3.25 0M9.4 6.6l1.4-1.4a2.3 2.3 0 1 1 3.25 3.25l-1.8 1.8a2.3 2.3 0 0 1-3.25 0" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" />
          <path d="m3 3 10 10" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" />
        </svg>
      </button>
    {:else}
      <button
        type="button"
        bind:this={tokensBtnEl}
        class="icon-btn fx-token-btn"
        class:on={popTab === "tokens"}
        data-fx-tokens
        title="Color variables"
        aria-label="Color tokens"
        aria-expanded={popTab === "tokens"}
        onclick={() => togglePop("tokens")}
      >
        <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true">
          <circle cx="5.2" cy="5.2" r="2.1" stroke="currentColor" stroke-width="1.3" />
          <circle cx="10.8" cy="5.2" r="2.1" stroke="currentColor" stroke-width="1.3" />
          <circle cx="5.2" cy="10.8" r="2.1" stroke="currentColor" stroke-width="1.3" />
          <circle cx="10.8" cy="10.8" r="2.1" stroke="currentColor" stroke-width="1.3" />
        </svg>
      </button>
    {/if}
  {/if}

  {#if popTab}
    <ColorPopover
      anchorEl={popTab === "tokens" && tokensBtnEl ? tokensBtnEl : swatchEl}
      {color}
      {label}
      {rootVars}
      initialTab={popTab}
      {fillMode}
      {onSwitchFillMode}
      {onchange}
      onclose={() => { popTab = null; }}
    />
  {/if}
</div>
