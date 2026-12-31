<script lang="ts">
  // What would run, for the person to read, change and approve. Nothing runs before that.
  import { onMount, tick } from "svelte";
  import type { Process } from "./api.ts";
  import { AimGuard } from "./aim.ts";

  let { name, plan, busy, from = "weft", changedScripts = [], onrun, onagent, oncancel }: { name: string; plan: Process[]; busy: boolean; from?: "weft" | "agent" | "you"; changedScripts?: string[]; onrun: (list: Process[]) => void; onagent: () => void; oncancel?: () => void } = $props();

  const blank = (): Process => ({ id: "", name: "App", command: "", dir: "", pages: true });
  // svelte-ignore state_referenced_locally
  let list = $state<Process[]>(plan.length ? plan.map((p) => ({ ...p })) : [blank()]);
  // svelte-ignore state_referenced_locally
  const known = plan.length > 0;
  const files = $derived([...new Set(plan.map((p) => p.foundIn).filter(Boolean))]);
  let form: HTMLFormElement | undefined = $state();
  onMount(() => { if (!known) form!.querySelector<HTMLElement>(".command")?.focus(); });
  async function add() {
    list.push({ ...blank(), name: "Command", pages: list.length === 0 });
    await tick();
    [...form!.querySelectorAll<HTMLElement>(".command")].at(-1)?.focus();
  }
  const ready = $derived(list.length > 0 && list.every((p) => p.static || p.command.trim()));
  const label = (p: Process, i: number) => (list.filter((x) => x.name === p.name).length > 1 ? `${p.name} ${i + 1}` : p.name);

  function edited(p: Process) {
    p.means = ""; // the core looks it up again
    p.typed = true;
  }

  function submit(e: SubmitEvent) {
    e.preventDefault();
    if (ready && !busy) onrun($state.snapshot(list));
  }

  const aimGuard = new AimGuard();
  let settled = $state(false);
  let settleTimer = 0;
  function clearSettleTimer() {
    if (settleTimer) {
      window.clearTimeout(settleTimer);
      settleTimer = 0;
    }
  }
  function scheduleSettle(ms: number) {
    clearSettleTimer();
    settled = ms <= 0;
    if (ms > 0) {
      settleTimer = window.setTimeout(() => {
        settleTimer = 0;
        const left = aimGuard.remainingMs(Date.now());
        if (left > 0) scheduleSettle(left);
        else settled = true;
      }, ms);
    }
  }
  function onRunClick(e: MouseEvent) {
    const now = Date.now();
    const rect = form?.getBoundingClientRect() ?? null;
    if (aimGuard.shouldBlockEvent(e, now, rect)) {
      e.preventDefault();
      scheduleSettle(aimGuard.remainingMs(now));
    }
  }
  $effect(() => {
    const el = form;
    if (!el) return;
    const readRect = () => el.getBoundingClientRect();
    aimGuard.mount(readRect(), Date.now());
    scheduleSettle(aimGuard.remainingMs());
    const checkShift = () => {
      const now = Date.now();
      if (aimGuard.noteRect(readRect(), now)) scheduleSettle(aimGuard.remainingMs(now));
    };
    const ro = typeof ResizeObserver === "function" ? new ResizeObserver(checkShift) : null;
    ro?.observe(el);
    if (el.parentElement) ro?.observe(el.parentElement);
    window.addEventListener("resize", checkShift, { passive: true });
    return () => {
      clearSettleTimer();
      ro?.disconnect();
      window.removeEventListener("resize", checkShift);
    };
  });
</script>

