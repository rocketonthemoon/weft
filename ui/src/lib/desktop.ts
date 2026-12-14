// Desktop (Wails v2 WebView) capability detection, origin resolution, and workspace/settings bindings.
//
// In standard browsers and automated E2E tests, isDesktop() is false and the UI uses
// native location.origin. Inside the Wails desktop app, origin is wails://wails
// (macOS/Linux) or wails://wails.localhost / http://wails.localhost (Windows), so URLs
// meant for external MCP clients and the system browser resolve via GET /api/runtime.

export type DesktopSettings = {
  defaultWorkspaceDir: string;
  lastWorkspaceDir?: string;
  recentWorkspaces: string[];
  autoOpenDefault: boolean;
  // Recent folders that can't be found right now (an unplugged drive, a deleted folder); shown, never saved.
  missingWorkspaces?: string[];
};

export type DesktopServerInfo = {
  publicUrl: string;
  mcpUrl: string;
  port?: number;
  dataDir: string;
  needsWorkspace: boolean;
};

export type DesktopSyncSnapshot = {
  state?: unknown;
  projects?: unknown;
  fonts?: unknown;
  presence?: unknown;
  history?: unknown;
  comments?: unknown;
  activity?: unknown;
};

export type RuntimeInfo = {
  publicUrl: string;
  mcpUrl: string;
  version?: string;
  desktop?: boolean;
  needsWorkspace?: boolean;
  dataDir?: string;
  settings?: DesktopSettings;
};

export type DesktopAppBindings = {
  GetServerInfo?: () => Promise<{ publicUrl?: string, mcpUrl?: string, port?: number, dataDir?: string, needsWorkspace?: boolean }>;
  GetSyncSnapshot?: () => Promise<DesktopSyncSnapshot>;
  SaveZipExport?: (projectId: string, format: string, includeShaders?: boolean) => Promise<string>;
  SaveFramesPNG?: (ids: string[], scale: number, scope: string, progress: string) => Promise<string>;
  SaveFramesPDF?: (ids: string[], scope: string, progress: string) => Promise<string>;
  SaveFramesVideo?: (ids: string[], scale: number, duration: number, fps: number, loop: boolean, mode: string, scope: string, progress: string) => Promise<string>;
  CancelExport?: (token: string) => Promise<number>;
  OpenDataFolder?: () => Promise<void>;
  OpenFolderInOS?: (dir: string) => Promise<void>;
  CopyMCPCommand?: () => Promise<string>;
  RendererStatus?: () => Promise<string>;
  GetDesktopSettings?: () => Promise<DesktopSettings>;
  UpdateDesktopSettings?: (settings: DesktopSettings) => Promise<DesktopSettings>;
  RemoveRecentWorkspace?: (dir: string) => Promise<DesktopSettings>;
  BrowseFolder?: (title: string, defaultDir: string) => Promise<string>;
  SelectWorkspace?: (dir: string) => Promise<{ publicUrl?: string, mcpUrl?: string, port?: number, dataDir?: string, needsWorkspace?: boolean }>;
};

export type DesktopWindowLike = {
  runtime?: {
    BrowserOpenURL?: (url: string) => void;
    ClipboardSetText?: (text: string) => Promise<boolean>;
    WindowMinimise?: () => void;
    WindowToggleMaximise?: () => void;
    WindowIsMaximised?: () => Promise<boolean>;
    Quit?: () => void;
  };
  go?: {
    main?: {
      DesktopApp?: DesktopAppBindings;
    };
  };
  location?: { hostname?: string, origin?: string };
};

let runtimePublicUrl = "";

function defaultWindow(): DesktopWindowLike | undefined {
  const g = globalThis as unknown as {
    window?: DesktopWindowLike;
    location?: { hostname?: string, origin?: string };
  };
  return g.window ?? (g.location ? { location: g.location } : undefined);
}

export function desktopAppBindings(win?: DesktopWindowLike): DesktopAppBindings | undefined {
  return (win ?? defaultWindow())?.go?.main?.DesktopApp;
}

export function isDesktop(win?: DesktopWindowLike): boolean {
  const w = win ?? defaultWindow();
  if (!w) return false;
  const host = w.location?.hostname ?? "";
  return Boolean(w.runtime || w.go || host === "wails" || host === "wails.localhost");
}

