// Typed HTTP + WebSocket client for weft remote.
// All POSTs include X-Weft-Remote: 1; auth rides on HttpOnly cookie (with optional in-memory Bearer fallback).

export type RemoteScope = "read" | "approve" | "prompt";
export type ConnState = "live" | "reconnecting" | "offline";

export interface HealthInfo {
  ok: boolean;
  locked: boolean;
  pairingOpen: boolean;
}

export interface PairStartResponse {
  pendingId: string;
  pollToken: string;
  expiresAt: string | number;
}

export interface DeviceInfo {
  id: string;
  label: string;
  scope: RemoteScope;
  locked: boolean;
  allowScreenshots: boolean;
  redactSecrets: boolean;
}

export interface PairStatusResponse {
  state: "pending" | "approved" | "denied" | "expired";
  token?: string;
  device?: DeviceInfo;
}

export interface RemoteProject {
  id?: number;
  name: string;
  folder: string;
  running?: boolean;
  asking?: boolean;
}

export interface RemoteChoice {
  id: string;
  name: string;
  kind: string;
  nonce?: string;
}

export interface RemoteQuestion {
  text: string;
  options?: string[];
  multi?: boolean;
  answer?: string;
}

export interface RemoteGate {
  nonce?: string;
  projectId?: number;
  threadId: string;
  threadTitle?: string;
  entryId?: number;
  kind: "approval" | "permission" | "question" | "artifact" | string;
  verb?: string;
  action?: string;
  title?: string;
  words?: string;
  wordsSha256?: string;
  command?: string;
  path?: string;
  dir?: string;
  why?: string;
  outside?: boolean;
  choices?: RemoteChoice[];
  question?: RemoteQuestion;
  expiresAt?: string | number;
}

export interface RemoteImageInput {
  data: string;
  mime: string;
  name?: string;
}

export interface SubagentSummary {
  id: string;
  agent?: string;
  title: string;
  status: string;
  focus?: string;
  goal?: string;
  by?: string;
  scope?: string[];
  waitsOn?: string[];
  pendingGates?: number;
  updated?: number | string;
}

export interface RemoteThreadSummary {
  id: string;
  agent?: string;
  title: string;
  status: "starting" | "idle" | "checking" | "working" | "asking" | "signin" | "broken" | string;
  updated: number | string;
  focus?: string;
  step?: string;
  unread?: boolean;
  pendingGates?: number;
  pending?: number | boolean;
  turns?: number;
  problem?: string;
  supportsImages?: boolean;
  parentId?: string;
  goal?: string;
  childCount?: number;
  childAsking?: number;
  childWorking?: number;
}

export interface RemoteStateResponse {
  project: RemoteProject | null;
  projects: RemoteProject[];
  threads: RemoteThreadSummary[];
  pendingGates: RemoteGate[];
  appRunning: boolean;
}

export interface RemoteToolInfo {
  id?: string;
  kind?: string;
  title?: string;
  status?: string;
  command?: string;
  path?: string;
  output?: string;
  why?: string;
  outside?: boolean;
  words?: string;
  weft?: string;
  files?: { path: string; line?: number }[];
  question?: RemoteQuestion;
  choices?: RemoteChoice[];
  diffs?: { path: string; plus?: number; minus?: number; added?: number; removed?: number }[];
}

export interface RemoteEntry {
  id: number;
  v?: number;
  type: "user" | "text" | "thought" | "tool" | "plan" | "note" | "checks" | "goal" | string;
  text?: string;
  tool?: RemoteToolInfo;
  plan?: { text: string; status: string }[];
  checks?: { name: string; status: string; output?: string }[];
  files?: string[];
  imageCount?: number;
  imageNames?: string[];
  began?: number;
  ended?: number;
}

export interface RemoteThreadDetail {
  thread: RemoteThreadSummary;
  entries: RemoteEntry[];
  gates: RemoteGate[];
  parent?: SubagentSummary;
  children?: SubagentSummary[];
}

export interface RemoteDiffFile {
  path: string;
  added: number;
  removed: number;
  patch: string;
  redacted?: boolean;
  truncated?: boolean;
}

export interface RemoteDiffsResponse {
  files: RemoteDiffFile[];
}

export interface RemoteWsEvent {
  type: "state" | "thread" | "entries" | "gate" | "locked" | "revoked";
  data: unknown;
}

