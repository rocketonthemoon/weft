// Typed HTTP + WebSocket client for weft remote.
// All POSTs include X-Weft-Remote: 1; auth rides on HttpOnly cookie (with optional in-memory Bearer fallback).
import type { Elicitation, Meter, Pool, Quota } from "../live/agentTypes.ts";

export type { Meter, Pool, Quota };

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
  /** All files, if there are several. */
  paths?: string[];
  dir?: string;
  /** What else belongs to the command, such as an environment. */
  more?: string;
  /** What would change, to the last line. */
  diffs?: { path: string; plus: number; minus: number; hunks: { oldLine: number; newLine: number; lines: { op: string; text: string }[] }[] }[];
  /** A part can't be shown here, so only the computer can allow it. */
  hidden?: boolean;
  why?: string;
  /** What the agent shows with its question, such as a plan. */
  text?: string;
  outside?: boolean;
  choices?: RemoteChoice[];
  question?: RemoteQuestion;
  form?: Elicitation;
  expiresAt?: string | number;
}

export interface RemoteImageInput {
  data: string;
  mime: string;
  name?: string;
}

export interface PendingAttachment {
  id: string;
  name: string;
  mime: string;
  data: string; // raw base64, no data: prefix
  bytes: number;
  previewUrl: string;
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

export interface RemoteCommand {
  name: string;
  about: string;
  hint?: string;
}

export interface RemoteOptionValue {
  value: string;
  name: string;
  about?: string;
  /** It can only be chosen on the computer. */
  locked?: boolean;
}

export interface RemoteOption {
  id: string;
  name: string;
  category?: string;
  value: string;
  values: RemoteOptionValue[];
  asks?: string;
}

export interface RemoteWaiting {
  id: number;
  text: string;
  given?: boolean;
  kept?: boolean;
  from?: string;
  marked?: boolean; // it can only be changed on the computer
}

export interface RemoteThreadSummary {
  /** Files that the agent changed, and their lines. */
  changed?: number;
  plus?: number;
  minus?: number;
  id: string;
  agent?: string;
  title: string;
  status: "starting" | "idle" | "checking" | "working" | "asking" | "signin" | "broken" | string;
  updated: number | string;
  focus?: string;
  step?: string;
  pendingGates?: number;
  pending?: number | boolean;
  turns?: number;
  problem?: string;
  supportsImages?: boolean;
  met?: boolean;
  parentId?: string;
  goal?: string;
  childCount?: number;
  childAsking?: number;
  childWorking?: number;
  used?: number;
  size?: number;
  quota?: Quota;
  commands?: RemoteCommand[];
  access?: string;
  options?: RemoteOption[];
  stopping?: boolean;
  queue?: RemoteWaiting[];
}

export interface ThreadUsageResponse {
  told: boolean;
  thread: RemoteThreadSummary;
}

export interface RemoteAgent {
  id: string;
  name: string;
  isDefault?: boolean;
}

export interface RemoteFileItem {
  path: string;
  risky?: boolean;
}

export interface RemoteFolderEntry {
  name: string;
  path: string;
}

export interface RemoteFolderList {
  current: string;
  parent?: string;
  canGoUp: boolean;
  entries: RemoteFolderEntry[];
}

export interface RemoteStateResponse {
  project: RemoteProject | null;
  projects: RemoteProject[];
  agents?: RemoteAgent[];
  threads: RemoteThreadSummary[];
  pendingGates: RemoteGate[];
  appRunning: boolean;
}

export interface RemoteDiffLine {
  op: string;
  text: string;
}

export interface RemoteDiffHunk {
  oldLine?: number;
  newLine?: number;
  lines?: RemoteDiffLine[];
  yours?: boolean;
}

export interface RemoteToolDiff {
  path: string;
  plus?: number;
  minus?: number;
  added?: number;
  removed?: number;
  hunks?: RemoteDiffHunk[];
  redacted?: boolean;
  truncated?: boolean;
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
  about?: string;
  /** It waits for the person in weft's window: a site wants to know that there is one. */
  waits?: boolean;
  outside?: boolean;
  words?: string;
  weft?: string;
  files?: { path: string; line?: number }[];
  question?: RemoteQuestion;
  elicitation?: Elicitation;
  /** It was not done: the person said no, or stopped the agent before they answered. */
  never?: boolean;
  choices?: RemoteChoice[];
  diffs?: RemoteToolDiff[];
  /** What the agent gave it, and how many pictures it gave back. */
  input?: Record<string, unknown>;
  pictures?: number;
  /** How a command in the background is, and with which code it ended. */
  back?: "running" | "done" | "failed" | "stopped";
  code?: number;
}

export interface RemoteEntry {
  id: number;
  v?: number;
  type: "user" | "text" | "thought" | "tool" | "plan" | "note" | "checks" | "goal" | string;
  text?: string;
  tool?: RemoteToolInfo;
  /** It is a subagent, and tool says how it goes. */
  sub?: { id: string; about?: string; task?: string; report?: string; canStop?: boolean };
  /** The subagent that did this. */
  of?: string;
  auto?: string;
  /** What ended behind the talk, as its entry. */
  ends?: number;
  compact?: { from?: number; is: "running" | "done" | "failed" | "stopped"; error?: string };
  plan?: { text: string; status: string }[];
  checks?: { name: string; status: string; output?: string }[];
  files?: string[];
  imageCount?: number;
  imageNames?: string[];
  began?: number;
  ended?: number;
  /** For the person, in ms. */
  waited?: number;
  /** Read while the agent worked on the message before. */
  midway?: boolean;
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
  type: "state" | "thread" | "entries" | "gate" | "locked" | "revoked" | "scope" | "prefs";
  data: unknown;
}

export class ApiError extends Error {
  status: number;
  code: string;
  size?: number;
  downloadUrl?: string;

