<script lang="ts">
  // What a file held before. Every version that weft or an agent replaced is here, also without git.
  import DiffLines from "./DiffLines.svelte";
  import { ago } from "./git.svelte.ts";
  import { words, type Change, type Version } from "./history.ts";

  let { path, rev, post, onchanged, onerror, onnote }: {
    path: string; rev: string; post: <T>(what: string, body: object) => Promise<T>; onchanged: () => void; onerror: (e: unknown) => void; onnote: (s: string, brief?: boolean) => void } = $props();

  let list = $state.raw<Version[] | null>(null);
  let at = $state(0);
  let change = $state.raw<Change | null>(null);
  let busy = $state(false);
  let turn = 0;
  const here = $derived(list?.[at]);

  $effect(() => {
    void rev; // it was saved, or changed elsewhere
    const n = ++turn;
    post<Version[]>("history", { path }).then((l) => { if (n === turn) { if (l[0]?.op !== list?.[0]?.op) at = 0; list = l; } }, onerror);
  });
  $effect(() => {
    const v = here;
    if (!v || !list) return void (change = null);
    const before = list[at + 1]?.sum ?? "";
    post<Change>("history/change", { path, from: before, to: v.sum }).then((c) => { if (v === here) change = c; }, onerror);
  });

  // What is in the file now has the same start of its name.
  const now = (v: Version) => !!v.sum && !!rev && v.sum.startsWith(rev);

  async function act(what: () => Promise<void>) {
    busy = true;
    try { await what(); onchanged(); } catch (e) { onerror(e); } finally { busy = false; }
  }
  const bring = (v: Version) => act(async () => { await post("history/bring", { path, sum: v.sum }); onnote("The earlier version is back. The one that was there is in the history too.", true); });
  const undo = (v: Version) => act(async () => {
    const { left } = await post<{ left: string[] }>("history/undo", { id: v.op });
    onnote(left.length ? `${v.files - left.length} of ${v.files} files are back. These changed since, so weft left them alone: ${left.join(", ")}` : `All ${v.files} files are back as they were.`, !left.length);
  });
</script>

<div class="history">
  <div class="list" role="listbox" aria-label="Versions of {path}">
    {#each list ?? [] as v, i (`${v.op} ${v.what}`)}
      <button role="option" aria-selected={i === at} class:on={i === at} title={new Date(v.made).toLocaleString()} onclick={() => (at = i)}><span>{words(v)}</span><small>{now(v) ? "now" : ago(v.made / 1000)}</small></button>
    {:else}{#if list}<p>No versions yet. Each time you or an agent changes this file in weft, the earlier one is kept here.</p>{/if}{/each}
  </div>
  {#if here}
    <div class="shown">
      <div class="bar"><span>{here.what === "found" ? "How the file was before, from outside of weft" : here.sum ? "What this changed" : "The file was deleted"}</span>
        {#if change && !change.binary}<span class="plus">+{change.plus}</span><span class="minus">-{change.minus}</span>{/if}
        <i class="space"></i>
        {#if here.files > 1}<button disabled={busy} title="Every file that this changed goes back to how it was before" onclick={() => undo(here)}>Take it back in all {here.files} files</button>{/if}
        {#if here.sum && !now(here)}<button class="go" disabled={busy} onclick={() => bring(here)}>Bring this version back</button>{/if}</div>
      <div class="body">
        {#if change?.binary}<p>This is not text, so weft can't show what is different. It can still be brought back.</p>
        {:else if change && !change.hunks.length}<p>The text is the same.</p>{/if}
        {#each change?.hunks ?? [] as h, i (i)}{#if i}<div class="gap"></div>{/if}<DiffLines hunk={h} numbers />{/each}
      </div>
    </div>
  {/if}
</div>

<style>
  .history { display: flex; flex: 1; min-height: 0; background: var(--bg); }
  .list { flex: none; width: min(260px, 40%); overflow: auto; border-right: 1px solid var(--line); }
  .list button { display: flex; align-items: center; gap: 8px; width: 100%; min-height: 24px; padding: 0 12px 0 16px; text-align: left; }
  .list button:hover { background: var(--hover); }
  .list .on { background: var(--well); color: var(--ink-hi); }
  .list span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  small { flex: none; font-size: 12px; color: var(--ink-3); }
  .on small { color: var(--ink); }
  .shown { display: flex; flex: 1; flex-direction: column; min-width: 0; }
  .bar { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 8px; flex: none; min-height: 32px; padding: 3px 12px; color: var(--ink-3); }
  .space { flex: 1; }
  .bar button { min-height: 28px; padding: 0 12px; border: 1px solid var(--edge); border-radius: 2px; color: var(--ink-hi); }
  .bar button:hover { background: var(--hover-2); border-color: var(--ink-hi); }
  .bar .go { background: var(--blue); border-color: var(--blue); color: var(--on); font-weight: 600; }
  .bar .go:hover { background: var(--blue-hover); }
  .bar button:disabled { opacity: 0.5; }
  .plus { color: var(--lichen); }
  .minus { color: var(--madder); }
  .body { flex: 1; min-height: 0; overflow: auto; padding-bottom: 12px; }
  .gap { height: 8px; margin: 4px 0; background: var(--panel); border-block: 1px solid var(--line); }
  p { margin: 0; padding: 10px 16px; color: var(--ink-3); }
</style>
