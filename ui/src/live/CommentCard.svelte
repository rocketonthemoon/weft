<script lang="ts">
  // The open comment, or the one that is being written, next to its pin and always inside the canvas.
  import { ago } from "./git.svelte.ts";
  import type { Comment, Comments } from "./comments.svelte.ts";

  let { comments, x, y, onask, onerror }: { comments: Comments; x: number; y: number; onask: (c: Comment) => void; onerror: (e: unknown) => void } = $props();
  const WIDTH = 252;
  let height = $state(0);
  let room = $state(0);
  let roomDown = $state(0);
  const c = $derived(comments.todo.find((o) => o.id === comments.open));
  const left = $derived(Math.max(8, Math.min(x, room - WIDTH - 8)));
  const top = $derived(y + 8 + height > roomDown - 8 && y - 32 - height >= 8 ? y - 32 - height : Math.max(8, Math.min(y + 8, roomDown - height - 8)));
  const act = (what: Promise<unknown>) => { what.catch(onerror); };
  const add = () => act(comments.add());
  const start = (el: HTMLElement) => el.focus({ preventScroll: true });
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="room" bind:clientWidth={room} bind:clientHeight={roomDown}>
  <div class="card" style:left="{left}px" style:top="{top}px" bind:offsetHeight={height} onpointerdown={(e) => e.stopPropagation()} onwheel={(e) => e.stopPropagation()}>
    {#if comments.fresh}
      <form aria-label="New comment" onsubmit={(e) => { e.preventDefault(); add(); }}>
        <textarea {@attach start} bind:value={comments.fresh.text} aria-label="Comment" placeholder="What should change here?" rows="3" onkeydown={(e) => { if (e.key === "Enter" && !e.shiftKey && !e.isComposing) { e.preventDefault(); add(); } else if (e.key === "Escape") comments.fresh = null; }}></textarea>
        <div class="do"><small></small><button type="button" class="plain" onclick={() => (comments.fresh = null)}>Cancel</button><button class="go" disabled={!comments.fresh.text.trim()}>Comment</button></div>
      </form>
    {:else if c}
      <div role="dialog" aria-label="Comment {comments.number(c.id)}">
        <p>{c.text}</p>
        <div class="do"><small>{c.by ? `${c.by}, ` : ""}{ago(c.made / 1000)}</small><button class="plain" onclick={() => onask(c)}>Ask agent</button><button class="plain" onclick={() => act(comments.save(c, { solved: true }).then(() => (comments.open = 0)))}>Resolve</button></div>
      </div>
    {/if}
  </div>
</div>

<style>
  .room { position: absolute; inset: 0; z-index: 2; overflow: hidden; pointer-events: none; }
  .card { position: absolute; width: 252px; padding: 10px 12px; border: 1px solid #454545; border-radius: 6px; background: #202020; color: var(--ink); box-shadow: 0 4px 16px rgb(0 0 0 / 45%); pointer-events: auto; }
  p { max-height: 160px; margin: 0; overflow: auto; color: var(--ink-hi); white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
  .do { display: flex; align-items: center; gap: 6px; margin-top: 10px; }
  small { flex: 1; font-size: 12px; color: var(--ink-3); }
  .plain, .go { height: 24px; padding: 0 10px; border-radius: 2px; }
  .plain { border: 1px solid var(--line-2); background: var(--field); }
  .plain:hover { background: var(--line-2); }
  .go { background: var(--blue); color: #fff; }
  .go:disabled { opacity: 0.5; cursor: default; }
  textarea { display: block; width: 100%; padding: 4px 6px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); color: var(--ink); font: inherit; resize: none; user-select: text; }
  textarea:focus { outline: 0; border-color: var(--blue); }
</style>
