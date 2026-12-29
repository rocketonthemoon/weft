<script lang="ts">
  import { untrack } from "svelte";
  import type { Bar } from "./Bars.svelte";
  import { call } from "./api.ts";
  import { near, thumbs } from "./thumbs.svelte.ts";
  import { fileIcon } from "./icons.ts";
  import { pictureAddress, putPicture, readPictures, type Picture } from "./pictures.ts";
  import type { Found } from "./search.svelte.ts";

  interface Shows { frame: string; path: string; id: number }
  let { project, fresh, first = "", pages, onopen, onpage, onask, onwrote, onerror, onnote }: { project: number; fresh: unknown; first?: string; pages: (name: string) => Promise<Shows[]>; onopen: (path: string, line: number) => void; onpage: (frame: string, id: number) => void; onask: (path: string) => void; onwrote: () => void; onerror: (e: unknown) => void; onnote: (s: string, brief?: boolean, acts?: Bar["acts"]) => void } = $props();
  let alive = true;
  $effect(() => { alive = true; return () => { alive = false; }; });
  let list = $state.raw<Picture[] | null>(null);
  let chosen = $state(untrack(() => first));
  $effect(() => { if (first) chosen = first; });
  let filter = $state("");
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
  const address = (p: Picture) => pictureAddress(project, p);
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

  const read = async () => { list = await readPictures(project); };
  const again = () => act(read());
  $effect(() => { void fresh; untrack(again); });
  let turn = 0;
  // Where the chosen picture is used: in the code by its name, and on the pages as they are now.
  $effect(() => {
    void fresh;
    const path = chosen;
    if (!path) return void (turn++, used = null);
    const name = base(path);
    const me = ++turn;
    const ask = async () => {
      const [a, p] = await Promise.all([call<{ files: Found[] }>("POST", `/live/search?project=${project}`, { text: name, case: true, word: true }), pages(name)]);
      return { name, files: a.files, pages: p };
    };
    // A page that loads again shows nothing for a moment. Without a second look its row would go and come back, and the list would jump under the mouse.
    const fewer = (is: { pages: Shows[] }) => untrack(() => used?.name === name && used.pages.some((q) => !is.pages.some((x) => x.frame === q.frame)));
    ask().then(async (is) => {
      if (me === turn && fewer(is)) {
        await new Promise((ok) => setTimeout(ok, 700));
        if (me === turn) is = await ask();
      }
      if (me === turn) used = is;
    }).catch(onerror);
  });

  const put = (path: string, file: File, instead = false) => putPicture(project, path, file, instead);
  async function add(folder: string, files: File[]) {
    try {
      let last = "";
      for (const f of files) last = await put(folder ? `${folder}/${f.name}` : f.name, f);
      if (last) chosen = last;
    } finally {
      await read();
      onwrote();
    }
  }
  async function replace(file: File) {
    const path = chosen;
    const pid = project;
    await put(path, file, true);
    if (!alive || project !== pid) return;
    onnote("It has another picture now.", false, [{
      name: "Undo",
      go: async () => {
        try {
          await undo(pid);
        } catch (e) {
          if (alive && project === pid) { onerror(e); throw e; }
        }
      },
    }]);
    await read();
    if (alive && project === pid) onwrote();
  }
  async function undo(pid: number) {
    if (!alive || project !== pid) return;
    const left = await call<string[]>("POST", `/live/unwrite?project=${pid}`, {});
    if (!alive || project !== pid) return;
    if (left.length) onnote(`${left.join(", ")} changed since then, so weft left it alone.`);
    await read();
    if (alive && project === pid) onwrote();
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
      <button class="icon" aria-label="Copy the path" title="Copy the path" onclick={() => act(navigator.clipboard.writeText(one.path).then(() => onnote("The path is copied.", true)))}><i aria-hidden="true" class="codicon codicon-copy"></i></button></div>
    {#if used}
      {#if used.pages.length || used.files.length}<h3>Used in</h3>
        {#each used.pages as p (`${p.frame} ${p.id}`)}<button class="row use" title="Show it on the page" onclick={() => onpage(p.frame, p.id)}><i aria-hidden="true" class="codicon codicon-browser"></i><span>{p.path}</span></button>{/each}
        {#each used.files as f (f.path)}{#each f.hits as h (h.n)}<button class="row use" title="{f.path}, line {h.line}" onclick={() => onopen(f.path, h.line)}><i aria-hidden="true" class="codicon codicon-{fileIcon(f.path)}"></i><span>{base(f.path)}</span><small>line {h.line}</small></button>{/each}{/each}
      {:else}<p class="flat">No file matches this exact name, and no page on the canvas shows it.</p>{/if}
    {/if}
  </section>
{/if}
{#if list && list.length > 8}<input class="filter" bind:value={filter} aria-label="Filter the images" placeholder="Filter" spellcheck="false" />{/if}
{#each folders as [folder, all] (folder)}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="folder" class:over={over === folder} ondragover={(e) => { if (e.dataTransfer?.types.includes("Files")) { e.preventDefault(); over = folder; } }} ondragleave={(e) => { if (!(e.currentTarget as HTMLElement).contains(e.relatedTarget as Node | null)) over = null; }} ondrop={(e) => { e.preventDefault(); over = null; const f = [...(e.dataTransfer?.files ?? [])]; if (f.length) act(add(folder, f)); }}>
    <h3 title={folder}>{folder || "The project's folder"}</h3>
    {#each all as p (p.path)}
      <button class="row" class:on={p.path === chosen} aria-current={p.path === chosen || undefined} title={p.path} onclick={() => { chosen = p.path; }}><img use:near={address(p)} src={thumbs.get(address(p))?.src} alt="" onload={(e) => { const i = e.currentTarget as HTMLImageElement; if (i.naturalWidth) sizes[p.path] = thumbs.get(address(p))?.size || `${i.naturalWidth} × ${i.naturalHeight}`; }} /><span>{base(p.path)}</span><small>{sizes[p.path] ?? ""}</small></button>
    {/each}
  </div>
{:else}
  {#if list}<p>{list.length ? "No image has that name." : "This project has no images yet. Add one with the plus sign."}</p>{/if}
{/each}

<style>
  .top { display: flex; align-items: center; height: 40px; padding: 0 8px 0 12px; }
  .top .icon { color: var(--ink); }
  h2 { flex: 1; margin: 0; font-size: 13px; font-weight: 600; color: var(--ink-hi); }
  h3 { margin: 0; padding: 0 12px; overflow: hidden; text-overflow: ellipsis; font-size: 13px; font-weight: 600; line-height: 34px; white-space: nowrap; color: var(--ink-hi); }
  p { margin: 0; padding: 6px 12px; color: var(--ink-3); }
  .flat { padding: 4px 0; }
  .icon { display: grid; place-items: center; width: 24px; height: 24px; flex: none; border-radius: 2px; }
  .icon:hover { background: var(--hover-2); }
  .row { display: flex; align-items: center; gap: 8px; width: 100%; height: 36px; padding: 0 12px; text-align: left; }
  .row span { font: 12px/19px var(--mono); }
  .row:hover { background: var(--hover); }
  .row.on { position: relative; width: calc(100% + 13px); margin-right: -13px; padding-right: 25px; background: var(--sel); color: var(--ink-hi); box-shadow: 0 -3px var(--panel), 0 3px var(--panel); }
  .row span, .what b { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .row small { flex: none; margin-left: auto; font-size: 12px; color: var(--ink-3); font-variant-numeric: tabular-nums; }
  .row img, .big { background: repeating-conic-gradient(var(--over) 0 25%, var(--well) 0 50%) 0 0 / 12px 12px; }
  .row img { width: 28px; height: 28px; flex: none; border-radius: 2px; object-fit: contain; }
  .folder { container-type: inline-size; }
  @container (max-width: 200px) { .row small { position: absolute; clip-path: inset(50%); } } /* the name needs the room */
  .use { height: 24px; padding: 0 4px; }
  .use i { flex: none; font-size: 16px; }
  section { margin: 0 12px 8px; padding-bottom: 8px; }
  section h3 { padding: 0; }
  .big { position: relative; display: grid; place-items: center; height: 150px; padding: 8px; border-radius: 2px; }
  .big img { max-width: 100%; max-height: 134px; min-width: 0; object-fit: contain; }
  .big .icon { position: absolute; top: 4px; right: 4px; background: var(--over); }
  .big .icon:hover { background: var(--hover-2); border-color: var(--ink-hi); }
  .what { display: flex; gap: 8px; padding: 6px 0; }
  .what b { flex: 1; color: var(--ink-hi); font-weight: 600; }
  .what span { flex: none; color: var(--ink-3); font-variant-numeric: tabular-nums; }
  .do { display: flex; align-items: center; gap: 4px; }
  .plain { height: 28px; padding: 0 13px; border: 1px solid var(--edge); border-radius: 2px; }
  .plain:hover { background: var(--hover-2); border-color: var(--ink-hi); }
  .do .icon { margin-left: auto; }
  .filter { width: calc(100% - 24px); height: 28px; margin: 0 12px 4px; padding: 0 10px; border: 1px solid var(--edge); border-radius: 2px; outline: 0; background: var(--field); color: var(--ink); font: inherit; user-select: text; }
  .filter:focus { border-color: var(--ink-hi); }
  .over { outline: 2px dashed var(--ink-hi); outline-offset: -2px; background: var(--raised); }
</style>
