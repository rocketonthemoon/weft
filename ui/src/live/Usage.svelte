<script lang="ts">
  // What agents used: turns, time, tokens and cost, for each day, agent and project. It is on this computer only.
  import * as core from "./api.ts";
  import type { Agents } from "./agents.svelte.ts";
  import { costs, dayOf, groups, kinds, many, money, slots, sum, took, type Measure, type Sum, type Usage } from "./usage.ts";

  let { agents, id, onerror }: { agents: Agents; id: number; onerror: (e: unknown) => void } = $props();

  let list = $state.raw<Usage[] | null>(null);
  let range = $state<7 | 30 | 365>(30);
  let only = $state(false); // this project
  let measure = $state<Measure>("ms");
  let at = $state(-1); // the bar that is pointed at
  const today = new Date();
  $effect(() => {
    void agents.threads.map((t) => t.turns).join(); // a turn ended
    core.call<Usage[]>("GET", `/live/usage?since=${dayOf(new Date(today.getFullYear(), today.getMonth() - 11, 1))}`).then((l) => (list = l), onerror);
  });

  const days = $derived(slots(range, today));
  const used = $derived((list ?? []).filter((u) => u.day >= days[0].key && (!only || u.project === id)));
  const all = $derived(sum(used));
  // Two currencies can't stand in one bar: it is the one that was used more.
  const currency = $derived(groups(used.filter((u) => u.cost > 0), (u) => u.currency)[0]?.[0] ?? "USD");
  const of = (s: Sum) => (measure === "cost" ? s.costs[currency] ?? 0 : s[measure]);
  const says = (n: number) => (measure === "ms" ? took(n) : measure === "cost" ? money(n, currency) : measure === "total" ? `${many(n)} tokens` : `${n.toLocaleString("en")} ${n === 1 ? "turn" : "turns"}`);
  const bars = $derived(days.map((d) => ({ ...d, n: of(sum(used.filter((u) => u.day.startsWith(d.key)))) })));
  const top = $derived(Math.max(...bars.map((b) => b.n)));
  const name = (a: string) => agents.list.find((x) => x.id === a)?.name ?? "Removed agent";
  const byAgent = $derived(groups(used, (u) => `${name(u.agent)}\n${u.model}`));
  const byProject = $derived(groups(used, (u) => u.name || "Removed projects"));
  const tiles = $derived<[Measure, string, string][]>([["ms", "Worked", took(all.ms)], ["turns", "Turns", all.turns.toLocaleString("en")], ["total", "Tokens", all.told ? many(all.total) : ""], ["cost", "Cost", costs(all.costs)]]);

  // The thread that is open
  const mine = $derived.by(() => {
    const turns = agents.entries.filter((e) => e.type === "user" && e.ended);
    if (!turns.length) return "";
    const cost: Record<string, number> = {};
    let [ms, tokens] = [0, 0];
    for (const e of turns) {
      ms += e.ended! - e.began! - (e.waited ?? 0);
      tokens += e.used?.total ?? 0;
      if (e.used?.cost) cost[e.used.currency!] = (cost[e.used.currency!] ?? 0) + e.used.cost;
    }
    return [`${turns.length} ${turns.length === 1 ? "turn" : "turns"}`, `${took(ms)} of work`, tokens && `${many(tokens)} tokens`, costs(cost)].filter(Boolean).join(", ");
  });
</script>

