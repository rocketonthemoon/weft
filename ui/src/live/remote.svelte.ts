// Typed store and API client for Weft Remote desktop settings (/live/remote/*).
import { call } from "./api.ts";

export type RemoteScope = "read" | "approve" | "prompt";
export type RemoteRunState = "off" | "listening" | "locked" | "error";

export interface TailscaleStatus {
  installed: boolean;
  running: boolean;
  hostname: string;
  url: string;
  serveCmd: string;
  backendState?: string;
  certsEnabled?: boolean;
  serveActive?: boolean;
  serveOwned?: boolean;
  serveUrl?: string;
  servePort?: number;
  serveTarget?: string;
  serveHttpsPort?: number;
  serveConflict?: boolean;
  serveError?: string;
  funnelEnabled?: boolean;
  unserveCmd?: string;
}

export type TailscaleViewState = "not-installed" | "stopped" | "certs-disabled" | "conflict" | "serving" | "ready";

export interface RemotePairCode {
  code: string;
  expiresAt: number;
  failedAttempts: number;
  maxAttempts?: number;
}

export interface RemotePendingDevice {
  id: string;
  label: string;
  addr: string;
  userAgent: string;
  requestedAt: number;
  expiresAt: number;
}

export interface RemoteDevice {
  id: string;
  maskedId?: string;
  label: string;
  scope: RemoteScope;
  createdAt: number;
  lastSeen: number;
  addr?: string;
  userAgent?: string;
}

export interface RemotePrefs {
  redactSecrets: boolean;
  allowScreenshots: boolean;
  maxDiffLines: number;
  port: number;
}

export interface RemoteAuditEntry {
  id: number;
  at: number;
  actor: string;
  action: string;
  target: string;
  result: string;
  detail?: string;
}

export interface RemoteStatus {
  enabled: boolean;
  state: RemoteRunState;
  running: boolean;
  locked: boolean;
  lockReason?: string;
  port: number;
  addr: string;
  error?: string;
  prefs: RemotePrefs;
  tailscale: TailscaleStatus;
  pairing: RemotePairCode | null;
  pending: RemotePendingDevice[];
  devices: RemoteDevice[];
  audit: RemoteAuditEntry[];
  hasOlderAudit?: boolean;
}

export interface RemoteBadge {
  kind: "madder" | "lichen";
  text: string;
  title: string;
  dot?: boolean;
}

export const SCOPE_LABELS: Record<RemoteScope, string> = {
  read: "Read-only",
  approve: "Approve",
  prompt: "Full prompt",
};

export const SCOPE_ORDER: readonly RemoteScope[] = ["read", "approve", "prompt"];

export const DEFAULT_REMOTE_PORT = 4747;
export const DEFAULT_MAX_DIFF_LINES = 120;
export const MAX_PAIR_ATTEMPTS = 5;

const errMsg = (e: unknown) => (e instanceof Error ? e.message : String(e));

export const maskDeviceId = (d: Pick<RemoteDevice, "id" | "maskedId">) => {
  if (d.maskedId) return d.maskedId;
  if (!d.id) return "—";
  return d.id.length <= 8 ? d.id : `…${d.id.slice(-8)}`;
};

export const isSafeTailscaleUrl = (raw?: string) => {
  if (!raw) return "";
  try {
    const u = new URL(raw);
    return u.protocol === "https:" || u.protocol === "http:" ? u.href : "";
  } catch {
    return "";
  }
};

export const preferredTailscaleUrl = (ts?: TailscaleStatus | null): string => {
  if (!ts) return "";
  const serve = isSafeTailscaleUrl(ts.serveUrl);
  if (serve.startsWith("https://")) return serve;
  return isSafeTailscaleUrl(ts.url);
};

export const tailscaleState = (ts?: TailscaleStatus | null): TailscaleViewState => {
  if (!ts || !ts.installed) return "not-installed";
  if (!ts.running) return "stopped";
  if (ts.serveConflict) return "conflict";
  if (ts.serveActive) return "serving";
  if (ts.certsEnabled === false) return "certs-disabled";
  return "ready";
};

export const formatPairCode = (code: string, sep = "-"): string => {
  const raw = code.replace(/[\s-]+/g, "").toUpperCase();
  return raw.length === 8 ? `${raw.slice(0, 4)}${sep}${raw.slice(4)}` : raw;
};

