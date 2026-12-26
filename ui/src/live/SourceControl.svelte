<script lang="ts">
  import { tick } from "svelte";
  import { fileIcon } from "./icons.ts";
  import { ago, letter, meaning, type Commit, type File, type Git, type Shown } from "./git.svelte.ts";

  let { git, agent, unsaved, shown, typing, onshow, onopen, onrequest, onsolve, onagent, onerror, onnote }: {
    git: Git; agent: string; unsaved: string[]; shown: Shown | null; typing: number; onshow: (s: Shown) => void; onopen: (path: string) => void; onrequest: () => void;
    onsolve: (files: string[]) => void; onagent: () => void; onerror: (e: unknown) => void; onnote: (s: string, brief?: boolean) => void;
  } = $props();

  let doubt = $state(false);
  let marked = $state(""); // why weft does not commit: marks of a conflict
  let writing = $state(false);
  let box = $state<HTMLTextAreaElement>();
  const s = $derived(git.now);
  const n = $derived(s ? s.staged.length || s.changes.length : 0);
  const ready = $derived(!!s && !git.doing && !s.conflicts.length && (n > 0 || !!s.doing));
  const late = $derived(s ? [...s.staged, ...s.changes].map((f) => git.inside(f.path)).filter((p) => unsaved.includes(p)) : []);
  const base = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const dir = (p: string) => p.slice(0, Math.max(0, p.lastIndexOf("/")));

  const act = (what: Promise<unknown>) => { what.catch(onerror); };

  const left = $derived(s ? s.conflicts.length : 0); // files that are not solved
  /** Does it, and asks first if the core says that marks of a conflict would go along. */
  async function sure(what: () => Promise<unknown>) {
    marked = "";
    try {
      await what();
    } catch (e) {
      if (!(e as { sure?: boolean }).sure) throw e;
      marked = (e as Error).message;
    }
  }
  $effect(() => { if (typing) box?.focus(); }); // the person came to commit
  async function goOn(anyway = false) {
    await sure(async () => { if (await git.goOn(anyway)) onnote("The next commit changed the same lines too. Solve the conflicts, then go on."); });
  }

  async function cancel(what: string) {
    await git.cancel();
    onnote(`The ${what} is cancelled. What was in the files stays in their history.`, true);
  }

  async function commit(skip?: string[], anyway = false) {
    if (!git.message.trim() && !s!.doing) return box?.focus();
    if (!skip && !s!.staged.length && s!.doubtful.length) return void (doubt = true);
    doubt = false;
    await sure(() => git.commit(skip, anyway));
  }

  async function write() {
    if (!agent) return onagent();
    writing = true;
    const before = git.message;
    try {
      const r = await git.suggest(agent);
      if (git.message === before) git.message = r.text ? `${r.title}\n\n${r.text}` : r.title;
      await tick();
      box?.focus();
    } catch (e) {
      onerror(e);
    } finally {
      writing = false;
    }
  }

  async function pull() {
    if (!(await git.pull())) onnote("Both sides changed the same lines. Solve the conflicts, then commit.");
  }

  const is = (f: File, staged: boolean) => !!shown && !shown.commit && shown.path === f.path && shown.staged === staged;
  const choose = (c: Commit) => onshow({ path: "", staged: false, commit: c });
  /** Text areas grow with their text. */
  $effect(() => {
    void git.message;
    if (box) { box.style.height = "0"; box.style.height = `${Math.min(220, box.scrollHeight + 2)}px`; box.style.overflowY = box.scrollHeight > 218 ? "auto" : "hidden"; }
  });
</script>

