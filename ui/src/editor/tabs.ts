// Browser-style tabs across the top of the window (#tabbar, ../components/TabBar.svelte): Home (the projects
// dashboard), one tab per open project, and Settings while it's open.
//
// Each tab is a project of its own: switching tabs shows that project in this window only. Other windows keep
// theirs, and agents keep the project they work in. A project an agent opens appears as a tab in the background.
// A project has at most one tab; at most MAX_TABS are open, and opening one more closes the one used longest ago.
// The open tabs and the shown one are remembered per workspace folder and per browser window (sessionStorage);
// a new window starts with the tabs saved last.
import { store } from "../lib/storage.ts";
import { isDesktop } from "../lib/desktop.ts";
import { ed } from "./state.ts";
import { api, beginProjectLoading, cancelAppLoading, finishTabSwitch, toast } from "./core.ts";
import { dashEl, openDashboard, promptNewProject } from "./dashboard.ts";
import { onDesignSystemClosed, openSettings, syncWorkspaceUI } from "./workspace.ts";
import { openExportMenu } from "./chrome.ts";
import { connect, syncDesktopProject } from "./sync.ts";

export const MAX_TABS = 10;

// Tabs belong to a workspace folder (desktop app): each folder has its own projects.
const suffix = () => (ed.desktopInfo.dataDir ? `:${ed.desktopInfo.dataDir}` : "");
const keyFor = () => `weft:tabs${suffix()}`;
let loadedKey = "";
let ids: string[] = [];
// Most recently shown last: which tab closes when there are too many.
const recent: string[] = [];
// Explicitly opened temporary projects (e.g. from Illustration Store) keep a tab while open, until closed or edited.
const tempTabs = new Set<string>();

function openIdsList(): string[] {
  const key = keyFor();
  if (key !== loadedKey) {
    loadedKey = key;
    try {
      // Each browser window has its own tabs; a new window starts with the tabs last saved by any window.
      let own: string | null = null;
      try { own = sessionStorage.getItem(key); } catch { /* private mode */ }
      const raw = JSON.parse(own ?? store.get(key) ?? "[]");
      ids = Array.isArray(raw) ? raw.filter((x): x is string => typeof x === "string") : [];
    } catch {
      ids = [];
    }
    recent.length = 0;
  }
  return ids;
}

const save = () => {
  const json = JSON.stringify(ids);
  store.set(loadedKey, json);
  try { sessionStorage.setItem(loadedKey, json); } catch { /* private mode */ }
};
export const notifyTabs = () => window.weft?.events.dispatchEvent(new Event("tabs"));

/** The project this window shows (or is switching to). */
export function shownId(): string {
  if (ed.shownProject) return ed.shownProject;
  return ed.S?.id || "";
}

// The shown project of this browser window, kept across reloads.
const SHOWN_KEY = () => `weft:shown${suffix()}`;
export function savedShown(): string {
  try { return sessionStorage.getItem(SHOWN_KEY()) || ""; } catch { return ""; }
}
function setShown(id: string) {
  ed.shownProject = id;
  try { sessionStorage.setItem(SHOWN_KEY(), id); } catch { /* private mode */ }
}

export type TabRow = { id: string; name: string; color: string; agent: boolean; active: boolean; temp: boolean };

let designSystemReturnTo: "home" | "project" = "home";
const designSystemEl = () => document.getElementById("design-system-view");
const onCanvas = () => dashEl.hidden && !ed.designSystemActive && !ed.settingsActive;

export function activeTab(): string {
  if (ed.settingsActive) return "settings";
  if (ed.designSystemActive) return "design-system";
  if (!dashEl.hidden) return "home";
  return shownId() || "home";
}

