<script lang="ts">
  import type { Hunk } from "./agents.svelte.ts";

  let { hunk, numbers = false, wrap = false }: { hunk: Hunk; numbers?: boolean; wrap?: boolean } = $props();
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

<div class="lines" class:wrap>
  <div class="in">
    {#each lines as l, i (i)}
      <div class:add={l.op === "+"} class:del={l.op === "-"}>{#if numbers}<span class="n">{l.a}</span><span class="n">{l.b}</span>{/if}<span class="op">{l.op}</span><span class="t">{#if l.to > l.from}{l.text.slice(0, l.from)}<mark>{l.text.slice(l.from, l.to)}</mark>{l.text.slice(l.to)}{:else}{l.text || " "}{/if}</span></div>
    {/each}
  </div>
</div>

<style>
  .lines { overflow-x: auto; font: 12px/18px var(--mono); user-select: text; }
  .in { min-width: max-content; }
  .in div { display: flex; white-space: pre; }
  .n { flex: none; width: 44px; padding-right: 10px; text-align: right; color: #a8a8a8; user-select: none; }
  .op { flex: none; width: 20px; text-align: center; user-select: none; }
  .t { padding-right: 12px; }
  .wrap .in { min-width: 0; }
  .wrap .t { min-width: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
  mark { border-radius: 2px; color: var(--ink-hi); }
  .add mark { background: #2c6236; }
  .del mark { background: #7d2a2a; }
  .add { background: #1d3a24; }
  .del { background: #4b1e1e; }
</style>
