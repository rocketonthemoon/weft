<script lang="ts">
  // Dedicated Illustrations Playground Studio styled with Weft's native canvas architecture & tokens.
  import { onMount } from "svelte";
  import { toast } from "../../editor/core.ts";
  import { playground, type PlaygroundLayer } from "../../playground/engine.ts";
  import { resolveSpecEndpoint } from "../../playground/artstruct.ts";
  import { hsvToRgb, rgbToHex, rgbToHsv, hexToRgb, clamp } from "../../playground/brushes.ts";
  import {
    BRUSH_PRESETS,
    CANVAS_PRESETS,
    RENAISSANCE_PALETTE,
    type ArtStructMassNode,
    type BlendMode,
    type PlaygroundTool,
  } from "../../playground/types.ts";
  import { playgroundSession } from "../../playground/session.ts";

  let active = $state(playgroundSession.active);
  let targetLayer = $state(playgroundSession.targetLayer);
  let followAgent = $state(playgroundSession.followAgent);
  let agentActivity = $state(playgroundSession.agentActivity);
  let touchedNodeIds = $state<string[]>(playgroundSession.touchedNodeIds);
  let snap = $state(playground.snapshot());

  let hostEl = $state<HTMLElement | null>(null);
  let displayCanvas = $state<HTMLCanvasElement | null>(null);
  let svBoxEl = $state<HTMLDivElement | null>(null);

  let showRefWin = $state(false);
  let showPresetMenu = $state(false);
  let cursorPt = $state<{ x: number; y: number; visible: boolean }>({ x: 0, y: 0, visible: false });
  let tip = $state<{ label: string; key: string; x: number; y: number } | null>(null);
  let tipTimer = 0;

  let blurPx = $state(4);
  let contrastPct = $state(100);
  let satPct = $state(100);

  let hsv = $derived.by(() => {
    const [r, g, b] = hexToRgb(snap.color);
    return rgbToHsv(r, g, b);
  });
  let hueColor = $derived.by(() => {
    const [r, g, b] = hsvToRgb(hsv[0], 1, 1);
    return rgbToHex(r, g, b);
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
          if (displayCanvas) playground.attachDisplayCanvas(displayCanvas);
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

  $effect(() => {
    if (active && displayCanvas) {
      playground.attachDisplayCanvas(displayCanvas);
    }
  });

  const TOOLS: Array<{ id: PlaygroundTool; label: string; key: string; svg: string }> = [
    { id: "move", label: "Move layer", key: "V", svg: "M3 2l9.5 4.6-4.1 1.6-1.6 4.1z" },
    { id: "hand", label: "Pan canvas", key: "H", svg: "M8 2.2v5.5M5.5 3.6v4.6M10.5 3.6v4.6M4 7.8v2.6a4 4 0 008 0V7.8" },
    { id: "brush", label: "Paint brush", key: "B", svg: "M12.2 2.2l1.6 1.6-6.2 6.2c-.6.6-1.4.8-2.2.7l-2.3.8.8-2.3c-.1-.8.1-1.6.7-2.2l7.6-4.8z" },
    { id: "smudge", label: "Wet smudge", key: "S", svg: "M2.8 11.5c2.2-1 3.4-4.5 5.7-4.5 1.7 0 2.3 1.4 3.8 1.1M3.8 13.5c2.8 0 4.6-1.8 8.4-1.8" },
    { id: "eraser", label: "Eraser", key: "E", svg: "M9.5 3l3.8 3.8-6 6H3.8l-1.1-1.1 6.8-8.7zm-4.2 9.8h7.5" },
    { id: "fill", label: "Gradient shade", key: "G", svg: "M2.8 2.8h10.4v10.4H2.8zM3.2 11l3.6-3.6 2.8 2.8 3.2-3.2" },
    { id: "lasso", label: "Lasso mask", key: "L", svg: "M8 3c3.3 0 5.5 1.8 5.5 4.2S11.3 11.4 8 11.4 2.5 9.6 2.5 7.2 4.7 3 8 3zm-1 8.4l-1.4 2.8" },
    { id: "pen", label: "Pen", key: "P", svg: "M12.5 2L14 3.5 9.5 11 3.5 12.5 5 6.5 12.5 2zM3.5 12.5L7.5 8.5" },
    { id: "pencil", label: "Taper pencil", key: "K", svg: "M10.8 2.8a1.5 1.5 0 012.1 2.1L5.6 12.2l-3.1.8.8-3.1zM9.5 4.1l2.4 2.4" },
    { id: "eyedropper", label: "Eyedropper", key: "I", svg: "M10.6 3.2l2.2 2.2-6.6 6.6-2.7.5.5-2.7 6.6-6.6zm-1.2-1l3.4 3.4" },
  ];

  const PRESET_ICONS: Record<string, string> = {
    sfumato: "M8 2.5a5.5 5.5 0 110 11 5.5 5.5 0 010-11zm0 2.2a3.3 3.3 0 100 6.6 3.3 3.3 0 000-6.6z",
    oil: "M3 13l4-9 2.5 2.5L13 3l-2.5 7.5L8 8z",
    charcoal: "M3 12.5L11.5 4l1.5 1.5L4.5 14H3zM9.5 6l1.5 1.5",
    liner: "M3 13L13 3M11.5 2.5l2 2",
    watercolor: "M8 2.5C10.5 5.5 12.5 8 12.5 10a4.5 4.5 0 01-9 0c0-2 2-4.5 4.5-7.5z",
    smudge: "M2.8 11.5c2.2-1 3.4-4.5 5.7-4.5 1.7 0 2.3 1.4 3.8 1.1",
    eraser: "M9.5 3l3.8 3.8-6 6H3.8l-1.1-1.1 6.8-8.7z",
  };

  const PRESET_SHORT: Record<string, string> = {
    sfumato: "Sfumato",
    oil: "Oil",
    charcoal: "Charcoal",
    liner: "Liner",
    watercolor: "Wash",
    smudge: "Smudge",
    eraser: "Eraser",
  };

  const BLEND_MODES: Array<{ id: BlendMode; label: string }> = [
    { id: "source-over", label: "Normal" },
    { id: "multiply", label: "Multiply" },
    { id: "screen", label: "Screen" },
    { id: "overlay", label: "Overlay" },
    { id: "soft-light", label: "Soft light" },
    { id: "color-dodge", label: "Dodge" },
    { id: "color-burn", label: "Burn" },
    { id: "hue", label: "Hue" },
    { id: "color", label: "Color" },
  ];

  let activeGesture: ReturnType<typeof playground.beginStroke> = null;
  let panning = false;
  let rotating = false;
  let spaceDown = false;
  let rotDown = false;
  let panOrigin = { x: 0, y: 0, panX: 0, panY: 0, rot: 0 };

  function showTip(el: HTMLElement, label: string, key = "") {
    clearTimeout(tipTimer);
    tipTimer = window.setTimeout(() => {
      if (!el.isConnected) return;
      const r = el.getBoundingClientRect();
      tip = { label, key, x: Math.round(r.left + r.width / 2), y: Math.round(r.bottom + 6) };
    }, 320);
  }
  function hideTip() {
    clearTimeout(tipTimer);
    tip = null;
  }

  function onStagePointerDown(e: PointerEvent) {
    if (!hostEl) return;
    if (e.button === 1 || spaceDown || snap.tool === "hand") {
      panning = true;
      panOrigin = { x: e.clientX, y: e.clientY, panX: snap.panX, panY: snap.panY, rot: snap.rotationDeg };
      hostEl.setPointerCapture(e.pointerId);
      return;
    }
    if (rotDown) {
      rotating = true;
      panOrigin = { x: e.clientX, y: e.clientY, panX: snap.panX, panY: snap.panY, rot: snap.rotationDeg };
      hostEl.setPointerCapture(e.pointerId);
      return;
    }
    if (e.button !== 0) return;

    const rect = hostEl.getBoundingClientRect();
    const pt = playground.screenToCanvas(e.clientX, e.clientY, rect);
    if (e.altKey) {
      const picked = playground.sampleColorAt(pt.x, pt.y);
      if (picked) {
        playground.setColor(picked);
        toast(`Sampled ${picked}`);
      }
      return;
    }
    hostEl.setPointerCapture(e.pointerId);
    activeGesture = playground.beginStroke({
      x: pt.x,
      y: pt.y,
      pressure: typeof e.pressure === "number" ? e.pressure : 0.5,
      t: e.timeStamp || performance.now(),
      pointerType: e.pointerType,
    });
  }

  function onStagePointerMove(e: PointerEvent) {
    if (!hostEl) return;
    const rect = hostEl.getBoundingClientRect();
    cursorPt = { x: e.clientX - rect.left, y: e.clientY - rect.top, visible: true };
    if (panning) {
      playground.panX = panOrigin.panX + (e.clientX - panOrigin.x);
      playground.panY = panOrigin.panY + (e.clientY - panOrigin.y);
      snap = playground.snapshot();
      return;
    }
    if (rotating) {
      playground.rotationDeg = Math.round(panOrigin.rot + (e.clientX - panOrigin.x) * 0.45);
      snap = playground.snapshot();
      return;
    }
    if (!activeGesture) return;
    const coalesced = typeof e.getCoalescedEvents === "function" ? e.getCoalescedEvents() : [];
    const list = coalesced.length ? coalesced : [e];
    for (const ev of list) {
      const pt = playground.screenToCanvas(ev.clientX, ev.clientY, rect);
      activeGesture.move({
        x: pt.x,
        y: pt.y,
        pressure: typeof ev.pressure === "number" ? ev.pressure : 0.5,
        t: ev.timeStamp || performance.now(),
        pointerType: ev.pointerType,
      });
    }
  }

  function onStagePointerUp(e: PointerEvent) {
    if (hostEl && hostEl.hasPointerCapture(e.pointerId)) {
      try { hostEl.releasePointerCapture(e.pointerId); } catch {}
    }
    if (panning) { panning = false; return; }
    if (rotating) { rotating = false; return; }
    if (activeGesture) {
      activeGesture.end();
      activeGesture = null;
    }
  }

  function onWheel(e: WheelEvent) {
    e.preventDefault();
    const factor = e.deltaY < 0 ? 1.1 : 0.9;
    playground.zoom = clamp(playground.zoom * factor, 0.1, 6);
    snap = playground.snapshot();
  }

  function onKeyDown(e: KeyboardEvent) {
    if (!active) return;
    const tgt = e.target as HTMLElement | null;
    if (tgt && (tgt.tagName === "INPUT" || tgt.tagName === "TEXTAREA" || tgt.tagName === "SELECT")) return;
    if (e.code === "Space") { e.preventDefault(); spaceDown = true; return; }
    if (e.key.toLowerCase() === "r" && !e.ctrlKey && !e.metaKey) { rotDown = true; return; }
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "z") {
      e.preventDefault();
      if (e.shiftKey) playground.redo();
      else playground.undo();
      return;
    }
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "d") {
      e.preventDefault();
      playground.clearLasso();
      return;
    }
    if (e.key === "Escape") {
      if (followAgent) playgroundSession.setFollowAgent(false, true);
      else if (snap.hasLasso) playground.clearLasso();
      else showPresetMenu = false;
      return;
    }
    if (e.key === "[" || e.key === "]") {
      e.preventDefault();
      const delta = e.key === "]" ? Math.max(2, Math.round(snap.brush.size * 0.15)) : -Math.max(2, Math.round(snap.brush.size * 0.15));
      playground.brush = { ...playground.brush, size: clamp(snap.brush.size + delta, 1, 300) };
      snap = playground.snapshot();
      return;
    }
    const map: Record<string, PlaygroundTool> = { b: "brush", s: "smudge", e: "eraser", g: "fill", l: "lasso", p: "pen", k: "pencil", i: "eyedropper", v: "move", h: "hand" };
    const k = e.key.toLowerCase();
    if (!e.ctrlKey && !e.metaKey) {
      if (k === "m") { playground.mirrorFlip = !playground.mirrorFlip; snap = playground.snapshot(); return; }
      if (k === "x") { playground.swapColors(); return; }
      if (map[k]) playground.setTool(map[k]);
    }
  }

  function onKeyUp(e: KeyboardEvent) {
    if (e.code === "Space") spaceDown = false;
    if (e.key.toLowerCase() === "r") rotDown = false;
  }

  function pickSv(e: PointerEvent) {
    if (!svBoxEl) return;
    const r = svBoxEl.getBoundingClientRect();
    const s = clamp((e.clientX - r.left) / r.width, 0, 1);
    const v = clamp(1 - (e.clientY - r.top) / r.height, 0, 1);
    const [cr, cg, cb] = hsvToRgb(hsv[0], s, v);
    playground.setColor(rgbToHex(cr, cg, cb));
  }

  async function saveToStore() {
    try {
      const saved = await playground.saveToStore();
      if (saved) {
        toast(`Saved "${saved.name}"`);
        window.weft?.events?.dispatchEvent(new Event("illustrations"));
      }
    } catch (err) {
      toast(err instanceof Error ? err.message : "Could not save illustration");
    }
  }

  function exportPng() {
    const url = playground.exportCompositeDataUrl();
    const a = Object.assign(document.createElement("a"), {
      href: url,
      download: `${(snap.name || "artwork").toLowerCase().replace(/[^a-z0-9]+/g, "-")}.png`,
    });
    a.click();
  }

  function loadRefFile(e: Event) {
    const file = (e.currentTarget as HTMLInputElement).files?.[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      playground.refImageUrl = String(reader.result || "");
      showRefWin = true;
      snap = playground.snapshot();
    };
    reader.readAsDataURL(file);
  }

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

  const structureKeyLight = $derived.by(() => {
    const as = snap.artStruct;
    const key = as?.light?.sources?.find((s) => s.kind === "key") || as?.light?.sources?.[0];
    const az = ((key?.azimuthDeg ?? 225) * Math.PI) / 180;
    return {
      x: (0.5 + Math.cos(az) * 0.36) * snap.width,
      y: (0.5 + Math.sin(az) * 0.36) * snap.height,
    };
  });

  let structDrag:
    | { kind: "node"; id: string; startX: number; startY: number; origX: number; origY: number }
    | { kind: "light" }
    | null = null;

  function canvasPointFromEvent(e: PointerEvent) {
    if (!hostEl) return { x: 0, y: 0 };
    return playground.screenToCanvas(e.clientX, e.clientY, hostEl.getBoundingClientRect());
  }

  function beginStructDrag(e: PointerEvent, mode: { kind: "node"; n: ArtStructMassNode } | { kind: "light" }) {
    e.stopPropagation();
    const el = e.currentTarget as Element;
    el.setPointerCapture(e.pointerId);
    const pt = canvasPointFromEvent(e);
    if (mode.kind === "light") {
      structDrag = { kind: "light" };
    } else {
      structDrag = { kind: "node", id: mode.n.id, startX: pt.x / snap.width, startY: pt.y / snap.height, origX: mode.n.bounds.x, origY: mode.n.bounds.y };
    }
  }

  function moveStructDrag(e: PointerEvent) {
    if (!structDrag) return;
    e.stopPropagation();
    const pt = canvasPointFromEvent(e);
    if (structDrag.kind === "light") {
      const az = (Math.atan2(pt.y / snap.height - 0.5, pt.x / snap.width - 0.5) * 180) / Math.PI;
      playground.moveArtStructLight(az, false);
    } else {
      const dx = pt.x / snap.width - structDrag.startX;
      const dy = pt.y / snap.height - structDrag.startY;
      playground.moveArtStructNode(structDrag.id, structDrag.origX + dx, structDrag.origY + dy, false);
    }
  }

  function endStructDrag(e: PointerEvent) {
    if (!structDrag) return;
    e.stopPropagation();
    const cur = structDrag;
    structDrag = null;
    const pt = canvasPointFromEvent(e);
    if (cur.kind === "light") {
      const az = (Math.atan2(pt.y / snap.height - 0.5, pt.x / snap.width - 0.5) * 180) / Math.PI;
      playground.moveArtStructLight(az, true);
    } else {
      const dx = pt.x / snap.width - cur.startX;
      const dy = pt.y / snap.height - cur.startY;
      playground.moveArtStructNode(cur.id, cur.origX + dx, cur.origY + dy, true);
    }
  }

  const activeLayerObj = $derived(snap.layers.find((l) => l.id === snap.activeLayerId) as PlaygroundLayer | undefined);
