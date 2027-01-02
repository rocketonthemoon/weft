<script lang="ts">
  // One thing that goes on behind the talk, in a tab: what a command prints, or what a subagent does. The talk stays open beside it.
  import { tick, untrack } from "svelte";
  import type { Agents } from "./agents.svelte.ts";
  import type { Entry } from "./agentTypes.ts";
  import Coded from "./Coded.svelte";
  import Linked from "./Linked.svelte";
  import { how, nameOfTask } from "./behind.ts";
  import Says from "./Says.svelte";
  import State from "./State.svelte";
  import ToolCard from "./ToolCard.svelte";
  import { took } from "./usage.ts";

  let { agents, entry: e, onerror, onnote, onopen }: { agents: Agents; entry: Entry; onerror: (e: unknown) => void; onnote: (s: string, brief?: boolean) => void; onopen: (e: Entry) => void } = $props();
  const is = $derived(how(e));
  const going = $derived(is === "working");
  const by = $derived(agents.thread ? agents.nameOf(agents.thread) : "the agent");
  const command = $derived(e.sub ? "" : e.tool!.command || e.tool!.title);
  const name = $derived(nameOfTask(e));

  let now = $state(Date.now());
  $effect(() => {
    if (!going) return;
    now = Date.now();
    const id = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(id);
  });
  const time = $derived(!e.began ? "" : took(Math.max(0, e.ended ? e.ended - e.began : Math.floor((now - e.began) / 1000) * 1000)));
  const says = $derived.by(() => {
    if (e.sub) return `Subagent of ${by}${{ working: `, for ${time}`, done: `, done in ${time}`, failed: `, failed after ${time}`, stopped: `, stopped after ${time}`, asks: "" }[is]}`;
    return { working: `Running for ${time}`, done: `Finished after ${time}`, failed: `Failed${e.tool!.code ? ` with code ${e.tool!.code}` : ""} after ${time}`, stopped: `Stopped after ${time}`, asks: "" }[is];
  });

  // A command in the background prints to a file. Once it ended, its step has all of it.
  let live = $state("");
  $effect(() => {
    if (!going || e.sub) return;
    const [thread, id] = [agents.open, e.id];
    let gone = false;
    let timer = 0;
    const look = async () => {
      try {
        const { text } = await agents.ask<{ text: string }>("GET", `/live/threads/printed?id=${thread}&entry=${id}`);
        if (!gone) live = text;
      } catch { /* the next look says more */ }
      if (!gone) timer = window.setTimeout(look, 1000);
    };
    untrack(look);
    return () => { gone = true; clearTimeout(timer); };
  });
  const text = $derived((going ? live : e.tool!.output ?? "").replace(/\n+$/, ""));
  const cut = $derived(text.startsWith("…\n"));
  const lines = $derived(text ? (cut ? text.slice(2) : text).split("\n") : []);

  // What the subagent did and said.
  const MOST = 200;
  let all = $state(false);
  const steps = $derived(e.sub ? agents.every.filter((x) => x.of === e.sub!.id) : []);
  const shown = $derived(all ? steps : steps.slice(-MOST));
  const words = (s: string) => s.replace(/\s+/g, " ").trim();
  const report = $derived(e.sub?.report && !steps.some((x) => x.type === "text" && words(x.text ?? "").includes(words(e.sub!.report!))) ? e.sub.report : "");
  let opened = $state<Record<string, boolean>>({});
  let thoughts = $state<Record<number, boolean>>({});
  const copy = (s: string) => void navigator.clipboard.writeText(s).then(() => onnote("Copied", true), onerror);

  let stopping = $state(false);
  $effect(() => { void e.id; stopping = false; });
  async function stop() {
    stopping = true;
    try { await agents.act("stop-sub", { sub: e.sub!.id }); } catch (x) { stopping = false; onerror(x); }
  }

  // It follows the end, until the person looks further up.
  let box: HTMLElement | undefined = $state();
  let atEnd = true;
  $effect(() => {
    void [lines.length, steps.at(-1), e.ended];
    if (atEnd) tick().then(() => box?.scrollTo(0, box.scrollHeight));
  });
</script>

