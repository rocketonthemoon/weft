<script lang="ts">
  // The list of all keys, or of those that fit what the person looks for.
  import { key, shortcuts, sought, type Shortcut } from "./shortcuts.ts";

  let { fits }: { fits?: (text: string) => boolean } = $props();
  const mac = /Mac/.test(navigator.platform);
  const shown = $derived(shortcuts.map((g) => ({ ...g, list: fits ? g.list.filter((s: Shortcut) => fits(sought(s, mac))) : g.list })).filter((g) => g.list.length));
  const slug = (name: string) => name.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");
</script>

<div class="all">
  {#each shown as g (g.name)}
    {@const id = `keys-${slug(g.name)}`}
    <section>
      <h2 {id}>{g.name}</h2>
      <dl aria-labelledby={id}>
        {#each g.list as s (s.name)}
          <div><dt>{s.name}</dt><dd>{#each s.keys as way, i (way)}{#if i}<small>or</small>{/if}<span class="chord">{#each way.split(" ") as k, j (j)}{#if k === "then"}<small>then</small>{:else}<kbd>{key(k, mac)}</kbd>{/if}{/each}</span>{/each}</dd></div>
        {/each}
      </dl>
    </section>
  {/each}
</div>

<style>
  .all { columns: 380px 2; column-gap: 72px; max-width: 1000px; }
  section { break-inside: avoid; padding-bottom: 20px; }
  h2 { margin: 0; font-size: 13px; line-height: 28px; font-weight: 600; color: var(--ink-hi); }
  dl { margin: 0; }
  dl div { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 4px 12px; min-height: 30px; }
  dt { min-width: 0; color: var(--ink); user-select: text; }
  dd { display: flex; flex-wrap: wrap; justify-content: flex-end; align-items: center; gap: 4px; min-width: 0; margin: 0; }
  .chord { display: inline-flex; align-items: center; gap: 4px; flex: none; white-space: nowrap; }
  kbd { min-width: 24px; padding: 0 7px; border: 1px solid var(--line-2, var(--line)); border-radius: 2px; background: var(--field); color: var(--ink); font: 12px/20px var(--mono); font-feature-settings: "liga" 0, "calt" 0; text-align: center; white-space: nowrap; }
  small { margin: 0 3px; font-size: 12px; color: var(--ink-3); }
</style>
