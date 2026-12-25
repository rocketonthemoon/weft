<script lang="ts" module>
  export type Front = "canvas" | "code" | "changes" | "review" | "settings";
</script>

<script lang="ts">
  // What is open, above the canvas: the canvas itself, files, changes and the settings. One of them is in front.
  import type { Code } from "./code.svelte.ts";
  import { fileIcon } from "./icons.ts";
  import { tabRow } from "./tabs.ts";
  let { code, files, front, canvas, others, onfront, onclose }: { code: Code; files: Code["tabs"]; front: Front; canvas: { name: string; icon: string }; others: Front[]; onfront: (to: Front) => void; onclose: (what: Front) => void } = $props();

  const about = { changes: ["Changes", "diff", "Close the changes"], review: ["Review", "checklist", "Close the review"], settings: ["Settings", "settings-gear", "Close the settings"] } as Record<Front, [string, string, string]>;
  const short = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  // Two files of the same name are told apart by their folder.
  const where = (p: string) => (code.tabs.filter((x) => short(x.path) === short(p)).length > 1 ? p.split("/").at(-2) ?? "" : "");
  function shut(path: string) {
    code.close(path);
    if (code.tab?.asks) onfront("code"); // it asks whether to save
  }
</script>

<div class="files" role="tablist" aria-label="Open tabs" use:tabRow={`${front} ${code.path} ${files.length}`}>
  <div class="tab first" class:on={front === "canvas"}><button class="name" role="tab" aria-selected={front === "canvas"} onclick={() => onfront("canvas")}><i aria-hidden="true" class="codicon codicon-{canvas.icon}"></i>{canvas.name}</button></div>
  {#each files as f (f.path)}{@const on = front === "code" && f.path === code.path}
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div class="tab" class:on title={f.path} onauxclick={(e) => e.button === 1 && shut(f.path)}>
      <button class="name file" role="tab" aria-selected={on} class:gone={f.state === "gone"} onclick={() => { code.path = f.path; onfront("code"); }}><i aria-hidden="true" class="codicon codicon-{fileIcon(f.path)}"></i>{short(f.path)}{#if where(f.path)}<small>{where(f.path)}</small>{/if}</button>
      <button class="icon" class:dirty={f.dirty} aria-label="Close {short(f.path)}{f.dirty ? ', not saved' : ''}" title={f.dirty ? "Not saved" : "Close"} onclick={() => shut(f.path)}><i aria-hidden="true" class="codicon codicon-close"></i></button>
    </div>
  {/each}
  {#each others as o (o)}{@const [name, icon, close] = about[o]}
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div class="tab" class:on={front === o} onauxclick={(e) => e.button === 1 && onclose(o)}><button class="name" role="tab" aria-selected={front === o} onclick={() => onfront(o)}><i aria-hidden="true" class="codicon codicon-{icon}"></i>{name}</button>
      <button class="icon" aria-label={close} title="Close" onclick={() => onclose(o)}><i aria-hidden="true" class="codicon codicon-close"></i></button></div>
  {/each}
</div>

<style>
  .files { display: flex; flex: none; height: 35px; min-width: 0; overflow-x: auto; scrollbar-width: none; background: var(--panel); border-bottom: 1px solid var(--line); }
  .tab { display: flex; align-items: center; flex: none; padding: 0 6px 0 0; border-right: 1px solid var(--line); color: var(--ink-3); }
  .first { position: sticky; left: 0; z-index: 1; background: var(--panel); } /* the way back is always there */
  .tab.on { background: var(--bg); color: var(--ink-hi); box-shadow: inset 0 1px var(--blue); }
  .name { display: flex; align-items: center; gap: 6px; height: 100%; padding: 0 4px 0 12px; white-space: nowrap; }
  .first .name { padding-right: 6px; }
  .name i { font-size: 14px; }
  .file i { color: #519aba; }
  .gone { text-decoration: line-through; }
  small { font-size: 12px; color: var(--ink-3); }
  .icon { display: grid; place-items: center; width: 24px; height: 24px; flex: none; border-radius: 5px; opacity: 0; }
  .icon:hover { background: rgb(90 93 94 / 31%); }
  .tab.on .icon, .tab:hover .icon, .icon:focus-visible, .icon.dirty { opacity: 1; }
  .icon.dirty:not(:hover) i::before { content: "\ea71"; }
</style>