/** Build an HTTPS fragment pairing URL (`/#code=XXXX-XXXX`). Never emits loopback or HTTP links. */
export const pairingLink = (tailscaleUrl: string, code: string): string => {
  const formatted = formatPairCode(code, "-");
  if (!tailscaleUrl || !formatted) return "";
  try {
    const u = new URL(tailscaleUrl);
    if (u.protocol !== "https:") return "";
    const host = u.hostname.toLowerCase();
    if (!host || host === "localhost" || host === "127.0.0.1" || host === "::1" || host === "[::1]") return "";
    return `${u.origin}/#code=${formatted}`;
  } catch {
    return "";
  }
};

export const copyTextFallback = async (text: string): Promise<boolean> => {
  if (!text) return false;
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // Fall through to execCommand fallback below.
  }
  try {
    const el = document.createElement("textarea");
    el.value = text;
    el.setAttribute("readonly", "");
    el.style.position = "fixed";
    el.style.opacity = "0";
    el.style.pointerEvents = "none";
    document.body.appendChild(el);
    el.select();
    const ok = document.execCommand("copy");
    el.remove();
    return ok;
  } catch {
    return false;
  }
};

// Direct API client matching /live/remote/* contract.
export const getRemoteStatus = (forceRefresh = false) =>
  call<RemoteStatus>("GET", forceRefresh ? "/live/remote/status?refresh=1" : "/live/remote/status");
export const setRemoteEnabled = (enabled: boolean, port?: number) =>
  call<RemoteStatus>("POST", "/live/remote/enable", port === undefined ? { enabled } : { enabled, port });
export const updateRemotePrefs = (patch: Partial<RemotePrefs>) =>
  call<RemoteStatus>("POST", "/live/remote/prefs", patch);
export const startRemotePair = () => call<RemoteStatus>("POST", "/live/remote/pair/start", {});
export const cancelRemotePair = () => call<RemoteStatus>("POST", "/live/remote/pair/cancel", {});
export const decideRemotePair = (id: string, trust: boolean, label?: string, scope?: RemoteScope) =>
  call<RemoteStatus>("POST", "/live/remote/pair/decide", { id, trust, ...(label !== undefined ? { label } : {}), ...(scope !== undefined ? { scope } : {}) });
export const setRemoteDeviceScope = (id: string, scope: RemoteScope) =>
  call<RemoteStatus>("POST", "/live/remote/device/scope", { id, scope });
export const revokeRemoteDevice = (id: string) =>
  call<RemoteStatus>("POST", "/live/remote/device/revoke", { id });
export const lockRemote = () => call<RemoteStatus>("POST", "/live/remote/lock", {});
export const unlockRemote = () => call<RemoteStatus>("POST", "/live/remote/unlock", {});
export const clearRemoteAudit = (keepLatest = 20) =>
  call<RemoteStatus>("POST", "/live/remote/audit/clear", { keepLatest });
export const postTailscaleServe = (enabled: boolean, httpsPort?: number) =>
  call<RemoteStatus>("POST", "/live/remote/tailscale/serve", httpsPort === undefined ? { enabled } : { enabled, httpsPort });

function isRemoteStatus(x: unknown): x is RemoteStatus {
  return !!x && typeof x === "object" && "prefs" in x && "devices" in x;
}

function normalizeStatus(s: RemoteStatus): RemoteStatus {
  return {
    ...s,
    prefs: {
      redactSecrets: s.prefs?.redactSecrets ?? true,
      allowScreenshots: s.prefs?.allowScreenshots ?? false,
      maxDiffLines: s.prefs?.maxDiffLines ?? DEFAULT_MAX_DIFF_LINES,
      port: s.prefs?.port ?? DEFAULT_REMOTE_PORT,
    },
    tailscale: {
      installed: s.tailscale?.installed ?? false,
      running: s.tailscale?.running ?? false,
      hostname: s.tailscale?.hostname ?? "",
      url: s.tailscale?.url ?? "",
      serveCmd: s.tailscale?.serveCmd ?? "",
      backendState: s.tailscale?.backendState,
      certsEnabled: s.tailscale?.certsEnabled,
      serveActive: s.tailscale?.serveActive,
      serveOwned: s.tailscale?.serveOwned,
      serveUrl: s.tailscale?.serveUrl,
      servePort: s.tailscale?.servePort,
      serveTarget: s.tailscale?.serveTarget,
      serveHttpsPort: s.tailscale?.serveHttpsPort,
      serveConflict: s.tailscale?.serveConflict,
      serveError: s.tailscale?.serveError,
      funnelEnabled: s.tailscale?.funnelEnabled,
      unserveCmd: s.tailscale?.unserveCmd,
    },
    pending: Array.isArray(s.pending) ? s.pending : [],
    devices: Array.isArray(s.devices) ? s.devices : [],
    audit: Array.isArray(s.audit) ? s.audit : [],
    hasOlderAudit: typeof s.hasOlderAudit === "boolean" ? s.hasOlderAudit : undefined,
  };
}

