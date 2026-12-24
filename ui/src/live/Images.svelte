<script lang="ts">
  import { untrack } from "svelte";
  import { call } from "./api.ts";
  import type { Found } from "./search.svelte.ts";

  interface Picture { path: string; size: number; rev: string }
  interface Shows { frame: string; path: string; id: number }
  let { project, fresh, pages, onopen, onpage, onask, onwrote, onerror, onnote }: { project: number; fresh: unknown; pages: (name: string) => Promise<Shows[]>; onopen: (path: string, line: number) => void; onpage: (frame: string, id: number) => void; onask: (path: string) => void; onwrote: () => void; onerror: (e: unknown) => void; onnote: (s: string) => void } = $props();
  let list = $state.raw<Picture[] | null>(null);
  let chosen = $state("");
  let filter = $state("");
  let done = $state("");
  let over = $state<string | null>(null); // a folder that files are dragged over
  let sizes = $state<Record<string, string>>({});
  let used = $state.raw<{ name: string; files: Found[]; pages: Shows[] } | null>(null);
  let into = "";
  let adding: HTMLInputElement;
  let other: HTMLInputElement;
  const base = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const dir = (p: string) => p.slice(0, Math.max(0, p.lastIndexOf("/")));
  const ext = (p: string) => p.slice(p.lastIndexOf(".")).toLowerCase();
  const act = (what: Promise<unknown>) => { what.catch(onerror); };
  const address = (p: Picture) => `/live/image?project=${project}&path=${encodeURIComponent(p.path)}&rev=${p.rev}`;
  const weight = (n: number) => (n < 1000 ? `${n} B` : n < 1e6 ? `${Math.round(n / 1000)} KB` : `${(n / 1e6).toFixed(1)} MB`);
  const one = $derived(list?.find((p) => p.path === chosen));
  const folders = $derived.by(() => {
    const out = new Map<string, Picture[]>();
    for (const p of list ?? []) {
      if (!p.path.toLowerCase().includes(filter.toLowerCase())) continue;
      if (!out.has(dir(p.path))) out.set(dir(p.path), []);
      out.get(dir(p.path))!.push(p);
    }
    return [...out].sort(([a], [b]) => a.localeCompare(b));
  });

  const read = async () => { list = await call<Picture[]>("POST", `/live/images?project=${project}`, {}); };
  const again = () => act(read());
  $effect(() => { void fresh; untrack(again); });
  // Where the chosen picture is used: in the code by its name, and on the pages as they are now.
  $effect(() => {
    void fresh;
    const path = chosen;
    if (!path) return void (used = null);
    const name = base(path);
    Promise.all([call<{ files: Found[] }>("POST", `/live/search?project=${project}`, { text: name, case: true, word: true }), pages(name)])
      .then(([a, p]) => { if (chosen === path) used = { name, files: a.files, pages: p }; }).catch(onerror);
  });

  async function put(path: string, file: File, instead = false) {
    const r = await fetch(`/live/image?project=${project}&path=${encodeURIComponent(path)}${instead ? "&over=1" : ""}`, { method: "POST", headers: { "Content-Type": "application/octet-stream" }, body: file });
    const a = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(a.error ?? `${file.name} could not be added.`);
    return a.path as string;
  }
  async function add(folder: string, files: File[]) {
    try {
      let last = "";
      for (const f of files) last = await put(folder ? `${folder}/${f.name}` : f.name, f);
      if (last) chosen = last;
      done = "";
    } finally {
      await read();
      onwrote();
    }
  }
  async function replace(file: File) {
    const path = chosen;
    await put(path, file, true);
    done = path;
    await read();
    onwrote();
  }
  async function undo() {
    const left = await call<string[]>("POST", `/live/unwrite?project=${project}`, {});
    if (left.length) onnote(`${left.join(", ")} changed since then, so weft left it alone.`);
    done = "";
    await read();
    onwrote();
  }
  const files = (e: Event & { currentTarget: HTMLInputElement }) => {
    const f = [...(e.currentTarget.files ?? [])];
    e.currentTarget.value = "";
    return f;
  };
  const choose = (folder: string) => { into = folder; adding.click(); };
</script>

<svelte:window onfocus={again} />

