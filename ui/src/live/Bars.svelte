<script lang="ts" module>
  export interface Bar {
    key: string;
    kind: "bad" | "warn" | "calm";
    text: string;
    strong?: string; // before the text
    icon?: string;
    acts?: { name: string; go: () => unknown; first?: boolean }[];
    shut?: () => void;
  }
</script>

<script lang="ts">
  // What the person should know, above the canvas. Only the most serious one shows; the others are a click away, so that the pages keep their room.
  let { bars, busy }: { bars: Bar[]; busy: boolean } = $props();
  let open = $state(false);
  let at = $state(""); // the bar whose action runs
  const more = $derived(bars.length - 1);
  $effect(() => { if (more < 1) open = false; });
  async function act(b: Bar, go: () => unknown) {
    at = b.key;
    try { await go(); } finally { at = ""; }
  }
</script>

{#snippet one(b: Bar, first: boolean)}
  <div class="problem {b.kind}" role={b.kind === "calm" ? "status" : "alert"}>
    <i aria-hidden="true" class="codicon codicon-{b.icon ?? { bad: 'error', warn: 'warning', calm: 'info' }[b.kind]}"></i>
    <span>{#if b.strong}<b>{b.strong}</b>{" "}{/if}{b.text}</span>
    {#each b.acts ?? [] as a (a.name)}<button class="link" class:first={a.first} disabled={busy || at === b.key} onclick={() => act(b, a.go)}>{a.name}</button>{/each}
    {#if first && more}<button class="link more" aria-expanded={open} onclick={() => (open = !open)}>{open ? "Show only this" : `${more} more`}<i aria-hidden="true" class="codicon codicon-chevron-{open ? 'up' : 'down'}"></i></button>{/if}
    {#if b.shut}<button class="icon" aria-label="Dismiss" title="Dismiss" onclick={b.shut}><i aria-hidden="true" class="codicon codicon-close"></i></button>{/if}
  </div>
{/snippet}

<div class="bars">
  {#each open ? bars : bars.slice(0, 1) as b, i (b.key)}{@render one(b, !i)}{/each}
</div>

<style>
  .bars { max-height: 40vh; overflow: auto; }
  .problem { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 8px; padding: 6px 12px; color: var(--ink-hi); user-select: text; }
  .problem + .problem { border-top: 1px solid var(--line-2); }
  .bad { background: #3a1d1d; }
  .warn { background: #3a2d14; }
  .calm { background: #1d2b3a; }
  .problem > i { color: var(--red); }
  .warn > i { color: #e2c08d; }
  .calm > i { color: #4daafc; }
  span { flex: 1 1 200px; min-width: 0; overflow-wrap: anywhere; }
  b { font-weight: 600; }
  .link { flex: none; min-height: 22px; color: #4daafc; }
  .link:hover { text-decoration: underline; }
  .link:disabled { opacity: 0.5; cursor: default; }
  .link.first { font-weight: 600; }
  .more { display: flex; align-items: center; gap: 2px; color: var(--ink-hi); }
  .icon { display: grid; place-items: center; flex: none; width: 22px; height: 22px; border-radius: 5px; }
  .icon:hover { background: rgb(90 93 94 / 31%); }
</style>
