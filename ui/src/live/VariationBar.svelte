<script lang="ts">
  import type { VariationSet } from "./agentTypes.ts";

  let {
    set,
    busy = false,
    onselect,
    onuse,
    ondiscard,
    onescape,
  }: {
    set: VariationSet;
    busy?: boolean;
    onselect: (variantId: string) => void;
    onuse: (variantId: string, variantName: string) => void;
    ondiscard: () => void;
    onescape?: () => void;
  } = $props();

  const index = $derived(Math.max(0, set.variants.findIndex((v) => v.id === set.active)));
  const current = $derived(set.variants[index] ?? set.variants[0]);
  const totalNew = $derived(Math.max(0, set.variants.length - 1));
  const name = $derived(index === 0 ? "Original" : current?.name ?? current?.id ?? "");

  function step(delta: number) {
    if (set.variants.length < 2) return;
    const next = (index + delta + set.variants.length) % set.variants.length;
    onselect(set.variants[next].id);
  }

  function onkeydown(e: KeyboardEvent) {
    if (e.isComposing) return;
    if (e.key === "ArrowLeft") {
      e.preventDefault();
      step(-1);
    } else if (e.key === "ArrowRight") {
      e.preventDefault();
      step(1);
    } else if (e.key === "Escape") {
      e.preventDefault();
      onescape?.();
    }
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div
  class="variation-bar"
  role="group"
  tabindex="0"
  aria-label="Variations: {set.title}"
  {onkeydown}
>
  <div class="head"><span class="title" title={set.title}>{set.title}</span><span class="count">{index ? `${index} of ${totalNew}` : ""}</span></div>
  <div class="foot">
  <div class="pager">
    <button
      class="icon"
      type="button"
      aria-label="Previous variation"
      title="Previous (←)"
      disabled={set.variants.length < 2}
      onclick={() => step(-1)}
    >
      <i aria-hidden="true" class="codicon codicon-chevron-left"></i>
    </button>
    <button
      class="icon"
      type="button"
      aria-label="Next variation"
      title="Next (→)"
      disabled={set.variants.length < 2}
      onclick={() => step(1)}
    >
      <i aria-hidden="true" class="codicon codicon-chevron-right"></i>
    </button>
    <span class="label" title={name}>{name}</span>
  </div>
  <div class="actions">
    <button
      class="discard"
      type="button"
      aria-label="Discard {set.title} variations"
      title="Back to the original look"
      onclick={ondiscard}
    >Discard</button>
    <button
      class="use"
      type="button"
      disabled={busy || !current}
      title="Keep this one. The agent takes the others out of the code"
      onclick={() => current && onuse(current.id, current.name)}
    >Use this</button>
  </div>
  </div>
</div>

<style>
  /* Like the card of edits above it: what it is about, and below that what to do. */
  .variation-bar { display: flex; flex-direction: column; gap: 6px; flex: none; margin: 6px 8px 0; padding: 8px 6px 8px 10px; background: var(--raised); min-width: 0; outline: none; }
  .variation-bar:focus-visible { box-shadow: inset 0 0 0 1px var(--ink-hi); }
  .head, .foot { display: flex; align-items: center; gap: 8px; min-width: 0; }
  .title { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 600; color: var(--ink-hi); }
  .count { flex: none; padding-right: 6px; color: var(--ink-3); }
  /* The arrows come first, so that they stay where the mouse is, however long the name is. */
  .pager { display: flex; flex: 1; align-items: center; gap: 2px; min-width: 0; margin-left: -6px; }
  .label { min-width: 0; margin-left: 4px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-2); }
  .actions { display: flex; flex: none; align-items: center; gap: 6px; }
  .icon {
    display: grid;
    place-items: center;
    flex: none;
    width: 22px;
    height: 22px;
    border-radius: 2px;
    color: var(--ink-2);
  }
  .icon:hover:enabled {
    background: var(--hover-2);
    color: var(--ink-hi);
  }
  .icon:disabled {
    opacity: 0.4;
    cursor: default;
  }
  .use, .discard { height: 28px; padding: 0 11px; border: 1px solid var(--edge); border-radius: 2px; white-space: nowrap; }
  .use { border-color: var(--blue); }
  .use:hover:enabled, .discard:hover { background: var(--hover-2); border-color: var(--ink-hi); }
  .use:disabled { opacity: 0.5; cursor: default; }
</style>
