<script lang="ts">
  // The threads of the project: as a column beside the one that is open, or as a menu where there is no room for it.
  import type { Agents, Thread } from "./agents.svelte.ts";
  import { listKeys } from "./menu.ts";

  let { agents, unsent, onpick, onshut, onleave, onerror }: {
    agents: Agents; unsent: Set<string>; onerror: (e: unknown) => void;
    onpick: (thread: string) => void; // empty: the one that is being made
    onshut?: () => void; onleave?: () => void; // only of the column
  } = $props();

  let words = $state("");
  let sure = $state(""); // the thread whose bin was pressed
  const waits: Record<Thread["status"], string> = { starting: "Starting", idle: "", working: "Working", checking: "Checking", asking: "Asks you", signin: "Sign in", broken: "Problem" };
  const agentName = (id: string) => agents.list.find((a) => a.id === id)?.name ?? "Removed agent";
  const open = (x: Thread) => (x.files.length === 1 ? "1 file" : `${x.files.length} files`);
  const busy = (x: Thread) => ["working", "asking"].includes(x.status);
  const remove = (id: string) => { sure = ""; agents.ask("POST", "/live/threads/remove", { thread: id }).catch(onerror); };
  const coming = $derived(agents.making && (!agents.open || unsent.has("")) ? agents.making : null);
  const sought = $derived(words.trim().toLowerCase());
  const shown = $derived(agents.threads.filter((x) => (x.title || x.id === agents.open || unsent.has(x.id)) && (!sought || `${x.title || "New thread"} ${agentName(x.agent)}`.toLowerCase().includes(sought))));

  let rows = $state<HTMLElement>();
  /** From the search into the list, and Escape empties it first. */
  function keys(e: KeyboardEvent) {
    if (e.key === "ArrowDown") rows?.querySelector<HTMLElement>(".pick")?.focus();
    else if (e.key !== "Escape") return;
    else if (words) words = "";
    else onleave?.();
    e.preventDefault();
    e.stopPropagation();
  }

  function when(ms: number) {
    const min = Math.round((Date.now() - ms) / 60000);
    return min < 1 ? "now" : min < 60 ? `${min} min` : min < 1440 ? `${Math.round(min / 60)} h` : new Date(ms).toLocaleDateString(undefined, { day: "numeric", month: "short" });
  }
</script>

