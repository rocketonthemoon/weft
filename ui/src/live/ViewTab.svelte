<script lang="ts">
  // A picture or a film from the thread, in a tab. The talk stays open beside it.
  import type { View } from "./given.ts";
  import Look from "./Look.svelte";

  let { view, act }: { view: View; act?: { icon: string; label: string; run: (v: View) => unknown } } = $props();
</script>

<section aria-label={view.name}>
  <div class="top"><h2 title={view.path ?? view.name}>{view.name}</h2>{#if view.path && act}<button aria-label={act.label} title={act.label} onclick={() => act.run(view)}><i aria-hidden="true" class="codicon codicon-{act.icon}"></i></button>{/if}</div>
  <Look {view} />
</section>

<style>
  section { position: absolute; inset: 0; display: flex; flex-direction: column; background: var(--bg); color: var(--ink); }
  .top { display: flex; align-items: center; flex: none; gap: 10px; height: 40px; padding: 0 10px 0 18px; }
  h2 { flex: 1; min-width: 0; margin: 0; overflow: hidden; color: var(--ink-hi); font-size: 14px; font-weight: 600; line-height: 20px; text-overflow: ellipsis; white-space: nowrap; }
  button { display: grid; flex: none; place-items: center; width: 28px; height: 28px; border-radius: 2px; color: var(--ink-3); }
  button:hover { background: var(--hover-2); color: var(--ink-hi); }
</style>