  constructor(status: number, message: string, code = "", size?: number, downloadUrl?: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
    this.size = size;
    this.downloadUrl = downloadUrl;
  }
}

let sessionToken = "";

export function setSessionToken(token: string) {
  sessionToken = token;
}

export function clearSessionToken() {
  sessionToken = "";
}

export function newIdempotencyKey(): string {
  if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") {
    return crypto.randomUUID();
  }
  return `m-${Date.now()}-${Math.random().toString(36).slice(2, 12)}`;
}

async function parseError(res: Response): Promise<ApiError> {
  if (res.status === 502 || res.status === 503 || res.status === 504) {
    return new ApiError(res.status, "weft on your computer is unreachable or restarting.");
  }
  const ct = res.headers.get("content-type") ?? "";
  if (ct.includes("application/json")) {
    try {
      const body = (await res.json()) as {
        error?: string;
        message?: string;
        code?: string;
        size?: number;
        downloadUrl?: string;
      };
      const msg = body.error || body.message || res.statusText || `Request failed (${res.status})`;
      return new ApiError(res.status, msg, body.code ?? "", body.size, body.downloadUrl);
    } catch {
      // fall through
    }
  }
  try {
    const text = (await res.text()).trim();
    if (text && !text.startsWith("<")) return new ApiError(res.status, text);
  } catch {
    // fall through
  }
  return new ApiError(res.status, res.statusText || `Request failed (${res.status})`);
}

function mergeSignal(caller: AbortSignal | undefined, timeoutMs: number): {
  signal: AbortSignal;
  cleanup: () => void;
  timedOut: () => boolean;
} {
  const controller = new AbortController();
  let didTimeout = false;
  const timer = window.setTimeout(() => {
    didTimeout = true;
    controller.abort();
  }, timeoutMs);

  const onCallerAbort = () => controller.abort();
  if (caller) {
    if (caller.aborted) controller.abort();
    else caller.addEventListener("abort", onCallerAbort, { once: true });
  }

  return {
    signal: controller.signal,
    timedOut: () => didTimeout,
    cleanup: () => {
      window.clearTimeout(timer);
      if (caller) caller.removeEventListener("abort", onCallerAbort);
    },
  };
}

