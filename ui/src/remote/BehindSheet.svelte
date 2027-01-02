<script lang="ts">
  // One thing that goes on behind the talk, on the phone: what a command prints, or what a subagent does.
  import { onDestroy, tick, untrack, type Snippet } from "svelte";
  import type { Entry } from "../live/agentTypes.ts";
  import { how } from "../live/behind.ts";
  import Coded from "../live/Coded.svelte";
  import Linked from "../live/Linked.svelte";
  import Says from "../live/Says.svelte";
  import { took } from "../live/usage.ts";
  import { getPrinted, type RemoteEntry } from "./api.ts";
  import MobileSheet from "./MobileSheet.svelte";
  import StatusDot from "./StatusDot.svelte";

  let { thread, entry, told, steps, by, canStop, stopping, onstop, onclose, onback, onopen, oneStep }: {
    thread: string;
    entry: RemoteEntry;
    /** It opens at what it told in the end. */
    told: () => boolean;
    /** What the subagent did. */
    steps: RemoteEntry[];
    by: string;
    canStop: boolean;
    stopping: boolean;
    onstop: () => void;
    onclose: () => void;
    onback?: () => void;
    onopen: (e: RemoteEntry) => void;
    oneStep: Snippet<[RemoteEntry]>;
  } = $props();

  const e = $derived(entry as unknown as Entry);
  const is = $derived(how(e));
  const going = $derived(is === "working");
  const command = $derived(e.sub ? "" : e.tool!.command || e.tool!.title);
  const name = $derived(e.sub ? e.tool!.title : e.tool!.about || "Background command");

  let now = $state(Date.now());
  $effect(() => {
    if (!going) return;
    now = Date.now();
    const id = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(id);
  });
  const time = $derived(
    took(Math.max(0, e.ended ? e.ended - (e.began ?? 0) : Math.floor((now - (e.began ?? now)) / 1000) * 1000)),
  );
  const says = $derived(
    {
      working: `Running for ${time}`,
      asks: "",
      done: `Finished after ${time}`,
      failed: `Failed${e.tool!.code ? ` with code ${e.tool!.code}` : ""} after ${time}`,
      stopped: `Stopped after ${time}`,
    }[is],
  );

  let live = $state("");
  let wrong = $state("");
  $effect(() => {
    if (!going || e.sub) return;
    const id = e.id;
    let gone = false;
    let timer = 0;
    const look = async () => {
      try {
        const { text } = await getPrinted(thread, id);
        if (!gone) {
          live = text;
          wrong = "";
        }
      } catch {
        if (!gone) wrong = "No answer from your computer. It tries again.";
      }
      if (!gone) timer = window.setTimeout(look, 2000);
    };
    void untrack(look);
    return () => {
      gone = true;
      clearTimeout(timer);
    };
  });
  const text = $derived((going ? live : (e.tool!.output ?? "")).replace(/\n+$/, ""));

  const MOST = 100;
  let all = $state(false);
  const shown = $derived(all ? steps : steps.slice(-MOST));
  const words = (s: string) => s.replace(/\s+/g, " ").trim();
  const report = $derived(
    e.sub?.report && !steps.some((x) => x.type === "text" && words(x.text ?? "").includes(words(e.sub!.report!)))
      ? e.sub.report
      : "",
  );

  // A long task stands in a few lines, so that the work below it is in sight.
  const LINES = 8 * 21;
  let high = $state(0);
  let whole = $state(false);

  const atEnd = (node: HTMLElement) => void (untrack(told) && tick().then(() => [...node.querySelectorAll<HTMLElement>(".words, .out")].at(-1)?.scrollIntoView({ block: "start" })));

  let copied = $state("");
  let copyTimer = 0;
  onDestroy(() => clearTimeout(copyTimer));
  async function copy(what: string, s: string) {
    try {
      await navigator.clipboard.writeText(s);
      copied = what;
      clearTimeout(copyTimer);
      copyTimer = window.setTimeout(() => (copied = ""), 1600);
    } catch {
      wrong = "Could not copy.";
    }
  }
</script>

