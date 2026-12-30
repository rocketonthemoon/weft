<script lang="ts">
  // Top-level weft remote PWA shell: Pair/Waiting/Locked, Home/Threads, Thread Detail, Diffs & Screenshot.
  import {
    ApiError,
    clearSessionToken,
    connectRemoteSocket,
    createThread,
    formatAge,
    getHealth,
    getMe,
    getPairStatus,
    getState,
    getThread,
    lockRemote,
    logoutRemote,
    openProject,
    scopeLabel,
    setSessionToken,
    stopThread,
    submitPair,
    type ConnState,
    type DeviceInfo,
    type RemoteEntry,
    type RemoteGate,
    type RemoteProject,
    type RemoteSocketHandle,
    type RemoteStateResponse,
    type RemoteThreadSummary,
    type RemoteWsEvent,
    type SubagentSummary,
  } from "./api.ts";
  import DiffView from "./DiffView.svelte";
  import MobileSheet from "./MobileSheet.svelte";
  import PairView from "./PairView.svelte";
  import StatusDot from "./StatusDot.svelte";
  import ThreadView from "./ThreadView.svelte";

  const PENDING_KEY = "weft_remote_pending";

  type Screen = "loading" | "pair" | "waiting" | "locked" | "home" | "thread" | "diffs";

  let screen = $state<Screen>("loading");
  let conn = $state<ConnState>("reconnecting");
  let pairingOpen = $state(false);
  let pairError = $state("");
  let pairBusy = $state(false);
  let initialPairCode = $state("");
  let didStripUrl = false;
  let pendingId = $state("");
  let pollToken = $state("");
  let pairExpiresAt = $state(0);

  let me = $state<DeviceInfo | null>(null);
  let remoteState = $state<RemoteStateResponse>({
    project: null,
    projects: [],
    threads: [],
    pendingGates: [],
    appRunning: false,
  });

  let activeThreadId = $state("");
  let threadEntries = $state<RemoteEntry[]>([]);
  let threadGates = $state<RemoteGate[]>([]);
  let threadParent = $state<SubagentSummary | null>(null);
  let threadChildren = $state<SubagentSummary[]>([]);
  let threadLoading = $state(false);
  let homeError = $state("");

  let showProjects = $state(false);
  let pendingSwitch = $state<RemoteProject | null>(null);
  let showLockConfirm = $state(false);
  let showLogoutConfirm = $state(false);
  let showNewThread = $state(false);
  let newThreadText = $state("");
  let newThreadBusy = $state(false);
  let newThreadError = $state("");
  let switchingProject = $state(false);

  let socket: RemoteSocketHandle | null = null;
  let pollTimer: number | null = null;
  let entriesRefreshTimer: number | null = null;

  const activeThread = $derived(
    remoteState.threads.find((t) => t.id === activeThreadId) ?? null,
  );
  const currentHasRunning = $derived(
    remoteState.threads.some((t) => t.status === "working" || t.status === "asking"),
  );
  const totalPendingGates = $derived(remoteState.pendingGates.length);
  const firstPendingGate = $derived(remoteState.pendingGates[0] ?? null);
  const canPrompt = $derived(me?.scope === "prompt");
  const canSwitchProject = $derived(me?.scope === "approve" || me?.scope === "prompt");

  function savePending(id: string, token: string, exp: number) {
    try {
      sessionStorage.setItem(PENDING_KEY, JSON.stringify({ id, token, exp }));
    } catch {
      // ignore storage errors
    }
  }

  function loadPending(): { id: string; token: string; exp: number } | null {
    try {
      const raw = sessionStorage.getItem(PENDING_KEY);
      if (!raw) return null;
      const parsed = JSON.parse(raw) as { id?: string; token?: string; exp?: number };
      if (parsed.id && parsed.token) return { id: parsed.id, token: parsed.token, exp: parsed.exp ?? 0 };
    } catch {
      // ignore
    }
    return null;
  }

  function clearPending() {
    pendingId = "";
    pollToken = "";
    pairExpiresAt = 0;
    try {
      sessionStorage.removeItem(PENDING_KEY);
    } catch {
      // ignore
    }
    if (pollTimer !== null) {
      window.clearTimeout(pollTimer);
      pollTimer = null;
    }
  }

  function stopSocket() {
    if (socket) {
      socket.close();
      socket = null;
    }
  }

  function toMillis(ts: string | number | undefined): number {
    if (!ts) return 0;
    if (typeof ts === "number") return ts < 1e12 ? ts * 1000 : ts;
    const parsed = Date.parse(ts);
    return Number.isFinite(parsed) ? parsed : 0;
  }

  function handleWsEvent(ev: RemoteWsEvent) {
    switch (ev.type) {
      case "locked":
        stopSocket();
        clearPending();
        screen = "locked";
        return;
      case "revoked":
        stopSocket();
        clearSessionToken();
        clearPending();
        me = null;
        pairError = "This device was revoked on your Mac. Pair again to reconnect.";
        screen = "pair";
        return;
      case "state": {
        const next = ev.data as Partial<RemoteStateResponse> | null;
        if (next && typeof next === "object") {
          remoteState = {
            project: next.project ?? remoteState.project,
            projects: Array.isArray(next.projects) ? next.projects : remoteState.projects,
            threads: Array.isArray(next.threads) ? next.threads : remoteState.threads,
            pendingGates: Array.isArray(next.pendingGates) ? next.pendingGates : remoteState.pendingGates,
            appRunning: typeof next.appRunning === "boolean" ? next.appRunning : remoteState.appRunning,
          };
        } else {
          void refreshState();
        }
        return;
      }
      case "thread": {
        const t = ev.data as RemoteThreadSummary | null;
        if (!t?.id) return;
        const idx = remoteState.threads.findIndex((x) => x.id === t.id);
        const list = [...remoteState.threads];
        const gateCount = remoteState.pendingGates.filter((g) => g.threadId === t.id).length;
        const merged: RemoteThreadSummary =
          idx >= 0 ? { ...list[idx], ...t } : t;
        if (gateCount > 0 && !merged.pending) merged.pending = gateCount;
        if (idx >= 0) list[idx] = merged;
        else list.unshift(merged);
        remoteState = { ...remoteState, threads: list };
        return;
      }
      case "entries": {
        const payload = ev.data as {
          thread?: string;
          threadId?: string;
          reason?: string;
          entries?: RemoteEntry[];
        } | null;
        const tid = payload?.threadId || payload?.thread || "";
        if (tid && tid === activeThreadId && Array.isArray(payload?.entries)) {
          const map = new Map<number, RemoteEntry>();
          for (const e of threadEntries) map.set(e.id, e);
          for (const e of payload.entries) map.set(e.id, e);
          threadEntries = [...map.values()].sort((a, b) => a.id - b.id);
          return;
        }
        // Handle invalidation/update notifications (e.g. { reason: "updated", threadId? }).
        if (
          activeThreadId &&
          (screen === "thread" || screen === "diffs") &&
          (!tid || tid === activeThreadId)
        ) {
          if (entriesRefreshTimer !== null) window.clearTimeout(entriesRefreshTimer);
          const targetId = activeThreadId;
          entriesRefreshTimer = window.setTimeout(() => {
            entriesRefreshTimer = null;
            if (activeThreadId === targetId) void loadThread(targetId, true);
          }, 120);
        }
        return;
      }
      case "gate":
        void refreshState();
        if (activeThreadId && (screen === "thread" || screen === "diffs")) {
          void loadThread(activeThreadId, true);
        }
        return;
    }
  }

  function startSocket() {
    stopSocket();
    socket = connectRemoteSocket({
      onState(next) {
        conn = next;
      },
      onEvent: handleWsEvent,
    });
  }

  async function refreshState() {
    try {
      const next = await getState();
      remoteState = {
        project: next.project ?? null,
        projects: next.projects ?? [],
        threads: next.threads ?? [],
        pendingGates: next.pendingGates ?? [],
        appRunning: !!next.appRunning,
      };
      homeError = "";
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        stopSocket();
        screen = "locked";
      } else if (err instanceof ApiError && err.status === 401) {
        stopSocket();
        clearSessionToken();
        me = null;
        screen = "pair";
      } else {
        homeError = err instanceof Error ? err.message : "Could not refresh state.";
      }
    }
  }

  async function loadThread(id: string, silent = false) {
    if (!silent) threadLoading = true;
    try {
      const detail = await getThread(id);
      if (activeThreadId !== id) return;
      threadEntries = detail.entries ?? [];
      threadGates = detail.gates ?? [];
      threadParent = detail.parent ?? null;
      threadChildren = detail.children ?? [];
      if (detail.thread) {
        const idx = remoteState.threads.findIndex((x) => x.id === id);
        const list = [...remoteState.threads];
        if (idx >= 0) list[idx] = { ...list[idx], ...detail.thread };
        else list.unshift(detail.thread);
        remoteState = { ...remoteState, threads: list };
      }
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        stopSocket();
        screen = "locked";
      } else if (!silent) {
        homeError = err instanceof Error ? err.message : "Could not load thread.";
      }
    } finally {
      if (!silent) threadLoading = false;
    }
  }

  async function enterAuthedSession(device: DeviceInfo) {
    me = device;
    if (device.locked) {
      screen = "locked";
      return;
    }
    await refreshState();
    if (screen === "locked" || screen === "pair") return;
    screen = "home";
    startSocket();
  }

  function schedulePoll() {
    if (pollTimer !== null) window.clearTimeout(pollTimer);
    if (!pendingId || !pollToken || screen !== "waiting") return;
    pollTimer = window.setTimeout(async () => {
      try {
        const res = await getPairStatus(pendingId, pollToken);
        if (res.state === "pending") {
          schedulePoll();
          return;
        }
        if (res.state === "approved") {
          if (res.token) setSessionToken(res.token);
          clearPending();
          const device = res.device ?? (await getMe());
          await enterAuthedSession(device);
          return;
        }
        clearPending();
        pairError =
          res.state === "denied"
            ? "Pairing request was denied on your Mac."
            : "Pairing code expired. Start pairing again on your Mac.";
        screen = "pair";
      } catch (err) {
        if (err instanceof ApiError && err.status === 423) {
          clearPending();
          screen = "locked";
          return;
        }
        if (err instanceof ApiError && (err.status === 404 || err.status === 401 || err.status === 410)) {
          clearPending();
          pairError = "Pairing request expired or was cancelled.";
          screen = "pair";
          return;
        }
        pairError = err instanceof Error ? err.message : "Checking approval status…";
        schedulePoll();
      }
    }, 1500);
  }

  async function boot() {
    screen = "loading";
    pairError = "";
    try {
      const health = await getHealth();
      pairingOpen = !!health.pairingOpen;
      conn = "live";
      if (health.locked) {
        screen = "locked";
        return;
      }
    } catch {
      conn = "offline";
      screen = "pair";
      return;
    }

    // Check existing session cookie first.
    try {
      const device = await getMe();
      clearPending();
      await enterAuthedSession(device);
      return;
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        screen = "locked";
        return;
      }
    }

    // Resume waiting state if user reloaded during approval window.
    const saved = loadPending();
    if (saved) {
      pendingId = saved.id;
      pollToken = saved.token;
      pairExpiresAt = saved.exp;
      screen = "waiting";
      schedulePoll();
      return;
    }

    screen = "pair";
  }

  function consumeLinkCode() {
    if (didStripUrl) return;
    didStripUrl = true;
    const hashParams = new URLSearchParams(location.hash.startsWith("#") ? location.hash.slice(1) : location.hash);
    const searchParams = new URLSearchParams(location.search);
    const raw = hashParams.get("code") ?? searchParams.get("code") ?? "";
    if (!raw && !hashParams.has("code") && !searchParams.has("code")) return;
    try {
      window.history.replaceState(null, "", location.pathname);
    } catch {
      // ignore
    }
    const sanitized = raw.replace(/[^0-9A-Za-z]/g, "").toUpperCase().slice(0, 8);
    if (sanitized) initialPairCode = sanitized;
  }

  $effect(() => {
    consumeLinkCode();
    void boot();
    return () => {
      stopSocket();
      if (pollTimer !== null) window.clearTimeout(pollTimer);
      if (entriesRefreshTimer !== null) window.clearTimeout(entriesRefreshTimer);
    };
  });

  async function handlePair(code: string, label: string) {
    pairBusy = true;
    pairError = "";
    try {
      const res = await submitPair(code, label);
      pendingId = res.pendingId;
      pollToken = res.pollToken;
      pairExpiresAt = toMillis(res.expiresAt);
      savePending(pendingId, pollToken, pairExpiresAt);
      screen = "waiting";
      schedulePoll();
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        screen = "locked";
      } else if (err instanceof ApiError && err.status === 429) {
        pairError = "Too many attempts. Start a new pairing code on your Mac.";
      } else if (err instanceof ApiError && (err.status === 400 || err.status === 401 || err.status === 403)) {
        pairError = err.message || "Invalid or expired pairing code.";
      } else {
        pairError = err instanceof Error ? err.message : "Could not pair right now.";
      }
    } finally {
      pairBusy = false;
    }
  }

  function handleCancelWaiting() {
    clearPending();
    pairError = "";
    screen = "pair";
  }

  async function openThread(id: string) {
    activeThreadId = id;
    threadEntries = [];
    threadGates = [];
    threadParent = null;
    threadChildren = [];
    screen = "thread";
    await loadThread(id);
  }

  async function handleStopChild(childId: string) {
    try {
      await stopThread(childId);
      if (activeThreadId) await loadThread(activeThreadId, true);
      void refreshState();
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        stopSocket();
        screen = "locked";
        return;
      }
      homeError = err instanceof Error ? err.message : "Could not stop subagent.";
    }
  }

  function handleJumpToGate(gate: RemoteGate) {
    if (gate.threadId) void openThread(gate.threadId);
  }

  async function handleConfirmLock() {
    showLockConfirm = false;
    try {
      await lockRemote();
    } catch {
      // Even on transient failure, move locally to locked check on retry
    }
    stopSocket();
    clearPending();
    screen = "locked";
  }

  async function handleConfirmLogout() {
    showLogoutConfirm = false;
    try {
      await logoutRemote();
    } catch {
      // ignore
    }
    stopSocket();
    clearSessionToken();
    clearPending();
    me = null;
    activeThreadId = "";
    threadEntries = [];
    threadGates = [];
    pairError = "";
    screen = "pair";
  }

  function requestProjectSwitch(proj: RemoteProject) {
    if (!canSwitchProject) return;
    if (remoteState.project?.folder === proj.folder) {
      showProjects = false;
      return;
    }
    if (currentHasRunning) {
      pendingSwitch = proj;
      return;
    }
    void commitProjectSwitch(proj);
  }

  async function commitProjectSwitch(proj: RemoteProject) {
    switchingProject = true;
    homeError = "";
    try {
      const next = await openProject(proj.folder);
      remoteState = {
        project: next.project ?? proj,
        projects: next.projects ?? remoteState.projects,
        threads: next.threads ?? [],
        pendingGates: next.pendingGates ?? [],
        appRunning: !!next.appRunning,
      };
      pendingSwitch = null;
      showProjects = false;
      activeThreadId = "";
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        stopSocket();
        screen = "locked";
        return;
      }
      homeError = err instanceof Error ? err.message : "Could not open project.";
    } finally {
      switchingProject = false;
    }
  }

  async function handleCreateThread(e: SubmitEvent) {
    e.preventDefault();
    const text = newThreadText.trim();
    if (!canPrompt || !text || newThreadBusy) return;
    newThreadBusy = true;
    newThreadError = "";
    try {
      const res = await createThread({ text });
      newThreadText = "";
      showNewThread = false;
      await refreshState();
      const newId = res.id || res.thread?.id;
      if (newId) await openThread(newId);
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        stopSocket();
        screen = "locked";
        return;
      }
      newThreadError = err instanceof Error ? err.message : "Could not start thread.";
    } finally {
      newThreadBusy = false;
    }
  }

  const connLabel = $derived(conn === "live" ? "live" : conn === "reconnecting" ? "reconnecting" : "offline");
  const pendingCountFor = (tid: string) =>
    remoteState.pendingGates.filter((g) => g.threadId === tid).length;