</script>

<svelte:window onkeydown={onKeyDown} onkeyup={onKeyUp} />

{#if active}
<section class="pg-app" id="playground-studio-root" aria-label="Illustrations Playground">
  <header class="pg-topbar">
    <div class="file-head pg-file-head">
      <button type="button" class="icon-btn" data-pg-back title="Back" aria-label="Back" onclick={() => playgroundSession.close()}>
        <svg width="15" height="15" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M12.5 8h-9M7 4.5L3.5 8 7 11.5" /></svg>
      </button>
      <input class="pg-name-inp" aria-label="Artwork name" value={snap.name} onchange={(e) => { playground.name = (e.currentTarget as HTMLInputElement).value; snap = playground.snapshot(); }} />
      <button type="button" class="pg-dim-pill" onclick={() => { showPresetMenu = !showPresetMenu; }} title="Canvas size">{snap.width}×{snap.height}</button>
      {#if showPresetMenu}
        <div class="menu pg-preset-pop">
          {#each CANVAS_PRESETS as pr (pr.id)}
            <button type="button" onclick={() => { playground.initPreset(pr); showPresetMenu = false; }}>
              <span class="pn">{pr.label}</span><span class="meta">{pr.width}×{pr.height}</span>
            </button>
          {/each}
        </div>
      {/if}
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
          <button type="button" class="tt" aria-label="Rotate left" onpointerenter={(e) => showTip(e.currentTarget, "Rotate -15°")} onpointerleave={hideTip} onclick={() => { playground.rotationDeg -= 15; snap = playground.snapshot(); }}>
            <svg viewBox="0 0 20 20" fill="none"><path d="M5 9.5a5.5 5.5 0 101.6-3.9L5 7.2" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/><path d="M4.8 4.2v3h3" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/></svg>
          </button>
          <button type="button" class="tt" aria-label="Rotate right" onpointerenter={(e) => showTip(e.currentTarget, "Rotate +15°")} onpointerleave={hideTip} onclick={() => { playground.rotationDeg += 15; snap = playground.snapshot(); }}>
            <svg viewBox="0 0 20 20" fill="none"><path d="M15 9.5a5.5 5.5 0 11-1.6-3.9L15 7.2" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/><path d="M15.2 4.2v3h-3" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/></svg>
          </button>
          <button type="button" class="tt" class:on={snap.mirrorFlip} aria-label="Mirror canvas" onpointerenter={(e) => showTip(e.currentTarget, "Mirror view", "M")} onpointerleave={hideTip} onclick={() => { playground.mirrorFlip = !playground.mirrorFlip; snap = playground.snapshot(); }}>
            <svg viewBox="0 0 20 20" fill="none"><path d="M10 3v14" stroke="currentColor" stroke-width="1.2" stroke-dasharray="1.8 1.8"/><path d="M8 5.5L3.5 14H8zM12 5.5L16.5 14H12z" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"/></svg>
          </button>
          <button type="button" class="tt" class:on={snap.grayscaleCheck} aria-label="Grayscale values" onpointerenter={(e) => showTip(e.currentTarget, "Grayscale values")} onpointerleave={hideTip} onclick={() => { playground.grayscaleCheck = !playground.grayscaleCheck; playground.composite(); snap = playground.snapshot(); }}>
            <svg viewBox="0 0 20 20" fill="none"><circle cx="10" cy="10" r="6" stroke="currentColor" stroke-width="1.5"/><path d="M10 4a6 6 0 010 12V4z" fill="currentColor"/></svg>
          </button>
          <button type="button" class="tt" class:on={showRefWin} aria-label="Reference image" onpointerenter={(e) => showTip(e.currentTarget, "Reference")} onpointerleave={hideTip} onclick={() => { showRefWin = !showRefWin; }}>
            <svg viewBox="0 0 20 20" fill="none"><rect x="3.2" y="4.2" width="13.6" height="11.6" rx="2" stroke="currentColor" stroke-width="1.4"/><circle cx="7.2" cy="8" r="1.2" fill="currentColor"/><path d="M3.8 14l3.5-3.2 2.8 2.4 2.2-1.8 4 2.6" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"/></svg>
          </button>
        </div>

        {#if activeLayerObj}
          <div class="tt-group">
            <button type="button" class="tt" class:on={activeLayerObj.alphaLock} aria-label="Alpha lock" onpointerenter={(e) => showTip(e.currentTarget, "Alpha lock")} onpointerleave={hideTip} onclick={() => playground.updateLayer(activeLayerObj.id, { alphaLock: !activeLayerObj.alphaLock })}>
              <svg viewBox="0 0 20 20" fill="none"><rect x="4" y="4" width="6" height="6" fill="currentColor" opacity=".35"/><rect x="10" y="10" width="6" height="6" fill="currentColor" opacity=".35"/><rect x="3.5" y="3.5" width="13" height="13" rx="2" stroke="currentColor" stroke-width="1.4"/></svg>
            </button>
            <button type="button" class="tt" class:on={activeLayerObj.clipBelow} aria-label="Clip to layer below" onpointerenter={(e) => showTip(e.currentTarget, "Clip to below")} onpointerleave={hideTip} onclick={() => playground.updateLayer(activeLayerObj.id, { clipBelow: !activeLayerObj.clipBelow })}>
              <svg viewBox="0 0 20 20" fill="none"><path d="M6 5v6h7M10.5 8.5L13 11l-2.5 2.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/></svg>
            </button>
            <button type="button" class="tt" aria-label="Merge down" onpointerenter={(e) => showTip(e.currentTarget, "Merge down")} onpointerleave={hideTip} onclick={() => playground.mergeDown(activeLayerObj.id)}>
              <svg viewBox="0 0 20 20" fill="none"><path d="M10 3.5v8M7 9l3 3 3-3M4.5 15h11" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/></svg>
            </button>
          </div>
        {/if}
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
        title={followAgent ? "Following agent edits in Playground (Esc to stop)" : "Follow agent edits live in Playground"}
        onclick={() => playgroundSession.setFollowAgent(!followAgent, true)}
      >
        <svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="2.2"/><path d="M2.2 8s2.3-4.2 5.8-4.2S13.8 8 13.8 8s-2.3 4.2-5.8 4.2S2.2 8 2.2 8z"/></svg>
        <span>{followAgent ? "Following" : "Follow"}</span>
      </button>
      {#if snap.artStruct}
        <button type="button" class="btn-top icon" data-pg-compile title="Compile art-struct into brush layers" aria-label="Compile art-struct" onclick={() => void playground.compileArtStruct()}>
          <svg width="15" height="15" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M8 2v2M8 12v2M2 8h2M12 8h2M4.2 4.2l1.2 1.2M10.6 10.6l1.2 1.2M11.8 4.2l-1.2 1.2M5.4 10.6l-1.2 1.2" /></svg>
        </button>
      {/if}
      <button type="button" class="btn-top icon" title="Export PNG" aria-label="Export PNG" onclick={exportPng}>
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

  <aside class="panel pg-left" aria-label="Layers">
    <div class="left-section" style="flex:1">
      <div class="section-title">
        <span>Layers</span>
        <span class="pg-acts">
          <button type="button" class="icon-btn" title="New paint layer" aria-label="New paint layer" onclick={() => playground.addLayer("paint")}>
            <svg width="12" height="12" viewBox="0 0 16 16" fill="none"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/></svg>
          </button>
          <button type="button" class="icon-btn" title="New vector layer" aria-label="New vector layer" onclick={() => playground.addLayer("vector")}>
            <svg width="12" height="12" viewBox="0 0 16 16" fill="none"><path d="M3.5 12.5C5.5 4.5 10.5 11.5 12.5 3.5" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"/><rect x="2.2" y="11.2" width="2.6" height="2.6" fill="var(--panel)" stroke="currentColor" stroke-width="1.2"/><rect x="11.2" y="2.2" width="2.6" height="2.6" fill="var(--panel)" stroke="currentColor" stroke-width="1.2"/></svg>
          </button>
        </span>
      </div>

      <div class="pg-layer-list">
        {#each [...snap.layers].reverse() as l (l.id)}
          <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
          <div class="row pg-lrow" class:sel={l.id === snap.activeLayerId} style="--d:{l.clipBelow ? 1 : 0}" onclick={() => { playground.activeLayerId = l.id; snap = playground.snapshot(); }}>
            <button type="button" class="pg-leye" class:off={!l.visible} title="Toggle visibility" aria-label="Toggle visibility" onclick={(e) => { e.stopPropagation(); playground.updateLayer(l.id, { visible: !l.visible }); }}>
              <svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4"><path d="M1.5 8s2.5-4.5 6.5-4.5S14.5 8 14.5 8 12 12.5 8 12.5 1.5 8 1.5 8z"/><circle cx="8" cy="8" r="1.8"/></svg>
            </button>
            <span class="ic">
              {#if l.type === "vector"}
                <svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4"><path d="M3 13C5 5 11 11 13 3"/></svg>
              {:else}
                <svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4"><rect x="2.5" y="2.5" width="11" height="11" rx="2"/><path d="M4 11l3-3 2 2 3-3"/></svg>
              {/if}
            </span>
            <span class="nm">{l.name}</span>
            <span class="pg-lbadges" onclick={(e) => e.stopPropagation()}>
              {#if l.alphaLock}<span class="pg-tag" title="Alpha lock">α</span>{/if}
              {#if l.clipBelow}<span class="pg-tag" title="Clipped">↳</span>{/if}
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
        {/each}
      </div>
    </div>

    <div class="left-foot pg-surface-foot">
      <div class="seg pg-grain-seg" role="group" aria-label="Canvas surface">
        {#each [["linen", "Linen"], ["paper", "Paper"], ["none", "Flat"]] as const as [gId, gLbl] (gId)}
          <button type="button" class:on={snap.grain === gId} onclick={() => { playground.grain = gId; snap = playground.snapshot(); }}>{gLbl}</button>
        {/each}
      </div>
    </div>
  </aside>

  <nav class="stage-dock" aria-label="Tools">
    {#each TOOLS as t, idx (t.id)}
      {#if idx === 2 || idx === 7}<div class="rail-sep"></div>{/if}
      <button type="button" class="dock-tool" class:on={snap.tool === t.id} data-pg-tool={t.id} aria-label={t.label} onpointerenter={(e) => showTip(e.currentTarget, t.label, t.key)} onpointerleave={hideTip} onclick={() => playground.setTool(t.id)}>
        <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d={t.svg} /></svg>
      </button>
    {/each}
    <div class="rail-sep"></div>
    <div class="pg-rail-sw" title="Active / secondary color (X to swap)">
      <button type="button" class="pg-sw-sec" style="background:{snap.secondaryColor}" aria-label="Secondary color" onclick={() => playground.swapColors()}></button>
      <button type="button" class="pg-sw-pri" style="background:{snap.color}" aria-label="Swap colors" onclick={() => playground.swapColors()}></button>
    </div>
  </nav>

  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <main class="pg-stage" class:following={followAgent} style="--pg-follow-color:{agentActivity?.agentColor || '#7c3aed'}" bind:this={hostEl} onpointerdown={onStagePointerDown} onpointermove={onStagePointerMove} onpointerup={onStagePointerUp} onpointerleave={() => { cursorPt = { ...cursorPt, visible: false }; }} onwheel={onWheel}>
    <div class="pg-board-wrap" style="width:{snap.width}px;height:{snap.height}px;transform:translate(-50%,-50%) translate({snap.panX}px,{snap.panY}px) rotate({snap.rotationDeg}deg) scale({snap.zoom}) scaleX({snap.mirrorFlip ? -1 : 1})">
      <div class="pg-checker"></div>
      {#if snap.refImageUrl && !showRefWin}
        <img class="pg-ref-under" src={snap.refImageUrl} alt="" style="opacity:{snap.refOpacity};filter:{snap.refGrayscale ? 'grayscale(100%)' : 'none'}" />
      {/if}
      <canvas class="pg-canvas" bind:this={displayCanvas}></canvas>
      {#if snap.grain !== "none"}
        <div class="pg-grain pg-grain-{snap.grain}"></div>
      {/if}
      {#if snap.lassoPoints.length >= 2}
        <svg class="pg-lasso-svg" viewBox="0 0 {snap.width} {snap.height}">
          <polygon points={snap.lassoPoints.map((p) => `${p.x},${p.y}`).join(" ")} fill="rgba(59,102,245,0.08)" stroke="#3b66f5" stroke-width={2 / snap.zoom} stroke-dasharray={`${6 / snap.zoom} ${4 / snap.zoom}`} />
        </svg>
      {/if}
      {#if snap.viewMode === "structure" && snap.artStruct}
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <svg class="pg-as-overlay" viewBox="0 0 {snap.width} {snap.height}" onpointermove={moveStructDrag} onpointerup={endStructDrag}>
          <defs>
            <marker id="pg-as-arr" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
              <path d="M 0 1 L 10 5 L 0 9 z" fill="#3b66f5" />
            </marker>
          </defs>
          {#if snap.artStruct.frame.horizonY > 0 && snap.artStruct.frame.horizonY < 1}
            <line x1="0" y1={snap.artStruct.frame.horizonY * snap.height} x2={snap.width} y2={snap.artStruct.frame.horizonY * snap.height} stroke="#94a3b8" stroke-width={1.5 / snap.zoom} stroke-dasharray="{8 / snap.zoom} {6 / snap.zoom}" opacity="0.7" />
          {/if}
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
              stroke-width={(focal ? 2.6 : 1.8) / snap.zoom}
              style="cursor:grab;pointer-events:all"
              onpointerdown={(e) => beginStructDrag(e, { kind: "node", n })}
            />
            {#if focal && n.negativeSpaceBuffer}
              <rect
                x={Math.max(0, n.bounds.x - n.negativeSpaceBuffer) * snap.width}
                y={Math.max(0, n.bounds.y - n.negativeSpaceBuffer) * snap.height}
                width={Math.min(1, n.bounds.w + 2 * n.negativeSpaceBuffer) * snap.width}
                height={Math.min(1, n.bounds.h + 2 * n.negativeSpaceBuffer) * snap.height}
                rx={12 / snap.zoom}
                fill="none"
                stroke="#e0533c"
                stroke-width={1.4 / snap.zoom}
                stroke-dasharray="{6 / snap.zoom} {5 / snap.zoom}"
                opacity="0.55"
              />
            {/if}
            <text
              x={n.bounds.x * snap.width + 8 / snap.zoom}
              y={n.bounds.y * snap.height + 18 / snap.zoom}
              fill={col}
              font-family="ui-monospace,monospace"
              font-size={12 / snap.zoom}
              font-weight="700"
            >z{n.z} · {Math.round(n.contrastBudget * 100)}%</text>
          {/each}
          {#each structureRays as ray (ray.id)}
            <line x1={ray.x1} y1={ray.y1} x2={ray.x2} y2={ray.y2} stroke="#3b66f5" stroke-width={2 / snap.zoom} stroke-dasharray="{7 / snap.zoom} {4 / snap.zoom}" marker-end="url(#pg-as-arr)" />
          {/each}
          <line x1={snap.width * 0.5} y1={snap.height * 0.5} x2={structureKeyLight.x} y2={structureKeyLight.y} stroke="#f59e0b" stroke-width={1.8 / snap.zoom} stroke-dasharray="{4 / snap.zoom} {4 / snap.zoom}" />
          <circle
            data-as-light-handle="key"
            cx={structureKeyLight.x}
            cy={structureKeyLight.y}
            r={13 / snap.zoom}
            fill="#fef3c7"
            stroke="#f59e0b"
            stroke-width={2.5 / snap.zoom}
            style="cursor:grab;pointer-events:all"
            onpointerdown={(e) => beginStructDrag(e, { kind: "light" })}
          />
        </svg>
      {/if}
      {#if touchedNodeIds.length && snap.artStruct}
        {@const touchedNodes = structureNodes.filter((n) => touchedNodeIds.includes(n.id))}
        {#if touchedNodes.length}
          <svg class="pg-agent-overlay" viewBox="0 0 {snap.width} {snap.height}" style="--pg-follow-color:{agentActivity?.agentColor || '#7c3aed'}">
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

    {#if cursorPt.visible && (snap.tool === "brush" || snap.tool === "smudge" || snap.tool === "eraser")}
      {@const dia = Math.max(4, snap.brush.size * snap.zoom)}
      <div class="pg-brush-ring" style="left:{cursorPt.x}px;top:{cursorPt.y}px;width:{dia}px;height:{dia}px"></div>
    {/if}

    {#if snap.hasLasso}
      <div class="pg-lasso-pill">
        <span>Lasso mask</span>
        <button type="button" onclick={() => playground.clearLasso()}>Clear</button>
      </div>
    {/if}

    {#if showRefWin}
      <div class="pg-ref-win" onpointerdown={(e) => e.stopPropagation()}>
        <div class="pg-ref-head">
          <strong>Reference</strong>
          <div class="pg-acts">
            <button type="button" class="icon-btn" class:on={snap.refGrayscale} title="Grayscale values" onclick={() => { playground.refGrayscale = !playground.refGrayscale; snap = playground.snapshot(); }}>◐</button>
            <button type="button" class="icon-btn" title="Pin as underlay" onclick={() => { showRefWin = false; }}>📌</button>
          </div>
        </div>
        {#if snap.refImageUrl}
          <img src={snap.refImageUrl} alt="Reference" style="filter:{snap.refGrayscale ? 'grayscale(100%)' : 'none'}" />
        {/if}
        <label class="btn pg-upload-btn">
          <span>Choose image…</span>
          <input type="file" accept="image/*" hidden onchange={loadRefFile} />
        </label>
      </div>
    {/if}
  </main>

  <div class="stage-hud-bar pg-hud" role="toolbar" aria-label="Playground canvas controls">
    <div class="stage-hud-pill">
      <button type="button" class="hud-btn" onclick={() => hostEl && playground.fitView(hostEl.clientWidth, hostEl.clientHeight)}>Fit</button>
      <span class="hud-sep"></span>
      <button type="button" class="hud-btn" onclick={() => { playground.zoom = clamp(playground.zoom * 0.85, 0.1, 6); snap = playground.snapshot(); }}>−</button>
      <span class="hud-btn hud-zoom">{Math.round(snap.zoom * 100)}%</span>
      <button type="button" class="hud-btn" onclick={() => { playground.zoom = clamp(playground.zoom * 1.18, 0.1, 6); snap = playground.snapshot(); }}>+</button>
    </div>
    <div class="stage-hud-pill">
      {#if snap.artStruct}
        <div class="seg pg-view-seg" role="group" aria-label="Canvas view mode">
          {#each [["artwork", "Art"], ["value", "Value"], ["structure", "Struct"]] as const as [vm, lbl] (vm)}
            <button type="button" class:on={snap.viewMode === vm} data-pg-view={vm} onclick={() => playground.setViewMode(vm)}>{lbl}</button>
          {/each}
        </div>
        <span class="hud-sep"></span>
      {/if}
      <button type="button" class="hud-btn" onclick={() => { playground.rotationDeg = 0; snap = playground.snapshot(); }}>{snap.rotationDeg}°</button>
      {#if snap.mirrorFlip}<span class="hud-sep"></span><button type="button" class="hud-btn" onclick={() => { playground.mirrorFlip = false; snap = playground.snapshot(); }}>Mirrored</button>{/if}
    </div>
  </div>

  <aside class="panel pg-right" aria-label="Brush, Color, and Layer Inspector">
    <div class="pg-insp">
      <section class="sec">
        <div class="sec-h"><span>Brush</span><span class="sec-meta">{PRESET_SHORT[snap.brush.preset] || snap.brush.preset}</span></div>
        <div class="pg-brush-grid">
          {#each BRUSH_PRESETS as bp (bp.id)}
            <button type="button" class="icon-tile pg-btile" class:on={snap.brush.preset === bp.id} title={bp.label} onclick={() => playground.selectPreset(bp.id)}>
              <span class="icon-art"><svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d={PRESET_ICONS[bp.id] || PRESET_ICONS.sfumato} /></svg></span>
              <span class="icon-nm">{PRESET_SHORT[bp.id] || bp.label}</span>
            </button>
          {/each}
        </div>
        <div class="grid2" style="margin-top:6px">
          <label class="fld" title="Brush diameter (px)"><span>Size</span><input class="pg-num" type="number" min="1" max="300" value={Math.round(snap.brush.size)} oninput={(e) => { const v = Number((e.currentTarget as HTMLInputElement).value); if (v > 0) { playground.brush = { ...playground.brush, size: clamp(v, 1, 300) }; snap = playground.snapshot(); } }}><span class="unit">px</span></label>
          <label class="fld" title="Glaze accumulation per dab"><span>Flow</span><input class="pg-num" type="number" min="2" max="100" value={Math.round(snap.brush.flow * 100)} oninput={(e) => { const v = Number((e.currentTarget as HTMLInputElement).value); if (v >= 1) { playground.brush = { ...playground.brush, flow: clamp(v / 100, 0.02, 1) }; snap = playground.snapshot(); } }}><span class="unit">%</span></label>
        </div>
        <div class="grid2" style="margin-top:4px">
          <label class="fld" title="Stroke opacity ceiling"><span>Opac</span><input class="pg-num" type="number" min="5" max="100" value={Math.round(snap.brush.opacity * 100)} oninput={(e) => { const v = Number((e.currentTarget as HTMLInputElement).value); if (v >= 1) { playground.brush = { ...playground.brush, opacity: clamp(v / 100, 0.05, 1) }; snap = playground.snapshot(); } }}><span class="unit">%</span></label>
          <label class="fld" title="Edge hardness"><span>Hard</span><input class="pg-num" type="number" min="0" max="100" value={Math.round(snap.brush.hardness * 100)} oninput={(e) => { const v = Number((e.currentTarget as HTMLInputElement).value); if (Number.isFinite(v)) { playground.brush = { ...playground.brush, hardness: clamp(v / 100, 0, 1) }; snap = playground.snapshot(); } }}><span class="unit">%</span></label>
        </div>
        <div class="grid2" style="margin-top:4px">
          <label class="fld" title="Brush grain texture"><span>Grain</span><input class="pg-num" type="number" min="0" max="100" value={Math.round(snap.brush.grain * 100)} oninput={(e) => { const v = Number((e.currentTarget as HTMLInputElement).value); if (Number.isFinite(v)) { playground.brush = { ...playground.brush, grain: clamp(v / 100, 0, 1) }; snap = playground.snapshot(); } }}><span class="unit">%</span></label>
          {#if snap.tool === "smudge"}
            <label class="fld" title="Smudge pigment pull"><span>Pull</span><input class="pg-num" type="number" min="10" max="95" value={Math.round(snap.brush.smudgeStrength * 100)} oninput={(e) => { const v = Number((e.currentTarget as HTMLInputElement).value); if (v >= 5) { playground.brush = { ...playground.brush, smudgeStrength: clamp(v / 100, 0.1, 0.95) }; snap = playground.snapshot(); } }}><span class="unit">%</span></label>
          {/if}
        </div>
      </section>

      <section class="sec">
        <div class="sec-h"><span>Color</span></div>
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div class="pg-sv" bind:this={svBoxEl} style="background:{hueColor}" onpointerdown={(e) => { (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId); pickSv(e); }} onpointermove={(e) => { if (e.buttons === 1) pickSv(e); }}>
          <div class="pg-sv-w"></div>
          <div class="pg-sv-b"></div>
          <div class="pg-sv-pin" style="left:{hsv[1] * 100}%;top:{(1 - hsv[2]) * 100}%"></div>
        </div>
        <input type="range" class="pg-hue" min="0" max="360" value={Math.round(hsv[0])} aria-label="Hue" oninput={(e) => {
          const [r, g, b] = hsvToRgb(Number((e.currentTarget as HTMLInputElement).value), hsv[1], hsv[2]);
          playground.setColor(rgbToHex(r, g, b));
        }} />
        <div class="grid2">
          <label class="fld wide"><span class="pg-dot-sm" style="background:{snap.color}"></span><input value={snap.color} aria-label="Hex color" onchange={(e) => playground.setColor((e.currentTarget as HTMLInputElement).value)}></label>
        </div>
        <div class="pg-pal-grid">
          {#each RENAISSANCE_PALETTE as sw (sw)}
            <button type="button" class="pg-pal-chip" class:on={snap.color === sw} style="background:{sw}" aria-label={sw} onclick={() => playground.setColor(sw)}></button>
          {/each}
        </div>
      </section>

      {#if activeLayerObj}
        <section class="sec">
          <div class="sec-h"><span>Layer</span><span class="sec-meta">{activeLayerObj.name}</span></div>
          <div class="grid2">
            <label class="fld" title="Layer opacity"><span>Opac</span><input class="pg-num" type="number" min="0" max="100" value={Math.round(activeLayerObj.opacity * 100)} oninput={(e) => { const v = Number((e.currentTarget as HTMLInputElement).value); if (Number.isFinite(v)) playground.updateLayer(activeLayerObj.id, { opacity: clamp(v / 100, 0, 1) }); }}><span class="unit">%</span></label>
            <label class="fld" title="Layer blend mode"><span>Mix</span>
              <select class="pg-sel" value={activeLayerObj.blendMode} onchange={(e) => playground.updateLayer(activeLayerObj.id, { blendMode: (e.currentTarget as HTMLSelectElement).value as BlendMode })}>
                {#each BLEND_MODES as bm (bm.id)}<option value={bm.id}>{bm.label}</option>{/each}
              </select>
            </label>
          </div>
          <div class="grid2" style="margin-top:4px">
            <label class="fld" title="Gaussian blur"><span>Blur</span><input class="pg-num" type="number" min="0" max="40" bind:value={blurPx}><span class="unit">px</span></label>
            <button type="button" class="btn subtle" onclick={() => playground.applyLayerFilter({ blurPx })}>Apply Blur</button>
          </div>
          <div class="grid2" style="margin-top:4px">
            <label class="fld" title="Contrast %"><span>Tone</span><input class="pg-num" type="number" min="50" max="160" bind:value={contrastPct}><span class="unit">%</span></label>
            <label class="fld" title="Saturation %"><span>Sat</span><input class="pg-num" type="number" min="30" max="170" bind:value={satPct}><span class="unit">%</span></label>
          </div>
          <div class="grid2" style="margin-top:4px">
            <button type="button" class="btn subtle" onclick={() => { playground.applyLayerFilter({ contrast: contrastPct, saturate: satPct }); contrastPct = 100; satPct = 100; }}>Apply Tone</button>
            <button type="button" class="btn subtle" onclick={() => playground.clearActiveLayer()}>Clear Layer</button>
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
  .pg-file-head { grid-column: 1; padding: 0 10px; background: var(--panel); border-right: 1px solid var(--line); display: flex; align-items: center; gap: 4px; position: relative; }
  .pg-top-tools { grid-column: 2 / span 2; }
  .pg-top-actions { grid-column: 4; padding: 0 12px; background: var(--panel); border-left: 1px solid var(--line); }
  .pg-name-inp { flex: 1; min-width: 0; border: 0; background: transparent; font: inherit; font-weight: 600; font-size: 13px; color: var(--text); padding: 4px 6px; border-radius: 6px; }
  .pg-name-inp:hover, .pg-name-inp:focus { background: var(--fill); outline: none; }
  .pg-dim-pill { font-family: var(--font-mono); font-size: 10.5px; color: var(--muted); background: var(--fill); border: 1px solid var(--line); border-radius: 6px; padding: 2px 6px; cursor: pointer; flex-shrink: 0; }
  .pg-dim-pill:hover { color: var(--text); border-color: var(--line-3); }
  .pg-preset-pop { left: 10px; top: 48px; width: 228px; }

  .tt.on { background: var(--accent-fill); color: var(--accent-text); }

  .pg-left { grid-column: 1; grid-row: 2 / span 2; border-right: 1px solid var(--line); padding: 12px 10px; gap: 10px; min-width: 0; overflow: hidden; }
  .pg-acts { display: inline-flex; align-items: center; gap: 2px; flex-shrink: 0; }
  .pg-layer-list { flex: 1; min-height: 0; overflow: auto; display: flex; flex-direction: column; gap: 1px; margin: 2px -2px 0; padding: 0 2px; }
  .pg-lrow .pg-leye { width: 18px; height: 18px; display: grid; place-items: center; background: none; border: 0; color: var(--muted); cursor: pointer; padding: 0; flex-shrink: 0; }
  .pg-lrow .pg-leye.off { opacity: 0.35; }
  .pg-lbadges { display: inline-flex; align-items: center; gap: 2px; margin-left: auto; flex-shrink: 0; }
  .pg-tag { font-size: 10px; font-weight: 700; color: var(--accent-text); background: var(--accent-fill); border-radius: 4px; padding: 0 4px; line-height: 15px; }
  .pg-lbtn { width: 20px; height: 20px; opacity: 0; }
  .pg-lrow:hover .pg-lbtn, .pg-lrow.sel .pg-lbtn { opacity: 1; }
  .pg-surface-foot { padding: 4px; }
  .pg-grain-seg { width: 100%; }

  .stage-dock { grid-column: 2; grid-row: 2 / span 2; }
  .pg-rail-sw { position: relative; width: 26px; height: 26px; margin-top: 2px; }
  .pg-sw-pri, .pg-sw-sec { position: absolute; width: 17px; height: 17px; border-radius: 5px; border: 1.5px solid #fff; box-shadow: 0 0 0 1px var(--line-3); cursor: pointer; padding: 0; }
  .pg-sw-pri { left: 0; top: 0; z-index: 2; }
  .pg-sw-sec { right: 0; bottom: 0; }

  .pg-stage {
    grid-column: 3; grid-row: 2; position: relative; overflow: hidden;
    background-color: var(--stage);
    background-image: radial-gradient(rgba(15, 23, 42, 0.09) 1px, transparent 1px);
    background-size: 20px 20px;
    cursor: crosshair; touch-action: none;
  }
  .pg-board-wrap { position: absolute; left: 50%; top: 50%; transform-origin: center center; background: #fff; box-shadow: 0 1px 3px rgba(15, 23, 42, 0.08), 0 12px 32px rgba(15, 23, 42, 0.12); }
  .pg-checker { position: absolute; inset: 0; background-image: linear-gradient(45deg, #f3f5f8 25%, transparent 25%), linear-gradient(-45deg, #f3f5f8 25%, transparent 25%), linear-gradient(45deg, transparent 75%, #f3f5f8 75%), linear-gradient(-45deg, transparent 75%, #f3f5f8 75%); background-size: 20px 20px; background-position: 0 0, 0 10px, 10px -10px, -10px 0; background-color: #ffffff; }
  .pg-canvas, .pg-ref-under, .pg-lasso-svg, .pg-grain, .pg-as-overlay { position: absolute; inset: 0; width: 100%; height: 100%; pointer-events: none; }
  .pg-view-seg { height: 26px; padding: 2px; width: auto; }
  .pg-view-seg button { padding: 0 8px; font-size: 11px; height: 22px; }
  .pg-ref-under { object-fit: contain; }
  .pg-grain-linen { opacity: .07; background-image: repeating-linear-gradient(0deg, rgba(0,0,0,.35) 0 1px, transparent 1px 4px), repeating-linear-gradient(90deg, rgba(0,0,0,.35) 0 1px, transparent 1px 4px); }
  .pg-grain-paper { opacity: .06; background-image: radial-gradient(rgba(0,0,0,.45) 0.7px, transparent 0.7px); background-size: 5px 5px; }
  .pg-brush-ring { position: absolute; border: 1.5px solid rgba(17, 19, 24, 0.75); box-shadow: 0 0 0 1px rgba(255, 255, 255, 0.85); border-radius: 999px; transform: translate(-50%, -50%); pointer-events: none; }
  .pg-lasso-pill { position: absolute; bottom: 12px; left: 50%; transform: translateX(-50%); background: var(--panel); border: 1px solid var(--line-2); border-radius: 999px; padding: 3px 10px; display: flex; align-items: center; gap: 8px; font-size: 11.5px; box-shadow: var(--shadow-island); }
  .pg-lasso-pill button { border: 0; background: var(--accent-fill); color: var(--accent-text); border-radius: 999px; padding: 2px 8px; font-size: 11px; font-weight: 600; cursor: pointer; }

  .pg-ref-win { position: absolute; top: 12px; left: 12px; width: 196px; background: var(--panel); border: 1px solid var(--line-2); border-radius: 12px; padding: 8px; display: flex; flex-direction: column; gap: 6px; box-shadow: var(--shadow-float); }
  .pg-ref-head { display: flex; justify-content: space-between; align-items: center; font-size: 12px; }
  .pg-ref-win img { width: 100%; max-height: 180px; object-fit: contain; border-radius: 8px; background: var(--fill); }
  .pg-upload-btn { justify-content: center; font-size: 12px; height: 28px; cursor: pointer; }

  .pg-hud { grid-column: 3; grid-row: 3; }

  .pg-right { grid-column: 4; grid-row: 2 / span 2; border-left: 1px solid var(--line); min-height: 0; overflow: hidden; }
  .pg-insp { flex: 1; min-height: 0; overflow-y: auto; padding-bottom: 16px; }
  .pg-right .sec { padding: 10px 12px; border-bottom: 1px solid var(--fill-2); }
  .pg-right .sec:last-child { border-bottom: 0; }
  .pg-right .grid2 { gap: 6px; }
  .pg-right .fld { gap: 5px; padding: 0 7px; font-size: 12px; }
  .pg-right .fld > span { font-size: 11px; }
  .pg-right .fld .unit { font-size: 10.5px; color: var(--muted); flex-shrink: 0; }
  .pg-right .btn { height: 30px; min-width: 0; padding: 0 8px; font-size: 12px; justify-content: center; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .pg-num { appearance: textfield; -moz-appearance: textfield; text-align: right; }
  .pg-num::-webkit-outer-spin-button, .pg-num::-webkit-inner-spin-button { -webkit-appearance: none; margin: 0; }
  .pg-sel { min-width: 0; height: 100%; font-family: var(--font-sans); font-size: 11.5px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .pg-lrow .nm { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .pg-file-head { min-width: 0; }
  .pg-name-inp { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .sec-meta { font-size: 11px; font-weight: 500; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 120px; }
  .pg-brush-grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 5px; }
  .pg-btile { padding: 7px 2px 5px; min-width: 0; }
  .pg-btile .icon-nm { font-size: 10.5px; max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; display: block; }
  .pg-btile.on { border-color: var(--accent); background: var(--accent-fill); color: var(--accent-text); }
  .pg-btile.on .icon-nm { color: var(--accent-text); font-weight: 600; }

  .pg-sv { position: relative; width: 100%; height: 124px; border-radius: 8px; overflow: hidden; cursor: crosshair; touch-action: none; border: 1px solid var(--line); }
  .pg-sv-w { position: absolute; inset: 0; background: linear-gradient(90deg, #fff, transparent); }
  .pg-sv-b { position: absolute; inset: 0; background: linear-gradient(0deg, #000, transparent); }
  .pg-sv-pin { position: absolute; width: 11px; height: 11px; border-radius: 99px; border: 2px solid #fff; box-shadow: 0 0 0 1px rgba(0,0,0,.45); transform: translate(-50%, -50%); pointer-events: none; }
  .pg-hue { width: 100%; height: 11px; appearance: none; border-radius: 99px; margin: 7px 0; background: linear-gradient(90deg, #f00, #ff0, #0f0, #0ff, #00f, #f0f, #f00); cursor: pointer; }
  .pg-dot-sm { width: 13px; height: 13px; border-radius: 4px; border: 1px solid var(--line-3); flex-shrink: 0; }
  .pg-pal-grid { display: grid; grid-template-columns: repeat(8, 1fr); gap: 4px; margin-top: 6px; }
  .pg-pal-chip { aspect-ratio: 1; border-radius: 5px; border: 1px solid rgba(15, 23, 42, 0.14); cursor: pointer; padding: 0; }
  .pg-pal-chip.on { outline: 2px solid var(--accent); outline-offset: 1px; }

  .pg-follow-btn { display: inline-flex; align-items: center; gap: 5px; height: 28px; padding: 0 9px; font-size: 12px; font-weight: 500; border-radius: 7px; white-space: nowrap; }
  .pg-follow-btn.follow-on { background: color-mix(in srgb, var(--pg-follow-color, #7c3aed) 14%, transparent); color: var(--pg-follow-color, #7c3aed); border-color: color-mix(in srgb, var(--pg-follow-color, #7c3aed) 45%, transparent); }
  .pg-agent-pill { position: absolute; top: 12px; right: 12px; z-index: 12; display: inline-flex; align-items: center; gap: 6px; height: 28px; padding: 0 10px 0 4px; border-radius: 999px; border: 1px solid var(--line-2); background: var(--panel); color: var(--text); font-size: 11.5px; font-weight: 500; cursor: pointer; box-shadow: var(--shadow-island); max-width: 240px; }
  .pg-agent-pill.following { border-color: var(--pg-follow-color, #7c3aed); }
  .pg-agent-dot { width: 20px; height: 20px; border-radius: 999px; color: #fff; font-size: 10.5px; font-weight: 700; display: grid; place-items: center; flex-shrink: 0; }
  .pg-agent-lbl { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-family: var(--font-mono); font-size: 10.5px; }
  .pg-stage.following { box-shadow: inset 0 0 0 2px color-mix(in srgb, var(--pg-follow-color, #7c3aed) 65%, transparent); }
  .pg-agent-overlay { position: absolute; inset: 0; width: 100%; height: 100%; pointer-events: none; z-index: 9; }
</style>
