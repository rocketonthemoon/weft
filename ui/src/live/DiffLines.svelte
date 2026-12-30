<script lang="ts">
  import type { Hunk } from "./agents.svelte.ts";

  let { hunk, numbers = false, path = "", wrap = false }: { hunk: Hunk; numbers?: boolean; path?: string; wrap?: boolean } = $props();
  const lines = $derived.by(() => {
    let a = hunk.oldLine;
    let b = hunk.newLine;
    const all = (hunk.lines ?? []).map((l) => ({ ...l, a: l.op === "+" ? "" : a++, b: l.op === "-" ? "" : b++, from: 0, to: 0 }));
    // As many lines came as went: each is the other one, changed. What differs in it is marked.
    for (let i = 0; i < all.length;) {
      const count = (op: string, at: number) => { let n = 0; while (all[at + n]?.op === op) n++; return n; };
      const [gone, came] = [count("-", i), count("+", i + count("-", i))];
      if (gone && gone === came) for (let k = i; k < i + gone; k++) mark(all[k], all[k + gone]);
      i += gone + came || 1;
    }
    return all;
  });
  // The words of the code have the same colours as in the editor.
  let inked = $state.raw<{ of: Hunk; html: string[] } | null>(null);
  $effect(() => {
    const of = hunk;
    if (!path || wrap) { inked = null; return; }
    let over = false;
    import("./editor.ts").then((m) => m.ink(path, (of.lines ?? []).map((l) => l.text))).then((html) => {
      if (!over) inked = html ? { of, html } : null;
    }, () => {});
    return () => { over = true; };
  });
  // Very many lines come in pieces, each once it is near what is seen. Until then its room stands there.
  // With fewer all are there, so that they can be copied together.
  const PIECE = 200, HIGH = 21, MANY = 2000;
  const pieces = $derived(wrap || lines.length <= MANY ? [lines] : Array.from({ length: Math.ceil(lines.length / PIECE) }, (_, i) => lines.slice(i * PIECE, (i + 1) * PIECE)));
  const widest = $derived(pieces.length > 1 ? Math.max(...pieces.map((p) => p.reduce((n, l) => Math.max(n, l.text.length), 0))) : 0);
  let near = $state<Record<number, boolean>>({ 0: true });
  const watch = (node: HTMLElement, i: number) => {
    const o = new IntersectionObserver(([e]) => (near[i] = e.isIntersecting), { rootMargin: "1500px 0px", scrollMargin: "1500px 0px" } as IntersectionObserverInit);
    o.observe(node);
    return { destroy: () => o.disconnect() };
  };
  type Part = { text: string; from: number; to: number };
  function mark(x: Part, y: Part) {
    const least = Math.min(x.text.length, y.text.length);
    let [a, z] = [0, 0];
    while (a < least && x.text[a] === y.text[a]) a++;
    while (z < least - a && x.text.at(-1 - z) === y.text.at(-1 - z)) z++;
    if (x.text.slice(0, a).trim().length + z < 4) return; // nothing in common
    for (const l of [x, y]) [l.from, l.to] = [a, l.text.length - z];
  }
</script>

{#snippet some(list: typeof lines, from: number)}{#each list as l, i (i)}
      <div class:add={l.op === "+"} class:del={l.op === "-"}>{#if numbers}<span class="n">{l.b || l.a}</span>{/if}<span class="op">{l.op === "-" ? "−" : l.op}</span><span class="t">{#if inked?.of === hunk && !(l.to > l.from)}<!-- eslint-disable-next-line svelte/no-at-html-tags -- the editor made it of the text, and escaped it -->{@html inked.html[from + i] || " "}{:else if l.to > l.from}{l.text.slice(0, l.from)}<mark>{l.text.slice(l.from, l.to)}</mark>{l.text.slice(l.to)}{:else}{l.text || " "}{/if}</span></div>
{/each}{/snippet}

<div class="lines" class:wrap>
  <div class="in" style:min-width={widest ? `calc(${widest}ch + 86px)` : undefined}>
    {#if pieces.length === 1}{@render some(lines, 0)}
    {:else}{#each pieces as piece, k (k)}<section use:watch={k} style:height="{piece.length * HIGH}px">{#if near[k]}{@render some(piece, k * PIECE)}{/if}</section>{/each}{/if}
  </div>
</div>

<style>
  .lines { overflow-x: auto; padding: 6px 0; background: var(--panel); font: 12px/21px var(--mono); user-select: text; }
  .in { min-width: max-content; }
  .in div { display: flex; white-space: pre; }
  .n { flex: none; width: 40px; text-align: right; color: var(--off); user-select: none; }
  :is(.add, .del) .n { color: var(--ink-3); }
  .op { flex: none; width: 34px; text-align: center; font-weight: 700; user-select: none; }
  .add .op { color: var(--lichen); }
  .del .op { color: var(--madder); }
  .t { padding-right: 12px; }
  .wrap .in { min-width: 0; }
  .wrap .t { min-width: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
  mark { border-radius: 0; color: var(--ink-hi); }
  .add mark { background: var(--added); }
  .del mark { background: var(--taken); }
  .add { background: color-mix(in srgb, var(--added) 55%, var(--bg)); }
  .del { background: color-mix(in srgb, var(--taken) 55%, var(--bg)); }
</style>
