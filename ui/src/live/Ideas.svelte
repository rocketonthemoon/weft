<script lang="ts">
  // A design that an agent hands over: a picture of each artboard, as it is saved now. One click shows it on the canvas, another has it built.
  import State from "./State.svelte";
  import { call, shell } from "./api.ts";
  import { artboards } from "./draw.svelte.ts";

  let { path, project, fresh, busy = false, large = false, onopen, onbuild }: {
    path: string; project: number; fresh?: unknown /* changes when files may have changed */; busy?: boolean; large?: boolean;
    onopen: (path: string, board?: string) => void; onbuild: (path: string, board: string) => void;
  } = $props();

  const most = 12;
  let boards = $state.raw<{ name: string; picture: string }[] | null>(null);
  let more = $state(0);
  let problem = $state("");
  let was = "";
  let turn = 0;
  $effect(() => { void fresh; look(path, project, ++turn).catch((e) => { if (!boards) problem = e instanceof Error ? e.message : String(e); }); });
  $effect(() => () => { turn++; });
  async function look(path: string, project: number, mine: number) {
    const f = await call<{ text: string; no?: string }>("POST", `/live/file?project=${project}`, { path });
    if (mine !== turn) return;
    if (f.no) { boards = null; was = ""; return void (problem = /does not exist/i.test(f.no) ? "This design was deleted." : f.no); }
    const now = `${path}\n${f.text}`;
    if (now === was) return;
    const all = await artboards(f.text, path, project);
    if (mine !== turn) return;
    problem = all.length ? "" : "Nothing is drawn in it yet.";
    more = Math.max(0, all.length - most);
    const had = new Map(boards?.map((b) => [b.name, b.picture]));
    boards = all.slice(0, most).map((b) => ({ name: b.path, picture: had.get(b.path) ?? "" }));
    for (const b of all.slice(0, most)) {
      const picture = (await shell?.draw(b.html, b.path, 1)) ?? "";
      if (mine !== turn) return;
      boards = boards!.map((x) => (x.name === b.path ? { ...x, picture } : x));
    }
    was = now;
  }
</script>

<div class="ideas" class:large role="group" aria-label="Design {path}">
  {#if problem}<p>{problem}</p>{/if}
  {#each boards ?? [] as b (b.name)}
    <figure>
      <button class="picture" aria-label="Show {b.name} on the canvas" title="Show it on the canvas" onclick={() => onopen(path, b.name)}>{#if b.picture}<img src="data:image/png;base64,{b.picture}" alt={b.name} />{:else}<State is="working" />{/if}</button>
      <figcaption><span title={b.name}>{b.name}</span><button class="build" aria-label="Build {b.name}" disabled={busy} title={busy ? "Wait until the agent is done" : "Your agent builds it into the app"} onclick={() => onbuild(path, b.name)}>Build this</button></figcaption>
    </figure>
  {/each}
  {#if more}<p>And {more} more.</p>{/if}
  {#if boards?.length}<button class="all" onclick={() => onopen(path)}>Open on the canvas</button>{/if}
</div>

<style>
  .ideas { display: grid; gap: 14px; min-width: 0; }
  .large { grid-template-columns: repeat(auto-fill, minmax(min(100%, 420px), 1fr)); gap: 24px; }
  figure { display: grid; gap: 7px; min-width: 0; margin: 0; }
  .picture { display: grid; place-items: center; min-height: 72px; max-height: 320px; overflow: hidden; border: 1px solid var(--line-2); border-radius: 2px; background: var(--well); }
  .large .picture { max-height: 520px; }
  .picture:hover { border-color: var(--ink-hi); }
  img { display: block; width: 100%; height: 100%; object-fit: contain; }
  figcaption { display: flex; align-items: center; justify-content: space-between; gap: 10px; min-width: 0; }
  figcaption span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-hi); font-weight: 600; }
  .build { flex: none; height: 26px; padding: 0 10px; border: 1px solid var(--edge); border-radius: 2px; color: var(--ink); }
  .build:hover:enabled { border-color: var(--ink-hi); background: var(--hover-2); color: var(--ink-hi); }
  .build:disabled { border-color: var(--edge-off); color: var(--off); cursor: default; }
  .all { justify-self: start; color: var(--ink-2); text-decoration: underline; text-underline-offset: 3px; }
  .all:hover { color: var(--ink-hi); }
  .large p, .large .all { grid-column: 1 / -1; }
  p { margin: 0; color: var(--ink-3); }
</style>
