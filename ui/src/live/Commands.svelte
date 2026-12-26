<script lang="ts" module>
  /** Something that weft can do now. One that is "more" only shows when somebody looks for it. */
  export interface Command { name: string; icon: string; more?: boolean; run: () => void }
</script>

<script lang="ts">
  // All that weft can do now, with the keys for it.
  import Picker from "./Picker.svelte";
  import { key, shortcuts, sought } from "./shortcuts.ts";

  let { commands, onclose }: { commands: Command[]; onclose: () => void } = $props();
  const mac = /Mac/.test(navigator.platform);
  let text = $state("");
  const keys = new Map(shortcuts.flatMap((g) => g.list).map((s) => [s.name, s] as const).reverse()); // the first group wins
  const list = $derived.by(() => {
    const words = text.trim().toLowerCase().split(/\s+/).filter(Boolean);
    if (!words.length) return commands.filter((c) => !c.more);
    const fits = commands.filter((c) => { const s = keys.get(c.name); const all = (s ? sought(s, mac) : c.name).toLowerCase(); return words.every((w) => all.includes(w)); });
    const starts = (c: Command) => c.name.toLowerCase().startsWith(words[0]);
    return [...fits.filter(starts), ...fits.filter((c) => !starts(c))];
  });
</script>

<Picker name="All commands" field="What do you want to do?" hint="What do you want to do?" none="weft has nothing with this in its name." {list} bind:text id={(c) => c.name} onchoose={(c) => c.run()} {onclose}>
  {#snippet row(c)}<i aria-hidden="true" class="codicon codicon-{c.icon}"></i><span>{c.name}</span>{#if keys.has(c.name)}<em>{#each keys.get(c.name)!.keys[0].split(" ") as k, i (i)}{#if k === "then"}<small>then</small>{:else}<kbd>{key(k, mac)}</kbd>{/if}{/each}</em>{/if}{/snippet}
</Picker>

<style>
  i { flex: none; font-size: 14px; color: var(--ink-3); }
  span { flex: 1; min-width: 0; padding: 5px 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  em { display: flex; align-items: center; flex: none; gap: 4px; font-style: normal; }
  kbd { min-width: 22px; padding: 0 6px; border: 1px solid var(--line-2, var(--line)); border-radius: 2px; background: var(--field); color: var(--ink); font: 12px/18px var(--mono); font-feature-settings: "liga" 0, "calt" 0; text-align: center; white-space: nowrap; }
  small { margin: 0 3px; font-size: 12px; color: var(--ink-3); }
</style>