<form class="card" bind:this={form} data-settled={settled ? "true" : "false"} onsubmit={submit} aria-label="Run {name}">
  <h2>{from === "you" ? `What ${name} runs` : known ? `Run ${name}` : `How does ${name} start?`}</h2>
  <p>{known ? from === "agent" ? "Your agent proposes this. Read it before you run it." : from === "you" ? "What runs now stops first." : `weft ${!files.length ? "read the project and found this" : `found this in ${files.length > 3 ? `${files.length} files` : files.join(", ")}`}. Change it if it is wrong.` : "The files of the project don't say it. Type the command that starts it, as in a terminal, or let your agent read the project and propose one."}</p>
  {#if from === "weft" && changedScripts.length}<p class="note">Approval needed again because lifecycle script changed: <code>{changedScripts.join(", ")}</code></p>{/if}
  {#each list as p, i (p)}
    <div class="process">
      <div class="top">
        <strong>{p.name}</strong>
        {#if p.dir}<span class="dir">in {p.dir}</span>{/if}
        {#if list.length > 1 || !p.pages}<label title="Show pages served by this command on the canvas"><input type="checkbox" bind:checked={p.pages} /> Show its pages</label>{/if}
        {#if list.length > 1}
          <button type="button" class="icon" aria-label="Leave out {label(p, i)}" title="Leave out" onclick={() => list.splice(i, 1)}><i aria-hidden="true" class="codicon codicon-close"></i></button>
        {/if}
      </div>
      {#if p.static}
        <p class="note">Only files. weft shows the folder itself, so no command is needed.</p>
      {:else}
        {#if p.setup}<p class="note">First, because it is not installed yet: <code>{p.setup}</code></p>{/if}
        <input class="command" aria-label="Command of {label(p, i)}" bind:value={p.command} oninput={() => edited(p)} spellcheck="false" autocomplete="off" placeholder="npm run dev" />
        {#if p.means}<p class="note">Runs <code>{p.means}</code></p>{/if}
      {/if}
    </div>
  {/each}
  <button type="button" class="link" onclick={add}><i aria-hidden="true" class="codicon codicon-add"></i>Add a command</button>
  {#if !list.every((p) => p.static)}<p class="rights">These commands run on your computer with your rights. weft asks again when they change.</p>{/if}
  <footer>
    <button type="button" class="second" disabled={busy} onclick={onagent}>Let your agent find out</button>
    <div class="end">
      {#if oncancel}<button type="button" class="second" disabled={busy} onclick={oncancel}>Cancel</button>{/if}
      <button class="go" class:settling={!settled} disabled={!ready || busy} title={!ready ? "Enter a command first" : ""} onclick={onRunClick}>{busy ? "Starting" : "Run"}</button>
    </div>
  </footer>
</form>

<style>
  .card { box-sizing: border-box; width: min(520px, 100%); padding: 20px; background: var(--over); text-align: left; box-shadow: 0 0 0 3px var(--canvas, var(--table)); }
  h2 { margin: 0; font-size: 15px; line-height: 22px; font-weight: 600; color: var(--ink-hi); }
  p { margin: 4px 0 0; color: var(--ink-3); }
  .process { margin-top: 16px; }
  .top { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 8px; min-height: 24px; }
  strong { overflow-wrap: anywhere; }
  .dir { color: var(--ink-3); overflow-wrap: anywhere; }
  label { display: flex; align-items: center; gap: 4px; margin-left: auto; white-space: nowrap; }
  label input { accent-color: var(--blue); margin: 0; }
  .icon { display: grid; place-items: center; width: 24px; height: 24px; border-radius: 2px; }
  .icon:hover { background: var(--hover-2); }
  .command:focus { outline: 0; border-color: var(--blue); }
  .command { width: 100%; height: 28px; margin-top: 4px; padding: 0 8px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: 12px var(--mono); user-select: text; }
  code { font: 12px var(--mono); color: var(--ink); overflow-wrap: anywhere; user-select: text; }
  .link { display: flex; align-items: center; gap: 4px; height: 24px; margin-top: 8px; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .rights { margin-top: 12px; padding-top: 12px; border-top: 1px solid var(--line-2); }
  .link:hover { text-decoration: underline; }
  footer { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 16px; }
  .end { display: flex; gap: 8px; margin-left: auto; }
  footer button { height: 28px; padding: 0 13px; border-radius: 2px; }
  .second { border: 1px solid var(--edge); }
  .second:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  .second:disabled { opacity: 0.5; cursor: default; }
  .go { background: var(--blue); color: var(--on); font-weight: 600; transition: opacity 150ms ease-out; }
  .go:enabled.settling { opacity: 0.65; }
  @media (prefers-reduced-motion: reduce) { .go { transition: none; } }
  .go:hover:enabled { background: var(--blue-hover); }
  .go:disabled { opacity: 1; background: var(--over); color: var(--off); cursor: default; }
</style>
