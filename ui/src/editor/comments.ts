// Comments on the canvas: pins and the thread popover (../components/comments), the Comments tab's rows, and
// following an agent (the Follow button, or clicking an agent's avatar in the top bar).
import { store } from "../lib/storage.ts";
import { userInitials, youLabel } from "../lib/profile.ts";
import { ed } from "./state.ts";
import { $, nodeOf, ago, api, clock, commentThreadEl, commentsPanelEl, elOf, plural, stage, toast, world } from "./core.ts";
import { applyView, commentPageId, commentPinMap, iconFor, pageCommentsList, rectOnStage, render, renderLayers, updateHoverBox } from "./render.ts";
import { select } from "./selection.ts";
import { fitTo, worldBounds, zoomCmd } from "./view.ts";

export type CommentPinItem = {
  id: string,
  status: string,
  sel: boolean,
  x: number,
  y: number,
  title: string,
  pin: string,
  avatar: string,
  authorColor: string,
  replyColor: string,
  isAgent: boolean,
};
export type CommentDraftDot = { x: number, y: number };
export type CommentPinsSnapshot = {
  pins: CommentPinItem[],
  draftDot: CommentDraftDot | null,
  threadPos: { left: string, top: string } | null,
};

let activePinSnapshot: CommentPinItem[] | null = null;
let activeDraftDotSnapshot: CommentDraftDot | null | undefined = undefined;

const followBtn = $("#follow-agent-btn");
// Follow keeps the view on one agent, like following a collaborator in Figma: the agent clicked in the top bar
// (id), or with the bottom bar's Follow button whichever agent acted last (id ""). Panning or zooming yourself,
// Esc, or clicking the avatar again stops it.
export function setFollowAgent(on: boolean, notify: boolean = false, id: string = "") {
  ed.followAgent = Boolean(on);
  ed.followId = ed.followAgent ? id : "";
  store.set("weft:follow-agent", ed.followAgent && !id ? "1" : "0");
  followBtn.classList.toggle("follow-on", ed.followAgent);
  followBtn.setAttribute("aria-pressed", String(ed.followAgent));
  for (const b of document.querySelectorAll<HTMLElement>("#top-agent-chip .agent-avatar")) {
    b.classList.toggle("following", ed.followAgent && b.dataset.agentId === followedAgentId());
  }
  stage.classList.toggle("following", ed.followAgent);
  paintFollowColor();
  if (notify && !ed.followAgent) toast("Stopped following");
  if (ed.followAgent) { ed.followTimer = 0; followAgentTick(); }
}

function paintFollowColor() {
  const id = followedAgentId();
  stage.style.setProperty("--follow-color", ed.agentActive.find((a) => a.id === id)?.color || ed.agentCursors.find((c) => c.id === id)?.color || "var(--ai)");
}

function agentName(id: string) {
  return ed.agentActive.find((a) => a.id === id)?.name || ed.agentCursors.find((c) => c.id === id)?.name || "agent";
}

let followDebounce: ReturnType<typeof setTimeout> | 0 = 0;
let lastFollowSwitchKey = "";
let lastFollowSwitchAt = 0;

function hasKnownAgent(id: string): boolean {
  if (!id) return false;
  return ed.agentActive.some((a) => a.id === id)
    || ed.agentCursors.some((c) => c.id === id)
    || ed.agentNodes.some((n) => n.agentId === id);
}

// The agent Follow is on: the chosen one (if still known), else the one that acted last (writing before reading).
export function followedAgentId(): string {
  if (ed.followId && hasKnownAgent(ed.followId)) return ed.followId;
  const live = [...ed.agentActive].sort((a, b) => (a.mode === "look" ? 1 : 0) - (b.mode === "look" ? 1 : 0) || b.at - a.at)[0];
  if (live?.id) return live.id;
  const cursor = [...ed.agentCursors].sort((a, b) => b.at - a.at)[0];
  if (cursor?.id) return cursor.id;
  return ed.agentNodes[0]?.agentId || "";
}

/** Clicking an agent's avatar follows it; clicking it again stops. */
export function toggleFollow(id: string) {
  if (ed.followAgent && followedAgentId() === id) { setFollowAgent(false); toast(`Stopped following ${agentName(id)}`); return; }
  setFollowAgent(true, false, id);
  toast(`Following ${agentName(id)} · Esc to stop`);
}