export class ApiError extends Error {
  status: number;
  code: string;

  constructor(status: number, message: string, code = "") {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
  }
}

let sessionToken = "";

export function setSessionToken(token: string) {
  sessionToken = token;
}

export function clearSessionToken() {
  sessionToken = "";
}

async function parseError(res: Response): Promise<ApiError> {
  const ct = res.headers.get("content-type") ?? "";
  if (ct.includes("application/json")) {
    try {
      const body = (await res.json()) as { error?: string; message?: string; code?: string };
      const msg = body.error || body.message || res.statusText || `Request failed (${res.status})`;
      return new ApiError(res.status, msg, body.code ?? "");
    } catch {
      // fall through
    }
  }
  try {
    const text = (await res.text()).trim();
    if (text) return new ApiError(res.status, text);
  } catch {
    // fall through
  }
  return new ApiError(res.status, res.statusText || `Request failed (${res.status})`);
}

async function request<T>(
  method: "GET" | "POST",
  path: string,
  opts: { body?: object; bearer?: string; signal?: AbortSignal } = {},
): Promise<T> {
  const headers: Record<string, string> = {};
  if (method === "POST") {
    headers["X-Weft-Remote"] = "1";
    headers["Content-Type"] = "application/json";
  }
  const token = opts.bearer ?? sessionToken;
  if (token) headers["Authorization"] = `Bearer ${token}`;

  const res = await fetch(path, {
    method,
    credentials: "same-origin",
    headers,
    body: method === "POST" ? JSON.stringify(opts.body ?? {}) : undefined,
    signal: opts.signal,
  });

  if (!res.ok) throw await parseError(res);
  if (res.status === 204) return undefined as T;
  const ct = res.headers.get("content-type") ?? "";
  if (!ct.includes("application/json")) return undefined as T;
  return (await res.json()) as T;
}

export const getHealth = (signal?: AbortSignal) =>
  request<HealthInfo>("GET", "/remote/api/health", { signal });

export const submitPair = (code: string, label: string) =>
  request<PairStartResponse>("POST", "/remote/api/pair", { body: { code, label } });

export const getPairStatus = (pendingId: string, pollToken: string, signal?: AbortSignal) =>
  request<PairStatusResponse>(
    "GET",
    `/remote/api/pair/status?id=${encodeURIComponent(pendingId)}`,
    { bearer: pollToken, signal },
  );

export const getMe = (signal?: AbortSignal) =>
  request<DeviceInfo>("GET", "/remote/api/me", { signal });

export const lockRemote = () =>
  request<{ ok?: boolean; locked?: boolean }>("POST", "/remote/api/lock", { body: {} });

export const logoutRemote = () =>
  request<{ ok?: boolean }>("POST", "/remote/api/logout", { body: {} });

export const getState = (signal?: AbortSignal) =>
  request<RemoteStateResponse>("GET", "/remote/api/state", { signal });

export const openProject = (folder: string) =>
  request<RemoteStateResponse>("POST", "/remote/api/project/open", { body: { folder } });

export const getThread = (id: string, signal?: AbortSignal) =>
  request<RemoteThreadDetail>("GET", `/remote/api/thread?id=${encodeURIComponent(id)}`, { signal });

export const answerGate = (payload: {
  nonce: string;
  choice?: string;
  text?: string;
  selected?: string[];
}) => request<{ ok?: boolean; status?: string }>("POST", "/remote/api/gate/answer", { body: payload });

export const stopThread = (id: string) =>
  request<{ ok?: boolean }>("POST", "/remote/api/thread/stop", { body: { id } });

export const createThread = (payload: { agentId?: string; text: string; images?: RemoteImageInput[] }) =>
  request<{ id?: string; thread?: RemoteThreadSummary }>("POST", "/remote/api/thread/new", { body: payload });

export const sendThreadMessage = (id: string, text: string, images?: RemoteImageInput[]) =>
  request<{ ok?: boolean }>("POST", "/remote/api/thread/send", {
    body: images?.length ? { id, text, images } : { id, text },
  });

export const getDiffs = (threadId: string, signal?: AbortSignal) =>
  request<RemoteDiffsResponse>(
    "GET",
    `/remote/api/diffs?threadId=${encodeURIComponent(threadId)}`,
    { signal },
  );

