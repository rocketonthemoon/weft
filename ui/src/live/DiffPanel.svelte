<script lang="ts">
  // What is different: in the files now, or in one commit.
  import { untrack } from "svelte";
  import DiffLines from "./DiffLines.svelte";
  import { ago, letter, meaning, type Change, type File, type Git, type Shown } from "./git.svelte.ts";

  let { git, shown = $bindable(), onopen, onclose, onerror }: { git: Git; shown: Shown; onopen: (path: string, line: number) => void; onclose: () => void; onerror: (e: unknown) => void } = $props();

  let height = $state(Math.round(innerHeight * 0.4));
  let ofCommit = $state.raw<File[]>([]);
  let diff = $state.raw<Change | null>(null);
  let turn = 0;
  const list = $derived<{ f: File; staged: boolean }[]>(shown.commit ? ofCommit.map((f) => ({ f, staged: false })) : [...(git.now?.staged ?? []).map((f) => ({ f, staged: true })), ...(git.now?.changes ?? []).map((f) => ({ f, staged: false }))]);
  const here = $derived(list.find((x) => x.f.path === shown.path && x.staged === shown.staged) ?? (shown.commit ? list[0] : undefined));
  const base = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const line = (h: Change["hunks"][number]) => h.newLine + Math.max(0, h.lines.findIndex((l) => l.op !== " "));

  $effect(() => {
    const id = shown.commit?.id;
    untrack(() => (ofCommit = []));
    if (id) git.ask<File[]>("/files", { commit: id }).then((l) => { if (shown.commit?.id === id) ofCommit = l; }, onerror);
  });
  const key = $derived(here ? `${shown.commit?.id ?? ""} ${here.staged} ${here.f.path}` : "");
  let read = "";
  $effect(() => {
    if (!shown.commit) void git.tick;
    const at = key;
    if (!at) return void (diff = null);
    untrack(() => {
      if (shown.commit && at === read) return;
      const n = ++turn;
      if (at !== read) diff = null;
      read = at;
      git.ask<Change>("/diff", { ...here!.f, staged: here!.staged, commit: shown.commit?.id ?? "" }).then((d) => {
        if (n === turn && JSON.stringify(d) !== JSON.stringify(diff)) diff = d;
      }, (e) => { if (n === turn) onerror(e); });
    });
  });

  function drag(e: PointerEvent) {
    const grip = e.currentTarget as HTMLElement;
    grip.setPointerCapture(e.pointerId);
    const from = { y: e.clientY, height };
    const move = (m: PointerEvent) => (height = Math.min(innerHeight - 200, Math.max(120, from.height + from.y - m.clientY)));
    grip.addEventListener("pointermove", move);
    grip.addEventListener("lostpointercapture", () => grip.removeEventListener("pointermove", move), { once: true });
  }
</script>

<section aria-label="Changes" style:height="{height}px">
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="grip" onpointerdown={drag}></div>
  <div class="tabs">
    <div class="files">
      {#each list.slice(0, 200) as x (`${x.staged} ${x.f.path}`)}<button class="tab" class:on={x === here} aria-pressed={x === here} title={x.f.path} onclick={() => (shown = { ...shown, path: x.f.path, staged: x.staged })}><i aria-hidden="true" class="codicon codicon-file-code"></i>{base(x.f.path)}<small class={x.f.kind} title={meaning[x.f.kind]}>{letter[x.f.kind]}</small>{#if x.staged}<em>staged</em>{/if}</button>{/each}
    </div>
    <button class="icon" aria-label="Close the changes" title="Close" onclick={onclose}><i aria-hidden="true" class="codicon codicon-close"></i></button>
  </div>
  {#if shown.commit}<div class="bar"><b>{shown.commit.title}</b><span>{shown.commit.who}, {ago(shown.commit.when)}</span></div>{/if}
  {#if here}
    <div class="bar"><span class="path">{#if here.f.from}{here.f.from} → {/if}{here.f.path.split("/").join(" › ")}</span>{#if diff}<span class="plus">+{diff.plus}</span><span class="minus">-{diff.minus}</span>{/if}
      {#if here.f.kind !== "deleted"}<button onclick={() => onopen(here.f.path, diff?.hunks[0] ? line(diff.hunks[0]) : 0)}>Open the file</button>{/if}</div>
    <div class="body">
      {#if diff?.binary}<p>This is not text, so weft can't show what changed in it.</p>
      {:else if diff && !diff.hunks.length}<p>{here.f.kind === "renamed" ? "Only the name changed." : "The text is the same."}</p>{/if}
      {#each diff?.hunks ?? [] as h, i (i)}
        {#if i}<div class="gap"></div>{/if}
        <DiffLines hunk={h} numbers />
      {/each}
      {#if diff?.cut}<p>The rest is too long to show here.</p>{/if}
    </div>
  {:else if !shown.commit}<p>This file has no changes any more.</p>{/if}
</section>

<style>
  section { position: relative; display: flex; flex-direction: column; flex: none; background: var(--bg); border-top: 1px solid var(--line); }
  .grip { position: absolute; inset: -3px 0 auto; height: 6px; cursor: ns-resize; z-index: 1; }
  .tabs { display: flex; align-items: center; height: 35px; flex: none; background: var(--panel); border-bottom: 1px solid var(--line); padding-right: 8px; }
  .files { display: flex; flex: 1; min-width: 0; height: 100%; overflow-x: auto; }
  .tab { display: flex; align-items: center; gap: 6px; flex: none; padding: 0 12px; border-right: 1px solid var(--line); color: var(--ink-3); }
  .tab.on { background: var(--bg); color: var(--ink-hi); box-shadow: inset 0 1px var(--blue); }
  .tab i { font-size: 14px; color: #519aba; }
  small { font-size: 12px; color: #e2c08d; }
  small.added, small.new, .plus { color: #73c991; }
  small.deleted, .minus { color: #ff7b72; }
  em { font-size: 12px; font-style: normal; color: var(--ink-3); }
  .icon { display: grid; place-items: center; width: 22px; height: 22px; flex: none; border-radius: 5px; }
  .icon:hover, .bar button:hover { background: rgb(90 93 94 / 31%); }
  .bar { display: flex; align-items: center; gap: 8px; flex: none; min-height: 28px; padding: 0 8px 0 16px; color: var(--ink-3); }
  .bar b { font-weight: 600; color: var(--ink-hi); }
  .bar b, .path { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .path { flex: 1; min-width: 0; }
  .bar button { min-height: 22px; padding: 0 8px; border-radius: 2px; color: var(--ink); }
  .body { flex: 1; min-height: 0; overflow: auto; padding-bottom: 12px; }
  .gap { height: 8px; margin: 4px 0; background: var(--panel); border-block: 1px solid var(--line); }
  p { margin: 0; padding: 12px 16px; color: var(--ink-3); }
</style>
