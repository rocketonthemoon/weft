<script lang="ts" module>
  export type Way = "use" | "choose" | "move" | "comment" | "area";
</script>

<script lang="ts">
  // What the mouse does on the canvas.
  let { way, onway }: { way: Way; onway: (w: Way) => void } = $props();

  const ways: [Way, string, string, string][] = [
    ["use", "Use the app", "V", ""],
    ["choose", "Choose an element", "S", "inspect"],
    ["move", "Move the canvas", "H", "move"],
    ["comment", "Comment", "C", "comment"],
    ["area", "Ask about an area", "A", "screen-cut"],
  ];
</script>

<div class="tools" role="toolbar" aria-label="Canvas">
  {#each ways as [id, name, key, icon] (id)}
    {#if id === "comment"}<span class="line"></span>{/if}
    <button aria-label={name} aria-pressed={way === id} title="{name} ({key})" onclick={() => onway(id)}>
      {#if icon}<i aria-hidden="true" class="codicon codicon-{icon}"></i>{:else}<svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16"><path d="M3 2.6 13 6.7 8.8 8.4 7 12.8z" fill="none" stroke="currentColor" stroke-linejoin="round" /></svg>{/if}
    </button>
  {/each}
</div>

<style>
  .tools { position: absolute; left: 50%; bottom: 12px; z-index: 3; display: flex; align-items: center; gap: 2px; padding: 4px; transform: translateX(-50%); background: #202020; border: 1px solid #454545; border-radius: 8px; box-shadow: 0 4px 16px rgb(0 0 0 / 40%); cursor: default; }
  button { display: grid; place-items: center; width: 32px; height: 30px; border-radius: 5px; color: var(--ink-3); }
  button:hover { background: rgb(255 255 255 / 8%); color: var(--ink-hi); }
  button[aria-pressed="true"] { background: var(--blue); color: #fff; }
  .line { width: 1px; height: 18px; margin: 0 4px; background: #454545; }
</style>
