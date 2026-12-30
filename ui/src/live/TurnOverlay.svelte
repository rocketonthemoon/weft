<script lang="ts">
  // The page of the last turn, drawn over the page that is running: before, after, both split, or what differs.
  import { paint, type Mode, type Pair } from "./turnshots.svelte.ts";

  let { pair, mode, split, onchanged }: { pair: Pair; mode: Mode; split: number; onchanged: (n: number | null) => void } = $props();
  let canvas: HTMLCanvasElement;
  let drawn = 0;

  $effect(() => {
    const [p, m, s] = [pair, mode, split];
    const turn = ++drawn;
    paint(canvas, p, m, s).then((d) => { if (turn === drawn) onchanged(d ? d.changed : null); }, () => {});
  });
</script>

<canvas bind:this={canvas} aria-hidden="true"></canvas>

<style>
  canvas { position: absolute; left: 0; top: 0; pointer-events: none; image-rendering: auto; }
</style>
