<script lang="ts">
  // Bottom-sheet modal for mobile weft remote, matching ui/src/live/Sheet.svelte chrome.
  import type { Snippet } from "svelte";
  import { slide } from "../live/motion.ts";
  import { overlay } from "./move.ts";

  let {
    label,
    subtitle = "",
    headerActions,
    whole = false,
    onback,
    onclose,
    children,
  }: {
    label: string;
    subtitle?: string;
    headerActions?: Snippet;
    /** The label may take several lines. */
    whole?: boolean;
    /** From one thing back to the list that it is in. The keys and the phone's own way back do the same. */
    onback?: () => void;
    onclose: () => void;
    children: Snippet;
  } = $props();

  const setup = (node: HTMLDialogElement) => overlay(node, () => {
    const before = document.activeElement as HTMLElement | null;
    if (node.matches(":popover-open")) node.hidePopover();
    node.removeAttribute("popover");
    node.showModal();
    const first =
      node.querySelector<HTMLElement>(":checked, [data-first]") ??
      node.querySelector<HTMLElement>('.sheet-head [aria-label="Close"]') ??
      node.querySelector<HTMLElement>("button:not(:disabled)");
    first?.focus();
    return () => {
      node.close();
      if (!node.isConnected) { if (before?.isConnected) before.focus(); return; }
      // It slides away over the rest, which can be used already.
      node.inert = true;
      node.setAttribute("popover", "manual");
      node.showPopover?.();
      if (before?.isConnected) before.focus();
    };
  });

  function onBackdropClick(e: MouseEvent) {
    if (e.target === e.currentTarget) onclose();
  }
</script>

<dialog
  class="sheet"
  aria-label={label}
  use:setup
  transition:slide={{ from: "below" }}
  onclick={onBackdropClick}
  oncancel={(e) => {
    e.preventDefault();
    (onback ?? onclose)();
  }}
  onkeydown={(e) => {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      (onback ?? onclose)();
    }
  }}
>
  <div class="sheet-body">
    <div class="sheet-head" class:whole>
      {#if onback}
        <button class="icon-btn" type="button" aria-label="Back" title="Back" onclick={onback}>
          <i aria-hidden="true" class="codicon codicon-arrow-left"></i>
        </button>
      {/if}
      <div class="sheet-title">
        <h2>{label}</h2>
        {#if subtitle}
          <span class="sheet-sub" title={subtitle}>{subtitle}</span>
        {/if}
      </div>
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

  @media (prefers-reduced-motion: no-preference) {
    .sheet::backdrop { animation: shade 0.22s ease-out; }
    .sheet:global(.going)::backdrop { animation: shade 0.22s ease-in reverse both; }
  }

  .sheet-body {
    display: flex;
    flex-direction: column;
    max-height: 88dvh;
    padding-right: var(--safe-r);
    padding-bottom: max(16px, var(--safe-b));
    padding-left: var(--safe-l);
  }

  .sheet-head {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 6px 4px 16px;
    background: var(--panel);
    flex: none;
  }

  .sheet-title {
    display: flex;
    align-items: baseline;
    gap: 8px;
    flex: 1;
    min-width: 0;
  }

  h2 {
    flex: 0 1 auto;
    min-width: 0;
    margin: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 15px;
    line-height: 22px;
    font-weight: 600;
    color: var(--ink-hi);
  }

  .whole h2 { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 3; line-clamp: 3; white-space: normal; overflow-wrap: anywhere; }
  .sheet-head:has([aria-label="Back"]) { padding-left: 2px; }

  .sheet-sub {
    flex: 1 1 0;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 13px;
    color: var(--ink-3);
  }

  .sheet-content {
    flex: 1;
    overflow-y: auto;
    overscroll-behavior: contain;
    padding: 4px 16px 4px;
    -webkit-overflow-scrolling: touch;
  }
</style>
