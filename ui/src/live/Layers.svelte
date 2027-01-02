<script lang="ts">
  import type { Design, Layer } from "./design.svelte.ts";
  import { tick } from "svelte";
  import { layerIcon } from "./icons.ts";

  let { design, onchoose }: { design: Design; onchoose: (id: number) => void } = $props();
  let shut = $state<Record<number, boolean>>({});

  const kids = $derived.by(() => {
    const m = new Map<number, Layer[]>();
    for (const l of design.layers) m.set(l.up, [...(m.get(l.up) ?? []), l]);
    return m;
  });
  // The chosen element and everything around it.
  const line = $derived.by(() => {
    const s = new Set<number>();
    for (let l = design.layer; l; l = design.layers.find((x) => x.id === l!.up)) s.add(l.id);
    return s;
  });
  interface Row { l: Layer; depth: number; times: number; kids: boolean; open: boolean }
  const rows = $derived.by(() => {
    const out: Row[] = [];
    const add = (up: number, depth: number) => {
      // What the same line of code makes several times is one row.
      const groups = new Map<string, Layer[]>();
      for (const l of kids.get(up) ?? []) {
        const k = l.from.file && l.from.sure !== "unknown" ? `${l.from.file}:${l.from.line}:${l.from.col}` : `#${l.id}`;
        groups.set(k, [...(groups.get(k) ?? []), l]);
      }
      for (const g of groups.values()) {
        const l = g.find((x) => line.has(x.id)) ?? g[0];
        const has = kids.has(l.id);
        const open = has && (line.has(l.id) && l.id !== design.id || !(shut[l.id] ?? depth > 2));
        out.push({ l, depth, times: g.length, kids: has, open });
        if (open) add(l.id, depth + 1);
      }
    };
    add(0, 0);
    return out;
  });

  // What was chosen on the page is in sight here, too.
  let list: HTMLElement;
  $effect(() => {
    void [design.id, design.layers];
    tick().then(() => list?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: "nearest" }));
  });

  function key(e: KeyboardEvent, i: number) {
    const r = rows[i];
    const go = (n: number) => (document.querySelector(`[data-layer="${rows[n]?.l.id}"]`) as HTMLElement | null)?.focus();
    if (e.key === "ArrowDown") go(i + 1);
    else if (e.key === "ArrowUp") go(i - 1);
    else if (e.key === "ArrowRight" && r.kids) shut[r.l.id] = false;
    else if (e.key === "ArrowLeft" && r.open && (r.l.id === design.id || !line.has(r.l.id))) shut[r.l.id] = true;
    else if (e.key === "ArrowLeft" && r.depth) go(rows.findLastIndex((x, n) => n < i && x.depth < r.depth));
    else if (e.key === "Enter" || e.key === " ") onchoose(r.l.id);
    else return;
    e.preventDefault();
  }
</script>

<div role="tree" aria-label="Layers" bind:this={list}>
  {#each rows as r, i (r.l.id)}
    <div class="row" class:on={r.l.id === design.id} role="treeitem" aria-label="{r.l.from.name || r.l.label}{r.times > 1 ? `, used ${r.times} times` : r.l.text ? `, ${r.l.text}` : ""}" aria-selected={r.l.id === design.id} aria-expanded={r.kids ? r.open : undefined} aria-level={r.depth + 1} data-layer={r.l.id} tabindex={r.l.id === design.id || (!design.id && !i) ? 0 : -1}
      style:padding-left="{10 + r.depth * 14}px" title={r.l.text} onclick={() => onchoose(r.l.id)} onkeydown={(e) => key(e, i)}>
      {#if r.kids}<button class="twist" tabindex="-1" aria-label="{r.open ? "Close" : "Open"} {r.l.from.name || r.l.label}" title={r.open ? "Close" : "Open"} onclick={(e) => { e.stopPropagation(); shut[r.l.id] = r.open; }}><i aria-hidden="true" class="codicon codicon-chevron-{r.open ? 'down' : 'right'}"></i></button>{:else}<span class="twist"></span>{/if}
      <i aria-hidden="true" class="codicon old codicon-{layerIcon(r.l)}"></i>
      <span class="name">{r.l.from.name || r.l.label}</span>
      {#if r.times > 1}<small>used {r.times} times</small>{:else if !r.l.from.name && r.l.text}<small>{r.l.text}</small>{/if}
    </div>
  {/each}
</div>

<style>
  .row { display: flex; align-items: center; gap: 6px; height: 26px; padding-right: 12px; cursor: pointer; }
  .row:hover { background: var(--hover); }
  .row.on { position: relative; margin-right: -13px; padding-right: 25px; color: var(--ink-hi); }
  .twist { flex: none; display: grid; width: 16px; height: 24px; place-items: center; position: relative; }
  .twist::after { content: ""; position: absolute; inset: 0 -4px; }
  i { flex: none; font-size: 16px; color: var(--ink-hi); }
  .twist i { color: var(--ink-3); }
  .name { flex: none; max-width: 70%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  small { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 13px; color: var(--ink-3); }
  .on small { color: inherit; }
</style>