{#snippet list()}
  <!-- From the first moment, so that the others do not move when it is there. -->
  {#if coming && !sought}<div class="item two" class:on={!agents.open}><button class="pick" onclick={() => onpick("")}><span>New thread<small>{agentName(coming.agent)}</small></span><small>{unsent.has("") ? "Not sent" : "Starting"}</small></button></div>{/if}
  {#each shown as x (x.id)}
    {#if sure === x.id}
      <!-- svelte-ignore a11y_autofocus -->
      <div class="item sure" role="group" aria-label="Delete this thread?"><span>Delete this thread?{#if x.files.length}<small>{open(x)} {x.files.length === 1 ? "is" : "are"} not reviewed. {x.files.length === 1 ? "It stays as it is." : "They stay as they are."}</small>{/if}</span><button class="choose" onclick={() => remove(x.id)}>Delete</button><button class="choose" autofocus onclick={() => (sure = "")}>Cancel</button></div>
    {:else}
      <div class="item two" class:on={x.id === agents.open}>
        <button class="pick" aria-current={x.id === agents.open || undefined} title={[x.title || "New thread", agentName(x.agent), x.files.length ? `${open(x)} to review` : ""].filter(Boolean).join(" · ")} onclick={() => onpick(x.id)}><span>{x.title || "New thread"}<small>{agentName(x.agent)}{x.files.length ? `, ${open(x)} to review` : ""}</small></span><small class:calls={x.status === "asking" || x.status === "signin"} class:bad={x.status === "broken"}>{waits[x.status] || (x.goal?.paused ? "Goal paused" : unsent.has(x.id) ? "Not sent" : x.turns ? `Done · ${when(x.updated)}` : when(x.updated))}</small></button>
        <button class="icon" aria-label="Delete {x.title || 'thread'}" disabled={busy(x)} title={busy(x) ? "Stop the agent first" : "Delete. Your files stay as they are."} onclick={() => (sure = x.id)}><i aria-hidden="true" class="codicon codicon-trash"></i></button>
      </div>
    {/if}
  {:else}{#if sought}<p>No thread has that in its name.</p>{:else if !coming}<p>No threads in this project yet.</p>{/if}{/each}
{/snippet}

{#if onshut}
  <section class="column" aria-label="Threads">
    <div class="head"><h2>Threads</h2><button class="icon" data-stays aria-label="Threads" title="Hide the threads" aria-expanded="true" onclick={onshut}><i aria-hidden="true" class="codicon codicon-list-unordered"></i></button></div>
    <input type="search" aria-label="Search threads" placeholder="Search threads" spellcheck="false" bind:value={words} onkeydown={keys} />
    <div class="rows" bind:this={rows} use:listKeys={() => onleave?.()}>{@render list()}</div>
  </section>
{:else}{@render list()}{/if}

<style>
  /* Three lines are the seam to the thread. The one that is open lies over it. */
  .column { grid-area: 2 / 2; display: flex; flex-direction: column; min-width: 0; min-height: 0; padding-left: 13px; background: var(--seam-down) 0 0 / 13px 100% no-repeat var(--panel); }
  .head { display: flex; align-items: center; height: 40px; flex: none; padding: 0 10px 0 8px; }
  h2 { flex: 1; margin: 0; font-size: inherit; font-weight: 600; color: var(--ink-hi); }
  .column > input { flex: none; height: 28px; margin: 0 10px 8px 8px; padding: 0 8px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: inherit; user-select: text; }
  .rows { flex: 1; min-height: 0; margin-left: -13px; padding-left: 13px; overflow: hidden auto; scrollbar-width: none; }
  .column .two { min-height: 44px; }
  .column .two.on, .column .sure { width: auto; margin-left: -13px; padding-left: 13px; }
  .column .two .pick { height: 44px; }
  .column .two .icon { top: 10px; right: 10px; }
  /* The name has the whole line, and how it is doing stands below it. */
  .column .pick > small { position: absolute; right: 10px; bottom: 5px; line-height: 16px; }
  .column .pick span small { padding-right: 84px; }
  .column .two:hover .pick > small, .column .two:has(.icon:focus-visible) .pick > small { visibility: hidden; }
  p { margin: 0; padding: 4px 8px; color: var(--ink-3); }
  small { font-size: 12px; color: var(--ink-3); }
  .item.on small { color: inherit; }
  small.calls, .item.on small.calls { color: var(--weld); }
  small.bad, .item.on small.bad { color: var(--madder); }
  .choose { min-height: 28px; padding: 0 13px; border: 1px solid var(--edge); border-radius: 2px; }
  .icon { display: grid; place-items: center; flex: none; width: 24px; height: 24px; border-radius: 2px; color: var(--ink-3); }
  .icon:disabled { opacity: 0.4; cursor: default; }
  .icon:hover:enabled { background: var(--hover-2); }
  .item { display: flex; align-items: center; gap: 6px; width: 100%; min-height: 26px; }
  .item:hover { background: var(--hover-2); }
  .item.on { background: var(--raised); color: var(--ink-hi); }
  .pick { display: flex; flex: 1; min-width: 0; align-items: center; gap: 8px; padding: 0 8px; text-align: left; }
  .pick > span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .pick > small { flex: none; white-space: nowrap; }
  .two { position: relative; }
  .two .pick { height: 40px; }
  .two .pick span { line-height: 18px; }
  .two span small, .sure small { display: block; overflow: hidden; text-overflow: ellipsis; line-height: 16px; }
  .two .icon { position: absolute; right: 4px; top: 8px; opacity: 0; pointer-events: none; background: var(--over); }
  .two.on .icon { background: var(--raised); }
  .two:hover .icon, .two .icon:focus-visible { opacity: 1; pointer-events: auto; z-index: 1; background: var(--raised); }
  .two:hover .pick, .two:has(.icon:focus-visible) .pick { padding-right: 34px; }
  .column .two:hover .pick, .column .two:has(.icon:focus-visible) .pick { padding-right: 40px; }
  .two:hover .icon:disabled, .two .icon:focus-visible:disabled { opacity: 0.4; }
  .sure { flex-wrap: wrap; padding: 6px 8px; background: var(--over); }
  .sure > span { flex: 1 0 100%; }
  .sure small { white-space: normal; }
</style>
