<script lang="ts">
  // How the project's checks went after a turn: one line, which opens to what they printed.
  import type { Entry } from "./agentTypes.ts";
  import { took } from "./usage.ts";
  import State from "./State.svelte";

  let { entry, busy, latest, by, onrepair, oncheck, onrun }: { entry: Entry; busy: boolean; latest: boolean; by: string; onrepair: () => void; oncheck: () => void; onrun: () => void } = $props();

  const list = $derived(entry.checks ?? []);
  const of = (s: string) => list.filter((c) => c.status === s).map((c) => c.name);
  const names = (l: string[]) => (l.length > 1 ? `${l.slice(0, -1).join(", ")} and ${l.at(-1)}` : l[0]);
  const offered = $derived(list[0]?.status === "offered");
  const runs = $derived(!entry.text && (!list.length || of("running").length > 0));
  const title = $derived.by(() => {
    if (offered) return "Not checked yet";
    if (runs) return `Checking${of("running").length ? ` ${names(of("running"))}` : ""}`;
    if (of("failed").length) return `${names(of("failed"))} failed`;
    if (!list.length) return "Not checked";
    if (entry.text && of("passed").length === list.length) return "Not all checks ran";
    if (of("stopped").length) return "The checks were stopped";
    if (of("before").length) return `${names(of("before"))} already failed before this change`;
    return "Checks passed";
  });
  const how = $derived(offered ? "loose" : runs ? "working" : of("failed").length ? "failed" : of("passed").length === list.length && list.length && !entry.text ? "done" : "loose");
  const says: Record<string, string> = { running: "Running", passed: "Passed", failed: "Failed", stopped: "Stopped", before: "Already failed before" };
  const time = (ms = 0) => (ms >= 950 ? took(ms) : "");
  const opens = $derived(!offered && list.some((c) => c.name));
  const wide = $derived(list.some((c) => c.status === "failed"));
  const keyOf = (c: (typeof list)[number], i: number) => `${c.dir ?? ""}\n${c.command ?? c.name}\n${i}`;
  let open = $state(false);
  let autoOpened = false;
  $effect(() => {
    if (!wide && runs) {
      autoOpened = false;
    } else if (wide && latest && !autoOpened) {
      open = true;
      autoOpened = true;
    }
  });
  let shown = $state<Record<string, boolean>>({});
</script>

<div class="checks">
  <button class="head" aria-expanded={opens ? open : undefined} disabled={!opens} onclick={() => (open = !open)}><State is={how} /><span class="name" class:bad={how === "failed"}>{title}</span>{#if opens}<i aria-hidden="true" class="codicon codicon-chevron-{open ? 'down' : 'right'}"></i>{/if}</button>
  {#if entry.text}<p>{entry.text}{#if !list.some((c) => c.name)}{" "}<button class="link" onclick={onrun}>Open the Run view</button>{/if}</p>{/if}
  {#if offered}<p>You chose to be asked always (change it from the permissions icon below). The checks run code that {by} may have changed.</p>{/if}
  {#if open && opens}
    <ul>
      {#each list as c, i (keyOf(c, i))}{@const k = keyOf(c, i)}
        <li><button class="row" aria-expanded={c.output ? (shown[k] ?? c.status === "failed") : undefined} disabled={!c.output} title={[c.command, c.dir && `in ${c.dir}`].filter(Boolean).join(" ")} onclick={() => (shown[k] = !(shown[k] ?? c.status === "failed"))}><b>{c.name}</b>{#if c.command}<code>{c.command}</code>{:else}<span class="space"></span>{/if}<small class:bad={c.status === "failed"}>{says[c.status]}{time(c.ms) ? `, ${time(c.ms)}` : ""}</small></button>
          {#if c.output && (shown[k] ?? c.status === "failed")}<pre>{c.output}</pre>{/if}</li>
      {/each}
    </ul>
  {/if}
  {#if latest && !busy && (offered || entry.repair)}
    <div class="do">
      {#if offered}<button class="go" onclick={oncheck}>Check now</button>
      {:else if wide}<button class="go" onclick={onrepair}>Let {by} repair it</button><button class="plain" onclick={oncheck}>Check again</button>{/if}
    </div>
  {/if}
</div>

<style>
  .checks { display: flex; flex-direction: column; gap: 7px; min-width: 0; }
  .head { display: flex; align-items: center; gap: 10px; width: 100%; min-height: 23px; margin: -2px 0; text-align: left; color: var(--ink); }
  .head:disabled { cursor: default; opacity: 1; }
  .head i { flex: none; color: var(--ink-3); font-size: 14px; }
  .name { min-width: 0; white-space: normal; overflow-wrap: anywhere; }
  .bad { color: var(--madder); }
  p { margin: 0; color: var(--ink-3); overflow-wrap: anywhere; user-select: text; }
  ul { display: flex; flex-direction: column; gap: 6px; margin: 0; padding: 0; list-style: none; }
  .row { display: flex; align-items: baseline; gap: 10px; width: 100%; min-height: 24px; text-align: left; }
  .row:disabled { cursor: default; opacity: 1; }
  .row b { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-hi); font-weight: 600; }
  .row code { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-3); font: 12px/18px var(--mono); }
  .row small { flex: none; font-size: 12px; color: var(--ink-3); }
  .row small.bad { color: var(--madder); }
  .space { flex: 1; }
  pre { max-height: 240px; margin: 4px 0 0; padding: 8px 10px; overflow: auto; background: var(--well); font: 12px/18px var(--mono); white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
  .do { display: flex; flex-wrap: wrap; gap: 6px; }
  .do button { min-height: 28px; padding: 0 13px; border-radius: 2px; }
  .go { background: var(--blue); color: var(--on); font-weight: 600; }
  .go:hover { background: var(--blue-hover); }
  .plain { border: 1px solid var(--edge); }
  .plain:hover { background: var(--hover-2); border-color: var(--ink-hi); }
  .link { color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .link:hover { text-decoration: underline; }
</style>
