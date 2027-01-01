<script lang="ts">
  import { slide } from "./motion";
  import type { Snippet } from "svelte";
  import type { Running } from "./api.ts";
  import State from "./State.svelte";
  import { tabRow } from "./tabs.ts";
  import type { Terminals } from "./terminals.ts";

  let { height, edge, processes, terminals, chosen = $bindable(), busy = false, onrestart, onstop, onnew, onend, onuse, onclose }: {
    height: number; edge: Snippet;
    processes: Running[]; terminals: Terminals; chosen: string; busy?: boolean;
    onrestart: (id: string) => void; onstop: (id: string) => void; onnew?: () => void; onend: (id: string) => void; onuse: () => void; onclose: () => void;
  } = $props();

  const shown = $derived(processes.find((p) => p.id === chosen) ?? processes[0]);
  let listEl = $state<HTMLElement>();

  const says = (p: Running) =>
    p.status === "running" ? "Running" : p.status === "setup" ? "Installing" : p.status === "waiting" ? "Starting" : p.code > 0 || p.problem ? "Failed" : "Stopped";
  const failed = (p: Running) => says(p) === "Failed";
  const port = (p: Running) => p.address.replace(/^https?:\/\//, "");
  function tabKey(e: KeyboardEvent) {
    if (!processes.length) return;
    const at = Math.max(0, processes.findIndex((p) => p.id === shown?.id));
    let next = at;
    if (e.key === "ArrowRight") next = (at + 1) % processes.length;
    else if (e.key === "ArrowLeft") next = (at - 1 + processes.length) % processes.length;
    else if (e.key === "Home") next = 0;
    else if (e.key === "End") next = processes.length - 1;
    else return;
    e.preventDefault();
    chosen = processes[next].id;
    listEl?.querySelectorAll<HTMLElement>('[role="tab"]')[next]?.focus();
  }
  // On its way out it lies over what has its room back already. Svelte draws no changes in what goes, so this is by hand.
  const going = (e: Event, out: boolean) => { if (e.target === e.currentTarget) (e.target as HTMLElement).classList.toggle("going", out); };
</script>

<section aria-label="Terminal" transition:slide|global={{ from: "below" }} onoutrostart={(e) => going(e, true)} onintrostart={(e) => going(e, false)} style:height="{height}px">
  {@render edge()}
  <div class="head" class:many={processes.length > 1}>
    <!-- svelte-ignore a11y_interactive_supports_focus -->
    <div class="list" role="tablist" aria-label="Terminals" bind:this={listEl} use:tabRow={shown?.id} onkeydown={tabKey}>
      {#each processes as p (p.id)}
        <button id="term-tab-{p.id}" class="row" role="tab" tabindex={p.id === shown?.id ? 0 : -1} aria-selected={p.id === shown?.id} aria-controls="term-panel" class:on={p.id === shown?.id} title={[p.name, p.by ? `${p.by} opened this terminal` : p.address ? port(p) : ""].filter(Boolean).join(" — ")} onclick={() => (chosen = p.id)}><i aria-hidden="true" class="codicon codicon-terminal"></i><span class="what">{p.name}</span>{#if p.by}<small>{p.by}</small>{/if}{#if failed(p)}<State is="failed" /><span class="sr">{says(p)}</span>{/if}</button>
      {/each}
    </div>
    <span class="space"></span>
    {#if shown}
      {#if !shown.own}<span class="dot-wrap" title={says(shown)}><State is={failed(shown) ? "failed" : shown.status === "ended" ? "loose" : "runs"} /></span><span class="says">{says(shown)}</span>{/if}
      {#if shown.own}<button class="icon" aria-label="Close {shown.name}" title="Close this terminal, with what runs in it" onclick={() => onend(shown.id)}><i aria-hidden="true" class="codicon codicon-trash"></i></button>
      {:else}
      {#if !shown.static || shown.status === "ended"}<button class="icon" disabled={busy} aria-label="Restart {shown.name}" title="Restart" onclick={() => onrestart(shown.id)}><i aria-hidden="true" class="codicon codicon-debug-restart"></i></button>{/if}
      {#if shown.status !== "ended"}<button class="icon" disabled={busy} aria-label="Stop {shown.name}" title="Stop" onclick={() => onstop(shown.id)}><i aria-hidden="true" class="codicon codicon-debug-stop"></i></button>{/if}
      {/if}
    {/if}
    {#if onnew}<button class="icon" aria-label="New terminal" title="New terminal ({/Mac/.test(navigator.platform) ? '⌃⇧`' : 'Ctrl+Shift+`'})" onclick={onnew}><i aria-hidden="true" class="codicon codicon-add"></i></button>{/if}
    <button class="icon" aria-label="Hide the terminal" title="Hide" onclick={onclose}><i aria-hidden="true" class="codicon codicon-close"></i></button>
  </div>
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div id="term-panel" class="body" role="tabpanel" tabindex="-1" aria-labelledby={shown ? `term-tab-${shown.id}` : undefined} onpointerdown={onuse}>
    {#if shown}{#key shown.id}<div class="pad"><div class="term" use:terminals.show={shown.id}></div></div>{/key}{/if}
  </div>
</section>

<style>
  section { position: relative; display: flex; flex-direction: column; flex: 0 1 auto; min-height: 110px; padding-top: 13px; background: var(--seam-across) 0 0 / 100% 13px no-repeat; container-type: inline-size; }
  .head { display: flex; align-items: flex-start; gap: 6px; height: 40px; flex: none; padding-right: 10px; }
  .head.many { background: var(--seam-across) 0 29px / 100% 13px no-repeat; } /* under one alone there is nothing to tell apart */
  section:global(.going) { position: absolute; inset: auto 0 0; z-index: 5; background-color: var(--panel); }
  .head > :global(svg), .dot-wrap { display: inline-flex; margin-top: 9.5px; margin-left: 8px; }
  .says { flex: none; margin: 0 4px 0 2px; line-height: 31px; }
  @container (max-width: 500px) { .says { display: none; } }
  .icon { display: grid; place-items: center; flex: none; width: 24px; height: 24px; margin-top: 4px; border-radius: 2px; color: var(--ink-3); }
  .icon:hover:enabled { background: var(--hover-2); color: var(--ink-hi); }
  .icon:disabled { opacity: 0.4; cursor: default; }
  .space { flex: 1; }
  .list { isolation: isolate; display: flex; gap: 3px; min-width: 0; height: 40px; padding-right: 14px; overflow-x: auto; scrollbar-width: none; mask-image: linear-gradient(to right, #000 calc(100% - 18px), transparent 100%); }
  .row { position: relative; display: flex; align-items: center; gap: 8px; flex: none; max-width: 240px; min-width: 0; height: 31px; padding: 0 14px; color: var(--ink-3); }
  .row i, .row small { flex: none; }
  .what { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .row:hover { color: var(--ink-hi); }
  .row.on { height: 40px; padding-bottom: 9px; color: var(--ink-hi); }
  .row.on::before { content: ""; position: absolute; inset: 0; z-index: -1; background: var(--panel); box-shadow: 0 0 0 3px var(--panel); clip-path: inset(0 -3px); }
  small { font-size: 12px; color: var(--ink-3); }
  .body { position: relative; display: flex; flex: 1; min-height: 0; }
  .pad { flex: 1; min-width: 0; padding: 9px 8px 8px 18px; }
  .term { height: 100%; user-select: text; }
</style>