export function tabsModel() {
  const byId = new Map(ed.projects.map((p) => [p.id, p]));
  const active = activeTab();
  // Before the project list arrives, keep the saved tabs as they are; after, drop deleted projects.
  const known = ed.projects.length > 0;
  const rows: TabRow[] = [];
  const shown = shownId();
  const canvasVisible = onCanvas();
  for (const id of openIdsList()) {
    const p = byId.get(id);
    const keepTemp = Boolean(p?.placeholder && (tempTabs.has(id) || (canvasVisible && shown === id)));
    if (known && (!p || (p.placeholder && !keepTemp))) continue;
    rows.push({
      id,
      name: p?.name || (ed.S?.id === id ? ed.S.name : "") || "Untitled",
      color: p?.accentColor || "",
      agent: Boolean(p?.agentEditing),
      active: active === id,
      temp: Boolean(p?.placeholder),
    });
  }
  return {
    tabs: rows,
    active,
    settingsOpen: ed.settingsOpen,
    settingsActive: ed.settingsActive,
    designSystemOpen: ed.designSystemOpen,
    designSystemActive: ed.designSystemActive,
    homeActive: active === "home",
    max: MAX_TABS,
  };
}

function touch(id: string) {
  const i = recent.indexOf(id);
  if (i >= 0) recent.splice(i, 1);
  recent.push(id);
}

// Adds a tab for id (at the end) unless it has one; past MAX_TABS the tab used longest ago closes.
function addTab(id: string): boolean {
  const openIds = openIdsList();
  if (openIds.includes(id)) return false;
  openIds.push(id);
  const keep = new Set([id, shownId()]);
  while (openIds.length > MAX_TABS) {
    // Tabs never shown in this window count as oldest, leftmost first.
    const victim = openIds.find((x) => !keep.has(x) && !recent.includes(x)) ?? recent.find((x) => !keep.has(x) && openIds.includes(x));
    if (!victim) break;
    openIds.splice(openIds.indexOf(victim), 1);
  }
  save();
  return true;
}

/** Give the shown project a tab (called whenever the window's project changes). */
export function ensureTab(id: string | undefined) {
  if (!id) return;
  const p = ed.projects.find((x) => x.id === id);
  if (p?.placeholder && !tempTabs.has(id)) return;
  touch(id);
  addTab(id);
  notifyTabs();
}

/** Forget tabs for projects that no longer exist; a window showing a deleted project moves to another tab. */
export function pruneTabs() {
  if (!ed.projects.length) return;
  const shownNow = shownId();
  const canvasVisible = onCanvas();
  for (const id of [...tempTabs]) {
    const p = ed.projects.find((x) => x.id === id);
    if (!p || !p.placeholder) tempTabs.delete(id);
  }
  const live = new Set(
    ed.projects.filter((p) => !p.placeholder || tempTabs.has(p.id) || (canvasVisible && p.id === shownNow)).map((p) => p.id),
  );
  const all = new Set(ed.projects.map((p) => p.id));
  const openIds = openIdsList();
  const shown = shownId();
  const shownIndex = openIds.indexOf(shown);
  const before = openIds.length;
  ids = openIds.filter((id) => live.has(id));
  if (ids.length !== before) save();
  // The shown project may have arrived before the list said whether it's a placeholder;
  // only restore it automatically when a canvas is actually being shown (never after closing the last tab onto Home).
  if (canvasVisible && shown && live.has(shown) && !ids.includes(shown)) { ids.push(shown); save(); }
  notifyTabs();
  // Deleted (in another window, or by an agent) while this window showed it.
  if (!isDesktop() && shown && !all.has(shown)) {
    const next = ids[Math.min(Math.max(shownIndex, 0), ids.length - 1)];
    const fallback = next || ed.projects.find((p) => p.active)?.id || ed.projects[0]?.id;
    if (fallback) void showProject(fallback);
    if (!next) openDashboard(true);
  }
}

/**
 * Shows project id in this window. The browser reconnects its live updates to that project; the desktop app opens
 * it (it shows the active project). Either way it becomes the project agents start in.
 */
export async function showProject(id: string): Promise<boolean> {
  if (isDesktop()) {
    if (id === ed.S?.id && ed.shownProject === id) return true;
    const prevShown = ed.shownProject;
    ed.shownProject = id;
    const ok = Boolean(await api("POST", `/api/projects/${encodeURIComponent(id)}/open`));
    if (!ok) {
      ed.shownProject = prevShown || ed.S?.id || "";
      return false;
    }
    if (ed.S?.id !== id) {
      await syncDesktopProject(id);
    }
    return true;
  }
  if (id !== ed.shownProject || !ed.S || ed.S.id !== id) {
    setShown(id);
    connect();
  }
  // "Last opened", for agents and new windows; this window doesn't wait for it.
  void api("POST", `/api/projects/${encodeURIComponent(id)}/open`, undefined, { onError: () => true });
  return true;
}

