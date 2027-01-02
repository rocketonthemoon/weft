<script lang="ts">
  // What an agent hands over: pictures as they are, a film or another file as a card.
  import Linked from "./Linked.svelte";
  import { about, caption, fileOf, kindOf, named, seems, type About, type View } from "./given.ts";
  import type { Tool } from "./agentTypes.ts";

  let { tool, at, act, onview, onopen }: {
    tool: Pick<Tool, "files" | "input">;
    /** Where weft gives the file with this number. */
    at: (i: number) => string;
    /** What else one can do with a file. */
    act?: { icon: string; label: string; run: (v: View) => unknown };
    onview: (v: View, pressed: HTMLElement) => void;
    /** A file that is no picture and no film. */
    onopen: (path: string, url: string, a: About) => void;
  } = $props();

  type One = { path: string; url: string; a?: About; no?: string };
  const list = $derived((tool.files ?? []).map((f, i): One => ({ path: f.path, url: at(i) })));
  let known = $state.raw<Record<string, { a?: About; no?: string }>>({});
  let tries = $state(0); // what could not be had is asked for again when the connection is back
  let missed = false;
  $effect(() => {
    const again = () => { if (missed) { missed = false; known = {}; tries++; } };
    window.addEventListener("weft-back", again);
    return () => window.removeEventListener("weft-back", again);
  });
  $effect(() => {
    void tries;
    let over = false;
    for (const { url } of list) about(url).then((a) => over || (known = { ...known, [url]: { a } }), (e) => { missed = true; if (!over) known = { ...known, [url]: { no: e.message } }; });
    return () => (over = true);
  });
  const all = $derived(list.map((f) => ({ ...f, ...known[f.url] })));
  const type = (f: One) => (f.a ? f.a.type ?? "" : seems(f.path));
  const pictures = $derived(all.filter((f) => !f.no && type(f).startsWith("image/")));
  const rest = $derived(all.filter((f) => !pictures.includes(f)));
  const says = $derived(caption(tool));
  const view = (f: One): View => ({ url: f.url, name: named(f.path), type: type(f), save: `${f.url}&download=1`, file: fileOf(f.path), path: f.path });

  function open(f: One, e: MouseEvent) {
    if (type(f)) onview(view(f), e.currentTarget as HTMLElement);
    else if (f.a) onopen(f.path, f.url, f.a);
  }
  let busy = $state("");
  async function more(f: One) {
    busy = f.url;
    try { await act!.run(view(f)); } finally { busy = ""; }
  }
</script>

<div class="given">
  {#if says}<p><Linked text={says} /></p>{/if}
  {#if pictures.length}
    <div class="pictures" class:many={pictures.length > 1}>
      {#each pictures as f (f.url)}
        <button class="file picture" type="button" aria-label="Open {named(f.path)}" title={f.path} onclick={(e) => open(f, e)}>
          {#if f.a}<img class="thumb" src={f.url} alt={named(f.path)} onerror={() => { missed = true; known = { ...known, [f.url]: { no: "It could not be shown." } }; }} />{/if}
        </button>
      {/each}
    </div>
  {/if}
  {#each rest as f (f.url)}
    {@const film = type(f).startsWith("video/")}
    <div class="file card" class:no={!!f.no}>
      <span class="thumb">
        {#if film && f.a}<!-- svelte-ignore a11y_media_has_caption -->{#key tries}<video src="{f.url}#t=0.1" onerror={() => (missed = true)} preload="metadata" muted playsinline tabindex="-1" aria-hidden="true"></video>{/key}<i aria-hidden="true" class="codicon codicon-play"></i>
        {:else}<i aria-hidden="true" class="codicon codicon-{film ? 'play' : seems(f.path) ? 'file-media' : 'file-text'}"></i>{/if}
      </span>
      <span class="words"><span class="name">{named(f.path)}</span><small>{f.no ?? kindOf(f.path, f.a?.size)}</small></span>
      <button class="all" type="button" disabled={!f.a} aria-label="Open {named(f.path)}" title={f.path} onclick={(e) => open(f, e)}></button>
      {#if act && f.a}<button class="act" type="button" aria-label="{act.label}: {named(f.path)}" title={act.label} disabled={busy === f.url} onclick={() => more(f)}><i aria-hidden="true" class="codicon codicon-{busy === f.url ? 'loading codicon-modifier-spin' : act.icon}"></i></button>{/if}
    </div>
  {/each}
</div>

<style>
  .given { display: flex; flex-direction: column; gap: 8px; min-width: 0; }
  p { margin: 0; color: var(--ink); overflow-wrap: anywhere; }
  .pictures { display: flex; flex-wrap: wrap; gap: 8px; }
  .picture { display: block; flex: none; width: 240px; max-width: 100%; aspect-ratio: 4 / 3; padding: 0; overflow: hidden; background: var(--well); border: 1px solid var(--line-2); border-radius: 2px; cursor: zoom-in; }
  .many .picture { width: 132px; aspect-ratio: 1; }
  .picture img { display: block; width: 100%; height: 100%; object-fit: cover; object-position: top; }
  .card { position: relative; display: flex; align-items: center; gap: 12px; box-sizing: border-box; width: 100%; max-width: 480px; min-height: 64px; padding: 7px 4px 7px 7px; border: 1px solid var(--line-2); border-radius: 2px; }
  .card .thumb { position: relative; display: grid; place-items: center; flex: none; width: 48px; height: 48px; overflow: hidden; background: var(--well); border-radius: 2px; color: var(--ink-hi); }
  .thumb video { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; pointer-events: none; }
  .thumb video + i { position: relative; display: grid; place-items: center; width: 24px; height: 24px; background: color-mix(in srgb, var(--well) 78%, transparent); border-radius: 2px; }
  .words { display: flex; flex-direction: column; flex: 1; min-width: 0; line-height: 20px; }
  .name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-hi); }
  small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 12px; line-height: 18px; color: var(--ink-3); font-variant-numeric: tabular-nums; }
  .no .name, .no .thumb { color: var(--ink-3); }
  .all { position: absolute; inset: 0; padding: 0; background: none; border: 0; cursor: pointer; }
  .all:disabled { cursor: default; }
  .act { position: relative; z-index: 1; display: grid; place-items: center; flex: none; width: 44px; height: 44px; padding: 0; background: none; border: 0; border-radius: 2px; color: var(--ink-2); cursor: pointer; }
  @media (hover: hover) and (pointer: fine) {
    .picture:hover, .card:has(.all:enabled:hover) { border-color: var(--edge-3); }
    .act:hover:enabled { background: var(--hover-2); color: var(--ink-hi); }
  }
</style>
