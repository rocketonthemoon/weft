// Live sync and the right panel: the SSE connection (state patches, history, projects, presence, comments,
// fonts, focus), the right panel tabs, and window.weft, the bridge the Svelte components read.
import { addIconFiles, deleteIcon, exportTokens, iconsModel, importStylesFrom, importTokensFile, insertIcon, otherProjects } from "./designsystem.ts";
import { componentsModel, createComponentFromSelection, deleteComponent, detachInstance, insertComponent, selectInstances } from "./components.ts";
import { store } from "../lib/storage.ts";
import { desktopAppBindings, folderDisplayName, isDesktop, publicOrigin } from "../lib/desktop.ts";
import { agentStatusText } from "../lib/agent-status.ts";
import { ed } from "./state.ts";
import { answerAudit, answerMeasure } from "./measure.ts";
import { $, cancelAppLoading, closestTo, GENERIC_FONTS, hideToast, nodeOnPage, parseStored, SVG_TAGS, TAGS, TEXT_TAGS, VOID_TAGS, ago, api, clock, commentsPanelEl, errMsg, fullStamp, stamp, elOf, expanded, inspector, num, plural, px, rightHead, selectedIds, setStreamDown, toast, uploadAsset, viewKey, world } from "./core.ts";
import { applyView, baseStylesOf, definedClassList, definedKeyframeList, flushViewSave, kebabCss, flushRender, layerRows, markMcpFreshNodes, markStale, render, renderLayers, replayCanvasAnimations, resolveVars, rootOf, requestOverlay, rulesUsing, scheduleRender, setAnimationsPaused, setViewportOverride, updateOverlay } from "./render.ts";
import { applyRootCssText, applyShaderPreset, cancelActiveExport, classableStyles, copyText, ctxAction, toolbarModel, downloadZip, hex6, inspectorAction, inspectorChange, inspectorFocusin, inspectorFocusout, inspectorInput, inspectorKeydown, inspectorModel, isCancelling, openPreview, projectColorContext, renderInspector, renderRightHead, rightHeadModel, exportProgress } from "./inspector.ts";
import { applyVectorFeather, applyVectorGradientFill } from "./vector/paint-defs.ts";
import { clearVectorOverlay, restoreVectorEditDom } from "./vector/canvas-utils.ts";
import { cancelPenSession, isPenActive } from "./vector/pen.ts";
import { insertPresetVectorOntoCanvas, promptTraceImageToCanvas, saveSelectionToIllustrationStore } from "./illustrations.ts";
import { pickAndAddImages } from "./imageAdd.ts";
import { layerContextMenu, showMenu, type Menu } from "./contextmenu.ts";
import { batchEdit, finishEdit, select, selectMany, setHighlights, setTool, shareSelection, toggleSelected } from "./selection.ts";
import { historyStep } from "./keyboard.ts";
import { fitTo, worldBounds } from "./view.ts";
import { labelPointerDown } from "./pointer.ts";
import { canNestIn, dropLayer, hoverLayer, renameLayer, renameRow, toggleExpanded } from "./layers.ts";
import { ensureFontCatalog, fontStack, queueFontPreview, refreshFontCatalog, renderFontList, selectGoogleFont, toggleFavoriteFont, uploadFonts } from "./fonts.ts";
import { pagesModel } from "./pages.ts";
import { openProjectMenu, projectMenuModel } from "./projects.ts";
import { buildCmdkEntries, openCmdk } from "./cmdk.ts";
import { activateTab, agentOpenedProject, closeDesignSystemTab, closeTab, cycleTab, ensureTab, goHome, initShown, moveTab, newProjectTab, openDesignSystemTab, pruneTabs, renameProject, savedShown, shownId, tabsModel } from "./tabs.ts";
import { clearDashSearch, dashEl, dashMenuAction, dashModel, loadThumb, openDashMenu, openDashboard, refreshDesignDocsCount, renderDashActivity, renderDashboard, revertSession, setDashTab } from "./dashboard.ts";
import { closeDashModal, confirmAction } from "./modals.ts";
import { openSampleProject } from "./sample.ts";
import { exportAction, exportMenuModel, openExportMenu } from "./chrome.ts";
import { closeCommentThread, commentDraftDot, commentPins, commentRows, commentThread, focusAgentNode, followAgentTick, followedAgentId, toggleFollow, openCommentThread, renderCommentPins, renderCommentThread, renderCommentsPanel, submitComment, updateCommentsBadge } from "./comments.ts";
import {
  browseAndSelectWorkspace,
  browseDesktopFolder,
  chooseWorkspaceFolder,
  desktopStateModel,
  openSettings,
  openFolderInOS,
  openWorkspacePicker,
  removeRecentWorkspace,
  saveDesktopSettings,
  useDefaultWorkspace,
} from "./workspace.ts";

