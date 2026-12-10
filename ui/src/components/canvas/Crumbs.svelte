<script lang="ts">
  // Under the project name in the top bar: the page, then the artboard of the selection (or the first artboard).
  import { flushSync } from "svelte";
  import { weft } from "../../lib/bridge.svelte.ts";

  let c = $state.raw({ page: "Page 1", artboard: "", badge: "", snapped: false });
  weft.events.addEventListener("overlay", () => { c = weft.overlay.crumbs; flushSync(); });
</script>

<span class="pg" id="crumb-page" title={c.page}>{c.page}</span>{#if c.artboard}<span class="sep">·</span>{/if}<span class="cur" id="crumb-ab" title={c.artboard}>{c.artboard}</span>