</script>

{#if screen === "loading"}
  <div class="boot-screen">
    <i aria-hidden="true" class="codicon codicon-loading codicon-modifier-spin"></i>
    <span>Connecting to weft…</span>
  </div>
{:else if screen === "pair" || screen === "waiting" || screen === "locked"}
  <PairView
    mode={screen}
    {conn}
    {pairingOpen}
    expiresAt={pairExpiresAt}
    error={pairError}
    busy={pairBusy}
    initialCode={initialPairCode}
    onpair={handlePair}
    oncancel={handleCancelWaiting}
    onretry={boot}
  />
{:else if screen === "diffs" && activeThreadId}
  <DiffView
    threadId={activeThreadId}
    threadTitle={activeThread?.title ?? ""}
    allowScreenshots={!!me?.allowScreenshots}
    onback={() => (screen = "thread")}
  />
{:else if screen === "thread" && activeThreadId}
  <ThreadView
    thread={activeThread ?? { id: activeThreadId, title: "Thread", status: threadLoading ? "starting" : "idle", updated: "" }}
    entries={threadEntries}
    gates={threadGates}
    parent={threadParent}
    children={threadChildren}
    scope={me?.scope ?? "read"}
    onback={() => {
      screen = "home";
      void refreshState();
    }}
    ondiffs={() => (screen = "diffs")}
    onrefresh={() => {
      void loadThread(activeThreadId, true);
      void refreshState();
    }}
    onlocked={() => {
      stopSocket();
      screen = "locked";
    }}
    onopenThread={(tid) => void openThread(tid)}
    onstopChild={(cid) => void handleStopChild(cid)}
  />
{:else}
  <div class="home-shell">
    <header class="home-bar">
      <button
        class="proj-btn"
        type="button"
        onclick={() => {
          pendingSwitch = null;
          showProjects = true;
        }}
        aria-label="Switch project"
      >
        <i aria-hidden="true" class="codicon codicon-folder"></i>
        <span class="proj-name">{remoteState.project?.name || "No project"}</span>
        <i aria-hidden="true" class="codicon codicon-chevron-down"></i>
      </button>

      <span class="conn-chip {conn}" title="Connection: {connLabel}">
        <span class="dot" aria-hidden="true"></span>
        <span class="conn-text">{connLabel}</span>
      </span>

      <button
        class="icon-btn lock-btn"
        type="button"
        aria-label="Lock remote access"
        title="Lock"
        onclick={() => (showLockConfirm = true)}
      >
        <i aria-hidden="true" class="codicon codicon-lock"></i>
      </button>
    </header>

    {#if conn === "offline"}
      <div class="offline-bar" role="status">
        <i aria-hidden="true" class="codicon codicon-warning"></i>
        <span>Offline — showing last known state</span>
        <button class="retry-link" type="button" onclick={() => socket?.reconnectNow()}>Retry</button>
      </div>
    {/if}

    {#if totalPendingGates > 0 && firstPendingGate}
      <button
        class="gates-banner"
        type="button"
        onclick={() => handleJumpToGate(firstPendingGate)}
      >
        <StatusDot status={firstPendingGate.outside ? "broken" : "asking"} label="Pending approval" />
        <span class="gates-text">
          {#if totalPendingGates === 1}
            1 approval waiting{firstPendingGate.threadTitle ? ` · ${firstPendingGate.threadTitle}` : ""}
          {:else}
            {totalPendingGates} approvals waiting
          {/if}
        </span>
        <i aria-hidden="true" class="codicon codicon-chevron-right"></i>
      </button>
    {/if}

    {#if homeError}
      <div class="home-err" role="alert">
        <span>{homeError}</span>
        <button class="retry-link" type="button" onclick={refreshState}>Refresh</button>
      </div>
    {/if}

    <main class="thread-list-wrap">
      <div class="list-head">
        <h2>Threads</h2>
        {#if canPrompt}
          <button
            class="btn btn-primary new-btn"
            type="button"
            onclick={() => {
              newThreadError = "";
              showNewThread = true;
            }}
          >
            <i aria-hidden="true" class="codicon codicon-add"></i>
            <span>New thread</span>
          </button>
        {/if}
      </div>

      {#if !remoteState.threads.length}
        <div class="empty-threads">
          <p>{remoteState.project ? "No threads in this project yet." : "Select a project to view threads."}</p>
        </div>
      {:else}
        <ul class="thread-list">
          {#each remoteState.threads as t (t.id)}
            {@const pending = pendingCountFor(t.id) > 0 || (typeof t.pending === "number" ? t.pending > 0 : !!t.pending) || t.status === "asking"}
            <li>
              <button class="thread-row" type="button" onclick={() => openThread(t.id)}>
                <StatusDot status={t.status} />
                <div class="row-main">
                  <div class="row-title">{t.title || "Untitled thread"}</div>
                  {#if t.focus || t.step}
                    <div class="row-sub">{t.focus || t.step}</div>
                  {/if}
                </div>
                <div class="row-meta">
                  {#if (t.childCount ?? 0) > 0}
                    {#if (t.childAsking ?? 0) > 0}
                      <span class="pill warn">{t.childAsking} asking</span>
                    {:else if (t.childWorking ?? 0) > 0}
                      <span class="pill accent">{t.childWorking} working</span>
                    {:else}
                      <span class="pill">{t.childCount} {t.childCount === 1 ? "subagent" : "subagents"}</span>
                    {/if}
                  {/if}
                  {#if pending || t.unread}
                    <span class="unread-dot" class:ask={pending} aria-label={pending ? "Pending approval" : "Unread"}></span>
                  {/if}
                  <span class="age mono">{formatAge(t.updated)}</span>
                </div>
              </button>
            </li>
          {/each}
        </ul>
      {/if}
    </main>

    <footer class="home-foot">
      <div class="foot-left">
        <span class="device-label">
          <i aria-hidden="true" class="codicon codicon-shield"></i>
          <span>{me?.label || "Paired device"}</span>
        </span>
        {#if me}
          <span class="pill scope-pill">{scopeLabel(me.scope)}</span>
        {/if}
      </div>
      <button class="btn btn-ghost signout-btn" type="button" onclick={() => (showLogoutConfirm = true)}>
        Sign out
      </button>
    </footer>
  </div>

  {#if showProjects}
    <MobileSheet
      label="Switch project"
      onclose={() => {
        showProjects = false;
        pendingSwitch = null;
      }}
    >
      {#if !canSwitchProject}
        <p class="sheet-note">Read-only device — change this device's access in Settings › Remote to switch projects.</p>
      {/if}

      {#if pendingSwitch}
        <div class="switch-warn" role="alert">
          <p>
            <strong>{remoteState.project?.name || "Current project"}</strong> has an active thread running or waiting. Switch to
            <strong>{pendingSwitch.name}</strong> anyway?
          </p>
          <div class="sheet-actions">
            <button class="btn" type="button" onclick={() => (pendingSwitch = null)} disabled={switchingProject}>
              Cancel
            </button>
            <button
              class="btn btn-primary"
              type="button"
              onclick={() => pendingSwitch && commitProjectSwitch(pendingSwitch)}
              disabled={switchingProject}
            >
              Switch project
            </button>
          </div>
        </div>
      {/if}

      {#if !remoteState.projects.length}
        <p class="sheet-note">No recent projects found.</p>
      {:else}
        <ul class="proj-list">
          {#each remoteState.projects as proj (proj.folder)}
            {@const current = remoteState.project?.folder === proj.folder}
            <li>
              <button
                class="proj-row"
                class:current
                type="button"
                disabled={!canSwitchProject && !current}
                onclick={() => requestProjectSwitch(proj)}
              >
                <i aria-hidden="true" class="codicon codicon-{current ? 'folder-opened' : 'folder'}"></i>
                <div class="proj-row-text">
                  <span class="proj-row-name">{proj.name}</span>
                  <span class="proj-row-path mono"><bdi>{proj.folder}</bdi></span>
                </div>
                {#if proj.running || proj.asking}
                  <StatusDot status={proj.asking ? "asking" : "working"} />
                {/if}
                {#if current}
                  <i aria-hidden="true" class="codicon codicon-check"></i>
                {/if}
              </button>
            </li>
          {/each}
        </ul>
      {/if}
    </MobileSheet>
  {/if}

  {#if showLockConfirm}
    <MobileSheet label="Lock remote access?" onclose={() => (showLockConfirm = false)}>
      <p class="sheet-note">
        This immediately stops all remote sessions and pending approvals. You can only unlock from weft on your Mac.
      </p>
      <div class="sheet-actions">
        <button class="btn" data-first type="button" onclick={() => (showLockConfirm = false)}>Cancel</button>
        <button class="btn btn-danger" type="button" onclick={handleConfirmLock}>Lock now</button>
      </div>
    </MobileSheet>
  {/if}

  {#if showLogoutConfirm}
    <MobileSheet label="Sign out?" onclose={() => (showLogoutConfirm = false)}>
      <p class="sheet-note">
        This clears the session on this browser. You will need a new pairing code from your Mac to reconnect.
      </p>
      <div class="sheet-actions">
        <button class="btn" data-first type="button" onclick={() => (showLogoutConfirm = false)}>Cancel</button>
        <button class="btn btn-danger" type="button" onclick={handleConfirmLogout}>Sign out</button>
      </div>
    </MobileSheet>
  {/if}

  {#if showNewThread}
    <MobileSheet label="New thread" onclose={() => (showNewThread = false)}>
      <form class="new-form" onsubmit={handleCreateThread}>
        <label for="new-thread-prompt">Prompt</label>
        <textarea
          id="new-thread-prompt"
          data-first
          class="new-textarea"
          rows="4"
          placeholder="What should the agent do?"
          bind:value={newThreadText}
          disabled={newThreadBusy}
        ></textarea>
        {#if newThreadError}
          <p class="sheet-err" role="alert">{newThreadError}</p>
        {/if}
        <div class="sheet-actions">
          <button class="btn" type="button" onclick={() => (showNewThread = false)} disabled={newThreadBusy}>
            Cancel
          </button>
          <button class="btn btn-primary" type="submit" disabled={!newThreadText.trim() || newThreadBusy}>
            {newThreadBusy ? "Starting…" : "Start thread"}
          </button>
        </div>
      </form>
    </MobileSheet>
  {/if}
{/if}

<style>
  .boot-screen {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 12px;
    height: 100dvh;
    background: var(--bg);
    color: var(--ink-2);
    font-size: 14px;
  }

  .home-shell {
    display: flex;
    flex-direction: column;
    height: 100dvh;
    background: var(--bg);
    padding-top: var(--safe-t);
    padding-right: var(--safe-r);
    padding-left: var(--safe-l);
  }

  .home-bar {
    display: flex;
    align-items: center;
    gap: 6px;
    min-height: 52px;
    padding: 4px 6px 4px 8px;
    background: var(--panel);
    border-bottom: 1px solid var(--line);
    flex: none;
  }

  .proj-btn {
    display: flex;
    align-items: center;
    gap: 7px;
    flex: 1;
    min-width: 0;
    min-height: 44px;
    padding: 0 8px;
    border-radius: 2px;
    text-align: left;
  }

  .proj-btn:hover,
  .proj-btn:active {
    background: var(--hover);
  }

  .proj-btn i {
    flex: none;
    font-size: 14px;
    color: var(--ink-3);
  }

  .proj-name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 14px;
    font-weight: 600;
    color: var(--ink-hi);
  }

  .conn-chip {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    flex: none;
    font-size: 11px;
    color: var(--ink-3);
    padding: 0 4px;
  }

  .conn-chip .dot {
    width: 7px;
    height: 7px;
    border-radius: 1px;
    background: var(--off);
  }

  .conn-chip.live .dot {
    background: var(--lichen);
  }

  .conn-chip.reconnecting .dot {
    background: var(--weld);
  }

  .conn-chip.offline .dot {
    background: var(--madder);
  }

  @media (max-width: 390px) {
    .conn-text {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
    }
  }

  .scope-pill {
    flex: none;
  }

  .lock-btn {
    color: var(--madder);
  }

  .offline-bar {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 4px 10px 4px 14px;
    background: var(--warn);
    border-bottom: 1px solid var(--weld);
    color: var(--weld);
    font-size: 13px;
    flex: none;
  }

  .retry-link {
    margin-left: auto;
    color: var(--ink-hi);
    font-weight: 600;
    text-decoration: underline;
    text-underline-offset: 2px;
    min-height: 44px;
    padding: 0 8px;
  }

  .gates-banner {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    min-height: 48px;
    padding: 0 14px;
    background: var(--warn);
    border-bottom: 1px solid var(--weld);
    color: var(--ink-hi);
    font-size: 13px;
    font-weight: 600;
    text-align: left;
    flex: none;
  }

  .gates-text {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .home-err {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 4px 10px 4px 14px;
    background: var(--bad);
    border-bottom: 1px solid var(--madder);
    color: var(--ink-hi);
    font-size: 13px;
    flex: none;
  }

  .thread-list-wrap {
    flex: 1;
    overflow-y: auto;
    -webkit-overflow-scrolling: touch;
  }

  .list-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    min-height: 54px;
    padding: 8px 12px 8px 16px;
    background: var(--bg);
    border-bottom: 1px solid var(--line);
    position: sticky;
    top: 0;
    z-index: 2;
  }

  .list-head h2 {
    margin: 0;
    font-size: 13px;
    font-weight: 600;
    color: var(--ink-3);
  }

  .new-btn {
    min-height: 44px;
    padding: 0 12px;
    font-size: 13px;
  }

  .empty-threads {
    padding: 40px 20px;
    text-align: center;
    color: var(--ink-3);
  }

  .thread-list {
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .thread-list li {
    border-bottom: 1px solid var(--line);
    background: var(--panel);
  }

  .thread-row {
    display: flex;
    align-items: center;
    gap: 12px;
    width: 100%;
    min-height: 58px;
    padding: 10px 16px;
    text-align: left;
  }

  .thread-row:hover,
  .thread-row:active {
    background: var(--hover);
  }

  .row-main {
    flex: 1;
    min-width: 0;
  }

  .row-title {
    font-size: 14px;
    line-height: 19px;
    font-weight: 500;
    color: var(--ink-hi);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .row-sub {
    margin-top: 2px;
    font-size: 12px;
    line-height: 16px;
    color: var(--ink-3);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .row-meta {
    display: flex;
    align-items: center;
    gap: 8px;
    flex: none;
  }

  .unread-dot {
    width: 7px;
    height: 7px;
    border-radius: 1px;
    background: var(--blue);
  }

  .unread-dot.ask {
    background: var(--weld);
  }

  .age {
    font-size: 12px;
    color: var(--ink-3);
  }

  .home-foot {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    min-height: 50px;
    padding: 2px 8px max(6px, var(--safe-b)) 14px;
    background: var(--panel);
    border-top: 1px solid var(--line);
    flex: none;
  }

  .foot-left {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }

  .device-label {
    display: flex;
    align-items: center;
    gap: 7px;
    font-size: 13px;
    color: var(--ink-3);
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .signout-btn {
    min-height: 44px;
    padding: 0 12px;
    font-size: 13px;
  }

  .sheet-note {
    margin: 0 0 14px;
    color: var(--ink-2);
    font-size: 14px;
    line-height: 20px;
  }

  .sheet-actions {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 10px;
    margin-top: 12px;
  }

  .switch-warn {
    padding: 12px;
    margin-bottom: 12px;
    background: var(--warn);
    border: 1px solid var(--weld);
  }

  .switch-warn p {
    margin: 0;
    font-size: 13px;
    line-height: 19px;
    color: var(--ink-hi);
  }

  .proj-list {
    margin: 0;
    padding: 0;
    list-style: none;
    border-top: 1px solid var(--line);
  }

  .proj-list li {
    border-bottom: 1px solid var(--line);
  }

  .proj-row {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    min-height: 54px;
    padding: 8px 6px;
    text-align: left;
  }

  .proj-row:hover:enabled,
  .proj-row:active:enabled {
    background: var(--hover);
  }

  .proj-row.current {
    background: var(--raised);
  }

  .proj-row i {
    flex: none;
    color: var(--ink-3);
    font-size: 15px;
  }

  .proj-row-text {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }

  .proj-row-name {
    font-size: 14px;
    font-weight: 500;
    color: var(--ink-hi);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .proj-row-path {
    font-size: 12px;
    color: var(--ink-3);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    direction: rtl;
    text-align: left;
  }

  .new-form {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .new-form label {
    font-size: 13px;
    font-weight: 500;
    color: var(--ink-hi);
  }

  .new-textarea {
    width: 100%;
    min-height: 104px;
    padding: 10px 12px;
    border: 1px solid var(--edge-2);
    border-radius: 2px;
    background: var(--field);
    color: var(--ink-hi);
    font-size: 16px;
    line-height: 22px;
    resize: vertical;
  }

  .new-textarea:focus-visible {
    border-color: var(--focus);
    outline: 2px solid var(--focus);
    outline-offset: -2px;
  }

  .sheet-err {
    margin: 0;
    color: var(--madder);
    font-size: 13px;
  }
</style>
