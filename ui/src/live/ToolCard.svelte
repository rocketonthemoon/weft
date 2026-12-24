<script lang="ts">
  // Something the agent did or wants to do. Looking around is a line; what changes something is a card.
  import { getContext } from "svelte";
  import type { Tool } from "./agents.svelte.ts";
  import { isQuiet } from "./steps.ts";
  import DiffLines from "./DiffLines.svelte";

  let { tool, onanswer }: { tool: Tool; onanswer: (choice: string) => void } = $props();
  const openFile = getContext<(path: string, line?: number) => void>("file");
  let open = $state<Record<string, boolean>>({});

  const icons: Record<string, string> = { read: "eye", search: "search", fetch: "globe", think: "lightbulb", execute: "terminal", edit: "edit", delete: "trash", move: "arrow-right", switch_mode: "arrow-swap" };
  const own: Record<string, string> = { terminal: "terminal", git: "git-branch", web: "globe", page: "browser", canvas: "browser", agents: "hubot", thread: "hubot", comment: "comment", comments: "comment", app: "debug-restart" };
  const icon = $derived(tool.words ? own[tool.weft?.split("_")[0] ?? ""] ?? "layout" : icons[tool.kind] ?? "tools");
  const says = $derived(tool.choices?.length ? "" : { pending: "", in_progress: "Running", completed: "Done", failed: "Failed", rejected: "Rejected", stopped: "Stopped" }[tool.status] ?? "");
  const title = $derived(tool.words || tool.title);
  const short = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const mod = /Mac/.test(navigator.platform) ? "⌘" : "Ctrl+";
  const keys = (kind: string) => (tool.choices?.filter((c) => c.kind === kind).length === 1 ? { allow_once: ` (${mod}Enter)`, reject_once: ` (${mod}Backspace)` }[kind] ?? "" : "");
  const quiet = $derived(isQuiet(tool));
  // A title that does not fit opens too.
  let name: HTMLElement | undefined = $state();
  let wide = $state(0);
  const cut = $derived(!!name && wide > 0 && (title.includes("\n") || name.scrollWidth > wide + 1));
  const opens = $derived(!tool.choices && (!!tool.output || cut || open.out));
  // Agents write what they do into the title, often with the file's whole path; the file is shown by itself then.
  const read = $derived(tool.kind === "read" && tool.files?.length ? tool.files : null);
</script>

{#if quiet}
  <div class="line" class:bad={tool.status === "failed"}>
    <i aria-hidden="true" class="codicon codicon-{icon}"></i>
    {#if read}<span class="verb">Read</span>{#each read as f, i (i)}<button class="file" title="Open {f.path}" onclick={() => openFile(f.path, f.line)}>{short(f.path)}{f.line ? `:${f.line}` : ""}</button>{/each}
    {:else}<span class="file" title={title}>{title}</span>{/if}
    {#if tool.status === "failed"}<span class="verb">did not work</span>{/if}
  </div>
{:else}
  <div class="cards">
    {#each tool.diffs ?? [] as d, i (i)}
      <div class="card">
        <button class="head" aria-expanded={!!open[`d${i}`]} title={d.path} onclick={() => (open[`d${i}`] = !open[`d${i}`])}>
          <i aria-hidden="true" class="codicon codicon-edit"></i><span class="name">{short(d.path)}</span>
          {#if says && tool.status !== "completed"}<span class="says" class:bad={tool.status !== "in_progress"}>{says}</span>{/if}
          <span class="plus">+{d.plus}</span>{#if d.minus}<span class="minus">-{d.minus}</span>{/if}
          <i aria-hidden="true" class="codicon codicon-chevron-{open[`d${i}`] ? 'down' : 'right'}"></i>
        </button>
        {#if open[`d${i}`] || tool.choices}<div class="more">{#each d.hunks as h, j (j)}<DiffLines hunk={h} />{/each}</div>{/if}
      </div>
    {:else}
      <div class="card">
        <button class="head" aria-expanded={!!open.out} disabled={!opens} title={title} onclick={() => (open.out = !open.out)}>
          <i aria-hidden="true" class="codicon codicon-{icon}"></i><span class="name" class:mono={tool.kind === "execute"} class:whole={!!tool.choices || open.out} bind:this={name} bind:clientWidth={wide}>{title}</span>
          {#if says}<span class="says" class:bad={!["in_progress", "completed"].includes(tool.status)}>{says}</span>{/if}
          {#if opens}<i aria-hidden="true" class="codicon codicon-chevron-{open.out ? 'down' : 'right'}"></i>{/if}
        </button>
        {#if open.out && tool.output}<pre class="more">{tool.output}</pre>{/if}
      </div>
    {/each}
    {#if tool.choices?.length}
      <div class="ask" role="group" aria-label="The agent asks">
        {#each tool.choices as c (c.id)}
          <button class:first={c.kind === "allow_once"} title={c.kind === "allow_always" && tool.always ? `Never asks again in this project for: ${tool.always}` : c.name + keys(c.kind)} onclick={() => onanswer(c.id)}>{c.name}</button>
        {/each}
      </div>
      {#if tool.always}<p>“Always allow” covers only <code>{tool.always}</code></p>{/if}
    {/if}
  </div>
{/if}

<style>
  .line { display: flex; flex-wrap: wrap; align-items: center; column-gap: 6px; padding: 0 2px; min-width: 0; }
  .line i { color: var(--ink-3); font-size: 14px; margin-right: 2px; }
  .verb { color: var(--ink-3); }
  .file { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  button.file:hover { color: #4daafc; }
  .bad .file { color: var(--ink-3); }
  .cards { display: flex; flex-direction: column; gap: 8px; }
  .card { border: 1px solid var(--line-2); border-radius: 4px; overflow: hidden; }
  .head { display: flex; align-items: center; gap: 6px; width: 100%; min-height: 26px; padding: 3px 7px; text-align: left; }
  .head:hover:enabled { background: var(--hover); }
  .head:disabled { cursor: default; }
  .head i { flex: none; color: var(--ink-3); font-size: 14px; }
  .name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .head:has(.whole) { align-items: flex-start; }
  .head:has(.whole) i { line-height: 18px; }
  .name.whole { white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
  .mono { font: 12px/18px var(--mono); }
  .says { color: var(--ink-3); }
  .says.bad { color: #ff7b72; }
  .plus { color: #73c991; }
  .minus { color: #ff7b72; }
  .more { margin: 0; max-height: 280px; overflow: auto; border-top: 1px solid var(--line-2); background: #1f1f1f; }
  pre.more { padding: 6px 8px; font: 12px/18px var(--mono); white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
  .ask { display: flex; flex-wrap: wrap; gap: 6px; }
  .ask button { min-height: 26px; padding: 3px 11px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); }
  .ask button:hover { background: var(--line-2); }
  .ask .first { background: var(--blue); border-color: var(--blue); color: #fff; }
  .ask .first:hover { background: var(--blue-hover); }
  p { margin: 0; color: var(--ink-3); font-size: 12px; overflow-wrap: anywhere; }
  code { font: 12px var(--mono); color: var(--ink); }
</style>
