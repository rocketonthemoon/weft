# Variations

Ask an agent for alternatives on a part of your app (for example, `"show me 5 ways to tighten this header"`). The agent writes each version as real code behind a small switch and calls `page_variations`. A small card appears right above the message box in that thread with the title, the name of the variant shown, `‹ ›` buttons, **Discard**, and **Use this**. The pages on the canvas follow each press without a reload. Because every version renders inside your running app, your real CSS, components, hover states, and interactions apply.

Key files: `internal/store/variations.go` (SQLite persistence), `internal/live/hands_variations.go` (`page_variations` tool and `/live/variations*` routes), `shell/src/hands.mjs` (CDP preview switching and auto-scroll), and `ui/src/live/VariationBar.svelte` (UI and keyboard controls).

## The switch contract

`weft` owns which variant is active; the app's switch reads it and falls back cleanly to `original` outside `weft`.

For a set `<set>`:

- **Storage:** `localStorage['weft:variation:<set>']` holds the active variant ID (removed when the set is discarded or cleared). Missing or unknown values should fall back to `'original'`.
- **Event:** `window.dispatchEvent(new CustomEvent('weft:variation', { detail: { set, variant } }))` notifies the running app to update the DOM immediately without a reload.
- **Region markers:** mark the rendered root element with `data-weft-variation="<set>"` and `data-weft-variant="<id>"`. `weft` uses these attributes for auto-scroll into view and agent inspection.
- **IDs & bounds:** set and variant IDs must match `^[a-z0-9][a-z0-9-]{0,39}$`. Each set accepts up to **15** real-code variants (excluding `original`, which `weft` automatically prepends as the first entry so you can always compare against your starting code).

In React:

```tsx
const key = 'weft:variation:hero'
const subscribe = (changed: () => void) => {
  addEventListener('weft:variation', changed)
  return () => removeEventListener('weft:variation', changed)
}
const variant = useSyncExternalStore(
  subscribe,
  () => localStorage.getItem(key) ?? 'original',
  () => 'original',
)

return (
  <section data-weft-variation="hero" data-weft-variant={variant}>
    {variant === 'compact' ? <CompactHero /> : <OriginalHero />}
  </section>
)
```

In Svelte 5:

```svelte
<script lang="ts">
  const key = 'weft:variation:hero'
  let variant = $state(typeof localStorage !== 'undefined' ? (localStorage.getItem(key) ?? 'original') : 'original')
  $effect(() => {
    const onChange = (e: Event) => {
      const detail = (e as CustomEvent<{ set: string; variant: string | null }>).detail
      if (detail?.set === 'hero') variant = detail.variant ?? 'original'
    }
    addEventListener('weft:variation', onChange)
    return () => removeEventListener('weft:variation', onChange)
  })
</script>

<section data-weft-variation="hero" data-weft-variant={variant}>
  {#if variant === 'compact'}
    <CompactHero />
  {:else}
    <OriginalHero />
  {/if}
</section>
```

## The `page_variations` tool

Registered under the `pages` tool group and scoped to the calling thread and project:

| Field | Type | Description |
| --- | --- | --- |
| `action` | `"set" \| "select" \| "list" \| "clear"` | Operation to perform |
| `set` | `string` (optional) | Set ID (`^[a-z0-9][a-z0-9-]{0,39}$`). Required for `set`/`select`; optional for `clear` (omitting clears all sets for the thread) |
| `title` | `string` (optional) | Short display title for the bar (defaults to `set`) |
| `variants` | `{ id, name }[]` (optional) | 1 to 15 new variants for `action: "set"`, excluding reserved `"original"` |
| `show` | `string` (optional) | Active variant ID for `set` (defaults to the first new variant) or target variant ID for `select` |

## UI & keyboard controls

- The bar sits directly above the composer in `AgentPanel.svelte` and shows the set title, active variant label (`Original` or `N of M · Name`), `‹ ›` buttons, **Use this**, and **Discard**.
- When the bar has focus, `ArrowLeft` / `ArrowRight` flip between variants and `Escape` returns focus to the composer.
- **Use this** sends a follow-up prompt asking the agent to keep the chosen variant and remove the remaining variants and `weft:variation` scaffolding, then clears the bar.
- **Discard** clears the set from SQLite and removes `localStorage['weft:variation:<set>']` in open app frames.

## Persistence

Active variation sets are stored in the `variation_sets` SQLite table keyed by `(project_id, id)` and associated with `thread_id`. Variation bars and their active selection survive app restarts; deleting a project or thread removes its variation sets cleanly.
