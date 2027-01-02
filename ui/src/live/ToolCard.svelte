<script lang="ts">
  // Something the agent did or wants to do: a line that says it, and what is behind it once it is opened.
  import { getContext, tick } from "svelte";
  import type { Snippet } from "svelte";
  import type { Tool } from "./agents.svelte.ts";
  import { memory } from "./memory.ts";
  import { gave, hands, helps, input, step } from "./steps.ts";
  import { took } from "./usage.ts";
  import { isDesign } from "./draw.svelte.ts";
  import Coded from "./Coded.svelte";
  import Linked from "./Linked.svelte";
  import State from "./State.svelte";
  import DiffLines from "./DiffLines.svelte";
  import Says from "./Says.svelte";
  import { AimGuard } from "./aim.ts";
  import { watchMove } from "./move.ts";
  import ElicitationForm from "./ElicitationForm.svelte";
  import Given from "./Given.svelte";
  import type { View } from "./given.ts";

  let { tool, by, handed, may, note, full = false, open = $bindable({}), at = "", began, oncopy, onopen, onanswer, onallowturn }: { tool: Tool; /** Where weft gives a file that the agent handed over. */ handed?: (i: number) => string; full?: boolean; open?: Record<string, boolean>; at?: string; began?: number; oncopy?: (s: string) => void; onopen?: () => void; by: string; may?: string; note?: Snippet; onanswer: (choice: string, custom?: string, values?: Record<string, unknown>) => Promise<void> | void; onallowturn?: (choice: string) => void } = $props();
  const openFile = getContext<(path: string, line?: number) => void>("file");
  const view = getContext<((v: View) => void) | undefined>("view");
  const reveal = getContext<(() => { icon: string; label: string; run: (v: View) => unknown } | undefined) | undefined>("reveal");
  const given = $derived(!!handed && !!view && hands(tool) && tool.status === "completed");
  let picked = $state<string[]>([]);
  let otherText = $state("");

  function togglePick(opt: string) {
    picked = picked.includes(opt) ? picked.filter((x) => x !== opt) : [...picked, opt];
  }
  function submitMulti() {
    const parts = [...picked, ...(otherText.trim() ? [otherText.trim()] : [])];
    if (!parts.length) return;
    onanswer("custom", parts.join("; "));
    picked = [];
    otherText = "";
  }
  function submitOther(e: SubmitEvent) {
    e.preventDefault();
    if (!otherText.trim()) return;
    onanswer("custom", otherText.trim());
    otherText = "";
  }

  // Open is what the person opened, or everything while they look at each step.
  const isOpen = (k: string) => open[`${at}${tool.id} ${k}`] ?? full;
  const turn = (k: string, e: MouseEvent) => {
    const card = (e.currentTarget as HTMLElement).closest(".card");
    if (!(open[`${at}${tool.id} ${k}`] = !isOpen(k))) return;
    void tick().then(() => card?.scrollIntoView({ block: "nearest" })); // the last step of a thread opens below the edge
  };

  const icons: Record<string, string> = { read: "eye", search: "search", fetch: "globe", think: "lightbulb", execute: "terminal", edit: "edit", delete: "trash", move: "arrow-right", switch_mode: "arrow-swap" };
  const own: Record<string, string> = { terminal: "terminal", git: "git-branch", web: "globe", page: "browser", canvas: "browser", agents: "hubot", thread: "hubot", comment: "comment", comments: "comment", app: "debug-restart" };
  const recalls = $derived(!!memory(tool));
  const icon = $derived(recalls ? "book" : hands(tool) ? "file" : helps(tool) || tool.title === "SubagentHandback" ? "hubot" : tool.words ? own[tool.weft?.split("_")[0] ?? ""] ?? "layout" : icons[tool.kind] ?? "tools");
  const status = $derived(tool.status);
  const says = $derived(tool.choices?.length ? "" : tool.back ? { running: "Running", done: "Done", failed: tool.code ? `Failed with code ${tool.code}` : "Failed", stopped: "Stopped" }[tool.back] : { pending: "", in_progress: "Running", completed: "Done", failed: "Failed", rejected: "Rejected", stopped: "Stopped" }[status] ?? "");
  const busy = $derived(tool.back ? tool.back === "running" : tool.status === "in_progress" || tool.status === "pending");
  const went = $derived(tool.back ? { running: "in_progress", done: "completed", failed: "failed", stopped: "stopped" }[tool.back] : tool.status);
  const title = $derived(tool.words || (/(?:^|_)ask_question$/i.test(tool.title) || /^tool ask_question\b/i.test(tool.title) ? "Asked a question" : tool.title));
  // Shorten absolute temp/home prefixes in permission cards so the target file stands out.
  const shortCmd = (s: string) => s.replace(/\/private\/var\/folders\/[^/\s]+\/[^/\s]+\/T\//g, "…/tmp/").replace(/\/var\/folders\/[^/\s]+\/[^/\s]+\/T\//g, "…/tmp/");
  // The title is what the agent says. What really runs stands above it.
  const bare = (s: string) => s.replace(/[`\s]+/g, " ").trim();
  const claims = $derived(tool.command && !tool.words && bare(tool.title) !== bare(tool.command) ? tool.title : "");
  const short = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const mod = /Mac/.test(navigator.platform) ? "⌘" : "Ctrl+";
  const keys = (kind: string) => (tool.choices?.filter((c) => c.kind === kind).length === 1 ? { allow_once: ` (${mod}Enter)`, reject_once: ` (${mod}Backspace)` }[kind] ?? "" : "");
  const always = $derived(tool.choices?.find((c) => c.kind === "allow_always" && tool.choices!.length > 1));
  // What allows more than this one thing stands below the answers, never as one of the big buttons.
  const more = $derived(always ? tool.choices!.filter((c) => c.kind === "allow_always" && c !== always) : []);
  // What the agent shows with its question. Nobody can say yes to a plan that they can't read.
  const shows = $derived(tool.choices?.length && !tool.command && !tool.diffs?.length ? tool.output?.trim() ?? "" : "");
  const plan = $derived(tool.kind === "switch_mode" && !!shows);
  const isEditPermission = $derived(!tool.command && !tool.outside && (tool.kind === "edit" || (!!tool.diffs?.length && tool.kind !== "execute" && tool.kind !== "delete")));
  const allowOnceChoice = $derived(tool.choices?.find((c) => c.kind === "allow_once"));
  const canAllowTurn = $derived(isEditPermission && !!allowOnceChoice && !!onallowturn);
  const it = $derived(step(tool));
  const output = $derived(gave(tool.output));
  // A line for each thing that the agent gave, unless the step says all of it.
  const got = $derived(tool.kind === "execute" || tool.command ? tool.command || title : tool.words && it.what === tool.words ? "" : Object.keys(tool.input ?? {}).length > 1 || !it.what ? input(tool) : "");
  let now = $state(Date.now());
  $effect(() => {
    if (!busy || !began) return;
    now = Date.now();
    const id = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(id);
  });
  // A title that does not fit opens too.
  let name: HTMLElement | undefined = $state();
  let wide = $state(0);
  const cut = $derived(!!name && wide > 0 && (title.includes("\n") || name.scrollWidth > name.clientWidth + 1));
  // What goes on behind the talk opens in a tab of its own.
  const opens = $derived(!onopen && !hands(tool) && !tool.choices && (!!output || !!got || !!tool.images?.length || cut || isOpen("out")));
  // Agents write what they do into the title, often with the file's whole path; the file is shown by itself then.
  const read = $derived(!recalls && (tool.kind === "read" || hands(tool)) && tool.files?.length ? tool.files : null);

  // Guard approve/allow buttons against accidental pointer clicks right after mount or layout shift.
  const aimGuard = new AimGuard();
  let askEl = $state<HTMLElement | undefined>();
  let settled = $state(false);
  let settleTimer = 0;
  const guardKey = $derived(tool.choices?.length && !tool.question ? `${tool.id}:${tool.choices.map((c) => c.id).join(",")}` : "");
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
        const now = Date.now();
        aimGuard.noteRect(askEl?.getBoundingClientRect() ?? null, now); // it can have moved while the window was busy
        const left = aimGuard.remainingMs(now);
        if (left > 0) scheduleSettle(left);
        else settled = true;
      }, ms);
    }
  }
  function guardApprove(e: MouseEvent, fn: () => void) {
    const now = Date.now();
    const rect = askEl?.getBoundingClientRect() ?? null;
    if (aimGuard.shouldBlockEvent(e, now, rect)) {
      e.preventDefault();
      e.stopPropagation();
      scheduleSettle(aimGuard.remainingMs(now));
      return;
    }
    fn();
  }
  $effect(() => {
    const el = askEl;
    const key = guardKey;
    if (!el || !key) {
      clearSettleTimer();
      settled = true;
      return;
    }
    const readRect = () => el.getBoundingClientRect();
    aimGuard.mount(readRect(), Date.now());
    scheduleSettle(aimGuard.remainingMs());
    const checkShift = () => {
      const now = Date.now();
      if (aimGuard.noteRect(readRect(), now)) scheduleSettle(aimGuard.remainingMs(now));
    };
    const still = watchMove(el, checkShift);
    return () => {
      clearSettleTimer();
      still();
    };
  });
  /** A name with the characters in it that can't be seen, or that turn the others around. */
  const seen = (name: string) => name.replace(/[\p{Cc}\p{Cf}\u2028\u2029\u115f\u1160\u3164\uffa0]/gu, (c) => `⟨U+${c.codePointAt(0)!.toString(16).toUpperCase().padStart(4, "0")}⟩`);
</script>

{#snippet box(what: string, text: string)}
  <div class="part"><div class="of"><span>{what}</span><button class="icon" aria-label="Copy the {what.toLowerCase()}" title="Copy" onclick={() => oncopy?.(text)}><i aria-hidden="true" class="codicon codicon-copy"></i></button></div>
    <pre class="more">{#if what === "Command"}<Coded {text} />{:else}<Linked {text} />{/if}</pre></div>
{/snippet}

{#snippet behind()}
  {#if got}{@render box(tool.kind === "execute" || tool.command ? "Command" : "Input", got)}{/if}
  {#each tool.images ?? [] as p, i (i)}{@const url = `data:${p.mime};base64,${p.data}`}<button class="saw" aria-label="Open the picture" title="Open the picture" onclick={() => view?.({ url, name: "What the agent saw", type: p.mime })}><img src={url} alt="What the agent saw" /></button>{/each}
  {#if output}{@render box("Output", output)}{:else if !busy && !tool.output && !tool.images?.length}<p class="none">It gave no output.</p>{/if}
{/snippet}

{#if tool.questionFallback}
  <div class="line subtle">
    <i aria-hidden="true" class="codicon codicon-question"></i>
    <span class="verb">Asked below</span>
  </div>
{:else if tool.elicitation}
  <ElicitationForm elicitation={tool.elicitation} {by} pending={!!tool.choices?.length} onanswer={(choice, values) => onanswer(choice, undefined, values)} />
{:else if tool.question && tool.choices?.length}
  {@const q = tool.question}
  {@const opts = tool.choices.filter((c) => c.kind === "question_option")}
  <div class="cards asks qcard" role="group" aria-label="Question from {by}">
    <div class="who"><State is="asks" /><h3>{by} asks you</h3>{#if q.multi}<span class="qhint">Choose one or more</span>{/if}</div>
    <p class="qtext"><Linked text={q.text} /></p>
    <div class="qopts">
      {#each opts as c, i (c.id)}
        {#if q.multi}
          {@const on = picked.includes(c.name)}
          <button class="qopt" class:on aria-pressed={on} onclick={() => togglePick(c.name)}>
            <span class="qnum">{on ? "✓" : i + 1}</span>
            <span class="qlabel">{c.name}</span>
          </button>
        {:else}
          <button class="qopt" onclick={() => onanswer(c.id)}>
            <span class="qnum">{i + 1}</span>
            <span class="qlabel">{c.name}</span>
          </button>
        {/if}
      {/each}
    </div>
    <form class="qother" onsubmit={q.multi ? (e) => { e.preventDefault(); submitMulti(); } : submitOther}>
      <input type="text" placeholder="Other answer" aria-label="Other answer" bind:value={otherText} spellcheck="false" />
      {#if q.multi}
        <button class="qsend" disabled={!picked.length && !otherText.trim()}>Send</button>
      {:else}
        <button class="qsend" disabled={!otherText.trim()}>Reply</button>
      {/if}
    </form>
  </div>
{:else if tool.question}
  <div class="qdone">
    <div class="qdone-head"><i aria-hidden="true" class="codicon codicon-question"></i><span><Linked text={tool.question.text} /></span></div>
    {#if tool.question.answer}<div class="qdone-ans"><State is="done" /><span>{tool.question.answer}</span></div>{/if}
  </div>
{:else if tool.choices?.length}
  <!-- What the agent asks lies over everything around it. -->
  <div class="cards asks" bind:this={askEl} data-settled={settled ? "true" : "false"}>
    <div class="who"><State is="asks" /><h3>{by} asks you</h3></div>
    {#if may || tool.choices.some((c) => c.kind.startsWith("reject"))}<span class="may">{may ?? { execute: "May it run this command?", ...(tool.command ? { other: "May it run this command?" } : {}), edit: "May it change this file?", delete: "May it delete this?", move: "May it move this?", fetch: "May it read this page?", ...(plan ? { switch_mode: "May it begin with this plan?" } : {}) }[tool.kind] ?? "May it do this?"}</span>{:else}<span class="may"></span>{/if}
    {#each tool.diffs ?? [] as d, i (i)}
      <div class="card"><button class="head" title={d.path} disabled><i aria-hidden="true" class="codicon codicon-edit"></i><span class="name mono whole">{seen(d.path)}</span><span class="plus">+{d.plus}</span>{#if d.minus}<span class="minus">−{d.minus}</span>{/if}</button>
        <!-- The lines of a design are long, so here are only those that change. -->
        <div class="more">{#each d.hunks as h, j (j)}<DiffLines hunk={isDesign(d.path) ? { ...h, lines: h.lines.filter((l) => l.op.trim()) } : h} wrap={isDesign(d.path)} />{/each}</div></div>
    {:else}
      {#if !plan}<div class="card"><div class="head big"><i aria-hidden="true" class="codicon codicon-{icon}"></i><span class="name whole" class:mono={tool.kind === "execute" || !!tool.command}>{shortCmd(tool.command || title)}</span></div></div>{/if}
      {#if shows}<div class="card shows" role="region" aria-label={plan ? "The plan" : "What it shows"}><Says text={shows} /></div>{/if}
    {/each}
    {#if tool.command && tool.diffs?.length}<p class="why">It also runs <code>{tool.command}</code></p>{/if}
    {#if tool.dir || tool.more}<p class="why">{#if tool.dir}In the folder <code>{tool.dir}</code>{/if}{#if tool.more}{tool.dir ? ", with " : "With "}<code>{tool.more}</code>{/if}</p>{/if}
    {#if claims}<p class="why">It says: “{claims}”</p>{/if}
    {#if tool.outside || tool.why}<p class="why">{#if tool.outside}<strong>This leaves the agent's own sandbox.</strong>{" "}{/if}{#if tool.why}It says: “{tool.why}”{/if}</p>{/if}
    <div class="ask" role="group" aria-label="The agent asks">
      {#each [...tool.choices].filter((c) => c === always ? false : !more.includes(c)).sort((a, b) => Number(b.kind.startsWith("reject")) - Number(a.kind.startsWith("reject"))) as c (c.id)}
        {@const guarded = !c.kind.startsWith("reject")}
        <button class:settling={guarded && !settled} aria-disabled={(guarded && !settled) || undefined} title={c.name + keys(c.kind)} onclick={(e) => (guarded ? guardApprove(e, () => onanswer(c.id)) : onanswer(c.id))}>{c.name}{#if keys(c.kind)}<kbd aria-hidden="true">{keys(c.kind).slice(2, -1)}</kbd>{/if}</button>
      {/each}
    </div>
    {#if always}<p><button class="always" class:settling={!settled} aria-disabled={!settled || undefined} title={tool.always ? `Never asks again in this project for: ${tool.always}` : always.name} onclick={(e) => guardApprove(e, () => onanswer(always.id))}>{always.name}</button>{#if tool.always}{" "}covers only {#if tool.always === title || (tool.command && tool.always?.startsWith(tool.command))}this exact command{:else}<code>{tool.always}</code>{/if}, in this project.{/if}</p>{/if}
    {#each more as c (c.id)}<p><button class="always" class:settling={!settled} aria-disabled={!settled || undefined} title={c.name} onclick={(e) => guardApprove(e, () => onanswer(c.id))}>{c.name}</button></p>{/each}
    {#if canAllowTurn}<p><button class="always" class:settling={!settled} aria-disabled={!settled || undefined} title="Allows this edit and similar in-sandbox edits for the rest of this turn only" onclick={(e) => guardApprove(e, () => onallowturn?.(allowOnceChoice!.id))}>Allow similar edits this turn</button> Applies to in-sandbox edits until this turn ends.</p>{/if}
    {#if note}<p>{@render note()}</p>{/if}
  </div>
{:else if given}
  <Given {tool} at={handed!} act={reveal?.()} onview={view!} onopen={(path, url, a) => (a.temp || /^(\/|[a-z]:)/i.test(path) ? reveal?.()?.run({ url, name: a.name, type: "", file: a.name, path }) : openFile(path))} />
{:else}
  <div class="cards">
    {#each tool.diffs ?? [] as d, i (i)}
      <div class="card plain">
        <button class="head" aria-expanded={isOpen(`d${i}`)} title={d.path} onclick={(e) => turn(`d${i}`, e)}>
          <span class="did" class:now={busy}>{recalls && (busy || tool.status === "completed") ? it.did : busy ? "Editing" : tool.status === "completed" ? "Edited" : "Edit"}</span><span class="name mono">{short(d.path)}</span>
          {#if says && tool.status !== "completed" && !busy}<span class="says bad">{says}</span>{/if}
          <span class="plus">+{d.plus}</span>{#if d.minus}<span class="minus">−{d.minus}</span>{/if}{#if busy}<State is="working" />{/if}
          <i aria-hidden="true" class="codicon codicon-chevron-{isOpen(`d${i}`) ? 'down' : 'right'} twist"></i>
        </button>
        {#if isOpen(`d${i}`)}<div class="more">{#each d.hunks as h, j (j)}<DiffLines hunk={isDesign(d.path) ? { ...h, lines: h.lines.filter((l) => l.op.trim()) } : h} wrap={isDesign(d.path)} />{/each}</div>{/if}
      </div>
    {:else}
      <div class="card plain">
        <div class="head" class:whole={isOpen("out") && !it.code}>
          {#if !recalls && tool.kind === "edit" && tool.files?.length}<span class="did" class:now={busy}>{busy ? "Editing" : status === "completed" ? "Edited" : "Edit"}</span><span class="name mono">{tool.files.map((f) => short(f.path)).join(" ")}</span>
          {:else if read}<i aria-hidden="true" class="codicon codicon-{icon}"></i><span class="did" class:now={busy}>{it.did}</span>{#each read as f, i (i)}<button class="file" title="Open {f.path}" onclick={() => openFile(f.path, f.line)}>{short(f.path)}{f.line && f.line > 1 ? `:${f.line}` : ""}</button>{/each}
          {:else}<i aria-hidden="true" class="codicon codicon-{icon}"></i>{#if it.did}<span class="did" class:now={busy}>{it.did}</span>{/if}{#if it.what}<span class="name" class:goes={!!onopen} class:mono={it.code} class:whole={isOpen("out") && !it.code} bind:this={name} bind:clientWidth={wide}>{it.what}</span>{/if}{/if}
          {#if busy}<span class="sr">{says}</span><State is="working" />{#if began && now - began >= 1000}<span class="says time">{took(Math.floor((now - began) / 1000) * 1000)}</span>{/if}{:else if went === "completed" && (it.did || tool.about || tool.kind === "edit")}<span class="sr">{says}</span>{:else if says}<span class="says" class:bad={!/completed|stopped/.test(went)}>{says}</span>{/if}
          {#if onopen}<button class="all" aria-label="Open {it.what}, {says}" title="Open {it.what}" onclick={onopen}></button>{/if}
          {#if opens}<i aria-hidden="true" class="codicon codicon-chevron-{isOpen('out') ? 'down' : 'right'} twist"></i><button class="all" aria-expanded={isOpen("out")} aria-label="{[it.did, it.what].filter(Boolean).join(' ')} {says}" title={title} onclick={(e) => turn("out", e)}></button>{/if}
        </div>
        {#if opens && isOpen("out")}<div class="behind">{@render behind()}</div>{/if}
      </div>
    {/each}
  </div>
{/if}

<style>
  .file { position: relative; z-index: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  button.file { color: var(--ink-hi); font: 12px/19px var(--mono); }
  .saw { display: block; align-self: flex-start; max-width: 100%; padding: 0; cursor: zoom-in; }
  button.file:hover { text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .cards { display: flex; flex-direction: column; gap: 7px; }
  .head { display: flex; align-items: center; gap: 7px; width: 100%; min-height: 23px; margin: -2px 0; text-align: left; }
  .head:disabled { cursor: default; }
  .head i { flex: none; color: var(--ink-3); font-size: 14px; }
  .plain .name { flex: 0 1 auto; color: var(--ink-3); }
  .plain .name.mono { color: var(--ink-hi); }
  .plain .name.goes { color: var(--ink-hi); text-decoration: underline var(--edge-2); text-underline-offset: 3px; }
  .plain .head:hover .name.goes { text-decoration-color: currentColor; }
  .plain .head:hover:enabled .name { color: var(--ink-hi); }
  .plain .more { margin-top: 6px; }
  .shows { max-height: min(46vh, 420px); overflow: auto; padding: 10px 12px; user-select: text; }
  div.head { position: relative; }
  /* The whole line opens the step. What is a button of its own lies over that. */
  .all { position: absolute; inset: 0; cursor: pointer; }
  .plain .head:hover:has(.all) :is(.name, .did, .twist) { color: var(--ink-hi); }
  .plain .head.whole { align-items: flex-start; }
  .behind { display: flex; flex-direction: column; gap: 8px; margin: 6px 0 8px; }
  .behind img { display: block; max-width: 100%; border: 1px solid var(--edge); }
  .of .icon { display: grid; width: 24px; height: 24px; margin: -2px 0; place-items: center; }
  .of { display: flex; align-items: center; justify-content: space-between; min-height: 24px; color: var(--ink-3); }
  .behind .none { margin: 0; color: var(--ink-3); }
  .time { font-variant-numeric: tabular-nums; }
  .did { flex: none; color: var(--ink-3); }
  .did.now { color: var(--ink); }
  .name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .head:has(.whole) { align-items: flex-start; }
  .name.whole { white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
  .mono { font: 12px/19px var(--mono); }
  .says { flex: none; color: var(--ink-3); }
  .says.bad { color: var(--madder); }
  .plus, .minus { flex: none; font: 12px/19px var(--mono); }
  .plus { color: var(--lichen); }
  .minus { color: var(--madder); }
  .more { margin: 0; max-height: 280px; overflow: auto; background: var(--well); }
  pre.more { padding: 6px 8px; font: 12px/18px var(--mono); white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
  .asks { gap: 0; margin: 16px -16px 16px -44px; padding: 20px 16px 14px 21px; background: linear-gradient(var(--weld), var(--weld)) 0 1px / 100% 1px no-repeat, linear-gradient(var(--weld), var(--weld)) 0 4px / 100% 1px no-repeat, linear-gradient(var(--weld), var(--weld)) 0 7px / 100% 1px no-repeat, var(--over); box-shadow: 0 0 0 3px var(--panel); }
  .may { margin: 9px 0; }
  /* What it wants to do scrolls by itself, so that the question and its answers stay in sight. */
  .asks { overflow-y: auto; max-height: max(150px, calc(var(--high, 100vh) - 44px)); }
  :global(.low) .asks { max-height: max(150px, calc(var(--high) - 20px)); margin-block: 6px 0; padding-block: 14px 8px; }
  :global(.low) .asks .may { margin: 0 0 6px; }
  :global(.low) .asks:has(.may:not(:empty)) .who h3 { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
  :global(.low) .asks:has(.may:not(:empty)) .who { height: 0; overflow: visible; transform: translateY(3px); }
  :global(.low) .asks .may:not(:empty) { margin-left: 35px; }
  .why { margin: 0 0 8px; color: var(--ink-3); overflow-wrap: anywhere; }
  .why strong { color: var(--ink-hi); font-weight: 600; }
  :global(.low) .asks > .card { min-height: 40px; margin-bottom: 4px; }
  .asks > * { flex: none; }
  .asks > .card { flex: 0 1 auto; min-height: 46px; overflow: auto; }
  .who { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 10px; }
  h3 { margin: 0; min-width: 0; overflow-wrap: anywhere; font-size: 15px; font-weight: 600; line-height: 19px; color: var(--ink-hi); }
  .asks .card { margin-bottom: 8px; border: 1px solid var(--edge-2); border-radius: 2px; background: var(--well); }
  .asks .head { margin: 0; padding: 4px 12px; gap: 10px; }
  .asks .head.big { min-height: 38px; padding: 9px 12px; }
  .asks .head i { font-size: 16px; line-height: 19px; color: var(--ink-hi); }
  .asks .name { color: var(--ink-hi); }
  .asks .mono { font-size: 13px; }
  .asks .more { border-top: 1px solid var(--line-2); }
  .ask { display: flex; flex-wrap: wrap; gap: 8px; margin: 6px 0 20px; }
  .ask:has(kbd) { row-gap: 26px; }
  .ask button { position: relative; flex: 1 1 130px; min-height: 32px; padding: 3px 11px; border: 1px solid var(--ink-hi); border-radius: 2px; color: var(--ink-hi); font-weight: 600; white-space: normal; transition: opacity 150ms ease-out; }
  .ask button:hover { background: var(--blue); color: var(--on); }
  .ask button.settling, .always.settling { opacity: 0.65; }
  @media (prefers-reduced-motion: reduce) { .ask button, .always { transition: none; } }
  kbd { position: absolute; left: 0; right: 0; top: calc(100% + 5px); font: 11px/19px var(--mono); color: var(--ink-2); pointer-events: none; }
  .ask:not(:has(kbd)) { margin-bottom: 6px; }
  :global(.low) .ask { margin-block: 4px 0; }
  :global(.low) .ask:has(kbd) { row-gap: 8px; }
  :global(.low) .ask kbd { display: none; }
  :global(.low) .ask + p { margin-top: 5px; }
  p { margin: 9px 0 0; color: var(--ink-2); font-size: 12px; line-height: 17px; overflow-wrap: anywhere; }
  .always { position: relative; min-height: 24px; white-space: normal; text-align: left; overflow-wrap: anywhere; color: var(--ink-hi); text-decoration: underline; text-underline-offset: 3px; transition: opacity 150ms ease-out; }
  code { font: 12px var(--mono); color: var(--ink); }
  .line.subtle { opacity: 0.72; }
  .qhint { margin-left: auto; font-size: 12px; color: var(--ink-3); white-space: nowrap; }
  .qtext { margin: 10px 0 8px; color: var(--ink-hi); font-size: 13px; line-height: 19px; }
  .qopts { display: flex; flex-direction: column; gap: 5px; margin-bottom: 8px; }
  .qopt { display: flex; align-items: flex-start; gap: 9px; width: 100%; padding: 7px 10px; border: 1px solid var(--edge-2); border-radius: 2px; background: var(--well); color: var(--ink); text-align: left; white-space: normal; }
  .qopt:hover, .qopt:focus-visible { border-color: var(--ink-hi); background: var(--hover-2); color: var(--ink-hi); }
  .qopt.on { border-color: var(--blue); background: var(--hover-2); color: var(--ink-hi); }
  .qnum { display: grid; place-items: center; flex: none; width: 20px; height: 20px; margin-top: -1px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--panel); color: var(--ink-2); font: 600 11px/18px var(--mono); }
  .qopt.on .qnum { background: var(--blue); border-color: var(--blue); color: var(--on); }
  .qlabel { flex: 1; min-width: 0; line-height: 18px; overflow-wrap: anywhere; }
  .qother { display: flex; gap: 6px; margin-top: 2px; }
  .qother input { flex: 1; min-width: 0; height: 28px; padding: 0 9px; border: 1px solid var(--edge-2); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: inherit; user-select: text; }
  .qother input:focus { border-color: var(--ink-hi); }
  .qsend { flex: none; height: 28px; padding: 0 12px; border-radius: 2px; background: var(--blue); color: var(--on); font-weight: 600; }
  .qsend:hover:enabled { background: var(--blue-hover); }
  .qsend:disabled { background: var(--over); color: var(--off); cursor: default; }
  .qdone { display: flex; flex-direction: column; gap: 4px; padding: 7px 10px; border: 0; border-radius: 0; background: var(--raised); }
  .qdone-head { display: flex; align-items: baseline; gap: 6px; color: var(--ink-2); font-size: 12px; }
  .qdone-head i { flex: none; font-size: 13px; color: var(--ink-3); }
  .qdone-ans { display: flex; align-items: center; gap: 8px; color: var(--ink-hi); font-size: 12px; font-weight: 600; }
  .qdone-head span, .qdone-ans span { min-width: 0; overflow-wrap: anywhere; }
</style>
