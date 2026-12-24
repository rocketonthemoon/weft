<script lang="ts">
  import { SvelteMap } from "svelte/reactivity";
  import { untrack } from "svelte";
  import type { Code } from "./code.svelte.ts";

  let { code, kinds, project, fresh, onopen, onwrote, onerror }: { code: Code; kinds: Map<string, string>; onopen: (path: string) => void; onwrote: () => void; project: string; fresh: unknown; onerror: (e: unknown) => void } = $props();
  interface Item { name: string; dir?: boolean; ignored?: boolean }
  const known = new SvelteMap<string, Item[]>();
  const open = new SvelteMap<string, boolean>([["", true]]);
  let making = $state<string | null>(null);

  async function read(dir: string) {
    try {
      const list = await code.tree(dir);
      if (JSON.stringify(list) !== JSON.stringify(known.get(dir))) known.set(dir, list);
    } catch (e) {
      known.delete(dir); // the folder is gone
      open.delete(dir);
      if (!dir) onerror(e);
    }
  }
  // What was deleted here and can come back.
  let gone = $state.raw<{ path: string; sum: string }[]>([]);
  let all = $state(false);
  const again = () => {
    for (const [d, is] of open) if (is) read(d);
    code.past<{ path: string; sum: string }[]>("history/gone", {}).then((l) => (gone = l), () => {});
  };
  async function bring(f: { path: string; sum: string }) {
    try {
      await code.past("history/bring", f);
      onwrote();
      again();
    } catch (e) {
      onerror(e);
    }
  }
  $effect(() => {
    void fresh;
    untrack(again);
  });

  // The file in front is shown in its folder.
  $effect(() => {
    const parts = code.path.split("/").slice(0, -1);
    untrack(() => {
      parts.forEach((_, i) => {
        const d = parts.slice(0, i + 1).join("/");
        if (!open.get(d)) {
          open.set(d, true);
          read(d);
        }
      });
    });
  });

  const rows = $derived.by(() => {
    const out: { path: string; depth: number; item: Item }[] = [];
    const add = (dir: string, depth: number) => {
      for (const item of known.get(dir) ?? []) {
        const path = dir ? `${dir}/${item.name}` : item.name;
        out.push({ path, depth, item });
        if (item.dir && open.get(path)) add(path, depth + 1);
      }
    };
    add("", 0);
    return out;
  });

  /** Changed files are coloured, and the folders they are in. */
  const folders = $derived(new Set([...kinds.keys()].flatMap((p) => p.split("/").slice(0, -1).map((_, i, all) => all.slice(0, i + 1).join("/")))));
  const mood = (path: string, item: Item) => (item.dir ? (folders.has(path) ? "changed" : "") : kinds.get(path) ?? "");

  function use(path: string, item: Item) {
    if (!item.dir) return onopen(path);
    open.set(path, !open.get(path));
    if (open.get(path)) read(path);
  }

  function key(e: KeyboardEvent, i: number) {
    const { path, item } = rows[i];
    const go = (n: number) => (document.querySelector(`[data-file="${CSS.escape(rows[n]?.path ?? "")}"]`) as HTMLElement | null)?.focus();
    if (e.key === "ArrowDown") go(i + 1);
    else if (e.key === "ArrowUp") go(i - 1);
    else if (e.key === "ArrowRight" && item.dir) { if (open.get(path)) go(i + 1); else use(path, item); }
    else if (e.key === "ArrowLeft") { if (item.dir && open.get(path)) use(path, item); else go(rows.findIndex((r) => r.path === path.slice(0, path.lastIndexOf("/")))); }
    else if (e.key === "Enter" || e.key === " ") use(path, item);
    else return;
    e.preventDefault();
  }

  async function make() {
    const path = making?.trim().replace(/^\/+/, "");
    making = null;
    if (!path) return;
    try {
      await code.create(path);
      again();
    } catch (e) {
      onerror(e);
    }
  }
</script>

<svelte:window onfocus={again} />