function pageOfNode(nid: string): string | null {
  const S = ed.S;
  if (!S?.nodes[nid]) return null;
  const pageSet = new Set(S.pages || []);
  let cur: import("../lib/types.ts").Layer | undefined = S.nodes[nid];
  let steps = 0;
  while (cur && steps++ < 64) {
    if (pageSet.has(cur.id)) return cur.id;
    cur = cur.parentId ? S.nodes[cur.parentId] : undefined;
  }
  return null;
}

// Where the agent is: the section it is forming, else the layer it last touched (switching pages if needed).
function followTarget(id: string): HTMLElement | null {
  if (id) {
    const pend = world.querySelector<HTMLElement>(`.weft-pending[data-pending-agent="${CSS.escape(id)}"]`);
    if (pend) return pend;
  } else {
    const anyPend = world.querySelector<HTMLElement>(".weft-pending");
    if (anyPend) return anyPend;
  }

  const candidateIds: string[] = [];
  const cursors = id
    ? ed.agentCursors.filter((c) => c.id === id)
    : [...ed.agentCursors].sort((a, b) => b.at - a.at);
  for (const c of cursors) {
    for (const nid of c.nodeIds || []) candidateIds.push(nid);
  }
  for (const an of ed.agentNodes) {
    if (!id || an.agentId === id) candidateIds.push(an.id);
  }
  if (id && !candidateIds.length) {
    // Recover seamlessly if pinned agent finished cleanly and another agent is active.
    for (const c of [...ed.agentCursors].sort((a, b) => b.at - a.at)) {
      for (const nid of c.nodeIds || []) candidateIds.push(nid);
    }
    for (const an of ed.agentNodes) candidateIds.push(an.id);
  }

  for (const nid of candidateIds) {
    const el = elOf(nid);
    if (el) return el;
  }

  // If the touched node exists in the document on another page, follow the agent to that page.
  if (ed.S) {
    for (const nid of candidateIds) {
      const targetPage = pageOfNode(nid);
      if (targetPage && targetPage !== ed.S.rootId) {
        const now = Date.now();
        if (lastFollowSwitchKey !== targetPage || now - lastFollowSwitchAt > 1200) {
          lastFollowSwitchKey = targetPage;
          lastFollowSwitchAt = now;
          void api("POST", `/api/pages/${encodeURIComponent(targetPage)}/open`);
        }
        break;
      }
    }
  }
  return null;
}

/** Keeps the followed agent's work in view: pans only when it leaves the view, and scales wide sections down cleanly. */
export function followAgentTick() {
  if (!ed.followAgent || !ed.S) {
    if (followDebounce) { clearTimeout(followDebounce); followDebounce = 0; }
    return;
  }
  paintFollowColor();
  const now = Date.now();
  const elapsed = now - Number(ed.followTimer);
  if (elapsed < 350) {
    if (!followDebounce) {
      followDebounce = setTimeout(() => {
        followDebounce = 0;
        followAgentTick();
      }, Math.max(20, 350 - elapsed));
    }
    return;
  }
  if (followDebounce) { clearTimeout(followDebounce); followDebounce = 0; }
  const el = followTarget(followedAgentId());
  if (!el) return;
  ed.followTimer = now;
  requestAnimationFrame(() => {
    if (!ed.followAgent || !el.isConnected) return;
    const s = stage.getBoundingClientRect(), r = el.getBoundingClientRect();
    if (!s.width || !s.height || (!r.width && !r.height)) return;
    const m = 48;
    if (r.left >= s.left + m && r.right <= s.right - m && r.top >= s.top + m && r.bottom <= s.bottom - m) return;
    const fitZ = Math.min((s.width - m * 2) / Math.max(1, r.width / ed.view.z), (s.height - m * 2) / Math.max(1, r.height / ed.view.z));
    if (fitZ < ed.view.z && r.width > s.width - m * 2) {
      fitTo(worldBounds([el]), ed.view.z);
      return;
    }
    ed.view.x += s.left + s.width / 2 - (r.left + r.width / 2);
    ed.view.y += r.height > s.height - m * 2 ? s.top + s.height * 0.25 - r.top : s.top + s.height / 2 - (r.top + r.height / 2);
    applyView();
  });
}

