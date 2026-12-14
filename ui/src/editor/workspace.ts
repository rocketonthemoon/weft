// Desktop workspace picker, folder switching, and persistent settings coordination.
import {
  desktopAppBindings,
  folderDisplayName,
  isDesktop,
  normalizeDesktopSettings,
  setRuntimePublicUrl,
  type DesktopServerInfo,
  type DesktopSettings,
} from "../lib/desktop.ts";
import { ed, type SettingsSection } from "./state.ts";
import { $, cancelAppLoading, errMsg, setAppLoading, toast } from "./core.ts";
import { clearDashPreviews, dashEl, refreshDesignDocsCount, renderDashboard } from "./dashboard.ts";
import { invalidateIllustrationsCatalog } from "./illustrations.ts";
import { closeDashModal } from "./modals.ts";
import { openProjectMenu } from "./projects.ts";
import { openExportMenu } from "./chrome.ts";
import { openCmdk } from "./cmdk.ts";
import { connect, resetSyncState } from "./sync.ts";

let activeWorkspaceDir = "";
let hasConnectedSSE = false;
let workspaceEpoch = 0;

export const currentWorkspaceEpoch = () => workspaceEpoch;

export const workspacePickerEl = $("#workspace-picker");
export const settingsEl = $("#settings-modal");

export function desktopStateModel() {
  return {
    desktop: isDesktop(),
    info: ed.desktopInfo,
    settings: ed.desktopSettings,
    pickerOpen: ed.workspacePickerOpen,
    settingsOpen: ed.settingsOpen,
    settingsActive: ed.settingsActive,
    settingsSection: ed.settingsSection,
    pickerBusy: false,
    error: pickerError,
  };
}

// Why the last folder couldn't be opened, shown in the picker itself: on first run there's no editor behind it
// for a toast to explain anything, and the user needs to pick another folder.
let pickerError = "";

export function syncWorkspaceUI() {
  workspacePickerEl.hidden = !ed.workspacePickerOpen;
  settingsEl.hidden = !(ed.settingsOpen && ed.settingsActive);
  if (ed.workspacePickerOpen || (ed.settingsOpen && ed.settingsActive)) cancelAppLoading();

  window.weft?.events.dispatchEvent(new Event("desktop-state"));
}

async function refreshDesktopSettings() {
  if (!isDesktop()) return null;
  try {
    const raw = await desktopAppBindings()?.GetDesktopSettings?.();
    if (raw) {
      ed.desktopSettings = normalizeDesktopSettings(raw);
      syncWorkspaceUI();
      return ed.desktopSettings;
    }
  } catch {
    // Keep existing cached settings if binding call fails.
  }
  return ed.desktopSettings;
}

export function openWorkspacePicker(open = !ed.workspacePickerOpen) {
  if (!isDesktop()) return;
  if (!open && ed.desktopInfo.needsWorkspace) return;
  ed.workspacePickerOpen = open;
  if (open) {
    openProjectMenu(false);
    openExportMenu(false);
    openCmdk(false);
    void refreshDesktopSettings();
  }
  syncWorkspaceUI();
}

let settingsReturnTo: "home" | "project" | "design-system" = "home";
let settingsReturnToPicker = false;

export function onDesignSystemClosed(returnTo: "home" | "project") {
  if (settingsReturnTo === "design-system") settingsReturnTo = returnTo;
}