// The footer chip: who is working, or whether agents may connect at all. Access changes only in Settings, which says so.
let agentAccess: boolean | null = null;
function paintAgentStatus() {
  const st = $("#agent-status");
  st.textContent = agentStatusText(ed.agentActive, ed.agentNodes.length, agentAccess !== false);
  st.classList.toggle("on", ed.agentNodes.length > 0 || ed.agentActive.length > 0);
}
async function loadAgentAccess() {
  try {
    agentAccess = Boolean((await api("GET", "/api/mcp")).enabled);
    paintAgentStatus();
  } catch { /* offline: keep what we had */ }
}
let watchingAccess = false;
function watchAgentAccess() {
  if (watchingAccess) return;
  watchingAccess = true;
  window.weft.events.addEventListener("mcp-access", loadAgentAccess);
  void loadAgentAccess();
}

// The undo history and checkpoints as the server sends them (GET /api/history and the "history" event).
let hist: import("../lib/types.ts").HistoryState = { entries: [], cursor: -1, limit: 60, checkpoints: [] };
let activeES: EventSource | null = null;
export const currentEventSource = () => activeES;
let syncGen = 0;
let firstProjects = true;
let fontsCssLoaded = false;
let desktopEventsRegistered = false;
let desktopSnapshotPending = false;
let pendingDesktopSSE: Array<{ event: string, data: unknown }> = [];
// Events that change S are applied one at a time, so a resync (below) can't interleave with a patch.
let syncChain: Promise<unknown> = Promise.resolve();
let lastResync = -Infinity;
const RESYNC_SPACING_MS = 250;
const serially = (fn: () => unknown) => { syncChain = syncChain.then(fn).catch((err) => console.error("[weft] sync", err)); };
const historyEl = $("#history-panel");
function renderHistory() {
  window.weft.history = hist;
  window.weft.events.dispatchEvent(new Event("history"));
}

function applyState(source: string, state: import("./state.ts").Doc) {
  const prevS = ed.S;
  const prevProject = prevS?.id, prevKey = viewKey();
  const nextKey = `weft:view:${state.id}:${state.rootId}`;
  const switchingView = prevKey !== null && prevKey !== nextKey;
  if (switchingView) {
    // End active text/vector/pen sessions before swapping ed.S so old-page edits don't freeze render() or patch the wrong project.
    if (ed.editingId) finishEdit(prevProject === state.id);
    if (ed.vectorEdit) {
      restoreVectorEditDom(ed.vectorEdit, markStale);
      ed.vectorEdit = null;
      clearVectorOverlay();
    }
    if (isPenActive()) cancelPenSession();
  }
  if (source !== "editor") ed.moveEpoch += 1;
  if (source === "mcp" && prevS && prevS.id === state.id && prevS.rootId === state.rootId) {
    const pageSet = new Set(state.pages || []);
    const freshIds: string[] = [];
    for (const id of Object.keys(state.nodes)) {
      if (!prevS.nodes[id] && !pageSet.has(id)) freshIds.push(id);
    }
    if (freshIds.length) markMcpFreshNodes(freshIds);
  }
  ed.S = state;
  if (prevS?.linkedDesignDocId !== state.linkedDesignDocId) {
    window.weft?.events.dispatchEvent(new Event("linked-design-doc"));
  }
  if (isDesktop()) ed.shownProject = state.id;
  if (prevProject !== state.id) { ensureTab(state.id); markShown(); }
  if (viewKey() === prevKey) return scheduleRender(); // same page: coalesce a burst of patches into one frame
  flushViewSave();
  if (prevProject && prevProject !== ed.S.id) expanded.clear();
  ed.moveEpoch += 1;
  ed.sel = null;
  ed.multi = [];
  ed.hoverId = null;
  ed.pendingSel = ed.pendingSel && nodeOnPage(ed.S, ed.pendingSel) ? ed.pendingSel : null;
  ed.pendingMulti = ed.pendingMulti && ed.pendingMulti.every((id) => nodeOnPage(ed.S, id)) ? ed.pendingMulti : null;
  ed.pendingEdit = ed.pendingEdit && nodeOnPage(ed.S, ed.pendingEdit) ? ed.pendingEdit : null;
  const saved = parseStored(store.get(viewKey() ?? ""), isSavedView);
  if (saved) ed.view = { x: saved.x + ed.uiHiddenShift.x, y: saved.y + ed.uiHiddenShift.y, z: saved.z };
  applyView();
  render();
  if (!saved) requestAnimationFrame(() => { const b = worldBounds([...world.children]); if (b) fitTo(b, 1); });
  shareSelection();
}

// The project list's "active" flag means "shown in this window" in the editor (the server's is "opened last").
function markShown() {
  const shown = shownId();
  let changed = false;
  for (const p of ed.projects) {
    const on = p.id === shown;
    if (Boolean(p.active) !== on) { p.active = on; changed = true; }
  }
  if (changed) {
    window.weft.events.dispatchEvent(new Event("projects"));
    if (!dashEl.hidden) renderDashboard();
  }
}

const isSavedView = (v: unknown): v is typeof ed.view => {
  const o = v as { x?: unknown, y?: unknown, z?: unknown } | null;
  return typeof o === "object" && o !== null && [o.x, o.y, o.z].every((n) => typeof n === "number" && Number.isFinite(n)) && (o.z as number) > 0;
};

