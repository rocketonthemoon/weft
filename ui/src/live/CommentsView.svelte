<script lang="ts">
  import { ago } from "./git.svelte.ts";
  import type { Comment, Comments } from "./comments.svelte.ts";

  let { comments, ready, onshow, onask, onthread, onerror }: { onthread: (id: string) => void; comments: Comments; ready: boolean; onshow: (c: Comment) => void; onask: (c: Comment) => void; onerror: (e: unknown) => void } = $props();
  const act = (what: Promise<unknown>) => { what.catch(onerror); };
  const pages = $derived([...new Set(comments.todo.map((c) => c.page))].map((page) => ({ page, list: comments.todo.filter((c) => c.page === page) })));
</script>

<div class="top"><h2>Comments</h2><button class="icon" aria-label="Add a comment" title="Add a comment (Ctrl+Shift+M)" aria-pressed={comments.placing} disabled={!ready} onclick={() => (comments.placing = !comments.placing)}><i aria-hidden="true" class="codicon codicon-add"></i></button></div>
{#if !comments.todo.length}
  <p>{comments.list.length ? "All comments are resolved." : "Leave notes on your pages, for later or for the agent. They stay on this computer and are not in your code."}</p>
  {#if !comments.list.length}<button class="go" disabled={!ready} onclick={() => (comments.placing = true)}>Add a comment</button>{/if}
{/if}
{#each pages as { page, list } (page)}
  <h3><i aria-hidden="true" class="codicon codicon-browser"></i><span>{page}</span><span class="n">{list.length}</span></h3>
  {#each list as c (c.id)}
    <article class:on={comments.open === c.id} aria-label="Comment {comments.number(c.id)}">
      <button class="show" title="Show it on the page" onclick={() => onshow(c)}><b>{comments.number(c.id)}</b><span class="what">{c.spot.text || c.spot.label}</span><small>{c.asked ? "" : ago(c.made / 1000)}</small><span class="text">{c.text}</span></button>
      {#if c.asked}<button class="asked" title="Show the thread" onclick={() => onthread(c.asked!.thread)}>Asked {c.asked.agent}, {ago(c.asked.when / 1000)}</button>{/if}
      <div class="do"><button class="plain" onclick={() => onask(c)}>{c.asked ? "Ask again" : "Ask agent"}</button><button class="plain" onclick={() => act(comments.save(c, { solved: true }))}>Resolve</button></div>
    </article>
  {/each}
{/each}
{#if comments.solved.length}
  <h3 class="done"><span>Resolved</span><span class="n">{comments.solved.length}</span></h3>
  {#each comments.solved as c (c.id)}
    <div class="row" title={c.text}><span>{c.text}</span>
      <button class="icon" aria-label="Open comment {comments.number(c.id)} again" title="Open it again" onclick={() => act(comments.save(c, { solved: false }))}><i aria-hidden="true" class="codicon codicon-discard"></i></button>
      <button class="icon" aria-label="Delete comment {comments.number(c.id)}" title="Delete it" onclick={() => act(comments.remove(c))}><i aria-hidden="true" class="codicon codicon-trash"></i></button></div>
  {/each}
{/if}

<style>
  .top { display: flex; align-items: center; height: 40px; padding: 0 8px 0 12px; }
  .top .icon { color: var(--ink); }
  h2 { flex: 1; margin: 0; font-size: 13px; font-weight: 600; color: var(--ink-hi); }
  p { margin: 0; padding: 0 12px 10px; color: var(--ink-3); }
  h3 { display: flex; align-items: center; gap: 8px; height: 34px; margin: 0; padding: 0 12px; font: 600 12px/19px var(--mono); color: var(--ink-hi); }
  h3 i { font-size: 16px; }
  h3 span:first-of-type { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .asked { max-width: 100%; margin: 4px 0 0 24px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 12px; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .asked:hover { text-decoration: underline; }
  .done { margin-top: 12px; font: inherit; font-weight: 600; }
  .n { color: var(--ink-3); font-family: inherit; font-weight: 400; }
  article { padding: 6px 12px 10px; }
  article:hover { background: var(--hover); }
  article.on { position: relative; margin-right: -13px; padding-right: 25px; background: var(--sel); color: var(--ink-hi); box-shadow: 0 -3px var(--panel), 0 3px var(--panel); }
  .show { display: grid; grid-template-columns: 18px minmax(0, 1fr) auto; gap: 4px 6px; align-items: center; width: 100%; text-align: left; }
  b { display: grid; place-items: center; width: 18px; height: 18px; border-radius: 0; background: var(--blue); color: var(--on); font-size: 11px; font-weight: 600; }
  .what { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-3); }
  small { font-size: 12px; color: var(--ink-3); }
  .text { grid-column: 1 / -1; color: var(--ink-hi); white-space: pre-wrap; overflow-wrap: anywhere; }
  .do { display: flex; gap: 6px; margin-top: 8px; }
  .plain { height: 28px; padding: 0 13px; border: 1px solid var(--edge); border-radius: 2px; }
  .plain:hover { background: var(--hover-2); border-color: var(--ink-hi); }
  .go { height: 28px; margin-left: 12px; padding: 0 13px; border-radius: 2px; background: var(--blue); color: var(--on); font-weight: 600; }
  .go:hover:enabled { background: var(--blue-hover); }
  button:disabled { opacity: 0.4; cursor: default; }
  .icon { display: grid; place-items: center; width: 24px; height: 24px; flex: none; border-radius: 2px; }
  .icon:hover:enabled, .icon[aria-pressed="true"] { background: var(--hover-2); }
  .row { display: flex; align-items: center; height: 26px; padding: 0 12px; color: var(--ink-3); }
  .row:hover { background: var(--hover); }
  .row span { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; text-decoration: line-through; }
</style>
