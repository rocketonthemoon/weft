<script lang="ts">
  // A small button that says what is chosen, and its menu. The menu is as wide as the row it is in, so a long name fits.
  import { tick } from "svelte";
  import type { Snippet } from "svelte";

  interface Item { value: string; name: string; about?: string; icon?: string; warn?: boolean }
  export interface Group { name?: string; warn?: boolean; value: string; items: Item[]; take: (value: string) => void }
  let { label, title = "", menu, groups, end = false, warn = false, iconOnly = false, disabled = false, floating = false, open = $bindable(false), onclosed, children, last }: {
    label: string; title?: string; menu: string; groups: Group[]; end?: boolean; warn?: boolean; iconOnly?: boolean; disabled?: boolean; floating?: boolean; open?: boolean;
    onclosed: () => void; children: Snippet; last?: { name: string; take: () => void };
  } = $props();

  let root: HTMLElement;
  let list: HTMLElement | undefined = $state();
  let q = $state("");
  let maxH = $state(420);
  let floatStyle = $state("");
  let openedAt = 0;
  let moreBelow = $state(false);
  const many = $derived(groups.reduce((n, g) => n + g.items.length, 0) > 10);
  const shown = $derived(groups.map((g) => ({ ...g, items: g.items.filter((i) => `${i.name} ${i.about ?? ""}`.toLowerCase().includes(q.trim().toLowerCase())) })).filter((g) => g.items.length));

  function updateScrollCue() {
    if (!list) { moreBelow = false; return; }
    moreBelow = list.scrollHeight - list.scrollTop - list.clientHeight > 4;
  }

  function placeFloating() {
    const rect = root?.getBoundingClientRect();
    if (!rect) return;
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    const menuW = Math.min(260, Math.max(rect.width, 180), vw - 16);
    const spaceBelow = vh - rect.bottom - 12;
    const spaceAbove = rect.top - 12;
    const openDown = spaceBelow >= 160 || spaceBelow >= spaceAbove;
    const avail = Math.max(96, Math.min(360, Math.floor(openDown ? spaceBelow : spaceAbove)));
    const rawLeft = end ? rect.right - menuW : rect.left;
    const left = Math.max(8, Math.min(rawLeft, vw - menuW - 8));
    maxH = avail;
    floatStyle = openDown
      ? `left:${Math.round(left)}px;top:${Math.round(rect.bottom + 4)}px;width:${Math.round(menuW)}px;max-height:${avail}px;`
      : `left:${Math.round(left)}px;bottom:${Math.round(vh - rect.top + 4)}px;width:${Math.round(menuW)}px;max-height:${avail}px;`;
  }

  // Only when it opens: news of the agent must not take the keys back to the first place while the person chooses.
  const isOpen = $derived(open);
  $effect(() => {
    if (!isOpen) { q = ""; moreBelow = false; floatStyle = ""; return; }
    if (floating) {
      openedAt = performance.now();
      placeFloating();
    } else {
      const rect = root?.getBoundingClientRect();
      if (rect) maxH = Math.max(120, Math.min(420, Math.floor(rect.top - 24)));
    }
    tick().then(() => {
      const on = list?.querySelector<HTMLElement>("[aria-checked=true]");
      if (on && list) {
        if (floating) {
          const top = on.offsetTop;
          const bottom = top + on.offsetHeight;
          if (top < list.scrollTop) list.scrollTop = top;
          else if (bottom > list.scrollTop + list.clientHeight) list.scrollTop = bottom - list.clientHeight;
        } else {
          on.scrollIntoView({ block: "nearest" });
        }
      }
      updateScrollCue();
      (list?.querySelector("input") ?? on ?? list?.querySelector("button"))?.focus({ preventScroll: true });
    });
  });

  function onViewportChange(e: Event) {
    if (!open || !floating) return;
    if (e.type === "scroll") {
      if (list && e.target instanceof Node && list.contains(e.target)) return;
      if (performance.now() - openedAt < 180) return;
    }
    open = false;
  }
  function take(what: () => void) {
    open = false;
    what();
    onclosed();
  }
  function steer(e: KeyboardEvent) {
    const all = [...list!.querySelectorAll<HTMLElement>("button")];
    const at = all.indexOf(document.activeElement as HTMLElement);
    if (e.key === "ArrowDown") all[(at + 1) % all.length]?.focus();
    else if (e.key === "ArrowUp") all[(at <= 0 ? all.length : at) - 1]?.focus();
    else if (e.key === "Enter" && at < 0) all[0]?.click();
    else if (e.key === "Escape") { open = false; root.querySelector("button")!.focus(); }
    else return;
    e.preventDefault();
    e.stopPropagation();
  }
</script>

