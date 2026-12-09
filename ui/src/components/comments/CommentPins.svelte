<script lang="ts">
  // Draft placement dot and author avatar comment pins over the canvas. Positions are measured by the editor engine (src/editor)
  // (it owns the canvas DOM and view transform) and handed over through weft.commentPins() / weft.commentDraftDot().
  import { flushSync } from "svelte";
  import { weft } from "../../lib/bridge.svelte.ts";

  let pins: ReturnType<typeof weft["commentPins"]> = $state.raw([]);
  let draftDot: ReturnType<typeof weft["commentDraftDot"]> = $state.raw(null);
  weft.events.addEventListener("comment-pins", () => {
    pins = weft.commentPins();
    draftDot = weft.commentDraftDot();
    flushSync();
  });
</script>

{#if draftDot}
  <span class="cmt-dot" style:left="{draftDot.x}px" style:top="{draftDot.y}px" aria-hidden="true"></span>
{/if}
{#each pins as p (p.id)}
  <button
    type="button"
    class="cmt-pin {p.status}"
    class:sel={p.sel}
    class:agent-pin={p.isAgent}
    class:compact={p.avatar.length > 1}
    data-pin-id={p.id}
    style:left="{p.x}px"
    style:top="{p.y}px"
    style:--pin-bg={p.authorColor || undefined}
    style:--reply-color={p.replyColor || undefined}
    title={p.title}
    onpointerdown={(e) => e.stopPropagation()}
    onclick={() => weft.openCommentThread(p.id)}
  >{#if p.status === "resolved"}<svg width="11" height="11" viewBox="0 0 12 12" fill="none"><path d="M2.5 6.2l2.3 2.3 4.7-5" stroke="#6b6b68" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" /></svg>{:else}{p.avatar}{/if}</button>
{/each}