function handleServerEvent(eventName: string, data: any, gen: number) {
  if (gen !== syncGen) return;
  switch (eventName) {
    case "export":
      exportProgress(data);
      break;
    case "git-push": // parts of a push of the open project
      if (data?.projectId === ed.S?.id) window.weft.events.dispatchEvent(new CustomEvent("git-push", { detail: data }));
      break;
    case "state":
      serially(() => {
        if (gen !== syncGen || !data) return;
        const { source, state } = data;
        if (state) applyState(source, state);
      });
      break;
    // Edits arrive as patches of changed nodes on top of a known version. If this tab missed one (or is on another
    // project), it reloads the whole document instead.
    case "patch":
      serially(async () => {
        if (gen !== syncGen || !data) return;
        const p = data;
        if (!ed.S || ed.S.id !== p.id || ed.S.version !== p.baseVersion) {
          if (ed.S && ed.S.id === p.id && p.version <= ed.S.version) return; // already have this (e.g. after a resync)
          // Behind: reload the whole document. Wait briefly first when the last reload was recent, so a burst
          // of patches with gaps costs one fetch, not one per gap; patches queued meanwhile run after it and
          // are dropped above if the reload already includes them.
          const sinceResync = performance.now() - lastResync;
          if (sinceResync < RESYNC_SPACING_MS) await new Promise((r) => setTimeout(r, RESYNC_SPACING_MS - sinceResync));
          if (gen !== syncGen) return;
          lastResync = performance.now();
          const full = await api("GET", "/api/state");
          if (gen !== syncGen) return;
          if (full) applyState(p.source, full);
          return;
        }
        const nextNodes = { ...ed.S.nodes };
        for (const [id, n] of Object.entries<import("../lib/types.ts").Layer | null>(p.nodes)) {
          if (n) nextNodes[id] = n;
          else delete nextNodes[id];
        }
        applyState(p.source, {
          ...ed.S,
          nodes: nextNodes,
          version: p.version,
          name: p.name,
          pages: p.pages,
          rootId: p.rootId,
          linkedDesignDocId: "linkedDesignDocId" in p ? (p.linkedDesignDocId || "") : (ed.S.linkedDesignDocId || ""),
          rootCss: p.rootCss || ed.S.rootCss,
          components: "components" in p ? p.components || {} : ed.S.components,
          icons: "icons" in p ? p.icons || {} : ed.S.icons,
        });
      });
      break;
    case "history":
      hist = data || { entries: [], cursor: -1, limit: 60, checkpoints: [] };
      renderHistory();
      break;
    case "agent-project":
      agentOpenedProject(data);
      break;
    case "projects":
      ed.projects = (data?.projects || []).map((p: import("./state.ts").ProjectRow) => ({ ...p, active: p.id === shownId() }));
      // A fresh install (only the blank startup project, never edited) opens on the dashboard, like Figma's file
      // browser, instead of an empty canvas. Once per page load, and not when the URL asks for something.
      if (firstProjects) {
        firstProjects = false;
        if (!location.hash && dashEl.hidden && ed.projects.length === 1 && ed.projects[0].placeholder) openDashboard(true);
      }
      window.weft.events.dispatchEvent(new Event("projects"));
      pruneTabs();
      if (!dashEl.hidden) renderDashboard();
      break;
    case "activity":
      ed.activitySessions = data?.sessions || [];
      if (!dashEl.hidden) renderDashActivity();
      break;
    case "fonts": {
      const { fonts, v, rev } = data || {};
      ed.fontLib = fonts || [];
      ed.fontsRev = rev ?? 0;
      renderFontList();
      if (v || (!fontsCssLoaded && isDesktop())) {
        fontsCssLoaded = true;
        ($("#fonts-css") as HTMLLinkElement).href = `/fonts.css?v=${v || rev || Date.now()}`;
        document.fonts?.ready.then(updateOverlay);
      }
      if (ed.S && !ed.sel) renderInspector();
      break;
    }
    // After any patches already received, so the answer reflects the version the server asked about.
    case "measure":
      serially(() => { if (gen === syncGen && data) { flushRender(); answerMeasure(data); } });
      break;
    case "audit":
      serially(() => { if (gen === syncGen && data) { flushRender(); answerAudit(data); } });
      break;
    case "presence": {
      if (!data) break;
      ed.agentNodes = data.nodes || [];
      ed.agentCursors = data.agents || [];
      ed.agentActive = data.active || [];
      // A section placeholder is drawn in the layout itself, so a change to them needs a render.
      if (JSON.stringify(data.pending || []) !== JSON.stringify(ed.agentPending)) { ed.agentPending = data.pending || []; scheduleRender(); }
      const hasAgent = ed.agentNodes.length > 0 || ed.agentActive.length > 0;
      paintAgentStatus();
      watchAgentAccess();
      const chip = $("#top-agent-chip");
      if (chip) {
        chip.hidden = !hasAgent;
        if (hasAgent) {
          const byAgent = new Map<string, { agent: string, id: string, name: string, color: string, live: boolean, title: string }>();
          for (const a of ed.agentActive) {
            byAgent.set(a.id, {
              agent: a.id,
              id: "",
              name: a.name || "Agent",
              color: a.color || "",
              live: a.mode !== "look",
              title: [a.name || "Agent", a.phase || a.tool].filter(Boolean).join(" · "),
            });
          }
          for (const c of ed.agentCursors) {
            const prev = byAgent.get(c.id);
            const nodeId = c.nodeIds?.[0] || ed.agentNodes[0]?.id || "";
            // What the agent is doing shows on hover: its canvas cursor carries the same words, so no status pill here.
            const phase = ed.agentActive.find((a) => a.id === c.id)?.phase;
            const title = [c.name || prev?.name || "Agent", phase || [c.tool, c.detail].filter(Boolean).join(" ")].filter(Boolean).join(" · ");
            byAgent.set(c.id, {
              agent: c.id,
              id: nodeId,
              name: c.name || prev?.name || "Agent",
              color: c.color || prev?.color || "",
              live: c.mode !== "look",
              title,
            });
          }
          const items = byAgent.size
            ? [...byAgent.values()]
            : [{
                agent: "",
                id: ed.agentNodes[0]?.id || "",
                name: "Agent",
                color: ed.agentNodes[0]?.color || "",
                live: true,
                title: `Agent editing ${plural(ed.agentNodes.length, "layer")}`,
              }];
          const els: HTMLElement[] = items.map((item) => {
            const btn = document.createElement("button");
            btn.type = "button";
            const following = ed.followAgent && Boolean(item.agent) && item.agent === followedAgentId();
            btn.className = `agent-avatar${item.live ? " live" : ""}${following ? " following" : ""}`;
            if (item.color) { btn.style.background = item.color; btn.style.setProperty("--follow-color", item.color); }
            btn.dataset.agentId = item.agent;
            const hint = following ? "click to stop following" : "click to follow";
            btn.title = `${item.title} · ${hint}`;
            btn.setAttribute("aria-label", `${item.title}, ${hint}`);
            btn.setAttribute("aria-pressed", String(following));
            btn.textContent = item.name.trim()[0]?.toUpperCase() || "A";
            btn.onclick = () => { if (item.agent) toggleFollow(item.agent); else if (item.id) focusAgentNode(item.id); };
            return btn;
          });
          chip.replaceChildren(...els);
        } else {
          chip.replaceChildren();
        }
      }
      renderLayers();
      if (ed.S) renderRightHead();
      if (!commentsPanelEl.hidden) renderCommentsPanel();
      requestOverlay();
      if (ed.followAgent) followAgentTick();
      break;
    }
    case "comments": {
      if (!data) break;
      ed.comments = data.comments || [];
      updateCommentsBadge();
      renderLayers();
      renderCommentPins();
      if (!commentsPanelEl.hidden) renderCommentsPanel();
      if (ed.activeThreadId) renderCommentThread();
      if (data.replyNotification) {
        const rn = data.replyNotification;
        toast(`${rn.author || "Agent"} replied to your comment`, {
          agent: true,
          action: "View",
          onAction: () => openCommentThread(rn.commentId),
        });
      }
      break;
    }
    case "focus":
      serially(() => {
        if (gen !== syncGen || !ed.S) return;
        const { ids, zoom }: { ids?: string[], zoom?: boolean } = data || {};
        if (!ids || !ids.length) { ed.pendingSel = null; ed.sel = null; render(); return; }
        const id = ids[0];
        if (!id || !ed.S.nodes[id]) return;
        ed.pendingSel = id;
        render();
        if (zoom) {
          const els = ids.flatMap((nid) => { const el = elOf(nid); return el ? [el] : []; });
          requestAnimationFrame(() => fitTo(worldBounds(els), 2));
        }
        toast("Agent selected a layer");
      });
      break;
    case "illustrations": {
      if (data && typeof data === "object" && (data as { source?: string }).source === "agent") {
        const d = data as { id?: string; name?: string; agentName?: string };
        if (ed.followAgent && d.id && ed.S) {
          toast(`${d.agentName || "Agent"} created vector "${d.name || "Illustration"}"`, {
            agent: true,
            action: "Insert",
            onAction: () => {
              void api("POST", `/api/illustrations/${encodeURIComponent(d.id!)}/insert`, { maxWidth: 560 }).then((r) => {
                if (r) render();
              });
            },
            ms: 5000,
          });
        }
      }
      window.weft.events.dispatchEvent(new CustomEvent("illustrations", { detail: data }));
      break;
    }
    case "design-docs": {
      refreshDesignDocsCount();
      window.weft.events.dispatchEvent(new CustomEvent("design-docs", { detail: data }));
      break;
    }
  }
}