<svelte:window onpointerdown={(e) => { if (open && !root.contains(e.target as Node)) open = false; }} onscrollcapture={onViewportChange} onresize={onViewportChange} />

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="pick" class:end class:floating class:icon-only={iconOnly} bind:this={root} onfocusout={(e) => { const to = e.relatedTarget as Node | null; if (open && to && !root.contains(to)) open = false; }}>
  <button class="option" class:warn class:compact={iconOnly} aria-haspopup="menu" aria-expanded={open} aria-label={label} {title} {disabled} onclick={() => (open = !open)}>{@render children()}</button>
  {#if open}
    <div class="ways" class:fixed={floating} class:more-below={moreBelow} role="menu" tabindex="-1" aria-label={menu} style={floating ? floatStyle : `max-height:${maxH}px`} bind:this={list} onscroll={updateScrollCue} onkeydown={steer}>
      {#if many}<input type="text" aria-label="Find" placeholder="Find" bind:value={q} />{/if}
      {#each shown as g (g.name ?? "")}
        {#if g.name}<p class:warn={g.warn}>{g.name}</p>{/if}
        {#each g.items as i (i.value)}<button role="menuitemradio" class:warn-item={i.warn && i.value === g.value} aria-checked={i.value === g.value} onclick={() => take(() => g.take(i.value))}>{#if i.icon}<i aria-hidden="true" class="codicon codicon-{i.icon} lead"></i>{/if}<span>{i.name}{#if i.about}<small>{i.about}</small>{/if}</span><i aria-hidden="true" class="codicon codicon-check mark"></i></button>{/each}
      {:else}<p>Nothing found</p>{/each}
      {#if last}<button role="menuitem" class="last" onclick={() => take(last.take)}><span>{last.name}</span></button>{/if}
    </div>
  {/if}
</div>

<style>
  .pick { display: flex; flex: 0 1 auto; min-width: 0; }
  .pick.floating { width: 100%; }
  .pick.floating .option { width: 100%; justify-content: space-between; min-height: 28px; height: auto; padding: 3px 8px; }
  .option { display: flex; align-items: center; gap: 5px; min-width: 0; max-width: 100%; height: 26px; padding: 0 5px 0 8px; overflow: hidden; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink); white-space: nowrap; }
  .option:hover:enabled { background: var(--raised); border-color: var(--ink-hi); color: var(--ink-hi); }
  .option[aria-expanded="true"] { background: var(--over); border-color: var(--ink-hi); color: var(--ink-hi); }
  .option:disabled { cursor: default; border-color: var(--edge-off); color: var(--off); }
  .option.warn, .option.warn:hover:enabled { border-color: var(--weld); color: var(--weld); }
  .option :global(span) { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
  .option :global(i) { flex: none; font-size: 14px; }
  .ways { position: absolute; left: 8px; bottom: calc(100% - 19px); z-index: 8; width: 310px; max-width: calc(100% - 16px); max-height: min(420px, 55vh); overflow: auto; padding: 4px; border-bottom: 1px solid transparent; background: var(--over); box-shadow: 0 0 0 3px var(--panel); }
  .ways.fixed { position: fixed; bottom: auto; right: auto; z-index: 120; }
  .ways.more-below { border-bottom-color: var(--edge); }
  .end { flex: 0 1 auto; max-width: 100%; }
  .end .ways { left: auto; right: 8px; }
  .option.compact { flex: none; justify-content: center; width: 26px; padding: 0; }
  .icon-only { flex: none; }
  .ways button { display: flex; align-items: flex-start; gap: 6px; width: 100%; padding: 5px 8px; border-radius: 2px; text-align: left; white-space: normal; }
  .ways button:hover, .ways button:focus-visible { background: var(--hover-2); color: var(--ink-hi); --ink-3: var(--ink-2); }
  .ways button[aria-checked="true"] { color: var(--ink-hi); }
  .ways span { flex: 1; min-width: 0; overflow-wrap: anywhere; }
  .ways i { flex: none; width: 16px; font-size: 14px; line-height: 18px; }
  .ways i.lead { color: var(--ink-3); margin-top: 1px; }
  .ways i.mark { margin-top: 1px; }
  .ways button[aria-checked="true"] i.lead { color: var(--ink-hi); }
  .ways button.warn-item, .ways button.warn-item i.lead, .ways button.warn-item i.mark { color: var(--weld); }
  .ways button[aria-checked="false"] i.mark { visibility: hidden; }
  .ways small { display: block; font-size: 12px; line-height: 16px; color: var(--ink-3); }
  .ways p { margin: 0; padding: 6px 8px 2px; font-size: 12px; color: var(--ink-3); }
  .ways p.warn { color: var(--weld); }
  .ways .last { margin-top: 4px; padding-left: 8px; border-top: 1px solid var(--line-2); border-radius: 0; }
  .ways input { position: sticky; top: 0; z-index: 1; width: 100%; height: 28px; padding: 0 8px; border: 1px solid var(--edge-2); border-radius: 2px; background: var(--field); color: var(--ink); font: inherit; }
  .ways input:focus { border-color: var(--ink-hi); }
</style>
