<script module lang="ts">
  // What was seen stands there at once when the view opens again, while weft is asked anew: the files, which were folded, and the picture.
  interface Seen { files?: import("./api.ts").RemoteDiffFile[]; tab: "changes" | "screenshot"; closed: Record<string, boolean>; shot: string; note: string }
  const views = new Map<string, Seen>();
  const seenOf = (id: string) => {
    let v = views.get(id);
    if (!v) views.set(id, (v = { tab: "changes", closed: {}, shot: "", note: "" }));
    for (const [k, old] of views) if (views.size > 8 && k !== id) { if (old.shot) URL.revokeObjectURL(old.shot); views.delete(k); }
    return v;
  };
  /** Nothing of it stays once the person is locked out or signed out. */
  export function forgetChanges() {
    for (const v of views.values()) if (v.shot) URL.revokeObjectURL(v.shot);
    views.clear();
  }
</script>

<script lang="ts">
  // What a thread changed, file under file, and a picture of weft's window.
  import { onDestroy, onMount, tick, untrack } from "svelte";
  import { highlightCode } from "../live/markdown.ts";
  import { find, langOf, nameOf, parts } from "./changes.ts";
  import MobileSheet from "./MobileSheet.svelte";
  import {
    ApiError,
    getDiffs,
    getScreenshot,
    type ConnState,
    type RemoteDiffFile,
  } from "./api.ts";

  let {
    threadId,
    threadTitle,
    initialFile = "",
    beside = false,
    allowScreenshots,
    conn = "live",
    onback,
    onrefresh,
    onlocked,
    onunauthorized,
    onreconnect,
  }: {
    threadId: string;
    threadTitle: string;
    initialFile?: string;
    /** It stands beside the thread, not in its place. */
    beside?: boolean;
    allowScreenshots: boolean;
    conn?: ConnState;
    onback: () => void;
    onrefresh?: () => void;
    onlocked?: () => void;
    onunauthorized?: () => void;
    onreconnect?: () => void;
  } = $props();

  let tab = $state<"changes" | "screenshot">("changes");
  let files = $state<RemoteDiffFile[]>([]);
  let loadingDiffs = $state(false);
  let known = $state(false); // also that there are none
  let diffError = $state("");
  let closed = $state<Record<string, boolean>>({}); // files that the person folded
  let wrapLines = $state(false);
  let choosing = $state(false);
  let more = $state(false);
  const heads: Record<string, HTMLElement> = {};
  let bar: HTMLElement | undefined = $state();
  // Who opened it with the keys goes on in it.
  onMount(() => { if (!document.activeElement?.matches("input, textarea, select")) bar?.querySelector<HTMLElement>('[aria-label="Close"], [aria-label="Back to thread"]')?.focus({ preventScroll: true }); });
  let shotUrl = $state("");
  let shotLoading = $state(false);
  let shotError = $state("");
  let shotNote = $state("");
  let shotZoom = $state(false);

  let disposed = false;
  let diffsAbort: AbortController | null = null;
  let shotAbort: AbortController | null = null;

  async function loadDiffs() {
    diffsAbort?.abort();
    const ctrl = new AbortController();
    diffsAbort = ctrl;
    const seen = seenOf(threadId);
    files = seen.files ?? [];
    known = !!seen.files;
    loadingDiffs = true;
    diffError = "";
    try {
      const res = await getDiffs(threadId, ctrl.signal);
      if (disposed || ctrl.signal.aborted) return;
      const first = !files.length;
      files = res?.files ?? [];
      seen.files = files;
      known = true;
      if (first) void show(initialFile);
    } catch (err) {
      if (disposed || ctrl.signal.aborted) return;
      if (err instanceof ApiError && err.status === 423) {
        onlocked?.();
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        onunauthorized?.();
        return;
      }
      if (err instanceof ApiError && err.status === 409) {
        onrefresh?.();
      }
      diffError = err instanceof Error ? err.message : "Could not load diffs.";
    } finally {
      if (diffsAbort === ctrl) {
        diffsAbort = null;
        if (!disposed) loadingDiffs = false;
      }
    }
  }

  $effect(() => {
    void threadId;
    void initialFile;
    untrack(() => {
      const seen = seenOf(threadId);
      tab = initialFile ? "changes" : seen.tab;
      closed = seen.closed;
      shotUrl = seen.shot;
      shotNote = seen.note;
      of = threadId;
      void loadDiffs();
      void show(initialFile);
    });
  });

  let of = "";
  $effect(() => {
    const now = { tab, closed, shot: shotUrl, note: shotNote };
    untrack(() => { if (of === threadId && views.has(of)) Object.assign(views.get(of)!, now); });
  });

  onDestroy(() => {
    disposed = true;
    diffsAbort?.abort();
    shotAbort?.abort();
  });

  /** Goes to a file, and opens it if it was folded. */
  async function show(path: string) {
    const f = find(files, path);
    if (!f) return;
    closed = { ...closed, [f.path]: false };
    await tick();
    // The room of files further up is a guess until they were drawn: so it is looked at once more.
    for (let i = 0; i < 3 && !disposed; i++) {
      heads[f.path]?.scrollIntoView({ block: "start" });
      await new Promise((ok) => requestAnimationFrame(ok));
    }
  }

  async function fetchShot() {
    shotAbort?.abort();
    const ctrl = new AbortController();
    shotAbort = ctrl;
    shotLoading = true;
    shotError = "";
    shotNote = "";
    try {
      const blob = await getScreenshot(ctrl.signal);
      const nextUrl = URL.createObjectURL(blob);
      if (disposed || ctrl.signal.aborted) {
        URL.revokeObjectURL(nextUrl);
        return;
      }
      if (shotUrl) URL.revokeObjectURL(shotUrl);
      shotUrl = nextUrl;
      shotZoom = false;
    } catch (err) {
      if (disposed || ctrl.signal.aborted) return;
      if (err instanceof ApiError && err.status === 423) {
        onlocked?.();
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        onunauthorized?.();
        return;
      }
      if (err instanceof ApiError && err.status === 403) {
        shotNote = "Screenshots are disabled on your computer. Enable them in Settings › Remote.";
      } else if (err instanceof ApiError && err.status === 409) {
        shotNote = "The weft desktop window is closed or hidden. Open it on your computer to capture a screenshot.";
      } else {
        shotError = err instanceof Error ? err.message : "Could not capture screenshot.";
      }
    } finally {
      if (shotAbort === ctrl) {
        shotAbort = null;
        if (!disposed) shotLoading = false;
      }
    }
  }

  const seen = $derived(files.map((f) => ({ ...f, ...nameOf(f.path), lang: langOf(f.path), parts: f.patch.startsWith("@@") ? parts(f.patch) : [] })));
  const plus = $derived(files.reduce((n, f) => n + (f.added || 0), 0));
  const minus = $derived(files.reduce((n, f) => n + (f.removed || 0), 0));
  const allClosed = $derived(files.length > 0 && files.every((f) => closed[f.path]));
