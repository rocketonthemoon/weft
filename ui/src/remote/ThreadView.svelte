<script module lang="ts">
  /** Where the person was in each thread, kept in this tab. */
  const PLACES = "weft.places";
  const places = new Map<string, number>((() => { try { return JSON.parse(sessionStorage.getItem(PLACES) ?? "[]"); } catch { return []; } })());
  export function keepPlaces() { try { sessionStorage.setItem(PLACES, JSON.stringify([...places].slice(-50))); } catch { /* no room or no storage */ } }
  export function forgetPlaces() { places.clear(); try { sessionStorage.removeItem(PLACES); } catch { /* there is none */ } }

  /** What was just sent stands in the thread at once, until the computer says it itself. */
  let sent = $state.raw<Record<string, { text: string; after: number; pictures: number }>>({});
  export function justSent(thread: string, text: string, after = 0, pictures = 0) { sent = { ...sent, [thread]: { text, after, pictures } }; }
  export function notSent(thread: string) { const { [thread]: _, ...rest } = sent; sent = rest; }
</script>

<script lang="ts">
  // Thread detail view aligned with weft's Over-and-Under AgentPanel and ToolCard.
  import { setContext, untrack, tick } from "svelte";
  import Says from "../live/Says.svelte";
  import { extractQuickChoices } from "../live/markdown.ts";
  import type { Entry, Thread, Tool } from "../live/agentTypes.ts";
  import { extractArtifacts } from "../live/artifacts.ts";
  import { behind, runs, summary, type Work } from "../live/behind.ts";
  import { memory } from "../live/memory.ts";
  import { gave, hands, helps, now, requests, compacted, folded, rows, step, stepsOf, turn, type Fold } from "../live/steps.ts";
  import { took } from "../live/usage.ts";
  import {
    ApiError,
    answerGate,
    fetchDocMarkdown,
    getDocUrl,
    getProjectImageUrl,
    getThreadFileUrl,
    getThreadImageUrl,
    getThreadReferencedImageUrl,
    listFiles,
    newIdempotencyKey,
    probeFileTooLarge,
    queueThreadAction,
    takeQueued,
    refreshThreadUsage,
    scopeLabel,
    sendThreadMessage,
    setThreadAccess,
    setThreadOption,
    stopSub,
    stopThread,
    uploadExternalFile,
    type ConnState,
    type PendingAttachment,
    type RemoteAgent,
    type RemoteEntry,
    type RemoteFileItem,
    type RemoteGate,
    type RemoteImageInput,
    type RemoteOption,
    type RemoteScope,
    type RemoteThreadSummary,
    type SubagentSummary,
  } from "./api.ts";
  import BehindSheet from "./BehindSheet.svelte";
  import MobileSheet from "./MobileSheet.svelte";
  import { fade } from "svelte/transition";
  import { closes, layer } from "./back.ts";
  import { keep, shareFile, sharesFiles } from "./share.ts";
  import Given from "../live/Given.svelte";
  import { bytes, named, seems, type About, type View } from "../live/given.ts";
  import Look from "../live/Look.svelte";
  import { touches, wide } from "./move.ts";
  import { MediaQuery } from "svelte/reactivity";
  import WorkSheet from "./WorkSheet.svelte";
  import ElicitationForm from "../live/ElicitationForm.svelte";
  import Sources from "./Sources.svelte";
  import { sources } from "../live/sources.ts";
  import Linked from "../live/Linked.svelte";
  import SiteLogos from "../live/SiteLogos.svelte";
  import StepSheet from "./StepSheet.svelte";
  import StatusDot from "./StatusDot.svelte";
  import UsageSheet from "./UsageSheet.svelte";

  const MAX_IMAGES = 4;
  const MAX_RAW_BYTES = 8 * 1024 * 1024;
  const MAX_ENCODED_BYTES = 4 * 1024 * 1024;
  const MAX_EDGE_PX = 1600;
  const PNG_ALPHA_MAX_BYTES = 1024 * 1024;
  const MEDIA_EXT_RE = /\.(png|jpe?g|webp|gif|avif|mp4|m4v|webm|mov)$/i;
  const DOC_MD_RE = /\.(md|markdown)$/i;
  const DOC_PDF_RE = /\.pdf$/i;
  const DOC_DOCX_RE = /\.docx$/i;
  const ALLOWED_MIMES = new Set([
    "image/png",
    "image/jpeg",
    "image/webp",
    "image/heic",
    "image/heif",
    "image/avif",
  ]);
  const EXT_MIME_MAP: Record<string, string> = {
    png: "image/png",
    jpg: "image/jpeg",
    jpeg: "image/jpeg",
    webp: "image/webp",
    heic: "image/heic",
    heif: "image/heif",
    avif: "image/avif",
  };

  let {
    thread,
    entries: every,
    gates,
    parent = null,
    children = [],
    agents = [],
    scope,
    projectFolder = "",
    allowScreenshots = false,
    conn = "live",
    threadError = "",
    loading = false,
    gone = false,
    draft = "",
    attachments = [],
    files = [],
    idempotencyKey = "",
    onDraftChange,
    onAttachmentsChange,
    onAppendAttachments,
    onFilesChange,
    onAppendFiles,
    onRotateIdempotencyKey,
    onback,
    ondiffs: openDiffs,
    oncloseDiffs,
    news = 0,
    newsAsks = false,
    onopenDrawer,
    onopenProjects,
    onnewThreadWithAgent,
    onlockRequest,
    onthreadUpdated,
    drawerOpen = false,
    threadsShown = false,
    onrefresh,
    onlocked,
    onunauthorized,
    onreconnect,
    onopenThread,
    onstopChild,
  }: {
    thread: RemoteThreadSummary;
    entries: RemoteEntry[];
    gates: RemoteGate[];
    parent?: SubagentSummary | null;
    children?: SubagentSummary[];
    agents?: RemoteAgent[];
    scope: RemoteScope;
    projectFolder?: string;
    allowScreenshots?: boolean;
    conn?: ConnState;
    threadError?: string;
    loading?: boolean;
    /** It is not there any more. What was written can still be copied. */
    gone?: boolean;
    draft?: string;
    attachments?: PendingAttachment[];
    files?: string[];
    idempotencyKey?: string;
    onDraftChange?: (threadId: string, text: string) => void;
    onAttachmentsChange?: (threadId: string, list: PendingAttachment[]) => void;
    onAppendAttachments?: (threadId: string, added: PendingAttachment[]) => void;
    onFilesChange?: (threadId: string, list: string[]) => void;
    onAppendFiles?: (threadId: string, added: string[]) => void;
    onRotateIdempotencyKey?: (threadId: string) => void;
    onback: () => void;
    ondiffs: (filePath?: string) => void;
    oncloseDiffs?: () => void;
    /** How many notifications wait in the menu, and whether one of them asks. */
    news?: number;
    newsAsks?: boolean;
    onopenDrawer?: () => void;
    onopenProjects?: () => void;
    onnewThreadWithAgent?: (agentId: string) => void;
    onlockRequest?: () => void;
    onthreadUpdated?: (next: RemoteThreadSummary) => void;
    drawerOpen?: boolean;
    /** The list of threads stands beside it. */
    threadsShown?: boolean;
    onrefresh: () => void;
    onlocked: () => void;
    onunauthorized?: () => void;
    onreconnect?: () => void;
    onopenThread?: (id: string) => void;
    onstopChild?: (id: string) => Promise<void>;
  } = $props();

  let streamEl = $state<HTMLElement>();
  let composerEl = $state<HTMLTextAreaElement>();
  let fileInputEl = $state<HTMLInputElement>();
  let cameraInputEl = $state<HTMLInputElement>();
  let plusBtnEl = $state<HTMLButtonElement>();
  let plusMenuEl = $state<HTMLElement>();
  let modelBtnEl = $state<HTMLButtonElement>();
  let modelMenuEl = $state<HTMLElement>();
  let guardBtnEl = $state<HTMLButtonElement>();
  let guardMenuEl = $state<HTMLElement>();
  let slashMenuEl = $state<HTMLElement>();
  let atMenuEl = $state<HTMLElement>();
  let showPlusMenu = $state(false);
  let showModelMenu = $state(false);
  let showGuardMenu = $state(false);
  let optionBusy = $state(false);
  let loadModelsBusy = $state(false);
  let optionError = $state("");
  let showAgentSheet = $state(false);
  let usageOpenReq = $state(0);
  let slashDismissed = $state(false);
  let slashHintDismissed = $state(false);
  let slashIndex = $state(0);
  let atDismissed = $state(false);
  let atIndex = $state(0);
  let atResults = $state<RemoteFileItem[]>([]);
  let atLoading = $state(false);
  let atError = $state("");
  let atTimer: number | null = null;
  let atAbort: AbortController | null = null;
  let draftCaret = $state(0);
  let copiedEntryId = $state<number | null>(null);
  let copyEntryTimer = 0;
  let copyNotice = $state("");
  let copyNoticeTimer = 0;
  let failedImages = $state<Record<string, boolean>>({});
  /** A picture or a film that is in front of everything. */
  let viewing = $state.raw<View | null>(null);
  interface DocSheetState {
    kind: "md" | "pdf" | "docx" | "file";
    name: string;
    path: string;
    apiPath: string;
    threadId?: string;
    loading?: boolean;
    probing?: boolean;
    error?: string;
    text?: string;
    size?: number;
    redacted?: boolean;
    tooLarge?: boolean;
    downloadUrl?: string;
  }
  let docSheet = $state<DocSheetState | null>(null);
  let docAbort: AbortController | null = null;
  let docCopied = $state(false);
  let docCopyTimer = 0;
  let sendingQuick = $state(false);

  /** The talk itself. What a subagent does is in its own sheet, and what it asks is among the questions. */
  const entries = $derived(every.some((e) => e.of) ? every.filter((e) => !e.of) : every);

  const threadDiffPaths = $derived.by(() => {
    const set = new Set<string>();
    for (const e of entries) {
      for (const d of e.tool?.diffs ?? []) {
        if (d.path) set.add(d.path.replace(/\\/g, "/"));
      }
    }
    return set;
  });

  function hasThreadDiff(path: string): boolean {
    const norm = path.replace(/\\/g, "/");
    if (threadDiffPaths.has(norm)) return true;
    for (const dp of threadDiffPaths) {
      if (dp.endsWith("/" + norm) || norm.endsWith("/" + dp)) return true;
    }
    return false;
  }

  function showCopyNotice(msg: string) {
    copyNotice = msg;
    window.clearTimeout(copyNoticeTimer);
    copyNoticeTimer = window.setTimeout(() => {
      if (copyNotice === msg) copyNotice = "";
    }, 1800);
  }

  function cleanFilePath(rawPath: string): string {
    let s = rawPath.trim().replace(/^file:\/\//i, "");
    const hash = s.indexOf("#");
    if (hash >= 0) s = s.slice(0, hash);
    const q = s.indexOf("?");
    if (q >= 0) s = s.slice(0, q);
    try {
      s = decodeURIComponent(s);
    } catch {
      // keep raw when percent-encoding is malformed
    }
    return s.replace(/\\/g, "/");
  }

  function toRelativeProjectPath(rawPath: string): string | null {
    let norm = cleanFilePath(rawPath);
    if (!norm) return null;
    if (/^\/[A-Za-z]:\//.test(norm)) norm = norm.slice(1);
    if (projectFolder) {
      const root = projectFolder.replace(/\\/g, "/").replace(/\/+$/, "");
      if (root && norm === root) return null;
      if (root && norm.startsWith(root + "/")) {
        norm = norm.slice(root.length + 1);
      } else if (norm.startsWith("/") || /^[A-Za-z]:\//.test(norm)) {
        return null;
      }
    } else if (norm.startsWith("/") || /^[A-Za-z]:\//.test(norm)) {
      return null;
    }
    while (norm.startsWith("./")) norm = norm.slice(2);
    if (!norm || norm.endsWith("/")) return null;
    const parts = norm.split("/");
    if (parts.some((p) => !p || p === "." || p === "..")) return null;
    return norm;
  }

  async function copyPathWithNotice(path: string, msg?: string) {
    try {
      await navigator.clipboard.writeText(path);
      showCopyNotice(msg ?? `Copied ${baseName(path)}`);
    } catch {
      showCopyNotice(msg ?? path);
    }
  }

  function resolveDocTarget(cleaned: string): { apiPath: string; threadId?: string } | null {
    const rel = toRelativeProjectPath(cleaned);
    if (rel) return { apiPath: rel };
    if (
      cleaned.startsWith("/") &&
      !cleaned.endsWith("/") &&
      !cleaned.split("/").slice(1).some((seg) => !seg || seg === "." || seg === "..")
    ) {
      return { apiPath: cleaned, threadId: thread.id };
    }
    return null;
  }

  function closeDocSheet() {
    docAbort?.abort();
    docAbort = null;
    docSheet = null;
    docCopied = false;
  }

  async function openMarkdownSheet(name: string, rawPath: string, target: { apiPath: string; threadId?: string }) {
    docAbort?.abort();
    const ac = new AbortController();
    docAbort = ac;
    docCopied = false;
    docSheet = {
      kind: "md",
      name,
      path: rawPath,
      apiPath: target.apiPath,
      threadId: target.threadId,
      loading: true,
    };
    try {
      const res = await fetchDocMarkdown(target.apiPath, target.threadId, ac.signal);
      if (docAbort !== ac) return;
      docSheet = {
        kind: "md",
        name: res.name || name,
        path: rawPath,
        apiPath: target.apiPath,
        threadId: target.threadId,
        loading: false,
        text: res.text,
        size: res.size,
        redacted: res.redacted,
      };
    } catch (err) {
      if (ac.signal.aborted) return;
      if (err instanceof ApiError && err.status === 423) {
        closeDocSheet();
        onlocked();
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        closeDocSheet();
        onunauthorized?.();
        return;
      }
      if (err instanceof ApiError && err.status === 413) {
        if (docAbort === ac) {
          docSheet = {
            kind: "md",
            name,
            path: rawPath,
            apiPath: target.apiPath,
            threadId: target.threadId,
            loading: false,
            size: err.size,
            tooLarge: true,
            downloadUrl:
              err.downloadUrl ||
              getDocUrl(target.apiPath, { threadId: target.threadId, download: true }),
          };
        }
        return;
      }
      if (docAbort === ac) {
        docSheet = {
          kind: "md",
          name,
          path: rawPath,
          apiPath: target.apiPath,
          threadId: target.threadId,
          loading: false,
          error: err instanceof Error ? err.message : "Could not load document.",
        };
      }
    }
  }

  async function copyDocText() {
    if (!docSheet?.text) return;
    try {
      await navigator.clipboard.writeText(docSheet.text);
      docCopied = true;
      window.clearTimeout(docCopyTimer);
      docCopyTimer = window.setTimeout(() => {
        docCopied = false;
      }, 1600);
    } catch {
      showCopyNotice("Could not copy text");
    }
  }

  function isPreviewableDocPath(p: string): boolean {
    const c = cleanFilePath(p);
    return MEDIA_EXT_RE.test(c) || DOC_MD_RE.test(c) || DOC_PDF_RE.test(c) || DOC_DOCX_RE.test(c);
  }

  function docPathIcon(p: string): string {
    const c = cleanFilePath(p);
    if (MEDIA_EXT_RE.test(c)) return "file-media";
    if (DOC_PDF_RE.test(c)) return "file-pdf";
    if (DOC_MD_RE.test(c)) return "book";
    return "file";
  }

  function docPathActionTitle(p: string): string {
    const c = cleanFilePath(p);
    if (MEDIA_EXT_RE.test(c)) return `Preview ${p}`;
    if (DOC_MD_RE.test(c)) return `Read ${p}`;
    if (DOC_PDF_RE.test(c)) return `Open ${p}`;
    if (DOC_DOCX_RE.test(c)) return `Download ${p}`;
    return hasThreadDiff(p) ? `Open diff for ${p}` : `Copy ${p}`;
  }

  async function handleFileChipClick(path: string) {
    const cleaned = cleanFilePath(path);
    if (MEDIA_EXT_RE.test(cleaned)) {
      const target = resolveDocTarget(cleaned);
      if (target) {
        if (target.threadId) {
          view(getThreadReferencedImageUrl(target.threadId, target.apiPath), named(cleaned), seems(cleaned), cleaned);
        } else {
          view(getProjectImageUrl(target.apiPath), named(cleaned), seems(cleaned), cleaned);
        }
        return;
      }
      await copyPathWithNotice(cleaned, `Copied ${baseName(cleaned)}`);
      return;
    }
    if (DOC_MD_RE.test(cleaned)) {
      const target = resolveDocTarget(cleaned);
      if (target) {
        void openMarkdownSheet(baseName(cleaned), cleaned, target);
        return;
      }
      await copyPathWithNotice(cleaned, `Copied ${baseName(cleaned)}`);
      return;
    }
    if (DOC_PDF_RE.test(cleaned)) {
      const target = resolveDocTarget(cleaned);
      if (target) {
        const viewUrl = getDocUrl(target.apiPath, { threadId: target.threadId });
        const dlUrl = getDocUrl(target.apiPath, { threadId: target.threadId, download: true });
        docSheet = {
          kind: "pdf",
          name: baseName(cleaned),
          path: cleaned,
          apiPath: target.apiPath,
          threadId: target.threadId,
          probing: true,
          downloadUrl: dlUrl,
        };
        void probeFileTooLarge(viewUrl).then((res) => {
          if (docSheet?.kind === "pdf" && docSheet.path === cleaned) {
            docSheet = {
              ...docSheet,
              probing: false,
              ...(res
                ? {
                    tooLarge: true,
                    size: res.size,
                    downloadUrl: res.downloadUrl || dlUrl,
                  }
                : {}),
            };
          }
        });
        return;
      }
      await copyPathWithNotice(cleaned, `Copied ${baseName(cleaned)}`);
      return;
    }
    if (DOC_DOCX_RE.test(cleaned)) {
      const target = resolveDocTarget(cleaned);
      if (target) {
        docSheet = { kind: "docx", name: baseName(cleaned), path: cleaned, apiPath: target.apiPath, threadId: target.threadId };
        return;
      }
      await copyPathWithNotice(cleaned, `Copied ${baseName(cleaned)}`);
      return;
    }
    if (hasThreadDiff(path)) {
      ondiffs(path);
      return;
    }
    const dlTarget = resolveDocTarget(cleaned);
    if (dlTarget) {
      docSheet = {
        kind: "file",
        name: baseName(cleaned),
        path: cleaned,
        apiPath: dlTarget.apiPath,
        threadId: dlTarget.threadId,
        downloadUrl: getDocUrl(dlTarget.apiPath, { threadId: dlTarget.threadId, download: true }),
      };
      return;
    }
    await copyPathWithNotice(path);
  }

  const gives = (e: RemoteEntry) => !!e.tool && hands(e.tool as unknown as Tool) && e.tool.status === "completed";
  /** What the agent gave opens as it would from its path. What that can't lead to is there to download. */
  function openGiven(path: string, url: string, a: About) {
    const cleaned = cleanFilePath(path);
    if (!a.temp && (DOC_MD_RE.test(cleaned) || DOC_PDF_RE.test(cleaned)) && resolveDocTarget(cleaned)) return void handleFileChipClick(path);
    docSheet = { kind: "file", name: a.name, path: cleaned, apiPath: "", size: a.size, downloadUrl: `${url}&download=1` };
  }

  setContext("file", (path: string) => {
    void handleFileChipClick(path);
  });

  setContext("site", (site: string) => `/remote/api/thread/site-icon?threadId=${encodeURIComponent(thread.id)}&site=${encodeURIComponent(site)}`);

  async function copyAssistantText(entryId: number, text: string) {
    try {
      await navigator.clipboard.writeText(text);
      copiedEntryId = entryId;
      window.clearTimeout(copyEntryTimer);
      copyEntryTimer = window.setTimeout(() => {
        if (copiedEntryId === entryId) copiedEntryId = null;
      }, 1600);
    } catch {
      // clipboard unavailable
    }
  }


  /** From the thread it takes the place of what stood beside that. What opened from there stays the way back. */
  function look(v: View, pressed?: HTMLElement) {
    const beside = steps || behindId !== null || docSheet || endSheet || workOpen;
    if (pressed ? !pressed.closest("dialog") : !beside) instead();
    viewing = v;
  }
  const view = (url: string, name: string, type: string, path = name, pressed?: HTMLElement) => look({ url, name, type, save: `${url}${url.includes("?") ? "&" : "?"}download=1`, file: baseName(path), path }, pressed);

  /** Why a picture or a film does not show. */
  async function whyNot(v: View): Promise<string> {
    const r = await fetch(v.url, { headers: { Range: "bytes=0-0" } }).catch(() => null);
    if (!r) return "Your computer can't be reached now.";
    if (r.ok) return "";
    const a = await r.json().catch(() => null);
    return typeof a?.error === "string" ? a.error : "";
  }
  const canShare = sharesFiles();
  const share = async (v: View) => {
    try {
      if ((await shareFile(v)) === "again") showCopyNotice("It is ready. Press Share once more.");
    } catch (e) {
      showCopyNotice(e instanceof Error ? e.message : "It could not be shared.");
    }
  };
  const acts = [...(canShare ? [{ icon: "share", label: "Share", run: share }] : []), { icon: "cloud-download", label: "Download", run: keep }];

  /** What is open of the agent's steps: all those of a line in the thread, one of them (at), or one that is a line by itself. */
  let steps = $state<{ line?: string; at?: number } | null>(null);
  // The same lines as in weft's window: several steps are one, and a turn ends with how long it took.
  const shown = $derived(rows(entries as unknown as Entry[]));
  /** The answer that a turn ended with: what was said last before its end. */
  function answerOf(end: number): RemoteEntry | undefined {
    for (let i = shown.findIndex((r) => r.id === end) - 1; i >= 0; i--) {
      const r = shown[i];
      if ("fold" in r) continue;
      if ("end" in r || (r.type === "user" && !r.midway)) return undefined;
      if (r.type === "text" && r.text) return r as unknown as RemoteEntry;
    }
    return undefined;
  }
  let submittingGate = $state<Record<string, boolean>>({});
  let gateNotice = $state<Record<string, { text: string; isError: boolean }>>({});
  let gateSelected = $state<Record<string, string[]>>({});
  let gateText = $state<Record<string, string>>({});

  let attachBusy = $state(false);
  let attachError = $state("");
  let showFilePicker = $state(false);
  let fileQuery = $state("");
  let fileResults = $state<RemoteFileItem[]>([]);
  let fileLoading = $state(false);
  let fileError = $state("");
  let fileSearchTimer: number | null = null;
  let fileAbort: AbortController | null = null;
  let uploadInputEl = $state<HTMLInputElement>();
  let uploadBusy = $state(false);
  const MAX_FILES = 10;
  const MAX_UPLOAD_BYTES = 10 * 1024 * 1024;
  let sending = $state(false);
  let sendError = $state("");
  let sendFailed = $state(false);
  let stopping = $state(false);
  let workOpen = $state(false);
  let stoppingChild = $state<Record<string, boolean>>({});
  let lastCount = 0;
  const narrow = new MediaQuery("max-width: 560px");
  let lastGateCount = 0;
  let streamNearBottom = $state(true);
  let askInView = $state(false); // who reads the question need not be led to it
  function lookForAsk() {
    const view = streamEl?.getBoundingClientRect();
    askInView = !!view && [...streamEl!.querySelectorAll(".gate-card")].some((n) => { const b = n.getBoundingClientRect(); return b.top < view.bottom - 60 && b.bottom > view.top + 60; });
  }

  /** The thread stays at its end as it grows, until the person scrolls up. What came in since is no sign of that. */
  let follows = true;
  let wasTop = 0;
  // Back in a thread, it is where the person was, as soon as there is something to see. Unless it asks: then the question shows.
  let placeOf = "";
  let place: number | undefined;
  $effect.pre(() => {
    const id = thread.id;
    if (id === placeOf) return;
    placeOf = id;
    untrack(() => { place = gates.length || thread.status === "asking" ? undefined : places.get(id); });
    follows = place === undefined;
  });

  function updateStreamNearBottom() {
    if (!streamEl || place !== undefined) return;
    const below = streamEl.scrollHeight - streamEl.scrollTop - streamEl.clientHeight;
    if (below < 24) follows = true;
    else if (streamEl.scrollTop < wasTop - 1) follows = false;
    wasTop = streamEl.scrollTop;
    if (follows) places.delete(thread.id);
    else places.set(thread.id, wasTop);
    lookForAsk();
    streamNearBottom = follows || below < 180; // on its way there it counts as there
  }

  function scrollStreamToBottom(smooth = false) {
    if (!streamEl) return;
    if (smooth && !matchMedia("(prefers-reduced-motion: reduce)").matches) {
      streamEl.scrollTo({ top: streamEl.scrollHeight, behavior: "smooth" });
    } else {
      const card = [...streamEl.querySelectorAll<HTMLElement>(".gate-card")].at(-1);
      const top = card ? card.getBoundingClientRect().top - streamEl.getBoundingClientRect().top + streamEl.scrollTop : 0;
      if (card && streamEl.scrollHeight - top > streamEl.clientHeight) {
        // A question that is higher than the screen is read from its beginning.
        streamEl.scrollTop = wasTop = top - 12;
        follows = streamNearBottom = false;
        lookForAsk();
        return;
      }
      streamEl.scrollTop = streamEl.scrollHeight;
    }
    follows = true;
    streamNearBottom = true;
  }

  /** Sent, and not in the thread yet. */
  const onWay = $derived.by(() => { const s = sent[thread.id]; return s && !every.some((e) => e.type === "user" && e.id > s.after) && !(thread.queue ?? []).some((q) => !goesFirst(q)) ? s : undefined; });
  /** While the agent starts, the message that started it waits in the queue. To the person it is sent. */
  function goesFirst(q: { text?: string; kept?: boolean }) { return !q.kept && thread.status === "starting" && sent[thread.id]?.text === (q.text ?? "").trim(); }
  $effect(() => { if (onWay) void tick().then(() => scrollStreamToBottom()); });
  const isStarting = $derived(thread.status === "starting");
  const isWorking = $derived(
    thread.status === "working" || thread.status === "checking",
  );
  /** It can be stopped, and a message waits for it: also while it asks. */
  const isBusy = $derived(isWorking || thread.status === "asking");
  const queueReady = $derived(
    thread.status !== "starting" && thread.status !== "signin",
  );
  const canApprove = $derived(scope === "approve" || scope === "prompt");
  const canPrompt = $derived(scope === "prompt");
  const isComposerEmpty = $derived(
    !draft.trim() && !attachments.length && !files.length,
  );
  const queuedMessages = $derived((thread.queue ?? []).filter((q) => !goesFirst(q)));
  let queueBusy = $state<Record<number, boolean>>({});
  const anyQueueBusy = $derived(Object.values(queueBusy).some(Boolean));
  let queueExpanded = $state(false);
  $effect(() => {
    if (queuedMessages.length <= 1) queueExpanded = false;
  });
  const canSend = $derived(
    canPrompt && !gone && !sending && !attachBusy && !isComposerEmpty,
  );
  const lastEntry = $derived(entries.at(-1));
  const quickChoices = $derived(
    canPrompt &&
      !isWorking &&
      !gates.length &&
      lastEntry?.type === "text" &&
      lastEntry.text
      ? extractQuickChoices(lastEntry.text)
      : null,
  );

  async function sendQuickChoice(opt: string) {
    const targetId = thread.id;
    if (!canPrompt || sendingQuick || sending) return;
    sendingQuick = true;
    sendError = "";
    try {
      await sendThreadMessage(targetId, opt);
      onrefresh();
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        onlocked();
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        onunauthorized?.();
        return;
      }
      if (err instanceof ApiError && err.status === 409) {
        onrefresh();
      }
      if (thread.id === targetId) {
        sendError = err instanceof Error ? err.message : "Could not send reply.";
      }
    } finally {
      if (thread.id === targetId) sendingQuick = false;
    }
  }

  const activeTool = $derived.by(() => {
    const t = now(entries as unknown as Entry[])?.tool;
    if (!t) return "";
    const it = step(t);
    return `${it.did} ${it.what.split("\n")[0]}`.trim();
  });

  /** The step that runs has a line of its own, which says so. Among folded steps it has none, but what starts subagents counts them. */
  const stepShown = $derived.by(() => {
    const going = now(entries as unknown as Entry[]);
    return entries.at(-1)?.compact?.is === "running" || (!!going && (!!going.sub || shown.some((r) => r === going)));
  });
  /** A page of the web that only a person can go on with, and only at the computer. */
  const site = $derived(entries.some((e) => e.tool?.waits && e.tool.status === "in_progress"));
  const liveStep = $derived(activeTool || thread.focus || thread.step || "Working…");

  const statusText = $derived(
    {
      working: "Working",
      starting: "Starting",
      checking: "Checking",
      asking: "Asking",
      signin: "Sign-in",
      broken: "Broken",
      idle: "Idle",
    }[thread.status] ?? thread.status,
  );

  // The same list as in weft's window: subagents, commands in the background, and agents that this one gave work to.
  const workAll = $derived.by(() => {
    const helpers = children.map(
      (c) => ({ ...c, title: c.title || "", status: (c.pendingGates ?? 0) > 0 ? "asking" : c.status, scope: undefined }) as unknown as Thread,
    );
    return behind(every as unknown as Entry[], helpers, (x) => agentLabel(x.agent) || "Subagent");
  });
  const work = $derived(workAll.some((w) => w.thread || runs(w)) ? workAll : []);
  const workGoing = $derived(work.filter(runs));
  const workAsks = $derived(work.filter((w) => w.is === "asks").length);
  /** What a line that holds several steps says of them. Of a turn's end it is the time. */
  /** Said to who hears the page instead of seeing it: what the agent asks, and that it was answered elsewhere. */
  let heard = $state("");
  let asking: string[] = [];
  $effect.pre(() => {
    const now = gates.map(gateKey);
    untrack(() => {
      const fresh = gates.find((g) => !asking.includes(gateKey(g))), ended = asking.filter((k) => !now.includes(k));
      if (fresh) heard = `${activeAgentLabel} asks: ${isQuestionGate(fresh) ? fresh.question?.text || fresh.words || fresh.title : `${actionVerb(fresh)} ${fresh.command || fresh.path || fresh.words || ""}`}`;
      else if (ended.length) {
        heard = "Answered";
        const card = document.activeElement?.closest(".gate-card");
        if (card && !now.length) void tick().then(() => { if (document.activeElement === document.body) (finePointer() ? composerEl : streamEl)?.focus({ preventScroll: true }); });
      }
      asking = now;
    });
  });
  const finePointer = () => matchMedia("(hover: hover) and (pointer: fine)").matches;
  const foldWords = (fold: Entry[]) => folded(fold, isWorking);
  const endWords = (end: Entry) => `Worked for ${took(Math.max(0, (end.ended ?? 0) - (end.began ?? 0) - (end.waited ?? 0)))}`;
  const asked = $derived(entries.findLast((e) => e.type === "user" && !e.midway));
  const stepFold = $derived(steps?.line?.startsWith("fold ") ? shown.find((r): r is Fold => "fold" in r && `fold ${r.id}` === steps!.line) : undefined);
  const stepTurn = $derived(steps?.line?.startsWith("turn ") ? entries.find((e) => `turn ${e.id}` === steps!.line) : undefined);
  const stepList = $derived(stepFold?.fold ?? (stepTurn && turn(entries as unknown as Entry[], stepTurn.id)));
  const stepOne = $derived(steps?.at === undefined ? undefined : every.find((e) => e.id === steps!.at));
  /** What the thread opens takes the place of what stood beside it. */
  function instead() {
    if (wide.current) oncloseDiffs?.();
    shut();
  }
  function shut() {
    viewing = null;
    steps = null;
    behindId = null;
    workOpen = false;
    endSheet = "";
    closeDocSheet();
  }
  function ondiffs(path?: string) {
    if (wide.current) shut();
    openDiffs(path);
  }
  function openStep(e: RemoteEntry, line?: string) {
    if (e.sub || e.tool?.back) behindId = e.id;
    else steps = { line, at: e.id };
  }
  /** From the thread, or from what a subagent did, which then stays the way back. */
  const openFrom = (e: RemoteEntry) => { if (behindId === null) instead(); openStep(e); };
  let behindId = $state<number | null>(null);
  /** The person wants to know what came of it, and not how it began. */
  let told = false;
  const behindOne = $derived(behindId === null ? undefined : every.find((e) => e.id === behindId));

  function openWork(w: Work) {
    if (w.thread) onopenThread?.(w.thread.id);
    else behindId = w.entry!.id;
  }

  function agentLabel(id?: string): string {
    if (!id) return "";
    const found = agents.find((a) => a.id === id || a.name === id);
    if (found) return found.name;
    return agents.length > 0 ? "Removed agent" : id;
  }

  const activeAgentLabel = $derived.by(() => {
    if (thread.agent) return agentLabel(thread.agent);
    return agents.find((a) => a.isDefault)?.name ?? agents[0]?.name ?? "Agent";
  });

  function isCurrentAgent(ag: RemoteAgent): boolean {
    if (thread.agent) return ag.id === thread.agent || ag.name === thread.agent;
    return !!ag.isDefault;
  }

  const cleanOptName = (s: string) => s.replace(/ \(recommended\)$/i, "");
  const optValueLabel = (o: RemoteOption, val: string) =>
    cleanOptName(o.values.find((v) => v.value === val)?.name ?? val);

  const threadOptions = $derived(thread.options ?? []);
  const modelOption = $derived(
    threadOptions.find((o) => o.category === "model") ??
      threadOptions.find((o) => /model/i.test(o.id) || /model/i.test(o.name)) ??
      null,
  );
  const effortOption = $derived(
    threadOptions.find((o) => o.category === "thought_level") ??
      threadOptions.find((o) => /effort|think/i.test(o.id) || /effort|think/i.test(o.name)) ??
      null,
  );
  const modeOption = $derived(
    threadOptions.find((o) => o.category === "mode") ?? null,
  );
  const modelUnpicked = $derived(!!modelOption && !modelOption.value);
  const modelChipLabel = $derived(
    modelOption
      ? modelOption.value
        ? optValueLabel(modelOption, modelOption.value)
        : "Choose model"
      : activeAgentLabel,
  );
  const effortChipLabel = $derived(
    effortOption && !modelUnpicked && effortOption.value
      ? optValueLabel(effortOption, effortOption.value)
      : "",
  );
  const currentAccess = $derived(
    thread.access === "ask" || thread.access === "full" ? thread.access : "risky",
  );
  const guardIcon = $derived(
    currentAccess === "ask"
      ? "lock"
      : currentAccess === "full"
        ? "shield-alert"
        : "shield",
  );
  const contextFullPct = $derived(
    (thread.size ?? 0) > 0 && thread.size
      ? Math.min(100, Math.max(0, Math.round(((thread.used ?? 0) / thread.size) * 100)))
      : null,
  );

  async function pickOptionValue(optionId: string, value: string) {
    const targetId = thread.id;
    if (optionBusy) return;
    optionBusy = true;
    optionError = "";
    try {
      const updated = await setThreadOption(targetId, optionId, value);
      if (updated) onthreadUpdated?.(updated);
      onrefresh();
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        onlocked();
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        onunauthorized?.();
        return;
      }
      if (err instanceof ApiError && err.status === 409) {
        onrefresh();
      }
      if (thread.id === targetId) {
        optionError = err instanceof Error ? err.message : "Could not change option.";
      }
    } finally {
      if (thread.id === targetId) optionBusy = false;
    }
  }

  async function pickAccessMode(access: "ask" | "risky") {
    const targetId = thread.id;
    if (optionBusy) return;
    optionBusy = true;
    optionError = "";
    try {
      const updated = await setThreadAccess(targetId, access);
      if (updated) onthreadUpdated?.(updated);
      onrefresh();
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        onlocked();
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        onunauthorized?.();
        return;
      }
      if (err instanceof ApiError && err.status === 409) {
        onrefresh();
      }
      if (thread.id === targetId) {
        optionError = err instanceof Error ? err.message : "Could not change access.";
      }
    } finally {
      if (thread.id === targetId) optionBusy = false;
    }
  }

  async function loadModelsForThread() {
    const targetId = thread.id;
    if (loadModelsBusy || thread.status === "starting") return;
    loadModelsBusy = true;
    optionError = "";
    try {
      const res = await refreshThreadUsage(targetId);
      if (res?.thread) onthreadUpdated?.(res.thread);
      onrefresh();
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        showModelMenu = false;
        onlocked();
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        showModelMenu = false;
        onunauthorized?.();
        return;
      }
      if (err instanceof ApiError && err.status === 409) {
        onrefresh();
      }
      if (thread.id === targetId) {
        optionError = err instanceof Error ? err.message : "Could not load models.";
      }
    } finally {
      if (thread.id === targetId) loadModelsBusy = false;
    }
  }

  const ACCESS_WAYS: { id: "ask" | "risky" | "full"; name: string; icon: string; about: string; disabled?: boolean }[] = [
    {
      id: "ask",
      name: "Ask always",
      icon: "lock",
      about: "Before everything except looking, also files and commands",
    },
    {
      id: "risky",
      name: "Ask for risky",
      icon: "shield",
      about: "Before weft pushes, uses a terminal, or changes settings",
    },
    {
      id: "full",
      name: "Full access",
      icon: "shield-alert",
      about: "Desktop only — enable in weft on your computer.",
      disabled: true,
    },
  ];

  const HIDDEN_AGENT_COMMANDS = new Set([
    "goal",
    "usage",
    "schedule",
    "settings",
    "access",
    "trust",
    "trash",
    "remote",
    "agents",
    "cost",
  ]);

  interface SlashCommandItem {
    name: string;
    about: string;
    hint?: string;
    builtin: boolean;
  }

  const allSlashCommands = $derived.by<SlashCommandItem[]>(() => {
    const builtins: SlashCommandItem[] = [
      { name: "usage", about: "Check plan limits & context", builtin: true },
      { name: "diffs", about: "Open changes and screenshot", builtin: true },
      { name: "files", about: "Attach a project file", builtin: true },
      ...(onnewThreadWithAgent
        ? [{ name: "new", about: "Start a new thread", builtin: true }]
        : []),
    ];
    const seen = new Set(builtins.map((c) => c.name.toLowerCase()));
    const fromAgent: SlashCommandItem[] = [];
    for (const c of thread.commands ?? []) {
      const clean = c.name.trim().replace(/^\/+/, "");
      const key = clean.toLowerCase();
      if (!clean || HIDDEN_AGENT_COMMANDS.has(key) || seen.has(key)) continue;
      seen.add(key);
      fromAgent.push({ name: clean, about: c.about || "", hint: c.hint, builtin: false });
    }
    return [...builtins, ...fromAgent];
  });

  const slashMatch = $derived(draft.match(/^\/([^\s]*)$/));
  const slashQuery = $derived(slashMatch ? slashMatch[1].toLowerCase() : "");
  const filteredCommands = $derived.by<SlashCommandItem[]>(() => {
    if (!slashMatch) return [];
    if (!slashQuery) return allSlashCommands;
    const prefix = allSlashCommands.filter((c) => c.name.toLowerCase().startsWith(slashQuery));
    const sub = allSlashCommands.filter(
      (c) => !c.name.toLowerCase().startsWith(slashQuery) && c.name.toLowerCase().includes(slashQuery),
    );
    return [...prefix, ...sub];
  });
  const slashOpen = $derived(
    !!slashMatch &&
      !slashDismissed &&
      !showPlusMenu &&
      !showModelMenu &&
      !showGuardMenu &&
      !drawerOpen &&
      filteredCommands.length > 0,
  );

  function editDistance(a: string, b: string): number {
    const m = a.length;
    const n = b.length;
    if (m === 0) return n;
    if (n === 0) return m;
    let prev = Array.from({ length: n + 1 }, (_, i) => i);
    for (let i = 1; i <= m; i++) {
      const curr = [i];
      for (let j = 1; j <= n; j++) {
        const cost = a[i - 1] === b[j - 1] ? 0 : 1;
        curr[j] = Math.min(prev[j] + 1, curr[j - 1] + 1, prev[j - 1] + cost);
      }
      prev = curr;
    }
    return prev[n];
  }

  const slashSuggestion = $derived.by<SlashCommandItem | null>(() => {
    if (slashHintDismissed || slashOpen || showPlusMenu || showModelMenu || showGuardMenu || drawerOpen) {
      return null;
    }
    const raw = draft.trim();
    const dbl = raw.match(/^\/\/([a-z0-9_-]+)$/i);
    if (dbl) {
      const target = dbl[1].toLowerCase();
      return allSlashCommands.find((c) => c.name.toLowerCase() === target) ?? null;
    }
    if (slashMatch && filteredCommands.length === 0 && slashQuery.length >= 2) {
      const maxDist = slashQuery.length <= 3 ? 1 : 2;
      let best: SlashCommandItem | null = null;
      let bestDist = maxDist + 1;
      for (const cmd of allSlashCommands) {
        const name = cmd.name.toLowerCase();
        if (name === slashQuery) return null;
        const d = editDistance(slashQuery, name);
        if (d > 0 && d <= maxDist && d < bestDist) {
          bestDist = d;
          best = cmd;
        }
      }
      return best;
    }
    return null;
  });

  const atPrefix = $derived(draft.slice(0, Math.min(draftCaret, draft.length)));
  const atMatch = $derived(atPrefix.match(/(?:^|\s)(@([^\s]*))$/));
  const atQuery = $derived(atMatch ? atMatch[2] : "");
  const atOpen = $derived(
    !!atMatch &&
      !atDismissed &&
      !showPlusMenu &&
      !showModelMenu &&
      !showGuardMenu &&
      !drawerOpen &&
      !showFilePicker &&
      !slashOpen,
  );

  function clearAtFetch() {
    if (atTimer !== null) {
      window.clearTimeout(atTimer);
      atTimer = null;
    }
    atAbort?.abort();
    atAbort = null;
  }

  async function fetchAtResults(q: string) {
    atAbort?.abort();
    const ac = new AbortController();
    atAbort = ac;
    atLoading = true;
    atError = "";
    try {
      const res = await listFiles(q, ac.signal);
      if (atAbort === ac) {
        atResults = res.files ?? [];
        atIndex = 0;
      }
    } catch (err) {
      if (ac.signal.aborted) return;
      if (err instanceof ApiError && err.status === 423) {
        clearAtFetch();
        atDismissed = true;
        onlocked();
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        clearAtFetch();
        atDismissed = true;
        onunauthorized?.();
        return;
      }
      if (atAbort === ac) {
        atError = err instanceof Error ? err.message : "Could not load project files.";
      }
    } finally {
      if (atAbort === ac) atLoading = false;
    }
  }

  $effect(() => {
    const active = atOpen;
    const q = atQuery;
    if (!active) {
      untrack(() => {
        clearAtFetch();
        atLoading = false;
        atError = "";
      });
      return;
    }
    untrack(() => {
      atIndex = 0;
      atError = "";
      atLoading = true;
      if (atTimer !== null) window.clearTimeout(atTimer);
      atTimer = window.setTimeout(() => {
        atTimer = null;
        void fetchAtResults(q);
      }, 150);
    });
    return () => {
      if (atTimer !== null) {
        window.clearTimeout(atTimer);
        atTimer = null;
      }
    };
  });

  function rotateComposerKeys(targetId: string) {
    sendFailed = false;
    onRotateIdempotencyKey?.(targetId);
  }

  function selectAtFile(item: RemoteFileItem) {
    const targetId = thread.id;
    if (!files.includes(item.path)) {
      if (files.length >= MAX_FILES) {
        attachError = `You can attach up to ${MAX_FILES} files per message.`;
        atDismissed = true;
        clearAtFetch();
        return;
      }
      attachError = "";
      onFilesChange?.(targetId, [...files, item.path]);
      rotateComposerKeys(targetId);
    }
    const caret = Math.min(draftCaret, draft.length);
    const before = draft.slice(0, caret);
    const after = draft.slice(caret);
    const m = before.match(/(?:^|\s)(@[^\s]*)$/);
    let nextDraft = draft;
    let nextCaret = caret;
    if (m) {
      const start = before.length - m[1].length;
      const left = before.slice(0, start);
      const right = left.endsWith(" ") && after.startsWith(" ") ? after.slice(1) : after;
      nextDraft = left + right;
      nextCaret = left.length;
    }
    atDismissed = true;
    clearAtFetch();
    onDraftChange?.(targetId, nextDraft);
    draftCaret = nextCaret;
    queueMicrotask(() => {
      composerEl?.focus();
      composerEl?.setSelectionRange(nextCaret, nextCaret);
    });
  }

  function syncDraftCaret(e: Event) {
    const el = e.currentTarget as HTMLTextAreaElement;
    draftCaret = el.selectionStart ?? el.value.length;
  }

  // Reset slash highlight index when query changes.
  $effect(() => {
    void slashQuery;
    slashIndex = 0;
  });

  function runBuiltinCommand(name: string): boolean {
    const targetId = thread.id;
    if (name === "usage") {
      onDraftChange?.(targetId, "");
      slashDismissed = false;
      usageOpenReq++;
      return true;
    }
    if (name === "diffs") {
      onDraftChange?.(targetId, "");
      slashDismissed = false;
      ondiffs();
      return true;
    }
    if (name === "files") {
      onDraftChange?.(targetId, "");
      slashDismissed = false;
      openFilePicker();
      return true;
    }
    if (name === "new" && onnewThreadWithAgent) {
      onDraftChange?.(targetId, "");
      slashDismissed = false;
      const defaultId = agents.find((a) => a.isDefault)?.id ?? agents[0]?.id ?? "";
      onnewThreadWithAgent(defaultId);
      return true;
    }
    return false;
  }

  function selectSlashCommand(cmd: SlashCommandItem) {
    const targetId = thread.id;
    if (cmd.builtin && runBuiltinCommand(cmd.name)) return;
    const next = `/${cmd.name} ${aside?.id === targetId ? aside.text : ""}`;
    aside = null;
    onDraftChange?.(targetId, next);
    if (sendFailed) rotateComposerKeys(targetId);
    slashDismissed = true;
    queueMicrotask(() => {
      composerEl?.focus();
      composerEl?.setSelectionRange(next.length, next.length);
    });
  }

  /** What was written when the commands were opened from the menu. It goes after the chosen one, or comes back. */
  let aside: { id: string; text: string } | null = null;
  $effect(() => {
    const over = draft === "" || (slashDismissed && draft === "/");
    if (!aside || (thread.id === aside.id && !over)) return;
    untrack(() => {
      const { id, text } = aside!;
      aside = null;
      if (text) onDraftChange?.(id, text);
    });
  });

  function openSlashPickerFromMenu() {
    const targetId = thread.id;
    closePlusMenu();
    slashDismissed = false;
    slashIndex = 0;
    if (!draft.startsWith("/")) {
      aside = { id: targetId, text: draft };
      onDraftChange?.(targetId, "/");
      if (sendFailed) rotateComposerKeys(targetId);
    }
    queueMicrotask(() => {
      composerEl?.focus();
      const len = draft.startsWith("/") ? draft.length : 1;
      composerEl?.setSelectionRange(len, len);
    });
  }

  // Reset transient UI state (NOT lifted draft/attachments!) when switching threads.
  let prevThreadId = "";
  $effect(() => {
    const id = thread.id;
    if (prevThreadId && prevThreadId !== id) {
      untrack(() => {
        attachError = "";
        fileError = "";
        sendError = "";
        sendFailed = false;
        queueBusy = {};
        stoppingChild = {};
        sending = false;
        sendingQuick = false;
        stopping = false;
        optionBusy = false;
        loadModelsBusy = false;
        steps = null;
        showPlusMenu = false;
        showModelMenu = false;
        showGuardMenu = false;
        showAgentSheet = false;
        optionError = "";
        slashDismissed = false;
        slashHintDismissed = false;
        slashIndex = 0;
        atDismissed = false;
        atIndex = 0;
        atResults = [];
        clearAtFetch();
        failedImages = {};
        viewing = null;
        closeDocSheet();
        copyNotice = "";
        queueExpanded = false;
        copiedEntryId = null;
        closeFilePicker();
        workOpen = false;
        behindId = null;
        lastCount = 0;
        lastGateCount = 0;
        streamNearBottom = true;
        follows = place === undefined;
        wasTop = 0;
      });
    }
    prevThreadId = id;
  });

  // Close transient menus/sheets if the navigation drawer opens over the thread view.
  $effect(() => {
    if (drawerOpen) {
      untrack(() => {
        showPlusMenu = false;
        showModelMenu = false;
        showGuardMenu = false;
        showAgentSheet = false;
      });
    }
  });

  // Auto-scroll when a new gate arrives, or as the thread grows while the person is at its end.
  $effect(() => {
    const gateCount = gates.length;
    const count = every.length + gateCount;
    void entries, liveStep, isWorking, work.length; // text that grows, and the lines at the end
    void thread.id;
    if (place !== undefined) {
      if (!streamEl || !count) return;
      const to = place;
      place = undefined;
      streamEl.scrollTop = wasTop = to;
      follows = false;
      untrack(updateStreamNearBottom);
    } else if (streamEl) {
      if (gateCount > lastGateCount) {
        queueMicrotask(() => scrollStreamToBottom(lastGateCount > 0));
      } else if (follows || (lastCount === 0 && count)) {
        queueMicrotask(() => scrollStreamToBottom(false));
      } else {
        queueMicrotask(updateStreamNearBottom);
      }
    }
    lastCount = count;
    lastGateCount = gateCount;
  });
  // The message box or the phone's keyboard takes room from it.
  $effect(() => {
    if (!streamEl || typeof ResizeObserver === "undefined") return;
    const o = new ResizeObserver(() => {
      // The field that the person types in stays in sight when the keyboard comes.
      const field = document.activeElement as HTMLElement | null;
      if (field?.matches("input, select, textarea") && streamEl!.contains(field)) {
        const at = field.getBoundingClientRect(), all = streamEl!.getBoundingClientRect();
        if (at.bottom > all.bottom - 16) streamEl!.scrollTop += at.bottom - all.bottom + 16;
        else if (at.top < all.top + 40) streamEl!.scrollTop -= all.top + 40 - at.top;
      } else if (follows) scrollStreamToBottom(false);
    });
    o.observe(streamEl);
    return () => o.disconnect();
  });

  // Fallback auto-grow for browsers without CSS field-sizing: content.
  $effect(() => {
    void draft;
    if (!composerEl) return;
    if (typeof CSS !== "undefined" && CSS.supports("field-sizing", "content")) return;
    composerEl.style.height = "auto";
    composerEl.style.height = `${Math.min(144, Math.max(62, composerEl.scrollHeight))}px`;
  });

  function resolveImageMime(file: File): string {
    if (file.type) return file.type.toLowerCase();
    const dot = file.name.lastIndexOf(".");
    if (dot >= 0) {
      const ext = file.name.slice(dot + 1).toLowerCase();
      return EXT_MIME_MAP[ext] ?? "";
    }
    return "";
  }

  async function isAnimatedWebP(file: File): Promise<boolean> {
    try {
      const buf = new Uint8Array(await file.slice(0, 64).arrayBuffer());
      if (buf.length < 21) return false;
      const ascii = (start: number, end: number) => String.fromCharCode(...buf.slice(start, end));
      if (ascii(0, 4) !== "RIFF" || ascii(8, 12) !== "WEBP") return false;
      if (ascii(12, 16) === "VP8X") {
        // VP8X flags byte is at offset 20; bit 0x02 is animation flag.
        return (buf[20] & 0x02) !== 0;
      }
    } catch {
      return false;
    }
    return false;
  }

  function uniqueName(rawName: string, existingNames: Set<string>): string {
    if (!existingNames.has(rawName)) {
      existingNames.add(rawName);
      return rawName;
    }
    const dot = rawName.lastIndexOf(".");
    const stem = dot > 0 ? rawName.slice(0, dot) : rawName;
    const ext = dot > 0 ? rawName.slice(dot) : "";
    let n = 2;
    while (existingNames.has(`${stem} (${n})${ext}`)) n++;
    const next = `${stem} (${n})${ext}`;
    existingNames.add(next);
    return next;
  }

  function blobToBase64(blob: Blob): Promise<string> {
    return new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => {
        const result = typeof reader.result === "string" ? reader.result : "";
        const comma = result.indexOf(",");
        resolve(comma >= 0 ? result.slice(comma + 1) : result);
      };
      reader.onerror = () => reject(new Error("Could not read encoded image."));
      reader.readAsDataURL(blob);
    });
  }

  function canvasToBlob(canvas: HTMLCanvasElement, mime: string, quality?: number): Promise<Blob> {
    return new Promise((resolve, reject) => {
      canvas.toBlob(
        (blob) => {
          if (blob) resolve(blob);
          else reject(new Error("Could not encode image."));
        },
        mime,
        quality,
      );
    });
  }

  function loadImageFromUrl(url: string): Promise<HTMLImageElement> {
    return new Promise((resolve, reject) => {
      const img = new Image();
      img.onload = () => resolve(img);
      img.onerror = () => reject(new Error("Could not decode image."));
      img.src = url;
    });
  }

  // Downsampled alpha check (<=256x256) avoids scanning 10M pixels on large PNGs.
  function hasTransparency(srcCanvas: HTMLCanvasElement, w: number, h: number): boolean {
    const scale = Math.min(1, 256 / Math.max(w, h));
    const sw = Math.max(1, Math.round(w * scale));
    const sh = Math.max(1, Math.round(h * scale));
    const probe = document.createElement("canvas");
    probe.width = sw;
    probe.height = sh;
    try {
      const pctx = probe.getContext("2d");
      if (!pctx) return false;
      pctx.drawImage(srcCanvas, 0, 0, sw, sh);
      const data = pctx.getImageData(0, 0, sw, sh).data;
      for (let i = 3; i < data.length; i += 4) {
        if (data[i] < 255) return true;
      }
      return false;
    } catch {
      return false;
    } finally {
      probe.width = 0;
      probe.height = 0;
    }
  }

  async function processImageFile(file: File, existingNames: Set<string>): Promise<PendingAttachment> {
    if (file.size === 0) {
      throw new Error(`"${file.name || "File"}" is empty (0 bytes).`);
    }
    const mime = resolveImageMime(file);
    if (!ALLOWED_MIMES.has(mime)) {
      throw new Error(`Unsupported image type for "${file.name || "file"}". Use PNG, JPEG, WebP, HEIC, or AVIF.`);
    }
    if (file.size > MAX_RAW_BYTES) {
      throw new Error(`"${file.name || "Image"}" is larger than 8 MB.`);
    }
    if (mime === "image/webp" && (await isAnimatedWebP(file))) {
      throw new Error(`Animated WebP "${file.name || "image"}" is not supported. Use a static photo.`);
    }

    const srcUrl = URL.createObjectURL(file);
    const canvas = document.createElement("canvas");
    let jpgCanvas: HTMLCanvasElement | null = null;
    try {
      let img: HTMLImageElement;
      try {
        img = await loadImageFromUrl(srcUrl);
      } catch (decodeErr) {
        if (mime === "image/heic" || mime === "image/heif" || mime === "image/avif") {
          throw new Error(
            `This browser can't convert "${file.name || "image"}" (${mime.split("/")[1].toUpperCase()}). Switch your camera to JPEG/Most Compatible or share as PNG/JPEG.`,
          );
        }
        throw decodeErr;
      }
      const natW = img.naturalWidth || img.width;
      const natH = img.naturalHeight || img.height;
      if (!natW || !natH) throw new Error(`Could not read dimensions for "${file.name || "image"}".`);

      const scale = Math.min(1, MAX_EDGE_PX / Math.max(natW, natH));
      const dstW = Math.max(1, Math.round(natW * scale));
      const dstH = Math.max(1, Math.round(natH * scale));

      canvas.width = dstW;
      canvas.height = dstH;
      const ctx = canvas.getContext("2d");
      if (!ctx) throw new Error("Canvas is unavailable on this browser.");
      // Drawing onto canvas strips EXIF/GPS metadata automatically.
      ctx.drawImage(img, 0, 0, dstW, dstH);

      let outBlob: Blob | null = null;
      let outMime = "image/jpeg";

      if (mime === "image/png" && hasTransparency(canvas, dstW, dstH)) {
        const pngBlob = await canvasToBlob(canvas, "image/png");
        if (pngBlob.size <= PNG_ALPHA_MAX_BYTES) {
          outBlob = pngBlob;
          outMime = "image/png";
        }
      }

      if (!outBlob) {
        jpgCanvas = document.createElement("canvas");
        jpgCanvas.width = dstW;
        jpgCanvas.height = dstH;
        const jctx = jpgCanvas.getContext("2d");
        if (!jctx) throw new Error("Canvas is unavailable on this browser.");
        jctx.fillStyle = "#ffffff";
        jctx.fillRect(0, 0, dstW, dstH);
        jctx.drawImage(canvas, 0, 0);
        outBlob = await canvasToBlob(jpgCanvas, "image/jpeg", 0.82);
        outMime = "image/jpeg";
      }

      if (outBlob.size > MAX_ENCODED_BYTES) {
        throw new Error(`"${file.name || "Image"}" is still larger than 4 MB after resizing.`);
      }

      const data = await blobToBase64(outBlob);
      const previewUrl = URL.createObjectURL(outBlob);
      const baseName = file.name || (outMime === "image/png" ? "photo.png" : "photo.jpg");
      return {
        id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
        name: uniqueName(baseName, existingNames),
        mime: outMime,
        data,
        bytes: outBlob.size,
        previewUrl,
      };
    } finally {
      canvas.width = 0;
      canvas.height = 0;
      if (jpgCanvas) {
        jpgCanvas.width = 0;
        jpgCanvas.height = 0;
      }
      URL.revokeObjectURL(srcUrl);
    }
  }

  async function handleFilesPicked(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const files = Array.from(input.files ?? []);
    input.value = "";
    if (!files.length) return;

    attachError = "";
    const remaining = MAX_IMAGES - attachments.length;
    if (remaining <= 0) {
      attachError = `You can attach up to ${MAX_IMAGES} photos per message.`;
      return;
    }

    const toProcess = files.slice(0, remaining);
    if (files.length > remaining) {
      attachError = `Only the first ${remaining} ${remaining === 1 ? "photo was" : "photos were"} added (max ${MAX_IMAGES}).`;
    }

    const targetId = thread.id;
    attachBusy = true;
    const added: PendingAttachment[] = [];
    const errors: string[] = [];
    const existingNames = new Set(attachments.map((a) => a.name));
    try {
      for (const f of toProcess) {
        try {
          added.push(await processImageFile(f, existingNames));
        } catch (err) {
          errors.push(err instanceof Error ? err.message : "Could not attach photo.");
        }
      }
      if (added.length) {
        if (onAppendAttachments) onAppendAttachments(targetId, added);
        else onAttachmentsChange?.(targetId, [...attachments, ...added]);
        if (thread.id === targetId) {
          sendFailed = false;
        }
      }
      if (errors.length && thread.id === targetId) {
        attachError = errors.length === 1 ? errors[0] : `${errors[0]} (+${errors.length - 1} more)`;
      }
    } finally {
      if (thread.id === targetId) attachBusy = false;
    }
  }

  function removeAttachment(id: string) {
    const targetId = thread.id;
    const target = attachments.find((a) => a.id === id);
    if (target) URL.revokeObjectURL(target.previewUrl);
    const next = attachments.filter((a) => a.id !== id);
    onAttachmentsChange?.(targetId, next);
    if (next.length < MAX_IMAGES && attachError.includes("up to")) attachError = "";
    rotateComposerKeys(targetId);
  }

  function openFilePicker() {
    showFilePicker = true;
    fileQuery = "";
    fileError = "";
    fileResults = [];
    void fetchFileResults("");
  }

  function closeFilePicker() {
    showFilePicker = false;
    if (fileSearchTimer !== null) {
      window.clearTimeout(fileSearchTimer);
      fileSearchTimer = null;
    }
    fileAbort?.abort();
    fileAbort = null;
  }

  async function fetchFileResults(q: string) {
    fileAbort?.abort();
    const ac = new AbortController();
    fileAbort = ac;
    fileLoading = true;
    fileError = "";
    try {
      const res = await listFiles(q, ac.signal);
      if (fileAbort === ac) fileResults = res.files ?? [];
    } catch (err) {
      if (ac.signal.aborted) return;
      if (err instanceof ApiError && err.status === 423) {
        closeFilePicker();
        onlocked();
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        closeFilePicker();
        onunauthorized?.();
        return;
      }
      fileError = err instanceof Error ? err.message : "Could not load project files.";
    } finally {
      if (fileAbort === ac) fileLoading = false;
    }
  }

  function handleFileSearchInput(e: Event) {
    const val = (e.currentTarget as HTMLInputElement).value;
    fileQuery = val;
    if (fileSearchTimer !== null) window.clearTimeout(fileSearchTimer);
    fileSearchTimer = window.setTimeout(() => {
      fileSearchTimer = null;
      void fetchFileResults(val);
    }, 180);
  }

  function togglePickedFile(filePath: string) {
    const targetId = thread.id;
    if (files.includes(filePath)) {
      onFilesChange?.(targetId, files.filter((f) => f !== filePath));
      if (fileError.includes("files per message")) fileError = "";
      rotateComposerKeys(targetId);
      return;
    }
    if (files.length >= MAX_FILES) {
      fileError = `You can attach up to ${MAX_FILES} files per message.`;
      return;
    }
    fileError = "";
    onFilesChange?.(targetId, [...files, filePath]);
    rotateComposerKeys(targetId);
  }

  function removePickedFile(filePath: string) {
    const targetId = thread.id;
    onFilesChange?.(targetId, files.filter((f) => f !== filePath));
    if (fileError.includes("files per message")) fileError = "";
    rotateComposerKeys(targetId);
  }

  async function fileToBase64(file: File): Promise<string> {
    const buf = await file.arrayBuffer();
    const bytes = new Uint8Array(buf);
    let bin = "";
    const chunk = 0x8000;
    for (let i = 0; i < bytes.length; i += chunk) {
      bin += String.fromCharCode(...bytes.subarray(i, i + chunk));
    }
    return btoa(bin);
  }

  let composerHeightPx = $state(0);

  function observeComposerHeight(node: HTMLElement) {
    const update = () => {
      composerHeightPx = Math.ceil(node.getBoundingClientRect().height);
    };
    update();
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(update);
    ro.observe(node);
    return {
      destroy() {
        ro.disconnect();
      },
    };
  }

  async function handleExternalFilesPicked(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const picked = Array.from(input.files ?? []);
    input.value = "";
    if (!picked.length) return;
    const targetId = thread.id;
    attachError = "";
    uploadBusy = true;
    const addedPaths: string[] = [];
    const errors: string[] = [];
    const imageFiles: File[] = [];
    try {
      let remaining = MAX_FILES - files.length;
      for (const f of picked) {
        const isAllowedImage =
          /^image\/(png|jpeg|webp|heic|heif|avif)$/i.test(f.type) ||
          (!f.type && /\.(png|jpe?g|webp|heic|heif|avif)$/i.test(f.name));
        if (isAllowedImage) {
          imageFiles.push(f);
          continue;
        }
        if (remaining <= 0) {
          errors.push(`You can attach up to ${MAX_FILES} files per message.`);
          break;
        }
        if (f.size === 0) {
          errors.push(`"${f.name}" is empty.`);
          continue;
        }
        if (f.size > MAX_UPLOAD_BYTES) {
          errors.push(`"${f.name}" is over 10 MB.`);
          continue;
        }
        try {
          const data = await fileToBase64(f);
          const uploaded = await uploadExternalFile(f.name, data);
          if (!addedPaths.includes(uploaded.path)) {
            addedPaths.push(uploaded.path);
            remaining--;
          }
        } catch (err) {
          if (err instanceof ApiError && err.status === 423) {
            closeFilePicker();
            onlocked();
            return;
          }
          if (err instanceof ApiError && err.status === 401) {
            closeFilePicker();
            onunauthorized?.();
            return;
          }
          errors.push(err instanceof Error ? err.message : `Could not upload "${f.name}".`);
        }
      }
      if (addedPaths.length) {
        if (onAppendFiles) onAppendFiles(targetId, addedPaths);
        else onFilesChange?.(targetId, [...files, ...addedPaths]);
        if (thread.id === targetId) {
          sendFailed = false;
        }
      }
      if (imageFiles.length && thread.id === targetId) {
        // Route PNG/JPEG/WebP straight into the photo pipeline with inline preview.
        const dt = new DataTransfer();
        for (const img of imageFiles) dt.items.add(img);
        if (fileInputEl) {
          fileInputEl.files = dt.files;
          fileInputEl.dispatchEvent(new Event("change"));
        }
      }
      if (errors.length && thread.id === targetId) {
        attachError = errors.length === 1 ? errors[0] : `${errors[0]} (+${errors.length - 1} more)`;
      }
    } finally {
      if (thread.id === targetId) uploadBusy = false;
    }
  }

  function baseName(p: string): string {
    const idx = p.lastIndexOf("/");
    return idx >= 0 ? p.slice(idx + 1) : p;
  }

  function handleDraftInput(e: Event) {
    const targetId = thread.id;
    const el = e.currentTarget as HTMLTextAreaElement;
    const val = el.value;
    draftCaret = el.selectionStart ?? val.length;
    slashDismissed = false;
    slashHintDismissed = false;
    atDismissed = false;
    onDraftChange?.(targetId, val);
    if (!val.trim() && !attachments.length && !files.length) {
      rotateComposerKeys(targetId);
    } else if (sendFailed) {
      rotateComposerKeys(targetId);
    }
  }

  // Stable key per gate (not ephemeral nonce) so double-taps/rerenders keep lock & notice intact.
  function gateKey(gate: RemoteGate): string {
    return `${gate.threadId}:${gate.entryId ?? 0}:${gate.kind}`;
  }

  function isQuestionGate(gate: RemoteGate): boolean {
    return gate.kind === "question" || !!gate.question;
  }

  function actionVerb(gate: RemoteGate): string {
    if (gate.verb === "switch_mode" && gate.text) return "May it begin with this plan?";
    if (gate.kind === "artifact") return "Proceed with this plan?";
    if (gate.command) return "May it run this command?";
    if (gate.verb === "read" || gate.verb === "fetch") return "May it read this?";
    if (gate.verb === "delete") return "May it delete this?";
    if (gate.verb === "move") return "May it move this?";
    if (gate.path) return "May it change this file?";
    if (safeChoices(gate).allowChoices.length > 1) return `${activeAgentLabel} asks you`;
    return "May it do this?";
  }

  /** What can be answered here. Only the kind of a choice says what it does, never its name. */
  function safeChoices(gate: RemoteGate) {
    const all = gate.choices ?? [];
    return { rejectChoice: all.find((c) => c.kind === "reject_once"), allowChoices: all.filter((c) => c.kind === "allow_once") };
  }

  function questionOptions(gate: RemoteGate): { id: string; label: string; nonce?: string }[] {
    if (gate.choices?.length) {
      const opts = gate.choices.filter(
        (c) => !c.kind.startsWith("reject") && c.kind !== "question_custom", // one's own words go into the field below
      );
      if (opts.length) return opts.map((c) => ({ id: c.id, label: c.name, nonce: c.nonce }));
    }
    return (gate.question?.options ?? []).map((label, i) => ({ id: String(i), label, nonce: gate.nonce }));
  }

  function toggleOption(key: string, label: string) {
    const prev = gateSelected[key] ?? [];
    gateSelected = {
      ...gateSelected,
      [key]: prev.includes(label) ? prev.filter((x) => x !== label) : [...prev, label],
    };
  }

  async function handleAnswer(
    gate: RemoteGate,
    payload: { nonce?: string; choice?: string; text?: string; selected?: string[]; values?: Record<string, unknown> },
  ) {
    const targetId = thread.id;
    const key = gateKey(gate);
    const nonce = payload.nonce || gate.nonce || gate.choices?.find((c) => c.nonce)?.nonce || "";
    if (!canApprove || submittingGate[key]) return;
    if (!nonce) {
      gateNotice = { ...gateNotice, [key]: { text: "This approval expired. Refreshing…", isError: true } };
      onrefresh();
      return;
    }
    submittingGate = { ...submittingGate, [key]: true };
    gateNotice = { ...gateNotice, [key]: { text: "", isError: false } };
    try {
      await answerGate({
        nonce,
        choice: payload.choice,
        text: payload.text,
        selected: payload.selected,
        values: payload.values,
      });
      if (thread.id === targetId) {
        const { [key]: _sel, ...restSel } = gateSelected;
        const { [key]: _txt, ...restTxt } = gateText;
        gateSelected = restSel;
        gateText = restTxt;
        gateNotice = { ...gateNotice, [key]: { text: "", isError: false } };
      }
      onrefresh();
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        onlocked();
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        onunauthorized?.();
        return;
      }
      if (err instanceof ApiError && (err.status === 409 || err.status === 404 || err.status === 410)) {
        if (thread.id === targetId) {
          gateNotice = { ...gateNotice, [key]: { text: /expired|already used/i.test(err.message) ? "Not sent: the question was renewed meanwhile. Answer once more." : err.message, isError: true } };
        }
        onrefresh();
      } else if (thread.id === targetId) {
        gateNotice = {
          ...gateNotice,
          [key]: {
            text: err instanceof Error ? err.message : "Could not send answer.",
            isError: true,
          },
        };
      }
    } finally {
      if (thread.id === targetId) {
        submittingGate = { ...submittingGate, [key]: false };
      }
    }
  }

  async function handleStop() {
    const targetId = thread.id;
    if (!canApprove || stopping) return;
    stopping = true;
    sendError = "";
    try {
      await stopThread(targetId);
      onrefresh();
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        onlocked();
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        onunauthorized?.();
        return;
      }
      if (err instanceof ApiError && err.status === 409) {
        onrefresh();
      }
      if (thread.id === targetId) {
        sendError = err instanceof Error ? err.message : "Could not stop thread.";
      }
    } finally {
      if (thread.id === targetId) stopping = false;
    }
  }

  async function handleStopChild(childId: string, sub?: string) {
    const targetId = thread.id;
    if (!canApprove || stoppingChild[childId]) return;
    stoppingChild = { ...stoppingChild, [childId]: true };
    sendError = "";
    try {
      if (sub) {
        await stopSub(targetId, sub);
        onrefresh();
      } else if (onstopChild) {
        await onstopChild(childId);
      } else {
        await stopThread(childId);
        onrefresh();
      }
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        onlocked();
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        onunauthorized?.();
        return;
      }
      if (err instanceof ApiError && err.status === 409) {
        onrefresh();
      }
      if (thread.id === targetId) {
        sendError = err instanceof Error ? err.message : "Could not stop subagent.";
      }
    } finally {
      if (thread.id === targetId) {
        stoppingChild = { ...stoppingChild, [childId]: false };
      }
    }
  }

  async function sendComposerMessage() {
    const targetId = thread.id;
    const text = draft.trim();
    const sentAttachments = [...attachments];
    const sentFiles = [...files];
    if (!canSend) return;
    if (!sentAttachments.length && !sentFiles.length) {
      const dblBuiltin = text.match(/^\/\/(usage|diffs|files|new)$/i);
      if (dblBuiltin && !slashHintDismissed) {
        slashHintDismissed = false;
        return;
      }
      const m = text.match(/^\/(usage|diffs|files|new)$/i);
      if (m && runBuiltinCommand(m[1].toLowerCase())) return;
    }
    sending = true;
    sendError = "";
    sendFailed = false;
    if (!isBusy && !isStarting && !text.startsWith("/")) justSent(targetId, text, every.at(-1)?.id ?? 0, sentAttachments.length);
    const images: RemoteImageInput[] = sentAttachments.map((a) => ({
      data: a.data,
      mime: a.mime,
      name: a.name,
    }));
    const key = idempotencyKey || undefined;
    try {
      await sendThreadMessage(
        targetId,
        text,
        images.length ? images : undefined,
        key,
        sentFiles.length ? sentFiles : undefined,
      );
      for (const a of sentAttachments) URL.revokeObjectURL(a.previewUrl);
      if (sent[targetId]) window.setTimeout(() => notSent(targetId), 5000); // it went somewhere else
      onDraftChange?.(targetId, "");
      onAttachmentsChange?.(targetId, []);
      onFilesChange?.(targetId, []);
      onRotateIdempotencyKey?.(targetId);
      if (thread.id === targetId) {
        sendFailed = false;
        attachError = "";
      }
      onrefresh();
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        onlocked();
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        onunauthorized?.();
        return;
      }
      if (err instanceof ApiError && err.status === 409) {
        onrefresh();
      }
      if (thread.id === targetId) {
        sendFailed = true;
        sendError = err instanceof Error ? err.message : "Could not send message.";
      }
      notSent(targetId);
      {
      }
    } finally {
      if (thread.id === targetId) sending = false;
    }
  }

  async function handleSend(e: SubmitEvent) {
    e.preventDefault();
    await sendComposerMessage();
  }

  async function handleQueueAction(waitingId: number, send: boolean) {
    const targetId = thread.id;
    if (!canPrompt || queueBusy[waitingId] || queueBusy[0] || (waitingId === 0 && anyQueueBusy)) return;
    queueBusy = { ...queueBusy, [waitingId]: true };
    sendError = "";
    try {
      await queueThreadAction(targetId, waitingId, send);
      if (waitingId === 0 && thread.id === targetId) queueExpanded = false;
      onrefresh();
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        onlocked();
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        onunauthorized?.();
        return;
      }
      if (err instanceof ApiError && err.status === 409) {
        onrefresh();
      }
      if (thread.id === targetId) {
        sendError = err instanceof Error ? err.message : "Could not update queued message.";
      }
    } finally {
      if (thread.id === targetId) {
        queueBusy = { ...queueBusy, [waitingId]: false };
      }
    }
  }

  // What can be done with a message that waits: a tap on it or a hold opens the menu.
  let queueMenu = $state(0);
  let queueMenuEl = $state<HTMLElement>();
  const menuOf = $derived(queuedMessages.find((q) => q.id === queueMenu));
  let queueNote = $state<{ id: number; text: string } | null>(null);
  let queueNoteTimer = 0;
  const canCopy = typeof navigator !== "undefined" && !!navigator.clipboard;
  $effect(() => {
    if (queueMenu && !queuedMessages.some((q) => q.id === queueMenu)) queueMenu = 0; // it was sent meanwhile
  });
  function openQueueMenu(id: number) {
    closeComposerPopovers();
    queueMenu = id;
    void tick().then(() => enabledMenuItems(queueMenuEl)[0]?.focus());
  }
  /** It opens upward from the message box, and is never higher than what can be seen above that. */
  function roomAbove(node: HTMLElement) {
    const fit = () => (node.style.maxHeight = `${Math.max(96, node.getBoundingClientRect().bottom - (streamEl?.getBoundingClientRect().top ?? 0) + 40)}px`);
    fit();
    const o = new ResizeObserver(fit);
    if (streamEl) o.observe(streamEl);
    return { destroy: () => o.disconnect() };
  }
  function closeQueueMenu(restoreFocus = false) {
    const id = queueMenu;
    queueMenu = 0;
    if (restoreFocus) void tick().then(() => document.getElementById(`queued-${id}`)?.focus());
  }
  function queueMenuKey(e: KeyboardEvent) {
    const items = enabledMenuItems(queueMenuEl);
    const at = items.indexOf(document.activeElement as HTMLButtonElement);
    const to = { ArrowDown: at + 1, ArrowUp: at - 1 + items.length, Home: 0, End: items.length - 1 }[e.key];
    if (e.key === "Escape") closeQueueMenu(true);
    else if (e.key === "Tab") return closeQueueMenu();
    else if (to !== undefined) items[to % items.length]?.focus();
    else return;
    e.preventDefault();
    e.stopPropagation();
  }
  /** A finger that stays for a moment. Android says so itself, iOS does not. */
  function hold(node: HTMLElement, held: () => void) {
    let timer = 0;
    let from = { x: 0, y: 0 };
    const end = () => window.clearTimeout(timer);
    const down = (e: PointerEvent) => {
      end();
      if (e.pointerType === "mouse") return;
      from = { x: e.clientX, y: e.clientY };
      timer = window.setTimeout(() => {
        navigator.vibrate?.(10);
        held();
      }, 450);
    };
    const move = (e: PointerEvent) => {
      if (Math.hypot(e.clientX - from.x, e.clientY - from.y) > 10) end();
    };
    const menu = (e: Event) => {
      e.preventDefault();
      end();
      held();
    };
    node.addEventListener("pointerdown", down);
    node.addEventListener("pointermove", move);
    node.addEventListener("pointerup", end);
    node.addEventListener("pointercancel", end);
    node.addEventListener("contextmenu", menu);
    return { update: (f: () => void) => (held = f), destroy: end };
  }
  async function copyQueued(id: number, text: string) {
    closeQueueMenu(true);
    try {
      await navigator.clipboard.writeText(text);
      queueNote = { id, text: "Copied" };
    } catch {
      queueNote = { id, text: "Could not copy" };
    }
    window.clearTimeout(queueNoteTimer);
    queueNoteTimer = window.setTimeout(() => (queueNote = null), 1600);
  }
  /** The message goes back into the box, after what stands there. Sent again, it is the last one in line. */
  async function editQueued(id: number) {
    const targetId = thread.id;
    closeQueueMenu();
    if (!canPrompt || queueBusy[id] || queueBusy[0]) return;
    queueBusy = { ...queueBusy, [id]: true };
    sendError = "";
    try {
      const m = await takeQueued(targetId, id);
      const back: PendingAttachment[] = (m.images ?? []).map((im, i) => {
        const blob = new Blob([Uint8Array.from(atob(im.data), (c) => c.charCodeAt(0))], { type: im.mime });
        return { id: `back-${id}-${i}`, name: im.name || `Image ${i + 1}`, mime: im.mime, data: im.data, bytes: blob.size, previewUrl: URL.createObjectURL(blob) };
      });
      onDraftChange?.(targetId, draft.trim() ? `${draft.trimEnd()}\n${m.text}` : m.text);
      if (back.length) onAttachmentsChange?.(targetId, [...attachments, ...back]);
      if (m.files?.length) onFilesChange?.(targetId, [...new Set([...files, ...m.files])]);
      onrefresh();
      await tick();
      if (thread.id === targetId) composerEl?.focus();
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) return onlocked();
      if (err instanceof ApiError && err.status === 401) return onunauthorized?.();
      if (err instanceof ApiError && err.status === 409) onrefresh();
      if (thread.id === targetId) sendError = err instanceof Error ? err.message : "Could not take it back.";
    } finally {
      if (thread.id === targetId) queueBusy = { ...queueBusy, [id]: false };
    }
  }

  function scrollActiveSlashItem() {
    queueMicrotask(() => {
      slashMenuEl
        ?.querySelector<HTMLElement>(".slash-item.active")
        ?.scrollIntoView({ block: "nearest" });
    });
  }

  function scrollActiveAtItem() {
    queueMicrotask(() => {
      atMenuEl
        ?.querySelector<HTMLElement>(".at-item.active")
        ?.scrollIntoView({ block: "nearest" });
    });
  }

  function handleComposerKey(e: KeyboardEvent) {
    if (atOpen) {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        atDismissed = true;
        return;
      }
      if (atResults.length > 0) {
        if (e.key === "ArrowDown") {
          e.preventDefault();
          atIndex = (atIndex + 1) % atResults.length;
          scrollActiveAtItem();
          return;
        }
        if (e.key === "ArrowUp") {
          e.preventDefault();
          atIndex = (atIndex - 1 + atResults.length) % atResults.length;
          scrollActiveAtItem();
          return;
        }
        if (e.key === "Tab" || (e.key === "Enter" && !e.shiftKey)) {
          const picked = atResults[atIndex];
          if (picked) {
            e.preventDefault();
            selectAtFile(picked);
            return;
          }
        }
      }
    }
    if (slashOpen) {
      if (e.key === "ArrowDown") {
        e.preventDefault();
        slashIndex = (slashIndex + 1) % filteredCommands.length;
        scrollActiveSlashItem();
        return;
      }
      if (e.key === "ArrowUp") {
        e.preventDefault();
        slashIndex = (slashIndex - 1 + filteredCommands.length) % filteredCommands.length;
        scrollActiveSlashItem();
        return;
      }
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        slashDismissed = true;
        return;
      }
      if (e.key === "Tab") {
        const picked = filteredCommands[slashIndex];
        if (picked) {
          e.preventDefault();
          const next = picked.builtin ? `/${picked.name}` : `/${picked.name} `;
          onDraftChange?.(thread.id, next);
          if (sendFailed) rotateComposerKeys(thread.id);
          if (!picked.builtin) slashDismissed = true;
          queueMicrotask(() => {
            composerEl?.focus();
            composerEl?.setSelectionRange(next.length, next.length);
          });
          return;
        }
      }
      if (e.key === "Enter" && !e.shiftKey) {
        const picked = filteredCommands[slashIndex];
        if (picked) {
          e.preventDefault();
          selectSlashCommand(picked);
          return;
        }
      }
    } else if (slashMatch && !slashDismissed && e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      slashDismissed = true;
      return;
    }
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing && !touches.current) { // a phone's keyboard has no Shift+Enter: there the arrow sends
      e.preventDefault();
      if (canSend) {
        const form = (e.currentTarget as HTMLTextAreaElement).form;
        form?.requestSubmit();
      }
    }
  }


  interface InlineDiffLine {
    kind: "add" | "del" | "ctx" | "hunk";
    op: string;
    text: string;
  }

  function inlineDiffPreview(
    hunks?: { oldLine?: number; newLine?: number; lines?: { op: string; text: string }[] }[],
    maxPreview = 10,
  ): { lines: InlineDiffLine[]; total: number; hidden: number } {
    const all: InlineDiffLine[] = [];
    const list = hunks ?? [];
    for (let hi = 0; hi < list.length; hi++) {
      const hk = list[hi];
      if (hi > 0 && hk.lines?.length) {
        const hdr =
          hk.oldLine !== undefined && hk.newLine !== undefined
            ? `@@ -${hk.oldLine} +${hk.newLine} @@`
            : "⋯";
        all.push({ kind: "hunk", op: " ", text: hdr });
      }
      for (const ln of hk.lines ?? []) {
        const kind = ln.op === "+" ? "add" : ln.op === "-" ? "del" : "ctx";
        const op = kind === "add" ? "+" : kind === "del" ? "−" : " ";
        all.push({ kind, op, text: ln.text || " " });
      }
    }
    const lines = all.slice(0, maxPreview);
    const hidden = all.slice(maxPreview).filter((l) => l.kind !== "hunk").length;
    return { lines, total: all.filter((l) => l.kind !== "hunk").length, hidden };
  }

  function inlineDiffLabel(
    path: string,
    plus: number,
    minus: number,
    redacted?: boolean,
    truncated?: boolean,
  ): string {
    const parts = [`Open diff for ${path}`];
    if (plus > 0) parts.push(`+${plus}`);
    if (minus > 0) parts.push(`−${minus}`);
    if (redacted) parts.push("redacted");
    else if (truncated) parts.push("truncated");
    return parts.join(", ");
  }

  function enabledPlusMenuItems(): HTMLButtonElement[] {
    if (!plusMenuEl) return [];
    return Array.from(
      plusMenuEl.querySelectorAll<HTMLButtonElement>('[role="menuitem"]:not(:disabled)'),
    );
  }

  function togglePlusMenu() {
    if (showPlusMenu) {
      closePlusMenu(true);
      return;
    }
    showModelMenu = false;
    showGuardMenu = false;
    showPlusMenu = true;
    queueMicrotask(() => {
      enabledPlusMenuItems()[0]?.focus();
    });
  }

  function closePlusMenu(restoreFocus = false) {
    showPlusMenu = false;
    if (restoreFocus) {
      queueMicrotask(() => {
        plusBtnEl?.focus();
      });
    }
  }

  function closeComposerPopovers() {
    showPlusMenu = false;
    showModelMenu = false;
    showGuardMenu = false;
  }

  function handlePlusMenuKey(e: KeyboardEvent) {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      closePlusMenu(true);
      return;
    }
    const items = enabledPlusMenuItems();
    if (!items.length) return;
    const idx = items.indexOf(document.activeElement as HTMLButtonElement);
    if (e.key === "ArrowDown") {
      e.preventDefault();
      items[(idx + 1) % items.length]?.focus();
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      items[(idx - 1 + items.length) % items.length]?.focus();
    } else if (e.key === "Home") {
      e.preventDefault();
      items[0]?.focus();
    } else if (e.key === "End") {
      e.preventDefault();
      items[items.length - 1]?.focus();
    }
  }

  function enabledMenuItems(el: HTMLElement | undefined): HTMLButtonElement[] {
    if (!el) return [];
    return Array.from(
      el.querySelectorAll<HTMLButtonElement>(
        '[role="menuitem"]:not(:disabled), [role="menuitemradio"]:not(:disabled)',
      ),
    );
  }

  function closeModelMenu(restoreFocus = false) {
    showModelMenu = false;
    if (restoreFocus) queueMicrotask(() => modelBtnEl?.focus());
  }

  function closeGuardMenu(restoreFocus = false) {
    showGuardMenu = false;
    if (restoreFocus) queueMicrotask(() => guardBtnEl?.focus());
  }

  function toggleModelMenu() {
    if (showModelMenu) {
      closeModelMenu(true);
      return;
    }
    showPlusMenu = false;
    showGuardMenu = false;
    showModelMenu = true;
    queueMicrotask(() => {
      const target =
        modelMenuEl?.querySelector<HTMLButtonElement>('[aria-checked="true"]:not(:disabled)') ??
        enabledMenuItems(modelMenuEl)[0];
      target?.focus();
    });
  }

  function toggleGuardMenu() {
    if (showGuardMenu) {
      closeGuardMenu(true);
      return;
    }
    showPlusMenu = false;
    showModelMenu = false;
    showGuardMenu = true;
    queueMicrotask(() => {
      const target =
        guardMenuEl?.querySelector<HTMLButtonElement>('[aria-checked="true"]:not(:disabled)') ??
        enabledMenuItems(guardMenuEl)[0];
      target?.focus();
    });
  }

  function handlePopMenuKey(
    e: KeyboardEvent,
    menuEl: HTMLElement | undefined,
    closeFn: (restoreFocus?: boolean) => void,
  ) {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      closeFn(true);
      return;
    }
    const items = enabledMenuItems(menuEl);
    if (!items.length) return;
    const idx = items.indexOf(document.activeElement as HTMLButtonElement);
    if (e.key === "ArrowDown") {
      e.preventDefault();
      items[(idx + 1) % items.length]?.focus();
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      items[(idx - 1 + items.length) % items.length]?.focus();
    } else if (e.key === "Home") {
      e.preventDefault();
      items[0]?.focus();
    } else if (e.key === "End") {
      e.preventDefault();
      items[items.length - 1]?.focus();
    }
  }

  function handleWindowKey(e: KeyboardEvent) {
    if (drawerOpen) return;
    if (e.key === "Escape") {
      if (showPlusMenu) {
        e.preventDefault();
        closePlusMenu(true);
      } else if (showModelMenu) {
        e.preventDefault();
        closeModelMenu(true);
      } else if (showGuardMenu) {
        e.preventDefault();
        closeGuardMenu(true);
      } else if (atOpen) {
        e.preventDefault();
        atDismissed = true;
      }
    }
  }

  const toolKindIcons: Record<string, string> = {
    read: "eye",
    search: "search",
    fetch: "globe",
    think: "lightbulb",
    execute: "terminal",
    edit: "edit",
    delete: "trash",
    move: "arrow-right",
    switch_mode: "arrow-swap",
  };

  const ownToolIcons: Record<string, string> = {
    terminal: "terminal",
    git: "git-branch",
    web: "globe",
    page: "browser",
    canvas: "browser",
    agents: "hubot",
    thread: "hubot",
    comment: "comment",
    comments: "comment",
    app: "debug-restart",
  };

  /** The pull requests that the agent opened in this thread. */
  const opened = $derived(requests(entries as unknown as Entry[]));
  /** Plans and reports that the agent wrote. A design can't be drawn here. */
  const made = $derived(isWorking ? [] : extractArtifacts(entries as unknown as Entry[]).filter((a) => a.kind !== "design" && a.body));
  let endSheet = $state(""); // "requests", "artifacts", "sources" with the turn, or the id of the one that is read
  const here = $derived(thread.id); // news of the same thread shut nothing
  $effect(() => { void here; endSheet = ""; });

  function toolIcon(t: Tool): string {
    if (memory(t)) return "book";
    if (helps(t) || t.title === "SubagentHandback") return "hubot";
    if (t.words || t.weft) return ownToolIcons[t.weft?.split("_")[0] ?? ""] ?? "layout";
    return toolKindIcons[t.kind] ?? "tools";
  }

  function planIcon(status: string): string {
    if (status === "completed" || status === "done") return "pass";
    if (status === "in_progress") return "primitive-square";
    return "circle-outline";
  }