{#snippet row(f: File, staged: boolean, conflict = false)}
  <div class="row" class:on={is(f, staged)}>
    <button class="file" title="{f.from ? `${f.from} → ` : ''}{f.path}: {meaning[f.kind].toLowerCase()}" onclick={() => (conflict ? onopen(f.path) : onshow({ path: f.path, staged }))}>
      <i aria-hidden="true" class="codicon codicon-{fileIcon(f.path)}"></i><span class={f.kind}>{base(f.path)}</span>{" "}<small>{dir(f.path)}</small>
    </button>
    <span class="do">
      {#if f.kind !== "deleted"}<button class="icon" aria-label="Open {f.path}" title="Open the file" onclick={() => onopen(f.path)}><i aria-hidden="true" class="codicon codicon-go-to-file"></i></button>{/if}
      {#if conflict}<!-- its button is below -->
      {:else if staged}<button class="icon" aria-label="Unstage {f.path}" title="Take out of the commit" onclick={() => act(git.unstage([f]))}><i aria-hidden="true" class="codicon codicon-remove"></i></button>
      {:else}<button class="icon" aria-label="Discard the changes to {f.path}" title="Discard the changes" onclick={() => act(git.discard([f]))}><i aria-hidden="true" class="codicon codicon-discard"></i></button><button class="icon" aria-label="Stage {f.path}" title="Put into the commit" onclick={() => act(git.stage([f]))}><i aria-hidden="true" class="codicon codicon-add"></i></button>{/if}
    </span>
    <b class={f.kind} title={meaning[f.kind]}>{letter[f.kind]}</b>
  </div>
  {#if conflict}{@const m = s?.marks?.[f.path] ?? 0}
    <div class="solve">{#if m}<span>{m === 1 ? "1 conflict" : `${m} conflicts`}</span><button class="text" title="The lines with <<<<<<< and >>>>>>> stay in the file" aria-label="Mark {f.path} as solved anyway" onclick={() => act(git.stage([f], true))}>Solved anyway</button>
      {:else}<span>Nothing marked</span><button class="text" aria-label="{f.path} is solved" onclick={() => act(git.stage([f]))}>Solved</button>{/if}</div>{/if}
{/snippet}

<h2>Source Control</h2>
{#if !s}<p>Reading the history…</p>
{:else if s.has === "nogit"}<p>git is not installed, or weft can't find it. Install it to keep a history of your project.</p>
{:else if s.has === "untrusted"}
  <div class="pad"><p class="flat">Do you trust this project? Its git settings can start programs on your computer, so weft waits for you before it uses git here.</p>
    <button class="go" disabled={!!git.doing} onclick={() => act(git.act("trust", "/trust"))}>Trust this project</button>
    <p class="flat">Press Run on the canvas and weft trusts it too.</p></div>
{:else if s.has === "no"}
  <div class="pad"><p class="flat">This project has no history yet. With one you can save steps, go back, and work on branches.</p>
    <button class="go" disabled={!!git.doing} onclick={() => act(git.act("start", "/start"))}>Start a history</button></div>
{:else}
  <div class="pad">
    {#if s.locked}<p class="calm" role="alert">A git was cut off here and left its lock, so git refuses every change. If no other program uses git in this folder right now, the lock can go.
      <button class="go" disabled={!!git.doing} onclick={() => act(git.act("unlock", "/unlock"))}>Remove the lock</button></p>{/if}
    {#if s.doing}<p class="calm">A {s.doing} is not finished. {s.doing === "rebase" ? (left ? "Solve the conflicts below, then go on." : "Go on to finish it.") : left ? "Solve the conflicts below, then commit." : "Commit to finish it."}</p>{/if}
    {#if s.doing === "rebase"}<button class="go" disabled={!!git.doing || !!left} onclick={() => act(goOn())}>{git.doing === "goon" ? "Going on" : left ? `Solve ${left === 1 ? "1 file" : `${left} files`} first` : "Go on with the rebase"}</button>{/if}
    {#if marked}<div class="ask" role="alert"><p class="flat">{marked}</p>
      <button class="go" onclick={() => (marked = "")}>Go back</button><button class="plain" onclick={() => act(s.doing === "rebase" ? goOn(true) : commit([], true))}>They belong there</button></div>{/if}
    {#if s.doing !== "rebase"}
      <div class="message">
        <textarea bind:this={box} bind:value={git.message} aria-label="Commit message" placeholder="Commit message" spellcheck="true" rows="1"
          onkeydown={(e) => { if (e.key === "Enter" && (e.ctrlKey || e.metaKey) && ready) { e.preventDefault(); act(commit()); } }}></textarea>
        <button class="icon" aria-label="Let the agent write the message" title="Let the agent write the message" disabled={writing || !n} onclick={write}><i aria-hidden="true" class="codicon codicon-{writing ? 'loading codicon-modifier-spin' : 'sparkle'}"></i></button>
      </div>
      {#if doubt}
        <div class="ask" role="alert"><p class="flat">{s.doubtful.length === 1 ? `${s.doubtful[0]} looks` : `${s.doubtful.slice(0, 3).join(", ")}${s.doubtful.length > 3 ? ` and ${s.doubtful.length - 3} more look` : " look"}`} like something that should not be in the history: a secret, or an installed package.</p>
          <button class="go" onclick={() => act(commit(s.doubtful))}>Leave {s.doubtful.length === 1 ? "it" : "them"} out</button><button class="plain" onclick={() => act(commit([]))}>Commit anyway</button><button class="plain" onclick={() => (doubt = false)}>Cancel</button></div>
      {:else if left && !marked}
        <button class="go" disabled>Solve {left === 1 ? "1 file" : `${left} files`} first</button>
      {:else if (ready || git.doing === "commit") && !marked}
        <button class="go" disabled={!ready} title={git.message.trim() || s.doing ? "Ctrl+Enter" : "Write a message first"} onclick={() => act(commit())}><i aria-hidden="true" class="codicon codicon-check"></i>{git.doing === "commit" ? "Committing" : `Commit ${n} ${s.staged.length ? "staged " : ""}${n === 1 ? "file" : "files"}`}</button>
      {/if}
      {#if n && !left && !doubt && !marked && !git.message.trim() && !s.doing}<p class="hint">Write a message first.</p>{/if}
      {#if late.length}<p class="calm">{late.map(base).join(", ")} {late.length === 1 ? "has" : "have"} text that is not saved. It would not be in the commit.</p>{/if}
    {/if}
    {#if s.doing}<button class="plain" disabled={!!git.doing} title="Everything goes back to how it was before. What is in the files now stays in their history." onclick={() => act(cancel(s.doing!))}>Cancel the {s.doing}</button>
    {:else if git.behind || s.behind}
      <button class="go" class:second={ready} disabled={!!git.doing} onclick={() => act(pull())}><i aria-hidden="true" class="codicon codicon-arrow-down"></i>{git.doing === "pull" ? "Getting them" : s.behind ? `Get ${s.behind} ${s.behind === 1 ? "commit" : "commits"}` : "Get the new commits first"}</button>
      {#if git.behind}<p class="calm">{s.remote} has commits that are not here yet, so nothing was pushed.</p>{/if}
    {:else if s.branch && s.commit && s.remote && (!s.upstream || s.gone || s.ahead)}
      <button class="go" class:second={ready} disabled={!!git.doing} onclick={() => act(git.push())}><i aria-hidden="true" class="codicon codicon-{s.upstream && !s.gone ? 'arrow-up' : 'cloud-upload'}"></i>{git.doing === "push" ? "Pushing" : s.upstream && !s.gone ? `Push ${s.ahead} ${s.ahead === 1 ? "commit" : "commits"}` : `Push this branch to ${s.remote}`}</button>
    {:else if s.canAsk}
      <button class="go" class:second={ready} onclick={onrequest}><i aria-hidden="true" class="codicon codicon-git-pull-request-create"></i>Create pull request</button>
    {/if}
    {#if !s.branch && s.commit && !s.doing}<p class="calm">An old commit is checked out, not a branch. Create a branch to keep what you do here.</p>{/if}
    {#each s.aside.filter((a) => a.branch === s.branch) as a (a.id)}
      <div class="ask"><p class="flat">You set work aside on this branch, {ago(a.when)}.</p><button class="plain" disabled={!!git.doing} onclick={() => act(git.act("back", "/back", { id: a.id }))}>Bring it back</button></div>
    {/each}
    {#if git.thrown}<div class="ask" role="status"><p class="flat">Changes to {git.thrown === 1 ? "1 file" : `${git.thrown} files`} are discarded.</p><button class="plain" onclick={() => act(git.undoDiscard().then((left) => { if (left.length) onnote(`${left.join(", ")} changed since then, so weft left it alone.`); }))}>Undo</button></div>{/if}
  </div>

  {#if s.conflicts.length}
    <h3><span class="t">Conflicts</span><span class="n">{s.conflicts.length}</span></h3>
    {#each s.conflicts as f (f.path)}{@render row(f, false, true)}{/each}
    <div class="pad"><button class="plain" onclick={() => onsolve(s.conflicts.map((f) => f.path))}>Let the agent solve them</button></div>
  {/if}
  {#if s.staged.length}
    <h3><span class="t">In the next commit</span><button class="icon" aria-label="Unstage everything" title="Take everything out" onclick={() => act(git.unstage(s.staged))}><i aria-hidden="true" class="codicon codicon-remove"></i></button><span class="n">{s.staged.length}</span></h3>
    {#each s.staged as f (f.path)}{@render row(f, true)}{/each}
  {/if}
  {#if s.changes.length}
    <h3><span class="t">Changes</span><button class="icon" aria-label="Discard everything" title="Discard all changes" onclick={() => act(git.discard(s.changes))}><i aria-hidden="true" class="codicon codicon-discard"></i></button><button class="icon" aria-label="Stage everything" title="Put everything into the commit" onclick={() => act(git.stage(s.changes))}><i aria-hidden="true" class="codicon codicon-add"></i></button><span class="n">{s.changes.length + (s.more ?? 0)}</span></h3>
    {#each s.changes.slice(0, 500) as f (f.path)}{@render row(f, false)}{/each}
    {#if s.changes.length > 500}<p>{s.changes.length + (s.more ?? 0) - 500} more are not listed. If they were installed or built, name their folder in .gitignore.</p>{/if}
  {:else if !s.staged.length && !s.conflicts.length}<p>Nothing changed since the last commit.</p>{/if}

  {#if git.log.length}
    <h3><span class="t">History</span></h3>
    <div class="graph">
      {#each git.log as c, i (c.id)}
        <button class="commit" class:on={shown?.commit?.id === c.id} class:there={c.there} aria-label="{c.title}, {c.who}, {ago(c.when)}{c.there ? '' : ', only here'}" title="{c.title}{c.text ? `\n\n${c.text}` : ''}&#10;&#10;{c.who}, {ago(c.when)}{c.there ? '' : '\nNot pushed yet'}" onclick={() => choose(c)}><i class:first={!i}></i><span>{c.title}</span></button>
      {/each}
    </div>
  {/if}
{/if}

<style>
  h2 { margin: 0; padding: 0 20px; font-size: 11px; font-weight: 700; line-height: 35px; }
  h3 { display: flex; align-items: center; gap: 2px; height: 24px; margin: 8px 0 0; padding: 0 12px 0 20px; border-top: 1px solid var(--line); font-size: 11px; font-weight: 700; }
  .t { flex: 1; }
  .n { min-width: 18px; margin-left: 4px; padding: 0 5px; border-radius: 2px; background: #616161; color: #f8f8f8; font-weight: 400; line-height: 16px; text-align: center; }
  p { margin: 0; padding: 6px 20px; color: var(--ink-3); overflow-wrap: anywhere; }
  .flat, .calm { padding: 0; }
  .pad { display: flex; flex-direction: column; gap: 8px; padding: 0 12px 0 20px; }
  .message { position: relative; }
  textarea { display: block; width: 100%; min-height: 28px; padding: 4px 28px 4px 6px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink); font: inherit; line-height: 18px; resize: none; overflow: auto hidden; user-select: text; }
  textarea:focus { outline: 0; border-color: var(--blue); }
  .message .icon { position: absolute; right: 2px; top: 2px; height: 24px; }
  .go, .plain { display: flex; align-items: center; justify-content: center; gap: 6px; min-height: 28px; padding: 3px 10px; border-radius: 2px; white-space: normal; }
  .go { background: var(--blue); color: var(--on); }
  .go:hover:enabled { background: var(--blue-hover); }
  .go.second, .plain { border: 1px solid var(--edge); color: var(--ink); }
  .go.second:hover:enabled, .plain:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  button:disabled { opacity: 0.5; cursor: default; }
  .ask { display: flex; flex-direction: column; gap: 6px; padding: 8px; background: var(--over); border-radius: 2px; }
  .ask p { color: var(--ink-hi); }
  .row { display: flex; align-items: center; height: 26px; padding-right: 12px; }
  .row:hover, .row:focus-within { background: var(--hover); }
  .row.on { position: relative; margin-right: -13px; padding-right: 25px; background: var(--sel); color: var(--ink-hi); box-shadow: 0 -3px var(--panel), 0 3px var(--panel); }
  .file { display: flex; flex: 1; align-items: center; gap: 6px; min-width: 0; height: 100%; padding-left: 20px; text-align: left; }
  .file i { flex: none; font-size: 14px; color: var(--ink-3); }
  .file span { flex: 0 1 auto; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .file small { flex: 1 2 0; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 12px; color: var(--ink-3); }
  .hint { margin: 0; padding: 0; color: var(--ink-3); }
  .solve { display: flex; flex-wrap: wrap; align-items: center; gap: 0 8px; min-height: 24px; padding: 0 12px 0 40px; white-space: nowrap; font-size: 12px; }
  .solve span { flex: 1 0 auto; color: var(--ink-3); }
  .text { min-height: 24px; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .text:hover { text-decoration: underline; }
  .do { display: flex; width: 0; overflow: hidden; }
  .row:hover .do, .row:focus-within .do { width: auto; }
  .icon { display: grid; place-items: center; width: 24px; height: 22px; flex: none; border-radius: 2px; }
  .icon:hover:enabled { background: var(--hover-2); }
  b { flex: none; width: 16px; margin-left: 4px; font-weight: 400; text-align: center; }
  .changed, .renamed { color: var(--weld); }
  .added, .new { color: var(--lichen); }
  .deleted { color: var(--madder); }
  .file .deleted { text-decoration: line-through; }
  .conflict { color: var(--madder); }
  .graph { padding-bottom: 12px; }
  .commit { position: relative; display: flex; align-items: center; width: 100%; height: 26px; padding: 0 12px 0 40px; text-align: left; }
  .commit:hover { background: var(--hover); }
  .commit.on { position: relative; margin-right: -13px; padding-right: 25px; background: var(--sel); color: var(--ink-hi); box-shadow: 0 -3px var(--panel), 0 3px var(--panel); }
  .commit span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .commit::before { position: absolute; left: 25px; top: 0; bottom: 0; width: 1px; background: var(--blue); content: ""; }
  .commit:first-child::before { top: 11px; }
  .commit:last-child::before { bottom: 11px; }
  .commit i { position: absolute; left: 22px; width: 7px; height: 7px; border-radius: 50%; background: var(--panel); box-shadow: inset 0 0 0 1.5px var(--blue); }
  .commit.there i { background: var(--blue); }
</style>
