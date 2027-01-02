<script lang="ts">
  import { onMount, tick } from "svelte";
  import Pick from "./Pick.svelte";
  import Sheet from "./Sheet.svelte";
  import { encodeQR, qrPixelSize } from "./qr.ts";
  import {
    DEFAULT_REMOTE_PORT,
    MAX_PAIR_ATTEMPTS,
    SCOPE_LABELS,
    copyTextFallback,
    formatPairCode,
    maskDeviceId,
    pairingLink,
    preferredTailscaleUrl,
    remote,
    type RemotePendingDevice,
    type RemoteScope,
  } from "./remote.svelte.ts";

  let { onsettings, onclose, onerror }: { onsettings: () => void; onclose: () => void; onerror?: (e: unknown) => void } = $props();

  let now = $state(Date.now());
  let copied = $state("");
  let copyErr = $state("");
  let notice = $state("");
  let noticeTimer: ReturnType<typeof setTimeout> | undefined;
  let confirmingLock = $state(false);
  let lockBtn: HTMLButtonElement | undefined = $state();
  let cancelLockBtn: HTMLButtonElement | undefined = $state();
  let pendingEdits = $state<Record<string, { label: string; scope: "read" | "approve" }>>({});

  function flash(msg: string) {
    notice = msg;
    clearTimeout(noticeTimer);
    noticeTimer = setTimeout(() => {
      if (notice === msg) notice = "";
    }, 3000);
  }

  const s = $derived(remote.status);
  const isBusy = $derived(remote.isBusy);
  const effectivePort = $derived(s?.port || s?.prefs.port || DEFAULT_REMOTE_PORT);
  const tsUrl = $derived(preferredTailscaleUrl(s?.tailscale));
  const servePortMismatch = $derived(!!(s?.tailscale.serveOwned && s.tailscale.serveActive && s.tailscale.servePort && s.tailscale.servePort !== effectivePort));
  const pairUrl = $derived(s?.pairing ? pairingLink(tsUrl, s.pairing.code) : "");
  const qrState = $derived.by<{ code: ReturnType<typeof encodeQR> | null; px: number; err: string }>(() => {
    if (!pairUrl) return { code: null, px: 0, err: "" };
    try {
      const code = encodeQR(pairUrl);
      return { code, px: qrPixelSize(code.size, 148), err: "" };
    } catch {
      return { code: null, px: 0, err: "Link is too long for a QR code — use Copy link." };
    }
  });
  const pairLeftMs = $derived(s?.pairing ? Math.max(0, s.pairing.expiresAt - now) : 0);
  const pairExpired = $derived(!!s?.pairing && pairLeftMs === 0);
  const pairCountdown = $derived.by(() => {
    const secs = Math.ceil(pairLeftMs / 1000);
    return `${Math.floor(secs / 60)}:${String(secs % 60).padStart(2, "0")}`;
  });
  const stateLabel = $derived.by(() => {
    if (!s) return remote.loading ? "Checking…" : "Unavailable";
    if (s.locked) return "Locked";
    if (s.state === "error" || s.error) return "Couldn't start";
    if (s.running || s.state === "listening") return "Listening";
    return "Off";
  });
  const stateTone = $derived.by<"off" | "listening" | "locked" | "error">(() => {
    if (!s) return "off";
    if (s.locked) return "locked";
    if (s.state === "error" || s.error) return "error";
    if (s.running || s.state === "listening") return "listening";
    return "off";
  });

  // Sync editable draft entries for pending devices.
  $effect(() => {
    const list = s?.pending ?? [];
    let changed = false;
    const next: Record<string, { label: string; scope: "read" | "approve" }> = {};
    for (const p of list) {
      if (pendingEdits[p.id]) {
        next[p.id] = pendingEdits[p.id];
      } else {
        next[p.id] = { label: p.label || "Mobile device", scope: "read" };
        changed = true;
      }
    }
    if (Object.keys(pendingEdits).length !== Object.keys(next).length) changed = true;
    if (changed) pendingEdits = next;
  });

  // Load status and poll every 2s (chained setTimeout prevents overlapping slow requests).
  onMount(() => {
    let alive = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const poll = async () => {
      if (!alive) return;
      if (!remote.isBusy) await remote.load(true);
      if (alive) timer = setTimeout(poll, 2000);
    };
    remote.load(!!remote.status).finally(() => {
      if (alive) timer = setTimeout(poll, 2000);
    });
    return () => {
      alive = false;
      clearTimeout(timer);
      clearTimeout(noticeTimer);
    };
  });

  // Tick countdown clock every second when pairing is active.
  $effect(() => {
    if (!s?.pairing) return;
    now = Date.now();
    const id = setInterval(() => {
      now = Date.now();
    }, 1000);
    return () => clearInterval(id);
  });

  function onKeyCapture(e: KeyboardEvent) {
    if (confirmingLock && e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      cancelLockConfirm();
    }
  }

  function openLockConfirm() {
    confirmingLock = true;
    tick().then(() => cancelLockBtn?.focus());
  }

  function cancelLockConfirm() {
    confirmingLock = false;
    tick().then(() => lockBtn?.focus());
  }

  async function copy(kind: string, text: string) {
    copyErr = "";
    const ok = await copyTextFallback(text);
    if (ok) {
      copied = kind;
      setTimeout(() => {
        if (copied === kind) copied = "";
      }, 1800);
    } else {
      copyErr = "Couldn't copy to clipboard.";
      onerror?.(new Error("Couldn't copy to clipboard."));
      setTimeout(() => {
        if (copyErr === "Couldn't copy to clipboard.") copyErr = "";
      }, 3000);
    }
  }

  function approvePending(p: RemotePendingDevice) {
    const edit = pendingEdits[p.id] ?? { label: p.label || "Mobile device", scope: "read" as const };
    const label = edit.label.trim() || p.label || "Mobile device";
    remote.decidePair(p.id, true, label, edit.scope as RemoteScope).then(
      () => flash(`${label} approved.`),
      () => {},
    );
  }

  function denyPending(p: RemotePendingDevice) {
    remote.decidePair(p.id, false).then(
      () => flash("Pairing request denied."),
      () => {},
    );
  }

  function pendingLeftMs(p: RemotePendingDevice): number | null {
    if (!p.expiresAt) return null;
    return Math.max(0, p.expiresAt - now);
  }

  function formatLeft(ms: number): string {
    const secs = Math.ceil(ms / 1000);
    return `${Math.floor(secs / 60)}:${String(secs % 60).padStart(2, "0")}`;
  }
