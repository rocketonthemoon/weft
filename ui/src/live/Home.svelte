<script lang="ts">
  import type { Snippet } from "svelte";
  import type { About, Project } from "./api.ts";

  let { bare = false, projects, about, agent, busy, onopen, onstart, onchoose, ondesign, onagents, running }: {
    bare?: boolean; // its tab stands in the row above
    projects: Project[]; about: About[]; agent: string; busy: boolean;
    onopen: (folder: string) => void; onstart: (folder: string, text: string) => void; onchoose: () => void; ondesign: () => void; onagents: () => void;
    running: Snippet; // the field for the address of an app that already runs
  } = $props();

  const few = 8;
  let picked = $state(0);
  let text = $state("");
  let searching = $state(false);
  let query = $state("");
  let all = $state(false);

  const at = $derived(projects.find((p) => p.id === picked) ?? projects[0]);
  const facts = $derived(new Map(about.map((a) => [a.id, a])));
  const now = $derived(at && facts.get(at.id));
  const found = $derived(projects.filter((p) => `${p.name} ${p.folder}`.toLowerCase().includes(query.trim().toLowerCase())));
  const listed = $derived(all || query.trim() ? found : found.slice(0, few));

  function when(ms: number) {
    const day = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
    const then = new Date(ms);
    const days = Math.round((day(new Date()) - day(then)) / 86400000);
    if (days <= 0) return "Today";
    if (days === 1) return "Yesterday";
    if (days < 7) return `${days} days ago`;
    return then.toLocaleDateString(undefined, { day: "numeric", month: "short", year: then.getFullYear() === new Date().getFullYear() ? undefined : "numeric" });
  }
  const start = () => { if (!busy && !now?.gone) onstart(at?.folder ?? "", text); };
</script>

