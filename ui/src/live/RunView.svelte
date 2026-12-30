<script lang="ts">
  import State from "./State.svelte";
  import ChecksList, { type Chosen } from "./ChecksList.svelte";
  import type { Check, Checks, Running } from "./api.ts";

  let { processes, helper, busy, onrestart, onstop, onshow, onfix, onedit, checks, proposed = $bindable(), chosen = $bindable(), seeker, onseek, onchecks, oncheck, onerror }: { checks: Checks | null; proposed: Check[]; chosen: Chosen | null; seeker: string; onseek: () => void; onchecks: (list: Check[], gone: Check[], repair: boolean) => Promise<unknown>; oncheck: (on: boolean) => void; onerror: (e: unknown) => void; processes: Running[]; helper: string; busy: boolean; onrestart: (id?: string) => void; onstop: (id?: string) => void; onshow: (id: string) => void; onfix: (p: Running) => void; onedit: () => void } = $props();
  const failed = (p: Running) => p.status === "ended" && (p.code > 0 || !!p.problem);
  const says = (p: Running) => (p.status === "running" ? (p.ready || !p.pages || p.static ? "Running" : p.stage || "Starting") : p.status === "setup" ? "Installing" : p.status === "waiting" ? "Starting" : failed(p) ? "Failed" : "Stopped");
  const why = (p: Running) => p.problem || (p.code > 0 ? `It ended with code ${p.code}. The terminal says why.` : "");
  const up = $derived(processes.some((p) => p.status !== "ended"));
</script>

<div class="top"><h2>Run</h2>
  {#if processes.length > 1}<button class="icon" aria-label="Restart everything" title="Restart everything" disabled={busy} onclick={() => onrestart()}><i aria-hidden="true" class="codicon codicon-debug-restart"></i></button>
    {#if up}<button class="icon" aria-label="Stop everything" title="Stop everything" disabled={busy} onclick={() => onstop()}><i aria-hidden="true" class="codicon codicon-debug-stop"></i></button>{/if}{/if}
</div>
{#each processes as p (p.id)}
  <article aria-label={p.name}>
    <div class="name"><State is={failed(p) ? "failed" : p.status === "ended" ? "loose" : p.status === "running" && (p.ready || !p.pages) ? "runs" : "working"} /><b title={p.name}>{p.name}</b><span class="says" class:failed={failed(p)} class:up={p.status === "running" && (p.ready || !p.pages)} title={says(p)}>{says(p)}</span></div>
    {#if p.static}<p>weft shows the folder itself.</p>{:else}<code title={p.means || p.command}>{p.command}</code>{/if}
    {#if p.address}<p><a class="addr" href={p.address} target="_blank" rel="noreferrer">{p.address}</a></p>{/if}
    {#if p.status === "running" && p.pages && !p.static && (p.problem || !p.address)}<p>{p.problem || "It gave no address yet."}</p>{/if}
    {#if p.dir || p.foundIn}<p>{[p.dir ? `In ${p.dir}` : "", p.foundIn ? `${p.dir ? "from" : "From"} ${p.foundIn}` : ""].filter(Boolean).join(", ")}</p>{/if}
    {#if failed(p)}<p class="why">{why(p)}</p>{/if}
    <div class="do">
      {#if failed(p)}<button class="go" disabled={busy} onclick={() => onfix(p)}>{helper ? `Show what ${helper} does` : "Let the agent fix it"}</button>{/if}
      {#if p.status === "ended"}<button class={failed(p) ? "plain" : "go"} aria-label="Start {p.name}{failed(p) ? ' again' : ''}" disabled={busy} onclick={() => onrestart(p.id)}>{failed(p) ? "Start again" : "Start"}</button>{/if}
      <button class="plain" onclick={() => onshow(p.id)}>Terminal</button>
      <span class="space"></span>
      {#if !p.static && p.status !== "ended"}<button class="icon" aria-label="Restart {p.name}" title="Restart" disabled={busy} onclick={() => onrestart(p.id)}><i aria-hidden="true" class="codicon codicon-debug-restart"></i></button>{/if}
      {#if p.status !== "ended"}<button class="icon" aria-label="Stop {p.name}" title="Stop" disabled={busy} onclick={() => onstop(p.id)}><i aria-hidden="true" class="codicon codicon-debug-stop"></i></button>{/if}
    </div>
  </article>
{:else}
  <p class="none">Nothing runs yet. weft asks before it runs a command.</p>
{/each}
{#if processes.length}<button class="link" onclick={onedit}>Change the commands</button>{/if}
{#if checks}<ChecksList {checks} bind:chosen bind:proposed {seeker} {onseek} onchoose={onchecks} onrun={() => oncheck(true)} onstop={() => oncheck(false)} {onerror} />{/if}

<style>
  .top { display: flex; align-items: center; height: 40px; padding: 0 8px 0 12px; }
  .top .icon { color: var(--ink); }
  h2 { flex: 1; margin: 0; font-size: 13px; font-weight: 600; color: var(--ink-hi); }
  article { display: flex; flex-direction: column; gap: 4px; padding: 6px 12px 14px; }
  .name { display: flex; align-items: center; gap: 8px; }
  b { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-hi); font-weight: 600; }
  .says { flex: 0 1 auto; min-width: 0; max-width: 50%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-3); }
  .says.up { color: var(--ink); }
  .says.failed { color: var(--madder); }
  code { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: 12px/18px var(--mono); user-select: text; }
  p { margin: 0; color: var(--ink-3); overflow-wrap: anywhere; user-select: text; }
  .addr { color: var(--ink-2); text-decoration: underline var(--edge); text-underline-offset: 2px; }
  .addr:hover { color: var(--ink-hi); text-decoration-color: var(--ink-hi); }
  .why { color: var(--ink); }
  .none { padding: 0 12px; }
  .do { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; margin-top: 4px; }
  .space { flex: 1; }
  .icon { display: grid; place-items: center; width: 24px; height: 24px; flex: none; border-radius: 2px; }
  .icon:hover:enabled { background: var(--hover-2); }
  button:disabled { opacity: 0.4; cursor: default; }
  .plain, .go { height: 28px; padding: 0 13px; border-radius: 2px; }
  .plain { border: 1px solid var(--edge); }
  .plain:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  .go { background: var(--blue); color: var(--on); font-weight: 600; }
  .go:hover:enabled { background: var(--blue-hover); }
  .link { min-height: 24px; margin: 8px 12px; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .link:hover { text-decoration: underline; }
</style>
