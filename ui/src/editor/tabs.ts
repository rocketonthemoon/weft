// Browser-style tabs across the top of the window (#tabbar, ../components/TabBar.svelte): Home (the projects
// dashboard), one tab per project you've opened, and Settings while it's open.
//
// The server has one open project shared by every window and agent, so a project tab is a quick way back to a
// project, not a separate session: clicking it opens that project for everyone (agents included). A project an
// agent switches to gets a tab too. Open tabs are remembered on this computer.
import { store } from "../lib/storage.ts";
import { ed } from "./state.ts";
import { api } from "./core.ts";
import { dashEl, openDashboard, openProjectFromDash, promptNewProject } from "./dashboard.ts";
import { openSettings } from "./workspace.ts";

// Tabs belong to a workspace folder (desktop app): each folder has its own projects.
const keyFor = () => `weft:tabs${ed.desktopInfo.dataDir ? `:${ed.desktopInfo.dataDir}` : ""}`;
let loadedKey = "";
let ids: string[] = [];

function openIdsList(): string[] {
  const key = keyFor();
  if (key !== loadedKey) {
    loadedKey = key;
    try {
      const raw = JSON.parse(store.get(key) || "[]");
      ids = Array.isArray(raw) ? raw.filter((x): x is string => typeof x === "string") : [];
    } catch {
      ids = [];
    }
  }
  return ids;
}

const save = () => store.set(loadedKey, JSON.stringify(ids));
export const notifyTabs = () => window.weft?.events.dispatchEvent(new Event("tabs"));

export type TabRow = { id: string; name: string; color: string; agent: boolean; active: boolean };

export function activeTab(): string {
  if (ed.settingsOpen) return "settings";
  if (!dashEl.hidden) return "home";
  return ed.S?.id || "home";
}

export function tabsModel() {
  const byId = new Map(ed.projects.map((p) => [p.id, p]));
  const active = activeTab();
  // Before the project list arrives, keep the saved tabs as they are; after, drop deleted projects.
  const known = ed.projects.length > 0;
  const rows: TabRow[] = [];
  for (const id of openIdsList()) {
    const p = byId.get(id);
    if (known && (!p || p.placeholder)) continue;
    rows.push({
      id,
      name: p?.name || (ed.S?.id === id ? ed.S.name : "") || "Untitled",
      color: p?.accentColor || "",
      agent: Boolean(p?.agentEditing),
      active: active === id,
    });
  }
  return { tabs: rows, active, settingsOpen: ed.settingsOpen, homeActive: active === "home" };
}

/** Give the open project a tab (called whenever the open project changes). */
export function ensureTab(id: string | undefined) {
  if (!id) return;
  const p = ed.projects.find((x) => x.id === id);
  if (p?.placeholder) return;
  const openIds = openIdsList();
  if (!openIds.includes(id)) {
    openIds.push(id);
    save();
  }
  notifyTabs();
}

/** Forget tabs for projects that no longer exist. */
export function pruneTabs() {
  if (!ed.projects.length) return;
  const live = new Set(ed.projects.filter((p) => !p.placeholder).map((p) => p.id));
  const before = openIdsList().length;
  ids = ids.filter((id) => live.has(id));
  if (ids.length !== before) save();
  // The open project may have arrived before the list said whether it's a placeholder.
  if (ed.S?.id && live.has(ed.S.id) && !ids.includes(ed.S.id)) { ids.push(ed.S.id); save(); }
  notifyTabs();
}

export function goHome() {
  if (ed.settingsOpen) openSettings(false);
  openDashboard(true);
  notifyTabs();
}

export async function activateTab(id: string) {
  if (ed.settingsOpen) openSettings(false);
  await openProjectFromDash(id);
  notifyTabs();
}

export async function closeTab(id: string) {
  const openIds = openIdsList();
  const i = openIds.indexOf(id);
  if (i < 0) return;
  const wasActive = activeTab() === id;
  openIds.splice(i, 1);
  save();
  notifyTabs();
  if (!wasActive) return;
  // Like a browser: move to the tab on the right, else the one on the left, else Home.
  const live = new Set(ed.projects.map((p) => p.id));
  const remaining = openIds.filter((x) => live.has(x));
  const next = remaining[Math.min(i, remaining.length - 1)];
  if (next) await activateTab(next);
  else goHome();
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

/** Ctrl+Tab / Ctrl+Shift+Tab (desktop app) and Ctrl+PageDown/PageUp: cycle Home and the project tabs. */
export function cycleTab(dir: 1 | -1) {
  const order = ["home", ...tabsModel().tabs.map((t) => t.id)];
  const cur = Math.max(0, order.indexOf(activeTab()));
  const next = order[(cur + dir + order.length) % order.length];
  if (next === "home") goHome();
  else void activateTab(next);
}

export function newProjectTab() {
  promptNewProject();
}

export async function renameProject(id: string, name: string) {
  const clean = name.trim();
  if (!clean) return;
  await api("PATCH", `/api/projects/${encodeURIComponent(id)}`, { name: clean });
}