<section class="home" aria-label="Welcome">
  {#if !bare}<div class="tabs"><span class="tab"><i aria-hidden="true" class="codicon codicon-home"></i>Welcome</span></div>{/if}
  <div class="scroll">
    <div class="in">
      <h2 class="big">weft</h2>
      <p class="sub">Run a project and see every page live on the canvas</p>

      <form class="ask" onsubmit={(e) => { e.preventDefault(); start(); }}>
        <label class="sr" for="wish">What should happen with the project</label>
        <textarea id="wish" rows="1" bind:value={text} placeholder="Run it and show me every page" onkeydown={(e) => { if (e.key === "Enter" && !e.shiftKey && !e.isComposing) { e.preventDefault(); start(); } }}></textarea>
        <div class="line">
          {#if at}
            <span class="which"><i aria-hidden="true" class="codicon codicon-folder"></i>
              <select aria-label="Project" value={at.id} onchange={(e) => (picked = Number(e.currentTarget.value))}>{#each projects as p (p.id)}<option value={p.id}>{p.name}</option>{/each}</select><i aria-hidden="true" class="codicon codicon-chevron-down"></i></span>
          {:else}<button type="button" class="which" disabled={busy} onclick={onchoose}><i aria-hidden="true" class="codicon codicon-folder"></i>Choose a folder</button>{/if}
          <span class="note">weft asks before it runs a new command.</span>
          <button class="send" title="Start (Enter)" disabled={busy || now?.gone}>Start</button>
        </div>
      </form>

      <div class="cols">
        <div>
          <h3>Start</h3>
          <div class="way"><button class="do" disabled={busy} onclick={onchoose}><i aria-hidden="true" class="codicon codicon-folder-opened"></i><span>Open a folder</span></button>{#if !projects.length}<small>A project on this computer. Its files stay where they are.</small>{/if}</div>
          <div class="way"><button class="do" disabled={busy} title="Draw freely, without an app. You choose the folder where it is saved." onclick={ondesign}><i aria-hidden="true" class="codicon codicon-symbol-color"></i><span>New design</span></button>{#if !projects.length}<small>Draw screens without an app, in a folder you choose.</small>{/if}</div>
          {#if projects.length > 1}<button class="do" aria-expanded={searching} onclick={() => { searching = !searching; query = ""; }}><i aria-hidden="true" class="codicon codicon-search"></i><span>Search projects</span></button>{/if}
          {#if !agent}<div class="way"><button class="do" onclick={onagents}><i aria-hidden="true" class="codicon codicon-sparkle"></i><span>Add an agent</span></button><small>It changes the project when you ask for it.</small></div>{/if}
          <div class="own"><i aria-hidden="true" class="codicon codicon-globe"></i>{@render running()}</div>

          {#if projects.length}
            <h3 class="next">Recent</h3>
            {#if searching}<input class="find" {@attach (e) => e.focus()} aria-label="Search projects" placeholder="Name or folder" bind:value={query} spellcheck="false" onkeydown={(e) => { if (e.key === "Escape") { searching = false; query = ""; } else if (e.key === "Enter" && listed[0]) onopen(listed[0].folder); }} />{/if}
            <div class="recent">
              {#each listed as p (p.id)}
                {@const a = facts.get(p.id)}
                <button class="one" class:gone={a?.gone} disabled={busy || a?.gone} title={a?.gone ? `${p.folder} is not there now` : `Open ${p.folder}`} onclick={() => onopen(p.folder)}>
                  <span class="name">{p.name}</span><span class="path"><bdi>{a?.place ?? p.folder}</bdi></span><span class="kind">{a?.gone ? "Not found" : a?.kinds.join(", ")}</span><span class="when">{when(p.openedAt)}</span>
                </button>
              {:else}<p class="none">No project has “{query.trim()}” in its name or folder.</p>{/each}
            </div>
            {#if !query.trim() && found.length > few}<button class="do more" onclick={() => (all = !all)}><span>{all ? "Show fewer" : `Show all ${found.length}`}</span></button>{/if}
          {/if}
        </div>

        {#if at && now}
          <div class="facts">
            <h3>{at.name}</h3>
            {#if now.gone}<p class="none">Its folder is not at {now.place} now. It was moved, renamed or deleted. If you moved it, open it from its new place.</p>
            {:else}
              <dl>
                {#if now.branch}<dt>Branch</dt><dd><i aria-hidden="true" class="codicon codicon-git-branch"></i><span>{now.branch}</span></dd>{/if}
                {#if now.reads.length}<dt>Found in</dt>{#each now.reads.slice(0, 4) as f (f)}<dd><i aria-hidden="true" class="codicon codicon-file"></i><span title={f}>{f}</span></dd>{/each}{/if}
                {#if now.commands.length}<dt>Starts with</dt>{#each now.commands.slice(0, 4) as c, i (i)}<dd><code title={c}>{c}</code></dd>{/each}{/if}
              </dl>
              <p class="none">{now.reads.length ? "You see the commands before they run for the first time." : now.kinds.includes("Design") ? "It has designs. weft found no app to start in it." : `weft found no file that says how it starts. ${agent || "Your agent"} can work it out.`}</p>
            {/if}
          </div>
        {/if}
      </div>
    </div>
  </div>
</section>

<style>
  .home { position: absolute; inset: 0; z-index: 1; display: flex; flex-direction: column; background: var(--bg); container-type: inline-size; }
  .tabs { display: flex; flex: none; height: 35px; background: var(--panel); box-shadow: inset 0 -1px 0 var(--line); }
  .tab { display: flex; align-items: center; gap: 6px; padding: 0 10px; background: var(--bg); color: var(--ink-hi); border-right: 1px solid var(--line); box-shadow: inset 0 1px 0 var(--blue); }
  .scroll { flex: 1; min-height: 0; overflow: auto; padding: 48px 48px 32px; }
  .in { max-width: 840px; margin: 0 auto; }
  .big { margin: 0; font-size: 36px; line-height: 44px; font-weight: 300; }
  .sub { margin: 0; font-size: 18px; line-height: 24px; color: var(--ink-3); }
  h3 { margin: 0 0 8px; font-size: 18px; line-height: 24px; font-weight: 400; overflow-wrap: anywhere; }
  h3.next { margin-top: 24px; }

  .ask { margin: 24px 0 32px; background: var(--field); border: 1px solid var(--edge); border-radius: 2px; }
  .ask:focus-within { border-color: var(--blue); }
  textarea { display: block; width: 100%; max-height: 200px; padding: 8px 10px; border: 0; outline: 0; resize: none; field-sizing: content; background: none; color: var(--ink); font: inherit; user-select: text; }
  textarea::placeholder, .find::placeholder { color: var(--ink-3); opacity: 1; }
  .line { display: flex; align-items: center; gap: 10px; padding: 2px 4px 4px 10px; }
  .which { display: inline-flex; align-items: center; gap: 4px; min-width: 0; flex: none; max-width: 50%; height: 24px; }
  button.which:hover { color: var(--ink-hi); }
  .which > .codicon-chevron-down { flex: none; margin-left: -20px; font-size: 14px; pointer-events: none; }
  select { appearance: none; min-width: 0; field-sizing: content; height: 24px; padding: 0 20px 0 0; border: 0; background: none; color: inherit; font: inherit; cursor: pointer; text-overflow: ellipsis; }
  option { background: var(--field); }
  .note { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 12px; color: var(--ink-3); }
  .send { flex: none; height: 26px; padding: 0 14px; border-radius: 2px; background: var(--blue); color: var(--on); }
  .send:hover:enabled { background: var(--blue-hover); }
  button:disabled { opacity: 0.5; cursor: default; }

  .cols { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 268px); gap: 48px; align-items: start; }
  .way { display: flex; flex-wrap: wrap; align-items: center; column-gap: 12px; }
  small { font-size: 12px; color: var(--ink-3); }
  .do { display: flex; flex: none; align-items: center; gap: 8px; height: 24px; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .do:hover:enabled span { text-decoration: underline; }
  .own { display: flex; align-items: center; gap: 8px; margin-top: 4px; }
  .own > i { color: var(--ink-hi); }
  .find { width: 100%; height: 26px; margin-bottom: 6px; padding: 0 6px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink); font: inherit; user-select: text; }
  .recent { margin: 0 -8px; }
  .one { display: grid; grid-template-columns: minmax(72px, 1fr) minmax(0, 1.6fr) minmax(0, 88px) 78px; gap: 12px; width: 100%; height: 26px; align-items: center; padding: 0 8px; text-align: left; color: var(--ink-3); }
  .one span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .one:hover:enabled { background: var(--hover); }
  .one .name { color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .one .path { direction: rtl; text-align: left; } /* the end of a path says more than its start */
  .one.gone { opacity: 1; }
  .one.gone .name { color: inherit; }
  .one.gone .kind { color: var(--weld); }
  .when { text-align: right; }
  .none { margin: 8px 0 0; font-size: 12px; line-height: 16px; color: var(--ink-3); }
  .recent .none { margin: 4px 8px; }

  dl { display: grid; grid-template-columns: 72px minmax(0, 1fr); gap: 0 8px; margin: 0; line-height: 22px; }
  dt { grid-column: 1; color: var(--ink-3); }
  dd { display: flex; align-items: center; gap: 6px; grid-column: 2; min-width: 0; margin: 0; user-select: text; }
  dd span, dd code { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  code { font: 12px/22px var(--mono); }

  @container (max-width: 720px) {
    .scroll { padding: 32px 24px; }
    .cols { grid-template-columns: minmax(0, 1fr); gap: 24px; }
  }
  @container (max-width: 520px) { .one { grid-template-columns: minmax(0, 1fr) 88px; } .one span:nth-child(2), .one .kind { display: none; } }
</style>