</script>

<div class="diff-view">
  <header class="top-bar" bind:this={bar}>
    {#if !beside}
      <button class="icon-btn" type="button" aria-label="Back to thread" onclick={onback}>
        <i aria-hidden="true" class="codicon codicon-arrow-left"></i>
      </button>
    {/if}
    <div class="title-wrap" class:beside>
      <h1 title={threadTitle || "Thread"}>{beside ? "Changes" : threadTitle || "Thread"}</h1>
      {#if files.length}<p class="subtitle">{files.length} {files.length === 1 ? "file" : "files"} {@render counts(plus, minus)}</p>{/if}
    </div>
    {#if tab === "changes"}
      {#if files.length > 1}
        <button class="icon-btn" type="button" aria-label="Go to a file" title="Go to a file" onclick={() => (choosing = true)}>
          <i aria-hidden="true" class="codicon codicon-list-unordered"></i>
        </button>
      {/if}
      <button class="icon-btn" type="button" aria-label="More" title="More" onclick={() => (more = true)}>
        <i aria-hidden="true" class="codicon codicon-ellipsis"></i>
      </button>
    {:else}
      <button class="icon-btn" type="button" aria-label="Capture screenshot" title="Capture screenshot" onclick={fetchShot} disabled={shotLoading || !allowScreenshots}>
        <i aria-hidden="true" class="codicon codicon-device-camera"></i>
      </button>
    {/if}
    {#if beside}
      <button class="icon-btn" type="button" aria-label="Close" title="Close (Esc)" onclick={onback}>
        <i aria-hidden="true" class="codicon codicon-close"></i>
      </button>
    {/if}
  </header>

  {#if conn !== "live"}
    <div class="conn-banner" class:soon={conn === "reconnecting"} role="status">
      <i aria-hidden="true" class="codicon codicon-warning"></i>
      <span>{conn === "offline" ? "Offline — changes may be stale" : "Reconnecting…"}</span>
      {#if onreconnect}
        <button class="banner-retry" type="button" onclick={onreconnect}>Retry</button>
      {/if}
    </div>
  {/if}

  <div class="tabs" role="tablist" aria-label="View mode">
    <button
      role="tab"
      type="button"
      aria-selected={tab === "changes"}
      class:active={tab === "changes"}
      onclick={() => (tab = "changes")}
    >
      <span>Changes</span>
    </button>
    <button
      role="tab"
      type="button"
      aria-selected={tab === "screenshot"}
      class:active={tab === "screenshot"}
      onclick={() => (tab = "screenshot")}
    >
      <span>Screenshot</span>
    </button>
  </div>

  <main class="content">
    {#if tab === "changes"}
      {#if loadingDiffs && !known}
        <div class="empty later">
          <i aria-hidden="true" class="codicon codicon-loading codicon-modifier-spin"></i>
          <span>Loading changes…</span>
        </div>
      {:else if diffError && !files.length}
        <div class="notice bad" role="alert">
          <i aria-hidden="true" class="codicon codicon-error"></i>
          <span>{diffError}</span>
        </div>
      {:else if !files.length}
        <div class="empty">
          <i aria-hidden="true" class="codicon codicon-diff"></i>
          <span>No file changes in this thread yet.</span>
        </div>
      {:else}
        {#if diffError}
          <div class="notice bad" role="alert"><i aria-hidden="true" class="codicon codicon-error"></i><span>{diffError} These are the changes from before.</span></div>
        {/if}
        <ul class="file-list">
          {#each seen as f (f.path)}
            <li class="file-item" bind:this={heads[f.path]} style:contain-intrinsic-size="auto {closed[f.path] ? 56 : 72 + f.parts.reduce((n, p) => n + p.lines.length * 21 + 36, 0)}px">
              <button class="file-head" type="button" aria-expanded={!closed[f.path]} title={f.path} onclick={() => (closed = { ...closed, [f.path]: !closed[f.path] })}>
                <span class="file-name">
                  <span class="name"><b>{f.name}</b>{@render counts(f.added, f.removed)}{#if f.redacted}<span class="hid">Secrets hidden</span>{/if}</span>
                  {#if f.folder}<span class="folder"><bdi>{f.folder}</bdi></span>{/if}
                </span>
                <i aria-hidden="true" class="codicon codicon-chevron-{closed[f.path] ? 'right' : 'down'}"></i>
              </button>
              {#if !closed[f.path]}
                {#if f.parts.length}
                  <div class="lines" class:wrap={wrapLines}>
                    <div class="in">
                      {#each f.parts as p, k (k)}
                        {#if p.gap}<div class="gap"><span>{p.gap.toLocaleString()} unchanged {p.gap === 1 ? "line" : "lines"}</span></div>{:else if k}<div class="gap"></div>{/if}
                        {#each p.lines as l, i (i)}
                          <div class="pline" class:add={l.op === "+"} class:del={l.op === "-"}><span class="n">{l.n}</span><span class="op">{l.op === "-" ? "−" : l.op}</span><span class="t">{#each highlightCode(l.text || " ", f.lang) as tok, x (x)}{#if tok.kind === "plain"}{tok.text}{:else}<span class="tok-{tok.kind}">{tok.text}</span>{/if}{/each}</span></div>
                        {/each}
                      {/each}
                    </div>
                  </div>
                {:else}
                  <p class="no-patch">{f.redacted ? "This file may hold secrets, so its lines stay on your computer." : f.patch || "There is no text to show."}</p>
                {/if}
                {#if f.truncated}<p class="no-patch cut">The rest of this file's changes is on your computer.</p>{/if}
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
    {:else}
      <div class="shot-pane">
        {#if !allowScreenshots && !shotUrl && !shotNote}
          <div class="notice">
            <i aria-hidden="true" class="codicon codicon-device-camera"></i>
            <span>Screenshots are turned off on your computer. Turn them on there, in Settings › Remote.</span>
          </div>
        {/if}

        {#if allowScreenshots || shotUrl}<div class="shot-actions">
          <button class="btn btn-primary" type="button" onclick={fetchShot} disabled={shotLoading}>
            {#if shotLoading}
              <i aria-hidden="true" class="codicon codicon-loading codicon-modifier-spin"></i>
              <span>Capturing…</span>
            {:else}
              <i aria-hidden="true" class="codicon codicon-device-camera"></i>
              <span>{shotUrl ? "Refresh screenshot" : "Capture screenshot"}</span>
            {/if}
          </button>
          {#if shotUrl}
            <button class="btn" type="button" onclick={() => (shotZoom = !shotZoom)}>
              <i aria-hidden="true" class="codicon codicon-{shotZoom ? 'zoom-out' : 'zoom-in'}"></i>
              <span>{shotZoom ? "Fit" : "Actual size"}</span>
            </button>
          {/if}
        </div>{/if}

        {#if shotNote}
          <div class="notice" role="status">
            <i aria-hidden="true" class="codicon codicon-info"></i>
            <span>{shotNote}</span>
          </div>
        {/if}
        {#if shotError}
          <div class="notice bad" role="alert">
            <i aria-hidden="true" class="codicon codicon-error"></i>
            <span>{shotError}</span>
          </div>
        {/if}

        {#if shotUrl}
          <div class="shot-frame" class:zoomed={shotZoom}>
            <img src={shotUrl} alt="Current weft desktop screenshot" />
          </div>
        {/if}
      </div>
    {/if}
  </main>
</div>

{#snippet counts(added: number, removed: number)}<span class="counts mono">{#if added}<span class="plus">+{added}</span>{/if}{#if removed}<span class="minus">−{removed}</span>{/if}</span>{/snippet}

{#if choosing}
  <MobileSheet label="Go to a file" onclose={() => (choosing = false)}>
    {#each seen as f (f.path)}
      <button class="pick" type="button" onclick={() => { choosing = false; void show(f.path); }}>
        <span class="name"><b>{f.name}</b>{@render counts(f.added, f.removed)}</span>
        {#if f.folder}<span class="folder"><bdi>{f.folder}</bdi></span>{/if}
      </button>
    {/each}
  </MobileSheet>
{/if}
{#if more}
  <MobileSheet label="Changes" onclose={() => (more = false)}>
    <button class="pick one" type="button" role="switch" aria-checked={wrapLines} onclick={() => { wrapLines = !wrapLines; more = false; }}><span>Wrap long lines</span>{#if wrapLines}<i aria-hidden="true" class="codicon codicon-check"></i>{/if}</button>
    {#if files.length > 1}<button class="pick one" type="button" onclick={() => { const to = !allClosed; closed = Object.fromEntries(files.map((f) => [f.path, to])); more = false; }}>{allClosed ? "Open all files" : "Fold all files"}</button>{/if}
    <button class="pick one" type="button" disabled={loadingDiffs} onclick={() => { more = false; void loadDiffs(); }}>Look again</button>
  </MobileSheet>
{/if}

<style>
  .diff-view {
    display: flex;
    flex-direction: column;
    height: var(--app-h, 100dvh);
    background: var(--bg);
    padding-top: var(--safe-t);
    padding-right: var(--safe-r);
    padding-bottom: var(--safe-b);
    padding-left: var(--safe-l);
  }

  .top-bar {
    display: flex;
    align-items: center;
    gap: 6px;
    min-height: 52px;
    padding: 4px 6px;
    background: var(--panel);
    border-bottom: 1px solid var(--line);
    flex: none;
  }

  .conn-banner {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 2px 10px 2px 14px;
    background: var(--warn);
    border-bottom: 1px solid var(--weld);
    color: var(--weld);
    font-size: 12px;
    flex: none;
  }
  .conn-banner.soon { position: absolute; right: 0; left: 0; z-index: 5; margin-top: 54px; animation: later 0.16s 0.8s ease-out both; }
  .diff-view { position: relative; }

  .banner-retry {
    margin-left: auto;
    min-height: 44px;
    padding: 0 8px;
    color: var(--ink-hi);
    font-weight: 600;
    text-decoration: underline;
    text-underline-offset: 2px;
  }

  .title-wrap.beside { padding-left: 10px; }

  .title-wrap {
    flex: 1;
    min-width: 0;
  }

  h1 {
    margin: 0;
    font-size: 15px;
    line-height: 19px;
    font-weight: 600;
    color: var(--ink-hi);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .subtitle {
    margin: 0;
    font-size: 12px;
    line-height: 16px;
    color: var(--ink-3);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .tabs {
    display: grid;
    grid-template-columns: 1fr 1fr;
    background: var(--panel);
    border-bottom: 1px solid var(--line);
    flex: none;
  }

  .tabs button {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    min-height: 44px;
    border-bottom: 2px solid transparent;
    color: var(--ink-3);
    font-size: 13px;
    font-weight: 500;
  }

  .tabs button.active {
    color: var(--ink-hi);
    border-bottom-color: var(--blue);
    font-weight: 600;
  }

  .content {
    flex: 1;
    overflow-y: auto;
    overscroll-behavior: contain;
    -webkit-overflow-scrolling: touch;
  }

  .counts {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    flex: none;
    font-size: 12px;
  }

  .plus { color: var(--lichen); }
  .minus { color: var(--madder); }

  .file-list {
    margin: 0;
    padding: 0;
    list-style: none;
  }

  /* A file is drawn once it is near what is seen, so many of them scroll as easily as one. */
  .file-item {
    content-visibility: auto;
    border-bottom: 1px solid var(--line-2);
  }

  .file-head {
    position: sticky;
    top: 0;
    z-index: 1;
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    min-height: 56px;
    padding: 8px 14px 8px 16px;
    background: var(--raised);
    text-align: left;
  }

  .file-head:active,
  .pick:active {
    background: var(--over);
  }

  .file-head i {
    flex: none;
    color: var(--ink-3);
    font-size: 14px;
  }

  .file-name {
    flex: 1;
    min-width: 0;
  }

  .name {
    display: flex;
    align-items: baseline;
    gap: 8px;
  }

  .name b {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 14px;
    font-weight: 600;
    line-height: 20px;
    color: var(--ink-hi);
  }

  .hid {
    flex: none;
    font-size: 12px;
    color: var(--weld);
  }

  .folder {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    direction: rtl;
    text-align: left;
    font-size: 12px;
    line-height: 17px;
    color: var(--ink-3);
  }

  .lines {
    overflow-x: auto;
    overscroll-behavior-x: contain;
    font: 12px/21px var(--mono);
    user-select: text;
    -webkit-user-select: text;
  }

  .in {
    min-width: max-content;
  }

  .pline {
    display: flex;
    white-space: pre;
    color: var(--ink);
  }

  .n {
    flex: none;
    width: 42px;
    padding-right: 8px;
    border-right: 1px solid var(--line);
    text-align: right;
    color: var(--off);
    user-select: none;
    -webkit-user-select: none;
  }

  .op {
    flex: none;
    width: 22px;
    text-align: center;
    font-weight: 700;
    user-select: none;
    -webkit-user-select: none;
  }

  .t {
    padding-right: 16px;
  }

  .wrap .in {
    min-width: 0;
  }

  .wrap .t {
    min-width: 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  .pline.add { background: var(--diff-add-bg); }
  .pline.del { background: var(--diff-del-bg); }
  .pline.add .n { border-right-color: var(--lichen); color: var(--ink-2); }
  .pline.del .n { border-right-color: var(--madder); color: var(--ink-2); }
  .pline.add .op { color: var(--lichen); }
  .pline.del .op { color: var(--madder); }

  .gap {
    min-height: 12px;
    background: var(--well);
    color: var(--ink-3);
    font: 12px/32px var(--sans);
    user-select: none;
    -webkit-user-select: none;
  }

  /* It stays where it can be read while the lines are pushed sideways. */
  .gap span {
    position: sticky;
    left: 16px;
    margin-left: 16px;
  }

  /* The same quiet colours as in weft's editor. */
  .tok-kw { color: var(--ink-hi); font-weight: 700; }
  .tok-str { color: #b7cca0; }
  .tok-num { color: #e0be9a; }
  .tok-com { color: #969693; }
  .pline.add .tok-com, .pline.del .tok-com { color: #adada9; }
  .tok-type { color: #a5c6d4; }

  .pick {
    display: block;
    width: calc(100% + 32px);
    min-height: 52px;
    margin: 0 -16px;
    padding: 7px 16px;
    text-align: left;
  }

  .pick.one {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 15px;
    color: var(--ink-hi);
  }

  .no-patch {
    margin: 0;
    padding: 12px 14px;
    color: var(--ink-3);
    font-size: 13px;
  }

  .cut {
    border-top: 1px solid var(--line);
  }

  .empty {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 10px;
    padding: 48px 24px;
    color: var(--ink-3);
    text-align: center;
  }

  .empty i {
    font-size: 16px;
  }

  .shot-pane {
    padding: 16px;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }

  .shot-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }

  .shot-frame {
    border: 1px solid var(--line-2);
    background: var(--well);
    overflow: auto;
    -webkit-overflow-scrolling: touch;
    touch-action: pan-x pan-y pinch-zoom;
  }

  .shot-frame img {
    display: block;
    width: 100%;
    height: auto;
    image-rendering: auto;
  }

  .shot-frame.zoomed img {
    width: auto;
    max-width: none;
  }

  .notice {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 10px 12px;
    background: var(--panel);
    border: 1px solid var(--line-2);
    color: var(--ink-2);
    font-size: 13px;
    line-height: 19px;
  }

  .notice.bad {
    background: var(--bad);
    border-color: var(--madder);
    color: var(--ink-hi);
  }

  .notice.bad i {
    color: var(--madder);
  }

  .notice i {
    margin-top: 2px;
    flex: none;
    color: var(--ink-3);
  }
</style>
