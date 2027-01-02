<script lang="ts">
  // A picture or a film in front of everything. It is as large as the window allows, and only the person makes it fill the screen.
  import { fade } from "svelte/transition";
  import Film from "./Film.svelte";
  import type { View } from "./given.ts";
  import { still, TIME } from "./motion.ts";

  export interface Act { icon: string; label: string; run: (v: View) => unknown }
  let { view, acts = [], why, hold, onclose }: {
    view: View;
    acts?: Act[];
    /** Says why it does not show. */
    why?: (v: View) => Promise<string>;
    /** Runs while it is open, and gives back what ends that. */
    hold?: (node: HTMLDialogElement, close: () => void) => () => void;
    onclose: () => void;
  } = $props();

  const film = $derived(view.type.startsWith("video/"));
  let player: { stop: () => void; key: (e: KeyboardEvent) => void } | undefined = $state();
  let large = $state(false); // a picture in its own size
  let no = $state("");
  let busy = $state("");

  async function fails() {
    const v = view;
    const s = (await why?.(v).catch(() => "")) || (film ? "This film can't be played here." : "This picture can't be shown here.");
    if (v === view) no = s;
  }
  async function act(a: Act) {
    busy = a.label;
    try { await a.run(view); } finally { busy = ""; }
  }

  function onkeydown(e: KeyboardEvent) {
    if (e.key === "Escape" && !document.fullscreenElement) { e.preventDefault(); e.stopPropagation(); return onclose(); }
    if (!no) player?.key(e);
  }

  function setup(node: HTMLDialogElement) {
    const before = document.activeElement as HTMLElement | null;
    node.showModal();
    node.querySelector<HTMLElement>("[data-first]")?.focus();
    const off = hold?.(node, onclose);
    const go = () => { player?.stop(); off?.(); leave = () => {}; node.close(); node.inert = true; node.setAttribute("popover", "manual"); node.showPopover?.(); if (before?.isConnected) before.focus(); };
    let leave = go;
    node.addEventListener("outrostart", () => leave());
    return { destroy: () => leave() };
  }
  /** It grows out of the small one that was pressed. */
  function grow(node: HTMLElement) {
    const from = view.from;
    const size = node instanceof HTMLVideoElement ? "loadedmetadata" : "load";
    const run = () => {
      const to = node.getBoundingClientRect();
      if (!from?.width || !to.width || still()) return;
      const by = Math.max(from.width / to.width, from.height / to.height);
      node.animate([{ transform: `translate(${from.left + from.width / 2 - to.left - to.width / 2}px, ${from.top + from.height / 2 - to.top - to.height / 2}px) scale(${by})` }, { transform: "none" }], { duration: TIME, easing: "cubic-bezier(0.2, 0, 0, 1)" });
    };
    if (node instanceof HTMLImageElement && node.complete) run();
    else node.addEventListener(size, run, { once: true });
  }
</script>

<dialog aria-label={view.name} use:setup transition:fade|global={{ duration: still() ? 0 : TIME }} oncancel={(e) => { e.preventDefault(); onclose(); }} {onkeydown} onclick={(e) => { if (e.target === e.currentTarget) onclose(); }}>
  <div class="inner">
    <div class="top">
      <button class="icon" type="button" data-first aria-label="Close" title="Close (Esc)" onclick={onclose}><i aria-hidden="true" class="codicon codicon-close"></i></button>
      <h2 title={view.file ?? view.name}>{view.name}</h2>
      {#each acts as a (a.label)}<button class="icon" type="button" aria-label={a.label} title={a.label} disabled={busy === a.label} onclick={() => act(a)}><i aria-hidden="true" class="codicon codicon-{busy === a.label ? 'loading codicon-modifier-spin' : a.icon}"></i></button>{/each}
    </div>
    <div class="stage" class:large>
      {#if no}<div class="no" role="alert"><p>{no}</p>{#each acts.filter((a) => a.icon === "cloud-download") as a (a.label)}<button type="button" onclick={() => act(a)}>{a.label}</button>{/each}</div>
      {:else if film}
        {#key view.url}<Film bind:this={player} src={view.url} name={view.name} began={grow} onfail={fails} />{/key}
      {:else}
        <button class="picture" type="button" aria-label={large ? "Fit to screen" : "Actual size"} onclick={() => (large = !large)}><img src={view.url} alt={view.name} use:grow onerror={fails} /></button>
      {/if}
    </div>
  </div>
</dialog>

<style>
  dialog { position: fixed; inset: 0; width: 100%; height: var(--app-h, 100%); max-width: none; max-height: none; margin: 0; padding: 0; overflow: hidden; background: var(--well); border: 0; color: var(--ink); }
  dialog::backdrop { background: var(--scrim); }
  .inner { display: flex; flex-direction: column; box-sizing: border-box; height: 100%; padding: var(--safe-t, 0) var(--safe-r, 0) var(--safe-b, 0) var(--safe-l, 0); }
  @media (min-width: 800px) { dialog { inset: 0; width: min(1200px, 100% - 96px); height: calc(var(--app-h, 100%) - 80px); margin: auto; border: 1px solid var(--line-2); } }
  .top { display: flex; align-items: center; gap: 4px; flex: none; min-height: 52px; padding: 0 4px; background: var(--panel); border-bottom: 1px solid var(--line); }
  h2 { flex: 1; min-width: 0; margin: 0 4px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 15px; line-height: 22px; font-weight: 600; color: var(--ink-hi); }
  .icon { display: grid; place-items: center; flex: none; width: 44px; height: 44px; padding: 0; background: none; border: 0; border-radius: 2px; color: var(--ink-hi); cursor: pointer; }
  .icon:hover:enabled { background: var(--hover-2); }
  .stage { position: relative; display: flex; align-items: center; justify-content: safe center; flex: 1; min-height: 0; overflow: auto; background: var(--well); touch-action: pan-x pan-y pinch-zoom; }
  .picture { display: flex; align-items: center; justify-content: center; width: 100%; height: 100%; padding: 0; background: none; border: 0; cursor: zoom-in; }
  img { display: block; max-width: 100%; max-height: 100%; object-fit: contain; }
  .large { display: block; }
  .large .picture { display: block; width: auto; height: auto; min-width: 100%; cursor: zoom-out; }
  .large img { max-width: none; max-height: none; margin: auto; }
  .no { display: flex; flex-direction: column; align-items: center; gap: 12px; max-width: 320px; padding: 20px; text-align: center; }
  .no p { margin: 0; }
  .no button { min-height: 44px; padding: 0 16px; background: none; border: 1px solid var(--edge); border-radius: 2px; color: var(--ink-hi); cursor: pointer; }
  button:focus-visible { outline: 1.5px solid var(--ink-hi); outline-offset: -3px; }
</style>
