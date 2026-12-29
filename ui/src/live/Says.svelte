<script lang="ts">
  // What an agent wrote, with rich Markdown typography, syntax-highlighted code blocks, copy buttons, and clickable file chips.
  import { getContext, onDestroy } from "svelte";
  import { checkBlock, fileLink, growing, highlightCode, runBlock, type Inline } from "./markdown.ts";
  import { fileIcon } from "./icons.ts";
  import type { Process } from "./api.ts";

  let { text, onplan, onpropose }: { text: string; onplan?: (list: Process[]) => void; onpropose?: (list: NonNullable<ReturnType<typeof checkBlock>>) => void } = $props();
  const openFile = getContext<((path: string, line?: number) => void) | undefined>("file");
  const read = growing();
  const blocks = $derived(read(text));
  let copied = $state<number | null>(null);
  let copyTimer = 0;
  onDestroy(() => clearTimeout(copyTimer));

  async function copyCode(idx: number, body: string) {
    try {
      await navigator.clipboard.writeText(body);
      copied = idx;
      clearTimeout(copyTimer);
      copyTimer = window.setTimeout(() => { if (copied === idx) copied = null; }, 1600);
    } catch { /* clipboard denied */ }
  }
</script>

{#snippet inl(parts: Inline[])}
  {#each parts as p, i (i)}
    {#if p.kind === "code"}<code>{p.text}</code>
    {:else if p.kind === "bold"}<strong>{@render inl(p.parts)}</strong>
    {:else if p.kind === "italic"}<em>{p.text}</em>
    {:else if p.kind === "strike"}<del>{p.text}</del>
    {:else if p.kind === "link"}
      {@const fl = fileLink(p.to, p.text)}
      {#if fl && openFile}
        <button class="file-chip" title="Open {fl.path}{fl.line ? ` at line ${fl.line}` : ''}" onclick={() => openFile(fl.path, fl.line)}>
          <i aria-hidden="true" class="codicon codicon-{fileIcon(fl.path)}"></i><span>{fl.label}</span>
        </button>
      {:else if /^https?:/.test(p.to)}
        <a href={p.to} title={p.to} target="_blank" rel="noreferrer">{p.text}</a>
      {:else}{p.text}{/if}
    {:else}{p.text}{/if}
  {/each}
{/snippet}

<div class="says">
  {#each blocks as b, i (i)}
    {#if b.kind === "text"}<p>{@render inl(b.parts)}</p>
    {:else if b.kind === "heading"}
      {@const lvl = Math.min(4, Math.max(1, b.level ?? 3))}
      <div class="hd h{lvl}" role="heading" aria-level={lvl}>{@render inl(b.parts)}</div>
    {:else if b.kind === "hr"}<hr />
    {:else if b.kind === "quote"}<blockquote>{@render inl(b.parts)}</blockquote>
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
      {:else}
        <div class="code-box">
          <div class="code-head">
            <span class="lang">{b.lang || "code"}</span>
            <button class="copy" class:ok={copied === i} aria-label="Copy code" onclick={() => copyCode(i, b.text)}>
              <i aria-hidden="true" class="codicon codicon-{copied === i ? 'check' : 'copy'}"></i><span>{copied === i ? "Copied" : "Copy"}</span>
            </button>
          </div>
          <pre><code>{#each highlightCode(b.text, b.lang) as tok, k (k)}{#if tok.kind === "plain"}{tok.text}{:else}<span class="tok-{tok.kind}">{tok.text}</span>{/if}{/each}</code></pre>
        </div>
      {/if}
    {/if}
  {/each}
</div>

<style>
  .says { display: flex; flex-direction: column; gap: 10px; max-width: 72ch; line-height: 1.6; overflow-wrap: anywhere; user-select: text; }
  p, ul, blockquote { margin: 0; }
  p { white-space: pre-wrap; color: var(--ink); }
  .hd { color: var(--ink-hi); font-weight: 600; letter-spacing: -0.01em; margin-top: 6px; }
  .h1 { font-size: 16px; line-height: 22px; padding-bottom: 4px; border-bottom: 1px solid var(--line); }
  .h2 { font-size: 14.5px; line-height: 20px; }
  .h3 { font-size: 13.5px; line-height: 19px; }
  .h4 { font-size: 13px; line-height: 18px; color: var(--ink-2); }
  hr { margin: 4px 0; border: 0; border-top: 1px solid var(--line-2); }
  blockquote { padding: 4px 0 4px 12px; border-left: 2px solid var(--orchil); color: var(--ink-2); white-space: pre-wrap; }
  ul { padding: 0; list-style: none; display: flex; flex-direction: column; gap: 5px; }
  li { display: flex; gap: 8px; }
  .mark { flex: none; min-width: 12px; color: var(--ink-3); }
  strong { color: var(--ink-hi); font-weight: 600; }
  del { color: var(--ink-3); }
  code { font: 12px/18px var(--mono); background: var(--well); border: 1px solid var(--line); border-radius: 3px; padding: 1px 5px; color: var(--ink-hi); }
  .file-chip { display: inline-flex; align-items: center; gap: 4px; vertical-align: -2px; max-width: 100%; height: 20px; padding: 0 6px; border: 1px solid var(--line-2); border-radius: 3px; background: var(--raised); color: var(--ink-hi); font: 11.5px/18px var(--mono); user-select: none; }
  .file-chip:hover { background: var(--over); border-color: var(--ink-hi); }
  .file-chip i { flex: none; font-size: 12px; color: var(--ink-3); }
  .file-chip span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .code-box { border: 1px solid var(--line-2); border-radius: 4px; background: var(--well); overflow: hidden; }
  .code-head { display: flex; align-items: center; justify-content: space-between; height: 28px; padding: 0 8px 0 10px; border-bottom: 1px solid var(--line); background: var(--panel); }
  .lang { font: 11px/16px var(--mono); color: var(--ink-3); text-transform: lowercase; }
  .copy { display: inline-flex; align-items: center; gap: 4px; height: 22px; padding: 0 7px; border-radius: 2px; color: var(--ink-3); font-size: 11.5px; }
  .copy:hover { background: var(--hover-2); color: var(--ink-hi); }
  .copy.ok { color: var(--lichen); }
  .copy i { font-size: 12px; }
  pre { margin: 0; padding: 10px 12px; overflow-x: auto; font: 12px/18px var(--mono); }
  pre code { padding: 0; border: 0; background: none; color: var(--ink); }
  .tok-kw { color: var(--orchil); }
  .tok-str { color: var(--lichen); }
  .tok-num { color: var(--weld); }
  .tok-com { color: var(--off); font-style: italic; }
  .tok-type { color: #9ecbff; }
  a { color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  a:hover { text-decoration-color: var(--ink-hi); }
  .wide { overflow-x: auto; border: 1px solid var(--line-2); border-radius: 3px; scrollbar-width: thin; }
  table { width: 100%; border-collapse: collapse; font-size: 12.5px; }
  th, td { padding: 5px 10px; border-bottom: 1px solid var(--line); text-align: left; overflow-wrap: normal; }
  th { background: var(--raised); color: var(--ink-hi); font-weight: 600; border-bottom-color: var(--line-2); }
  tr:last-child td { border-bottom: 0; }
  tbody tr:nth-child(even) td { background: rgb(255 255 255 / 2%); }
  .plan { display: flex; flex-direction: column; gap: 6px; padding: 10px; border: 1px solid var(--line-2); border-radius: 2px; }
  .plan div { display: flex; flex-wrap: wrap; align-items: baseline; gap: 6px; }
  small { font-size: 12px; color: var(--ink-3); }
  .plan button { align-self: flex-start; height: 28px; padding: 0 13px; border-radius: 2px; background: var(--blue); color: var(--on); font-weight: 600; }
  .plan button:hover { background: var(--blue-hover); }
</style>
