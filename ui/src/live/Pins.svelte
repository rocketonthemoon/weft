<script lang="ts">
  // The comments on one page of the canvas, at their places.
  import type { Comments } from "./comments.svelte.ts";

  let { comments, frame, page, width, height }: { comments: Comments; frame: string; page: string; width: number; height: number } = $props();
  const pins = $derived((comments.at[frame] ?? []).flatMap((p) => {
    const c = comments.todo.find((x) => x.id === p.id && x.page === page);
    return c && p.x >= 0 && p.y >= 0 && p.x <= width && p.y <= height ? [{ ...p, c }] : [];
  }));
</script>

{#each pins as { x, y, c } (c.id)}
  <button class="pin" class:on={comments.open === c.id} style:left="{x}px" style:top="{y}px" aria-label="Comment {comments.number(c.id)}: {c.text.slice(0, 80)}" aria-expanded={comments.open === c.id} onclick={() => (comments.open = comments.open === c.id ? 0 : c.id)}>{comments.number(c.id)}</button>
{/each}
{#if comments.fresh?.frame === frame}<span class="pin on" style:left="{comments.fresh.x}px" style:top="{comments.fresh.y}px"><i aria-hidden="true" class="codicon codicon-add"></i></span>{/if}

<style>
  /* Drawn at the size of the interface at every zoom. The tip of a pin is on its place. */
  .pin { position: absolute; z-index: 1; display: grid; place-items: center; width: 24px; height: 24px; margin-top: -24px; border: 2px solid #fff; border-radius: 12px 12px 12px 2px; background: var(--blue); color: #fff; font-size: 11px; font-weight: 600; box-shadow: 0 1px 4px rgb(0 0 0 / 45%); transform: scale(var(--u)); transform-origin: 0 100%; }
  .pin.on { background: #003e6b; }
  .pin i { font-size: 12px; }
</style>
