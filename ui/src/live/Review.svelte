<script lang="ts">
  import { fileIcon } from "./icons.ts";
  import type { Snippet } from "svelte";
  // The changes of a thread that wait for the person: keep or reject each place, each file, or all.
  import { getContext, tick } from "svelte";
  import type { Agents, Review } from "./agents.svelte.ts";
  import { isDesign } from "./draw.svelte.ts";
  import { tabRow } from "./tabs.ts";
  import DiffLines from "./DiffLines.svelte";

  let { height, edge, agents, onclose, onerror, onnote }: {
    height: number; edge: Snippet; agents: Agents; onclose: () => void; onerror: (e: unknown) => void; onnote: (s: string) => void } = $props();

  const openFile = getContext<(path: string, line?: number) => void>("file");
  let list = $state.raw<Review[]>([]);
  let path = $state("");
  let loaded = $state(false);
  let turn = 0;
  const shown = $derived(list.find((f) => f.path === path) ?? list[0]);
  const short = (p: string) => p.slice(p.lastIndexOf("/") + 1);

  /** The line where the change itself begins, after the lines shown before it. */
  const line = (h: Review["hunks"][number]) => h.newLine + Math.max(0, h.lines.findIndex((l) => l.op.trim()));

  /** The layers of a design that a change is about, by their names. */
  function layers(h: Review["hunks"][number]) {
    const names = h.lines.filter((l) => l.op.trim()).map((l) => l.text.match(/data-(?:name|board)="([^"]+)"/)?.[1] ?? l.text.match(/>([^<>]*\S[^<>]*)</)?.[1].trim());
    return [...new Set(names.filter((n) => !!n))].slice(0, 3).map((n) => `“${n!.slice(0, 40)}”`).join(", ");
  }

  async function load() {
    const n = ++turn;
    try {
      const r = await agents.review();
      if (n === turn) [list, loaded] = [r, true];
    } catch (e) {
      onerror(e);
    }
  }
  $effect(() => {
    void agents.thread?.files;
    void agents.open;
    load();
  });

  async function act(what: string, p: string) {
    try {
      const r = await agents.act(what, { path: p });
      if (r.left?.length) onnote(`${r.left.join(", ")} changed since the agent was done, so weft left it alone. Reject its changes one by one instead.`);
      await load();
    } catch (e) {
      onerror(e);
    }
  }
  async function hunk(at: number, keep: boolean) {
    try {
      list = await agents.hunk(shown.path, shown.rev, at, keep);
    } catch (e) {
      onerror(e);
      load();
    }
  }
  let body: HTMLElement | undefined = $state();
  /** The next or previous change, also in the next file. */
  async function step(by: number) {
    if (!shown) return;
    let all = [...(body?.querySelectorAll<HTMLElement>(".hunk") ?? [])];
    const at = all.findIndex((h) => h.contains(document.activeElement));
    let to = at < 0 ? (by > 0 ? 0 : -1) : at + by;
    if (!all[to]) {
      path = list[(list.indexOf(shown) + by + list.length) % list.length].path;
      await tick();
      all = [...(body?.querySelectorAll<HTMLElement>(".hunk") ?? [])];
      to = by > 0 ? 0 : all.length - 1;
    }
    all[to]?.focus();
    all[to]?.scrollIntoView({ block: "nearest" });
  }
</script>

<svelte:window onkeydown={(e) => { if (e.key === "F7") { e.preventDefault(); step(e.shiftKey ? -1 : 1); } }} />

