<script lang="ts">
  import { tick, untrack } from "svelte";
  import { SvelteSet } from "svelte/reactivity";
  import type { Bar } from "./Bars.svelte";
  import { fileIcon } from "./icons.ts";
  import { Rows } from "./rows.svelte.ts";
  import type { Found, Hit, OnPage, Search } from "./search.svelte.ts";

  let { search, fresh, focus, onopen, onpage, onerror, onnote }: { search: Search; fresh: unknown; focus: number; onopen: (path: string, line: number) => void; onpage: (frame: string, id: number) => void; onerror: (e: unknown) => void; onnote: (s: string, brief?: boolean, acts?: Bar["acts"]) => void } = $props();
  const doReplace = (files: Found[], one?: number) => {
    const pid = search.project;
    act(search.replace(files, one).then(() => {
      if (search.project !== pid || !search.done) return;
      onnote(search.done, false, [{
        name: "Undo",
        go: () => {
          if (search.project !== pid) return;
          return search.undo().then(
            (left) => { if (search.project === pid && left.length) onnote(`${left.join(", ")} changed since then, so weft left it alone.`); },
            (e) => { if (search.project === pid) { onerror(e); throw e; } },
          );
        },
      }]);
    }));
  };
  let field: HTMLInputElement;
  let confirmingDelete = $state(false);
  let deleteAllBtn = $state<HTMLButtonElement>();
  let cancelDeleteBtn = $state<HTMLButtonElement>();
  const closed = new SvelteSet<string>();
  const base = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const dir = (p: string) => p.slice(0, Math.max(0, p.lastIndexOf("/")));
  /** What was found must be in sight, also in a narrow pane. */
  const near = (s: string) => (s.length > 16 ? `…${s.replace(/^…/, "").slice(-14)}` : s);
  const act = (what: Promise<unknown>) => { what.catch(onerror); };
  // Not while weft only looks again: a click in that moment would be lost. The core refuses a file that changed since.
  const current = $derived(search.asked === search.now && !search.writing);
  const total = $derived(search.count + search.pages.reduce((n, p) => n + p.count, 0));
  const where = $derived([search.files.length ? `${search.files.length} ${search.files.length === 1 ? "file" : "files"}` : "", search.pages.length ? `${search.pages.length} ${search.pages.length === 1 ? "page" : "pages"}` : ""].filter(Boolean).join(" and "));
  const ways = [["case", "case-sensitive", "Match upper and lower case"], ["word", "whole-word", "Whole words only"], ["regex", "regex", "Regular expression"]] as const;

  $effect(() => { void focus; field.focus(); field.select(); });
  $effect(() => { void search.project; if (!search.replacing || search.with || search.count <= 1 || !search.files.length || !current || search.more) confirmingDelete = false; });
  // Results follow what is typed, and what changes in the files.
  let first = true;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let seenSelf = untrack(() => search.selfLook);
  let lastNow = "";
  const runNow = () => {
    clearTimeout(timer);
    timer = undefined;
    search.look();
  };
  $effect(() => {
    const now = search.now;
    void fresh;
    if (!first && search.selfLook !== seenSelf && now === lastNow) {
      seenSelf = search.selfLook;
      return;
    }
    seenSelf = search.selfLook;
    lastNow = now;
    timer = setTimeout(() => { timer = undefined; untrack(() => search.look()); }, first ? 0 : 200);
    first = false;
    return () => { clearTimeout(timer); timer = undefined; };
  });
  // One list of all rows, of which those in sight are there, and the one with the focus.
  type Row = { key: string } & ({ page: OnPage; hit?: OnPage["hits"][number] } | { file: Found; hit?: Hit });
  const list = $derived.by(() => {
    const out: Row[] = [];
    for (const page of search.pages) {
      const key = `page ${page.frame}`;
      out.push({ key, page });
      if (!closed.has(key)) page.hits.forEach((hit, i) => out.push({ key: `${key} ${i}`, page, hit }));
    }
    for (const file of search.files) {
      out.push({ key: file.path, file });
      if (!closed.has(file.path)) for (const hit of file.hits) out.push({ key: `${file.path}\n${hit.n}`, file, hit });
    }
    return out;
  });
  const sight = new Rows();
  let held = $state("");
  let instead = $state<HTMLInputElement>();
  const shown = $derived(sight.shown(list.length, [0, list.length - 1, held ? list.findIndex((r) => r.key === held) : -1]));
  const toggle = (key: string) => { if (!closed.delete(key)) closed.add(key); };
</script>

