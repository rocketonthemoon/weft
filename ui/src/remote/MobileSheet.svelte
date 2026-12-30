<script lang="ts">
  // Bottom-sheet modal for mobile weft remote. Sharp flat Over-and-Under surface, no drop shadows.
  import type { Snippet } from "svelte";

  let {
    label,
    onclose,
    children,
  }: {
    label: string;
    onclose: () => void;
    children: Snippet;
  } = $props();

  function setup(node: HTMLDialogElement) {
    const before = document.activeElement as HTMLElement | null;
    node.showModal();
    const first = node.querySelector<HTMLElement>("[data-first], button:not(:disabled), input:not(:disabled)");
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
      <button class="icon-btn" type="button" aria-label="Close" onclick={onclose}>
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
    border: 0;
    border-top: 1px solid var(--line-2);
    border-left: 1px solid var(--line-2);
    border-right: 1px solid var(--line-2);
    border-radius: 0;
    background: var(--panel);
    color: var(--ink);
    overflow: hidden;
  }

  .sheet::backdrop {
    background: rgb(0 0 0 / 62%);
  }

  .sheet-body {
    display: flex;
    flex-direction: column;
    max-height: 88dvh;
    padding-bottom: max(12px, var(--safe-b));
  }

  .sheet-head {
    display: flex;
    align-items: center;
    gap: 8px;
    min-height: 52px;
    padding: 4px 4px 4px 16px;
    border-bottom: 1px solid var(--line);
    background: var(--panel);
    flex: none;
  }

  h2 {
    flex: 1;
    min-width: 0;
    margin: 0;
    font-size: 15px;
    line-height: 20px;
    font-weight: 600;
    color: var(--ink-hi);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .sheet-content {
    flex: 1;
    overflow-y: auto;
    padding: 12px 16px 8px;
    -webkit-overflow-scrolling: touch;
  }
</style>