export class RemoteStore {
  status = $state.raw<RemoteStatus | null>(null);
  loading = $state(false);
  busy = $state("");
  error = $state("");
  stale = $state(false);

  #seq = 0;
  #quietFails = 0;
  #active = new Map<string, Promise<RemoteStatus>>();
  #activeCount = $state(0);

  get isBusy() {
    return this.#activeCount > 0;
  }

  readonly badge = $derived.by<RemoteBadge | null>(() => {
    const s = this.status;
    if (!s) return null;
    if (s.locked) return { kind: "madder", text: "!", title: "Remote access is locked" };
    if (s.state === "error" || s.error) return { kind: "madder", text: "!", title: s.error || "Remote access error" };
    if (s.pending?.length) {
      const n = s.pending.length;
      return { kind: "lichen", text: String(n), title: `${n} device${n === 1 ? "" : "s"} waiting for trust` };
    }
    if (s.running || s.state === "listening") {
      return { kind: "lichen", text: "", title: `Remote access listening on 127.0.0.1:${s.port || s.prefs.port}`, dot: true };
    }
    return null;
  });

  async load(quiet = false, forceRefresh = false): Promise<RemoteStatus | null> {
    const me = ++this.#seq;
    if (!quiet) this.loading = true;
    try {
      const next = normalizeStatus(await getRemoteStatus(forceRefresh));
      if (me !== this.#seq) return this.status;
      this.status = next;
      this.error = "";
      this.#quietFails = 0;
      this.stale = false;
      return next;
    } catch (e) {
      if (me !== this.#seq) return this.status;
      if (!quiet) {
        this.error = errMsg(e);
      } else {
        this.#quietFails++;
        if (this.#quietFails >= 2) this.stale = true;
      }
      return null;
    } finally {
      if (me === this.#seq && !quiet) this.loading = false;
    }
  }

  #run(what: string, fn: () => Promise<RemoteStatus>): Promise<RemoteStatus> {
    const existing = this.#active.get(what);
    if (existing) return existing;

    this.#activeCount++;
    this.busy = what;
    this.error = "";

    const task = (async () => {
      try {
        const res = await fn();
        if (isRemoteStatus(res)) {
          const next = normalizeStatus(res);
          this.#seq++;
          this.status = next;
          this.#quietFails = 0;
          this.stale = false;
          return next;
        }
        const fresh = await this.load(true);
        if (fresh) return fresh;
        return res;
      } catch (e) {
        this.error = errMsg(e);
        throw e;
      } finally {
        this.#active.delete(what);
        this.#activeCount = Math.max(0, this.#activeCount - 1);
        if (this.#activeCount === 0) {
          this.busy = "";
        } else {
          const nextKey = this.#active.keys().next().value;
          if (nextKey) this.busy = nextKey;
        }
      }
    })();

    this.#active.set(what, task);
    return task;
  }

  setEnabled = (enabled: boolean, port?: number) => this.#run("enable", () => setRemoteEnabled(enabled, port));
  updatePrefs = (patch: Partial<RemotePrefs>) => this.#run("prefs", () => updateRemotePrefs(patch));
  startPair = () => this.#run("pair-start", () => startRemotePair());
  cancelPair = () => this.#run("pair-cancel", () => cancelRemotePair());
  decidePair = (id: string, trust: boolean, label?: string, scope?: RemoteScope) =>
    this.#run(`decide:${id}`, () => decideRemotePair(id, trust, label, scope));
  setScope = (id: string, scope: RemoteScope) => this.#run(`scope:${id}`, () => setRemoteDeviceScope(id, scope));
  revokeDevice = (id: string) => this.#run(`revoke:${id}`, () => revokeRemoteDevice(id));
  lock = () => this.#run("lock", () => lockRemote());
  unlock = () => this.#run("unlock", () => unlockRemote());
  clearAudit = (keepLatest = 20) => this.#run("audit-clear", () => clearRemoteAudit(keepLatest));
  setTailscaleServe = (enabled: boolean, httpsPort?: number) =>
    this.#run("ts-serve", () => postTailscaleServe(enabled, httpsPort));
}

export const remote = new RemoteStore();
