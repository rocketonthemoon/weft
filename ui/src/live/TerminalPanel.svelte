<script lang="ts">
  import type { Running } from "./api.ts";
  import type { Terminals } from "./terminals.ts";

  let { processes, terminals, chosen = $bindable(), onrestart, onstop, onclose }: {
    processes: Running[]; terminals: Terminals; chosen: string;
    onrestart: (id: string) => void; onstop: (id: string) => void; onclose: () => void;
  } = $props();

  let height = $state(200);
  const shown = $derived(processes.find((p) => p.id === chosen) ?? processes[0]);

  const says = (p: Running) =>
    p.status === "running" ? "Running" : p.status === "setup" ? "Installing" : p.status === "waiting" ? "Starting" : p.code > 0 || p.problem ? "Failed" : "Stopped";
  const failed = (p: Running) => says(p) === "Failed";
  const port = (p: Running) => p.address.replace(/^https?:\/\//, "");

  function drag(e: PointerEvent) {
    const grip = e.currentTarget as HTMLElement;
    grip.setPointerCapture(e.pointerId);
    const from = { y: e.clientY, height };
    const move = (m: PointerEvent) => (height = Math.min(innerHeight - 200, Math.max(90, from.height + from.y - m.clientY)));
    grip.addEventListener("pointermove", move);
    grip.addEventListener("lostpointercapture", () => grip.removeEventListener("pointermove", move), { once: true });
  }
</script>

<section aria-label="Terminal" style:height="{height}px">
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="grip" onpointerdown={drag}></div>
  <div class="head">
    <h2>Terminal</h2>
    {#if shown}
      {#if processes.length === 1}<span class="says" class:failed={failed(shown)}>{says(shown)}</span>{/if}
      {#if !shown.static || shown.status === "ended"}<button class="icon" aria-label="Restart {shown.name}" title="Restart" onclick={() => onrestart(shown.id)}><i aria-hidden="true" class="codicon codicon-debug-restart"></i></button>{/if}
      {#if shown.status !== "ended"}<button class="icon" aria-label="Stop {shown.name}" title="Stop" onclick={() => onstop(shown.id)}><i aria-hidden="true" class="codicon codicon-debug-stop"></i></button>{/if}
    {/if}
    <button class="icon" aria-label="Hide the terminal" title="Hide" onclick={onclose}><i aria-hidden="true" class="codicon codicon-close"></i></button>
  </div>
  <div class="body">
    {#if shown}{#key shown.id}<div class="term" use:terminals.show={shown.id}></div>{/key}{/if}
    {#if processes.length > 1}
      <div class="list">
        {#each processes as p (p.id)}
          <button class="row" class:on={p.id === shown?.id} onclick={() => (chosen = p.id)}>
            <i aria-hidden="true" class="codicon codicon-terminal"></i><span class="what">{p.name} <small>{port(p)}</small></span><span class="says" class:failed={failed(p)}>{says(p)}</span>
          </button>
        {/each}
      </div>
    {/if}
  </div>
</section>

<style>
  section { position: relative; display: flex; flex-direction: column; flex: none; background: var(--panel); border-top: 1px solid var(--line); }
  .grip { position: absolute; inset: -3px 0 auto; height: 6px; cursor: ns-resize; z-index: 1; }
  .head { display: flex; align-items: center; gap: 4px; height: 35px; flex: none; padding: 0 8px 0 20px; }
  h2 { flex: 1; margin: 0; font-size: 11px; font-weight: 700; }
  .icon { display: grid; place-items: center; width: 22px; height: 22px; border-radius: 5px; }
  .icon:hover { background: rgb(90 93 94 / 31%); }
  .body { position: relative; display: flex; flex: 1; min-height: 0; }
  .term { flex: 1; min-width: 0; padding: 0 8px 8px 20px; user-select: text; }
  .list { width: 240px; flex: none; border-left: 1px solid var(--line); overflow: auto; }
  .row { display: flex; align-items: center; gap: 6px; width: 100%; height: 22px; padding: 0 8px; text-align: left; }
  .row:hover { background: var(--hover); }
  .row.on { background: var(--sel); color: var(--ink-hi); }
  .what { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  small { font-size: 12px; color: var(--ink-3); }
  .on small { color: inherit; }
  .says { color: #73c991; }
  .says.failed { color: #ff7b72; }
</style>
