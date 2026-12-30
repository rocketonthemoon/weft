<script lang="ts" module>
  import type { Check } from "./api.ts";
  /** What the person chose, but did not use yet. It stays while they look elsewhere, and when an agent proposes more. */
  export interface Chosen { list: Check[]; gone: Check[]; repair: boolean; seen: string[] }
</script>

<script lang="ts">
  // The project's own checks, in the Run view. Nothing of it runs until the person has chosen.
  import { tick, untrack } from "svelte";
  import type { Checks } from "./api.ts";
  import { checkName } from "./markdown.ts";
  import State from "./State.svelte";

  let { checks, proposed = $bindable(), chosen = $bindable(), seeker, onseek, onchoose, onrun, onstop, onerror }: { checks: Checks; proposed: Check[]; chosen: Chosen | null; seeker: string; onseek: () => void; onchoose: (list: Check[], gone: Check[], repair: boolean) => Promise<unknown>; onrun: () => void; onstop: () => void; onerror: (e: unknown) => void } = $props();

  // Before the first choice, when a script changed, and when an agent proposes some, the switches wait for the button. After that each works at once.
  const first = $derived(!checks.set || !!checks.asks || proposed.length > 0);
  const copy = (l: Check[]) => l.map((c) => ({ ...c }));
  const same = (a: Check, b: Check) => a.command === b.command && a.dir === b.dir;
  const id = (c: Check) => `${c.dir}\n${c.command}`;
  const all = () => [...copy(checks.list), ...copy(proposed.filter((p) => !checks.list.some((c) => same(c, p))))];
  /** What there is now, with what the person chose already. */
  function now(): Omit<Chosen, "seen"> {
    const was = chosen, next = all();
    if (!was) return { list: next, gone: copy(checks.gone ?? []), repair: checks.repair };
    const left = next.filter((c) => !was.seen.includes(id(c)) || was.list.some((p) => same(p, c)));
    return { list: [...left.map((c) => ({ ...c, on: was.list.find((p) => same(p, c))?.on ?? c.on })), ...copy(was.list.filter((p) => p.own && !p.id && !next.some((c) => same(c, p))))], gone: copy(was.gone), repair: was.repair };
  }
  const start = untrack(now);
  let list = $state<Check[]>(start.list);
  let gone = $state<Check[]>(start.gone);
  let repair = $state(start.repair);
  const removed = $derived(gone.filter((g) => !list.some((c) => same(c, g)))); // one that the person added again is there
  let head: HTMLElement | undefined = $state();
  let own = $state<string | null>(null);
  let busy = $state(false);
  const key = () => JSON.stringify([checks.list, checks.gone, checks.repair, checks.asks, checks.set, proposed]);
  let known = untrack(key);
  $effect(() => {
    const is = key();
    if (is === known) return;
    known = is;
    untrack(() => ({ list, gone, repair } = now()));
  });
  const runs = $derived(Object.values(checks.last).some((r) => r.status === "running"));
  const says = { running: "Running", passed: "Passed", failed: "Failed", stopped: "Stopped" };
  const last = (c: Check) => (c.on ? checks.last[c.id] : undefined);

  /** Keys go on where they were. What was pressed may be gone, or was off for a moment. */
  async function stay(had: Element | null) {
    await tick();
    if (document.activeElement && document.activeElement !== document.body) return;
    if (had instanceof HTMLElement && had.isConnected) had.focus();
    if (document.activeElement === document.body) head?.focus();
  }
  async function save(next = list) {
    const had = document.activeElement;
    busy = true;
    try {
      await onchoose($state.snapshot(next) as Check[], $state.snapshot(gone) as Check[], repair);
      chosen = null;
      proposed = [];
    } catch (e) {
      if (!first) { list = all(); gone = copy(checks.gone ?? []); repair = checks.repair; }
      onerror(e);
    } finally {
      busy = false;
      stay(had);
    }
  }
  function changed() {
    if (!first) return void save();
    chosen = { list: $state.snapshot(list) as Check[], gone: $state.snapshot(gone) as Check[], repair, seen: [...new Set([...(chosen?.seen ?? []), ...all().map(id)])] };
  }
  function remove(i: number) {
    const had = document.activeElement;
    const [c] = list.splice(i, 1);
    stay(had);
    if (proposed.some((p) => same(p, c))) {
      proposed = proposed.filter((p) => !same(p, c));
      known = key();
      if (!first && !chosen) return; // it was the last of what is new, and nothing else was touched
    }
    if (!c.own && !c.agent && !gone.some((g) => same(g, c))) gone.push($state.snapshot(c)); // weft would find it again
    changed();
  }
  /** Takes out what the agent proposes. What the person chose besides stays. */
  function none(e: MouseEvent) {
    const button = e.currentTarget as HTMLElement;
    list = list.filter((c) => checks.list.some((x) => same(x, c)) || !proposed.some((p) => same(p, c)));
    proposed = [];
    known = key();
    if (first || chosen) changed();
    stay(button);
  }
  function back() {
    const had = document.activeElement;
    list.push(...copy(removed).map((c) => ({ ...c, on: false })));
    gone = [];
    changed();
    stay(had);
  }
  const dup = $derived(own !== null && !!own.trim() && list.some((c) => c.dir === "" && c.command === own!.trim()));
  async function add(e: SubmitEvent) {
    e.preventDefault();
    const command = own?.trim();
    if (!command || dup) return;
    own = null;
    list.push({ id: "", name: checkName(command), command, dir: "", on: true, own: true });
    changed();
    stay(null);
  }
