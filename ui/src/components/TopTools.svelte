<script lang="ts">
  // The top bar's tools, as in Sketch: rounded groups of icon buttons above the canvas. Insert (a drawing tool or an
  // image), auto layout, the vector tools (edit, flatten, split, swap fill and stroke), booleans, layer order and flips.
  // Each button runs the same action as the context bar, shortcut or inspector (weft.ctxAction), and is enabled only when
  // the selection allows it (weft.toolbarModel).
  import { flushSync } from "svelte";
  import { weft } from "../lib/bridge.svelte.ts";

  type Model = ReturnType<typeof weft.toolbarModel>;
  let m = $state.raw<Model>(weft.toolbarModel());
  const refresh = () => { m = weft.toolbarModel(); flushSync(); };
  weft.events.addEventListener("overlay", refresh);
  weft.events.addEventListener("inspector", refresh);

  let insertOpen = $state(false);
  let insertBtn: HTMLButtonElement | undefined = $state();
  const INSERT = [
    ["frame", "Frame", "F", "M4.5 1v14M11.5 1v14M1 4.5h14M1 11.5h14"],
    ["rect", "Rectangle", "R", "M3.5 2.5h9a1 1 0 011 1v9a1 1 0 01-1 1h-9a1 1 0 01-1-1v-9a1 1 0 011-1z"],
    ["ellipse", "Ellipse", "O", "M8 2.5a5.5 5.5 0 110 11 5.5 5.5 0 010-11z"],
    ["line", "Line", "L", "M3 13L13 3"],
    ["pen", "Pen", "P", "M12.5 2L14 3.5 9.5 11 3.5 12.5 5 6.5 12.5 2zM3.5 12.5L7.5 8.5"],
    ["pencil", "Pencil", "B", "M10.8 2.8a1.5 1.5 0 012.1 2.1L5.6 12.2l-3.1.8.8-3.1zM9.5 4.1l2.4 2.4"],
    ["text", "Text", "T", "M3 3.5h10M8 3.5v9.5M6 13h4"],
  ] as const;
  const pick = (tool: string) => { insertOpen = false; weft.setTool(tool); };
  const image = () => { insertOpen = false; void weft.insertImage(); };
  const act = (a: string) => weft.ctxAction(a);
  function outside(e: PointerEvent) {
    if (insertOpen && !(e.target as Element).closest?.(".tt-insert-menu, [data-top-tool='insert']")) insertOpen = false;
  }
  function esc(e: KeyboardEvent) { if (insertOpen && e.key === "Escape") { e.stopPropagation(); insertOpen = false; insertBtn?.focus(); } }
  const menuPos = $derived.by(() => {
    if (!insertOpen || !insertBtn) return "";
    const r = insertBtn.getBoundingClientRect();
    return `left:${Math.round(r.left)}px;top:${Math.round(r.bottom + 6)}px`;
  });
</script>

<svelte:window onpointerdown={outside} onkeydowncapture={esc} />

<div class="tt-group">
  <button type="button" class="tt" data-top-tool="insert" bind:this={insertBtn} aria-haspopup="menu" aria-expanded={insertOpen} title="Insert" aria-label="Insert" onclick={() => (insertOpen = !insertOpen)}>
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true"><path d="M10 4.5v11M4.5 10h11" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" /></svg>
    <svg class="tt-caret" viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M3.5 4.75L6 7.25l2.5-2.5" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" /></svg>
  </button>
</div>

<div class="tt-group">
  <button type="button" class="tt" data-top-tool="auto-layout" disabled={!m.hasSel || (m.multi && !m.canWrapFlex)} title="Auto layout (Shift+A)" aria-label="Auto layout" onclick={() => act(m.multi ? "wrap-flex" : "flex")}>
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true"><rect x="2.75" y="4.25" width="14.5" height="11.5" rx="2" stroke="currentColor" stroke-width="1.4" /><rect x="5.5" y="7" width="3.75" height="6" rx="1" fill="currentColor" /><rect x="10.75" y="7" width="3.75" height="6" rx="1" fill="currentColor" opacity=".5" /></svg>
  </button>
</div>

<div class="tt-group">
  <button type="button" class="tt" data-top-tool="vec-edit" disabled={!m.isVector} title="Edit points (Enter)" aria-label="Edit points" onclick={() => act("vec-edit")}>
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true"><path d="M4.5 15C6.5 6 13.5 14 15.5 5" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" /><rect x="2.75" y="13.25" width="3.5" height="3.5" rx=".6" fill="var(--panel)" stroke="currentColor" stroke-width="1.2" /><rect x="13.75" y="3.25" width="3.5" height="3.5" rx=".6" fill="var(--panel)" stroke="currentColor" stroke-width="1.2" /></svg>
  </button>
  <button type="button" class="tt" data-top-tool="vec-flatten" disabled={!m.canFlatten} title="Flatten" aria-label="Flatten" onclick={() => act("vec-flatten")}>
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true"><path d="M3.5 5.5h8l3 3v6h-11z" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round" /><path d="M11.5 5.5v3h3" stroke="currentColor" stroke-width="1.2" stroke-linejoin="round" /></svg>
  </button>
  <button type="button" class="tt" data-top-tool="vec-split" disabled={!m.canSplit} title="Split into shapes" aria-label="Split" onclick={() => act("vec-split")}>
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true"><rect x="2.75" y="5" width="6" height="10" rx="1.5" stroke="currentColor" stroke-width="1.4" /><rect x="11.25" y="5" width="6" height="10" rx="1.5" stroke="currentColor" stroke-width="1.4" /></svg>
  </button>
  <button type="button" class="tt" data-top-tool="vec-swap" disabled={!m.isVector} title="Swap fill and stroke (Shift+X)" aria-label="Swap fill and stroke" onclick={() => act("vec-swap")}>
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true"><path d="M4 7.5h10.5L12 5M16 12.5H5.5L8 15" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" /></svg>
  </button>