export function updateCommentsBadge() {
  const list = pageCommentsList();
  const openCount = list.filter((c) => c.status !== "resolved").length;
  const b = $("#comments-tab-count");
  if (b) { b.textContent = String(openCount); b.hidden = openCount === 0; }
  const tabEl = document.querySelector<HTMLElement>('#right-tabs [data-tab="comments"]');
  if (tabEl) {
    const anyComments = list.length > 0;
    tabEl.hidden = !anyComments && ed.tool !== "comment" && ed.rightTab !== "comments";
  }
}

function defaultCommentAnchor(r: { w: number, h: number }): { x: number, y: number } {
  if (r.w <= 0 || r.h <= 0) return { x: 0.5, y: 0.5 };
  if (r.w > 480) return { x: Math.min(0.25, 36 / r.w), y: Math.min(0.25, 36 / r.h) };
  if (r.w < 120) return { x: 0.95, y: 0.15 };
  return { x: 0.88, y: 0.5 };
}

function commentPointOnRect(anchor: { x?: number | null, y?: number | null } | null | undefined, r: { x: number, y: number, w: number, h: number }): { x: number, y: number } {
  const def = defaultCommentAnchor(r);
  const fx = typeof anchor?.x === "number" && Number.isFinite(anchor.x) ? Math.max(0, Math.min(1, anchor.x)) : def.x;
  const fy = typeof anchor?.y === "number" && Number.isFinite(anchor.y) ? Math.max(0, Math.min(1, anchor.y)) : def.y;
  return { x: Math.round(r.x + fx * r.w), y: Math.round(r.y + fy * r.h) };
}

function commentAuthorMeta(c: import("../lib/types.ts").Comment) {
  const msgs = c.messages || [];
  const first = msgs[0];
  const isAgent = Boolean(first && first.author && first.author !== "you");
  const avatar = isAgent ? (first.author || "A")[0].toUpperCase() : userInitials();
  const authorColor = isAgent ? (first.color || "") : "";
  const lastAgentReply = [...msgs].reverse().find((m) => m.author && m.author !== "you" && m.color);
  const replyColor = lastAgentReply?.color || "";
  return { avatar, isAgent, authorColor, replyColor };
}

function computeDraftDot(stageRect?: DOMRect): CommentDraftDot | null {
  const S = ed.S;
  if (!S || !ed.draftCommentNodeId || !S.nodes[ed.draftCommentNodeId]) return null;
  const el = elOf(ed.draftCommentNodeId);
  if (!el) return null;
  const r = rectOnStage(el, stageRect);
  return commentPointOnRect(ed.draftCommentAnchor, r);
}

function computeCommentPins(stageRect?: DOMRect): CommentPinItem[] {
  const S = ed.S;
  if (!S) return [];
  const pinMap = commentPinMap();
  const visible = pageCommentsList().filter((c) => S.nodes[c.nodeId] && (ed.showResolvedPins || c.status !== "resolved"));
  if (!visible.length) return [];
  const sr = stageRect ?? stage.getBoundingClientRect();
  const placed: { x: number, y: number }[] = [];
  return visible.flatMap((c) => {
    const el = elOf(c.nodeId);
    if (!el) return [];
    const r = rectOnStage(el, sr);
    const pt = commentPointOnRect({ x: c.anchorX, y: c.anchorY }, r);
    let x = pt.x;
    const y = pt.y;
    while (placed.some((p) => Math.hypot(p.x - x, p.y - y) < 16)) {
      x += 28;
    }
    placed.push({ x, y });
    const meta = commentAuthorMeta(c);
    return [{
      id: c.id,
      status: c.status,
      sel: ed.activeThreadId === c.id,
      x,
      y,
      title: S.nodes[c.nodeId].name,
      pin: String(pinMap.get(c.id) || ""),
      avatar: meta.avatar,
      authorColor: meta.authorColor,
      replyColor: meta.replyColor,
      isAgent: meta.isAgent,
    }];
  });
}

