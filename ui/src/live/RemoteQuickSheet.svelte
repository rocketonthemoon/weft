<script lang="ts">
  import { onMount } from "svelte";
  import Sheet from "./Sheet.svelte";
  import { encodeQR } from "./qr.ts";
  import {
    MAX_PAIR_ATTEMPTS,
    SCOPE_LABELS,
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
  let confirmingLock = $state(false);
  let pendingEdits = $state<Record<string, { label: string; scope: "read" | "approve" }>>({});

  const s = $derived(remote.status);
  const isBusy = $derived(!!remote.busy);
  const tsUrl = $derived(preferredTailscaleUrl(s?.tailscale));
  const pairUrl = $derived(s?.pairing ? pairingLink(tsUrl, s.pairing.code) : "");
  const qr = $derived.by(() => {
    if (!pairUrl) return null;
    try {
      return encodeQR(pairUrl);
    } catch {
      return null;
    }
  });
  const pairLeftMs = $derived(s?.pairing ? Math.max(0, s.pairing.expiresAt - now) : 0);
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

  // Load status and poll every 2s while the quick sheet is open.
  onMount(() => {
    remote.load(!!remote.status);
    let alive = true;
    const timer = setInterval(() => {
      if (alive && !remote.busy) remote.load(true);
    }, 2000);
    return () => {
      alive = false;
      clearInterval(timer);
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

  async function copy(kind: string, text: string) {
    try {
      await navigator.clipboard.writeText(text);
      copied = kind;
      setTimeout(() => {
        if (copied === kind) copied = "";
      }, 1800);
    } catch (e) {
      onerror?.(e);
    }
  }

  function approvePending(p: RemotePendingDevice) {
    const edit = pendingEdits[p.id] ?? { label: p.label || "Mobile device", scope: "read" as const };
    const label = edit.label.trim() || p.label || "Mobile device";
    remote.decidePair(p.id, true, label, edit.scope as RemoteScope).catch(() => {});
  }
</script>

<Sheet label="Remote control" wide={440} {onclose}>
  <div class="quick">
    {#if remote.error}
      <div class="banner madder" role="alert">
        <i aria-hidden="true" class="codicon codicon-error"></i>
        <span>{remote.error}</span>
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
        {:else}
          <span class="muted">No Tailscale HTTPS URL yet</span>
        {/if}
      </div>

      {#if s.locked}
        <div class="banner madder" role="alert">
          <i aria-hidden="true" class="codicon codicon-lock"></i>
          <span>Remote access is locked. Open Remote settings to unlock.</span>
        </div>
      {:else if !s.enabled || !s.running}
        <p class="hint">Remote access is off right now. Turn it on in Remote settings to pair your phone.</p>
      {/if}

      {#if s.pairing}
        {@const maxAtt = s.pairing.maxAttempts ?? MAX_PAIR_ATTEMPTS}
        <div class="pair-box">
          {#if qr}
            <div class="qr-frame" aria-label="Pairing QR code">
              <svg
                width="136"
                height="136"
                viewBox="-4 -4 {qr.size + 8} {qr.size + 8}"
                shape-rendering="crispEdges"
                aria-hidden="true"
              >
                <rect x="-4" y="-4" width={qr.size + 8} height={qr.size + 8} fill="#ffffff" />
                <path d={qr.svgPath} fill="#111111" />
              </svg>
            </div>
          {:else}
            <div class="qr-placeholder">
              <i aria-hidden="true" class="codicon codicon-qrcode"></i>
              <span>Turn on Tailscale HTTPS for a QR code.</span>
            </div>
          {/if}

          <div class="pair-info">
            <div class="pair-meta">
              <span class="mono" class:warn-text={pairLeftMs < 60_000}>{pairLeftMs > 0 ? pairCountdown : "Expired"}</span>
              <span class="sep">·</span>
              <span class:warn-text={s.pairing.failedAttempts > 0}>{s.pairing.failedAttempts}/{maxAtt} fails</span>
            </div>
            <code class="pair-code"><span class="sr">Pairing code {s.pairing.code}</span><span aria-hidden="true">{formatPairCode(s.pairing.code, " ")}</span></code>
            <div class="pair-actions">
              <button
                type="button"
                class="plain"
                disabled={!pairUrl}
                title={pairUrl ? "Copy pairing link" : "Turn on Tailscale HTTPS in Remote settings first"}
                onclick={() => copy("link", pairUrl)}
              >
                <i aria-hidden="true" class="codicon codicon-{copied === 'link' ? 'check' : 'link'}"></i>{copied === "link" ? "Copied" : "Copy link"}
              </button>
              <button type="button" class="plain" onclick={() => copy("code", s.pairing?.code ?? "")}>
                <i aria-hidden="true" class="codicon codicon-{copied === 'code' ? 'check' : 'copy'}"></i>{copied === "code" ? "Copied" : "Copy code"}
              </button>
              <button type="button" class="plain" disabled={isBusy} onclick={() => remote.cancelPair().catch(() => {})}>Cancel</button>
            </div>
          </div>
        </div>
      {:else if !s.locked && s.enabled && s.running}
        <button type="button" class="go gen-btn" disabled={isBusy} onclick={() => remote.startPair().catch(() => {})}>
          <i aria-hidden="true" class="codicon codicon-qrcode"></i>Generate pairing code
        </button>
      {/if}

      {#each s.pending as p (p.id)}
        {@const edit = pendingEdits[p.id] ?? { label: p.label || "Mobile device", scope: "read" as const }}
        <div class="pending" role="region" aria-label="Pending device {p.label || maskDeviceId(p)}">
          <div class="pending-head">
            <i aria-hidden="true" class="codicon codicon-warning"></i>
            <strong>Device waiting for approval</strong>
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
            <span class="picker">
              <select
                aria-label="Access for {edit.label}"
                value={edit.scope}
                onchange={(e) => {
                  pendingEdits = { ...pendingEdits, [p.id]: { ...edit, scope: e.currentTarget.value as "read" | "approve" } };
                }}
              >
                <option value="read">{SCOPE_LABELS.read}</option>
                <option value="approve">{SCOPE_LABELS.approve}</option>
              </select>
              <i aria-hidden="true" class="codicon codicon-chevron-down"></i>
            </span>
          </div>
          <div class="pending-foot">
            <span class="hint">Need full prompt access? Set it in Remote settings.</span>
            <div class="pending-btns">
              <button type="button" class="plain" disabled={isBusy} onclick={() => remote.decidePair(p.id, false).catch(() => {})}>Deny</button>
              <button type="button" class="go" disabled={isBusy} onclick={() => approvePending(p)}>Trust</button>
            </div>
          </div>
        </div>
      {/each}

      <div class="foot">
        {#if confirmingLock}
          <div class="lock-confirm">
            <span>Lock remote access now?</span>
            <button type="button" class="plain" onclick={() => (confirmingLock = false)}>Cancel</button>
            <button
              type="button"
              class="plain danger-solid"
              disabled={isBusy}
              onclick={() => {
                confirmingLock = false;
                remote.lock().catch(() => {});
              }}
            >Lock now</button>
          </div>
        {:else}
          <button
            type="button"
            class="plain danger-btn"
            disabled={isBusy || s.locked}
            onclick={() => (confirmingLock = true)}
          >
            <i aria-hidden="true" class="codicon codicon-lock"></i>{s.locked ? "Locked" : "Lock"}
          </button>
        {/if}
        {#if !confirmingLock}
          <button type="button" class="plain" data-first onclick={onsettings}>Open Remote settings</button>
        {/if}
      </div>
    {/if}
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

  .banner { display: flex; align-items: center; gap: 8px; padding: 8px 10px; border: 1px solid var(--madder); border-radius: 2px; background: var(--bad); color: var(--ink-hi); font-size: 12px; }
  .banner i { flex: none; font-size: 16px; color: var(--madder); }

  .pair-box { display: grid; grid-template-columns: 138px minmax(0, 1fr); gap: 12px; padding: 12px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--well); align-items: center; }
  .qr-frame { width: 138px; height: 138px; border: 1px solid var(--line-2); border-radius: 0; background: #ffffff; overflow: hidden; }
  .qr-frame svg { display: block; width: 136px; height: 136px; }
  .qr-placeholder { display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 6px; width: 138px; height: 138px; padding: 12px; border: 1px solid var(--line); border-radius: 0; background: var(--raised); color: var(--ink-3); font-size: 11px; line-height: 15px; text-align: center; }
  .qr-placeholder i { font-size: 16px; color: var(--ink-2); }

  .pair-info { display: flex; flex-direction: column; gap: 8px; min-width: 0; }
  .pair-meta { display: flex; align-items: center; gap: 6px; font-size: 12px; color: var(--ink-3); }
  .pair-code { font: 600 22px/28px var(--mono); letter-spacing: 0.1em; color: var(--ink-hi); user-select: text; }
  .pair-actions { display: flex; flex-wrap: wrap; gap: 6px; }
  .gen-btn { align-self: flex-start; }

  .pending { display: flex; flex-direction: column; gap: 8px; padding: 10px 12px; border: 1px solid var(--weld); border-radius: 2px; background: var(--warn); }
  .pending-head { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 8px; color: var(--ink-hi); font-size: 12px; }
  .pending-head i { font-size: 16px; color: var(--weld); }
  .pending-head .mono { margin-left: auto; }
  .pending-fields { display: grid; grid-template-columns: minmax(0, 1fr) 120px; gap: 8px; }
  .pending-foot { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; }
  .pending-btns { display: flex; gap: 6px; }

  input, select { height: 28px; padding: 0 8px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: inherit; user-select: text; min-width: 0; }
  .picker { position: relative; display: flex; align-items: center; width: 100%; }
  .picker > .codicon-chevron-down { position: absolute; right: 7px; font-size: 13px; color: var(--ink-2); pointer-events: none; }
  .picker select { width: 100%; appearance: none; padding: 0 24px 0 8px; line-height: 26px; cursor: pointer; }

  .plain { display: inline-flex; align-items: center; justify-content: center; flex: none; gap: 6px; min-height: 28px; padding: 3px 10px; border: 1px solid var(--edge); border-radius: 2px; color: var(--ink); white-space: normal; text-align: left; }
  .plain:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); color: var(--ink-hi); }
  .plain:disabled { opacity: 0.5; cursor: default; }
  .plain i { font-size: 14px; }
  .go { display: inline-flex; align-items: center; justify-content: center; flex: none; gap: 6px; min-height: 28px; padding: 0 13px; border: 0; border-radius: 2px; background: var(--blue); color: var(--on); font-weight: 600; }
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
