<script lang="ts">
  // Pure Vector (=svg) Illustrations Playground Studio styled like Weft's Website Canvas + Right Toolkit Canvas Kit.
  import { onMount } from "svelte";
  import { toast } from "../../editor/core.ts";
  import { copyText } from "../../editor/inspector.ts";
  import { clamp } from "../../playground/brushes.ts";
  import { ellipsePathD, playground } from "../../playground/engine.ts";
  import { resolveSpecEndpoint } from "../../playground/artstruct.ts";
  import {
    VECTOR_CANVAS_KITS,
    VECTOR_COLOR_SWATCHES,
    VECTOR_MONO_SWATCHES,
    type ArtStructMassNode,
    type PlaygroundTool,
    type VectorStrokeItem,
  } from "../../playground/types.ts";
  import { playgroundSession } from "../../playground/session.ts";

  let active = $state(playgroundSession.active);
  let targetLayer = $state(playgroundSession.targetLayer);
  let followAgent = $state(playgroundSession.followAgent);
  let agentActivity = $state(playgroundSession.agentActivity);
  let touchedNodeIds = $state<string[]>(playgroundSession.touchedNodeIds);
  let snap = $state(playground.snapshot());

  let hostEl = $state<HTMLElement | null>(null);
  let svgStageEl = $state<SVGSVGElement | null>(null);
  let tip = $state<{ label: string; key: string; x: number; y: number } | null>(null);
  let tipTimer = 0;

  let spaceDown = false;
  let panning = false;
  let panStart = { x: 0, y: 0, panX: 0, panY: 0 };

  let freehandPts = $state<Array<{ x: number; y: number }>>([]);
  let penPts = $state<Array<{ x: number; y: number }>>([]);
  let boxDraft = $state<{ kind: "rect" | "ellipse"; x0: number; y0: number; x1: number; y1: number } | null>(null);
  let moveDrag = $state<{ id: string; lastX: number; lastY: number; moved: boolean } | null>(null);

  let customW = $state(600);
  let customH = $state(800);
  $effect(() => {
    customW = snap.width;
    customH = snap.height;
  });

  onMount(() => {
    const unsubEng = playground.onChange(() => {
      snap = playground.snapshot();
    });
    const unsubSess = playgroundSession.onChange(() => {
      const wasActive = active;
      active = playgroundSession.active;
      targetLayer = playgroundSession.targetLayer;
      followAgent = playgroundSession.followAgent;
      agentActivity = playgroundSession.agentActivity;
      touchedNodeIds = playgroundSession.touchedNodeIds;
      if (active && !wasActive) {
        requestAnimationFrame(() => {
          if (hostEl) playground.fitView(hostEl.clientWidth, hostEl.clientHeight);
        });
      }
    });
    playgroundSession.registerViewportProvider(() =>
      hostEl ? { width: hostEl.clientWidth, height: hostEl.clientHeight } : null,
    );
    return () => {
      unsubEng();
      unsubSess();
      playgroundSession.registerViewportProvider(null);
    };
  });

  const TOOLS: Array<{ id: PlaygroundTool; label: string; key: string; svg: string }> = [
    { id: "select", label: "Select & move path", key: "V", svg: "M3 2l9.5 4.6-4.1 1.6-1.6 4.1z" },
    { id: "hand", label: "Pan canvas", key: "H", svg: "M8 2.2v5.5M5.5 3.6v4.6M10.5 3.6v4.6M4 7.8v2.6a4 4 0 008 0V7.8" },
    { id: "pen", label: "Vector pen", key: "P", svg: "M12.5 2L14 3.5 9.5 11 3.5 12.5 5 6.5 12.5 2zM3.5 12.5L7.5 8.5" },
    { id: "pencil", label: "Freehand SVG path", key: "K", svg: "M10.8 2.8a1.5 1.5 0 012.1 2.1L5.6 12.2l-3.1.8.8-3.1zM9.5 4.1l2.4 2.4" },
    { id: "rect", label: "Rectangle", key: "R", svg: "M2.8 3.2h10.4v9.6H2.8z" },
    { id: "ellipse", label: "Ellipse / Circle", key: "O", svg: "M8 3.2a5 4.8 0 100 9.6 5 4.8 0 100-9.6z" },
    { id: "eyedropper", label: "Pick color", key: "I", svg: "M10.6 3.2l2.2 2.2-6.6 6.6-2.7.5.5-2.7 6.6-6.6zm-1.2-1l3.4 3.4" },
    { id: "eraser", label: "Delete shape", key: "E", svg: "M9.5 3l3.8 3.8-6 6H3.8l-1.1-1.1 6.8-8.7zm-4.2 9.8h7.5" },
  ];

  const KIT_GROUPS = $derived.by(() => {
    const groups = new Map<string, typeof VECTOR_CANVAS_KITS>();
    for (const k of VECTOR_CANVAS_KITS) {
      if (!groups.has(k.group)) groups.set(k.group, []);
      groups.get(k.group)!.push(k);
    }
    return [...groups.entries()];
  });

  function showTip(el: HTMLElement, label: string, key = "") {
    clearTimeout(tipTimer);
    tipTimer = window.setTimeout(() => {
      const r = el.getBoundingClientRect();
      tip = { label, key, x: r.right + 8, y: r.top + r.height * 0.5 };
    }, 280);
  }
  function hideTip() {
    clearTimeout(tipTimer);
    tip = null;
  }

  function canvasPointFromEvent(e: { clientX: number; clientY: number }) {
    if (!hostEl) return { x: 0, y: 0 };
    return playground.screenToCanvas(e.clientX, e.clientY, hostEl.getBoundingClientRect());
  }

  function hitShapeId(target: EventTarget | null): string | null {
    let el = target as Element | null;
    while (el && el !== svgStageEl) {
      const sid = el.getAttribute?.("data-shape-id");
      if (sid) return sid;
      el = el.parentElement;
    }
    return null;
  }

  function commitPenPath(closed: boolean) {
    if (penPts.length >= 2) {
      const segs = penPts.map((p, i) => `${i === 0 ? "M" : "L"}${Math.round(p.x * 100) / 100} ${Math.round(p.y * 100) / 100}`);
      if (closed && penPts.length >= 3) segs.push("Z");
      playground.addPathD(segs.join(" "), closed ? undefined : "none", closed);
    }
    penPts = [];
  }

  function onStagePointerDown(e: PointerEvent) {
    if (!hostEl) return;
    if (e.button === 1 || spaceDown || snap.tool === "hand") {
      e.preventDefault();
      panning = true;
      panStart = { x: e.clientX, y: e.clientY, panX: playground.panX, panY: playground.panY };
      hostEl.setPointerCapture(e.pointerId);
      return;
    }
    if (e.button !== 0 || snap.viewMode !== "artwork") return;

    const pt = canvasPointFromEvent(e);
    const hitId = hitShapeId(e.target);

    if (snap.tool === "eyedropper") {
      if (hitId) playground.pickStyleFromShape(hitId);
      return;
    }
    if (snap.tool === "eraser") {
      if (hitId) playground.deleteShape(hitId);
      return;
    }
    if (snap.tool === "select") {
      playground.selectShape(hitId);
      if (hitId) {
        moveDrag = { id: hitId, lastX: pt.x, lastY: pt.y, moved: false };
        hostEl.setPointerCapture(e.pointerId);
      }
      return;
    }
    if (snap.tool === "pen") {
      if (penPts.length >= 3) {
        const first = penPts[0];
        if (Math.hypot(pt.x - first.x, pt.y - first.y) <= 10 / snap.zoom) {
          commitPenPath(true);
          return;
        }
      }
      penPts = [...penPts, pt];
      return;
    }
    if (snap.tool === "pencil") {
      freehandPts = [pt];
      hostEl.setPointerCapture(e.pointerId);
      return;
    }
    if (snap.tool === "rect" || snap.tool === "ellipse") {
      boxDraft = { kind: snap.tool, x0: pt.x, y0: pt.y, x1: pt.x, y1: pt.y };
      hostEl.setPointerCapture(e.pointerId);
    }
  }

  function onStagePointerMove(e: PointerEvent) {
    if (panning) {
      playground.panX = panStart.panX + (e.clientX - panStart.x);
      playground.panY = panStart.panY + (e.clientY - panStart.y);
      snap = playground.snapshot();
      return;
    }
    const pt = canvasPointFromEvent(e);
    if (moveDrag) {
      const dx = pt.x - moveDrag.lastX;
      const dy = pt.y - moveDrag.lastY;
      if (Math.abs(dx) > 0.01 || Math.abs(dy) > 0.01) {
        moveDrag.lastX = pt.x;
        moveDrag.lastY = pt.y;
        moveDrag.moved = true;
        playground.translateShape(moveDrag.id, dx, dy, false);
      }
      return;
    }
    if (freehandPts.length) {
      freehandPts = [...freehandPts, pt];
      return;
    }
    if (boxDraft) {
      let x1 = pt.x;
      let y1 = pt.y;
      if (e.shiftKey) {
        const side = Math.max(Math.abs(x1 - boxDraft.x0), Math.abs(y1 - boxDraft.y0));
        x1 = boxDraft.x0 + Math.sign(x1 - boxDraft.x0 || 1) * side;
        y1 = boxDraft.y0 + Math.sign(y1 - boxDraft.y0 || 1) * side;
      }
      boxDraft = { ...boxDraft, x1, y1 };
    }
  }

  function onStagePointerUp(e: PointerEvent) {
    if (hostEl && hostEl.hasPointerCapture(e.pointerId)) {
      try { hostEl.releasePointerCapture(e.pointerId); } catch {}
    }
    if (panning) { panning = false; return; }
    if (moveDrag) {
      if (moveDrag.moved) playground.pushHistory();
      moveDrag = null;
      return;
    }
    if (freehandPts.length) {
      const pts = freehandPts;
      freehandPts = [];
      if (pts.length >= 2) playground.addFreehandPath(pts, false);
      return;
    }
    if (boxDraft) {
      const d = boxDraft;
      boxDraft = null;
      const x = Math.min(d.x0, d.x1);
      const y = Math.min(d.y0, d.y1);
      const w = Math.abs(d.x1 - d.x0);
      const h = Math.abs(d.y1 - d.y0);
      if (w >= 4 && h >= 4) {
        if (d.kind === "rect") {
          const rx = Math.round(x * 100) / 100;
          const ry = Math.round(y * 100) / 100;
          const rw = Math.round(w * 100) / 100;
          const rh = Math.round(h * 100) / 100;
          playground.addPathD(`M${rx} ${ry} H${rx + rw} V${ry + rh} H${rx} Z`, undefined, true);
        } else {
          playground.addPathD(ellipsePathD(x + w * 0.5, y + h * 0.5, w * 0.5, h * 0.5), undefined, true);
        }
      }
    }
  }

  function onWheel(e: WheelEvent) {
    e.preventDefault();
    const factor = e.deltaY < 0 ? 1.12 : 0.89;
    playground.zoom = clamp(playground.zoom * factor, 0.1, 8);
    snap = playground.snapshot();
  }

  function onKeyDown(e: KeyboardEvent) {
    if (!active) return;
    const tgt = e.target as HTMLElement | null;
    if (tgt && (tgt.tagName === "INPUT" || tgt.tagName === "TEXTAREA" || tgt.tagName === "SELECT")) return;
    if (e.code === "Space") { e.preventDefault(); spaceDown = true; return; }
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "z") {
      e.preventDefault();
      if (e.shiftKey) playground.redo();
      else playground.undo();
      return;
    }
    if (e.key === "Enter" && penPts.length >= 2) {
      e.preventDefault();
      commitPenPath(false);
      return;
    }
    if ((e.key === "Delete" || e.key === "Backspace") && snap.selectedShapeId) {
      e.preventDefault();
      playground.deleteShape(snap.selectedShapeId);
      return;
    }
    if (e.key === "Escape") {
      if (penPts.length) { penPts = []; return; }
      if (followAgent) { playgroundSession.setFollowAgent(false, true); return; }
      playground.selectShape(null);
      return;
    }
    const map: Record<string, PlaygroundTool> = {
      v: "select", h: "hand", p: "pen", k: "pencil", r: "rect", o: "ellipse", i: "eyedropper", e: "eraser",
    };
    const k = e.key.toLowerCase();
    if (!e.ctrlKey && !e.metaKey && map[k]) playground.setTool(map[k]);
  }

  function onKeyUp(e: KeyboardEvent) {
    if (e.code === "Space") spaceDown = false;
  }

  async function saveToStore() {
    try {
      const saved = await playground.saveToStore();
      if (saved) {
        toast(`Saved SVG "${saved.name}"`);
        window.weft?.events?.dispatchEvent(new Event("illustrations"));
      }
    } catch (err) {
      toast(err instanceof Error ? err.message : "Could not save vector");
    }
  }

  function copySvg() {
    copyText(playground.exportSvgMarkup(), "Copied <svg> markup");
  }

  function exportSvgFile() {
    const svg = playground.exportSvgMarkup();
    const blob = new Blob([svg], { type: "image/svg+xml;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = Object.assign(document.createElement("a"), {
      href: url,
      download: `${(snap.name || "vector").toLowerCase().replace(/[^a-z0-9]+/g, "-")}.svg`,
    });
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  const activeLayerObj = $derived(snap.layers.find((l) => l.id === snap.activeLayerId));
  const selectedShapeInfo = $derived.by(() => {
    if (!snap.selectedShapeId) return null as VectorStrokeItem | null;
    for (const l of snap.layers) {
      const s = l.strokes.find((st) => st.id === snap.selectedShapeId);
      if (s) return s;
    }
    return null;
  });

  const structureNodes = $derived.by(() => {
    const as = snap.artStruct;
    if (!as) return [] as ArtStructMassNode[];
    return [...(as.layout.groups || []), ...(as.layout.actors || [])].sort((a, b) => a.z - b.z);
  });

  const structureRays = $derived.by(() => {
    const as = snap.artStruct;
    if (!as) return [] as Array<{ id: string; x1: number; y1: number; x2: number; y2: number }>;
    const map = new Map<string, ArtStructMassNode>();
    for (const n of structureNodes) map.set(n.id, n);
    return (as.layout.vectors || []).flatMap((v) => {
      const p1 = resolveSpecEndpoint(v.from, map);
      const p2 = resolveSpecEndpoint(v.to, map);
      return p1 && p2 ? [{ id: v.id, x1: p1.x * snap.width, y1: p1.y * snap.height, x2: p2.x * snap.width, y2: p2.y * snap.height }] : [];
    });
  });

  let structDrag: { id: string; startX: number; startY: number; origX: number; origY: number } | null = null;
  function beginStructDrag(e: PointerEvent, n: ArtStructMassNode) {
    e.stopPropagation();
    (e.currentTarget as Element).setPointerCapture(e.pointerId);
    const pt = canvasPointFromEvent(e);
    structDrag = { id: n.id, startX: pt.x / snap.width, startY: pt.y / snap.height, origX: n.bounds.x, origY: n.bounds.y };
  }
  function moveStructDrag(e: PointerEvent) {
    if (!structDrag) return;
    e.stopPropagation();
    const pt = canvasPointFromEvent(e);
    playground.moveArtStructNode(structDrag.id, structDrag.origX + pt.x / snap.width - structDrag.startX, structDrag.origY + pt.y / snap.height - structDrag.startY, false);
  }
  function endStructDrag(e: PointerEvent) {
    if (!structDrag) return;
    e.stopPropagation();
    const cur = structDrag;
    structDrag = null;
    const pt = canvasPointFromEvent(e);
    playground.moveArtStructNode(cur.id, cur.origX + pt.x / snap.width - cur.startX, cur.origY + pt.y / snap.height - cur.startY, true);
  }
</script>

<svelte:window onkeydown={onKeyDown} onkeyup={onKeyUp} />

{#if active}
<section class="pg-app" id="playground-studio-root" aria-label="Vector SVG Playground">
  <header class="pg-topbar">
    <div class="file-head pg-file-head">
      <button type="button" class="icon-btn" data-pg-back title="Back" aria-label="Back" onclick={() => playgroundSession.close()}>
        <svg width="15" height="15" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M12.5 8h-9M7 4.5L3.5 8 7 11.5" /></svg>
      </button>
      <input class="pg-name-inp" aria-label="Vector name" value={snap.name} onchange={(e) => { playground.name = (e.currentTarget as HTMLInputElement).value; snap = playground.snapshot(); }} />
      <span class="pg-dim-pill">{snap.width}×{snap.height}</span>
    </div>

    <div class="top-tools pg-top-tools">
      <div class="tt-row">
        <div class="tt-group">
          <button type="button" class="tt" disabled={!snap.canUndo} aria-label="Undo" onpointerenter={(e) => showTip(e.currentTarget, "Undo", "Ctrl Z")} onpointerleave={hideTip} onclick={() => playground.undo()}>
            <svg viewBox="0 0 20 20" fill="none"><path d="M5.5 8.5h6.2a3.8 3.8 0 010 7.6H9" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/><path d="M8 5.5L4.8 8.5 8 11.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/></svg>
          </button>
          <button type="button" class="tt" disabled={!snap.canRedo} aria-label="Redo" onpointerenter={(e) => showTip(e.currentTarget, "Redo", "Ctrl Shift Z")} onpointerleave={hideTip} onclick={() => playground.redo()}>
            <svg viewBox="0 0 20 20" fill="none"><path d="M14.5 8.5H8.3a3.8 3.8 0 000 7.6H11" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/><path d="M12 5.5l3.2 3-3.2 3" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/></svg>
          </button>
        </div>

        <div class="tt-group">
          <button type="button" class="tt" class:on={snap.monochrome} aria-label="Toggle Monochrome Ink" onpointerenter={(e) => showTip(e.currentTarget, snap.monochrome ? "Switch to Color Vector" : "Convert to Monochrome Ink")} onpointerleave={hideTip} onclick={() => playground.setMonochrome(!snap.monochrome)}>
            <svg viewBox="0 0 20 20" fill="none"><circle cx="10" cy="10" r="6" stroke="currentColor" stroke-width="1.5"/><path d="M10 4a6 6 0 010 12V4z" fill="currentColor"/></svg>
          </button>
          <button type="button" class="tt" aria-label="Copy SVG" onpointerenter={(e) => showTip(e.currentTarget, "Copy =svg")} onpointerleave={hideTip} onclick={copySvg}>
            <svg viewBox="0 0 20 20" fill="none"><rect x="7" y="7" width="8.5" height="8.5" rx="1.8" stroke="currentColor" stroke-width="1.4"/><path d="M4.5 13V5.8A1.8 1.8 0 016.3 4H13.5" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"/></svg>
          </button>
        </div>
      </div>
    </div>

    <div class="top-actions pg-top-actions">
      <button
        type="button"
        id="pg-follow-agent-btn"
        class="btn-top pg-follow-btn"
        class:follow-on={followAgent}
        aria-pressed={followAgent}
        style="--pg-follow-color:{agentActivity?.agentColor || '#7c3aed'}"
        title={followAgent ? "Following agent in Vector Studio (Esc to stop)" : "Follow agent SVG edits live"}
        onclick={() => playgroundSession.setFollowAgent(!followAgent, true)}
      >
        <svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="2.2"/><path d="M2.2 8s2.3-4.2 5.8-4.2S13.8 8 13.8 8s-2.3 4.2-5.8 4.2S2.2 8 2.2 8z"/></svg>
        <span>{followAgent ? "Following" : "Follow"}</span>
      </button>
      <button type="button" class="btn-top icon" title="Export .svg file" aria-label="Export SVG" onclick={exportSvgFile}>
        <svg width="15" height="15" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M8 2.5v7.5M5 7l3 3 3-3M3 12.5h10" /></svg>
      </button>
      {#if targetLayer}
        <button type="button" class="btn-top primary" onclick={() => void playgroundSession.applyToWebsiteLayer()}>Apply</button>
      {:else}
        <button type="button" class="btn-top primary" data-pg-save disabled={snap.saving} onclick={() => void saveToStore()}>
          {snap.saving ? "Saving…" : "Save"}
        </button>
      {/if}
    </div>
  </header>

  <aside class="panel pg-left" aria-label="Vector Layers & Paths">
    <div class="left-section" style="flex:1;min-height:0;display:flex;flex-direction:column">
      <div class="section-title">
        <span>Vector Layers</span>
        <button type="button" class="icon-btn" title="New vector layer" aria-label="New vector layer" onclick={() => playground.addLayer()}>
          <svg width="12" height="12" viewBox="0 0 16 16" fill="none"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/></svg>
        </button>
      </div>

      <div class="pg-layer-list">
        {#each [...snap.layers].reverse() as l (l.id)}
          <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
          <div class="row pg-lrow" class:sel={l.id === snap.activeLayerId} onclick={() => { playground.activeLayerId = l.id; snap = playground.snapshot(); }}>
            <button type="button" class="pg-leye" class:off={!l.visible} title="Toggle visibility" aria-label="Toggle visibility" onclick={(e) => { e.stopPropagation(); playground.updateLayer(l.id, { visible: !l.visible }); }}>
              <svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4"><path d="M1.5 8s2.5-4.5 6.5-4.5S14.5 8 14.5 8 12 12.5 8 12.5 1.5 8 1.5 8z"/><circle cx="8" cy="8" r="1.8"/></svg>
            </button>
            <span class="ic"><svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4"><path d="M3 13C5 5 11 11 13 3"/></svg></span>
            <span class="nm">{l.name} ({l.strokes.length})</span>
            <span class="pg-lbadges" onclick={(e) => e.stopPropagation()}>
              <button type="button" class="icon-btn pg-lbtn" title="Duplicate" aria-label="Duplicate" onclick={() => playground.duplicateLayer(l.id)}>
                <svg width="11" height="11" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4"><rect x="5" y="5" width="8.5" height="8.5" rx="1.5"/><path d="M3 10.5V3.8A1.3 1.3 0 014.3 2.5h6.7"/></svg>
              </button>
              {#if snap.layers.length > 1}
                <button type="button" class="icon-btn pg-lbtn" title="Delete layer" aria-label="Delete layer" onclick={() => playground.deleteLayer(l.id)}>
                  <svg width="11" height="11" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7"/></svg>
                </button>
              {/if}
            </span>
          </div>
          {#if l.id === snap.activeLayerId && l.strokes.length}
            <div class="pg-shapes-sub">
              {#each [...l.strokes].reverse() as st (st.id)}
                <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
                <div class="row pg-srow" class:sel={st.id === snap.selectedShapeId} onclick={() => playground.selectShape(st.id)}>
                  <span class="pg-shape-sw" style="background:{st.fill === 'none' ? st.stroke : st.fill}"></span>
                  <span class="nm">{st.name || "Path"}</span>
                  <button type="button" class="icon-btn pg-lbtn" title="Delete path" aria-label="Delete path" onclick={(e) => { e.stopPropagation(); playground.deleteShape(st.id); }}>
                    <svg width="10" height="10" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7"/></svg>
                  </button>
                </div>
              {/each}
            </div>
          {/if}
        {/each}
      </div>
    </div>
  </aside>

  <nav class="stage-dock" aria-label="Vector Tools">
    {#each TOOLS as t, idx (t.id)}
      {#if idx === 2 || idx === 6}<div class="rail-sep"></div>{/if}
      <button type="button" class="dock-tool" class:on={snap.tool === t.id} data-pg-tool={t.id} aria-label={t.label} onpointerenter={(e) => showTip(e.currentTarget, t.label, t.key)} onpointerleave={hideTip} onclick={() => playground.setTool(t.id)}>
        <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d={t.svg} /></svg>
      </button>
    {/each}
    <div class="rail-sep"></div>
    <div class="pg-rail-sw" title="Fill / Stroke colors">
      <div class="pg-sw-sec" style="border-color:{snap.strokeColor === 'none' ? 'var(--line-3)' : snap.strokeColor}"></div>
      <div class="pg-sw-pri" style="background:{snap.fillColor === 'none' ? '#ffffff' : snap.fillColor}"></div>
    </div>
  </nav>

  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <main class="pg-stage" class:following={followAgent} style="--pg-follow-color:{agentActivity?.agentColor || '#7c3aed'};cursor:{snap.tool === 'hand' ? 'grab' : snap.tool === 'select' ? 'default' : 'crosshair'}" bind:this={hostEl} onpointerdown={onStagePointerDown} onpointermove={onStagePointerMove} onpointerup={onStagePointerUp} onwheel={onWheel}>
    <div class="pg-board-wrap" style="width:{snap.width}px;height:{snap.height}px;transform:translate(-50%,-50%) translate({snap.panX}px,{snap.panY}px) scale({snap.zoom})">
      {#if snap.bg === "transparent"}
        <div class="pg-checker"></div>
      {/if}

      {#if snap.viewMode === "structure" && snap.artStruct}
        <svg class="pg-as-overlay" viewBox="0 0 {snap.width} {snap.height}" onpointermove={moveStructDrag} onpointerup={endStructDrag}>
          <rect width={snap.width} height={snap.height} fill={snap.bg === "transparent" ? "#ffffff" : snap.bg} opacity="0.92" />
          <defs>
            <marker id="pg-as-arr" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
              <path d="M 0 1 L 10 5 L 0 9 z" fill="#3b66f5" />
            </marker>
          </defs>
          {#each structureNodes as n (n.id)}
            {@const focal = n.id === snap.artStruct.intent.climaxNode}
            {@const col = focal ? "#e0533c" : n.kind === "actor" ? "#3b66f5" : "#475569"}
            <rect
              data-as-handle={n.id}
              x={n.bounds.x * snap.width}
              y={n.bounds.y * snap.height}
              width={n.bounds.w * snap.width}
              height={n.bounds.h * snap.height}
              rx={6 / snap.zoom}
              fill="rgba(59,102,245,0.06)"
              stroke={col}
              stroke-width={(focal ? 2.5 : 1.6) / snap.zoom}
              style="cursor:grab;pointer-events:all"
              onpointerdown={(e) => beginStructDrag(e, n)}
            />
            <text x={n.bounds.x * snap.width + 8 / snap.zoom} y={n.bounds.y * snap.height + 18 / snap.zoom} fill={col} font-family="ui-monospace,monospace" font-size={12 / snap.zoom} font-weight="700">z{n.z} · {Math.round(n.contrastBudget * 100)}%</text>
          {/each}
          {#each structureRays as ray (ray.id)}
            <line x1={ray.x1} y1={ray.y1} x2={ray.x2} y2={ray.y2} stroke="#3b66f5" stroke-width={2 / snap.zoom} stroke-dasharray="{7 / snap.zoom} {4 / snap.zoom}" marker-end="url(#pg-as-arr)" />
          {/each}
        </svg>
      {:else if snap.viewMode === "value" && snap.valueSvg}
        <!-- eslint-disable-next-line svelte/no-at-html-tags -->
        <div class="pg-val-wrap">{@html snap.valueSvg}</div>
      {:else}
        <svg
          bind:this={svgStageEl}
          class="pg-svg-stage"
          xmlns="http://www.w3.org/2000/svg"
          viewBox="0 0 {snap.width} {snap.height}"
          width={snap.width}
          height={snap.height}
        >
          {#if snap.bg && snap.bg !== "transparent"}
            <rect width={snap.width} height={snap.height} fill={snap.bg} />
          {/if}
          {#if snap.legacyCompositeUrl}
            <image href={snap.legacyCompositeUrl} width={snap.width} height={snap.height} preserveAspectRatio="xMidYMid meet" />
          {/if}
          {#each snap.layers as l (l.id)}
            {#if l.visible}
              <g opacity={l.opacity}>
                {#each l.strokes as st (st.id)}
                  <path
                    data-shape-id={st.id}
                    d={st.d}
                    fill={st.fill || "none"}
                    fill-rule={st.fillRule === "evenodd" ? "evenodd" : "nonzero"}
                    stroke={st.stroke && st.stroke !== "none" && st.strokeWidth > 0 ? st.stroke : "none"}
                    stroke-width={st.strokeWidth || 0}
                    stroke-linecap={st.strokeLinecap || "round"}
                    stroke-linejoin="round"
                    opacity={st.opacity ?? 1}
                    transform={st.tx || st.ty ? `translate(${st.tx ?? 0} ${st.ty ?? 0})` : undefined}
                    style="cursor:{snap.tool === 'select' ? 'move' : snap.tool === 'eraser' ? 'pointer' : 'inherit'}"
                  />
                  {#if st.id === snap.selectedShapeId}
                    <path
                      d={st.d}
                      fill="none"
                      stroke="#3b66f5"
                      stroke-width={1.5 / snap.zoom}
                      stroke-dasharray="{4 / snap.zoom} {3 / snap.zoom}"
                      transform={st.tx || st.ty ? `translate(${st.tx ?? 0} ${st.ty ?? 0})` : undefined}
                      pointer-events="none"
                    />
                  {/if}
                {/each}
              </g>
            {/if}
          {/each}

          {#if freehandPts.length >= 2}
            <polyline
              points={freehandPts.map((p) => `${p.x},${p.y}`).join(" ")}
              fill="none"
              stroke={snap.strokeColor === "none" ? "#111111" : snap.strokeColor}
              stroke-width={Math.max(1, snap.strokeWidth)}
              stroke-linecap="round"
              stroke-linejoin="round"
              pointer-events="none"
            />
          {/if}

          {#if penPts.length >= 1}
            <polyline
              points={penPts.map((p) => `${p.x},${p.y}`).join(" ")}
              fill="none"
              stroke="#3b66f5"
              stroke-width={1.8 / snap.zoom}
              pointer-events="none"
            />
            {#each penPts as p, i (i)}
              <circle cx={p.x} cy={p.y} r={(i === 0 ? 4.5 : 3.2) / snap.zoom} fill={i === 0 ? "#3b66f5" : "#ffffff"} stroke="#3b66f5" stroke-width={1.5 / snap.zoom} pointer-events="none" />
            {/each}
          {/if}

          {#if boxDraft}
            {@const bx = Math.min(boxDraft.x0, boxDraft.x1)}
            {@const by = Math.min(boxDraft.y0, boxDraft.y1)}
            {@const bw = Math.abs(boxDraft.x1 - boxDraft.x0)}
            {@const bh = Math.abs(boxDraft.y1 - boxDraft.y0)}
            {#if boxDraft.kind === "rect"}
              <rect x={bx} y={by} width={bw} height={bh} fill={snap.fillColor === "none" ? "none" : snap.fillColor} fill-opacity="0.35" stroke="#3b66f5" stroke-width={1.5 / snap.zoom} pointer-events="none" />
            {:else}
              <ellipse cx={bx + bw * 0.5} cy={by + bh * 0.5} rx={bw * 0.5} ry={bh * 0.5} fill={snap.fillColor === "none" ? "none" : snap.fillColor} fill-opacity="0.35" stroke="#3b66f5" stroke-width={1.5 / snap.zoom} pointer-events="none" />
            {/if}
          {/if}
        </svg>
      {/if}

      {#if touchedNodeIds.length && snap.artStruct}
        {@const touchedNodes = structureNodes.filter((n) => touchedNodeIds.includes(n.id))}
        {#if touchedNodes.length}
          <svg class="pg-agent-overlay" viewBox="0 0 {snap.width} {snap.height}">
            {#each touchedNodes as tn (tn.id)}
              <rect
                x={tn.bounds.x * snap.width}
                y={tn.bounds.y * snap.height}
                width={tn.bounds.w * snap.width}
                height={tn.bounds.h * snap.height}
                rx={6 / snap.zoom}
                fill="none"
                stroke={agentActivity?.agentColor || "#7c3aed"}
                stroke-width={2.4 / snap.zoom}
                stroke-dasharray="{7 / snap.zoom} {4 / snap.zoom}"
              />
              <rect
                x={tn.bounds.x * snap.width}
                y={Math.max(4, tn.bounds.y * snap.height - 20 / snap.zoom)}
                width={(tn.id.length * 7 + 22) / snap.zoom}
                height={18 / snap.zoom}
                rx={4 / snap.zoom}
                fill={agentActivity?.agentColor || "#7c3aed"}
              />
              <text
                x={tn.bounds.x * snap.width + 7 / snap.zoom}
                y={Math.max(15 / snap.zoom, tn.bounds.y * snap.height - 7 / snap.zoom)}
                fill="#ffffff"
                font-family="ui-monospace,monospace"
                font-size={10.5 / snap.zoom}
                font-weight="600"
              >{agentActivity?.agentName || "Agent"} · {tn.id}</text>
            {/each}
          </svg>
        {/if}
      {/if}
    </div>

    {#if agentActivity}
      <button
        type="button"
        class="pg-agent-pill"
        class:following={followAgent}
        style="--pg-follow-color:{agentActivity.agentColor}"
        title="{agentActivity.agentName} · {agentActivity.tool} ({agentActivity.illustrationName})"
        onpointerdown={(e) => e.stopPropagation()}
        onclick={() => playgroundSession.setFollowAgent(!followAgent, true)}
      >
        <span class="pg-agent-dot" style="background:{agentActivity.agentColor}">{agentActivity.agentName.trim()[0]?.toUpperCase() || "A"}</span>
        <span class="pg-agent-lbl">{agentActivity.agentName} · {agentActivity.tool}</span>
      </button>
    {/if}

    {#if penPts.length >= 2}
      <div class="pg-pen-pill" onpointerdown={(e) => e.stopPropagation()}>
        <span>{penPts.length} pts</span>
        <button type="button" onclick={() => commitPenPath(false)}>Open path</button>
        {#if penPts.length >= 3}<button type="button" onclick={() => commitPenPath(true)}>Close</button>{/if}
      </div>
    {/if}
  </main>

  <div class="stage-hud-bar pg-hud" role="toolbar" aria-label="Vector canvas viewport">
    <div class="stage-hud-pill">
      <button type="button" class="hud-btn" onclick={() => hostEl && playground.fitView(hostEl.clientWidth, hostEl.clientHeight)}>Fit</button>
      <span class="hud-sep"></span>
      <button type="button" class="hud-btn" onclick={() => { playground.zoom = clamp(playground.zoom * 0.85, 0.1, 8); snap = playground.snapshot(); }}>−</button>
      <span class="hud-btn hud-zoom">{Math.round(snap.zoom * 100)}%</span>
      <button type="button" class="hud-btn" onclick={() => { playground.zoom = clamp(playground.zoom * 1.18, 0.1, 8); snap = playground.snapshot(); }}>+</button>
    </div>
    {#if snap.artStruct}
      <div class="stage-hud-pill">
        <div class="seg pg-view-seg" role="group" aria-label="Canvas view mode">
          {#each [["artwork", "Art"], ["value", "Value"], ["structure", "Struct"]] as const as [vm, lbl] (vm)}
            <button type="button" class:on={snap.viewMode === vm} data-pg-view={vm} onclick={() => playground.setViewMode(vm)}>{lbl}</button>
          {/each}
        </div>
      </div>
    {/if}
  </div>

  <aside class="panel pg-right" aria-label="Vector Canvas Kit & Appearance Toolkit">
    <div class="pg-insp">
      <section class="sec">
        <div class="sec-h"><span>Canvas Kit</span><span class="sec-meta">{snap.width}×{snap.height}</span></div>
        <label class="fld wide" style="margin-bottom:6px">
          <span>Kit</span>
          <select
            class="pg-sel"
            aria-label="Canvas Kit"
            value={snap.kitId}
            onchange={(e) => {
              playground.applyCanvasKit((e.currentTarget as HTMLSelectElement).value);
              requestAnimationFrame(() => { if (hostEl) playground.fitView(hostEl.clientWidth, hostEl.clientHeight); });
            }}
          >
            {#each KIT_GROUPS as [grp, list] (grp)}
              <optgroup label={grp}>
                {#each list as k (k.id)}
                  <option value={k.id}>{k.label}</option>
                {/each}
              </optgroup>
            {/each}
            <option value="custom">Custom ({snap.width}×{snap.height})</option>
          </select>
        </label>
        <div class="pg-dim-row">
          <label class="fld"><span>W</span><input class="pg-num" type="number" min="64" max="8192" bind:value={customW} onchange={() => playground.setDimensions(customW, customH)}></label>
          <label class="fld"><span>H</span><input class="pg-num" type="number" min="64" max="8192" bind:value={customH} onchange={() => playground.setDimensions(customW, customH)}></label>
          <button type="button" class="icon-btn" title="Swap width and height" aria-label="Swap dimensions" onclick={() => playground.swapDimensions()}>
            <svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M4 11V4M4 4L2 6M4 4l2 2M12 5v7M12 12l-2-2M12 12l2-2"/></svg>
          </button>
        </div>
        <div class="pg-bg-row">
          <span class="pg-bg-lbl">Backdrop</span>
          <div class="pg-bg-pills">
            {#each [["transparent", "None"], ["#ffffff", "White"], ["#fbfaf6", "Ivory"], ["#111318", "Dark"]] as const as [val, lbl] (val)}
              <button type="button" class="chip" class:on={snap.bg === val} onclick={() => playground.setBg(val)}>{lbl}</button>
            {/each}
          </div>
        </div>
      </section>

      <section class="sec">
        <div class="sec-h"><span>Color Mode</span><span class="sec-meta">{snap.monochrome ? "Mono Ink" : "Color SVG"}</span></div>
        <div class="seg" role="group" aria-label="Vector Color Mode" style="width:100%">
          <button type="button" class:on={!snap.monochrome} onclick={() => playground.setMonochrome(false)}>With Color</button>
          <button type="button" class:on={snap.monochrome} onclick={() => playground.setMonochrome(true)}>Mono (Ink)</button>
        </div>
      </section>

      <section class="sec">
        <div class="sec-h"><span>Fill &amp; Stroke</span></div>
        <div class="grid2">
          <label class="fld" title="Fill color">
            <span class="pg-dot-sm" style="background:{snap.fillColor === 'none' ? 'transparent' : snap.fillColor}"></span>
            <input value={snap.fillColor} aria-label="Fill color" onchange={(e) => playground.setFillColor((e.currentTarget as HTMLInputElement).value)} />
          </label>
          <button type="button" class="btn subtle" onclick={() => playground.setFillColor(snap.fillColor === "none" ? (snap.monochrome ? "#111111" : "#4f46e5") : "none")}>
            {snap.fillColor === "none" ? "Enable Fill" : "No Fill"}
          </button>
        </div>
        <div class="grid2" style="margin-top:5px">
          <label class="fld" title="Stroke color">
            <span class="pg-dot-sm" style="background:{snap.strokeColor === 'none' ? 'transparent' : snap.strokeColor}"></span>
            <input value={snap.strokeColor} aria-label="Stroke color" onchange={(e) => playground.setStrokeColor((e.currentTarget as HTMLInputElement).value)} />
          </label>
          <button type="button" class="btn subtle" onclick={() => playground.setStrokeColor(snap.strokeColor === "none" ? "#111111" : "none")}>
            {snap.strokeColor === "none" ? "Add Ink Stroke" : "No Stroke"}
          </button>
        </div>
        <div class="grid2" style="margin-top:5px">
          <label class="fld"><span>Width</span><input class="pg-num" type="number" min="0" max="64" step="0.5" value={snap.strokeWidth} oninput={(e) => playground.setStrokeWidth(Number((e.currentTarget as HTMLInputElement).value || 0))}><span class="unit">px</span></label>
          <label class="fld"><span>Opac</span><input class="pg-num" type="number" min="5" max="100" value={Math.round(snap.opacity * 100)} oninput={(e) => playground.setOpacity(Number((e.currentTarget as HTMLInputElement).value || 100) / 100)}><span class="unit">%</span></label>
        </div>
        <div class="grid2" style="margin-top:5px">
          <label class="fld">
            <span>Cap</span>
            <select class="pg-sel" value={snap.strokeLinecap} onchange={(e) => playground.setStrokeLinecap((e.currentTarget as HTMLSelectElement).value as "round" | "butt" | "square")}>
              <option value="round">Round</option>
              <option value="butt">Flat</option>
              <option value="square">Square</option>
            </select>
          </label>
          <label class="fld">
            <span>Rule</span>
            <select class="pg-sel" value={snap.fillRule} onchange={(e) => playground.setFillRule((e.currentTarget as HTMLSelectElement).value as "evenodd" | "nonzero")}>
              <option value="evenodd">Even-Odd</option>
              <option value="nonzero">Non-Zero</option>
            </select>
          </label>
        </div>

        <div class="pg-pal-grid" style="margin-top:8px">
          {#each (snap.monochrome ? VECTOR_MONO_SWATCHES : VECTOR_COLOR_SWATCHES) as sw (sw)}
            <button type="button" class="pg-pal-chip" class:on={snap.fillColor === sw} style="background:{sw}" aria-label={sw} onclick={() => playground.setFillColor(sw)}></button>
          {/each}
        </div>
      </section>

      {#if selectedShapeInfo}
        <section class="sec">
          <div class="sec-h"><span>Selected Shape</span><span class="sec-meta">{selectedShapeInfo.name || "Path"}</span></div>
          <div class="grid2">
            <button type="button" class="btn subtle" onclick={() => playground.moveShapeOrder(selectedShapeInfo.id, "front")}>Bring Front</button>
            <button type="button" class="btn subtle" onclick={() => playground.moveShapeOrder(selectedShapeInfo.id, "back")}>Send Back</button>
          </div>
          <div class="grid2" style="margin-top:5px">
            <button type="button" class="btn subtle" onclick={() => playground.duplicateShape(selectedShapeInfo.id)}>Duplicate</button>
            <button type="button" class="btn subtle" onclick={() => playground.deleteShape(selectedShapeInfo.id)}>Delete</button>
          </div>
        </section>
      {/if}
    </div>
  </aside>
</section>
{/if}

{#if tip}
  <div class="tt-tip" role="tooltip" style="left:{tip.x}px;top:{tip.y}px">{tip.label}{#if tip.key}<kbd>{tip.key}</kbd>{/if}</div>
{/if}

<style>
  .pg-app {
    position: fixed; inset: var(--tabbar-h) 0 0 0; z-index: 42;
    display: grid;
    grid-template-columns: 248px 44px minmax(0, 1fr) 288px;
    grid-template-rows: 52px minmax(0, 1fr) 44px;
    background: var(--panel);
  }
  .pg-topbar {
    grid-column: 1 / -1; grid-row: 1;
    display: grid; grid-template-columns: subgrid; align-items: stretch;
    background: var(--stage); border-bottom: 1px solid var(--line);
  }
  .pg-file-head { grid-column: 1; padding: 0 10px; background: var(--panel); border-right: 1px solid var(--line); display: flex; align-items: center; gap: 4px; min-width: 0; }
  .pg-top-tools { grid-column: 2 / span 2; }
  .pg-top-actions { grid-column: 4; padding: 0 12px; background: var(--panel); border-left: 1px solid var(--line); }
  .pg-name-inp { flex: 1; min-width: 0; border: 0; background: transparent; font: inherit; font-weight: 600; font-size: 13px; color: var(--text); padding: 4px 6px; border-radius: 6px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .pg-name-inp:hover, .pg-name-inp:focus { background: var(--fill); outline: none; }
  .pg-dim-pill { font-family: var(--font-mono); font-size: 10.5px; color: var(--muted); background: var(--fill); border: 1px solid var(--line); border-radius: 6px; padding: 2px 6px; flex-shrink: 0; }
  .tt.on { background: var(--accent-fill); color: var(--accent-text); }

  .pg-left { grid-column: 1; grid-row: 2 / span 2; border-right: 1px solid var(--line); padding: 12px 10px; gap: 10px; min-width: 0; overflow: hidden; display: flex; flex-direction: column; }
  .pg-layer-list { flex: 1; min-height: 0; overflow: auto; display: flex; flex-direction: column; gap: 1px; margin: 2px -2px 0; padding: 0 2px; }
  .pg-lrow .pg-leye { width: 18px; height: 18px; display: grid; place-items: center; background: none; border: 0; color: var(--muted); cursor: pointer; padding: 0; flex-shrink: 0; }
  .pg-lrow .pg-leye.off { opacity: 0.35; }
  .pg-lbadges { display: inline-flex; align-items: center; gap: 2px; margin-left: auto; flex-shrink: 0; }
  .pg-lbtn { width: 20px; height: 20px; opacity: 0; }
  .pg-lrow:hover .pg-lbtn, .pg-lrow.sel .pg-lbtn, .pg-srow:hover .pg-lbtn, .pg-srow.sel .pg-lbtn { opacity: 1; }
  .pg-lrow .nm, .pg-srow .nm { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .pg-shapes-sub { display: flex; flex-direction: column; gap: 1px; padding-left: 16px; margin-bottom: 4px; }
  .pg-srow { height: 24px; font-size: 11.5px; }
  .pg-shape-sw { width: 10px; height: 10px; border-radius: 3px; border: 1px solid rgba(15, 23, 42, 0.18); flex-shrink: 0; }

  .stage-dock { grid-column: 2; grid-row: 2 / span 2; }
  .pg-rail-sw { position: relative; width: 26px; height: 26px; margin-top: 2px; }
  .pg-sw-pri, .pg-sw-sec { position: absolute; width: 17px; height: 17px; border-radius: 5px; box-shadow: 0 0 0 1px var(--line-3); }
  .pg-sw-pri { left: 0; top: 0; z-index: 2; border: 1.5px solid #fff; }
  .pg-sw-sec { right: 0; bottom: 0; border: 2px solid #111; background: var(--panel); }

  .pg-stage {
    grid-column: 3; grid-row: 2; position: relative; overflow: hidden;
    background-color: var(--stage);
    background-image: radial-gradient(rgba(15, 23, 42, 0.09) 1px, transparent 1px);
    background-size: 20px 20px;
    touch-action: none;
  }
  .pg-stage.following { box-shadow: inset 0 0 0 2px color-mix(in srgb, var(--pg-follow-color, #7c3aed) 65%, transparent); }
  .pg-board-wrap { position: absolute; left: 50%; top: 50%; transform-origin: center center; box-shadow: 0 1px 3px rgba(15, 23, 42, 0.08), 0 12px 32px rgba(15, 23, 42, 0.12); }
  .pg-checker { position: absolute; inset: 0; background-image: linear-gradient(45deg, #f3f5f8 25%, transparent 25%), linear-gradient(-45deg, #f3f5f8 25%, transparent 25%), linear-gradient(45deg, transparent 75%, #f3f5f8 75%), linear-gradient(-45deg, transparent 75%, #f3f5f8 75%); background-size: 20px 20px; background-position: 0 0, 0 10px, 10px -10px, -10px 0; background-color: #ffffff; }
  .pg-svg-stage, .pg-as-overlay, .pg-agent-overlay, .pg-val-wrap { position: absolute; inset: 0; width: 100%; height: 100%; display: block; }
  .pg-agent-overlay { pointer-events: none; z-index: 9; }
  .pg-val-wrap :global(svg) { width: 100%; height: 100%; display: block; }
  .pg-pen-pill { position: absolute; bottom: 12px; left: 50%; transform: translateX(-50%); background: var(--panel); border: 1px solid var(--line-2); border-radius: 999px; padding: 3px 10px; display: flex; align-items: center; gap: 6px; font-size: 11.5px; box-shadow: var(--shadow-island); }
  .pg-pen-pill button { border: 0; background: var(--accent-fill); color: var(--accent-text); border-radius: 999px; padding: 2px 8px; font-size: 11px; font-weight: 600; cursor: pointer; }

  .pg-hud { grid-column: 3; grid-row: 3; }
  .pg-view-seg { height: 26px; padding: 2px; width: auto; }
  .pg-view-seg button { padding: 0 8px; font-size: 11px; height: 22px; }

  .pg-right { grid-column: 4; grid-row: 2 / span 2; border-left: 1px solid var(--line); min-height: 0; overflow: hidden; }
  .pg-insp { flex: 1; min-height: 0; overflow-y: auto; padding-bottom: 16px; }
  .pg-right .sec { padding: 10px 12px; border-bottom: 1px solid var(--fill-2); }
  .pg-right .sec:last-child { border-bottom: 0; }
  .pg-right .grid2 { gap: 6px; }
  .pg-right .fld { gap: 5px; padding: 0 7px; font-size: 12px; min-width: 0; }
  .pg-right .fld > span { font-size: 11px; }
  .pg-right .fld .unit { font-size: 10.5px; color: var(--muted); flex-shrink: 0; }
  .pg-right .btn { height: 30px; min-width: 0; padding: 0 8px; font-size: 12px; justify-content: center; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .pg-dim-row { display: grid; grid-template-columns: 1fr 1fr auto; gap: 6px; align-items: center; }
  .pg-bg-row { display: flex; align-items: center; justify-content: space-between; gap: 6px; margin-top: 8px; }
  .pg-bg-lbl { font-size: 11px; color: var(--muted); }
  .pg-bg-pills { display: flex; gap: 4px; flex-wrap: wrap; }
  .pg-num { appearance: textfield; -moz-appearance: textfield; text-align: right; }
  .pg-num::-webkit-outer-spin-button, .pg-num::-webkit-inner-spin-button { -webkit-appearance: none; margin: 0; }
  .pg-sel { min-width: 0; flex: 1; height: 100%; font-family: var(--font-sans); font-size: 11.5px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .sec-meta { font-size: 11px; font-weight: 500; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 120px; }
  .pg-dot-sm { width: 13px; height: 13px; border-radius: 4px; border: 1px solid var(--line-3); flex-shrink: 0; }
  .pg-pal-grid { display: grid; grid-template-columns: repeat(8, 1fr); gap: 4px; }
  .pg-pal-chip { aspect-ratio: 1; border-radius: 5px; border: 1px solid rgba(15, 23, 42, 0.14); cursor: pointer; padding: 0; }
  .pg-pal-chip.on { outline: 2px solid var(--accent); outline-offset: 1px; }

  .pg-follow-btn { display: inline-flex; align-items: center; gap: 5px; height: 28px; padding: 0 9px; font-size: 12px; font-weight: 500; border-radius: 7px; white-space: nowrap; }
  .pg-follow-btn.follow-on { background: color-mix(in srgb, var(--pg-follow-color, #7c3aed) 14%, transparent); color: var(--pg-follow-color, #7c3aed); border-color: color-mix(in srgb, var(--pg-follow-color, #7c3aed) 45%, transparent); }
  .pg-agent-pill { position: absolute; top: 12px; right: 12px; z-index: 12; display: inline-flex; align-items: center; gap: 6px; height: 28px; padding: 0 10px 0 4px; border-radius: 999px; border: 1px solid var(--line-2); background: var(--panel); color: var(--text); font-size: 11.5px; font-weight: 500; cursor: pointer; box-shadow: var(--shadow-island); max-width: 240px; }
  .pg-agent-pill.following { border-color: var(--pg-follow-color, #7c3aed); }
  .pg-agent-dot { width: 20px; height: 20px; border-radius: 999px; color: #fff; font-size: 10.5px; font-weight: 700; display: grid; place-items: center; flex-shrink: 0; }
  .pg-agent-lbl { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-family: var(--font-mono); font-size: 10.5px; }
</style>
