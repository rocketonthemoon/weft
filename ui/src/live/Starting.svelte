<script lang="ts">
  // While the app starts. Some never say their address, so after a while this says what can be done.
  import { onMount } from "svelte";

  let { name, installing, stage = "", problem, busy, onstop, onagain, onedit, onterminal }: { name: string; installing: boolean; stage?: string; problem: string; busy: boolean; onstop: () => void; onagain: () => void; onedit: () => void; onterminal?: () => void } = $props();
  let long = $state(false);
  let elapsed = $state(0);
  let stuck = $state(false); // some solve it themselves in a moment, such as by taking another port
  $effect(() => {
    if (!problem) return;
    const timer = setTimeout(() => (stuck = true), 3000);
    return () => { clearTimeout(timer); stuck = false; };
  });
  onMount(() => {
    const started = Date.now();
    const timer = setTimeout(() => (long = true), 15000);
    const tick = setInterval(() => { elapsed = Math.floor((Date.now() - started) / 1000); }, 1000);
    return () => { clearTimeout(timer); clearInterval(tick); };
  });
  const stages = ["Compiling", "Starting server", "Waiting for HTTP"];
  const activeStage = $derived(installing ? "Installing dependencies" : stage || "Starting");
  let sawCompile = $state(false);
  $effect(() => {
    const low = stage.toLowerCase();
    if (low.includes("compil") || low.includes("build") || low.includes("bundl")) sawCompile = true;
  });
  const stepIndex = $derived.by(() => {
    const low = activeStage.toLowerCase();
    if (low.includes("http") || low.includes("waiting")) return 2;
    if (low.includes("starting server") || low.includes("starting spring") || low.includes("tomcat") || low.includes("netty") || low.includes("jetty")) return 1;
    if (low.includes("compil") || low.includes("build") || low.includes("bundl")) return 0;
    return -1;
  });
</script>

<div role="status">
  <h2><i aria-hidden="true" class="codicon {stuck ? "codicon-error" : "codicon-loading codicon-modifier-spin"}"></i>{stuck ? `${name} can't start` : installing ? `Installing what ${name} needs` : long ? `${name} gave no address yet` : `Starting ${name}`}</h2>
  {#if !stuck}
    <p class="stage"><span title={activeStage}>{activeStage}</span>{#if elapsed >= 2}<small class="elapsed">{elapsed}s</small>{/if}</p>
    <div class="steps" aria-hidden="true">
      {#each stages as s, i (s)}
        {#if i > 0 || sawCompile}
          {@const done = stepIndex > i && (i > 0 || sawCompile)}
          {@const now = stepIndex === i || (stepIndex === -1 && i === 1 && !installing)}
          <span class:done class:now>{s}</span>{#if i < stages.length - 1}<i class="codicon codicon-chevron-right"></i>{/if}
        {/if}
      {/each}
    </div>
  {/if}
  <p>{stuck ? problem : installing ? "The first time can take a few minutes. The terminal shows how far it is."
    : long ? "The terminal shows what it does. If you know its address, type it above. If it is the wrong command, change it."
    : "Its pages appear here as soon as its HTTP server answers."}</p>
  {#if problem && !stuck}<p class="early-err">{problem}</p>{/if}
</div>
<div class="two">
  <button disabled={busy} onclick={onstop}>Stop</button>
  {#if (long || installing) && onterminal}<button disabled={busy} onclick={onterminal}>Show terminal</button>{/if}
  {#if stuck}<button disabled={busy} onclick={onagain}>Start again</button>{/if}
  {#if (long || stuck) && !installing}<button disabled={busy} onclick={onedit}>Change the commands</button>{/if}
</div>

<style>
  /* What starts at once needs no word about it. */
  h2, p, .stage, .steps, .two { animation: arrive 0.16s 0.25s ease-out both; }
  h2 { display: flex; align-items: center; justify-content: center; gap: 8px; margin: 0; font-size: 18px; line-height: 24px; font-weight: 400; color: var(--ink-hi); overflow-wrap: anywhere; }
  i { flex: none; color: var(--ink-3); }
  p { max-width: 380px; margin: 8px auto 0; color: var(--ink-3); overflow-wrap: anywhere; }
  .early-err { color: var(--weld); font-size: 12px; }
  .stage { display: inline-flex; align-items: center; gap: 8px; max-width: 100%; margin-top: 10px; padding: 2px 10px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--panel); color: var(--ink); font-size: 12px; }
  .stage span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .elapsed { flex: none; font: 11px/16px var(--mono); color: var(--ink-3); font-variant-numeric: tabular-nums; }
  .steps { display: flex; flex-wrap: wrap; align-items: center; justify-content: center; gap: 4px; margin-top: 8px; font-size: 11px; color: var(--off); }
  .steps span.now { color: var(--ink-hi); font-weight: 600; }
  .steps span.done { color: var(--lichen); }
  .steps i { font-size: 11px; color: var(--edge-off); }
  .two { display: flex; flex-wrap: wrap; justify-content: center; gap: 8px; margin-top: 16px; }
  button { height: 28px; padding: 0 12px; border: 1px solid var(--edge); border-radius: 2px; }
  button:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  button:disabled { opacity: 0.5; cursor: default; }
  @media (prefers-reduced-motion: reduce) { i { animation: none; } }
</style>
