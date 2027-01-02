<script module lang="ts">
  /** Where one stopped in each film, for when it is opened again. */
  const places = new Map<string, number>();
</script>

<script lang="ts">
  // A film with weft's own controls. Nothing plays or fills the screen before the person wants it to.
  import { clock, spoken } from "./given.ts";

  let { src, name, onfail }: {
    src: string;
    name: string;
    onfail?: () => void;
  } = $props();

  let stage: HTMLDivElement | undefined = $state();
  let video: HTMLVideoElement | undefined = $state();
  let paused = $state(true), ended = $state(false), waits = $state(false), at = $state(0), long = $state(0), ready = $state(false);
  let awake = $state(true); // the controls of a film that runs go away after a moment
  let filled = $state(false);
  let no = $state(false);
  const fails = () => (onfail ? onfail() : (no = true));

  function begin(node: HTMLVideoElement) {
    const film = src; // as it leaves, nobody knows that anymore
    const back = () => { const was = places.get(film); if (was && was < node.duration) node.currentTime = at = was; };
    node.addEventListener("loadedmetadata", back, { once: true });
    return { destroy: () => { if (node.ended || !node.currentTime) places.delete(film); else places.set(film, node.currentTime); } };
  }
  const canFill = typeof document !== "undefined" && (document.fullscreenEnabled || "webkitEnterFullscreen" in HTMLVideoElement.prototype);
  const shows = $derived(paused || awake);

  let timer = 0;
  function wake() {
    awake = true;
    clearTimeout(timer);
    timer = window.setTimeout(() => { if (!stage?.querySelector(".bar :focus-visible")) awake = false; }, 2500);
  }
  $effect(() => () => clearTimeout(timer));

  const play = () => { if (video) void (video.paused ? video.play().catch((e) => { if (e.name !== "AbortError") fails(); }) : video.pause()); };
  const go = (to: number) => { if (video && long) { video.currentTime = at = Math.min(long, Math.max(0, to)); ended = false; wake(); } };
  // Between two words from the film the line goes on smoothly.
  $effect(() => {
    if (paused || !video) return;
    let id = requestAnimationFrame(function next() { if (!video!.seeking) at = video!.currentTime; id = requestAnimationFrame(next); });
    return () => cancelAnimationFrame(id);
  });
  function fill() {
    if (document.fullscreenElement) void document.exitFullscreen();
    else if (stage?.requestFullscreen && document.fullscreenEnabled) void stage.requestFullscreen().catch(() => {});
    else (video as HTMLVideoElement & { webkitEnterFullscreen?: () => void })?.webkitEnterFullscreen?.();
  }

  function key(e: KeyboardEvent) {
    if (e.key === "Escape" && filled) return e.stopPropagation(); // it ends the full screen, and closes nothing
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    const on = e.target as HTMLElement;
    if ((e.key === " " && !on.closest("button")) || e.key === "k") { e.preventDefault(); play(); wake(); }
    else if (e.key === "ArrowLeft" || e.key === "ArrowRight") { e.preventDefault(); go(at + (e.key === "ArrowLeft" ? -5 : 5)); }
    else if (e.key === "f" && canFill) { e.preventDefault(); fill(); }
  }
</script>