/** Called once the browser knows which project to show at startup. */
export function initShown(id: string) {
  setShown(id);
}

export function goHome() {
  openExportMenu(false);
  if (ed.settingsActive) { ed.settingsActive = false; syncWorkspaceUI(); }
  ed.designSystemActive = false;
  const dsEl = designSystemEl();
  if (dsEl) dsEl.hidden = true;
  openDashboard(true);
  pruneTabs();
  notifyTabs();
}

export function openDesignSystemTab(docKey?: string) {
  openExportMenu(false);
  if (ed.settingsActive) { ed.settingsActive = false; syncWorkspaceUI(); }
  if (!ed.designSystemActive) {
    designSystemReturnTo = dashEl.hidden && shownId() ? "project" : "home";
  }
  ed.designSystemOpen = true;
  ed.designSystemActive = true;
  openDashboard(false);
  pruneTabs();
  const dsEl = designSystemEl();
  if (dsEl) dsEl.hidden = false;
  notifyTabs();
  window.weft?.events.dispatchEvent(new CustomEvent("design-system-open", { detail: { docKey: docKey || "" } }));
}

export function closeDesignSystemTab() {
  if (!ed.designSystemOpen && !ed.designSystemActive) return;
  const wasActive = ed.designSystemActive;
  ed.designSystemOpen = false;
  ed.designSystemActive = false;
  const dsEl = designSystemEl();
  if (dsEl) dsEl.hidden = true;
  onDesignSystemClosed(designSystemReturnTo);
  notifyTabs();
  if (!wasActive) return;
  const openIds = openIdsList();
  const shown = shownId();
  if (designSystemReturnTo === "project" && shown && openIds.includes(shown)) {
    void activateTab(shown);
  } else {
    goHome();
  }
}

let switching = false;
let queuedActivate: { id: string; opts?: { temp?: boolean }; resolves: Array<() => void> } | null = null;
export function activateTab(id: string, opts?: { temp?: boolean }): Promise<void> {
  if (id === ed.S?.id) cancelAppLoading();
  if (switching) {
    return new Promise<void>((resolve) => {
      if (queuedActivate) {
        queuedActivate.id = id;
        queuedActivate.opts = opts;
        queuedActivate.resolves.push(resolve);
      } else {
        queuedActivate = { id, opts, resolves: [resolve] };
      }
    });
  }
  return runActivateTab(id, opts);
}

async function runActivateTab(initialId: string, initialOpts?: { temp?: boolean }) {
  switching = true;
  let cur: { id: string; opts?: { temp?: boolean }; resolves: Array<() => void> } | null = {
    id: initialId,
    opts: initialOpts,
    resolves: [],
  };
  try {
    while (cur) {
      const { id, opts, resolves } = cur;
      cur = null;
      const showLoading = id !== ed.S?.id;
      if (showLoading) beginProjectLoading(id);
      else cancelAppLoading();
      try {
        openExportMenu(false);
        if (ed.settingsActive) { ed.settingsActive = false; syncWorkspaceUI(); }
        ed.designSystemActive = false;
        const dsEl = designSystemEl();
        if (dsEl) dsEl.hidden = true;
        if (opts?.temp) tempTabs.add(id);
        touch(id);
        if (addTab(id)) notifyTabs();
        if (!(await showProject(id))) {
          if (showLoading) cancelAppLoading();
        } else {
          openDashboard(false);
          notifyTabs();
        }
      } finally {
        if (queuedActivate) {
          cur = queuedActivate;
          queuedActivate = null;
          for (const r of resolves) r();
        } else {
          if (showLoading) finishTabSwitch(ed.S?.id);
          else cancelAppLoading();
          for (const r of resolves) r();
        }
      }
    }
  } finally {
    switching = false;
  }
}

