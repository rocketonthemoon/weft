<script lang="ts">
  import type { Snippet } from "svelte";
  import State from "./State.svelte";
  import type { About, Project } from "./api.ts";

  let { projects, about, agent, agents, busy, onopen, onstart, onchoose, ondesign, onagents, running }: {
    projects: Project[]; about: About[]; agent: string; agents: number; busy: boolean;
    onopen: (folder: string) => void; onstart: (folder: string, text: string) => void; onchoose: () => void; ondesign: () => void; onagents: () => void;
    running: Snippet; // the field for the address of an app that already runs
  } = $props();

  // As many columns as there is room for. The first is the chosen project.
  let wide = $state(0);
  const n = $derived(Math.max(2, Math.min(7, Math.floor((wide - 77) / 236))));
  const col = $derived(Math.max(200, (wide - 77) / n));
  const few = $derived(2 * (n - 1));
  let picked = $state(0);
  let text = $state("");
  let searching = $state(false);
  let query = $state("");
  let all = $state(false);

  const at = $derived(projects.find((p) => p.id === picked) ?? projects[0]);
  const facts = $derived(new Map(about.map((a) => [a.id, a])));
  const now = $derived(at && facts.get(at.id));
  const found = $derived(projects.filter((p) => `${p.name} ${p.folder}`.toLowerCase().includes(query.trim().toLowerCase())));
  const others = $derived(found.filter((p) => p.id !== at?.id));
  const listed = $derived(all || query.trim() ? others : others.slice(0, few));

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

