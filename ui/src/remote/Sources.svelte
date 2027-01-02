<script lang="ts">
  // The pages of the web that an answer stands on. Each opens in the browser.
  import SiteLogo from "../live/SiteLogo.svelte";
  import { hostOf, type Source } from "../live/sources.ts";
  let { list }: { list: Source[] } = $props();
</script>

<ul aria-label="Sources">
  {#each list as s (s.url)}
    <li><a href={s.url} target="_blank" rel="noopener noreferrer"><SiteLogo site={hostOf(s)} size={24} /><span class="what"><b>{s.title}</b><small>{s.site}</small></span><i aria-hidden="true" class="codicon codicon-link-external"></i></a></li>
  {/each}
</ul>

<style>
  ul { margin: 0; padding: 0; list-style: none; }
  a { display: flex; align-items: center; gap: 12px; width: calc(100% + 32px); min-height: 56px; margin: 0 -16px; padding: 6px 16px; color: var(--ink-hi); text-decoration: none; }
  a:active { background: var(--over); }
  i { flex: none; color: var(--ink-3); font-size: 16px; }
  i:last-child { font-size: 14px; }
  .what { flex: 1; min-width: 0; }
  b, small { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  b { font-size: 15px; font-weight: 500; line-height: 21px; }
  small { color: var(--ink-3); font-size: 13px; line-height: 18px; }
  @media (hover: hover) { a:hover { background: var(--over); } }
</style>