function measureThreadPos(
  stageRect?: DOMRect,
  stageW?: number,
  stageH?: number,
  pins?: CommentPinItem[],
  draftDot?: CommentDraftDot | null,
): { left: string, top: string } | null {
  if (!ed.activeThreadId && !ed.draftCommentNodeId) return null;
  const w = stageW ?? stage.clientWidth;
  const h = stageH ?? stage.clientHeight;
  const boxW = commentThreadEl.offsetWidth || Math.min(360, Math.max(0, w - 32));
  const boxH = commentThreadEl.offsetHeight || Math.min(460, Math.max(0, h - 32));
  let ax: number | null = null;
  let ay: number | null = null;
  if (ed.draftCommentNodeId) {
    const dot = draftDot !== undefined ? draftDot : computeDraftDot(stageRect);
    if (dot) { ax = dot.x; ay = dot.y; }
  } else if (ed.activeThreadId) {
    const pin = (pins ?? computeCommentPins(stageRect)).find((p) => p.id === ed.activeThreadId);
    if (pin) { ax = pin.x; ay = pin.y; }
    else {
      const c = ed.comments.find((x) => x.id === ed.activeThreadId);
      const el = c && elOf(c.nodeId);
      if (el) {
        const r = rectOnStage(el, stageRect);
        const pt = commentPointOnRect({ x: c.anchorX, y: c.anchorY }, r);
        ax = pt.x;
        ay = pt.y;
      }
    }
  }
  if (ax === null || ay === null) return { left: "24px", top: "24px" };
  let left = ax + 20;
  if (left + boxW > w - 16) {
    const toLeft = ax - boxW - 20;
    left = toLeft >= 16 ? toLeft : Math.max(16, w - boxW - 16);
  }
  left = Math.max(16, left);
  let top = ay - 28;
  if (top + boxH > h - 16) {
    top = Math.max(16, h - boxH - 16);
  }
  top = Math.max(16, top);
  return { left: `${Math.round(left)}px`, top: `${Math.round(top)}px` };
}

export function measureCommentPins(stageRect: DOMRect, stageW: number, stageH: number): CommentPinsSnapshot {
  const pins = computeCommentPins(stageRect);
  const draftDot = computeDraftDot(stageRect);
  return {
    pins,
    draftDot,
    threadPos: measureThreadPos(stageRect, stageW, stageH, pins, draftDot),
  };
}

// The pins and the thread popover are ui/src/components/comments/*.svelte. This script decides which thread is open
// and where things sit on the stage (it owns the canvas DOM and view), and tells them when to re-read that.
export function commentPins(stageRect?: DOMRect): CommentPinItem[] {
  if (activePinSnapshot) return activePinSnapshot;
  return computeCommentPins(stageRect);
}
export function commentDraftDot(stageRect?: DOMRect): CommentDraftDot | null {
  if (activeDraftDotSnapshot !== undefined) return activeDraftDotSnapshot;
  return computeDraftDot(stageRect);
}
export function renderCommentPins(measured?: CommentPinsSnapshot) {
  if (!ed.S) return;
  if (measured) {
    activePinSnapshot = measured.pins;
    activeDraftDotSnapshot = measured.draftDot;
    try {
      window.weft.events.dispatchEvent(new Event("comment-pins"));
    } finally {
      activePinSnapshot = null;
      activeDraftDotSnapshot = undefined;
    }
    if (measured.threadPos) {
      commentThreadEl.style.left = measured.threadPos.left;
      commentThreadEl.style.top = measured.threadPos.top;
    }
    return;
  }
  window.weft.events.dispatchEvent(new Event("comment-pins"));
  if (ed.activeThreadId || ed.draftCommentNodeId) positionCommentThread();
}

function positionCommentThread() {
  const pos = measureThreadPos();
  if (!pos) return;
  commentThreadEl.style.left = pos.left;
  commentThreadEl.style.top = pos.top;
}

export function closeCommentThread() {
  ed.activeThreadId = null;
  ed.draftCommentNodeId = null;
  ed.draftCommentAnchor = null;
  commentThreadEl.hidden = true;
  renderCommentThread();
  renderCommentPins();
  updateHoverBox();
}

export function openNewComment(nodeId: string, anchor?: { x: number, y: number } | null) {
  if (!ed.S?.nodes[nodeId]) return;
  ed.activeThreadId = null;
  ed.draftCommentNodeId = nodeId;
  ed.draftCommentAnchor = anchor
    ? { x: Math.max(0, Math.min(1, anchor.x)), y: Math.max(0, Math.min(1, anchor.y)) }
    : null;
  renderCommentThread();
  commentThreadEl.hidden = false;
  positionCommentThread();
  renderCommentPins();
  updateHoverBox();
  commentThreadEl.querySelector("textarea")?.focus();
}

