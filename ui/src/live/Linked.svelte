<script lang="ts">
  // Text as it is, in which a web address can be opened.
  import { reaches } from "./away.ts";
  import { linked } from "./markdown.ts";

  let { text }: { text: string } = $props();
  const parts = $derived(linked(text));
</script>

{#each parts as p, i (i)}{#if p.kind === "link" && reaches(p.to)}<a href={p.to} title={p.to} target="_blank" rel="noopener noreferrer">{p.text}</a>{:else}{p.text}{/if}{/each}

<style>
  a { color: inherit; text-decoration: underline var(--edge); text-underline-offset: 3px; overflow-wrap: anywhere; }
  a:hover { color: var(--ink-hi); text-decoration-color: var(--ink-hi); }
</style>
