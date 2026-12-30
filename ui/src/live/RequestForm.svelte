<script lang="ts">
  // A pull request: written here, made with GitHub's own tool or in the browser.
  import { onMount, untrack } from "svelte";
  import { shell } from "./api.ts";
  import Sheet from "./Sheet.svelte";
  import type { Git, Ready } from "./git.svelte.ts";

  let { git, agent, onclose, onagent, onerror, onconflict }: { git: Git; agent: string; onclose: () => void; onagent: () => void; onerror: (e: unknown) => void; onconflict: () => void } = $props();

  let r = $state.raw<Ready | null>(null);
  let base = $state("");
  let title = $state("");
  let text = $state("");
  let draft = $state(false);
  let busy = $state("");
  let made = $state("");
  let problem = $state("");
  let late = $state(false); // someone else pushed first
  // What the person wrote waits in Git until the request is made, whatever closes this form.
  const branch = untrack(() => git.now?.branch ?? "");
  const epoch = untrack(() => git.epoch);
  let alive = true;
  let written = false;
  function keep() {
    if (!alive || git.epoch !== epoch) return;
    written = true;
    git.requests[branch] = { base, title, text, draft };
  }
  const failed = (e: unknown) => { problem = e instanceof Error ? e.message : String(e); };
  const first = (node: HTMLElement) => node.focus();
  const name = $derived(r?.site?.kind === "gitlab" ? "merge request" : "pull request");
  const unpushed = $derived(!!git.now && (!git.now.upstream || git.now.gone || git.now.ahead > 0));

  onMount(() => {
    alive = true;
    git.ask<Ready>("/request").then((x) => {
      if (!alive || git.epoch !== epoch) return;
      r = x;
      base = x.base;
      const was = git.requests[branch];
      if (was) { written = true; ({ title, text, draft } = was); if ([x.base, ...x.bases].includes(was.base)) base = was.base; return; }
      if (x.commits.length === 1) [title, text] = [x.commits[0].title, x.commits[0].text ?? ""];
      else {
        const words = (git.now?.branch ?? "").split("/").at(-1)!.replace(/[-_]+/g, " ");
        title = words.charAt(0).toUpperCase() + words.slice(1);
        text = x.commits.map((c) => `- ${c.title}`).reverse().join("\n");
      }
    }, (e) => { if (!alive || git.epoch !== epoch) return; onerror(e); onclose(); });
    return () => { alive = false; };
  });

  async function write() {
    if (busy || !r?.commits.length) return;
    if (!agent) return onagent();
    busy = "write";
    problem = "";
    const beforeTitle = title;
    const beforeText = text;
    if (written) keep();
    try {
      const s = await git.suggest(agent, `${r.remote}/${base}`);
      if (!alive || git.epoch !== epoch) return;
      if (title === beforeTitle && text === beforeText) { [title, text] = [s.title, s.text]; keep(); }
    } catch (e) {
      if (alive && git.epoch === epoch) failed(e);
    } finally {
      busy = "";
    }
  }
  async function send(e: SubmitEvent) {
    e.preventDefault();
    if (busy || late || !title.trim() || !r) return;
    busy = "send";
    problem = "";
    try {
      if (unpushed && !(await git.push())) {
        if (alive && git.epoch === epoch) late = true;
        return;
      }
      if (!alive || git.epoch !== epoch) return;
      late = false;
      const x = await git.act<{ made: boolean; url: string }>("ask", "/ask", { base, title, text, draft });
      if (git.epoch === epoch) delete git.requests[branch];
      if (!alive || git.epoch !== epoch) return;
      if (x.made) made = x.url;
      else {
        await shell?.openWeb(x.url);
        if (alive && git.epoch === epoch) onclose();
      }
    } catch (e) {
      if (alive && git.epoch === epoch) failed(e);
    } finally {
      busy = "";
    }
  }
  async function pull() {
    if (busy) return;
    busy = "pull";
    problem = "";
    try {
      const ok = await git.pull();
      if (!alive || git.epoch !== epoch) return;
      if (!ok) { onclose(); return onconflict(); }
      late = false;
    } catch (e) {
      if (alive && git.epoch === epoch) failed(e);
    } finally {
      busy = "";
    }
  }
</script>

