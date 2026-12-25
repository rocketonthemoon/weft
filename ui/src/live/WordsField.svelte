<script lang="ts">
  // What an element says. It is shown on the page while it is typed. Enter, or leaving the field, saves it; Escape puts the old words back.
  let { value, ontry, onsave, onback }: { value: string; ontry: (v: string) => void; onsave: (v: string) => void; onback: () => void } = $props();
  let typing = false;
  let typed = $state("");
  let el: HTMLTextAreaElement;
  $effect(() => { const v = value; if (!typing) typed = v; });
  $effect(() => {
    void typed;
    el.style.height = "auto";
    el.style.height = `${Math.min(el.scrollHeight + 2, 82)}px`; // four lines
  });
  function save() {
    if (!typing) return;
    typing = false;
    typed = typed.replace(/\s+/g, " ").trim();
    if (typed && typed !== value) onsave(typed);
    else back();
  }
  function back() {
    typing = false;
    typed = value;
    onback();
  }
  function key(e: KeyboardEvent) {
    if (e.isComposing) return;
    if (e.key === "Enter") { e.preventDefault(); save(); }
    else if (e.key === "Escape") { e.stopPropagation(); if (typing) back(); else el.blur(); }
  }
</script>

<div class="line">
  <label for="words">Words</label>
  <textarea id="words" bind:this={el} bind:value={typed} rows="1" onkeydown={key} onblur={save} oninput={() => { typing = true; if (typed.trim()) ontry(typed.replace(/\s+/g, " ").trim()); }}></textarea>
</div>

<style>
  .line { display: flex; gap: 8px; min-height: 30px; padding: 2px 0; }
  label { flex: none; width: 76px; line-height: 26px; }
  textarea { flex: 1; min-width: 0; min-height: 26px; padding: 3px 6px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: inherit; line-height: 18px; resize: none; user-select: text; }
  textarea:focus { outline: 0; border-color: var(--blue); }
</style>