<svelte:document onfullscreenchange={() => (filled = !!document.fullscreenElement)} />

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="film" class:quiet={!shows} bind:this={stage} onkeydown={key} onpointermove={(e) => { if (e.pointerType === "mouse") wake(); }}>
  {#if no}<p role="alert">This film can't be played here.</p>{:else}
  <!-- svelte-ignore a11y_media_has_caption, a11y_click_events_have_key_events -->
  <video bind:this={video} {src} aria-label={name} preload="metadata" playsinline use:begin bind:paused bind:duration={long}
    onclick={() => { if (shows && !paused) { clearTimeout(timer); awake = false; } else wake(); }}
    onplay={() => { ended = false; wake(); }} onended={() => (ended = true)} onseeked={(e) => (at = e.currentTarget.currentTime)}
    onwaiting={() => (waits = true)} onplaying={() => (waits = false)} oncanplay={() => { waits = false; ready = true; }} onerror={fails}></video>
  <div class="over" aria-hidden="true"></div>
  {#if waits && !paused}<i aria-hidden="true" class="wait codicon codicon-loading codicon-modifier-spin"></i>{/if}
  <button class="play" type="button" data-first aria-label={paused ? (ended ? "Play again" : "Play") : "Pause"} title={paused ? "Play (Space)" : "Pause (Space)"} onclick={play}><i aria-hidden="true" class="codicon codicon-{paused ? (ended ? 'debug-restart' : 'play') : 'debug-pause'}"></i></button>
  <div class="bar">
    <div class="line"><span>{clock(at)} / {clock(long)}</span>{#if canFill}<button class="icon" type="button" aria-label={filled ? "Leave full screen" : "Full screen"} title="{filled ? 'Leave full screen' : 'Full screen'} (F)" onclick={fill}><i aria-hidden="true" class="codicon codicon-screen-{filled ? 'normal' : 'full'}"></i></button>{/if}</div>
    <input type="range" aria-label="Where the film is" aria-valuetext="{spoken(at)} of {spoken(long)}" min="0" max={long || 1} step="any" value={at} disabled={!long} style:--at="{long ? (at / long) * 100 : 0}%" oninput={(e) => go(e.currentTarget.valueAsNumber)} />
  </div>
  {/if}
  <span class="sr" role="status">{ready || no ? "" : "Loading"}</span>
</div>

<style>
  .film { position: relative; display: grid; align-content: center; flex: 1; width: 100%; height: var(--media-h, 100%); min-width: 0; min-height: var(--media-min, 0); overflow: hidden; background: var(--well); color: var(--ink); }
  video { display: block; width: 100%; height: var(--media-h, 100%); max-height: var(--media-max, 100%); object-fit: contain; }
  .film:fullscreen video { height: 100%; max-height: none; }
  .icon { display: grid; place-items: center; flex: none; width: 44px; height: 44px; padding: 0; background: none; border: 0; border-radius: 2px; color: var(--ink-hi); cursor: pointer; }
  .icon:hover:enabled { background: var(--hover-2); }
  p { position: absolute; inset: 0; display: grid; place-content: center; margin: 0; }
  .over { position: absolute; inset: 0; background: rgb(0 0 0 / 38%); pointer-events: none; }
  .play { position: absolute; top: 50%; left: 50%; display: grid; place-items: center; width: 72px; height: 72px; padding: 0; translate: -50% -50%; background: color-mix(in srgb, var(--panel) 82%, transparent); border: 1px solid var(--edge-3); border-radius: 2px; color: var(--ink-hi); cursor: pointer; }
  .play:hover { background: var(--panel); border-color: var(--ink-hi); }
  .play .codicon { font-size: 32px; }
  .wait { position: absolute; top: 50%; left: 50%; translate: -50% 52px; color: var(--ink-hi); font-size: 20px; }
  .bar { position: absolute; right: 0; bottom: 0; left: 0; padding: 32px 16px 6px; background: linear-gradient(transparent, rgb(0 0 0 / 88%) 40px); pointer-events: none; }
  .bar input, .bar button { pointer-events: auto; }
  .line { display: flex; align-items: center; justify-content: space-between; min-height: 44px; margin-right: -12px; font-size: 13px; color: var(--ink-hi); font-variant-numeric: tabular-nums; }
  .over, .play, .bar { transition: opacity 0.18s ease-out; }
  .quiet .over, .quiet .play, .quiet .bar { opacity: 0; pointer-events: none; }
  .quiet .bar * { pointer-events: none; }
  .quiet { cursor: none; }
  .quiet .play:focus-visible, .quiet .bar:focus-within { opacity: 1; }
  input { display: block; width: 100%; height: 32px; margin: 0; appearance: none; background: none; cursor: pointer; touch-action: none; }
  input::-webkit-slider-runnable-track { height: 2px; background: linear-gradient(to right, var(--ink-hi) var(--at), var(--edge) var(--at)); }
  input::-webkit-slider-thumb { appearance: none; width: 6px; height: 20px; margin-top: -9px; border: 0; border-radius: 0; background: var(--ink-hi); }
  input::-moz-range-track { height: 2px; background: linear-gradient(to right, var(--ink-hi) var(--at), var(--edge) var(--at)); }
  input::-moz-range-thumb { width: 6px; height: 20px; border: 0; border-radius: 0; background: var(--ink-hi); }
  button:focus-visible, input:focus-visible { outline: 1.5px solid var(--ink-hi); outline-offset: -3px; }
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
</style>
