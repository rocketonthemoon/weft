<script lang="ts">
  // Opens a file by a part of its name.
  import { call } from "./api.ts";
  import { fileIcon } from "./icons.ts";

  let { project, open, onopen, onclose, onerror }: { project: number; open: string[]; onopen: (path: string) => void; onclose: () => void; onerror: (e: unknown) => void } = $props();
  let text = $state("");
  let list = $state.raw<string[] | null>(null);
  let at = $state(0);
  let box: HTMLElement;
  let turn = 0;
  const base = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const dir = (p: string) => p.slice(0, Math.max(0, p.lastIndexOf("/")));
  const from = document.activeElement as HTMLElement | null;

  $effect(() => {
    const q = text.trim();
    const n = ++turn;
    call<string[]>("GET", `/live/files?project=${project}&q=${encodeURIComponent(q)}`).then((l) => {
      if (n !== turn) return;
      list = q ? l : [...new Set([...open, ...l])].slice(0, 30); // what is open comes first
      at = 0;
    }, (e) => { onerror(e); onclose(); });
  });
  $effect(() => {
    void at;
    box?.querySelector(".on")?.scrollIntoView({ block: "nearest" });
  });
  const focused = (node: HTMLElement) => node.focus();
  const leave = () => { onclose(); from?.focus(); };
  function key(e: KeyboardEvent) {
    const n = list?.length ?? 0;
    if (e.key === "Escape") leave();
    else if (e.key === "Tab") { /* there is nothing else to go to */ }
    else if (e.key === "ArrowDown") at = Math.min(n - 1, at + 1);
    else if (e.key === "ArrowUp") at = Math.max(0, at - 1);
    else if (e.key === "Enter") { if (list?.[at]) { onclose(); onopen(list[at]); } }
    else return;
    e.preventDefault();
    e.stopPropagation();
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="behind" onclick={leave}></div>
<div class="picker" role="dialog" aria-label="Go to a file" tabindex="-1" onkeydown={key} bind:this={box}>
  <input use:focused role="combobox" aria-expanded="true" aria-controls="goto" aria-activedescendant="goto-{at}" aria-label="Name of the file" placeholder="Go to a file by its name" spellcheck="false" bind:value={text} />
  <div id="goto" role="listbox" aria-label="Files">
    {#each list ?? [] as p, i (p)}
      <button id="goto-{i}" role="option" tabindex="-1" aria-selected={i === at} class:on={i === at} title={p} onclick={() => { onclose(); onopen(p); }} onpointermove={() => (at = i)}><i aria-hidden="true" class="codicon codicon-{fileIcon(p)}"></i><span>{base(p)}</span><small>{dir(p)}</small>{#if open.includes(p)}<em>open</em>{/if}</button>
    {/each}
    {#if list && !list.length}<p>No file has this in its name.</p>{/if}
  </div>
</div>

<style>
  .behind { position: fixed; inset: 0; z-index: 60; }
  .picker { position: fixed; top: 6px; left: 50%; z-index: 61; width: min(560px, calc(100vw - 32px)); padding: 6px; transform: translateX(-50%); background: var(--well); border: 1px solid var(--rib); border-radius: 2px; box-shadow: 0 6px 24px rgb(0 0 0 / 45%); }
  input { width: 100%; height: 28px; padding: 0 8px; border: 1px solid var(--blue); border-radius: 2px; outline: 0; background: var(--field); color: var(--ink); font: inherit; user-select: text; }
  #goto { max-height: min(420px, 60vh); margin-top: 6px; overflow: auto; }
  [role="option"] { display: flex; align-items: center; gap: 8px; width: 100%; height: 24px; padding: 0 8px; border-radius: 2px; text-align: left; }
  [role="option"].on { background: var(--sel); color: var(--ink-hi); }
  i { flex: none; font-size: 14px; color: var(--ink-3); }
  span { flex: none; max-width: 60%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  small { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 12px; color: var(--ink-3); }
  em { flex: none; font-size: 12px; font-style: normal; color: var(--ink-3); }
  .on small, .on em { color: #c5d3e0; }
  p { margin: 0; padding: 4px 8px; color: var(--ink-3); }
</style>
