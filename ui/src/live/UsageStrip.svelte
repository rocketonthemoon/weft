<script lang="ts">
  // What is left of the person's plan, as the provider tells it through the agent. weft counts nothing itself.
  import type { Meter, Quota } from "./agentTypes.ts";
  import { left, many, resets, stands } from "./usage.ts";

  let { quota, context, by, open, asking, untold, wrong, own, onopen, onclose, onweb }: {
    quota?: Quota; context?: { used: number; size: number; compact?: () => void }; by: string; open: boolean; asking: boolean; untold: boolean; wrong: string; own?: () => void; // the agent has a command of its own for it
    onopen: () => void; onclose: (restoreFocus?: boolean) => void; onweb: (address: string) => void;
  } = $props();

  const pools = $derived((quota?.pools ?? []).filter((p) => p.meters?.length || p.description || p.state));
  let now = $state(Date.now());
  const over = (m: Meter) => new Date(m.resetsAt ?? "").getTime() <= now; // it has started anew since
  $effect(() => {
    const next = Math.min(...(quota?.pools ?? []).flatMap((p) => (p.meters ?? []).map((m) => new Date(m.resetsAt ?? "").getTime())).filter((x) => x > now));
    if (!Number.isFinite(next)) return;
    const wait = setTimeout(() => (now = Date.now()), Math.min(next - Date.now() + 500, 3_600_000)); // the computer can sleep
    return () => clearTimeout(wait);
  });
  // A limit that is near or reached says so by itself, once, until the person puts it away.
  const near = $derived((quota?.pools ?? []).flatMap((p) => (p.meters ?? []).filter((m) => (m.status === "warning" || m.status === "exceeded") && !over(m)).map((m) => ({ p, m })))
    .sort((a, b) => Number(b.m.status === "exceeded") - Number(a.m.status === "exceeded"))[0]);
  const key = $derived(near ? `${by} ${near.p.poolId} ${near.m.meterId} ${near.m.status} ${near.m.resetsAt ?? ""}` : "");
  let seen = $state("");
  let section = $state<HTMLElement>();
  function esc(e: KeyboardEvent) {
    if (!open || e.key !== "Escape" || e.defaultPrevented || document.querySelector("dialog[open]")) return;
    e.stopPropagation();
    const active = document.activeElement;
    onclose(!active || active === document.body || !!section?.contains(active));
  }
</script>

<svelte:window onkeydown={esc} />