<section aria-label={e.sub ? `Subagent ${name}` : `Command ${name}`}>
  <div class="top"><State is={({ working: "working", asks: "asks", done: "done", failed: "failed", stopped: "loose" } as const)[is]} /><h2 class:mono={!e.sub && !e.tool!.about} title={name}>{name}</h2><small class:bad={is === "failed"}>{says}</small>
    {#if going && e.sub?.canStop}<button class="stop" disabled={stopping} onclick={stop}>{stopping ? "Stopping" : "Stop"}</button>{/if}</div>
  {#if !e.sub}
    <div class="cmd"><Coded text={command} /><button class="icon" aria-label="Copy the command" title="Copy the command" onclick={() => copy(command)}><i aria-hidden="true" class="codicon codicon-copy"></i></button>{#if lines.length}<button class="icon" aria-label="Copy the output" title="Copy the output" onclick={() => copy(text)}><i aria-hidden="true" class="codicon codicon-file-text"></i></button>{/if}</div>
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <div class="out" role="region" aria-label="What it prints" tabindex="0" bind:this={box} onscroll={() => (atEnd = box!.scrollTop + box!.clientHeight > box!.scrollHeight - 24)}>
      {#if cut}<p class="none">Only the end shows. The rest is longer than weft keeps.</p>{/if}
      {#if lines.length}<pre class:plain={cut}>{#each lines as l, i (i)}<span>{#if /:\/\/|www\./i.test(l)}<Linked text={l} />{:else}{l}{/if}{"\n"}</span>{/each}</pre>{:else}<p class="none">{going ? "It has printed nothing yet." : "It printed nothing."}</p>{/if}
    </div>
  {:else}
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <div class="talk" role="region" aria-label="What it does" tabindex="0" bind:this={box} onscroll={() => (atEnd = box!.scrollTop + box!.clientHeight > box!.scrollHeight - 24)}>
      {#if e.sub.task}<div class="task"><Says text={e.sub.task} /></div>{/if}
      <div class="did">
        {#if steps.length > shown.length}<button class="link" onclick={() => (all = true)}>Show the {steps.length - shown.length} steps before</button>{/if}
        {#each shown as x (x.id)}
          {#if x.type === "text"}<div class="words"><Says text={x.text ?? ""} /></div>
          {:else if x.type === "thought"}<div><button class="thought" aria-expanded={!!thoughts[x.id]} onclick={() => (thoughts[x.id] = !thoughts[x.id])}>Thought<i aria-hidden="true" class="codicon codicon-chevron-{thoughts[x.id] ? 'down' : 'right'}"></i></button>{#if thoughts[x.id]}<div class="thinking"><Says text={x.text ?? ""} /></div>{/if}</div>
          {:else if x.type === "plan"}<ul class="plan">{#each x.plan ?? [] as p, i (i)}<li class={p.status}><Linked text={p.text} /></li>{/each}</ul>
          {:else if x.tool}<ToolCard tool={x.tool} handed={(i) => `/live/handed?project=${agents.project}&thread=${encodeURIComponent(agents.open)}&entry=${x.id}&idx=${i}`} at="{x.id} " bind:open={opened} began={x.began} oncopy={copy} by="{name}, a subagent," onopen={x.sub || x.tool.back ? () => onopen(x) : undefined} onanswer={(choice, custom) => { agents.act("answer", { entry: x.id, choice, ...(custom ? { instead: { text: custom, images: [], about: null, marks: [], files: [] } } : {}) }).catch(onerror); }} />
          {/if}
        {:else}<p class="none">{going ? "It begins." : "It did nothing."}</p>{/each}
      </div>
      {#if report}<h3>What it told {by}</h3><div class="words"><Says text={report} /></div>{/if}
    </div>
  {/if}
</section>

<style>
  section { position: absolute; inset: 0; display: flex; flex-direction: column; background: var(--bg); color: var(--ink); }
  .top { display: flex; align-items: center; flex: none; gap: 10px; height: 48px; padding: 0 18px; }
  h2 { flex: 0 9999 auto; min-width: min(100%, 7em); margin: 0; overflow: hidden; color: var(--ink-hi); font-size: 14px; font-weight: 600; line-height: 20px; text-overflow: ellipsis; white-space: nowrap; }
  h2.mono { font: 600 13px/20px var(--mono); }
  small { flex: 0 1 auto; min-width: 0; overflow: hidden; color: var(--ink-3); font-size: 13px; text-overflow: ellipsis; white-space: nowrap; font-variant-numeric: tabular-nums; }
  .bad { color: var(--madder); }
  .stop { flex: none; height: 28px; margin-left: auto; padding: 0 14px; border: 1px solid var(--edge-2); border-radius: 2px; color: var(--ink-hi); }
  .stop:hover:enabled { border-color: var(--ink-hi); background: var(--hover); }
  .stop:disabled { color: var(--off); }
  .cmd { display: flex; align-items: flex-start; flex: none; gap: 2px; max-height: 120px; margin: 0 18px 12px; padding: 6px 6px 6px 12px; overflow: auto; background: var(--well); }
  .cmd :global(code) { flex: 1; min-width: 0; padding: 3px 0; color: var(--ink-hi); font: 13px/19px var(--mono); overflow-wrap: anywhere; white-space: pre-wrap; user-select: text; }
  .icon { display: grid; flex: none; place-items: center; width: 25px; height: 25px; border-radius: 2px; color: var(--ink-3); }
  .icon:hover { background: var(--hover-2); color: var(--ink-hi); }
  .out, .talk { flex: 1; min-height: 0; padding: 0 18px 18px; overflow: auto; }
  .out:focus-visible, .talk:focus-visible { outline: 1px solid var(--focus); outline-offset: -1px; }
  pre { margin: 0; counter-reset: line; font: 12.5px/21px var(--mono); white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
  pre:not(.plain) span { display: block; padding-left: 44px; text-indent: -44px; counter-increment: line; }
  pre:not(.plain) span::before { display: inline-block; width: 32px; margin-right: 12px; color: var(--ink-3); content: counter(line); text-align: right; text-indent: 0; }
  .talk { font-size: 13px; line-height: 20px; }
  .task { max-width: 760px; margin-bottom: 14px; padding: 10px 12px; background: var(--raised); color: var(--ink-hi); }
  .did { display: flex; flex-direction: column; gap: 8px; max-width: 760px; padding-left: 18px; border-left: 2px solid var(--orchil); }
  .words { padding: 4px 0; max-width: 760px; }
  h3 { margin: 18px 0 2px; color: var(--ink-3); font-size: 12px; font-weight: 400; }
  .none { margin: 0; color: var(--ink-3); }
  .thought { display: inline-flex; align-items: center; gap: 7px; color: var(--ink-3); }
  .thought:hover { color: var(--ink); }
  .thinking { margin-top: 6px; color: var(--ink-3); }
  .plan { margin: 0; padding-left: 18px; }
  .plan .completed { color: var(--ink-3); }
  .link { align-self: flex-start; color: var(--ink-hi); text-decoration: underline; text-underline-offset: 3px; }
</style>
