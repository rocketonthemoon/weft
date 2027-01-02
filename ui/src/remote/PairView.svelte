<script lang="ts">
  // Pair / Waiting / Locked screens for weft remote.
  import type { ConnState } from "./api.ts";

  let {
    mode,
    conn,
    pairingOpen,
    expiresAt,
    error,
    busy,
    initialCode = "",
    onpair,
    oncancel,
    onretry,
  }: {
    mode: "pair" | "waiting" | "locked" | "away";
    conn: ConnState;
    pairingOpen: boolean;
    expiresAt: number;
    error: string;
    busy: boolean;
    initialCode?: string;
    onpair: (code: string, label: string) => void;
    oncancel: () => void;
    onretry: () => void;
  } = $props();

  let codeInput = $state("");
  let labelInput = $state("");
  let labelEl = $state<HTMLInputElement>();
  let codeEl = $state<HTMLInputElement>();
  // A wrong code is typed again: the field was off while it was checked, and lost the focus.
  $effect(() => { if (error && !busy && mode === "pair") codeEl?.focus(); });
  let prefilledFromLink = $state(false);
  let didCheckUrl = false;
  let now = $state(Date.now());

  // Crockford base32 normalization: map I/L -> 1, O -> 0, strip U and non-alphanumeric chars.
  function sanitizeCrockford(raw: string): string {
    return raw
      .toUpperCase()
      .replace(/[IL]/g, "1")
      .replace(/O/g, "0")
      .replace(/[^0-9A-HJ-KM-NP-TV-Z]/g, "")
      .slice(0, 8);
  }

  function formatCode(clean: string): string {
    return clean.length > 4 ? `${clean.slice(0, 4)}-${clean.slice(4)}` : clean;
  }

  function extractLinkCode(): string {
    const hashParams = new URLSearchParams(
      location.hash.startsWith("#") ? location.hash.slice(1) : location.hash,
    );
    const hashCode = hashParams.get("code");
    if (hashCode !== null) return hashCode;
    const searchParams = new URLSearchParams(location.search);
    return searchParams.get("code") ?? "";
  }

  // Apply initialCode stripped by App before any fetch, or read #code= / ?code= directly as fallback.
  $effect(() => {
    if (didCheckUrl) return;
    didCheckUrl = true;
    const fromProp = sanitizeCrockford(initialCode);
    if (fromProp) {
      codeInput = fromProp;
      prefilledFromLink = true;
      queueMicrotask(() => labelEl?.focus());
      return;
    }
    const raw = extractLinkCode();
    if (!raw && !location.hash.includes("code=") && !location.search.includes("code=")) return;
    try {
      window.history.replaceState(null, "", location.pathname);
    } catch {
      // ignore
    }
    const sanitized = sanitizeCrockford(raw);
    if (sanitized) {
      codeInput = sanitized;
      prefilledFromLink = true;
      queueMicrotask(() => labelEl?.focus());
    }
  });

  $effect(() => {
    if (mode !== "waiting") return;
    now = Date.now();
    const id = window.setInterval(() => {
      now = Date.now();
    }, 1000);
    return () => window.clearInterval(id);
  });

  const cleanCode = $derived(sanitizeCrockford(codeInput));
  const formattedCode = $derived(formatCode(cleanCode));
  const secondsLeft = $derived(expiresAt ? Math.max(0, Math.ceil((expiresAt - now) / 1000)) : 0);
  const timeLeft = $derived(
    secondsLeft > 0
      ? `${Math.floor(secondsLeft / 60)}:${String(secondsLeft % 60).padStart(2, "0")}`
      : "",
  );

  // Preserve caret position when editing mid-code (accounting for the automatic dash after char 4).
  function handleCodeInput(e: Event) {
    const el = e.currentTarget as HTMLInputElement;
    const rawVal = el.value;
    const rawCaret = el.selectionStart ?? rawVal.length;
    const cleanBeforeCaret = sanitizeCrockford(rawVal.slice(0, rawCaret)).length;
    const raw = sanitizeCrockford(rawVal);
    codeInput = raw;
    const shown = formatCode(raw);
    if (el.value !== shown) {
      el.value = shown;
      const nextCaret = cleanBeforeCaret > 4 ? cleanBeforeCaret + 1 : cleanBeforeCaret;
      try {
        el.setSelectionRange(nextCaret, nextCaret);
      } catch {
        // ignore
      }
    }
  }

  function submit(e: SubmitEvent) {
    e.preventDefault();
    if (cleanCode.length !== 8 || busy) return;
    prefilledFromLink = false;
    onpair(cleanCode, labelInput.trim());
  }

  const connLabel = $derived(conn === "live" ? "Ready" : conn === "reconnecting" ? "Connecting" : "Offline");
</script>

