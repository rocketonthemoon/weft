<script lang="ts">
  // A picture or a film, as large as the place that it is in: a tab, or what opens from the side or from below.
  import Film from "./Film.svelte";
  import type { View } from "./given.ts";

  let { view, why }: {
    view: View;
    /** Says why it does not show. */
    why?: (v: View) => Promise<string>;
  } = $props();

  const film = $derived(view.type.startsWith("video/"));
  let large = $state(false); // a picture in its own size
  let no = $state("");
  $effect.pre(() => { void view.url; large = false; no = ""; });

  async function fails() {
    const v = view;
    const s = (await why?.(v).catch(() => "")) || (film ? "This film can't be played here." : "This picture can't be shown here.");
    if (v === view) no = s;
  }
  // The connection is back.
  $effect(() => {
    const again = () => (no = "");
    window.addEventListener("weft-back", again);
    return () => window.removeEventListener("weft-back", again);
  });
</script>

<div class="stage" class:large>
  {#if no}<div class="no" role="alert"><p>{no}</p></div>
  {:else if film}
    {#key view.url}<Film src={view.url} name={view.name} onfail={fails} />{/key}
  {:else}
    {#key view.url}<button class="picture" type="button" data-first aria-label={large ? "Fit to screen" : "Actual size"} title={large ? "Fit to screen" : "Actual size"} onclick={() => (large = !large)}><img src={view.url} alt={view.name} onerror={fails} /></button>{/key}
  {/if}
</div>

<style>
  .stage { position: relative; display: flex; align-items: center; justify-content: safe center; flex: 1; min-width: 0; min-height: var(--media-min, 0); max-height: var(--media-max, none); overflow: auto; background: var(--well); color: var(--ink); touch-action: pan-x pan-y pinch-zoom; }
  .picture { display: flex; align-items: center; justify-content: center; width: 100%; height: var(--media-h, 100%); padding: 0; background: none; border: 0; cursor: zoom-in; }
  img { display: block; max-width: 100%; max-height: var(--media-max, 100%); object-fit: contain; }
  .large { display: block; }
  .large .picture { display: block; width: auto; height: auto; min-width: 100%; cursor: zoom-out; }
  .large img { max-width: none; max-height: none; margin: auto; }
  .no { display: flex; flex-direction: column; align-items: center; gap: 12px; max-width: 320px; padding: 20px; text-align: center; }
  .no p { margin: 0; }
  button:focus-visible { outline: 1.5px solid var(--ink-hi); outline-offset: -3px; }
</style>