async function request<T>(
  method: "GET" | "POST",
  path: string,
  opts: {
    body?: object;
    bearer?: string;
    signal?: AbortSignal;
    timeoutMs?: number;
    headers?: Record<string, string>;
  } = {},
): Promise<T> {
  const headers: Record<string, string> = { ...(opts.headers ?? {}) };
  if (method === "POST") {
    headers["X-Weft-Remote"] = "1";
    headers["Content-Type"] = "application/json";
  }
  const token = opts.bearer ?? sessionToken;
  if (token) headers["Authorization"] = `Bearer ${token}`;

  const merged = mergeSignal(opts.signal, opts.timeoutMs ?? 15000);
  try {
    const res = await fetch(path, {
      method,
      credentials: "same-origin",
      headers,
      body: method === "POST" ? JSON.stringify(opts.body ?? {}) : undefined,
      signal: merged.signal,
      cache: "no-store",
    });

    if (!res.ok) throw await parseError(res);
    if (res.status === 204) return undefined as T;
    const ct = res.headers.get("content-type") ?? "";
    if (!ct.includes("application/json")) return undefined as T;
    return (await res.json()) as T;
  } catch (err) {
    if (err instanceof ApiError) throw err;
    if (merged.timedOut()) {
      throw new ApiError(0, "Request timed out. Check your connection to your computer.");
    }
    if (err instanceof TypeError) throw new ApiError(0, AWAY);
    throw err;
  } finally {
    merged.cleanup();
  }
}

/** What a request that did not get there says. The browser's own words are "Failed to fetch". */
const AWAY = "Your computer could not be reached. Check that it is on and weft is open, then try again.";

export const getHealth = (signal?: AbortSignal) =>
  request<HealthInfo>("GET", "/remote/api/health", { signal, timeoutMs: 8000 });

export const submitPair = (code: string, label: string) =>
  request<PairStartResponse>("POST", "/remote/api/pair", {
    body: { code, label },
    timeoutMs: 15000,
  });

export const getPairStatus = (pendingId: string, pollToken: string, signal?: AbortSignal) =>
  request<PairStatusResponse>(
    "GET",
    `/remote/api/pair/status?id=${encodeURIComponent(pendingId)}`,
    { bearer: pollToken, signal, timeoutMs: 8000 },
  );

export const getMe = (signal?: AbortSignal) =>
  request<DeviceInfo>("GET", "/remote/api/me", { signal, timeoutMs: 8000 });

export const lockRemote = () =>
  request<{ ok?: boolean; locked?: boolean }>("POST", "/remote/api/lock", {
    body: {},
    timeoutMs: 15000,
  });

export const logoutRemote = () =>
  request<{ ok?: boolean }>("POST", "/remote/api/logout", { body: {}, timeoutMs: 15000 });

export const getState = (signal?: AbortSignal) =>
  request<RemoteStateResponse>("GET", "/remote/api/state", { signal, timeoutMs: 15000 });

export const openProject = (folder: string) =>
  request<RemoteStateResponse>("POST", "/remote/api/project/open", {
    body: { folder },
    timeoutMs: 15000,
  });

export const getThread = (id: string, signal?: AbortSignal) =>
  request<RemoteThreadDetail>("GET", `/remote/api/thread?id=${encodeURIComponent(id)}`, {
    signal,
    timeoutMs: 15000,
  });

export const answerGate = (payload: {
  nonce: string;
  choice?: string;
  text?: string;
  selected?: string[];
  values?: Record<string, unknown>;
}) =>
  request<{ ok?: boolean; status?: string }>("POST", "/remote/api/gate/answer", {
    body: payload,
    timeoutMs: 15000,
  });

export const stopThread = (id: string) =>
  request<{ ok?: boolean }>("POST", "/remote/api/thread/stop", {
    body: { id },
    timeoutMs: 15000,
  });

/** Stops one subagent of an agent. */
export const stopSub = (id: string, sub: string) =>
  request<{ ok?: boolean }>("POST", "/remote/api/thread/stop-sub", { body: { id, sub }, timeoutMs: 15000 });

