<script lang="ts">
  // weft stopped while it changed several files. The person decides what becomes of them.
  import { words, type Cut } from "./history.ts";

  let { cut, onsettle }: { cut: Cut; onsettle: (finish: boolean) => Promise<void> } = $props();
  let busy = $state(false);
  const all = $derived(cut.done.length + cut.open.length + cut.other.length);
  const act = async (finish: boolean) => { busy = true; await onsettle(finish); busy = false; };
</script>

<div class="cut" role="alert">
  <i aria-hidden="true" class="codicon codicon-warning"></i>
  <span><b>weft was stopped in the middle of a change: {words({ ...cut, files: all }).toLowerCase()}.</b>
    {cut.done.length} {cut.done.length === 1 ? "is" : "are"} changed, {cut.open.length} {cut.open.length === 1 ? "is" : "are"} not.{#if cut.other.length} Something else is in {cut.other.join(", ")}.{/if} Nothing is lost: every version is in the history.</span>
  <button disabled={busy} onclick={() => act(false)}>Take it back</button><button class="go" disabled={busy} onclick={() => act(true)}>Finish it</button>
</div>

<style>
  .cut { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; flex: none; padding: 7px 12px; border-bottom: 1px solid var(--line); background: #3a2d14; color: var(--ink-hi); }
  i { color: #e2c08d; }
  span { flex: 1; min-width: 240px; }
  b { font-weight: 600; }
  button { min-height: 24px; padding: 0 10px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); }
  button:hover { background: var(--line-2); }
  .go { background: var(--blue); border-color: var(--blue); color: #fff; }
  .go:hover { background: var(--blue-hover); }
</style>
