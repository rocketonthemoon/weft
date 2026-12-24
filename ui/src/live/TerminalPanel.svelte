<script lang="ts">
  import type { Snippet } from "svelte";
  import type { Running } from "./api.ts";
  import type { Terminals } from "./terminals.ts";

  let { height, edge, processes, terminals, chosen = $bindable(), onrestart, onstop, onnew, onend, onuse, onclose }: {
    height: number; edge: Snippet;
    processes: Running[]; terminals: Terminals; chosen: string;
    onrestart: (id: string) => void; onstop: (id: string) => void; onnew?: () => void; onend: (id: string) => void; onuse: () => void; onclose: () => void;
  } = $props();

  const shown = $derived(processes.find((p) => p.id === chosen) ?? processes[0]);

  const says = (p: Running) =>
    p.status === "running" ? "Running" : p.status === "setup" ? "Installing" : p.status === "waiting" ? "Starting" : p.code > 0 || p.problem ? "Failed" : "Stopped";
  const failed = (p: Running) => says(p) === "Failed";
  const port = (p: Running) => p.address.replace(/^https?:\/\//, "");
</script>

<section aria-label="Terminal" style:height="{height}px">
  {@render edge()}
  <div class="head">
    <h2>Terminal</h2>
    {#if shown}
      {#if processes.length === 1 && !shown.own}<span class="says" class:failed={failed(shown)} class:over={shown.status === "ended"}>{says(shown)}</span>{/if}
      {#if shown.own}<button class="icon" aria-label="Close {shown.name}" title="Close this terminal, with what runs in it" onclick={() => onend(shown.id)}><i aria-hidden="true" class="codicon codicon-trash"></i></button>
      {:else}
      {#if !shown.static || shown.status === "ended"}<button class="icon" aria-label="Restart {shown.name}" title="Restart" onclick={() => onrestart(shown.id)}><i aria-hidden="true" class="codicon codicon-debug-restart"></i></button>{/if}
      {#if shown.status !== "ended"}<button class="icon" aria-label="Stop {shown.name}" title="Stop" onclick={() => onstop(shown.id)}><i aria-hidden="true" class="codicon codicon-debug-stop"></i></button>{/if}
      {/if}
    {/if}
    {#if onnew}<button class="icon" aria-label="New terminal" title="New terminal (Ctrl+Shift+`)" onclick={onnew}><i aria-hidden="true" class="codicon codicon-add"></i></button>{/if}
    <button class="icon" aria-label="Hide the terminal" title="Hide" onclick={onclose}><i aria-hidden="true" class="codicon codicon-close"></i></button>
  </div>
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="body" onpointerdown={onuse}>
    {#if shown}{#key shown.id}<div class="pad"><div class="term" use:terminals.show={shown.id}></div></div>{/key}{/if}
    {#if processes.length > 1}
      <div class="list">
        {#each processes as p (p.id)}
          <button class="row" class:on={p.id === shown?.id} onclick={() => (chosen = p.id)}>
            <i aria-hidden="true" class="codicon codicon-{p.by ? "hubot" : "terminal"}"></i><span class="what" title={p.by ? `${p.by} opened this terminal` : undefined}>{p.name} <small>{p.by ?? port(p)}</small></span>{#if !p.own}<span class="says" class:failed={failed(p)} class:over={p.status === "ended"}>{says(p)}</span>{/if}
          </button>
        {/each}
      </div>
    {/if}
  </div>
</section>

<style>
  section { position: relative; display: flex; flex-direction: column; flex: 0 1 auto; min-height: 60px; background: var(--panel); border-top: 1px solid var(--line); }
  .head { display: flex; align-items: center; gap: 4px; height: 35px; flex: none; padding: 0 8px 0 20px; }
  h2 { flex: 1; margin: 0; font-size: 11px; font-weight: 700; }
  .icon { display: grid; place-items: center; width: 24px; height: 24px; border-radius: 5px; }
  .icon:hover { background: rgb(90 93 94 / 31%); }
  .body { position: relative; display: flex; flex: 1; min-height: 0; }
  .pad { flex: 1; min-width: 0; padding: 0 8px 8px 20px; }
  .term { height: 100%; user-select: text; }
  .list { width: min(240px, 35%); flex: none; border-left: 1px solid var(--line); overflow: auto; }
  .row { display: flex; align-items: center; gap: 6px; width: 100%; height: 24px; padding: 0 8px; text-align: left; }
  .row:hover { background: var(--hover); }
  .row.on { background: var(--sel); color: var(--ink-hi); }
  .what { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  small { font-size: 12px; color: var(--ink-3); }
  .on small { color: inherit; }
  .says { color: #73c991; }
  .says.over { color: var(--ink-3); }
  .says.failed { color: #ff7b72; }
</style>
