<script lang="ts">
  import State from "./State.svelte";
  import { tick } from "svelte";
  import type { Bar } from "./Bars.svelte";
  import { fileIcon } from "./icons.ts";
  import { ago, letter, meaning, type Commit, type File, type Git, type Shown } from "./git.svelte.ts";

  let { git, agent, unsaved, shown, typing, onshow, onopen, onrequest, onsolve, onagent, onerror, onnote }: {
    git: Git; agent: string; unsaved: string[]; shown: Shown | null; typing: number; onshow: (s: Shown) => void; onopen: (path: string) => void; onrequest: () => void;
    onsolve: (files: string[]) => void; onagent: () => void; onerror: (e: unknown) => void; onnote: (s: string, brief?: boolean, acts?: Bar["acts"]) => void;
  } = $props();
  const discardFiles = (files: File[]) => {
    const pid = git.project;
    act(git.discard(files).then(() => {
      if (git.project !== pid || !git.thrown) return;
      const what = git.thrown === 1 ? (files.length === 1 ? base(files[0].path) : "1 file") : `${git.thrown} files`;
      onnote(`Changes to ${what} are discarded.`, false, [{
        name: "Undo",
        go: () => {
          if (git.project !== pid) return;
          return git.undoDiscard().then(
            (left) => { if (git.project === pid && left.length) onnote(`${left.join(", ")} changed since then, so weft left it alone.`); },
            (e) => { if (git.project === pid) { onerror(e); throw e; } },
          );
        },
      }]);
    }));
  };

  let discardingAll = $state(false);
  let discardAllBtn = $state<HTMLButtonElement>();
  let keepAllBtn = $state<HTMLButtonElement>();
  let doubt = $state(false);
  let marked = $state(""); // why weft does not commit: marks of a conflict
  let writing = $state(false);
  let box = $state<HTMLTextAreaElement>();
  const s = $derived(git.now);
  const n = $derived(s ? s.staged.length || s.changes.length : 0);
  const ready = $derived(!!s && !git.doing && !s.conflicts.length && (n > 0 || !!s.doing));
  const unsavedSet = $derived(new Set(unsaved));
  const late = $derived(s ? [...s.staged, ...s.changes].map((f) => git.inside(f.path)).filter((p) => unsavedSet.has(p)) : []);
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
  $effect(() => {
    void [git.epoch, git.project];
    doubt = false;
    marked = "";
    writing = false;
    writeTurn++;
  });
  $effect(() => { void git.project; if (!s || s.changes.length <= 1) discardingAll = false; });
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

  let alive = true;
  let writeTurn = 0;
  $effect(() => { alive = true; return () => { alive = false; }; });
  async function write() {
    if (!agent) return onagent();
    writing = true;
    const n = ++writeTurn;
    const before = git.message;
    const epoch = git.epoch;
    try {
      const r = await git.suggest(agent);
      if (!alive || git.epoch !== epoch) return;
      if (git.message === before) git.message = r.text ? `${r.title}\n\n${r.text}` : r.title;
      await tick();
      if (alive && git.epoch === epoch) box?.focus();
    } catch (e) {
      if (alive && git.epoch === epoch) onerror(e);
    } finally {
      if (n === writeTurn) writing = false;
    }
  }

  async function pull() {
    if (!(await git.pull())) onnote("Both sides changed the same lines. Solve the conflicts, then commit.");
  }

  const is = (f: File, staged: boolean) => !!shown && !shown.commit && shown.path === f.path && shown.staged === staged;
  const choose = (c: Commit) => onshow({ path: "", staged: false, commit: c });

  const age = (s: number) => {
    const m = (Date.now() / 1000 - s) / 60;
    return m < 1 ? "now" : m < 60 ? `${Math.floor(m)} min` : m < 1440 ? `${Math.floor(m / 60)} h` : m < 2880 ? "1 day" : m < 86400 ? `${Math.floor(m / 1440)} days` : new Date(s * 1000).toLocaleDateString(undefined, { month: "short", year: "2-digit" });
  };
  // Which commit follows which: a line per branch, at most three beside each other.
  const woven = $derived.by(() => {
    const at = new Map(git.log.map((c, i) => [c.id, i]));
    const lane: number[] = [];
    const lines: { d: string; lane: number; there: boolean }[] = [];
    const next: (string | undefined)[] = []; // the commit that each line goes on with
    const y = (i: number) => 13 + i * 26;
    const x = (l: number) => 8 + l * 16;
    git.log.forEach((c, i) => {
      let l = next.indexOf(c.id);
      if (l < 0) { l = next.findIndex((n) => n === undefined); if (l < 0) l = next.length; }
      lane[i] = l;
      next.forEach((n, k) => { if (n === c.id) next[k] = undefined; });
      (c.parents ?? []).forEach((p, k) => {
        if (!k) next[l] = p;
        else if (!next.includes(p)) { const free = next.findIndex((n, q) => q > 0 && n === undefined); next[free < 0 ? next.length : free] = p; }
      });
    });
    git.log.forEach((c, i) => (c.parents ?? []).forEach((p) => {
      const to = at.get(p) ?? git.log.length;
      const [a, b] = [lane[i], lane[to] ?? lane[i]];
      const there = c.there;
      if (Math.max(a, b) > 2) return;
      const [ya, yb] = [y(i), to < git.log.length ? y(to) : git.log.length * 26];
      if (a === b) lines.push({ d: `M${x(a)} ${ya}V${yb}`, lane: a, there });
      else if (a < b) lines.push({ d: `M${x(a)} ${ya}H${x(b) - 8}Q${x(b)} ${ya} ${x(b)} ${ya + 8}V${yb}`, lane: b, there });
      else lines.push({ d: `M${x(a)} ${ya}V${yb - 8}Q${x(a)} ${yb} ${x(a) - 8} ${yb}H${x(b)}`, lane: a, there });
    }));
    return { lane: lane.map((l) => Math.min(l, 2)), lines, wide: Math.min(2, Math.max(1, ...lane)) };
  });
