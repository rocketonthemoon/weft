<script lang="ts">
  import { onMount, tick } from "svelte";
  import Pick from "./Pick.svelte";
  import Sheet from "./Sheet.svelte";
  import { encodeQR, qrPixelSize } from "./qr.ts";
  import {
    DEFAULT_MAX_DIFF_LINES,
    DEFAULT_REMOTE_PORT,
    MAX_PAIR_ATTEMPTS,
    SCOPE_LABELS,
    SCOPE_ORDER,
    copyTextFallback,
    formatPairCode,
    maskDeviceId,
    pairingLink,
    preferredTailscaleUrl,
    remote,
    tailscaleState,
    type RemoteDevice,
    type RemotePendingDevice,
    type RemoteScope,
  } from "./remote.svelte.ts";

  let { onerror }: { onerror?: (e: unknown) => void } = $props();

  type ConfirmAction =
    | { kind: "lock" }
    | { kind: "unlock" }
    | { kind: "revoke"; device: RemoteDevice }
    | { kind: "scope"; device: RemoteDevice; scope: RemoteScope; prev: RemoteScope }
    | { kind: "trust-prompt"; pending: RemotePendingDevice; label: string; scope: RemoteScope }
    | { kind: "redact-off" }
    | { kind: "screenshots-on" }
    | { kind: "clear-audit" }
    | { kind: "port-change"; port: number; httpsPort: number }
    | { kind: "ts-serve-on"; httpsPort: number }
    | { kind: "ts-serve-off" }
    | { kind: "ts-serve-update"; httpsPort: number };

  let confirm = $state<ConfirmAction | null>(null);
  let now = $state(Date.now());
  let copied = $state("");
  let notice = $state("");
  let copyErr = $state("");
  let portError = $state("");
  let diffError = $state("");
  let portDraft = $state(String(DEFAULT_REMOTE_PORT));
  let diffDraft = $state(String(DEFAULT_MAX_DIFF_LINES));
  let portDirty = $state(false);
  let diffDirty = $state(false);
  let pendingEdits = $state<Record<string, { label: string; scope: RemoteScope }>>({});
  let auditOpen = $state(false);
  let lockBannerEl: HTMLElement | undefined = $state();
  let devicesHeadingEl: HTMLElement | undefined = $state();

  const s = $derived(remote.status);
  const effectivePort = $derived(s?.port || s?.prefs.port || DEFAULT_REMOTE_PORT);
  const loopbackAddr = $derived(s?.addr || `127.0.0.1:${effectivePort}`);
  const serveCmd = $derived(s?.tailscale.serveCmd || `tailscale serve --bg --https=443 http://127.0.0.1:${effectivePort}`);
  const tailscaleUrl = $derived(preferredTailscaleUrl(s?.tailscale));
  const tsState = $derived(tailscaleState(s?.tailscale));
  const serveHttpsPort = $derived(s?.tailscale.serveHttpsPort || 443);
  const servePortMismatch = $derived(!!(s?.tailscale.serveActive && s.tailscale.servePort && s.tailscale.servePort !== effectivePort));
  const pairUrl = $derived(s?.pairing ? pairingLink(tailscaleUrl, s.pairing.code) : "");
  const qrState = $derived.by<{ code: ReturnType<typeof encodeQR> | null; px: number; err: string }>(() => {
    if (!pairUrl) return { code: null, px: 0, err: "" };
    try {
      const code = encodeQR(pairUrl);
      return { code, px: qrPixelSize(code.size, 148), err: "" };
    } catch {
      return { code: null, px: 0, err: "Link is too long for a QR code — use Copy link." };
    }
  });
  const auditEntries = $derived((s?.audit ?? []).slice(0, 20));
  const isBusy = $derived(remote.isBusy);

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

  const pairLeftMs = $derived(s?.pairing ? Math.max(0, s.pairing.expiresAt - now) : 0);
  const pairExpired = $derived(!!s?.pairing && pairLeftMs === 0);
  const pairCountdown = $derived.by(() => {
    const secs = Math.ceil(pairLeftMs / 1000);
    const m = Math.floor(secs / 60);
    const r = secs % 60;
    return `${m}:${String(r).padStart(2, "0")}`;
  });
  const pairDisplayCode = $derived(formatPairCode(s?.pairing?.code ?? "", " "));

  // Sync draft inputs from server state when user isn't actively editing them.
  $effect(() => {
    if (!s) return;
    if (!portDirty) portDraft = String(s.prefs.port || s.port || DEFAULT_REMOTE_PORT);
    if (!diffDirty) diffDraft = String(s.prefs.maxDiffLines || DEFAULT_MAX_DIFF_LINES);
  });

  // Ensure editable draft exists for each pending device and drop stale entries.
  $effect(() => {
    const list = s?.pending ?? [];
    let changed = false;
    const next: Record<string, { label: string; scope: RemoteScope }> = {};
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

  // Close stale trust-prompt confirm modal if pending device disappears.
  $effect(() => {
    const c = confirm;
    if (c?.kind === "trust-prompt" && !(s?.pending ?? []).some((p) => p.id === c.pending.id)) {
      confirm = null;
      flash("That pairing request is no longer waiting.");
    }
  });

  // Load status and poll while Remote settings are visible.
  onMount(() => {
    remote.load(!!remote.status);
    let alive = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const tickPoll = () => {
      const fast = !!(remote.status?.pairing || remote.status?.pending.length);
      timer = setTimeout(async () => {
        if (!alive) return;
        if (!remote.isBusy) await remote.load(true);
        if (alive) tickPoll();
      }, fast ? 2000 : 5000);
    };
    tickPoll();
    return () => {
      alive = false;
      if (timer) clearTimeout(timer);
    };
  });

  // Live 1s countdown clock when a pairing code or pending device is active.
  $effect(() => {
    if (!s?.pairing && !s?.pending.length) return;
    now = Date.now();
    const id = setInterval(() => {
      now = Date.now();
    }, 1000);
    return () => clearInterval(id);
  });

  function flash(msg: string) {
    notice = msg;
    const captured = msg;
    setTimeout(() => {
      if (notice === captured) notice = "";
    }, 2800);
  }

  async function copyText(id: string, text: string) {
    copyErr = "";
    const ok = await copyTextFallback(text);
    if (ok) {
      copied = id;
      setTimeout(() => {
        if (copied === id) copied = "";
      }, 1800);
    } else {
      copyErr = "Couldn't copy to clipboard.";
      onerror?.(new Error("Couldn't copy to clipboard."));
      setTimeout(() => {
        if (copyErr === "Couldn't copy to clipboard.") copyErr = "";
      }, 3000);
    }
  }

  function formatTime(ms: number) {
    if (!ms) return "Never";
    const diff = Date.now() - ms;
    if (diff >= 0 && diff < 60_000) return "Just now";
    if (diff >= 0 && diff < 3_600_000) return `${Math.floor(diff / 60_000)}m ago`;
    const d = new Date(ms);
    if (Number.isNaN(d.getTime())) return "—";
    return d.toLocaleString(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
  }

  function formatAuditTime(ms: number) {
    if (!ms) return "--:--:--";
    const d = new Date(ms);
    if (Number.isNaN(d.getTime())) return "--:--:--";
    return d.toLocaleString(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit" });
  }

  function pendingLeftMs(p: RemotePendingDevice): number | null {
    if (!p.expiresAt) return null;
    return Math.max(0, p.expiresAt - now);
  }

  function formatLeft(ms: number): string {
    const secs = Math.ceil(ms / 1000);
    return `${Math.floor(secs / 60)}:${String(secs % 60).padStart(2, "0")}`;
  }

  function resultTone(result: string): "ok" | "warn" | "bad" {
    const r = result.toLowerCase();
    if (r === "ok" || r === "allowed" || r === "approved" || r === "trusted" || r === "paired" || r === "unlocked" || r === "success") return "ok";
    if (r === "denied" || r === "blocked" || r === "error" || r === "failed" || r === "revoked" || r === "locked" || r === "rejected") return "bad";
    return "warn";
  }

  function parsePort(raw: string): number | null {
    const trimmed = raw.trim();
    if (!/^\d+$/.test(trimmed)) return null;
    const n = Number(trimmed);
    return Number.isInteger(n) && n >= 1024 && n <= 65535 ? n : null;
  }

  function parseMaxDiff(raw: string): number | null {
    const trimmed = raw.trim();
    if (!/^\d+$/.test(trimmed)) return null;
    const n = Number(trimmed);
    return Number.isInteger(n) && n >= 20 && n <= 400 ? n : null;
  }

  function onToggleEnabled(el: HTMLInputElement) {
    if (!s) return;
    const next = el.checked;
    if (s.locked) {
      el.checked = s.enabled;
      return;
    }
    // Always toggle using the saved port — never silently mutate portDraft as a side effect.
    remote.setEnabled(next).then(
      () => {
        flash(next ? "Remote access turned on." : "Remote access turned off.");
      },
      () => {
        el.checked = remote.status?.enabled ?? s.enabled;
      },
    );
  }

  function savePort(e?: Event) {
    e?.preventDefault();
    if (!s) return;
    const parsed = parsePort(portDraft);
    if (parsed === null) {
      portError = "Enter a port between 1024 and 65535.";
      return;
    }
    portError = "";
    if (parsed === (s.prefs.port || s.port)) {
      portDirty = false;
      return;
    }
    if (s.tailscale.serveOwned && s.tailscale.serveActive) {
      confirm = { kind: "port-change", port: parsed, httpsPort: serveHttpsPort };
      return;
    }
    remote.updatePrefs({ port: parsed }).then(
      () => {
        portDirty = false;
        flash(`Port saved (${parsed}).`);
      },
      () => {},
    );
  }

  function saveMaxDiff(e?: Event) {
    e?.preventDefault();
    if (!s) return;
    const parsed = parseMaxDiff(diffDraft);
    if (parsed === null) {
      diffError = "Enter a number between 20 and 400.";
      return;
    }
    diffError = "";
    if (parsed === s.prefs.maxDiffLines) {
      diffDirty = false;
      return;
    }
    remote.updatePrefs({ maxDiffLines: parsed }).then(
      () => {
        diffDirty = false;
        flash(`Diff limit saved (${parsed} lines).`);
      },
      () => {},
    );
  }

  function onToggleRedact(el: HTMLInputElement) {
    if (!s) return;
    if (!el.checked) {
      el.checked = true;
      confirm = { kind: "redact-off" };
      return;
    }
    remote.updatePrefs({ redactSecrets: true }).then(
      () => flash("Secret redaction turned on."),
      () => {
        el.checked = remote.status?.prefs.redactSecrets ?? s.prefs.redactSecrets;
      },
    );
  }

  function onToggleScreenshots(el: HTMLInputElement) {
    if (!s) return;
    if (el.checked) {
      el.checked = false;
      confirm = { kind: "screenshots-on" };
      return;
    }
    remote.updatePrefs({ allowScreenshots: false }).then(
      () => flash("Screenshots turned off."),
      () => {
        el.checked = remote.status?.prefs.allowScreenshots ?? s.prefs.allowScreenshots;
      },
    );
  }

  function onScopePick(device: RemoteDevice, next: RemoteScope) {
    if (next === device.scope) return;
    if (next === "prompt") {
      confirm = { kind: "scope", device, scope: next, prev: device.scope };
      return;
    }
    remote.setScope(device.id, next).then(
      () => flash(`${device.label} set to ${SCOPE_LABELS[next]}.`),
      () => {},
    );
  }

  function onTrustPending(p: RemotePendingDevice) {
    const edit = pendingEdits[p.id] ?? { label: p.label || "Mobile device", scope: "read" as RemoteScope };
    const label = edit.label.trim() || p.label || "Mobile device";
    if (edit.scope === "prompt") {
      confirm = { kind: "trust-prompt", pending: p, label, scope: "prompt" };
      return;
    }
    remote.decidePair(p.id, true, label, edit.scope).then(
      () => flash(`${label} approved.`),
      () => {},
    );
  }

  function onDenyPending(p: RemotePendingDevice) {
    remote.decidePair(p.id, false).then(
      () => flash("Pairing request denied."),
      () => {},
    );
  }

  const confirmMeta = $derived.by(() => {
    if (!confirm) return null;
    switch (confirm.kind) {
      case "lock":
        return {
          title: "Lock remote access?",
          body: "Stops remote access right away, cancels any pairing code, and blocks all paired devices until you unlock from weft on this computer.",
          command: "",
          action: "Lock now",
          danger: true,
        };
      case "unlock":
        return {
          title: "Unlock remote access?",
          body: "Clears the lock. If remote access is turned on, trusted paired devices can connect again.",
          command: "",
          action: "Unlock",
          danger: false,
        };
      case "revoke":
        return {
          title: `Revoke ${confirm.device.label}?`,
          body: `Signs out ${maskDeviceId(confirm.device)} right away. That device will need a new pairing code to connect again.`,
          command: "",
          action: "Revoke device",
          danger: true,
        };
      case "scope":
        return {
          title: `Grant full prompt access to ${confirm.device.label}?`,
          body: "This device will be able to start new agent threads and send prompts in your open project. Dangerous actions like Always Allow, git trust, settings, and typing into open terminals stay blocked.",
          command: "",
          action: "Grant full prompt",
          danger: false,
        };
      case "trust-prompt":
        return {
          title: `Approve ${confirm.label} with full prompt access?`,
          body: "This new device will be able to start new agent threads and send prompts right away. You can lower its access or revoke it at any time.",
          command: "",
          action: "Approve with full prompt",
          danger: false,
        };
      case "redact-off":
        return {
          title: "Turn off secret redaction?",
          body: "API keys, tokens, passwords, private keys, and sensitive files in diffs and messages will be sent as-is to paired devices.",
          command: "",
          action: "Turn off redaction",
          danger: true,
        };
      case "screenshots-on":
        return {
          title: "Allow remote screenshots?",
          body: "Paired devices will be able to request pictures of the open weft window. Turn this off if your app shows sensitive data.",
          command: "",
          action: "Allow screenshots",
          danger: false,
        };
      case "clear-audit":
        return {
          title: "Clear older activity entries?",
          body: "Removes entries older than the latest 20 from this list. The full log file on disk stays as it is.",
          command: "",
          action: "Clear older",
          danger: false,
        };
      case "port-change":
        return {
          title: `Change port to ${confirm.port}?`,
          body: "Tailscale is currently forwarding HTTPS traffic to the old port. Until you update the Tailscale route, your phone URL will stop reaching weft.",
          command: `tailscale serve --bg --https=${confirm.httpsPort} http://127.0.0.1:${confirm.port}`,
          action: "Save port",
          danger: false,
        };
      case "ts-serve-on":
        return {
          title: "Turn on Tailscale HTTPS?",
          body: "This shares weft privately on your Tailscale network only (never public internet sharing).",
          command: serveCmd,
          action: "Turn on HTTPS",
          danger: false,
        };
      case "ts-serve-update":
        return {
          title: "Update Tailscale HTTPS route?",
          body: "weft will update the HTTPS route it owns to point at the current port.",
          command: `tailscale serve --bg --https=${confirm.httpsPort} http://127.0.0.1:${effectivePort}`,
          action: "Update route",
          danger: false,
        };
      case "ts-serve-off":
        return {
          title: "Turn off Tailscale HTTPS?",
          body: "weft will turn off only the route it owns. Other Tailscale routes on this computer stay untouched.",
          command: s?.tailscale.unserveCmd || `tailscale serve --https=${serveHttpsPort} off`,
          action: "Turn off HTTPS",
          danger: false,
        };
    }
  });

  async function executeConfirm() {
    const c = confirm;
    confirm = null;
    if (!c) return;
    try {
      switch (c.kind) {
        case "lock":
          await remote.lock();
          flash("Remote access locked.");
          await tick();
          lockBannerEl?.focus();
          break;
        case "unlock":
          await remote.unlock();
          flash("Remote access unlocked.");
          break;
        case "revoke":
          await remote.revokeDevice(c.device.id);
          flash(`${c.device.label} revoked.`);
          await tick();
          devicesHeadingEl?.focus();
          break;
        case "scope":
          await remote.setScope(c.device.id, c.scope);
          flash(`${c.device.label} set to ${SCOPE_LABELS[c.scope]}.`);
          break;
        case "trust-prompt":
          await remote.decidePair(c.pending.id, true, c.label, c.scope);
          flash(`${c.label} approved with full prompt access.`);
          break;
        case "redact-off":
          await remote.updatePrefs({ redactSecrets: false });
          flash("Secret redaction turned off.");
          break;
        case "screenshots-on":
          await remote.updatePrefs({ allowScreenshots: true });
          flash("Screenshots allowed.");
          break;
        case "clear-audit":
          await remote.clearAudit(20);
          flash("Older activity entries cleared.");
          break;
        case "port-change":
          await remote.updatePrefs({ port: c.port });
          portDirty = false;
          flash(`Port saved (${c.port}). Update the Tailscale route below to match.`);
          break;
        case "ts-serve-on": {
          const res = await remote.setTailscaleServe(true, c.httpsPort);
          if (!res.tailscale.serveError) flash("Tailscale HTTPS turned on.");
          break;
        }
        case "ts-serve-update": {
          const res = await remote.setTailscaleServe(true, c.httpsPort);
          if (!res.tailscale.serveError) flash(`Tailscale route updated to port ${effectivePort}.`);
          break;
        }
        case "ts-serve-off": {
          const res = await remote.setTailscaleServe(false, serveHttpsPort);
          if (!res.tailscale.serveError) flash("Tailscale HTTPS turned off.");
          break;
        }
      }
    } catch {
      // Displayed via sticky remote.error bar.
    }
  }
</script>

<div class="remote">
  <h1>Remote</h1>
  <p class="lead">Check in and reply from your phone over Tailscale without opening any public ports. Remote access listens on this computer only.</p>

  {#if remote.error || notice || copyErr || remote.stale}
    <div class="sticky-bar">
      {#if remote.error}
        <div class="banner madder" role="alert">
          <i aria-hidden="true" class="codicon codicon-error"></i>
          <span>{remote.error}</span>
          <button type="button" class="plain" disabled={isBusy} onclick={() => remote.load(false, true)}>Retry</button>
          <button type="button" class="plain dismiss-btn" aria-label="Dismiss error" onclick={() => (remote.error = "")}>
            <i aria-hidden="true" class="codicon codicon-close"></i>
          </button>
        </div>
      {:else if remote.stale}
        <div class="banner warn-bar" role="status">
          <i aria-hidden="true" class="codicon codicon-warning"></i>
          <span>Status may be out of date — couldn't reach weft's core.</span>
          <button type="button" class="plain" disabled={isBusy} onclick={() => remote.load(false, true)}>Retry</button>
        </div>
      {/if}
      {#if copyErr}
        <div class="banner warn-bar" role="alert">
          <i aria-hidden="true" class="codicon codicon-warning"></i>
          <span>{copyErr}</span>
        </div>
      {/if}
      {#if notice}
        <div class="toast" role="status">
          <i aria-hidden="true" class="codicon codicon-check"></i>
          <span>{notice}</span>
        </div>
      {/if}
    </div>
  {/if}

  {#if !s && remote.loading}
    <p class="muted" role="status"><i aria-hidden="true" class="codicon codicon-loading codicon-modifier-spin"></i> Checking remote status…</p>
  {:else if s}
    <!-- 1. Status Header Strip -->
    <div class="status-strip">
      <div class="status-main">
        <span class="dot {stateTone}" aria-hidden="true"></span>
        <strong class="state-word">{stateLabel}</strong>
        <code class="addr">{loopbackAddr}</code>
        <span class="loopback-note">This computer only — no public ports.</span>
      </div>
      <div class="status-actions">
        <button type="button" class="plain" disabled={isBusy} onclick={() => remote.load(false, true)} aria-label="Refresh remote status">
          <i aria-hidden="true" class="codicon codicon-refresh"></i>Refresh
        </button>
      </div>
    </div>

    {#if s.locked}
      <div class="banner madder" role="alert" tabindex="-1" bind:this={lockBannerEl}>
        <i aria-hidden="true" class="codicon codicon-lock"></i>
        <div class="banner-body">
          <strong>Remote access is locked.</strong>
          <span>{s.lockReason || "All paired devices are blocked and pairing codes were canceled."}</span>
        </div>
        <button type="button" class="plain danger-btn" disabled={isBusy} onclick={() => (confirm = { kind: "unlock" })}>Unlock</button>
      </div>
    {:else if s.error}
      <div class="banner madder" role="alert">
        <i aria-hidden="true" class="codicon codicon-warning"></i>
        <div class="banner-body">
          <strong>Couldn't start</strong>
          <span>{s.error}</span>
        </div>
      </div>
    {/if}

    <div class="ts-row">
      <div class="ts-head">
        <div class="ts-title">
          <span
            class="dot {tsState === 'serving' ? 'listening' : tsState === 'not-installed' || tsState === 'stopped' ? 'off' : 'warn'}"
            aria-hidden="true"
          ></span>
          <strong>Tailscale</strong>
          <span class="muted">
            {#if tsState === "not-installed"}
              Not installed
            {:else if tsState === "stopped"}
              Signed out or stopped
            {:else if tsState === "certs-disabled"}
              HTTPS certs disabled
            {:else if tsState === "conflict"}
              Route conflict
            {:else if tsState === "serving"}
              Serving over HTTPS{s.tailscale.hostname ? ` (${s.tailscale.hostname})` : ""}
            {:else}
              Ready to enable{s.tailscale.hostname ? ` (${s.tailscale.hostname})` : ""}
            {/if}
          </span>
        </div>

        {#if s.tailscale.funnelEnabled}
          <div class="banner madder" role="alert">
            <i aria-hidden="true" class="codicon codicon-warning"></i>
            <div class="banner-body">
              <strong>Public internet sharing (Funnel) is turned on for this host.</strong>
              <span>Remote access is meant to stay private on your Tailscale network. Turn it off with <code>tailscale funnel --https={serveHttpsPort} off</code>.</span>
            </div>
          </div>
        {/if}

        {#if s.tailscale.serveError}
          <div class="banner madder" role="alert">
            <i aria-hidden="true" class="codicon codicon-error"></i>
            <span>{s.tailscale.serveError}</span>
            <button type="button" class="plain" disabled={isBusy} onclick={() => remote.load(false, true)}>Retry</button>
          </div>
        {/if}

        {#if tsState === "serving"}
          {#if tailscaleUrl}
            <div class="ts-url-row">
              <a class="ts-url" href={tailscaleUrl} target="_blank" rel="noreferrer">{tailscaleUrl}</a>
              <button type="button" class="plain copy-btn" onclick={() => copyText("ts-url", tailscaleUrl)}>
                <i aria-hidden="true" class="codicon codicon-{copied === 'ts-url' ? 'check' : 'copy'}"></i>{copied === "ts-url" ? "Copied" : "Copy URL"}
              </button>
              {#if s.tailscale.serveOwned}
                <button type="button" class="plain" disabled={isBusy} onclick={() => (confirm = { kind: "ts-serve-off" })}>Turn off</button>
              {/if}
            </div>
          {/if}
          {#if servePortMismatch}
            <div class="banner warn-bar" role="status">
              <i aria-hidden="true" class="codicon codicon-warning"></i>
              <span>Tailscale points to port {s.tailscale.servePort}, while weft is configured for port {effectivePort}.</span>
              {#if s.tailscale.serveOwned}
                <button type="button" class="plain" disabled={isBusy} onclick={() => (confirm = { kind: "ts-serve-update", httpsPort: serveHttpsPort })}>Update route</button>
              {/if}
            </div>
          {/if}
        {:else if tsState === "conflict"}
          <div class="banner warn-bar" role="alert">
            <i aria-hidden="true" class="codicon codicon-warning"></i>
            <div class="banner-body">
              <strong>Another app already uses this Tailscale HTTPS route.</strong>
              <span>Currently pointing to <code>{s.tailscale.serveTarget || "another local service"}</code>. weft will not overwrite it.</span>
            </div>
          </div>
        {:else if tsState === "ready"}
          <div class="ts-url-row">
            {#if tailscaleUrl}<span class="muted mono">{tailscaleUrl}</span>{/if}
            <button type="button" class="go" disabled={isBusy} onclick={() => (confirm = { kind: "ts-serve-on", httpsPort: serveHttpsPort })}>
              Turn on HTTPS
            </button>
          </div>
        {:else if tsState === "certs-disabled"}
          <p class="hint">
            HTTPS certificates are turned off for your Tailscale network. Enable them in
            <a class="ts-url" href="https://login.tailscale.com/admin/dns" target="_blank" rel="noreferrer">Tailscale admin DNS settings</a>, then click Refresh.
          </p>
        {:else if tsState === "stopped"}
          <p class="hint">Sign in and turn on Tailscale, then run the command below or enable HTTPS here.</p>
        {:else}
          <p class="hint">Install Tailscale on this computer and your phone, then run the command below to reach weft privately over your Tailscale network.</p>
        {/if}
      </div>

      {#if tsState !== "serving" || !s.tailscale.serveOwned}
        <div class="cmd-row">
          <code class="cmd">{serveCmd}</code>
          <button type="button" class="plain copy-btn" onclick={() => copyText("serve", serveCmd)}>
            <i aria-hidden="true" class="codicon codicon-{copied === 'serve' ? 'check' : 'copy'}"></i>{copied === "serve" ? "Copied" : "Copy command"}
          </button>
        </div>
      {/if}
    </div>

    <!-- 2. Enable Toggle + Port Input -->
    <section class="sec" aria-labelledby="remote-access-h">
      <h2 id="remote-access-h">Access &amp; port</h2>
      <div class="row">
        <label class="check-row">
          <input
            type="checkbox"
            checked={s.enabled}
            disabled={isBusy || s.locked}
            onchange={(e) => onToggleEnabled(e.currentTarget)}
          />
          <span>
            <strong>Enable remote access</strong>
            <small>{s.locked ? "Unlock remote access above before turning it back on." : "Listens on this computer only (127.0.0.1), separate from weft's desktop connection."}</small>
          </span>
        </label>
      </div>
      <div class="row">
        <label for="remote-port" class="field-lbl">Port</label>
        <p id="remote-port-about" class="field-about">Between 1024 and 65535 (default {DEFAULT_REMOTE_PORT}). Saving a new port restarts remote access if it is running.</p>
        <form class="inline-form" onsubmit={savePort}>
          <input
            id="remote-port"
            class="number"
            type="number"
            min="1024"
            max="65535"
            step="1"
            disabled={isBusy}
            aria-describedby="remote-port-about{portError ? ' remote-port-err' : ''}"
            aria-invalid={!!portError}
            bind:value={portDraft}
            oninput={() => {
              portDirty = true;
              portError = "";
            }}
            onkeydown={(e) => {
              if (e.key === "Escape" && !e.isComposing) {
                e.stopPropagation();
                portDraft = String(s.prefs.port || s.port || DEFAULT_REMOTE_PORT);
                portDirty = false;
                portError = "";
                e.currentTarget.blur();
              }
            }}
          />
          <button type="submit" class="plain" disabled={isBusy || (!portDirty && !portError)}>Save port</button>
        </form>
        {#if portError}<p id="remote-port-err" class="no" role="alert">{portError}</p>{/if}
      </div>
    </section>

    <!-- 3. Pairing Flow -->
    <section class="sec" aria-labelledby="remote-pair-h">
      <div class="sec-head">
        <div>
          <h2 id="remote-pair-h">Pair a device</h2>
          <p class="field-about">Make a one-time 8-character code. Every new device still waits for your approval here.</p>
        </div>
        {#if !s.pairing}
          <button
            type="button"
            class="go"
            disabled={isBusy || s.locked || !s.enabled || !s.running}
            onclick={() => remote.startPair().catch(() => {})}
          >
            <i aria-hidden="true" class="codicon codicon-device-mobile"></i>Pair a device
          </button>
        {/if}
      </div>

      {#if s.pairing}
        {@const maxAtt = s.pairing.maxAttempts ?? MAX_PAIR_ATTEMPTS}
        <div class="pair-well">
          <div class="pair-grid">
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
                <span>{qrState.err || "Turn on Tailscale HTTPS above for a QR code."}</span>
              </div>
            {/if}

            <div class="pair-body">
              <div class="pair-top">
                <span class="pair-lbl">One-time pairing code</span>
                <span class="pair-meta">
                  {#if pairExpired}
                    <span class="mono warn-text" role="status">Expired</span>
                  {:else}
                    <span class="mono" class:warn-text={pairLeftMs < 60_000}>{pairCountdown}</span>
                  {/if}
                  <span class="sep">·</span>
                  <span class:warn-text={s.pairing.failedAttempts > 0}>{s.pairing.failedAttempts}/{maxAtt} failed attempts</span>
                </span>
              </div>
              <code class="pair-code"><span class="sr">Pairing code {s.pairing.code}</span><span aria-hidden="true">{pairDisplayCode}</span></code>
              <div class="pair-btns">
                <button
                  type="button"
                  class="plain copy-btn"
                  disabled={pairExpired || !pairUrl}
                  title={pairExpired ? "Code expired — generate a new code" : pairUrl ? "Copy pairing link" : "Turn on Tailscale HTTPS above to create a pairing link"}
                  onclick={() => copyText("link", pairUrl)}
                >
                  <i aria-hidden="true" class="codicon codicon-{copied === 'link' ? 'check' : 'link'}"></i>{copied === "link" ? "Copied" : "Copy link"}
                </button>
                <button
                  type="button"
                  class="plain copy-btn"
                  disabled={pairExpired}
                  title={pairExpired ? "Code expired — generate a new code" : "Copy pairing code"}
                  onclick={() => copyText("pair", s.pairing?.code ?? "")}
                >
                  <i aria-hidden="true" class="codicon codicon-{copied === 'pair' ? 'check' : 'copy'}"></i>{copied === "pair" ? "Copied" : "Copy code"}
                </button>
                {#if pairExpired}
                  <button type="button" class="go" disabled={isBusy} onclick={() => remote.startPair().catch(() => {})}>New code</button>
                {/if}
                <button type="button" class="plain" disabled={isBusy} onclick={() => remote.cancelPair().catch(() => {})}>Cancel</button>
              </div>
              <p class="field-about">
                {#if pairUrl}
                  Scan with your phone camera or enter this code in weft. Expires at 0:00 or after {maxAtt} failed attempts.
                {:else}
                  Turn on Tailscale HTTPS above to get a scannable pairing link, or enter this code manually. Expires at 0:00 or after {maxAtt} failed attempts.
                {/if}
              </p>
            </div>
          </div>
        </div>
      {/if}

      {#each s.pending as p (p.id)}
        {@const edit = pendingEdits[p.id] ?? { label: p.label || "Mobile device", scope: "read" as RemoteScope }}
        {@const leftMs = pendingLeftMs(p)}
        {@const reqExpired = leftMs === 0}
        <div class="pending-card" role="region" aria-label="Pending device {p.label || maskDeviceId(p)}">
          <div class="pending-head">
            <i aria-hidden="true" class="codicon codicon-warning"></i>
            <strong>Device waiting for approval</strong>
            {#if leftMs !== null}
              <span class="mono" class:warn-text={leftMs < 60_000}>{reqExpired ? "Expired" : formatLeft(leftMs)}</span>
            {/if}
            <span class="pending-id mono">{maskDeviceId(p)}</span>
          </div>
          <div class="pending-meta">
            <span><strong>Address:</strong> <code>{p.addr || "unknown"}</code></span>
            <span><strong>Client:</strong> <code>{p.userAgent || "unknown"}</code></span>
          </div>
          <div class="pending-controls">
            <div class="pending-field">
              <label for="pending-label-{p.id}">Device label</label>
              <input
                id="pending-label-{p.id}"
                type="text"
                class="words"
                value={edit.label}
                maxlength="64"
                placeholder="iPhone"
                oninput={(e) => {
                  pendingEdits = { ...pendingEdits, [p.id]: { ...edit, label: e.currentTarget.value } };
                }}
              />
            </div>
            <div class="pending-field">
              <span class="pending-scope-lbl" id="pending-scope-lbl-{p.id}">Access</span>
              <Pick
                floating
                label="Access for {edit.label.trim() || maskDeviceId(p)}: {SCOPE_LABELS[edit.scope]}"
                menu="Access"
                disabled={isBusy}
                onclosed={() => {}}
                groups={[{
                  value: edit.scope,
                  items: SCOPE_ORDER.map((sc) => ({ value: sc, name: SCOPE_LABELS[sc] })),
                  take: (v) => {
                    pendingEdits = { ...pendingEdits, [p.id]: { ...edit, scope: v as RemoteScope } };
                  },
                }]}
              ><span>{SCOPE_LABELS[edit.scope]}</span><i aria-hidden="true" class="codicon codicon-chevron-down"></i></Pick>
            </div>
            <div class="pending-actions">
              <button type="button" class="go" disabled={isBusy || reqExpired} onclick={() => onTrustPending(p)}>Trust</button>
              <button type="button" class="plain" disabled={isBusy} onclick={() => onDenyPending(p)}>Deny</button>
            </div>
          </div>
        </div>
      {/each}
    </section>

    <!-- 4. Paired Devices Table -->
    <section class="sec" aria-labelledby="remote-devices-h">
      <h2 id="remote-devices-h" tabindex="-1" bind:this={devicesHeadingEl}>Paired devices {#if s.devices.length}<span class="count">{s.devices.length}</span>{/if}</h2>
      {#if !s.devices.length}
        <p class="muted empty-line">No paired devices yet.</p>
      {:else}
        <div class="table-wrap" role="table" aria-label="Paired devices">
          <div role="rowgroup" class="head-group">
            <div class="t-row t-head" role="row">
              <span role="columnheader">Device</span>
              <span role="columnheader">ID</span>
              <span role="columnheader">Last seen</span>
              <span role="columnheader">Access</span>
              <span role="columnheader" class="sr">Actions</span>
            </div>
          </div>
          <div role="rowgroup">
            {#each s.devices as d (d.id)}
              <div class="t-row" role="row">
                <span class="t-label" role="cell"><strong>{d.label}</strong></span>
                <span class="t-id mono" role="cell" title={maskDeviceId(d)}>{maskDeviceId(d)}</span>
                <span class="t-seen" role="cell">{formatTime(d.lastSeen)}</span>
                <span class="t-scope" role="cell">
                  <Pick
                    floating
                    end
                    label="Access for {d.label}: {SCOPE_LABELS[d.scope]}"
                    menu="Access"
                    disabled={isBusy}
                    onclosed={() => {}}
                    groups={[{
                      value: d.scope,
                      items: SCOPE_ORDER.map((sc) => ({ value: sc, name: SCOPE_LABELS[sc] })),
                      take: (v) => onScopePick(d, v as RemoteScope),
                    }]}
                  ><span>{SCOPE_LABELS[d.scope]}</span><i aria-hidden="true" class="codicon codicon-chevron-down"></i></Pick>
                </span>
                <span class="t-act" role="cell">
                  <button type="button" class="plain danger-btn" disabled={isBusy} onclick={() => (confirm = { kind: "revoke", device: d })}>Revoke</button>
                </span>
              </div>
            {/each}
          </div>
        </div>
      {/if}
    </section>

    <!-- 5. Privacy & Security Toggles -->
    <section class="sec" aria-labelledby="remote-privacy-h">
      <h2 id="remote-privacy-h">Privacy &amp; security</h2>
      <div class="row">
        <label class="check-row">
          <input
            type="checkbox"
            checked={s.prefs.redactSecrets}
            disabled={isBusy}
            onchange={(e) => onToggleRedact(e.currentTarget)}
          />
          <span>
            <strong>Redact secrets in diffs &amp; messages</strong>
            <small>Hides API keys, tokens, passwords, and sensitive files before anything leaves this computer. On by default.</small>
          </span>
        </label>
      </div>
      <div class="row">
        <label class="check-row">
          <input
            type="checkbox"
            checked={s.prefs.allowScreenshots}
            disabled={isBusy}
            onchange={(e) => onToggleScreenshots(e.currentTarget)}
          />
          <span>
            <strong>Allow screenshots</strong>
            <small>Lets paired devices request pictures of the open weft window, and see the pictures that agents take. Off by default.</small>
          </span>
        </label>
      </div>
      <div class="row">
        <label for="remote-max-diff" class="field-lbl">Max diff lines</label>
        <p id="remote-max-diff-about" class="field-about">Cut off remote diff previews after this many lines (20–400, default {DEFAULT_MAX_DIFF_LINES}).</p>
        <form class="inline-form" onsubmit={saveMaxDiff}>
          <input
            id="remote-max-diff"
            class="number"
            type="number"
            min="20"
            max="400"
            step="1"
            disabled={isBusy}
            aria-describedby="remote-max-diff-about{diffError ? ' remote-max-diff-err' : ''}"
            aria-invalid={!!diffError}
            bind:value={diffDraft}
            oninput={() => {
              diffDirty = true;
              diffError = "";
            }}
            onkeydown={(e) => {
              if (e.key === "Escape" && !e.isComposing) {
                e.stopPropagation();
                diffDraft = String(s.prefs.maxDiffLines || DEFAULT_MAX_DIFF_LINES);
                diffDirty = false;
                diffError = "";
                e.currentTarget.blur();
              }
            }}
          />
          <button type="submit" class="plain" disabled={isBusy || (!diffDirty && !diffError)}>Save limit</button>
        </form>
        {#if diffError}<p id="remote-max-diff-err" class="no" role="alert">{diffError}</p>{/if}
      </div>
    </section>

    <!-- 6. Activity Log Preview -->
    <section class="sec" aria-labelledby="remote-audit-h">
      <div class="sec-head">
        <button
          type="button"
          class="audit-toggle"
          aria-expanded={auditOpen}
          aria-controls="remote-audit-panel"
          onclick={() => (auditOpen = !auditOpen)}
        >
          <i aria-hidden="true" class="codicon codicon-chevron-{auditOpen ? 'down' : 'right'}"></i>
          <h2 id="remote-audit-h">Activity log</h2>
          <span class="audit-count mono">{auditEntries.length}</span>
        </button>
        {#if auditOpen}
          <div class="audit-btns">
            <button type="button" class="plain" disabled={isBusy} aria-label="Refresh activity log" onclick={() => remote.load(false, true)}>
              <i aria-hidden="true" class="codicon codicon-refresh"></i>Refresh
            </button>
            <button
              type="button"
              class="plain"
              disabled={isBusy || !(s.hasOlderAudit ?? s.audit.length > 20)}
              title={!(s.hasOlderAudit ?? s.audit.length > 20) ? "Nothing older than the latest 20 entries" : "Clear entries older than the latest 20"}
              onclick={() => (confirm = { kind: "clear-audit" })}
            >Clear older</button>
          </div>
        {/if}
      </div>

      {#if auditOpen}
        <div id="remote-audit-panel">
          <p class="field-about audit-sub">Latest 20 events. Full history is kept on this computer.</p>
          {#if !auditEntries.length}
            <p class="muted empty-line">No activity recorded yet.</p>
          {:else}
            <div class="audit-list" role="table" aria-label="Activity log">
              <div role="rowgroup" class="head-group">
                <div class="audit-row audit-head" role="row">
                  <span role="columnheader">Time</span>
                  <span role="columnheader">Who</span>
                  <span role="columnheader">Action</span>
                  <span role="columnheader">Target</span>
                  <span role="columnheader">Result</span>
                </div>
              </div>
              <div role="rowgroup">
                {#each auditEntries as entry (entry.id)}
                  <div class="audit-row" role="row">
                    <span class="audit-ts mono" role="cell">{formatAuditTime(entry.at)}</span>
                    <span class="audit-actor" role="cell" title={entry.actor}>{entry.actor || "system"}</span>
                    <span class="audit-action mono" role="cell" title={entry.action}>{entry.action}</span>
                    <span class="audit-target mono" role="cell" title={entry.detail ? `${entry.target || "—"} — ${entry.detail}` : entry.target}>
                      {entry.target || "—"}
                      {#if entry.detail}
                        <small class="audit-detail">{entry.detail}</small>
                      {/if}
                    </span>
                    <span class="audit-res" role="cell">
                      <span class="tag {resultTone(entry.result)}">{entry.result}</span>
                    </span>
                  </div>
                {/each}
              </div>
            </div>
          {/if}
        </div>
      {/if}
    </section>

    <!-- 7. Emergency Lock -->
    <section class="sec danger-zone" aria-labelledby="remote-danger-h">
      <h2 id="remote-danger-h">Emergency lock</h2>
      <div class="danger-row">
        <div>
          <strong>Lock remote access</strong>
          <p class="field-about">Stops remote access right away, cancels any pairing code, and blocks all devices until you unlock here.</p>
        </div>
        <button
          type="button"
          class="plain danger-btn"
          disabled={isBusy || s.locked}
          onclick={() => (confirm = { kind: "lock" })}
        >
          <i aria-hidden="true" class="codicon codicon-lock"></i>{s.locked ? "Locked" : "Lock remote access"}
        </button>
      </div>
    </section>
  {/if}
</div>

{#if confirm && confirmMeta}
  <Sheet label={confirmMeta.title} wide={440} onclose={() => (confirm = null)}>
    <p class="sheet-body">{confirmMeta.body}</p>
    {#if confirmMeta.command}<code class="sheet-cmd">{confirmMeta.command}</code>{/if}
    <div class="sheet-actions">
      <button type="button" class="plain" data-first onclick={() => (confirm = null)}>Cancel</button>
      <button
        type="button"
        class={confirmMeta.danger ? "plain danger-solid" : "go"}
        onclick={executeConfirm}
      >{confirmMeta.action}</button>
    </div>
  </Sheet>
{/if}

<style>
  .remote { container-type: inline-size; display: flex; flex-direction: column; gap: 16px; }
  h1 { margin: 0; font-size: 22px; line-height: 28px; font-weight: 500; color: var(--ink-hi); }
  h2 { margin: 0; font-size: 13px; line-height: 18px; font-weight: 600; color: var(--ink-hi); }
  p { margin: 0; color: var(--ink-3); overflow-wrap: anywhere; }
  .lead { margin-top: -8px; }
  .muted { color: var(--ink-3); }
  code { font: 12px/18px var(--mono); color: var(--ink); overflow-wrap: anywhere; user-select: text; }
  .mono { font-family: var(--mono); }
  .count { margin-left: 6px; padding: 0 5px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--raised); color: var(--ink-2); font: 11px/16px var(--mono); font-weight: 500; }

  .sticky-bar { position: sticky; top: 0; z-index: 2; display: flex; flex-direction: column; gap: 6px; padding: 4px 0 6px; background: var(--bg); }
  .toast { display: flex; align-items: center; gap: 8px; padding: 6px 10px; border: 1px solid var(--lichen); border-radius: 2px; background: var(--raised); color: var(--ink-hi); font-size: 12px; }
  .toast i { flex: none; font-size: 14px; color: var(--lichen); }

  .sec { display: flex; flex-direction: column; gap: 10px; padding-top: 16px; border-top: 1px solid var(--line); }
  .sec-head { display: flex; flex-wrap: wrap; align-items: flex-start; justify-content: space-between; gap: 10px; }
  .sec-head > div:first-child { flex: 1 1 260px; min-width: 0; }
  .row { display: flex; flex-direction: column; gap: 4px; }
  .field-lbl { font-weight: 600; color: var(--ink-hi); }
  .field-about { font-size: 12px; line-height: 17px; color: var(--ink-3); }
  .inline-form { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-top: 2px; }
  .no { color: var(--madder); font-size: 12px; }
  .empty-line { padding: 8px 0; font-size: 12px; }

  /* Controls */
  input:not([type="checkbox"]) { min-height: 28px; height: auto; padding: 3px 8px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: inherit; user-select: text; }
  input[type="number"] { appearance: textfield; -moz-appearance: textfield; }
  input[type="number"]::-webkit-inner-spin-button,
  input[type="number"]::-webkit-outer-spin-button { appearance: none; margin: 0; }
  input:disabled { border-color: var(--edge-off); color: var(--off); cursor: default; }
  input[type="checkbox"] { flex: none; width: 16px; height: 16px; margin: 1px 0 0; accent-color: var(--blue); }
  .number { width: 96px; font-family: var(--mono); }
  .words { width: 100%; min-width: 0; }
  .dismiss-btn { width: 28px; padding: 0; }
  .pending-scope-lbl { font-size: 12px; color: var(--ink-2); }

  .plain { display: inline-flex; align-items: center; justify-content: center; flex: none; gap: 6px; max-width: 100%; min-height: 28px; padding: 3px 10px; border: 1px solid var(--edge); border-radius: 2px; color: var(--ink); white-space: normal; text-align: left; }
  .plain:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); color: var(--ink-hi); }
  .plain:disabled { border-color: var(--edge-off); color: var(--off); cursor: default; }
  .plain i { font-size: 14px; }
  .copy-btn { min-width: 92px; }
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

  .check-row { display: flex; align-items: flex-start; gap: 10px; cursor: pointer; }
  .check-row span { min-width: 0; }
  .check-row strong { display: block; color: var(--ink-hi); font-weight: 600; }
  .check-row small { display: block; margin-top: 2px; font-size: 12px; line-height: 17px; color: var(--ink-3); }

  /* 1. Status header strip (flat unboxed rows) */
  .status-strip { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px 12px; padding: 10px 0; border-top: 1px solid var(--line); border-bottom: 1px solid var(--line); }
  .status-main { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 10px; min-width: 0; }
  .status-actions { display: flex; align-items: center; gap: 6px; }
  .dot { flex: none; width: 8px; height: 8px; border-radius: 0; background: var(--off); }
  .dot.listening { background: var(--lichen); }
  .dot.warn { background: var(--weld); }
  .dot.locked, .dot.error { background: var(--madder); }
  .state-word { color: var(--ink-hi); font-weight: 600; }
  .addr { padding: 1px 6px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--well); color: var(--ink-hi); }
  .loopback-note { font-size: 12px; color: var(--ink-3); }

  .banner { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; padding: 10px 12px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--panel); }
  .banner.madder { border-color: var(--madder); background: var(--bad); color: var(--ink-hi); }
  .banner.warn-bar { border-color: var(--weld); background: var(--warn); color: var(--ink-hi); }
  .banner i { flex: none; font-size: 16px; color: var(--madder); }
  .banner.warn-bar i { color: var(--weld); }
  .banner > span { flex: 1 1 200px; min-width: 0; overflow-wrap: anywhere; }
  .banner-body { display: flex; flex: 1 1 220px; flex-direction: column; gap: 2px; min-width: 0; }
  .banner-body strong { color: var(--ink-hi); }
  .banner-body span { font-size: 12px; color: var(--ink-2); overflow-wrap: anywhere; }

  .ts-row { display: flex; flex-direction: column; gap: 8px; padding: 4px 0; }
  .ts-head { display: flex; flex-direction: column; gap: 6px; }
  .ts-title { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 8px; }
  .ts-title strong { color: var(--ink-hi); }
  .ts-url-row { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
  .ts-url { font: 12px/18px var(--mono); color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; overflow-wrap: anywhere; user-select: text; }
  .ts-url:hover { text-decoration-color: var(--ink-hi); }
  .hint { font-size: 12px; color: var(--ink-3); }
  .cmd-row { display: flex; flex-direction: column; align-items: flex-start; gap: 6px; }
  .cmd { width: 100%; min-width: 0; padding: 6px 8px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--well); color: var(--ink-hi); overflow-wrap: anywhere; white-space: pre-wrap; user-select: text; }

  /* 3. Pairing well & Pending Trust */
  .pair-well { padding: 14px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--well); }
  .pair-grid { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 16px; align-items: center; }
  .qr-frame { display: flex; align-items: center; justify-content: center; border: 1px solid var(--line-2); border-radius: 0; background: #ffffff; overflow: hidden; }
  .qr-frame svg { display: block; }
  .qr-placeholder { display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 6px; width: 148px; min-height: 148px; padding: 14px; border: 1px solid var(--line); border-radius: 0; background: var(--raised); color: var(--ink-3); font-size: 11px; line-height: 15px; text-align: center; }
  .qr-placeholder i { font-size: 16px; color: var(--ink-2); }
  .pair-body { display: flex; flex-direction: column; gap: 10px; min-width: 0; }
  .pair-top { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 6px 12px; font-size: 12px; }
  .pair-lbl { color: var(--ink-2); font-weight: 600; font-size: 11px; }
  .pair-meta { display: flex; align-items: center; gap: 6px; color: var(--ink-3); }
  .sep { color: var(--off); }
  .warn-text { color: var(--weld); }
  .pair-code { font: 600 28px/34px var(--mono); letter-spacing: 0.14em; color: var(--ink-hi); user-select: text; }
  .pair-btns { display: flex; flex-wrap: wrap; gap: 8px; }

  .pending-card { display: flex; flex-direction: column; gap: 10px; padding: 12px; border: 1px solid var(--weld); border-radius: 2px; background: var(--warn); }
  .pending-head { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; color: var(--ink-hi); }
  .pending-head i { color: var(--weld); font-size: 16px; }
  .pending-id { margin-left: auto; font-size: 12px; color: var(--ink-2); }
  .pending-meta { display: flex; flex-direction: column; gap: 2px; font-size: 12px; color: var(--ink-2); }
  .pending-meta strong { color: var(--ink-hi); font-weight: 600; }
  .pending-controls { display: grid; grid-template-columns: minmax(140px, 1fr) minmax(150px, max-content) auto; gap: 8px; align-items: end; }
  .pending-field { display: flex; flex-direction: column; gap: 4px; min-width: 0; font-size: 12px; color: var(--ink-2); }
  .pending-actions { display: flex; gap: 6px; }

  /* 4. Paired devices table */
  .table-wrap { border-top: 1px solid var(--line); }
  .t-row { display: grid; grid-template-columns: minmax(110px, 1.4fr) minmax(84px, 0.9fr) minmax(92px, 1fr) minmax(148px, auto) auto; align-items: center; gap: 8px 12px; padding: 8px 0; border-bottom: 1px solid var(--line); }
  .t-head { padding: 6px 0; font-size: 11px; font-weight: 600; color: var(--ink-3); border-bottom-color: var(--line-2); }
  .t-label { min-width: 0; overflow-wrap: anywhere; color: var(--ink-hi); }
  .t-id { font-size: 12px; color: var(--ink-3); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .t-seen { font-size: 12px; color: var(--ink-2); white-space: nowrap; }
  .t-scope { min-width: 0; }
  .t-act { display: flex; justify-content: flex-end; }

  /* 6. Activity log */
  .audit-btns { display: flex; flex-wrap: wrap; gap: 6px; }
  .audit-toggle {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-height: 28px;
    padding: 4px 6px;
    margin-left: -6px;
    color: var(--ink-hi);
    text-align: left;
    border-radius: 2px;
  }
  .audit-toggle:hover { background: var(--hover); }
  .audit-toggle h2 { margin: 0; }
  .audit-toggle i { font-size: 14px; color: var(--ink-3); }
  .audit-count {
    font-size: 11px;
    padding: 1px 5px;
    border: 1px solid var(--line-2);
    border-radius: 2px;
    color: var(--ink-3);
  }
  .audit-sub { margin-bottom: 8px; }
  .audit-list { border: 1px solid var(--line); border-radius: 2px; background: var(--well); }
  .audit-row { display: grid; grid-template-columns: 132px minmax(72px, 0.8fr) minmax(100px, 1fr) minmax(80px, 1.2fr) auto; align-items: center; gap: 6px 10px; padding: 6px 10px; border-bottom: 1px solid var(--line); font-size: 12px; }
  .audit-head { font-size: 11px; font-weight: 600; color: var(--ink-3); border-bottom-color: var(--line-2); }
  [role="rowgroup"]:last-child .audit-row:last-child { border-bottom: 0; }
  .audit-ts { color: var(--ink-3); white-space: nowrap; }
  .audit-actor { color: var(--ink); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .audit-action { color: var(--ink-hi); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .audit-target { color: var(--ink-3); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .audit-detail { display: block; color: var(--ink-3); font-size: 11px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .audit-res { display: flex; justify-content: flex-end; }
  .tag { display: inline-block; padding: 0 5px; border: 1px solid var(--line-2); border-radius: 2px; font: 11px/16px var(--mono); color: var(--ink-2); background: var(--raised); }
  .tag.ok { border-color: var(--lichen); color: var(--lichen); }
  .tag.warn { border-color: var(--weld); color: var(--weld); }
  .tag.bad { border-color: var(--madder); color: var(--madder); }

  /* 7. Emergency lock (flat unboxed row) */
  .danger-zone { border-top-color: var(--line-2); }
  .danger-row { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px 16px; padding: 6px 0 4px; }
  .danger-row > div { flex: 1 1 240px; min-width: 0; }
  .danger-row strong { display: block; color: var(--ink-hi); }

  /* Sheet modal body */
  .sheet-body { margin: 0 0 12px; color: var(--ink-2); line-height: 19px; overflow-wrap: anywhere; }
  .sheet-cmd { display: block; margin: 0 0 16px; padding: 8px 10px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--well); color: var(--ink-hi); font: 12px/18px var(--mono); overflow-x: auto; white-space: nowrap; user-select: text; }
  .sheet-actions { display: flex; justify-content: flex-end; gap: 8px; }

  @container (max-width: 600px) {
    .pair-grid { grid-template-columns: 1fr; justify-items: start; }
    .pending-controls { grid-template-columns: 1fr; }
    .pending-actions { justify-content: flex-end; }
    /* Keep headers accessible inside role="table" at narrow widths. */
    .head-group { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
    .t-row { grid-template-columns: 1fr auto; gap: 6px 10px; padding: 10px 0; }
    .t-label { grid-column: 1; }
    .t-act { grid-column: 2; grid-row: 1; }
    .t-id { grid-column: 1; }
    .t-seen { grid-column: 2; justify-self: end; }
    .t-scope { grid-column: 1 / -1; max-width: 240px; }
    .audit-row { grid-template-columns: 1fr auto; gap: 2px 8px; padding: 8px 10px; }
    .audit-ts { grid-column: 1; }
    .audit-res { grid-column: 2; grid-row: 1; }
    .audit-action { grid-column: 1 / -1; }
    .audit-actor, .audit-target { grid-column: 1 / -1; white-space: normal; overflow-wrap: anywhere; }
    .pair-code { font-size: 22px; line-height: 28px; }
  }
</style>
