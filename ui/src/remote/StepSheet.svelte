<script lang="ts">
  // The steps that one line of the thread stands for, and each of them by itself: what the agent did, with what, and what came of it.
  import { onDestroy, tick, type Snippet } from "svelte";
  import type { Entry, Tool } from "../live/agentTypes.ts";
  import Coded from "../live/Coded.svelte";
  import Linked from "../live/Linked.svelte";
  import { memory } from "../live/memory.ts";
  import Says from "../live/Says.svelte";
  import { sought, sources } from "../live/sources.ts";
  import { fields, gave, hands, step } from "../live/steps.ts";
  import Sources from "./Sources.svelte";
  import { took } from "../live/usage.ts";
  import type { RemoteEntry } from "./api.ts";
  import MobileSheet from "./MobileSheet.svelte";
  import StatusDot from "./StatusDot.svelte";

  let { label, list, one, working, icon, far, onpick, from, onclose, more }: {
    label: string;
    /** Undefined if a step was opened right from the thread. */
    list?: RemoteEntry[];
    one?: RemoteEntry;
    working: boolean;
    icon: (t: Tool) => string;
    /** How much a subagent did so far. */
    far: (e: RemoteEntry) => string;
    onpick: (e?: RemoteEntry) => void;
    /** Back to what it was opened from, when that is no list of steps. */
    from?: () => void;
    onclose: () => void;
    /** Its files, changes and pictures. */
    more: Snippet<[RemoteEntry]>;
  } = $props();

  /** What the agent said, in a line or two: the marks of Markdown go. */
  const plain = (s: string) => s.replace(/```[\s\S]*?(?:```|$)/g, " ").replace(/\[([^\]]*)\]\([^)]*\)/g, "$1").replace(/^\s*(?:#+|[-*>]|\d+\.)\s+/gm, "").replace(/[*`]/g, "").replace(/\s+/g, " ").trim();
  const words = (e: RemoteEntry) => {
    if (!e.tool) return { did: e.type === "text" ? "" : "Thinking", what: e.type === "text" ? plain(e.text ?? "") : "", code: false, sub: "" };
    if (e.sub) return { did: "", what: e.tool.title, code: false, sub: far(e) };
    const it = step(e.tool as unknown as Tool);
    const q = sought(e.tool as unknown as Tool);
    if (q && it.what === q) return { did: it.did.replace(/ for$/, ""), what: "", code: false, sub: q };
    const what = it.what.split("\n")[0];
    return memory(e.tool as unknown as Tool) && what ? { did: it.did, what: "", code: false, sub: what } : { ...it, what, sub: "" };
  };
  const busy = (e: RemoteEntry) => (e.tool?.back ? e.tool.back === "running" : (working || !!e.sub) && /^(pending|in_progress)$/.test(e.tool?.status ?? ""));
  const bad = (e: RemoteEntry) => {
    const is = e.tool?.back ?? e.tool?.status ?? "";
    return { failed: "Failed", rejected: "Rejected", stopped: "Stopped" }[is] ?? "";
  };

  let now = $state(Date.now());
  const ticks = $derived(!!one && busy(one));
  $effect(() => {
    if (!ticks) return;
    now = Date.now();
    const id = setInterval(() => (now = Date.now()), 1000);
    return () => clearInterval(id);
  });
  const how = $derived.by(() => {
    if (!one?.tool) return null;
    const ms = one.began ? (busy(one) ? now : (one.ended ?? 0)) - one.began : 0;
    const time = ms >= 1000 ? took(Math.floor(ms / 1000) * 1000) : "";
    if (busy(one)) return { dot: "working", says: time ? `Running for ${time}` : "Running" };
    const is = bad(one);
    return { dot: is === "Failed" ? "failed" : is ? "loose" : "idle", says: (is || "Done") + (time ? ` after ${time}` : "") };
  });

  const t = $derived(one?.tool as unknown as Tool | undefined);
  const command = $derived(t && (t.kind === "execute" || t.command) ? t.command || t.title : "");
  const gives = $derived(t && !command && !hands(t as unknown as Tool) ? fields(t) : []); // what was handed over stands there itself
  const output = $derived(gave(t?.output));
  const found = $derived(t && sought(t) ? sources([{ tool: t }]) : []);
  // Of a search, what was asked and the pages it found. All that the agent gave and got is one press away.
  let all = $state(false);
  $effect(() => { void one?.id; all = false; });
  const brief = $derived(found.length > 0 && !all);
  const head = $derived(one ? words(one) : null);

  let rows: HTMLUListElement | undefined = $state();
  // Of what still goes on, the newest step shows, until the person looks at an earlier one.
  const atEnd = () => !rows?.lastElementChild || rows.lastElementChild.getBoundingClientRect().top < innerHeight;
  let follows = true;
  $effect.pre(() => { void list?.length; if (working && rows) follows = atEnd(); });
  $effect(() => { if (list?.length && working && !one && follows) rows?.lastElementChild?.scrollIntoView({ block: "end" }); });

  async function back() {
    const id = one?.id;
    onpick();
    await tick();
    const row = rows?.querySelector<HTMLElement>(`[data-step="${id}"]`);
    row?.scrollIntoView({ block: "center" });
    row?.focus({ preventScroll: true });
  }

  let copied = $state("");
  let timer = 0;
  onDestroy(() => clearTimeout(timer));
  async function copy(what: string, s: string) {
    try {
      await navigator.clipboard.writeText(s);
      copied = what;
    } catch {
      copied = "no";
    }
    clearTimeout(timer);
    timer = window.setTimeout(() => (copied = ""), 1600);
  }
</script>

{#snippet box(what: string, s: string)}
  <div class="part">
    <div class="of">
      <span>{what}</span>
      <button class="copy" type="button" title="Copy" aria-label={copied === what ? "Copied" : `Copy the ${what.toLowerCase()}`} onclick={() => void copy(what, s)}>
        <i aria-hidden="true" class="codicon codicon-{copied === what ? 'check' : 'copy'}"></i>
      </button>
    </div>
    <pre class="mono" class:out={what === "Output"}>{#if what === "Command"}<Coded text={s} />{:else}<Linked text={s} />{/if}</pre>
  </div>
{/snippet}

<MobileSheet label={one?.type === "text" ? "The agent said" : one?.type === "compact" ? "What the agent keeps" : head ? `${head.did} ${t && sought(t) ? "" : head.what || head.sub}`.trim() : label} whole side at={one?.id ?? label} {onclose} onback={one && list ? () => void back() : from}>
  {#if one}
    <div class="one">
      {#if how}<p class="how"><StatusDot status={how.dot} label="" /><span class:bad={how.dot === "failed"}>{how.says}</span></p>{/if}
      {#if one.type === "text" || one.type === "compact"}<Says text={one.text ?? ""} />{:else if !t}<p class="thought"><Linked text={one.text ?? ""} /></p>{/if}
      {#if t}
        {#if command}{@render box("Command", command)}{/if}
        {#if t.dir}<p class="none">In the folder <span class="mono">{t.dir}</span></p>{/if}
        {#if t.why}<p class="none"><Linked text={t.why} /></p>{/if}
        {@render more(one)}
        {#if brief}
          <div class="part"><div class="of"><span>Request</span></div><p class="asked"><Linked text={sought(t)} /></p></div>
          <div class="part"><div class="of"><span>Response</span></div><Sources list={found} /></div>
        {:else if gives.length}
          <dl>{#each gives as [k, v], i (i)}<div><dt>{k}</dt><dd><Linked text={String(v)} /></dd></div>{/each}</dl>
        {/if}
        {#if found.length}<button class="all" type="button" aria-expanded={all} onclick={() => (all = !all)}>{all ? "Show less" : "Show all"}</button>{/if}
        {#if brief}{:else if output}{@render box("Output", output)}{:else if !busy(one) && !t.output && !one.tool?.pictures && !t.diffs?.length}<p class="none">It gave no output.</p>{/if}
      {/if}
      {#if copied === "no"}<p class="none" role="status">Could not copy.</p>{/if}
    </div>
  {:else if list}
    <ul bind:this={rows}>
      {#each list as e (e.id)}
        {@const it = words(e)}
        {@const now = busy(e)}
        <li>
          <button type="button" data-step={e.id} disabled={!e.tool && !e.text} onclick={() => onpick(e)}>
            {#if e.type === "text"}<span class="dot" aria-hidden="true"></span>{:else}<i aria-hidden="true" class="codicon codicon-{e.tool ? icon(e.tool as unknown as Tool) : 'lightbulb'}"></i>{/if}
            <span class="row">
            <span class="words" class:said={e.type === "text"} class:sweep={now}>{it.did}{#if it.what}{it.did ? " " : ""}<span class:mono={it.code}>{it.what}</span>{/if}</span>
              {#if it.sub}<span class="sub" class:two={!!e.tool && !!sought(e.tool as unknown as Tool)}>{it.sub}</span>{/if}
              {#if bad(e)}<span class="bad">{bad(e)}</span>{:else if now}<span class="sr">Running</span>{/if}
            </span>
            {#if bad(e) === "Failed"}<i aria-hidden="true" class="codicon codicon-warning bad"></i>{/if}
            {#if e.tool || e.text}<i aria-hidden="true" class="codicon codicon-chevron-right go"></i>{/if}
          </button>
        </li>
      {/each}
    </ul>
  {/if}
</MobileSheet>

<style>
  ul { margin: 0; padding: 0 0 8px; list-style: none; }
  li { position: relative; }
  /* The agent's thread leads from one step to the next. */
  li:not(:last-child)::after { position: absolute; top: 40px; bottom: -6px; left: 7px; width: 2px; background: var(--orchil); content: ""; }
  li button { display: flex; align-items: flex-start; gap: 14px; width: 100%; min-height: 48px; padding: 12px 0; color: var(--ink-hi); font-size: 15px; font-weight: 500; line-height: 22px; text-align: left; }
  li button:active { background: var(--raised); }
  li i { flex: none; width: 16px; color: var(--ink-2); font-size: 16px; line-height: 22px; }
  li .go { color: var(--ink-3); }
  .row { flex: 1; min-width: 0; }
  .dot { flex: none; width: 8px; height: 8px; margin: 7px 4px; border-radius: 50%; background: var(--orchil); }
  .said { color: var(--ink); font-weight: 400; }
  .sub, .row .bad { display: block; margin-top: 2px; font-size: 13px; font-weight: 400; line-height: 19px; }
  .sub { overflow: hidden; color: var(--ink-3); text-overflow: ellipsis; white-space: nowrap; }
  .sub.two { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow-wrap: anywhere; white-space: normal; }
  .asked { margin: 0 0 8px; color: var(--ink-hi); font-size: 15px; line-height: 22px; overflow-wrap: anywhere; user-select: text; -webkit-user-select: text; }
  .all { min-height: 36px; margin: 4px 0; padding: 0 13px; border: 1px solid var(--edge); border-radius: 2px; color: var(--ink-hi); font-size: 14px; }
  .words { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; overflow-wrap: anywhere; white-space: normal; }
  .words .mono { font-size: 13px; }
  .bad, li i.bad { flex: none; color: var(--madder); font-size: 13px; }
  .one { display: flex; flex-direction: column; gap: 10px; min-width: 0; padding-bottom: 8px; color: var(--ink); font-size: 14px; line-height: 21px; }
  .how { display: flex; align-items: center; gap: 10px; min-height: 32px; margin: 0; color: var(--ink-2); font-size: 13px; }
  .of { display: flex; align-items: center; justify-content: space-between; min-height: 36px; color: var(--ink-3); font-size: 13px; }
  .copy { display: grid; place-items: center; width: 44px; height: 44px; margin: -4px 0; color: var(--ink-3); }
  pre { margin: 0; padding: 10px 12px; background: var(--well); color: var(--ink); font-size: 12px; line-height: 19px; white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; -webkit-user-select: text; }
  .out { max-height: 60vh; overflow: auto; overflow-wrap: normal; white-space: pre; }
  dl { margin: 0; }
  dl div { display: grid; grid-template-columns: minmax(84px, 30%) 1fr; gap: 12px; padding: 10px 0; border-top: 1px solid var(--line); }
  dt { color: var(--ink-3); overflow-wrap: anywhere; }
  dd { min-width: 0; margin: 0; color: var(--ink-hi); white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; -webkit-user-select: text; }
  .thought { margin: 0; color: var(--ink-2); white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; -webkit-user-select: text; }
  .none { margin: 0; color: var(--ink-3); font-size: 13px; }
</style>