</div>

<div class="tt-group">
  <button type="button" class="tt" data-top-tool="bool-union" disabled={!m.canBoolean} title="Union" aria-label="Union" onclick={() => act("bool-union")}>
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true"><path d="M3.5 3.5h8.5v4.5h4.5v8.5H8v-4.5H3.5z" fill="currentColor" fill-opacity=".22" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round" /></svg>
  </button>
  <button type="button" class="tt" data-top-tool="bool-subtract" disabled={!m.canBoolean} title="Subtract" aria-label="Subtract" onclick={() => act("bool-subtract")}>
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true"><path d="M3.5 3.5h8.5v4.5H8v4H3.5z" fill="currentColor" fill-opacity=".22" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round" /><rect x="8" y="8" width="8.5" height="8.5" rx=".5" stroke="currentColor" stroke-width="1.2" stroke-dasharray="2 1.6" /></svg>
  </button>
  <button type="button" class="tt" data-top-tool="bool-intersect" disabled={!m.canBoolean} title="Intersect" aria-label="Intersect" onclick={() => act("bool-intersect")}>
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true"><rect x="3.5" y="3.5" width="8.5" height="8.5" rx=".5" stroke="currentColor" stroke-width="1.2" stroke-opacity=".45" /><rect x="8" y="8" width="8.5" height="8.5" rx=".5" stroke="currentColor" stroke-width="1.2" stroke-opacity=".45" /><rect x="8" y="8" width="4" height="4" fill="currentColor" fill-opacity=".35" stroke="currentColor" stroke-width="1.4" /></svg>
  </button>
  <button type="button" class="tt" data-top-tool="bool-difference" disabled={!m.canBoolean} title="Difference" aria-label="Difference" onclick={() => act("bool-difference")}>
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true"><path d="M3.5 3.5h8.5v4.5h4.5v8.5H8v-4.5H3.5z" fill="currentColor" fill-opacity=".22" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round" /><rect x="8" y="8" width="4" height="4" fill="var(--panel)" stroke="currentColor" stroke-width="1.2" /></svg>
  </button>
</div>

<div class="tt-group">
  <button type="button" class="tt" data-top-tool="forward" disabled={!m.canForward} title="Bring forward (Ctrl+])" aria-label="Bring forward" onclick={() => act("forward")}>
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true"><rect x="3.5" y="7.5" width="9" height="9" rx="1.5" stroke="currentColor" stroke-width="1.3" opacity=".5" /><rect x="7.5" y="3.5" width="9" height="9" rx="1.5" fill="var(--panel)" stroke="currentColor" stroke-width="1.4" /><rect x="7.5" y="3.5" width="9" height="9" rx="1.5" fill="currentColor" fill-opacity=".22" /></svg>
  </button>
  <button type="button" class="tt" data-top-tool="backward" disabled={!m.canBackward} title="Send backward (Ctrl+[)" aria-label="Send backward" onclick={() => act("backward")}>
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true"><rect x="7.5" y="3.5" width="9" height="9" rx="1.5" stroke="currentColor" stroke-width="1.3" opacity=".5" /><rect x="3.5" y="7.5" width="9" height="9" rx="1.5" fill="var(--panel)" stroke="currentColor" stroke-width="1.4" /><rect x="3.5" y="7.5" width="9" height="9" rx="1.5" fill="currentColor" fill-opacity=".22" /></svg>
  </button>
</div>

<div class="tt-group">
  <button type="button" class="tt" data-top-tool="flip-h" disabled={!m.canFlip} title="Flip horizontal (Shift+H)" aria-label="Flip horizontal" onclick={() => act("flip-h")}>
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true"><path d="M10 3v14" stroke="currentColor" stroke-width="1.1" stroke-dasharray="1.6 1.6" /><path d="M8 5.5L3 14.5h5zM12 5.5l5 9h-5z" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round" /><path d="M12 5.5l5 9h-5z" fill="currentColor" fill-opacity=".22" /></svg>
  </button>
  <button type="button" class="tt" data-top-tool="flip-v" disabled={!m.canFlip} title="Flip vertical (Shift+V)" aria-label="Flip vertical" onclick={() => act("flip-v")}>
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true"><path d="M3 10h14" stroke="currentColor" stroke-width="1.1" stroke-dasharray="1.6 1.6" /><path d="M5.5 8L14.5 3v5zM5.5 12l9 5v-5z" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round" /><path d="M5.5 12l9 5v-5z" fill="currentColor" fill-opacity=".22" /></svg>
  </button>
</div>

{#if insertOpen}
  <div class="menu tt-insert-menu" role="menu" aria-label="Insert" style={menuPos}>
    {#each INSERT as [tool, label, key, d] (tool)}
      <button type="button" role="menuitem" data-insert={tool} class:on={weft.tool === tool} onclick={() => pick(tool)}>
        <svg width="15" height="15" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path {d} stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" /></svg>
        <span>{label}</span><kbd>{key}</kbd>
      </button>
    {/each}
    <div class="sep"></div>
    <button type="button" role="menuitem" data-insert="image" onclick={image}>
      <svg width="15" height="15" viewBox="0 0 16 16" fill="none" aria-hidden="true"><rect x="2" y="3" width="12" height="10" rx="1.5" stroke="currentColor" stroke-width="1.4" /><circle cx="5.75" cy="6.5" r="1.25" fill="currentColor" /><path d="M2.5 11.5l3.5-3 3 2.5 2-1.5 2.5 2" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round" /></svg>
      <span>Image…</span>
    </button>
  </div>
{/if}
