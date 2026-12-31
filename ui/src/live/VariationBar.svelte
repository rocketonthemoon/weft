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
  const label = $derived(
    index === 0
      ? "Original"
      : `${index} of ${totalNew} · ${current?.name ?? current?.id ?? ""}`
  );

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
  <span class="title" title={set.title}>{set.title}</span>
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
    <span class="label" title={label}>{label}</span>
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
  </div>
  <div class="actions">
    <button
      class="use"
      type="button"
      disabled={busy || !current}
      title="Keep this variant and ask the agent to remove scaffolding"
      onclick={() => current && onuse(current.id, current.name)}
    >Use this</button>
    <button
      class="discard"
      type="button"
      aria-label="Discard {set.title} variations"
      title="Clear variation bar"
      onclick={ondiscard}
    >Discard</button>
  </div>
</div>

<style>
  .variation-bar {
    display: flex;
    align-items: center;
    gap: 8px;
    flex: none;
    margin: 6px 8px 0;
    padding: 4px 6px 4px 10px;
    border: 1px solid var(--edge);
    border-radius: 2px;
    background: var(--raised);
    color: var(--ink);
    min-width: 0;
    outline: none;
  }
  .variation-bar:focus-visible {
    border-color: var(--ink-hi);
  }
  .title {
    flex: 0 1 auto;
    max-width: 110px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 600;
    color: var(--ink-hi);
    font-size: 12px;
  }
  .pager {
    display: flex;
    align-items: center;
    gap: 2px;
    flex: 1 1 auto;
    min-width: 0;
  }
  .label {
    flex: 1 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12px;
    color: var(--ink-2);
    text-align: center;
  }
  .actions {
    display: flex;
    align-items: center;
    gap: 4px;
    flex: none;
  }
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
  .use, .discard {
    height: 22px;
    padding: 0 8px;
    border-radius: 2px;
    font-size: 12px;
    white-space: nowrap;
  }
  .use {
    background: var(--blue);
    color: var(--on);
    font-weight: 600;
  }
  .use:hover:enabled {
    background: var(--blue-hover);
  }
  .use:disabled {
    opacity: 0.5;
    cursor: default;
  }
  .discard {
    border: 1px solid var(--edge);
    color: var(--ink-2);
  }
  .discard:hover {
    background: var(--hover-2);
    border-color: var(--ink-hi);
    color: var(--ink-hi);
  }
</style>