export function resetSyncState() {
  syncGen += 1;
  desktopSnapshotPending = false;
  pendingDesktopSSE = [];
  fontsCssLoaded = false;
  firstProjects = true;
  if (activeES) {
    activeES.close();
    activeES = null;
  }
  hist = { entries: [], cursor: -1, limit: 60, checkpoints: [] };
  renderHistory();
  window.weft.events.dispatchEvent(new Event("projects"));
}

export function setRightTab(tab: string) {
  if (!$("#right-tabs").querySelector(`[data-tab="${CSS.escape(tab)}"]`)) tab = "design";
  ed.rightTab = tab;
  store.set("weft:right-tab", tab);
  for (const b of ($("#right-tabs").children as HTMLCollectionOf<HTMLElement>)) {
    b.classList.toggle("on", b.dataset.tab === tab);
    b.setAttribute("aria-selected", String(b.dataset.tab === tab));
  }
  const design = tab === "design";
  rightHead.hidden = !design;
  inspector.hidden = !design;
  historyEl.hidden = tab !== "history";
  if (design) renderInspector(true);
  if (tab === "history") renderHistory();
  ed.renderRightPanels?.();
  updateCommentsBadge();
}

function applyDesktopSnapshot(snapshot: import("../lib/desktop.ts").DesktopSyncSnapshot, gen: number) {
  handleServerEvent("state", snapshot.state, gen);
  serially(() => {
    if (gen !== syncGen) return;
    handleServerEvent("projects", snapshot.projects, gen);
    handleServerEvent("fonts", snapshot.fonts, gen);
    handleServerEvent("presence", snapshot.presence, gen);
    handleServerEvent("history", snapshot.history, gen);
    handleServerEvent("comments", snapshot.comments, gen);
    handleServerEvent("activity", snapshot.activity, gen);
  });
}

