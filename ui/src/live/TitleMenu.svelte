<script lang="ts">
  // The menus of weft in its own title, on Windows. The system draws what opens, so the keys and what is off stay right.
  import { shell } from "./api";

  let names = $state<string[]>([]);
  let open = $state(-1);
  let bar = $state<HTMLElement>();
  let alone = false; // Alt went down, and nothing else since
  shell?.menus?.().then((n) => (names = n), () => {});

  async function show(at: number, e: HTMLElement) {
    const { left, bottom } = e.getBoundingClientRect();
    open = at;
    try { await shell?.openMenu?.(at, left, bottom); } finally { if (open === at) open = -1; }
  }
  function keys(e: KeyboardEvent, at: number) {
    const all = [...bar!.querySelectorAll<HTMLElement>("button")];
    const step = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
    if (step) all[(at + step + all.length) % all.length].focus();
    else if (e.key === "ArrowDown") void show(at, all[at]);
    else if (e.key === "Escape") all[at].blur();
    else return;
    e.preventDefault();
    e.stopPropagation();
  }
</script>

<!-- Alt alone goes to the menus, as in other windows. -->
<svelte:window
  onkeydowncapture={(e) => { alone = e.key === "Alt" && !e.repeat && !e.ctrlKey && !e.shiftKey && !e.metaKey; }}
  onpointerdowncapture={() => (alone = false)}
  onblur={() => (alone = false)}
  onkeyupcapture={(e) => { if (e.key === "Alt" && alone) { e.preventDefault(); bar?.querySelector("button")?.focus(); } alone = false; }} />

{#if names.length}
  <div class="menus" role="menubar" aria-label="Menu" bind:this={bar}>
    {#each names as name, i (name)}<button role="menuitem" aria-haspopup="menu" aria-expanded={open === i} tabindex={i ? -1 : 0} onclick={(e) => show(i, e.currentTarget)} onkeydown={(e) => keys(e, i)}>{name}</button>{/each}
  </div>
{/if}

<style>
  .menus { display: flex; align-items: center; height: 100%; }
  button { height: 26px; padding: 0 8px; border-radius: 2px; color: var(--ink-3); -webkit-app-region: no-drag; }
  button:hover, button[aria-expanded="true"] { background: var(--hover-2); color: var(--ink-hi); }
</style>
