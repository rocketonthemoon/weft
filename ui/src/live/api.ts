// Talks to weft's core, and to the desktop shell around this page.
export interface Project { id: number; folder: string; name: string; openedAt: number }
export interface State { app: string; projects: Project[] }

export type PageMessage =
  | { kind: "moved"; name: string; address: string; title: string; used: boolean }
  | { kind: "press"; name: string }
  | { kind: "wheel"; name: string; dx: number; dy: number; x: number; y: number; zoom: boolean };

export interface WeftShell {
  onPage(fn: (m: PageMessage) => void): void;
  chooseFolder(): Promise<string | null>;
  platform: string;
}

export const shell = (window as unknown as { weftShell?: WeftShell }).weftShell;

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  let r: Response;
  try {
    r = await fetch(path, { method, headers: body ? { "Content-Type": "application/json" } : {}, body: body ? JSON.stringify(body) : undefined });
  } catch {
    throw new Error("weft's core does not answer. Close weft and open it again.");
  }
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(data.error ?? `weft's core answered ${r.status}.`);
  return data as T;
}

export const getState = () => call<State>("GET", "/live/state");
export const openProject = (folder: string) => call<Project>("POST", "/live/projects", { folder });
export const openApp = (address: string) => call<State>("POST", "/live/app", { address });