export async function closeTab(id: string) {
  const openIds = openIdsList();
  const i = openIds.indexOf(id);
  if (i < 0) return;
  const proj = ed.projects.find((p) => p.id === id);
  const wasTemp = Boolean(proj?.placeholder);
  tempTabs.delete(id);
  const wasActive = activeTab() === id;
  const wasShown = shownId() === id;
  openIds.splice(i, 1);
  const r = recent.indexOf(id);
  if (r >= 0) recent.splice(r, 1);
  save();
  notifyTabs();
  const deleteTemp = wasTemp && ed.projects.length > 1;
  if (!wasActive && !wasShown) {
    if (deleteTemp) void api("DELETE", `/api/projects/${encodeURIComponent(id)}`, undefined, { onError: () => true });
    return;
  }
  // Like a browser: move to the tab on the right, else the one on the left, else Home.
  const live = new Set(ed.projects.map((p) => p.id));
  const remaining = openIds.filter((x) => live.has(x));
  const next = remaining[Math.min(i, remaining.length - 1)];
  if (next && wasActive) {
    await activateTab(next);
    if (deleteTemp) void api("DELETE", `/api/projects/${encodeURIComponent(id)}`, undefined, { onError: () => true });
  } else if (next) {
    await showProject(next);
    if (deleteTemp) void api("DELETE", `/api/projects/${encodeURIComponent(id)}`, undefined, { onError: () => true });
  } else {
    if (deleteTemp) await api("DELETE", `/api/projects/${encodeURIComponent(id)}`, undefined, { onError: () => true });
    setShown("");
    if (designSystemReturnTo === "project") designSystemReturnTo = "home";
    onDesignSystemClosed("home");
    if (wasActive || onCanvas()) goHome();
    else { pruneTabs(); notifyTabs(); }
  }
}

export function moveTab(id: string, toIndex: number) {
  const openIds = openIdsList();
  const from = openIds.indexOf(id);
  if (from < 0) return;
  openIds.splice(from, 1);
  openIds.splice(Math.max(0, Math.min(toIndex, openIds.length)), 0, id);
  save();
  notifyTabs();
}

/** Ctrl+Tab / Ctrl+Shift+Tab (desktop app) and Ctrl+PageDown/PageUp: cycle Home, project tabs, Design System, and Settings. */
export function cycleTab(dir: 1 | -1) {
  const order = [
    "home",
    ...tabsModel().tabs.map((t) => t.id),
    ...(ed.designSystemOpen ? ["design-system"] : []),
    ...(ed.settingsOpen ? ["settings"] : []),
  ];
  const cur = Math.max(0, order.indexOf(activeTab()));
  const next = order[(cur + dir + order.length) % order.length];
  if (next === "home") goHome();
  else if (next === "design-system") openDesignSystemTab();
  else if (next === "settings") openSettings(true);
  else void activateTab(next);
}

/** Ctrl+1–8: the nth project tab; Ctrl+9: the last one (as in browsers). */
export function tabByNumber(n: number) {
  const tabs = tabsModel().tabs;
  const t = n === 9 ? tabs[tabs.length - 1] : tabs[n - 1];
  if (t) void activateTab(t.id);
}

export function newProjectTab() {
  promptNewProject();
}

export async function renameProject(id: string, name: string) {
  const clean = name.trim();
  if (!clean) return;
  await api("PATCH", `/api/projects/${encodeURIComponent(id)}`, { name: clean });
}

/** "agent-project": an agent started working in a project. It gets a tab in the background. */
export function agentOpenedProject(data: { projectId?: string, agentName?: string } | null) {
  const id = data?.projectId;
  if (!id || ed.desktopInfo.needsWorkspace) return;
  if (!addTab(id)) return;
  notifyTabs();
  if (id === shownId()) return;
  if (ed.followAgent && !ed.followId) {
    void activateTab(id);
    return;
  }
  const name = ed.projects.find((p) => p.id === id)?.name || "a project";
  toast(`${data?.agentName || "An agent"} opened “${name}” in a new tab`, { agent: true, action: "Show", onAction: () => activateTab(id), ms: 5000 });
}