<div class="top"><h2>Images</h2><button class="icon" aria-label="Add images" title="Add images{folders.length ? ` to ${dir(chosen) || folders[0][0] || 'the project'}` : ''}" onclick={() => choose(chosen ? dir(chosen) : (folders[0]?.[0] ?? ""))}><i aria-hidden="true" class="codicon codicon-add"></i></button></div>
<input bind:this={adding} type="file" hidden multiple accept="image/*" aria-label="Images to add" onchange={(e) => { const f = files(e); if (f.length) act(add(into, f)); }} />
<input bind:this={other} type="file" hidden accept={ext(chosen)} aria-label="Another picture" onchange={(e) => { const [f] = files(e); if (f) act(replace(f)); }} />
{#if one}
  <section aria-label={base(one.path)}>
    <div class="big"><img src={address(one)} alt="" /><button class="icon" aria-label="Close" title="Close" onclick={() => (chosen = "")}><i aria-hidden="true" class="codicon codicon-close"></i></button></div>
    <div class="what"><b title={one.path}>{base(one.path)}</b><span>{[sizes[one.path], weight(one.size)].filter(Boolean).join(", ")}</span></div>
    <div class="do"><button class="plain" onclick={() => other.click()}>Replace</button><button class="plain" onclick={() => onask(one.path)}>Ask agent</button>
      <button class="icon" aria-label="Copy the path" title="Copy the path" onclick={() => act(navigator.clipboard.writeText(one.path))}><i aria-hidden="true" class="codicon codicon-copy"></i></button></div>
    {#if done === one.path}<div class="note" role="status"><span>It has another picture now.</span><button class="link" onclick={() => act(undo())}>Undo</button></div>{/if}
    {#if used}
      {#if used.pages.length || used.files.length}<h3>Used in</h3>
        {#each used.pages as p (`${p.frame} ${p.id}`)}<button class="row use" title="Show it on the page" onclick={() => onpage(p.frame, p.id)}><i aria-hidden="true" class="codicon codicon-browser"></i><span>{p.path}</span></button>{/each}
        {#each used.files as f (f.path)}{#each f.hits as h (h.n)}<button class="row use" title="{f.path}, line {h.line}" onclick={() => onopen(f.path, h.line)}><i aria-hidden="true" class="codicon codicon-file-code"></i><span>{base(f.path)}</span><small>line {h.line}</small></button>{/each}{/each}
      {:else}<p class="flat">No file names it, and no page on the canvas shows it.</p>{/if}
    {/if}
  </section>
{/if}
{#if list && list.length > 8}<input class="filter" bind:value={filter} aria-label="Filter the images" placeholder="Filter" spellcheck="false" />{/if}
{#each folders as [folder, all] (folder)}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class:over={over === folder} ondragover={(e) => { if (e.dataTransfer?.types.includes("Files")) { e.preventDefault(); over = folder; } }} ondragleave={() => (over = null)} ondrop={(e) => { e.preventDefault(); over = null; const f = [...(e.dataTransfer?.files ?? [])]; if (f.length) act(add(folder, f)); }}>
    <h3 title={folder}>{folder || "The project's folder"}</h3>
    {#each all as p (p.path)}
      <button class="row" class:on={p.path === chosen} title={p.path} onclick={() => { chosen = p.path; }}><img loading="lazy" src={address(p)} alt="" onload={(e) => { const i = e.currentTarget as HTMLImageElement; sizes[p.path] = i.naturalWidth ? `${i.naturalWidth} × ${i.naturalHeight}` : ""; }} /><span>{base(p.path)}</span><small>{sizes[p.path] ?? ""}</small></button>
    {/each}
  </div>
{:else}
  {#if list}<p>{list.length ? "No image has that name." : "This project has no images yet. Add one with the plus sign."}</p>{/if}
{/each}

<style>
  .top { display: flex; align-items: center; height: 35px; padding: 0 8px 0 20px; }
  h2 { flex: 1; margin: 0; font-size: 11px; font-weight: 700; }
  h3 { margin: 0; padding: 0 20px; overflow: hidden; text-overflow: ellipsis; font-size: 11px; font-weight: 700; line-height: 24px; white-space: nowrap; }
  p { margin: 0; padding: 6px 20px; color: var(--ink-3); }
  .flat { padding: 4px 0; }
  .icon { display: grid; place-items: center; width: 22px; height: 22px; flex: none; border-radius: 5px; }
  .icon:hover { background: rgb(90 93 94 / 31%); }
  .row { display: flex; align-items: center; gap: 8px; width: 100%; height: 36px; padding: 0 12px 0 20px; text-align: left; }
  .row:hover { background: var(--hover); }
  .row.on { background: #37373d; color: var(--ink-hi); }
  .row span, .what b { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .row small { flex: none; margin-left: auto; font-size: 12px; color: var(--ink-3); font-variant-numeric: tabular-nums; }
  .row img, .big { background: repeating-conic-gradient(#3a3a3a 0 25%, #2c2c2c 0 50%) 0 0 / 12px 12px; }
  .row img { width: 28px; height: 28px; flex: none; border-radius: 3px; object-fit: contain; }
  .use { height: 22px; padding: 0 4px; }
  .use i { flex: none; font-size: 14px; color: #519aba; }
  section { margin: 0 12px 8px 20px; padding-bottom: 8px; border-bottom: 1px solid var(--line); }
  section h3 { padding: 0; }
  .big { position: relative; display: grid; place-items: center; height: 150px; padding: 8px; border-radius: 4px; }
  .big img { max-width: 100%; max-height: 134px; min-width: 0; object-fit: contain; }
  .big .icon { position: absolute; top: 4px; right: 4px; background: rgb(31 31 31 / 80%); }
  .big .icon:hover { background: var(--line-2); }
  .what { display: flex; gap: 8px; padding: 6px 0; }
  .what b { flex: 1; color: var(--ink-hi); font-weight: 600; }
  .what span { flex: none; color: var(--ink-3); font-variant-numeric: tabular-nums; }
  .do { display: flex; align-items: center; gap: 4px; }
  .plain { height: 26px; padding: 0 10px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); }
  .plain:hover { background: var(--line-2); }
  .do .icon { margin-left: auto; }
  .note { display: flex; gap: 8px; margin-top: 8px; padding: 6px 8px; border-radius: 2px; background: #1d2b3a; color: var(--ink-hi); }
  .note span { flex: 1; }
  .link { color: #4daafc; }
  .link:hover { text-decoration: underline; }
  .filter { width: calc(100% - 32px); height: 26px; margin: 0 12px 4px 20px; padding: 0 6px; border: 1px solid var(--line-2); border-radius: 2px; outline: 0; background: var(--field); color: var(--ink); font: inherit; user-select: text; }
  .filter:focus { border-color: var(--blue); }
  .over { outline: 1px solid var(--blue); outline-offset: -1px; background: rgb(0 120 212 / 12%); }
</style>
