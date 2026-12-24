<script lang="ts">
  // A pull request: written here, made with GitHub's own tool or in the browser.
  import { shell } from "./api.ts";
  import type { Git, Ready } from "./git.svelte.ts";

  let { git, agent, onclose, onagent, onerror }: { git: Git; agent: string; onclose: () => void; onagent: () => void; onerror: (e: unknown) => void } = $props();

  let r = $state.raw<Ready | null>(null);
  let base = $state("");
  let title = $state("");
  let text = $state("");
  let draft = $state(false);
  let busy = $state("");
  let made = $state("");
  const name = $derived(r?.site?.kind === "gitlab" ? "merge request" : "pull request");
  const unpushed = $derived(!!git.now && (!git.now.upstream || git.now.gone || git.now.ahead > 0));

  git.ask<Ready>("/request").then((x) => {
    r = x;
    base = x.base;
    if (x.commits.length === 1) [title, text] = [x.commits[0].title, x.commits[0].text ?? ""];
    else {
      const words = (git.now?.branch ?? "").split("/").at(-1)!.replace(/[-_]+/g, " ");
      title = words.charAt(0).toUpperCase() + words.slice(1);
      text = x.commits.map((c) => `- ${c.title}`).reverse().join("\n");
    }
  }, (e) => { onerror(e); onclose(); });

  async function write() {
    if (!agent) return onagent();
    busy = "write";
    const before = title + text;
    try {
      const s = await git.suggest(agent, `${r!.remote}/${base}`);
      if (title + text === before) [title, text] = [s.title, s.text];
    } catch (e) {
      onerror(e);
    } finally {
      busy = "";
    }
  }
  async function send(e: SubmitEvent) {
    e.preventDefault();
    busy = "send";
    try {
      if (unpushed && !(await git.push())) return onclose(); // Source Control says what is missing
      const x = await git.act<{ made: boolean; url: string }>("ask", "/ask", { base, title, text, draft });
      if (x.made) made = x.url;
      else {
        await shell?.openWeb(x.url);
        onclose();
      }
    } catch (e) {
      onerror(e);
    } finally {
      busy = "";
    }
  }
</script>

<div class="card" role="dialog" aria-label="Create a {name}">
  <div class="top"><h2>{made || r?.open ? `Your ${name}` : `Create a ${name}`}</h2><button class="icon" aria-label="Close" onclick={onclose}><i aria-hidden="true" class="codicon codicon-close"></i></button></div>
  {#if !r}<p>Looking at {git.now?.remote}…</p>
  {:else if made || r.open}
    <p>{made ? `“${title}” is open.` : `#${r.open!.number} “${r.open!.title}” is already open for ${git.now?.branch}. New commits go into it when you push.`}</p>
    <div class="end"><button class="go" onclick={() => { shell?.openWeb(made || r!.open!.url).catch(onerror); onclose(); }}>Open it in the browser</button></div>
  {:else if !r.site}
    <p>weft can prepare requests for GitHub and GitLab, and this remote is somewhere else. Push the branch and open the request on its web page.</p>
  {:else}
    <form onsubmit={send}>
      <p class="way"><code>{git.now?.branch}</code> into <select bind:value={base} aria-label="Into the branch">{#each [...new Set([r.base, ...r.bases])] as b (b)}<option>{b}</option>{/each}</select> of {r.site.repo}, {r.commits.length} {r.commits.length === 1 ? "commit" : "commits"}</p>
      <label for="pr-title">Title</label>
      <input id="pr-title" bind:value={title} required maxlength="250" />
      <label for="pr-text">Description</label>
      <textarea id="pr-text" bind:value={text} rows="8"></textarea>
      {#if r.tool === "ready"}<label class="check"><input type="checkbox" bind:checked={draft} />Draft, not ready for review</label>
      {:else}<p>{r.site.kind === "gitlab" ? "GitLab" : r.tool === "out" ? "GitHub's tool gh is not signed in, so GitHub" : "GitHub's tool gh is not installed, so GitHub"} opens in your browser with this filled in. You send it there.</p>{/if}
      <div class="end">
        <button type="button" disabled={!!busy || !r.commits.length} onclick={write}><i aria-hidden="true" class="codicon codicon-{busy === 'write' ? 'loading codicon-modifier-spin' : 'sparkle'}"></i>Let the agent write it</button>
        <button class="go" disabled={!!busy || !title.trim()}>{busy === "send" ? "One moment" : `${unpushed ? "Push and " : ""}${r.tool === "ready" ? `${unpushed ? "create" : "Create"} ${name}` : `${unpushed ? "go on" : "Go on"} in the browser`}`}</button>
      </div>
    </form>
  {/if}
</div>

<style>
  .card { width: min(560px, 100%); margin: 0 auto; padding: 16px 20px 20px; background: var(--panel); border: 1px solid var(--line-2); border-radius: 6px; }
  .top { display: flex; align-items: center; margin-bottom: 8px; }
  h2 { flex: 1; margin: 0; font-size: 16px; font-weight: 600; color: var(--ink-hi); }
  p { margin: 0 0 12px; color: var(--ink-3); }
  code { font: 12px var(--mono); color: var(--ink); }
  label { display: block; margin: 0 0 4px; }
  .check { display: flex; align-items: center; gap: 8px; margin-bottom: 12px; }
  input:not([type]), textarea, select { padding: 5px 8px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); color: var(--ink); font: inherit; user-select: text; }
  input:not([type]), textarea { display: block; width: 100%; margin-bottom: 12px; resize: vertical; }
  select { padding: 2px 4px; }
  input:focus, textarea:focus { outline: 0; border-color: var(--blue); }
  .end { display: flex; justify-content: flex-end; gap: 8px; }
  .end button { display: flex; align-items: center; gap: 6px; min-height: 28px; padding: 0 12px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); }
  .end button:hover:enabled { background: var(--line-2); }
  .end .go { background: var(--blue); border-color: var(--blue); color: #fff; }
  .end .go:hover:enabled { background: var(--blue-hover); }
  button:disabled { opacity: 0.5; cursor: default; }
  .icon { display: grid; place-items: center; width: 22px; height: 22px; border-radius: 5px; }
  .icon:hover { background: rgb(90 93 94 / 31%); }
</style>
