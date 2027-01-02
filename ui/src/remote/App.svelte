<script lang="ts">
  // Top-level weft remote PWA shell: Pair/Waiting/Locked, Home/Threads, Thread Detail, Diffs & Screenshot.
  import {
    ApiError,
    clearSessionToken,
    connectRemoteSocket,
    createProject,
    createThread,
    formatAge,
    getHealth,
    getMe,
    getPairStatus,
    getState,
    getThread,
    listFolders,
    lockRemote,
    logoutRemote,
    newIdempotencyKey,
    openProject,
    scopeLabel,
    setSessionToken,
    stopThread,
    submitPair,
    type ConnState,
    type DeviceInfo,
    type PendingAttachment,
    type RemoteEntry,
    type RemoteFolderList,
    type RemoteGate,
    type RemoteProject,
    type RemoteSocketHandle,
    type RemoteStateResponse,
    type RemoteThreadSummary,
    type RemoteWsEvent,
    type SubagentSummary,
  } from "./api.ts";
  import { onMount, tick, untrack } from "svelte";
  import { fade } from "svelte/transition";
  import { slide, still, TIME } from "../live/motion.ts";
  import { layer, listen, wasSwiped } from "./back.ts";
  import { aboveKeyboard, glides, overlay, pull, roomy, touches, wide, yields } from "./move.ts";
  import DiffView, { forgetChanges } from "./DiffView.svelte";
  import MobileSheet from "./MobileSheet.svelte";
  import PairView from "./PairView.svelte";
  import StatusDot from "./StatusDot.svelte";
  import ThreadView, { forgetPlaces, justSent, keepPlaces } from "./ThreadView.svelte";

  const PENDING_KEY = "weft_remote_pending";
  const DRAFTS_KEY = "weft_remote_drafts";

  type Screen = "loading" | "away" | "pair" | "waiting" | "locked" | "home" | "thread" | "diffs";

  interface ThreadDraftState {
    draft: string;
    attachments: PendingAttachment[];
    files: string[];
    idempotencyKey: string;
  }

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
  let threadError = $state("");
  let threadGone = $state(false);
  /** The computer has said what there is. */
  let stateKnown = $state(false);
  let sheetBusy = $state(false);
  let sheetError = $state("");
  let homeError = $state("");

  // Lifted per-thread draft + attachments + idempotency key so switching threads/diffs never loses text/photos.
  let keptThread = "";
  let keptBegun = "";
  let threadDrafts = $state<Record<string, ThreadDraftState>>(keptDrafts());
  const withPhotos = $derived(Object.values(threadDrafts).some((d) => d.attachments.length));

  /** What was written, and where the person was, before the page was loaded again. Photos can't be kept. */
  function keptDrafts(): Record<string, ThreadDraftState> {
    try {
      const was = JSON.parse(sessionStorage.getItem(DRAFTS_KEY) ?? "null") as { drafts: [string, string, string[]][]; begun: string; thread: string } | null;
      if (!was) return {};
      keptThread = String(was.thread);
      keptBegun = String(was.begun);
      return Object.fromEntries(was.drafts.map(([id, draft, files]) => [id, { draft: String(draft), attachments: [], files: files.map(String), idempotencyKey: newIdempotencyKey() }]));
    } catch {
      return {};
    }
  }
  $effect(() => {
    void [newThreadText, screen, activeThreadId, ...Object.values(threadDrafts).map((d) => d.draft + d.files.length)];
    const timer = window.setTimeout(keep, 400);
    return () => window.clearTimeout(timer);
  });
  function keep() {
    if (screen !== "home" && screen !== "thread" && screen !== "diffs") return;
    keepPlaces();
    try {
      const drafts = Object.entries(threadDrafts).filter(([, d]) => d.draft.trim() || d.files.length).map(([id, d]) => [id, d.draft, d.files]);
      sessionStorage.setItem(DRAFTS_KEY, JSON.stringify({ drafts, begun: newThreadText, thread: screen === "home" ? "" : activeThreadId }));
    } catch {
      // no room or no storage
    }
  }
  const reload = () => location.reload();

  let showProjects = $state(false);
  let showDrawer = $state(false);
  let drawerSearch = $state("");
  let diffTargetFile = $state("");
  let pendingSwitch = $state<RemoteProject | null>(null);
  let showFolderBrowse = $state(false);
  let folderState = $state<RemoteFolderList | null>(null);
  let folderLoading = $state(false);
  let folderError = $state("");
  let createFolderError = $state("");
  let folderLastDir = $state("");
  let newFolderName = $state("");
  let creatingFolder = $state(false);
  let switchError = $state("");
  let folderAbort: AbortController | null = null;
  let updateReady = $state(false);
  let showLockConfirm = $state(false);
  let showLogoutConfirm = $state(false);
  let showNewThread = $state(false);
  let newThreadText = $state(keptBegun);
  let newThreadAgentId = $state("");
  let newThreadKey = $state(newIdempotencyKey());
  let newThreadBusy = $state(false);
  let newThreadError = $state("");
  let newThreadFailed = $state(false);
  let switchingProject = $state(false);

  let socket: RemoteSocketHandle | null = null;
  let pollTimer: number | null = null;
  let entriesRefreshTimer: number | null = null;
  let resumeFallbackTimer: number | null = null;
  let authProbePromise: Promise<void> | null = null;
  let authProbeSeq = 0;
  let loadThreadSeq = 0;
  let refreshStateSeq = 0;
  let hiddenAt = 0;

  const agents = $derived(remoteState.agents ?? []);
  const activeThread = $derived(
    remoteState.threads.find((t) => t.id === activeThreadId) ?? null,
  );
  function normalizeThreadSummary(t: RemoteThreadSummary): RemoteThreadSummary {
    return {
      ...t,
      queue: Array.isArray(t.queue) ? t.queue : [],
      pending: !!t.pending,
      pendingGates: t.pendingGates ?? 0,
      childCount: t.childCount ?? 0,
      childAsking: t.childAsking ?? 0,
      childWorking: t.childWorking ?? 0,
      focus: t.focus ?? "",
      problem: t.problem ?? "",
      stopping: !!t.stopping,
    };
  }

  function replaceThreadSummary(next: RemoteThreadSummary) {
    const normalized = normalizeThreadSummary(next);
    const idx = remoteState.threads.findIndex((t) => t.id === normalized.id);
    if (idx < 0) return;
    const list = [...remoteState.threads];
    list[idx] = normalized;
    remoteState = { ...remoteState, threads: list };
  }
  const currentDraftState = $derived<ThreadDraftState>(
    threadDrafts[activeThreadId] ?? { draft: "", attachments: [], files: [], idempotencyKey: "" },
  );
  const currentHasRunning = $derived(
    remoteState.threads.some((t) => t.status === "working" || t.status === "asking"),
  );
  const totalPendingGates = $derived(remoteState.pendingGates.length);
  const firstPendingGate = $derived(remoteState.pendingGates[0] ?? null);
  const canPrompt = $derived(me?.scope === "prompt");
  const canSwitchProject = $derived(me?.scope === "approve" || me?.scope === "prompt");
  const drawerProjects = $derived.by(() => {
    const top = remoteState.projects.slice(0, 4);
    const cur = remoteState.project;
    if (!cur || top.some((p) => p.folder === cur.folder)) return top;
    const match = remoteState.projects.find((p) => p.folder === cur.folder) ?? cur;
    return [match, ...top.slice(0, 3)];
  });
  function agentLabel(id?: string): string {
    if (!id) return "";
    const found = agents.find((a) => a.id === id || a.name === id);
    if (found) return found.name;
    return agents.length > 0 ? "Removed agent" : id;
  }

  const drawerThreads = $derived.by(() => {
    const q = drawerSearch.trim().toLowerCase();
    if (!q) return remoteState.threads;
    return remoteState.threads.filter(
      (t) =>
        (t.title || "Untitled thread").toLowerCase().includes(q) ||
        (t.focus || "").toLowerCase().includes(q) ||
        (t.agent || "").toLowerCase().includes(q) ||
        agentLabel(t.agent).toLowerCase().includes(q),
    );
  });

  // What has finished since the person last looked at it. Only times are kept, on this device.
  const SEEN = "weft.seen";
  function readSeen(): { since: number; at: Record<string, number> } {
    try {
      const s = JSON.parse(localStorage.getItem(SEEN) ?? "null");
      if (typeof s?.since === "number" && s.at && typeof s.at === "object") return s;
    } catch { /* then all was seen until now */ }
    return { since: 0, at: {} };
  }
  let seen = $state.raw(readSeen());
  /** At the very first, all is seen that is there. The times are the computer's own, as this device's clock may differ. */
  function firstSeen() {
    if (seen.since) return;
    seen = { ...seen, since: Math.max(1, ...remoteState.threads.map((t) => toMillis(t.updated))) };
    keepSeen();
  }
  const over = (t: RemoteThreadSummary) => t.status === "idle" || t.status === "broken";
  const isNew = (t: RemoteThreadSummary) => !!seen.since && over(t) && toMillis(t.updated) > (seen.at[t.id] ?? seen.since);
  function sees(ids: string[]) {
    const known = new Map(remoteState.threads.map((t) => [t.id, toMillis(t.updated)]));
    seen = { since: seen.since, at: { ...Object.fromEntries(Object.entries(seen.at).filter(([id]) => known.has(id))), ...Object.fromEntries(ids.map((id) => [id, known.get(id) ?? 0])) } };
    keepSeen();
  }
  function keepSeen() {
    try { localStorage.setItem(SEEN, JSON.stringify(seen)); } catch { /* then it is only for now */ }
  }
  let inSight = $state(!document.hidden);
  $effect(() => {
    const look = () => (inSight = !document.hidden);
    document.addEventListener("visibilitychange", look);
    return () => document.removeEventListener("visibilitychange", look);
  });
  $effect(() => {
    const t = inSight && (screen === "thread" || screen === "diffs") && remoteState.threads.find((x) => x.id === activeThreadId);
    if (t && isNew(t)) untrack(() => sees([t.id]));
  });

  interface News { key: string; icon: string; asks: boolean; what: string; where: string; age: string; open: () => void }
  const waits = (t: RemoteThreadSummary) => t.status === "asking" || t.status === "signin" || pendingCountFor(t.id) > 0;
  /** What waits for the person comes first, then what has finished. */
  const news = $derived.by((): News[] => {
    const here = remoteState.project?.name ?? "";
    const one = (t: RemoteThreadSummary, icon: string, asks: boolean, what: string): News => ({
      key: t.id, icon, asks, what: `${agentLabel(t.agent) || "The agent"} ${what}`, where: [t.title || "Untitled thread", here].filter(Boolean).join(" · "), age: asks ? "" : formatAge(t.updated), open: () => void openThread(t.id),
    });
    return [
      ...remoteState.threads.filter((t) => waits(t) && !(t.id === activeThreadId && (screen === "thread" || (screen === "diffs" && wide.current)))).map((t) => one(t, "question", true, t.status === "signin" ? "needs you to sign in, on your computer" : "is waiting for your answer")),
      ...remoteState.projects.filter((p) => p.asking && p.folder !== remoteState.project?.folder).map((p): News => ({ key: p.folder, icon: "question", asks: true, what: "An agent is waiting for your answer", where: p.name, age: "", open: () => requestProjectSwitch(p) })),
      ...remoteState.threads.filter((t) => !waits(t) && isNew(t)).sort((a, b) => toMillis(b.updated) - toMillis(a.updated)).map((t) => (t.status === "broken" ? one(t, "error", false, "stopped with an error") : one(t, "check", false, "finished"))),
    ];
  });
  let newsEl: HTMLElement | undefined = $state();
  let newsOpen = $state(false);

  // On a wide screen the list of threads stands at the left, until the person folds it away.
  const SIDE = "weft.threads";
  const kept = () => { try { return localStorage.getItem(SIDE) !== "no"; } catch { return true; } };
  let side = $state(kept());
  // Beside Changes there is room for it only on a large one. Then the menu has it.
  const threadsShown = $derived(wide.current && side && (roomy.current || screen !== "diffs"));
  // svelte-ignore non_reactive_update: read as the list comes, not followed
  let jumps = true; // while the window gets another size, and as the app begins, nothing beside the thread slides
  $effect(() => {
    let timer = 0;
    const inside = screen === "home" || screen === "thread" || screen === "diffs";
    const rest = () => { jumps = true; clearTimeout(timer); timer = window.setTimeout(() => (jumps = false), 300); };
    if (inside) rest();
    addEventListener("resize", rest);
    return () => { removeEventListener("resize", rest); clearTimeout(timer); if (!inside) jumps = true; };
  });
  onMount(aboveKeyboard);
  function showThreads(on: boolean) {
    side = on;
    try { localStorage.setItem(SIDE, on ? "yes" : "no"); } catch { /* then it is only for now */ }
    void focusOn(on ? '[aria-label="Hide the threads"]' : '[aria-label^="Open menu"]');
  }
  function openMenu() {
    drawerSearch = "";
    if (wide.current && !side && (roomy.current || screen !== "diffs")) return showThreads(true);
    showDrawer = true;
  }
  $effect(() => { if (threadsShown) showDrawer = false; });
  let askEl: HTMLTextAreaElement | undefined = $state();
  /** On a wide screen a thread begins on the first page, as it is all there. */
  const begins = $derived(wide.current && screen === "home" && canPrompt && !!remoteState.project);
  $effect(() => {
    if (begins && !agents.some((a) => a.id === newThreadAgentId)) newThreadAgentId = agents.find((a) => a.isDefault)?.id ?? agents[0]?.id ?? "";
  });
  function newThread() {
    if (!wide.current || !remoteState.project) return openNewThreadSheet();
    newThreadError = "";
    showDrawer = false;
    if (screen !== "home") goTo("home", "back");
    void tick().then(() => askEl?.focus());
  }

  /** Pulls the next screen in. What ended the session meanwhile wins. */
  function goTo(next: Screen, way: "on" | "back") {
    const here = screen;
    if (here === next) return;
    if (way === "back" && wasSwiped()) screen = next;
    else pull(way, () => { if (screen === here) screen = next; });
  }

  /** The threads that one came from. Home is where it ends. */
  let trail: (() => void)[] = [];
  function goneOnFrom(id: string) {
    const off = layer(() => {
      trail = trail.filter((x) => x !== off);
      off();
      if (id) void openThread(id, true);
      else goHome();
    });
    trail.push(off);
  }
  $effect(() => {
    if (screen === "thread" || screen === "diffs") return;
    for (const off of trail) off();
    trail = [];
  });
  function goHome() {
    threadError = "";
    goTo("home", "back");
    void refreshState();
  }
  function closeChanges() {
    diffTargetFile = "";
    if (screen === "diffs") goTo("thread", "back");
  }
  $effect(() => {
    if (screen === "diffs") return layer(closeChanges, () => wide.current);
  });
  $effect(() => {
    if (newsOpen) return layer(() => newsEl?.hidePopover());
  });
  $effect(listen);

  /** With a mouse and keys, the focus goes on to where the person goes on. On a phone that would open the keyboard. */
  const keys = matchMedia("(hover: hover) and (pointer: fine)");
  async function focusOn(what: string) {
    if (!keys.matches && /textarea/.test(what)) return;
    await tick();
    document.querySelector<HTMLElement>(what)?.focus();
  }

  function openNewThreadSheet() {
    showDrawer = false;
    newThreadError = "";
    if (newThreadFailed) {
      newThreadKey = newIdempotencyKey();
      newThreadFailed = false;
    }
    if (!newThreadAgentId || !agents.some((a) => a.id === newThreadAgentId)) {
      newThreadAgentId = agents.find((a) => a.isDefault)?.id ?? agents[0]?.id ?? "";
    }
    showNewThread = true;
  }

  const setupDrawer = (node: HTMLElement) => overlay(node, () => {
    const before = document.activeElement as HTMLElement | null;
    const panel = node.querySelector<HTMLElement>(".drawer") ?? node;
    const getFocusable = () =>
      Array.from(
        panel.querySelectorAll<HTMLElement>(
          'button:not(:disabled), input:not(:disabled), select:not(:disabled), textarea:not(:disabled), a[href], [tabindex]:not([tabindex="-1"])',
        ),
      ).filter((el) => el.offsetParent !== null);

    queueMicrotask(() => {
      getFocusable()[0]?.focus();
    });

    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        if (newsOpen) return; // it closes by itself, and the menu stays
        e.preventDefault();
        e.stopPropagation();
        showDrawer = false;
        return;
      }
      if (e.key !== "Tab") return;
      const focusables = getFocusable();
      if (!focusables.length) return;
      const first = focusables[0];
      const last = focusables[focusables.length - 1];
      const active = document.activeElement as HTMLElement | null;
      if (e.shiftKey) {
        if (!active || active === first || !panel.contains(active)) {
          e.preventDefault();
          last.focus();
        }
      } else if (!active || active === last || !panel.contains(active)) {
        e.preventDefault();
        first.focus();
      }
    };

    node.addEventListener("keydown", onKeyDown);
    const off = layer(() => (showDrawer = false));
    return () => {
      off();
      node.removeEventListener("keydown", onKeyDown);
      if (
        !showProjects &&
        !showNewThread &&
        !showLockConfirm &&
        !showLogoutConfirm &&
        before?.isConnected
      ) {
        before.focus();
      }
    };
  });

  function handleGlobalKey(e: KeyboardEvent) {
    if (showDrawer && !newsOpen && e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      showDrawer = false;
    }
  }

  function ensureDraftKey(tid: string): string {
    const existing = threadDrafts[tid];
    if (existing?.idempotencyKey) return existing.idempotencyKey;
    const key = newIdempotencyKey();
    threadDrafts = {
      ...threadDrafts,
      [tid]: {
        draft: existing?.draft ?? "",
        attachments: existing?.attachments ?? [],
        files: existing?.files ?? [],
        idempotencyKey: key,
      },
    };
    return key;
  }

  function updateThreadDraft(tid: string, draft: string) {
    const existing = threadDrafts[tid] ?? { draft: "", attachments: [], files: [], idempotencyKey: newIdempotencyKey() };
    threadDrafts = { ...threadDrafts, [tid]: { ...existing, draft } };
  }

  function updateThreadAttachments(tid: string, attachments: PendingAttachment[]) {
    const existing = threadDrafts[tid] ?? { draft: "", attachments: [], files: [], idempotencyKey: newIdempotencyKey() };
    threadDrafts = { ...threadDrafts, [tid]: { ...existing, attachments } };
  }

  function updateThreadFiles(tid: string, files: string[]) {
    const existing = threadDrafts[tid] ?? { draft: "", attachments: [], files: [], idempotencyKey: newIdempotencyKey() };
    threadDrafts = { ...threadDrafts, [tid]: { ...existing, files } };
  }

  function appendThreadAttachments(tid: string, added: PendingAttachment[]) {
    if (!added.length) return;
    const existing = threadDrafts[tid] ?? { draft: "", attachments: [], files: [], idempotencyKey: "" };
    threadDrafts = {
      ...threadDrafts,
      [tid]: {
        ...existing,
        attachments: [...existing.attachments, ...added],
        idempotencyKey: newIdempotencyKey(),
      },
    };
  }

  function appendThreadFiles(tid: string, added: string[]) {
    if (!added.length) return;
    const existing = threadDrafts[tid] ?? { draft: "", attachments: [], files: [], idempotencyKey: "" };
    const merged = [...existing.files];
    for (const p of added) {
      if (!merged.includes(p)) merged.push(p);
    }
    threadDrafts = {
      ...threadDrafts,
      [tid]: { ...existing, files: merged, idempotencyKey: newIdempotencyKey() },
    };
  }

  function rotateThreadKey(tid: string) {
    const existing = threadDrafts[tid] ?? { draft: "", attachments: [], files: [], idempotencyKey: "" };
    threadDrafts = { ...threadDrafts, [tid]: { ...existing, idempotencyKey: newIdempotencyKey() } };
  }

  function revokeAllDraftAttachments() {
    for (const d of Object.values(threadDrafts)) {
      for (const a of d.attachments) URL.revokeObjectURL(a.previewUrl);
    }
    threadDrafts = {};
  }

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

  function clearResumeFallback() {
    if (resumeFallbackTimer !== null) {
      window.clearTimeout(resumeFallbackTimer);
      resumeFallbackTimer = null;
    }
  }

  function wipeSessionState(nextScreen: "pair" | "locked", message = "", forget = false) {
    keep(); // what was written is there again after that
    openings++;
    seenThreads.clear();
    forgetChanges();
    loadThreadSeq++;
    refreshStateSeq++;
    clearResumeFallback();
    stopSocket();
    clearSessionToken();
    clearPending();
    revokeAllDraftAttachments();
    keptThread = "";
    if (forget) forgetPlaces();
    if (forget) try { sessionStorage.removeItem(DRAFTS_KEY); } catch { /* there is none */ }
    stateKnown = false;
    if (entriesRefreshTimer !== null) {
      window.clearTimeout(entriesRefreshTimer);
      entriesRefreshTimer = null;
    }
    me = null;
    remoteState = {
      project: null,
      projects: [],
      threads: [],
      pendingGates: [],
      appRunning: false,
    };
    activeThreadId = "";
    threadEntries = [];
    threadGates = [];
    threadParent = null;
    threadChildren = [];
    threadError = "";
    homeError = "";
    showProjects = false;
    showDrawer = false;
    drawerSearch = "";
    diffTargetFile = "";
    pendingSwitch = null;
    folderAbort?.abort();
    folderAbort = null;
    showFolderBrowse = false;
    folderState = null;
    folderError = "";
    createFolderError = "";
    folderLastDir = "";
    switchError = "";
    newFolderName = "";
    showLockConfirm = false;
    showLogoutConfirm = false;
    showNewThread = false;
    newThreadText = "";
    newThreadAgentId = "";
    newThreadError = "";
    newThreadFailed = false;
    newThreadKey = newIdempotencyKey();
    initialPairCode = "";
    pairError = message;
    screen = nextScreen;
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
        wipeSessionState("locked");
        return;
      case "revoked":
        wipeSessionState("pair", "This device was revoked on your computer. Pair again to reconnect.", true);
        return;
      case "scope": {
        const next = ev.data as { scope?: DeviceInfo["scope"] } | null;
        if (me && next?.scope) me = { ...me, scope: next.scope };
        void refreshState();
        if (activeThreadId) void loadThread(activeThreadId, true); // what it may answer changed too
        return;
      }
      case "prefs":
        void probeAuth();
        if (activeThreadId) void loadThread(activeThreadId, true);
        return;
      case "state": {
        const next = ev.data as Partial<RemoteStateResponse> | null;
        const hasStateFields =
          !!next &&
          typeof next === "object" &&
          ("project" in next ||
            "projects" in next ||
            "threads" in next ||
            "pendingGates" in next ||
            "appRunning" in next ||
            "agents" in next);
        if (hasStateFields && next) {
          remoteState = {
            project: "project" in next ? (next.project ?? null) : remoteState.project,
            projects: Array.isArray(next.projects) ? next.projects : remoteState.projects,
            agents: Array.isArray(next.agents) ? next.agents : remoteState.agents,
            threads: Array.isArray(next.threads)
              ? next.threads.map(normalizeThreadSummary)
              : remoteState.threads,
            pendingGates: Array.isArray(next.pendingGates) ? next.pendingGates : remoteState.pendingGates,
            appRunning: typeof next.appRunning === "boolean" ? next.appRunning : remoteState.appRunning,
          };
          stillThere();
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
        const nextSum = normalizeThreadSummary(t);
        // Prune stale pending gates when thread leaves asking with zero pending.
        let pendingGates = remoteState.pendingGates;
        if (!nextSum.pending && nextSum.status !== "asking") {
          pendingGates = pendingGates.filter((g) => g.threadId !== nextSum.id);
        }
        const gateCount = pendingGates.filter((g) => g.threadId === nextSum.id).length;
        if (gateCount > 0 && !nextSum.pending) {
          nextSum.pending = true;
          nextSum.pendingGates = Math.max(nextSum.pendingGates ?? 0, gateCount);
        }
        if (idx >= 0) list[idx] = nextSum;
        else list.unshift(nextSum);
        list.sort((a, b) => toMillis(b.updated) - toMillis(a.updated));
        remoteState = { ...remoteState, threads: list, pendingGates };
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
        if (
          activeThreadId &&
          (screen === "thread" || screen === "diffs") &&
          (!tid || tid === activeThreadId)
        ) {
          // Fixed-window throttle so streaming text updates continuously instead of stalling.
          if (entriesRefreshTimer === null) {
            const targetId = activeThreadId;
            entriesRefreshTimer = window.setTimeout(() => {
              entriesRefreshTimer = null;
              if (activeThreadId === targetId) void loadThread(targetId, true);
            }, 120);
          }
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

  function probeAuth(): Promise<void> {
    if (screen !== "home" && screen !== "thread" && screen !== "diffs") {
      return Promise.resolve();
    }
    if (authProbePromise) return authProbePromise;
    const seq = ++authProbeSeq;
    const p = (async () => {
      try {
        const device = await getMe();
        if (device.locked) {
          wipeSessionState("locked");
          return;
        }
        me = device;
      } catch (err) {
        if (err instanceof ApiError && err.status === 423) {
          wipeSessionState("locked");
        } else if (err instanceof ApiError && err.status === 401) {
          wipeSessionState("pair", "Session ended. Pair again to reconnect.");
        }
      } finally {
        if (authProbeSeq === seq) authProbePromise = null;
      }
    })();
    authProbePromise = p;
    return p;
  }

  function startSocket() {
    stopSocket();
    socket = connectRemoteSocket({
      manageVisibility: false,
      onState(next) {
        conn = next;
      },
      onOpen() {
        window.dispatchEvent(new CustomEvent("weft-back"));
        clearResumeFallback();
        void refreshState();
        if (activeThreadId && (screen === "thread" || screen === "diffs")) {
          void loadThread(activeThreadId, true);
        }
      },
      onNeedAuthProbe() {
        void probeAuth();
      },
      onEvent: handleWsEvent,
    });
  }

  async function refreshState() {
    const seq = ++refreshStateSeq;
    try {
      const next = await getState();
      if (seq !== refreshStateSeq) return;
      remoteState = {
        project: next.project ?? null,
        projects: next.projects ?? [],
        agents: next.agents ?? [],
        threads: (next.threads ?? []).map(normalizeThreadSummary),
        pendingGates: next.pendingGates ?? [],
        appRunning: !!next.appRunning,
      };
      homeError = "";
      stateKnown = true;
      firstSeen();
      stillThere();
    } catch (err) {
      if (seq !== refreshStateSeq) return;
      if (err instanceof ApiError && err.status === 423) {
        wipeSessionState("locked");
      } else if (err instanceof ApiError && err.status === 401) {
        wipeSessionState("pair", "Session ended. Pair again to reconnect.");
      } else {
        homeError = err instanceof Error ? err.message : "Could not refresh state.";
      }
    }
  }

  /** The thread that is open may have been deleted on the computer. Asking for it tells. */
  function stillThere() {
    if (activeThreadId && !threadGone && !threadLoading && (screen === "thread" || screen === "diffs") && !remoteState.threads.some((t) => t.id === activeThreadId)) void loadThread(activeThreadId, true);
  }

  async function loadThread(id: string, silent = false) {
    const seq = ++loadThreadSeq;
    if (!silent) {
      threadLoading = true;
      threadError = "";
    }
    try {
      const detail = await getThread(id);
      if (seq !== loadThreadSeq || activeThreadId !== id) return;
      threadEntries = detail.entries ?? [];
      threadGates = detail.gates ?? [];
      threadParent = detail.parent ?? null;
      threadChildren = detail.children ?? [];
      threadError = "";
      if (detail.thread) {
        const nextSum = normalizeThreadSummary(detail.thread);
        let pendingGates = remoteState.pendingGates;
        if (!nextSum.pending && nextSum.status !== "asking") {
          pendingGates = pendingGates.filter((g) => g.threadId !== nextSum.id);
        }
        const gateCount = pendingGates.filter((g) => g.threadId === nextSum.id).length;
        if (gateCount > 0 && !nextSum.pending) {
          nextSum.pending = true;
          nextSum.pendingGates = Math.max(nextSum.pendingGates ?? 0, gateCount);
        }
        const idx = remoteState.threads.findIndex((x) => x.id === nextSum.id);
        const list = [...remoteState.threads];
        if (idx >= 0) list[idx] = nextSum;
        else list.unshift(nextSum);
        remoteState = { ...remoteState, threads: list, pendingGates };
      }
    } catch (err) {
      if (seq !== loadThreadSeq || activeThreadId !== id) return;
      if (err instanceof ApiError && err.status === 423) {
        wipeSessionState("locked");
      } else if (err instanceof ApiError && err.status === 401) {
        wipeSessionState("pair", "Session ended. Pair again to reconnect.");
      } else if (err instanceof ApiError && err.status === 404) {
        threadGone = true;
        threadError = "This thread is no longer available. It may have been deleted, or belongs to another project.";
      } else if (!silent) {
        threadError = err instanceof Error ? err.message : "Could not load thread.";
      }
    } finally {
      if (seq === loadThreadSeq && activeThreadId === id) {
        threadLoading = false;
      }
    }
  }

  async function enterAuthedSession(device: DeviceInfo) {
    me = device;
    if (device.locked) {
      wipeSessionState("locked");
      return;
    }
    await refreshState();
    if (!me) return; // it was locked or ended meanwhile
    pairError = "";
    threadDrafts = { ...keptDrafts(), ...threadDrafts };
    newThreadText ||= keptBegun;
    startSocket();
    const was = remoteState.threads.find((t) => t.id === keptThread)?.id;
    keptThread = "";
    if (!was) { screen = "home"; return; }
    goneOnFrom("");
    activeThreadId = was;
    screen = "thread";
    await loadThread(was);
  }

  function schedulePoll() {
    if (pollTimer !== null) window.clearTimeout(pollTimer);
    if (!pendingId || !pollToken || screen !== "waiting") return;
    pollTimer = window.setTimeout(async () => {
      try {
        const res = await getPairStatus(pendingId, pollToken);
        pairError = "";
        if (res.state === "pending") {
          schedulePoll();
          return;
        }
        if (res.state === "approved") {
          if (res.token) setSessionToken(res.token);
          clearPending();
          initialPairCode = "";
          const device = res.device ?? (await getMe());
          await enterAuthedSession(device);
          return;
        }
        clearPending();
        initialPairCode = "";
        pairError =
          res.state === "denied"
            ? "Pairing request was denied on your computer."
            : "Pairing code expired. Start pairing again on your computer.";
        screen = "pair";
      } catch (err) {
        if (err instanceof ApiError && err.status === 423) {
          wipeSessionState("locked");
          return;
        }
        if (err instanceof ApiError && (err.status === 404 || err.status === 401 || err.status === 410)) {
          clearPending();
          initialPairCode = "";
          pairError = "Pairing request expired or was cancelled.";
          screen = "pair";
          return;
        }
        pairError = err instanceof Error ? err.message : "Checking approval status…";
        schedulePoll();
      }
    }, 1500);
  }

  async function boot(keepLocked = false) {
    if (keepLocked) {
      pairBusy = true;
    } else {
      screen = "loading";
    }
    pairError = "";
    try {
      const health = await getHealth();
      pairingOpen = !!health.pairingOpen;
      conn = "live";
      if (health.locked) {
        pairBusy = false;
        if (screen === "locked") return;
        wipeSessionState("locked");
        return;
      }
    } catch {
      conn = "offline";
      pairBusy = false;
      if (!keepLocked) screen = "away";
      return;
    }

    try {
      const device = await getMe();
      clearPending();
      pairBusy = false;
      await enterAuthedSession(device);
      return;
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        pairBusy = false;
        if (keepLocked) return;
        wipeSessionState("locked");
        return;
      }
      if (!(err instanceof ApiError && (err.status === 401 || err.status === 403))) { // that says nothing about being paired
        pairBusy = false;
        if (!keepLocked) screen = "away";
        return;
      }
    }

    pairBusy = false;

    const saved = loadPending();
    if (saved) {
      if (saved.exp > 0 && saved.exp <= Date.now()) {
        clearPending();
      } else {
        pendingId = saved.id;
        pollToken = saved.token;
        pairExpiresAt = saved.exp;
        screen = "waiting";
        schedulePoll();
        return;
      }
    }

    screen = "pair";
  }

  // While the person can only wait, or has to do something on the computer first, this looks whether that is over.
  $effect(() => {
    if (screen !== "away" && screen !== "locked" && screen !== "pair") return;
    const at = screen;
    let asks = false;
    const look = async () => {
      if (asks || pairBusy || document.hidden) return;
      asks = true;
      try {
        const health = await getHealth();
        if (screen !== at) return;
        conn = "live";
        pairingOpen = !!health.pairingOpen;
        if (at === "away") await boot(true);
        else if (at === "locked" && !health.locked) await boot(true);
        else if (at === "pair" && health.locked) wipeSessionState("locked");
      } catch {
        if (screen === at) conn = "offline";
      } finally {
        asks = false;
      }
    };
    const timer = window.setInterval(() => void look(), 4000);
    window.addEventListener("online", look);
    return () => { window.clearInterval(timer); window.removeEventListener("online", look); };
  });

  function consumeLinkCode() {
    if (didStripUrl) return;
    didStripUrl = true;
    const hashParams = new URLSearchParams(
      location.hash.startsWith("#") ? location.hash.slice(1) : location.hash,
    );
    const searchParams = new URLSearchParams(location.search);
    const raw = hashParams.get("code") ?? searchParams.get("code") ?? "";
    if (!raw && !hashParams.has("code") && !searchParams.has("code")) return;
    try {
      window.history.replaceState(null, "", location.pathname);
    } catch {
      // ignore
    }
    const sanitized = raw
      .toUpperCase()
      .replace(/[IL]/g, "1")
      .replace(/O/g, "0")
      .replace(/[^0-9A-HJ-KM-NP-TV-Z]/g, "")
      .slice(0, 8);
    if (sanitized) initialPairCode = sanitized;
  }

  async function resyncOnResume(forceReconnect = false) {
    if (screen !== "home" && screen !== "thread" && screen !== "diffs") return;
    await probeAuth();
    if (screen !== "home" && screen !== "thread" && screen !== "diffs") return;
    const needsReconnect = forceReconnect || conn !== "live" || !socket;
    if (needsReconnect) {
      clearResumeFallback();
      // Fallback HTTP sync if WS reconnect stalls or fails to open promptly.
      resumeFallbackTimer = window.setTimeout(() => {
        resumeFallbackTimer = null;
        if (screen !== "home" && screen !== "thread" && screen !== "diffs") return;
        void refreshState();
        if (activeThreadId && (screen === "thread" || screen === "diffs")) {
          void loadThread(activeThreadId, true);
        }
      }, 2500);
      if (socket) socket.reconnectNow();
      else startSocket();
      return;
    }
    void refreshState();
    if (activeThreadId && (screen === "thread" || screen === "diffs")) {
      void loadThread(activeThreadId, true);
    }
  }

  $effect(() => {
    consumeLinkCode();
    void boot();

    const onPageShow = (e: PageTransitionEvent) => {
      if (e.persisted) void resyncOnResume(true);
    };
    const onVisibility = () => {
      if (document.visibilityState === "hidden") {
        keep(); // a phone may end it without a word
        clearResumeFallback();
        hiddenAt = Date.now();
        return;
      }
      const longHidden = hiddenAt > 0 && Date.now() - hiddenAt > 20000;
      hiddenAt = 0;
      void resyncOnResume(longHidden);
    };
    const onSwUpdate = () => {
      updateReady = true;
    };
    window.addEventListener("pagehide", keep);
    window.addEventListener("pageshow", onPageShow);
    window.addEventListener("weft-sw-update", onSwUpdate);
    document.addEventListener("visibilitychange", onVisibility);

    return () => {
      window.removeEventListener("pagehide", keep);
      window.removeEventListener("pageshow", onPageShow);
      window.removeEventListener("weft-sw-update", onSwUpdate);
      document.removeEventListener("visibilitychange", onVisibility);
      clearResumeFallback();
      stopSocket();
      if (pollTimer !== null) window.clearTimeout(pollTimer);
      if (entriesRefreshTimer !== null) window.clearTimeout(entriesRefreshTimer);
      revokeAllDraftAttachments();
    };
  });

  async function handlePair(code: string, label: string) {
    pairBusy = true;
    pairError = "";
    try {
      const res = await submitPair(code, label);
      initialPairCode = "";
      pendingId = res.pendingId;
      pollToken = res.pollToken;
      pairExpiresAt = toMillis(res.expiresAt);
      savePending(pendingId, pollToken, pairExpiresAt);
      screen = "waiting";
      schedulePoll();
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        wipeSessionState("locked");
      } else if (err instanceof ApiError && err.status === 429) {
        pairError = "Too many attempts. Start a new pairing code on your computer.";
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
    initialPairCode = "";
    pairError = "";
    screen = "pair";
  }

  /** Home is where the person left it. */
  let homeTop = 0;
  const whereItWas = (node: HTMLElement) => void (node.scrollTop = homeTop);

  async function openThread(id: string, back = false) {
    const from = screen === "thread" || screen === "diffs" ? activeThreadId : "";
    const covered = showDrawer || showNewThread; // that slides away, and shows the thread behind it
    showDrawer = false;
    ensureDraftKey(id);
    if (!back && from !== id) goneOnFrom(from);
    const mine = ++openings;
    const change = () => {
      if (mine !== openings) return; // another one was chosen meanwhile
      remember();
      const had = seenThreads.get(id);
      diffTargetFile = "";
      activeThreadId = id;
      threadEntries = had?.entries ?? [];
      threadGates = had?.gates ?? [];
      threadParent = had?.parent ?? null;
      threadChildren = had?.children ?? [];
      threadError = "";
      threadGone = false;
      loaded = loadThread(id, !!had);
    };
    let loaded: Promise<void> | undefined;
    if (covered || (back && wasSwiped()) || from === id) { change(); screen = "thread"; }
    else await new Promise<void>((done) => pull(back ? "back" : "on", () => { change(); if (mine === openings) screen = "thread"; done(); }));
    await loaded;
  }
  let openings = 0;

  // The threads that the person looked at last. Each is there at once when they come back, while it is read again.
  const seenThreads = new Map<string, { entries: RemoteEntry[]; gates: RemoteGate[]; parent: typeof threadParent; children: typeof threadChildren }>();
  function remember() {
    if (!activeThreadId || !threadEntries.length || threadGone) return;
    seenThreads.delete(activeThreadId);
    seenThreads.set(activeThreadId, { entries: threadEntries, gates: threadGates, parent: threadParent, children: threadChildren });
    if (seenThreads.size > 8) seenThreads.delete(seenThreads.keys().next().value!);
  }

  async function handleStopChild(childId: string): Promise<void> {
    await stopThread(childId);
    if (activeThreadId) await loadThread(activeThreadId, true);
    void refreshState();
  }

  function handleJumpToGate(gate: RemoteGate) {
    if (gate.threadId) void openThread(gate.threadId);
  }

  /** Only what the computer has done is said to be done. */
  async function confirmed(what: () => Promise<unknown>, next: "locked" | "pair", not: string) {
    sheetBusy = true;
    sheetError = "";
    try {
      await what();
    } catch (err) {
      const over = err instanceof ApiError && (err.status === 401 || err.status === 423);
      if (!over) {
        sheetError = `${not} ${err instanceof Error ? err.message : ""}`.trim();
        return;
      }
      if (err.status === 423) next = "locked";
    } finally {
      sheetBusy = false;
    }
    wipeSessionState(next, "", next === "pair");
  }
  const handleConfirmLock = () => confirmed(lockRemote, "locked", "Remote access is not locked.");
  const handleConfirmLogout = () => confirmed(logoutRemote, "pair", "You are not signed out.");

  function requestProjectSwitch(proj: RemoteProject) {
    if (!canSwitchProject) return;
    if (remoteState.project?.folder === proj.folder) {
      showProjects = false;
      return;
    }
    if (currentHasRunning) {
      pendingSwitch = proj;
      showDrawer = false;
      showProjects = true;
      return;
    }
    void commitProjectSwitch(proj);
  }

  /** What is said at the top of a long list is brought into sight. */
  const inSightOf = (node: HTMLElement) => void tick().then(() => { node.scrollIntoView({ block: "nearest" }); node.querySelector<HTMLElement>("button")?.focus(); });

  function cancelFolderBrowse() {
    folderAbort?.abort();
    folderAbort = null;
    folderLoading = false;
  }

  async function commitProjectSwitch(proj: RemoteProject) {
    switchingProject = true;
    homeError = "";
    switchError = "";
    try {
      const next = await openProject(proj.folder);
      loadThreadSeq++;
      refreshStateSeq++;
      remoteState = {
        project: next.project ?? proj,
        projects: next.projects ?? remoteState.projects,
        agents: next.agents ?? remoteState.agents,
        threads: (next.threads ?? []).map(normalizeThreadSummary),
        pendingGates: next.pendingGates ?? [],
        appRunning: !!next.appRunning,
      };
      pendingSwitch = null;
      cancelFolderBrowse();
      showFolderBrowse = false;
      showProjects = false;
      showDrawer = false;
      drawerSearch = "";
      activeThreadId = "";
      diffTargetFile = "";
      homeTop = 0;
      screen = "home";
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        wipeSessionState("locked");
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        wipeSessionState("pair", "Session ended. Pair again to reconnect.");
        return;
      }
      if (err instanceof ApiError && err.status === 409) {
        void refreshState();
      }
      const msg = err instanceof Error ? err.message : "Could not open project.";
      homeError = msg;
      switchError = msg;
      if (screen !== "home") { // it is said where another project can be chosen
        showDrawer = false;
        showFolderBrowse = false;
        showProjects = true;
      }
    } finally {
      switchingProject = false;
    }
  }

  async function openFolderBrowser(dir = "") {
    folderAbort?.abort();
    const ac = new AbortController();
    folderAbort = ac;
    showFolderBrowse = true;
    folderLoading = true;
    folderError = "";
    createFolderError = "";
    switchError = "";
    folderLastDir = dir;
    try {
      const next = await listFolders(dir, ac.signal);
      if (folderAbort !== ac) return;
      folderState = next;
    } catch (err) {
      if (ac.signal.aborted || folderAbort !== ac) return;
      if (err instanceof ApiError && err.status === 423) {
        wipeSessionState("locked");
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        wipeSessionState("pair", "Session ended. Pair again to reconnect.");
        return;
      }
      folderError = err instanceof Error ? err.message : "Could not load folders.";
    } finally {
      if (folderAbort === ac) {
        folderAbort = null;
        folderLoading = false;
      }
    }
  }

  async function handleOpenBrowsedFolder(folderPath: string) {
    if (!canSwitchProject || switchingProject) return;
    const base = folderPath.split("/").filter(Boolean).pop() || folderPath;
    showFolderBrowse = false;
    requestProjectSwitch({ folder: folderPath, name: base });
  }

  async function handleCreateFolderProject(e: SubmitEvent) {
    e.preventDefault();
    const name = newFolderName.trim();
    if (!canPrompt || !folderState?.current || !name || creatingFolder) return;
    creatingFolder = true;
    createFolderError = "";
    try {
      const next = await createProject(folderState.current, name);
      loadThreadSeq++;
      refreshStateSeq++;
      remoteState = {
        project: next.project ?? null,
        projects: next.projects ?? [],
        agents: next.agents ?? [],
        threads: (next.threads ?? []).map(normalizeThreadSummary),
        pendingGates: next.pendingGates ?? [],
        appRunning: !!next.appRunning,
      };
      newFolderName = "";
      showFolderBrowse = false;
      showProjects = false;
      showDrawer = false;
      drawerSearch = "";
      pendingSwitch = null;
      activeThreadId = "";
      diffTargetFile = "";
      homeTop = 0;
      screen = "home";
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        wipeSessionState("locked");
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        wipeSessionState("pair", "Session ended. Pair again to reconnect.");
        return;
      }
      if (err instanceof ApiError && err.status === 409) {
        void refreshState();
      }
      createFolderError = err instanceof Error ? err.message : "Could not create project folder.";
    } finally {
      creatingFolder = false;
    }
  }

  async function handleCreateThread(e: SubmitEvent) {
    e.preventDefault();
    const text = newThreadText.trim();
    if (!canPrompt || newThreadBusy) return;
    newThreadBusy = true;
    newThreadError = "";
    try {
      const res = await createThread(
        { ...(text ? { text } : {}), ...(newThreadAgentId ? { agentId: newThreadAgentId } : {}) },
        newThreadKey,
      );
      newThreadText = "";
      newThreadKey = newIdempotencyKey();
      newThreadFailed = false;
      const newId = res.id || res.thread?.id;
      if (newId && text) justSent(newId, text);
      await refreshState();
      // The sheet leaves over the new thread, not over Home.
      const opening = newId ? openThread(newId) : undefined;
      showNewThread = false;
      await opening;
      void focusOn(".composer textarea");
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        wipeSessionState("locked");
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        wipeSessionState("pair", "Session ended. Pair again to reconnect.");
        return;
      }
      newThreadFailed = true;
      if (err instanceof ApiError && err.status === 409) {
        void refreshState();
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

<svelte:window onkeydown={handleGlobalKey} />

<div class="app-root" class:has-update={updateReady}>
{#if updateReady}
  <div class="update-bar" role="status">
    <span>{withPhotos ? "Update ready. Add your photos again after it." : "Update ready"}</span>
    <button class="update-reload" type="button" onclick={reload}>Reload</button>
  </div>
{/if}

<div class="frame">
{#if threadsShown && (screen === "home" || screen === "thread" || screen === "diffs")}
  <aside class="drawer stays" aria-label="Navigation" use:yields transition:slide={{ from: "left", now: jumps }}>{@render threadsList(true)}</aside>
{/if}
<div class="stage" use:glides={() => jumps}>
{#if screen === "loading"}
  <div class="boot-screen">
    <i aria-hidden="true" class="codicon codicon-loading codicon-modifier-spin"></i>
    <span>Connecting to weft…</span>
  </div>
{:else if screen === "pair" || screen === "waiting" || screen === "locked" || screen === "away"}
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
    onretry={() => void boot(screen === "locked" || screen === "away")}
  />
{:else if screen === "diffs" && activeThreadId && !wide.current}
  {@render changes(false)}
{:else if (screen === "thread" || screen === "diffs") && activeThreadId}
  <ThreadView
    thread={activeThread ?? { id: activeThreadId, title: "Thread", status: threadLoading ? "starting" : "idle", updated: "" }}
    entries={threadEntries}
    gates={threadGates}
    parent={threadParent}
    children={threadChildren}
    scope={me?.scope ?? "read"}
    projectFolder={remoteState.project?.folder ?? ""}
    allowScreenshots={!!me?.allowScreenshots}
    {agents}
    {conn}
    drawerOpen={showDrawer}
    {threadError}
    loading={threadLoading}
    gone={threadGone}
    draft={currentDraftState.draft}
    attachments={currentDraftState.attachments}
    files={currentDraftState.files}
    idempotencyKey={currentDraftState.idempotencyKey}
    onDraftChange={(tid, txt) => updateThreadDraft(tid, txt)}
    onAttachmentsChange={(tid, list) => updateThreadAttachments(tid, list)}
    onAppendAttachments={(tid, added) => appendThreadAttachments(tid, added)}
    onFilesChange={(tid, list) => updateThreadFiles(tid, list)}
    onAppendFiles={(tid, added) => appendThreadFiles(tid, added)}
    onRotateIdempotencyKey={(tid) => rotateThreadKey(tid)}
    onback={goHome}
    ondiffs={(filePath) => {
      diffTargetFile = filePath ?? "";
      if (screen === "diffs" && !filePath) return closeChanges(); // the same button closes what stands beside the thread
      goTo("diffs", "on");
    }}
    {threadsShown}
    news={news.length}
    newsAsks={news.some((n) => n.asks)}
    oncloseDiffs={closeChanges}
    onopenDrawer={openMenu}
    onopenProjects={() => {
      pendingSwitch = null;
      showProjects = true;
    }}
    onnewThreadWithAgent={(agentId) => {
      if (newThreadAgentId !== agentId) {
        newThreadAgentId = agentId;
        newThreadKey = newIdempotencyKey();
      }
      newThreadError = "";
      newThreadFailed = false;
      if (wide.current) newThread();
      else showNewThread = true;
    }}
    onlockRequest={() => {
      sheetError = "";
      showLockConfirm = true;
    }}
    onthreadUpdated={replaceThreadSummary}
    onrefresh={() => {
      void loadThread(activeThreadId, true);
      void refreshState();
    }}
    onlocked={() => wipeSessionState("locked")}
    onunauthorized={() => wipeSessionState("pair", "Session ended. Pair again to reconnect.")}
    onreconnect={() => socket?.reconnectNow()}
    onopenThread={(tid) => void openThread(tid)}
    onstopChild={handleStopChild}
  />
{:else}
  <div class="home-shell" inert={showDrawer ? true : undefined}>
    <header class="home-bar">
      {#if threadsShown}<span class="no-menu"></span>{:else}<button
        class="icon-btn bell"
        type="button"
        aria-label={news.length ? `Open menu, ${news.length} new` : "Open menu"}
        title="Menu"
        onclick={openMenu}
      >
        <i aria-hidden="true" class="codicon codicon-menu"></i>
        {@render count()}
      </button>{/if}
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
        <span class="proj-name" title={remoteState.project?.name || (stateKnown ? "No project" : "")}>
          {remoteState.project?.name || (stateKnown ? "No project" : "")}
        </span>
        <i aria-hidden="true" class="codicon codicon-chevron-down"></i>
      </button>

      {#if !threadsShown}<span class="conn-chip {conn}" role="status" aria-label="Connection: {connLabel}" title="Connection: {connLabel}">
        <span class="dot" aria-hidden="true"></span>
        <span class="conn-text">{connLabel}</span>
      </span>

      <button
        class="icon-btn lock-btn"
        type="button"
        aria-label="Lock remote access"
        title="Lock"
        onclick={() => {
          sheetError = "";
          showLockConfirm = true;
        }}
      >
        <i aria-hidden="true" class="codicon codicon-lock"></i>
      </button>{/if}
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
            Waiting for your answer{firstPendingGate.threadTitle ? ` · ${firstPendingGate.threadTitle}` : ""}
          {:else}
            {totalPendingGates} questions wait for your answer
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

    <main class="thread-list-wrap" use:whereItWas onscroll={(e) => (homeTop = e.currentTarget.scrollTop)}>
      {#if begins}
        <section class="begins" aria-label="New thread">
          <h1>What should the agent do in {remoteState.project?.name}?</h1>
          {@render newForm(true)}
        </section>
      {/if}
      {#if !threadsShown || !begins}<div class="list-head">
        <h2>Threads</h2>
        {#if canPrompt && !begins && remoteState.project}
          <button
            class="btn btn-primary new-btn"
            type="button"
            onclick={openNewThreadSheet}
          >
            <i aria-hidden="true" class="codicon codicon-add"></i>
            <span>New thread</span>
          </button>
        {/if}
      </div>

      {#if !remoteState.threads.length}
        <div class="empty-threads">
          {#if !stateKnown}<p>{homeError ? "" : "Loading…"}</p>
          {:else if remoteState.project}<p>No threads in this project yet.</p>
          {:else}
            <p>No project is open on your computer.</p>
            {#if canSwitchProject}<button class="btn btn-primary" type="button" onclick={() => { pendingSwitch = null; showProjects = true; }}>Open a project</button>{/if}
          {/if}
        </div>
      {:else}
        <ul class="thread-list">
          {#each remoteState.threads as t (t.id)}
            {@const pending =
              pendingCountFor(t.id) > 0 ||
              (typeof t.pending === "number" ? t.pending > 0 : !!t.pending) ||
              t.status === "asking"}
            <li>
              <button class="thread-row" type="button" onclick={() => openThread(t.id)}>
                <StatusDot status={t.status} />
                <div class="row-main">
                  <div class="row-title" title={t.title || "Untitled thread"}>{t.title || "Untitled thread"}</div>
                  {#if t.focus || t.step}
                    <div class="row-sub" title={t.focus || t.step}>{t.focus || t.step}</div>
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
                  {#if pending || isNew(t)}
                    <span class="unread-dot" class:ask={pending} role="img" aria-label={pending ? "Pending approval" : "Unread"}></span>
                  {/if}
                  <span class="age mono">{formatAge(t.updated)}</span>
                </div>
              </button>
            </li>
          {/each}
        </ul>
      {/if}{/if}
    </main>

    <footer class="home-foot">
      <div class="foot-left">
        <span class="device-label" title={me?.label || "Paired device"}>
          <i aria-hidden="true" class="codicon codicon-shield"></i>
          <span>{me?.label || "Paired device"}</span>
        </span>
        {#if me}
          <span class="pill scope-pill">{scopeLabel(me.scope)}</span>
        {/if}
      </div>
      <button class="btn btn-ghost signout-btn" type="button" onclick={() => {
        sheetError = "";
        showLogoutConfirm = true;
      }}>
        Sign out
      </button>
    </footer>
  </div>
{/if}

</div>
{#if screen === "diffs" && activeThreadId && wide.current}
  <aside class="beside" aria-label="Changes" use:yields transition:slide={{ from: "right", now: jumps }}>{@render changes(true)}</aside>
{/if}
</div>

{#snippet changes(beside: boolean)}
  <DiffView
    {beside}
    threadId={activeThreadId}
    threadTitle={activeThread?.title ?? ""}
    initialFile={diffTargetFile}
    allowScreenshots={!!me?.allowScreenshots}
    {conn}
    onback={() => {
      closeChanges();
      void focusOn(".changes-btn");
    }}
    onrefresh={() => {
      void loadThread(activeThreadId, true);
      void refreshState();
    }}
    onlocked={() => wipeSessionState("locked")}
    onunauthorized={() => wipeSessionState("pair", "Session ended. Pair again to reconnect.")}
    onreconnect={() => socket?.reconnectNow()}
  />
{/snippet}

{#snippet newForm(open: boolean)}
      <form class="new-form" class:open onsubmit={handleCreateThread}>
        {#if agents.length > 0}
          <span class="new-agent-lbl" id="new-thread-agent-lbl">Agent</span>
          <div class="new-agent-list" role="radiogroup" aria-labelledby="new-thread-agent-lbl">
            {#each agents as ag (ag.id)}
              {@const selected = newThreadAgentId === ag.id}
              <button
                class="new-agent-row"
                class:selected
                type="button"
                role="radio"
                aria-checked={selected}
                disabled={newThreadBusy}
                onclick={() => {
                  if (newThreadAgentId !== ag.id) {
                    newThreadAgentId = ag.id;
                    newThreadKey = newIdempotencyKey();
                    newThreadFailed = false;
                  }
                }}
              >
                <i aria-hidden="true" class="codicon codicon-hubot"></i>
                <span class="new-agent-name">
                  {ag.name}{#if ag.isDefault}&nbsp;<span class="new-agent-default">(default)</span>{/if}
                </span>
                <i aria-hidden="true" class="codicon codicon-check new-agent-check" class:off={!selected}></i>
              </button>
            {/each}
          </div>
        {:else if stateKnown}
          <p class="sheet-note">There is no agent yet. Add one in weft on your computer, in Settings › Agents.</p>
        {/if}
        {#if !open}<label for="new-thread-prompt">Prompt (optional)</label>{/if}
        <textarea
          id="new-thread-prompt"
          data-first
          bind:this={() => askEl, (el) => { if (open) askEl = el ?? undefined; }}
          aria-label={open ? "What should the agent do?" : undefined}
          onkeydown={(e) => { if (open && e.key === "Enter" && !e.shiftKey && !e.isComposing && !touches.current) { e.preventDefault(); e.currentTarget.form?.requestSubmit(); } }}
          class="text-input new-textarea"
          rows="4"
          placeholder={open ? "Describe a change, or start without words to choose a model or files first" : "Optional — leave blank to pick model or files first"}
          bind:value={newThreadText}
          oninput={() => {
            if (!newThreadText.trim() || newThreadFailed) {
              newThreadKey = newIdempotencyKey();
              newThreadFailed = false;
            }
          }}
          disabled={newThreadBusy}
        ></textarea>
        {#if newThreadError}
          <p class="sheet-err" role="alert">{newThreadError}</p>
        {/if}
        <div class="sheet-actions">
          {#if !open}<button class="btn" type="button" onclick={() => (showNewThread = false)} disabled={newThreadBusy}>
            Cancel
          </button>{/if}
          <button class="btn btn-primary" type="submit" disabled={newThreadBusy || !agents.length}>
            {newThreadBusy ? "Starting…" : "Start thread"}
          </button>
        </div>
      </form>
{/snippet}

{#snippet count()}{#if news.length}<span class="bell-n" class:asks={news.some((n) => n.asks)} aria-hidden="true">{news.length > 9 ? "9+" : news.length}</span>{/if}{/snippet}

{#snippet threadsList(stays: boolean)}
      <div class="drawer-head">
        <span class="drawer-brand">weft</span>
        <span class="conn-chip {conn}" role="status" aria-label="Connection: {connLabel}" title="Connection: {connLabel}">
          <span class="dot" aria-hidden="true"></span>
          <span>{connLabel}</span>
        </span>
        <button
          class="icon-btn bell"
          type="button"
          popovertarget="news"
          aria-label={news.length ? `Notifications, ${news.length} new` : "Notifications"}
          title="Notifications"
        >
          <i aria-hidden="true" class="codicon codicon-bell"></i>
          {@render count()}
        </button>
        <div id="news" class="news" popover="auto" role="group" aria-label="Notifications" bind:this={newsEl} tabindex="-1" ontoggle={(e) => (newsOpen = e.newState === "open")}>
          <div class="news-head">
            <h2>Notifications</h2>
            {#if news.some((n) => !n.asks)}<button class="retry-link" type="button" onclick={() => { sees(remoteState.threads.filter(isNew).map((t) => t.id)); newsEl?.focus(); }}>Mark as read</button>{/if}
          </div>
          {#each news as n (n.key)}
            <button class="news-row" type="button" onclick={() => { newsEl?.hidePopover(); showDrawer = false; n.open(); }}>
              <i aria-hidden="true" class="codicon codicon-{n.icon}" class:asks={n.asks}></i>
              <span class="news-main"><b>{n.what}</b><span>{n.where}</span></span>
              {#if n.age}<span class="age mono">{n.age}</span>{/if}
            </button>
          {:else}
            <p class="drawer-empty">Nothing waits for you.</p>
          {/each}
        </div>
        <button
          class="icon-btn"
          type="button"
          aria-label={stays ? "Hide the threads" : "Close menu"}
          title={stays ? "Hide the threads" : undefined}
          onclick={() => (stays ? showThreads(false) : (showDrawer = false))}
        >
          <i aria-hidden="true" class="codicon codicon-{stays ? 'layout-sidebar-left' : 'close'}"></i>
        </button>
      </div>

      {#if stays && canPrompt && remoteState.project}
        <button class="drawer-item begin" class:current={screen === "home"} type="button" onclick={newThread}>
          <i aria-hidden="true" class="codicon codicon-add"></i>
          <span class="drawer-item-name">New thread</span>
        </button>
      {/if}
      <div class="drawer-scroll">
        {#if !drawerSearch.trim()}<section class="drawer-sec" aria-label="Projects">
          <div class="drawer-label">Projects</div>
          <ul class="drawer-list">
            {#each drawerProjects as proj (proj.folder)}
              {@const current = remoteState.project?.folder === proj.folder}
              <li>
                <button
                  class="drawer-item"
                  class:current
                  type="button"
                  disabled={!canSwitchProject && !current}
                  onclick={() => {
                    showDrawer = false;
                    requestProjectSwitch(proj);
                  }}
                >
                  <i aria-hidden="true" class="codicon codicon-{current ? 'folder-opened' : 'folder'}"></i>
                  <span class="drawer-item-name">{proj.name}</span>
                  {#if proj.asking}
                    <StatusDot status="asking" label="Asking" />
                  {:else if current}
                    <i aria-hidden="true" class="codicon codicon-check drawer-mark"></i>
                  {/if}
                </button>
              </li>
            {/each}
            {#if canSwitchProject}
              <li>
                <button
                  class="drawer-item muted"
                  type="button"
                  onclick={() => {
                    showDrawer = false;
                    pendingSwitch = null;
                    showProjects = true;
                  }}
                >
                  <i aria-hidden="true" class="codicon codicon-new-folder"></i>
                  <span class="drawer-item-name">{canPrompt ? "Open or create project…" : "All projects…"}</span>
                </button>
              </li>
            {/if}
          </ul>
        </section>{/if}

        <section class="drawer-sec" aria-label="Recent threads">
          <div class="drawer-label">Recents</div>
          {#if !drawerThreads.length}
            <p class="drawer-empty">{drawerSearch.trim() ? "No matching threads." : "No threads yet."}</p>
          {:else}
            <ul class="drawer-list">
              {#each drawerThreads as t (t.id)}
                {@const isActive = (screen === "thread" || screen === "diffs") && t.id === activeThreadId}
                {@const pending =
                  pendingCountFor(t.id) > 0 ||
                  (typeof t.pending === "number" ? t.pending > 0 : !!t.pending) ||
                  t.status === "asking"}
                <li>
                  <button
                    class="drawer-item"
                    class:current={isActive}
                    type="button"
                    onclick={() => void openThread(t.id)}
                  >
                    <span class="drawer-item-name">{t.title || "Untitled thread"}</span>
                    {#if pending}
                      <StatusDot status="asking" label="Pending approval" />
                    {:else if t.status === "working" || t.status === "starting" || t.status === "checking" || t.status === "broken" || t.status === "signin"}
                      <StatusDot status={t.status} />
                    {:else}
                      {#if isNew(t)}<span class="unread-dot" role="img" aria-label="Unread"></span>{/if}
                      <span class="age mono">{formatAge(t.updated)}</span>
                    {/if}
                  </button>
                </li>
              {/each}
            </ul>
          {/if}
        </section>
      </div>

      <div class="drawer-foot">
        <button
          class="icon-btn lock-btn"
          type="button"
          aria-label="Lock remote access"
          title="Lock"
          onclick={() => {
            showDrawer = false;
            sheetError = "";
            showLockConfirm = true;
          }}
        >
          <i aria-hidden="true" class="codicon codicon-lock"></i>
        </button>
        <input
          class="text-input drawer-search"
          type="search"
          placeholder="Search threads…"
          aria-label="Search threads"
          bind:value={drawerSearch}
        />
        {#if canPrompt && !stays && remoteState.project}
          <button
            class="btn btn-primary drawer-new"
            type="button"
            aria-label="New thread"
            title="New thread"
            onclick={openNewThreadSheet}
          >
            <i aria-hidden="true" class="codicon codicon-add"></i>
          </button>
        {/if}
      </div>
{/snippet}

{#if showDrawer && (screen === "home" || screen === "thread" || screen === "diffs")}
  <div class="drawer-layer" role="dialog" aria-modal="true" aria-label="Navigation" use:setupDrawer>
    <button
      class="drawer-backdrop"
      type="button"
      tabindex="-1"
      aria-label="Close menu"
      onclick={() => (showDrawer = false)}
      transition:fade={{ duration: still() ? 0 : TIME }}
    ></button>
    <aside class="drawer" transition:slide={{ from: "left" }}>
      {@render threadsList(false)}
    </aside>
  </div>
{/if}

{#if showProjects && (screen === "home" || screen === "thread" || screen === "diffs")}
    <MobileSheet
      label={showFolderBrowse ? "Open or create folder" : "Switch project"}
      at={showFolderBrowse}
      onback={showFolderBrowse ? () => { cancelFolderBrowse(); showFolderBrowse = false; folderError = ""; createFolderError = ""; } : undefined}
      onclose={() => {
        cancelFolderBrowse();
        showProjects = false;
        showFolderBrowse = false;
        pendingSwitch = null;
        homeError = "";
        folderError = "";
        createFolderError = "";
        switchError = "";
      }}
    >
      {#if showFolderBrowse}
        <div class="folder-browser">
          <div class="folder-bar">
            {#if folderState?.canGoUp && folderState.parent}<button
              class="btn"
              type="button"
              onclick={() => {
                if (folderState?.parent) void openFolderBrowser(folderState.parent);
              }}
            >
              <i aria-hidden="true" class="codicon codicon-arrow-left"></i>
              <span>Up</span>
            </button>{/if}
            <span class="folder-cur mono" title={folderState?.current ?? ""}><bdi>{folderState?.current ?? "…"}</bdi></span>
          </div>
          {#if folderError}
            <p class="sheet-err" role="alert">{folderError}</p>
            {#if !folderLoading}
              <div class="sheet-actions">
                <button class="btn" type="button" onclick={() => void openFolderBrowser(".")}>Home folder</button>
                <button class="btn btn-primary" type="button" onclick={() => void openFolderBrowser(folderLastDir)}>Retry</button>
              </div>
            {/if}
          {/if}
          {#if folderLoading && !folderState}
            <p class="sheet-note later">Loading folders…</p>
          {:else if folderState && !folderState.entries.length}
            <p class="sheet-note">No subfolders here.</p>
          {:else if folderState}
            <ul class="proj-list">
              {#each folderState.entries as ent (ent.path)}
                <li>
                  <button
                    class="proj-row"
                    type="button"
                    disabled={folderLoading}
                    onclick={() => void openFolderBrowser(ent.path)}
                  >
                    <i aria-hidden="true" class="codicon codicon-folder"></i>
                    <div class="proj-row-text">
                      <span class="proj-row-name" title={ent.name}>{ent.name}</span>
                    </div>
                    <i aria-hidden="true" class="codicon codicon-chevron-right"></i>
                  </button>
                </li>
              {/each}
            </ul>
          {/if}
          {#if folderState?.current}
            <div class="sheet-actions">
              <button
                class="btn btn-primary"
                type="button"
                disabled={switchingProject || folderLoading}
                onclick={() => folderState && handleOpenBrowsedFolder(folderState.current)}
              >
                Open this folder
              </button>
            </div>
          {/if}
          {#if canPrompt && folderState?.current}
            <form class="new-folder-form" onsubmit={handleCreateFolderProject}>
              <label for="new-folder-name">New project folder here</label>
              <div class="new-folder-row">
                <input
                  id="new-folder-name"
                  class="text-input folder-input"
                  type="text"
                  placeholder="my-new-app"
                  bind:value={newFolderName}
                  disabled={creatingFolder}
                />
                <button
                  class="btn btn-primary"
                  type="submit"
                  disabled={!newFolderName.trim() || creatingFolder}
                >
                  {creatingFolder ? "Creating…" : "Create"}
                </button>
              </div>
              {#if createFolderError}
                <p class="sheet-err" role="alert">{createFolderError}</p>
              {/if}
            </form>
          {/if}
        </div>
      {:else}
      {#if !canSwitchProject}
        <p class="sheet-note">Read-only device — change this device's access in Settings › Remote to switch projects.</p>
      {/if}
      {#if switchError}
        <p class="sheet-err" role="alert" use:inSightOf>{switchError}</p>
      {/if}

      {#if pendingSwitch}
        <div class="switch-warn" role="alert" use:inSightOf>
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
      {:else}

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
                disabled={switchingProject || (!canSwitchProject && !current)}
                onclick={() => requestProjectSwitch(proj)}
              >
                <i aria-hidden="true" class="codicon codicon-{current ? 'folder-opened' : 'folder'}"></i>
                <div class="proj-row-text">
                  <span class="proj-row-name" title={proj.name}>{proj.name}</span>
                  <span class="proj-row-path mono" title={proj.folder}><bdi>{proj.folder}</bdi></span>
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
      {#if canSwitchProject}
        <div class="sheet-actions">
          <button
            class="btn"
            type="button"
            disabled={switchingProject}
            onclick={() => {
              newFolderName = "";
              void openFolderBrowser();
            }}
          >
            <i aria-hidden="true" class="codicon codicon-new-folder"></i>
            <span>{canPrompt ? "Open or create folder…" : "Open folder…"}</span>
          </button>
        </div>
      {/if}
      {/if}
      {/if}
    </MobileSheet>
  {/if}

  {#if showLockConfirm}
    <MobileSheet label="Lock remote access?" onclose={() => (showLockConfirm = false)}>
      <p class="sheet-note">
        This immediately stops all remote sessions and pending approvals. You can only unlock from weft on your computer.
      </p>
      {#if sheetError}<p class="sheet-err" role="alert">{sheetError}</p>{/if}
      <div class="sheet-actions">
        <button class="btn" data-first type="button" onclick={() => (showLockConfirm = false)}>Cancel</button>
        <button class="btn btn-danger" type="button" disabled={sheetBusy} onclick={handleConfirmLock}>{sheetBusy ? "Locking…" : sheetError ? "Try again" : "Lock now"}</button>
      </div>
    </MobileSheet>
  {/if}

  {#if showLogoutConfirm}
    <MobileSheet label="Sign out?" onclose={() => (showLogoutConfirm = false)}>
      <p class="sheet-note">
        This clears the session on this browser. You will need a new pairing code from your computer to reconnect.
      </p>
      {#if sheetError}<p class="sheet-err" role="alert">{sheetError}</p>{/if}
      <div class="sheet-actions">
        <button class="btn" data-first type="button" onclick={() => (showLogoutConfirm = false)}>Cancel</button>
        <button class="btn btn-danger" type="button" disabled={sheetBusy} onclick={handleConfirmLogout}>{sheetBusy ? "Signing out…" : sheetError ? "Try again" : "Sign out"}</button>
      </div>
    </MobileSheet>
  {/if}

  {#if showNewThread}
    <MobileSheet label="New thread" onclose={() => (showNewThread = false)}>
      {@render newForm(false)}
    </MobileSheet>
  {/if}
</div>

<style>
  .app-root {
    display: flex;
    flex-direction: column;
    height: var(--app-h, 100dvh);
    min-height: 0;
  }
  @media (prefers-reduced-motion: no-preference) {
    .has-update .frame { animation: down 0.22s cubic-bezier(0.2, 0, 0, 1); }
    @keyframes down { from { translate: 0 -45px; } }
  }

  .frame {
    position: relative;
    display: flex;
    flex: 1;
    min-height: 0;
  }

  .stage {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-width: 0;
  }

  /* What stands beside the thread takes its room from it. */
  @media (min-width: 1180px) {
    :global(:root:has(dialog.side[open]:not(.going))) .frame:not(:has(> .beside:not(.yields))) { padding-right: var(--beside); }
  }

  /* On its way out it lies over the thread, which has its room already. */
  .frame > :global(.yields) { position: absolute; top: 0; bottom: 0; z-index: 2; }
  .stays:global(.yields) { left: 0; }
  .beside:global(.yields) { right: 0; }
  .stays { flex: none; width: 272px; height: auto; }
  .beside { flex: none; width: var(--beside); min-width: 0; border-left: 1px solid var(--line-2); }
  .beside > :global(.diff-view) { height: 100%; }
  .no-menu { width: 6px; }
  .begin { flex: none; min-height: 48px; border-bottom: 1px solid var(--line); }
  .begins { display: flex; flex-direction: column; gap: 20px; width: min(640px, 100% - 48px); margin: max(40px, 14dvh) auto 40px; }
  .begins h1 { margin: 0; color: var(--ink-hi); font-size: 24px; font-weight: 600; line-height: 32px; letter-spacing: -0.02em; text-wrap: balance; overflow-wrap: anywhere; }
  .new-form.open { flex-direction: column-reverse; gap: 12px; }
  .new-form.open .sheet-actions { order: -1; grid-template-columns: auto; justify-content: end; margin: 0; }
  .new-form.open .new-agent-lbl { display: none; }

  .stage > :global(*) {
    flex: 1;
    min-height: 0;
    height: auto;
  }

  .app-root.has-update .stage > :global(.home-shell),
  .app-root.has-update .stage > :global(.thread-view),
  .app-root.has-update .stage > :global(.diff-view),
  .app-root.has-update .stage > :global(.pair-shell) {
    padding-top: 0;
  }

  .update-bar {
    position: relative;
    z-index: 40;
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    min-height: 44px;
    padding: var(--safe-t) max(12px, var(--safe-r)) 0 max(16px, var(--safe-l));
    background: var(--raised);
    border-bottom: 1px solid var(--edge);
    color: var(--ink-hi);
    font-size: 13px;
    font-weight: 500;
  }

  .update-reload {
    min-height: 44px;
    padding: 0 12px;
    color: var(--ink-hi);
    font-weight: 600;
    text-decoration: underline;
    text-underline-offset: 3px;
  }

  .boot-screen {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 12px;
    height: var(--app-h, 100dvh);
    background: var(--bg);
    color: var(--ink-2);
    font-size: 14px;
  }

  .home-shell {
    display: flex;
    flex-direction: column;
    height: var(--app-h, 100dvh);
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

  .proj-btn:active {
    background: var(--hover);
  }

  @media (hover: hover) and (pointer: fine) {
    .proj-btn:hover {
      background: var(--hover);
    }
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
    border-radius: 0;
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

  @media (max-width: 350px) {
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
    overscroll-behavior: contain;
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

  .thread-row:active {
    background: var(--hover);
  }

  @media (hover: hover) and (pointer: fine) {
    .thread-row:hover {
      background: var(--hover);
    }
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

  @media (max-width: 360px) {
    .thread-row {
      flex-wrap: wrap;
      row-gap: 4px;
    }

    .row-main {
      flex: 1 1 calc(100% - 40px);
    }

    .row-meta {
      margin-left: 37px;
      width: auto;
    }
  }

  .unread-dot {
    width: 7px;
    height: 7px;
    border-radius: 0;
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

  .proj-row:active:enabled {
    background: var(--hover);
  }

  @media (hover: hover) and (pointer: fine) {
    .proj-row:hover:enabled {
      background: var(--hover);
    }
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
    line-height: 17px;
    white-space: normal;
    overflow-wrap: anywhere; /* two folders of one name are told apart by all of it */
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

  .new-agent-lbl {
    font-size: 13px;
    font-weight: 500;
    color: var(--ink-hi);
  }

  .new-agent-list {
    display: flex;
    flex-direction: column;
    border: 1px solid var(--line-2);
    border-radius: 2px;
    background: var(--field);
    overflow: hidden;
  }

  .new-agent-row {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    min-height: 44px;
    padding: 8px 12px;
    text-align: left;
    color: var(--ink);
    font-size: 14px;
    border-bottom: 1px solid var(--line);
  }

  .new-agent-row:last-child {
    border-bottom: 0;
  }

  .new-agent-row:active:enabled {
    background: var(--hover);
  }

  @media (hover: hover) and (pointer: fine) {
    .new-agent-row:hover:enabled {
      background: var(--hover);
    }
  }

  .new-agent-row.selected {
    background: var(--raised);
    color: var(--ink-hi);
    font-weight: 600;
  }

  .new-agent-row:disabled {
    color: var(--off);
  }

  .new-agent-row > i:first-child {
    flex: none;
    font-size: 15px;
    color: var(--ink-3);
  }

  .new-agent-row.selected > i:first-child {
    color: var(--ink-hi);
  }

  .new-agent-name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .new-agent-default {
    color: var(--ink-3);
    font-weight: 400;
    font-size: 12px;
  }

  .new-agent-check {
    flex: none;
    font-size: 14px;
    color: var(--lichen);
  }

  .new-agent-check.off {
    visibility: hidden;
  }

  .new-textarea {
    min-height: 104px;
    padding: 10px 12px;
    line-height: 22px;
    resize: none;
  }

  .sheet-err {
    margin: 0;
    color: var(--madder);
    font-size: 13px;
  }

  .folder-browser {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .folder-bar {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .folder-cur {
    flex: 1;
    min-width: 0;
    font-size: 12px;
    color: var(--ink-3);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    direction: rtl;
    text-align: left;
  }

  .new-folder-form {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding-top: 8px;
    border-top: 1px solid var(--line);
  }

  .new-folder-form label {
    font-size: 13px;
    font-weight: 500;
    color: var(--ink-hi);
  }

  .new-folder-row {
    display: flex;
    gap: 8px;
  }

  .folder-input {
    flex: 1;
    min-width: 0;
  }

  .drawer-layer {
    position: fixed;
    inset: 0;
    z-index: 60;
    display: flex;
  }

  .drawer-backdrop {
    position: fixed;
    inset: 0;
    background: var(--scrim);
    cursor: default;
    touch-action: none;
    overscroll-behavior: contain;
  }

  .drawer {
    position: relative;
    z-index: 1;
    width: min(304px, 84vw);
    height: var(--app-h, 100dvh);
    background: var(--panel);
    border-right: 1px solid var(--line-2);
    display: flex;
    flex-direction: column;
    padding-top: var(--safe-t);
    padding-left: var(--safe-l);
  }

  .drawer-head {
    display: flex;
    align-items: center;
    gap: 8px;
    min-height: 52px;
    padding: 4px 4px 4px 16px;
    border-bottom: 1px solid var(--line);
    flex: none;
  }

  .drawer-brand {
    font-size: 15px;
    font-weight: 600;
    letter-spacing: -0.02em;
    color: var(--ink-hi);
    margin-right: auto;
  }

  .news { position: fixed; inset: calc(56px + var(--safe-t)) auto auto 8px; width: min(380px, 100vw - 16px); max-height: min(520px, 80dvh); margin: 0; padding: 0 0 6px; overflow-y: auto; border: 1px solid var(--line-2); background: var(--raised); color: var(--ink); }
  .news-head { display: flex; align-items: center; justify-content: space-between; min-height: 48px; padding: 0 14px; }
  .news-head h2 { margin: 0; color: var(--ink-hi); font-size: 14px; font-weight: 600; }
  .news-row { display: flex; align-items: flex-start; gap: 12px; width: 100%; min-height: 56px; padding: 9px 14px; text-align: left; }
  .news-row:hover, .news-row:active { background: var(--hover); }
  .news-row > i { flex: none; color: var(--ink-3); font-size: 16px; line-height: 20px; }
  .news-row > i.asks { color: var(--weld); }
  .news-main { display: flex; flex: 1; flex-direction: column; min-width: 0; font-size: 13px; line-height: 20px; }
  .news-main b { color: var(--ink-hi); font-weight: 500; }
  .news-main span { overflow: hidden; color: var(--ink-3); text-overflow: ellipsis; white-space: nowrap; }

  .drawer-scroll {
    flex: 1;
    overflow-y: auto;
    overscroll-behavior: contain;
    -webkit-overflow-scrolling: touch;
    padding: 8px 0 12px;
  }

  .drawer-sec {
    padding-bottom: 12px;
  }

  .drawer-label {
    padding: 8px 16px 4px;
    font-size: 12px;
    font-weight: 600;
    color: var(--ink-3);
  }

  .drawer-list {
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .drawer-item {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    min-height: 44px;
    padding: 0 16px;
    text-align: left;
    color: var(--ink);
    font-size: 14px;
  }

  .drawer-item:active:enabled {
    background: var(--hover);
  }

  @media (hover: hover) and (pointer: fine) {
    .drawer-item:hover:enabled {
      background: var(--hover);
    }
  }

  .drawer-item.current {
    background: var(--raised);
    color: var(--ink-hi);
    font-weight: 600;
  }

  .drawer-item.muted {
    color: var(--ink-3);
  }

  .drawer-item > i:first-child {
    flex: none;
    font-size: 15px;
    color: var(--ink-3);
  }

  .drawer-item-name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .drawer-mark {
    flex: none;
    font-size: 14px;
    color: var(--lichen);
  }

  .drawer-empty {
    margin: 0;
    padding: 10px 16px;
    font-size: 13px;
    color: var(--ink-3);
  }

  .drawer-foot {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 8px 10px max(10px, var(--safe-b)) 6px;
    border-top: 1px solid var(--line);
    background: var(--panel);
    flex: none;
  }

  .drawer-search {
    flex: 1;
    min-width: 0;
    padding: 0 10px;
  }

  .drawer-new {
    width: 44px;
    height: 44px;
    padding: 0;
    flex: none;
  }

  /* On a large screen the list is as wide as what stands over it. */
  @media (min-width: 680px) { .list-head, .thread-list, .empty-threads { width: min(640px, 100% - 48px); margin-right: auto; margin-left: auto; } }
</style>