{#snippet table(title: string, rows: [string, Sum][])}
  <h2>{title}</h2>
  <table>
    <thead><tr><th>{title === "Agents" ? "Agent" : "Project"}</th><th>Worked</th><th>Turns</th><th>Tokens</th><th>Cost</th></tr></thead>
    <tbody>{#each rows as [who, s] (who)}{@const [first, second] = who.split("\n")}
      <tr><th scope="row">{first}{#if second}<small>{second}</small>{/if}</th><td>{took(s.ms)}</td><td>{s.turns}</td><td title={s.told ? kinds(s) : undefined}>{#if s.told}{many(s.total)}{:else}<small>Not told</small>{/if}</td><td>{#if Object.keys(s.costs).length}{costs(s.costs)}{:else}<small>Not told</small>{/if}</td></tr>
    {/each}</tbody>
  </table>
{/snippet}

<h1>Usage</h1>
<p>What your agents did and used, as they tell it. It stays on this computer.</p>
{#if mine}<p class="mine"><strong>This thread</strong> {mine}</p>{/if}
{#if list && !list.length}<p>Nothing yet. It fills as agents work.</p>
{:else if list}
  <div class="filters">
    <div class="ranges" role="group" aria-label="How far back">{#each [[7, "7 days"], [30, "30 days"], [365, "12 months"]] as const as [r, says] (r)}<button aria-pressed={range === r} onclick={() => { range = r; at = -1; }}>{says}</button>{/each}</div>
    {#if id}<label><input type="checkbox" bind:checked={only} />Only this project</label>{/if}
  </div>
  <div class="tiles" role="group" aria-label="What the bars show">
    {#each tiles as [m, title, value] (m)}<button disabled={!value} aria-pressed={measure === m} onclick={() => (measure = m)}><span>{title}</span><strong>{value || "Not told"}</strong></button>{/each}
  </div>
  <p class="point" aria-live="polite">{#if at >= 0}<strong>{says(bars[at].n)}</strong> {bars[at].name}{:else if top}Most: <strong>{says(top)}</strong> {bars.find((b) => b.n === top)!.name}{:else}Nothing in this time.{/if}</p>
  <!-- The tables say the same in words. -->
  <div class="bars" class:few={range !== 30} role="img" aria-label="{tiles.find(([m]) => m === measure)![1]} in each {range === 365 ? 'month' : 'day'}" onpointerleave={() => (at = -1)}>
    {#each bars as b, i (b.key)}<div role="presentation" class="slot" class:on={at === i} onpointerenter={() => (at = i)}><div class="bar" style:height="{top ? (b.n / top) * 100 : 0}%" class:some={b.n > 0}></div><span>{b.short}</span></div>{/each}
  </div>
  {#if byAgent.length}{@render table("Agents", byAgent)}{/if}
  {#if byProject.length > 1}{@render table("Projects", byProject)}{/if}
  {#if all.told}<p class="note">Tokens: {kinds(all)}.{#if all.told < all.turns}{" "}Agents told them for {all.told} of {all.turns} turns.{/if}</p>{/if}
  {#if Object.keys(all.costs).length}<p class="note">The cost is what your agent reckons. If you pay a subscription, it is not paid on top.</p>{/if}
{/if}

<style>
  h1 { margin: 0 0 8px; font-size: 22px; line-height: 28px; font-weight: 500; color: var(--ink-hi); }
  h2 { margin: 28px 0 4px; font-size: 13px; font-weight: 600; color: var(--ink-hi); }
  p { margin: 0 0 8px; color: var(--ink-3); }
  strong { color: var(--ink-hi); font-weight: 600; }
  .mine { margin: 16px 0; padding: 10px 12px; background: var(--raised); color: var(--ink); }
  .mine strong { margin-right: 8px; }
  .filters { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px 16px; margin: 20px 0 12px; }
  .ranges { display: flex; }
  .ranges button { height: 28px; padding: 0 12px; border-radius: 2px; color: var(--ink-3); }
  .ranges button:hover { color: var(--ink-hi); }
  .ranges button[aria-pressed="true"] { background: var(--sel); color: var(--ink-hi); }
  label { display: flex; align-items: center; gap: 8px; }
  input { width: 16px; height: 16px; margin: 0; accent-color: var(--blue); }
  .tiles { display: grid; grid-template-columns: repeat(auto-fit, minmax(120px, 1fr)); gap: 3px; }
  .tiles button { display: flex; flex-direction: column; align-items: flex-start; gap: 2px; padding: 10px 12px; background: var(--raised); color: var(--ink-3); text-align: left; }
  .tiles button:hover:enabled { background: var(--hover-2); }
  .tiles button[aria-pressed="true"] { background: var(--sel); box-shadow: inset 0 2px 0 var(--ink-hi); }
  .tiles strong { font-size: 18px; line-height: 24px; font-weight: 500; }
  .tiles button:disabled { cursor: default; }
  .tiles button:disabled strong { color: var(--ink-3); font-size: 13px; font-weight: 400; }
  .point { margin: 16px 0 0; font-variant-numeric: tabular-nums; }
  .bars { display: flex; height: 150px; margin-top: 8px; }
  .slot { position: relative; display: flex; flex: 1; align-items: flex-end; justify-content: center; min-width: 0; margin-bottom: 22px; border-bottom: 1px solid var(--edge); }
  .slot span { position: absolute; top: 100%; padding-top: 4px; color: var(--ink-3); font-size: 11px; white-space: nowrap; }
  .bar { width: calc(100% - 2px); max-width: 24px; border-radius: 2px 2px 0 0; background: var(--ink-3); }
  .some { min-height: 2px; }
  .on .bar { background: var(--ink-hi); }
  .on { background: var(--hover); }
  table { width: 100%; border-collapse: collapse; font-variant-numeric: tabular-nums; }
  th, td { padding: 7px 12px 7px 0; border-bottom: 1px solid var(--line); text-align: right; vertical-align: top; }
  th:last-child, td:last-child { padding-right: 0; }
  th:first-child { text-align: left; }
  thead th { color: var(--ink-3); font-weight: 400; }
  tbody th { color: var(--ink-hi); font-weight: 400; overflow-wrap: anywhere; }
  small { font-size: 12px; color: var(--ink-3); }
  th small { display: block; }
  .note { margin: 12px 0 0; }
</style>
