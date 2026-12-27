<script lang="ts">
  // What an agent wrote.
  import { checkBlock, growing, runBlock, type Inline } from "./markdown.ts";
  import type { Process } from "./api.ts";

  let { text, onplan, onpropose }: { text: string; onplan?: (list: Process[]) => void; onpropose?: (list: NonNullable<ReturnType<typeof checkBlock>>) => void } = $props();
  const read = growing();
  const blocks = $derived(read(text));
</script>

{#snippet inl(parts: Inline[])}{#each parts as p, i (i)}{#if p.kind === "code"}<code>{p.text}</code>{:else if p.kind === "bold"}<strong>{@render inl(p.parts)}</strong>{:else if p.kind === "italic"}<em>{p.text}</em>{:else if p.kind === "link" && /^https?:/.test(p.to)}<a href={p.to} title={p.to} target="_blank" rel="noreferrer">{p.text}</a>{:else}{p.text}{/if}{/each}{/snippet}

<div class="says">
  {#each blocks as b, i (i)}
    {#if b.kind === "text"}<p>{@render inl(b.parts)}</p>
    {:else if b.kind === "heading"}<h4>{@render inl(b.parts)}</h4>
    {:else if b.kind === "list"}
      <ul>{#each b.items as it, j (j)}<li style:margin-left="{it.depth * 16}px"><span class="mark">{it.mark}</span><span>{@render inl(it.parts)}</span></li>{/each}</ul>
    {:else if b.kind === "table"}
      <div class="wide"><table><tbody>{#each b.rows as r, j (j)}<tr>{#each r as c, k (k)}{#if j}<td>{@render inl(c)}</td>{:else}<th>{@render inl(c)}</th>{/if}{/each}</tr>{/each}</tbody></table></div>
    {:else}
      {@const plan = b.lang === "weft-run" && onplan ? runBlock(b.text) : null}
      {@const wish = b.lang === "weft-checks" && onpropose ? checkBlock(b.text) : null}
      {#if wish}
        <div class="plan">
          {#each wish as c, j (j)}<div><span>{c.name}</span><code>{c.command}</code>{#if c.dir}<small>in {c.dir}</small>{/if}</div>{/each}
          <button onclick={() => onpropose?.(wish)}>Look at these checks</button>
        </div>
      {:else if plan}
        <div class="plan">
          {#each plan as p, j (j)}<div><span>{p.name}</span><code>{p.command}</code>{#if p.dir}<small>in {p.dir}</small>{/if}</div>{/each}
          <button onclick={() => onplan?.(plan.map((p) => ({ id: "", ...p })))}>Look at these commands</button>
        </div>
      {:else}<pre><code>{b.text}</code></pre>{/if}
    {/if}
  {/each}
</div>

<style>
  .says { display: flex; flex-direction: column; gap: 8px; overflow-wrap: anywhere; user-select: text; }
  p, h4, ul { margin: 0; }
  p { white-space: pre-wrap; }
  h4 { font-size: 13px; color: var(--ink-hi); margin-top: 4px; }
  ul { padding: 0; list-style: none; display: flex; flex-direction: column; gap: 3px; }
  li { display: flex; gap: 6px; }
  .mark { flex: none; min-width: 10px; color: var(--ink-3); }
  code { font: 12px/18px var(--mono); background: var(--well); border-radius: 2px; padding: 1px 4px; }
  pre { margin: 0; padding: 8px 10px; background: var(--well); border: 1px solid var(--line); border-radius: 2px; overflow-x: auto; }
  pre code { padding: 0; background: none; }
  a { color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .wide { overflow-x: auto; }
  table { border-collapse: collapse; }
  th, td { padding: 3px 8px; border: 1px solid var(--line-2); text-align: left; overflow-wrap: normal; }
  .plan { display: flex; flex-direction: column; gap: 6px; padding: 10px; border: 1px solid var(--line-2); border-radius: 2px; }
  .plan div { display: flex; flex-wrap: wrap; align-items: baseline; gap: 6px; }
  small { font-size: 12px; color: var(--ink-3); }
  .plan button { align-self: flex-start; height: 28px; padding: 0 13px; border-radius: 2px; background: var(--blue); color: var(--on); font-weight: 600; }
  .plan button:hover { background: var(--blue-hover); }
</style>
