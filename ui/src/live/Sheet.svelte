<script lang="ts">
  // A window in front of everything. The keyboard stays in it, Escape closes it, and then the focus is where it was.
  import type { Snippet } from "svelte";
  let { label, away = false, wide, onclose, children }: { label: string; away?: boolean; wide: number; onclose: () => void; children: Snippet } = $props();

  function show(node: HTMLDialogElement) {
    const before = document.activeElement as HTMLElement | null;
    node.showModal();
    node.querySelector<HTMLElement>(":checked, [data-first]")?.focus();
    return { destroy() { node.close(); if (before?.isConnected) before.focus(); } };
  }
</script>

<dialog class:away aria-label={label} style:width="min({wide}px, calc(100% - 48px))" use:show oncancel={(e) => { e.preventDefault(); onclose(); }} onkeydown={(e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); onclose(); } }}>
  <div class="top"><h2>{label}</h2><button class="icon" aria-label="Close" title="Close (Esc)" onclick={onclose}><i aria-hidden="true" class="codicon codicon-close"></i></button></div>
  {@render children()}
</dialog>

<style>
  dialog { max-height: calc(100% - 88px); margin: 64px auto auto; padding: 16px 20px 20px; overflow: auto; background: var(--panel); border: 1px solid var(--line-2); border-radius: 0; color: var(--ink); }
  @media (max-height: 700px) { dialog { margin-top: 24px; max-height: calc(100% - 48px); } }
  dialog::backdrop { background: rgb(0 0 0 / 55%); }
  /* A picture of the canvas is taken: nothing may lie over it. */
  dialog.away, dialog.away::backdrop { visibility: hidden; }
  .top { display: flex; align-items: center; gap: 8px; margin-bottom: 8px; }
  h2 { flex: 1; min-width: 0; margin: 0; font-size: 15px; line-height: 22px; font-weight: 600; color: var(--ink-hi); overflow-wrap: anywhere; }
  .icon { display: grid; place-items: center; flex: none; width: 24px; height: 24px; border-radius: 2px; }
  .icon:hover { background: var(--hover-2); }
</style>