</script>

<svelte:window onkeydowncapture={onKeyCapture} />

<Sheet label="Remote control" wide={460} {onclose}>
  <div class="quick">
    {#if remote.error}
      <div class="banner madder" role="alert">
        <i aria-hidden="true" class="codicon codicon-error"></i>
        <span>{remote.error}</span>
        <button type="button" class="plain" disabled={isBusy} onclick={() => remote.load(false, true)}>Retry</button>
      </div>
    {/if}

    {#if notice}
      <div class="toast" role="status">
        <i aria-hidden="true" class="codicon codicon-check"></i>
        <span>{notice}</span>
      </div>
    {/if}

    {#if copyErr}
      <div class="banner warn-bar" role="alert">
        <i aria-hidden="true" class="codicon codicon-warning"></i>
        <span>{copyErr}</span>
      </div>
    {/if}

    {#if !s && remote.loading}
      <p class="muted" role="status"><i aria-hidden="true" class="codicon codicon-loading codicon-modifier-spin"></i> Checking remote status…</p>
    {:else if s}
      <div class="status-row">
        <span class="dot {stateTone}" aria-hidden="true"></span>
        <strong>{stateLabel}</strong>
        {#if tsUrl}
          <a class="ts-url" href={tsUrl} target="_blank" rel="noreferrer">{tsUrl}</a>
        {:else if stateLabel !== "Off"}
          <span class="muted">No Tailscale HTTPS URL yet</span>
        {/if}
      </div>

      {#if servePortMismatch}
        <div class="banner warn-bar" role="status">
          <i aria-hidden="true" class="codicon codicon-warning"></i>
          <span>Tailscale points to port {s.tailscale.servePort}, while weft is on port {effectivePort}. Update the route in Remote settings.</span>
        </div>
      {/if}

      {#if s.locked}
        <div class="banner madder" role="alert">
          <i aria-hidden="true" class="codicon codicon-lock"></i>
          <span>Remote access is locked. Open Remote settings to unlock.</span>
        </div>
      {:else if !s.enabled || !s.running}
        <p class="hint">Turn it on to follow your agents, answer them and give them work from your phone.</p>
      {/if}

      {#if s.pairing}
        {@const maxAtt = s.pairing.maxAttempts ?? MAX_PAIR_ATTEMPTS}
        <div class="pair-box">
          {#if qrState.code}
            <div class="qr-frame" role="img" aria-label="Pairing QR code">
              <svg
                width={qrState.px}
                height={qrState.px}
                viewBox="-4 -4 {qrState.code.size + 8} {qrState.code.size + 8}"
                shape-rendering="crispEdges"
                aria-hidden="true"
              >
                <rect x="-4" y="-4" width={qrState.code.size + 8} height={qrState.code.size + 8} fill="#ffffff" />
                <path d={qrState.code.svgPath} fill="#111111" />
              </svg>
            </div>
          {:else}
            <div class="qr-placeholder">
              <i aria-hidden="true" class="codicon codicon-qrcode"></i>
              <span>{qrState.err || "Turn on Tailscale HTTPS for a QR code."}</span>
            </div>
          {/if}

          <div class="pair-info">
            <div class="pair-meta">
              {#if pairExpired}
                <span class="mono warn-text" role="status">Expired</span>
              {:else}
                <span class="mono" class:warn-text={pairLeftMs < 60_000}>{pairCountdown}</span>
              {/if}
              <span class="sep">·</span>
              <span class:warn-text={s.pairing.failedAttempts > 0}>{s.pairing.failedAttempts}/{maxAtt} failed attempts</span>
            </div>
            <code class="pair-code"><span class="sr">Pairing code {s.pairing.code}</span><span aria-hidden="true">{formatPairCode(s.pairing.code, " ")}</span></code>
          </div>
          <div class="pair-actions">
            <button
              type="button"
              class="plain copy-btn"
              disabled={pairExpired || !pairUrl}
              title={pairExpired ? "Code expired — generate a new code" : pairUrl ? "Copy pairing link" : "Turn on Tailscale HTTPS in Remote settings first"}
              onclick={() => copy("link", pairUrl)}
            >
              <i aria-hidden="true" class="codicon codicon-{copied === 'link' ? 'check' : 'link'}"></i>{copied === "link" ? "Copied" : "Copy link"}
            </button>
            <button
              type="button"
              class="plain copy-btn"
              disabled={pairExpired}
              title={pairExpired ? "Code expired — generate a new code" : "Copy pairing code"}
              onclick={() => copy("code", s.pairing?.code ?? "")}
            >
              <i aria-hidden="true" class="codicon codicon-{copied === 'code' ? 'check' : 'copy'}"></i>{copied === "code" ? "Copied" : "Copy code"}
            </button>
            {#if pairExpired}
              <button type="button" class="go" disabled={isBusy} onclick={() => remote.startPair().catch(() => {})}>New code</button>
            {/if}
            <button type="button" class="plain pair-cancel" disabled={isBusy} onclick={() => remote.cancelPair().catch(() => {})}>Cancel</button>
          </div>
        </div>
      {:else if !s.locked && s.enabled && s.running}
        <button type="button" class="go gen-btn" disabled={isBusy} onclick={() => remote.startPair().catch(() => {})}>
          <i aria-hidden="true" class="codicon codicon-qrcode"></i>Generate pairing code
        </button>
      {/if}

      {#each s.pending as p (p.id)}
        {@const edit = pendingEdits[p.id] ?? { label: p.label || "Mobile device", scope: "read" as const }}
        {@const leftMs = pendingLeftMs(p)}
        {@const reqExpired = leftMs === 0}
        <div class="pending" role="region" aria-label="Pending device {p.label || maskDeviceId(p)}">
          <div class="pending-head">
            <i aria-hidden="true" class="codicon codicon-warning"></i>
            <strong>Device waiting for approval</strong>
            {#if leftMs !== null}
              <span class="mono" class:warn-text={leftMs < 60_000}>{reqExpired ? "Expired" : formatLeft(leftMs)}</span>
            {/if}
            <span class="mono muted">{maskDeviceId(p)}</span>
          </div>
          <div class="pending-fields">
            <input
              type="text"
              aria-label="Device label"
              value={edit.label}
              maxlength="64"
              placeholder="iPhone"
              oninput={(e) => {
                pendingEdits = { ...pendingEdits, [p.id]: { ...edit, label: e.currentTarget.value } };
              }}
            />
            <Pick
              floating
              end
              label="Access for {edit.label.trim() || maskDeviceId(p)}: {SCOPE_LABELS[edit.scope]}"
              menu="Access"
              disabled={isBusy}
              onclosed={() => {}}
              groups={[{
                value: edit.scope,
                items: [
                  { value: "read", name: SCOPE_LABELS.read },
                  { value: "approve", name: SCOPE_LABELS.approve },
                ],
                take: (v) => {
                  pendingEdits = { ...pendingEdits, [p.id]: { ...edit, scope: v as "read" | "approve" } };
                },
              }]}
            ><span>{SCOPE_LABELS[edit.scope]}</span><i aria-hidden="true" class="codicon codicon-chevron-down"></i></Pick>
          </div>
          <div class="pending-foot">
            <span class="hint">Need full prompt access? Set it in Remote settings.</span>
            <div class="pending-btns">
              <button type="button" class="plain" disabled={isBusy} onclick={() => denyPending(p)}>Deny</button>
              <button type="button" class="go" disabled={isBusy || reqExpired} onclick={() => approvePending(p)}>Trust</button>
            </div>
          </div>
        </div>
      {/each}
    {/if}

    <div class="foot">
      {#if confirmingLock && s}
        <div class="lock-confirm">
          <span>Lock remote access now?</span>
          <button type="button" class="plain" bind:this={cancelLockBtn} onclick={cancelLockConfirm}>Cancel</button>
          <button
            type="button"
            class="plain danger-solid"
            disabled={isBusy}
            onclick={() => {
              confirmingLock = false;
              remote.lock().then(
                () => {
                  flash("Remote access locked.");
                  tick().then(() => lockBtn?.focus());
                },
                () => tick().then(() => lockBtn?.focus()),
              );
            }}
          >Lock now</button>
        </div>
      {:else}
        {#if stateLabel !== "Off"}<button
          type="button"
          class="plain danger-btn"
          bind:this={lockBtn}
          disabled={!s || isBusy || s.locked}
          onclick={openLockConfirm}
        >
          <i aria-hidden="true" class="codicon codicon-lock"></i>{s?.locked ? "Locked" : "Lock"}
        </button>{/if}
        <button type="button" class={stateLabel === "Off" ? "go" : "plain"} data-first onclick={onsettings}>{stateLabel === "Off" ? "Turn on in settings" : "Open Remote settings"}</button>
      {/if}
    </div>
  </div>
</Sheet>

<style>
  .quick { display: flex; flex-direction: column; gap: 12px; }
  .muted { color: var(--ink-3); }
  .hint { margin: 0; font-size: 12px; line-height: 17px; color: var(--ink-3); }
  .mono { font-family: var(--mono); }
  .sep { color: var(--off); }
  .warn-text { color: var(--weld); }

  .status-row { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 8px; padding: 8px 0; border-top: 1px solid var(--line); border-bottom: 1px solid var(--line); }
  .dot { flex: none; width: 8px; height: 8px; border-radius: 0; background: var(--off); }
  .dot.listening { background: var(--lichen); }
  .dot.locked, .dot.error { background: var(--madder); }
  .status-row strong { color: var(--ink-hi); font-weight: 600; }
  .ts-url { font: 12px/18px var(--mono); color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; overflow-wrap: anywhere; user-select: text; min-width: 0; }
  .ts-url:hover { text-decoration-color: var(--ink-hi); }

  .banner { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; padding: 8px 10px; border: 1px solid var(--madder); border-radius: 2px; background: var(--bad); color: var(--ink-hi); font-size: 12px; }
  .banner > span { flex: 1 1 180px; min-width: 0; overflow-wrap: anywhere; }
  .toast { display: flex; align-items: center; gap: 8px; padding: 6px 10px; border: 1px solid var(--lichen); border-radius: 2px; background: var(--added); color: var(--ink-hi); font-size: 12px; }
  .toast i { flex: none; font-size: 14px; color: var(--lichen); }
  .banner.warn-bar { border-color: var(--weld); background: var(--warn); }
  .banner i { flex: none; font-size: 16px; color: var(--madder); }
  .banner.warn-bar i { color: var(--weld); }

  .pair-box { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 12px; padding: 12px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--well); align-items: center; }
  .qr-frame { display: flex; align-items: center; justify-content: center; border: 1px solid var(--line-2); border-radius: 0; background: #ffffff; overflow: hidden; }
  .qr-frame svg { display: block; }
  .qr-placeholder { display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 6px; width: 148px; min-height: 148px; padding: 12px; border: 1px solid var(--line); border-radius: 0; background: var(--raised); color: var(--ink-3); font-size: 11px; line-height: 15px; text-align: center; }
  .qr-placeholder i { font-size: 16px; color: var(--ink-2); }

  .pair-info { display: flex; flex-direction: column; gap: 8px; min-width: 0; }
  .pair-meta { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 6px; font-size: 12px; color: var(--ink-3); }
  .pair-code { font: 600 22px/28px var(--mono); letter-spacing: 0.1em; color: var(--ink-hi); user-select: text; }
  .pair-actions { grid-column: 1 / -1; display: flex; flex-wrap: nowrap; align-items: center; gap: 6px; padding-top: 10px; border-top: 1px solid var(--line); }
  .pair-cancel { margin-left: auto; }
  .copy-btn { min-width: 92px; }
  .gen-btn { align-self: flex-start; }

  .pending { display: flex; flex-direction: column; gap: 8px; padding: 10px 12px; border: 1px solid var(--weld); border-radius: 2px; background: var(--warn); }
  .pending-head { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 8px; color: var(--ink-hi); font-size: 12px; }
  .pending-head i { font-size: 16px; color: var(--weld); }
  .pending-head .mono { margin-left: auto; }
  .pending-fields { display: grid; grid-template-columns: minmax(0, 1fr) minmax(120px, max-content); gap: 8px; }
  .pending-foot { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; }
  .pending-btns { display: flex; gap: 6px; }

  input { min-height: 28px; height: auto; padding: 3px 8px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: inherit; user-select: text; min-width: 0; }

  .plain { display: inline-flex; align-items: center; justify-content: center; flex: none; gap: 6px; min-height: 28px; padding: 3px 10px; border: 1px solid var(--edge); border-radius: 2px; color: var(--ink); white-space: normal; text-align: left; }
  .plain:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); color: var(--ink-hi); }
  .plain:disabled { border-color: var(--edge-off); color: var(--off); cursor: default; }
  .plain i { font-size: 14px; }
  .go { display: inline-flex; align-items: center; justify-content: center; flex: none; gap: 6px; min-height: 28px; padding: 3px 13px; border: 0; border-radius: 2px; background: var(--blue); color: var(--on); font-weight: 600; }
  .go:hover:enabled { background: var(--blue-hover); }
  .go:disabled { opacity: 1; background: var(--over); color: var(--off); cursor: default; }
  .go:focus-visible { outline: 2px solid var(--focus); outline-offset: 2px; }
  .go i { font-size: 14px; }
  .danger-btn { border-color: var(--madder); color: var(--madder); }
  .danger-btn:hover:enabled { background: var(--bad); border-color: var(--madder); color: var(--ink-hi); }
  .danger-solid { border-color: var(--madder); background: var(--madder); color: var(--panel); font-weight: 600; }
  .danger-solid:hover:enabled { background: var(--madder); border-color: var(--ink-hi); color: var(--panel); }
  .danger-solid:focus-visible { outline: 2px solid var(--focus); outline-offset: 2px; }

  .foot { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; padding-top: 10px; border-top: 1px solid var(--line); }
  .lock-confirm { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; width: 100%; justify-content: flex-end; }
  .lock-confirm span { margin-right: auto; font-size: 12px; color: var(--ink-hi); }

  @media (max-width: 460px) {
    .pair-box { grid-template-columns: 1fr; justify-items: start; }
    .pending-fields { grid-template-columns: 1fr; }
  }
</style>