// Ensures ed.S matches expectedId after switching/creating a project on desktop without relying on async EventsEmit.
export async function syncDesktopProject(expectedId: string): Promise<void> {
  if (!isDesktop() || ed.S?.id === expectedId) {
    await syncChain;
    return;
  }
  const myGen = syncGen;
  const bindings = desktopAppBindings();
  if (bindings?.GetSyncSnapshot) {
    try {
      const snap = await bindings.GetSyncSnapshot();
      if (myGen === syncGen && !ed.desktopInfo.needsWorkspace && snap && typeof snap === "object") {
        if (ed.S?.id !== expectedId) {
          applyDesktopSnapshot(snap, myGen);
        }
        await syncChain;
        return;
      }
    } catch {
      // Fall through to /api/state fallback.
    }
  }
  const full = await api("GET", "/api/state");
  if (myGen === syncGen && full && ed.S?.id !== expectedId) {
    handleServerEvent("state", { source: "open", state: full }, myGen);
    await syncChain;
  }
}

export function connect() {
  if (activeES) {
    activeES.close();
    activeES = null;
  }
  syncGen += 1;
  const myGen = syncGen;
  firstProjects = true;
  const live = $("#live");
  const bindings = isDesktop() ? desktopAppBindings() : undefined;
  if (bindings?.GetSyncSnapshot) {
    if (!desktopEventsRegistered) {
      desktopEventsRegistered = true;
      window.runtime?.EventsOn?.("desktop:sse", (payload) => {
        if (ed.desktopInfo.needsWorkspace) return;
        if (!payload || typeof payload !== "object") return;
        const { event, data } = payload as { event?: string, data?: unknown };
        if (typeof event !== "string" || !event) return;
        if (desktopSnapshotPending) {
          pendingDesktopSSE.push({ event, data });
          if (pendingDesktopSSE.length > 200) pendingDesktopSSE.shift();
          return;
        }
        handleServerEvent(event, data, syncGen);
      });
    }
    desktopSnapshotPending = true;
    pendingDesktopSSE = [];
    live.classList.remove("live");
    $("#live-text").textContent = "Syncing…";
    void bindings.GetSyncSnapshot().then((snapshot) => {
      if (myGen !== syncGen || ed.desktopInfo.needsWorkspace) {
        if (myGen === syncGen) {
          desktopSnapshotPending = false;
          pendingDesktopSSE = [];
        }
        return;
      }
      desktopSnapshotPending = false;
      if (!snapshot || typeof snapshot !== "object") {
        pendingDesktopSSE = [];
        live.classList.remove("live");
        $("#live-text").textContent = "Offline";
        cancelAppLoading();
        return;
      }
      const queued = pendingDesktopSSE;
      pendingDesktopSSE = [];
      applyDesktopSnapshot(snapshot, myGen);
      for (const ev of queued) handleServerEvent(ev.event, ev.data, myGen);
      live.classList.add("live");
      $("#live-text").textContent = "Live · synced";
      serially(() => { if (myGen === syncGen && ed.S) shareSelection(); });
    }).catch((err) => {
      if (myGen !== syncGen) return;
      desktopSnapshotPending = false;
      pendingDesktopSSE = [];
      live.classList.remove("live");
      $("#live-text").textContent = "Offline";
      cancelAppLoading();
      toast(errMsg(err), { ms: 4000 });
    });
    return;
  }

  // A browser window shows a project of its own (its tab): the one it showed before a reload, else the one
  // opened last.
  if (!isDesktop() && !ed.shownProject) {
    const saved = savedShown();
    if (saved) initShown(saved);
    else {
      void api("GET", "/api/projects").then((list: import("./state.ts").ProjectRow[] | null) => {
        if (myGen !== syncGen) return;
        const pick = list?.find((p) => p.active) ?? list?.[0];
        if (pick) initShown(pick.id);
        if (pick) connect();
        else reconnectTimer = setTimeout(() => { if (myGen === syncGen) connect(); }, reconnectDelay);
      });
      return;
    }
  }
  const query = `role=editor${ed.shownProject && !isDesktop() ? `&project=${encodeURIComponent(ed.shownProject)}` : ""}`;
  const eventsUrl = isDesktop() ? `${publicOrigin()}/events?${query}` : `/events?${query}`;
  const es = new EventSource(eventsUrl); // editor tabs also measure layers for get_computed_styles
  activeES = es;
  let opened = false;
  clearTimeout(reconnectTimer);
  es.addEventListener("open", () => {
    opened = true;
    reconnectDelay = RECONNECT_MIN_MS;
    live.classList.add("live"); $("#live-text").textContent = "Live · synced";
    setStreamDown(false);
    if (ed.S) shareSelection();
  });
  es.addEventListener("error", () => {
    if (myGen !== syncGen) return;
    live.classList.remove("live");
    setStreamDown(true);
    if (es.readyState !== EventSource.CLOSED) { $("#live-text").textContent = "Reconnecting…"; return; }
    // Refused before it ever opened: the project this window showed is gone (deleted, or another workspace).
    // Fall back to the project opened last.
    if (!opened && ed.shownProject && !isDesktop()) {
      ed.shownProject = "";
      try { sessionStorage.removeItem(`weft:shown${ed.desktopInfo.dataDir ? `:${ed.desktopInfo.dataDir}` : ""}`); } catch { /* private mode */ }
      connect();
      return;
    }
    // The browser gives up for good when /events answers with an error status (a 403 after the address
    // changed, a restarted server mid-upgrade). Start a new connection ourselves, backing off up to 30s.
    const wait = reconnectDelay;
    reconnectDelay = Math.min(reconnectDelay * 2, RECONNECT_MAX_MS);
    $("#live-text").textContent = `Disconnected · retrying in ${Math.round(wait / 1000)}s`;
    cancelAppLoading();
    reconnectTimer = setTimeout(() => { if (myGen === syncGen) connect(); }, wait);
  });
  for (const name of ["export", "git-push", "state", "patch", "history", "projects", "activity", "fonts", "measure", "audit", "presence", "comments", "focus", "agent-project", "illustrations", "design-docs"]) {
    es.addEventListener(name, (ev) => {
      let data: unknown;
      try { data = JSON.parse(ev.data); } catch (err) {
        console.warn(`[weft] ignored a malformed "${name}" event`, err); // one bad frame mustn't stop the rest
        return;
      }
      handleServerEvent(name, data, myGen);
    });
  }
}
const RECONNECT_MIN_MS = 1000, RECONNECT_MAX_MS = 30_000;
let reconnectDelay = RECONNECT_MIN_MS;
let reconnectTimer: ReturnType<typeof setTimeout> | undefined;

