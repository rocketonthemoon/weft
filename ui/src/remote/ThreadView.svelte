<script lang="ts">
  // Thread detail view aligned with weft's Over-and-Under AgentPanel and ToolCard.
  import { onDestroy, untrack } from "svelte";
  import {
    ApiError,
    answerGate,
    sendThreadMessage,
    stopThread,
    type RemoteEntry,
    type RemoteGate,
    type RemoteImageInput,
    type RemoteScope,
    type RemoteThreadSummary,
    type SubagentSummary,
  } from "./api.ts";
  import StatusDot from "./StatusDot.svelte";

  const MAX_IMAGES = 4;
  const MAX_RAW_BYTES = 8 * 1024 * 1024;
  const MAX_ENCODED_BYTES = 4 * 1024 * 1024;
  const MAX_EDGE_PX = 1600;
  const PNG_ALPHA_MAX_BYTES = 1024 * 1024;
  const ALLOWED_MIMES = new Set(["image/png", "image/jpeg", "image/webp"]);

  interface PendingAttachment {
    id: string;
    name: string;
    mime: string;
    data: string; // raw base64, no data: prefix
    bytes: number;
    previewUrl: string;
  }

  let {
    thread,
    entries,
    gates,
    parent = null,
    children = [],
    scope,
    onback,
    ondiffs,
    onrefresh,
    onlocked,
    onopenThread,
    onstopChild,
  }: {
    thread: RemoteThreadSummary;
    entries: RemoteEntry[];
    gates: RemoteGate[];
    parent?: SubagentSummary | null;
    children?: SubagentSummary[];
    scope: RemoteScope;
    onback: () => void;
    ondiffs: () => void;
    onrefresh: () => void;
    onlocked: () => void;
    onopenThread?: (id: string) => void;
    onstopChild?: (id: string) => void;
  } = $props();

  let streamEl = $state<HTMLElement>();
  let composerEl = $state<HTMLTextAreaElement>();
  let fileInputEl = $state<HTMLInputElement>();
  let openTools = $state<Record<number, boolean>>({});
  let openThoughts = $state<Record<number, boolean>>({});
  let submittingGate = $state<Record<string, boolean>>({});
  let gateNotice = $state<Record<string, string>>({});
  let gateSelected = $state<Record<string, string[]>>({});
  let gateText = $state<Record<string, string>>({});

  let draft = $state("");
  let attachments = $state<PendingAttachment[]>([]);
  let attachBusy = $state(false);
  let attachError = $state("");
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
    canPrompt && !sending && !attachBusy && (draft.trim().length > 0 || attachments.length > 0),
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

  let prevThreadId = "";
  $effect(() => {
    const id = thread.id;
    if (prevThreadId && prevThreadId !== id) {
      untrack(() => {
        draft = "";
        clearAttachments();
        sendError = "";
        openTools = {};
        openThoughts = {};
        subagentsOpen = false;
        lastCount = 0;
      });
    }
    prevThreadId = id;
  });

  // Revoke any remaining attachment preview URLs only on component unmount.
  onDestroy(() => {
    for (const a of attachments) URL.revokeObjectURL(a.previewUrl);
  });

  function formatBytes(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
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

  function hasTransparency(ctx: CanvasRenderingContext2D, w: number, h: number): boolean {
    try {
      const data = ctx.getImageData(0, 0, w, h).data;
      for (let i = 3; i < data.length; i += 4) {
        if (data[i] < 255) return true;
      }
    } catch {
      return false;
    }
    return false;
  }

  async function processImageFile(file: File): Promise<PendingAttachment> {
    if (!ALLOWED_MIMES.has(file.type)) {
      throw new Error(`Unsupported image type for "${file.name || "file"}". Use PNG, JPEG, or WebP.`);
    }
    if (file.size > MAX_RAW_BYTES) {
      throw new Error(`"${file.name || "Image"}" is larger than 8 MB.`);
    }

    const srcUrl = URL.createObjectURL(file);
    try {
      const img = await loadImageFromUrl(srcUrl);
      const natW = img.naturalWidth || img.width;
      const natH = img.naturalHeight || img.height;
      if (!natW || !natH) throw new Error(`Could not read dimensions for "${file.name || "image"}".`);

      const scale = Math.min(1, MAX_EDGE_PX / Math.max(natW, natH));
      const dstW = Math.max(1, Math.round(natW * scale));
      const dstH = Math.max(1, Math.round(natH * scale));

      const canvas = document.createElement("canvas");
      canvas.width = dstW;
      canvas.height = dstH;
      const ctx = canvas.getContext("2d");
      if (!ctx) throw new Error("Canvas is unavailable on this browser.");
      // Drawing onto canvas strips EXIF/GPS metadata automatically.
      ctx.drawImage(img, 0, 0, dstW, dstH);

      let outBlob: Blob | null = null;
      let outMime = "image/jpeg";

      if (file.type === "image/png" && hasTransparency(ctx, dstW, dstH)) {
        const pngBlob = await canvasToBlob(canvas, "image/png");
        if (pngBlob.size <= PNG_ALPHA_MAX_BYTES) {
          outBlob = pngBlob;
          outMime = "image/png";
        }
      }

      if (!outBlob) {
        // Fill transparent pixels with crisp white before JPEG encode.
        const jpgCanvas = document.createElement("canvas");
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
      return {
        id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
        name: file.name || (outMime === "image/png" ? "photo.png" : "photo.jpg"),
        mime: outMime,
        data,
        bytes: outBlob.size,
        previewUrl,
      };
    } finally {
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
    try {
      for (const f of toProcess) {
        try {
          added.push(await processImageFile(f));
        } catch (err) {
          errors.push(err instanceof Error ? err.message : "Could not attach photo.");
        }
      }
      if (added.length) attachments = [...attachments, ...added];
      if (errors.length) attachError = errors[0];
    } finally {
      attachBusy = false;
    }
  }

  function removeAttachment(id: string) {
    const target = attachments.find((a) => a.id === id);
    if (target) URL.revokeObjectURL(target.previewUrl);
    attachments = attachments.filter((a) => a.id !== id);
    if (attachments.length < MAX_IMAGES && attachError.includes("up to")) attachError = "";
  }

  function clearAttachments() {
    for (const a of attachments) URL.revokeObjectURL(a.previewUrl);
    attachments = [];
    attachError = "";
  }

  function gateKey(gate: RemoteGate): string {
    return gate.nonce || `${gate.threadId}:${gate.entryId ?? 0}:${gate.kind}`;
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
      gateNotice = { ...gateNotice, [key]: "This approval expired. Refreshing…" };
      onrefresh();
      return;
    }
    submittingGate = { ...submittingGate, [key]: true };
    gateNotice = { ...gateNotice, [key]: "" };
    try {
      await answerGate({
        nonce,
        choice: payload.choice,
        text: payload.text,
        selected: payload.selected,
      });
      gateNotice = { ...gateNotice, [key]: "Answered." };
      onrefresh();
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        onlocked();
        return;
      }
      if (err instanceof ApiError && (err.status === 409 || err.status === 404 || err.status === 410)) {
        gateNotice = { ...gateNotice, [key]: "Already answered or expired." };
        onrefresh();
      } else {
        gateNotice = {
          ...gateNotice,
          [key]: err instanceof Error ? err.message : "Could not send answer.",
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
      sendError = err instanceof Error ? err.message : "Could not stop thread.";
    } finally {
      stopping = false;
    }
  }

  async function handleStopChild(childId: string) {
    if (!canApprove || stoppingChild[childId]) return;
    stoppingChild = { ...stoppingChild, [childId]: true };
    try {
      if (onstopChild) {
        onstopChild(childId);
      } else {
        await stopThread(childId);
        onrefresh();
      }
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        onlocked();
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
      await sendThreadMessage(thread.id, text, images.length ? images : undefined);
      draft = "";
      clearAttachments();
      onrefresh();
    } catch (err) {
      if (err instanceof ApiError && err.status === 423) {
        onlocked();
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

  function toggleThought(id: number) {
    openThoughts = { ...openThoughts, [id]: !openThoughts[id] };
  }

  function isChildActive(status: string): boolean {
    return status === "working" || status === "starting" || status === "checking" || status === "asking";
  }

  // Matches ui/src/live/ToolCard.svelte icon maps.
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

<div class="thread-view">
  <header class="top-bar">
    <button class="icon-btn" type="button" aria-label="Back to threads" onclick={onback}>
      <i aria-hidden="true" class="codicon codicon-arrow-left"></i>
    </button>
    <div class="head-mid">
      <h1>{thread.title || "Untitled thread"}</h1>
      <div class="status-line">
        <StatusDot status={thread.status} label={statusText} />
        <span>{statusText}</span>
      </div>
    </div>
    {#if isWorking && canApprove}
      <button
        class="btn btn-danger stop-btn"
        type="button"
        onclick={handleStop}
        disabled={stopping}
        aria-label="Stop thread"
      >
        <i aria-hidden="true" class="codicon codicon-debug-stop"></i>
        <span>Stop</span>
      </button>
    {/if}
    <button class="btn diffs-btn" type="button" onclick={ondiffs} aria-label="Open diffs and screenshot">
      <i aria-hidden="true" class="codicon codicon-diff"></i>
      <span>Diffs</span>
    </button>
  </header>

  {#if parent}
    <button
      class="parent-bar"
      type="button"
      onclick={() => onopenThread?.(parent.id)}
      disabled={!onopenThread}
    >
      <i aria-hidden="true" class="codicon codicon-arrow-left"></i>
      <span class="parent-text">
        Started by <strong>{parent.agent || "agent"}</strong> in “{parent.title || "Untitled thread"}”
      </span>
    </button>
  {/if}

  <main class="stream" bind:this={streamEl}>
    {#if !entries.length && !gates.length}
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
              <span class="img-pill">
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
            <span class="tool-title" class:mono={t.kind === "execute" || !!t.command}>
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
            <div class="tool-cmd mono">{t.command}</div>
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
            <p class="gate-ro">Read-only device — change this device's access in Settings › Remote.</p>
          {/if}
          {#if notice}
            <p class="gate-notice">{notice}</p>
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
            <p class="gate-ro">Read-only device — change this device's access in Settings › Remote.</p>
          {/if}
          {#if notice}
            <p class="gate-notice">{notice}</p>
          {/if}
        </section>
      {/if}
    {/each}

    {#if isWorking}
      <div class="live-status" aria-live="polite">
        <StatusDot status="working" label="Working" />
        <span class="live-text">{liveStep}</span>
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
                  <span class="subagent-name">{child.title || child.agent || "Subagent"}</span>
                  {#if child.focus || child.goal || child.by}
                    <span class="subagent-sub">{child.focus || child.goal || child.by}</span>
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
            <li class="attach-item">
              <img src={item.previewUrl} width="48" height="48" alt={item.name} />
              <div class="attach-meta">
                <span class="attach-name">{item.name}</span>
                <span class="attach-size mono">{formatBytes(item.bytes)}</span>
              </div>
              <button
                class="icon-btn attach-rm"
                type="button"
                aria-label="Remove {item.name}"
                onclick={() => removeAttachment(item.id)}
              >
                <i aria-hidden="true" class="codicon codicon-close"></i>
              </button>
            </li>
          {/each}
        </ul>
        <p class="attach-note">Photos stay on Tailscale and are sent to the selected AI provider.</p>
      </div>
    {/if}

    <form class="composer" onsubmit={handleSend}>
      <input
        bind:this={fileInputEl}
        class="sr"
        type="file"
        accept="image/png,image/jpeg,image/webp"
        multiple
        onchange={handleFilesPicked}
      />
      <button
        class="icon-btn attach-btn"
        type="button"
        aria-label="Attach photo"
        disabled={attachBusy || sending || attachments.length >= MAX_IMAGES}
        onclick={() => fileInputEl?.click()}
      >
        <i aria-hidden="true" class="codicon codicon-{attachBusy ? 'loading codicon-modifier-spin' : 'device-camera'}"></i>
      </button>
      <textarea
        bind:this={composerEl}
        class="composer-input"
        rows="1"
        placeholder="Send a message…"
        aria-label="Message"
        bind:value={draft}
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

<style>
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

  .stop-btn,
  .diffs-btn {
    min-height: 44px;
    padding: 0 10px;
    font-size: 13px;
    gap: 5px;
    flex: none;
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

  .empty {
    margin-left: -12px;
    padding: 36px 16px;
    text-align: center;
    color: var(--ink-3);
  }

  /* User request: flat --over block with no perimeter border, matching AgentPanel.svelte .request */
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

  /* Agent thread rail: signature 2px --orchil left thread matching AgentPanel.svelte */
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

  /* Prominent Approval Card: borderless --over with 3-line top rule matching ToolCard.svelte */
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

  /* Collapsible Subagents dock */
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

  /* Attachment preview strip */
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
    padding: 8px 10px 6px;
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

  .attach-list {
    margin: 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .attach-item {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 4px 2px 4px 4px;
    background: var(--panel);
    border: 1px solid var(--line-2);
    border-radius: 2px;
  }

  .attach-item img {
    display: block;
    flex: none;
    width: 48px;
    height: 48px;
    object-fit: cover;
    border-radius: 2px;
    background: var(--well);
  }

  .attach-meta {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }

  .attach-name {
    font-size: 13px;
    color: var(--ink-hi);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .attach-size {
    font-size: 12px;
    color: var(--ink-3);
  }

  .attach-rm {
    flex: none;
    color: var(--ink-2);
  }

  .attach-note {
    margin: 6px 2px 0;
    font-size: 11px;
    line-height: 15px;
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