export async function openCommentThread(id: string) {
  const c = ed.comments.find((x) => x.id === id);
  if (!c) return closeCommentThread();
  const cPage = commentPageId(c);
  if (ed.S && cPage && cPage !== ed.S.rootId) {
    const ok = await api("POST", `/api/pages/${encodeURIComponent(cPage)}/open`);
    if (ok && ed.S) { ed.S.rootId = cPage; render(); }
  }
  ed.draftCommentNodeId = null;
  ed.draftCommentAnchor = null;
  ed.activeThreadId = id;
  if (ed.S?.nodes[c.nodeId]) {
    select(c.nodeId);
    const el = elOf(c.nodeId);
    if (el) requestAnimationFrame(() => fitTo(worldBounds([el]), 2));
  }
  renderCommentThread();
  commentThreadEl.hidden = false;
  positionCommentThread();
  renderCommentPins();
  updateHoverBox();
}

export function commentThread() {
  if (!ed.activeThreadId && !ed.draftCommentNodeId) return null;
  const isNew = Boolean(ed.draftCommentNodeId);
  const c: Partial<import("./state.ts").Comment> | undefined = isNew ? { nodeId: ed.draftCommentNodeId ?? undefined, status: "open", agentsCanSee: true, messages: [] } : ed.comments.find((x) => x.id === ed.activeThreadId);
  if (!c) return null;
  const node = ed.S ? nodeOf(c.nodeId) : undefined;
  return {
    key: isNew ? `new:${ed.draftCommentNodeId}` : `t:${ed.activeThreadId}`,
    id: c.id,
    isNew,
    myInitial: userInitials(),
    resolved: c.status === "resolved",
    agentsCanSee: c.agentsCanSee !== false,
    layerName: node?.name || c.layerName || "Deleted layer",
    icon: node ? iconFor(node) : "",
    messages: (c.messages || []).map((m) => {
      const isAi = m.author !== "you";
      return {
        isAi,
        initial: isAi ? (m.author || "A")[0].toUpperCase() : userInitials(),
        author: isAi ? m.author : youLabel(),
        clock: clock(m.at),
        text: m.text,
        link: m.linkedStep ? { label: `${m.linkedStep.label}${m.linkedStep.step ? ` · step ${m.linkedStep.step}` : ""}`, historyId: m.linkedStep.historyId } : null,
      };
    }),
  };
}
export function renderCommentThread() {
  if ((ed.activeThreadId || ed.draftCommentNodeId) && !commentThread()) return closeCommentThread();
  window.weft.events.dispatchEvent(new Event("comment-thread"));
  if (!commentThreadEl.hidden) positionCommentThread();
}