{#snippet text(h: { before: string; text: string; after: string }, swap: boolean)}<span class="line"><span>{near(h.before)}</span>{#if swap}<del>{h.text}</del>{#if !search.query.regex}<ins>{search.with}</ins>{/if}{:else}<mark>{h.text}</mark>{/if}<span>{h.after}</span></span>{/snippet}
{#snippet head(key: string, icon: string, name: string, more: string, count: number, above: number, f?: Found)}
  <div class="row head" data-key={key} style:margin-top="{above}px">
    <button class="open" aria-expanded={!closed.has(key)} title={f?.path ?? name} onclick={() => toggle(key)}><i aria-hidden="true" class="codicon codicon-chevron-{closed.has(key) ? 'right' : 'down'}"></i><i aria-hidden="true" class="codicon codicon-{icon} kind"></i><span class="name">{name}</span>{" "}<small>{more}</small></button>
    {#if f && search.replacing}<button class="icon" aria-label="Replace all in {f.path}" title="{search.with ? 'Replace' : 'Delete'} all in this file" disabled={!current} onclick={() => doReplace([f])}><i aria-hidden="true" class="codicon codicon-replace-all"></i></button>{/if}
    <span class="n">{count}</span>
  </div>
{/snippet}

<h2>Search</h2>
<div class="pad">
  <div class="fields">
    <button class="icon more" aria-label="Replace" title="Replace" aria-expanded={search.replacing} onclick={() => { search.replacing = !search.replacing; if (search.replacing) tick().then(() => instead?.focus()); }}><i aria-hidden="true" class="codicon codicon-chevron-{search.replacing ? 'down' : 'right'}"></i></button>
    <div class="col">
      <div class="field"><input bind:this={field} bind:value={search.query.text} aria-label="Search in files and pages" placeholder="Search" spellcheck="false" autocomplete="off" onkeydown={(e) => { if (e.key === "Enter") runNow(); else if (e.key === "Escape") { if (search.query.text) { search.query.text = ""; runNow(); } else field.blur(); } }} />
        {#each ways as [way, icon, what] (way)}<button class="icon" class:active={search.query[way]} aria-label={what} title={what} aria-pressed={search.query[way]} onclick={() => (search.query[way] = !search.query[way])}><i aria-hidden="true" class="codicon codicon-{icon}"></i></button>{/each}</div>
      {#if search.replacing}
        <div class="field"><input bind:this={instead} bind:value={search.with} aria-label="Replace with" placeholder="Replace with" spellcheck="false" autocomplete="off" />
</div>
        {#if search.files.length}
          {#if confirmingDelete}
            <div class="ask" role="alertdialog" aria-label="Delete {search.count} matches in {search.files.length} files?" tabindex="-1" onkeydown={(e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); confirmingDelete = false; tick().then(() => deleteAllBtn?.focus()); } }}>
              <p>Delete {search.count} matches in {search.files.length} {search.files.length === 1 ? "file" : "files"}?</p>
              <div class="acts">
                <button class="plain" disabled={!current || search.more} onclick={() => { confirmingDelete = false; doReplace(search.files); }}>Delete all</button>
                <button class="all" bind:this={cancelDeleteBtn} onclick={() => { confirmingDelete = false; tick().then(() => deleteAllBtn?.focus()); }}>Cancel</button>
              </div>
            </div>
          {:else}
            <button class="all" bind:this={deleteAllBtn} title={search.more ? "There are too many. Search for something more exact." : "Text on the pages comes from the files"} disabled={!current || search.more} onclick={() => { if (!search.with && search.count > 1) { confirmingDelete = true; tick().then(() => cancelDeleteBtn?.focus()); } else doReplace(search.files); }}>{search.with ? "Replace" : "Delete"} {search.count} in {search.files.length === 1 ? "1 file" : `${search.files.length} files`}</button>
          {/if}
        {/if}
      {/if}
    </div>
  </div>
</div>
<p role="status">{#if search.problem}{search.problem}{:else if search.query.text.length < 2}Type two letters to search the files of the project and the pages on the canvas.{:else if search.asked === search.now}{#if !total}{search.paged === search.asked ? "Nothing found." : "Searching…"}{:else}{total} {total === 1 ? "result" : "results"} in {where}{search.more ? ". There are more; search for something more exact." : ""}{/if}{:else}Searching…{/if}</p>

<div class="results" use:sight.watch={list.length} style:padding-bottom="{12 + sight.below(list.length, shown)}px" onfocusin={(e) => (held = (e.target as HTMLElement).closest<HTMLElement>("[data-key]")?.dataset.key ?? held)}>
  {#each shown as { i, above } (list[i].key)}{@const r = list[i]}
    {#if "page" in r}
      {#if !r.hit}{@render head(r.key, "browser", r.page.path, "on the page", r.page.count, above)}
      {:else}{@const h = r.hit}<button class="row hit" data-key={r.key} style:margin-top="{above}px" title="Show it on the page" onclick={() => onpage(r.page.frame, h.id)}>{@render text(h, false)}</button>{/if}
    {:else if !r.hit}{@render head(r.key, fileIcon(r.file.path), base(r.file.path), dir(r.file.path), r.file.count, above, r.file)}
    {:else}{@const [f, h] = [r.file, r.hit]}
      <div class="row" data-key={r.key} style:margin-top="{above}px"><button class="hit" title="{f.path}, line {h.line}" onclick={() => onopen(f.path, h.line)}>{@render text(h, search.replacing)}</button>
        {#if search.replacing}<button class="icon" aria-label="Replace in line {h.line} of {f.path}" title="{search.with ? 'Replace' : 'Delete'} this one" disabled={!current} onclick={() => doReplace([f], h.n)}><i aria-hidden="true" class="codicon codicon-replace"></i></button>{/if}</div>
    {/if}
  {/each}
</div>

<style>
  h2 { margin: 0; padding: 0 12px; font-size: 13px; font-weight: 600; line-height: 40px; color: var(--ink-hi); }
  p { margin: 0; padding: 6px 12px; color: var(--ink-3); overflow-wrap: anywhere; }
  .pad { display: flex; flex-direction: column; gap: 6px; padding: 0 12px 0 0; }
  .fields { display: flex; gap: 0; }
  .col { display: flex; flex: 1; flex-direction: column; gap: 4px; min-width: 0; }
  .more { width: 16px; height: auto; min-height: 26px; }
  .field { display: flex; align-items: center; gap: 0; height: 28px; padding-right: 1px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); }
  .field:focus-within { border-color: var(--ink-hi); }
  input { flex: 1; min-width: 0; height: 24px; padding: 0 5px; border: 0; outline: 0; background: none; color: var(--ink); font: inherit; user-select: text; }
  .icon { display: grid; place-items: center; width: 20px; height: 22px; flex: none; border-radius: 2px; }
  .icon:hover:enabled { background: var(--hover-2); }
  .icon.active { background: var(--blue); color: var(--on); }
  button:disabled { opacity: 0.4; cursor: default; }
  .all { min-height: 28px; padding: 3px 13px; border-radius: 2px; background: var(--blue); color: var(--on); font-weight: 600; white-space: normal; overflow-wrap: anywhere; }
  .all:hover:enabled { background: var(--blue-hover); }
  .ask { display: flex; flex-direction: column; gap: 6px; padding: 8px; background: var(--over); border-radius: 2px; }
  .ask p { padding: 0; color: var(--ink-hi); }
  .acts { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 6px; }
  .plain { min-height: 28px; padding: 0 10px; border: 1px solid var(--edge); border-radius: 2px; background: none; color: var(--ink); }
  .plain:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  .results { display: flow-root; }
  .row { display: flex; align-items: center; width: 100%; height: 26px; padding-right: 12px; }
  .row:hover, .row:focus-within { background: var(--hover); }
  .open { display: flex; flex: 1; align-items: center; gap: 4px; min-width: 0; height: 100%; padding-left: 4px; text-align: left; }
  .open i { flex: none; }
  .kind { font-size: 16px; }
  .name { flex: 0 1 auto; margin-left: 4px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: 12px/19px var(--mono); }
  small { flex: 1 2 0; min-width: 0; margin-left: 2px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 12px; color: var(--ink-3); }
  .n { min-width: 8px; margin-left: 4px; color: var(--ink-3); text-align: right; }
  .hit { flex: 1; min-width: 0; height: 100%; padding-left: 28px; text-align: left; }
  .line { display: block; overflow: hidden; text-overflow: ellipsis; white-space: pre; font: 12px/26px var(--mono); }
  mark { background: var(--rib); color: var(--ink-hi); }
  del { background: var(--taken); }
  ins { background: var(--added); text-decoration: none; }
  .row > .icon { opacity: 0; pointer-events: none; }
  .row:hover > .icon, .row:focus-within > .icon { opacity: 1; pointer-events: auto; }
  @media (hover: none) { .row > .icon { opacity: 1; pointer-events: auto; } }
</style>
