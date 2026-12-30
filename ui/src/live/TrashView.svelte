<script lang="ts">
  import { tick, untrack } from "svelte";
  import type { Code } from "./code.svelte.ts";
  import Sheet from "./Sheet.svelte";

  interface GoneItem { path: string; sum: string }

  let { code, project, fresh, onwrote, onerror, onnote, oncount }: {
    code: Code;
    project: string;
    fresh: unknown;
    onwrote: () => void;
    onerror: (e: unknown) => void;
    onnote: (s: string, brief?: boolean) => void;
    oncount?: (n: number) => void;
  } = $props();

  let gone = $state.raw<GoneItem[]>([]);
  let loaded = $state(false);
  let query = $state("");
  let all = $state(false);
  let busy = $state(false);
  let sure = $state<{ kind: "forget"; item: GoneItem } | { kind: "empty"; count: number } | null>(null);
  let menu = $state<{ item: GoneItem; x: number; y: number } | null>(null);

  let turn = 0;
  let alive = true;
  $effect(() => () => { alive = false; });

  const base = (p: string) => p.slice(p.lastIndexOf("/") + 1);

  const filtered = $derived.by(() => {
    const q = query.trim().toLowerCase();
    return q ? gone.filter((f) => f.path.toLowerCase().includes(q)) : gone;
  });
  const shown = $derived(all ? filtered : filtered.slice(0, 200));

  async function refresh() {
    const n = ++turn;
    const p = project;
    try {
      const list = await code.past<GoneItem[]>("history/gone", {});
      if (!alive || p !== project || n !== turn) return;
      gone = list;
      loaded = true;
      if (list.length <= 5 && query) query = "";
      if (list.length <= 200) all = false;
      oncount?.(list.length);
    } catch (e) {
      if (alive && p === project && n === turn) onerror(e);
    }
  }

  $effect(() => {
    void fresh;
    untrack(() => { void refresh(); });
  });

  async function bring(item: GoneItem) {
    if (busy) return;
    const p = project;
    busy = true;
    try {
      await code.past("history/bring", item);
      if (!alive || p !== project) return;
      onwrote();
      await refresh();
    } catch (e) {
      if (alive && p === project) onerror(e);
    } finally {
      if (alive) busy = false;
    }
  }

  function askForget(item: GoneItem) {
    if (busy) return;
    sure = { kind: "forget", item };
  }

  function askEmpty() {
    if (busy || !gone.length) return;
    sure = { kind: "empty", count: gone.length };
  }

  function cancelSure() {
    const prev = sure;
    sure = null;
    if (prev?.kind === "forget") {
      tick().then(() => {
        if (document.activeElement === document.body) {
          document.querySelector<HTMLElement>(`[data-trash="${CSS.escape(prev.item.path)}"] .act-del`)?.focus();
        }
      });
    }
  }

  async function confirmSure() {
    const action = sure;
    if (!action || busy) return;
    sure = null;
    const p = project;
    busy = true;
    try {
      if (action.kind === "forget") {
        const res = await code.past<{ removed: number }>("history/forget", { path: action.item.path });
        if (!alive || p !== project) return;
        await refresh();
        if (!alive || p !== project) return;
        onnote(res.removed > 0 ? "Deleted forever." : "Item was no longer in Trash.", true);
      } else {
        const res = await code.past<{ removed: number }>("history/empty-trash", {});
        if (!alive || p !== project) return;
        await refresh();
        if (!alive || p !== project) return;
        onnote(res.removed > 0 ? "Trash emptied." : "Trash was already empty.", true);
      }
    } catch (e) {
      if (alive && p === project) onerror(e);
    } finally {
      if (alive) busy = false;
    }
  }

  function copyPath(path: string) {
    navigator.clipboard.writeText(path).then(() => onnote("The path is copied.", true), onerror);
  }

  function openMenu(item: GoneItem, x: number, y: number) {
    menu = { item, x, y };
  }

  function setupMenu(node: HTMLElement) {
    const place = () => {
      if (!menu) return;
      const r = node.getBoundingClientRect();
      const pad = 8;
      const x = Math.max(pad, Math.min(menu.x, innerWidth - r.width - pad));
      const y = Math.max(pad, Math.min(menu.y, innerHeight - r.height - pad));
      if (x !== menu.x || y !== menu.y) menu = { ...menu, x, y };
    };
    tick().then(() => {
      place();
      node.querySelector<HTMLElement>("button:not(:disabled)")?.focus();
    });
  }

  function menuKey(e: KeyboardEvent) {
    const items = [...(e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>("button:not(:disabled)")];
    if (!items.length) return;
    const at = items.indexOf(document.activeElement as HTMLElement);
    if (e.key === "Escape" || e.key === "Tab") {
      const prev = menu;
      menu = null;
      if (prev) document.querySelector<HTMLElement>(`[data-trash="${CSS.escape(prev.item.path)}"] .act`)?.focus();
    } else if (e.key === "ArrowDown") items[(at + 1) % items.length].focus();
    else if (e.key === "ArrowUp") items[(at - 1 + items.length) % items.length].focus();
    else if (e.key === "Home") items[0].focus();
    else if (e.key === "End") items[items.length - 1].focus();
    else return;
    e.preventDefault();
    e.stopPropagation();
  }

  function pick(fn: () => unknown) {
    menu = null;
    fn();
  }
</script>

<svelte:window onfocus={() => { void refresh(); }} />

<div class="trash-view">
  <div class="top">
    <h2>Trash</h2>
    {#if gone.length}<span class="count" aria-label="{gone.length} {gone.length === 1 ? 'item' : 'items'}">{gone.length}</span>{/if}
    <button type="button" class="icon" aria-label="Read Trash again" title="Read Trash again" onclick={() => { void refresh(); }}><i aria-hidden="true" class="codicon codicon-refresh"></i></button>
    {#if gone.length}
      <button type="button" class="empty-btn" disabled={busy} onclick={askEmpty}>Empty</button>
    {/if}
  </div>

  {#if gone.length > 5}
    <div class="filter">
      <input type="search" aria-label="Filter deleted files" placeholder="Filter by path" spellcheck="false" bind:value={query} />
      {#if query}
        <button type="button" class="icon clear" aria-label="Clear filter" title="Clear filter" onclick={() => (query = "")}><i aria-hidden="true" class="codicon codicon-close"></i></button>
      {/if}
    </div>
  {/if}

  {#if gone.length === 0 && loaded}
    <div class="empty-state" role="status">
      <i aria-hidden="true" class="codicon codicon-trash"></i>
      <p class="empty-title">Trash is empty</p>
      <p class="empty-sub">Files deleted in weft appear here.</p>
    </div>
  {:else if filtered.length === 0 && query.trim()}
    <p class="no-match">No deleted items match “{query.trim()}”.</p>
  {:else if shown.length}
    <div class="list" role="list" aria-label="Deleted files">
      {#each shown as f (f.path)}
        <div class="row" data-trash={f.path} role="listitem" title={f.path} oncontextmenu={(e) => { e.preventDefault(); e.stopPropagation(); openMenu(f, e.clientX, e.clientY); }}>
          <i aria-hidden="true" class="codicon codicon-trash leaf"></i>
          <span class="path">{f.path}</span>
          <div class="acts">
            <button type="button" class="icon act" disabled={busy} title="Bring back" aria-label="Bring {f.path} back" onclick={() => bring(f)}><i aria-hidden="true" class="codicon codicon-discard"></i></button>
            <button type="button" class="icon act act-del" disabled={busy} title="Delete forever" aria-label="Delete {f.path} forever" onclick={() => askForget(f)}><i aria-hidden="true" class="codicon codicon-close"></i></button>
          </div>
        </div>
      {/each}
      {#if filtered.length > 200 && !all}
        <button type="button" class="rest" onclick={() => (all = true)}>Show {filtered.length - 200} more</button>
      {/if}
    </div>
  {/if}
</div>

{#if sure}
  <Sheet label={sure.kind === "forget" ? `Delete ${base(sure.item.path)} forever?` : `Empty Trash (${sure.count})?`} wide={380} onclose={cancelSure}>
    <p class="ask">{sure.kind === "forget"
      ? "This removes weft's backup copy. Earlier versions of other files stay intact. This can't be undone."
      : `Permanently removes weft's backup copies for ${sure.count === 1 ? "the 1 deleted item" : `all ${sure.count} deleted items`}. Earlier versions of other files stay intact. This can't be undone.`}</p>
    <div class="ask ask-end">
      <button type="button" class="second" data-first disabled={busy} onclick={cancelSure}>Cancel</button>
      <button type="button" class="go danger-solid" disabled={busy} onclick={confirmSure}>{sure.kind === "forget" ? "Delete forever" : "Empty trash"}</button>
    </div>
  </Sheet>
{/if}

{#if menu}
  {@const item = menu.item}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="behind" onclick={() => (menu = null)} oncontextmenu={(e) => { e.preventDefault(); menu = null; }}></div>
  <div class="menu" role="menu" tabindex="-1" aria-label={item.path} style:left="{menu.x}px" style:top="{menu.y}px" use:setupMenu onkeydown={menuKey}>
    <button type="button" role="menuitem" disabled={busy} onclick={() => pick(() => bring(item))}><span>Bring back</span></button>
    <button type="button" role="menuitem" disabled={busy} onclick={() => pick(() => askForget(item))}><span>Delete forever</span></button>
    <button type="button" role="menuitem" onclick={() => pick(() => copyPath(item.path))}><span>Copy path</span></button>
  </div>
{/if}

<style>
  .trash-view { display: flex; flex-direction: column; min-height: 100%; }
  .top { display: flex; flex: none; align-items: center; gap: 6px; height: 40px; padding: 0 8px 0 12px; }
  h2 { flex: none; margin: 0; font-size: 13px; font-weight: 600; color: var(--ink-hi); }
  .count { flex: none; min-width: 18px; margin-right: auto; padding: 0 5px; border-radius: 2px; background: var(--over); color: var(--ink-2); font-size: 11px; font-weight: 500; line-height: 16px; text-align: center; font-variant-numeric: tabular-nums; }
  .top .icon { margin-left: auto; color: var(--ink); }
  .count + .icon { margin-left: auto; }
  .icon { display: grid; place-items: center; flex: none; width: 24px; height: 24px; border-radius: 2px; }
  .icon:hover:enabled { background: var(--hover-2); }
  .icon:focus-visible, .empty-btn:focus-visible, .rest:focus-visible { outline: 2px solid var(--focus); outline-offset: -2px; }
  .empty-btn { flex: none; height: 22px; padding: 0 8px; border: 1px solid var(--edge-off); border-radius: 2px; color: var(--ink-2); font-size: 11px; line-height: 20px; }
  .empty-btn:hover:enabled { border-color: var(--edge); background: var(--hover-2); color: var(--ink-hi); }
  .empty-btn:disabled { opacity: 1; border-color: transparent; background: var(--over); color: var(--off); cursor: default; }
  .filter { position: relative; flex: none; padding: 0 12px 8px; }
  .filter input { width: 100%; height: 28px; padding: 0 28px 0 10px; border: 1px solid var(--edge); border-radius: 2px; outline: 0; background: var(--field); color: var(--ink-hi); font: 12px var(--mono); user-select: text; }
  .filter input:focus { border-color: var(--ink-hi); }
  .filter input::-webkit-search-cancel-button { display: none; }
  .filter .clear { position: absolute; top: 2px; right: 14px; width: 24px; height: 24px; color: var(--ink-3); }
  .filter .clear:hover:enabled { color: var(--ink-hi); }
  .empty-state { display: flex; flex: 1; flex-direction: column; align-items: center; justify-content: center; gap: 4px; padding: 32px 16px; text-align: center; color: var(--ink-3); }
  .empty-state i { font-size: 20px; color: var(--off); margin-bottom: 4px; }
  .empty-state p { margin: 0; padding: 0; }
  .empty-title { font-size: 13px; font-weight: 600; color: var(--ink-2); }
  .empty-sub { font-size: 12px; color: var(--ink-3); }
  .no-match { margin: 0; padding: 8px 12px; color: var(--ink-3); overflow-wrap: anywhere; }
  .list { display: flex; flex-direction: column; padding-bottom: 8px; }
  .row { display: flex; align-items: center; gap: 6px; height: 26px; padding: 0 6px 0 12px; font: 12px/19px var(--mono); cursor: default; }
  .row:is(:hover, :focus-within) { background: var(--hover); }
  .row .leaf { flex: none; font-size: 15px; color: var(--ink-3); }
  .path { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-3); text-decoration: line-through; }
  .acts { display: flex; flex: none; align-items: center; gap: 2px; opacity: 0.65; }
  .row:is(:hover, :focus-within) .acts { opacity: 1; }
  .act { width: 22px; height: 22px; color: var(--ink-2); }
  .act:hover:enabled { color: var(--ink-hi); }
  .act:disabled { color: var(--off); cursor: default; }
  .act-del:hover:enabled { color: var(--madder); }
  .act i { font-size: 14px; color: currentColor; }
  .rest { align-self: flex-start; height: 24px; margin: 4px 0 0 12px; padding: 0 6px; border-radius: 2px; font-size: 12px; color: var(--ink-2); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .rest:hover { color: var(--ink-hi); text-decoration: underline; }
  p.ask { margin: 0 0 16px; padding: 0; }
  div.ask { display: flex; align-items: center; gap: 8px; }
  div.ask-end { justify-content: flex-end; }
  .ask button { min-height: 28px; padding: 0 13px; border: 1px solid var(--edge); border-radius: 2px; }
  .second:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  .second:disabled { border-color: var(--edge-off); color: var(--off); cursor: default; }
  .ask .go { border-color: var(--blue); background: var(--blue); color: var(--on); font-weight: 600; }
  .ask .go:hover:enabled { border-color: var(--blue-hover); background: var(--blue-hover); }
  .ask .danger-solid { border-color: var(--madder); background: var(--madder); color: var(--panel); }
  .ask .danger-solid:hover:enabled { border-color: var(--madder); background: color-mix(in srgb, var(--madder) 88%, var(--ink-hi)); }
  .ask .go:disabled { opacity: 1; border-color: var(--over); background: var(--over); color: var(--off); cursor: default; }
  .behind { position: fixed; inset: 0; z-index: 60; }
  .menu { position: fixed; z-index: 61; min-width: 176px; width: max-content; max-width: 260px; padding: 4px; border-radius: 0; background: var(--over); box-shadow: 0 0 0 3px var(--panel); }
  .menu button { display: flex; align-items: center; width: 100%; height: 26px; padding: 0 10px; border-radius: 2px; text-align: left; }
  .menu button:enabled:is(:hover, :focus) { background: var(--hover-2); color: var(--ink-hi); outline: 0; }
  .menu:hover button:focus:not(:hover) { background: none; }
  .menu button:disabled { color: var(--off); cursor: default; }
  .menu span { flex: 1; white-space: nowrap; }
</style>
