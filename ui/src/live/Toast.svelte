<script lang="ts">
  import State from "./State.svelte";
  // A short word that something went well. It goes by itself, unless the person is on it.
  let { text, above = 30, onclose }: { text: string; above?: number; onclose: () => void } = $props();
  let hovered = $state(false);
  let focused = $state(false);
  const held = $derived(hovered || focused);
  $effect(() => {
    if (held) return;
    const timer = setTimeout(onclose, 6000);
    return () => clearTimeout(timer);
  });
</script>

<div class="toast" role="status" style:bottom="{above}px" onpointerenter={() => (hovered = true)} onpointerleave={() => (hovered = false)} onfocusin={() => (focused = true)} onfocusout={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node | null)) focused = false; }} onpointerdown={(e) => e.stopPropagation()}>
  <State is="done" /><span>{text}</span><button aria-label="Dismiss" title="Dismiss" onclick={onclose}><i aria-hidden="true" class="codicon codicon-close"></i></button>
</div>

<style>
  .toast { position: absolute; left: 50%; z-index: 5; display: flex; align-items: center; gap: 12px; width: max-content; max-width: min(480px, calc(100% - 24px)); min-height: 44px; padding: 8px 8px 8px 14px; transform: translateX(-50%); background: var(--over); color: var(--ink-hi); cursor: auto; user-select: text; box-shadow: 0 0 0 3px var(--canvas, var(--table)); }
  span { overflow-wrap: anywhere; }
  button { display: grid; place-items: center; flex: none; width: 28px; height: 28px; border-radius: 2px; }
  button:hover { background: var(--hover-2); }
</style>
