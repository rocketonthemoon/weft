<script lang="ts">
  // Smooth freehand red SVG Bézier sketch overlay for a selected area mark, with Undo, Redo, Clear, and Done.
  import {
    clearSketch,
    createSketchHistory,
    extendStroke,
    finishStroke,
    normalizePoint,
    pushStroke,
    redoStroke,
    sameSketch,
    SKETCH_HALO,
    SKETCH_INK,
    startStroke,
    strokePath,
    strokeRoom,
    strokeWidthFor,
    undoStroke,
    type LiveStroke,
    type SketchHistory,
    type SketchStroke,
  } from "./sketch.ts";

  let {
    width,
    height,
    zoom = 1,
    number = 1,
    strokes,
    active,
    onchange,
    ondone,
  }: {
    width: number;
    height: number;
    zoom?: number;
    number?: number;
    strokes: readonly SketchStroke[];
    active: boolean;
    onchange: (next: SketchStroke[]) => void;
    ondone: () => void;
  } = $props();

  const MIN_STEP_PX = 2.5;

  let history = $state<SketchHistory>({ strokes: [], undone: [] });
  let live = $state<LiveStroke | null>(null);
  let lastPx = { x: 0, y: 0 };

  // Keep local history synced when switching marks or when strokes change externally.
  $effect(() => {
    if (!sameSketch(history.strokes, strokes)) {
      history = createSketchHistory(strokes);
    }
  });

  // Cancel any in-progress stroke when leaving sketch mode.
  $effect(() => {
    if (!active && live) live = null;
  });

  const pointsLeft = $derived(strokeRoom(history.strokes));
  const full = $derived(pointsLeft === 0 && !live);
  const inkWidth = $derived(strokeWidthFor(width, height));
  const shown = $derived(live ? [...history.strokes, live] : history.strokes);
  const canUndo = $derived(!!live || history.strokes.length > 0);
  const canRedo = $derived(!live && history.undone.length > 0);
  const canClear = $derived(!!live || history.strokes.length > 0);
  const uiScale = $derived(1 / Math.max(0.1, zoom));

  function commit(next: SketchHistory) {
    history = next;
    onchange(next.strokes);
  }

  function undo() {
    if (live) {
      live = null;
      return;
    }
    const next = undoStroke(history);
    if (next !== history) commit(next);
  }

  function redo() {
    if (live) return;
    const next = redoStroke(history);
    if (next !== history) commit(next);
  }

  function clear() {
    live = null;
    const next = clearSketch(history);
    if (next !== history) commit(next);
  }

  function onKeyDown(e: KeyboardEvent) {
    if (!active) return;
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      live = null;
      ondone();
      return;
    }
    const cmd = e.ctrlKey || e.metaKey;
    const k = e.key.toLowerCase();
    if (cmd && !e.altKey && (k === "y" || (k === "z" && e.shiftKey))) {
      e.preventDefault();
      e.stopPropagation();
      redo();
      return;
    }
    if (cmd && !e.altKey && k === "z" && !e.shiftKey) {
      e.preventDefault();
      e.stopPropagation();
      undo();
      return;
    }
    if (e.key === "Enter" && !(e.target as Element | null)?.closest?.("button")) {
      e.preventDefault();
      e.stopPropagation();
      live = null;
      ondone();
    }
  }

  function pointAt(e: PointerEvent, el: HTMLElement) {
    const bounds = el.getBoundingClientRect();
    const px = Math.min(bounds.width, Math.max(0, e.clientX - bounds.left));
    const py = Math.min(bounds.height, Math.max(0, e.clientY - bounds.top));
    return {
      px: { x: px, y: py },
      unit: normalizePoint(px, py, bounds.width, bounds.height),
    };
  }

  function onPointerDown(e: PointerEvent) {
    if (!active || e.button !== 0) return;
    e.stopPropagation();
    e.preventDefault();
    if (pointsLeft === 0) return;
    const el = e.currentTarget as HTMLElement;
    try {
      el.setPointerCapture(e.pointerId);
    } catch {
      // Synthetic pointers in tests may decline capture.
    }
    const { px, unit } = pointAt(e, el);
    lastPx = px;
    live = startStroke(unit);
  }

  function onPointerMove(e: PointerEvent) {
    if (!live) return;
    e.stopPropagation();
    const { px, unit } = pointAt(e, e.currentTarget as HTMLElement);
    if (Math.hypot(px.x - lastPx.x, px.y - lastPx.y) < MIN_STEP_PX) return;
    lastPx = px;
    live = extendStroke(live, unit, pointsLeft);
  }

  function finishLive(e: PointerEvent) {
    const current = live;
    if (!current) return;
    e.stopPropagation();
    live = null;
    const simplified = finishStroke(current);
    commit(pushStroke(history, simplified));
  }

  function stopPointer(e: PointerEvent) {
    e.stopPropagation();
  }
