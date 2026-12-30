<script lang="ts">
  // Diffs & Screenshot view for a thread, aligned with ui/src/live/DiffLines.svelte.
  import { onDestroy } from "svelte";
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
  let diffError = $state("");
  let expanded = $state<Record<string, boolean>>({});
  let wrapLines = $state(false);
  let showAllFiles = $state(false);

  let shotUrl = $state("");
  let shotLoading = $state(false);
  let shotError = $state("");
  let shotNote = $state("");
  let shotZoom = $state(false);

  let disposed = false;
  let diffsAbort: AbortController | null = null;
  let shotAbort: AbortController | null = null;

  function matchTargetFile(list: RemoteDiffFile[], target: string): RemoteDiffFile | null {
    if (!target) return null;
    const norm = target.replace(/\\/g, "/");
    return (
      list.find((f) => f.path.replace(/\\/g, "/") === norm) ??
      list.find((f) => {
        const fp = f.path.replace(/\\/g, "/");
        return fp.endsWith("/" + norm) || norm.endsWith("/" + fp);
      }) ??
      null
    );
  }

  function fileBaseName(p: string): string {
    const clean = p.replace(/\\/g, "/");
    const i = clean.lastIndexOf("/");
    return i >= 0 ? clean.slice(i + 1) : clean;
  }

  async function loadDiffs() {
    diffsAbort?.abort();
    const ctrl = new AbortController();
    diffsAbort = ctrl;
    loadingDiffs = true;
    diffError = "";
    try {
      const res = await getDiffs(threadId, ctrl.signal);
      if (disposed || ctrl.signal.aborted) return;
      files = res?.files ?? [];
      const matched = matchTargetFile(files, initialFile);
      if (matched) {
        expanded = { [matched.path]: true };
      } else if (files.length === 1) {
        expanded = { [files[0].path]: true };
      } else {
        expanded = {};
      }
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
    showAllFiles = !initialFile;
    loadDiffs();
  });

  onDestroy(() => {
    disposed = true;
    diffsAbort?.abort();
    shotAbort?.abort();
    if (shotUrl) URL.revokeObjectURL(shotUrl);
  });

  function toggleFile(path: string) {
    expanded = { ...expanded, [path]: !expanded[path] };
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
        shotNote = "Screenshots are disabled on this computer. Enable them in Remote in Settings.";
      } else if (err instanceof ApiError && err.status === 409) {
        shotNote = "The weft desktop window is closed or hidden. Open it on this computer to capture a screenshot.";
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

  interface ParsedLine {
    kind: "add" | "del" | "hunk" | "meta" | "ctx";
    op: string;
    text: string;
  }

  function parsePatchLines(patch: string): ParsedLine[] {
    const trimmed = patch.endsWith("\n") ? patch.slice(0, -1) : patch;
    if (!trimmed) return [];
    return trimmed.split("\n").map((line) => {
      if (line.startsWith("+++") || line.startsWith("---")) {
        return { kind: "meta", op: " ", text: line };
      }
      if (line.startsWith("@@")) {
        return { kind: "hunk", op: "@", text: line };
      }
      if (line.startsWith("+")) {
        return { kind: "add", op: "+", text: line.slice(1) || " " };
      }
      if (line.startsWith("-")) {
        return { kind: "del", op: "−", text: line.slice(1) || " " };
      }
      if (line.startsWith(" ")) {
        return { kind: "ctx", op: " ", text: line.slice(1) || " " };
      }
      return { kind: "ctx", op: " ", text: line || " " };
    });
  }

  const matchedFile = $derived(matchTargetFile(files, initialFile));
  const visibleFiles = $derived(
    initialFile && !showAllFiles && matchedFile ? [matchedFile] : files,
  );
  const totalAdded = $derived(visibleFiles.reduce((sum, f) => sum + (f.added || 0), 0));
  const totalRemoved = $derived(visibleFiles.reduce((sum, f) => sum + (f.removed || 0), 0));
</script>

<div class="diff-view">
  <header class="top-bar">
    <button class="icon-btn" type="button" aria-label="Back to thread" onclick={onback}>
      <i aria-hidden="true" class="codicon codicon-arrow-left"></i>
    </button>
    <div class="title-wrap">
      <h1>{initialFile && !showAllFiles && matchedFile ? fileBaseName(matchedFile.path) : "Diffs & screenshot"}</h1>
      <p class="subtitle" title={threadTitle || "Thread"}>{threadTitle || "Thread"}</p>
    </div>
    {#if tab === "changes"}
      <button class="icon-btn" type="button" aria-label="Refresh diffs" onclick={loadDiffs} disabled={loadingDiffs}>
        <i aria-hidden="true" class="codicon codicon-refresh"></i>
      </button>
    {:else}
      <button class="icon-btn" type="button" aria-label="Capture screenshot" onclick={fetchShot} disabled={shotLoading}>
        <i aria-hidden="true" class="codicon codicon-device-camera"></i>
      </button>
    {/if}
  </header>

  {#if conn !== "live"}
    <div class="conn-banner" role="status">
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
      {#if files.length}
        <span class="tab-count mono">{files.length}</span>
      {/if}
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
      {#if loadingDiffs && !files.length}
        <div class="empty">
          <i aria-hidden="true" class="codicon codicon-loading codicon-modifier-spin"></i>
          <span>Loading changes…</span>
        </div>
      {:else if diffError}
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
        <div class="summary-bar">
          <div class="sum-left">
            <span>{visibleFiles.length} {visibleFiles.length === 1 ? "file" : "files"}</span>
            <span class="counts mono">
              {#if totalAdded}<span class="add">+{totalAdded}</span>{/if}
              {#if totalRemoved}<span class="del">−{totalRemoved}</span>{/if}
            </span>
          </div>
          <div class="sum-right">
            {#if initialFile && !showAllFiles && matchedFile && files.length > 1}
              <button
                class="wrap-btn"
                type="button"
                onclick={() => (showAllFiles = true)}
              >
                All {files.length} files
              </button>
            {/if}
            <button
              class="wrap-btn"
              type="button"
              aria-pressed={wrapLines}
              onclick={() => (wrapLines = !wrapLines)}
            >
              {wrapLines ? "Wrap: on" : "Wrap: off"}
            </button>
          </div>
        </div>
        <ul class="file-list">
          {#each visibleFiles as file (file.path)}
            {@const isOpen = !!expanded[file.path]}
            <li class="file-item">
              <button
                class="file-head"
                type="button"
                aria-expanded={isOpen}
                title={file.path}
                onclick={() => toggleFile(file.path)}
              >
                <i aria-hidden="true" class="codicon codicon-chevron-{isOpen ? 'down' : 'right'}"></i>
                <span class="file-path mono"><bdi>{file.path}</bdi></span>
                {#if file.redacted}
                  <span class="pill warn">Redacted</span>
                {/if}
                <span class="counts mono">
                  {#if file.added}<span class="add">+{file.added}</span>{/if}
                  {#if file.removed}<span class="del">−{file.removed}</span>{/if}
                </span>
              </button>
              {#if isOpen}
                <div class="patch-wrap">
                  {#if file.truncated}
                    <div class="trunc-note">
                      <i aria-hidden="true" class="codicon codicon-info"></i>
                      <span>Diff truncated to fit remote size limit. View the full diff on this computer.</span>
                    </div>
                  {/if}
                  {#if file.patch}
                    <div class="lines" class:wrap={wrapLines}>
                      <div class="in">
                        {#each parsePatchLines(file.patch) as line, i (i)}
                          <div class="pline {line.kind}">
                            {#if line.kind === "add" || line.kind === "del" || line.kind === "ctx"}
                              <span class="op" aria-hidden="true">{line.op}</span>
                            {/if}
                            <span class="t">{line.text}</span>
                          </div>
                        {/each}
                      </div>
                    </div>
                  {:else}
                    <p class="no-patch">No patch text available.</p>
                  {/if}
                </div>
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
            <span>Screenshots may be disabled on this computer. Enable them in Remote in Settings to capture the desktop window.</span>
          </div>
        {/if}

        <div class="shot-actions">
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
        </div>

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

<style>
  .diff-view {
    display: flex;
    flex-direction: column;
    height: 100dvh;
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

  .banner-retry {
    margin-left: auto;
    min-height: 44px;
    padding: 0 8px;
    color: var(--ink-hi);
    font-weight: 600;
    text-decoration: underline;
    text-underline-offset: 2px;
  }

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

  .tab-count {
    font-size: 11px;
    color: var(--ink-2);
    padding: 0 5px;
    background: var(--raised);
    border: 1px solid var(--line-2);
    border-radius: 2px;
  }

  .content {
    flex: 1;
    overflow-y: auto;
    overscroll-behavior: contain;
    -webkit-overflow-scrolling: touch;
  }

  .summary-bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-height: 44px;
    padding: 4px 8px 4px 16px;
    background: var(--raised);
    border-bottom: 1px solid var(--line);
    font-size: 12px;
    color: var(--ink-2);
  }

  .sum-left {
    display: flex;
    align-items: center;
    gap: 10px;
  }

  .sum-right {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .wrap-btn {
    min-height: 44px;
    padding: 0 12px;
    border: 1px solid var(--line-2);
    border-radius: 2px;
    background: var(--panel);
    color: var(--ink-2);
    font-size: 12px;
    font-weight: 500;
  }

  .wrap-btn[aria-pressed="true"] {
    border-color: var(--ink-hi);
    color: var(--ink-hi);
  }

  .counts {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    flex: none;
    font-size: 12px;
  }

  .add {
    color: var(--lichen);
  }

  .del {
    color: var(--madder);
  }

  .file-list {
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .file-item {
    border-bottom: 1px solid var(--line);
    background: var(--panel);
  }

  .file-head {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    min-height: 48px;
    padding: 8px 14px;
    text-align: left;
  }

  .file-head:active {
    background: var(--hover);
  }

  @media (hover: hover) and (pointer: fine) {
    .file-head:hover {
      background: var(--hover);
    }
  }

  .file-head i {
    flex: none;
    color: var(--ink-3);
    font-size: 14px;
  }

  .file-path {
    flex: 1;
    min-width: 0;
    font-size: 12px;
    color: var(--ink-hi);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    direction: rtl;
    text-align: left;
  }

  .patch-wrap {
    border-top: 1px solid var(--line);
    background: var(--panel);
  }

  .trunc-note {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 8px 12px;
    background: var(--warn);
    border-bottom: 1px solid var(--weld);
    color: var(--weld);
    font-size: 12px;
    line-height: 17px;
  }

  .lines {
    overflow-x: auto;
    padding: 6px 0;
    background: var(--panel);
    font: 12px/21px var(--mono);
    user-select: text;
    -webkit-user-select: text;
    -webkit-overflow-scrolling: touch;
  }

  .in {
    min-width: max-content;
  }

  .pline {
    display: flex;
    white-space: pre;
    color: var(--ink);
  }

  .op {
    flex: none;
    width: 28px;
    text-align: center;
    font-weight: 700;
    user-select: none;
    -webkit-user-select: none;
  }

  .t {
    padding-right: 12px;
  }

  .lines.wrap .in {
    min-width: 0;
  }

  .lines.wrap .t {
    min-width: 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  .pline.add {
    background: var(--diff-add-bg);
    color: var(--ink-hi);
  }

  .pline.add .op {
    color: var(--lichen);
  }

  .pline.del {
    background: var(--diff-del-bg);
    color: var(--ink-hi);
  }

  .pline.del .op {
    color: var(--madder);
  }

  .pline.hunk {
    padding: 0 12px;
    background: var(--raised);
    color: var(--type);
  }

  .pline.meta {
    padding: 0 12px;
    color: var(--ink-3);
  }

  .pline.ctx {
    color: var(--ink-2);
  }

  .no-patch {
    margin: 0;
    padding: 12px 14px;
    color: var(--ink-3);
    font-size: 13px;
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