<div class="pair-shell">
  <header class="brand-bar">
    <div class="brand">
      <img class="mark" src="./remote-icon.svg" width="22" height="22" alt="" />
      <span>weft remote</span>
    </div>
    <span class="conn-pill {conn}" role="status" aria-label="Connection: {connLabel}">
      <span class="dot" aria-hidden="true"></span>
      <span>{connLabel}</span>
    </span>
  </header>

  <main class="pair-main">
    {#if mode === "away"}
      <section class="panel locked-panel" role="status">
        <div class="locked-head">
          <i aria-hidden="true" class="codicon codicon-warning"></i>
          <h1>Can’t reach your computer</h1>
        </div>
        <p class="lead">This device is still paired. It connects by itself as soon as your computer is there.</p>
        <p class="sub">Check that your computer is on, weft is open, and both are connected to Tailscale.</p>
        <button class="btn" type="button" disabled={busy} onclick={onretry}>
          <i aria-hidden="true" class="codicon codicon-refresh"></i>
          <span>{busy ? "Trying…" : "Try again"}</span>
        </button>
      </section>
    {:else if mode === "locked"}
      <section class="panel locked-panel" role="alert">
        <div class="locked-head">
          <i aria-hidden="true" class="codicon codicon-lock"></i>
          <h1>Locked</h1>
        </div>
        <p class="lead">Remote access is locked. Unlock from weft on your computer.</p>
        <p class="sub">All paired sessions and pending approvals are paused until unlocked on your computer.</p>
        <button class="btn" type="button" disabled={busy} onclick={onretry}>
          <i aria-hidden="true" class="codicon codicon-refresh"></i>
          <span>Check status</span>
        </button>
      </section>
    {:else if mode === "waiting"}
      <section class="panel waiting-panel">
        <div class="waiting-head">
          <i aria-hidden="true" class="codicon codicon-loading codicon-modifier-spin"></i>
          <h1 aria-live="polite">Waiting for approval</h1>
        </div>
        <p class="lead">Confirm on your computer in <strong>Settings › Remote</strong>.</p>
        <div class="meta-row">
          <span>Approval window</span>
          <span class="mono">{timeLeft || "Expiring…"}</span>
        </div>
        {#if error}
          <div class="err-box" role="alert">
            <i aria-hidden="true" class="codicon codicon-error"></i>
            <span>{error}</span>
            <button class="retry-inline" type="button" onclick={onretry}>Retry</button>
          </div>
        {:else if !timeLeft && expiresAt}
          <div class="note-box" role="status">
            <i aria-hidden="true" class="codicon codicon-info"></i>
            <span>Checking status… if this stalls, tap Retry or Cancel.</span>
            <button class="retry-inline" type="button" onclick={onretry}>Retry</button>
          </div>
        {/if}
        <div class="actions">
          <button class="btn" type="button" onclick={oncancel}>Cancel</button>
        </div>
      </section>
    {:else}
      <section class="panel">
        <h1>Pair this device</h1>
        <p class="lead">Open <strong>Settings › Remote</strong> in weft on your computer and enter the 8-character pairing code.</p>

        {#if prefilledFromLink}
          <div class="note-box link-note" role="status">
            <i aria-hidden="true" class="codicon codicon-info"></i>
            <span>Code filled from link — tap Pair to request approval on your computer.</span>
          </div>
        {/if}

        {#if conn === "offline"}
          <div class="err-box" role="alert">
            <i aria-hidden="true" class="codicon codicon-warning"></i>
            <span>Cannot reach your computer right now. Check your network or Tailscale connection.</span>
            <button class="retry-inline" type="button" onclick={onretry}>Retry</button>
          </div>
        {:else if !pairingOpen && !error}
          <div class="note-box">
            <i aria-hidden="true" class="codicon codicon-info"></i>
            <span>Pairing is currently closed on your computer. Start pairing in Settings › Remote first.</span>
          </div>
        {/if}

        <form onsubmit={submit} autocomplete="off" novalidate>
          <div class="field">
            <label for="pair-code">Pairing code</label>
            <input
              id="pair-code"
              bind:this={codeEl}
              class="text-input code-input mono"
              type="text"
              inputmode="text"
              autocomplete="one-time-code"
              autocapitalize="characters"
              autocorrect="off"
              spellcheck="false"
              placeholder="XXXX-XXXX"
              value={formattedCode}
              oninput={handleCodeInput}
              disabled={busy}
              aria-describedby="pair-code-hint"
            />
            <span id="pair-code-hint" class="hint">Spaces and dashes are ignored automatically.</span>
          </div>

          <div class="field">
            <label for="pair-label">Device label <span class="opt">(optional)</span></label>
            <input
              id="pair-label"
              bind:this={labelEl}
              class="text-input"
              type="text"
              maxlength="48"
              placeholder="iPhone"
              bind:value={labelInput}
              disabled={busy}
            />
          </div>

          {#if error}
            <div class="err-box" role="alert">
              <i aria-hidden="true" class="codicon codicon-error"></i>
              <span>{error}</span>
            </div>
          {/if}

          <button class="btn btn-primary submit" type="submit" disabled={cleanCode.length !== 8 || busy}>
            {#if busy}
              <i aria-hidden="true" class="codicon codicon-loading codicon-modifier-spin"></i>
              <span>Pairing…</span>
            {:else}
              <span>Pair</span>
            {/if}
          </button>
        </form>
      </section>
    {/if}
  </main>
</div>

<style>
  .pair-shell {
    display: flex;
    flex-direction: column;
    height: var(--app-h, 100dvh);
    background: var(--bg);
    padding-top: var(--safe-t);
    padding-right: var(--safe-r);
    padding-bottom: var(--safe-b);
    padding-left: var(--safe-l);
  }

  .brand-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    min-height: 52px;
    padding: 0 16px;
    background: var(--panel);
    border-bottom: 1px solid var(--line);
    flex: none;
  }

  .brand {
    display: flex;
    align-items: center;
    gap: 10px;
    font-size: 15px;
    font-weight: 600;
    color: var(--ink-hi);
    letter-spacing: -0.01em;
  }

  .mark {
    display: block;
    flex: none;
    border-radius: 2px;
  }

  .conn-pill {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    color: var(--ink-3);
    white-space: nowrap;
  }

  .conn-pill .dot {
    width: 7px;
    height: 7px;
    border-radius: 0;
    background: var(--off);
  }

  .conn-pill.live .dot {
    background: var(--lichen);
  }

  .conn-pill.reconnecting .dot {
    background: var(--weld);
  }

  .conn-pill.offline .dot {
    background: var(--madder);
  }

  .pair-main {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    padding: 20px 16px;
    overflow-y: auto;
    -webkit-overflow-scrolling: touch;
  }

  .panel {
    width: 100%;
    max-width: 400px;
    margin: auto 0;
    padding: 22px 18px 20px;
    background: var(--panel);
    border: 1px solid var(--line-2);
    border-radius: 0;
  }

  @media (max-height: 500px) {
    .pair-main {
      padding: 10px 14px;
    }

    .panel {
      margin: 0 auto;
      padding: 14px 16px;
    }

    .lead {
      margin: 4px 0 10px;
    }

    form {
      gap: 10px;
    }

    .code-input {
      min-height: 44px;
    }
  }

  .locked-panel {
    border-color: var(--madder);
    padding-top: 26px;
    background: var(--madder-bar), var(--panel);
  }

  .waiting-panel {
    padding-top: 26px;
    background: var(--weld-bar), var(--panel);
  }

  .locked-head,
  .waiting-head {
    display: flex;
    align-items: center;
    gap: 10px;
    margin-bottom: 10px;
  }

  .locked-head i {
    color: var(--madder);
    font-size: 16px;
  }

  .waiting-head i {
    color: var(--weld);
    font-size: 16px;
  }

  h1 {
    margin: 0;
    font-size: 18px;
    line-height: 24px;
    font-weight: 600;
    color: var(--ink-hi);
  }

  .locked-head h1 {
    color: var(--madder);
  }

  .lead {
    margin: 8px 0 16px;
    color: var(--ink-2);
    font-size: 14px;
    line-height: 21px;
  }

  .lead strong {
    color: var(--ink-hi);
    font-weight: 600;
  }

  .sub {
    margin: 0 0 18px;
    color: var(--ink-3);
    font-size: 13px;
    line-height: 19px;
  }

  form {
    display: flex;
    flex-direction: column;
    gap: 14px;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  label {
    font-size: 13px;
    font-weight: 500;
    color: var(--ink-hi);
  }

  .opt {
    color: var(--ink-3);
    font-weight: 400;
  }

  .code-input {
    min-height: 52px;
    font-size: 20px;
    letter-spacing: 0.14em;
    text-align: center;
    text-transform: uppercase;
  }

  .hint {
    font-size: 12px;
    color: var(--ink-3);
  }

  .err-box,
  .note-box {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 10px 12px;
    margin-bottom: 12px;
    border-radius: 2px;
    font-size: 13px;
    line-height: 18px;
  }

  form .err-box {
    margin-bottom: 0;
  }

  .err-box {
    background: var(--bad);
    border: 1px solid var(--madder);
    color: var(--ink-hi);
  }

  .err-box i {
    color: var(--madder);
    margin-top: 1px;
    flex: none;
  }

  .err-box > span,
  .note-box > span {
    flex: 1;
    min-width: 0;
  }

  .retry-inline {
    flex: none;
    min-height: 44px;
    padding: 0 8px;
    color: var(--ink-hi);
    font-weight: 600;
    text-decoration: underline;
    text-underline-offset: 2px;
  }

  .note-box {
    background: var(--raised);
    border: 1px solid var(--line-2);
    color: var(--ink-2);
  }

  .note-box i {
    color: var(--ink-3);
    margin-top: 1px;
    flex: none;
  }

  .meta-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 10px 12px;
    margin-bottom: 16px;
    background: var(--well);
    border: 1px solid var(--line);
    color: var(--ink-2);
    font-size: 13px;
  }

  .meta-row .mono {
    color: var(--ink-hi);
  }

  .actions {
    display: flex;
    justify-content: flex-end;
  }

  .submit {
    width: 100%;
    min-height: 46px;
    margin-top: 2px;
  }
</style>
