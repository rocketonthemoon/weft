<script lang="ts">
  // What is on the artboards of a design. The one that lies in front stands at the top; what stands in a row or a column keeps its order.
  import { SvelteMap } from "svelte/reactivity";
  import { tick } from "svelte";
  import type { Draw } from "./draw.svelte.ts";
  import { Rows } from "./rows.svelte.ts";

  let { draw }: { draw: Draw } = $props();
  type El = HTMLElement;
  const shut = new SvelteMap<string, boolean>(); // by its place, as elements are new after each undo
  let naming = $state.raw<El | null>(null);
  let list: HTMLElement;

  const chosen = $derived(new Set(draw.chosen));
  const tree = $derived.by(() => {
    void draw.made;
    const out: { e: El; depth: number; key: string; more: boolean }[] = [];
    let clipped = false;
    const add = (e: El, depth: number, key: string) => {
      const kids = draw.inside(e);
      out.push({ e, depth, key, more: kids.length > 0 });
      if (!kids.length || (shut.get(key) ?? depth > 1)) return;
      if (out.length > 1000) { clipped = true; return; }
      const all = kids.map((k, i) => ({ k, i, free: draw.isFree(k) }));
      for (const { k, i } of [...all.filter((x) => x.free).reverse(), ...all.filter((x) => !x.free)]) add(k, depth + 1, `${key}.${i}`);
    };
    draw.boards.forEach((b, i) => add(b, 0, String(i)));
    return { rows: out, clipped };
  });
  const rows = $derived(tree.rows);
  const sight = new Rows();
  const front = $derived(rows.findIndex((r) => r.e === draw.one || r.e === naming));
  const there = $derived(sight.shown(rows.length, [front, 0]));
  const focusIdx = $derived(there.some((t) => rows[t.i].e === draw.one) ? rows.findIndex((r) => r.e === draw.one) : there[0]?.i ?? 0);
  // What is chosen on the canvas is in sight here.
  $effect(() => {
    const e = draw.one;
    if (!e) return;
    const way: number[] = [];
    let x = e;
    while (!draw.isBoard(x) && x.parentElement) { way.unshift(draw.inside(x.parentElement as El).indexOf(x)); x = x.parentElement as El; }
    let key = String(draw.boards.indexOf(x));
    for (const i of way) { shut.set(key, false); key += `.${i}`; }
    tick().then(() => list?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: "nearest" }));
  });
  function key(e: KeyboardEvent, i: number) {
    const r = rows[i];
    const go = (n: number) => { const to = rows[n]; if (!to) return; draw.choose([to.e]); tick().then(() => list.querySelector<HTMLElement>(`[data-row="${n}"]`)?.focus()); };
    if (e.key === "ArrowDown") go(i + 1);
    else if (e.key === "ArrowUp") go(i - 1);
    else if (e.key === "ArrowRight" && r.more) shut.set(r.key, false);
    else if (e.key === "ArrowLeft") {
      if (r.more && !(shut.get(r.key) ?? r.depth > 1)) shut.set(r.key, true);
      else {
        const dot = r.key.lastIndexOf(".");
        if (dot >= 0) go(rows.findIndex((x) => x.key === r.key.slice(0, dot)));
      }
    }
    else if (e.key === "F2" && !draw.locked) naming = r.e;
    else return;
    e.preventDefault();
    e.stopPropagation();
  }
  const focused = (node: HTMLInputElement) => { node.focus(); node.select(); };
  const done = (e: El, to: string | null) => { if (naming !== e) return; naming = null; if (to !== null && to.trim() !== draw.label(e)) draw.rename(e, to); };
</script>

<div class="list" role="tree" aria-label="Layers" aria-multiselectable="true" bind:this={list} use:sight.watch={rows.length} style:padding-bottom="{sight.below(rows.length, there)}px">
  {#each there as { i, above } (rows[i].key)}
    {@const r = rows[i]}
    {@const open = !(shut.get(r.key) ?? r.depth > 1)}
    {#if naming === r.e}
      {@const indent = Math.min(20 + r.depth * 12, 96)}
      <input style:margin-top="{above}px" aria-label="Name of the layer" value={draw.label(r.e)} use:focused style:--indent="{indent}px" onblur={(e) => done(r.e, e.currentTarget.value)} onkeydown={(e) => { e.stopPropagation(); if (e.key === "Enter") done(r.e, e.currentTarget.value); else if (e.key === "Escape") done(r.e, null); }} />
    {:else}
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div class="row" role="none" style:margin-top="{above}px" class:on={chosen.has(r.e)} class:over={draw.over === r.e} onpointerenter={() => (draw.over = r.e)} onpointerleave={() => (draw.over = null)}>
        <span style:width="{Math.min(10 + r.depth * 14, 112)}px"></span>
        <button class="open" class:none={!r.more} tabindex="-1" aria-expanded={r.more ? open : undefined} title="{open ? 'Hide' : 'Show'} what is in it" aria-label="{open ? 'Hide' : 'Show'} what is in {draw.label(r.e)}" onclick={() => shut.set(r.key, open)}><i aria-hidden="true" class="codicon codicon-chevron-{open ? 'down' : 'right'}"></i></button>
        <button class="what" role="treeitem" data-row={i} title={draw.label(r.e)} aria-level={r.depth + 1} aria-expanded={r.more ? open : undefined} aria-selected={chosen.has(r.e)} tabindex={i === focusIdx ? 0 : -1}
          onclick={(e) => draw.choose(e.shiftKey || e.ctrlKey || e.metaKey ? (draw.chosen.includes(r.e) ? draw.chosen.filter((x) => x !== r.e) : [...draw.chosen, r.e]) : [r.e])} ondblclick={() => { if (!draw.locked) naming = r.e; }} onkeydown={(e) => key(e, i)}><i aria-hidden="true" class="codicon old codicon-{draw.icon(r.e)}"></i><span>{draw.label(r.e)}</span></button>
      </div>
    {/if}
  {:else}<p>Nothing is drawn yet.</p>{/each}
</div>
{#if tree.clipped}<p class="cap" role="note">Showing the first {rows.length} layers.</p>{/if}

<style>
  .row { display: flex; align-items: center; height: 26px; padding-right: 8px; }
  p { margin: 0; padding: 2px 12px; color: var(--ink-3); }
  .cap { font-size: 12px; padding-top: 4px; }
  .row:hover, .row.over { background: var(--hover); }
  .row.on { position: relative; margin-right: -13px; padding-right: 25px; background: var(--sel); color: var(--ink-hi); box-shadow: 0 -3px var(--panel), 0 3px var(--panel); }
  .row > span { flex: none; }
  .open { margin-right: 6px; display: grid; place-items: center; flex: none; width: 16px; height: 22px; }
  .open.none { visibility: hidden; }
  .open i { font-size: 16px; color: var(--ink-3); }
  .what { display: flex; flex: 1; align-items: center; gap: 6px; min-width: 0; height: 22px; text-align: left; }
  .what i { flex: none; font-size: 16px; color: var(--ink-hi); }
  .what span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  input { box-sizing: border-box; margin-left: var(--indent, 20px); width: calc(100% - var(--indent, 20px) - 12px); height: 22px; padding: 0 4px; border: 1px solid var(--blue); border-radius: 2px; outline: 0; background: var(--field); color: var(--ink-hi); font: inherit; user-select: text; }
</style>
