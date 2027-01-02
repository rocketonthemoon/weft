<script lang="ts">
  // A command, in the quiet colours of weft's editor.
  import { highlightCode } from "./markdown.ts";

  let { text, lang = "sh" }: { text: string; lang?: string } = $props();
</script>

<code>{#each highlightCode(text, lang) as t, i (i)}{#if t.kind === "plain"}{t.text}{:else}<span class={t.kind}>{t.text}</span>{/if}{/each}</code>

<style>
  code { font: inherit; }
  .kw { color: var(--ink-hi); font-weight: 700; }
  .str { color: #b7cca0; }
  .num { color: #e0be9a; }
  .com { color: #969693; }
  .type { color: #a5c6d4; }
</style>
