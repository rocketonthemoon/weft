<script lang="ts">
  // Real quota & context usage badge + Over-and-under sheet for weft remote.
  import { untrack } from "svelte";
  import { left, many, resets, stands } from "../live/usage.ts";
  import {
    ApiError,
    newIdempotencyKey,
    refreshThreadUsage,
    sendThreadMessage,
    type Meter,
    type RemoteThreadSummary,
  } from "./api.ts";
  import MobileSheet from "./MobileSheet.svelte";

  let {
    thread,
    agentName = "",
    openRequest = 0,
    canPrompt = false,
    onupdated,
    onownUsageSent,
    onrefresh,
    onlocked,
    onunauthorized,
  }: {
    thread: RemoteThreadSummary | null;
    agentName?: string;
    openRequest?: number;
    canPrompt?: boolean;
    onupdated?: (next: RemoteThreadSummary) => void;
    onownUsageSent?: () => void;
    onrefresh?: () => void;
    onlocked?: () => void;
    onunauthorized?: () => void;
  } = $props();

  let open = $state(false);
  let loading = $state(false);
  let sendingOwn = $state(false);
  let untold = $state(false);
  let errMsg = $state("");
  let now = $state(Date.now());

  const quota = $derived(thread?.quota);
  const pools = $derived(
    (quota?.pools ?? []).filter((p) => (p.meters?.length ?? 0) > 0 || p.description || p.state),
  );
  const agentLabel = $derived(agentName || "This agent");
  const hasOwnUsageCmd = $derived(
    (thread?.commands ?? []).some(
      (c) => c.name.trim().replace(/^\/+/, "").toLowerCase() === "usage",
    ),
  );
  const hasContext = $derived((thread?.size ?? 0) > 0);
  const contextPct = $derived(
    hasContext && thread?.size
      ? Math.min(100, Math.max(0, Math.round(((thread.used ?? 0) / thread.size) * 100)))
      : null,
  );

  function isResetPassed(m: Meter): boolean {
    if (!m.resetsAt) return false;
    const t = Date.parse(m.resetsAt);
    return Number.isFinite(t) && t <= now;
  }

  // Highest real reported percentage across active quota meters and context window.
  const headline = $derived.by(() => {
    let pct: number | null = null;
    let tone: "normal" | "warn" | "over" = "normal";

    for (const p of pools) {
      for (const m of p.meters ?? []) {
        if (isResetPassed(m)) continue;
        if (m.status === "exceeded") {
          tone = "over";
          pct = Math.max(pct ?? 0, m.usedPercent !== undefined ? Math.min(100, Math.round(m.usedPercent)) : 100);
          continue;
        }
        if (m.usedPercent !== undefined) {
          const val = Math.min(100, Math.max(0, Math.round(m.usedPercent)));
          if (pct === null || val > pct) pct = val;
          if (val >= 95) tone = "over";
          else if ((val >= 80 || m.status === "warning") && tone === "normal") tone = "warn";
        } else if (m.status === "warning" && tone === "normal") {
          tone = "warn";
        }
      }
    }

    if (contextPct !== null) {
      if (pct === null || contextPct > pct) pct = contextPct;
      if (contextPct >= 95) tone = "over";
      else if (contextPct >= 80 && tone === "normal") tone = "warn";
    }

    return { pct, tone };
  });

  // Top notice banner appears ONLY when a meter is actually exceeded / >= 100%.
  const exceededMeter = $derived.by(() => {
    for (const p of pools) {
      for (const m of p.meters ?? []) {
        if (isResetPassed(m)) continue;
        if (m.status === "exceeded" || (m.usedPercent !== undefined && m.usedPercent >= 100)) {
          return { pool: p, meter: m };
        }
      }
    }
    return null;
  });

  // Crisp square SVG perimeter (28x28 inside 32x32 viewBox => perimeter = 112).
  const PERIM = 112;
  const dashOffset = $derived(
    headline.pct !== null ? PERIM - (PERIM * headline.pct) / 100 : PERIM,
  );

  function meterTone(m: Meter): "normal" | "warn" | "over" {
    if (isResetPassed(m)) return "normal";
    if (m.status === "exceeded" || (m.usedPercent !== undefined && m.usedPercent >= 95)) return "over";
    if (m.status === "warning" || (m.usedPercent !== undefined && m.usedPercent >= 80)) return "warn";
    return "normal";
  }

  // Reset transient state if the active thread switches while Usage sheet is open or loading.
  let prevThreadId = "";
  $effect(() => {
    const id = thread?.id ?? "";
    if (prevThreadId && prevThreadId !== id) {
      untrack(() => {
        open = false;
        loading = false;
        sendingOwn = false;
        untold = false;
        errMsg = "";
      });
    }
    prevThreadId = id;
  });

  function openSheet() {
    now = Date.now();
    errMsg = "";
    untold = false;
    open = true;
    void refresh();
  }

  let lastOpenReq = 0;
  $effect(() => {
    const req = openRequest;
    if (req > lastOpenReq) {
      lastOpenReq = req;
      untrack(() => {
        openSheet();
      });
    }
  });

  async function refresh() {
    const targetId = thread?.id;
    if (!targetId || loading) return;
    loading = true;
    errMsg = "";
    untold = false;
    now = Date.now();
    try {
      const res = await refreshThreadUsage(targetId);
      if (thread?.id !== targetId) return;
      if (!res.told) untold = true;
      if (res.thread) onupdated?.(res.thread);
    } catch (err) {
      if (thread?.id !== targetId) return;
      if (err instanceof ApiError && err.status === 423) {
        open = false;
        onlocked?.();
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        open = false;
        onunauthorized?.();
        return;
      }
      if (err instanceof ApiError && err.status === 409) {
        onrefresh?.();
      }
      errMsg = err instanceof Error ? err.message : "Could not check usage.";
    } finally {
      if (thread?.id === targetId) loading = false;
    }
  }

  async function askOwnUsage() {
    const targetId = thread?.id;
    if (!targetId || !canPrompt || sendingOwn) return;
    sendingOwn = true;
    errMsg = "";
    try {
      await sendThreadMessage(targetId, "/usage", undefined, newIdempotencyKey());
      if (thread?.id !== targetId) return;
      open = false;
      onownUsageSent?.();
    } catch (err) {
      if (thread?.id !== targetId) return;
      if (err instanceof ApiError && err.status === 423) {
        open = false;
        onlocked?.();
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        open = false;
        onunauthorized?.();
        return;
      }
      if (err instanceof ApiError && err.status === 409) {
        onrefresh?.();
      }
      errMsg = err instanceof Error ? err.message : "Could not send /usage.";
    } finally {
      if (thread?.id === targetId) sendingOwn = false;
    }
  }