/** What a command in the background printed until now. */
export const getPrinted = (id: string, entry: number) =>
  request<{ text: string }>("GET", `/remote/api/thread/printed?id=${encodeURIComponent(id)}&entry=${entry}`, { timeoutMs: 8000 });

export const refreshThreadUsage = (id: string) =>
  request<ThreadUsageResponse>("POST", "/remote/api/thread/usage", {
    body: { id },
    timeoutMs: 35000,
  });

export const setThreadOption = (id: string, option: string, value: string) =>
  request<RemoteThreadSummary>("POST", "/remote/api/thread/option", {
    body: { id, option, value },
    timeoutMs: 15000,
  });

export const setThreadAccess = (id: string, access: "ask" | "risky") =>
  request<RemoteThreadSummary>("POST", "/remote/api/thread/access", {
    body: { id, access },
    timeoutMs: 15000,
  });

export const createThread = (
  payload: { agentId?: string; text?: string; images?: RemoteImageInput[]; files?: string[] },
  idempotencyKey?: string,
) =>
  request<{ id?: string; thread?: RemoteThreadSummary }>("POST", "/remote/api/thread/new", {
    body: payload,
    timeoutMs: payload.images?.length ? 60000 : 15000,
    headers: idempotencyKey ? { "Idempotency-Key": idempotencyKey } : undefined,
  });

export const sendThreadMessage = (
  id: string,
  text: string,
  images?: RemoteImageInput[],
  idempotencyKey?: string,
  files?: string[],
  now = false,
) =>
  request<{ ok?: boolean }>("POST", "/remote/api/thread/send", {
    body: {
      id,
      text,
      ...(images?.length ? { images } : {}),
      ...(files?.length ? { files } : {}),
      ...(now ? { now: true } : {}),
    },
    timeoutMs: images?.length ? 60000 : 15000,
    headers: idempotencyKey ? { "Idempotency-Key": idempotencyKey } : undefined,
  });

export const queueThreadAction = (id: string, waiting: number, send: boolean) =>
  request<{ ok?: boolean }>("POST", "/remote/api/thread/queue", {
    body: { id, waiting, send },
    timeoutMs: 15000,
  });

/** Takes a message back that waits, to change it. */
export const takeQueued = (id: string, waiting: number) =>
  request<{ text: string; images?: RemoteImageInput[]; files?: string[] }>("POST", "/remote/api/thread/queue", {
    body: { id, waiting, edit: true },
    timeoutMs: 30000,
  });

export const listFiles = (query = "", signal?: AbortSignal) =>
  request<{ files: RemoteFileItem[] }>(
    "GET",
    query.trim() ? `/remote/api/files?q=${encodeURIComponent(query.trim())}` : "/remote/api/files",
    { signal, timeoutMs: 10000 },
  );

export const uploadExternalFile = (name: string, data: string, signal?: AbortSignal) =>
  request<{ path: string; name: string; size: number }>("POST", "/remote/api/file/upload", {
    body: { name, data },
    signal,
    timeoutMs: 60000,
  });

export const listFolders = (dir = "", signal?: AbortSignal) =>
  request<RemoteFolderList>(
    "GET",
    dir.trim() ? `/remote/api/folders?dir=${encodeURIComponent(dir.trim())}` : "/remote/api/folders",
    { signal, timeoutMs: 15000 },
  );

export const createProject = (parent: string, name: string) =>
  request<RemoteStateResponse>("POST", "/remote/api/project/create", {
    body: { parent, name },
    timeoutMs: 15000,
  });

export const getDiffs = (threadId: string, signal?: AbortSignal) =>
  request<RemoteDiffsResponse>(
    "GET",
    `/remote/api/diffs?threadId=${encodeURIComponent(threadId)}`,
    { signal, timeoutMs: 15000 },
  );

export function getThreadImageUrl(threadId: string, entryId: number, idx: number, step = false): string {
  return `/remote/api/thread/image?threadId=${encodeURIComponent(threadId)}&entryId=${encodeURIComponent(String(entryId))}&idx=${encodeURIComponent(String(idx))}${step ? "&step=1" : ""}`;
}