<!-- The projects are the warp, the wish goes across. -->
<section class="home" aria-label="Welcome" bind:clientWidth={wide} style:--col="{col}px" style:--address="{col - 44}px">
  <div class="cloth" class:narrow={n < 5}>
    {#each { length: n - 1 } as _, i (i)}{#if at || i}<i class="warp" class:low={n < 5 || !i} style:left="{34 + (i + 1) * col}px"></i>{/if}{/each}
    <div class="head">
      <h2 class="big">weft</h2>
      <p class="sub">Run a project and see every page live on the canvas</p>
      <div class="ways">
        <div class="way"><i aria-hidden="true" class="codicon codicon-folder"></i><button class="do" disabled={busy} onclick={onchoose}>Open a folder</button><span>A project on this computer. Its files stay where they are.</span></div>
        <div class="way"><i aria-hidden="true" class="codicon codicon-edit"></i><button class="do" disabled={busy} title="Draw freely, without an app. You choose the folder where it is saved." onclick={ondesign}>New design</button><span>Draw screens without an app, in a folder you choose.</span></div>
        {#if projects.length > 1}<div class="way"><i aria-hidden="true" class="codicon codicon-search"></i><button class="do" aria-expanded={searching} onclick={() => { searching = !searching; query = ""; }}>Search projects</button><span>By name or folder, in all {projects.length}.</span></div>
        {:else if !agent}<div class="way"><i aria-hidden="true" class="codicon codicon-sparkle"></i><button class="do" onclick={onagents}>{agents ? "Choose your usual agent" : "Add an agent"}</button><span>It changes the project when you ask for it.</span></div>{/if}
      </div>
    </div>

    <div class="across">
      <form class="ask" onsubmit={(e) => { e.preventDefault(); start(); }}>
        <div class="wish"><label class="sr" for="wish">What should happen with the project</label>
          <textarea spellcheck="false" id="wish" rows="1" bind:value={text} placeholder="Run it and show me every page" onkeydown={(e) => { if (e.key === "Enter" && !e.shiftKey && !e.isComposing) { e.preventDefault(); start(); } }}></textarea>
          <button class="send" title={now?.gone ? "This project folder could not be found" : "Start (Enter)"} disabled={busy || now?.gone}>Start</button></div>
        <div class="line">
          {#if at}
            <span class="which"><i aria-hidden="true" class="codicon codicon-folder"></i>
              <select aria-label="Project" title={at.name} value={at.id} onchange={(e) => (picked = Number(e.currentTarget.value))}>{#each projects as p (p.id)}<option value={p.id}>{p.name}</option>{/each}</select><i aria-hidden="true" class="codicon codicon-chevron-down"></i></span>
          {:else}<button type="button" class="which" disabled={busy} onclick={onchoose}><i aria-hidden="true" class="codicon codicon-folder"></i>Choose a folder</button>{/if}
          <span class="note">weft asks before it runs a new command.</span>
        </div>
      </form>
    </div>

    <div class="recent" class:empty={!at}>
      {#if at}
        <div class="chosen">
          {@render one(at)}
          {#if now}
            <div class="facts">
              {#if now.gone}<p>Its folder is not at {now.place} now. It was moved, renamed or deleted. If you moved it, open it from its new place.</p>
              {:else}
                <dl>
                  {#if now.branch}<dt>Branch</dt><dd><i aria-hidden="true" class="codicon codicon-git-branch"></i><span title={now.branch}>{now.branch}</span></dd>{/if}
                  {#if now.reads.length}<dt>Found in</dt>{#each now.reads.slice(0, 4) as f (f)}<dd><i aria-hidden="true" class="codicon codicon-file"></i><code title={f}>{f}</code></dd>{/each}{/if}
                  {#if now.commands.length}<dt>Starts with</dt>{#each now.commands.slice(0, 4) as c, i (i)}<dd><i aria-hidden="true" class="codicon codicon-terminal"></i><code title={c}>{c}</code></dd>{/each}{/if}
                </dl>
                {#if !now.reads.length}<p>{now.kinds.includes("Design") ? "It has designs. weft found no app to start in it." : `weft found no file that says how it starts. ${agent || "Your agent"} can work it out.`}</p>{/if}
                <button class="open" title="Open {at.name}" disabled={busy} onclick={() => onopen(at.folder)}>Open {at.name}</button>
              {/if}
            </div>
          {/if}
        </div>
      {/if}
      {#if projects.length > 1}
        {#if searching}<input class="find" {@attach (e) => e.focus()} aria-label="Search projects" placeholder="Name or folder" bind:value={query} spellcheck="false" onkeydown={(e) => { if (e.key === "Escape") { searching = false; query = ""; } else if (e.key === "Enter" && found[0] && !busy && !facts.get(found[0].id)?.gone) onopen(found[0].folder); }} />
        {:else}<h3>Recent</h3>{/if}
      {/if}
      <div class="rest">
        {#each listed as p (p.id)}{@render one(p)}{:else}{#if query.trim() && !found.length}<p>No project has “{query.trim()}” in its name or folder.</p>{/if}{/each}
      </div>
      <div class="more">
        {#if !query.trim() && others.length > few}<button onclick={() => (all = !all)}>{all ? "Show fewer" : `Show all ${projects.length}`}</button>{/if}
        {#if !agent && projects.length > 1}<button title="It changes the project when you ask for it." onclick={onagents}>{agents ? "Choose your usual agent" : "Add an agent"}</button>{/if}
        {@render running()}
      </div>
    </div>
  </div>
</section>

{#snippet one(p: Project)}
  {@const a = facts.get(p.id)}
  <button class="one" class:gone={a?.gone} disabled={busy || a?.gone} title={a?.gone ? `${p.folder} is not there now` : `Open ${p.folder}`} onclick={() => onopen(p.folder)}>
    <span class="name">{p.name}</span><span class="path"><bdi>{a?.place ?? p.folder}</bdi></span><span class="last"><span class="kind">{#if a?.gone}<State is="failed" />Not found{:else}{a?.kinds.join(", ") || "Project"}{/if}</span><span class="when">{when(p.openedAt)}</span></span>
  </button>
{/snippet}

<style>
  .home { position: absolute; inset: 0; z-index: 1; overflow: hidden auto; background: var(--panel); }
  .cloth { position: relative; display: flex; flex-direction: column; min-height: 100%; }
  .warp { position: absolute; top: 0; bottom: 0; width: 9px; background: var(--seam-down) -2px 0 / 13px 100%; }
  .warp.low { top: 311px; }
  .head { position: relative; height: 204px; flex: none; }
  .big { position: absolute; left: 56px; top: 46px; margin: 0; font-size: 84px; line-height: 92px; font-weight: 300; letter-spacing: -2.5px; color: var(--ink-hi); font-variation-settings: "opsz" 32; }
  .sub { position: absolute; left: 60px; top: 138px; margin: 0; font-size: 17px; line-height: 25px; color: var(--ink); font-variation-settings: "opsz" 32; letter-spacing: -0.08px; }
  .ways { position: absolute; left: calc(43px + 2 * var(--col)); right: 0; top: 60px; display: flex; }
  .way { display: flex; flex-direction: column; align-items: flex-start; gap: 6px; width: var(--col); padding: 0 28px 0 16px; color: var(--ink-3); }
  .way i { font-size: 20px; color: var(--ink-hi); }
  .do { margin-top: 4px; font-size: 15px; font-weight: 600; color: var(--ink-hi); text-align: left; }
  .do:hover:enabled { text-decoration: underline; text-underline-offset: 3px; }
  .narrow .head { display: flex; flex-direction: column; height: auto; padding: 46px 16px 24px 43px; }
  .narrow .big { position: static; margin-left: 13px; }
  .narrow .sub { position: static; margin: 8px 0 20px 17px; }
  .narrow .ways { position: static; flex-wrap: wrap; row-gap: 16px; }
  .narrow .way { width: auto; flex: 1 1 190px; padding: 0 16px 0 17px; }
  .narrow .warp { display: none; }

  .across { position: relative; background: var(--seam-across) 3px 45px / 100% 13px no-repeat; }
  .ask { position: relative; width: calc(100% - 80px); max-width: calc(100% - 80px); margin-left: 40px; padding: 16px 16px 11px; background: var(--over); box-shadow: 0 -3px var(--panel), 3px 0 var(--panel), -3px 0 var(--panel); }
  .wish { display: flex; align-items: center; min-height: 48px; padding: 0 8px 0 14px; border: 1px solid var(--edge-2); border-radius: 2px; background: var(--field); }
  .wish:focus-within { border-color: var(--ink-hi); }
  textarea { flex: 1; min-width: 0; max-height: 200px; padding: 10px 0; border: 0; outline: 0; resize: none; field-sizing: content; background: none; color: var(--ink-hi); font: inherit; font-size: 17px; line-height: 25px; user-select: text; }
  textarea::placeholder { color: var(--ink-3); opacity: 1; }
  .wish:focus-within textarea::placeholder, .find::placeholder { color: var(--ink-3); opacity: 1; }
  .send { flex: none; height: 32px; padding: 0 18px; border-radius: 2px; background: var(--blue); color: var(--on); font-size: 17px; font-weight: 600; }
  .send:hover:enabled { background: var(--blue-hover); }
  .line { display: flex; align-items: center; gap: 21px; height: 19px; margin-top: 10px; }
  .which { display: inline-flex; align-items: center; gap: 7px; min-width: 0; flex: none; max-width: 50%; font-weight: 600; color: var(--ink-hi); }
  .which > .codicon-chevron-down { flex: none; margin-left: -23px; font-size: 14px; color: var(--ink-2); pointer-events: none; }
  select { display: block; appearance: none; min-width: 0; max-width: 100%; field-sizing: content; height: 19px; line-height: 19px; padding: 0 23px 0 0; overflow: hidden; border: 0; background: none; color: inherit; font: inherit; cursor: pointer; text-overflow: ellipsis; white-space: nowrap; }
  option { background: var(--over); }
  .note { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-2); }
  button:disabled { cursor: default; }
  .send:disabled { background: var(--panel); color: var(--off); }

  .recent { position: relative; display: grid; flex: 1; grid-template: 52px auto 1fr / min(calc(var(--col) - 10px), 100%) minmax(0, 1fr); padding-left: 40px; }
  .recent::before { position: absolute; left: calc(30px + var(--col)); right: 0; top: 0; height: 3px; background: var(--panel); content: ""; }
  .chosen { grid-area: 1 / 1 / 4 / 2; padding: 52px 15px 24px 19px; background: var(--over); }
  h3, .find { grid-area: 1 / 2; margin: 20px 0 0 29px; }
  h3 { font-size: 13px; font-weight: 600; line-height: 19px; color: var(--ink-hi); }
  .find { width: min(218px, calc(100% - 45px)); height: 28px; margin-top: 14px; padding: 0 10px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink); font: inherit; user-select: text; }
  .rest { grid-area: 2 / 2; display: grid; grid-template-columns: repeat(auto-fill, minmax(min(200px, 100%), var(--col))); grid-auto-rows: 170px; min-height: 324px; padding-left: 13px; }
  .rest .one { margin-left: 16px; }
  .empty { display: block; padding: 0; }
  .empty .rest { display: none; }
  .empty .more { padding: 24px 16px 24px 59px; }
  .one { display: flex; flex-direction: column; align-self: start; gap: 4px; width: min(calc(var(--col) - 44px), calc(100% - 16px)); text-align: left; color: var(--ink-3); }
  .chosen .one { width: 100%; color: var(--ink-2); }
  .one > span { max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .name { font-size: 20px; line-height: 26px; font-weight: 500; color: var(--ink-hi); font-variation-settings: "opsz" 32; }
  .one:hover:enabled .name { text-decoration: underline; text-decoration-thickness: 1px; text-underline-offset: 4px; }
  .path { direction: rtl; font: 12px/19px var(--mono); } /* the end of a path says more than its start */
  .last { display: flex; justify-content: space-between; gap: 8px; width: 100%; margin-top: 8px; }
  .kind { display: flex; align-items: center; gap: 8px; min-width: 0; color: var(--ink); }
  .when { flex: none; }
  .gone .name { color: var(--ink-3); }
  p { margin: 0; color: var(--ink-3); }
  .rest p { grid-column: 1 / -1; padding-left: 16px; }
  .facts { display: flex; flex-direction: column; align-items: flex-start; gap: 20px; margin-top: 36px; }
  .facts p { color: var(--ink-2); }
  dl { width: 100%; margin: 0; }
  dt { color: var(--ink-2); }
  dt:not(:first-child) { margin-top: 12px; }
  dd { display: flex; align-items: center; gap: 7px; min-width: 0; margin: 0; color: var(--ink-hi); user-select: text; }
  dd i { flex: none; }
  dd span, dd code { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  code { font: 12px/19px var(--mono); }
  .open { height: 28px; max-width: 100%; padding: 0 13px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; border: 1px solid var(--edge-3); border-radius: 2px; color: var(--ink-hi); }
  .open:hover:enabled { background: var(--panel); }
  .more { grid-area: 3 / 2; display: flex; flex-wrap: wrap; align-items: center; align-content: flex-start; gap: 8px 16px; padding: 0 16px 24px 29px; }
  .more > button { height: 28px; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .more > button:hover { text-decoration: underline; }
</style>
