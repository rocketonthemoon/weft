<script lang="ts">
  // The open comment, or the one that is being written, next to its pin and always inside the canvas.
  import { ago } from "./git.svelte.ts";
  import type { Comment, Comments } from "./comments.svelte.ts";

  let { comments, x, y, onask, onthread, onsolved, onerror }: { comments: Comments; x: number; y: number; onsolved: () => void; onask: (c: Comment) => void; onthread: (id: string) => void; onerror: (e: unknown) => void } = $props();
  const WIDTH = 252;
  let height = $state(0);
  let room = $state(0);
  let roomDown = $state(0);
  const c = $derived(comments.todo.find((o) => o.id === comments.open));
  const left = $derived(Math.max(8, Math.min(x, room - WIDTH - 8)));
  const top = $derived(y + 8 + height > roomDown - 8 && y - 32 - height >= 8 ? y - 32 - height : Math.max(8, Math.min(y + 8, roomDown - height - 8)));
  let editing = $state<{ id: number; text: string } | null>(null);
  $effect(() => { if (editing && editing.id !== c?.id) editing = null; });
  async function change() {
    if (!editing?.text.trim() || !c) return;
    if (editing.text.trim() !== c.text) await comments.save(c, { text: editing.text });
    editing = null;
  }
  const act = (what: Promise<unknown>) => { what.catch(onerror); };
  /** The keys go to the new pin, as soon as it is there. */
  const add = () => act(comments.add().then(async (id) => {
    for (let i = 0; id && i < 40; i++) {
      const pin = document.querySelector<HTMLElement>(`.pin[aria-label^="Comment ${comments.number(id)}:"]`);
      if (pin) return pin.focus({ preventScroll: true });
      await new Promise((ok) => setTimeout(ok, 50));
    }
  }));
  const start = (el: HTMLElement) => el.focus({ preventScroll: true });
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="room" bind:clientWidth={room} bind:clientHeight={roomDown}>
  <div class="card" style:left="{left}px" style:top="{top}px" bind:offsetHeight={height} onpointerdown={(e) => e.stopPropagation()} onwheel={(e) => e.stopPropagation()}>
    {#if comments.fresh}
      <form aria-label="New comment" onsubmit={(e) => { e.preventDefault(); add(); }}>
        <textarea {@attach start} bind:value={comments.fresh.text} aria-label="Comment" placeholder="What should change here?" rows="3" onkeydown={(e) => { if (e.key === "Enter" && !e.shiftKey && !e.isComposing) { e.preventDefault(); add(); } else if (e.key === "Escape") { e.stopPropagation(); comments.leave(); } }}></textarea>
        <div class="do"><small></small><button type="button" class="plain" onclick={() => comments.leave()}>Cancel</button><button class="go" disabled={!comments.fresh.text.trim()}>Comment</button></div>
      </form>
    {:else if c && editing}
      <form aria-label="Edit comment {comments.number(c.id)}" onsubmit={(e) => { e.preventDefault(); act(change()); }}>
        <textarea {@attach start} bind:value={editing.text} aria-label="Comment" rows="3" onkeydown={(e) => { if (e.key === "Enter" && !e.shiftKey && !e.isComposing) { e.preventDefault(); act(change()); } else if (e.key === "Escape") { e.stopPropagation(); editing = null; } }}></textarea>
        <div class="do"><small></small><button type="button" class="plain" onclick={() => (editing = null)}>Cancel</button><button class="go" disabled={!editing.text.trim()}>Save</button></div>
      </form>
    {:else if c}
      <div role="dialog" aria-label="Comment {comments.number(c.id)}">
        <p>{c.text}</p>
        <div class="about">{#if c.asked}<button class="link" title="Show the thread" onclick={() => onthread(c.asked!.thread)}>Asked {c.asked.agent}, {ago(c.asked.when / 1000)}</button>{:else}<small>{c.by ? `${c.by}, ` : ""}{ago(c.made / 1000)}</small>{/if}<button class="icon" aria-label="Edit" title="Edit" onclick={() => (editing = { id: c.id, text: c.text })}><i aria-hidden="true" class="codicon codicon-edit"></i></button><button class="icon" aria-label="Close the comment" title="Close (Esc)" onclick={() => (comments.open = 0)}><i aria-hidden="true" class="codicon codicon-close"></i></button></div>
        <div class="do"><button class="plain" onclick={() => onask(c)}>{c.asked ? "Ask again" : "Ask agent"}</button><button class="plain" onclick={() => act(comments.save(c, { solved: true }).then(() => { comments.open = 0; onsolved(); }))}>Resolve</button></div>
      </div>
    {/if}
  </div>
</div>

<style>
  .room { position: absolute; inset: 0; z-index: 2; overflow: hidden; pointer-events: none; }
  .card { position: absolute; width: 252px; padding: 10px 12px; background: var(--over); color: var(--ink); pointer-events: auto; box-shadow: 0 0 0 3px var(--canvas, var(--table)); }
  p { max-height: 160px; margin: 0; overflow: auto; color: var(--ink-hi); white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
  .do { display: flex; align-items: center; gap: 6px; margin-top: 10px; }
  .about { display: flex; align-items: center; margin-top: 6px; }
  .link { flex: 1; min-width: 0; overflow: hidden; text-align: left; text-overflow: ellipsis; white-space: nowrap; font-size: 12px; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .link:hover { text-decoration: underline; }
  .icon { display: grid; place-items: center; width: 24px; height: 24px; border-radius: 2px; }
  .icon:hover { background: var(--hover-2); border-color: var(--ink-hi); }
  .about + .do { margin-top: 6px; }
  small { flex: 1; font-size: 12px; color: var(--ink-3); }
  .plain, .go { height: 28px; padding: 0 12px; border-radius: 2px; }
  .plain { border: 1px solid var(--edge); }
  .plain:hover { background: var(--hover-2); border-color: var(--ink-hi); }
  .go { background: var(--blue); color: var(--on); font-weight: 600; }
  .go:disabled { background: var(--hover-2); color: var(--ink-3); cursor: default; }
  textarea { display: block; width: 100%; padding: 4px 6px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink); font: inherit; resize: none; user-select: text; }
  textarea:focus { outline: 0; border-color: var(--blue); }
</style>