export function getProjectImageUrl(relPath: string): string {
  return `/remote/api/file/raw?path=${encodeURIComponent(relPath)}`;
}

/** A file that the agent handed over in a step. */
export const getThreadFileUrl = (threadId: string, entryId: number, idx: number) =>
  `/remote/api/thread/file?threadId=${encodeURIComponent(threadId)}&entryId=${entryId}&idx=${idx}`;

export function getThreadReferencedImageUrl(threadId: string, absPath: string): string {
  return `/remote/api/file/raw?threadId=${encodeURIComponent(threadId)}&path=${encodeURIComponent(absPath)}`;
}

export interface RemoteDocJsonResponse {
  name: string;
  size: number;
  text: string;
  redacted: boolean;
}

export function getDocUrl(
  filePath: string,
  opts: { threadId?: string; download?: boolean; format?: "json" } = {},
): string {
  const params = new URLSearchParams();
  if (opts.threadId) params.set("threadId", opts.threadId);
  params.set("path", filePath);
  if (opts.download) params.set("download", "1");
  if (opts.format) params.set("format", opts.format);
  return `/remote/api/file/doc?${params.toString()}`;
}

export const fetchDocMarkdown = (filePath: string, threadId?: string, signal?: AbortSignal) =>
  request<RemoteDocJsonResponse>("GET", getDocUrl(filePath, { threadId, format: "json" }), {
    signal,
    timeoutMs: 20000,
  });

export async function probeFileTooLarge(
  url: string,
): Promise<{ size?: number; downloadUrl?: string } | null> {
  const ac = new AbortController();
  const headers: Record<string, string> = { Range: "bytes=0-0" };
  if (sessionToken) headers["Authorization"] = `Bearer ${sessionToken}`;
  const timer = window.setTimeout(() => ac.abort(), 6000);
  try {
    const res = await fetch(url, {
      method: "GET",
      credentials: "same-origin",
      headers,
      signal: ac.signal,
      cache: "no-store",
    });
    if (res.status === 413) {
      const body = (await res.json().catch(() => ({}))) as {
        size?: number;
        downloadUrl?: string;
      };
      return { size: body.size, downloadUrl: body.downloadUrl };
    }
    ac.abort();
    return null;
  } catch {
    return null;
  } finally {
    window.clearTimeout(timer);
  }
}

export async function getScreenshot(signal?: AbortSignal): Promise<Blob> {
  const headers: Record<string, string> = {};
  if (sessionToken) headers["Authorization"] = `Bearer ${sessionToken}`;
  const merged = mergeSignal(signal, 30000);
  try {
    const res = await fetch("/remote/api/screenshot", {
      method: "GET",
      credentials: "same-origin",
      headers,
      signal: merged.signal,
      cache: "no-store",
    });
    if (!res.ok) throw await parseError(res);
    return await res.blob();
  } catch (err) {
    if (err instanceof ApiError) throw err;
    if (merged.timedOut()) {
      throw new ApiError(0, "Screenshot timed out. Check your connection to your computer.");
    }
    if (err instanceof TypeError) throw new ApiError(0, AWAY);
    throw err;
  } finally {
    merged.cleanup();
  }
}

export interface RemoteSocketHandle {
  close: () => void;
  reconnectNow: () => void;
}

