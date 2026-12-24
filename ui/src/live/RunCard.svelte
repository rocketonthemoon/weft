<script lang="ts">
  // What would run, for the person to read, change and approve. Nothing runs before that.
  import type { Process } from "./api.ts";

  let { name, plan, busy, from = "weft", onrun, onagent, oncancel }: { name: string; plan: Process[]; busy: boolean; from?: "weft" | "agent" | "you"; onrun: (list: Process[]) => void; onagent: () => void; oncancel?: () => void } = $props();

  const blank = (): Process => ({ id: "", name: "App", command: "", dir: "", pages: true });
  // svelte-ignore state_referenced_locally
  let list = $state<Process[]>(plan.length ? plan.map((p) => ({ ...p })) : [blank()]);
  // svelte-ignore state_referenced_locally
  const known = plan.length > 0;
  const ready = $derived(list.length > 0 && list.every((p) => p.static || p.command.trim()));

  function edited(p: Process) {
    p.means = ""; // the core looks it up again
  }

  function submit(e: SubmitEvent) {
    e.preventDefault();
    if (ready && !busy) onrun($state.snapshot(list));
  }
</script>

<form class="card" onsubmit={submit} aria-label="Run {name}">
  <h2>{from === "you" ? `What ${name} runs` : known ? `Run ${name}` : `How does ${name} start?`}</h2>
  <p>{known ? from === "agent" ? "Your agent proposes this. Read it before you run it." : from === "you" ? "What runs now stops first." : "weft read the project and found this. Change it if it is wrong." : "weft could not tell from the files. Type what you type in a terminal."}</p>
  {#each list as p, i (p)}
    <div class="process">
      <div class="top">
        <strong>{p.name}</strong>
        {#if p.dir}<span class="dir">in {p.dir}</span>{/if}
        {#if list.length > 1}
          <label><input type="checkbox" bind:checked={p.pages} /> Show its pages</label>
          <button type="button" class="icon" aria-label="Leave out {p.name}" title="Leave out" onclick={() => list.splice(i, 1)}><i aria-hidden="true" class="codicon codicon-close"></i></button>
        {/if}
      </div>
      {#if p.static}
        <p class="note">Only files. weft shows the folder itself, so no command is needed.</p>
      {:else}
        {#if p.setup}<p class="note">First, because it is not installed yet: <code>{p.setup}</code></p>{/if}
        <input class="command" aria-label="Command of {p.name}" bind:value={p.command} oninput={() => edited(p)} spellcheck="false" autocomplete="off" placeholder="npm run dev" />
        {#if p.means}<p class="note">Runs <code>{p.means}</code></p>{/if}
      {/if}
    </div>
  {/each}
  {#if !known}<button type="button" class="link" onclick={onagent}>Let your agent find out</button>{/if}
  <footer>
    <button type="button" class="second" onclick={() => list.push({ ...blank(), name: "Command", pages: list.length === 0 })}>Add a command</button>
    <span class="gap"></span>
    <div class="end">
      {#if oncancel}<button type="button" class="second" onclick={oncancel}>Cancel</button>{/if}
      <button class="go" disabled={!ready || busy}>{busy ? "Starting" : "Run"}</button>
    </div>
  </footer>
  {#if !list.every((p) => p.static)}<p class="note">These commands run on your computer with your rights. weft asks again when they change.</p>{/if}
</form>

<style>
  .card { box-sizing: border-box; width: min(520px, 100%); padding: 20px; background: #202020; border: 1px solid #454545; border-radius: 4px; box-shadow: 0 0 8px 2px rgb(0 0 0 / 36%); text-align: left; }
  h2 { margin: 0; font-size: 18px; line-height: 24px; font-weight: 400; color: var(--ink-hi); }
  p { margin: 4px 0 0; color: var(--ink-3); }
  .process { margin-top: 16px; }
  .top { display: flex; align-items: center; gap: 8px; min-height: 22px; }
  .dir { color: var(--ink-3); }
  label { display: flex; align-items: center; gap: 4px; margin-left: auto; }
  label input { accent-color: var(--blue); margin: 0; }
  .icon { display: grid; place-items: center; width: 22px; height: 22px; border-radius: 5px; }
  .icon:hover { background: rgb(90 93 94 / 31%); }
  .command { width: 100%; height: 28px; margin-top: 4px; padding: 0 8px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: 12px var(--mono); user-select: text; }
  code { font: 12px var(--mono); color: var(--ink); overflow-wrap: anywhere; user-select: text; }
  .link { margin-top: 10px; color: #4daafc; }
  .link:hover { text-decoration: underline; }
  .gap { flex: 1; }
  footer { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 20px; }
  .end { display: flex; gap: 8px; margin-left: auto; }
  footer button { height: 26px; padding: 0 14px; border-radius: 2px; }
  .second { background: var(--field); border: 1px solid var(--line-2); }
  .second:hover { background: var(--line-2); }
  .go { background: var(--blue); color: #fff; }
  .go:hover { background: var(--blue-hover); }
  .go:disabled { background: var(--field); color: var(--ink-3); cursor: default; }
  footer + .note { margin-top: 12px; }
</style>