export async function getScreenshot(signal?: AbortSignal): Promise<Blob> {
  const headers: Record<string, string> = {};
  if (sessionToken) headers["Authorization"] = `Bearer ${sessionToken}`;
  const res = await fetch("/remote/api/screenshot", {
    method: "GET",
    credentials: "same-origin",
    headers,
    signal,
    cache: "no-store",
  });
  if (!res.ok) throw await parseError(res);
  return await res.blob();
}

export interface RemoteSocketHandle {
  close: () => void;
  reconnectNow: () => void;
}

export function connectRemoteSocket(handlers: {
  onEvent: (ev: RemoteWsEvent) => void;
  onState: (state: ConnState) => void;
}): RemoteSocketHandle {
  let ws: WebSocket | null = null;
  let stopped = false;
  let attempt = 0;
  let timer: number | null = null;

  const clearTimer = () => {
    if (timer !== null) {
      window.clearTimeout(timer);
      timer = null;
    }
  };

  const scheduleReconnect = () => {
    if (stopped) return;
    clearTimer();
    const base = Math.min(16000, 1000 * 2 ** Math.min(attempt, 4));
    const jitter = Math.floor(Math.random() * 400);
    attempt++;
    handlers.onState(navigator.onLine ? "reconnecting" : "offline");
    timer = window.setTimeout(open, base + jitter);
  };

  const open = () => {
    if (stopped) return;
    clearTimer();
    if (ws) {
      try {
        ws.onopen = null;
        ws.onmessage = null;
        ws.onerror = null;
        ws.onclose = null;
        ws.close();
      } catch {
        // ignore
      }
      ws = null;
    }
    const proto = location.protocol === "https:" ? "wss:" : "ws:";
    const url = `${proto}//${location.host}/remote/ws`;
    try {
      ws = new WebSocket(url);
    } catch {
      scheduleReconnect();
      return;
    }

    ws.onopen = () => {
      attempt = 0;
      handlers.onState("live");
    };

    ws.onmessage = (msg) => {
      if (typeof msg.data !== "string") return;
      try {
        const parsed = JSON.parse(msg.data) as RemoteWsEvent;
        if (parsed && typeof parsed.type === "string") handlers.onEvent(parsed);
      } catch {
        // ignore malformed frame
      }
    };

    ws.onerror = () => {
      // onclose handles reconnect
    };

    ws.onclose = () => {
      ws = null;
      if (!stopped) scheduleReconnect();
    };
  };

  const onOnline = () => {
    if (stopped) return;
    attempt = 0;
    open();
  };

  const onOffline = () => {
    if (stopped) return;
    handlers.onState("offline");
  };

  const onVisible = () => {
    if (stopped || document.visibilityState !== "visible") return;
    if (!ws || ws.readyState === WebSocket.CLOSED) {
      attempt = 0;
      open();
    }
  };

  window.addEventListener("online", onOnline);
  window.addEventListener("offline", onOffline);
  document.addEventListener("visibilitychange", onVisible);

  handlers.onState(navigator.onLine ? "reconnecting" : "offline");
  open();

  return {
    reconnectNow() {
      if (stopped) return;
      attempt = 0;
      open();
    },
    close() {
      stopped = true;
      clearTimer();
      window.removeEventListener("online", onOnline);
      window.removeEventListener("offline", onOffline);
      document.removeEventListener("visibilitychange", onVisible);
      if (ws) {
        try {
          ws.onopen = null;
          ws.onmessage = null;
          ws.onerror = null;
          ws.onclose = null;
          ws.close();
        } catch {
          // ignore
        }
        ws = null;
      }
    },
  };
}

export function scopeLabel(scope: RemoteScope): string {
  switch (scope) {
    case "read":
      return "Read-only";
    case "approve":
      return "Approve";
    case "prompt":
      return "Full prompt";
  }
}

export function formatAge(ts: number | string | undefined): string {
  if (!ts) return "";
  const ms = typeof ts === "number" ? (ts < 1e12 ? ts * 1000 : ts) : Date.parse(ts);
  if (!Number.isFinite(ms)) return "";
  const diff = Math.max(0, Date.now() - ms);
  const sec = Math.floor(diff / 1000);
  if (sec < 60) return "now";
  const min = Math.floor(sec / 60);
  if (min < 60) return `${min}m`;
  const hr = Math.floor(min / 60);
  if (hr < 24) return `${hr}h`;
  const d = Math.floor(hr / 24);
  return `${d}d`;
}
