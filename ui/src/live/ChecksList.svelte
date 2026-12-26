<script lang="ts">
  // The project's own checks, in the Run view. Nothing of it runs until the person has chosen.
  import { tick, untrack } from "svelte";
  import type { Check, Checks } from "./api.ts";
  import State from "./State.svelte";

  let { checks, onchoose, onrun, onstop, onerror }: { checks: Checks; onchoose: (list: Check[], repair: boolean) => Promise<unknown>; onrun: () => void; onstop: () => void; onerror: (e: unknown) => void } = $props();

  // Before the first choice, and when a script changed, the switches wait for the button. After that each works at once.
  const first = $derived(!checks.set || !!checks.asks);
  const copy = (l: Check[]) => l.map((c) => ({ ...c }));
  let list = $state<Check[]>(untrack(() => copy(checks.list)));
  let repair = $state(untrack(() => checks.repair));
  let own = $state<string | null>(null);
  let busy = $state(false);
  let known = untrack(() => JSON.stringify(checks.list));
  $effect(() => {
    const now = JSON.stringify(checks.list);
    if (now === known) return;
    known = now;
    untrack(() => { list = copy(checks.list); repair = checks.repair; });
  });
  const runs = $derived(Object.values(checks.last).some((r) => r.status === "running"));
  const says = { running: "Running", passed: "Passed", failed: "Failed", stopped: "Stopped" };
  const last = (c: Check) => (c.on ? checks.last[c.id] : undefined);

  async function save(next = list) {
    busy = true;
    try {
      await onchoose($state.snapshot(next) as Check[], repair);
    } catch (e) {
      list = copy(checks.list);
      repair = checks.repair;
      onerror(e);
    } finally {
      busy = false;
    }
  }
  const changed = () => { if (!first) save(); };
  async function add(e: SubmitEvent) {
    e.preventDefault();
    const command = own?.trim();
    if (!command) return;
    own = null;
    list.push({ id: "", name: command.split(/\s+/).slice(0, 3).join(" "), command, dir: "", on: true, own: true });
    changed();
    await tick();
  }
</script>

<section aria-label="Checks">
  <div class="top"><h2>Checks</h2>
    {#if !first && list.some((c) => c.on)}{#if runs}<button class="icon" aria-label="Stop the checks" title="Stop the checks" onclick={onstop}><i aria-hidden="true" class="codicon codicon-debug-stop"></i></button>
      {:else}<button class="icon" aria-label="Run the checks" title="Run the checks" disabled={busy} onclick={onrun}><i aria-hidden="true" class="codicon codicon-play"></i></button>{/if}{/if}
  </div>
  <p>{checks.asks ? "A script behind these is another one now. Read them again before weft runs them." : list.length ? "weft runs these after an agent changed something, so that done means it works." : "weft found nothing in this project that checks it, such as a type check or tests. You can add a command."}</p>
  {#each list as c, i (i)}
    <div class="check">
      <label><input type="checkbox" bind:checked={c.on} disabled={busy} onchange={changed} /><b>{c.name}</b>{#if last(c)}<span class="says" class:bad={last(c)!.status === "failed"}>{says[last(c)!.status]}</span><State is={{ running: "working", passed: "done", failed: "failed", stopped: "loose" }[last(c)!.status] as "working"} />{/if}</label>
      <code title={c.command}>{c.command}</code>
      {#if c.means}<code class="means" title={c.means}>{c.means}</code>{/if}
      {#if c.dir}<span class="where">In {c.dir}</span>{/if}
      {#if c.own}<button class="icon" aria-label="Remove {c.name}" title="Remove" disabled={busy} onclick={() => { list.splice(i, 1); changed(); }}><i aria-hidden="true" class="codicon codicon-close"></i></button>{/if}
      {#if last(c)?.output}<pre>{last(c)!.output}</pre>{/if}
    </div>
  {/each}
  {#if own !== null}
    <!-- svelte-ignore a11y_autofocus -->
    <form onsubmit={add}><input autofocus aria-label="Command of the check" placeholder="npm run test" spellcheck="false" autocomplete="off" bind:value={own} onkeydown={(e) => { if (e.key === "Escape") { e.stopPropagation(); own = null; } }} /><button class="plain" disabled={!own.trim()}>Add</button></form>
  {:else}<button class="link" onclick={() => (own = "")}>Add a check</button>{/if}
  {#if list.length}
    <label class="repair"><input type="checkbox" bind:checked={repair} disabled={busy} onchange={changed} /><span>Let the agent repair what it broke<small>At most 3 times for each of your messages. It uses more of your agent's plan.</small></span></label>
    {#if first}<p>They run on your computer with your rights. weft asks again when a script changes.</p>
      <button class="go" disabled={busy} onclick={() => save()}>{list.some((c) => c.on) ? "Use these checks" : "Use no checks"}</button>{/if}
  {/if}
</section>

<style>
  section { display: flex; flex-direction: column; align-items: flex-start; gap: 10px; margin-top: 10px; padding: 0 12px 16px; }
  .top { display: flex; align-items: center; align-self: stretch; height: 32px; margin: 0 -4px -8px 0; }
  h2 { flex: 1; margin: 0; font-size: 13px; font-weight: 600; color: var(--ink-hi); }
  p { margin: 0; color: var(--ink-3); overflow-wrap: anywhere; }
  .check { position: relative; display: flex; flex-direction: column; gap: 2px; align-self: stretch; min-width: 0; }
  label { display: flex; align-items: center; gap: 8px; min-height: 24px; min-width: 0; }
  input[type="checkbox"] { flex: none; width: 16px; height: 16px; margin: 0; accent-color: var(--blue); }
  .check code, .where, pre { margin-left: 24px; }
  .check > .icon { position: absolute; right: -4px; top: 24px; }
  .check:has(> .icon) code { margin-right: 24px; }
  b { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-hi); font-weight: 600; }
  code { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: 12px/18px var(--mono); user-select: text; }
  .means, .where, small { color: var(--ink-3); }
  .says { color: var(--ink-3); }
  .says.bad { color: var(--madder); }
  pre { max-height: 160px; margin-block: 4px 0; padding: 8px 10px; overflow: auto; background: var(--well); font: 12px/18px var(--mono); white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
  form { display: flex; gap: 6px; align-self: stretch; }
  form input { flex: 1; min-width: 0; height: 28px; padding: 0 8px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink); font: 12px var(--mono); }
  .repair { align-items: flex-start; }
  .repair input[type="checkbox"] { margin-top: 2px; }
  small { display: block; font-size: 12px; line-height: 17px; }
  .icon { display: grid; place-items: center; width: 24px; height: 24px; flex: none; border-radius: 2px; }
  .icon:hover:enabled { background: var(--hover-2); }
  button:disabled { opacity: 0.4; cursor: default; }
  .go, .plain { min-height: 28px; padding: 0 13px; border-radius: 2px; }
  .go { background: var(--blue); color: var(--on); font-weight: 600; }
  .go:hover:enabled { background: var(--blue-hover); }
  .plain { border: 1px solid var(--edge); }
  .plain:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  .link { min-height: 24px; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .link:hover { text-decoration: underline; }
</style>
