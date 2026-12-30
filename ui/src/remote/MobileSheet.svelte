<script lang="ts">
  // Bottom-sheet modal for mobile weft remote, matching ui/src/live/Sheet.svelte chrome.
  import type { Snippet } from "svelte";

  let {
    label,
    headerActions,
    onclose,
    children,
  }: {
    label: string;
    headerActions?: Snippet;
    onclose: () => void;
    children: Snippet;
  } = $props();

  function setup(node: HTMLDialogElement) {
    const before = document.activeElement as HTMLElement | null;
    node.showModal();
    const first = node.querySelector<HTMLElement>(":checked, [data-first], button:not(:disabled)");
    first?.focus();
    return {
      destroy() {
        node.close();
        if (before?.isConnected) before.focus();
      },
    };
  }

  function onBackdropClick(e: MouseEvent) {
    if (e.target === e.currentTarget) onclose();
  }
</script>

<dialog
  class="sheet"
  aria-label={label}
  use:setup
  onclick={onBackdropClick}
  oncancel={(e) => {
    e.preventDefault();
    onclose();
  }}
  onkeydown={(e) => {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      onclose();
    }
  }}
>
  <div class="sheet-body">
    <div class="sheet-head">
      <h2>{label}</h2>
      {#if headerActions}
        {@render headerActions()}
      {/if}
      <button class="icon-btn" type="button" aria-label="Close" title="Close (Esc)" onclick={onclose}>
        <i aria-hidden="true" class="codicon codicon-close"></i>
      </button>
    </div>
    <div class="sheet-content">
      {@render children()}
    </div>
  </div>
</dialog>

<style>
  .sheet {
    position: fixed;
    inset: auto 0 0 0;
    width: 100%;
    max-width: 640px;
    max-height: 88dvh;
    margin: auto auto 0;
    padding: 0;
    border: 1px solid var(--line-2);
    border-bottom: 0;
    border-radius: 0;
    background: var(--panel);
    color: var(--ink);
    overflow: hidden;
  }

  .sheet::backdrop {
    background: var(--scrim);
  }

  .sheet-body {
    display: flex;
    flex-direction: column;
    max-height: 88dvh;
    padding-bottom: max(16px, var(--safe-b));
  }

  .sheet-head {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 6px 4px 16px;
    background: var(--panel);
    flex: none;
  }

  h2 {
    flex: 1;
    min-width: 0;
    margin: 0;
    font-size: 15px;
    line-height: 22px;
    font-weight: 600;
    color: var(--ink-hi);
    overflow-wrap: anywhere;
  }

  .sheet-content {
    flex: 1;
    overflow-y: auto;
    padding: 4px 16px 4px;
    -webkit-overflow-scrolling: touch;
  }
</style>
