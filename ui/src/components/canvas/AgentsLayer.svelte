<script lang="ts">
  // Live agent indicators: a Figma-style cursor per agent at what it is working on (click it to go there), and a
  // zoom-scaled 2×16 dot strip above the artboard it works in. Nothing covers the design: new layers draw their
  // own outline and fade in (render.ts).
  import { flushSync } from "svelte";
  import { fade } from "svelte/transition";
  import { weft } from "../../lib/bridge.svelte.ts";

  let a: import("../../editor/render.ts").Overlay["agents"] = $state.raw({
    boxes: [],
    cursors: [],
    shimmers: [],
    ghost: null,
    dots: [],
  });
  weft.events.addEventListener("overlay", () => { a = weft.overlay.agents; flushSync(); });

  // Deterministic wave timing for 2×16 floating dot-matrix strip (Paper-style staggered twinkle).
  const STRIP_DOTS = Array.from({ length: 32 }, (_, i) => {
    const col = i % 16;
    const row = Math.floor(i / 16);
    const wave = (col * 0.11 + row * 0.37 + ((col * 7 + row * 3) % 5) * 0.19) % 1.4;
    const dur = 1.25 + ((col * 3 + row * 5) % 4) * 0.18;
    return { i, delay: -Number(wave.toFixed(2)), dur: Number(dur.toFixed(2)) };
  });
</script>

{#each a.dots as d (d.id)}
  <div class="agent-dots" style:left="{d.x}px" style:top="{d.y}px" style:transform="scale({d.scale})" style:--dots-color={d.color} aria-hidden="true">
    {#each STRIP_DOTS as dot (dot.i)}
      <i style:--dot-delay="{dot.delay}s" style:--dot-dur="{dot.dur}s"></i>
    {/each}
  </div>
{/each}
{#each a.cursors as c (c.id)}
  <div
    class="agent-cursor"
    class:look={c.look}
    class:flip-x={c.flipX}
    class:flip-y={c.flipY}
    style:left="{c.x}px"
    style:top="{c.y}px"
    style:--cursor-color={c.color || "var(--ai)"}
    role="img"
    aria-label={`${c.name}${c.sub ? `: ${c.sub}` : ""}`}
    transition:fade={{ duration: 180 }}
  >
    <svg viewBox="0 0 20 22" aria-hidden="true"><path d="M2 1.5l15 8.2-6.6 1.6-3.2 6.3z" /></svg>
    <span class="agent-cursor-tag"><strong>{c.name}</strong>{#if c.sub}<span>{c.sub}</span>{/if}</span>
  </div>
{/each}
