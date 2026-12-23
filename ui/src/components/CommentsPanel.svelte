<script lang="ts">
  // Right panel → Comments: this page's threads, open or resolved. Rows come from the editor engine (src/editor)
  // (weft.commentRows()); the pins and thread popover on the canvas are comments/*.svelte.
  import { flushSync } from "svelte";
  import { weft, live } from "../lib/bridge.svelte.ts";

  type CommentRow = ReturnType<typeof weft["commentRows"]>[number];
  let rows: CommentRow[] = $state.raw([]);
  let filter = $state("open");
  let query = $state("");
  let authorFilter = $state("all");
  let allPages = $state(false);
  let showResolvedPins = $state(weft.showResolvedPins);
  // Update the DOM right away, like the old panels did, so editor code reading it afterwards sees the new rows.
  const refresh = () => { rows = weft.commentRows(allPages); flushSync(); };
  weft.events.addEventListener("comments", refresh);

  const openRows = $derived(rows.filter((r) => r.status !== "resolved"));
  const resolvedRows = $derived(rows.filter((r) => r.status === "resolved"));
  const authors = $derived.by(() => {
    const set = new Set<string>();
    for (const r of rows) {
      if (r.firstAuthor) set.add(r.firstAuthor);
      if (r.reply?.author) set.add(r.reply.author);
    }
    return [...set];
  });
  $effect(() => {
    if (authorFilter !== "all" && (authors.length <= 1 || !authors.includes(authorFilter))) {
      authorFilter = "all";
    }
  });
  const baseShown = $derived(filter === "resolved" ? resolvedRows : openRows);
  const shown = $derived.by(() => {
    const q = query.trim().toLowerCase();
    return baseShown.filter((r) => {
      if (authorFilter !== "all" && r.firstAuthor !== authorFilter && r.reply?.author !== authorFilter) return false;
      if (!q) return true;
      return (
        r.note.toLowerCase().includes(q) ||
        (r.reply?.text || "").toLowerCase().includes(q) ||
        r.layerTitle.toLowerCase().includes(q) ||
        r.firstAuthor.toLowerCase().includes(q)
      );
    });
  });
  const canRestore = (r: CommentRow) => {
    if (!r.orphan) return false;
    const cur = live.history.entries[live.history.cursor];
    if (r.deletedInHistoryId) return Boolean(cur && cur.id === r.deletedInHistoryId);
    return Boolean(r.deletedInStep != null && live.history.cursor + 1 === r.deletedInStep);
  };

  function restoreOrphan(e: MouseEvent) {
    e.stopPropagation();
    void weft.historyStep("undo");
  }
  function rowKey(e: KeyboardEvent, id: string) {
    if (e.target !== e.currentTarget) return;
    if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      e.stopPropagation(); // or the editor's Enter shortcut also starts editing the layer this just selected
      weft.openCommentThread(id);
    }
  }
</script>

<div class="cmts-filter" role="tablist" aria-label="Comment threads">
  <button type="button" role="tab" data-cf="open" aria-selected={filter === "open"} class:on={filter === "open"} onclick={() => (filter = "open")}>Open<span class="cmts-n">{openRows.length}</span></button>
  <button type="button" role="tab" data-cf="resolved" aria-selected={filter === "resolved"} class:on={filter === "resolved"} onclick={() => (filter = "resolved")}>Resolved<span class="cmts-n">{resolvedRows.length}</span></button>
</div>
<div class="cmts-tools">
  <label class="fld cmts-search">
    <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><circle cx="7" cy="7" r="4.5" stroke="currentColor" stroke-width="1.4" /><path d="M10.5 10.5L14 14" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" /></svg>
    <input aria-label="Search comments" data-cmt-search placeholder="Search threads…" bind:value={query}>
  </label>
  <button
    type="button"
    class="cmts-scope-btn"
    class:on={allPages}
    data-cmt-scope
    title="Toggle between this page and all pages"
    onclick={() => { allPages = !allPages; refresh(); }}
  >{allPages ? "All pages" : "This page"}</button>
</div>
{#if authors.length > 1}
  <div class="cmts-authors" role="group" aria-label="Filter by author">
    <button type="button" class:on={authorFilter === "all"} onclick={() => { authorFilter = "all"; }}>All</button>
    {#each authors as a (a)}
      <button type="button" class:on={authorFilter === a} onclick={() => { authorFilter = authorFilter === a ? "all" : a; }}>{a}</button>
    {/each}
  </div>
{/if}
<div class="cmts-list">
  {#each shown as r (r.id)}
    <div
      class="cmt-row {r.statusKind}"
      class:orphaned={r.orphan}
      style={r.reply?.agent ? `--who:${r.reply.color || "var(--agent-strong)"}` : undefined}
      data-open-cmt={r.id}
      role="button"
      tabindex="0"
      onclick={() => weft.openCommentThread(r.id)}
      onkeydown={(e) => rowKey(e, r.id)}
    >
      <div class="cmt-row-top">
        <span class="cmt-pin sm {r.orphan ? 'orphaned' : r.status}" title={r.statusText}>{#if r.pin == null}<svg width="8" height="8" viewBox="0 0 12 12" fill="none"><path d="M2.5 6.2l2.3 2.3 4.7-5" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" /></svg>{:else}{r.pin}{/if}</span>
        <strong class="cmt-layer" class:del={r.orphan}>{r.layerTitle}</strong>
        {#if r.orphan}
          <span class="cmt-del" title={r.removedText}>Deleted</span>{#if canRestore(r)}<button type="button" class="cmt-restore" data-restore-orphan="1" onclick={restoreOrphan}>Restore</button>{/if}
        {:else if r.working}
          <span class="cmt-working" style={`--who:${r.working.color}`} title={`${r.working.name} is working on it`}><span class="cmt-working-dot"></span>{r.working.name}</span>
        {:else}
          <span class="cmt-at">{r.reply?.at || r.noteAt}</span>
        {/if}
      </div>
      <p class="cmt-row-prev">{r.note}</p>
      {#if r.reply}
        <p class="cmt-msg reply" class:agent={r.reply.agent}><span class="cmt-reply-who">{r.reply.author}</span> <span class="cmt-reply">{r.reply.text}</span></p>
      {/if}
    </div>
  {:else}
    <p class="cmts-empty">{#if filter === "resolved"}No resolved comments{:else}Click anywhere on the canvas to place a new comment.{/if}</p>
  {/each}
</div>
<div class="cmts-foot">
  <label class="cmt-check"><input type="checkbox" id="show-resolved-pins" bind:checked={showResolvedPins} onchange={() => (weft.showResolvedPins = showResolvedPins)}><span class="cmt-check-box" aria-hidden="true"><svg width="10" height="10" viewBox="0 0 12 12" fill="none"><path d="M2.5 6.2l2.3 2.3 4.7-5" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" /></svg></span><span>Show resolved pins</span></label>
</div>