</script>

<svelte:window onkeydown={handleWindowKey} />

<div
  class="thread-view"
  inert={drawerOpen ? true : undefined}
  style:--composer-h={composerHeightPx ? `${composerHeightPx}px` : undefined}
>
  <header class="top-bar">
    {#if threadsShown}
      <span class="no-menu"></span>
    {:else if onopenDrawer}
      <button class="icon-btn bell" type="button" aria-label={news ? `Open menu, ${news} new` : "Open menu"} title="Menu" onclick={onopenDrawer}>
        <i aria-hidden="true" class="codicon codicon-menu"></i>
        {#if news}<span class="bell-n" class:asks={newsAsks} aria-hidden="true">{news > 9 ? "9+" : news}</span>{/if}
      </button>
    {:else}
      <button class="icon-btn" type="button" aria-label="Back to threads" onclick={onback}>
        <i aria-hidden="true" class="codicon codicon-arrow-left"></i>
      </button>
    {/if}
    <div class="head-mid">
      <h1 title={thread.title || "Untitled thread"}>{thread.title || "Untitled thread"}</h1>
      <div class="status-line">
        <StatusDot status={thread.status} label={statusText} />
        <span class="status-text">{statusText}{#if thread.agent}<span class="status-sep" aria-hidden="true">&nbsp;·&nbsp;</span>{activeAgentLabel}{/if}</span>
      </div>
    </div>
    <UsageSheet
      {thread}
      agentName={activeAgentLabel}
      openRequest={usageOpenReq}
      {canPrompt}
      onupdated={onthreadUpdated}
      onownUsageSent={onrefresh}
      {onrefresh}
      {onlocked}
      {onunauthorized}
    />
    <button
      class="icon-btn changes-btn"
      type="button"
      onclick={() => ondiffs()}
      aria-label="Open changes and screenshot"
      title="Changes and screenshot"
    >
      <i aria-hidden="true" class="codicon codicon-diff"></i>
    </button>
  </header>

  {#if conn !== "live"}
    <div class="conn-banner" class:soon={conn === "reconnecting"} role="status">
      <i aria-hidden="true" class="codicon codicon-warning"></i>
      <span>{conn === "offline" ? "Offline — showing last known state" : "Reconnecting…"}</span>
      {#if onreconnect}
        <button class="banner-retry" type="button" onclick={onreconnect}>Retry</button>
      {/if}
    </div>
  {/if}

  {#if parent}
    <button
      class="parent-bar"
      type="button"
      onclick={() => onopenThread?.(parent.id)}
      disabled={!onopenThread}
      title="Started by {agentLabel(parent.agent) || 'agent'} in “{parent.title || 'Untitled thread'}”"
    >
      <i aria-hidden="true" class="codicon codicon-arrow-left"></i>
      <span class="parent-text">
        Started by <strong>{agentLabel(parent.agent) || "agent"}</strong> in “{parent.title || "Untitled thread"}”
      </span>
    </button>
  {/if}

  <main class="stream" tabindex="-1" bind:this={streamEl} onscroll={updateStreamNearBottom}>
    {#if threadError}
      <div class="thread-err-card" role="alert">
        <i aria-hidden="true" class="codicon codicon-error"></i>
        <div class="thread-err-body">
          <p>{threadError}</p>
          <button class="btn" type="button" onclick={onback}>Back to threads</button>
        </div>
      </div>
    {:else if !entries.length && !gates.length && !onWay && !isStarting && !isBusy}
      <div class="empty" class:later={loading}>
        <p>{loading ? "Loading…" : "No messages yet in this thread."}</p>
      </div>
    {/if}

    {#each shown as row (row.id)}
      {#if "fold" in row}
        <div class="on-thread">
          <button class="fold-head" type="button" aria-haspopup="dialog" onclick={() => (instead(), steps = { line: `fold ${row.id}` })}>
            <span class="fold-text">{foldWords(row.fold)}</span>
            <i aria-hidden="true" class="codicon codicon-chevron-right"></i>
          </button>
          {#if allowScreenshots}
            {@const saw = (row.fold as unknown as RemoteEntry[]).filter((x) => x.tool?.pictures)}
            {#if saw.length}<div class="saw" role="group" aria-label="What the agent saw">{#each saw as x (x.id)}{@render stepImages(x, x.tool!.pictures!)}{/each}</div>{/if}
          {/if}
        </div>
      {:else if "end" in row}
        {@const time = endWords(row.end)}
        {@const answer = answerOf(row.id)}
        {@const from = sources(row.did)}
        <div class="on-thread turn-end">
          <div class="turn-line">
          {#if row.did.length}
            <button class="fold-head" type="button" aria-haspopup="dialog" title="Every step of this turn" onclick={() => (instead(), steps = { line: `turn ${row.end.id}` })}>
              <span class="fold-text">{time}</span>
              <i aria-hidden="true" class="codicon codicon-chevron-right"></i>
            </button>
          {:else}
            <p class="fold-head">{time}</p>
          {/if}
          {#if from.length}<button class="from" type="button" aria-haspopup="dialog" onclick={() => (instead(), endSheet = `sources ${row.end.id}`)}><SiteLogos list={from} />{from.length === 1 ? "1 source" : `${from.length} sources`}</button>{/if}
          {#if answer}{@render copyAnswer(answer)}{/if}
          </div>
        </div>
      {:else}
      {@const entry = row as unknown as RemoteEntry}
      {#if entry.auto === "woke"}
        <p class="on-thread woke"><StatusDot status={/^Failed/.test(entry.text ?? "") ? "failed" : /^Stopped/.test(entry.text ?? "") ? "loose" : "idle"} label="" />{#if every.some((e) => e.id === entry.ends)}<button class="came" type="button" aria-haspopup="dialog" onclick={() => { instead(); told = true; behindId = entry.ends!; }}><span>{entry.text}</span><i aria-hidden="true" class="codicon codicon-chevron-right"></i></button>{:else}<span>{entry.text}</span>{/if}</p>
      {:else if entry.type === "user"}
        <article class="request">
          <span class="sr">You</span>
          {#if entry.text}
            <div class="msg-body"><Linked text={entry.text} /></div>
          {/if}
          {#if (entry.imageCount ?? 0) > 0}
            {@render entryImages(entry)}
          {/if}
          {#if entry.files?.length}
            <div class="file-tags">
              {#each entry.files as f (f)}
                <button
                  class="file-tag mono"
                  type="button"
                  title={docPathActionTitle(f)}
                  onclick={() => void handleFileChipClick(f)}
                >{f}</button>
              {/each}
            </div>
          {/if}
        </article>
      {:else if entry.type === "text"}
        <article class="on-thread agent-msg">
          {#if entry.text}
            <Says text={entry.text} />
          {/if}
          {#if (entry.imageCount ?? 0) > 0}
            {@render entryImages(entry)}
          {/if}
          {#if entry.text && !isWorking && row === shown.at(-1)}
            <div class="agent-msg-foot">{@render copyAnswer(entry)}</div>
          {/if}
        </article>
        {#if quickChoices && entry.id === lastEntry?.id}
          <section class="gate-card q-card quick-q-card" role="group" aria-label="Suggested replies">
            <div class="q-opts">
              {#each quickChoices.options as opt, qi (opt)}
                <button
                  class="q-opt"
                  type="button"
                  disabled={sendingQuick || sending}
                  onclick={() => void sendQuickChoice(opt)}
                >
                  <span class="q-num mono">{qi + 1}</span>
                  <span class="q-label">{opt}</span>
                </button>
              {/each}
            </div>
          </section>
        {/if}
      {:else if entry.type === "thought" || (entry.type === "tool" && entry.tool)}
        {@render oneStep(entry)}
      {:else if entry.type === "plan" && entry.plan?.length}
        <div class="on-thread plan-card">
          <div class="msg-label">Plan</div>
          <ul>
            {#each entry.plan as p, i (i)}
              <li class={p.status}>
                <i aria-hidden="true" class="codicon codicon-{planIcon(p.status)}"></i>
                <span>{p.text}</span>
              </li>
            {/each}
          </ul>
        </div>
      {:else if entry.type === "checks" && entry.checks?.length}
        <div class="on-thread plan-card">
          <div class="msg-label">Checks</div>
          <ul>
            {#each entry.checks as c, i (i)}
              <li class="check-row">
                {#if c.status === "passed"}
                  <i aria-hidden="true" class="codicon codicon-pass check-ok"></i>
                {:else if c.status === "failed"}
                  <i aria-hidden="true" class="codicon codicon-error check-bad"></i>
                {:else if c.status === "running" || c.status === "in_progress"}
                  <StatusDot status="working" label={c.status} />
                {:else}
                  <i aria-hidden="true" class="codicon codicon-circle-outline"></i>
                {/if}
                <span class="mono">{c.name}</span>
                {#if c.status === "failed"}
                  <span class="check-bad-text">failed</span>
                {:else if c.status === "passed"}
                  <span class="check-ok-text">passed</span>
                {:else}
                  <span class="check-dim-text">{c.status}</span>
                {/if}
              </li>
            {/each}
          </ul>
        </div>
      {:else if entry.type === "compact"}
        <div class="on-thread compact">
          <button type="button" disabled={!entry.text || entry.compact?.is !== "done"} aria-haspopup="dialog" onclick={() => (instead(), steps = { at: entry.id })}>
            <span class:sweep={entry.compact?.is === "running" && isWorking}>{compacted(entry as unknown as Entry, isWorking)}</span>
          </button>
        </div>
      {:else if entry.type === "note" || entry.type === "goal"}
        <div class="on-thread note-entry">
          <span class="msg-label">{entry.type === "goal" ? "Goal" : "Note"}</span>
          <span><Linked text={entry.text ?? ""} /></span>
        </div>
      {/if}
      {/if}
    {/each}

    <!-- Prominent Pending Gates: borderless --over with 3-line top rule -->
    {#each gates as gate (gateKey(gate))}
      {@const gkey = gateKey(gate)}
      {@const busy = !!submittingGate[gkey]}
      {@const notice = gateNotice[gkey]}
      {#if gate.form}
        <section class="gate-card q-card" role="group" aria-label="{activeAgentLabel} asks: {gate.form.message}">
          <div class="gate-head"><StatusDot status="asking" label="Question" /><h2>{activeAgentLabel} asks you</h2></div>
          <ElicitationForm
            inside
            elicitation={gate.form}
            by={activeAgentLabel}
            pending
            readonly={!canApprove || busy}
            onanswer={(choice, values) => handleAnswer(gate, { nonce: gate.choices?.find((c) => c.id === choice)?.nonce, choice, values })}
          />
          {#if !canApprove}
            <p class="gate-ro">Read-only device — change this device's access in Settings › Remote.</p>
          {/if}
          {#if notice?.text}
            <p class="gate-notice" class:is-err={notice.isError} role={notice.isError ? "alert" : "status"}>{notice.text}</p>
          {/if}
        </section>
      {:else if isQuestionGate(gate)}
        {@const q = gate.question}
        {@const opts = questionOptions(gate)}
        {@const selected = gateSelected[gkey] ?? []}
        {@const customText = gateText[gkey] ?? ""}
        <section class="gate-card q-card" role="group" aria-label="{activeAgentLabel} asks: {q?.text || gate.words || gate.title || 'Choose an answer'}">
          <div class="gate-head">
            <StatusDot status="asking" label="Question" />
            <h2>{activeAgentLabel} asks you</h2>
            {#if q?.multi}
              <span class="pill">Choose one or more</span>
            {/if}
          </div>
          <p class="gate-question"><Linked text={q?.text || gate.words || gate.title || "Choose an answer:"} /></p>

          {#if opts.length}
            <div class="q-opts">
              {#each opts as opt, i (opt.id)}
                {#if q?.multi}
                  {@const on = selected.includes(opt.label)}
                  <button
                    class="q-opt"
                    class:on
                    type="button"
                    aria-pressed={on}
                    disabled={!canApprove || busy}
                    onclick={() => toggleOption(gkey, opt.label)}
                  >
                    <span class="q-num mono">
                      {#if on}
                        <i aria-hidden="true" class="codicon codicon-check"></i>
                      {:else}
                        {i + 1}
                      {/if}
                    </span>
                    <span class="q-label">{opt.label}</span>
                  </button>
                {:else}
                  <button
                    class="q-opt"
                    type="button"
                    disabled={!canApprove || busy}
                    onclick={() => handleAnswer(gate, { nonce: opt.nonce, choice: opt.id })}
                  >
                    <span class="q-num mono">{i + 1}</span>
                    <span class="q-label">{opt.label}</span>
                  </button>
                {/if}
              {/each}
            </div>
          {/if}

          <form
            class="q-form"
            onsubmit={(e) => {
              e.preventDefault();
              if (q?.multi) {
                if (!selected.length && !customText.trim()) return;
                handleAnswer(gate, { selected, text: customText.trim() || undefined });
              } else {
                if (!customText.trim()) return;
                handleAnswer(gate, { text: customText.trim() });
              }
            }}
          >
            <input
              class="text-input"
              type="text"
              placeholder={q?.multi ? "Optional note…" : "Other answer…"}
              aria-label="Custom answer"
              value={customText}
              oninput={(e) => {
                gateText = { ...gateText, [gkey]: (e.currentTarget as HTMLInputElement).value };
              }}
              disabled={!canApprove || busy}
            />
            {#if q?.multi}
              <button
                class="btn btn-primary"
                type="submit"
                disabled={!canApprove || busy || (!selected.length && !customText.trim())}
              >
                Send selected
              </button>
            {:else}
              <button
                class="btn btn-primary"
                type="submit"
                disabled={!canApprove || busy || !customText.trim()}
              >
                Reply
              </button>
            {/if}
          </form>

          {#if !canApprove}
            <p class="gate-ro">Read-only device — change this device's access in Settings › Remote.</p>
          {/if}
          {#if notice?.text}
            <p class="gate-notice" class:is-err={notice.isError} role={notice.isError ? "alert" : "status"}>
              {notice.text}
            </p>
          {/if}
        </section>
      {:else}
        {@const { rejectChoice, allowChoices } = safeChoices(gate)}
        <section
          class="gate-card"
          class:outside={!!gate.outside}
          role="group"
          aria-label="{actionVerb(gate)} {gate.command || gate.path || gate.words || gate.title || ''}"
        >
          <div class="gate-head">
            <StatusDot status={gate.outside ? "broken" : "asking"} label="Approval required" />
            <h2>{actionVerb(gate)}</h2>
            {#if gate.outside}
              <span class="pill bad">Outside sandbox</span>
            {/if}
          </div>

          {#if gate.text}
            <div class="gate-shows"><Says text={gate.text} /></div>
          {/if}
          {#each gate.diffs ?? [] as d, i (i)}
            <div class="gate-diff mono">
              <p><span>{d.path}</span>{#if d.plus}<span class="idiff-add">+{d.plus}</span>{/if}{#if d.minus}<span class="idiff-del">−{d.minus}</span>{/if}</p>
              {#each inlineDiffPreview(d.hunks, Infinity).lines as ln, li (li)}
                <span class="idiff-line {ln.kind}"><span class="idiff-op">{ln.op}</span><span class="idiff-txt">{ln.text}</span></span>
              {/each}
            </div>
          {/each}
          {#if gate.command || (!gate.diffs?.length && (gate.path || (!gate.text && (gate.words || gate.title))))}
            <div class="gate-target mono">
              {#if gate.command}
                <pre>{gate.command}</pre>
              {:else if gate.path}
                <pre>{(gate.paths ?? [gate.path]).join("\n")}</pre>
              {:else}
                <pre>{gate.words || gate.title}</pre>
              {/if}
            </div>
          {/if}

          {#if gate.outside}
            <p class="gate-meta outside-note"><strong>This leaves the agent's own sandbox.</strong></p>
          {/if}
          {#if gate.dir}
            <p class="gate-meta">In <code class="mono">{gate.dir}</code></p>
          {/if}
          {#if gate.more}
            <p class="gate-meta">With <code class="mono">{gate.more}</code></p>
          {/if}
          {#if gate.why}
            <p class="gate-meta"><Linked text={gate.why} /></p>
          {/if}

          <div class="gate-actions">
            {#if rejectChoice}
              <button
                class="btn btn-reject"
                type="button"
                disabled={!canApprove || busy}
                onclick={() => handleAnswer(gate, { nonce: rejectChoice.nonce, choice: rejectChoice.id })}
              >
                {rejectChoice.name}
              </button>
            {/if}
            {#each allowChoices as allowChoice (allowChoice.id)}
              <button
                class="btn btn-primary btn-allow"
                type="button"
                disabled={!canApprove || busy}
                onclick={() => handleAnswer(gate, { nonce: allowChoice.nonce, choice: allowChoice.id })}
              >
                {allowChoice.name === "Allow" ? "Allow once" : allowChoice.name}
              </button>
            {/each}
          </div>
          {#if gate.hidden}
            <p class="gate-ro">A part of this can't be shown here: it may hold a secret, or is too long. Allow it on your computer.</p>
          {:else if !rejectChoice && !allowChoices.length}<p class="gate-ro">Answer this on your computer.</p>{/if}

          {#if !canApprove}
            <p class="gate-ro">Read-only device — change this device's access in Settings › Remote.</p>
          {/if}
          {#if notice?.text}
            <p class="gate-notice" class:is-err={notice.isError} role={notice.isError ? "alert" : "status"}>
              {notice.text}
            </p>
          {/if}
        </section>
      {/if}
    {/each}
    {#if onWay}
      <article class="request">
        <span class="sr">You</span>
        {#if onWay.text}<div class="msg-body"><Linked text={onWay.text} /></div>{/if}
        {#if onWay.pictures}<small>{onWay.pictures === 1 ? "1 picture" : `${onWay.pictures} pictures`}</small>{/if}
      </article>
    {/if}

    {#if isWorking && site}
      <div class="live-status site" role="status">
        <StatusDot status="asking" label="Asks you" />
        <span>A site wants to know that you are a person. Answer it in weft on the computer{canPrompt ? `, or stop ${activeAgentLabel} here` : ""}.</span>
      </div>
    {:else if isStarting}
      <div class="live-status" aria-live="polite">
        <StatusDot status="starting" label="Starting" />
        <span class="live-text">Starting {activeAgentLabel}…</span>
      </div>
    {:else if isWorking && !stepShown}
      <div class="live-status" aria-live="polite">
        <StatusDot status="working" label="Working" />
        {#if asked && turn(entries as unknown as Entry[], asked.id).length}
          <button class="live-all" type="button" aria-haspopup="dialog" title="Every step so far" onclick={() => (instead(), steps = { line: `turn ${asked.id}` })}>
            <span class="live-text sweep">{liveStep}</span>
            <i aria-hidden="true" class="codicon codicon-chevron-right"></i>
          </button>
        {:else}
          <span class="live-text sweep" title={liveStep}>{liveStep}</span>
        {/if}
      </div>
    {/if}

    {#if thread.changed || opened.length || made.length}
      <div class="ends">
        {#if thread.changed}
          <button type="button" aria-label="Changes in {thread.changed} {thread.changed === 1 ? 'file' : 'files'}, {thread.plus ?? 0} lines added, {thread.minus ?? 0} removed" onclick={() => ondiffs()}>
            <i aria-hidden="true" class="codicon codicon-diff"></i>
            <span>{thread.changed} {thread.changed === 1 ? "file" : "files"}</span>
            {#if thread.plus}<span class="mono idiff-add">+{thread.plus}</span>{/if}
            {#if thread.minus}<span class="mono idiff-del">−{thread.minus}</span>{/if}
          </button>
        {/if}
        {#if opened.length === 1}
          {@const r = opened[0]}
          <a href={r.url} target="_blank" rel="noopener noreferrer" aria-label="Pull request {r.name}, in your browser"><i aria-hidden="true" class="codicon codicon-git-pull-request-create"></i><span>Pull request {r.name}</span></a>
        {:else if opened.length}
          <button type="button" aria-haspopup="dialog" onclick={() => (instead(), endSheet = "requests")}><i aria-hidden="true" class="codicon codicon-git-pull-request-create"></i><span>Pull requests</span><span class="mono">{opened.length}</span></button>
        {/if}
        {#if made.length}
          <button type="button" aria-haspopup="dialog" onclick={() => (instead(), endSheet = made.length === 1 ? made[0].id : "artifacts")}><i aria-hidden="true" class="codicon codicon-book"></i>{#if made.length === 1}<span class="made">{made[0].title}</span>{:else}<span>Artifacts</span><span class="mono">{made.length}</span>{/if}</button>
        {/if}
      </div>
    {/if}

    <!-- What goes on behind the talk -->
    {#if work.length > 0}
      <section class="behind-line" aria-label="Background work">
        <button type="button" aria-haspopup="dialog" onclick={() => (instead(), workOpen = true)}>
          <span>{workGoing.length ? `${workGoing.length} running ${workGoing.length === 1 ? "task" : "tasks"}` : summary(work)}</span>
          <i aria-hidden="true" class="codicon codicon-chevron-right"></i>
        </button>
        {#if workAsks}<small>{workAsks} {workAsks === 1 ? "asks" : "ask"} you</small>{/if}
      </section>
    {/if}

    {#if thread.status === "signin"}
      <div class="sign-in" role="status">
        <StatusDot status="signin" label="Sign-in needed" />
        <span>{activeAgentLabel} needs you to sign in. Open this thread in weft on your computer to do it{queuedMessages.length ? "; what waits is sent after that" : ""}.</span>
      </div>
    {/if}
    {#if thread.status === "broken" && thread.problem}
      <div class="err-strip" role="alert">
        <i aria-hidden="true" class="codicon codicon-error"></i>
        <span><Linked text={thread.problem} /></span>
      </div>
    {/if}
  </main>

  {#if gates.length > 0 && !streamNearBottom && !askInView}
    <button
      class="gate-jump"
      type="button"
      onclick={() => scrollStreamToBottom(true)}
    >
      <StatusDot status={gates.some((g) => g.outside) ? "broken" : "asking"} label="Pending" />
      <span>Needs your answer</span>
      <i aria-hidden="true" class="codicon codicon-arrow-down"></i>
    </button>
  {:else if !streamNearBottom && !gates.length}
    <div class="to-end">
      <button type="button" aria-label="Go to the newest message" title="Go to the newest message" transition:fade={{ duration: 120 }} onclick={() => { scrollStreamToBottom(true); streamEl?.focus({ preventScroll: true }); }}>
        <i aria-hidden="true" class="codicon codicon-arrow-down"></i>
      </button>
    </div>
  {/if}

  {#if copyNotice}
    <div class="copy-toast" role="status">
      <i aria-hidden="true" class="codicon codicon-check"></i>
      <span>{copyNotice}</span>
    </div>
  {/if}

  {#if sendError}
    <div class="composer-err" role="alert">{sendError}</div>
  {/if}

  <p class="only-heard" role="status">{heard}</p>

  {#if !canPrompt && queuedMessages.length}
    <ul class="waits-too" aria-label="Messages that wait">
      {#each queuedMessages as q (q.id)}<li><small>{q.kept ? "Not sent" : "Waiting"}</small><Linked text={q.text || "(attachment)"} /></li>{/each}
    </ul>
  {/if}

  {#if gone && isComposerEmpty}
    <!-- Nothing can be sent here any more. Words that were written stay, to be copied. -->
  {:else if canPrompt}
    {#if attachError}
      <div class="attach-err" role="alert">
        <i aria-hidden="true" class="codicon codicon-warning"></i>
        <span>{attachError}</span>
      </div>
    {/if}

    {#if attachments.length > 0}
      <div class="attach-strip">
        {#if thread.supportsImages === false}
          <div class="attach-warn" role="status">
            <i aria-hidden="true" class="codicon codicon-warning"></i>
            <span>This agent may not accept images.</span>
          </div>
        {/if}
        <ul class="attach-list" aria-label="Attached photos">
          {#each attachments as item (item.id)}
            <li class="attach-item" title="{item.name} ({bytes(item.bytes)})">
              <img src={item.previewUrl} width="56" height="56" alt={item.name} />
              <button
                class="attach-rm"
                type="button"
                aria-label="Remove {item.name}"
                onclick={() => removeAttachment(item.id)}
              >
                <span class="rm-chip" aria-hidden="true">
                  <i class="codicon codicon-close"></i>
                </span>
              </button>
            </li>
          {/each}
        </ul>
        <p class="attach-note">Photos stay on Tailscale and are sent to the selected AI provider.</p>
      </div>
    {/if}

    {#if files.length > 0}
      <div class="file-strip" aria-label="Attached files">
        {#each files as f (f)}
          <span class="file-chip" title={f}>
            <i aria-hidden="true" class="codicon codicon-file-code"></i>
            <span class="file-chip-name mono">{baseName(f)}</span>
            <button
              class="file-chip-rm"
              type="button"
              aria-label="Remove {f}"
              onclick={() => removePickedFile(f)}
            >
              <i aria-hidden="true" class="codicon codicon-close"></i>
            </button>
          </span>
        {/each}
      </div>
    {/if}

    {#if optionError}
      <div class="attach-err option-err" role="alert">
        <i aria-hidden="true" class="codicon codicon-warning"></i>
        <span class="option-err-text">{optionError}</span>
        <button
          class="icon-btn option-err-rm"
          type="button"
          aria-label="Dismiss error"
          onclick={() => (optionError = "")}
        >
          <i aria-hidden="true" class="codicon codicon-close"></i>
        </button>
      </div>
    {/if}

    {#if queuedMessages.length > 0}
      {@const qn = queuedMessages.length}
      {@const waitsSignIn = thread.status === "signin"}
      {@const keptCount = queuedMessages.filter((q) => q.kept).length}
      {@const allKept = keptCount === qn}
      {@const queueStateText = (q: (typeof queuedMessages)[number]) =>
        q.kept
          ? "Not sent"
          : waitsSignIn
            ? "Sent once you sign in"
            : q.given
              ? "Read at the next step"
              : "Waiting"}
      <div class="queue" role="group" aria-label="Messages that wait">
        {#if qn > 1}
          {@const top = queuedMessages[qn - 1]}
          {@const pileText = waitsSignIn && !allKept
            ? `${qn - keptCount} sent once you sign in${keptCount ? `, ${keptCount} not sent` : ""}`
            : `${allKept ? qn : qn - keptCount} ${allKept ? "not sent" : "waiting"}${keptCount && !allKept ? `, ${keptCount} not sent` : ""}`}
          <div class="queued pile" class:three={qn > 2} class:line={queueExpanded}>
            <button
              class="what pile-btn"
              type="button"
              aria-expanded={queueExpanded}
              aria-label={allKept ? `${qn} messages not sent` : waitsSignIn ? pileText : `${qn} messages waiting`}
              title={queueExpanded ? "Show them as one" : "Show each"}
              onclick={() => (queueExpanded = !queueExpanded)}
            >
              {#if !queueExpanded}
                <span>{top.text || "(attachment)"}</span>
              {/if}
              <small>
                <span class="say">{pileText}</span>
                <i aria-hidden="true" class="codicon codicon-chevron-{queueExpanded ? 'down' : 'up'}"></i>
              </small>
            </button>
            {#if canPrompt && queueReady}
              <div class="queue-actions">
                <button
                  class="btn queue-btn"
                  type="button"
                  aria-label={isBusy && !allKept && !queueExpanded ? "Send all now" : "Send all queued messages"}
                  title={isBusy && !allKept ? "Stops the agent, and sends all" : "Sends all"}
                  disabled={!!thread.stopping || anyQueueBusy}
                  onclick={() => handleQueueAction(0, true)}
                >
                  <span>{queueBusy[0] ? "Sending…" : "Send all"}</span>
                  {#if isBusy && !allKept}<small>Stops the agent</small>{/if}
                </button>
              </div>
            {/if}
          </div>
        {:else if keptCount > 0}
          <div class="queue-note"><span>Not sent, as the agent stopped</span></div>
        {/if}
        {#if qn === 1 || queueExpanded}
          <div class="queue-rows">
          {#each queuedMessages as q (q.id)}
            {@const rowBusy = !!queueBusy[q.id] || !!queueBusy[0]}
            {#snippet words()}
              <i aria-hidden="true" class="codicon codicon-clock" class:off={q.kept}></i>
              <span class="what">
                <span>{q.text || "(attachment)"}</span>
                {#if !q.kept || qn > 1 || queueNote?.id === q.id}
                  <small aria-live="polite">{queueNote?.id === q.id ? queueNote.text : queueStateText(q)}</small>
                {/if}
              </span>
            {/snippet}
            {#if canPrompt}
              <div class="queued-row">
                <button
                  id="queued-{q.id}"
                  class="queued hold"
                  class:open={queueMenu === q.id}
                  type="button"
                  aria-haspopup="menu"
                  aria-expanded={queueMenu === q.id}
                  disabled={rowBusy}
                  use:hold={() => openQueueMenu(q.id)}
                  onclick={() => openQueueMenu(q.id)}
                >
                  {@render words()}
                  <i aria-hidden="true" class="codicon codicon-{rowBusy ? 'loading codicon-modifier-spin' : 'ellipsis'}"></i>
                </button>
                {#if queueReady && !(isBusy && !q.kept)}
                  <button class="btn queue-btn" type="button" disabled={!!thread.stopping || rowBusy} onclick={() => handleQueueAction(q.id, true)}>Send</button>
                {/if}
              </div>
            {:else}
              <div class="queued">{@render words()}</div>
            {/if}
          {/each}
          </div>
        {/if}
        {#if menuOf}
          {@const q = menuOf /* gone once the menu is closed: take what you need first */}
          <button class="plus-backdrop" type="button" tabindex="-1" aria-label="Close menu" onclick={() => closeQueueMenu(true)}></button>
          <div bind:this={queueMenuEl} use:roomAbove use:closes={() => closeQueueMenu(true)} class="plus-menu queue-menu" role="menu" tabindex="-1" aria-label="This message" onkeydown={queueMenuKey}>
            {#if queueReady && isBusy && !q.kept}
              <button class="plus-item" type="button" role="menuitem" disabled={!!thread.stopping} onclick={() => { const { id } = q; closeQueueMenu(); void handleQueueAction(id, true); }}>
                <i aria-hidden="true" class="codicon codicon-arrow-up"></i><span>Send immediately</span><span class="plus-hint">Stops the agent</span>
              </button>
            {/if}
            {#if !q.given && !q.from}
              <button class="plus-item" type="button" role="menuitem" disabled={q.marked} onclick={() => editQueued(q.id)}>
                <i aria-hidden="true" class="codicon codicon-edit"></i><span>Edit</span>{#if q.marked}<span class="plus-hint">On your computer</span>{/if}
              </button>
            {/if}
            {#if canCopy && q.text}
              <button class="plus-item" type="button" role="menuitem" onclick={() => copyQueued(q.id, q.text)}>
                <i aria-hidden="true" class="codicon codicon-copy"></i><span>Copy</span>
              </button>
            {/if}
            {#if !q.given}
              <button class="plus-item" type="button" role="menuitem" onclick={() => { const { id } = q; closeQueueMenu(); void handleQueueAction(id, false); }}>
                <i aria-hidden="true" class="codicon codicon-close"></i><span>Don't send</span>
              </button>
            {/if}
          </div>
        {/if}
      </div>
    {/if}

    <form class="composer" use:observeComposerHeight onsubmit={handleSend}>
      {#if slashSuggestion}
        <div class="slash-suggest" role="status">
          <button
            class="slash-suggest-btn"
            type="button"
            onclick={() => {
              slashHintDismissed = false;
              selectSlashCommand(slashSuggestion);
            }}
          >
            <i aria-hidden="true" class="codicon codicon-lightbulb"></i>
            <span>Did you mean <strong class="mono">/{slashSuggestion.name}</strong>?</span>
          </button>
          <button
            class="icon-btn slash-suggest-rm"
            type="button"
            aria-label="Dismiss suggestion"
            onclick={() => (slashHintDismissed = true)}
          >
            <i aria-hidden="true" class="codicon codicon-close"></i>
          </button>
        </div>
      {/if}
      <input
        bind:this={cameraInputEl}
        class="sr"
        type="file"
        tabindex="-1"
        accept="image/*"
        capture="environment"
        onchange={handleFilesPicked}
      />
      <input
        bind:this={fileInputEl}
        class="sr"
        type="file"
        tabindex="-1"
        accept="image/png,image/jpeg,image/webp,image/heic,image/heif,image/avif"
        multiple
        onchange={handleFilesPicked}
      />
      <input
        bind:this={uploadInputEl}
        class="sr"
        type="file"
        tabindex="-1"
        multiple
        onchange={handleExternalFilesPicked}
      />
      <div class="composer-box">
        {#if atOpen}
          <div
            bind:this={atMenuEl}
            use:closes={() => (atDismissed = true)}
            class="at-menu"
            role="listbox"
            aria-label="Project files"
          >
            {#if atError}
              <p class="at-state at-err" role="alert">{atError}</p>
            {:else if atLoading && !atResults.length}
              <p class="at-state">Loading files…</p>
            {:else if !atResults.length}
              <p class="at-state">No matching files.</p>
            {:else}
              {#each atResults as item, i (item.path)}
                {@const picked = files.includes(item.path)}
                <button
                  class="at-item"
                  class:active={i === atIndex}
                  class:picked
                  type="button"
                  role="option"
                  aria-selected={i === atIndex}
                  onmousedown={(e) => e.preventDefault()}
                  onclick={() => selectAtFile(item)}
                >
                  <i aria-hidden="true" class="codicon codicon-file-code at-icon"></i>
                  <span class="at-path mono" title={item.path}><bdi>{item.path}</bdi></span>
                  {#if item.risky}
                    <span class="pill warn">Sensitive</span>
                  {/if}
                  {#if picked}
                    <i aria-hidden="true" class="codicon codicon-check at-check"></i>
                  {/if}
                </button>
              {/each}
            {/if}
          </div>
        {/if}
        {#if slashOpen}
          <div
            bind:this={slashMenuEl}
            use:closes={() => (slashDismissed = true)}
            class="slash-menu"
            role="listbox"
            aria-label="Slash commands"
          >
            {#each filteredCommands as cmd, i (cmd.name)}
              <button
                class="slash-item"
                class:active={i === slashIndex}
                type="button"
                role="option"
                aria-selected={i === slashIndex}
                onmousedown={(e) => e.preventDefault()}
                onclick={() => selectSlashCommand(cmd)}
              >
                <span class="slash-top">
                  <span class="slash-name mono">/{cmd.name}</span>
                  {#if cmd.hint}
                    <span class="slash-hint mono">{cmd.hint}</span>
                  {/if}
                </span>
                {#if cmd.about}
                  <span class="slash-about">{cmd.about}</span>
                {/if}
              </button>
            {/each}
          </div>
        {/if}
        {#if showPlusMenu}
          {@const imagesFull = attachments.length >= MAX_IMAGES}
          {@const filesFull = files.length >= MAX_FILES && imagesFull}
          <button
            class="plus-backdrop"
            type="button"
            tabindex="-1"
            aria-label="Close add menu"
            onclick={() => closePlusMenu(true)}
          ></button>
          <div
            bind:this={plusMenuEl}
            use:closes={() => closePlusMenu(true)}
            class="plus-menu"
            role="menu"
            tabindex="-1"
            aria-label="Add to message"
            onkeydown={handlePlusMenuKey}
          >
            <button
              class="plus-item"
              type="button"
              role="menuitem"
              disabled={attachBusy || imagesFull}
              onclick={() => {
                closePlusMenu();
                cameraInputEl?.click();
              }}
            >
              <i aria-hidden="true" class="codicon codicon-device-camera"></i>
              <span>Camera</span>
              {#if imagesFull}<span class="plus-hint mono">Max {MAX_IMAGES}</span>{/if}
            </button>
            <button
              class="plus-item"
              type="button"
              role="menuitem"
              disabled={attachBusy || imagesFull}
              onclick={() => {
                closePlusMenu();
                fileInputEl?.click();
              }}
            >
              <i aria-hidden="true" class="codicon codicon-file-media"></i>
              <span>Photos</span>
              {#if imagesFull}<span class="plus-hint mono">Max {MAX_IMAGES}</span>{/if}
            </button>
            <button
              class="plus-item"
              type="button"
              role="menuitem"
              disabled={uploadBusy || filesFull}
              onclick={() => {
                closePlusMenu();
                uploadInputEl?.click();
              }}
            >
              <i aria-hidden="true" class="codicon codicon-cloud-upload"></i>
              <span>Files</span>
              {#if filesFull}<span class="plus-hint mono">Max {MAX_FILES}</span>{/if}
            </button>
            <button
              class="plus-item"
              type="button"
              role="menuitem"
              onclick={() => {
                closePlusMenu();
                openFilePicker();
              }}
            >
              <i aria-hidden="true" class="codicon codicon-file-code"></i>
              <span>Project file</span>
              <span class="plus-hint mono">@</span>
            </button>
            <button
              class="plus-item"
              type="button"
              role="menuitem"
              onclick={openSlashPickerFromMenu}
            >
              <i aria-hidden="true" class="codicon codicon-symbol-event"></i>
              <span>Commands</span>
              <span class="plus-hint mono">/</span>
            </button>
            <div class="plus-sep" role="separator"></div>
            {#if onopenProjects}
              <button
                class="plus-item"
                type="button"
                role="menuitem"
                onclick={() => {
                  closePlusMenu();
                  onopenProjects();
                }}
              >
                <i aria-hidden="true" class="codicon codicon-folder"></i>
                <span>Project</span>
              </button>
            {/if}
            <button
              class="plus-item"
              type="button"
              role="menuitem"
              onclick={() => {
                closePlusMenu();
                ondiffs();
              }}
            >
              <i aria-hidden="true" class="codicon codicon-diff"></i>
              <span>Changes and screenshot</span>
            </button>
          </div>
        {/if}
        <textarea
          bind:this={composerEl}
          class="composer-input"
          rows="1"
          placeholder={thread.status === "asking" ? "Answer above, or queue a message" : isWorking ? "Queue a message" : narrow.current ? "Ask for a change" : "Ask for a change. @ adds context, / shows commands"}
          aria-label="Message"
          value={draft}
          oninput={handleDraftInput}
          onclick={syncDraftCaret}
          onkeyup={syncDraftCaret}
          onkeydown={handleComposerKey}
          readonly={sending}
        ></textarea>
        <div class="composer-actions">
          <div class="composer-left">
            <button
              bind:this={plusBtnEl}
              class="icon-btn attach-btn"
              class:open={showPlusMenu}
              type="button"
              aria-label="Add to message"
              aria-haspopup="menu"
              aria-expanded={showPlusMenu}
              title="Add"
              disabled={sending || attachBusy || uploadBusy}
              onclick={togglePlusMenu}
            >
              <i aria-hidden="true" class="codicon codicon-{attachBusy || uploadBusy ? 'loading codicon-modifier-spin' : showPlusMenu ? 'close' : 'add'}"></i>
            </button>
            {#if contextFullPct !== null}
              <button
                class="icon-btn ctx-ring-btn"
                class:warn={contextFullPct >= 80 && contextFullPct < 95}
                class:over={contextFullPct >= 95}
                type="button"
                aria-label="Context {contextFullPct}% full{contextFullPct >= 95 ? ' (critical)' : contextFullPct >= 80 ? ' (warning)' : ''}"
                title="Context {contextFullPct}% full"
                onclick={() => {
                  closeComposerPopovers();
                  usageOpenReq++;
                }}
              >
                <svg viewBox="0 0 16 16" width="18" height="18" aria-hidden="true">
                  <circle cx="8" cy="8" r="6" />
                  <circle class="in" cx="8" cy="8" r="6" pathLength="100" stroke-dasharray="{contextFullPct} 100" />
                </svg>
              </button>
            {/if}
            {#if showModelMenu || showGuardMenu}
              <button
                class="plus-backdrop"
                type="button"
                tabindex="-1"
                aria-label="Close menu"
                onclick={() => {
                  if (showModelMenu) closeModelMenu(true);
                  if (showGuardMenu) closeGuardMenu(true);
                }}
              ></button>
            {/if}

            <div class="set-models">
              <button
                bind:this={modelBtnEl}
                class="set-opt"
                class:warn={modelUnpicked}
                type="button"
                aria-label={effortChipLabel ? `Model and effort: ${modelChipLabel}, ${effortChipLabel}` : `Model: ${modelChipLabel}`}
                aria-haspopup="menu"
                aria-expanded={showModelMenu}
                disabled={optionBusy}
                onclick={toggleModelMenu}
              >
                <span class="set-opt-label">{modelChipLabel}</span>
                {#if effortChipLabel}
                  <span class="set-opt-eff">{effortChipLabel.replace(/ effort$/i, "")}</span>
                {/if}
                <i aria-hidden="true" class="codicon codicon-chevron-down"></i>
              </button>

              {#if showModelMenu}
                <div
                  bind:this={modelMenuEl}
                  use:closes={() => closeModelMenu(true)}
                  class="pop-menu model-pop"
                  role="menu"
                  tabindex="-1"
                  aria-label={modelOption?.name || "Model"}
                  onkeydown={(e) => handlePopMenuKey(e, modelMenuEl, closeModelMenu)}
                >
                  {#if modelOption}
                    <p class="pop-hdr">{modelOption.name}</p>
                    {#each modelOption.values as v (v.value)}
                      {@const active = !modelUnpicked && v.value === modelOption.value}
                      <button
                        class="pop-item"
                        class:checked={active}
                        type="button"
                        role="menuitemradio"
                        aria-checked={active}
                        disabled={optionBusy}
                        onclick={() => {
                          closeModelMenu(true);
                          void pickOptionValue(modelOption.id, v.value);
                        }}
                      >
                        <span class="pop-text">
                          <span class="pop-name">{cleanOptName(v.name)}</span>
                          {#if v.about}<span class="pop-about">{v.about}</span>{/if}
                        </span>
                        <i aria-hidden="true" class="codicon codicon-check pop-check" class:off={!active}></i>
                      </button>
                    {/each}
                  {/if}

                  {#if effortOption && effortOption.values.length > 0}
                    <p class="pop-hdr pop-hdr-sep">{effortOption.name}</p>
                    {#each effortOption.values as ev (ev.value)}
                      {@const active = ev.value === effortOption.value}
                      <button
                        class="pop-item"
                        class:checked={active}
                        type="button"
                        role="menuitemradio"
                        aria-checked={active}
                        disabled={optionBusy}
                        onclick={() => {
                          closeModelMenu(true);
                          void pickOptionValue(effortOption.id, ev.value);
                        }}
                      >
                        <span class="pop-text">
                          <span class="pop-name">{cleanOptName(ev.name)}</span>
                          {#if ev.about}<span class="pop-about">{ev.about}</span>{/if}
                        </span>
                        <i aria-hidden="true" class="codicon codicon-check pop-check" class:off={!active}></i>
                      </button>
                    {/each}
                  {/if}

                  {#if !modelOption && !effortOption}
                    {#if thread.status === "starting"}
                      <p class="pop-empty">Loading models…</p>
                    {:else if thread.met}
                      <p class="pop-empty">No model options reported by {activeAgentLabel}.</p>
                    {:else}
                      <p class="pop-empty">{activeAgentLabel} hasn't started for this thread yet. Models load after your first reply here.</p>
                      <button
                        class="pop-item"
                        type="button"
                        role="menuitem"
                        disabled={loadModelsBusy || optionBusy}
                        onclick={() => void loadModelsForThread()}
                      >
                        <i aria-hidden="true" class="codicon codicon-{loadModelsBusy ? 'loading codicon-modifier-spin' : 'sync'} pop-lead"></i>
                        <span class="pop-text">
                          <span class="pop-name">{loadModelsBusy ? "Loading models…" : "Load models"}</span>
                        </span>
                      </button>
                    {/if}
                  {/if}

                  <button
                    class="pop-item pop-last"
                    type="button"
                    role="menuitem"
                    onclick={() => {
                      showModelMenu = false;
                      showAgentSheet = true;
                    }}
                  >
                    <i aria-hidden="true" class="codicon codicon-hubot pop-lead"></i>
                    <span class="pop-text">
                      <span class="pop-name">Switch agent (new thread)…</span>
                    </span>
                  </button>
                </div>
              {/if}
            </div>
          </div>
          <div class="composer-right">
            {@render guardControl()}
            {#if isBusy && isComposerEmpty}
              <button
                class="btn composer-stop-btn"
                type="button"
                onclick={handleStop}
                disabled={stopping || thread.stopping || !canApprove}
                aria-label="Stop"
                title={thread.stopping ? "Stopping" : "Stop"}
              >
                <i aria-hidden="true" class="codicon codicon-{stopping || thread.stopping ? 'loading codicon-modifier-spin' : 'debug-stop'}"></i>
              </button>
            {:else}
              <button
                class="btn btn-primary send-btn"
                type="submit"
                aria-label={isBusy ? "Queue message" : "Send message"}
                disabled={!canSend}
              >
                <i aria-hidden="true" class="codicon codicon-{sending ? 'loading codicon-modifier-spin' : 'arrow-up'}"></i>
              </button>
            {/if}
          </div>
        </div>
      </div>
    </form>
  {:else}
    {#if optionError}
      <div class="attach-err option-err" role="alert">
        <i aria-hidden="true" class="codicon codicon-warning"></i>
        <span class="option-err-text">{optionError}</span>
        <button
          class="icon-btn option-err-rm"
          type="button"
          aria-label="Dismiss error"
          onclick={() => (optionError = "")}
        >
          <i aria-hidden="true" class="codicon codicon-close"></i>
        </button>
      </div>
    {/if}
    <footer class="scope-footer" class:with-guard={canApprove}>
      {#if showGuardMenu && canApprove}
        <button
          class="plus-backdrop"
          type="button"
          tabindex="-1"
          aria-label="Close menu"
          onclick={() => closeGuardMenu(true)}
        ></button>
      {/if}
      <span class="scope-meta">
        <i aria-hidden="true" class="codicon codicon-{scope === 'approve' ? 'shield' : 'eye'}"></i>
        <span>{scope === "approve" ? "Approve only" : "Read-only"}</span>
      </span>
      {#if canApprove}
        <div class="scope-actions">
          {#if isBusy}
            <button
              class="btn composer-stop-btn"
              type="button"
              onclick={handleStop}
              disabled={stopping || thread.stopping}
              aria-label="Stop"
              title={thread.stopping ? "Stopping" : "Stop"}
            >
              <i aria-hidden="true" class="codicon codicon-{stopping || thread.stopping ? 'loading codicon-modifier-spin' : 'debug-stop'}"></i>
            </button>
          {/if}
          {@render guardControl()}
        </div>
      {/if}
    </footer>
  {/if}
</div>

{#snippet oneStep(entry: RemoteEntry)}
  {#if entry.type === "thought"}
    <div class="on-thread tool-card">
      <button class="tool-head" type="button" aria-haspopup="dialog" disabled={!entry.text} onclick={() => openFrom(entry)}>
        <i aria-hidden="true" class="codicon codicon-lightbulb"></i>
        <span class="tool-title">Thinking</span>
        {#if entry.text}<i aria-hidden="true" class="codicon codicon-chevron-right chev"></i>{/if}
      </button>
    </div>
  {:else if entry.tool?.elicitation}
    {#if !entry.tool.choices?.length}<div class="on-thread tool-card"><ElicitationForm inside elicitation={entry.tool.elicitation} by={activeAgentLabel} pending={false} onanswer={() => {}} /></div>{/if}
  {:else if gives(entry)}
    <div class="on-thread">{@render given(entry)}</div>
  {:else if entry.tool}
    {@const t = entry.tool}
    {@const it = step(t as unknown as Tool)}
    {@const goes = !!entry.sub || !!t.back}
    {@const busy = t.back ? t.back === "running" : t.status === "in_progress" || t.status === "pending"}
    <div class="on-thread tool-card">
      <button class="tool-head" type="button" aria-haspopup="dialog" onclick={() => openFrom(entry)}>
        <i aria-hidden="true" class="codicon codicon-{toolIcon(t as unknown as Tool)}"></i>
        <span class="tool-title" class:sweep={busy && isWorking && !goes}>{it.did} <span class="tool-what" class:goes class:mono={it.code}>{it.what.split("\n")[0]}</span></span>
        {#if t.back === "failed" || t.back === "stopped"}
          <span class="tool-bad">{t.back === "failed" ? "Failed" : "Stopped"}</span>
        {:else if t.status === "failed" || t.status === "rejected" || t.status === "stopped"}
          <span class="tool-bad">{{ failed: "Failed", rejected: "Rejected", stopped: "Stopped" }[t.status]}</span>
        {:else if busy && (isWorking || goes)}
          <StatusDot status="working" label="Running" />
        {/if}
        <i aria-hidden="true" class="codicon codicon-chevron-right chev"></i>
      </button>
      {#if !gates.some((g) => g.entryId === entry.id && g.diffs?.length)}{@render diffsOf(t)}{/if}
    </div>
  {/if}
{/snippet}

{#snippet diffsOf(t: NonNullable<RemoteEntry["tool"]>)}
  {#if t.diffs?.length}
    <div class="inline-diffs">
      {#each t.diffs as d (d.path)}
        {@const plus = d.plus ?? d.added ?? 0}
        {@const minus = d.minus ?? d.removed ?? 0}
        {@const preview = inlineDiffPreview(d.hunks)}
        <button
          class="idiff-card"
          type="button"
          aria-label={inlineDiffLabel(d.path, plus, minus, d.redacted, d.truncated)}
          title="Open diff for {d.path}"
          onclick={() => { const { path } = d; steps = null; ondiffs(path); }}
        >
          <span class="idiff-head">
            <i aria-hidden="true" class="codicon codicon-diff"></i>
            <span class="idiff-path mono"><bdi>{d.path}</bdi></span>
            {#if d.redacted}
              <span class="pill warn">Redacted</span>
            {/if}
            <span class="idiff-counts mono">
              {#if plus > 0}<span class="idiff-add">+{plus}</span>{/if}
              {#if minus > 0}<span class="idiff-del">−{minus}</span>{/if}
            </span>
            <i aria-hidden="true" class="codicon codicon-chevron-right idiff-chev"></i>
          </span>
          {#if preview.lines.length > 0}
            <span class="idiff-lines mono" aria-hidden="true">
              {#each preview.lines as ln, li (li)}
                {#if ln.kind === "hunk"}
                  <span class="idiff-line hunk">{ln.text}</span>
                {:else}
                  <span class="idiff-line {ln.kind}">
                    <span class="idiff-op">{ln.op}</span>
                    <span class="idiff-txt">{ln.text}</span>
                  </span>
                {/if}
              {/each}
              {#if d.truncated}
                <span class="idiff-more">Tap to open full diff</span>
              {:else if preview.hidden > 0}
                <span class="idiff-more">+{preview.hidden} more lines — tap to open diff</span>
              {/if}
            </span>
          {/if}
        </button>
      {/each}
    </div>
  {/if}
{/snippet}

{#snippet given(entry: RemoteEntry)}
  <Given tool={entry.tool as unknown as Tool} at={(i) => getThreadFileUrl(thread.id, entry.id, i)} act={acts[0]} onview={look} onopen={openGiven} />
{/snippet}

{#snippet moreOf(entry: RemoteEntry)}
  {@const t = entry.tool!}
  {#if gives(entry)}{@render given(entry)}{:else}
  {@const place = t.diffs?.length ? "" : t.path ?? t.files?.[0]?.path ?? ""}
  {#if place && isPreviewableDocPath(place)}
    <button class="tool-path mono tool-path-img" type="button" title={docPathActionTitle(place)} onclick={() => void handleFileChipClick(place)}>
      <i aria-hidden="true" class="codicon codicon-{docPathIcon(place)}"></i>
      <span>{place}</span>
    </button>
  {:else if place}
    <div class="tool-path mono">{place}</div>
  {/if}
  {@render diffsOf(t)}
  {#if t.pictures}
    {#if allowScreenshots}{@render stepImages(entry, t.pictures)}{:else}<p class="tool-why">{t.pictures === 1 ? "The picture shows" : "The pictures show"} on your computer. To see {t.pictures === 1 ? "it" : "them"} here, turn on Allow screenshots there, in Settings, Remote.</p>{/if}
  {/if}
  {/if}
{/snippet}

{#snippet entryImages(entry: RemoteEntry)}
  {@render images(entry, entry.imageCount ?? 0, false)}
{/snippet}

{#snippet stepImages(entry: RemoteEntry, count: number)}
  {@render images(entry, count, true)}
{/snippet}

{#snippet images(entry: RemoteEntry, count: number, ofStep: boolean)}
  {@const idxs = Array.from({ length: count }, (_, i) => i)}
  <div class="msg-thumbs" aria-label="{count} {count === 1 ? 'image' : 'images'}">
    {#each idxs as idx (idx)}
      {@const imgKey = `${thread.id}:${entry.id}:${idx}`}
      {@const imgName = ofStep ? "What the agent saw" : entry.imageNames?.[idx] || `photo-${idx + 1}`}
      {@const imgUrl = getThreadImageUrl(thread.id, entry.id, idx, ofStep)}
      {#if failedImages[imgKey]}
        <span class="img-pill" title={imgName}>
          <i aria-hidden="true" class="codicon codicon-file-media"></i>
          <span>{imgName}</span>
        </span>
      {:else}
        <button
          class="thumb-btn"
          type="button"
          aria-label="Open image {imgName}"
          title={imgName}
          onclick={(e) => view(imgUrl, imgName, "image/", imgName, e.currentTarget)}
        >
          <img
            src={imgUrl}
            alt={imgName}
            loading="lazy"
            onerror={() => {
              failedImages = { ...failedImages, [imgKey]: true };
            }}
          />
        </button>
      {/if}
    {/each}
  </div>
{/snippet}

{#if viewing}
  <MobileSheet label={viewing.name} side bare at={viewing.url} onclose={() => (viewing = null)}>
    {#snippet headerActions()}{#each acts as a (a.label)}<button class="icon-btn" type="button" aria-label={a.label} title={a.label} onclick={() => a.run(viewing!)}><i aria-hidden="true" class="codicon codicon-{a.icon}"></i></button>{/each}{/snippet}
    <Look view={viewing} why={whyNot} />
  </MobileSheet>
{/if}

{#snippet guardControl()}
  <div class="set-guard">
    <button
      bind:this={guardBtnEl}
      class="set-opt set-guard-btn"
      class:warn={currentAccess === "full"}
      type="button"
      aria-label="When you are asked first: {currentAccess === 'ask' ? 'Ask always' : currentAccess === 'full' ? 'Full access' : 'Ask for risky'}"
      title="When you are asked first"
      aria-haspopup="menu"
      aria-expanded={showGuardMenu}
      disabled={optionBusy}
      onclick={toggleGuardMenu}
    >
      <i aria-hidden="true" class="codicon codicon-{guardIcon}"></i>
    </button>

    {#if showGuardMenu}
      <div
        bind:this={guardMenuEl}
        use:closes={() => closeGuardMenu(true)}
        class="pop-menu guard-pop"
        role="menu"
        tabindex="-1"
        aria-label="When you are asked first"
        onkeydown={(e) => handlePopMenuKey(e, guardMenuEl, closeGuardMenu)}
      >
        <p class="pop-hdr">In weft</p>
        {#each ACCESS_WAYS as w (w.id)}
          {@const active = w.id === currentAccess}
          <button
            class="pop-item"
            class:checked={active}
            class:warn-item={w.id === "full" && active}
            type="button"
            role="menuitemradio"
            aria-checked={active}
            disabled={w.disabled || optionBusy}
            onclick={() => {
              if (w.disabled) return;
              closeGuardMenu(true);
              void pickAccessMode(w.id as "ask" | "risky");
            }}
          >
            <i aria-hidden="true" class="codicon codicon-{w.icon} pop-lead"></i>
            <span class="pop-text">
              <span class="pop-name">{w.name}</span>
              <span class="pop-about">{w.about}</span>
            </span>
            <i aria-hidden="true" class="codicon codicon-check pop-check" class:off={!active}></i>
          </button>
        {/each}

        {#if modeOption && modeOption.values.length > 0}
          <p class="pop-hdr pop-hdr-sep" class:warn={currentAccess === "full"}>
            {currentAccess === "full"
              ? `${activeAgentLabel} itself. weft says yes for you now`
              : `${activeAgentLabel} itself, for its own files and commands`}
          </p>
          {#each modeOption.values as mv (mv.value)}
            {@const active = mv.value === modeOption.value}
            <button
              class="pop-item"
              class:checked={active}
              type="button"
              role="menuitemradio"
              aria-checked={active}
              disabled={optionBusy || mv.locked}
              onclick={() => {
                closeGuardMenu(true);
                void pickOptionValue(modeOption.id, mv.value);
              }}
            >
              <span class="pop-text">
                <span class="pop-name">{cleanOptName(mv.name)}</span>
                {#if mv.locked}<span class="pop-about">Desktop only — enable in weft on your computer.</span>{:else if mv.about}<span class="pop-about">{mv.about}</span>{/if}
              </span>
              <i aria-hidden="true" class="codicon codicon-check pop-check" class:off={!active}></i>
            </button>
          {/each}
        {/if}

        {#if onlockRequest}
          <button
            class="pop-item pop-last"
            type="button"
            role="menuitem"
            onclick={() => {
              showGuardMenu = false;
              onlockRequest();
            }}
          >
            <i aria-hidden="true" class="codicon codicon-lock pop-lead"></i>
            <span class="pop-text">
              <span class="pop-name">Lock remote access</span>
            </span>
          </button>
        {/if}
      </div>
    {/if}
  </div>
{/snippet}

{#if showFilePicker}
  <MobileSheet label="Project files" onclose={closeFilePicker}>
    <div class="file-picker">
      <input
        class="text-input"
        data-first
        type="search"
        placeholder="@ Filter project files…"
        aria-label="Filter project files"
        value={fileQuery}
        oninput={handleFileSearchInput}
      />
      {#if fileError}
        <p class="file-err" role="alert">{fileError}</p>
      {/if}
      {#if fileLoading && !fileResults.length}
        <p class="file-empty">Loading files…</p>
      {:else if !fileResults.length}
        <p class="file-empty">No matching files.</p>
      {:else}
        {@const filesFull = files.length >= MAX_FILES}
        <ul class="file-list">
          {#each fileResults as item (item.path)}
            {@const picked = files.includes(item.path)}
            {@const lockedOut = !picked && filesFull}
            <li>
              <button
                class="file-row"
                class:picked
                class:dimmed={lockedOut}
                type="button"
                aria-disabled={lockedOut || undefined}
                onclick={() => togglePickedFile(item.path)}
              >
                <i aria-hidden="true" class="codicon codicon-{picked ? 'check' : 'file-code'}"></i>
                <span class="file-row-path mono" title={item.path}><bdi>{item.path}</bdi></span>
                {#if item.risky}
                  <span class="pill warn">Sensitive</span>
                {/if}
              </button>
            </li>
          {/each}
        </ul>
      {/if}
      <div class="file-foot">
        <span class="file-count">{files.length}/{MAX_FILES} selected</span>
        <button class="btn btn-primary" type="button" onclick={closeFilePicker}>Done</button>
      </div>
    </div>
  </MobileSheet>
{/if}

{#if workOpen && workAll.length}
  <WorkSheet
    list={workAll}
    canStop={canApprove}
    stopping={stoppingChild}
    canOpen={(w) => !w.thread || !!onopenThread}
    onopen={openWork}
    onstop={(w) => handleStopChild(w.key, w.entry?.sub?.id)}
    onclose={() => (workOpen = false)}
  />
{/if}

{#if steps && (stepList || stepOne)}
  <StepSheet
    label={stepFold ? foldWords(stepFold.fold) : stepTurn?.ended ? endWords(stepTurn as unknown as Entry) : "Work so far"}
    list={stepList as unknown as RemoteEntry[] | undefined}
    one={stepOne}
    working={isWorking}
    icon={toolIcon}
    far={(e) => stepsOf(e as unknown as Entry, every as unknown as Entry[])}
    onpick={(e) => { if (e) openStep(e, steps?.line); else steps = { line: steps?.line }; }}
    from={behindOne && stepOne ? () => (steps = null) : undefined}
    onclose={() => { steps = null; if (behindOne && stepOne) { behindId = null; workOpen = false; } }}
    more={moreOf}
  />
{/if}

{#if behindOne}
  {#key behindOne.id}
    <BehindSheet
      thread={thread.id}
      entry={behindOne}
      told={() => { const was = told; told = false; return was; }}
      steps={behindOne.sub ? every.filter((e) => e.of === behindOne.sub!.id) : []}
      by={activeAgentLabel}
      canStop={canApprove}
      stopping={!!stoppingChild[`entry ${behindOne.id}`]}
      onstop={() => handleStopChild(`entry ${behindOne.id}`, behindOne.sub?.id)}
      onback={workOpen || steps ? () => (behindId = null) : undefined}
      onclose={() => { behindId = null; workOpen = false; steps = null; }}
      onopen={(e) => (behindId = e.id)}
      {oneStep}
    />
  {/key}
{/if}

{#if docSheet}
  <MobileSheet label={docSheet.name} side onclose={closeDocSheet}>
    {#if docSheet.kind === "md"}
      {@const dlUrl = getDocUrl(docSheet.apiPath, { threadId: docSheet.threadId, download: true })}
      {@const showDiffBtn = hasThreadDiff(docSheet.path)}
      <div class="doc-sheet">
        <div class="doc-sub">
          <i aria-hidden="true" class="codicon codicon-book"></i>
          <span>Markdown</span>
          {#if docSheet.size !== undefined}
            <span class="doc-size mono">{bytes(docSheet.size)}</span>
          {/if}
          {#if docSheet.redacted}
            <span class="pill warn">Redacted</span>
          {/if}
        </div>
        {#if !docSheet.tooLarge || showDiffBtn}
          <div class="doc-actions">
            {#if !docSheet.tooLarge}
              <button
                class="btn doc-act-btn"
                type="button"
                disabled={!docSheet.text}
                onclick={() => void copyDocText()}
              >
                <i aria-hidden="true" class="codicon codicon-{docCopied ? 'check' : 'copy'}"></i>
                <span>{docCopied ? "Copied" : "Copy"}</span>
              </button>
              <a class="btn doc-act-btn" href={dlUrl} download={docSheet.name}>
                <i aria-hidden="true" class="codicon codicon-cloud-download"></i>
                <span>Download</span>
              </a>
            {/if}
            {#if showDiffBtn}
              <button
                class="btn doc-act-btn"
                type="button"
                onclick={() => {
                  const p = docSheet?.path ?? "";
                  closeDocSheet();
                  if (p) ondiffs(p);
                }}
              >
                <i aria-hidden="true" class="codicon codicon-diff"></i>
                <span>Diff</span>
              </button>
            {/if}
          </div>
        {/if}
        {#if docSheet.loading}
          <p class="doc-note">Loading document…</p>
        {:else if docSheet.tooLarge}
          <p class="doc-note">This file is too large to preview inline — download it to open on your device.</p>
          <div class="doc-actions stack">
            <a class="btn btn-primary doc-act-btn" href={docSheet.downloadUrl || dlUrl} download={docSheet.name}>
              <i aria-hidden="true" class="codicon codicon-cloud-download"></i>
              <span>Download</span>
            </a>
          </div>
        {:else if docSheet.error}
          <p class="doc-err" role="alert">{docSheet.error}</p>
        {:else if docSheet.text !== undefined}
          <div class="doc-md-body">
            <Says text={docSheet.text} />
          </div>
        {/if}
        <div class="doc-foot">
          <button
            class="doc-copy-path"
            type="button"
            onclick={() => {
              const p = docSheet?.path ?? "";
              if (p) void copyPathWithNotice(p);
            }}
          >
            <i aria-hidden="true" class="codicon codicon-copy"></i>
            <span>Copy path</span>
          </button>
        </div>
      </div>
    {:else if docSheet.kind === "pdf"}
      {@const viewUrl = getDocUrl(docSheet.apiPath, { threadId: docSheet.threadId })}
      {@const dlUrl = docSheet.downloadUrl || getDocUrl(docSheet.apiPath, { threadId: docSheet.threadId, download: true })}
      <div class="doc-sheet">
        <div class="doc-hero">
          <i aria-hidden="true" class="codicon codicon-file-pdf doc-hero-ico"></i>
          <div class="doc-hero-meta">
            <span class="doc-hero-name mono" title={docSheet.name}>{docSheet.name}</span>
            {#if docSheet.size !== undefined}
              <span class="doc-size mono">{bytes(docSheet.size)}</span>
            {/if}
            <span class="doc-note">
              {docSheet.tooLarge
                ? "This PDF is larger than 10 MB — download it to open on your device."
                : "Opens in your device's PDF viewer."}
            </span>
          </div>
        </div>
        <div class="doc-actions stack">
          {#if docSheet.tooLarge}
            <a class="btn btn-primary doc-act-btn" href={dlUrl} download={docSheet.name}>
              <i aria-hidden="true" class="codicon codicon-cloud-download"></i>
              <span>Download</span>
            </a>
          {:else if docSheet.probing}
            <button class="btn btn-primary doc-act-btn" type="button" disabled>
              <i aria-hidden="true" class="codicon codicon-loading codicon-modifier-spin"></i>
              <span>Checking…</span>
            </button>
            <a class="btn doc-act-btn" href={dlUrl} download={docSheet.name}>
              <i aria-hidden="true" class="codicon codicon-cloud-download"></i>
              <span>Download</span>
            </a>
          {:else}
            <a
              class="btn btn-primary doc-act-btn"
              href={viewUrl}
              target="_blank"
              rel="noopener noreferrer"
            >
              <i aria-hidden="true" class="codicon codicon-link-external"></i>
              <span>Open PDF</span>
            </a>
            <a class="btn doc-act-btn" href={dlUrl} download={docSheet.name}>
              <i aria-hidden="true" class="codicon codicon-cloud-download"></i>
              <span>Download</span>
            </a>
          {/if}
        </div>
        <div class="doc-foot">
          <button
            class="doc-copy-path"
            type="button"
            onclick={() => {
              const p = docSheet?.path ?? "";
              if (p) void copyPathWithNotice(p);
            }}
          >
            <i aria-hidden="true" class="codicon codicon-copy"></i>
            <span>Copy path</span>
          </button>
        </div>
      </div>
    {:else if docSheet.kind === "file"}
      {@const dlUrl = docSheet.downloadUrl || getDocUrl(docSheet.apiPath, { threadId: docSheet.threadId, download: true })}
      {@const showDiffBtn = hasThreadDiff(docSheet.path)}
      <div class="doc-sheet">
        <div class="doc-hero">
          <i aria-hidden="true" class="codicon codicon-file doc-hero-ico"></i>
          <div class="doc-hero-meta">
            <span class="doc-hero-name mono" title={docSheet.name}>{docSheet.name}</span>
            <span class="doc-note">Download this file to open it on your device.</span>
          </div>
        </div>
        <div class="doc-actions stack">
          <a class="btn btn-primary doc-act-btn" href={dlUrl} download={docSheet.name}>
            <i aria-hidden="true" class="codicon codicon-cloud-download"></i>
            <span>Download</span>
          </a>
          {#if showDiffBtn}
            <button
              class="btn doc-act-btn"
              type="button"
              onclick={() => {
                const p = docSheet?.path ?? "";
                closeDocSheet();
                if (p) ondiffs(p);
              }}
            >
              <i aria-hidden="true" class="codicon codicon-diff"></i>
              <span>Diff</span>
            </button>
          {/if}
        </div>
        <div class="doc-foot">
          <button
            class="doc-copy-path"
            type="button"
            onclick={() => {
              const p = docSheet?.path ?? "";
              if (p) void copyPathWithNotice(p);
            }}
          >
            <i aria-hidden="true" class="codicon codicon-copy"></i>
            <span>Copy path</span>
          </button>
        </div>
      </div>
    {:else}
      {@const dlUrl = getDocUrl(docSheet.apiPath, { threadId: docSheet.threadId, download: true })}
      <div class="doc-sheet">
        <div class="doc-hero">
          <i aria-hidden="true" class="codicon codicon-file doc-hero-ico"></i>
          <div class="doc-hero-meta">
            <span class="doc-hero-name mono" title={docSheet.name}>{docSheet.name}</span>
            <span class="doc-note">Word documents open in Files or Quick Look on your device.</span>
          </div>
        </div>
        <div class="doc-actions stack">
          <a class="btn btn-primary doc-act-btn" href={dlUrl} download={docSheet.name}>
            <i aria-hidden="true" class="codicon codicon-cloud-download"></i>
            <span>Download / Open</span>
          </a>
        </div>
        <div class="doc-foot">
          <button
            class="doc-copy-path"
            type="button"
            onclick={() => {
              const p = docSheet?.path ?? "";
              if (p) void copyPathWithNotice(p);
            }}
          >
            <i aria-hidden="true" class="codicon codicon-copy"></i>
            <span>Copy path</span>
          </button>
        </div>
      </div>
    {/if}
  </MobileSheet>
{/if}

{#if showAgentSheet}
  <MobileSheet label="Agent" onclose={() => (showAgentSheet = false)}>
    <div class="meta-sheet">
      <p class="meta-note">
        weft keeps this thread on <strong>{activeAgentLabel}</strong>. Selecting another agent starts a new thread.
      </p>
      {#if !agents.length}
        <p class="file-empty">No other agents are configured on your computer.</p>
      {:else}
        <ul class="agent-list">
          {#each agents as ag (ag.id)}
            {@const current = isCurrentAgent(ag)}
            <li>
              <button
                class="agent-row"
                class:current
                type="button"
                onclick={() => {
                  showAgentSheet = false;
                  if (!current && onnewThreadWithAgent) {
                    onnewThreadWithAgent(ag.id);
                  }
                }}
              >
                <i aria-hidden="true" class="codicon codicon-hubot"></i>
                <span class="agent-row-name">
                  {ag.name}{#if ag.isDefault}&nbsp;<span class="agent-default">(default)</span>{/if}
                </span>
                {#if current}
                  <i aria-hidden="true" class="codicon codicon-check agent-check"></i>
                {:else if onnewThreadWithAgent}
                  <span class="agent-new-hint">New thread</span>
                {/if}
              </button>
            </li>
          {/each}
        </ul>
      {/if}
      <div class="meta-actions">
        <button class="btn" type="button" onclick={() => (showAgentSheet = false)}>Close</button>
      </div>
    </div>
  </MobileSheet>
{/if}

{#if endSheet}
  {@const one = made.find((x) => x.id === endSheet)}
  <MobileSheet label={one?.title ?? (endSheet === "requests" ? "Pull requests" : endSheet.startsWith("sources ") ? "Sources" : "Artifacts")} side at={endSheet} onclose={() => (endSheet = "")} onback={one && made.length > 1 ? () => (endSheet = "artifacts") : undefined}>
    {#if one}
      <div class="agent-msg"><Says text={one.body.replace(/^\s*#{1,3}\s.*(?:\n|$)/, "")} /></div>
    {:else if endSheet.startsWith("sources ")}
      <Sources list={sources(turn(entries as unknown as Entry[], +endSheet.slice(8)))} />
    {:else if endSheet === "requests"}
      {#each opened as r (r.url)}
        <a class="end-row" href={r.url} target="_blank" rel="noopener noreferrer"><i aria-hidden="true" class="codicon codicon-git-pull-request-create"></i><span>{r.about || "Pull request"} {r.name}</span><i aria-hidden="true" class="codicon codicon-link-external"></i></a>
      {/each}
    {:else}
      {#each made as x (x.id)}
        <button class="end-row" type="button" onclick={() => (endSheet = x.id)}><i aria-hidden="true" class="codicon codicon-book"></i><span>{x.title}</span><i aria-hidden="true" class="codicon codicon-chevron-right"></i></button>
      {/each}
    {/if}
  </MobileSheet>
{/if}

{#snippet copyAnswer(entry: RemoteEntry)}
  <button
    class="icon-btn msg-copy-btn"
    type="button"
    aria-label={copiedEntryId === entry.id ? "Copied" : "Copy answer"}
    title={copiedEntryId === entry.id ? "Copied" : "Copy"}
    onclick={() => void copyAssistantText(entry.id, entry.text ?? "")}
  >
    <i aria-hidden="true" class="codicon codicon-{copiedEntryId === entry.id ? 'check' : 'copy'}"></i>
  </button>
{/snippet}

<style>
  .file-strip {
    display: flex;
    gap: 6px;
    padding: 6px 10px 2px;
    background: var(--bg);
    border-top: 1px solid var(--line);
    overflow-x: auto;
    -webkit-overflow-scrolling: touch;
    flex: none;
  }

  .file-chip {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    min-height: 44px;
    padding: 0 0 0 10px;
    border: 1px solid var(--line-2);
    border-radius: 2px;
    background: var(--raised);
    color: var(--ink-hi);
    font-size: 12px;
    flex: none;
    max-width: 240px;
  }

  .file-chip i {
    font-size: 14px;
    color: var(--ink-3);
    flex: none;
  }

  .file-chip-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .file-chip-rm {
    display: grid;
    place-items: center;
    width: 44px;
    height: 44px;
    color: var(--ink-3);
    flex: none;
  }

  .file-picker {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .file-err {
    margin: 0;
    color: var(--madder);
    font-size: 13px;
  }

  .file-empty {
    margin: 0;
    padding: 16px 0;
    color: var(--ink-3);
    font-size: 13px;
  }

  .file-list {
    list-style: none;
    margin: 0;
    padding: 0;
    max-height: 48dvh;
    overflow-y: auto;
    border-top: 1px solid var(--line);
  }

  .file-list li {
    border-bottom: 1px solid var(--line);
  }

  .file-row {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    min-height: 44px;
    padding: 8px 6px;
    text-align: left;
    color: var(--ink);
  }

  .file-row.picked {
    background: var(--raised);
    color: var(--ink-hi);
  }

  .file-row.dimmed {
    opacity: 0.45;
  }

  .file-row i {
    font-size: 14px;
    flex: none;
    color: var(--ink-3);
  }

  .file-row.picked i {
    color: var(--lichen);
  }

  .file-row-path {
    flex: 1;
    min-width: 0;
    font-size: 13px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    direction: rtl;
    text-align: left;
  }

  .file-foot {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding-top: 4px;
  }

  .file-count {
    font-size: 12px;
    color: var(--ink-3);
  }

  .no-menu { width: 10px; }

  /* On a wide screen the talk keeps the width of a page. */
  .thread-view {
    position: relative;
    display: flex;
    flex-direction: column;
    height: var(--app-h, 100dvh);
    background: var(--panel);
    padding-top: var(--safe-t);
    padding-right: var(--safe-r);
    padding-left: var(--safe-l);
  }

  .top-bar {
    display: flex;
    align-items: center;
    gap: 6px;
    min-height: 54px;
    padding: 4px 8px 4px 4px;
    background: var(--panel);
    border-bottom: 1px solid var(--line);
    flex: none;
  }

  .conn-banner {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 2px 10px 2px 14px;
    background: var(--warn);
    border-bottom: 1px solid var(--weld);
    color: var(--weld);
    font-size: 12px;
    flex: none;
  }
  /* Most often it is back before anyone needs to hear of it. */
  .conn-banner.soon { position: absolute; top: calc(54px + var(--safe-t)); right: 0; left: 0; z-index: 5; animation: later 0.16s 0.8s ease-out both; }

  .banner-retry {
    margin-left: auto;
    min-height: 44px;
    padding: 0 8px;
    color: var(--ink-hi);
    font-weight: 600;
    text-decoration: underline;
    text-underline-offset: 2px;
  }

  .head-mid {
    flex: 1;
    min-width: 0;
  }

  h1 {
    margin: 0;
    font-size: 14px;
    line-height: 18px;
    font-weight: 600;
    color: var(--ink-hi);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .status-line {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-top: 2px;
    font-size: 12px;
    line-height: 15px;
    color: var(--ink-3);
    min-width: 0;
  }

  .status-text {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .status-sep {
    color: var(--ink-3);
  }

  .composer-stop-btn {
    width: 44px;
    height: 44px;
    padding: 0;
    flex: none;
    background: var(--field);
    border: 1px solid var(--edge);
    border-radius: 2px;
    color: var(--ink-hi);
  }

  .composer-stop-btn:active:enabled {
    background: var(--hover-2);
    border-color: var(--ink-hi);
  }

  @media (hover: hover) and (pointer: fine) {
    .composer-stop-btn:hover:enabled {
      background: var(--hover-2);
      border-color: var(--ink-hi);
    }
  }

  .composer-stop-btn:disabled {
    border-color: var(--edge-off);
    color: var(--off);
  }

  .queue {
    position: relative;
    display: flex;
    flex-direction: column;
    gap: 4px;
    flex: none;
    margin: 6px 8px 0;
    color: var(--ink-3);
  }

  .queued {
    display: flex;
    align-items: center;
    gap: 8px;
    min-height: 44px;
    padding: 2px 4px 2px 10px;
    border: 1px dashed var(--edge);
    border-radius: 2px;
    background: var(--panel);
    color: var(--ink-3);
  }

  .queued > i {
    flex: none;
    font-size: 14px;
  }

  .queued > i.off {
    visibility: hidden;
    width: 0;
    margin-right: -8px;
  }

  .queue-note {
    padding: 0 4px 0 10px;
    font-size: 12px;
    color: var(--ink-3);
  }

  .queued .what > small {
    font-size: 11px;
    line-height: 15px;
    color: var(--ink-3);
  }

  .queued .what {
    display: flex;
    flex: 1;
    flex-direction: column;
    justify-content: center;
    min-width: 0;
    min-height: 44px;
    text-align: left;
  }

  .queued .what > * {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .queued .what > span {
    font-size: 13px;
    color: var(--ink);
  }

  .pile {
    position: relative;
  }

  .pile .pile-btn {
    gap: 2px;
    width: 100%;
    padding: 2px 6px 2px 0;
  }

  .pile small {
    display: flex;
    align-items: center;
    gap: 4px;
    min-width: 0;
    font-size: 12px;
    color: var(--ink-3);
  }

  .pile small .say {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .pile small i {
    flex: none;
    font-size: 13px;
  }

  .pile .pile-btn:active :is(small, span) {
    color: var(--ink-hi);
  }

  @media (hover: hover) and (pointer: fine) {
    .pile .pile-btn:hover :is(small, span) {
      color: var(--ink-hi);
    }
  }

  .pile:not(.line) {
    margin-top: 6px;
  }

  .pile.three:not(.line) {
    margin-top: 11px;
  }

  .pile:not(.line)::before,
  .pile.three:not(.line)::after {
    content: "";
    position: absolute;
    right: 6px;
    bottom: calc(100% + 1px);
    left: 6px;
    height: 4px;
    border: 1px dashed var(--edge);
    border-bottom: 0;
    border-radius: 2px 2px 0 0;
  }

  .pile.three:not(.line)::after {
    right: 12px;
    bottom: calc(100% + 6px);
    left: 12px;
  }

  .pile.line {
    border-color: transparent;
    background: transparent;
    padding-left: 2px;
  }

  .queue-actions {
    display: flex;
    align-items: center;
    gap: 4px;
    flex: none;
  }

  .queue-btn small { display: block; color: var(--ink-3); font-size: 11px; font-weight: 400; line-height: 14px; }

  .queue-btn {
    min-height: 44px;
    padding: 0 10px;
    font-size: 12px;
    font-weight: 500;
  }

  .queued-row {
    position: relative;
    display: flex;
    align-items: stretch;
    gap: 4px;
  }

  .hold {
    flex: 1;
    min-width: 0;
    padding-right: 12px;
    -webkit-touch-callout: none;
    -webkit-user-select: none;
    user-select: none;
    touch-action: manipulation;
  }

  .hold:active,
  .hold.open {
    border-color: var(--ink-hi);
    background: var(--hover-2);
  }

  .queue-rows { display: flex; flex-direction: column; gap: 4px; max-height: calc(var(--app-h, 100dvh) * 0.3); overflow-y: auto; }

  /* It lies over the rows, which can be many, right above the message box. */
  .plus-menu.queue-menu {
    right: 0;
    bottom: 0;
    left: auto;
    min-width: min(256px, 100%);
  }

  .queue-menu .plus-hint {
    padding-left: 16px;
  }

  .scope-actions {
    display: flex;
    align-items: center;
    gap: 6px;
    flex: none;
  }

  /* One line under the answer. The space that a finger needs reaches into the gap above it. */
  .turn-end {
    margin-top: -8px;
  }

  .turn-line {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }

  .turn-line .from {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    min-height: 44px;
    margin-left: auto;
    padding: 0 10px;
    color: var(--ink-2);
    font-size: 14px;
    font-variant-numeric: tabular-nums;
  }

  .turn-line .msg-copy-btn {
    margin-right: -4px;
  }

  .agent-msg-foot {
    display: flex;
    justify-content: flex-end;
    margin-top: 2px;
  }

  .msg-copy-btn {
    min-width: 44px;
    min-height: 44px;
    color: var(--ink-3);
  }

  .quick-q-card {
    margin: 4px 0 6px;
  }

  .tool-bad {
    font-size: 12px;
    font-weight: 500;
    color: var(--madder);
    flex: none;
  }

  .check-row {
    align-items: center;
  }

  .check-ok,
  .check-ok-text {
    color: var(--lichen);
    font-size: 12px;
  }

  .check-bad,
  .check-bad-text {
    color: var(--madder);
    font-size: 12px;
  }

  .check-dim-text {
    color: var(--ink-3);
    font-size: 12px;
  }

  .agent-msg :global(.says) {
    max-width: 100%;
    font-size: 14px;
    line-height: 21px;
  }

  .agent-msg :global(.code-box pre),
  .agent-msg :global(.table-wrap),
  .agent-msg :global(.mm-wrap) {
    max-width: 100%;
    overflow-x: auto;
    -webkit-overflow-scrolling: touch;
  }

  .agent-msg :global(.copy) {
    min-height: 44px;
    padding: 0 10px;
  }

  .file-tag {
    cursor: pointer;
    max-width: 100%;
    text-align: left;
    white-space: normal;
    overflow-wrap: anywhere;
    min-height: 44px;
    display: inline-flex;
    align-items: center;
  }

  .file-tag:active {
    border-color: var(--ink-hi);
    color: var(--ink-hi);
  }

  @media (hover: hover) and (pointer: fine) {
    .file-tag:hover {
      border-color: var(--ink-hi);
      color: var(--ink-hi);
    }
  }

  .quick-choices {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin: 4px 0 8px 22px;
  }

  .quick-choice-btn {
    min-height: 44px;
    padding: 6px 12px;
    font-size: 13px;
    font-weight: 500;
    white-space: normal;
    text-align: left;
  }

  .msg-thumbs {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-top: 8px;
  }

  .thumb-btn {
    display: block;
    padding: 0;
    width: 96px;
    height: 72px;
    border: 1px solid var(--line-2);
    border-radius: 2px;
    background: var(--well);
    overflow: hidden;
    flex: none;
  }

  .thumb-btn:active {
    border-color: var(--ink-hi);
  }

  @media (hover: hover) and (pointer: fine) {
    .thumb-btn:hover {
      border-color: var(--ink-hi);
    }
  }

  .thumb-btn img {
    display: block;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }

  .copy-toast {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 6px 14px;
    background: var(--added);
    border-top: 1px solid var(--lichen);
    color: var(--ink-hi);
    font-size: 12px;
    flex: none;
  }

  .copy-toast i {
    color: var(--lichen);
    flex: none;
  }

  .gate-jump {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 8px;
    min-height: 44px;
    margin: 4px 8px 0;
    padding: 0 14px;
    border: 1px solid var(--weld);
    border-radius: 2px;
    background: var(--warn);
    color: var(--ink-hi);
    font-size: 13px;
    font-weight: 600;
    flex: none;
  }

  /* It lies over the end of what shows, and takes no room from it. */
  .to-end { position: relative; z-index: 2; flex: none; height: 0; }
  .to-end button { position: absolute; bottom: 10px; left: 50%; display: grid; place-items: center; width: 44px; height: 44px; margin-left: -22px; border: 1px solid var(--edge-2); border-radius: 2px; background: var(--raised); color: var(--ink-hi); }
  .to-end button:hover { border-color: var(--ink-hi); }
  .to-end i { font-size: 16px; }
  .stream:focus { outline: none; }

  .gate-jump i {
    font-size: 14px;
    color: var(--weld);
  }

  .parent-bar {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    min-height: 44px;
    padding: 0 14px;
    background: var(--raised);
    border-bottom: 1px solid var(--line);
    color: var(--ink-2);
    font-size: 13px;
    text-align: left;
    flex: none;
  }

  .parent-bar i {
    flex: none;
    font-size: 14px;
    color: var(--ink-3);
  }

  .parent-text {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .parent-text strong {
    color: var(--ink-hi);
    font-weight: 600;
  }

  .stream {
    flex: 1;
    overflow: hidden auto;
    padding: 12px 14px 20px 26px;
    display: flex;
    flex-direction: column;
    gap: 8px;
    -webkit-overflow-scrolling: touch;
  }

  .thread-err-card {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    margin-left: -12px;
    padding: 14px;
    background: var(--bad);
    border: 1px solid var(--madder);
    color: var(--ink-hi);
  }

  .thread-err-card i {
    color: var(--madder);
    margin-top: 2px;
    flex: none;
  }

  .thread-err-body {
    display: flex;
    flex-direction: column;
    gap: 10px;
    min-width: 0;
  }

  .thread-err-body p {
    margin: 0;
    font-size: 14px;
    line-height: 20px;
  }

  .empty {
    margin-left: -12px;
    padding: 36px 16px;
    text-align: center;
    color: var(--ink-3);
  }

  .request {
    position: relative;
    margin: 8px -2px 2px -12px;
    padding: 10px 12px;
    background: var(--over);
    color: var(--ink-hi);
    box-shadow: 0 0 0 3px var(--panel);
    user-select: text;
    -webkit-user-select: text;
  }

  .request:first-child {
    margin-top: 0;
  }

  .img-pills {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-top: 8px;
  }

  .img-pill {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    max-width: 100%;
    padding: 3px 8px;
    background: var(--well);
    border: 1px solid var(--line-2);
    border-radius: 2px;
    color: var(--ink-2);
    font-size: 12px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .img-pill i {
    flex: none;
    font-size: 14px;
    color: var(--ink-3);
  }

  .on-thread {
    position: relative;
  }

  .on-thread::before {
    position: absolute;
    left: -12px;
    top: -8px;
    bottom: 0;
    width: 2px;
    background: var(--orchil);
    content: "";
  }

  .agent-msg {
    padding: 4px 0;
    user-select: text;
    -webkit-user-select: text;
  }

  .msg-label {
    font-size: 11px;
    line-height: 15px;
    font-weight: 600;
    color: var(--ink-3);
    margin-bottom: 3px;
  }

  .msg-body {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font-size: 14px;
    line-height: 21px;
    color: var(--ink-hi);
  }

  .file-tags {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-top: 8px;
  }

  .file-tag {
    font-size: 12px;
    padding: 2px 6px;
    background: var(--well);
    color: var(--ink-2);
  }

  .tool-card {
    background: transparent;
  }

  .tool-head {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    min-height: 44px;
    padding: 4px 4px;
    text-align: left;
    color: var(--ink);
  }

  .tool-head i {
    flex: none;
    color: var(--ink-3);
    font-size: 14px;
  }

  .tool-title {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 13px;
    color: var(--ink-2);
  }

  .tool-what {
    color: var(--ink-hi);
  }

  .tool-what.mono {
    font-size: 12px;
  }

  .fold-head {
    display: flex;
    align-items: center;
    gap: 8px;
    max-width: 100%;
    min-height: 44px;
    margin: 0;
    padding: 0;
    color: var(--ink-3);
    font-size: 13px;
    text-align: left;
  }

  .fold-text {
    min-width: 0;
    white-space: normal;
    overflow-wrap: anywhere;
  }

  .fold-head i {
    flex: none;
    font-size: 14px;
  }

  .tool-path {
    font-size: 12px;
    color: var(--ink-hi);
    overflow-wrap: anywhere;
  }

  .tool-path-img {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-height: 44px;
    padding: 0 8px;
    border: 1px solid var(--line-2);
    border-radius: 2px;
    background: var(--raised);
    text-align: left;
    cursor: pointer;
  }

  .tool-path-img:active {
    background: var(--over);
    border-color: var(--ink-hi);
  }

  @media (hover: hover) and (pointer: fine) {
    .tool-path-img:hover {
      background: var(--over);
      border-color: var(--ink-hi);
    }
  }

  .tool-path-img i {
    font-size: 14px;
    color: var(--ink-3);
    flex: none;
  }

  .tool-why {
    margin: 0;
    font-size: 13px;
    color: var(--ink-2);
  }

  .plan-card {
    background: var(--raised);
    padding: 10px 12px;
  }

  .plan-card ul {
    margin: 6px 0 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .plan-card li {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 13px;
    color: var(--ink-2);
  }

  .plan-card li i {
    flex: none;
    font-size: 14px;
    color: var(--ink-3);
  }

  .plan-card li.completed,
  .plan-card li.done {
    color: var(--ink-3);
  }

  .behind-line {
    display: flex;
    align-items: center;
    gap: 12px;
    color: var(--ink-hi);
    font-size: 13px;
  }

  .behind-line button {
    display: flex;
    align-items: center;
    gap: 6px;
    min-height: 44px;
    color: var(--ink-2);
  }

  .behind-line button span {
    text-decoration: underline;
    text-underline-offset: 4px;
  }

  .compact {
    display: flex;
    align-items: center;
    gap: 12px;
    color: var(--ink-3);
    font-size: 12px;
  }

  .compact::after {
    flex: 1;
    height: 1px;
    background: var(--line-2);
    content: "";
  }

  .compact button {
    min-height: 44px;
    color: inherit;
    text-align: left;
  }

  .compact button:disabled {
    opacity: 1;
  }

  .saw {
    display: flex;
    gap: 6px;
    overflow-x: auto;
    padding-bottom: 6px;
  }

  .saw :global(.msg-thumbs) {
    flex-wrap: nowrap;
    flex: none;
    margin: 0;
  }

  .note-entry {
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding: 8px 12px;
    background: var(--raised);
    font-size: 13px;
    color: var(--ink-2);
  }

  .gate-card {
    margin: 8px -2px 4px -12px;
    background: var(--weld-bar), var(--over);
    box-shadow: 0 0 0 3px var(--panel);
    padding: 20px 14px 14px;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .gate-card.outside {
    background: var(--madder-bar), var(--over);
  }

  .gate-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
  }

  .gate-head h2 {
    margin: 0;
    font-size: 15px;
    line-height: 20px;
    font-weight: 600;
    color: var(--ink-hi);
    flex: 1;
    min-width: 120px;
  }

  .gate-shows {
    max-height: 46vh;
    overflow: auto;
    margin: 8px 0;
    padding: 10px 12px;
    border: 1px solid var(--edge);
  }
  .gate-target {
    background: var(--well);
    border: 1px solid var(--edge-2);
    border-radius: 2px;
    padding: 10px 12px;
    overflow-x: auto;
  }
  /* All of it stands there, above the buttons: nothing that one allows is out of sight. */
  .gate-diff { margin: 8px 0; border: 1px solid var(--edge-2); background: var(--well); font-size: 12px; line-height: 18px; }
  .gate-diff p { display: flex; gap: 8px; margin: 0; padding: 8px 12px; border-bottom: 1px solid var(--edge-2); color: var(--ink-hi); }
  .gate-diff p > :first-child { flex: 1; min-width: 0; overflow-wrap: anywhere; }
  .gate-diff .idiff-txt { min-width: 0; overflow: visible; white-space: pre-wrap; overflow-wrap: anywhere; text-overflow: clip; }

  .gate-target pre {
    margin: 0;
    font-size: 13px;
    line-height: 19px;
    color: var(--ink-hi);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    user-select: text;
    -webkit-user-select: text;
  }

  .gate-meta {
    margin: 0;
    font-size: 13px;
    line-height: 18px;
    color: var(--ink-2);
    overflow-wrap: anywhere;
  }

  .outside-note strong {
    color: var(--ink-hi);
    font-weight: 600;
  }

  .gate-actions {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 10px;
    margin-top: 2px;
  }

  .btn-reject,
  .btn-allow {
    min-height: 46px;
    min-width: 0;
    white-space: normal;
    overflow-wrap: anywhere;
    font-size: 14px;
    font-weight: 600;
  }

  .btn-reject:enabled {
    background: transparent;
    border-color: var(--ink-hi);
    color: var(--ink-hi);
  }

  .sign-in { display: flex; align-items: flex-start; gap: 10px; margin: 8px 0; padding: 12px; border: 1px solid var(--weld); color: var(--ink-hi); font-size: 14px; line-height: 20px; }
  .sign-in > :global(.loom-state) { height: 20px; }
  .waits-too { margin: 0; padding: 10px 16px; border-top: 1px solid var(--line); color: var(--ink-2); font-size: 13px; list-style: none; }
  .waits-too li { overflow: hidden; line-height: 22px; text-overflow: ellipsis; white-space: nowrap; }
  .waits-too small { margin-right: 8px; color: var(--ink-3); }
  /* With very large letters there is no room for two beside each other. */
  @media (max-width: 260px) { .gate-actions { grid-template-columns: 1fr; } }

  .gate-ro {
    margin: 0;
    font-size: 12px;
    color: var(--ink-3);
  }

  .gate-notice {
    margin: 0;
    font-size: 13px;
    color: var(--weld);
    font-weight: 500;
  }

  .gate-notice.is-err {
    color: var(--madder);
  }

  .gate-question {
    margin: 0;
    font-size: 14px;
    line-height: 20px;
    color: var(--ink-hi);
    overflow-wrap: anywhere;
  }

  .q-opts {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .q-opt {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    min-height: 46px;
    padding: 8px 12px;
    background: var(--well);
    border: 1px solid var(--edge-2);
    border-radius: 2px;
    color: var(--ink-hi);
    text-align: left;
    white-space: normal;
  }

  .q-opt.on {
    border-color: var(--blue);
    background: var(--raised);
  }

  .q-opt:disabled {
    color: var(--off);
    border-color: var(--line-2);
  }

  .q-num {
    display: grid;
    place-items: center;
    flex: none;
    width: 24px;
    height: 24px;
    border: 1px solid var(--line-2);
    border-radius: 2px;
    background: var(--panel);
    font-size: 12px;
    font-weight: 600;
    color: var(--ink-2);
  }

  .q-num i {
    font-size: 14px;
  }

  .q-opt.on .q-num {
    background: var(--blue);
    border-color: var(--blue);
    color: var(--on);
  }

  .q-label {
    flex: 1;
    min-width: 0;
    font-size: 14px;
    line-height: 19px;
    overflow-wrap: anywhere;
  }

  .q-form {
    display: flex;
    gap: 8px;
  }

  .q-form .text-input {
    flex: 1;
    min-width: 0;
  }

  @media (max-width: 380px) {
    .q-form {
      flex-direction: column;
    }

    .q-form .btn {
      width: 100%;
    }
  }

  .live-status {
    position: relative;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 0;
    color: var(--ink-2);
    font-size: 13px;
  }

  .live-status.site { align-items: baseline; color: var(--ink-hi); font-size: 14px; line-height: 20px; }

  .live-status::before {
    position: absolute;
    left: -12px;
    top: -8px;
    bottom: 0;
    width: 2px;
    background: var(--orchil);
    content: "";
  }

  .live-all {
    display: flex;
    flex: 1;
    align-items: center;
    gap: 6px;
    min-width: 0;
    min-height: 44px;
    margin: -12px 0;
    color: inherit;
    text-align: left;
  }

  .live-all .live-text {
    flex: 0 1 auto;
  }

  .live-text {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .err-strip {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 10px 12px;
    background: var(--over);
    box-shadow: 0 0 0 3px var(--panel);
    color: var(--ink-hi);
    font-size: 13px;
  }

  .err-strip > span { min-width: 0; overflow-wrap: anywhere; }

  .err-strip i {
    color: var(--madder);
    margin-top: 2px;
    flex: none;
  }

  .woke {
    display: flex;
    align-items: center;
    gap: 10px;
    margin: 0;
    padding: 6px 4px;
    color: var(--ink-3);
    font-size: 13px;
  }

  .came { display: flex; align-items: center; gap: 6px; min-width: 0; min-height: 44px; margin: -6px 0; color: inherit; text-align: left; }
  .came span { min-width: 0; white-space: normal; overflow-wrap: anywhere; text-decoration: underline; text-decoration-color: var(--edge-2); text-underline-offset: 3px; }
  .came i { flex: none; font-size: 13px; }

  .woke span:last-child {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .tool-what.goes {
    color: var(--ink-hi);
    text-decoration: underline;
    text-decoration-color: var(--edge-2);
    text-underline-offset: 3px;
  }

  .attach-err {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 8px 12px;
    background: var(--bad);
    border-top: 1px solid var(--madder);
    color: var(--ink-hi);
    font-size: 12px;
    flex: none;
  }

  .attach-err i {
    color: var(--madder);
    flex: none;
    margin-top: 1px;
  }

  .attach-strip {
    padding: 6px 10px 6px;
    background: var(--raised);
    border-top: 1px solid var(--line);
    flex: none;
  }

  .attach-warn {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 0 2px 6px;
    color: var(--weld);
    font-size: 12px;
  }

  /* Compact horizontal scrolling thumbnail strip so landscape viewports keep chat space */
  .attach-list {
    margin: 0;
    padding: 2px 0;
    list-style: none;
    display: flex;
    flex-direction: row;
    gap: 8px;
    overflow-x: auto;
    -webkit-overflow-scrolling: touch;
  }

  .attach-item {
    position: relative;
    flex: none;
    width: 56px;
    height: 56px;
    border: 1px solid var(--line-2);
    border-radius: 2px;
    background: var(--well);
    overflow: hidden;
  }

  .attach-item img {
    display: block;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }

  .attach-rm {
    position: absolute;
    top: -6px;
    right: -6px;
    width: 44px;
    height: 44px;
    display: flex;
    align-items: flex-start;
    justify-content: flex-end;
    padding: 6px 6px 0 0;
  }

  .rm-chip {
    display: grid;
    place-items: center;
    width: 20px;
    height: 20px;
    border: 1px solid var(--ink-hi);
    border-radius: 2px;
    background: var(--panel);
    color: var(--ink-hi);
  }

  .rm-chip i {
    font-size: 12px;
  }

  .attach-note {
    margin: 4px 2px 0;
    font-size: 11px;
    line-height: 14px;
    color: var(--ink-3);
  }

  .composer-err {
    padding: 6px 14px;
    background: var(--bad);
    border-top: 1px solid var(--madder);
    color: var(--madder);
    font-size: 13px;
    flex: none;
  }

  .composer {
    position: relative;
    padding: 6px 8px max(8px, var(--safe-b));
    background: var(--panel);
    border-top: 1px solid var(--line);
    flex: none;
  }

  .composer-box {
    position: relative;
    display: flex;
    flex-direction: column;
    width: 100%;
    border: 1px solid var(--edge);
    border-radius: 2px;
    background: var(--well);
  }

  .composer-box:focus-within {
    border-color: var(--ink-hi);
  }

  .ctx-ring-btn circle {
    fill: none;
    stroke: var(--edge);
    stroke-width: 2;
  }

  .ctx-ring-btn .in {
    stroke: var(--ink-hi);
    transform: rotate(-90deg);
    transform-origin: center;
    transition: stroke-dasharray 300ms;
  }

  .ctx-ring-btn.warn .in {
    stroke: var(--weld);
  }

  .ctx-ring-btn.over .in {
    stroke: var(--madder);
  }

  @media (prefers-reduced-motion: reduce) {
    .ctx-ring-btn .in {
      transition: none;
    }
  }

  .set-models {
    display: flex;
    align-items: center;
    flex: 1 1 auto;
    min-width: 0;
  }

  .set-guard {
    flex: none;
  }

  .set-opt {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    min-width: 0;
    max-width: 100%;
    min-height: 44px;
    padding: 0 10px;
    border: 1px solid var(--edge);
    border-radius: 2px;
    background: var(--field);
    color: var(--ink);
    font-size: 13px;
    font-weight: 500;
  }

  @media (hover: hover) and (pointer: fine) {
    .set-opt:hover:enabled {
      background: var(--raised);
      border-color: var(--ink-hi);
      color: var(--ink-hi);
    }
  }

  .set-opt[aria-expanded="true"] {
    background: var(--over);
    border-color: var(--ink-hi);
    color: var(--ink-hi);
  }

  .set-opt.warn {
    border-color: var(--weld);
    color: var(--weld);
  }

  @media (hover: hover) and (pointer: fine) {
    .set-opt.warn:hover:enabled {
      border-color: var(--weld);
      color: var(--weld);
    }
  }

  .set-opt:disabled {
    border-color: var(--edge-off);
    color: var(--off);
  }

  .set-opt-label {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  /* Where there is little room, the model's name stays longest. */
  .set-opt-eff {
    flex: 0 1000 auto;
    min-width: 0;
    overflow: hidden;
    color: var(--ink-3);
    font-weight: 400;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .set-opt > i {
    flex: none;
    font-size: 14px;
  }

  @media (max-width: 380px) {
    .set-models .set-opt {
      gap: 3px;
      padding: 0 5px 0 7px;
    }
  }

  .set-guard-btn {
    justify-content: center;
    width: 44px;
    padding: 0;
  }

  .pop-menu {
    position: absolute;
    bottom: calc(100% + 6px);
    z-index: 31;
    width: min(310px, calc(100vw - 16px));
    max-height: calc(var(--app-h, 100dvh) - 200px - var(--safe-t) - var(--safe-b));
    overflow-y: auto;
    overscroll-behavior: contain;
    scroll-padding-block: 4px;
    -webkit-overflow-scrolling: touch;
    padding: 4px;
    background: var(--over);
    border: 0;
    border-radius: 0;
    box-shadow: 0 0 0 3px var(--panel);
    display: flex;
    flex-direction: column;
  }

  .model-pop {
    left: -1px;
  }

  .guard-pop {
    right: 8px;
  }

  .composer-box .guard-pop {
    right: -1px;
  }

  .pop-hdr {
    flex: none;
    margin: 0;
    padding: 6px 8px 3px;
    font-size: 12px;
    color: var(--ink-3);
  }

  .pop-hdr-sep {
    margin-top: 4px;
    padding-top: 8px;
    border-top: 1px solid var(--line-2);
  }

  .pop-hdr.warn {
    color: var(--weld);
  }

  .pop-empty {
    flex: none;
    margin: 0;
    padding: 8px;
    font-size: 12px;
    color: var(--ink-3);
  }

  .pop-item {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    width: 100%;
    flex: none;
    min-height: 44px;
    padding: 8px;
    border-radius: 2px;
    text-align: left;
    white-space: normal;
    color: var(--ink);
  }

  .pop-item:active:enabled,
  .pop-item:focus-visible {
    background: var(--hover-2);
    color: var(--ink-hi);
    --ink-3: var(--ink-2);
  }

  @media (hover: hover) and (pointer: fine) {
    .pop-item:hover:enabled {
      background: var(--hover-2);
      color: var(--ink-hi);
      --ink-3: var(--ink-2);
    }
  }

  .pop-item.checked {
    color: var(--ink-hi);
  }

  .pop-item:disabled,
  .pop-item:disabled .pop-about,
  .pop-item:disabled .pop-lead {
    color: var(--off);
  }

  .pop-item.warn-item,
  .pop-item.warn-item:disabled,
  .pop-item.warn-item .pop-lead,
  .pop-item.warn-item:disabled .pop-lead,
  .pop-item.warn-item .pop-check,
  .pop-item.warn-item:disabled .pop-check {
    color: var(--weld);
  }

  .pop-item.warn-item:disabled .pop-about {
    color: var(--ink-3);
  }

  .pop-lead,
  .pop-check {
    flex: none;
    width: 16px;
    font-size: 14px;
    line-height: 18px;
    margin-top: 1px;
    color: var(--ink-3);
  }

  .pop-item.checked .pop-lead,
  .pop-item.checked .pop-check {
    color: var(--ink-hi);
  }

  .pop-check.off {
    visibility: hidden;
  }

  .pop-text {
    display: flex;
    flex-direction: column;
    gap: 1px;
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .pop-name {
    font-size: 13px;
    font-weight: 500;
    line-height: 18px;
  }

  .pop-about {
    font-size: 12px;
    line-height: 16px;
    color: var(--ink-3);
  }

  .pop-last {
    margin-top: 4px;
    padding-top: 9px;
    border-top: 1px solid var(--line-2);
    border-radius: 0;
    align-items: center;
  }

  .composer-actions {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 4px;
    padding: 2px 4px 4px;
  }

  .composer-left {
    display: flex;
    align-items: center;
    gap: 4px;
    flex: 1;
    min-width: 0;
    margin-left: -4px;
  }

  .composer-right {
    display: flex;
    align-items: center;
    gap: 4px;
    margin-left: auto;
    flex: none;
  }

  .agent-chip-btn {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    min-height: 44px;
    min-width: 0;
    flex: 0 1 auto;
    max-width: 100%;
    padding: 0 8px;
    border-radius: 2px;
    color: var(--ink-2);
    font-size: 13px;
    font-weight: 500;
  }

  .agent-chip-btn:active:enabled {
    background: var(--hover-2);
    color: var(--ink-hi);
  }

  @media (hover: hover) and (pointer: fine) {
    .agent-chip-btn:hover:enabled {
      background: var(--hover-2);
      color: var(--ink-hi);
    }
  }

  .agent-chip-btn > i {
    flex: none;
    font-size: 14px;
    color: var(--ink-3);
  }

  .agent-chip-btn > i:last-child {
    font-size: 12px;
  }

  .agent-chip-label {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .guard-btn {
    color: var(--ink-2);
  }

  .meta-sheet {
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding-bottom: 6px;
  }

  .meta-note {
    margin: 0;
    font-size: 13px;
    line-height: 19px;
    color: var(--ink-2);
  }

  .meta-note strong {
    color: var(--ink-hi);
    font-weight: 600;
  }

  .agent-list {
    list-style: none;
    margin: 0;
    padding: 0;
    border-top: 1px solid var(--line);
  }

  .agent-list li {
    border-bottom: 1px solid var(--line);
  }

  .agent-row {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    min-height: 44px;
    padding: 8px 6px;
    text-align: left;
    color: var(--ink);
    font-size: 14px;
  }

  .agent-row:active:enabled {
    background: var(--hover);
  }

  @media (hover: hover) and (pointer: fine) {
    .agent-row:hover:enabled {
      background: var(--hover);
    }
  }

  .agent-row.current {
    background: var(--raised);
    color: var(--ink-hi);
    font-weight: 600;
  }

  .agent-row > i:first-child {
    flex: none;
    font-size: 15px;
    color: var(--ink-3);
  }

  .agent-row-name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .agent-default {
    color: var(--ink-3);
    font-weight: 400;
    font-size: 12px;
  }

  .agent-check {
    flex: none;
    font-size: 14px;
    color: var(--lichen);
  }

  .agent-new-hint {
    flex: none;
    font-size: 12px;
    color: var(--ink-3);
  }

  .guard-status {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 10px 12px;
    background: var(--raised);
    border: 1px solid var(--line-2);
    border-radius: 2px;
  }

  .guard-status i {
    flex: none;
    color: var(--ink-2);
    font-size: 15px;
  }

  .guard-label {
    flex: 1;
    font-size: 14px;
    color: var(--ink-hi);
    font-weight: 500;
  }

  .meta-actions {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 8px;
    padding-top: 4px;
  }

  .attach-btn {
    color: var(--ink-2);
  }

  .attach-btn.open {
    background: var(--over);
    color: var(--ink-hi);
  }

  .plus-backdrop {
    position: fixed;
    inset: 0;
    z-index: 30;
    background: transparent;
    cursor: default;
  }

  .plus-menu {
    position: absolute;
    left: 0;
    bottom: calc(100% + 6px);
    z-index: 31;
    min-width: 224px;
    max-height: calc(var(--app-h, 100dvh) - 160px - var(--safe-t) - var(--safe-b));
    overflow-y: auto;
    -webkit-overflow-scrolling: touch;
    padding: 4px 0;
    background: var(--over);
    border: 0;
    border-radius: 0;
    box-shadow: 0 0 0 3px var(--panel);
    display: flex;
    flex-direction: column;
  }

  .slash-menu {
    position: absolute;
    left: 0;
    right: 0;
    bottom: calc(100% + 6px);
    z-index: 31;
    max-height: calc(var(--app-h, 100dvh) - 160px - var(--safe-t) - var(--safe-b));
    overflow-y: auto;
    -webkit-overflow-scrolling: touch;
    padding: 4px 0;
    background: var(--over);
    border: 0;
    border-radius: 0;
    box-shadow: 0 0 0 3px var(--panel);
    display: flex;
    flex-direction: column;
  }

  .slash-item {
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: 2px;
    width: 100%;
    flex: none;
    min-height: 44px;
    padding: 6px 14px;
    text-align: left;
    white-space: normal;
  }

  .slash-item:active:enabled,
  .slash-item.active {
    background: var(--hover-2);
    --ink-3: var(--ink-2);
  }

  @media (hover: hover) and (pointer: fine) {
    .slash-item:hover:enabled {
      background: var(--hover-2);
      --ink-3: var(--ink-2);
    }
  }

  .slash-top {
    display: flex;
    align-items: baseline;
    gap: 8px;
    min-width: 0;
  }

  .slash-name {
    font-size: 13px;
    font-weight: 600;
    color: var(--ink-hi);
    flex: none;
  }

  .slash-hint {
    font-size: 11px;
    color: var(--ink-3);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .slash-about {
    font-size: 12px;
    line-height: 16px;
    color: var(--ink-3);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .slash-suggest {
    display: flex;
    align-items: center;
    margin-bottom: 6px;
    background: var(--warn);
    border: 1px solid var(--line-2);
    border-left: 2px solid var(--weld);
    border-radius: 0;
  }

  .slash-suggest-btn {
    display: flex;
    align-items: center;
    gap: 8px;
    flex: 1;
    min-width: 0;
    min-height: 44px;
    padding: 0 10px;
    text-align: left;
    font-size: 13px;
    color: var(--ink-hi);
  }

  .slash-suggest-btn i {
    color: var(--weld);
    font-size: 15px;
    flex: none;
  }

  .slash-suggest-btn:active {
    background: var(--hover-2);
  }

  @media (hover: hover) and (pointer: fine) {
    .slash-suggest-btn:hover {
      background: var(--hover-2);
    }
  }

  .slash-suggest-rm {
    width: 44px;
    height: 44px;
    color: var(--ink-2);
    flex: none;
  }

  .at-menu {
    position: absolute;
    left: 0;
    right: 0;
    bottom: calc(100% + 6px);
    z-index: 31;
    max-height: calc(var(--app-h, 100dvh) - 160px - var(--safe-t) - var(--safe-b));
    overflow-y: auto;
    -webkit-overflow-scrolling: touch;
    padding: 4px 0;
    background: var(--over);
    border: 0;
    border-radius: 0;
    box-shadow: 0 0 0 3px var(--panel);
    display: flex;
    flex-direction: column;
  }

  .at-item {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    flex: none;
    min-height: 44px;
    padding: 6px 14px;
    text-align: left;
    color: var(--ink);
  }

  .at-item:active:enabled,
  .at-item.active {
    background: var(--hover-2);
    color: var(--ink-hi);
  }

  @media (hover: hover) and (pointer: fine) {
    .at-item:hover:enabled {
      background: var(--hover-2);
      color: var(--ink-hi);
    }
  }

  .at-item.picked {
    color: var(--ink-hi);
  }

  .at-icon {
    font-size: 14px;
    color: var(--ink-3);
    flex: none;
  }

  .at-path {
    flex: 1;
    min-width: 0;
    font-size: 13px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    direction: rtl;
    text-align: left;
  }

  .at-check {
    font-size: 14px;
    color: var(--lichen);
    flex: none;
  }

  .at-state {
    margin: 0;
    padding: 10px 14px;
    font-size: 13px;
    color: var(--ink-3);
    flex: none;
  }

  .at-err {
    color: var(--madder);
  }

  .plus-item {
    display: flex;
    align-items: center;
    gap: 12px;
    width: 100%;
    flex: none;
    min-height: 44px;
    padding: 0 14px;
    text-align: left;
    font-size: 14px;
    font-weight: 500;
    color: var(--ink-hi);
  }

  .plus-item:active:enabled {
    background: var(--hover-2);
  }

  @media (hover: hover) and (pointer: fine) {
    .plus-item:hover:enabled {
      background: var(--hover-2);
    }
  }

  .plus-item:disabled {
    color: var(--off);
  }

  .plus-item i {
    flex: none;
    font-size: 16px;
    color: var(--ink-2);
  }

  .plus-hint {
    margin-left: auto;
    font-size: 12px;
    color: var(--ink-3);
  }

  .plus-sep {
    flex: none;
    height: 1px;
    margin: 4px 0;
    background: var(--line-2);
  }

  /* What the thread gave: its changes and its pull requests. */
  .ends { display: flex; flex-wrap: wrap; gap: 8px; margin: 14px 0 4px; }
  .ends > * { display: inline-flex; align-items: center; gap: 8px; min-height: 44px; padding: 0 13px; border: 1px solid var(--edge); border-radius: 2px; color: var(--ink-hi); font-size: 14px; text-decoration: none; }
  .ends > :active { border-color: var(--ink-hi); background: var(--raised); }
  .ends .made { max-width: 200px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .end-row { display: flex; align-items: center; gap: 12px; width: calc(100% + 32px); min-height: 52px; margin: 0 -16px; padding: 6px 16px; color: var(--ink-hi); font-size: 15px; text-align: left; text-decoration: none; }
  .end-row:active { background: var(--over); }
  .end-row i { flex: none; font-size: 16px; color: var(--ink-3); }
  .end-row i:last-child { margin-left: auto; font-size: 14px; }
  .end-row span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .ends i { flex: none; font-size: 15px; color: var(--ink-3); }
  .ends .mono { font-size: 13px; }

  .inline-diffs {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin: 2px 0 6px 22px;
  }

  .idiff-card {
    display: flex;
    flex-direction: column;
    width: 100%;
    padding: 0;
    border: 1px solid var(--line-2);
    border-radius: 2px;
    background: var(--panel);
    text-align: left;
    white-space: normal;
    overflow: hidden;
  }

  .idiff-card:active {
    border-color: var(--ink-hi);
  }

  @media (hover: hover) and (pointer: fine) {
    .idiff-card:hover {
      border-color: var(--ink-hi);
    }
  }

  .idiff-head {
    display: flex;
    align-items: center;
    gap: 8px;
    min-height: 44px;
    padding: 0 10px;
    background: var(--raised);
  }

  .idiff-head > i:first-child {
    flex: none;
    font-size: 14px;
    color: var(--ink-3);
  }

  .idiff-path {
    flex: 1;
    min-width: 0;
    font-size: 12px;
    color: var(--ink-hi);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    direction: rtl;
    text-align: left;
  }

  .idiff-counts {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex: none;
    font-size: 12px;
    font-weight: 600;
  }

  .idiff-add {
    color: var(--lichen);
  }

  .idiff-del {
    color: var(--madder);
  }

  .idiff-chev {
    flex: none;
    font-size: 13px;
    color: var(--ink-3);
  }

  .idiff-lines {
    display: block;
    border-top: 1px solid var(--line);
    padding: 3px 0;
    font-size: 11px;
    line-height: 17px;
    overflow: hidden;
  }

  .idiff-line {
    display: flex;
    white-space: pre;
    overflow: hidden;
    color: var(--ink-2);
  }

  .idiff-line.hunk {
    padding: 0 10px;
    background: var(--raised);
    color: var(--type);
  }

  .idiff-line.add {
    background: var(--diff-add-bg);
    color: var(--ink-hi);
  }

  .idiff-line.del {
    background: var(--diff-del-bg);
    color: var(--ink-hi);
  }

  .idiff-op {
    flex: none;
    width: 22px;
    text-align: center;
    font-weight: 700;
    user-select: none;
    -webkit-user-select: none;
  }

  .idiff-line.add .idiff-op {
    color: var(--lichen);
  }

  .idiff-line.del .idiff-op {
    color: var(--madder);
  }

  .idiff-txt {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    padding-right: 8px;
  }

  .idiff-more {
    display: block;
    padding: 3px 10px 2px;
    font-family: var(--sans);
    font-size: 11px;
    color: var(--ink-3);
  }

  .composer-input {
    width: 100%;
    min-width: 0;
    min-height: 62px;
    max-height: 144px;
    padding: 12px 12px 6px;
    border: 0;
    border-radius: 0;
    background: transparent;
    color: var(--ink-hi);
    font-size: 16px;
    line-height: 22px;
    resize: none;
    field-sizing: content;
    user-select: text;
    -webkit-user-select: text;
  }

  .composer-input:focus,
  .composer-input:focus-visible {
    outline: none;
  }

  .send-btn {
    width: 44px;
    height: 44px;
    padding: 0;
    flex: none;
  }

  .option-err {
    padding-top: 2px;
    padding-bottom: 2px;
    padding-right: 4px;
    align-items: center;
  }

  .option-err-text {
    flex: 1;
    min-width: 0;
  }

  .option-err-rm {
    width: 44px;
    height: 44px;
    color: var(--madder);
  }

  .scope-footer {
    position: relative;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    min-height: 44px;
    padding: 6px 16px max(8px, var(--safe-b));
    background: var(--panel);
    border-top: 1px solid var(--line);
    color: var(--ink-3);
    font-size: 13px;
    font-weight: 500;
    flex: none;
  }

  .scope-footer.with-guard {
    justify-content: space-between;
    padding: 6px 8px max(8px, var(--safe-b)) 14px;
  }

  .scope-meta {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }

  .doc-sheet {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }

  .doc-sub {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
    font-size: 13px;
    color: var(--ink-2);
  }

  .doc-sub i {
    font-size: 15px;
    color: var(--ink-3);
  }

  .doc-size {
    font-size: 12px;
    color: var(--ink-3);
  }

  .doc-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }

  .doc-actions.stack {
    flex-direction: column;
  }

  .doc-act-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 8px;
    min-height: 44px;
    padding: 0 14px;
    text-decoration: none;
  }

  .doc-md-body {
    max-height: 52dvh;
    overflow-y: auto;
    -webkit-overflow-scrolling: touch;
    padding: 12px;
    background: var(--well);
    border: 1px solid var(--line-2);
    border-radius: 2px;
    font-size: 14px;
  }

  .doc-hero {
    display: flex;
    align-items: flex-start;
    gap: 12px;
    padding: 10px 12px;
    background: var(--raised);
    border: 1px solid var(--line-2);
    border-radius: 2px;
  }

  .doc-hero-ico {
    font-size: 24px;
    color: var(--ink-2);
    flex: none;
    margin-top: 2px;
  }

  .doc-hero-meta {
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-width: 0;
  }

  .doc-hero-name {
    font-size: 13px;
    font-weight: 600;
    color: var(--ink-hi);
    overflow-wrap: anywhere;
  }

  .doc-note {
    margin: 0;
    font-size: 13px;
    line-height: 18px;
    color: var(--ink-2);
  }

  .doc-err {
    margin: 0;
    font-size: 13px;
    color: var(--madder);
  }

  .doc-foot {
    display: flex;
    align-items: center;
    justify-content: flex-start;
    border-top: 1px solid var(--line);
    padding-top: 4px;
  }

  .doc-copy-path {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-height: 44px;
    padding: 0 8px;
    font-size: 13px;
    color: var(--ink-3);
  }

  .doc-copy-path:active {
    color: var(--ink-hi);
  }

  @media (hover: hover) and (pointer: fine) {
    .doc-copy-path:hover {
      color: var(--ink-hi);
    }
  }

  /* A menu ends below the thread's header, however high the message box is. */
  .pop-menu,
  .plus-menu,
  .slash-menu,
  .at-menu {
    max-height: min(440px, calc(var(--app-h, 100dvh) - var(--composer-h, 176px) - 70px - var(--safe-t) - var(--safe-b)));
  }

  @media (max-height: 560px) {
    .pop-menu {
      padding: 2px 4px;
    }
  }

  @media (max-height: 500px) {
    .top-bar {
      min-height: 48px;
      padding: 2px 8px 2px 4px;
    }

    .conn-banner {
      padding: 0 10px 0 14px;
    }

    .banner-retry {
      min-height: 36px;
    }

    .attach-strip {
      padding: 4px 10px;
    }

    .attach-item {
      width: 44px;
      height: 44px;
    }

    .attach-note {
      display: none;
    }

    .composer {
      padding: 4px 8px max(4px, var(--safe-b));
    }

    .composer-input {
      min-height: 30px;
      padding: 5px 10px 2px;
      line-height: 20px;
      max-height: 68px;
    }

    .queue-rows {
      max-height: 22dvh;
    }

    .composer-actions {
      padding: 0 2px 2px;
    }

    .plus-sep {
      margin: 2px 0;
    }

    .stream {
      min-height: 0;
      padding-top: 8px;
      padding-bottom: 10px;
    }
  }

  @media (max-height: 500px) {
    .plus-menu,
    .slash-menu,
    .at-menu {
      padding: 2px 0;
    }
  }

  @media (min-width: 800px) {
    .guard-pop { right: max(8px, calc((100% - 784px) / 2)); }
    .model-pop { left: auto; } /* where its button is */
    .composer-box .guard-pop { right: 52px; } /* beside the button to send */
    .stream { scrollbar-gutter: stable both-edges; } /* the column stays where it is when the bar comes */
    .composer-err, .attach-err, .attach-strip, .file-strip, .queue { margin-right: max(8px, calc((100% - 784px) / 2)); margin-left: max(8px, calc((100% - 784px) / 2)); }
    .stream { padding-right: max(0px, calc((100% - 784px) / 2 - 9px)); padding-left: max(11px, calc((100% - 760px) / 2 - 9px)); } /* 9px is the bar */
    .composer { padding-right: max(8px, calc((100% - 784px) / 2)); padding-bottom: 16px; padding-left: max(8px, calc((100% - 784px) / 2)); border-top: 0; }
  }
</style>