{#snippet box(what: string, s: string)}
  <div class="of">
    <span>{what}</span>
    <button class="copy" type="button" title="Copy" aria-label={copied === what ? "Copied" : `Copy the ${what.toLowerCase()}`} onclick={() => void copy(what, s)}>
      <i aria-hidden="true" class="codicon codicon-{copied === what ? 'check' : 'copy'}"></i>
    </button>
  </div>
{/snippet}

<MobileSheet label={name} whole side {onclose} {onback}>
  <div class="behind" use:atEnd>
    <p class="how">
      <StatusDot status={is === "stopped" ? "loose" : is} label={is} />
      <span class:bad={is === "failed"}>{e.sub ? `Subagent of ${by}. ` : ""}{says}</span>
      {#if going && canStop && e.sub?.canStop}
        <button class="btn stop" type="button" disabled={stopping} onclick={onstop}>{stopping ? "Stopping" : "Stop"}</button>
      {/if}
    </p>
    {#if wrong}<p class="none" role="status">{wrong}</p>{/if}
    {#if !e.sub}
      {@render box("Command", command)}
      <pre class="mono"><Coded text={command} /></pre>
      {#if text}
        {@render box("Output", text)}
        <pre class="mono out"><Linked {text} /></pre>
      {:else}<p class="none">{going ? "It has printed nothing yet." : "It printed nothing."}</p>{/if}
    {:else}
      {#if e.sub.task}
        <div class="task">
          <div class="some" class:cut={!whole && high > LINES + 42}><div bind:clientHeight={high}><Says text={e.sub.task} /></div></div>
          {#if high > LINES + 42}<button class="before" type="button" aria-expanded={whole} onclick={() => (whole = !whole)}>{whole ? "Show less" : "Show the whole task"}</button>{/if}
        </div>
      {/if}
      <div class="did">
        {#if steps.length > shown.length}
          <button class="before" type="button" onclick={() => (all = true)}>Show the {steps.length - shown.length} steps before</button>
        {/if}
        {#each shown as x (x.id)}
          {#if x.type === "text"}<div class="words"><Says text={x.text ?? ""} /></div>
          {:else if x.sub || x.tool?.back}
            <button class="before" type="button" onclick={() => onopen(x)}>{x.tool?.command || x.tool?.title}</button>
          {:else}{@render oneStep(x)}{/if}
        {:else}<p class="none">{going ? "It begins." : "It did nothing."}</p>{/each}
      </div>
      {#if report}<p class="none">What it told {by}</p><div class="words"><Says text={report} /></div>{/if}
    {/if}
  </div>
</MobileSheet>

<style>
  .behind { display: flex; flex-direction: column; gap: 10px; min-width: 0; font-size: 14px; line-height: 21px; color: var(--ink); }
  .how { display: flex; align-items: center; gap: 10px; min-height: 44px; margin: 0; color: var(--ink-2); font-size: 13px; }
  .how span { min-width: 0; }
  .how .bad { color: var(--madder); }
  .stop { flex: none; min-height: 44px; margin-left: auto; padding: 0 18px; }
  .of { display: flex; align-items: center; justify-content: space-between; min-height: 36px; margin-bottom: -10px; color: var(--ink-3); font-size: 13px; }
  .copy { display: grid; place-items: center; width: 44px; height: 44px; color: var(--ink-3); }
  pre { margin: 0; padding: 10px 12px; background: var(--well); font-size: 12px; line-height: 19px; white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
  .out { max-height: 60vh; overflow: auto; overflow-wrap: normal; white-space: pre; }
  .task { padding: 10px 12px; background: var(--raised); color: var(--ink-hi); }
  .cut { max-height: 168px; overflow: hidden; }
  .did { display: flex; flex-direction: column; gap: 4px; min-width: 0; padding-left: 12px; border-left: 2px solid var(--orchil); }
  .did > :global(.on-thread::before) { content: none; }
  .did > :global(.on-thread) { margin: 0; }
  .words { padding: 4px 0; min-width: 0; }
  .before { min-height: 44px; color: var(--ink-hi); font-size: 13px; text-align: left; text-decoration: underline; text-underline-offset: 3px; overflow-wrap: anywhere; }
  .none { margin: 0; color: var(--ink-3); font-size: 13px; }
</style>
