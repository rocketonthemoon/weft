<script lang="ts" generics="T">
  // A list that drops down at the top of the window: type to find, Enter takes it.
  import type { Snippet } from "svelte";

  let { name, field, hint, list, none, text = $bindable(""), id, title, row, onchoose, onclose }: {
    name: string; field: string; hint: string; list: T[] | null; none: string; text?: string;
    id: (one: T) => string; title?: (one: T) => string; row: Snippet<[T]>; onchoose: (one: T) => void; onclose: () => void } = $props();
  let at = $state(0);
  let box: HTMLElement;
  const from = document.activeElement as HTMLElement | null;

  $effect(() => { void list; at = 0; });
  $effect(() => {
    void at;
    box?.querySelector(".on")?.scrollIntoView({ block: "nearest" });
  });
  const focused = (node: HTMLElement) => node.focus();
  // However it closes, the focus goes back, unless something else took it.
  $effect(() => () => { setTimeout(() => { if (document.activeElement === document.body) from?.focus(); }); });
  let mouse = ""; // A list that opens under the mouse hears a move that nobody made.
  const over = (e: PointerEvent, i: number) => { const now = `${e.clientX} ${e.clientY}`; if (mouse && mouse !== now) at = i; mouse = now; };
  const leave = () => { onclose(); from?.focus(); };
  const take = (one: T) => { leave(); onchoose(one); };
  function key(e: KeyboardEvent) {
    const n = list?.length ?? 0;
    if (e.key === "Escape") leave();
    else if (e.key === "Tab") { /* there is nothing else to go to */ }
    else if (e.key === "ArrowDown") { if (n) at = Math.min(n - 1, at + 1); }
    else if (e.key === "ArrowUp") at = Math.max(0, at - 1);
    else if (e.key === "Enter") { if (list?.[at]) take(list[at]); }
    else return;
    e.preventDefault();
    e.stopPropagation();
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="behind" onclick={leave}></div>
<div class="picker" role="dialog" aria-label={name} tabindex="-1" onkeydown={key} bind:this={box}>
  <input use:focused role="combobox" aria-expanded="true" aria-controls="picks" aria-activedescendant={list?.length ? `pick-${at}` : undefined} aria-label={field} placeholder={hint} spellcheck="false" bind:value={text} />
  <div id="picks" role="listbox" aria-label={name}>
    {#each list ?? [] as one, i (id(one))}
      <button id="pick-{i}" role="option" tabindex="-1" aria-selected={i === at} class:on={i === at} title={title?.(one)} onclick={() => take(one)} onpointermove={(e) => over(e, i)}>{@render row(one)}</button>
    {/each}
    {#if list && !list.length}<p>{none}</p>{/if}
  </div>
</div>

<style>
  .behind { position: fixed; inset: 0; z-index: 60; }
  .picker { position: fixed; top: 6px; left: 50%; z-index: 61; width: min(560px, calc(100vw - 32px)); padding: 10px; transform: translateX(-50%); background: var(--over); box-shadow: 0 0 0 3px var(--panel); }
  input { width: 100%; height: 34px; padding: 0 10px; border: 1px solid var(--edge-2); border-radius: 2px; outline: 0; background: var(--field); color: var(--ink-hi); font: inherit; user-select: text; }
  #picks { max-height: min(420px, 60vh); margin-top: 6px; overflow: auto; }
  [role="option"] { display: flex; align-items: center; gap: 8px; width: 100%; min-height: 26px; padding: 0 10px; text-align: left; }
  [role="option"].on { --ink-3: var(--ink-2); background: var(--hover-2); color: var(--ink-hi); }
  p { margin: 0; padding: 4px 8px; color: var(--ink-3); }
</style>