// Listeners and initial state; ./index.ts runs each module's setup() once, in startup order.
// Bridge to the Svelte components in ui/src (loaded after this script): helpers they call and live data they
// render. renderHistory() hands the latest history to the Svelte History panel (ui/src/components/HistoryPanel).
// Its return type is window.weft's type (ui/src/globals.d.ts).
export function weftBridge() {
  return {
    api, toast, clock, stamp, fullStamp, confirm: confirmAction, historyStep, history: hist, events: new EventTarget(),
    // Command palette (CommandPalette.svelte)
    cmdkEntries: () => buildCmdkEntries(),
    closeCmdk: () => openCmdk(false),
    // Inspector (inspector/*.svelte): its data and the helpers its templates use
    inspectorModel: () => inspectorModel(),
    projectColors: () => projectColorContext(),
    openShaders: () => window.weft.events.dispatchEvent(new Event("open-shaders")),
    applyShaderPreset: (preset: import("../lib/shaders/presets.ts").ShaderPresetId) => applyShaderPreset(preset),
    // Selection colors (SelectionColors.svelte): change a colour across layers as one undo step; select its layers
    batchEdit: (ops: Record<string, unknown>[]) => batchEdit(ops),
    selectMany: (ids: string[]) => selectMany(ids),
    setHighlights: (ids: string[]) => setHighlights(ids),
    setVectorGradient: (shapeId: string, kind: "solid" | "linear" | "radial", opts?: { color?: string; angle?: number; stops?: { color: string; offset: number; opacity: number }[] }) => applyVectorGradientFill(shapeId, kind, opts),
    setVectorFeather: (shapeId: string, stdDeviation: number) => applyVectorFeather(shapeId, stdDeviation),
    h: { px, num, hex6, resolveVars, baseStylesOf, rulesUsing, kebabCss, fontStack, classableStyles, isCancelling, TAGS, TEXT_TAGS, VOID_TAGS, SVG_TAGS },
    // Inspector header (RightHead.svelte)
    rightHeadModel: () => rightHeadModel(),
    // Project menu (ProjectMenu.svelte)
    projectMenu: () => projectMenuModel(),
    closeProjectMenu: () => openProjectMenu(false),
    openDashboard: () => openDashboard(true),
    downloadZip: (id: string | undefined, fmt?: string, includeShaders?: boolean) => downloadZip(id, fmt, includeShaders),
    // Workspace & settings (WorkspacePicker.svelte, SettingsModal.svelte)
    isDesktop: () => isDesktop(),
    desktopState: () => desktopStateModel(),
    openWorkspacePicker: (open?: boolean) => openWorkspacePicker(open),
    openSettings: (open?: boolean, section?: import("./state.ts").SettingsSection) => openSettings(open, section),
    copyText: (text: string, msg: string) => copyText(text, msg),
    publicOrigin: () => publicOrigin(),
    browseFolder: (title?: string, defaultDir?: string) => browseDesktopFolder(title, defaultDir),
    chooseWorkspace: (dir: string) => chooseWorkspaceFolder(dir),
    browseAndSelectWorkspace: () => browseAndSelectWorkspace(),
    useDefaultWorkspace: () => useDefaultWorkspace(),
    saveDesktopSettings: (next: import("../lib/desktop.ts").DesktopSettings) => saveDesktopSettings(next),
    removeRecentWorkspace: (dir: string) => removeRecentWorkspace(dir),
    openFolderInOS: (dir?: string) => openFolderInOS(dir),
    folderDisplayName: (dir: string) => folderDisplayName(dir),
    // Window tabs (TabBar.svelte)
    tabs: () => tabsModel(),
    activateTab: (id: string) => activateTab(id),
    closeTab: (id: string) => closeTab(id),
    goHome: () => goHome(),
    openDesignSystemTab: (docKey?: string) => openDesignSystemTab(docKey),
    closeDesignSystemTab: () => closeDesignSystemTab(),
    linkedDesignDocId: () => ed.S?.linkedDesignDocId || "",
    linkProjectDesignDoc: async (designDocId: string, projectId = ed.S?.id || "") => {
      if (!projectId) return null;
      const res = await api("PUT", `/api/projects/${encodeURIComponent(projectId)}/design-doc`, { designDocId });
      if (res) {
        if (ed.S?.id === projectId) {
          ed.S = { ...ed.S, linkedDesignDocId: res.linkedDesignDocId || "" };
          window.weft?.events.dispatchEvent(new Event("linked-design-doc"));
        }
        toast(res.name ? `Linked “${res.name}” Design.md` : "Unlinked Design.md");
      }
      return res;
    },
    moveTab: (id: string, to: number) => moveTab(id, to),
    cycleTab: (dir: 1 | -1) => cycleTab(dir),
    newProjectTab: () => newProjectTab(),
    renameProject: (id: string, name: string) => renameProject(id, name),
    // Dashboard (dashboard/*.svelte)
    dashboard: () => dashModel(),
    setDashTab: (tab: import("./dashboard.ts").DashTab) => setDashTab(tab),
    loadThumb: (el: HTMLElement, p: import("./state.ts").ProjectRow) => loadThumb(el, p),
    clearDashSearch: () => clearDashSearch(),
    ago: (iso: string) => ago(iso),
    plural: (n: number, word: string) => plural(n, word),
    // Pages (PagesList.svelte)
    pages: () => pagesModel(),
    // Layers tree (LayersPanel.svelte)
    layerRows: () => layerRows(),
    select: (id: string | null) => select(id),
    toggleSelect: (id: string) => toggleSelected(id),
    toggleExpanded: (id: string) => toggleExpanded(id),
    hoverLayer: (id: string | null) => hoverLayer(id),
    renameLayer: (id: string, name: string) => renameLayer(id, name),
    canNestIn: (dragId: string | null, targetId: string) => canNestIn(dragId, targetId),
    dropLayer: (id: string, targetId: string, zone: string | null) => dropLayer(id, targetId, zone),
    selectedIds: () => selectedIds(),
    // Page panel: icons, design tokens, styles from another project (../editor/designsystem.ts)
    iconsModel: () => iconsModel(),
    addIconFiles: (files: FileList | File[]) => addIconFiles(files),
    insertIcon: (name: string) => insertIcon(name),
    deleteIcon: (name: string) => deleteIcon(name),
    exportTokens: () => exportTokens(),
    importTokensFile: (file: File) => importTokensFile(file),
    otherProjects: () => otherProjects(),
    importStylesFrom: (id: string, varsOnly?: boolean) => importStylesFrom(id, varsOnly),
    applyRootCss: (css: string) => applyRootCssText(css),
    // Components tab (ComponentsPanel.svelte) and the instance section of the inspector
    components: () => componentsModel(),
    createComponent: () => createComponentFromSelection(),
    insertComponent: (id: string) => insertComponent(id),
    detachInstance: (id?: string | null) => detachInstance(id),
    deleteComponent: (id: string) => deleteComponent(id),
    selectInstances: (id: string) => selectInstances(id),
    // Comments tab (CommentsPanel.svelte)
    commentRows: (allPages?: boolean) => commentRows(allPages),
    openCommentThread: (id: string) => openCommentThread(id),
    get showResolvedPins() { return ed.showResolvedPins; },
    set showResolvedPins(on) { ed.showResolvedPins = Boolean(on); renderCommentPins(); },
    // Pins and thread popover on the canvas (comments/*.svelte)
    commentPins: () => commentPins(),
    commentDraftDot: () => commentDraftDot(),
    commentThread: () => commentThread(),
    submitComment: (text: string, agentsCanSee: boolean) => submitComment(text, agentsCanSee),
    closeCommentThread: () => closeCommentThread(),
    // Canvas overlay and breadcrumb (canvas/*.svelte), measured by updateOverlay()
    // Export menu (ExportMenu.svelte) and font suggestions (FontList.svelte)
    exportMenu: () => exportMenuModel(),
    closeExportMenu: () => openExportMenu(false),
    cancelExport: () => cancelActiveExport(),
    exportAction: (
      act: string,
      zipFmt: string | undefined,
      scale?: number,
      scope?: string,
      includeShaders?: boolean,
      videoOpts?: import("./inspector.ts").VideoExportOpts,
    ) => exportAction(act, zipFmt, scale, scope, includeShaders, videoOpts),
    fontFamilies: () => [...new Set([...ed.fontLib.map((f) => f.family), ...GENERIC_FONTS])],
    fontsModel: () => ({ lib: ed.fontLib, catalog: ed.fontCatalog, loading: ed.fontCatalogLoading, favs: ed.favFonts }),
    ensureFontCatalog: () => ensureFontCatalog(),
    refreshFontCatalog: () => refreshFontCatalog(),
    toggleFavoriteFont: (family: string) => toggleFavoriteFont(family),
    queueFontPreview: (family: string) => queueFontPreview(family),
    selectGoogleFont: (family: string) => selectGoogleFont(family),
    uploadFonts: (files: FileList | File[]) => uploadFonts([...files]),
    // Toast (Toast.svelte), CSS variable suggestions (RootVars.svelte)
    toastModel: () => ed.toastNow,
    toastAction: () => { hideToast(); ed.toastNow?.onAction?.(); },
    rootVarNames: () => (ed.S ? Object.keys(rootOf().vars) : []),
    rootTheme: () => ({ projectId: ed.S?.id || "", rootCss: rootOf(), definedClasses: definedClassList(), definedKeyframes: definedKeyframeList() }),
    openPreview: (id?: string) => openPreview(id || ed.sel || ed.S?.nodes[ed.S.rootId]?.children[0] || ""),
    replayAnimations: () => replayCanvasAnimations(),
    setAnimationsPaused: (paused: boolean) => setAnimationsPaused(paused),
    // Dashboard dialog and card menu (dashboard/DashDialog.svelte, DashMenu.svelte)
    dashModal: () => ed.dashModalOpts,
    closeDashModal: (submitted = false) => closeDashModal(submitted),
    overlay: (({ labels: [], agents: { boxes: [], cursors: [], shimmers: [], ghost: null, dots: [] }, crumbs: { page: "Page 1", artboard: "", badge: "", snapped: false } }) as import("./render.ts").Overlay),
    ctxAction: (act: string) => ctxAction(act),
    toolbarModel: () => toolbarModel(),
    // Right-click menus (ContextMenu.svelte draws them; LayersPanel and PagesList open them)
    showMenu: (menu: Menu) => showMenu(menu),
    layerMenu: (id: string, x: number, y: number) => layerContextMenu(id, x, y),
    // Top bar Insert menu (TopTools.svelte): a drawing tool, or images from a file
    setTool: (tool: string) => setTool(tool),
    insertImage: () => pickAndAddImages(),
    uploadAsset: (blob: Blob, fileName: string) => uploadAsset(blob, fileName),
    traceImageToSvg: (mode: "color" | "mono" = "color") => promptTraceImageToCanvas(mode),
    insertPresetVector: (preset: string) => insertPresetVectorOntoCanvas(preset),
    saveSelectionAsIllustration: () => saveSelectionToIllustrationStore(),
    get tool() { return ed.tool; },
    setViewportOverride: (id: string | null | undefined, w: number | string | null) => setViewportOverride(id, w),
    // Inspector and its header (inspector/Inspector.svelte, RightHead.svelte): field events and data-action buttons
    inspectorInput: (e: Event) => inspectorInput(e),
    inspectorChange: (e: Event) => inspectorChange(e),
    inspectorKeydown: (e: KeyboardEvent) => inspectorKeydown(e),
    inspectorFocusin: (e: FocusEvent) => inspectorFocusin(e),
    inspectorFocusout: () => inspectorFocusout(),
    inspectorAction: (button: HTMLElement) => inspectorAction(button),
    openProject: (id: string) => activateTab(id),
    openSampleProject: () => openSampleProject(),
    openTempProject: (id: string) => activateTab(id, { temp: true }),
    openDashMenu: (pid: string, btn: HTMLElement) => openDashMenu(pid, btn),
    dashMenuAction: (act: string) => dashMenuAction(act),
    revertSession: (id: string) => revertSession(id),
    focusAgentNode: (id: string) => focusAgentNode(id),
    labelPointerDown: (e: PointerEvent, id: string) => labelPointerDown(e, id),
    renameRow: (id: string) => renameRow(id),
  };
}

export function setup() {
  window.weft = weftBridge();
  window.dispatchEvent(new Event("weft:ready"));
  $("#right-tabs").addEventListener("click", (e) => { const b = closestTo(e, "[data-tab]"); if (b?.dataset.tab) setRightTab(b.dataset.tab); });

}