<div class="top"><h2 title={project}>{project}</h2>
  <button class="icon" aria-label="New file" title="New file" onclick={() => (making = code.path.includes("/") ? code.path.slice(0, code.path.lastIndexOf("/") + 1) : "")}><i aria-hidden="true" class="codicon codicon-new-file"></i></button>
  <button class="icon" aria-label="Read the folders again" title="Read the folders again" onclick={again}><i aria-hidden="true" class="codicon codicon-refresh"></i></button></div>
{#if making !== null}
  <!-- svelte-ignore a11y_autofocus -->
  <input aria-label="Name of the new file, with its folder" placeholder="folder/name.txt" autofocus spellcheck="false" bind:value={making} onkeydown={(e) => { if (e.key === "Enter") make(); else if (e.key === "Escape") making = null; }} onblur={() => (making = null)} />
{/if}
<div role="tree" aria-label="Files">
  {#each rows as r, i (r.path)}
    <div class="row" class:on={r.path === code.path} class:dim={r.item.ignored} role="treeitem" aria-label={r.item.name} aria-selected={r.path === code.path} aria-expanded={r.item.dir ? !!open.get(r.path) : undefined} aria-level={r.depth + 1} data-file={r.path} tabindex={r.path === code.path || (!i && !rows.some((x) => x.path === code.path)) ? 0 : -1}
      style:padding-left="{8 + r.depth * 12}px" title={r.path} onclick={() => use(r.path, r.item)} onkeydown={(e) => key(e, i)}>
      {#if r.item.dir}<i aria-hidden="true" class="codicon codicon-chevron-{open.get(r.path) ? 'down' : 'right'}"></i>{:else}<i aria-hidden="true" class="codicon codicon-file{/\.(png|jpe?g|gif|svg|webp|ico|avif)$/i.test(r.item.name) ? '-media' : /\.(md|txt)$/i.test(r.item.name) ? '' : '-code'} leaf"></i>{/if}
      <span class={mood(r.path, r.item)}>{r.item.name}</span>{#if code.tabs.some((t) => t.path === r.path && t.dirty)}<i aria-hidden="true" class="codicon codicon-circle-filled dot" title="Not saved"></i>{/if}
    </div>
  {/each}
</div>
{#if known.get("")?.length === 0}<p>This folder is empty. Make a file with the button above, or ask your agent.</p>{/if}
{#if gone.length}
  <h3>Deleted in weft</h3>
  {#each gone.slice(0, all ? 200 : 5) as f (f.path)}<div class="row was" title={f.path}><i aria-hidden="true" class="codicon codicon-trash leaf"></i><span>{f.path}</span><button onclick={() => bring(f)} aria-label="Bring {f.path} back">Bring back</button></div>{/each}
  {#if gone.length > 5 && !all}<button class="rest" onclick={() => (all = true)}>Show {gone.length - 5} more</button>{/if}
{/if}

<style>
  .top { display: flex; align-items: center; height: 35px; padding: 0 8px 0 20px; }
  h2 { flex: 1; min-width: 0; margin: 0; overflow: hidden; text-overflow: ellipsis; font-size: 11px; font-weight: 700; white-space: nowrap; }
  .icon { display: grid; place-items: center; width: 22px; height: 22px; flex: none; border-radius: 5px; }
  .icon:hover { background: rgb(90 93 94 / 31%); }
  input { width: calc(100% - 16px); height: 24px; margin: 0 8px 4px; padding: 0 6px; border: 1px solid var(--blue); border-radius: 2px; outline: 0; background: var(--field); color: var(--ink); font: inherit; user-select: text; }
  h3 { margin: 12px 0 0; padding: 8px 20px 4px; border-top: 1px solid var(--line); font-size: 11px; font-weight: 700; }
  .row.was { height: 26px; padding-left: 20px; cursor: default; }
  .was span { flex: 1; color: var(--ink-3); text-decoration: line-through; }
  .was button, .rest { flex: none; height: 22px; padding: 0 8px; border-radius: 2px; color: var(--ink-hi); }
  .was button:hover, .rest:hover { background: var(--line-2); }
  .rest { margin-left: 14px; color: var(--ink-3); }
  p { margin: 0; padding: 2px 20px; color: var(--ink-3); }
  .row { display: flex; align-items: center; gap: 6px; height: 22px; padding-right: 8px; cursor: pointer; }
  .row:hover { background: var(--hover); }
  .row.on { background: #37373d; color: var(--ink-hi); }
  .row span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .changed, .renamed { color: #e2c08d; }
  .new, .added { color: #73c991; }
  .conflict { color: #e4676b; }
  .row i { flex: none; font-size: 16px; color: var(--ink-3); }
  .row .leaf { font-size: 14px; margin: 0 1px; color: #519aba; }
  .row .dot { margin-left: auto; font-size: 8px; color: var(--ink); }
  .dim { opacity: 0.55; }
</style>
