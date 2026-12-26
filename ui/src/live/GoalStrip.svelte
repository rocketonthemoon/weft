<script lang="ts">
  // What the agent works towards by itself, for how long, and how to stop that.
  import type { Goal } from "./agentTypes.ts";
  import State from "./State.svelte";

  let { goal, by, busy, checking, ondo, oncheck }: { goal: Goal; by: string; busy: boolean; checking: boolean; ondo: (what: "pause" | "resume" | "clear") => void; oncheck: () => void } = $props();
  let now = $state(Date.now());
  $effect(() => { const t = setInterval(() => (now = Date.now()), 1000); return () => clearInterval(t); });
  const took = $derived.by(() => {
    const s = Math.max(0, Math.round((goal.spent + (goal.since ? now - goal.since : 0)) / 1000));
    return s < 60 ? `${s} s` : s < 3600 ? `${Math.floor(s / 60)} min` : `${Math.floor(s / 3600)} h ${Math.floor((s % 3600) / 60)} min`;
  });
</script>

<section class="goal" aria-label="Goal">
  <div class="line"><State is={goal.checks ? "asks" : goal.paused ? "loose" : "working"} /><strong>{goal.paused ? "Goal paused" : "Goal"}</strong><span class="took">{took}</span><span class="space"></span>
    {#if goal.paused}<button class="go" onclick={() => ondo("resume")}>Go on</button>
    {:else if goal.checks && !checking}<button class="go" onclick={oncheck}>Check now</button>
    {:else}<button title="It ends what it does now, and then waits for you" onclick={() => ondo("pause")}>Pause</button>{/if}
    <button title="The agent stops, and works no more towards this" onclick={() => ondo("clear")}>Clear</button>
  </div>
  <p class="text" title={goal.text}>{goal.text}</p>
  {#if goal.paused}<p class="why">{goal.why}{busy ? ` ${by} still ends what it does now.` : ""}</p>
  {:else if goal.checks}<p class="why">The checks run code that {by} may have changed.</p>{/if}
</section>

<style>
  .goal { display: flex; flex-direction: column; gap: 4px; flex: none; margin: 6px 8px 0; padding: 6px 6px 8px 10px; background: var(--raised); }
  .line { display: flex; align-items: center; gap: 4px; }
  strong { margin-left: 6px; color: var(--ink-hi); font-weight: 600; white-space: nowrap; }
  .space { flex: 1; }
  .took { margin-left: 4px; white-space: nowrap; }
  .took, .why { color: var(--ink-3); }
  p { margin: 0; overflow-wrap: anywhere; user-select: text; }
  .text { display: -webkit-box; overflow: hidden; -webkit-box-orient: vertical; line-clamp: 2; -webkit-line-clamp: 2; }
  button { min-height: 28px; padding: 0 10px; border-radius: 2px; white-space: nowrap; }
  button:hover { background: var(--hover-2); color: var(--ink-hi); }
  .go { background: var(--blue); color: var(--on); font-weight: 600; }
  .go:hover { background: var(--blue-hover); color: var(--on); }
</style>
