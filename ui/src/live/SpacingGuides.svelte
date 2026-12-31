<script lang="ts">
  // Spacing redline guides and CSS px badges shown while holding Option/Alt in design or comment mode.
  import { lineMidpoint, type SpacingMeasurement } from "./measure.ts";

  let { measurement }: { measurement: SpacingMeasurement } = $props();
</script>

<div class="redlines" aria-hidden="true">
  <div
    class="target"
    style:left="{measurement.target.x}px"
    style:top="{measurement.target.y}px"
    style:width="{measurement.target.width}px"
    style:height="{measurement.target.height}px"
  ></div>
  {#each measurement.guides as g, i (`g-${i}`)}
    <div
      class="guide {g.orientation}"
      style:left="{g.x1}px"
      style:top="{g.y1}px"
      style:width={g.orientation === "h" ? `${g.x2 - g.x1}px` : undefined}
      style:height={g.orientation === "v" ? `${g.y2 - g.y1}px` : undefined}
    ></div>
  {/each}
  {#each measurement.lines as line, i (`l-${i}`)}
    {@const mid = lineMidpoint(line)}
    <div
      class="line {line.orientation}"
      style:left="{line.x1}px"
      style:top="{line.y1}px"
      style:width={line.orientation === "h" ? `${line.x2 - line.x1}px` : undefined}
      style:height={line.orientation === "v" ? `${line.y2 - line.y1}px` : undefined}
    ></div>
    <span class="badge" style:left="{mid.x}px" style:top="{mid.y}px">{line.px}px</span>
  {/each}
</div>

<style>
  .redlines { position: absolute; inset: 0; pointer-events: none; z-index: 3; }
  .target { position: absolute; border: calc(1px * var(--u)) dashed var(--madder); }
  .guide { position: absolute; pointer-events: none; }
  .guide.h { height: 0; border-top: calc(1px * var(--u)) dashed var(--madder); opacity: 0.75; }
  .guide.v { width: 0; border-left: calc(1px * var(--u)) dashed var(--madder); opacity: 0.75; }
  .line { position: absolute; background: var(--madder); pointer-events: none; }
  .line.h { height: calc(1px * var(--u)); transform: translateY(-50%); }
  .line.v { width: calc(1px * var(--u)); transform: translateX(-50%); }
  .line.h::before, .line.h::after {
    content: ""; position: absolute; top: 50%; width: calc(1px * var(--u)); height: calc(7px * var(--u));
    background: var(--madder); transform: translateY(-50%);
  }
  .line.h::before { left: 0; }
  .line.h::after { right: 0; }
  .line.v::before, .line.v::after {
    content: ""; position: absolute; left: 50%; height: calc(1px * var(--u)); width: calc(7px * var(--u));
    background: var(--madder); transform: translateX(-50%);
  }
  .line.v::before { top: 0; }
  .line.v::after { bottom: 0; }
  .badge {
    position: absolute; padding: 1px 4px; border-radius: 2px; background: var(--madder); color: #131313;
    font: 600 10px/13px var(--mono); font-variant-numeric: tabular-nums; white-space: nowrap;
    box-shadow: 0 0 0 1px color-mix(in srgb, var(--panel) 80%, transparent);
    transform: translate(-50%, -50%) scale(var(--u)); transform-origin: 50% 50%;
  }
</style>