// Called by the composer with what was typed; true when it was saved (so the composer clears).
export async function submitComment(text: string, agentsCanSee: boolean) {
  if (ed.draftCommentNodeId) {
    const payload: Record<string, unknown> = { nodeId: ed.draftCommentNodeId, text, agentsCanSee };
    if (ed.draftCommentAnchor) {
      payload.anchorX = ed.draftCommentAnchor.x;
      payload.anchorY = ed.draftCommentAnchor.y;
    }
    const created = await api("POST", "/api/comments", payload);
    if (!created) return false;
    if (!ed.comments.some((x) => x.id === created.id)) ed.comments = [...ed.comments, created];
    ed.draftCommentNodeId = null;
    ed.draftCommentAnchor = null;
    ed.activeThreadId = created.id;
  } else if (ed.activeThreadId) {
    const res = await api("POST", `/api/comments/${encodeURIComponent(ed.activeThreadId)}/reply`, { text, agentsCanSee });
    if (!res) return false;
    ed.comments = ed.comments.map((x) => (x.id === res.id ? res : x));
  } else return false;
  updateCommentsBadge();
  renderLayers();
  renderCommentPins();
  updateHoverBox();
  renderCommentsPanel();
  renderCommentThread();
  return true;
}
// The Comments tab is ui/src/components/CommentsPanel.svelte; it asks for these rows (via window.weft) whenever
// renderCommentsPanel() says they changed.
export function commentRows(allPages = false) {
  const S = ed.S;
  if (!S) return [];
  const pinMap = commentPinMap();
  const source = allPages ? (ed.comments || []) : pageCommentsList();
  return source.map((c) => {
    const node = S.nodes[c.nodeId];
    const orphan = !node;
    const msgs = c.messages || [];
    const first = msgs[0];
    const last = msgs[msgs.length - 1];
    const pid = commentPageId(c);
    const pageName = pid ? (S.nodes[pid]?.name || "Page") : "";
    const firstAuthor = first?.author ? (first.author === "you" ? youLabel() : first.author) : youLabel();
    // The newest message after your note, when there is one: an agent's reply, or your follow-up.
    const reply = msgs.length > 1 ? last : null;
    const replyIsAgent = Boolean(reply && reply.author !== "you");
    const linkedCount = msgs.filter((m) => m.linkedStep).length;
    const resolvedClock = c.resolvedAt || last?.at || c.createdAt;
    const working = c.status !== "resolved" ? ed.agentNodes.find((a) => a.id === c.nodeId) : undefined;
    const status: { kind: string, text: string } = orphan ? { kind: "orphan", text: "Layer deleted" }
      : c.status === "resolved" ? { kind: "resolved", text: `Resolved${resolvedClock ? ` ${clock(resolvedClock)}` : ""}` }
        : c.status === "replied" ? { kind: "replied", text: "Replied" }
          : c.status === "read" ? { kind: "read", text: "Seen" }
            : { kind: "open", text: "Waiting" };
    return {
      id: c.id,
      status: c.status,
      orphan,
      pageId: pid || "",
      pageName,
      firstAuthor,
      deletedInStep: c.deletedInStep ?? null,
      deletedInHistoryId: c.deletedInHistoryId || null,
      layerTitle: node?.name || c.layerName || "Deleted layer",
      layerIcon: node ? iconFor(node) : "",
      pin: orphan ? "?" : c.status === "resolved" ? null : String(pinMap.get(c.id) || ""),
      statusKind: status.kind,
      statusText: status.text,
      note: first?.text || "",
      noteAt: first ? ago(first.at) : "",
      reply: reply ? { author: replyIsAgent ? reply.author : youLabel(), agent: replyIsAgent, color: reply.color || "", text: reply.text, at: ago(reply.at) } : null,
      // Earlier messages between your note and the newest one.
      more: Math.max(0, msgs.length - 2),
      linkedCount,
      working: working ? { name: working.label || "Agent", color: working.color } : null,
      removedText: orphan ? (c.deletedInStep ? `Removed in step ${c.deletedInStep}` : "Layer removed") : "",
      // Kept for older callers: a one-line summary of the thread.
      preview: last?.text || "",
      meta: orphan ? (c.deletedInStep ? `Removed in step ${c.deletedInStep}` : "Layer removed") : `${plural(msgs.length, "message")}${linkedCount ? ` · ${plural(linkedCount, "linked change")}` : ""}`,
    };
  });
}
export function renderCommentsPanel() {
  if (!ed.S || commentsPanelEl.hidden) return;
  window.weft.events.dispatchEvent(new Event("comments"));
}

// Clicking an agent's cursor (../components/canvas/AgentsLayer.svelte) selects and shows the layer it is on.
export function focusAgentNode(nid: string) {
  if (ed.S?.nodes[nid]) { select(nid); zoomCmd("selection"); }
}

// Listeners and initial state; ./index.ts runs each module's setup() once, in startup order.
export function setup() {
  setFollowAgent(ed.followAgent);
  followBtn.addEventListener("click", () => {
    setFollowAgent(!ed.followAgent);
    if (ed.followAgent) toast(`Following ${agentName(followedAgentId())} · Esc to stop`);
    else toast("Stopped following");
  });

  commentThreadEl.addEventListener("pointerdown", (e) => e.stopPropagation());
  commentThreadEl.addEventListener("wheel", (e) => e.stopPropagation());

  ed.renderRightPanels = () => {
    commentsPanelEl.hidden = ed.rightTab !== "comments";
    if (ed.rightTab === "comments") renderCommentsPanel();
  };
}
