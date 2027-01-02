<script lang="ts">
  // The list of what goes on behind the talk, above the message box. A click opens one.
  import { runs, summary, type Work } from "./behind.ts";
  import State from "./State.svelte";
  import { took } from "./usage.ts";

  let { list, open, shown, stopping, onopen, onstop, ontoggle }: { list: Work[]; open: boolean; shown: string; stopping: Set<string>; onopen: (w: Work) => void; onstop: (w: Work) => void; ontoggle: () => void } = $props();
  const going = $derived(list.filter(runs));
  const over = $derived(list.filter((w) => !runs(w)));
  const asks = $derived(going.filter((w) => w.is === "asks").length);
  const groups = $derived([
    { name: "Subagents", list: going.filter((w) => w.group === "subagent") },
    { name: "Commands", list: going.filter((w) => w.group === "command") },
    { name: going.length ? "Done" : "", list: over },
  ].filter((g) => g.list.length));
  let now = $state(Date.now());
  const ticks = $derived(open && going.some((w) => w.began));
  $effect(() => {
    if (!ticks) return;
    now = Date.now();
    const id = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(id);
  });
  const time = (w: Work) => (!w.began ? "" : w.ended ? took(w.ended - w.began) : now - w.began >= 1000 ? took(Math.floor((now - w.began) / 1000) * 1000) : "");
  const says = { working: "Working", asks: "Asks you", done: "Done", failed: "Failed", stopped: "Stopped" };
  const marks = { working: "working", asks: "asks", done: "done", failed: "failed", stopped: "loose" } as const;
</script>

<section aria-label="Background work">
  <button class="sum" aria-expanded={open} onclick={ontoggle}>
    <i aria-hidden="true" class="codicon codicon-chevron-{open ? 'down' : 'right'}"></i>
    <strong>{summary(list)}</strong>{#if asks}<State is="asks" /><span class="calls">{asks} {asks === 1 ? "asks" : "ask"} you</span>{/if}
    {#if going.length && over.length}<small>{summary(over)}</small>{/if}
  </button>
  {#if open}
    <div class="groups">
      {#each groups as g (g.name)}
        {#if g.name}<h4>{g.name}</h4>{/if}
        <ul aria-label={g.name || "Done"}>
          {#each g.list as w (w.key)}
            <li class:on={shown === w.key}>
              <button class="pick" aria-current={shown === w.key ? "true" : undefined} title={w.about || w.name} onclick={() => onopen(w)}>
                <State is={marks[w.is]} /><span class="name" class:mono={w.code}>{w.name}</span>
                {#if w.thread || w.is === "asks" || w.is === "failed" || w.is === "stopped"}<small class:calls={w.is === "asks"} class:bad={w.is === "failed"}>{says[w.is]}</small>{:else}<span class="sr">{says[w.is]}</span>{/if}
                {#if time(w)}<small class="time">{time(w)}</small>{/if}
              </button>
              {#if w.stops}<button class="icon" aria-label="Stop {w.name}" title="Stop" disabled={stopping.has(w.key) || w.thread?.stopping} onclick={() => onstop(w)}><i aria-hidden="true" class="codicon codicon-debug-stop"></i></button>{/if}
            </li>
          {/each}
        </ul>
      {/each}
    </div>
  {/if}
</section>

<style>
  section { display: flex; flex-direction: column; flex: 0 1 auto; min-height: 32px; margin: 6px 8px 0; background: var(--raised); }
  .sum { display: flex; align-items: center; flex: none; gap: 8px; width: 100%; height: 32px; padding: 0 10px; text-align: left; color: var(--ink-hi); }
  .sum:hover { background: var(--hover); }
  .sum i { flex: none; color: var(--ink-3); font-size: 14px; }
  strong { font-weight: 600; }
  small { flex: none; color: var(--ink-3); font-size: 12px; white-space: nowrap; }
  .sum small { margin-left: auto; }
  .calls { color: var(--weld); }
  .bad { color: var(--madder); }
  .time { font-variant-numeric: tabular-nums; }
  .groups { min-height: 0; max-height: 232px; padding-bottom: 6px; overflow-y: auto; }
  section:has(.groups) { min-height: 98px; } /* two of them, whatever else wants room */
  h4 { margin: 0; padding: 6px 10px 2px 14px; color: var(--ink-3); font-size: 12px; font-weight: 400; line-height: 16px; }
  ul { margin: 0; padding: 0; list-style: none; }
  li { display: flex; align-items: center; height: 30px; padding-right: 6px; }
  li:hover { background: var(--hover); }
  li.on { background: var(--sel); color: var(--ink-hi); }
  .pick { display: flex; align-items: center; flex: 1; gap: 9px; min-width: 0; height: 100%; padding: 0 6px 0 14px; text-align: left; }
  .name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  li:hover .name { color: var(--ink-hi); }
  .mono { font: 12px/19px var(--mono); }
  .icon { display: grid; flex: none; place-items: center; width: 24px; height: 24px; border-radius: 2px; color: var(--ink-3); }
  .icon:hover:enabled { background: var(--hover-2); color: var(--ink-hi); }
  .icon i { font-size: 14px; }
</style>