// Settings (SettingsModal.svelte): opened as a closable full-page tab in #tabbar.
export function openSettings(open = !(ed.settingsOpen && ed.settingsActive), section?: SettingsSection) {
  if (section) ed.settingsSection = section;
  if (ed.settingsSection === "workspace" && !isDesktop()) ed.settingsSection = "profile";
  if (open) {
    if (!ed.settingsActive) {
      settingsReturnToPicker = ed.workspacePickerOpen;
      settingsReturnTo = !dashEl.hidden ? "home" : ed.designSystemActive ? "design-system" : "project";
    }
    if (ed.workspacePickerOpen) ed.workspacePickerOpen = false;
    ed.settingsOpen = true;
    ed.settingsActive = true;
    ed.designSystemActive = false;
    const dsEl = document.getElementById("design-system-view");
    if (dsEl) dsEl.hidden = true;
    dashEl.hidden = true;
    openProjectMenu(false);
    openExportMenu(false);
    openCmdk(false);
    void refreshDesktopSettings();
    syncWorkspaceUI();
    window.weft?.events.dispatchEvent(new Event("tabs"));
    return;
  }
  const wasActive = ed.settingsActive;
  const restorePicker = settingsReturnToPicker || ed.desktopInfo.needsWorkspace;
  settingsReturnToPicker = false;
  ed.settingsOpen = false;
  ed.settingsActive = false;
  if (wasActive && restorePicker && isDesktop()) {
    ed.workspacePickerOpen = true;
  }
  syncWorkspaceUI();
  if (wasActive) {
    if (restorePicker && isDesktop()) {
      void refreshDesktopSettings();
    } else if (settingsReturnTo === "design-system" && ed.designSystemOpen) {
      ed.designSystemActive = true;
      const dsEl = document.getElementById("design-system-view");
      if (dsEl) dsEl.hidden = false;
    } else if (settingsReturnTo === "home" || !ed.S || !ed.shownProject) {
      dashEl.hidden = false;
      renderDashboard();
    }
  }
  window.weft?.events.dispatchEvent(new Event("tabs"));
}

export function handleWorkspaceChanged(
  server?: Partial<DesktopServerInfo> | null,
  settings?: Partial<DesktopSettings> | null,
) {
  if (!server) return;
  workspaceEpoch += 1;
  if (server.publicUrl) setRuntimePublicUrl(server.publicUrl);
  const nextDir = String(server.dataDir || "");
  const needsWorkspace = server.needsWorkspace !== undefined ? Boolean(server.needsWorkspace) : !nextDir;
  ed.desktopInfo = {
    publicUrl: server.publicUrl || ed.desktopInfo.publicUrl,
    mcpUrl: server.mcpUrl || (server.publicUrl ? `${server.publicUrl.replace(/\/+$/, "")}/mcp` : ed.desktopInfo.mcpUrl),
    port: server.port ?? ed.desktopInfo.port,
    dataDir: nextDir,
    needsWorkspace,
  };
  if (settings) {
    ed.desktopSettings = normalizeDesktopSettings(settings);
  } else {
    void refreshDesktopSettings();
  }

  const stateUninitialized = !ed.S;
  if (!needsWorkspace && nextDir && (nextDir !== activeWorkspaceDir || !hasConnectedSSE || stateUninitialized)) {
    const wasOpen = Boolean(activeWorkspaceDir) && hasConnectedSSE && activeWorkspaceDir !== nextDir;
    activeWorkspaceDir = nextDir;
    hasConnectedSSE = true;
    settingsReturnToPicker = false;
    ed.workspacePickerOpen = false;
    ed.settingsOpen = false;
    ed.settingsActive = false;
    ed.designSystemOpen = false;
    ed.designSystemActive = false;
    const dsEl = document.getElementById("design-system-view");
    if (dsEl) dsEl.hidden = true;

    if (wasOpen) {
      cancelAppLoading();
      setAppLoading(true);
      ed.S = null;
      ed.shownProject = "";
      ed.sel = null;
      ed.multi = [];
      ed.hoverId = null;
      ed.editingId = null;
      ed.pendingSel = null;
      ed.pendingMulti = null;
      ed.projects = [];
      ed.comments = [];
      ed.activitySessions = [];
      ed.agentNodes = [];
      ed.agentCursors = [];
      ed.agentActive = [];
      ed.agentPending = [];
      clearDashPreviews();
      invalidateIllustrationsCatalog();
      resetSyncState();
      openProjectMenu(false);
      openExportMenu(false);
      openCmdk(false);
      closeDashModal();
    }

    syncWorkspaceUI();
    connect();
    if (wasOpen) {
      void refreshDesignDocsCount();
      window.weft?.events.dispatchEvent(new Event("illustrations"));
      window.weft?.events.dispatchEvent(new Event("design-docs"));
    }
    if (!dashEl.hidden) renderDashboard();
    if (wasOpen) {
      toast(`Workspace switched to “${folderDisplayName(nextDir)}”`, { ms: 2400 });
    }
    return;
  }

  if (needsWorkspace) {
    activeWorkspaceDir = "";
    ed.workspacePickerOpen = true;
  } else {
    ed.workspacePickerOpen = false;
  }
  syncWorkspaceUI();
}

