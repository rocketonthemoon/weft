<script lang="ts">
  // The top bar's tools, as in Sketch: rounded groups of icon buttons above the canvas. Insert (a drawing tool or an
  // image), auto layout, the vector tools (edit, flatten, split, swap fill and stroke), boolean ops, layer order and flips.
  // Each button runs an editor action (weft.ctxAction), and is enabled only when
  // the selection allows it (weft.toolbarModel). When the canvas is too narrow for every button, the vector, boolean and
  // arrange groups fold into one menu each. Hovering or focusing a button shows its name and shortcut.
  import { flushSync, onMount, tick } from "svelte";
  import { weft } from "../lib/bridge.svelte.ts";

  type Model = ReturnType<typeof weft.toolbarModel>;
  type Item = { id: string, label: string, key: string, on: (m: Model) => boolean, run: () => void };
  type Group = { id: string, label: string, items: Item[] };

  let m = $state.raw<Model>(weft.toolbarModel());
  const refresh = () => { m = weft.toolbarModel(); flushSync(); };
  weft.events.addEventListener("overlay", refresh);
  weft.events.addEventListener("inspector", refresh);

  const act = (a: string) => () => weft.ctxAction(a);
  const item = (id: string, label: string, key: string, on: (m: Model) => boolean, run = act(id)): Item => ({ id, label, key, on, run });
  const GROUPS: Group[] = [
    { id: "layout", label: "Layout", items: [item("auto-layout", "Auto layout", "Shift A", (m) => (m.multi ? m.canWrapFlex : m.canFlex), () => weft.ctxAction(m.multi ? "wrap-flex" : "flex"))] },
    { id: "vector", label: "Vector", items: [
      item("vec-edit", "Edit points", "Enter", (m) => m.isVector),
      item("vec-flatten", "Flatten", "", (m) => m.canFlatten),
      item("vec-split", "Split into shapes", "", (m) => m.canSplit),
      item("vec-swap", "Swap fill and stroke", "Shift X", (m) => m.isVector),
    ] },
    { id: "boolean", label: "Boolean", items: [
      item("bool-union", "Union selection", "", (m) => m.canBoolean),
      item("bool-subtract", "Subtract selection", "", (m) => m.canBoolean),
      item("bool-intersect", "Intersect selection", "", (m) => m.canBoolean),
      item("bool-difference", "Difference selection", "", (m) => m.canBoolean),
    ] },
    { id: "arrange", label: "Arrange", items: [
      item("forward", "Bring forward", "Ctrl ]", (m) => m.canForward),
      item("backward", "Send backward", "Ctrl [", (m) => m.canBackward),
      item("flip-h", "Flip horizontal", "Shift H", (m) => m.canFlip),
      item("flip-v", "Flip vertical", "Shift V", (m) => m.canFlip),
    ] },
  ];
  // Groups that fold into a menu when there isn't room; the arrange group splits into order and flip when there is.
  const FOLDS = new Set(["vector", "boolean", "arrange"]);
  const itemsActive = (items: Item[]) => items.some((it) => it.on(m));
  const hasSelection = $derived(GROUPS.some((g) => itemsActive(g.items)));

  // Fold when the row of visible groups is wider than the bar.
  let row: HTMLDivElement | undefined = $state();
  let compact = $state(false);
  let fullW = 0;
  function measure() {
    const barEl = row?.parentElement;
    if (!row || !barEl) return;
    const room = Math.max(0, barEl.clientWidth - 8);
    if (compact) {
      compact = false;
      flushSync();
    }
    fullW = row.scrollWidth;
    const nextCompact = room > 0 && room < fullW;
    if (compact !== nextCompact) {
      compact = nextCompact;
      flushSync();
    }
  }
  $effect(() => {
    void m;
    const id = requestAnimationFrame(measure);
    return () => cancelAnimationFrame(id);
  });
  onMount(() => {
    const ro = new ResizeObserver(measure);
    if (row?.parentElement) ro.observe(row.parentElement);
    if (row?.parentElement?.parentElement) ro.observe(row.parentElement.parentElement);
    measure();
    return () => ro.disconnect();
  });

  // One menu open at a time: Insert, or a folded group.
  let menu = $state<{ id: string, left: number, top: number } | null>(null);
  let menuEl: HTMLDivElement | undefined = $state();
  async function openMenu(id: string, e: MouseEvent | KeyboardEvent) {
    if (menu?.id === id) { menu = null; return; }
    hideTip();
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    menu = { id, left: Math.round(r.left), top: Math.round(r.bottom + 6) };
    await tick();
    if (menuEl && menu?.id === id) {
      const mr = menuEl.getBoundingClientRect();
      const left = Math.max(8, Math.min(Math.round(r.left), window.innerWidth - Math.ceil(mr.width) - 8));
      const top = Math.max(8, Math.min(Math.round(r.bottom + 6), window.innerHeight - Math.ceil(mr.height) - 8));
      if (left !== menu.left || top !== menu.top) menu = { id, left, top };
    }
    if (e.detail === 0) menuEl?.querySelector<HTMLButtonElement>("button:not(:disabled)")?.focus();
  }
  function closeMenu(refocus = false) {
    const id = menu?.id;
    menu = null;
    if (refocus && id) row?.querySelector<HTMLButtonElement>(`[data-top-tool="menu-${id}"]`)?.focus();
  }
  function menuKey(e: KeyboardEvent) {
    if (!menuEl) return;
    const items = [...menuEl.querySelectorAll<HTMLButtonElement>("button:not(:disabled)")];
    const at = items.indexOf(document.activeElement as HTMLButtonElement);
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      items[(at + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length]?.focus();
    }
  }
  function outside(e: PointerEvent) {
    const t = e.target as Element;
    if (menu && !t.closest?.(".tt-menu, .tt-group")) closeMenu();
  }
  function esc(e: KeyboardEvent) {
    if (e.key !== "Escape") return;
    if (menu) { e.stopPropagation(); closeMenu(true); }
    hideTip();
  }
  const pick = (run: () => void) => { closeMenu(); run(); };

  // Tooltip: the name and shortcut under the button, after a short pause (at once while moving along the bar).
  let tip = $state<{ label: string, key: string, x: number, y: number } | null>(null);
  let timer = 0, lastShown = 0;
  function showTip(el: HTMLElement, now = false) {
    clearTimeout(timer);
    const go = () => {
      if (menu || !el.isConnected) return;
      const r = el.getBoundingClientRect();
      tip = { label: el.dataset.tip || "", key: el.dataset.key || "", x: Math.round(r.left + r.width / 2), y: Math.round(r.bottom + 8) };
      lastShown = Date.now();
    };
    if (now || Date.now() - lastShown < 600) go(); else timer = window.setTimeout(go, 450);
  }
  function hideTip() { clearTimeout(timer); if (tip) lastShown = Date.now(); tip = null; }
  const tipOver = (e: PointerEvent) => { const b = (e.target as Element).closest?.<HTMLElement>(".tt"); if (b) showTip(b); else hideTip(); };
  const tipFocus = (e: FocusEvent) => { const b = e.target as HTMLElement; if (b.matches?.(".tt:focus-visible")) showTip(b, true); };
