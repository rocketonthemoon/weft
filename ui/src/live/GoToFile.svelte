<script lang="ts">
  // Opens a file by a part of its name.
  import { call } from "./api.ts";
  import { fileIcon } from "./icons.ts";
  import Picker from "./Picker.svelte";

  let { project, open, onopen, onclose, onerror }: { project: number; open: string[]; onopen: (path: string) => void; onclose: () => void; onerror: (e: unknown) => void } = $props();
  let text = $state("");
  let list = $state.raw<string[] | null>(null);
  let turn = 0;
  const base = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const dir = (p: string) => p.slice(0, Math.max(0, p.lastIndexOf("/")));

  let alive = true;
  $effect(() => { alive = true; return () => { alive = false; }; });
  $effect(() => {
    const q = text.trim();
    const n = ++turn;
    call<string[]>("GET", `/live/files?project=${project}&q=${encodeURIComponent(q)}`).then((l) => {
      if (!alive || n !== turn) return;
      list = q ? l : [...new Set([...open, ...l])].slice(0, 30); // what is open comes first
    }, (e) => {
      if (!alive || n !== turn) return;
      onerror(e);
      onclose();
    });
  });
</script>

<Picker name="Go to a file" field="Name of the file" hint="Go to a file by its name" none="No file has this in its name." {list} bind:text id={(p) => p} title={(p) => p} onchoose={onopen} {onclose}>
  {#snippet row(p)}<i aria-hidden="true" class="codicon codicon-{fileIcon(p)}"></i><span>{base(p)}</span><small>{dir(p)}</small>{#if open.includes(p)}<em>open</em>{/if}{/snippet}
</Picker>

<style>
  i { flex: none; font-size: 14px; color: var(--ink-3); }
  span { flex: none; max-width: 60%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  small { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 12px; color: var(--ink-3); }
  em { flex: none; font-size: 12px; font-style: normal; color: var(--ink-3); }
</style>
