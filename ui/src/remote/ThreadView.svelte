<script lang="ts">
  // Thread detail view aligned with weft's Over-and-Under AgentPanel and ToolCard.
  import { untrack } from "svelte";
  import {
    ApiError,
    answerGate,
    listFiles,
    sendThreadMessage,
    stopThread,
    uploadExternalFile,
    type ConnState,
    type PendingAttachment,
    type RemoteEntry,
    type RemoteFileItem,
    type RemoteGate,
    type RemoteImageInput,
    type RemoteScope,
    type RemoteThreadSummary,
    type SubagentSummary,
  } from "./api.ts";
  import MobileSheet from "./MobileSheet.svelte";
  import StatusDot from "./StatusDot.svelte";

  const MAX_IMAGES = 4;
  const MAX_RAW_BYTES = 8 * 1024 * 1024;
  const MAX_ENCODED_BYTES = 4 * 1024 * 1024;
  const MAX_EDGE_PX = 1600;
  const PNG_ALPHA_MAX_BYTES = 1024 * 1024;
  const ALLOWED_MIMES = new Set(["image/png", "image/jpeg", "image/webp"]);
  const EXT_MIME_MAP: Record<string, string> = {
    png: "image/png",
    jpg: "image/jpeg",
    jpeg: "image/jpeg",
    webp: "image/webp",
  };

  let {
    thread,
    entries,
    gates,
    parent = null,
    children = [],
    scope,
    conn = "live",
    threadError = "",
    draft = "",
    attachments = [],
    files = [],
    idempotencyKey = "",
    onDraftChange,
    onAttachmentsChange,
    onFilesChange,
    onRotateIdempotencyKey,
    onback,
    ondiffs,
    onopenDrawer,
    onopenProjects,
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
    scope: RemoteScope;
    conn?: ConnState;
    threadError?: string;
    draft?: string;
    attachments?: PendingAttachment[];
    files?: string[];
    idempotencyKey?: string;
    onDraftChange?: (text: string) => void;
    onAttachmentsChange?: (list: PendingAttachment[]) => void;
    onFilesChange?: (list: string[]) => void;
    onRotateIdempotencyKey?: () => void;
    onback: () => void;
    ondiffs: (filePath?: string) => void;
    onopenDrawer?: () => void;
    onopenProjects?: () => void;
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
  let showPlusMenu = $state(false);
  let openTools = $state<Record<number, boolean>>({});
  let openThoughts = $state<Record<number, boolean>>({});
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
  let stopping = $state(false);
  let subagentsOpen = $state(false);
  let stoppingChild = $state<Record<string, boolean>>({});
  let lastCount = 0;

  const isWorking = $derived(
    thread.status === "working" || thread.status === "starting" || thread.status === "checking",
  );
  const canApprove = $derived(scope === "approve" || scope === "prompt");
  const canPrompt = $derived(scope === "prompt");
  const canSend = $derived(
    canPrompt && !sending && !attachBusy && (draft.trim().length > 0 || attachments.length > 0 || files.length > 0),
  );

  const activeTool = $derived.by(() => {
    for (let i = entries.length - 1; i >= 0; i--) {
      const t = entries[i]?.tool;
      if (t && (t.status === "in_progress" || t.status === "pending")) {
        return t.command || t.title || t.words || "";
      }
    }
    return "";
  });

  const liveStep = $derived(thread.focus || thread.step || activeTool || "Working…");

  const statusText = $derived(
    {
      working: "Working",
      starting: "Starting",
      checking: "Checking",
      asking: "Waiting",
      signin: "Sign-in",
      broken: "Broken",
      idle: "Idle",
    }[thread.status] ?? thread.status,
  );

  const childAsking = $derived(
    children.filter((c) => c.status === "asking" || c.status === "signin" || (c.pendingGates ?? 0) > 0),
  );
  const childWorking = $derived(
    children.filter((c) => c.status === "working" || c.status === "starting" || c.status === "checking"),
  );
  const childBroken = $derived(children.filter((c) => c.status === "broken" || c.status === "failed"));
  const subagentsAggregateStatus = $derived(
    childAsking.length > 0
      ? "asking"
      : childWorking.length > 0
        ? "working"
        : childBroken.length > 0
          ? "broken"
          : "idle",
  );
  const subagentsSummary = $derived.by(() => {
    const parts = [String(children.length)];
    if (childAsking.length > 0) parts.push(`${childAsking.length} asking`);
    else if (childWorking.length > 0) parts.push(`${childWorking.length} working`);
    return parts.join(" · ");
  });
  const visibleChildren = $derived(subagentsOpen ? children : childAsking);

  // Reset transient UI state (NOT lifted draft/attachments!) when switching threads.
  let prevThreadId = "";
  $effect(() => {
    const id = thread.id;
    if (prevThreadId && prevThreadId !== id) {
      untrack(() => {
        attachError = "";
        sendError = "";
        openTools = {};
        openThoughts = {};
        showPlusMenu = false;
        subagentsOpen = false;
        lastCount = 0;
      });
    }
    prevThreadId = id;
  });

  // Auto-scroll when new entries or gates arrive and user is already near bottom.
  $effect(() => {
    const count = entries.length + gates.length;
    if (streamEl && count > lastCount) {
      const nearBottom = streamEl.scrollHeight - streamEl.scrollTop - streamEl.clientHeight < 180;
      if (lastCount === 0 || nearBottom) {
        queueMicrotask(() => {
          if (streamEl) streamEl.scrollTop = streamEl.scrollHeight;
        });
      }
    }
    lastCount = count;
  });

  // Fallback auto-grow for browsers without CSS field-sizing: content.
  $effect(() => {
    void draft;
    if (!composerEl) return;
    if (typeof CSS !== "undefined" && CSS.supports("field-sizing", "content")) return;
    composerEl.style.height = "auto";
    composerEl.style.height = `${Math.min(120, Math.max(44, composerEl.scrollHeight))}px`;
  });

  function formatBytes(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }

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
      throw new Error(`Unsupported image type for "${file.name || "file"}". Use PNG, JPEG, or WebP.`);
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
      const img = await loadImageFromUrl(srcUrl);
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
      if (added.length) onAttachmentsChange?.([...attachments, ...added]);
      if (errors.length) attachError = errors[0];
    } finally {
      attachBusy = false;
    }
  }

  function removeAttachment(id: string) {
    const target = attachments.find((a) => a.id === id);
    if (target) URL.revokeObjectURL(target.previewUrl);
    const next = attachments.filter((a) => a.id !== id);
    onAttachmentsChange?.(next);
    if (next.length < MAX_IMAGES && attachError.includes("up to")) attachError = "";
    if (!next.length && !draft.trim()) onRotateIdempotencyKey?.();
  }

  function openFilePicker() {
    showFilePicker = true;
    fileQuery = "";
    fileError = "";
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
    if (files.includes(filePath)) {
      onFilesChange?.(files.filter((f) => f !== filePath));
      if (attachError.includes("files per message")) attachError = "";
      return;
    }
    if (files.length >= MAX_FILES) {
      fileError = `You can attach up to ${MAX_FILES} files per message.`;
      return;
    }
    fileError = "";
    onFilesChange?.([...files, filePath]);
  }

  function removePickedFile(filePath: string) {
    onFilesChange?.(files.filter((f) => f !== filePath));
    if (attachError.includes("files per message")) attachError = "";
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

  async function handleExternalFilesPicked(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const picked = Array.from(input.files ?? []);
    input.value = "";
    if (!picked.length) return;
    fileError = "";
    uploadBusy = true;
    const addedPaths: string[] = [];
    const errors: string[] = [];
    const imageFiles: File[] = [];
    try {
      let remaining = MAX_FILES - files.length;
      for (const f of picked) {
        if (/^image\/(png|jpeg|webp)$/i.test(f.type)) {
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
          if (!files.includes(uploaded.path) && !addedPaths.includes(uploaded.path)) {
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
      if (addedPaths.length) onFilesChange?.([...files, ...addedPaths]);
      if (imageFiles.length) {
        // Route PNG/JPEG/WebP straight into the photo pipeline with inline preview.
        const dt = new DataTransfer();
        for (const img of imageFiles) dt.items.add(img);
        if (fileInputEl) {
          fileInputEl.files = dt.files;
          fileInputEl.dispatchEvent(new Event("change"));
        }
      }
      if (errors.length) fileError = errors[0];
    } finally {
      uploadBusy = false;
    }
  }

  function baseName(p: string): string {
    const idx = p.lastIndexOf("/");
    return idx >= 0 ? p.slice(idx + 1) : p;
  }

  function handleDraftInput(e: Event) {
    const val = (e.currentTarget as HTMLTextAreaElement).value;
    onDraftChange?.(val);
    if (!val.trim() && !attachments.length && !files.length) onRotateIdempotencyKey?.();
  }

  // Stable key per gate (not ephemeral nonce) so double-taps/rerenders keep lock & notice intact.
  function gateKey(gate: RemoteGate): string {
    return `${gate.threadId}:${gate.entryId ?? 0}:${gate.kind}`;
  }

  function isQuestionGate(gate: RemoteGate): boolean {
    return gate.kind === "question" || !!gate.question;
  }

  function actionVerb(gate: RemoteGate): string {
    if (gate.verb) return gate.verb;
    if (gate.action) return gate.action;
    if (gate.kind === "artifact") return "Proceed with this plan?";
    if (gate.command) return "May it run this command?";
    if (gate.path) return "May it change this file?";
    return "May it do this?";
  }

  function safeChoices(gate: RemoteGate) {
    const raw = (gate.choices ?? []).filter(
      (c) =>
        c.kind !== "allow_always" &&
        c.kind !== "allow_all" &&
        c.kind !== "reject_always" &&
        !String(c.id).includes("always") &&
        !/allow\s+always/i.test(c.name),
    );
    const reject = raw.find((c) => c.kind.startsWith("reject") || /reject|deny/i.test(c.name));
    const allow = raw.find((c) => c.kind === "allow_once" || /allow\s*once|allow|proceed/i.test(c.name));
    return {
      rejectChoice: reject ?? { id: "reject_once", name: "Reject", kind: "reject_once", nonce: gate.nonce },
      allowChoice: allow ?? { id: "allow_once", name: "Allow once", kind: "allow_once", nonce: gate.nonce },
    };
  }

  function questionOptions(gate: RemoteGate): { id: string; label: string; nonce?: string }[] {
    if (gate.choices?.length) {
      const opts = gate.choices.filter(
        (c) => c.kind === "question_option" || c.kind === "option" || !c.kind.startsWith("reject"),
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
    payload: { nonce?: string; choice?: string; text?: string; selected?: string[] },
  ) {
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
      });
      gateNotice = { ...gateNotice, [key]: { text: "Answered.", isError: false } };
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
        gateNotice = { ...gateNotice, [key]: { text: "Already answered or expired.", isError: true } };
        onrefresh();
      } else {
        gateNotice = {
          ...gateNotice,
          [key]: {
            text: err instanceof Error ? err.message : "Could not send answer.",
            isError: true,
          },
        };
      }
    } finally {
      submittingGate = { ...submittingGate, [key]: false };
    }
  }

  async function handleStop() {
    if (!canApprove || stopping) return;
    stopping = true;
    sendError = "";
    try {
      await stopThread(thread.id);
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
      sendError = err instanceof Error ? err.message : "Could not stop thread.";
    } finally {
      stopping = false;
    }
  }

  async function handleStopChild(childId: string) {
    if (!canApprove || stoppingChild[childId]) return;
    stoppingChild = { ...stoppingChild, [childId]: true };
    sendError = "";
    try {
      if (onstopChild) {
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
      sendError = err instanceof Error ? err.message : "Could not stop subagent.";
    } finally {
      stoppingChild = { ...stoppingChild, [childId]: false };
    }
  }

  async function handleSend(e: SubmitEvent) {
    e.preventDefault();
    const text = draft.trim();
    if (!canSend) return;
    sending = true;
    sendError = "";
    const images: RemoteImageInput[] = attachments.map((a) => ({
      data: a.data,
      mime: a.mime,
      name: a.name,
    }));
    try {
      await sendThreadMessage(
        thread.id,
        text,
        images.length ? images : undefined,
        idempotencyKey || undefined,
        files.length ? files : undefined,
      );
      for (const a of attachments) URL.revokeObjectURL(a.previewUrl);
      onDraftChange?.("");
      onAttachmentsChange?.([]);
      onFilesChange?.([]);
      onRotateIdempotencyKey?.();
      attachError = "";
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
      sendError = err instanceof Error ? err.message : "Could not send message.";
    } finally {
      sending = false;
    }
  }

  function handleComposerKey(e: KeyboardEvent) {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      if (canSend) {
        const form = (e.currentTarget as HTMLTextAreaElement).form;
        form?.requestSubmit();
      }
    }
  }

  function toggleTool(id: number) {
    openTools = { ...openTools, [id]: !openTools[id] };
  }

  interface InlineDiffLine {
    kind: "add" | "del" | "ctx";
    op: string;
    text: string;
  }

  function inlineDiffPreview(
    hunks?: { lines?: { op: string; text: string }[] }[],
  ): { lines: InlineDiffLine[]; total: number; hidden: number } {
    const all: InlineDiffLine[] = [];
    for (const hk of hunks ?? []) {
      for (const ln of hk.lines ?? []) {
        const kind = ln.op === "+" ? "add" : ln.op === "-" ? "del" : "ctx";
        const op = kind === "add" ? "+" : kind === "del" ? "−" : " ";
        all.push({ kind, op, text: ln.text || " " });
      }
    }
    const maxPreview = 10;
    const lines = all.slice(0, maxPreview);
    return { lines, total: all.length, hidden: Math.max(0, all.length - lines.length) };
  }

  function togglePlusMenu() {
    showPlusMenu = !showPlusMenu;
  }

  function closePlusMenu() {
    showPlusMenu = false;
  }

  function handleWindowKey(e: KeyboardEvent) {
    if (showPlusMenu && e.key === "Escape") {
      e.preventDefault();
      showPlusMenu = false;
    }
  }

  function toggleThought(id: number) {
    openThoughts = { ...openThoughts, [id]: !openThoughts[id] };
  }

  function isChildActive(status: string): boolean {
    return status === "working" || status === "starting" || status === "checking" || status === "asking";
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

  function toolIcon(kind = "", words = "", weft = ""): string {
    if (words || weft) return ownToolIcons[weft.split("_")[0] ?? ""] ?? "layout";
    return toolKindIcons[kind] ?? "tools";
  }

  function planIcon(status: string): string {
    if (status === "completed" || status === "done") return "pass";
    if (status === "in_progress") return "primitive-square";
    return "circle-outline";
  }
</script>

<svelte:window onkeydown={handleWindowKey} />

<div class="thread-view">
  <header class="top-bar">
    {#if onopenDrawer}
      <button class="icon-btn" type="button" aria-label="Open menu" title="Menu" onclick={onopenDrawer}>
        <i aria-hidden="true" class="codicon codicon-layout-sidebar-left-off"></i>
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
        <span>{statusText}{#if thread.agent} · {thread.agent}{/if}</span>
      </div>
    </div>
    {#if isWorking && canApprove}
      <button
        class="btn btn-danger stop-btn"
        type="button"
        onclick={handleStop}
        disabled={stopping}
        aria-label="Stop thread"
        title="Stop"
      >
        <i aria-hidden="true" class="codicon codicon-debug-stop"></i>
        <span class="btn-lbl">Stop</span>
      </button>
    {/if}
    <button
      class="icon-btn"
      type="button"
      onclick={() => ondiffs()}
      aria-label="Open diffs and screenshot"
      title="Diffs & screenshot"
    >
      <i aria-hidden="true" class="codicon codicon-diff"></i>
    </button>
  </header>

  {#if conn !== "live"}
    <div class="conn-banner" role="status">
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
      title="Started by {parent.agent || 'agent'} in “{parent.title || 'Untitled thread'}”"
    >
      <i aria-hidden="true" class="codicon codicon-arrow-left"></i>
      <span class="parent-text">
        Started by <strong>{parent.agent || "agent"}</strong> in “{parent.title || "Untitled thread"}”
      </span>
    </button>
  {/if}

  <main class="stream" bind:this={streamEl}>
    {#if threadError}
      <div class="thread-err-card" role="alert">
        <i aria-hidden="true" class="codicon codicon-error"></i>
        <div class="thread-err-body">
          <p>{threadError}</p>
          <button class="btn" type="button" onclick={onback}>Back to threads</button>
        </div>
      </div>
    {:else if !entries.length && !gates.length}
      <div class="empty">
        <p>No messages yet in this thread.</p>
      </div>
    {/if}

    {#each entries as entry (entry.id)}
      {#if entry.type === "user"}
        <article class="request">
          <div class="msg-label">You</div>
          {#if entry.text}
            <div class="msg-body">{entry.text}</div>
          {/if}
          {#if (entry.imageCount ?? 0) > 0}
            <div class="img-pills">
              <span class="img-pill" title={entry.imageNames?.join(", ") || ""}>
                <i aria-hidden="true" class="codicon codicon-file-media"></i>
                <span>
                  {entry.imageCount} {entry.imageCount === 1 ? "photo" : "photos"}{#if entry.imageNames?.length}{" · " + entry.imageNames.join(", ")}{/if}
                </span>
              </span>
            </div>
          {/if}
          {#if entry.files?.length}
            <div class="file-tags">
              {#each entry.files as f (f)}
                <span class="file-tag mono">{f}</span>
              {/each}
            </div>
          {/if}
        </article>
      {:else if entry.type === "text"}
        <article class="on-thread agent-msg">
          <div class="msg-body">{entry.text ?? ""}</div>
        </article>
      {:else if entry.type === "thought"}
        {@const isOpen = !!openThoughts[entry.id]}
        <div class="on-thread thought-card">
          <button
            class="thought-head"
            type="button"
            aria-expanded={isOpen}
            onclick={() => toggleThought(entry.id)}
          >
            <i aria-hidden="true" class="codicon codicon-chevron-{isOpen ? 'down' : 'right'}"></i>
            <span>Thinking</span>
          </button>
          {#if isOpen && entry.text}
            <div class="thought-body">{entry.text}</div>
          {/if}
        </div>
      {:else if entry.type === "tool" && entry.tool}
        {@const t = entry.tool}
        {@const isOpen = !!openTools[entry.id]}
        {@const hasDetails = !!(t.output || t.command || t.path || t.why)}
        <div class="on-thread tool-card">
          <button
            class="tool-head"
            type="button"
            aria-expanded={hasDetails ? isOpen : undefined}
            disabled={!hasDetails}
            onclick={() => toggleTool(entry.id)}
          >
            <i aria-hidden="true" class="codicon codicon-{toolIcon(t.kind, t.words, t.weft)}"></i>
            <span
              class="tool-title"
              class:mono={t.kind === "execute" || !!t.command}
              title={t.words || t.title || t.command || "Tool"}
            >
              {t.words || t.title || t.command || "Tool"}
            </span>
            {#if t.status === "failed" || t.status === "rejected"}
              <span class="pill bad">{t.status}</span>
            {:else if t.status === "in_progress" || t.status === "pending"}
              <span class="pill accent">Running</span>
            {/if}
            {#if hasDetails}
              <i aria-hidden="true" class="codicon codicon-chevron-{isOpen ? 'down' : 'right'} chev"></i>
            {/if}
          </button>
          {#if t.command && !isOpen}
            <div class="tool-cmd mono" title={t.command}>{t.command}</div>
          {/if}
          {#if t.diffs?.length}
            <div class="inline-diffs">
              {#each t.diffs as d (d.path)}
                {@const plus = d.plus ?? d.added ?? 0}
                {@const minus = d.minus ?? d.removed ?? 0}
                {@const preview = inlineDiffPreview(d.hunks)}
                <button
                  class="idiff-card"
                  type="button"
                  title="Open diff for {d.path}"
                  onclick={() => ondiffs(d.path)}
                >
                  <div class="idiff-head">
                    <i aria-hidden="true" class="codicon codicon-diff"></i>
                    <span class="idiff-path mono"><bdi>{d.path}</bdi></span>
                    <span class="idiff-counts mono">
                      {#if plus > 0}<span class="idiff-add">+{plus}</span>{/if}
                      {#if minus > 0}<span class="idiff-del">−{minus}</span>{/if}
                    </span>
                    <i aria-hidden="true" class="codicon codicon-chevron-right idiff-chev"></i>
                  </div>
                  {#if preview.lines.length > 0}
                    <div class="idiff-lines mono" aria-hidden="true">
                      {#each preview.lines as ln, li (li)}
                        <div class="idiff-line {ln.kind}">
                          <span class="idiff-op">{ln.op}</span>
                          <span class="idiff-txt">{ln.text}</span>
                        </div>
                      {/each}
                      {#if preview.hidden > 0}
                        <div class="idiff-more">+{preview.hidden} more lines — tap to open diff</div>
                      {/if}
                    </div>
                  {/if}
                </button>
              {/each}
            </div>
          {/if}
          {#if isOpen}
            <div class="tool-details">
              {#if t.command}
                <pre class="tool-pre mono">{t.command}</pre>
              {/if}
              {#if t.path}
                <div class="tool-path mono">{t.path}</div>
              {/if}
              {#if t.why}
                <p class="tool-why">{t.why}</p>
              {/if}
              {#if t.output}
                <pre class="tool-pre out mono">{t.output}</pre>
              {/if}
            </div>
          {/if}
        </div>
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
              <li>
                <span class="pill {c.status === 'passed' ? 'good' : c.status === 'failed' ? 'bad' : ''}">
                  {c.status}
                </span>
                <span class="mono">{c.name}</span>
              </li>
            {/each}
          </ul>
        </div>
      {:else if entry.type === "note" || entry.type === "goal"}
        <div class="on-thread note-entry">
          <span class="msg-label">{entry.type === "goal" ? "Goal" : "Note"}</span>
          <span>{entry.text ?? ""}</span>
        </div>
      {/if}
    {/each}

    <!-- Prominent Pending Gates: borderless --over with 3-line top rule -->
    {#each gates as gate (gateKey(gate))}
      {@const gkey = gateKey(gate)}
      {@const busy = !!submittingGate[gkey]}
      {@const notice = gateNotice[gkey]}
      {#if isQuestionGate(gate)}
        {@const q = gate.question}
        {@const opts = questionOptions(gate)}
        {@const selected = gateSelected[gkey] ?? []}
        {@const customText = gateText[gkey] ?? ""}
        <section class="gate-card q-card" role="group" aria-label="Agent question">
          <div class="gate-head">
            <StatusDot status="asking" label="Question" />
            <h2>Agent asks</h2>
            {#if q?.multi}
              <span class="pill">Choose one or more</span>
            {/if}
          </div>
          <p class="gate-question">{q?.text || gate.words || gate.title || "Choose an answer:"}</p>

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
            <p class="gate-ro">Read-only device — change this device's access in Remote in Settings.</p>
          {/if}
          {#if notice?.text}
            <p class="gate-notice" class:is-err={notice.isError} role={notice.isError ? "alert" : "status"}>
              {notice.text}
            </p>
          {/if}
        </section>
      {:else}
        {@const { rejectChoice, allowChoice } = safeChoices(gate)}
        <section
          class="gate-card"
          class:outside={!!gate.outside}
          role="group"
          aria-label="Approval required"
        >
          <div class="gate-head">
            <StatusDot status={gate.outside ? "broken" : "asking"} label="Approval required" />
            <h2>{actionVerb(gate)}</h2>
            {#if gate.outside}
              <span class="pill bad">Outside sandbox</span>
            {/if}
          </div>

          {#if gate.command || gate.path || gate.words || gate.title}
            <div class="gate-target mono">
              {#if gate.command}
                <pre>{gate.command}</pre>
              {:else if gate.path}
                <pre>{gate.path}</pre>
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
          {#if gate.why}
            <p class="gate-meta">{gate.why}</p>
          {/if}

          <div class="gate-actions">
            <button
              class="btn btn-reject"
              type="button"
              disabled={!canApprove || busy}
              onclick={() =>
                handleAnswer(gate, { nonce: rejectChoice.nonce, choice: rejectChoice.id })}
            >
              Reject
            </button>
            <button
              class="btn btn-primary btn-allow"
              type="button"
              disabled={!canApprove || busy}
              onclick={() =>
                handleAnswer(gate, { nonce: allowChoice.nonce, choice: allowChoice.id })}
            >
              Allow once
            </button>
          </div>

          {#if !canApprove}
            <p class="gate-ro">Read-only device — change this device's access in Remote in Settings.</p>
          {/if}
          {#if notice?.text}
            <p class="gate-notice" class:is-err={notice.isError} role={notice.isError ? "alert" : "status"}>
              {notice.text}
            </p>
          {/if}
        </section>
      {/if}
    {/each}

    {#if isWorking}
      <div class="live-status" aria-live="polite">
        <StatusDot status="working" label="Working" />
        <span class="live-text" title={liveStep}>{liveStep}</span>
      </div>
    {/if}

    {#if thread.status === "broken" && thread.problem}
      <div class="err-strip" role="alert">
        <i aria-hidden="true" class="codicon codicon-error"></i>
        <span>{thread.problem}</span>
      </div>
    {/if}
  </main>

  <!-- Collapsible Subagents dock directly above composer -->
  {#if children.length > 0}
    <section class="subagents-dock" aria-label="Subagents">
      <button
        class="subagents-head"
        type="button"
        aria-expanded={subagentsOpen}
        onclick={() => (subagentsOpen = !subagentsOpen)}
      >
        <StatusDot status={subagentsAggregateStatus} />
        <span class="subagents-title">Subagents</span>
        <span class="subagents-sum mono">{subagentsSummary}</span>
        <i aria-hidden="true" class="codicon codicon-chevron-{subagentsOpen ? 'down' : 'up'}"></i>
      </button>

      {#if visibleChildren.length > 0}
        <ul class="subagents-list">
          {#each visibleChildren as child (child.id)}
            {@const active = isChildActive(child.status)}
            <li class="subagent-item">
              <button
                class="subagent-row"
                type="button"
                onclick={() => onopenThread?.(child.id)}
                disabled={!onopenThread}
              >
                <StatusDot status={child.status} />
                <div class="subagent-main">
                  <span class="subagent-name" title={child.title || child.agent || "Subagent"}>
                    {child.title || child.agent || "Subagent"}
                  </span>
                  {#if child.focus || child.goal || child.by}
                    <span class="subagent-sub" title={child.focus || child.goal || child.by}>
                      {child.focus || child.goal || child.by}
                    </span>
                  {/if}
                </div>
                {#if (child.pendingGates ?? 0) > 0}
                  <span class="pill warn">Asking</span>
                {/if}
              </button>
              {#if active && canApprove}
                <button
                  class="icon-btn subagent-stop"
                  type="button"
                  aria-label="Stop {child.title || 'subagent'}"
                  disabled={!!stoppingChild[child.id]}
                  onclick={() => handleStopChild(child.id)}
                >
                  <i aria-hidden="true" class="codicon codicon-debug-stop"></i>
                </button>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
    </section>
  {/if}

  {#if sendError}
    <div class="composer-err" role="alert">{sendError}</div>
  {/if}

  {#if canPrompt}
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
            <li class="attach-item" title="{item.name} ({formatBytes(item.bytes)})">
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

    <form class="composer" onsubmit={handleSend}>
      <input
        bind:this={cameraInputEl}
        class="sr"
        type="file"
        tabindex="-1"
        accept="image/png,image/jpeg,image/webp"
        capture="environment"
        onchange={handleFilesPicked}
      />
      <input
        bind:this={fileInputEl}
        class="sr"
        type="file"
        tabindex="-1"
        accept="image/png,image/jpeg,image/webp"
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
      <div class="plus-wrap">
        {#if showPlusMenu}
          <button
            class="plus-backdrop"
            type="button"
            tabindex="-1"
            aria-label="Close add menu"
            onclick={closePlusMenu}
          ></button>
          <div class="plus-menu" role="menu" aria-label="Add to message">
            <button
              class="plus-item"
              type="button"
              role="menuitem"
              disabled={attachBusy || attachments.length >= MAX_IMAGES}
              onclick={() => {
                closePlusMenu();
                cameraInputEl?.click();
              }}
            >
              <i aria-hidden="true" class="codicon codicon-device-camera"></i>
              <span>Camera</span>
            </button>
            <button
              class="plus-item"
              type="button"
              role="menuitem"
              disabled={attachBusy || attachments.length >= MAX_IMAGES}
              onclick={() => {
                closePlusMenu();
                fileInputEl?.click();
              }}
            >
              <i aria-hidden="true" class="codicon codicon-file-media"></i>
              <span>Photos</span>
            </button>
            <button
              class="plus-item"
              type="button"
              role="menuitem"
              disabled={uploadBusy || files.length >= MAX_FILES}
              onclick={() => {
                closePlusMenu();
                uploadInputEl?.click();
              }}
            >
              <i aria-hidden="true" class="codicon codicon-cloud-upload"></i>
              <span>Files</span>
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
              <span>Diffs &amp; screenshot</span>
            </button>
          </div>
        {/if}
        <button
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
      </div>
      <textarea
        bind:this={composerEl}
        class="composer-input"
        rows="1"
        placeholder="Send a message. @ adds context"
        aria-label="Message"
        value={draft}
        oninput={handleDraftInput}
        onkeydown={handleComposerKey}
        disabled={sending}
      ></textarea>
      <button
        class="btn btn-primary send-btn"
        type="submit"
        aria-label="Send message"
        disabled={!canSend}
      >
        <i aria-hidden="true" class="codicon codicon-{sending ? 'loading codicon-modifier-spin' : 'arrow-up'}"></i>
      </button>
    </form>
  {:else}
    <footer class="scope-footer">
      <i aria-hidden="true" class="codicon codicon-{scope === 'approve' ? 'shield' : 'eye'}"></i>
      <span>{scope === "approve" ? "Approve only" : "Read-only"}</span>
    </footer>
  {/if}
</div>

{#if showFilePicker}
  <MobileSheet label="Project files" onclose={closeFilePicker}>
    <div class="file-picker">
      <input
        class="file-search"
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
        <ul class="file-list">
          {#each fileResults as item (item.path)}
            {@const picked = files.includes(item.path)}
            <li>
              <button
                class="file-row"
                class:picked
                type="button"
                onclick={() => togglePickedFile(item.path)}
              >
                <i aria-hidden="true" class="codicon codicon-{picked ? 'check' : 'file-code'}"></i>
                <span class="file-row-path mono" title={item.path}><bdi>{item.path}</bdi></span>
                {#if item.risky}
                  <span class="file-risk">Sensitive</span>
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
    min-height: 36px;
    padding: 0 2px 0 8px;
    border: 1px solid var(--line-2);
    border-radius: 2px;
    background: var(--raised);
    color: var(--ink-hi);
    font-size: 12px;
    flex: none;
    max-width: 220px;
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
    width: 36px;
    height: 36px;
    color: var(--ink-3);
    flex: none;
  }

  .file-picker {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .file-search {
    width: 100%;
    min-height: 44px;
    padding: 0 12px;
    border: 1px solid var(--edge-2);
    border-radius: 2px;
    background: var(--field);
    color: var(--ink-hi);
    font-size: 16px;
  }

  .file-search:focus-visible {
    border-color: var(--focus);
    outline: 2px solid var(--focus);
    outline-offset: -2px;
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

  .file-risk {
    flex: none;
    padding: 1px 6px;
    border: 1px solid var(--weld);
    border-radius: 2px;
    color: var(--weld);
    font-size: 11px;
    font-weight: 600;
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

  .thread-view {
    display: flex;
    flex-direction: column;
    height: 100dvh;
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
  }

  .stop-btn {
    min-height: 44px;
    padding: 0 10px;
    font-size: 13px;
    gap: 5px;
    flex: none;
  }

  @media (max-width: 380px) {
    .stop-btn {
      min-width: 44px;
      padding: 0;
    }

    .btn-lbl {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
    }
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
    overflow-y: auto;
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
    top: -6px;
    bottom: -2px;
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

  .thought-card {
    background: transparent;
  }

  .thought-head {
    display: flex;
    align-items: center;
    gap: 7px;
    width: 100%;
    min-height: 44px;
    padding: 0 4px;
    color: var(--ink-3);
    font-size: 13px;
    text-align: left;
  }

  .thought-head i {
    font-size: 14px;
  }

  .thought-body {
    padding: 0 4px 8px 22px;
    color: var(--ink-3);
    font-size: 13px;
    line-height: 19px;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    user-select: text;
    -webkit-user-select: text;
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

  .tool-title.mono {
    color: var(--ink-hi);
  }

  .tool-cmd {
    padding: 0 4px 6px 26px;
    font-size: 12px;
    color: var(--ink-3);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .tool-details {
    background: var(--well);
    padding: 10px 12px;
    display: flex;
    flex-direction: column;
    gap: 8px;
    margin-bottom: 4px;
  }

  .tool-pre {
    margin: 0;
    font-size: 12px;
    line-height: 18px;
    color: var(--ink-hi);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    user-select: text;
    -webkit-user-select: text;
    max-height: 240px;
    overflow-y: auto;
  }

  .tool-pre.out {
    color: var(--ink-2);
    border-top: 1px solid var(--line);
    padding-top: 8px;
  }

  .tool-path {
    font-size: 12px;
    color: var(--ink-hi);
    overflow-wrap: anywhere;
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

  .gate-target {
    background: var(--well);
    border: 1px solid var(--edge-2);
    border-radius: 2px;
    padding: 10px 12px;
    overflow-x: auto;
    max-height: 200px;
  }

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
    font-size: 14px;
    font-weight: 600;
  }

  .btn-reject {
    background: transparent;
    border-color: var(--ink-hi);
    color: var(--ink-hi);
  }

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
    display: flex;
    align-items: center;
    gap: 10px;
    margin-left: -12px;
    padding: 10px 12px;
    background: var(--raised);
    color: var(--ink-2);
    font-size: 13px;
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
    margin-left: -12px;
    padding: 10px 12px;
    background: var(--bad);
    color: var(--ink-hi);
    font-size: 13px;
  }

  .err-strip i {
    color: var(--madder);
    margin-top: 2px;
    flex: none;
  }

  .subagents-dock {
    border-top: 1px solid var(--line);
    background: var(--bg);
    flex: none;
  }

  .subagents-head {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    min-height: 44px;
    padding: 0 12px;
    text-align: left;
    background: var(--raised);
  }

  .subagents-title {
    font-size: 13px;
    font-weight: 600;
    color: var(--ink-hi);
  }

  .subagents-sum {
    flex: 1;
    min-width: 0;
    font-size: 12px;
    color: var(--ink-3);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .subagents-head i {
    flex: none;
    font-size: 14px;
    color: var(--ink-3);
  }

  .subagents-list {
    margin: 0;
    padding: 0;
    list-style: none;
    max-height: 196px;
    overflow-y: auto;
    border-top: 1px solid var(--line);
    -webkit-overflow-scrolling: touch;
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

    .subagents-head {
      min-height: 40px;
    }

    .subagents-list {
      max-height: 52px;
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
      padding: 4px 10px max(6px, var(--safe-b)) 6px;
    }

    .stream {
      min-height: 0;
      padding-top: 8px;
      padding-bottom: 10px;
    }
  }

  .subagent-item {
    display: flex;
    align-items: center;
    border-bottom: 1px solid var(--line);
    background: var(--panel);
  }

  .subagent-item:last-child {
    border-bottom: 0;
  }

  .subagent-row {
    display: flex;
    align-items: center;
    gap: 10px;
    flex: 1;
    min-width: 0;
    min-height: 46px;
    padding: 6px 12px;
    text-align: left;
  }

  .subagent-row:hover:enabled,
  .subagent-row:active:enabled {
    background: var(--hover);
  }

  .subagent-main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }

  .subagent-name {
    font-size: 13px;
    font-weight: 500;
    color: var(--ink-hi);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .subagent-sub {
    font-size: 12px;
    color: var(--ink-3);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .subagent-stop {
    color: var(--madder);
    border-left: 1px solid var(--line);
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
    display: flex;
    align-items: flex-end;
    gap: 6px;
    padding: 8px 10px max(10px, var(--safe-b)) 6px;
    background: var(--panel);
    border-top: 1px solid var(--line);
    flex: none;
  }

  .attach-btn {
    border: 1px solid var(--line-2);
    background: var(--bg);
    color: var(--ink-hi);
  }

  .attach-btn.open {
    border-color: var(--ink-hi);
    background: var(--over);
  }

  .plus-wrap {
    position: relative;
    flex: none;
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
    bottom: calc(100% + 8px);
    z-index: 31;
    min-width: 224px;
    padding: 4px 0;
    background: var(--over);
    border: 1px solid var(--line-2);
    border-radius: 2px;
    display: flex;
    flex-direction: column;
  }

  .plus-item {
    display: flex;
    align-items: center;
    gap: 12px;
    width: 100%;
    min-height: 44px;
    padding: 0 14px;
    text-align: left;
    font-size: 14px;
    font-weight: 500;
    color: var(--ink-hi);
  }

  .plus-item:hover:enabled,
  .plus-item:active:enabled {
    background: var(--hover-2);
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
    height: 1px;
    margin: 4px 0;
    background: var(--line-2);
  }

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

  .idiff-card:hover,
  .idiff-card:active {
    border-color: var(--ink-hi);
  }

  .idiff-head {
    display: flex;
    align-items: center;
    gap: 8px;
    min-height: 40px;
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

  .idiff-line.add {
    background: color-mix(in srgb, var(--added) 55%, var(--bg));
    color: var(--ink-hi);
  }

  .idiff-line.del {
    background: color-mix(in srgb, var(--taken) 55%, var(--bg));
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
    padding: 3px 10px 2px;
    font-family: Inter, system-ui, -apple-system, sans-serif;
    font-size: 11px;
    color: var(--ink-3);
  }

  .composer-input {
    flex: 1;
    min-width: 0;
    min-height: 44px;
    max-height: 120px;
    padding: 10px 12px;
    border: 1px solid var(--edge-2);
    border-radius: 2px;
    background: var(--field);
    color: var(--ink-hi);
    font-size: 16px;
    line-height: 22px;
    resize: none;
    field-sizing: content;
    user-select: text;
    -webkit-user-select: text;
  }

  .composer-input:focus-visible {
    border-color: var(--focus);
    outline: 2px solid var(--focus);
    outline-offset: -2px;
  }

  .send-btn {
    width: 44px;
    height: 44px;
    padding: 0;
    flex: none;
  }

  .scope-footer {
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
</style>
