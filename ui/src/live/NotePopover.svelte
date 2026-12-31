<script lang="ts">
  // A small field for the note of one marked place, beside its number. Enter keeps it, Esc leaves it as it was.
  import { onMount, untrack } from "svelte";
  import { MOST_NOTE, cleanNote, placeBeside } from "./markNotes.ts";

  let { n, label = "", note = "", anchor, onsave, onclose }: {
    n: number; label?: string; note?: string; anchor: { left: number; top: number; right: number; bottom: number };
    onsave: (note: string) => void; onclose: () => void;
  } = $props();

  const WIDTH = 288;
  let root: HTMLElement;
  let field: HTMLTextAreaElement;
  let text = $state(untrack(() => note));
  let wide = $state(window.innerWidth);
  let high = $state(window.innerHeight);
  let tall = $state(132);
  const at = $derived(placeBeside(anchor, { width: Math.min(WIDTH, wide - 16), height: tall }, { width: wide, height: high }));

  onMount(() => {
    field.focus();
    field.setSelectionRange(field.value.length, field.value.length);
    tall = root.offsetHeight || tall;
    // A click anywhere else closes it. A click on the number that it belongs to is that number's own business.
    const outside = (e: PointerEvent) => { if (!root.contains(e.target as Node)) onclose(); };
    addEventListener("pointerdown", outside, true);
    return () => removeEventListener("pointerdown", outside, true);
  });
  $effect(() => { void text; tall = root?.offsetHeight || tall; });

  function save() { onsave(cleanNote(text)); onclose(); }
  function key(e: KeyboardEvent) {
    if (e.isComposing) return;
    if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); onclose(); }
    else if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); e.stopPropagation(); save(); }
    else if (e.key === "Tab") { // the focus stays inside
      const all = [...root.querySelectorAll<HTMLElement>("textarea, button:not(:disabled)")];
      const [first, last] = [all[0], all[all.length - 1]];
      if (e.shiftKey && document.activeElement === first) { e.preventDefault(); last.focus(); }
      else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus(); }
    }
  }
</script>

<svelte:window bind:innerWidth={wide} bind:innerHeight={high} />

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div class="note" bind:this={root} role="dialog" tabindex="-1" aria-label="Note for place {n}{label ? `, ${label}` : ''}" style:left="{at.left}px" style:top="{at.top}px" style:width="{Math.min(WIDTH, wide - 16)}px" onkeydown={key} onpointerdown={(e) => e.stopPropagation()}>
  <div class="row">
    <b aria-hidden="true">{n}</b>
    <textarea bind:this={field} bind:value={text} rows="2" maxlength={MOST_NOTE} spellcheck="false" aria-label="Note for place {n}" placeholder="Add a note for the agent…"></textarea>
  </div>
  <div class="foot">
    <small><kbd>Enter</kbd> Save · <kbd>Esc</kbd> Close</small>
    <button type="button" class="clear" disabled={!note && !text} title="Remove the note" onclick={() => { onsave(""); onclose(); }}><i aria-hidden="true" class="codicon codicon-trash"></i>Clear</button>
  </div>
</div>

<style>
  .note { position: fixed; z-index: 40; display: flex; flex-direction: column; gap: 6px; box-sizing: border-box; padding: 8px; background: var(--over); box-shadow: 0 0 0 1px var(--edge), 0 4px 16px rgb(0 0 0 / 0.35); color: var(--ink); }
  .row { display: flex; align-items: flex-start; gap: 8px; }
  b { display: grid; place-items: center; flex: none; width: 16px; height: 16px; margin-top: 1px; background: var(--blue); color: var(--on); font-size: 11px; font-weight: 600; }
  textarea { flex: 1; min-width: 0; min-height: 36px; max-height: 120px; field-sizing: content; padding: 0; border: 0; outline: 0; resize: none; background: none; color: var(--ink); font: inherit; user-select: text; }
  textarea::placeholder { color: var(--ink-3); }
  .foot { display: flex; align-items: center; justify-content: space-between; gap: 6px; padding-top: 6px; border-top: 1px solid var(--edge); }
  small { color: var(--ink-3); font-size: 12px; white-space: nowrap; }
  kbd { font: inherit; color: var(--ink-2); }
  .clear { display: inline-flex; align-items: center; gap: 4px; height: 24px; padding: 0 6px; border-radius: 2px; }
  .clear:hover:enabled { background: var(--hover-2); }
  .clear:disabled { color: var(--off); cursor: default; }
  .clear i { font-size: 14px; }
</style>