</script>

<button
  class="usage-btn {headline.tone}"
  type="button"
  aria-label={headline.pct !== null
    ? `Usage: ${headline.pct}%${headline.tone === "over" ? " (exceeded)" : headline.tone === "warn" ? " (warning)" : ""}`
    : "Usage"}
  aria-haspopup="dialog"
  title={headline.pct !== null ? `Usage: ${headline.pct}%` : "Usage"}
  onclick={openSheet}
>
  <svg class="usage-ring" width="32" height="32" viewBox="0 0 32 32" aria-hidden="true">
    <rect x="2" y="2" width="28" height="28" rx="2" fill="none" stroke="var(--line-2)" stroke-width="1.5" />
    {#if headline.pct !== null && headline.pct > 0}
      <rect
        x="2"
        y="2"
        width="28"
        height="28"
        rx="2"
        fill="none"
        stroke="currentColor"
        stroke-width="1.75"
        stroke-dasharray={PERIM}
        stroke-dashoffset={dashOffset}
      />
    {/if}
  </svg>
  <span class="usage-num mono">{headline.pct !== null ? headline.pct : "—"}</span>
</button>

{#if open}
  <MobileSheet label="Usage" subtitle={agentName} onclose={() => (open = false)}>
    {#snippet headerActions()}
      <button
        class="icon-btn"
        type="button"
        aria-label="Refresh usage"
        title="Refresh"
        disabled={loading || !thread}
        onclick={refresh}
      >
        <i aria-hidden="true" class="codicon codicon-refresh {loading ? 'codicon-modifier-spin' : ''}"></i>
      </button>
    {/snippet}

    <div class="usage-sheet">
      {#if exceededMeter}
        {@const resetTxt = resets(exceededMeter.meter.resetsAt, new Date(now))}
        <div class="usage-banner" role="alert">
          <i aria-hidden="true" class="codicon codicon-error"></i>
          <span>
            {exceededMeter.meter.label || exceededMeter.pool.label || "Limit"} reached.{resetTxt ? ` ${resetTxt}.` : ""}
          </span>
        </div>
      {/if}

      {#if errMsg}
        <p class="usage-err" role="alert">{errMsg}</p>
      {:else if loading && !pools.length}
        <p class="usage-note" role="status">Checking usage…</p>
      {:else if untold || !pools.length}
        <div class="usage-untold" role="status">
          <p class="usage-note">
            {agentLabel} doesn't tell weft what is left of your plan. You can see it at your provider.
          </p>
          {#if hasOwnUsageCmd && canPrompt}
            <button
              class="btn usage-own-btn"
              type="button"
              disabled={sendingOwn}
              onclick={askOwnUsage}
            >
              Ask it with its own command, /usage
            </button>
          {/if}
        </div>
      {/if}

      {#if hasContext && contextPct !== null && thread?.size}
        {@const ctxTone = contextPct >= 95 ? "over" : contextPct >= 80 ? "warn" : "normal"}
        <section class="usage-sec" aria-label="Current session">
          <h3 class="usage-h">Current session</h3>
          <div class="usage-meter {ctxTone}">
            <div class="usage-row">
              <span class="usage-name">Context</span>
              <span class="usage-val mono">{contextPct}% used</span>
            </div>
            <div
              class="usage-bar"
              role="meter"
              aria-label="Context"
              aria-valuemin="0"
              aria-valuemax="100"
              aria-valuenow={contextPct}
              aria-valuetext="{contextPct}% used"
            >
              <i style:width="{contextPct}%"></i>
            </div>
            <div class="usage-sub">{many(thread.used ?? 0)} of {many(thread.size)} tokens</div>
          </div>
        </section>
      {/if}

      {#if pools.length > 0 && !untold}
        <section class="usage-sec" aria-label="Plan limits">
          <h3 class="usage-h">Plan limits</h3>
          {#each pools as p (p.poolId)}
            <div class="usage-pool">
              <div class="usage-pool-head">
                <span class="usage-pool-name">{p.label || p.poolId}</span>
                {#if stands(p)}<span class="usage-sub">{stands(p)}</span>{/if}
              </div>
              {#if p.description}
                <p class="usage-note">{p.description}</p>
              {/if}
              {#each p.meters ?? [] as m (m.meterId)}
                {@const tone = meterTone(m)}
                {@const pct = m.usedPercent !== undefined ? Math.min(100, Math.max(0, m.usedPercent)) : null}
                {@const resetTxt = resets(m.resetsAt, new Date(now))}
                <div class="usage-meter {tone}">
                  <div class="usage-row">
                    <span class="usage-name">{m.label || p.label || m.meterId}</span>
                    {#if left(m)}
                      <span class="usage-val mono">{left(m)}</span>
                    {/if}
                  </div>
                  {#if pct !== null}
                    <div
                      class="usage-bar"
                      role="meter"
                      aria-label={m.label || p.label || m.meterId}
                      aria-valuemin="0"
                      aria-valuemax="100"
                      aria-valuenow={Math.round(pct)}
                      aria-valuetext={left(m)}
                    >
                      <i style:width="{pct}%"></i>
                    </div>
                  {/if}
                  {#if resetTxt}
                    <div class="usage-sub">{resetTxt}</div>
                  {/if}
                </div>
              {/each}
            </div>
          {/each}
        </section>
      {/if}
    </div>
  </MobileSheet>
{/if}

<style>
  .usage-btn {
    position: relative;
    display: grid;
    place-items: center;
    flex: none;
    width: 44px;
    height: 44px;
    border-radius: 2px;
    color: var(--ink-hi);
  }

  .usage-btn:active:enabled {
    background: var(--hover-2);
  }

  @media (hover: hover) and (pointer: fine) {
    .usage-btn:hover:enabled {
      background: var(--hover-2);
    }
  }

  .usage-btn.warn {
    color: var(--weld);
  }

  .usage-btn.over {
    color: var(--madder);
  }

  .usage-ring {
    grid-area: 1 / 1;
    display: block;
  }

  .usage-num {
    grid-area: 1 / 1;
    font-size: 11px;
    line-height: 1;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    letter-spacing: -0.04em;
  }

  .usage-sheet {
    display: flex;
    flex-direction: column;
    gap: 14px;
    padding-bottom: 6px;
  }

  .usage-banner {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 10px 12px;
    background: var(--bad);
    border: 1px solid var(--madder);
    border-radius: 2px;
    color: var(--madder);
    font-size: 13px;
    line-height: 18px;
  }

  .usage-banner i {
    flex: none;
    margin-top: 1px;
  }

  .usage-err {
    margin: 0;
    color: var(--madder);
    font-size: 13px;
  }

  .usage-note {
    margin: 0;
    color: var(--ink-3);
    font-size: 13px;
    line-height: 19px;
  }

  .usage-untold {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 10px;
  }

  .usage-own-btn {
    white-space: normal;
    text-align: left;
    min-height: 44px;
    padding: 8px 14px;
    font-size: 13px;
    font-weight: 500;
  }

  .usage-sec {
    display: flex;
    flex-direction: column;
    gap: 10px;
    border-top: 1px solid var(--line);
    padding-top: 12px;
  }

  .usage-sec:first-child {
    border-top: 0;
    padding-top: 0;
  }

  .usage-h {
    margin: 0;
    font-size: 12px;
    font-weight: 600;
    color: var(--ink-3);
  }

  .usage-pool {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .usage-pool-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  .usage-pool-name {
    font-size: 13px;
    font-weight: 600;
    color: var(--ink-hi);
  }

  .usage-meter {
    display: flex;
    flex-direction: column;
    gap: 5px;
    padding-bottom: 10px;
    border-bottom: 1px solid var(--line);
  }

  .usage-meter:last-child {
    padding-bottom: 0;
    border-bottom: 0;
  }

  .usage-row {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 10px;
  }

  .usage-name {
    font-size: 13px;
    color: var(--ink);
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .usage-val {
    flex: none;
    font-size: 12px;
    font-weight: 600;
    color: var(--ink-hi);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }

  .usage-bar {
    height: 4px;
    background: var(--hover-2);
  }

  .usage-bar i {
    display: block;
    height: 100%;
    background: var(--ink-hi);
  }

  .usage-meter.warn .usage-bar i {
    background: var(--weld);
  }

  .usage-meter.over .usage-bar i {
    background: var(--madder);
  }

  .usage-sub {
    font-size: 12px;
    line-height: 16px;
    color: var(--ink-3);
  }
</style>