</script>

{#snippet row(f: File, staged: boolean, conflict = false)}
  <div class="row knot" class:on={is(f, staged)} aria-current={is(f, staged) || undefined}>
    <button class="file" title="{f.from ? `${f.from} → ` : ''}{f.path}: {meaning[f.kind].toLowerCase()}" onclick={() => (conflict ? onopen(f.path) : onshow({ path: f.path, staged }))}>
      <i aria-hidden="true" class="codicon codicon-{fileIcon(f.path)}"></i><span class={f.kind}>{base(f.path)}</span>{" "}<small>{dir(f.path)}</small>
    </button>
    <span class="do">
      {#if f.kind !== "deleted"}<button class="icon" aria-label="Open {f.path}" title="Open the file" onclick={() => onopen(f.path)}><i aria-hidden="true" class="codicon codicon-go-to-file"></i></button>{/if}
      {#if conflict}<!-- its button is below -->
      {:else if staged}<button class="icon" disabled={!!git.doing} aria-label="Unstage {f.path}" title="Take out of the commit" onclick={() => act(git.unstage([f]))}><i aria-hidden="true" class="codicon codicon-remove"></i></button>
      {:else}<button class="icon" disabled={!!git.doing} aria-label="Discard the changes to {f.path}" title="Discard the changes" onclick={() => discardFiles([f])}><i aria-hidden="true" class="codicon codicon-discard"></i></button><button class="icon" disabled={!!git.doing} aria-label="Stage {f.path}" title="Put into the commit" onclick={() => act(git.stage([f]))}><i aria-hidden="true" class="codicon codicon-add"></i></button>{/if}
    </span>
    <b class={f.kind} title={meaning[f.kind]}>{letter[f.kind]}</b>
  </div>
  {#if conflict}{@const m = s?.marks?.[f.path] ?? 0}
    <div class="solve">{#if m}<span>{m === 1 ? "1 conflict" : `${m} conflicts`}</span><button class="text" disabled={!!git.doing} title="The lines with <<<<<<< and >>>>>>> stay in the file" aria-label="Mark {f.path} as solved anyway" onclick={() => act(git.stage([f], true))}>Solved anyway</button>
      {:else}<span>Nothing marked</span><button class="text" disabled={!!git.doing} aria-label="{f.path} is solved" onclick={() => act(git.stage([f]))}>Solved</button>{/if}</div>{/if}
{/snippet}

<h2>Source Control</h2>
{#if !s && git.lost}<p>weft could not read the history. <button class="text" onclick={() => git.look().catch(onerror)}>Look again</button></p>
{:else if !s}<p>Reading the history…</p>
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
    {#if s.locked}<div class="ask" role="alert"><p class="flat">A git was cut off here and left its lock, so git refuses every change. If no other program uses git in this folder right now, the lock can go.</p>
      <button class="go" disabled={!!git.doing} onclick={() => act(git.act("unlock", "/unlock"))}>Remove the lock</button></div>{/if}
    {#if s.doing}<p class="calm">A {s.doing} is not finished. {s.doing === "rebase" ? (left ? "Solve the conflicts below, then go on." : "Go on to finish it.") : left ? "Solve the conflicts below, then commit." : "Commit to finish it."}</p>{/if}
    {#if s.doing === "rebase"}<button class="go" disabled={!!git.doing || !!left} onclick={() => act(goOn())}>{git.doing === "goon" ? "Going on" : left ? `Solve ${left === 1 ? "1 file" : `${left} files`} first` : "Go on with the rebase"}</button>{/if}
    {#if marked}<div class="ask" role="alert"><p class="flat">{marked}</p>
      <button class="go" disabled={!!git.doing} onclick={() => (marked = "")}>Go back</button><button class="plain" disabled={!!git.doing} onclick={() => act(s.doing === "rebase" ? goOn(true) : commit([], true))}>They belong there</button></div>{/if}
    {#if s.doing !== "rebase"}
      <div class="message">
        <textarea bind:this={box} bind:value={git.message} aria-label="Commit message" placeholder="Commit message" spellcheck="true" rows="1"
          onkeydown={(e) => { if (e.key === "Enter" && (e.ctrlKey || e.metaKey) && ready && !doubt && !marked) { e.preventDefault(); act(commit()); } }}></textarea>
        <button class="icon" aria-label="Let the agent write the message" title="Let the agent write the message" disabled={writing || !n} onclick={write}><i aria-hidden="true" class="codicon codicon-{writing ? 'loading codicon-modifier-spin' : 'sparkle'}"></i></button>
      </div>
      {#if doubt}
        <div class="ask" role="alert"><p class="flat">{s.doubtful.length === 1 ? `${s.doubtful[0]} looks` : `${s.doubtful.slice(0, 3).join(", ")}${s.doubtful.length > 3 ? ` and ${s.doubtful.length - 3} more look` : " look"}`} like something that should not be in the history: a secret, or an installed package.</p>
          <button class="go" disabled={!!git.doing} onclick={() => act(commit(s.doubtful))}>Leave {s.doubtful.length === 1 ? "it" : "them"} out</button><button class="plain" disabled={!!git.doing} onclick={() => act(commit([]))}>Commit anyway</button><button class="plain" disabled={!!git.doing} onclick={() => (doubt = false)}>Cancel</button></div>
      {:else if left && !marked}
        <button class="go" disabled>Solve {left === 1 ? "1 file" : `${left} files`} first</button>
      {:else if (ready || git.doing === "commit") && !marked}
        <button class="go" class:needs-msg={!git.message.trim() && !s.doing} disabled={!ready} title={git.message.trim() || s.doing ? "Ctrl+Enter" : "Write a message first"} onclick={() => act(commit())}><i aria-hidden="true" class="codicon codicon-check"></i>{git.doing === "commit" ? "Committing" : `Commit ${n} ${s.staged.length ? "staged " : ""}${n === 1 ? "file" : "files"}`}</button>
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
  </div>

  {#if s.conflicts.length}
    <h3><span class="t">Conflicts</span><span class="n">{s.conflicts.length}</span></h3>
    {#each s.conflicts as f (f.path)}{@render row(f, false, true)}{/each}
    <div class="pad"><button class="plain" onclick={() => onsolve(s.conflicts.map((f) => f.path))}>Let the agent solve them</button></div>
  {/if}
  {#if s.staged.length}
    <h3><span class="t">In the next commit</span><button class="icon" disabled={!!git.doing} aria-label="Unstage everything" title="Take everything out" onclick={() => act(git.unstage(s.staged))}><i aria-hidden="true" class="codicon codicon-remove"></i></button><span class="n">{s.staged.length}</span></h3>
    {#each s.staged as f (f.path)}{@render row(f, true)}{/each}
  {/if}
  {#if s.changes.length}
    <h3><span class="t">Changes</span><button class="icon" bind:this={discardAllBtn} disabled={!!git.doing} aria-label="Discard all changes" title="Discard all changes" aria-expanded={s.changes.length > 1 ? discardingAll : undefined} onclick={() => { if (s.changes.length > 1) { discardingAll = true; tick().then(() => keepAllBtn?.focus()); } else discardFiles(s.changes); }}><i aria-hidden="true" class="codicon codicon-discard"></i></button><span class="sep-sm"></span><button class="icon" disabled={!!git.doing} aria-label="Stage everything" title="Put everything into the commit" onclick={() => act(git.stage(s.changes))}><i aria-hidden="true" class="codicon codicon-add"></i></button><span class="n">{s.changes.length + (s.more ?? 0)}</span></h3>
    {#if discardingAll && s.changes.length > 1}
      <div class="ask confirm-row" role="alertdialog" aria-label="Discard changes to all {s.changes.length} files?" tabindex="-1" onkeydown={(e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); discardingAll = false; discardAllBtn?.focus(); } }}>
        <p class="flat">Discard changes to all {s.changes.length} files?</p>
        <div class="acts">
          <button class="plain" disabled={!!git.doing} onclick={() => { discardingAll = false; discardFiles(s.changes); }}>Discard all</button>
          <button class="go" bind:this={keepAllBtn} onclick={() => { discardingAll = false; discardAllBtn?.focus(); }}>Cancel</button>
        </div>
      </div>
    {/if}
    {#each s.changes.slice(0, 500) as f (f.path)}{@render row(f, false)}{/each}
    {#if s.changes.length > 500}<p>{s.changes.length + (s.more ?? 0) - 500} more are not listed. If they were installed or built, name their folder in .gitignore.</p>{/if}
  {:else if !s.staged.length && !s.conflicts.length}<p>Nothing changed since the last commit.</p>{/if}

  {#if git.log.length}
    <h3><span class="t">History</span></h3>
    <div class="graph" style:--in="{30 + woven.wide * 16}px">
      {#each git.log as c, i (c.id)}
        <button class="commit knot" class:on={shown?.commit?.id === c.id} aria-current={shown?.commit?.id === c.id || undefined} aria-label="{c.title}, {c.who}, {ago(c.when)}{c.there ? '' : ', only here'}" title="{c.title}{c.text ? `\n\n${c.text}` : ''}&#10;&#10;{c.who}, {ago(c.when)}{c.there ? '' : '\nNot pushed yet'}" onclick={() => choose(c)}><span>{c.title}</span><small>{age(c.when)}</small></button>
      {/each}
      <!-- The branch as a thread. What only lies here is loose. -->
      <svg aria-hidden="true" width={16 + woven.wide * 16} height={git.log.length * 26}>
        {#each woven.lines as l, i (i)}<path class:side={l.lane > 0} class:loose={!l.there} d={l.d} />{/each}
        {#each git.log as c, i (c.id)}<path class="tick" d="M{3 + woven.lane[i] * 16} {13 + i * 26}h10" />{/each}
      </svg>
    </div>
    {#if git.log.some((c) => !c.there)}<div class="legend"><State is="loose" />Only here, not pushed yet</div>{/if}
  {/if}
{/if}

<style>
  h2 { margin: 0; padding: 0 12px; font-size: 13px; font-weight: 600; line-height: 40px; color: var(--ink-hi); }
  h3 { display: flex; align-items: center; gap: 2px; height: 34px; margin: 8px 0 0; padding: 0 12px; font-size: 13px; font-weight: 600; color: var(--ink-hi); }
  .t { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .n { flex: none; min-width: 8px; margin-left: 4px; color: var(--ink-3); text-align: right; }
  p { margin: 0; padding: 6px 12px; color: var(--ink-3); overflow-wrap: anywhere; }
  .flat, .calm { padding: 0; }
  .pad { display: flex; flex-direction: column; gap: 8px; padding: 0 12px; }
  .sep-sm { width: 1px; height: 14px; margin: 0 3px; background: var(--line); }
  .go:disabled { background: var(--panel); border: 1px solid var(--edge-off); color: var(--off); cursor: default; opacity: 1; }
  .message { position: relative; }
  textarea { display: block; width: 100%; min-height: 58px; max-height: 220px; field-sizing: content; padding: 8px 32px 8px 10px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: inherit; resize: none; overflow: hidden auto; user-select: text; }
  textarea:focus { outline: 0; border-color: var(--ink-hi); }
  .message .icon { position: absolute; right: 4px; bottom: 4px; height: 24px; color: var(--ink-3); }
  .go, .plain { display: flex; align-items: center; justify-content: center; gap: 7px; min-height: 28px; padding: 3px 8px; border-radius: 2px; white-space: normal; overflow-wrap: anywhere; }
  .go i { flex: none; }
  .go { background: var(--blue); color: var(--on); font-weight: 600; }
  .go:hover:enabled { background: var(--blue-hover); }
  .go.needs-msg { background: var(--panel); border: 1px solid var(--edge-off); color: var(--off); }
  .go.needs-msg:hover:enabled { background: var(--hover-2); border-color: var(--edge); color: var(--ink); }
  .go.second, .plain { border: 1px solid var(--edge); background: none; color: var(--ink); }
  .go.second:hover:enabled, .plain:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  button:disabled { opacity: 0.5; cursor: default; }
  .ask { display: flex; flex-direction: column; gap: 6px; padding: 8px; background: var(--over); border-radius: 2px; }
  .ask p { color: var(--ink-hi); }
  .confirm-row { margin: 0 12px 6px; }
  .acts { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 6px; }
  .row { display: flex; align-items: center; height: 26px; padding-right: 12px; }
  .row.on .file span { font-weight: 700; }
  .row:hover, .row:focus-within { background: var(--hover); }
  .row.on { position: relative; margin-right: -13px; padding-right: 25px; background: var(--sel); color: var(--ink-hi); box-shadow: 0 -3px var(--panel), 0 3px var(--panel); }
  .file { display: flex; flex: 1; align-items: center; gap: 8px; min-width: 0; height: 100%; padding-left: 12px; text-align: left; }
  .file i { flex: none; font-size: 16px; }
  .file span { flex: 0 1 auto; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: 12px/19px var(--mono); }
  .file small { flex: 1 2 0; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 12px; color: var(--ink-3); }
  .hint { margin: 0; padding: 0; color: var(--ink-3); }
  .solve { display: flex; flex-wrap: wrap; align-items: center; gap: 0 8px; min-height: 24px; padding: 0 12px 0 40px; white-space: nowrap; font-size: 12px; }
  .solve span { flex: 1 0 auto; color: var(--ink-3); }
  .text { min-height: 24px; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .text:hover:enabled { text-decoration: underline; }
  .do { display: flex; flex: none; opacity: 0; pointer-events: none; }
  .row:hover .do, .row:focus-within .do { opacity: 1; pointer-events: auto; }
  @media (hover: none) { .do { opacity: 1; pointer-events: auto; } }
  .icon { display: grid; place-items: center; width: 24px; height: 22px; flex: none; border-radius: 2px; }
  .icon:hover:enabled { background: var(--hover-2); }
  b { flex: none; min-width: 7px; margin-left: 4px; font: 12px/19px var(--mono); text-align: right; }
  .added, .new { color: var(--lichen); }
  .deleted { color: var(--madder); }
  .file .deleted { text-decoration: line-through; }
  .conflict { color: var(--madder); }
  .graph { position: relative; }
  svg { position: absolute; left: 12px; top: 0; fill: none; stroke: var(--ink-hi); stroke-width: 2; pointer-events: none; }
  svg .side { stroke: var(--ink-3); }
  svg .loose { stroke-dasharray: 6 5; }
  svg .tick { stroke: var(--ink-hi); stroke-width: 4; }
  .legend { display: flex; align-items: center; gap: 8px; padding: 22px 12px 14px; font-size: 12px; line-height: 17px; color: var(--ink-3); }
  .commit { position: relative; display: flex; align-items: center; gap: 8px; width: 100%; height: 26px; padding: 0 12px 0 var(--in); text-align: left; }
  .commit small { flex: none; margin-left: auto; font-size: 12px; color: var(--ink-3); }
  .commit:hover { background: var(--hover); }
  .commit.on { position: relative; margin-right: -13px; padding-right: 25px; background: var(--sel); color: var(--ink-hi); box-shadow: 0 -3px var(--panel), 0 3px var(--panel); width: calc(100% + 13px); }
  .commit span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