{#if open}
  <section class="usage" aria-label="Usage" bind:this={section}>
    <div class="line"><strong>Usage</strong><span class="by" title={by}>{by}</span><span class="space"></span><button class="icon" aria-label="Close" title="Close" onclick={() => onclose()}><i aria-hidden="true" class="codicon codicon-close"></i></button></div>
    <div class="told" role={wrong ? "alert" : "status"}>
    {#if wrong}<p>{wrong}</p>
    {:else if untold}<p>{by} doesn't tell weft what is left of your plan. You can see it at your provider.</p>{#if own}<button class="do" onclick={own}>Ask it with its own command, /usage</button>{/if}
    {:else if asking && !pools.length}<p>Asking {by}</p>
    {:else if !pools.length}<p>{by} has no limits to show for this account. That is usual with an API key.</p>{/if}
    </div>
    {#if !wrong && !untold}
      {#each pools as p (p.poolId)}
        <div class="pool">
          <div class="head"><h3 title={p.label || p.poolId}>{p.label || p.poolId}</h3>{#if stands(p)}<span title={stands(p)}>{stands(p)}</span>{/if}<span class="space"></span>
            {#if p.url?.startsWith("https://")}<button class="link" title={p.url} onclick={() => onweb(p.url!)}>Manage</button>{/if}</div>
          {#if p.description}<p>{p.description}</p>{/if}
          {#each p.meters ?? [] as m (m.meterId)}
            <div class="meter" class:warn={m.status === "warning"} class:over={m.status === "exceeded"}>
              <div class="row"><span class="name" title={m.label || p.label || m.meterId}>{m.label || p.label || m.meterId}</span><span class="space"></span><span class="left">{left(m)}</span></div>
              {#if m.usedPercent !== undefined}<div class="bar" role="meter" aria-label={m.label || p.label || m.meterId} aria-valuemin="0" aria-valuemax="100" aria-valuenow={Math.min(100, Math.max(0, m.usedPercent))} aria-valuetext={left(m)}><i style:width="{Math.min(100, Math.max(0, m.usedPercent))}%"></i></div>{/if}
              {#if resets(m.resetsAt)}<div class="when">{resets(m.resetsAt)}</div>{/if}
            </div>
          {/each}
        </div>
      {/each}
    {/if}
    {#if context}
      {@const full = Math.min(100, Math.round((context.used / context.size) * 100))}
      <div class="pool">
        <div class="head"><h3>This thread</h3><span class="space"></span>{#if context.compact}<button class="do" title="The agent sums up what was said so far, and has room again" onclick={context.compact}>Make room</button>{/if}</div>
        <div class="meter">
          <div class="row"><span class="name">Context</span><span class="space"></span><span class="left">{full}% full</span></div>
          <div class="bar" role="meter" aria-label="Context" aria-valuemin="0" aria-valuemax="100" aria-valuenow={full} aria-valuetext="{full}% full"><i style:width="{full}%"></i></div>
          <div class="when">{many(context.used)} of the {many(context.size)} tokens that fit</div>
        </div>
      </div>
    {/if}
  </section>
{/if}
{#if near && !open && seen !== key}
  <div class="near" role="status"><button class="say" title="Show the usage" onclick={onopen}>{near.m.label || near.p.label || "Limit"}: {near.m.status === "exceeded" ? "reached" : left(near.m) || "nearly reached"}{resets(near.m.resetsAt) ? `. ${resets(near.m.resetsAt)}` : ""}</button>
    <button class="icon" aria-label="Hide" title="Hide" onclick={() => (seen = key)}><i aria-hidden="true" class="codicon codicon-close"></i></button></div>
{/if}

<style>
  .usage { display: flex; flex-direction: column; gap: 10px; position: absolute; left: 8px; right: 8px; bottom: 0; z-index: 7; max-height: 100%; overflow: auto; padding: 6px 6px 12px 10px; background: var(--over); box-shadow: 0 0 0 3px var(--panel); }
  .line, .head, .row { display: flex; align-items: center; gap: 8px; }
  strong, h3, .name, .left { color: var(--ink-hi); }
  strong { flex: none; font-weight: 600; }
  h3 { margin: 0; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: inherit; font-weight: 600; }
  .space { flex: 1; }
  .by, .when, .head span, p { color: var(--ink-3); }
  .by, .head span:not(.space), .row .name { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  p { margin: 0; overflow-wrap: anywhere; }
  .told:not(:has(p)) { display: none; }
  .pool { display: flex; flex-direction: column; gap: 8px; padding-right: 6px; }
  .left { flex: none; font-variant-numeric: tabular-nums; white-space: nowrap; }
  .meter { display: flex; flex-direction: column; gap: 4px; }
  .bar { height: 4px; background: var(--hover-2); }
  .bar i { display: block; height: 100%; background: var(--ink-hi); }
  .warn .bar i { background: var(--weld); }
  .over .bar i { background: var(--red); }
  button { min-height: 28px; border-radius: 2px; }
  .do { padding: 3px 10px; border: 1px solid var(--edge); }
  .told .do { white-space: normal; text-align: left; }
  .head .do { flex: none; white-space: nowrap; text-align: center; }
  .do:hover { background: var(--hover); border-color: var(--ink-hi); }
  .link { flex: none; padding: 0; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .link:hover { text-decoration: underline; }
  .icon { display: grid; place-items: center; flex: none; width: 28px; height: 28px; padding: 0; border-radius: 2px; }
  .icon:hover:enabled { background: var(--hover-2); color: var(--ink-hi); }
  .near { display: flex; align-items: center; flex: none; margin: 6px 8px 0; padding-left: 10px; background: var(--raised); }
  .say { flex: 1; min-width: 0; padding: 4px 0; text-align: left; white-space: normal; overflow-wrap: anywhere; color: var(--ink-hi); }
  .say:hover { text-decoration: underline; }
</style>
