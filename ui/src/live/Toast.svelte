<script lang="ts">
  // A short word that something went well. It goes by itself, unless the person is on it.
  let { text, onclose }: { text: string; onclose: () => void } = $props();
  let held = $state(false);
  $effect(() => {
    if (held) return;
    const timer = setTimeout(onclose, 6000);
    return () => clearTimeout(timer);
  });
</script>

<div class="toast" role="status" onpointerenter={() => (held = true)} onpointerleave={() => (held = false)} onfocusin={() => (held = true)} onfocusout={() => (held = false)} onpointerdown={(e) => e.stopPropagation()}>
  <i aria-hidden="true" class="codicon codicon-check"></i><span>{text}</span><button aria-label="Dismiss" title="Dismiss" onclick={onclose}><i aria-hidden="true" class="codicon codicon-close"></i></button>
</div>

<style>
  .toast { position: absolute; right: 12px; bottom: 12px; z-index: 5; display: flex; align-items: flex-start; gap: 8px; max-width: min(380px, calc(100% - 24px)); padding: 9px 8px 9px 12px; background: #202020; border: 1px solid #454545; border-radius: 4px; box-shadow: 0 4px 16px rgb(0 0 0 / 45%); color: var(--ink-hi); cursor: auto; user-select: text; }
  .toast > i { color: #73c991; line-height: 18px; }
  span { overflow-wrap: anywhere; }
  button { display: grid; place-items: center; flex: none; width: 22px; height: 22px; margin: -2px 0; border-radius: 5px; }
  button:hover { background: rgb(90 93 94 / 31%); }
</style>