export function handleSettingsChanged(settings?: Partial<DesktopSettings> | null) {
  if (!settings) return;
  ed.desktopSettings = normalizeDesktopSettings(settings);
  syncWorkspaceUI();
}

let browsingFolder = false;
let switchingWorkspace = false;

export async function browseDesktopFolder(title = "Choose Workspace Folder", defaultDir = ""): Promise<string> {
  if (!isDesktop() || browsingFolder) return "";
  browsingFolder = true;
  try {
    const chosen = await desktopAppBindings()?.BrowseFolder?.(
      title,
      defaultDir || ed.desktopInfo.dataDir || ed.desktopSettings?.defaultWorkspaceDir || "",
    );
    return String(chosen || "").trim();
  } catch (err) {
    toast(errMsg(err), { ms: 4000 });
    return "";
  } finally {
    browsingFolder = false;
  }
}

export async function chooseWorkspaceFolder(dir: string): Promise<boolean> {
  if (!isDesktop() || switchingWorkspace) return false;
  const clean = String(dir || "").trim();
  if (!clean) return false;
  switchingWorkspace = true;
  pickerError = "";
  try {
    const info = await desktopAppBindings()?.SelectWorkspace?.(clean);
    if (!info) return false;
    handleWorkspaceChanged(info, null);
    await refreshDesktopSettings();
    return true;
  } catch (err) {
    pickerError = errMsg(err);
    toast(pickerError, { ms: 4500 });
    syncWorkspaceUI();
    return false;
  } finally {
    switchingWorkspace = false;
  }
}

export async function browseAndSelectWorkspace(): Promise<boolean> {
  const chosen = await browseDesktopFolder("Choose Workspace Folder", ed.desktopInfo.dataDir || ed.desktopSettings?.defaultWorkspaceDir || "");
  if (!chosen) return false;
  return chooseWorkspaceFolder(chosen);
}

export async function useDefaultWorkspace(): Promise<boolean> {
  const settings = ed.desktopSettings ?? (await refreshDesktopSettings());
  const defDir = settings?.defaultWorkspaceDir?.trim();
  if (!defDir) {
    toast("No default folder configured", { ms: 3000 });
    return false;
  }
  return chooseWorkspaceFolder(defDir);
}

export async function saveDesktopSettings(next: DesktopSettings): Promise<boolean> {
  if (!isDesktop()) return false;
  try {
    const saved = await desktopAppBindings()?.UpdateDesktopSettings?.(next);
    if (saved) {
      ed.desktopSettings = normalizeDesktopSettings(saved);
    }
    syncWorkspaceUI();
    toast("Settings saved", { ms: 2200 });
    return true;
  } catch (err) {
    toast(errMsg(err), { ms: 4500 });
    return false;
  }
}

export async function removeRecentWorkspace(dir: string): Promise<void> {
  if (!isDesktop()) return;
  try {
    const updated = await desktopAppBindings()?.RemoveRecentWorkspace?.(dir);
    if (updated) {
      ed.desktopSettings = normalizeDesktopSettings(updated);
      syncWorkspaceUI();
    }
  } catch (err) {
    toast(errMsg(err), { ms: 3500 });
  }
}

export async function openFolderInOS(dir?: string): Promise<void> {
  if (!isDesktop()) return;
  try {
    const bindings = desktopAppBindings();
    const target = String(dir || "").trim();
    if (target) {
      await bindings?.OpenFolderInOS?.(target);
    } else {
      await bindings?.OpenDataFolder?.();
    }
  } catch (err) {
    toast(errMsg(err), { ms: 3500 });
  }
}

export function markInitialWorkspaceConnected(dir: string) {
  workspaceEpoch += 1;
  activeWorkspaceDir = dir;
  hasConnectedSSE = true;
}

export function setup() {
  workspacePickerEl.addEventListener("pointerdown", (e) => {
    if (e.target === workspacePickerEl && !ed.desktopInfo.needsWorkspace) openWorkspacePicker(false);
  });
  syncWorkspaceUI();
}
