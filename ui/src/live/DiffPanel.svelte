<script lang="ts">
  // What is different: in the files now, or in one commit.
  import { untrack } from "svelte";
  import DiffLines from "./DiffLines.svelte";
  import { isDesign } from "./draw.svelte.ts";
  import { tabRow } from "./tabs.ts";
  import { ago, letter, meaning, type Change, type File, type Git, type Shown } from "./git.svelte.ts";

  let { git, shown = $bindable(), onopen, onerror }: {
    git: Git; shown: Shown; onopen: (path: string, line: number) => void; onerror: (e: unknown) => void } = $props();

  let ofCommit = $state.raw<File[]>([]);
  let diff = $state.raw<Change | null>(null);
  let filesTurn = 0;
  let turn = 0;
  const list = $derived<{ f: File; staged: boolean }[]>(shown.commit ? ofCommit.map((f) => ({ f, staged: false })) : [...(git.now?.staged ?? []).map((f) => ({ f, staged: true })), ...(git.now?.changes ?? []).map((f) => ({ f, staged: false }))]);
  const here = $derived(list.find((x) => x.f.path === shown.path && x.staged === shown.staged) ?? (shown.commit ? list[0] : undefined));
  const base = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const line = (h: Change["hunks"][number]) => h.newLine + Math.max(0, h.lines.findIndex((l) => l.op !== " "));

  const commit = $derived(shown.commit?.id);
  $effect(() => {
    const id = commit;
    const n = ++filesTurn;
    untrack(() => (ofCommit = []));
    if (id) git.ask<File[]>("/files", { commit: id }).then((l) => { if (n === filesTurn && shown.commit?.id === id) ofCommit = l; }, (e) => { if (n === filesTurn && shown.commit?.id === id) onerror(e); });
  });
  const key = $derived(here ? `${shown.commit?.id ?? ""} ${here.staged} ${here.f.path}` : "");
  let read = "";
  $effect(() => {
    if (!shown.commit) void git.tick;
    const at = key;
    if (!at) {
      turn++;
      read = "";
      diff = null;
      return;
    }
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
</script>

<section aria-label="Changes">
  <div class="files" role="group" aria-label="Changed files" use:tabRow={here ? `${here.staged} ${here.f.path}` : ""}>
      {#each list.slice(0, 200) as x (`${x.staged} ${x.f.path}`)}<button class="tab" class:on={x === here} aria-pressed={x === here} title={x.f.path} onclick={() => (shown = { ...shown, path: x.f.path, staged: x.staged })}>{base(x.f.path)}<small class={x.f.kind} title={meaning[x.f.kind]}>{letter[x.f.kind]}</small>{#if x.staged}<em>staged</em>{/if}</button>{/each}
      {#if list.length > 200}<span class="more" title="Only the first 200 files are listed">+{list.length - 200} more</span>{/if}
  </div>
  {#if shown.commit}<div class="bar"><b title={shown.commit.title}>{shown.commit.title}</b><span class="who" title="{shown.commit.who}, {ago(shown.commit.when)}">{shown.commit.who}, {ago(shown.commit.when)}</span></div>{/if}
  {#if here}
    <div class="bar"><span class="path" title={here.f.from ? `${here.f.from} → ${here.f.path}` : here.f.path}>{#if here.f.from}{here.f.from} → {/if}{#if here.f.path.includes("/")}<span class="d">{here.f.path.split("/").slice(0, -1).join(" / ")} / </span>{/if}{base(here.f.path)}</span>{#if diff}<span class="plus">+{diff.plus}</span><span class="minus">−{diff.minus}</span>{/if}
      {#if here.f.kind !== "deleted"}<button onclick={() => onopen(here.f.path, diff?.hunks[0] ? line(diff.hunks[0]) : 0)}>Open the file</button>{/if}</div>
    <div class="body">
      {#if diff?.binary}<p>This is not text, so weft can't show what changed in it.</p>
      {:else if diff && !diff.hunks.length}<p>{here.f.kind === "renamed" ? "Only the name changed." : "The text is the same."}</p>{/if}
      {#each diff?.hunks ?? [] as h, i (i)}
        {#if i}<div class="gap"></div>{/if}
        <DiffLines hunk={h} numbers path={here.f.path} wrap={isDesign(here.f.path)} />
      {/each}
      {#if diff?.cut}<p>The rest is too long to show here.</p>{/if}
    </div>
  {:else if !shown.commit}<p>This file has no changes any more.</p>{/if}
</section>

<style>
  section { position: absolute; inset: 0; display: flex; flex-direction: column; background: var(--bg); }
  .files { display: flex; flex: none; height: 38px; padding: 10px 24px 0 16px; overflow-x: auto; scrollbar-width: none; mask-image: linear-gradient(to right, #000 calc(100% - 24px), transparent 100%); }
  .tab { display: flex; align-items: center; gap: 10px; flex: none; height: 28px; padding: 0 12px; font: 12px/19px var(--mono); }
  .tab.on { background: var(--over); color: var(--ink-hi); }
  .more { display: flex; align-items: center; flex: none; height: 28px; padding: 0 12px; font-size: 12px; color: var(--ink-3); white-space: nowrap; }
  small { font: inherit; color: var(--ink-3); }
  .d { color: var(--ink-3); }
  .plus, .minus { font: 12px/19px var(--mono); }
  small.added, small.new, .plus { color: var(--lichen); }
  small.deleted, .minus { color: var(--madder); }
  em { font-size: 12px; font-style: normal; color: var(--ink-3); }
  .bar button:hover { background: var(--hover-2); }
  .bar { display: flex; align-items: center; gap: 10px; flex: none; min-height: 40px; padding: 0 16px 0 30px; color: var(--ink-3); }
  .bar b { font-weight: 600; color: var(--ink-hi); }
  .bar b, .path { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .bar span:not(.path, .d, .who) { flex: none; white-space: nowrap; }
  .bar .who { flex: 0 1 auto; min-width: 0; max-width: 50%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .path { flex: 1; min-width: 0; font: 12px/19px var(--mono); color: var(--ink-hi); }
  .bar button { flex: none; height: 28px; padding: 0 13px; border: 1px solid var(--edge); border-radius: 2px; color: var(--ink); }
  .body { flex: 1; min-height: 0; overflow: auto; padding: 4px 16px 16px; }
  .gap { height: 14px; }
  p { margin: 0; padding: 12px 16px; color: var(--ink-3); }
</style>
