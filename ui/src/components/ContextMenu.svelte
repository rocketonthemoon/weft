<script lang="ts">
  // The open right-click menu (../editor/contextmenu.ts opens it with its items and what they run). It stays inside
  // the window, closes on a pick, Escape, a click elsewhere or a scroll, and works with the arrow keys and Enter.
  import { flushSync, tick } from "svelte";
  import { weft } from "../lib/bridge.svelte.ts";

  type Menu = Parameters<typeof weft.showMenu>[0];
  let menu = $state.raw<Menu | null>(null);
  let el: HTMLDivElement | undefined = $state();
  let pos = $state({ left: 0, top: 0 });
  let restore: HTMLElement | null = null;

  weft.events.addEventListener("context-menu", async (e) => {
    restore = document.activeElement as HTMLElement | null;
    menu = (e as CustomEvent<Menu>).detail;
    pos = { left: menu.x, top: menu.y };
    flushSync();
    await tick();
    if (!el) return;
    const r = el.getBoundingClientRect();
    pos = {
      left: Math.max(4, menu.x + r.width > innerWidth - 4 ? menu.x - r.width : menu.x),
      top: Math.max(4, menu.y + r.height > innerHeight - 4 ? Math.max(4, innerHeight - 4 - r.height) : menu.y),
    };
    el.focus();
  });

  function close(refocus = false) {
    if (!menu) return;
    menu = null;
    if (refocus) restore?.focus?.();
  }
  function run(act: string) {
    const m = menu;
    close();
    m?.run(act);
  }
  function keys(e: KeyboardEvent) {
    if (!el) return;
    e.stopPropagation();
    const items = [...el.querySelectorAll<HTMLButtonElement>("button:not(:disabled)")];
    const at = items.indexOf(document.activeElement as HTMLButtonElement);
    if (e.key === "Escape") { e.preventDefault(); close(true); }
    else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const next = at < 0 ? (e.key === "ArrowDown" ? 0 : items.length - 1) : (at + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length;
      items[next]?.focus();
    } else if (e.key === "Tab") { e.preventDefault(); close(true); }
  }
  function outside(e: PointerEvent) { if (menu && !el?.contains(e.target as Node)) close(); }
</script>

<svelte:window onpointerdown={outside} onblur={() => close()} onresize={() => close()} onwheel={() => close()} />

{#if menu}
  <div class="menu ctx-menu" role="menu" tabindex="-1" bind:this={el} style="left:{pos.left}px;top:{pos.top}px" onkeydown={keys} oncontextmenu={(e) => e.preventDefault()}>
    {#each menu.items as it, i (typeof it === "string" ? `sep${i}` : it.act)}
      {#if it === "sep"}<div class="sep"></div>
      {:else}
        <button type="button" role="menuitem" data-menu={it.act} class:danger={it.danger} disabled={it.disabled} onclick={() => run(it.act)}><span>{it.label}</span>{#if it.key}<kbd>{it.key}</kbd>{/if}</button>
      {/if}
    {/each}
  </div>
{/if}
