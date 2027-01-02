<script lang="ts">
  // The menus of weft in its own title, on Windows. The system draws what opens, so the keys and what is off stay right.
  import { shell } from "./api";

  let names = $state<string[]>([]);
  let open = $state(-1);
  let bar = $state<HTMLElement>();
  let alone = 0; // when Alt went down, if nothing else came since
  let from: HTMLElement | null = null; // where the person was before Alt
  shell?.menus?.().then((n) => (names = n), () => {});

  async function show(at: number, e: HTMLElement) {
    const { left, bottom } = e.getBoundingClientRect();
    open = at;
    back(); // what the menus do, such as Paste, is for where the person was
    try { await shell?.openMenu?.(at, left, bottom); } finally { if (open === at) open = -1; }
  }
  function back() {
    if (bar?.contains(document.activeElement)) { if (from?.isConnected) from.focus(); else (document.activeElement as HTMLElement).blur(); }
    from = null;
  }
  /** Alt alone goes to the menus and back, as in other windows. Held for longer it is for something else, such as distances. */
  function alt(e: KeyboardEvent) {
    const tapped = e.key === "Alt" && alone && performance.now() - alone < 400;
    alone = 0;
    if (!tapped) return;
    e.preventDefault();
    if (bar?.contains(document.activeElement)) return back();
    from = document.activeElement as HTMLElement | null;
    bar?.querySelector("button")?.focus();
  }
  function keys(e: KeyboardEvent, at: number) {
    const all = [...bar!.querySelectorAll<HTMLElement>("button")];
    const step = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
    if (step) all[(at + step + all.length) % all.length].focus();
    else if (e.key === "ArrowDown") void show(at, all[at]);
    else if (e.key === "Escape") back();
    else return;
    e.preventDefault();
    e.stopPropagation();
  }
</script>

<svelte:window
  onkeydowncapture={(e) => { if (e.key !== "Alt" || e.ctrlKey || e.shiftKey || e.metaKey) alone = 0; else if (!e.repeat) alone = performance.now(); }}
  onpointerdowncapture={() => (alone = 0)} onpointermovecapture={() => (alone = 0)} onwheelcapture={() => (alone = 0)} onblur={() => (alone = 0)}
  onkeyupcapture={alt} />

{#if names.length}
  <div class="menus" role="menubar" aria-label="Menu" bind:this={bar}>
    {#each names as name, i (name)}<button role="menuitem" aria-haspopup="menu" aria-expanded={open === i} tabindex={i ? -1 : 0} onpointerdown={(e) => e.preventDefault()} onmousedown={(e) => e.preventDefault()} onclick={(e) => show(i, e.currentTarget)} onkeydown={(e) => keys(e, i)}>{name}</button>{/each}
  </div>
{/if}

<style>
  .menus { display: flex; align-items: center; height: 100%; }
  button { height: 26px; padding: 0 8px; border-radius: 2px; color: var(--ink-3); -webkit-app-region: no-drag; }
  button:hover, button[aria-expanded="true"] { background: var(--hover-2); color: var(--ink-hi); }
</style>