</script>

<section aria-label="Checks">
  <div class="top"><h2 bind:this={head} tabindex="-1">Checks</h2>
    {#if !first && list.some((c) => c.on)}{#if runs}<button class="icon" aria-label="Stop the checks" title="Stop the checks" onclick={onstop}><i aria-hidden="true" class="codicon codicon-debug-stop"></i></button>
      {:else}<button class="icon" aria-label="Run the checks" title="Run the checks" disabled={busy} onclick={onrun}><i aria-hidden="true" class="codicon codicon-play"></i></button>{/if}{/if}
  </div>
  <p>{proposed.length ? "Your agent proposes the checks marked below. Read them before you use them." : checks.asks ? "A script behind these is another one now. Read them again before weft runs them." : list.length && !list.some((c) => c.on) ? "All of these are off, so weft runs none." : list.length ? "weft runs these after an agent changed something, so that done means it works." : removed.length ? "You removed all checks, so weft runs none." : "weft found nothing in this project that checks it, such as a type check or tests. Your agent can look for it, or you add a command."}</p>
  {#each list as c, i (i)}
    <div class="check" class:whole={first}>
      <label><input type="checkbox" bind:checked={c.on} disabled={busy} onchange={changed} /><b>{c.name}</b>{#if last(c)}<span class="says" class:bad={last(c)!.status === "failed"}>{says[last(c)!.status]}</span><State is={{ running: "working", passed: "done", failed: "failed", stopped: "loose" }[last(c)!.status] as "working"} />{/if}</label>
      <div class="cmd"><code title={c.command}>{c.command}</code><button class="icon" aria-label="Remove {c.name}" title="Remove" disabled={busy} onclick={() => remove(i)}><i aria-hidden="true" class="codicon codicon-close"></i></button></div>
      {#if c.means}<code class="means" title={c.means}>{c.means}</code>{/if}
      {#if c.dir}<span class="where">In {c.dir}</span>{/if}
      {#if proposed.some((p) => same(p, c))}<span class="where">Your agent proposes this</span>{/if}
      {#if last(c)?.output}<pre>{last(c)!.output}</pre>{/if}
    </div>
  {/each}
  {#if own !== null}
    <!-- svelte-ignore a11y_autofocus -->
    <form onsubmit={add}><input autofocus aria-label="Command of the check" placeholder="npm run test" spellcheck="false" autocomplete="off" bind:value={own} onkeydown={(e) => { if (e.key === "Escape") { e.stopPropagation(); own = null; } }} /><button class="plain" disabled={!own.trim() || dup}>Add</button></form>
    {#if dup}<p role="alert">This check is already in the list.</p>{/if}
  {:else}<button class="link" onclick={() => (own = "")}>Add a check</button>{/if}
  {#if seeker}<div class="seek" role="status"><State is="working" /><span title="{seeker} looks for checks">{seeker} looks for checks</span><button class="link" onclick={onseek}>Show</button></div>
  {:else if !proposed.length}<button class="link" title="It reads the project and proposes commands. It uses a little of your agent's plan." onclick={onseek}>Find checks with your agent</button>{/if}
  {#if removed.length}<p>{removed.length} removed. <button class="link" disabled={busy} onclick={back}>Bring {removed.length === 1 ? "it" : "them"} back</button></p>{/if}
  {#if list.length || gone.length && first}
    <label class="repair"><input type="checkbox" bind:checked={repair} disabled={busy} onchange={changed} /><span>Let the agent repair what it broke<small>At most 3 times for each of your messages. It uses more of your agent's plan.</small></span></label>
    {#if first}<p>They run on your computer with your rights. weft asks again when a script changes.</p>
      <button class="go" disabled={busy} onclick={() => save()}>{list.some((c) => c.on) ? "Use these checks" : "Use no checks"}</button>
      {#if proposed.length}<button class="link" disabled={busy} onclick={none}>Don't use what the agent proposes</button>{/if}{/if}
  {/if}
</section>

<style>
  section { display: flex; flex-direction: column; align-items: flex-start; gap: 10px; margin-top: 10px; padding: 0 12px 16px; }
  .top { display: flex; align-items: center; align-self: stretch; height: 32px; margin: 0 -4px -8px 0; }
  h2:focus { outline: none; }
  h2 { flex: 1; margin: 0; font-size: 13px; font-weight: 600; color: var(--ink-hi); }
  p { margin: 0; color: var(--ink-3); overflow-wrap: anywhere; }
  .check { display: flex; flex-direction: column; gap: 2px; align-self: stretch; min-width: 0; }
  label { display: flex; align-items: center; gap: 8px; min-height: 24px; min-width: 0; }
  input[type="checkbox"] { flex: none; width: 16px; height: 16px; margin: 0; accent-color: var(--blue); }
  .cmd { display: flex; align-items: center; gap: 4px; margin-left: 24px; margin-right: -4px; min-width: 0; }
  .cmd code { flex: 1; min-width: 0; margin-left: 0; }
  .check > code, .where, pre { margin-left: 24px; }
  b { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-hi); font-weight: 600; }
  code { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: 12px/18px var(--mono); user-select: text; }
  .whole code { white-space: pre-wrap; overflow-wrap: anywhere; }
  .seek { display: flex; align-items: center; gap: 8px; min-width: 0; max-width: 100%; }
  .seek span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .seek button { flex: none; }
  .means, .where, small { color: var(--ink-3); }
  .where { min-width: 0; overflow-wrap: anywhere; }
  .says { flex: none; white-space: nowrap; color: var(--ink-3); }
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