</script>

<svelte:window onpointerdown={outside} onkeydowncapture={esc} onscroll={hideTip} onresize={() => { hideTip(); closeMenu(); }} />

{#snippet icon(id: string)}
  <svg viewBox="0 0 20 20" fill="none" aria-hidden="true">
    {#if id === "insert"}<path d="M10 4.5v11M4.5 10h11" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
    {:else if id === "auto-layout"}<rect x="2.75" y="4.25" width="14.5" height="11.5" rx="2" stroke="currentColor" stroke-width="1.4" /><rect x="5.5" y="7" width="3.75" height="6" rx="1" fill="currentColor" /><rect x="10.75" y="7" width="3.75" height="6" rx="1" fill="currentColor" opacity=".5" />
    {:else if id === "vec-edit" || id === "vector"}<path d="M4.5 15C6.5 6 13.5 14 15.5 5" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" /><rect x="2.75" y="13.25" width="3.5" height="3.5" rx=".6" fill="var(--panel)" stroke="currentColor" stroke-width="1.2" /><rect x="13.75" y="3.25" width="3.5" height="3.5" rx=".6" fill="var(--panel)" stroke="currentColor" stroke-width="1.2" />
    {:else if id === "vec-flatten"}<path d="M3.5 5.5h8l3 3v6h-11z" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round" /><path d="M11.5 5.5v3h3" stroke="currentColor" stroke-width="1.2" stroke-linejoin="round" />
    {:else if id === "vec-split"}<rect x="2.75" y="5" width="6" height="10" rx="1.5" stroke="currentColor" stroke-width="1.4" /><rect x="11.25" y="5" width="6" height="10" rx="1.5" stroke="currentColor" stroke-width="1.4" />
    {:else if id === "vec-swap"}<path d="M4 7.5h10.5L12 5M16 12.5H5.5L8 15" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" />
    {:else if id === "bool-union" || id === "boolean"}<path d="M3.5 3.5h8.5v3.5h4.5v9.5H8V13H3.5z" fill="currentColor" fill-opacity=".22" stroke="currentColor" stroke-width="1.35" stroke-linejoin="round" />
    {:else if id === "bool-subtract"}<rect x="3.5" y="3.5" width="9.5" height="9.5" rx="1.2" fill="currentColor" fill-opacity=".22" stroke="currentColor" stroke-width="1.35" /><rect x="8" y="8" width="8.5" height="8.5" rx="1.2" fill="var(--panel)" stroke="currentColor" stroke-width="1.3" stroke-dasharray="2 1.5" />
    {:else if id === "bool-intersect"}<rect x="3.5" y="3.5" width="9.5" height="9.5" rx="1.2" stroke="currentColor" stroke-width="1.2" stroke-opacity=".45" /><rect x="7" y="7" width="9.5" height="9.5" rx="1.2" stroke="currentColor" stroke-width="1.2" stroke-opacity=".45" /><rect x="7" y="7" width="6" height="6" fill="currentColor" fill-opacity=".3" stroke="currentColor" stroke-width="1.35" />
    {:else if id === "bool-difference"}<path d="M3.5 3.5h9.5v3.5h3.5v9.5H7V13H3.5z" fill="currentColor" fill-opacity=".22" stroke="currentColor" stroke-width="1.35" /><rect x="7" y="7" width="6" height="6" fill="var(--panel)" stroke="currentColor" stroke-width="1.2" />
    {:else if id === "forward" || id === "arrange"}<rect x="3.5" y="7.5" width="9" height="9" rx="1.5" stroke="currentColor" stroke-width="1.3" opacity=".5" /><rect x="7.5" y="3.5" width="9" height="9" rx="1.5" fill="var(--panel)" stroke="currentColor" stroke-width="1.4" /><rect x="7.5" y="3.5" width="9" height="9" rx="1.5" fill="currentColor" fill-opacity=".22" />
    {:else if id === "backward"}<rect x="7.5" y="3.5" width="9" height="9" rx="1.5" stroke="currentColor" stroke-width="1.3" opacity=".5" /><rect x="3.5" y="7.5" width="9" height="9" rx="1.5" fill="var(--panel)" stroke="currentColor" stroke-width="1.4" /><rect x="3.5" y="7.5" width="9" height="9" rx="1.5" fill="currentColor" fill-opacity=".22" />
    {:else if id === "flip-h"}<path d="M10 3v14" stroke="currentColor" stroke-width="1.1" stroke-dasharray="1.6 1.6" /><path d="M8 5.5L3 14.5h5zM12 5.5l5 9h-5z" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round" /><path d="M12 5.5l5 9h-5z" fill="currentColor" fill-opacity=".22" />
    {:else if id === "flip-v"}<path d="M3 10h14" stroke="currentColor" stroke-width="1.1" stroke-dasharray="1.6 1.6" /><path d="M5.5 8L14.5 3v5zM5.5 12l9 5v-5z" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round" /><path d="M5.5 12l9 5v-5z" fill="currentColor" fill-opacity=".22" />
    {/if}
  </svg>
{/snippet}

{#snippet caret()}<svg class="tt-caret" viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M3.5 4.75L6 7.25l2.5-2.5" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" /></svg>{/snippet}

{#snippet tool(it: Item)}
  <button type="button" class="tt" data-top-tool={it.id} data-tip={it.label} data-key={it.key} aria-label={it.label} disabled={!it.on(m)} onclick={it.run}>{@render icon(it.id)}</button>
{/snippet}

<div class="tt-row" role="toolbar" aria-label="Selection tools" tabindex="-1" class:compact class:is-empty={!hasSelection} bind:this={row} onpointerover={tipOver} onpointerleave={hideTip} onfocusin={tipFocus} onfocusout={hideTip} onpointerdown={(e) => { e.stopPropagation(); hideTip(); }}>
  {#each GROUPS as g (g.id)}
    {#if compact && FOLDS.has(g.id)}
      <div class="tt-group" class:is-inactive={!itemsActive(g.items)}>
        <button type="button" class="tt" data-top-tool="menu-{g.id}" data-tip={g.label} aria-label={g.label} aria-haspopup="menu" aria-expanded={menu?.id === g.id} disabled={!itemsActive(g.items)} onclick={(e) => openMenu(g.id, e)}>{@render icon(g.id)}{@render caret()}</button>
      </div>
    {:else if g.id === "arrange"}
      <div class="tt-group" class:is-inactive={!itemsActive(g.items.slice(0, 2))}>{#each g.items.slice(0, 2) as it (it.id)}{@render tool(it)}{/each}</div>
      <div class="tt-group" class:is-inactive={!itemsActive(g.items.slice(2))}>{#each g.items.slice(2) as it (it.id)}{@render tool(it)}{/each}</div>
    {:else}
      <div class="tt-group" class:is-inactive={!itemsActive(g.items)}>{#each g.items as it (it.id)}{@render tool(it)}{/each}</div>
    {/if}
  {/each}
</div>

{#if menu}
  <div class="menu tt-menu" role="menu" tabindex="-1" aria-label={GROUPS.find((g) => g.id === menu?.id)?.label} style="left:{menu.left}px;top:{menu.top}px" bind:this={menuEl} onkeydown={menuKey} onpointerdown={(e) => e.stopPropagation()}>
    {#each GROUPS.find((g) => g.id === menu?.id)?.items || [] as it, i (it.id)}
      {#if menu.id === "arrange" && i === 2}<div class="sep"></div>{/if}
      <button type="button" role="menuitem" data-menu-tool={it.id} disabled={!it.on(m)} onclick={() => pick(it.run)}>
        <span class="tt-mi">{@render icon(it.id)}</span><span>{it.label}</span>{#if it.key}<kbd>{it.key}</kbd>{/if}
      </button>
    {/each}
  </div>
{/if}

{#if tip}
  <div class="tt-tip" role="tooltip" style="left:{tip.x}px;top:{tip.y}px">{tip.label}{#if tip.key}<kbd>{tip.key}</kbd>{/if}</div>
{/if}
