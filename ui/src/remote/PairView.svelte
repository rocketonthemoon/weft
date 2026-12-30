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
    onpair,
    oncancel,
    onretry,
  }: {
    mode: "pair" | "waiting" | "locked";
    conn: ConnState;
    pairingOpen: boolean;
    expiresAt: number;
    error: string;
    busy: boolean;
    onpair: (code: string, label: string) => void;
    oncancel: () => void;
    onretry: () => void;
  } = $props();

  let codeInput = $state("");
  let labelInput = $state("");
  let now = $state(Date.now());

  $effect(() => {
    if (mode !== "waiting") return;
    now = Date.now();
    const id = window.setInterval(() => {
      now = Date.now();
    }, 1000);
    return () => window.clearInterval(id);
  });

  const cleanCode = $derived(codeInput.replace(/[^0-9A-Za-z]/g, "").toUpperCase().slice(0, 8));
  const formattedCode = $derived(
    cleanCode.length > 4 ? `${cleanCode.slice(0, 4)}-${cleanCode.slice(4)}` : cleanCode,
  );
  const secondsLeft = $derived(expiresAt ? Math.max(0, Math.ceil((expiresAt - now) / 1000)) : 0);
  const timeLeft = $derived(
    secondsLeft > 0
      ? `${Math.floor(secondsLeft / 60)}:${String(secondsLeft % 60).padStart(2, "0")}`
      : "",
  );

  function handleCodeInput(e: Event) {
    const el = e.currentTarget as HTMLInputElement;
    const raw = el.value.replace(/[^0-9A-Za-z]/g, "").toUpperCase().slice(0, 8);
    codeInput = raw;
    const shown = raw.length > 4 ? `${raw.slice(0, 4)}-${raw.slice(4)}` : raw;
    if (el.value !== shown) el.value = shown;
  }

  function submit(e: SubmitEvent) {
    e.preventDefault();
    if (cleanCode.length !== 8 || busy) return;
    onpair(cleanCode, labelInput.trim());
  }

  const connLabel = $derived(conn === "live" ? "Ready" : conn === "reconnecting" ? "Connecting" : "Offline");
</script>

<div class="pair-shell">
  <header class="brand-bar">
    <div class="brand">
      <svg class="mark" viewBox="0 0 24 24" width="22" height="22" fill="none" aria-hidden="true">
        <rect x="0.75" y="0.75" width="22.5" height="22.5" fill="var(--bg)" stroke="var(--line-2)" stroke-width="1.25" />
        <path d="M8 5v4.5M8 12.5V19M12 5v14M16 5v4.5M16 14.5V19" stroke="var(--off)" stroke-width="1.25" />
        <path d="M5 8h14" stroke="var(--ink-hi)" stroke-width="1.25" />
        <path d="M5 12h5.2M13.8 12H19" stroke="var(--orchil)" stroke-width="1.25" />
        <path d="M5 16h14" stroke="var(--ink-hi)" stroke-width="1.25" />
      </svg>
      <span>weft remote</span>
    </div>
    <span class="conn-pill {conn}">
      <span class="dot" aria-hidden="true"></span>
      <span>{connLabel}</span>
    </span>
  </header>

  <main class="pair-main">
    {#if mode === "locked"}
      <section class="panel locked-panel" role="alert">
        <div class="locked-head">
          <i aria-hidden="true" class="codicon codicon-lock"></i>
          <h1>Locked</h1>
        </div>
        <p class="lead">Remote access is locked. Unlock from Weft on your Mac.</p>
        <p class="sub">All paired sessions and pending approvals are paused until unlocked on the desktop.</p>
        <button class="btn" type="button" onclick={onretry}>
          <i aria-hidden="true" class="codicon codicon-refresh"></i>
          <span>Check status</span>
        </button>
      </section>
    {:else if mode === "waiting"}
      <section class="panel waiting-panel" aria-live="polite">
        <div class="waiting-head">
          <i aria-hidden="true" class="codicon codicon-loading codicon-modifier-spin"></i>
          <h1>Waiting for approval</h1>
        </div>
        <p class="lead">Confirm on your Mac in <strong>Settings → Remote</strong>.</p>
        <div class="meta-row">
          <span>Approval window</span>
          <span class="mono">{timeLeft || "Expiring…"}</span>
        </div>
        {#if error}
          <div class="err-box" role="alert">
            <i aria-hidden="true" class="codicon codicon-error"></i>
            <span>{error}</span>
          </div>
        {/if}
        <div class="actions">
          <button class="btn" type="button" onclick={oncancel}>Cancel</button>
        </div>
      </section>
    {:else}
      <section class="panel">
        <h1>Pair this device</h1>
        <p class="lead">Open <strong>Settings → Remote</strong> in Weft on your Mac and enter the 8-character pairing code.</p>

        {#if conn === "offline"}
          <div class="err-box" role="alert">
            <i aria-hidden="true" class="codicon codicon-warning"></i>
            <span>Cannot reach your Mac right now. Check your network or Tailscale connection.</span>
          </div>
        {:else if !pairingOpen}
          <div class="note-box">
            <i aria-hidden="true" class="codicon codicon-info"></i>
            <span>Pairing is currently closed on your Mac. Start pairing in Settings → Remote first.</span>
          </div>
        {/if}

        <form onsubmit={submit} autocomplete="off" novalidate>
          <div class="field">
            <label for="pair-code">Pairing code</label>
            <input
              id="pair-code"
              class="text-input code-input mono"
              type="text"
              inputmode="text"
              autocapitalize="characters"
              autocorrect="off"
              spellcheck="false"
              maxlength="9"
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
    height: 100dvh;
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
    border-radius: 1px;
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
    justify-content: center;
    align-items: center;
    padding: 20px 16px;
    overflow-y: auto;
  }

  .panel {
    width: 100%;
    max-width: 400px;
    padding: 22px 18px 20px;
    background: var(--panel);
    border: 1px solid var(--line-2);
    border-radius: 0;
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
    font-size: 18px;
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