export function isMacDesktop(
  win?: DesktopWindowLike,
  nav?: { platform?: string; userAgent?: string },
): boolean {
  if (!isDesktop(win)) return false;
  const n = nav ?? (globalThis as unknown as { navigator?: { platform?: string; userAgent?: string } }).navigator;
  const plat = String(n?.platform || "");
  const ua = String(n?.userAgent || "");
  return /mac/i.test(plat) || /macintosh|mac os x/i.test(ua);
}

export function isWindowsDesktop(
  win?: DesktopWindowLike,
  nav?: { platform?: string; userAgent?: string },
): boolean {
  if (!isDesktop(win)) return false;
  const n = nav ?? (globalThis as unknown as { navigator?: { platform?: string; userAgent?: string } }).navigator;
  const plat = String(n?.platform || "");
  const ua = String(n?.userAgent || "");
  return /win/i.test(plat) || /windows/i.test(ua);
}

export function setRuntimePublicUrl(url: string): void {
  const next = String(url || "").trim().replace(/\/+$/, "");
  if (next === runtimePublicUrl) return;
  runtimePublicUrl = next;
  const g = globalThis as unknown as { window?: { weft?: { events?: EventTarget } } };
  g.window?.weft?.events?.dispatchEvent(new Event("runtime-url"));
}

export function publicOrigin(win?: DesktopWindowLike): string {
  const w = win ?? defaultWindow();
  if (!isDesktop(w)) {
    return w?.location?.origin || "http://localhost:3000";
  }
  return runtimePublicUrl || "http://127.0.0.1:3000";
}

export function folderDisplayName(folderPath: string): string {
  const trimmed = String(folderPath || "").trim().replace(/[\\/]+$/, "");
  if (!trimmed) return "";
  const parts = trimmed.split(/[\\/]/).filter(Boolean);
  return parts[parts.length - 1] || trimmed;
}

export function normalizeDesktopSettings(raw?: Partial<DesktopSettings> | null): DesktopSettings {
  return {
    defaultWorkspaceDir: String(raw?.defaultWorkspaceDir || ""),
    ...(raw?.lastWorkspaceDir ? { lastWorkspaceDir: String(raw.lastWorkspaceDir) } : {}),
    recentWorkspaces: Array.isArray(raw?.recentWorkspaces) ? raw.recentWorkspaces.map(String).filter(Boolean) : [],
    autoOpenDefault: Boolean(raw?.autoOpenDefault),
    ...(Array.isArray(raw?.missingWorkspaces) && raw.missingWorkspaces.length ? { missingWorkspaces: raw.missingWorkspaces.map(String) } : {}),
  };
}

export async function initRuntime(fetchFn: typeof fetch = fetch, win?: DesktopWindowLike): Promise<RuntimeInfo | null> {
  try {
    const res = await fetchFn("/api/runtime");
    if (res.ok) {
      const data = (await res.json()) as Partial<RuntimeInfo>;
      if (data?.publicUrl) {
        setRuntimePublicUrl(data.publicUrl);
        const out: RuntimeInfo = {
          publicUrl: runtimePublicUrl,
          mcpUrl: data.mcpUrl || `${runtimePublicUrl}/mcp`,
        };
        if (data.version !== undefined) out.version = data.version;
        if (data.desktop !== undefined) out.desktop = data.desktop;
        if (data.needsWorkspace !== undefined) out.needsWorkspace = data.needsWorkspace;
        if (data.dataDir !== undefined) out.dataDir = data.dataDir;
        if (data.settings !== undefined) out.settings = normalizeDesktopSettings(data.settings);
        return out;
      }
    }
  } catch {
    // Fall through to Wails Go binding fallback when in desktop WebView.
  }

  const w = win ?? defaultWindow();
  if (isDesktop(w)) {
    try {
      const bindings = desktopAppBindings(w);
      const info = await bindings?.GetServerInfo?.();
      if (info?.publicUrl) {
        setRuntimePublicUrl(info.publicUrl);
        const out: RuntimeInfo = {
          publicUrl: runtimePublicUrl,
          mcpUrl: info.mcpUrl || `${runtimePublicUrl}/mcp`,
        };
        if (info.needsWorkspace !== undefined) out.needsWorkspace = info.needsWorkspace;
        if (info.dataDir !== undefined) out.dataDir = info.dataDir;
        const settings = await bindings?.GetDesktopSettings?.();
        if (settings) out.settings = normalizeDesktopSettings(settings);
        return out;
      }
    } catch {
      // Best-effort fallback; keep default 127.0.0.1:3000.
    }
  }
  return null;
}
