<script lang="ts">
  // While the app starts. Some never say their address, so after a while this says what can be done.
  import { onMount } from "svelte";

  let { name, installing, problem, busy, onstop, onagain, onedit }: { name: string; installing: boolean; problem: string; busy: boolean; onstop: () => void; onagain: () => void; onedit: () => void } = $props();
  let long = $state(false);
  let stuck = $state(false); // some solve it themselves in a moment, such as by taking another port
  $effect(() => {
    if (!problem) return;
    const timer = setTimeout(() => (stuck = true), 3000);
    return () => { clearTimeout(timer); stuck = false; };
  });
  onMount(() => {
    const timer = setTimeout(() => (long = true), 15000);
    return () => clearTimeout(timer);
  });
</script>

<div role="status">
  <h2><i aria-hidden="true" class="codicon {stuck ? "codicon-error" : "codicon-loading codicon-modifier-spin"}"></i>{stuck ? `${name} can't start` : installing ? `Installing what ${name} needs` : long ? `${name} gave no address yet` : `Starting ${name}`}</h2>
  <p>{stuck ? problem : installing ? "The first time can take a few minutes. The terminal shows how far it is."
    : long ? "The terminal shows what it does. If you know its address, type it above. If it is the wrong command, change it."
    : "Its pages appear here as soon as it says its address."}</p>
</div>
<div class="two">
  <button disabled={busy} onclick={onstop}>Stop</button>
  {#if stuck}<button disabled={busy} onclick={onagain}>Start again</button>{/if}
  {#if (long || stuck) && !installing}<button disabled={busy} onclick={onedit}>Change the commands</button>{/if}
</div>

<style>
  h2 { display: flex; align-items: center; justify-content: center; gap: 8px; margin: 0; font-size: 18px; line-height: 24px; font-weight: 400; color: var(--ink-hi); overflow-wrap: anywhere; }
  i { flex: none; color: var(--ink-3); }
  p { max-width: 380px; margin: 8px auto 0; color: var(--ink-3); }
  .two { display: flex; flex-wrap: wrap; justify-content: center; gap: 8px; margin-top: 16px; }
  button { height: 26px; padding: 0 12px; border: 1px solid var(--edge); border-radius: 2px; }
  button:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  button:disabled { opacity: 0.5; cursor: default; }
  @media (prefers-reduced-motion: reduce) { i { animation: none; } }
</style>
