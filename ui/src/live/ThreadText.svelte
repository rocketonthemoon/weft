<script lang="ts">
  // The open thread as Markdown, in a tab. It is what weft keeps of the thread; nothing is written into the project.
  import { onMount, untrack } from "svelte";
  import type { Agents } from "./agents.svelte.ts";
  import { settings } from "./settings.svelte.ts";
  import { asMarkdown } from "./threadText.ts";

  let { agents, onerror, onnote }: { agents: Agents; onerror: (e: unknown) => void; onnote: (s: string, brief?: boolean) => void } = $props();

  let box: HTMLElement;
  let shown = $state.raw<ReturnType<typeof import("./editor.ts").reader> | null>(null);
  const t = $derived(agents.thread);
  const name = $derived(`${(t?.title || "New thread").replace(/[\\/:*?"<>|\s]+/g, " ").trim().slice(0, 60)}.md`);
  const text = $derived(asMarkdown(t?.title ?? "", t ? agents.nameOf(t) : agents.agent?.name ?? "Agent", agents.entries, t?.used && t.size ? { used: t.used, size: t.size } : undefined));

  onMount(() => {
    let gone = false;
    import("./editor.ts").then((m) => { if (!gone) shown = m.reader(box, untrack(() => text), settings.now, "The thread as Markdown"); }, onerror);
    return () => { gone = true; shown?.close(); };
  });
  // While the agent works, not at each word.
  let due = 0;
  $effect(() => {
    const [r, now] = [shown, text];
    if (!r) return;
    clearTimeout(due);
    due = window.setTimeout(() => r.text(now), 250);
    return () => clearTimeout(due);
  });
  $effect(() => { shown?.looks(settings.now); });
  const copy = () => navigator.clipboard.writeText(text).then(() => onnote("Copied", true), onerror);
</script>

<section aria-label="Thread as Markdown">
  <div class="bar"><b title={name}>{name}</b><span>Read only</span><span class="space"></span><button onclick={copy}>Copy all</button></div>
  <div class="editor" bind:this={box}></div>
</section>

<style>
  section { position: absolute; inset: 0; display: flex; flex-direction: column; background: var(--bg); }
  .bar { display: flex; align-items: center; gap: 14px; flex: none; height: 40px; padding: 0 18px 0 16px; color: var(--ink-3); }
  b { overflow: hidden; font: 12px/19px var(--mono); color: var(--ink-hi); text-overflow: ellipsis; white-space: nowrap; }
  span { white-space: nowrap; }
  .space { flex: 1; }
  button { height: 28px; color: var(--ink); }
  button:hover { color: var(--ink-hi); }
  .editor { flex: 1; min-height: 0; }
</style>