export function connectRemoteSocket(handlers: {
  onEvent: (ev: RemoteWsEvent) => void;
  onState: (state: ConnState) => void;
  onOpen?: () => void;
  onNeedAuthProbe?: () => void;
  manageVisibility?: boolean;
}): RemoteSocketHandle {
  let ws: WebSocket | null = null;
  let stopped = false;
  let attempt = 0;
  let consecutiveCloses = 0;
  let timer: number | null = null;
  let connectTimer: number | null = null;
  let onlineTimer: number | null = null;
  let quiet = 0;
  let hiddenAt = 0;
  const manageVisibility = handlers.manageVisibility !== false;

  const clearTimers = () => {
    if (timer !== null) {
      window.clearTimeout(timer);
      timer = null;
    }
    if (connectTimer !== null) {
      window.clearTimeout(connectTimer);
      connectTimer = null;
    }
  };

  /** The computer says every 25 seconds that it is there. One that sleeps says nothing, and closes nothing. */
  const heard = () => {
    window.clearTimeout(quiet);
    quiet = window.setTimeout(() => {
      teardownSocket();
      scheduleReconnect();
    }, 40000);
  };

  const teardownSocket = () => {
    window.clearTimeout(quiet);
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
  };

  const scheduleReconnect = () => {
    if (stopped) return;
    clearTimers();
    consecutiveCloses++;
    if (consecutiveCloses >= 2 && handlers.onNeedAuthProbe) {
      handlers.onNeedAuthProbe();
    }
    const base = Math.min(16000, 1000 * 2 ** Math.min(attempt, 4));
    const jitter = Math.floor(Math.random() * 400);
    attempt++;
    const unreachable = !navigator.onLine || consecutiveCloses >= 3;
    handlers.onState(unreachable ? "offline" : "reconnecting");
    timer = window.setTimeout(open, base + jitter);
  };

  const open = () => {
    if (stopped) return;
    clearTimers();
    teardownSocket();
    // Once it is said that the computer is away, it stays said until it is back.
    handlers.onState(navigator.onLine && consecutiveCloses < 3 ? "reconnecting" : "offline");

    const proto = location.protocol === "https:" ? "wss:" : "ws:";
    const url = `${proto}//${location.host}/remote/ws`;
    try {
      ws = new WebSocket(url);
    } catch {
      scheduleReconnect();
      return;
    }

    // Abort stuck CONNECTING handshakes after 10s.
    connectTimer = window.setTimeout(() => {
      connectTimer = null;
      if (ws && ws.readyState === WebSocket.CONNECTING) {
        teardownSocket();
        scheduleReconnect();
      }
    }, 10000);

    ws.onopen = () => {
      if (connectTimer !== null) {
        window.clearTimeout(connectTimer);
        connectTimer = null;
      }
      attempt = 0;
      consecutiveCloses = 0;
      heard();
      handlers.onState("live");
      handlers.onOpen?.();
    };

    ws.onmessage = (msg) => {
      heard();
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
      window.clearTimeout(quiet);
      if (connectTimer !== null) {
        window.clearTimeout(connectTimer);
        connectTimer = null;
      }
      ws = null;
      if (!stopped) scheduleReconnect();
    };
  };

  const onOnline = () => {
    if (stopped) return;
    if (onlineTimer !== null) window.clearTimeout(onlineTimer);
    onlineTimer = window.setTimeout(() => {
      onlineTimer = null;
      if (stopped) return;
      attempt = 0;
      open();
    }, 250);
  };

  const onOffline = () => {
    if (stopped) return;
    if (onlineTimer !== null) {
      window.clearTimeout(onlineTimer);
      onlineTimer = null;
    }
    clearTimers();
    teardownSocket();
    handlers.onState("offline");
  };

  const onVisible = () => {
    if (stopped) return;
    if (document.visibilityState === "hidden") {
      hiddenAt = Date.now();
      return;
    }
    const longHidden = hiddenAt > 0 && Date.now() - hiddenAt > 20000;
    hiddenAt = 0;
    if (longHidden || !ws || ws.readyState === WebSocket.CLOSED || ws.readyState === WebSocket.CLOSING) {
      attempt = 0;
      open();
    }
  };

  window.addEventListener("online", onOnline);
  window.addEventListener("offline", onOffline);
  if (manageVisibility) document.addEventListener("visibilitychange", onVisible);

  open();

  return {
    reconnectNow() {
      if (stopped) return;
      attempt = 0;
      open();
    },
    close() {
      stopped = true;
      clearTimers();
      if (onlineTimer !== null) {
        window.clearTimeout(onlineTimer);
        onlineTimer = null;
      }
      window.removeEventListener("online", onOnline);
      window.removeEventListener("offline", onOffline);
      if (manageVisibility) document.removeEventListener("visibilitychange", onVisible);
      teardownSocket();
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
