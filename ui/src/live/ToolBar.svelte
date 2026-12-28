<script lang="ts" module>
  export type Way = "use" | "choose" | "move" | "comment";
</script>

<script lang="ts">
  // What the mouse does on the canvas. What goes to an agent or stays with a page needs a project.
  let { way, project, onway }: { way: Way; project: boolean; onway: (w: Way) => void } = $props();

  const ways: [Way, string, string, string][] = [
    ["use", "Use the app", "V", ""],
    ["choose", "Choose an element", "S", "inspect"],
    ["move", "Move the canvas", "H", "move"],
    ["comment", "Comment", "C", "comment"],
  ];
  const shown = $derived(project ? ways : ways.filter(([id]) => id === "use" || id === "move"));
  function nav(e: KeyboardEvent) {
    const step = ({ ArrowRight: 1, ArrowLeft: -1, Home: -100, End: 100 } as Record<string, number>)[e.key];
    if (!step || e.altKey || e.ctrlKey || e.metaKey) return;
    const all = [...(e.currentTarget as HTMLElement).querySelectorAll<HTMLButtonElement>("button:enabled")];
    if (!all.length) return;
    const i = all.indexOf(document.activeElement as HTMLButtonElement);
    const next = step === -100 ? 0 : step === 100 ? all.length - 1 : (Math.max(i, 0) + step + all.length) % all.length;
    all[next].focus();
    e.preventDefault();
    e.stopPropagation();
  }
</script>

<!-- svelte-ignore a11y_interactive_supports_focus -->
<div class="tools" role="toolbar" aria-label="Canvas" onkeydown={nav}>
  {#each shown as [id, name, key, icon] (id)}
    {#if id === "comment"}<span class="line"></span>{/if}
    <button aria-label={name} aria-pressed={way === id} tabindex={way === id ? 0 : -1} title="{name} ({key}){id === "comment" ? ". Click an element or drag over an area to ask your agent about it." : ""}" onclick={() => onway(id)}>
      {#if icon}<i aria-hidden="true" class="codicon codicon-{icon}"></i>{:else}<svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16"><path d="M3.5 2.5 13 6.8 8.8 8.6 7 13z" fill="none" stroke="currentColor" stroke-width="1.25" /></svg>{/if}
    </button>
  {/each}
</div>

<style>
  .tools { position: absolute; left: calc(50% - 4px); bottom: 11px; z-index: 3; display: flex; align-items: center; gap: 2px; padding: 4px; transform: translateX(-50%); background: var(--panel); cursor: default; box-shadow: 0 0 0 3px var(--canvas, var(--table)); }
  button { display: grid; place-items: center; width: 34px; height: 32px; border-radius: 0; color: var(--ink-3); }
  button:hover { background: var(--hover-2); color: var(--ink-hi); }
  button[aria-pressed="true"] { background: var(--blue); color: var(--on); }
  .line { width: 9px; height: 32px; margin: 0 4px; background: var(--seam-down) -2px 0 / 13px 100%; }
</style>
