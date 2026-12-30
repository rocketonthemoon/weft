<script lang="ts">
  // The changes of a thread that wait for the person: keep or reject each place, each file, or all.
  import { getContext, tick } from "svelte";
  import type { Agents, Review } from "./agents.svelte.ts";
  import { isDesign } from "./draw.svelte.ts";
  import { tabRow } from "./tabs.ts";
  import State from "./State.svelte";
  import DiffLines from "./DiffLines.svelte";

  let { agents, onerror, onnote, ondone }: {
    agents: Agents; onerror: (e: unknown) => void; onnote: (s: string) => void; ondone: () => void } = $props();

  const openFile = getContext<(path: string, line?: number) => void>("file");
  let list = $state.raw<Review[]>([]);
  let path = $state("");
  let loaded = $state(false);
  let pending = $state("");
  let turn = 0;
  let seen = "";
  const shown = $derived(list.find((f) => f.path === path) ?? list[0]);
  const short = (p: string) => p.slice(p.lastIndexOf("/") + 1);

  /** The line where the change itself begins, after the lines shown before it. */
  const line = (h: Review["hunks"][number]) => h.newLine + Math.max(0, h.lines.findIndex((l) => l.op.trim()));

  /** The layers of a design that a change is about, by their names. */
  function layers(h: Review["hunks"][number]) {
    const names = h.lines.filter((l) => l.op.trim()).map((l) => l.text.match(/data-(?:name|board)="([^"]+)"/)?.[1] ?? l.text.match(/>([^<>]*\S[^<>]*)</)?.[1].trim());
    return [...new Set(names.filter((n) => !!n))].slice(0, 3).map((n) => `“${n!.slice(0, 40)}”`).join(", ");
  }

  async function load(thread = agents.open) {
    const n = ++turn;
    try {
      const r = await agents.review();
      if (n === turn && thread === agents.open) [list, loaded] = [r, true];
    } catch (e) {
      if (n === turn && thread === agents.open) onerror(e);
    }
  }
  $effect(() => {
    void agents.look;
    const thread = agents.open;
    if (thread !== seen) {
      seen = thread;
      list = [];
      path = "";
      loaded = false;
    }
    load(thread);
  });

  async function act(what: string, p: string) {
    const thread = agents.open;
    if (!thread || pending === thread) return;
    pending = thread;
    try {
      const r = await agents.act(what, { path: p });
      if (thread !== agents.open) return;
      if (r.left?.length) onnote(`${r.left.join(", ")} changed since the agent was done, so weft left it alone. Reject its changes one by one instead.`);
      await load(thread);
      if (thread === agents.open && loaded && !list.length) ondone();
    } catch (e) {
      if (thread === agents.open) onerror(e);
    } finally {
      if (pending === thread) pending = "";
    }
  }
  async function hunk(at: number, keep: boolean) {
    const thread = agents.open;
    const f = shown;
    if (!thread || !f || pending === thread) return;
    pending = thread;
    try {
      const next = await agents.hunk(f.path, f.rev, at, keep);
      if (thread !== agents.open) return;
      list = next;
      if (!list.length) ondone();
    } catch (e) {
      if (thread !== agents.open) return;
      onerror(e);
      load(thread);
    } finally {
      if (pending === thread) pending = "";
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

<svelte:window onkeydown={(e) => {
  if (e.key !== "F7") return;
  if (document.querySelector("dialog[open]")) return;
  const target = e.target instanceof Element ? e.target : null;
  if (target?.closest("input, textarea, select, .term, .monaco-editor")) return;
  e.preventDefault();
  step(e.shiftKey ? -1 : 1);
}} />

<section aria-label="Review changes">
  <div class="files" use:tabRow={shown?.path}>
    {#each list as f (f.path)}<button class="tab" class:on={f === shown} aria-pressed={f === shown} title="{f.path}: {f.kind}" onclick={() => (path = f.path)}><span class={f.kind}>{short(f.path)}</span>{#if f.plus}<span class="plus">+{f.plus}</span>{/if}{#if f.minus}<span class="minus">−{f.minus}</span>{/if}</button>{/each}
  </div>
  {#if shown}
    <div class="bar"><State is="review" /><button class="path" title={shown.path} disabled={shown.kind === "deleted"} onclick={() => openFile(shown.path, shown.hunks?.length && !isDesign(shown.path) ? line(shown.hunks[0]) : 0)}>{#if shown.path.includes("/")}<span class="d">{shown.path.split("/").slice(0, -1).join(" / ") + " / "}</span>{/if}{short(shown.path)}</button><span class="g"></span>
      {#if agents.busy}<span class="wait-note">Agent working · Reject waits until done</span>{/if}
      <button class="plain" disabled={agents.busy || pending === agents.open} title={agents.busy ? "You can when the agent is done" : "Undo the changes to this file"} onclick={() => act("reject", shown.path)}>Reject file</button><button class="go" disabled={pending === agents.open} title={agents.busy ? "Keep edits written to this file so far while the agent continues" : "This file stays as it is now"} onclick={() => act("keep", shown.path)}>Keep file</button></div>
    <div class="body" bind:this={body}>
      {#if shown.binary}<p>This is not text, so its changes can't be shown. Keep or reject the whole file.</p>{/if}
      {#each shown.hunks ?? [] as h, i (shown.rev + i)}
        <div class="hunk" tabindex="-1" role="group" aria-label="Change at line {line(h)}">
          <div class="which"><b title="F7: next change, Shift+F7: the one before">Line {line(h)}</b>{#if isDesign(shown.path) && layers(h)}<span>{layers(h)}</span>{/if}{#if h.yours}<em title="Reject takes back both.">You changed this place too</em>{/if}<span class="g"></span><button class="plain quiet" disabled={agents.busy || pending === agents.open} title={agents.busy ? "You can when the agent is done" : ""} aria-label="Reject the change at line {line(h)}{h.yours ? ', with your own' : ''}" onclick={() => hunk(i, false)}>{h.yours ? "Reject both" : "Reject"}</button><button class="plain" disabled={agents.busy || pending === agents.open} title={agents.busy ? "You can when the agent is done" : ""} aria-label="Keep the change at line {line(h)}" onclick={() => hunk(i, true)}>Keep</button></div>
          <DiffLines hunk={h} numbers path={shown.path} wrap={isDesign(shown.path)} />
        </div>
      {/each}
    </div>
  {:else if loaded}<p>Nothing waits for you. Every change was kept or rejected.</p>{/if}
</section>

<style>
  section { position: absolute; inset: 0; display: flex; flex-direction: column; background: var(--bg); }
  .files { display: flex; flex: none; gap: 2px; height: 38px; padding: 10px 16px 0; overflow-x: auto; scrollbar-width: none; }
  .tab { display: flex; align-items: center; gap: 10px; flex: none; height: 28px; padding: 0 12px; font: 12px/19px var(--mono); }
  .tab:hover { color: var(--ink-hi); }
  .tab.on { background: var(--over); color: var(--ink-hi); }
  .deleted { text-decoration: line-through; }
  .plus { color: var(--lichen); }
  .minus { color: var(--madder); }
  .bar { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 10px; flex: none; min-height: 52px; padding: 8px 16px 8px 30px; }
  .path { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: 12px/19px var(--mono); color: var(--ink-hi); }
  .path:hover:enabled { text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .d { color: var(--ink-3); }
  .g { flex: 1; }
  .wait-note { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; font-size: 12px; color: var(--ink-3); white-space: nowrap; }
  .plain, .go { flex: none; height: 28px; padding: 0 13px; border: 1px solid var(--edge); border-radius: 2px; }
  .plain.quiet { border-color: transparent; }
  .plain:hover:enabled { background: var(--hover-2); color: var(--ink-hi); }
  button:disabled { border-color: var(--edge-off); color: var(--off); cursor: default; }
  .path:disabled { color: var(--ink-hi); }
  .go { border-color: var(--blue); background: var(--blue); color: var(--on); font-weight: 600; }
  .go:hover:enabled { background: var(--blue-hover); }
  .go:disabled { opacity: 1; border-color: transparent; background: var(--over); color: var(--off); cursor: default; }
  .body { flex: 1; min-height: 0; overflow: auto; padding: 6px 16px 16px; }
  .hunk { margin-bottom: 14px; outline: 0; }
  .hunk:focus-visible .which b { text-decoration: underline; text-decoration-thickness: 2px; text-underline-offset: 3px; }
  .which { display: flex; align-items: center; gap: 8px; height: 34px; padding-left: 14px; }
  .which b { flex: none; white-space: nowrap; font-weight: 600; color: var(--ink-hi); }
  .which span:not(.g), .which em { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-style: normal; color: var(--ink-3); }
  p { margin: 0; padding: 16px; color: var(--ink-3); }
</style>
