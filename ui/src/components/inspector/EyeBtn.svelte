<script lang="ts">
  // Non-destructive visibility toggle button (eye / slashed eye) shared across Fill, Border, Shadow, Filter, and Text FX rows.
  let {
    hidden = false,
    label = "effect",
    onclick,
  }: {
    hidden?: boolean;
    label?: string;
    onclick: () => void;
  } = $props();
</script>

<button
  type="button"
  class="icon-btn fx-eye"
  class:is-off={hidden}
  data-fx-toggle
  aria-pressed={hidden}
  title={hidden ? `Show ${label}` : `Hide ${label}`}
  aria-label={hidden ? `Show ${label}` : `Hide ${label}`}
  {onclick}
>
  {#if hidden}
    <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true">
      <path d="M2.2 8s2.2-3.8 5.8-3.8c1 0 1.9.3 2.7.7M13.8 8s-2.2 3.8-5.8 3.8c-1 0-1.9-.3-2.7-.7" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" />
      <path d="M3 3l10 10" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" />
    </svg>
  {:else}
    <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true">
      <path d="M1.8 8s2.4-4 6.2-4 6.2 4 6.2 4-2.4 4-6.2 4-6.2-4-6.2-4z" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round" />
      <circle cx="8" cy="8" r="1.7" stroke="currentColor" stroke-width="1.3" />
    </svg>
  {/if}
</button>