</script>

<svelte:window onkeydown={onKeyDown} />

{#if shown.length > 0 && width > 0 && height > 0}
  <svg
    class="sketch-svg"
    viewBox="0 0 {width} {height}"
    fill="none"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
  >
    {#each shown as stroke, i (i)}
      {@const d = strokePath(stroke.points, width, height)}
      {#if d}
        <path {d} stroke={SKETCH_HALO} stroke-width={inkWidth + 3} />
        <path {d} stroke={SKETCH_INK} stroke-width={inkWidth} />
      {/if}
    {/each}
  </svg>
{/if}

{#if active}
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
  <div
    class="sketch-surface"
    class:full
    role="img"
    aria-label="Sketch on selected area {number}"
    onpointerdown={onPointerDown}
    onpointermove={onPointerMove}
    onpointerup={finishLive}
    onpointercancel={finishLive}
  ></div>

  <div
    class="sketch-toolbar"
    role="toolbar"
    aria-label="Sketch tools for area {number}"
    style:--scale={uiScale}
    onpointerdown={stopPointer}
    onpointermove={stopPointer}
    onpointerup={stopPointer}
    onmousedown={(e) => e.preventDefault()}
    tabindex="-1"
  >
    {#if full}
      <span class="status" role="status">Full</span>
    {/if}
    <button
      type="button"
      disabled={!canUndo}
      aria-label="Undo stroke"
      title="Undo stroke (Ctrl+Z)"
      onclick={undo}
    ><i aria-hidden="true" class="codicon codicon-discard"></i></button>
    <button
      type="button"
      disabled={!canRedo}
      aria-label="Redo stroke"
      title="Redo stroke (Ctrl+Shift+Z)"
      onclick={redo}
    ><i aria-hidden="true" class="codicon codicon-redo"></i></button>
    <button
      type="button"
      disabled={!canClear}
      aria-label="Clear sketch"
      title="Clear sketch"
      onclick={clear}
    ><i aria-hidden="true" class="codicon codicon-trash"></i></button>
    <span class="sep" aria-hidden="true"></span>
    <button
      type="button"
      class="done"
      aria-label="Done sketching"
      title="Done sketching (Esc)"
      onclick={() => { live = null; ondone(); }}
    ><i aria-hidden="true" class="codicon codicon-check"></i><span>Done</span></button>
  </div>
{/if}

<style>
  .sketch-svg {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    pointer-events: none;
    overflow: hidden;
  }
  .sketch-surface {
    position: absolute;
    inset: 0;
    pointer-events: auto;
    cursor: crosshair;
    touch-action: none;
    box-shadow: inset 0 0 0 calc(2px * var(--u, 1)) #ef4444;
  }
  .sketch-surface.full {
    cursor: not-allowed;
  }
  .sketch-toolbar {
    position: absolute;
    left: 50%;
    top: calc(100% + 8px * var(--scale, 1));
    z-index: 6;
    display: flex;
    align-items: center;
    gap: 2px;
    height: 32px;
    padding: 0 4px;
    border: 1px solid var(--edge-2);
    border-radius: 2px;
    background: var(--over);
    color: var(--ink);
    box-shadow: 0 4px 14px rgb(0 0 0 / 35%);
    pointer-events: auto;
    white-space: nowrap;
    transform: translateX(-50%) scale(var(--scale, 1));
    transform-origin: 50% 0;
  }
  .sketch-toolbar .status {
    padding: 0 6px;
    font-size: 11px;
    color: var(--ink-3);
  }
  .sketch-toolbar .sep {
    width: 1px;
    height: 16px;
    margin: 0 2px;
    background: var(--line-2);
  }
  .sketch-toolbar button {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 4px;
    min-width: 24px;
    height: 24px;
    padding: 0 4px;
    border-radius: 2px;
    color: var(--ink);
    font-size: 12px;
  }
  .sketch-toolbar button:hover:enabled {
    background: var(--hover-2);
    color: var(--ink-hi);
  }
  .sketch-toolbar button:disabled {
    color: var(--off);
    cursor: default;
  }
  .sketch-toolbar button.done {
    padding: 0 8px 0 6px;
    background: var(--blue);
    color: var(--on);
    font-weight: 600;
  }
  .sketch-toolbar button.done:hover:enabled {
    background: var(--blue-hover);
    color: var(--on);
  }
</style>
