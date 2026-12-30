<script lang="ts">
  // Diffs & Screenshot view for a thread.
  import { ApiError, getDiffs, getScreenshot, type RemoteDiffFile } from "./api.ts";

  let {
    threadId,
    threadTitle,
    allowScreenshots,
    onback,
  }: {
    threadId: string;
    threadTitle: string;
    allowScreenshots: boolean;
    onback: () => void;
  } = $props();

  let tab = $state<"changes" | "screenshot">("changes");
  let files = $state<RemoteDiffFile[]>([]);
  let loadingDiffs = $state(false);
  let diffError = $state("");
  let expanded = $state<Record<string, boolean>>({});

  let shotUrl = $state("");
  let shotLoading = $state(false);
  let shotError = $state("");
  let shotNote = $state("");
  let shotZoom = $state(false);

  async function loadDiffs() {
    loadingDiffs = true;
    diffError = "";
    try {
      const res = await getDiffs(threadId);
      files = res?.files ?? [];
      if (files.length === 1) expanded = { [files[0].path]: true };
    } catch (err) {
      diffError = err instanceof Error ? err.message : "Could not load diffs.";
    } finally {
      loadingDiffs = false;
    }
  }

  $effect(() => {
    void threadId;
    loadDiffs();
  });

  $effect(() => {
    return () => {
      if (shotUrl) URL.revokeObjectURL(shotUrl);
    };
  });

  function toggleFile(path: string) {
    expanded = { ...expanded, [path]: !expanded[path] };
  }

  async function fetchShot() {
    shotLoading = true;
    shotError = "";
    shotNote = "";
    try {
      const blob = await getScreenshot();
      if (shotUrl) URL.revokeObjectURL(shotUrl);
      shotUrl = URL.createObjectURL(blob);
      shotZoom = false;
    } catch (err) {
      if (err instanceof ApiError && err.status === 403) {
        shotNote = "Screenshots are disabled on your Mac. Enable them in Settings → Remote.";
      } else if (err instanceof ApiError && err.status === 409) {
        shotNote = "The weft desktop window is closed or hidden. Open it on your Mac to capture a screenshot.";
      } else {
        shotError = err instanceof Error ? err.message : "Could not capture screenshot.";
      }
    } finally {
      shotLoading = false;
    }
  }

  function classifyLine(line: string): "add" | "del" | "hunk" | "meta" | "ctx" {
    if (line.startsWith("+++") || line.startsWith("---")) return "meta";
    if (line.startsWith("@@")) return "hunk";
    if (line.startsWith("+")) return "add";
    if (line.startsWith("-")) return "del";
    return "ctx";
  }

  const totalAdded = $derived(files.reduce((sum, f) => sum + (f.added || 0), 0));
  const totalRemoved = $derived(files.reduce((sum, f) => sum + (f.removed || 0), 0));
</script>

<div class="diff-view">
  <header class="top-bar">
    <button class="icon-btn" type="button" aria-label="Back to thread" onclick={onback}>
      <i aria-hidden="true" class="codicon codicon-arrow-left"></i>
    </button>
    <div class="title-wrap">
      <h1>Diffs &amp; Screenshot</h1>
      <p class="subtitle">{threadTitle || "Thread"}</p>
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
          <span>{files.length} {files.length === 1 ? "file" : "files"}</span>
          <span class="counts mono">
            <span class="add">+{totalAdded}</span>
            <span class="del">−{totalRemoved}</span>
          </span>
        </div>
        <ul class="file-list">
          {#each files as file (file.path)}
            {@const isOpen = !!expanded[file.path]}
            <li class="file-item">
              <button
                class="file-head"
                type="button"
                aria-expanded={isOpen}
                onclick={() => toggleFile(file.path)}
              >
                <i aria-hidden="true" class="codicon codicon-chevron-{isOpen ? 'down' : 'right'}"></i>
                <span class="file-path mono">{file.path}</span>
                {#if file.redacted}
                  <span class="pill warn">redacted</span>
                {/if}
                <span class="counts mono">
                  <span class="add">+{file.added}</span>
                  <span class="del">−{file.removed}</span>
                </span>
              </button>
              {#if isOpen}
                <div class="patch-wrap">
                  {#if file.truncated}
                    <div class="trunc-note">
                      <i aria-hidden="true" class="codicon codicon-info"></i>
                      <span>Diff truncated to fit remote size limit. View the full diff on your Mac.</span>
                    </div>
                  {/if}
                  {#if file.patch}
                    <pre class="patch mono">{#each file.patch.split("\n") as line, i (i)}<span class="pline {classifyLine(line)}">{line || " "}</span>{/each}</pre>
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
            <span>Screenshots may be disabled on your Mac. Enable them in Settings → Remote to capture the desktop window.</span>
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
    -webkit-overflow-scrolling: touch;
  }

  .summary-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 10px 16px;
    background: var(--raised);
    border-bottom: 1px solid var(--line);
    font-size: 12px;
    color: var(--ink-2);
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

  .file-head:hover,
  .file-head:active {
    background: var(--hover);
  }

  .file-head i {
    flex: none;
    color: var(--ink-3);
    font-size: 14px;
  }

  .file-path {
    flex: 1;
    min-width: 0;
    font-size: 12.5px;
    color: var(--ink-hi);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .patch-wrap {
    border-top: 1px solid var(--line);
    background: var(--well);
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

  .patch {
    margin: 0;
    padding: 8px 0;
    overflow-x: auto;
    font-size: 12px;
    line-height: 19px;
    user-select: text;
    -webkit-user-select: text;
    -webkit-overflow-scrolling: touch;
  }

  .pline {
    display: block;
    padding: 0 12px;
    white-space: pre;
    min-width: max-content;
  }

  .pline.add {
    background: color-mix(in srgb, var(--added) 55%, var(--well));
    color: var(--lichen);
  }

  .pline.del {
    background: color-mix(in srgb, var(--taken) 55%, var(--well));
    color: var(--madder);
  }

  .pline.hunk {
    background: var(--raised);
    color: var(--type);
  }

  .pline.meta {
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
    font-size: 20px;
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