<Sheet label={made || r?.open ? `Your ${name}` : `Create a ${name}`} wide={560} {onclose}>
  {#if !r}<p>Looking at {git.now?.remote}…</p>
  {:else if made || r.open}
    <p>{made ? `“${title}” is open.` : `#${r.open!.number} “${r.open!.title}” is already open for ${git.now?.branch}. New commits go into it when you push.`}</p>
    <div class="end"><button class="go" onclick={() => { shell?.openWeb(made || r!.open!.url).catch(onerror); onclose(); }}>Open it in the browser</button></div>
  {:else if !r.site}
    <p>weft can prepare requests for GitHub and GitLab, and this remote is somewhere else. Push the branch and open the request on its web page.</p>
  {:else}
    <form onsubmit={send} oninput={keep} onchange={keep}>
      <p class="way"><code>{git.now?.branch}</code> into <span class="sel-wrap"><select bind:value={base} aria-label="Into the branch" title={base}>{#each [...new Set([r.base, ...r.bases])] as b (b)}<option>{b}</option>{/each}</select><i aria-hidden="true" class="codicon codicon-chevron-down"></i></span> of {r.site.repo}, {r.commits.length} {r.commits.length === 1 ? "commit" : "commits"}</p>
      <label for="pr-title">Title</label>
      <input id="pr-title" use:first bind:value={title} required maxlength="250" />
      <label for="pr-text">Description</label>
      <textarea id="pr-text" bind:value={text} rows="8"></textarea>
      {#if r.tool === "ready"}<label class="check"><input type="checkbox" bind:checked={draft} />Draft, not ready for review</label>
      {:else}<p>{r.site.kind === "gitlab" ? "GitLab" : r.tool === "out" ? "GitHub's tool gh is not signed in, so GitHub" : "GitHub's tool gh is not installed, so GitHub"} opens in your browser with this filled in. You send it there.</p>{/if}
      {#if late}<div class="late" role="alert"><span>{git.now?.remote} has new commits. Get them first; your text stays here.</span><button type="button" disabled={!!busy} onclick={pull}>{busy === "pull" ? "Getting them" : "Get the new commits"}</button></div>{/if}
      {#if problem}<p class="bad" role="alert">{problem}</p>{/if}
      <div class="end">
        <button type="button" disabled={!!busy || !r.commits.length} onclick={write}><i aria-hidden="true" class="codicon codicon-{busy === 'write' ? 'loading codicon-modifier-spin' : 'sparkle'}"></i>Let the agent write it</button>
        <button class="go" disabled={!!busy || late || !title.trim()}>{busy === "send" ? "One moment" : `${unpushed ? "Push and " : ""}${r.tool === "ready" ? `${unpushed ? "create" : "Create"} ${name}` : `${unpushed ? "go on" : "Go on"} in the browser`}`}</button>
      </div>
    </form>
  {/if}
</Sheet>

<style>
  p { margin: 0 0 12px; color: var(--ink-3); }
  .bad { color: var(--madder); user-select: text; }
  .late { display: flex; align-items: center; gap: 12px; margin-bottom: 12px; padding: 8px 12px; border-radius: 2px; background: var(--over); color: var(--ink-hi); }
  .late span { flex: 1; }
  .late button { min-height: 28px; padding: 0 13px; border-radius: 2px; background: var(--blue); color: var(--on); font-weight: 600; }
  .late button:hover:enabled { background: var(--blue-hover); }
  code { font: 12px var(--mono); color: var(--ink); }
  label { display: block; margin: 0 0 4px; }
  .check { display: flex; align-items: center; gap: 8px; margin-bottom: 12px; }
  input:not([type]), textarea, select { padding: 5px 8px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink); font: inherit; user-select: text; }
  select { color: var(--ink-hi); }
  input:not([type]), textarea { display: block; width: 100%; margin-bottom: 12px; resize: vertical; }
  .way { overflow-wrap: anywhere; }
  .sel-wrap { position: relative; display: inline-flex; align-items: center; max-width: 100%; vertical-align: middle; }
  .sel-wrap > .codicon-chevron-down { position: absolute; right: 7px; font-size: 13px; color: var(--ink-2); pointer-events: none; }
  select { display: block; appearance: none; max-width: 100%; min-width: 0; height: 26px; line-height: 24px; padding: 0 24px 0 6px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; cursor: pointer; }
  select:hover { border-color: var(--ink-hi); }
  option { background: var(--over); }
  input:focus, textarea:focus { outline: 0; border-color: var(--blue); }
  .end { display: flex; justify-content: flex-end; gap: 8px; }
  .end button { display: flex; align-items: center; gap: 6px; min-height: 28px; padding: 0 12px; border: 1px solid var(--edge); border-radius: 2px; }
  .end button:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  .end .go { background: var(--blue); border-color: var(--blue); color: var(--on); font-weight: 600; }
  .end .go:hover:enabled { background: var(--blue-hover); }
  button:disabled { opacity: 0.5; cursor: default; }
</style>
