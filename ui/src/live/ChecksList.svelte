<script lang="ts">
  // The project's own checks, in the Run view. Nothing of it runs until the person has chosen.
  import { tick, untrack } from "svelte";
  import type { Check, Checks } from "./api.ts";
  import State from "./State.svelte";

  let { checks, proposed = $bindable(), seeker, onseek, onchoose, onrun, onstop, onerror }: { checks: Checks; proposed: Check[]; seeker: string; onseek: () => void; onchoose: (list: Check[], gone: Check[], repair: boolean) => Promise<unknown>; onrun: () => void; onstop: () => void; onerror: (e: unknown) => void } = $props();

  // Before the first choice, when a script changed, and when an agent proposes some, the switches wait for the button. After that each works at once.
  const first = $derived(!checks.set || !!checks.asks || proposed.length > 0);
  const copy = (l: Check[]) => l.map((c) => ({ ...c }));
  const same = (a: Check, b: Check) => a.command === b.command && a.dir === b.dir;
  const all = () => [...copy(checks.list), ...copy(proposed.filter((p) => !checks.list.some((c) => same(c, p))))];
  let list = $state<Check[]>(untrack(all));
  let gone = $state<Check[]>(untrack(() => copy(checks.gone ?? [])));
  let repair = $state(untrack(() => checks.repair));
  let own = $state<string | null>(null);
  let busy = $state(false);
  const key = () => JSON.stringify([checks.list, checks.gone, proposed]);
  let known = untrack(key);
  $effect(() => {
    const now = key();
    if (now === known) return;
    known = now;
    untrack(() => { list = all(); gone = copy(checks.gone ?? []); repair = checks.repair; });
  });
  const runs = $derived(Object.values(checks.last).some((r) => r.status === "running"));
  const says = { running: "Running", passed: "Passed", failed: "Failed", stopped: "Stopped" };
  const last = (c: Check) => (c.on ? checks.last[c.id] : undefined);

  async function save(next = list) {
    busy = true;
    try {
      await onchoose($state.snapshot(next) as Check[], $state.snapshot(gone) as Check[], repair);
      proposed = [];
    } catch (e) {
      if (!first) { list = all(); gone = copy(checks.gone ?? []); }
      repair = checks.repair;
      onerror(e);
    } finally {
      busy = false;
    }
  }
  const changed = () => { if (!first) save(); };
  function remove(i: number) {
    const [c] = list.splice(i, 1);
    if (proposed.some((p) => same(p, c))) {
      proposed = proposed.filter((p) => !same(p, c));
      known = key(); // what else the person ticked stays
      return;
    }
    if (!c.own && !c.agent) gone.push($state.snapshot(c)); // weft would find it again
    changed();
  }
  function back() {
    list.push(...gone.map((c) => ({ ...c, on: false })));
    gone = [];
    changed();
  }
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
  <p>{proposed.length ? "Your agent proposes the checks marked below. Read them before you use them." : checks.asks ? "A script behind these is another one now. Read them again before weft runs them." : list.length ? "weft runs these after an agent changed something, so that done means it works." : "weft found nothing in this project that checks it, such as a type check or tests. Your agent can look for it, or you add a command."}</p>
  {#each list as c, i (i)}
    <div class="check" class:whole={first}>
      <label><input type="checkbox" bind:checked={c.on} disabled={busy} onchange={changed} /><b>{c.name}</b>{#if last(c)}<span class="says" class:bad={last(c)!.status === "failed"}>{says[last(c)!.status]}</span><State is={{ running: "working", passed: "done", failed: "failed", stopped: "loose" }[last(c)!.status] as "working"} />{/if}</label>
      <code title={c.command}>{c.command}</code>
      {#if c.means}<code class="means" title={c.means}>{c.means}</code>{/if}
      {#if c.dir}<span class="where">In {c.dir}</span>{/if}
      {#if proposed.some((p) => same(p, c))}<span class="where">Your agent proposes this</span>{/if}
      <button class="icon" aria-label="Remove {c.name}" title="Remove" disabled={busy} onclick={() => remove(i)}><i aria-hidden="true" class="codicon codicon-close"></i></button>
      {#if last(c)?.output}<pre>{last(c)!.output}</pre>{/if}
    </div>
  {/each}
  {#if own !== null}
    <!-- svelte-ignore a11y_autofocus -->
    <form onsubmit={add}><input autofocus aria-label="Command of the check" placeholder="npm run test" spellcheck="false" autocomplete="off" bind:value={own} onkeydown={(e) => { if (e.key === "Escape") { e.stopPropagation(); own = null; } }} /><button class="plain" disabled={!own.trim()}>Add</button></form>
  {:else}<button class="link" onclick={() => (own = "")}>Add a check</button>{/if}
  {#if seeker}<div class="seek" role="status"><State is="working" /><span>{seeker} looks for checks</span><button class="link" onclick={onseek}>Show</button></div>
  {:else if !proposed.length}<button class="link" title="It reads the project and proposes commands. It uses a little of your agent's plan." onclick={onseek}>Find checks with your agent</button>{/if}
  {#if gone.length}<p>{gone.length} removed. <button class="link" disabled={busy} onclick={back}>Bring {gone.length === 1 ? "it" : "them"} back</button></p>{/if}
  {#if list.length || gone.length && first}
    <label class="repair"><input type="checkbox" bind:checked={repair} disabled={busy} onchange={changed} /><span>Let the agent repair what it broke<small>At most 3 times for each of your messages. It uses more of your agent's plan.</small></span></label>
    {#if first}<p>They run on your computer with your rights. weft asks again when a script changes.</p>
      <button class="go" disabled={busy} onclick={() => save()}>{list.some((c) => c.on) ? "Use these checks" : "Use no checks"}</button>
      {#if proposed.length}<button class="link" disabled={busy} onclick={() => (proposed = [])}>Don't use what the agent proposes</button>{/if}{/if}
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
  .check code { margin-right: 24px; }
  b { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-hi); font-weight: 600; }
  code { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: 12px/18px var(--mono); user-select: text; }
  .whole code { white-space: pre-wrap; overflow-wrap: anywhere; }
  .seek { display: flex; align-items: center; gap: 8px; }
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