<section aria-label="Review changes" style:height="{height}px">
  {@render edge()}
  <div class="tabs">
    <div class="files" use:tabRow={shown?.path}>
      {#each list as f (f.path)}<button class="tab" class:on={f === shown} aria-pressed={f === shown} title={f.path} onclick={() => (path = f.path)}><i aria-hidden="true" class="codicon codicon-{fileIcon(f.path)}"></i>{short(f.path)}<small class={f.kind}>{f.kind === "added" ? "A" : f.kind === "deleted" ? "D" : "M"}</small></button>{/each}
    </div>
    <button class="icon" aria-label="Close the review" title="Close" onclick={onclose}><i aria-hidden="true" class="codicon codicon-close"></i></button>
  </div>
  {#if shown}
    <div class="bar"><button class="path" title="Open the file" disabled={shown.kind === "deleted"} onclick={() => openFile(shown.path, shown.hunks?.length && !isDesign(shown.path) ? line(shown.hunks[0]) : 0)}>{shown.path.split("/").join(" › ")}</button>
      <button disabled={agents.busy} onclick={() => act("reject", shown.path)}>Reject file</button><button class="go" disabled={agents.busy} onclick={() => act("keep", shown.path)}>Keep file</button></div>
    <div class="body" bind:this={body}>
      {#if shown.binary}<p>This is not text, so its changes can't be shown. Keep or reject the whole file.</p>{/if}
      {#each shown.hunks ?? [] as h, i (shown.rev + i)}
        <div class="hunk" tabindex="-1" role="group" aria-label="Change at line {line(h)}">
          <div class="which"><span title="F7: next change, Shift+F7: the one before">{#if isDesign(shown.path) && layers(h)}<b>{layers(h)}</b> · line {line(h)}{:else}Line {line(h)}{/if}{#if h.yours}<em title="You changed this place too. Reject takes back both.">and your own change</em>{/if}</span><button disabled={agents.busy} aria-label="Reject the change at line {line(h)}{h.yours ? ', with your own' : ''}" onclick={() => hunk(i, false)}>{h.yours ? "Reject both" : "Reject"}</button><button disabled={agents.busy} aria-label="Keep the change at line {line(h)}" onclick={() => hunk(i, true)}>Keep</button></div>
          <DiffLines hunk={h} numbers wrap={isDesign(shown.path)} />
        </div>
      {/each}
    </div>
  {:else if loaded}<p>Nothing waits for you. Every change was kept or taken back.</p>{/if}
</section>

<style>
  section { position: relative; display: flex; flex-direction: column; flex: none; background: var(--bg); border-top: 1px solid var(--line); }
  .tabs { display: flex; align-items: center; height: 35px; flex: none; background: var(--panel); border-bottom: 1px solid var(--line); padding-right: 8px; }
  .files { display: flex; flex: 1; min-width: 0; height: 100%; overflow-x: auto; scrollbar-width: none; }
  .tab { display: flex; align-items: center; gap: 6px; flex: none; padding: 0 12px; border-right: 1px solid var(--line); color: var(--ink-3); }
  .which em { margin-left: 4px; font-style: normal; color: #e2c08d; }
  .tab.on { background: var(--bg); color: var(--ink-hi); box-shadow: inset 0 1px var(--blue); }
  small { font-size: 12px; color: #e2c08d; }
  small.added { color: #73c991; }
  small.deleted { color: #ff7b72; }
  .icon { display: grid; place-items: center; width: 22px; height: 22px; flex: none; border-radius: 5px; }
  .icon:hover { background: rgb(90 93 94 / 31%); }
  .bar { display: flex; align-items: center; gap: 6px; flex: none; height: 32px; padding: 0 8px 0 16px; }
  .path { flex: 1; text-align: left; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-3); }
  .bar button, .which button { min-height: 24px; padding: 0 8px; border-radius: 2px; }
  .bar button:hover:enabled:not(.go), .which button:hover:enabled { background: rgb(90 93 94 / 31%); }
  button:disabled { opacity: 0.5; cursor: default; }
  .go { background: var(--blue); color: #fff; }
  .go:hover:enabled { background: var(--blue-hover); }
  .body { flex: 1; min-height: 0; overflow: auto; padding-bottom: 12px; }
  .hunk { border-top: 1px solid var(--line); outline: 0; }
  .hunk:focus .which { box-shadow: inset 2px 0 var(--focus); }
  .which { display: flex; align-items: center; gap: 4px; padding: 3px 8px 3px 16px; background: var(--panel); color: var(--ink-3); font-size: 12px; }
  .which span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .which b { font-weight: 400; color: var(--ink-hi); }
  .which button { color: var(--ink); }
  p { margin: 0; padding: 16px; color: var(--ink-3); }
</style>
