<script lang="ts">
  // All that goes on behind the talk, and what has ended since the person's last message.
  import { runs, type Work } from "../live/behind.ts";
  import { took } from "../live/usage.ts";
  import MobileSheet from "./MobileSheet.svelte";
  import StatusDot from "./StatusDot.svelte";

  let { list, canStop, stopping, canOpen, onopen, onstop, onclose }: {
    list: Work[];
    canStop: boolean;
    stopping: Record<string, boolean>;
    canOpen: (w: Work) => boolean;
    onopen: (w: Work) => void;
    onstop: (w: Work) => void;
    onclose: () => void;
  } = $props();

  const going = $derived(list.filter(runs));
  const over = $derived(list.filter((w) => !runs(w)));
  const failed = $derived(over.filter((w) => w.is === "failed").length);
  let chosen = $state<boolean | null>(null);
  const overShown = $derived(chosen ?? !going.length);

  let now = $state(Date.now());
  const ticks = $derived(going.some((w) => w.began));
  $effect(() => {
    if (!ticks) return;
    now = Date.now();
    const id = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(id);
  });
  const time = (w: Work) => (w.began ? took(Math.max(0, w.ended ? w.ended - w.began : Math.floor((now - w.began) / 1000) * 1000)) : "");
</script>

{#snippet one(w: Work)}
  <li>
    <button class="task" type="button" disabled={!canOpen(w)} onclick={() => onopen(w)}>
      <i aria-hidden="true" class="codicon codicon-{w.group === 'command' ? 'terminal' : 'hubot'}"></i>
      <span class="main">
        <span class="name" class:mono={w.code}>{w.name}{#if canOpen(w)}<i aria-hidden="true" class="codicon codicon-chevron-right"></i>{/if}</span>
        {#if w.group === "command" && !w.code}<span class="about mono">{w.about.replace(/\s+/g, " ")}</span>{:else if w.thread?.focus}<span class="about">{w.thread.focus}</span>{/if}
        <span class="how">
          <StatusDot status={{ working: "working", asks: "asking", done: "idle", failed: "failed", stopped: "loose" }[w.is]} label={w.is} />
          <span>{time(w)}</span>
          {#if w.is === "asks"}<span class="asks">Asks you</span>{:else if w.is === "failed"}<span class="bad">Failed</span>{:else if w.is === "stopped"}<span>Stopped</span>{/if}
        </span>
      </span>
    </button>
    {#if w.stops && canStop}
      <button class="stop" type="button" title="Stop" aria-label="Stop {w.name}" disabled={!!stopping[w.key]} onclick={() => onstop(w)}><i aria-hidden="true" class="codicon codicon-debug-stop"></i></button>
    {/if}
  </li>
{/snippet}

<MobileSheet label="Background tasks" side {onclose}>
  {#if going.length}
    <h3>Running {going.length}</h3>
    <ul>{#each going as w (w.key)}{@render one(w)}{/each}</ul>
  {/if}
  {#if over.length}
    <button class="over" type="button" aria-expanded={overShown} onclick={() => (chosen = !overShown)}>
      <span>Finished {over.length}{#if failed}{" · "}<span class="bad">{failed} failed</span>{/if}</span>
      <i aria-hidden="true" class="codicon codicon-chevron-{overShown ? 'down' : 'right'}"></i>
    </button>
    {#if overShown}<ul>{#each over as w (w.key)}{@render one(w)}{/each}</ul>{/if}
  {/if}
</MobileSheet>

<style>
  h3, .over { display: flex; align-items: center; gap: 8px; min-height: 44px; margin: 0; color: var(--ink-3); font-size: 13px; font-weight: 400; }
  ul { display: flex; flex-direction: column; gap: 8px; margin: 0 0 8px; padding: 0; list-style: none; }
  li { display: flex; align-items: center; background: var(--raised); }
  .task { display: flex; flex: 1; align-items: flex-start; gap: 14px; min-width: 0; padding: 12px; color: var(--ink-hi); text-align: left; }
  .task:disabled { opacity: 1; }
  .task:active:enabled { background: var(--over); }
  .task > i { flex: none; color: var(--ink-2); font-size: 16px; line-height: 22px; }
  .main { display: flex; flex: 1; flex-direction: column; gap: 2px; min-width: 0; }
  .name { font-size: 15px; font-weight: 500; line-height: 22px; white-space: normal; overflow-wrap: anywhere; }
  .name.mono { font-size: 13px; }
  .name i { margin-left: 6px; color: var(--ink-3); font-size: 14px; vertical-align: middle; }
  .about { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 3; line-clamp: 3; overflow: hidden; color: var(--ink-3); font-size: 12px; line-height: 19px; white-space: normal; overflow-wrap: anywhere; }
  .how { display: flex; align-items: center; gap: 8px; min-height: 22px; color: var(--ink-3); font-size: 13px; font-variant-numeric: tabular-nums; }
  .asks { color: var(--ink-hi); }
  .bad { color: var(--madder); }
  .stop { display: grid; flex: none; place-items: center; width: 44px; height: 44px; margin-right: 12px; border: 1px solid var(--line-2); color: var(--ink-hi); }
</style>
