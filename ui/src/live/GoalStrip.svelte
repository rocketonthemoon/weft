<script lang="ts">
  // What the agent works towards by itself, for how long, and how to stop that.
  import type { Goal } from "./agentTypes.ts";
  import { took } from "./usage.ts";
  import State from "./State.svelte";

  let { goal, thread = "", by, busy, checking, ondo, oncheck }: { goal: Goal; thread?: string; by: string; busy: boolean; checking: boolean; ondo: (what: "pause" | "resume" | "clear") => void; oncheck: () => void } = $props();
  let now = $state(Date.now());
  let whole = $state(false); // all of its text shows
  $effect(() => {
    void thread;
    void goal.text;
    whole = false;
  });
  $effect(() => {
    if (!goal.since || goal.paused) return;
    const t = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(t);
  });
  const spent = $derived(took(Math.max(0, Math.round((goal.spent + (goal.since ? now - goal.since : 0)) / 1000)) * 1000));
</script>

<section class="goal" aria-label="Goal">
  <div class="line"><State is={goal.checks ? "asks" : goal.paused ? "loose" : "working"} /><button class="what" aria-expanded={whole} title={goal.text} onclick={() => (whole = !whole)}><strong>{goal.paused ? "Goal paused" : "Goal"}</strong><span>{goal.text}</span></button><span class="took">{goal.turns > 1 ? `Turn ${goal.turns}, ` : ""}{spent}</span>
    {#if goal.paused}<button class="go" onclick={() => ondo("resume")}>Go on</button>
    {:else if goal.checks && !checking}<button class="go" onclick={oncheck}>Check now</button>
    {:else}<button class="icon" aria-label="Pause" title="Pause: it finishes what it does now, and then waits for you" onclick={() => ondo("pause")}><i aria-hidden="true" class="codicon codicon-debug-pause"></i></button>{/if}
    <button class="icon" aria-label="Clear" title={goal.paused ? "Clear: works no more towards this" : "Clear: the agent stops, and works no more towards this"} onclick={() => ondo("clear")}><i aria-hidden="true" class="codicon codicon-close"></i></button>
  </div>
  {#if whole}<p>{goal.text}</p>{/if}
  {#if goal.paused}<p class="why">{goal.why}{busy ? ` ${by} finishes its current turn first.` : ""}</p>
  {:else if goal.checks}<p class="why">The checks run code that {by} may have changed.</p>{/if}
</section>

<style>
  .goal { display: flex; flex-direction: column; gap: 4px; flex: none; min-width: 0; margin: 6px 8px 0; padding: 4px 6px 4px 10px; background: var(--raised); }
  .line { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; min-width: 0; }
  strong { flex: none; margin-left: 6px; color: var(--ink-hi); font-weight: 600; white-space: nowrap; }
  .what { display: flex; flex: 1 1 120px; align-items: center; min-width: 0; padding: 0; text-align: left; }
  .what:hover { background: none; }
  .what span { margin-left: 8px; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .icon { display: grid; place-items: center; flex: none; width: 28px; padding: 0; }
  p { padding: 0 6px 4px 0; }
  .took { flex: none; margin-left: 4px; white-space: nowrap; }
  .took, .why { color: var(--ink-3); }
  p { margin: 0; overflow-wrap: anywhere; user-select: text; }
  button { min-height: 28px; padding: 0 10px; border-radius: 2px; white-space: nowrap; }
  button:hover { background: var(--hover-2); color: var(--ink-hi); }
  .go { background: var(--blue); color: var(--on); font-weight: 600; }
  .go:hover { background: var(--blue-hover); color: var(--on); }
</style>
